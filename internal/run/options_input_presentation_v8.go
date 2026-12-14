package run

import (
	"errors"
	"fmt"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/store"
)

func (optionsInputRecordedBindingV8) prepareOperatorInputs(reader *store.Store, state State, log ReducedRunLog) ([]ArtifactRef, error) {
	_, ref, err := readOptionsCompletedFramingV8(reader, log, state)
	if err != nil {
		return nil, err
	}
	return []ArtifactRef{{framingOutputV2, ref}}, nil
}

func (binding optionsInputRecordedBindingV8) prepareOperatorPresentation(reader *store.Store, state State, log ReducedRunLog, description OperationDescription) (preparedOperatorPresentation, error) {
	fail := func(err error) (preparedOperatorPresentation, error) { return preparedOperatorPresentation{}, err }
	resolution, err := operatorPresentationResolution(reader, state, description)
	if err != nil {
		return fail(err)
	}
	if resolution.EffectiveProfile.OptionsMaxParallelCalls == nil {
		return fail(errors.New("Options input is disabled"))
	}
	output, outputRef, err := readOptionsCompletedFramingV8(reader, log, state)
	if err != nil {
		return fail(err)
	}
	var inputs []ArtifactRef
	owner, exists := log.Steps["options_input"]
	if !exists || !owner.Started || len(owner.Inputs) == 0 {
		inputs = []ArtifactRef{{framingOutputV2, outputRef}}
	}
	if exists && owner.Status != "open" && owner.Status != "pending" {
		return fail(errors.New("Options input has no open step"))
	}
	origin, originRoot, presentedWork, err := optionsFramingOriginV8(state, output)
	if err != nil {
		return fail(err)
	}
	views, err := presentProblemOriginViewsV8(reader, state, resolution, origin, originRoot)
	if err != nil {
		return fail(err)
	}
	var display store.ContentRef
	for _, prompt := range resolution.PromptBindings {
		if prompt.PromptKind == catalog.PromptKindOptionsInputDisplay {
			display = prompt.Content
		}
	}
	if display.BlobRef == "" {
		return fail(errors.New("Options input display was not captured"))
	}
	schemaName := "problem-options-input-response-v1"
	var notice *chosenAnswersNoticeV1
	if log.CapturedGraphIdentity == RunChosenAnswersGraphIdentityV1 {
		schemaName = "problem-options-input-response-v2"
		notice = &chosenAnswersNoticeV1{
			SettledProblem: "Submitting a chosen answer settles that Problem. Only open Problems enter Options.",
			AllBound:       "Submitting chosen answers for all build Problems publishes the implementation brief directly.",
		}
	}
	response, _, err := capturedForwardSchema(reader, resolution, schemaName)
	if err != nil {
		return fail(err)
	}
	id := fmt.Sprintf("interaction-%06d", state.Run.NextInteractionNumber)
	brief := problemOptionsInputBriefWireV1{Schema: problemOptionsInputBriefV1, InteractionRef: id, StageRef: "options", StepRef: "options_input", Family: "options_input", Origin: origin, OriginRoot: originRoot, FramingOutputRef: outputRef, PresentedWorkRef: presentedWork, QuestionContext: views.QuestionContext, PresentedFindings: views.PresentedFindings, Contributions: views.Contributions, Actions: []string{"authorize_selected_refinement", "authorize_complete_options_input", "stop"}, DisplayPrompt: display, ResponseSchema: response, ChosenAnswers: notice}
	blob, err := prepareWaveJSON(brief)
	if err != nil {
		return fail(err)
	}
	return preparedOperatorPresentation{InteractionID: id, Inputs: inputs, Blobs: []wavePreparedBlob{blob}, Brief: blob.Ref}, nil
}
