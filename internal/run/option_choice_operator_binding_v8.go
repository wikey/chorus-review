package run

import (
	"encoding/json"
	"errors"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/store"
)

type optionChoiceRecordedBindingV8 struct{ CrossScored bool }

func optionChoiceOperationDescription() OperationDescription {
	return OperationDescription{ID: "option-choice", StageRef: "options", StepRef: "option_choice", Kind: StepKindOperator, Operator: optionChoiceRecordedBindingV8{}}
}

func optionChoiceOutputTypesV8(log ReducedRunLog) (brief, outcome string) {
	if log.CapturedGraphIdentity == RunChosenAnswersGraphIdentityV1 {
		return deliberate.ImplementationBriefV4, optionChoiceOutcomeV4
	}
	return deliberate.ImplementationBriefV3, optionChoiceOutcomeV3
}

func readAdmittedOptionChoiceV8(reader *store.Store, position operatorPosition, briefType string) (optionChoiceAcceptedAnswerV8, string, error) {
	value, err := readJSON[optionChoiceAcceptedAnswerV8](reader, *position.Interaction.Answer)
	if err != nil {
		return value, "", err
	}
	var response struct {
		Action string `json:"action"`
	}
	if err = json.Unmarshal(value.Response, &response); err != nil {
		return value, "", err
	}
	if len(position.Interaction.Actions) != 1 || position.Interaction.Actions[0] != response.Action {
		return value, "", errors.New("Options choice differs from its recorded admitted action")
	}
	if response.Action == "select" {
		if _, present := publishedOperatorOutput(position, operatorOutputSlot{ArtifactType: briefType}); !present && value.AdmittedUnits == nil {
			return value, "", errors.New("accepted Options choice lacks its normalized selections")
		}
	}
	return value, response.Action, nil
}

func (optionChoiceRecordedBindingV8) locateOperator(reader *store.Store, state State, log ReducedRunLog) (operatorPosition, error) {
	position, err := recordedOperatorPosition(log, "options", "option_choice")
	if err != nil || position.Interaction.Answer == nil {
		return position, err
	}
	briefType, outcomeType := optionChoiceOutputTypesV8(log)
	_, action, err := readAdmittedOptionChoiceV8(reader, position, briefType)
	if err != nil {
		return position, err
	}
	position.PublishTogether = true
	position.OutputTypes = []string{briefType, outcomeType}
	position.ResultType, position.FinishOutcome = outcomeType, "completed"
	if action == "stop" {
		position.OutputTypes = []string{outcomeType}
		position.FinishOutcome = "stopped"
	}
	return position, nil
}

func (optionChoiceRecordedBindingV8) prepareOperatorOutputs(reader *store.Store, state State, log ReducedRunLog, position operatorPosition, slots []operatorOutputSlot) ([]ArtifactRef, []wavePreparedBlob, error) {
	return completeAcceptedOptionChoiceV8(reader, state, log, position, slots)
}
