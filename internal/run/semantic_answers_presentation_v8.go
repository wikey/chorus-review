package run

import (
	"errors"
	"fmt"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/store"
)

func (semanticAnswersRecordedBindingV8) prepareOperatorPresentation(reader *store.Store, state State, log ReducedRunLog, description OperationDescription) (preparedOperatorPresentation, error) {
	fail := func(err error) (preparedOperatorPresentation, error) { return preparedOperatorPresentation{}, err }
	resolution, err := operatorPresentationResolution(reader, state, description)
	if err != nil {
		return fail(err)
	}
	step := stepByRef(&state, "framing_questions")
	if step == nil || step.Status != "running" {
		return fail(errors.New("Questions presentation lacks its open current step"))
	}
	ref, found := publishedStepOutput(step, semanticQuestionPresentationV1)
	if !found {
		return fail(errors.New("Questions answers lack their published domain context"))
	}
	facts, err := readJSON[semanticQuestionPresentationWireV1](reader, ref)
	if err != nil {
		return fail(err)
	}
	if len(facts.PresentedQuestionRefs) == 0 {
		return fail(errors.New("Questions answer presentation lacks its positive presented set"))
	}
	var shape store.ContentRef
	for _, binding := range resolution.DeliberationBinding {
		if binding.ArtifactType == "chorus-review.framing-text-answers-v1.schema" {
			shape = binding.Content
			break
		}
	}
	if shape.BlobRef == "" {
		return fail(errors.New("captured framing-text-answers-v1 schema is missing"))
	}
	var display store.ContentRef
	for _, prompt := range resolution.PromptBindings {
		if prompt.PromptKind == catalog.PromptKindFramingQuestionsDisplay {
			display = prompt.Content
			break
		}
	}
	if display.BlobRef == "" {
		return fail(errors.New("positive Questions lacks its captured display prompt"))
	}
	id := fmt.Sprintf("interaction-%06d", state.Run.NextInteractionNumber)
	brief := semanticQuestionBriefV1{Schema: framingQuestionsBriefTypeV1, InteractionRef: id, StageRef: "framing", StepRef: "framing_questions", Family: "framing_questions", Actions: []string{"continue", "stop"}, DisplayPrompt: display, ResponseSchema: shape, Facts: facts}
	blob, err := prepareWaveJSON(brief)
	if err != nil {
		return fail(err)
	}
	return preparedOperatorPresentation{InteractionID: id, Blobs: []wavePreparedBlob{blob}, Brief: blob.Ref}, nil
}
