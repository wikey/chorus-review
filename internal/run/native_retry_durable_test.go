package run

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/store"
)

type scopedRetryEffectTest func(*testing.T, *store.RunWriter, *store.Store, string, time.Time, preparedNativeAttemptStart, inference.Attempt, inference.LaunchAssessment) (inference.NativeOwnerBinding, error)

func TestScopedRetryDurableGate057(t *testing.T) {
	testScopedRetryDurableGate057(t, func(_ *testing.T, w *store.RunWriter, r *store.Store, dir string, at time.Time, entry preparedNativeAttemptStart, attempt inference.Attempt, assessment inference.LaunchAssessment) (inference.NativeOwnerBinding, error) {
		return enterPreparedNativeAttempt(w, r, dir, at, entry, attempt, assessment)
	})
}

func testScopedRetryDurableGate057(t *testing.T, effect scopedRetryEffectTest) {
	t.Helper()
	writer, reader, dir, initial := nativeAdmissionFixture057(t)
	at := time.Unix(33, 0)
	if _, err := emitPreparedNativeAttemptStart(writer, reader, dir, at, initial); err != nil {
		t.Fatal(err)
	}
	p, err := runLogProducerFor(writer, reader, dir)
	if err != nil {
		t.Fatal(err)
	}
	put := func(body string) store.ContentRef {
		t.Helper()
		ref, err := reader.PutBlob([]byte(body))
		if err != nil {
			t.Fatal(err)
		}
		return ref
	}
	appendFact := func(kind string, refs []store.ContentRef, facts any, own bool) {
		t.Helper()
		var stage, step *string
		if own {
			stage, step = &initial.stage, &initial.step
		}
		if err := appendAdmittedRunLogV2(writer, reader, dir, at, kind, stage, step, refs, facts); err != nil {
			t.Fatal(err)
		}
	}
	appendFact("attempt_finished", []store.ContentRef{}, map[string]string{"step": initial.step, "attempt_id": initial.attempt, "outcome": "schema_invalid", "diagnostic": "scope unavailable", "artifact_capture": "required"}, true)
	parent := put("parent")
	appendFact("attempt_artifacts_recorded", []store.ContentRef{parent}, map[string]any{"step": initial.step, "attempt_id": initial.attempt, "assignment_index": 0, "artifacts": []ArtifactRef{{ReviewAttemptArtifactV3, parent}}}, true)
	row := p.state.AssignmentExecution.Assignments[0]
	row.Status = "unresolved"
	appendFact("assignment_recorded", []store.ContentRef{row.AssignmentArtifactRef}, map[string]any{"assignment_index": 0, "assignment": row}, false)
	origin := AssignmentWaveV1{WaveRef: "wave-1", AssignmentRefs: []store.ContentRef{initial.assignment}}
	intact, e := nativeLogicalWaveSettlementReady(p.state, initial.step, initial.wave, origin)
	if e != nil || !intact {
		t.Fatalf("logical closure unavailable: %v %v", intact, e)
	}
	unentered := origin
	unentered.AssignmentRefs = append([]store.ContentRef{put("unentered")}, origin.AssignmentRefs...)
	if ready, e := nativeLogicalWaveSettlementReady(p.state, initial.step, initial.wave, unentered); e != nil || ready {
		t.Fatal("logical closure abandoned an unentered member", e)
	}
	if err := p.appendNativeLogicalWaveSettlement(writer, reader, at, initial.stage, initial.step, initial.wave, origin, 0); err != nil {
		t.Fatal(err)
	}
	links := []recoveryFailureLinkV1{{AssignmentIndex: 0, AttemptSequence: p.state.Attempts[initial.attempt].ClosedSequence, Reason: "invalid"}}
	id := "interaction-000001"
	view, err := scopedRecoveryPresentation(p.state, initial.stage, initial.step, id, initial.wave, links)
	if err != nil || view == nil {
		t.Fatalf("no scoped presentation: %v", err)
	}
	appendFact("interaction_requested", []store.ContentRef{put("scoped brief"), initial.wave}, map[string]any{"interaction_id": id, "revision": view.Revision, "presentation": "recovery", "recovery_schema": scopedRecoveryInteractionSchema, "brief_output_index": 0, "failures": links, "native_risk_digest": view.NativeRiskDigest}, true)
	replacement, retryWave := put("replacement"), put("retry wave")
	choice := stageRecoveryAnswerTransition{InteractionRef: id, AnswerRef: put("the selected answer"), ScopedRetry: &acceptedScopedRetry{Wave: retryWave, Members: []scopedRetryMember{{AssignmentIndex: 0, Replacement: replacement}}}}
	if err := emitAcceptedRecoveryCommitRunLogV2(writer, reader, dir, at, initial.stage, initial.step, choice, put("test capture coordinate")); err != nil {
		t.Fatal(err)
	}
	row.Status, row.SupersededBy = "superseded", stringPtr("assignment-000002")
	appendFact("assignment_recorded", assignmentRowRefs(row), map[string]any{"assignment_index": 0, "assignment": row}, false)
	appendFact("assignment_recorded", []store.ContentRef{replacement}, map[string]any{"assignment_index": 1, "assignment": AssignmentState{AssignmentRef: "assignment-000002", AssignmentArtifactRef: replacement, Status: "authorized", AttemptRefs: []store.ContentRef{}}}, false)
	appendFact("wave_recorded", []store.ContentRef{retryWave}, map[string]any{"wave_index": 1, "wave": AssignmentWaveState{WaveRef: "wave-2", ArtifactRef: retryWave, Status: "authorized"}}, false)
	appendFact("call_authorized", []store.ContentRef{initial.request, replacement, retryWave}, map[string]any{"step": initial.step, "role": "critic", "target": initial.target, "compatible_targets": []string{initial.target}}, true)
	plan := &ParallelCallPlanV1{Mode: "recovery", InteractionRef: &id, AssignmentWaveRef: retryWave, Batches: []ParallelCallBatchV1{{Calls: []ParallelPlannedCallV1{{AssignmentRef: replacement}}}}}
	open := func() (*store.RunWriter, *store.Store, *runLogProducer) {
		t.Helper()
		w, e := store.OpenRunWriter(dir)
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { _ = w.Close() })
		r, _, e := store.OpenReader(dir)
		if e != nil {
			t.Fatal(e)
		}
		if e = w.BindReopenedAuthority(r); e != nil {
			t.Fatal(e)
		}
		producer, e := runLogProducerFor(w, r, dir)
		if e != nil {
			t.Fatal(e)
		}
		if e = w.SyncReopenedAuthority(); e != nil {
			t.Fatal(e)
		}
		return w, r, producer
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	w, r, restored := open()
	if err := restored.restoredCleanupError(r); !errors.Is(err, errCleanupCapacityUnestablished) {
		t.Fatalf("logical close retired earlier risk: %v", err)
	}
	gate, err := newScopedRetryGate(restored.state, initial.step, retryWave, plan)
	if err != nil || gate == nil {
		t.Fatal(err)
	}
	prepared := preparedNativeAttemptStart{stage: initial.stage, step: initial.step, attempt: "retry", target: initial.target, request: initial.request, assignment: replacement, wave: retryWave, retry: gate}
	attempt, err := inference.PrepareAttempt(r.AttemptRoot(), []byte(`{"type":"object"}`))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, store.RunLogV2Name)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	wrong := initial.assessment
	wrong.RecipeID = "drift"
	if b, err := enterPreparedNativeAttempt(w, r, dir, at, prepared, attempt, wrong); err == nil || b.Valid() {
		t.Fatal("drift acquired owner binding")
	}
	if after, e := os.ReadFile(path); e != nil || string(before) != string(after) {
		t.Fatal("drift modified durable entry", e)
	}
	binding, err := effect(t, w, r, dir, at, prepared, attempt, initial.assessment)
	if err != nil || !binding.Valid() || gate.supervised["retry"] != binding.EntrySequence {
		t.Fatalf("exact durable entry unavailable: %+v %v", binding, err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	lastWriter, lastReader, afterEntry := open()
	fresh, err := newScopedRetryGate(afterEntry.state, initial.step, retryWave, plan)
	if err != nil || fresh == nil {
		t.Fatal(err)
	}
	if _, err := fresh.checkRisk(afterEntry.state); err == nil {
		t.Fatal("loss after durable entry authorized replay")
	}
	if err := closeReopenedNativeRetryEntries(afterEntry, lastWriter, lastReader, dir, at); err != nil {
		t.Fatal(err)
	}
	closed := afterEntry.state.Attempts["retry"]
	if closed.Outcome != "interrupted" || closed.start.Sequence != binding.EntrySequence || closed.nativeScope != nil || afterEntry.restoredCleanupError(lastReader) == nil {
		t.Fatalf("interruption changed physical authority: %+v", closed)
	}
	if _, err := fresh.checkRisk(afterEntry.state); err == nil {
		t.Fatal("logical interruption revived retry authority")
	}

}
