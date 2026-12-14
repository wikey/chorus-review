package run

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

const (
	optionsEvaluationResultV2 = "chorus-review.options-evaluation-result.v2"
	optionsEvaluationWaveV2   = "chorus-review.options-evaluation-wave.v2"
)

type optionsEvaluationResultWireV2 struct {
	Schema              string            `json:"schema"`
	UnitRef             string            `json:"unit_ref"`
	MemberRef           string            `json:"member_ref"`
	FrameContentRef     store.ContentRef  `json:"frame_content_ref"`
	PeerCandidateRefs   []string          `json:"peer_candidate_refs"`
	AssignmentRef       store.ContentRef  `json:"assignment_ref"`
	RequestRef          store.ContentRef  `json:"request_ref"`
	AttemptRef          store.ContentRef  `json:"attempt_ref"`
	AdmissionRef        store.ContentRef  `json:"admission_ref"`
	SelectedValueRef    store.ContentRef  `json:"selected_value_ref"`
	Authorship          string            `json:"authorship"`
	OperatorResponseRef *store.ContentRef `json:"operator_response_ref,omitempty"`
}
type optionsEvaluationWaveWireV2 struct {
	Schema                 string             `json:"schema"`
	OptionsFrameRef        store.ContentRef   `json:"options_frame_ref"`
	OptionsInputOutcomeRef store.ContentRef   `json:"options_input_outcome_ref"`
	GenerationWaveRef      store.ContentRef   `json:"generation_wave_ref"`
	AssignmentWaveRef      store.ContentRef   `json:"assignment_wave_ref"`
	UnitRefs               []string           `json:"unit_refs"`
	ResultRefs             []store.ContentRef `json:"result_refs"`
	Status                 string             `json:"status"`
}

func collectOptionsEvaluationResultV8(reader *store.Store, state State, log ReducedRunLog, selected selectedOptionsFrameV8) (ArtifactRef, []ArtifactRef, error) {
	step := stepByRef(&state, "options_evaluate")
	if step == nil {
		return ArtifactRef{}, nil, errors.New("Options result lacks its recorded evaluate owner")
	}
	generation := stepByRef(&state, "options_generate")
	if generation == nil {
		return ArtifactRef{}, nil, errors.New("Options evaluation lacks its published generation wave")
	}
	generationRef, hasGeneration := publishedStepOutput(generation, optionsGenerationWaveV2)
	if !hasGeneration {
		return ArtifactRef{}, nil, errors.New("Options evaluation lacks its published generation wave")
	}
	wave, waveRef, err := originalOptionsCompletionWaveV8(reader, *step)
	if err != nil {
		return ArtifactRef{}, nil, err
	}
	refs := []store.ContentRef{}
	units := []string{}
	parts := []ArtifactRef{}
	for _, output := range step.Outputs {
		if output.ArtifactType == optionsEvaluationResultV2 {
			result, err := readJSON[optionsEvaluationResultWireV2](reader, output.Content)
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
		row, owner, err := selectedOptionsAssignmentV8(reader, state, wave.AssignmentRefs[index], "options_evaluate", "")
		if err != nil {
			return ArtifactRef{}, nil, err
		}
		evidence, err := optionsSelectedResultEvidenceV8(reader, log, state, *step, row, "", "options_evaluate", owner.RoleID)
		if err != nil {
			return ArtifactRef{}, nil, err
		}
		inputRef, task, err := capturedOptionsCompletionInputV8(reader, owner, evidence.RequestRef)
		if err != nil {
			return ArtifactRef{}, nil, err
		}
		var semantic request.OptionsEvaluationInputV8
		if err = json.Unmarshal(task, &semantic); err != nil {
			return ArtifactRef{}, nil, fmt.Errorf("Options captured selected task: %w", err)
		}
		if semantic.UnitRef == "" || semantic.PeerCandidates == nil {
			return ArtifactRef{}, nil, errors.New("Options captured selected task lacks its Problem reference or peers")
		}
		peerRefs := make([]string, len(semantic.PeerCandidates))
		for i, peer := range semantic.PeerCandidates {
			peerRefs[i] = peer.CandidateRef
		}
		result := optionsEvaluationResultWireV2{Schema: optionsEvaluationResultV2, UnitRef: semantic.UnitRef, MemberRef: owner.RoleID, FrameContentRef: inputRef, PeerCandidateRefs: peerRefs, AssignmentRef: row.AssignmentArtifactRef, RequestRef: evidence.RequestRef, AttemptRef: evidence.AttemptRef, AdmissionRef: evidence.AdmissionRef, SelectedValueRef: *row.SelectedValueRef, Authorship: evidence.Authorship, OperatorResponseRef: evidence.OperatorResponseRef}
		ref, err := putJSON(reader, result)
		if err != nil {
			return ArtifactRef{}, nil, err
		}
		missing = append(missing, ArtifactRef{optionsEvaluationResultV2, ref})
		refs = append(refs, ref)
		units = append(units, result.UnitRef)
	}
	output := optionsEvaluationWaveWireV2{Schema: optionsEvaluationWaveV2, OptionsFrameRef: selected.FrameRef, OptionsInputOutcomeRef: selected.OutcomeRef, GenerationWaveRef: generationRef, AssignmentWaveRef: waveRef, UnitRefs: units, ResultRefs: refs, Status: "completed"}
	outputRef, err := putJSON(reader, output)
	if err != nil {
		return ArtifactRef{}, nil, err
	}
	return ArtifactRef{ArtifactType: optionsEvaluationWaveV2, Content: outputRef}, append(parts, missing...), nil
}
