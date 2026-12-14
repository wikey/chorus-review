package run

import (
	"errors"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/store"
)

// The existing options-frame.v2 envelope carries the native authoring frame:
// one unit per submitted complete Problem input, with unit_ref naming the
// ProblemRef and content_ref the whole submitted input.
const optionsFrameV2 = "chorus-review.options-frame.v2"

type optionsFrameUnitWireV2 struct {
	UnitRef    string            `json:"unit_ref"`
	ContentRef store.ContentRef  `json:"content_ref"`
	SourceRef  *store.ContentRef `json:"source_ref,omitempty"`
	Origin     string            `json:"origin"`
	Changes    []any             `json:"changes"`
}

type optionsFrameWireV2 struct {
	Schema              string                   `json:"options_frame_schema"`
	PortfolioRef        store.ContentRef         `json:"portfolio_ref"`
	FramingOutputRef    store.ContentRef         `json:"framing_output_ref"`
	FramingInputRef     store.ContentRef         `json:"framing_input_ref"`
	SelectionRef        store.ContentRef         `json:"selection_ref"`
	ConfigurationRef    store.ContentRef         `json:"configuration_ref"`
	FramingStrategy     string                   `json:"framing_strategy"`
	AcceptedAnswerRef   store.ContentRef         `json:"accepted_answer_ref"`
	AcceptedResponseRef *store.ContentRef        `json:"accepted_response_ref,omitempty"`
	Units               []optionsFrameUnitWireV2 `json:"units"`
}

// completeAcceptedOptionsInputV8 prepares only missing domain outputs from the admitted value.
// The shared Operator owns publication and closure. Existing selected refs win.
func completeAcceptedOptionsInputV8(reader *store.Store, state State, log ReducedRunLog, position operatorPosition, slots []operatorOutputSlot) ([]ArtifactRef, []wavePreparedBlob, error) {
	value, action, err := readAdmittedOptionsInputV8(reader, position)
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
	portfolio, _ := publishedOperatorOutput(position, operatorOutputSlot{ArtifactType: problemPortfolioArtifactV1})
	frame, _ := publishedOperatorOutput(position, operatorOutputSlot{ArtifactType: optionsFrameV2})
	outcomeRef, _ := publishedOperatorOutput(position, operatorOutputSlot{ArtifactType: problemOptionsOutcomeV1})
	refs := make([]store.ContentRef, len(value.Inputs))
	for i := range refs {
		refs[i], _ = publishedOperatorOutput(position, operatorOutputSlot{ArtifactType: problemOptionsInputArtifactV1, Occurrence: i})
	}
	outputs := make([]ArtifactRef, 0, len(slots))
	for _, slot := range slots {
		var ref store.ContentRef
		switch slot.ArtifactType {
		case problemPortfolioArtifactV1:
			if action == "stop" || value.ProblemPortfolio == nil || slot.Occurrence != 0 {
				return nil, nil, errors.New("Options input lacks its admitted portfolio slot")
			}
			ref, err = prepare(*value.ProblemPortfolio)
			portfolio = ref
		case problemOptionsInputArtifactV1:
			if action == "stop" || slot.Occurrence < 0 || slot.Occurrence >= len(value.Inputs) {
				return nil, nil, errors.New("Options input lacks its admitted Problem input slot")
			}
			ref, err = prepare(value.Inputs[slot.Occurrence])
			refs[slot.Occurrence] = ref
		case optionsFrameV2:
			if action == "stop" || slot.Occurrence != 0 || portfolio.BlobRef == "" {
				return nil, nil, errors.New("Options frame lacks its admitted portfolio")
			}
			units := make([]optionsFrameUnitWireV2, 0, len(value.Inputs))
			for i := range value.Inputs {
				if refs[i].BlobRef == "" {
					return nil, nil, errors.New("Options frame lacks its ordered admitted Problem input")
				}
				units = append(units, optionsFrameUnitWireV2{UnitRef: value.Inputs[i].Problem.ProblemRef, ContentRef: refs[i], Origin: "operator_authored", Changes: []any{}})
			}
			answer := *position.Interaction.Answer
			value := optionsFrameWireV2{Schema: optionsFrameV2, PortfolioRef: portfolio, FramingOutputRef: value.FramingOutputRef, FramingInputRef: value.FramingInputRef, SelectionRef: value.SelectionRef, ConfigurationRef: value.ConfigurationRef, FramingStrategy: value.FramingStrategy, AcceptedAnswerRef: answer, AcceptedResponseRef: &answer, Units: units}
			ref, err = prepare(value)
			frame = ref
		case problemOptionsOutcomeV1:
			if slot.Occurrence != 0 {
				return nil, nil, errors.New("Options input has no repeated outcome slot")
			}
			outcome := interactionOutcomeV2{Schema: problemOptionsOutcomeV1, InteractionRef: value.InteractionRef, AnswerRef: *position.Interaction.Answer, Action: action, ResultRefs: []ArtifactRef{{optionsFrameV2, frame}}, Result: "selected"}
			if action == "stop" {
				outcome.ResultRefs, outcome.Result = []ArtifactRef{}, "stopped"
			} else {
				if frame.BlobRef == "" {
					return nil, nil, errors.New("Options outcome lacks its selected frame")
				}
				if len(value.Inputs) == 0 && len(value.ChosenAnswers) == 0 {
					outcome.Result = "no_build"
				}
			}
			ref, err = prepare(outcome)
			outcomeRef = ref
		case deliberate.ImplementationBriefV4:
			if log.CapturedGraphIdentity != RunChosenAnswersGraphIdentityV1 || slot.Occurrence != 0 || action == "stop" || len(value.Inputs) != 0 || len(value.ChosenAnswers) == 0 || frame.BlobRef == "" || outcomeRef.BlobRef == "" {
				return nil, nil, errors.New("Options input lacks its admitted all-bound brief slot")
			}
			units, err := projectChosenAnswersBriefUnitsV4(value, *position.Interaction.Answer, nil, nil)
			if err != nil {
				return nil, nil, err
			}
			ref, err = prepare(deliberate.BuildImplementationBriefV4(state.Run.RunID, frame, outcomeRef, nil, nil, units))
			if err != nil {
				return nil, nil, err
			}
		default:
			return nil, nil, errors.New("Options input lacks its requested domain output")
		}
		if err != nil {
			return nil, nil, err
		}
		outputs = append(outputs, ArtifactRef{slot.ArtifactType, ref})
	}
	return outputs, blobs, nil
}
