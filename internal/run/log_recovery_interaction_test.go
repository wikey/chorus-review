package run

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/store"
)

func TestComputedRecoveryPresentationBoundsAndAtomicFailureSet(t *testing.T) {
	ref := func(i int) store.ContentRef {
		return store.ContentRef{BlobRef: fmt.Sprintf("sha256:%064x", i+1), ByteLength: 1}
	}
	request, wave := ref(1000), ref(1001)
	state := newReducedRunLog()
	state.RunID, state.Status, state.RunRevision = "root", "running", 1
	state.NextInteractionNumber = 1
	state.Steps["review"] = ReducedLogStep{Stage: "review", Status: "open", Started: true, Inputs: []ArtifactRef{}, Outputs: []ArtifactRef{}, Attempts: []ArtifactRef{}}
	state.StepOrder = []string{"review"}
	state.AssignmentExecution.Waves = []AssignmentWaveState{{WaveRef: "wave-1", ArtifactRef: wave, Status: "complete"}}
	state.Waves["wave-1"] = ReducedLogWave{Step: "review", Status: "complete"}
	state.AssignmentExecution.Assignments = make([]AssignmentState, 0, 64)
	links := make([]recoveryFailureLinkV1, 0, 64)
	for i := 0; i < 64; i++ {
		assignment := ref(i)
		state.AssignmentExecution.Assignments = append(state.AssignmentExecution.Assignments, AssignmentState{AssignmentRef: fmt.Sprintf("assignment-%06d", i+1), AssignmentArtifactRef: assignment, Status: "unresolved", AttemptRefs: []store.ContentRef{}})
		state.AssignmentWaves[assignment] = wave
		id := fmt.Sprintf("attempt-%02d", i)
		state.Attempts[id] = ReducedLogAttempt{Step: "review", Target: "target", Status: "complete", Outcome: "accepted", Diagnostic: strings.Repeat("d", 60_000), Request: &request, Assignment: assignment, Wave: wave, ClosedSequence: 200 + i}
		state.Calls = append(state.Calls, ReducedLogCall{Step: "review", Role: fmt.Sprintf("role-%02d", i), Target: "target", Request: request, Assignment: assignment, Wave: wave, CompatibleTargets: []string{"target"}})
		links = append(links, recoveryFailureLinkV1{AssignmentIndex: i, AttemptSequence: 200 + i, Reason: "invalid"})
	}
	step, stage := "review", "review"
	makeEntry := func(sequence int, links []recoveryFailureLinkV1, refs ...store.ContentRef) store.RunLogEntryV2 {
		facts, err := json.Marshal(map[string]any{"interaction_id": "interaction-000001", "revision": 2, "presentation": "recovery", "recovery_schema": sharedRecoveryInteractionSchemaV1, "brief_output_index": 0, "failures": links})
		if err != nil {
			t.Fatal(err)
		}
		entry, err := store.NewRunLogEntryV2(sequence, time.Unix(1, 0), "interaction_requested", &step, &stage, refs, facts, "")
		if err != nil {
			t.Fatal(err)
		}
		return entry
	}
	complete := makeEntry(500, links, request, wave)
	line, err := json.Marshal(complete)
	if err != nil || len(line)+1 > store.MaxRunLogEntryBytes {
		t.Fatalf("64 role failure links exceed fixed line bound: %d err=%v", len(line)+1, err)
	}
	computed := cloneReducedLog(state)
	if err := computed.applyEntry(complete); err != nil || computed.RunRevision != 2 || len(computed.Steps["review"].Outputs) != 1 || computed.Interactions["interaction-000001"].Recovery == nil || len(computed.Interactions["interaction-000001"].Recovery.Failures) != 64 || computed.Interactions["interaction-000001"].Recovery.Failures[0].Diagnostic != strings.Repeat("d", 60_000) {
		t.Fatalf("recovery did not derive all admitted long diagnostics: %v", err)
	}
	if got := computed.Interactions["interaction-000001"].Recovery.Failures[0].Actions; !reflect.DeepEqual(got, []string{"retry", "stop"}) {
		t.Fatalf("Review failure without captured attempt advertises unsupported supply: %v", got)
	}
	interruptedState := cloneReducedLog(state)
	interruptedAttempt := interruptedState.Attempts["attempt-00"]
	interruptedAttempt.Outcome = "interrupted"
	interruptedState.Attempts["attempt-00"] = interruptedAttempt
	interruptedLinks := append([]recoveryFailureLinkV1{}, links...)
	interruptedLinks[0].Reason = "interrupted"
	interrupted := cloneReducedLog(interruptedState)
	if err := interrupted.applyEntry(makeEntry(500, interruptedLinks, request, wave)); err != nil {
		t.Fatalf("exact interrupted assignment/wave/request/closure was not projected: %v", err)
	}
	failure := interrupted.Interactions["interaction-000001"].Recovery.Failures[0]
	if failure.Assignment != interruptedState.AssignmentExecution.Assignments[0].AssignmentArtifactRef || interrupted.Interactions["interaction-000001"].Recovery.Wave != wave || failure.Target != "target" || failure.Outcome != "interrupted" || failure.AttemptSequence != 200 || !reflect.DeepEqual(failure.Actions, []string{"retry", "stop"}) {
		t.Fatalf("interrupted Review projection lost exact closure coordinates or exposed supply: %+v", failure)
	}
	answerEntry := func(action string, facts map[string]any, supplyRefs ...store.ContentRef) store.RunLogEntryV2 {
		facts["interaction_id"], facts["revision"], facts["actions"] = "interaction-000001", 2, []string{action}
		if _, has := facts["supply_failure_indexes"]; !has {
			facts["supply_failure_indexes"] = []int{}
		}
		wire, e := json.Marshal(facts)
		if e != nil {
			t.Fatal(e)
		}
		entry, e := store.NewRunLogEntryV2(501, time.Unix(2, 0), "interaction_answered", &step, &stage, append([]store.ContentRef{ref(3000)}, supplyRefs...), wire, "")
		if e != nil {
			t.Fatal(e)
		}
		return entry
	}
	for _, tc := range []struct {
		name   string
		action string
		facts  map[string]any
		refs   []store.ContentRef
	}{
		{"missing-input-index", "resolve_assignments", map[string]any{}, nil},
		{"unreferenced-supply", "resolve_assignments", map[string]any{"answer_input_index": 0, "supply_failure_indexes": []int{0}}, nil},
		{"duplicate-supply", "resolve_assignments", map[string]any{"answer_input_index": 0, "supply_failure_indexes": []int{0, 0}}, []store.ContentRef{ref(3001), ref(3002)}},
		{"nonfailure-supply", "resolve_assignments", map[string]any{"answer_input_index": 0, "supply_failure_indexes": []int{64}}, []store.ContentRef{ref(3001)}},
		{"skipped-input-index", "resolve_assignments", map[string]any{"answer_input_index": 1}, nil},
		{"unknown-action", "invented", map[string]any{"answer_input_index": 0}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			candidate := cloneReducedLog(computed)
			if e := candidate.applyEntry(answerEntry(tc.action, tc.facts, tc.refs...)); e == nil || candidate.PendingInteraction == nil || candidate.Status != "awaiting_input" {
				t.Fatalf("accepted or partially applied an invalid recovery answer: %v", e)
			}
		})
	}
	supplied := cloneReducedLog(computed)
	if err := supplied.applyEntry(answerEntry("resolve_assignments", map[string]any{"answer_input_index": 0, "supply_failure_indexes": []int{0}}, ref(3001))); err != nil || len(supplied.Interactions["interaction-000001"].Supplies) != 1 || supplied.Interactions["interaction-000001"].Supplies[0].AdmissionFactRef != ref(3001) {
		t.Fatalf("accepted supply did not retain its exact admission fact ref: %v", err)
	}
	fullIndexes := make([]int, 64)
	fullRefs := make([]store.ContentRef, 0, 65)
	for i := range fullIndexes {
		fullIndexes[i] = i
		fullRefs = append(fullRefs, ref(4000+i))
	}
	captureRef := ref(5000)
	fullRefs = append(fullRefs, captureRef)
	fullAnswer := answerEntry("resolve_assignments", map[string]any{"answer_input_index": 0, "supply_failure_indexes": fullIndexes, "commit_capture_ref_index": 65}, fullRefs...)
	fullLine, e := json.Marshal(fullAnswer)
	if e != nil || len(fullLine)+1 > store.MaxRunLogEntryBytes {
		t.Fatalf("64 accepted supplies plus one capture exceed fixed line bound: bytes=%d err=%v", len(fullLine)+1, e)
	}
	full := cloneReducedLog(computed)
	if e = full.applyEntry(fullAnswer); e != nil || len(full.Interactions["interaction-000001"].Supplies) != 64 || full.Interactions["interaction-000001"].Capture == nil || *full.Interactions["interaction-000001"].Capture != captureRef {
		t.Fatalf("64 bounded supplies lost capture authority: %v", e)
	}
	stopped := cloneReducedLog(computed)
	if err := stopped.applyEntry(answerEntry("stop", map[string]any{"answer_input_index": 0})); err != nil || stopped.Status != "failed" || stopped.PendingInteraction != nil || stopped.Steps["review"].Status != "failed" || stopped.AssignmentExecution.Assignments[63].Status != "stopped" {
		t.Fatalf("stop did not atomically close the 64-failure recovery: %v", err)
	}
	for _, tc := range []struct {
		name   string
		mutate func(*ReducedRunLog) store.RunLogEntryV2
	}{
		{"missing-one-failure", func(*ReducedRunLog) store.RunLogEntryV2 { return makeEntry(500, links[:63], request, wave) }},
		{"repeated-assignment", func(*ReducedRunLog) store.RunLogEntryV2 {
			bad := append([]recoveryFailureLinkV1{}, links...)
			bad[63] = bad[62]
			return makeEntry(500, bad, request, wave)
		}},
		{"wrong-attempt-sequence", func(*ReducedRunLog) store.RunLogEntryV2 {
			bad := append([]recoveryFailureLinkV1{}, links...)
			bad[0].AttemptSequence = 800
			return makeEntry(500, bad, request, wave)
		}},
		{"bad-reason", func(*ReducedRunLog) store.RunLogEntryV2 {
			bad := append([]recoveryFailureLinkV1{}, links...)
			bad[0].Reason = "fabricated"
			return makeEntry(500, bad, request, wave)
		}},
		{"missing-brief-index", func(*ReducedRunLog) store.RunLogEntryV2 {
			e := makeEntry(500, links, request, wave)
			delete(e.Facts, "brief_output_index")
			return e
		}},
		{"skipped-brief-index", func(*ReducedRunLog) store.RunLogEntryV2 {
			e := makeEntry(500, links, request, wave)
			e.Facts["brief_output_index"] = json.Number("1")
			return e
		}},
		{"skipped-revision", func(*ReducedRunLog) store.RunLogEntryV2 {
			e := makeEntry(500, links, request, wave)
			e.Facts["revision"] = json.Number("3")
			return e
		}},
		{"missing-wave-ref", func(*ReducedRunLog) store.RunLogEntryV2 { return makeEntry(500, links, request) }},
		{"wrong-wave-ref", func(*ReducedRunLog) store.RunLogEntryV2 { return makeEntry(500, links, request, ref(1002)) }},
		{"unsettled-wave", func(s *ReducedRunLog) store.RunLogEntryV2 {
			s.AssignmentExecution.Waves[0].Status = "authorized"
			return complete
		}},
		{"running-peer", func(s *ReducedRunLog) store.RunLogEntryV2 {
			s.Attempts["in-flight"] = ReducedLogAttempt{Step: "review", Wave: wave, Status: "running"}
			return complete
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			candidate := cloneReducedLog(state)
			e := tc.mutate(&candidate)
			if err := candidate.applyEntry(e); err == nil || candidate.RunRevision != 1 || len(candidate.Steps["review"].Outputs) != 0 || candidate.PendingInteraction != nil {
				t.Fatalf("admitted or partly applied a contradictory whole-wave recovery presentation: %v", err)
			}
		})
	}
}
