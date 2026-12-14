package run

import (
	"errors"
	"fmt"

	"github.com/wikey/chorus-review/internal/store"
)

func missingPreparedWaveEffects(reader *store.Store, dir string, description OperationDescription, log ReducedRunLog) ([]recoveryCommitFactV1, error) {
	return missingPreparedWaveEffectsAtPrefix(reader, dir, description, log, nil)
}

func missingPreparedWaveEffectsAtPrefix(reader *store.Store, dir string, description OperationDescription, log ReducedRunLog, prefix *AdmittedRunLogV2) ([]recoveryCommitFactV1, error) {
	if prefix != nil && prefix.FirstUnreadable != nil {
		return nil, prefix.FirstUnreadable
	}
	if hasAdmittedRecoveryCapture(log) {
		include := func(step string) bool { return step == description.StepRef }
		var missing []recoveryCommitFactV1
		var err error
		if prefix == nil {
			missing, err = projectMissingRecoveryCommitEffects(reader, dir, include)
		} else {
			missing, err = projectMissingCapturedEffects(reader, *prefix, include, false)
		}
		if err != nil || len(missing) != 0 {
			return missing, err
		}
	}
	if binding, ok := description.Wave.(wavePreparedEffectsBinding); ok {
		return binding.projectPreparedWaveEffects(reader, dir, prefix)
	}
	return nil, nil
}

// Locators read admitted values. They perform no publication or progression.
func locateStagePosition(run waveRun, description OperationDescription, log ReducedRunLog) (stagePosition, StageOutcomeKind, error) {
	state := stateFromReducedRunLogV2(log)
	switch description.Kind {
	case StepKindOperator:
		var position operatorPosition
		var err error
		if binding, ok := description.Operator.(operatorOccurrenceRecordedBinding); ok {
			position, err = binding.locateOperatorOccurrence(run.reader, state, log, description.Occurrence)
		} else {
			position, err = description.Operator.locateOperator(run.reader, state, log)
		}
		return stagePosition{Operator: &position}, 0, err
	case StepKindTerminal:
		position, err := description.Terminal.locateTerminal(run.reader, state, log)
		return stagePosition{Terminal: &position}, 0, err
	case StepKindWave:
		missing, err := missingPreparedWaveEffects(run.reader, run.runDir, description, log)
		if err != nil {
			return stagePosition{}, 0, err
		}
		if len(missing) == 0 && run.cue == nil && log.PendingAttemptArtifact != "" {
			if run.graph == nil {
				return stagePosition{}, StageProgress, nil
			}
			attempt, recorded := log.Attempts[log.PendingAttemptArtifact]
			if !recorded {
				return stagePosition{}, 0, fmt.Errorf("pending attempt %s lacks its recorded owning step", log.PendingAttemptArtifact)
			}
			return stagePosition{}, 0, fmt.Errorf("step %s attempt %s holds captured artifacts without its recorded association", attempt.Step, log.PendingAttemptArtifact)
		}
		position := wavePosition{Owner: stepByRef(&state, description.StepRef), MissingAcceptedEffects: missing}
		if len(missing) == 0 {
			if binding, ok := description.Wave.(waveOccurrenceRecordedBinding); ok {
				position, err = binding.locateWaveOccurrence(run.reader, state, log, description.Occurrence)
			} else {
				position, err = description.Wave.locateWave(run.reader, state, log)
			}
		} else if state.PendingInteraction != nil {
			position.PendingID = state.PendingInteraction.InteractionRef
			pending := log.Interactions[position.PendingID]
			position.Pending = &pending
		}
		if err == nil && len(missing) == 0 {
			err = validateSelectedCapturedPlanWire(run.reader, position)
		}
		if err == nil && len(missing) == 0 {
			err = projectWaveNonEntryCoordinates(run.reader, log, description, &position)
		}
		return stagePosition{Wave: &position}, 0, err
	default:
		return stagePosition{}, 0, errors.New("stage locator lacks its closed kind")
	}
}

func hasAdmittedRecoveryCapture(log ReducedRunLog) bool {
	for _, interaction := range log.Interactions {
		if interaction.Answer != nil && interaction.Capture != nil {
			return true
		}
	}
	return false
}

func locateGraphOperation(run waveRun, log ReducedRunLog) (stageGraphPosition, error) {
	if log.Status == "terminal" {
		return selectGraphOperation(*run.graph, log)
	}
	var prefix *AdmittedRunLogV2
	for _, description := range run.graph.Operations {
		if description.Kind != StepKindWave {
			continue
		}
		_, prepared := description.Wave.(wavePreparedEffectsBinding)
		if prefix == nil && (hasAdmittedRecoveryCapture(log) || prepared) {
			admitted, err := ReadReducedRunLogV2(run.reader, run.runDir)
			if err != nil {
				return stageGraphPosition{}, err
			}
			if admitted.FirstUnreadable != nil {
				return stageGraphPosition{}, admitted.FirstUnreadable
			}
			prefix = &admitted
		}
		missing, err := missingPreparedWaveEffectsAtPrefix(run.reader, run.runDir, description, log, prefix)
		if err != nil {
			return stageGraphPosition{}, err
		}
		if len(missing) != 0 {
			return stageGraphPosition{Operation: description}, nil
		}
	}
	return selectGraphOperation(*run.graph, log)
}

func applyStageStart(run *waveRun, description OperationDescription) (bool, error) {
	if description.StartInputs == nil {
		return false, errors.New("graph start lacks its typed input builder")
	}
	producer, err := runLogProducerFor(run.writer, run.reader, run.runDir)
	if err != nil {
		return false, err
	}
	log := producer.state
	state := stateFromReducedRunLogV2(log)
	owner, exists := log.Steps[description.StepRef]
	if exists && (owner.Stage != description.StageRef || owner.Status != "pending" && owner.Status != "open" || len(owner.Attempts) != 0 || len(owner.Outputs) != 0) {
		return false, errors.New("graph start lacks its actual unattempted child")
	}
	for _, attempt := range log.Attempts {
		if attempt.Step == description.StepRef {
			return false, errors.New("graph child has an admitted attempt")
		}
	}
	for _, call := range log.Calls {
		if call.Step == description.StepRef {
			return false, errors.New("graph child has an admitted call")
		}
	}
	inputs, err := description.StartInputs.prepareStageInputs(run.reader, state, log)
	if err != nil {
		return false, err
	}
	if len(inputs) == 0 || exists && (owner.ExpectedInputs != len(inputs) || len(owner.Inputs) > len(inputs)) {
		return false, errors.New("graph start differs from its actual required input boundary")
	}
	for _, input := range inputs[len(owner.Inputs):] {
		if input.ArtifactType == "" || input.Content.BlobRef == "" {
			return false, errors.New("graph start lacks its required selected input")
		}
	}
	if !exists {
		if description.PlanBeforeStart {
			planned := StepState{StepRef: description.StepRef, StageRef: description.StageRef, Status: "pending", Inputs: inputs, Attempts: []ArtifactRef{}, Outputs: []ArtifactRef{}, Diagnostics: []ArtifactRef{}}
			if err := emitPlannedStepRunLogV2(run.writer, run.reader, run.runDir, run.service.now()(), planned); err != nil {
				return false, err
			}
		}
		return true, ensureStageStartedRunLogV2(run.writer, run.reader, run.runDir, run.service.now()(), description.StageRef, description.StepRef, inputs...)
	}
	if len(owner.Inputs) < len(inputs) {
		if err := emitAddedStepInputsRunLogV2(run.writer, run.reader, run.runDir, run.service.now()(), description.StageRef, description.StepRef, len(owner.Inputs), inputs[len(owner.Inputs):]); err != nil {
			return false, err
		}
	}
	if !owner.Started {
		if err := ensureStageStartedRunLogV2(run.writer, run.reader, run.runDir, run.service.now()(), description.StageRef, description.StepRef, inputs...); err != nil {
			return false, err
		}
	}
	return true, nil
}
