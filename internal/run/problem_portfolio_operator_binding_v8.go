package run

import (
	"encoding/json"
	"errors"

	"github.com/wikey/chorus-review/internal/store"
)

type problemPortfolioRecordedBindingV8 struct{}

func problemPortfolioOperationDescription() OperationDescription {
	return OperationDescription{ID: "problem-authoring", StageRef: "framing", StepRef: "framing_portfolio", Kind: StepKindOperator, Operator: problemPortfolioRecordedBindingV8{}}
}

func recordedOperatorPosition(log ReducedRunLog, stage, step string) (operatorPosition, error) {
	owner, exists := log.Steps[step]
	if !exists {
		if log.PendingInteraction != nil {
			return operatorPosition{}, errors.New("unstarted Operator has another pending interaction")
		}
		return operatorPosition{}, nil
	}
	position := operatorPosition{Owner: &owner}
	for id, interaction := range log.Interactions {
		if interaction.Presentation != step || interaction.Answer == nil {
			continue
		}
		if position.InteractionID != "" {
			return operatorPosition{}, errors.New("Operator has multiple admitted answers")
		}
		position.InteractionID, position.Interaction = id, interaction
	}
	if owner.Stage != stage {
		return position, errors.New("Operator lacks its current stage owner")
	}
	if position.Interaction.Answer == nil {
		if log.PendingInteraction != nil {
			id := log.PendingInteraction.InteractionRef
			pending, exists := log.Interactions[id]
			if !exists || pending.Presentation != step {
				return position, errors.New("Operator has another pending interaction")
			}
			position.InteractionID, position.Interaction, position.Pending = id, pending, true
		}
		return position, nil
	}
	if position.Interaction.Open {
		return position, errors.New("Operator lacks its closed admitted answer")
	}
	if log.PendingInteraction != nil && owner.Status != "closed" {
		return operatorPosition{}, errors.New("open admitted Operator has another pending interaction")
	}
	root := ArtifactRef{"chorus-review.cue-response.v2", *position.Interaction.Answer}
	rooted := false
	for _, input := range owner.Inputs {
		rooted = rooted || input == root
	}
	if !rooted {
		position.InputSuffix = []ArtifactRef{root}
	}
	return position, nil
}

func admittedOperatorPosition(log ReducedRunLog, stage, step string) (operatorPosition, error) {
	position, err := recordedOperatorPosition(log, stage, step)
	if err == nil && position.Interaction.Answer == nil {
		err = errors.New("Operator lacks its current admitted answer")
	}
	return position, err
}

func readAdmittedProblemPortfolioV8(reader *store.Store, position operatorPosition) (problemPortfolioAcceptedAnswerV8, string, error) {
	value, err := readJSON[problemPortfolioAcceptedAnswerV8](reader, *position.Interaction.Answer)
	if err != nil {
		return value, "", errors.Join(errors.New("accepted Problem portfolio answer is unavailable"), err)
	}
	var response struct {
		Action string `json:"action"`
	}
	if err = json.Unmarshal(value.Response, &response); err != nil {
		return value, "", errors.Join(errors.New("accepted Problem portfolio answer lacks its response action"), err)
	}
	if len(position.Interaction.Actions) != 1 || position.Interaction.Actions[0] != response.Action {
		return value, "", errors.New("Problem portfolio differs from its recorded admitted action")
	}
	if response.Action != "stop" && value.ProblemPortfolio == nil {
		return value, "", errors.New("accepted Problem portfolio answer lacks its admitted work value")
	}
	return value, response.Action, nil
}

func (problemPortfolioRecordedBindingV8) locateOperator(reader *store.Store, state State, log ReducedRunLog) (operatorPosition, error) {
	position, err := recordedOperatorPosition(log, "framing", "framing_portfolio")
	if err != nil || position.Interaction.Answer == nil {
		return position, err
	}
	value, action, err := readAdmittedProblemPortfolioV8(reader, position)
	if err != nil {
		return position, err
	}
	position.PublishTogether = true
	position.OutputTypes = []string{problemPortfolioArtifactV1, framingOutputV2}
	position.ResultType, position.FinishOutcome = framingOutputV2, "completed"
	if len(value.BuildProblemRefs) == 0 {
		position.FinishOutcome = "no_build"
	}
	if action == "stop" {
		position.OutputTypes = []string{problemPortfolioOutcomeV1}
		position.ResultType, position.FinishOutcome = problemPortfolioOutcomeV1, "stopped"
	}
	return position, nil
}

func (problemPortfolioRecordedBindingV8) prepareOperatorOutputs(reader *store.Store, state State, log ReducedRunLog, position operatorPosition, slots []operatorOutputSlot) ([]ArtifactRef, []wavePreparedBlob, error) {
	return completeAcceptedProblemPortfolioV8(reader, state, log, position, slots)
}
