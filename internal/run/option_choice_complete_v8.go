package run

import (
	"errors"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/store"
)

// projectChosenAnswersBriefUnitsV4 combines already admitted decisions, using
// final portfolio positions independently of compact wave positions.
func projectChosenAnswersBriefUnitsV4(value problemOptionsAcceptedAnswerV8, optionsAnswer store.ContentRef, open []deliberate.BriefOptionUnitV3, choiceAnswer *store.ContentRef) ([]deliberate.BriefOptionUnitV4, error) {
	if value.ProblemPortfolio == nil {
		return nil, errors.New("implementation brief lacks the admitted final portfolio")
	}
	byProblem := make(map[string]deliberate.BriefOptionUnitV4, len(open)+len(value.ChosenAnswers))
	for _, answer := range value.ChosenAnswers {
		ref := answer.Problem.ProblemRef
		byProblem[ref] = deliberate.BriefOptionUnitV4{UnitRef: ref, WorkFrame: deliberate.ProblemOptionsInputV1{Problem: answer.Problem, Guidance: []deliberate.ProblemGuidanceSelection{}}, Solution: answer.Solution, Origin: deliberate.BriefOptionOriginV4{BriefOptionOriginV3: deliberate.BriefOptionOriginV3{Kind: "chosen"}, OptionsInputAnswerRef: &optionsAnswer}}
	}
	for _, unit := range open {
		if _, exists := byProblem[unit.UnitRef]; exists {
			return nil, errors.New("implementation brief has two recorded decisions for one Problem")
		}
		if unit.Origin.Kind == "authored" {
			unit.Origin.ChoiceAnswerRef = choiceAnswer
		}
		byProblem[unit.UnitRef] = deliberate.BriefOptionUnitV4{UnitRef: unit.UnitRef, FrameContentRef: &unit.FrameContentRef, WorkFrame: unit.WorkFrame, Solution: unit.Solution, Origin: deliberate.BriefOptionOriginV4{BriefOptionOriginV3: unit.Origin}}
	}
	out := make([]deliberate.BriefOptionUnitV4, 0, len(byProblem))
	for _, problem := range value.ProblemPortfolio.Problems {
		if problem.Disposition != "build" {
			continue
		}
		unit, ok := byProblem[problem.ProblemRef]
		if !ok {
			return nil, errors.New("implementation brief lacks a recorded decision for a final build Problem")
		}
		out = append(out, unit)
		delete(byProblem, problem.ProblemRef)
	}
	if len(byProblem) != 0 || len(out) == 0 {
		return nil, errors.New("implementation brief decision roster differs from the final build portfolio")
	}
	return out, nil
}

// completeAcceptedOptionChoiceV8 prepares only missing domain outputs from the
// admitted value. The shared Operator owns publication and closure.
func completeAcceptedOptionChoiceV8(reader *store.Store, state State, log ReducedRunLog, position operatorPosition, slots []operatorOutputSlot) ([]ArtifactRef, []wavePreparedBlob, error) {
	briefType, outcomeType := optionChoiceOutputTypesV8(log)
	value, action, err := readAdmittedOptionChoiceV8(reader, position, briefType)
	if err != nil {
		return nil, nil, err
	}
	if action == "select" && briefType != deliberate.ImplementationBriefV4 {
		return nil, nil, errUnsupportedLegacyBrief
	}
	brief, _ := publishedOperatorOutput(position, operatorOutputSlot{ArtifactType: briefType})
	blobs := []wavePreparedBlob{}
	outputs := make([]ArtifactRef, 0, len(slots))
	for _, slot := range slots {
		if slot.Occurrence != 0 {
			return nil, nil, errors.New("Options choice lacks a repeated output slot")
		}
		var output any
		switch slot.ArtifactType {
		case deliberate.ImplementationBriefV4:
			if action != "select" || briefType != deliberate.ImplementationBriefV4 {
				return nil, nil, errors.New("Options brief lacks its admitted selections")
			}
			frame, err := readJSON[optionsFrameWireV2](reader, value.OptionsFrameRef)
			if err != nil {
				return nil, nil, err
			}
			input, err := readJSON[problemOptionsAcceptedAnswerV8](reader, frame.AcceptedAnswerRef)
			if err != nil {
				return nil, nil, err
			}
			units, err := projectChosenAnswersBriefUnitsV4(input, frame.AcceptedAnswerRef, value.AdmittedUnits, position.Interaction.Answer)
			if err != nil {
				return nil, nil, err
			}
			output = deliberate.BuildImplementationBriefV4(state.Run.RunID, value.OptionsFrameRef, value.OptionsInputOutcomeRef, &value.PresentationRef, position.Interaction.Answer, units)
		case outcomeType:
			outcome := interactionOutcomeV2{Schema: outcomeType, InteractionRef: value.InteractionRef, AnswerRef: *position.Interaction.Answer, Action: action, ResultRefs: []ArtifactRef{}, Result: "selected"}
			if action == "stop" {
				outcome.Result = "stopped"
			} else {
				if brief.BlobRef == "" {
					return nil, nil, errors.New("Options choice outcome lacks its selected brief")
				}
				outcome.ResultRefs = append(outcome.ResultRefs, ArtifactRef{briefType, brief})
			}
			output = outcome
		default:
			return nil, nil, errors.New("Options choice lacks its requested domain output")
		}
		blob, err := prepareWaveJSON(output)
		if err != nil {
			return nil, nil, err
		}
		blobs = append(blobs, blob)
		outputs = append(outputs, ArtifactRef{slot.ArtifactType, blob.Ref})
		if slot.ArtifactType == briefType {
			brief = blob.Ref
		}
	}
	return outputs, blobs, nil
}
