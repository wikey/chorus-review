package run

import (
	"os"
	"slices"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/store"
)

// Synthetic captured values follow real attempt-close/capture log grammar.
// This calls the same repair leaf as waveRepairAttempt; it cannot dispatch peers.
func Test051OptionsClosedAttemptProjection(t *testing.T) {
	type fixture struct {
		writer                      *store.RunWriter
		reader                      *store.Store
		dir, step                   string
		state                       State
		wire                        inferenceAttemptWire
		wireRef, owner, value, fact store.ContentRef
	}
	fixed := time.Unix(100, 0)
	put := func(t *testing.T, r *store.Store, v any) store.ContentRef {
		t.Helper()
		ref, e := putJSON(r, v)
		if e != nil {
			t.Fatal(e)
		}
		return ref
	}
	makeFixture := func(t *testing.T, family, outcome, mutation string) fixture {
		t.Helper()
		writer, reader, dir := choiceRunFixture(t)
		f := fixture{writer: writer, reader: reader, dir: dir, step: "options_" + family}
		f.owner = mustBlob(t, reader, "recorded assignment owner")
		decision := mustBlob(t, reader, "recorded decision")
		row := AssignmentState{AssignmentRef: "assignment-000001", AssignmentArtifactRef: f.owner, Status: "running", DecisionRef: &decision, AttemptRefs: []store.ContentRef{}}
		wave := put(t, reader, AssignmentWaveV1{WaveSchema: AssignmentWaveArtifactV1, WaveRef: "recorded-wave", Mode: "profile_policy", AssignmentRefs: []store.ContentRef{f.owner}})
		requestRef := mustBlob(t, reader, "original request")
		f.value = mustBlob(t, reader, "already admitted value marker")
		f.fact = mustBlob(t, reader, "already admitted fact marker")
		f.wire = inferenceAttemptWire{AttemptRef: "recorded-attempt", AssignmentRef: f.owner, AssignmentWaveRef: mustBlob(t, reader, "copied wave marker"), StageRef: "recorded-stage-marker", TargetRef: "recorded-target-marker", RequestRef: mustBlob(t, reader, "captured request marker")}
		if outcome == "accepted" || outcome == "schema_invalid" {
			f.wire.StructuredValueRef = &f.value
			f.wire.AdmissionFactRef = &f.fact
		}
		switch mutation {
		case "missing value":
			f.wire.StructuredValueRef = nil
		case "empty value":
			empty := store.ContentRef{}
			f.wire.StructuredValueRef = &empty
		case "missing admission ref":
			f.wire.AdmissionFactRef = nil
		case "empty admission ref":
			empty := store.ContentRef{}
			f.wire.AdmissionFactRef = &empty
		case "copied identities":
			f.wire.AttemptRef = "copied-attempt-marker"
			f.wire.AssignmentRef = mustBlob(t, reader, "copied-assignment-marker")
		}
		f.wireRef = put(t, reader, f.wire)
		if mutation == "undecodable attempt" {
			f.wireRef = mustBlob(t, reader, "{")
		}
		if e := emitAssignmentRowRunLogV2(writer, reader, dir, fixed, 0, row); e != nil {
			t.Fatal(e)
		}
		if e := emitWaveRowRunLogV2(writer, reader, dir, fixed, 0, AssignmentWaveState{WaveRef: "recorded-wave", ArtifactRef: wave, Status: "authorized"}); e != nil {
			t.Fatal(e)
		}
		if e := ensureStageStartedRunLogV2(writer, reader, dir, fixed, "options", f.step); e != nil {
			t.Fatal(e)
		}
		if e := appendAdmittedRunLogV2(writer, reader, dir, fixed, "call_authorized", stringPtr("options"), &f.step, []store.ContentRef{requestRef, f.owner, wave}, map[string]any{"step": f.step, "role": "member-1", "target": "original-target", "compatible_targets": []string{"original-target"}}); e != nil {
			t.Fatal(e)
		}
		if e := emitStartedAttemptRunLogV2(writer, reader, dir, fixed, "options", f.step, "recorded-attempt", "original-target", requestRef, f.owner, wave); e != nil {
			t.Fatal(e)
		}
		if outcome == "interrupted" {
			if e := emitReviewProcessInterruptedRunLogV2(writer, reader, dir, fixed, f.step, "recorded-attempt", true); e != nil {
				t.Fatal(e)
			}
		} else {
			diagnostic := ""
			if outcome == "schema_invalid" {
				diagnostic = "semantic_invalid"
			}
			if e := appendAdmittedRunLogV2(writer, reader, dir, fixed, "attempt_finished", stringPtr("options"), &f.step, []store.ContentRef{}, map[string]string{"step": f.step, "attempt_id": "recorded-attempt", "outcome": outcome, "diagnostic": diagnostic, "artifact_capture": "required"}); e != nil {
				t.Fatal(e)
			}
		}
		if e := emitAttemptArtifactsRunLogV2(writer, reader, dir, fixed, "options", f.step, "recorded-attempt", 0, []ArtifactRef{{"chorus-review.inference-attempt.v2", f.wireRef}}); e != nil {
			t.Fatal(e)
		}
		if mutation == "unreadable attempt" {
			path, e := reader.BlobPath(f.wireRef)
			if e != nil {
				t.Fatal(e)
			}
			if e = os.Remove(path); e != nil {
				t.Fatal(e)
			}
		}
		producer, e := runLogProducerFor(writer, reader, dir)
		if e != nil {
			t.Fatal(e)
		}
		switch mutation {
		case "unknown closed attempt":
			delete(producer.state.Attempts, "recorded-attempt")
		case "missing captured index":
			delete(producer.state.AttemptRanks, f.wireRef)
		case "running logged attempt":
			attempt := producer.state.Attempts["recorded-attempt"]
			attempt.Status, attempt.ClosedSequence = "running", 0
			producer.state.Attempts["recorded-attempt"] = attempt
		}
		f.state = stateFromReducedRunLogV2(producer.state)
		return f
	}
	repair := func(t *testing.T, f fixture) (bool, error) {
		t.Helper()
		_, handled, e := (Service{Now: func() time.Time { return fixed }}).repairCapturedStageAttemptV8(f.writer, f.reader, f.dir, nil, f.state, f.step, "Wave")
		return handled, e
	}
	for _, family := range []string{"generate", "evaluate"} {
		for _, outcome := range []string{"accepted", "transport_failed", "schema_invalid", "interrupted"} {
			t.Run(family+" "+outcome+" row projection and repeat", func(t *testing.T) {
				f := makeFixture(t, family, outcome, "")
				if handled, e := repair(t, f); e != nil || !handled {
					t.Fatalf("closed projection: handled=%v err=%v", handled, e)
				}
				producer, e := runLogProducerFor(f.writer, f.reader, f.dir)
				if e != nil {
					t.Fatal(e)
				}
				row := producer.state.AssignmentExecution.Assignments[0]
				if !slices.Equal(row.AttemptRefs, []store.ContentRef{f.wireRef}) {
					t.Fatal("captured attempt ref changed")
				}
				if outcome == "accepted" {
					if row.Status != "selected" || row.SelectedValueRef == nil || *row.SelectedValueRef != f.value || row.SelectedTargetRef != f.wire.TargetRef {
						t.Fatal("captured selection changed")
					}
				} else {
					if row.Status != "unresolved" || row.SelectedValueRef != nil {
						t.Fatal("failed attempt became a selection")
					}
				}
				seq := producer.state.LastSequence
				f.state = stateFromReducedRunLogV2(producer.state)
				if handled, e := repair(t, f); e != nil || handled {
					t.Fatalf("repeat: handled=%v err=%v", handled, e)
				}
				producer, e = runLogProducerFor(f.writer, f.reader, f.dir)
				if e != nil {
					t.Fatal(e)
				}
				if producer.state.LastSequence != seq {
					t.Fatal("repeat appended another row")
				}
			})
		}
		t.Run(family+" projects copied identities", func(t *testing.T) {
			f := makeFixture(t, family, "accepted", "copied identities")
			if handled, e := repair(t, f); e != nil || !handled {
				t.Fatal("copied IDs were readmitted", e)
			}
			p, e := runLogProducerFor(f.writer, f.reader, f.dir)
			if e != nil || p.state.AssignmentExecution.Assignments[0].Status != "selected" {
				t.Fatal("logged capture lost its row", e)
			}
		})
		t.Run(family+" unavailable old request and admission body", func(t *testing.T) {
			f := makeFixture(t, family, "accepted", "")
			for _, ref := range []store.ContentRef{f.wire.RequestRef, f.fact} {
				path, e := f.reader.BlobPath(ref)
				if e != nil {
					t.Fatal(e)
				}
				if e = os.Remove(path); e != nil {
					t.Fatal(e)
				}
			}
			if handled, e := repair(t, f); e != nil || !handled {
				t.Fatalf("old evidence was readmitted: handled=%v err=%v", handled, e)
			}
		})
		for _, test := range []struct{ outcome, mutation string }{{"accepted", "missing value"}, {"accepted", "empty value"}, {"accepted", "missing admission ref"}, {"schema_invalid", "missing admission ref"}, {"accepted", "empty admission ref"}, {"schema_invalid", "empty admission ref"}, {"accepted", "unknown closed attempt"}, {"accepted", "missing captured index"}, {"accepted", "running logged attempt"}, {"accepted", "unreadable attempt"}, {"accepted", "undecodable attempt"}} {
			t.Run(family+" refuses "+test.outcome+" "+test.mutation, func(t *testing.T) {
				f := makeFixture(t, family, test.outcome, test.mutation)
				producer, e := runLogProducerFor(f.writer, f.reader, f.dir)
				if e != nil {
					t.Fatal(e)
				}
				seq := producer.state.LastSequence
				if _, e = repair(t, f); e == nil {
					t.Fatal("unclosed or missing captured data accepted")
				}
				producer, e = runLogProducerFor(f.writer, f.reader, f.dir)
				if e != nil {
					t.Fatal(e)
				}
				if producer.state.LastSequence != seq || producer.state.AssignmentExecution.Assignments[0].Status != "running" {
					t.Fatal("refused repair changed recorded state")
				}
			})
		}
	}
}
