package run

import (
	"errors"
	"slices"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/store"
)

type semanticAnswersRecordedBindingV8 struct{}

func semanticAnswersOperationDescription() OperationDescription {
	return OperationDescription{ID: "semantic-question-answers", StageRef: "framing", StepRef: "framing_questions", Kind: StepKindOperator, Operator: semanticAnswersRecordedBindingV8{}}
}

func (semanticAnswersRecordedBindingV8) locateOperator(reader *store.Store, state State, log ReducedRunLog) (operatorPosition, error) {
	position, err := recordedOperatorPosition(log, "framing", "framing_questions")
	if err != nil || position.Interaction.Answer == nil {
		return position, err
	}
	if len(position.Interaction.Actions) != 1 || position.Interaction.Actions[0] != "continue" && position.Interaction.Actions[0] != "stop" {
		return position, errors.New("Questions accepted action is unavailable")
	}
	if _, present := publishedOperatorOutput(position, operatorOutputSlot{ArtifactType: semanticQuestionPresentationV1}); !present {
		return position, errors.New("Questions answer lacks its published presentation")
	}
	position.ResultType, position.FinishOutcome = semanticQuestionOutcomeV1, "completed"
	position.OutputTypes = []string{deliberate.SemanticAnswerPacketV1Schema, semanticQuestionOutcomeV1}
	_, outcomePublished := publishedOperatorOutput(position, operatorOutputSlot{ArtifactType: semanticQuestionOutcomeV1})
	if position.Interaction.Actions[0] == "stop" {
		position.FinishOutcome = "stopped"
	}
	if position.Interaction.Actions[0] == "stop" || outcomePublished {
		position.OutputTypes = []string{semanticQuestionOutcomeV1}
	}
	return position, nil
}

func (semanticAnswersRecordedBindingV8) prepareOperatorOutputs(reader *store.Store, state State, log ReducedRunLog, position operatorPosition, slots []operatorOutputSlot) ([]ArtifactRef, []wavePreparedBlob, error) {
	if len(slots) != 1 || slots[0].Occurrence != 0 {
		return nil, nil, errors.New("Questions answers require their singleton publication slot")
	}
	presentation, found := publishedOperatorOutput(position, operatorOutputSlot{ArtifactType: semanticQuestionPresentationV1})
	if !found {
		return nil, nil, errors.New("Questions answer lacks its published presentation")
	}
	action, ok := position.Interaction.Actions[0].(string)
	if !ok {
		return nil, nil, errors.New("Questions accepted action is unavailable")
	}
	var output any
	switch slots[0].ArtifactType {
	case deliberate.SemanticAnswerPacketV1Schema:
		if action != "continue" {
			return nil, nil, errors.New("Questions packet lacks its admitted substantive answers")
		}
		cue, err := readJSON[semanticQuestionAcceptedCueV1](reader, *position.Interaction.Answer)
		if err != nil {
			return nil, nil, err
		}
		facts, err := readJSON[semanticQuestionPresentationWireV1](reader, presentation)
		if err != nil {
			return nil, nil, err
		}
		output = deliberate.SemanticAnswerPacketV1{PacketSchema: deliberate.SemanticAnswerPacketV1Schema, QuestionnaireRef: facts.QuestionnaireRef, PresentedQuestionRefs: slices.Clone(facts.PresentedQuestionRefs), Answers: slices.Clone(cue.Response.Answers)}
	case semanticQuestionOutcomeV1:
		result, refs := "stopped", []ArtifactRef{}
		if action == "continue" {
			packet, present := publishedOperatorOutput(position, operatorOutputSlot{ArtifactType: deliberate.SemanticAnswerPacketV1Schema})
			if !present {
				return nil, nil, errors.New("answered Questions lacks its published packet")
			}
			result, refs = "answered", []ArtifactRef{{deliberate.SemanticAnswerPacketV1Schema, packet}}
		}
		output = semanticQuestionOutcomeWireV1{semanticQuestionOutcomeV1, position.InteractionID, *position.Interaction.Answer, presentation, action, refs, result}
	default:
		return nil, nil, errors.New("Questions answers lack their requested domain output")
	}
	blob, err := prepareWaveJSON(output)
	return []ArtifactRef{{slots[0].ArtifactType, blob.Ref}}, []wavePreparedBlob{blob}, err
}
