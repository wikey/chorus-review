package run

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

// optionsEvaluationPeersV8 reads the closed generation barrier, not an
// unrooted candidate blob or the latest value for a role. Each peer is one
// admitted same-unit candidate from a different captured member.
func optionsEvaluationPeersV8(reader *store.Store, state State, resolution ConfigurationResolutionV8, selected selectedOptionsFrameV8, roles []ballotRoleAuthorityV8, unitIndex, selfIndex int) ([]request.OptionsEvaluationPeerV8, error) {
	fail := func(message string) ([]request.OptionsEvaluationPeerV8, error) { return nil, errors.New(message) }
	step := stepByRef(&state, "options_generate")
	if step == nil || step.Status != "completed" || len(roles) < 2 || unitIndex < 0 || unitIndex >= len(selected.Contents) || selfIndex < 0 || selfIndex >= len(roles) {
		return fail("Options evaluation lacks closed multi-member generation")
	}
	waveRef, published := publishedStepOutput(step, optionsGenerationWaveV2)
	if !published {
		return fail("Options evaluation lacks its published candidate wave")
	}
	wave, err := readJSON[optionsGenerationWaveWireV2](reader, waveRef)
	if err != nil {
		return nil, err
	}
	return optionsEvaluationPeersFromWaveV8(reader, wave, selected.Contents[unitIndex].Problem.ProblemRef, unitIndex, selfIndex, len(roles))
}

func optionsEvaluationPeersFromWaveV8(reader *store.Store, wave optionsGenerationWaveWireV2, unitRef string, unitIndex, selfIndex, memberCount int) ([]request.OptionsEvaluationPeerV8, error) {
	fail := func(message string) ([]request.OptionsEvaluationPeerV8, error) { return nil, errors.New(message) }
	peers := []request.OptionsEvaluationPeerV8{}
	for memberIndex := 0; memberIndex < memberCount; memberIndex++ {
		if memberIndex == selfIndex {
			continue
		}
		index := unitIndex*memberCount + memberIndex
		if index >= len(wave.ResultRefs) {
			return fail("Options evaluation lacks its requested peer slot")
		}
		result, e := readJSON[optionsGenerationResultWireV2](reader, wave.ResultRefs[index])
		if e != nil {
			return nil, e
		}
		raw, e := reader.ReadBlob(result.SelectedValueRef)
		if e != nil {
			return nil, e
		}
		var response struct {
			Candidates []json.RawMessage `json:"candidates"`
		}
		if e = json.Unmarshal(raw, &response); e != nil || len(response.Candidates) == 0 {
			return fail("Options evaluation peer lacks admitted candidate content")
		}
		for number, candidate := range response.Candidates {
			peers = append(peers, request.OptionsEvaluationPeerV8{CandidateRef: fmt.Sprintf("unit-%d-member-%d-candidate-%d", unitIndex+1, memberIndex+1, number+1), UnitRef: unitRef, Content: append(json.RawMessage(nil), candidate...)})
		}
	}
	if len(peers) == 0 {
		return fail("Options evaluation excludes self and needs same-unit peers")
	}
	return peers, nil
}

// Evaluation uses the same selected-unit source set as generation, but its own
// captured prompt, canonical response, projection and task identity. The
// prospective assignment and attempt are not authorized by this builder.
func optionsEvaluationInputsV8(reader *store.Store, state State, resolution ConfigurationResolutionV8, p catalog.PreparedConfigurationV3, selected selectedOptionsFrameV8, principal ballotRoleAuthorityV8, unitIndex, memberIndex, memberCount int, task string, peers []request.OptionsEvaluationPeerV8) (request.OptionsConstructionV8, request.OptionsEvaluationInputV8, error) {
	fail := func(e error) (request.OptionsConstructionV8, request.OptionsEvaluationInputV8, error) {
		return request.OptionsConstructionV8{}, request.OptionsEvaluationInputV8{}, e
	}
	if p.Profile.OptionsChorus == nil || p.Profile.Posture == nil || p.Profile.Posture.OptionMode != "cross_scored" || len(peers) == 0 {
		return fail(errors.New("Options evaluation lacks selected cross-scored peer set"))
	}
	construction, unit, e := optionsGenerationInputsV8(reader, state, resolution, p, selected, principal, unitIndex, memberIndex, memberCount, task)
	if e != nil {
		return fail(e)
	}
	mapping, e := catalog.GenerationContractForContext(catalog.FramedOptionEvaluationsArtifactTypeV2, catalog.ContextOptionEvaluationsV2)
	if e != nil {
		return fail(e)
	}
	canonicalRef, canonical, e := capturedForwardSchema(reader, resolution, "framed-option-evaluations-v2")
	if e != nil {
		return fail(e)
	}
	projectionRef, projection, e := capturedForwardSchema(reader, resolution, "framed-option-evaluations-v2-shared")
	if e != nil {
		return fail(e)
	}
	var prompt catalog.CompiledPromptV3
	for _, binding := range resolution.PromptBindings {
		if binding.PromptKind == catalog.PromptKindOptionEvaluation {
			prompt = binding
			break
		}
	}
	if prompt.PromptID == "" {
		return fail(errors.New("Options evaluator prompt is not captured"))
	}
	prompt.Bytes, e = reader.ReadBlob(prompt.Content)
	if e != nil {
		return fail(e)
	}
	refs := []request.ArtifactRef{}
	for _, ref := range construction.ConstructionInputRefs {
		if ref.ArtifactType == catalog.PromptContentArtifactType || ref.ArtifactType == "chorus-review.framed-option-candidates-v2.schema" || ref.ArtifactType == "chorus-review.framed-option-candidates-general-v2.schema" || ref.ArtifactType == "chorus-review.framed-option-candidates-assigned-v2.schema" {
			continue
		}
		refs = append(refs, ref)
	}
	construction.GenerationProjection = request.GenerationProjection{ProjectionRef: mapping.ProjectionRef, CanonicalSHA256: canonicalRef.BlobRef, GenerationSchemaSHA256: projectionRef.BlobRef, GenerationSchema: projection, Enforcement: catalog.EnforcementSubmissionTool}
	refs = append(refs, request.ArtifactRef{ArtifactType: catalog.PromptContentArtifactType, Content: prompt.Content}, request.ArtifactRef{ArtifactType: "chorus-review.framed-option-evaluations-v2.schema", Content: canonicalRef}, request.ArtifactRef{ArtifactType: "chorus-review.framed-option-evaluations-v2-shared.schema", Content: projectionRef})
	generation := stepByRef(&state, "options_generate")
	if generation == nil || generation.Status != "completed" {
		return fail(errors.New("Options evaluator lacks completed logged generation"))
	}
	generationRef, published := publishedStepOutput(generation, optionsGenerationWaveV2)
	if !published {
		return fail(errors.New("Options evaluator lacks its published generation wave"))
	}
	refs = append(refs, request.ArtifactRef{ArtifactType: optionsGenerationWaveV2, Content: generationRef})
	construction.ConstructionInputRefs = refs
	construction.Prompt = prompt
	construction.ReviewPrompt = prompt.Bytes
	construction.CanonicalSchema = canonical
	construction.CanonicalResponseContractRef = canonicalRef
	construction.GenerationProjectionRef = projectionRef
	semantic := request.OptionsEvaluationInputV8{UnitRef: unit.UnitRef, Content: unit.Content, SourceLocations: unit.SourceLocations, PeerCandidates: peers, Criteria: request.OptionsEvaluationCriteriaV8()}
	return construction, semantic, nil
}
