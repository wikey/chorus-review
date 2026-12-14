package run

import (
	"errors"
	"slices"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/store"
)

type builtinStageInputsV8 struct {
	StepRef     string
	CrossScored bool
}

func (binding builtinStageInputsV8) prepareStageInputs(reader *store.Store, state State, log ReducedRunLog) ([]ArtifactRef, error) {
	current, exists := log.Steps[binding.StepRef]
	if exists && current.ExpectedInputs > 0 && len(current.Inputs) >= current.ExpectedInputs {
		return slices.Clone(current.Inputs), nil
	}
	closed := func(step, stage string) (ReducedLogStep, error) {
		owner, exists := log.Steps[step]
		if !exists || owner.Stage != stage || owner.Status != "closed" || owner.Outcome != "completed" || owner.Result == nil {
			return owner, errors.New("graph input lacks its actual completed predecessor")
		}
		for _, output := range owner.Outputs {
			if output.Content == *owner.Result {
				return owner, nil
			}
		}
		return owner, errors.New("graph predecessor result lacks its actual publication")
	}
	output := func(owner ReducedLogStep, kind string) (ArtifactRef, error) {
		for _, item := range owner.Outputs {
			if item.ArtifactType == kind {
				return item, nil
			}
		}
		return ArtifactRef{}, errors.New("graph predecessor lacks published " + kind)
	}
	var inputs []ArtifactRef
	switch binding.StepRef {
	case "framing_input":
		// The factual completion path closes review_completion with the
		// completion record; the historical approval path closes review with
		// the approved record. The published predecessor names the basis; the
		// captured graph identity already selected the flow.
		if _, present := log.Steps[reviewCompletionStepRef]; present {
			owner, err := closed(reviewCompletionStepRef, "review")
			if err != nil {
				return nil, err
			}
			completionRef, err := output(owner, ReviewCompletionArtifactV1)
			if err != nil || completionRef.Content != *owner.Result {
				return nil, errors.Join(errors.New("Framing start lacks its actual Review completion"), err)
			}
			record, _, err := readCurrentCompletedReviewV8(reader, state, completionRef.Content)
			if err != nil {
				return nil, err
			}
			return []ArtifactRef{completionRef, {ReviewCandidateArtifactV1, record.FinalCandidateRef}}, nil
		}
		owner, err := closed("review", "review")
		if err != nil {
			return nil, err
		}
		recordRef, err := output(owner, "chorus-review.review-record.v2")
		if err != nil || recordRef.Content != *owner.Result {
			return nil, errors.Join(errors.New("Framing start lacks its actual Review result"), err)
		}
		record, _, err := readCurrentApprovedReviewV8(reader, log, recordRef.Content)
		if err != nil {
			return nil, err
		}
		return []ArtifactRef{recordRef, {ReviewCandidateArtifactV1, record.FinalCandidateRef}}, nil
	case "framing_ballots":
		owner, err := closed("framing_input", "framing")
		if err != nil {
			return nil, err
		}
		selected, err := output(owner, deliberate.FramingInputSchemaV2)
		if err != nil {
			return nil, err
		}
		inputs = []ArtifactRef{selected, {framingInputFamilyV8.ResultType, *owner.Result}}
	case "framing_questions":
		owner, err := closed("framing_ballots", "framing")
		if err != nil {
			return nil, err
		}
		return framingQuestionsInputsV8(reader, *stepByRef(&state, "framing_ballots"), *owner.Result)
	case "framing_counsel":
		resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
		if err != nil {
			return nil, err
		}
		if resolution.EffectiveProfile.QuestionMaxImmediate == nil {
			return nil, errors.New("Counsel graph input lacks captured Questions policy")
		}
		if *resolution.EffectiveProfile.QuestionMaxImmediate == 0 {
			owner, err := closed("framing_ballots", "framing")
			if err != nil {
				return nil, err
			}
			if _, exists := log.Steps["framing_questions"]; exists {
				return nil, errors.New("disabled Questions has a contradictory recorded owner")
			}
			root, err := output(owner, rawBallotWaveV2Type)
			if err != nil || root.Content != *owner.Result {
				return nil, errors.Join(errors.New("disabled Counsel lacks its actual raw-ballot result"), err)
			}
			return []ArtifactRef{root}, nil
		}
		owner, err := closed("framing_questions", "framing")
		if err != nil {
			return nil, err
		}
		context, err := output(owner, semanticQuestionPresentationV1)
		if err != nil {
			return nil, err
		}
		inputs = []ArtifactRef{context}
		if context.Content != *owner.Result {
			outcome, err := output(owner, semanticQuestionOutcomeV1)
			if err != nil || outcome.Content != *owner.Result {
				return nil, errors.Join(errors.New("answered Counsel lacks its actual Questions outcome"), err)
			}
			packet, err := output(owner, deliberate.SemanticAnswerPacketV1Schema)
			if err != nil {
				return nil, err
			}
			value, err := readJSON[semanticQuestionOutcomeWireV1](reader, outcome.Content)
			if err != nil {
				return nil, err
			}
			if value.PresentationRef != context.Content || len(value.ResultRefs) != 1 || value.ResultRefs[0] != packet {
				return nil, errors.New("Counsel handoff reader links differ from their actual published Questions outcome")
			}
			answered := false
			for _, interaction := range log.Interactions {
				answered = answered || interaction.Presentation == "framing_questions" && interaction.Answer != nil && !interaction.Open && len(interaction.Actions) == 1 && interaction.Actions[0] == "continue"
			}
			if !answered {
				return nil, errors.New("Counsel packet lacks its current admitted answer")
			}
			inputs = append(inputs, packet)
		}
	case "framing_portfolio":
		owner, err := closed("framing_counsel", "framing")
		if err != nil {
			return nil, err
		}
		wave, err := readJSON[counselWaveResultV8](reader, *owner.Result)
		if err != nil {
			return nil, err
		}
		return counselPortfolioInputsV8(stepByRef(&state, "framing_counsel"), wave, *owner.Result)
	case "options_input":
		if _, err := closed("framing_portfolio", "framing"); err != nil {
			return nil, err
		}
		return (optionsInputRecordedBindingV8{}).prepareOperatorInputs(reader, state, log)
	case "options_generate", "options_evaluate":
		owner, err := closed("options_input", "options")
		if err != nil {
			return nil, err
		}
		first := len(current.Inputs)
		inputs = make([]ArtifactRef, 3)
		for i, kind := range []string{optionsFrameV2, problemOptionsOutcomeV1} {
			if i < first {
				continue
			}
			inputs[i], err = output(owner, kind)
			if err != nil {
				return nil, err
			}
		}
		if first < 3 {
			for _, root := range owner.Inputs {
				if root.ArtifactType == "chorus-review.cue-response.v2" {
					inputs[2] = root
					break
				}
			}
			if inputs[2].Content.BlobRef == "" {
				return nil, errors.New("Options graph input lacks its admitted answer")
			}
		}
		if binding.StepRef == "options_evaluate" {
			generation, err := closed("options_generate", "options")
			if err != nil {
				return nil, err
			}
			root, err := output(generation, optionsGenerationWaveV2)
			if err != nil {
				return nil, err
			}
			inputs = append(inputs, root)
		}
	case "option_choice":
		if _, err := closed("options_generate", "options"); err != nil {
			return nil, err
		}
		return (optionChoiceRecordedBindingV8{CrossScored: binding.CrossScored}).prepareOperatorInputs(reader, state, log)
	case "implementation_report":
		if len(current.Inputs) != 0 {
			return current.Inputs, nil
		}
		ref, err := selectedImplementationBriefRefV8(log)
		if err != nil {
			return nil, err
		}
		inputs = []ArtifactRef{ref}
	default:
		return nil, errors.New("graph input has no typed selected predecessor")
	}
	if exists {
		if len(current.Inputs) > len(inputs) {
			return nil, errors.New("graph input prefix exceeds its selected predecessor roots")
		}
		copy(inputs, current.Inputs)
	}
	return inputs, nil
}

func isTornDisabledCounselStartV8(reader *store.Store, log ReducedRunLog, stepRef string, step ReducedLogStep) (bool, error) {
	if stepRef != "framing_counsel" || step.Stage != "framing" || step.Status != "open" || !step.Started || step.ExpectedInputs != 1 || len(step.Inputs) != 0 || len(step.Attempts) != 0 || len(step.Outputs) != 0 {
		return false, nil
	}
	if _, exists := log.Steps["framing_questions"]; exists {
		return false, nil
	}
	ballots, exists := log.Steps["framing_ballots"]
	if !exists || ballots.Stage != "framing" || ballots.Status != "closed" || ballots.Outcome != "completed" || ballots.Result == nil {
		return false, nil
	}
	current := false
	for _, output := range ballots.Outputs {
		current = current || output.ArtifactType == rawBallotWaveV2Type && output.Content == *ballots.Result
	}
	if !current {
		return false, nil
	}
	for _, attempt := range log.Attempts {
		if attempt.Step == stepRef {
			return false, nil
		}
	}
	for _, call := range log.Calls {
		if call.Step == stepRef {
			return false, nil
		}
	}
	state := stateFromReducedRunLogV2(log)
	if state.Configuration.Resolution.ArtifactType != ConfigurationResolutionArtifactV8 {
		return false, nil
	}
	resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
	if err != nil {
		return false, err
	}
	return resolution.EffectiveProfile.QuestionMaxImmediate != nil && *resolution.EffectiveProfile.QuestionMaxImmediate == 0, nil
}
