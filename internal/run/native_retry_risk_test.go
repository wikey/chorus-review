package run

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/responsecontract"
	"github.com/wikey/chorus-review/internal/store"
	productschema "github.com/wikey/chorus-review/schemas"
)

func TestScopedRecoveryRiskProjection057(t *testing.T) {
	request, wave, owner, priorWave, priorOwner := parallelFixtureRef(100), parallelFixtureRef(101), parallelFixtureRef(102), parallelFixtureRef(103), parallelFixtureRef(104)
	state := newReducedRunLog()
	state.RunID, state.Status, state.RunRevision, state.NextInteractionNumber, state.LastSequence = "run", "running", 1, 1, 9
	stage := "review"
	state.Steps[stage] = ReducedLogStep{Stage: stage, Status: "open", Started: true}
	state.AssignmentExecution.Waves = []AssignmentWaveState{{WaveRef: "wave-1", ArtifactRef: wave, Status: "complete"}}
	state.Waves["wave-1"] = ReducedLogWave{Step: stage, Status: "complete"}
	state.AssignmentExecution.Assignments = []AssignmentState{{AssignmentRef: "assignment-000001", AssignmentArtifactRef: owner, Status: "unresolved"}}
	state.AssignmentWaves[owner] = wave
	state.Calls = []ReducedLogCall{{Step: stage, Target: "target", Role: "reviewer", Request: request, Assignment: owner, Wave: wave, CompatibleTargets: []string{"target"}}}
	add := func(id string, seq int, outcome string, assignment, family store.ContentRef) {
		start := attemptResultBinding{StartSHA256: strings.Repeat("b", 64), Sequence: seq, Attempt: id, Step: stage, Target: "target", Request: request, Assignment: assignment, Wave: family}
		state.Attempts[id] = ReducedLogAttempt{Step: stage, Target: "target", Status: "complete", Outcome: outcome, Request: &request, Assignment: assignment, Wave: family, ClosedSequence: seq + 1, start: &start, native: &nativeAttemptEntry{sequence: seq, nonce: strings.Repeat("a", 32), assessment: inference.LaunchAssessment{RecipeID: "fixture", Support: inference.LaunchSupportScoped}}}
	}
	add("current", 8, "schema_invalid", owner, wave)
	add("earlier", 6, "accepted", priorOwner, priorWave)
	risks, digest, err := nativeRetryRiskSnapshot(state)
	if err != nil || len(risks) != 2 || risks[0].Attempt != "earlier" || risks[0].Outcome != "accepted" || risks[1].Observation != "possibly_active" {
		t.Fatalf("wrong ordered native risks: %+v %v", risks, err)
	}
	entry := func(schema, risk string) store.RunLogEntryV2 {
		facts := map[string]any{"interaction_id": "interaction-000001", "revision": 2, "presentation": "recovery", "recovery_schema": schema, "brief_output_index": 0, "failures": []recoveryFailureLinkV1{{AssignmentIndex: 0, AttemptSequence: 9, Reason: "invalid"}}}
		if risk != "" {
			facts["native_risk_digest"] = risk
		}
		wire, e := json.Marshal(facts)
		if e != nil {
			t.Fatal(e)
		}
		row, e := store.NewRunLogEntryV2(10, time.Unix(10, 0), "interaction_requested", &stage, &stage, []store.ContentRef{parallelFixtureRef(105), wave}, wire, "")
		if e != nil {
			t.Fatal(e)
		}
		return row
	}
	shown := cloneReducedLog(state)
	if err := shown.applyEntry(entry(scopedRecoveryInteractionSchema, digest)); err != nil {
		t.Fatal(err)
	}
	view := shown.Interactions["interaction-000001"].Recovery
	if view == nil || view.NativeRiskDigest != digest || !reflect.DeepEqual(view.NativeRisks, risks) || recoveryResponseContract(view) != scopedAssignmentRecoveryResponse {
		t.Fatalf("wrong typed presentation: %+v", view)
	}
	preview, err := scopedRecoveryPresentation(state, stage, stage, "interaction-000001", wave, []recoveryFailureLinkV1{{AssignmentIndex: 0, AttemptSequence: 9, Reason: "invalid"}})
	if err != nil || !reflect.DeepEqual(preview, view) {
		t.Fatalf("preview and recorded disclosure disagree: %+v %v", preview, err)
	}
	facts := scopedAssignmentRecoveryFactsV2{assignmentRecoveryFactsV1: assignmentRecoveryFactsV1{FactsSchema: scopedAssignmentRecoveryFacts, InteractionRef: view.InteractionID, WaveRef: "wave-1", Unresolved: []assignmentRecoveryAssignmentFactsV1{{AssignmentID: "assignment-000001", AssignmentRef: owner, Reason: "invalid", SourceAttemptRefs: []store.ContentRef{}, CurrentTargetRef: "target", CompatibleTargetRefs: []string{"target"}, AvailableActions: []string{"retry_same_target"}}}, AvailableActions: []string{"retry_same_target"}, StopAvailable: true}, NativeRisks: risks, MayOverlap: true, MayIncurCost: true}
	wire, err := json.Marshal(facts)
	if err != nil {
		t.Fatal(err)
	}
	schema, err := productschema.Read("assignment-recovery-facts-v2.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := responsecontract.Validate(schema, wire); err != nil {
		t.Fatal(err)
	}
	if err := checkScopedRecoveryRisk(shown, view); err != nil {
		t.Fatal(err)
	}
	changed := cloneReducedLog(shown)
	a := changed.Attempts["earlier"]
	binding, ok := nativeScopeBinding(changed.RunID, a)
	if !ok {
		t.Fatal("missing fixture binding")
	}
	a.nativeScope = &nativeScopedObservation{Binding: binding, NonGroup: "unknown", Trigger: "controller_eof", SampleNS: 7}
	changed.Attempts["earlier"] = a
	if err := checkScopedRecoveryRisk(changed, view); err == nil {
		t.Fatal("new observation left old resolve disclosure current")
	}
	if got := shown.Interactions["interaction-000001"].Recovery.NativeRisks; !reflect.DeepEqual(got, risks) {
		t.Fatal("new observation rewrote historical disclosed risk")
	}
	_, current, err := nativeRetryRiskSnapshot(changed)
	if err != nil {
		t.Fatal(err)
	}
	invalidates := func(digest string) store.RunLogEntryV2 {
		raw, e := json.Marshal(map[string]any{"interaction_id": "interaction-000001", "revision": 2, "current_risk_digest": digest})
		if e != nil {
			t.Fatal(e)
		}
		entry, e := store.NewRunLogEntryV2(12, time.Unix(12, 0), "interaction_invalidated", &stage, &stage, []store.ContentRef{}, raw, "")
		if e != nil {
			t.Fatal(e)
		}
		return entry
	}
	copy := cloneReducedLog(shown)
	if err := copy.applyEntry(invalidates(digest)); err == nil || copy.PendingInteraction == nil {
		t.Fatal("unchanged risk invalidated the current scope")
	}
	copy = cloneReducedLog(changed)
	if err := copy.applyEntry(invalidates(current)); err != nil {
		t.Fatal(err)
	}
	old := copy.Interactions["interaction-000001"]
	if copy.PendingInteraction != nil || old.Open || old.Answer != nil || copy.NextInteractionNumber != 2 || copy.AssignmentExecution.Assignments[0].Status != "unresolved" {
		t.Fatal("invalidation wrote an answer or changed the failed member")
	}
	freshView, err := scopedRecoveryPresentation(copy, stage, stage, "interaction-000002", wave, []recoveryFailureLinkV1{{AssignmentIndex: 0, AttemptSequence: 9, Reason: "invalid"}})
	if err != nil || freshView == nil || freshView.NativeRiskDigest != current || freshView.Revision != 3 {
		t.Fatalf("fresh disclosure unavailable: %+v %v", freshView, err)
	}
	retryWave, replacement := parallelFixtureRef(106), parallelFixtureRef(107)
	acceptedRetry := acceptedScopedRetry{Wave: retryWave, Members: []scopedRetryMember{{AssignmentIndex: 0, Replacement: replacement}}}
	answer := func(selection any) store.RunLogEntryV2 {
		facts := map[string]any{"interaction_id": "interaction-000001", "revision": 2, "actions": []string{"resolve_assignments"}, "answer_input_index": 0, "supply_failure_indexes": []int{}, "commit_capture_ref_index": 1}
		if selection != nil {
			facts["scoped_retry"] = selection
		}
		wire, e := json.Marshal(facts)
		if e != nil {
			t.Fatal(e)
		}
		row, e := store.NewRunLogEntryV2(12, time.Unix(12, 0), "interaction_answered", &stage, &stage, []store.ContentRef{parallelFixtureRef(108), parallelFixtureRef(109)}, wire, "")
		if e != nil {
			t.Fatal(e)
		}
		return row
	}
	saved := cloneReducedLog(shown)
	if err := saved.applyEntry(answer(acceptedRetry)); err != nil {
		t.Fatal(err)
	}
	accepted := saved.Interactions["interaction-000001"]
	if !scopedRetrySelects(accepted, retryWave, view.Failures[0], replacement) || scopedRetrySelects(accepted, wave, view.Failures[0], replacement) || scopedRetrySelects(accepted, retryWave, view.Failures[0], owner) {
		t.Fatalf("selection gained a different wave or member: %+v", accepted.ScopedRetry)
	}
	previous := saved.AssignmentExecution.Assignments[0]
	previous.Status, previous.SupersededBy = "superseded", stringPtr("assignment-000002")
	saved.AssignmentExecution.Assignments[0] = previous
	saved.AssignmentExecution.Assignments = append(saved.AssignmentExecution.Assignments, AssignmentState{AssignmentRef: "assignment-000002", AssignmentArtifactRef: replacement, Status: "authorized"})
	saved.AssignmentWaves[replacement] = retryWave
	plan := &ParallelCallPlanV1{Mode: "recovery", InteractionRef: stringPtr("interaction-000001"), AssignmentWaveRef: retryWave, Batches: []ParallelCallBatchV1{{Calls: []ParallelPlannedCallV1{{AssignmentRef: replacement}}}}}
	gate, err := newScopedRetryGate(saved, stage, retryWave, plan)
	if err != nil || gate == nil {
		t.Fatalf("recorded scoped retry plan did not bind: %v", err)
	}
	prepared := preparedNativeAttemptStart{stage: stage, step: stage, wave: retryWave, assignment: replacement, target: "target"}
	assessment := saved.Attempts["current"].native.assessment
	if err := gate.checkEntry(saved, prepared, assessment); err != nil {
		t.Fatal(err)
	}
	superseded := cloneReducedLog(saved)
	superseded.Interactions["interaction-000002"] = ReducedLogInteraction{Recovery: view, Requested: &recordedInteractionRequest{Step: stage, Sequence: 13}}
	if _, err := gate.checkRisk(superseded); err == nil {
		t.Fatal("newer recovery left an old choice current")
	}
	wrongMember := cloneReducedLog(saved)
	wrongMember.AssignmentExecution.Assignments[1].Status = "unresolved"
	if err := gate.checkEntry(wrongMember, prepared, assessment); err == nil {
		t.Fatal("already resolved replacement acquired entry")
	}
	if err := gate.checkEntry(saved, prepared, inference.LaunchAssessment{RecipeID: "other", Support: inference.LaunchSupportScoped}); err == nil {
		t.Fatal("recipe drift gained entry")
	}
	forged := *plan
	forged.Batches = []ParallelCallBatchV1{{Calls: []ParallelPlannedCallV1{{AssignmentRef: owner}}}}
	if _, err := newScopedRetryGate(saved, stage, retryWave, &forged); err == nil {
		t.Fatal("different plan gained exact retry authority")
	}
	afterEntry := cloneReducedLog(saved)
	attempt := saved.Attempts["current"]
	start := *attempt.start
	start.Sequence, start.Attempt, start.Assignment, start.Wave = 13, "replacement", replacement, retryWave
	native := *attempt.native
	native.sequence = start.Sequence
	attempt.start, attempt.native, attempt.Assignment, attempt.Wave, attempt.Status, attempt.Outcome, attempt.ClosedSequence = &start, &native, replacement, retryWave, "running", "", 0
	afterEntry.Attempts[start.Attempt] = attempt
	if _, err := gate.checkRisk(afterEntry); err == nil {
		t.Fatal("persisted possible start was treated as a live peer")
	}
	gate.supervised[start.Attempt] = start.Sequence
	if _, err := gate.checkRisk(afterEntry); err != nil {
		t.Fatalf("same writer's supervised member changed another live retry's disclosure: %v", err)
	}
	if err := gate.checkEntry(afterEntry, prepared, assessment); err == nil {
		t.Fatal("supervised member was eligible to enter twice")
	}
	attempt.Status, attempt.Outcome = "complete", "process_failed"
	afterEntry.Attempts[start.Attempt] = attempt
	if _, err := gate.checkRisk(afterEntry); err == nil {
		t.Fatal("settled uncertainty did not invalidate the scope")
	}
	for _, tc := range []struct {
		name      string
		state     ReducedRunLog
		selection any
	}{
		{"stale disclosure", changed, acceptedRetry},
		{"missing selection", shown, nil},
		{"replayed wave", shown, acceptedScopedRetry{Wave: wave, Members: acceptedRetry.Members}},
		{"invented assignment", shown, acceptedScopedRetry{Wave: retryWave, Members: []scopedRetryMember{{AssignmentIndex: 1, Replacement: replacement}}}},
		{"missing assignment position", shown, map[string]any{"wave": retryWave, "members": []map[string]any{{"replacement": replacement}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			candidate := cloneReducedLog(tc.state)
			if err := candidate.applyEntry(answer(tc.selection)); err == nil || !candidate.Interactions["interaction-000001"].Open {
				t.Fatalf("invalid selection changed pending authority: %v", err)
			}
		})
	}
	for _, tc := range []struct {
		name, schema, risk string
		noNative, allowed  bool
	}{
		{"wrong digest", scopedRecoveryInteractionSchema, parallelFixtureRef(70).BlobRef, false, false},
		{"missing digest", scopedRecoveryInteractionSchema, "", false, false},
		{"empty native risk", scopedRecoveryInteractionSchema, digest, true, false},
		{"legacy with scoped fields", sharedRecoveryInteractionSchemaV1, digest, false, false},
		{"exact legacy", sharedRecoveryInteractionSchemaV1, "", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			candidate := cloneReducedLog(state)
			if tc.noNative {
				for id, a := range candidate.Attempts {
					a.native = nil
					candidate.Attempts[id] = a
				}
			}
			err := candidate.applyEntry(entry(tc.schema, tc.risk))
			if (err == nil) != tc.allowed {
				t.Fatalf("wrong recorded risk outcome: %v", err)
			}
			if !tc.allowed && (candidate.PendingInteraction != nil || len(candidate.Interactions) != 0) {
				t.Fatal("refused disclosure changed current interaction")
			}
		})
	}
}
