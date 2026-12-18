package run

import (
	"encoding/json"
	"errors"
	"slices"

	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

func originalWaveDecision(owner AssignmentV1, decision AssignmentDecisionV1) bool {
	return owner.TargetPolicySource == "approved_downstream_pin" && owner.PredecessorAssignmentRef == nil && decision.Source == "profile_policy" && decision.Action == "dispatch_profile_target" && decision.PredecessorAssignmentRef == nil && decision.AnswerRef == nil && decision.OperatorInputRef == nil
}

// Copied mode/interaction headers are not permission. Current admitted rows,
// decisions, accepted interactions and their publication addresses provide joins.
func resolveCapturedWaveRecovery(reader *store.Store, log ReducedRunLog, description OperationDescription, position wavePosition, member waveMemberPosition, work waveCallV8, decision AssignmentDecisionV1) (*stageRecoveryAuthority, error) {
	fail := func(message string) (*stageRecoveryAuthority, error) { return nil, errors.New(message) }
	waveIndex := -1
	for index, row := range log.AssignmentExecution.Waves {
		if row.ArtifactRef == position.WaveRef {
			if waveIndex != -1 || row.Status != "authorized" || row.WaveRef != position.Wave.WaveRef {
				return fail("captured wave lost its unique current admitted row")
			}
			waveIndex = index
		}
	}
	if waveIndex == -1 || position.Plan == nil || position.PlanRef.BlobRef == "" || position.Plan.AssignmentWaveRef != position.WaveRef || position.Plan.CallFamilyRef != position.Wave.WaveRef || position.Plan.StageRef != description.StageRef || !slices.Contains(position.Wave.AssignmentRefs, member.Row.AssignmentArtifactRef) {
		return fail("captured wave lacks its actual row, plan or member association")
	}
	if work.Review != nil {
		actualRecovery := false
		if position.Plan.InteractionRef != nil {
			interaction, exists := log.Interactions[*position.Plan.InteractionRef]
			actualRecovery = exists && interaction.Recovery != nil && !interaction.Open && interaction.Answer != nil && interaction.Capture != nil
		}
		if !actualRecovery {
			return resolveCapturedReviewAuthorityV8(reader, log, description, position, member, work, decision)
		}
	}
	if originalWaveDecision(member.Owner, decision) {
		return nil, nil
	}
	if decision.Source != "operator_cue" || member.Owner.TargetPolicySource != "recovery_pin" || decision.AnswerRef == nil || decision.OperatorInputRef == nil || *decision.AnswerRef != *decision.OperatorInputRef || member.Owner.ApprovedDownstreamPinRef == nil || *member.Owner.ApprovedDownstreamPinRef != *decision.AnswerRef || decision.PredecessorAssignmentRef == nil || member.Owner.PredecessorAssignmentRef == nil || decision.Action != "retry_same_target" && decision.Action != "dispatch_target" {
		return fail("captured recovery member lacks its current decision and predecessor operands")
	}
	interactionID := ""
	var accepted ReducedLogInteraction
	for id, interaction := range log.Interactions {
		if interaction.Open || interaction.Answer == nil || *interaction.Answer != *decision.AnswerRef || interaction.Recovery == nil || interaction.Capture == nil {
			continue
		}
		if interactionID != "" {
			return fail("captured recovery answer belongs to multiple accepted interactions")
		}
		interactionID, accepted = id, interaction
	}
	if interactionID == "" || accepted.Recovery.InteractionID != interactionID {
		return fail("captured recovery member lacks its unique actual accepted interaction")
	}
	found := false
	priorID := ""
	for _, failure := range accepted.Recovery.Failures {
		if failure.Assignment != *decision.PredecessorAssignmentRef {
			continue
		}
		if found || failure.AssignmentIndex < 0 || failure.AssignmentIndex >= len(log.AssignmentExecution.Assignments) || failure.Step != description.StepRef || !containsString(failure.Actions, "retry") {
			return fail("captured recovery predecessor has no unique advertised recorded position")
		}
		prior := log.AssignmentExecution.Assignments[failure.AssignmentIndex]
		if prior.AssignmentArtifactRef != failure.Assignment || prior.AssignmentRef != *member.Owner.PredecessorAssignmentRef || prior.Status != "superseded" || prior.SupersededBy == nil || *prior.SupersededBy != member.Owner.AssignmentRef {
			return fail("captured recovery member lost its current supersession link")
		}
		if accepted.Recovery.RecoverySchema == scopedRecoveryInteractionSchema {
			if decision.Action != "retry_same_target" || work.call.Target.TargetRef != failure.Target || !scopedRetrySelects(accepted, position.WaveRef, failure, member.Row.AssignmentArtifactRef) {
				return fail("scoped recovery dispatch is not one exact admitted retry")
			}
		} else if description.StepRef == "review" && description.StageRef == "review" {
			if err := validateAcceptedReviewRecoveryChoice(reader, stateFromReducedRunLogV2(log), accepted, interactionID, failure, member.Owner, decision.Action, work.call.Target.TargetRef); err != nil {
				return nil, err
			}
		} else if decision.Action == "retry_same_target" && work.call.Target.TargetRef != failure.Target || decision.Action == "dispatch_target" && (work.call.Target.TargetRef == failure.Target || !containsString(failure.CompatibleTargets, work.call.Target.TargetRef)) {
			return fail("captured recovery target differs from its admitted member choice")
		}
		origin, err := readJSON[AssignmentWaveV1](reader, accepted.Recovery.Wave)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(origin.AssignmentRefs, failure.Assignment) || framingWaveStatusV8(stateFromReducedRunLogV2(log), accepted.Recovery.Wave) != "complete" || log.Waves[origin.WaveRef].Status != "complete" || log.Waves[origin.WaveRef].Step != description.StepRef {
			return fail("captured recovery predecessor lost its actual originating settled wave")
		}
		priorID, found = prior.AssignmentRef, true
	}
	if !found {
		return fail("captured recovery member is outside its accepted unresolved set")
	}
	if err := acceptedRecoveryPublicationJoins(reader, log, description, position, member, work.requestRef, waveIndex, accepted); err != nil {
		return nil, err
	}
	return &stageRecoveryAuthority{InteractionRef: interactionID, Action: decision.Action, AnswerRef: *decision.AnswerRef, OperatorInputRef: *decision.OperatorInputRef, PredecessorAssignmentRef: *decision.PredecessorAssignmentRef, PredecessorAssignmentID: priorID, TargetChanged: decision.Action == "dispatch_target"}, nil
}

func acceptedRecoveryPublicationJoins(reader *store.Store, log ReducedRunLog, description OperationDescription, position wavePosition, member waveMemberPosition, requestRef store.ContentRef, waveIndex int, accepted ReducedLogInteraction) error {
	if accepted.Capture == nil {
		return errors.New("accepted recovery lacks its admitted capture coordinate")
	}
	return acceptedPreparedPublicationJoins(reader, log, description, position, member, requestRef, waveIndex, *accepted.Capture)
}

func acceptedPreparedPublicationJoins(reader *store.Store, log ReducedRunLog, description OperationDescription, position wavePosition, member waveMemberPosition, requestRef store.ContentRef, waveIndex int, captureRef store.ContentRef) error {
	capture, err := readJSON[recoveryCommitCaptureV1](reader, captureRef)
	if err != nil {
		return err
	}
	if capture.PreDispatch == nil || position.Owner == nil || member.Row.DecisionRef == nil {
		return errors.New("captured recovery lacks admitted prepared publication addresses")
	}
	memberRow, waveRow := false, false
	required := map[ArtifactRef]bool{{AssignmentArtifactV1, member.Row.AssignmentArtifactRef}: false, {AssignmentDecisionArtifactV1, *member.Row.DecisionRef}: false, {request.ExecutorRequestSchemaV8, requestRef}: false, {AssignmentWaveArtifactV1, position.WaveRef}: false, {ParallelCallPlanArtifactV1, position.PlanRef}: false}
	for _, effect := range capture.PreDispatch {
		switch effect.Kind {
		case "assignment_recorded", "wave_recorded":
			var address struct {
				Assignment *int `json:"assignment_index"`
				Wave       *int `json:"wave_index"`
			}
			if err := json.Unmarshal(effect.Facts, &address); err != nil {
				return err
			}
			if effect.Kind == "assignment_recorded" && address.Assignment != nil && *address.Assignment >= 0 && *address.Assignment < len(log.AssignmentExecution.Assignments) {
				memberRow = memberRow || log.AssignmentExecution.Assignments[*address.Assignment].AssignmentArtifactRef == member.Row.AssignmentArtifactRef
			}
			if effect.Kind == "wave_recorded" && address.Wave != nil && *address.Wave == waveIndex {
				waveRow = true
			}
		case "step_inputs_recorded":
			var input struct {
				Step   string        `json:"step"`
				First  *int          `json:"first_index"`
				Inputs []ArtifactRef `json:"inputs"`
			}
			if err := json.Unmarshal(effect.Facts, &input); err != nil {
				return err
			}
			if input.Step != description.StepRef || input.First == nil || *input.First < 0 {
				return errors.New("captured recovery input address belongs to another owner")
			}
			for offset := range input.Inputs {
				index := *input.First + offset
				if index >= len(position.Owner.Inputs) {
					return errors.New("captured recovery publication suffix is incomplete")
				}
				// Current published values win at admitted addresses. Neither a
				// copied capture header nor its old value is readmitted here.
				current := position.Owner.Inputs[index]
				if _, needed := required[current]; needed {
					required[current] = true
				}
			}
		}
	}
	if !memberRow || !waveRow {
		return errors.New("captured recovery member or wave was not prepared by its accepted interaction")
	}
	for _, joined := range required {
		if !joined {
			return errors.New("captured recovery request/decision/plan lacks its accepted publication address")
		}
	}
	return nil
}
