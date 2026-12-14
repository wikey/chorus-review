package run

import (
	"errors"
	"fmt"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/store"
)

func (binding optionChoiceRecordedBindingV8) prepareOperatorInputs(reader *store.Store, state State, log ReducedRunLog) ([]ArtifactRef, error) {
	if owner, exists := log.Steps["option_choice"]; exists && len(owner.Inputs) < owner.ExpectedInputs && !isTornOptionChoiceStartV8(log, "option_choice", owner) {
		return nil, errors.New("Options choice lacks its admitted torn-start coordinates")
	}
	generation := stepByRef(&state, "options_generate")
	if generation == nil || generation.Status != "completed" {
		return nil, errors.New("Options choice torn start lacks its completed generation wave")
	}
	waveRef, found := publishedStepOutput(generation, optionsGenerationWaveV2)
	if !found {
		return nil, errors.New("Options choice torn start lacks its published generation wave")
	}
	wave, err := readJSON[optionsGenerationWaveWireV2](reader, waveRef)
	if err != nil {
		return nil, err
	}
	if wave.OptionsFrameRef.BlobRef == "" || wave.OptionsInputOutcomeRef.BlobRef == "" {
		return nil, errors.New("published generation wave lacks its selected frame/outcome roots")
	}
	roots := []ArtifactRef{{optionsFrameV2, wave.OptionsFrameRef}, {problemOptionsOutcomeV1, wave.OptionsInputOutcomeRef}, {optionsGenerationWaveV2, waveRef}}
	cross := binding.CrossScored
	if owner, exists := log.Steps["option_choice"]; exists && owner.ExpectedInputs == 4 {
		cross = true
	}
	if cross {
		evaluation := stepByRef(&state, "options_evaluate")
		if evaluation == nil || evaluation.Status != "completed" {
			return nil, errors.New("Options choice torn start lacks its evaluation step")
		}
		ref, present := publishedStepOutput(evaluation, optionsEvaluationWaveV2)
		if !present {
			return nil, errors.New("Options choice torn start lacks its published evaluation wave")
		}
		roots = append(roots, ArtifactRef{optionsEvaluationWaveV2, ref})
	}
	return roots, nil
}

func (binding optionChoiceRecordedBindingV8) prepareOperatorPresentation(reader *store.Store, state State, log ReducedRunLog, description OperationDescription) (preparedOperatorPresentation, error) {
	fail := func(err error) (preparedOperatorPresentation, error) { return preparedOperatorPresentation{}, err }
	resolution, err := operatorPresentationResolution(reader, state, description)
	if err != nil {
		return fail(err)
	}
	var inputs []ArtifactRef
	owner, exists := log.Steps["option_choice"]
	if !exists || !owner.Started || len(owner.Inputs) < owner.ExpectedInputs {
		inputs, err = binding.prepareOperatorInputs(reader, state, log)
		if err != nil {
			return fail(err)
		}
	}
	selected, err := readSelectedOptionsFrameV8(reader, log, state, resolution)
	if err != nil {
		return fail(err)
	}
	facts, err := selectedOptionChoiceOffersV8(reader, log, state, resolution, selected, binding.CrossScored)
	if err != nil {
		return fail(err)
	}
	if exists && owner.Status != "open" && owner.Status != "pending" {
		return fail(errors.New("Options choice lacks complete running input roots"))
	}
	var display store.ContentRef
	for _, prompt := range resolution.PromptBindings {
		if prompt.PromptKind == catalog.PromptKindOptionChoiceDisplay {
			display = prompt.Content
			break
		}
	}
	if display.BlobRef == "" {
		return fail(errors.New("Options choice display was not captured"))
	}
	if prompt, err := reader.ReadBlob(display); err != nil || len(prompt) == 0 {
		return fail(errors.New("Options choice display bytes are unavailable"))
	}
	response, _, err := capturedForwardSchema(reader, resolution, "option-choice-response-v3")
	if err != nil {
		return fail(err)
	}
	facts.InteractionRef = fmt.Sprintf("interaction-%06d", state.Run.NextInteractionNumber)
	facts.ResponseSchema, facts.DisplayPrompt = response, display
	blob, err := prepareWaveJSON(facts)
	if err != nil {
		return fail(err)
	}
	return preparedOperatorPresentation{InteractionID: facts.InteractionRef, Inputs: inputs, Blobs: []wavePreparedBlob{blob}, Brief: blob.Ref}, nil
}
