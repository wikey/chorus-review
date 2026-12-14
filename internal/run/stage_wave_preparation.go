package run

import (
	"errors"
	"fmt"

	"github.com/wikey/chorus-review/internal/request"
)

func commitCapturedWaveInputSuffix(run *waveRun, description OperationDescription, position wavePosition, state *State, prepared preparedCapturedWaveInputs) error {
	step := stepByRef(state, description.StepRef)
	if step == nil || position.Wave == nil || position.WaveStatus != "authorized" || state.PendingInteraction != nil || prepared.BaseInputCount < 0 || prepared.BaseInputCount > len(step.Inputs) || len(position.Members) != len(position.Wave.AssignmentRefs) {
		return errors.New("captured input suffix lacks its actual original position")
	}
	for index, member := range position.Members {
		if member.Row.AssignmentArtifactRef != position.Wave.AssignmentRefs[index] || member.Owner.StepRef != description.StepRef || (member.Row.Status != "authorized" && member.Row.Status != "running") || member.Row.DecisionRef == nil || len(member.Row.AttemptRefs) != 0 || len(member.Attempts) != 0 || member.Row.SelectedValueRef != nil || member.Row.OperatorResponseRef != nil || member.Row.SupersededBy != nil {
			return errors.New("captured input suffix has a started or conflicting original member")
		}
		decision, err := readJSON[AssignmentDecisionV1](run.reader, *member.Row.DecisionRef)
		if err != nil {
			return err
		}
		if decision.AssignmentRef != member.Row.AssignmentArtifactRef || !originalWaveDecision(member.Owner, decision) {
			return errors.New("captured input suffix lost its original decision")
		}
	}
	consumed := len(step.Inputs) - prepared.BaseInputCount
	if consumed > len(prepared.Inputs) {
		return errors.New("captured input suffix exceeds its original input positions")
	}
	for _, blob := range prepared.Blobs {
		ref, err := run.reader.PutBlob(blob.Wire)
		if err != nil {
			return err
		}
		if ref != blob.Ref {
			return errors.New("prepared captured input changed its address")
		}
	}
	return emitAddedStepInputsRunLogV2(run.writer, run.reader, run.runDir, run.service.now()(), description.StageRef, description.StepRef, len(step.Inputs), prepared.Inputs[consumed:])
}

// Only genuinely missing initial construction is completed here. A captured
// request always follows the ordinary hydration path.
func completeInitialWavePreparation(run *waveRun, description OperationDescription, position wavePosition, state *State) error {
	if position.WaveRef.BlobRef == "" && position.Wave == nil {
		return prepareInitialWave(run, description, state, position)
	}
	if position.Wave == nil || position.WaveStatus != "authorized" || len(position.Members) != len(position.Wave.AssignmentRefs) || state.PendingInteraction != nil {
		return errors.New("missing wave preparation lacks its admitted original wave")
	}
	if captured, ok := description.Wave.(waveCapturedInitialBinding); ok {
		producer, err := runLogProducerFor(run.writer, run.reader, run.runDir)
		if err != nil {
			return err
		}
		prepared, err := captured.prepareCapturedInitialWave(run.reader, *state, producer.state, position)
		if err != nil {
			return err
		}
		return commitCapturedWaveInputSuffix(run, description, position, state, prepared)
	}
	binding, ok := description.Wave.(waveInitialBinding)
	if !ok {
		return errors.New("missing wave preparation lacks its typed constructor")
	}
	for index, member := range position.Members {
		if member.Row.Status != "authorized" || len(member.Attempts) != 0 || len(member.Row.AttemptRefs) != 0 || member.Call != nil || member.Row.DecisionRef == nil || member.Row.OperatorResponseRef != nil || member.Row.SelectedValueRef != nil || member.Row.AssignmentArtifactRef != position.Wave.AssignmentRefs[index] {
			return errors.New("missing initial preparation has a started or conflicting member")
		}
	}
	recipe, err := binding.initialWave(run.reader, *state)
	if err != nil {
		return err
	}
	step := stepByRef(state, description.StepRef)
	if step == nil || recipe.BaseInputCount > len(step.Inputs) || len(recipe.Members) != len(position.Members) {
		return errors.New("missing initial preparation differs from its captured roster or input boundary")
	}
	for index, member := range position.Members {
		if member.Owner.RoleID != recipe.Members[index].Role || member.Row.DecisionRef == nil {
			return errors.New("missing initial preparation changed recorded member order")
		}
		decision, err := readJSON[AssignmentDecisionV1](run.reader, *member.Row.DecisionRef)
		if err != nil {
			return err
		}
		if decision.AssignmentRef != member.Row.AssignmentArtifactRef || !originalWaveDecision(member.Owner, decision) {
			return errors.New("missing initial preparation lacks original admitted decisions")
		}
	}
	inputs := []ArtifactRef{}
	planned := []parallelCallInput{}
	for index, member := range position.Members {
		var number int
		if _, err := fmt.Sscanf(member.Owner.AssignmentRef, "assignment-%06d", &number); err != nil || number < 1 || fmt.Sprintf("assignment-%06d", number) != member.Owner.AssignmentRef {
			return errors.New("missing initial preparation lacks an exact assignment number")
		}
		work := waveCallV8{}
		if member.Request.BlobRef != "" {
			values, ok := description.Wave.(waveValueBinding)
			if !ok {
				return errors.New("captured initial member lacks typed hydration")
			}
			work, err = values.hydrateWaveMember(run.reader, *state, position, member)
		} else {
			work, err = recipe.Members[index].Build(number, member.Row.DecisionRef)
		}
		if err != nil {
			return err
		}
		if work.call.AssignmentRef != member.Row.AssignmentArtifactRef || work.call.DecisionRef != *member.Row.DecisionRef || work.call.TaskRef != member.Owner.TaskRef || work.call.Role != member.Owner.RoleID {
			return errors.New("missing initial request differs from admitted assignment and decision")
		}
		inputs = append(inputs, ArtifactRef{AssignmentArtifactV1, member.Row.AssignmentArtifactRef}, ArtifactRef{AssignmentDecisionArtifactV1, *member.Row.DecisionRef}, ArtifactRef{request.ExecutorRequestSchemaV8, work.requestRef})
		planned = append(planned, parallelCallInput{TaskRef: work.call.TaskRef, AssignmentRef: work.call.AssignmentRef, PrefixKey: recipe.Members[index].PrefixKey})
	}
	inputs = append(inputs, ArtifactRef{AssignmentWaveArtifactV1, position.WaveRef})
	plan, err := buildParallelCallPlan(parallelPlanInput{StageRef: description.StageRef, CallFamilyRef: position.Wave.WaveRef, Mode: recipe.Mode, ConfiguredMaxParallelCalls: recipe.Capacity, AssignmentWaveRef: position.WaveRef}, planned)
	if err != nil || plan == nil {
		return errors.New("missing initial preparation lacks its captured capacity partition")
	}
	planBlob, err := prepareWaveJSON(plan)
	if err != nil {
		return err
	}
	inputs = append(inputs, ArtifactRef{ParallelCallPlanArtifactV1, planBlob.Ref})
	consumed := len(step.Inputs) - recipe.BaseInputCount
	if consumed > len(inputs) {
		return errors.New("initial preparation has extra recorded inputs")
	}
	for index, recorded := range step.Inputs[recipe.BaseInputCount:] {
		if recorded != inputs[index] {
			return errors.New("initial preparation differs from its already recorded input prefix")
		}
	}
	if _, err := run.reader.PutBlob(planBlob.Wire); err != nil {
		return err
	}
	return emitAddedStepInputsRunLogV2(run.writer, run.reader, run.runDir, run.service.now()(), description.StageRef, description.StepRef, len(step.Inputs), inputs[consumed:])
}
