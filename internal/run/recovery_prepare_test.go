package run

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestPureRecoveryPreparationRefusesChangedRecordedRevision(t *testing.T) {
	assertCommonRecoveryPreparationRefusal(t, false)
}

func TestPrepareRecoveryAnswerRefusesExtraActionWithoutDurableEffects(t *testing.T) {
	assertCommonRecoveryPreparationRefusal(t, true)
}

func assertCommonRecoveryPreparationRefusal(t *testing.T, extra bool) {
	t.Helper()
	f := setupMixedRecoveryFixture(t)
	admitted, err := ReadReducedRunLogV2(f.reader, f.run)
	if err != nil || admitted.FirstUnreadable != nil {
		t.Fatal(err)
	}
	state := stateFromReducedRunLogV2(admitted.State)
	description := rawBallotOperationDescription()
	position, err := description.Wave.locateWave(f.reader, state, admitted.State)
	if err != nil || position.Pending == nil || position.Pending.Recovery == nil {
		t.Fatal("native pending coordinates", err)
	}
	response := assignmentRecoveryResponseV1{ResponseSchema: fixtureRecoveryResponseSchema(t, *position.Pending), Action: "stop"}
	if extra {
		response.Action = "resolve_assignments"
		for _, failure := range position.Pending.Recovery.Failures {
			response.AssignmentActions = append(response.AssignmentActions, assignmentRecoveryActionV1{AssignmentRef: failure.Assignment, Action: "retry_same_target"})
		}
		response.AssignmentActions = append(response.AssignmentActions, assignmentRecoveryActionV1{AssignmentRef: position.Pending.Recovery.Failures[0].Assignment, Action: "invented_action"})
	} else {
		state.Run.Revision++
	}
	answer, err := json.Marshal(map[string]any{"cue_schema": "chorus-review.cue-response.v2", "interaction_ref": f.interaction, "response": response})
	if err != nil {
		t.Fatal(err)
	}
	before := waveManagedSnapshot(t, f.run)
	if _, err := prepareWaveRecoveryAnswer(f.reader, description, state, position, waveCueInput{InteractionID: f.interaction, Answer: answer, Response: response}, Service{}.now()()); err == nil {
		t.Fatal("common pure preparation admitted stale revision or extra action")
	}
	if !reflect.DeepEqual(before, waveManagedSnapshot(t, f.run)) {
		t.Fatal("refused whole-answer preparation changed managed operands")
	}
}
