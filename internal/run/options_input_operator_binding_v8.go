package run

import (
	"encoding/json"
	"errors"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/progress"
	"github.com/wikey/chorus-review/internal/store"
)

type optionsInputRecordedBindingV8 struct{}

func optionsInputOperationDescription() OperationDescription {
	return OperationDescription{ID: "options-input", StageRef: "options", StepRef: "options_input", Kind: StepKindOperator, Operator: optionsInputRecordedBindingV8{}}
}

func readAdmittedOptionsInputV8(reader *store.Store, position operatorPosition) (problemOptionsAcceptedAnswerV8, string, error) {
	value, err := readJSON[problemOptionsAcceptedAnswerV8](reader, *position.Interaction.Answer)
	if err != nil {
		return value, "", errors.Join(errors.New("accepted Options answer is unavailable"), err)
	}
	action := value.Action
	if action == "" {
		// Older captured answers record the action only in the logical response.
		var response struct {
			Action string `json:"action"`
		}
		if err = json.Unmarshal(value.Response, &response); err != nil {
			return value, "", errors.Join(errors.New("accepted Options answer lacks its response action"), err)
		}
		action = response.Action
	}
	if len(position.Interaction.Actions) != 1 || position.Interaction.Actions[0] != action {
		return value, "", errors.New("Options input differs from its recorded admitted action")
	}
	if action != "stop" && value.ProblemPortfolio == nil {
		return value, "", errors.New("accepted Options answer lacks its admitted work value")
	}
	return value, action, nil
}

func (optionsInputRecordedBindingV8) locateOperator(reader *store.Store, state State, log ReducedRunLog) (operatorPosition, error) {
	position, err := recordedOperatorPosition(log, "options", "options_input")
	if err != nil || position.Interaction.Answer == nil {
		return position, err
	}
	position.PublishTogether = true
	position.ResultType = problemOptionsOutcomeV1
	// A published direct brief determines the complete output contract. Close
	// from that recorded prefix even if its projection inputs are unavailable.
	if log.CapturedGraphIdentity == RunChosenAnswersGraphIdentityV1 {
		if _, published := publishedOperatorOutput(position, operatorOutputSlot{ArtifactType: deliberate.ImplementationBriefV4}); published {
			position.OutputTypes = []string{problemPortfolioArtifactV1, optionsFrameV2, problemOptionsOutcomeV1, deliberate.ImplementationBriefV4}
			position.FinishOutcome = "brief_ready"
			position.ClosureProgress = progress.Milestone{Kind: progress.BriefReady}
			return position, nil
		}
	}
	value, action, err := readAdmittedOptionsInputV8(reader, position)
	if err != nil {
		return position, err
	}
	position.OutputTypes = []string{problemPortfolioArtifactV1}
	for range value.Inputs {
		position.OutputTypes = append(position.OutputTypes, problemOptionsInputArtifactV1)
	}
	position.OutputTypes = append(position.OutputTypes, optionsFrameV2, problemOptionsOutcomeV1)
	position.FinishOutcome = "completed"
	if action != "stop" {
		position.InputProgress = progress.Milestone{Kind: progress.OptionsInput, Open: len(value.Inputs), Bound: len(value.ChosenAnswers)}
	}
	if len(value.Inputs) == 0 {
		position.FinishOutcome = "no_build"
		if log.CapturedGraphIdentity == RunChosenAnswersGraphIdentityV1 && len(value.ChosenAnswers) != 0 {
			position.OutputTypes = append(position.OutputTypes, deliberate.ImplementationBriefV4)
			position.FinishOutcome = "brief_ready"
			position.ClosureProgress = progress.Milestone{Kind: progress.BriefReady}
		}
	}
	if action == "stop" {
		position.OutputTypes = []string{problemOptionsOutcomeV1}
		position.FinishOutcome = "stopped"
	}
	return position, nil
}

func (optionsInputRecordedBindingV8) prepareOperatorOutputs(reader *store.Store, state State, log ReducedRunLog, position operatorPosition, slots []operatorOutputSlot) ([]ArtifactRef, []wavePreparedBlob, error) {
	return completeAcceptedOptionsInputV8(reader, state, log, position, slots)
}
