package run

import (
	"errors"
	"github.com/wikey/chorus-review/internal/store"
)

const framingOutputV2 = "chorus-review.framing-output.v2"

type framingOutputWireV2 struct {
	Schema           string            `json:"output_schema"`
	FramingInputRef  store.ContentRef  `json:"framing_input_ref"`
	SelectionRef     store.ContentRef  `json:"selection_ref"`
	ConfigurationRef store.ContentRef  `json:"configuration_ref"`
	FramingStrategy  string            `json:"framing_strategy"`
	PortfolioRef     *store.ContentRef `json:"portfolio_ref,omitempty"`
}

// publishedStepOutput locates an already published output by artifact type.
// Existing log-selected refs win; missing effects are appended, never
// recomputed over a published one.
func publishedStepOutput(step *StepState, artifactType string) (store.ContentRef, bool) {
	for _, out := range step.Outputs {
		if out.ArtifactType == artifactType {
			return out.Content, true
		}
	}
	return store.ContentRef{}, false
}

// completeAcceptedProblemPortfolioV8 prepares only missing domain outputs from the admitted value.
// The shared Operator owns publication and closure. Existing selected refs win.
func completeAcceptedProblemPortfolioV8(reader *store.Store, state State, log ReducedRunLog, position operatorPosition, slots []operatorOutputSlot) ([]ArtifactRef, []wavePreparedBlob, error) {
	value, action, err := readAdmittedProblemPortfolioV8(reader, position)
	if err != nil {
		return nil, nil, err
	}
	blobs := []wavePreparedBlob{}
	prepare := func(value any) (store.ContentRef, error) {
		blob, err := prepareWaveJSON(value)
		if err == nil {
			blobs = append(blobs, blob)
		}
		return blob.Ref, err
	}
	portfolio, present := publishedStepOutput(stepByRef(&state, "framing_portfolio"), problemPortfolioArtifactV1)
	outputs := make([]ArtifactRef, 0, len(slots))
	for _, slot := range slots {
		if slot.Occurrence != 0 {
			return nil, nil, errors.New("Problem authoring lacks a repeated output slot")
		}
		kind := slot.ArtifactType
		var ref store.ContentRef
		switch kind {
		case problemPortfolioArtifactV1:
			if action == "stop" || value.ProblemPortfolio == nil {
				return nil, nil, errors.New("stopped Problem authoring has no portfolio")
			}
			ref, err = prepare(*value.ProblemPortfolio)
			portfolio, present = ref, err == nil
		case framingOutputV2:
			if !present {
				return nil, nil, errors.New("Problem output lacks its selected portfolio")
			}
			output := framingOutputWireV2{Schema: framingOutputV2, FramingInputRef: value.FramingInputRef, SelectionRef: value.SelectionRef, ConfigurationRef: value.ConfigurationRef, FramingStrategy: value.FramingStrategy, PortfolioRef: &portfolio}
			ref, err = prepare(output)
		case problemPortfolioOutcomeV1:
			if action != "stop" {
				return nil, nil, errors.New("Problem Stop output lacks its admitted Stop")
			}
			ref, err = prepare(problemPortfolioStopWireV1{problemPortfolioOutcomeV1, "stop", "stopped", value.OriginRoot, *position.Interaction.Answer, []store.ContentRef{}})
		default:
			return nil, nil, errors.New("Problem authoring lacks its requested output")
		}
		if err != nil {
			return nil, nil, err
		}
		outputs = append(outputs, ArtifactRef{kind, ref})
	}
	return outputs, blobs, nil
}
