package run

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

const (
	optionsGenerationResultV2 = "chorus-review.options-generation-result.v2"
	optionsGenerationWaveV2   = "chorus-review.options-generation-wave.v2"
)

type optionsGenerationResultWireV2 struct {
	Schema              string            `json:"schema"`
	UnitRef             string            `json:"unit_ref"`
	MemberRef           string            `json:"member_ref"`
	FrameContentRef     store.ContentRef  `json:"frame_content_ref"`
	AssignmentRef       store.ContentRef  `json:"assignment_ref"`
	RequestRef          store.ContentRef  `json:"request_ref"`
	AttemptRef          store.ContentRef  `json:"attempt_ref"`
	AdmissionRef        store.ContentRef  `json:"admission_ref"`
	SelectedValueRef    store.ContentRef  `json:"selected_value_ref"`
	Authorship          string            `json:"authorship"`
	OperatorResponseRef *store.ContentRef `json:"operator_response_ref,omitempty"`
}
type optionsGenerationWaveWireV2 struct {
	Schema                 string             `json:"schema"`
	OptionsFrameRef        store.ContentRef   `json:"options_frame_ref"`
	OptionsInputOutcomeRef store.ContentRef   `json:"options_input_outcome_ref"`
	AssignmentWaveRef      store.ContentRef   `json:"assignment_wave_ref"`
	UnitRefs               []string           `json:"unit_refs"`
	ResultRefs             []store.ContentRef `json:"result_refs"`
	Status                 string             `json:"status"`
}

func collectOptionsGenerationResultV8(reader *store.Store, state State, log ReducedRunLog, selected selectedOptionsFrameV8) (ArtifactRef, []ArtifactRef, error) {
	step := stepByRef(&state, "options_generate")
	if step == nil {
		return ArtifactRef{}, nil, errors.New("Options result lacks its recorded generate owner")
	}
	wave, waveRef, err := originalOptionsCompletionWaveV8(reader, *step)
	if err != nil {
		return ArtifactRef{}, nil, err
	}
	refs := []store.ContentRef{}
	units := []string{}
	parts := []ArtifactRef{}
	for _, output := range step.Outputs {
		if output.ArtifactType == optionsGenerationResultV2 {
			result, err := readJSON[optionsGenerationResultWireV2](reader, output.Content)
			if err != nil {
				return ArtifactRef{}, nil, err
			}
			parts = append(parts, output)
			refs = append(refs, output.Content)
			units = append(units, result.UnitRef)
		}
	}
	missing := []ArtifactRef{}
	for index := len(refs); index < len(wave.AssignmentRefs); index++ {
		row, owner, err := selectedOptionsAssignmentV8(reader, state, wave.AssignmentRefs[index], "options_generate", "")
		if err != nil {
			return ArtifactRef{}, nil, err
		}
		evidence, err := optionsSelectedResultEvidenceV8(reader, log, state, *step, row, "", "options_generate", owner.RoleID)
		if err != nil {
			return ArtifactRef{}, nil, err
		}
		inputRef, task, err := capturedOptionsCompletionInputV8(reader, owner, evidence.RequestRef)
		if err != nil {
			return ArtifactRef{}, nil, err
		}
		var semantic request.OptionsGenerationInputV8
		if err = json.Unmarshal(task, &semantic); err != nil {
			return ArtifactRef{}, nil, fmt.Errorf("Options captured selected task: %w", err)
		}
		if semantic.UnitRef == "" {
			return ArtifactRef{}, nil, errors.New("Options captured selected task lacks its Problem reference")
		}
		result := optionsGenerationResultWireV2{Schema: optionsGenerationResultV2, UnitRef: semantic.UnitRef, MemberRef: owner.RoleID, FrameContentRef: inputRef, AssignmentRef: row.AssignmentArtifactRef, RequestRef: evidence.RequestRef, AttemptRef: evidence.AttemptRef, AdmissionRef: evidence.AdmissionRef, SelectedValueRef: *row.SelectedValueRef, Authorship: evidence.Authorship, OperatorResponseRef: evidence.OperatorResponseRef}
		ref, err := putJSON(reader, result)
		if err != nil {
			return ArtifactRef{}, nil, err
		}
		missing = append(missing, ArtifactRef{optionsGenerationResultV2, ref})
		refs = append(refs, ref)
		units = append(units, result.UnitRef)
	}
	output := optionsGenerationWaveWireV2{Schema: optionsGenerationWaveV2, OptionsFrameRef: selected.FrameRef, OptionsInputOutcomeRef: selected.OutcomeRef, AssignmentWaveRef: waveRef, UnitRefs: units, ResultRefs: refs, Status: "completed"}
	outputRef, err := putJSON(reader, output)
	if err != nil {
		return ArtifactRef{}, nil, err
	}
	return ArtifactRef{ArtifactType: optionsGenerationWaveV2, Content: outputRef}, append(parts, missing...), nil
}

// The original wave is recorded before any recovery waves in the step inputs.
func originalOptionsCompletionWaveV8(reader *store.Store, step StepState) (AssignmentWaveV1, store.ContentRef, error) {
	for _, input := range step.Inputs {
		if input.ArtifactType == AssignmentWaveArtifactV1 {
			wave, err := readJSON[AssignmentWaveV1](reader, input.Content)
			if err != nil {
				return AssignmentWaveV1{}, store.ContentRef{}, err
			}
			if len(wave.AssignmentRefs) == 0 {
				return AssignmentWaveV1{}, store.ContentRef{}, errors.New("Options wave lacks recorded assignments")
			}
			return wave, input.Content, nil
		}
	}
	return AssignmentWaveV1{}, store.ContentRef{}, errors.New("Options completion lacks its recorded assignment wave")
}

// The request and owner already contain the input binding needed by the result.
// Decode their stored values without resolving the current configuration again.
func capturedOptionsCompletionInputV8(reader *store.Store, owner AssignmentV1, requestRef store.ContentRef) (store.ContentRef, []byte, error) {
	var inputRef store.ContentRef
	for _, input := range owner.ConstructionInputRefs {
		if input.ArtifactType == problemOptionsInputArtifactV1 {
			inputRef = input.Content
			break
		}
	}
	if inputRef.BlobRef == "" {
		return store.ContentRef{}, nil, errors.New("Options owner lacks its recorded Problem input")
	}
	wire, err := reader.ReadBlob(requestRef)
	if err != nil {
		return store.ContentRef{}, nil, err
	}
	envelope, err := request.DecodeCapturedExecutorRequestV8(wire)
	if err != nil {
		return store.ContentRef{}, nil, err
	}
	if len(envelope.RequestSuffixParts) < 2 || len(envelope.RequestSuffixParts[1].Content) == 0 {
		return store.ContentRef{}, nil, errors.New("Options captured request lacks its task suffix")
	}
	return inputRef, envelope.RequestSuffixParts[1].Content, nil
}
