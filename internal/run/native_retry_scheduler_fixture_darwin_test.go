//go:build darwin && arm64 && cgo

package run

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/store"
)

type scopedRetrySchedulerFixture struct {
	selected        []preparedNativeAttemptStart
	omit, accepted  store.ContentRef
	acceptedAttempt string
}

// The prefix models five admitted earlier attempts, not five observed process
// starts. Only the three newly selected replacement effects run real owners.
func prepareScopedRetrySchedulerFixture(t *testing.T, w *store.RunWriter, r *store.Store, dir string, at time.Time, base preparedNativeAttemptStart, cap int) (scopedRetrySchedulerFixture, *ParallelCallPlanV1) {
	t.Helper()
	p, err := runLogProducerFor(w, r, dir)
	if err != nil {
		t.Fatal(err)
	}
	put := func(body string) store.ContentRef {
		t.Helper()
		ref, e := r.PutBlob([]byte(body))
		if e != nil {
			t.Fatal(e)
		}
		return ref
	}
	write := func(kind string, refs []store.ContentRef, facts any, own bool) {
		t.Helper()
		var stage, step *string
		if own {
			stage, step = &base.stage, &base.step
		}
		if e := appendAdmittedRunLogV2(w, r, dir, at, kind, stage, step, refs, facts); e != nil {
			t.Fatal(e)
		}
	}
	call := func(a preparedNativeAttemptStart) {
		write("call_authorized", []store.ContentRef{a.request, a.assignment, a.wave}, map[string]any{"step": a.step, "role": "critic", "target": a.target, "compatible_targets": []string{a.target}}, true)
	}
	row := func(i int, old AssignmentState) {
		write("assignment_recorded", assignmentRowRefs(old), map[string]any{"assignment_index": i, "assignment": old}, false)
	}
	fixture := scopedRetrySchedulerFixture{}
	origins := make([]preparedNativeAttemptStart, 5)
	links := []recoveryFailureLinkV1{}
	originalWave := AssignmentWaveV1{WaveRef: "wave-1", AssignmentRefs: []store.ContentRef{}}
	for i := range origins {
		a := base
		a.attempt = fmt.Sprintf("previous-%d", i)
		a.nonce = fmt.Sprintf("%032x", i+1)
		a.assessment = inference.LaunchAssessment{RecipeID: "controlled-scoped-scheduler", Support: inference.LaunchSupportScoped}
		if i != 0 {
			a.assignment = put(fmt.Sprintf("prior assignment %d", i))
			row(i, AssignmentState{AssignmentRef: fmt.Sprintf("assignment-%06d", i+1), AssignmentArtifactRef: a.assignment, Status: "authorized", AttemptRefs: []store.ContentRef{}})
			call(a)
		}
		origins[i] = a
		originalWave.AssignmentRefs = append(originalWave.AssignmentRefs, a.assignment)
		if _, e := emitPreparedNativeAttemptStart(w, r, dir, at, a); e != nil {
			t.Fatal(e)
		}
		outcome := "schema_invalid"
		var response []store.ContentRef
		if i == 4 {
			outcome = "accepted"
			response = []store.ContentRef{put("prior accepted peer")}
			fixture.acceptedAttempt, fixture.accepted = a.attempt, a.assignment
		}
		write("attempt_finished", append([]store.ContentRef{}, response...), map[string]string{"step": a.step, "attempt_id": a.attempt, "outcome": outcome, "diagnostic": "scope unavailable", "artifact_capture": "required"}, true)
		parent := put(a.attempt + " parent")
		write("attempt_artifacts_recorded", []store.ContentRef{parent}, map[string]any{"step": a.step, "attempt_id": a.attempt, "assignment_index": i, "artifacts": []ArtifactRef{{ReviewAttemptArtifactV3, parent}}}, true)
		update := p.state.AssignmentExecution.Assignments[i]
		update.Status = "unresolved"
		if i == 4 {
			update.Status = "selected"
			update.SelectedValueRef = &response[0]
		} else {
			links = append(links, recoveryFailureLinkV1{AssignmentIndex: i, AttemptSequence: p.state.Attempts[a.attempt].ClosedSequence, Reason: "invalid"})
		}
		row(i, update)
	}
	if e := p.appendNativeLogicalWaveSettlement(w, r, at, base.stage, base.step, base.wave, originalWave, 0); e != nil {
		t.Fatal(e)
	}
	id := "interaction-000001"
	disclosure, e := scopedRecoveryPresentation(p.state, base.stage, base.step, id, base.wave, links)
	if e != nil || disclosure == nil {
		t.Fatalf("missing retry disclosure: %v", e)
	}
	write("interaction_requested", []store.ContentRef{put("scoped disclosure"), base.wave}, map[string]any{"interaction_id": id, "revision": disclosure.Revision, "presentation": "recovery", "recovery_schema": scopedRecoveryInteractionSchema, "brief_output_index": 0, "failures": links, "native_risk_digest": disclosure.NativeRiskDigest}, true)
	fixture.omit = origins[1].assignment
	answer := assignmentRecoveryResponseV1{ResponseSchema: scopedAssignmentRecoveryResponse, Action: "resolve_assignments", AssignmentActions: []assignmentRecoveryActionV1{{AssignmentRef: origins[3].assignment, Action: "retry_same_target"}, {AssignmentRef: origins[0].assignment, Action: "retry_same_target"}, {AssignmentRef: origins[2].assignment, Action: "retry_same_target"}}}
	choice, e := selectScopedRetrySubset(disclosure.Failures, answer)
	if e != nil {
		t.Fatal(e)
	}
	wire, e := json.Marshal(answer)
	if e != nil {
		t.Fatal(e)
	}
	retryRef := put("selected retry wave")
	accepted := &acceptedScopedRetry{Wave: retryRef, Members: []scopedRetryMember{}}
	inputs := make([]parallelCallInput, 0, len(choice))
	for i, item := range choice {
		a := base
		a.attempt = fmt.Sprintf("retry-%d", i)
		a.assignment = put(a.attempt + " assignment")
		a.wave = retryRef
		fixture.selected = append(fixture.selected, a)
		accepted.Members = append(accepted.Members, scopedRetryMember{AssignmentIndex: item.member.AssignmentIndex, Replacement: a.assignment})
		inputs = append(inputs, parallelCallInput{TaskRef: a.attempt, AssignmentRef: a.assignment, PrefixKey: a.attempt})
	}
	transition := stageRecoveryAnswerTransition{InteractionRef: id, AnswerRef: put(string(wire)), ScopedRetry: accepted}
	if e := emitAcceptedRecoveryCommitRunLogV2(w, r, dir, at, base.stage, base.step, transition, put("controlled accepted-effect capture coordinate")); e != nil {
		t.Fatal(e)
	}
	write("wave_recorded", []store.ContentRef{retryRef}, map[string]any{"wave_index": 1, "wave": AssignmentWaveState{WaveRef: "wave-2", ArtifactRef: retryRef, Status: "authorized"}}, false)
	for i, a := range fixture.selected {
		index := accepted.Members[i].AssignmentIndex
		previous := p.state.AssignmentExecution.Assignments[index]
		next := fmt.Sprintf("assignment-%06d", 6+i)
		previous.Status, previous.SupersededBy = "superseded", &next
		row(index, previous)
		row(5+i, AssignmentState{AssignmentRef: next, AssignmentArtifactRef: a.assignment, Status: "authorized", AttemptRefs: []store.ContentRef{}})
		call(a)
	}
	plan, e := buildParallelCallPlan(parallelPlanInput{StageRef: base.stage, CallFamilyRef: "wave-2", Mode: "recovery", InteractionRef: &id, ConfiguredMaxParallelCalls: cap, AssignmentWaveRef: retryRef}, inputs)
	if e != nil || plan == nil {
		t.Fatalf("missing selected retry plan: %v", e)
	}
	return fixture, plan
}

// The answer is authored by the bounded test after it independently checks
// the refresh's exact unentered menu. It is not a response to a live operator.
func confirmScopedRetryRefreshFixture(t *testing.T, w *store.RunWriter, r *store.Store, dir string, at time.Time, plan *ParallelCallPlanV1, stage string, waiting int) (store.ContentRef, *scopedRetryGate) {
	t.Helper()
	p, e := runLogProducerFor(w, r, dir)
	if e != nil {
		t.Fatal(e)
	}
	id := fmt.Sprintf("interaction-%06d", p.state.NextInteractionNumber)
	view, e := newlyScopedRetryRefreshView(p.state, *plan.InteractionRef, stage, stage, id, plan.AssignmentWaveRef, int64(p.state.RunRevision)+1)
	if e != nil || view == nil || len(view.Failures) != waiting {
		t.Fatalf("wrong fresh retry menu: %+v %v", view, e)
	}
	brief, e := r.PutBlob([]byte("controlled refresh brief"))
	if e != nil {
		t.Fatal(e)
	}
	if e := appendAdmittedRunLogV2(w, r, dir, at, "interaction_requested", &stage, &stage, []store.ContentRef{brief, view.Wave}, map[string]any{"interaction_id": id, "revision": view.Revision, "presentation": "recovery", "recovery_schema": scopedRecoveryInteractionSchema, "brief_output_index": len(p.state.Steps[stage].Outputs), "refresh_of": view.RefreshOf, "native_risk_digest": view.NativeRiskDigest}); e != nil {
		t.Fatal(e)
	}
	old, e := newScopedRetryGate(p.state, stage, plan.AssignmentWaveRef, plan)
	if e != nil {
		t.Fatal(e)
	}
	if _, e := old.checkRisk(p.state); e == nil {
		t.Fatal("a fresh unanswered disclosure granted an effect")
	}
	answer := assignmentRecoveryResponseV1{ResponseSchema: scopedAssignmentRecoveryResponse, Action: "resolve_assignments", AssignmentActions: []assignmentRecoveryActionV1{{AssignmentRef: view.Failures[len(view.Failures)-1].Assignment, Action: "retry_same_target"}}}
	wire, e := json.Marshal(answer)
	if e != nil {
		t.Fatal(e)
	}
	prepared, e := prepareScopedRetryRefreshAnswer(p.state, view, answer, wire, at)
	if e != nil {
		t.Fatal(e)
	}
	if e := commitScopedRetryRefresh(w, r, dir, OperationDescription{StageRef: stage, StepRef: stage}, prepared); e != nil {
		t.Fatal(e)
	}
	gate, e := newScopedRetryGate(p.state, stage, plan.AssignmentWaveRef, plan)
	if e != nil || gate.interaction != id {
		t.Fatalf("exact selected refresh did not own the retry gate: %v", e)
	}
	if _, e := gate.checkRisk(p.state); e != nil {
		t.Fatal(e)
	}
	return prepared.Answer.ScopedRetry.Members[0].Replacement, gate
}
