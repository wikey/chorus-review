package run

import (
	"encoding/json"
	"errors"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/store"
)

type framingInputRecordedBindingV8 struct{}

func framingInputOperationDescription() OperationDescription {
	return OperationDescription{ID: "framing-input", StageRef: "framing", StepRef: "framing_input", Kind: StepKindOperator, Operator: framingInputRecordedBindingV8{}}
}

func readAdmittedFramingInputV8(reader *store.Store, id string, interaction ReducedLogInteraction) (framingInputResponseWireV2, store.ContentRef, []ArtifactRef, error) {
	var accepted struct {
		CueSchema      string                     `json:"cue_schema"`
		InteractionRef string                     `json:"interaction_ref"`
		Response       framingInputResponseWireV2 `json:"response"`
	}
	if interaction.Answer == nil {
		return framingInputResponseWireV2{}, store.ContentRef{}, nil, errors.New("Framing input lacks its admitted answer")
	}
	wire, err := reader.ReadBlob(*interaction.Answer)
	if err != nil {
		return framingInputResponseWireV2{}, store.ContentRef{}, nil, err
	}
	if err := json.Unmarshal(wire, &accepted); err != nil {
		return framingInputResponseWireV2{}, store.ContentRef{}, nil, err
	}
	if accepted.CueSchema != "chorus-review.cue-response.v2" || accepted.InteractionRef != id || accepted.Response.ResponseSchema != framingInputResponseV2 || len(interaction.Actions) != 1 || interaction.Actions[0] != accepted.Response.Action {
		return framingInputResponseWireV2{}, store.ContentRef{}, nil, errors.New("accepted Framing input differs from its recorded action")
	}
	selected := store.ContentRef{}
	attachments := []ArtifactRef{}
	switch accepted.Response.Action {
	case "use_presented":
		if accepted.Response.PresentedInputRef == nil {
			return framingInputResponseWireV2{}, selected, nil, errors.New("accepted Framing input lacks its selected input")
		}
		selected = *accepted.Response.PresentedInputRef
	case "submit_alternate":
		if accepted.Response.AlternateInput == nil {
			return framingInputResponseWireV2{}, selected, nil, errors.New("accepted alternate has no captured envelope")
		}
		selected = store.ContentRef{BlobRef: accepted.Response.AlternateInput.SHA256, ByteLength: accepted.Response.AlternateInput.ByteLength}
		attachments = append(attachments, ArtifactRef{deliberate.FramingInputSchemaV2, selected})
		for _, attachment := range accepted.Response.AlternateInput.Attachments {
			attachments = append(attachments, ArtifactRef{"chorus-review.framing-attachment.v1", store.ContentRef{BlobRef: attachment.SHA256, ByteLength: attachment.ByteLength}})
		}
	case "stop":
	default:
		return framingInputResponseWireV2{}, selected, nil, errors.New("accepted Framing input lacks its recorded action")
	}
	return accepted.Response, selected, attachments, nil
}

func (framingInputRecordedBindingV8) locateOperator(reader *store.Store, state State, log ReducedRunLog) (operatorPosition, error) {
	owner, exists := log.Steps["framing_input"]
	if !exists {
		return operatorPosition{}, errors.New("Framing input completion lacks its owner")
	}
	position := operatorPosition{Owner: &owner, ResultType: framingInputFamilyV8.ResultType, FinishOutcome: "completed"}
	for id, interaction := range log.Interactions {
		if interaction.Presentation != "framing_input" || interaction.Answer == nil {
			continue
		}
		if position.InteractionID != "" {
			return operatorPosition{}, errors.New("ambiguous accepted framing_input interactions")
		}
		position.InteractionID, position.Interaction = id, interaction
	}
	if position.Interaction.Answer == nil {
		if log.PendingInteraction != nil {
			id := log.PendingInteraction.InteractionRef
			pending, present := log.Interactions[id]
			if !present || pending.Presentation != "framing_input" {
				return position, errors.New("Framing input has another pending interaction")
			}
			position.InteractionID, position.Interaction, position.Pending = id, pending, true
		}
		return position, nil
	}
	if log.PendingInteraction != nil && owner.Status != "closed" {
		return operatorPosition{}, errors.New("accepted answer has another pending interaction before its successor")
	}
	response, selected, attachments, err := readAdmittedFramingInputV8(reader, position.InteractionID, position.Interaction)
	if err != nil {
		return operatorPosition{}, err
	}
	position.OutputTypes = []string{deliberate.FramingInputSchemaV2, framingInputFamilyV8.ResultType}
	if response.Action == "stop" {
		position.FinishOutcome = "stopped"
		position.OutputTypes = []string{framingInputFamilyV8.ResultType}
	}
	rootIndex := -1
	for index, input := range owner.Inputs {
		if input.ArtifactType == "chorus-review.cue-response.v2" && input.Content == *position.Interaction.Answer {
			rootIndex = index + 1
		}
	}
	if rootIndex < 0 {
		position.InputSuffix = []ArtifactRef{{"chorus-review.cue-response.v2", *position.Interaction.Answer}}
		return position, nil
	}
	if len(owner.Inputs) > rootIndex+len(attachments) {
		return operatorPosition{}, errors.New("accepted Framing answer has inconsistent direct inputs")
	}
	for index := rootIndex; index < len(owner.Inputs); index++ {
		if owner.Inputs[index] != attachments[index-rootIndex] {
			return operatorPosition{}, errors.New("Framing attachments differ from admitted input order")
		}
	}
	position.InputSuffix = attachments[len(owner.Inputs)-rootIndex:]
	resultPresent := false
	for _, output := range owner.Outputs {
		resultPresent = resultPresent || output.ArtifactType == position.ResultType
	}
	if !resultPresent {
		if response.Action == "stop" && len(owner.Outputs) != 0 {
			return operatorPosition{}, errors.New("stopped Framing input has a selection output")
		}
		if response.Action != "stop" && len(owner.Outputs) != 0 && (len(owner.Outputs) != 1 || owner.Outputs[0] != (ArtifactRef{deliberate.FramingInputSchemaV2, selected})) {
			return operatorPosition{}, errors.New("published Framing selection differs from accepted answer")
		}
	}
	return position, nil
}

func (framingInputRecordedBindingV8) prepareOperatorOutputs(reader *store.Store, state State, log ReducedRunLog, position operatorPosition, slots []operatorOutputSlot) ([]ArtifactRef, []wavePreparedBlob, error) {
	if len(slots) != 1 || slots[0].Occurrence != 0 {
		return nil, nil, errors.New("Framing input requires its singleton publication slot")
	}
	kind := slots[0].ArtifactType
	response, selected, _, err := readAdmittedFramingInputV8(reader, position.InteractionID, position.Interaction)
	if err != nil {
		return nil, nil, err
	}
	if kind == deliberate.FramingInputSchemaV2 {
		if _, err := reader.ReadBlob(selected); err != nil {
			return nil, nil, err
		}
		return []ArtifactRef{{kind, selected}}, nil, nil
	}
	if kind != framingInputFamilyV8.ResultType {
		return nil, nil, errors.New("Framing input lacks its requested domain output")
	}
	outcome := interactionOutcomeV2{Schema: kind, InteractionRef: position.InteractionID, AnswerRef: *position.Interaction.Answer, Action: response.Action, ResultRefs: []ArtifactRef{{deliberate.FramingInputSchemaV2, selected}}, Result: "selected"}
	if response.Action == "stop" {
		outcome.Result, outcome.ResultRefs = "stopped", []ArtifactRef{}
	}
	blob, err := prepareWaveJSON(outcome)
	return []ArtifactRef{{kind, blob.Ref}}, []wavePreparedBlob{blob}, err
}
