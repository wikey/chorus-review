package run

import (
	"errors"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

func optionsOwnerInputRefV8(owner AssignmentV1, kind string) (store.ContentRef, error) {
	for _, ref := range owner.ConstructionInputRefs {
		if ref.ArtifactType == kind {
			return ref.Content, nil
		}
	}
	return store.ContentRef{}, errors.New("Options recorded owner lacks construction input " + kind)
}

func constructUnpublishedOptionsRequestV8(reader *store.Store, row AssignmentState, owner AssignmentV1, memberIndex, memberCount int) (request.ExecutorRequestV8, []byte, error) {
	fail := func(err error) (request.ExecutorRequestV8, []byte, error) {
		return request.ExecutorRequestV8{}, nil, err
	}
	if row.DecisionRef == nil {
		return fail(errors.New("Options unpublished request lacks its recorded decision"))
	}
	decision, err := readJSON[AssignmentDecisionV1](reader, *row.DecisionRef)
	if err != nil {
		return fail(err)
	}
	resolution, err := readJSON[ConfigurationResolutionV8](reader, owner.ConfigurationResolutionRef)
	if err != nil {
		return fail(err)
	}
	profile, err := readJSON[catalog.ProfileV3](reader, resolution.EffectiveProfile.ResolvedProfileRef)
	if err != nil {
		return fail(err)
	}
	if profile.OptionsChorus == nil {
		return fail(errors.New("Options unpublished request lacks captured generation policy"))
	}
	var targetRef store.ContentRef
	for _, target := range resolution.CapturedTargetRegistry {
		if target.TargetRef == decision.SelectedTargetRef {
			targetRef = target.ResolvedTargetRef
			break
		}
	}
	if targetRef.BlobRef == "" {
		return fail(errors.New("Options unpublished request lacks its captured selected target"))
	}
	target, err := readJSON[catalog.ResolvedTarget](reader, targetRef)
	if err != nil {
		return fail(err)
	}
	roleBytes, err := reader.ReadBlob(owner.RoleInstructionRef)
	if err != nil {
		return fail(err)
	}
	reviewRef, err := optionsOwnerInputRefV8(owner, "chorus-review.review-instruction.v1")
	if err != nil {
		return fail(err)
	}
	promptRef, err := optionsOwnerInputRefV8(owner, catalog.PromptContentArtifactType)
	if err != nil {
		return fail(err)
	}
	var prompt catalog.CompiledPromptV3
	for _, p := range resolution.PromptBindings {
		if p.Content == promptRef {
			prompt = p
			break
		}
	}
	if prompt.PromptID == "" {
		return fail(errors.New("Options unpublished request lacks captured prompt metadata"))
	}
	prompt.Bytes, err = reader.ReadBlob(promptRef)
	if err != nil {
		return fail(err)
	}
	canonical, err := reader.ReadBlob(owner.CanonicalResponseContractRef)
	if err != nil {
		return fail(err)
	}
	projection, err := reader.ReadBlob(owner.GenerationProjectionRef)
	if err != nil {
		return fail(err)
	}
	authorityRef, err := optionsOwnerInputRefV8(owner, "chorus-review.response-authority.v1")
	if err != nil {
		return fail(err)
	}
	authority, err := reader.ReadBlob(authorityRef)
	if err != nil {
		return fail(err)
	}
	presentationRef, err := optionsOwnerInputRefV8(owner, "chorus-review.source-presentation.v1")
	if err != nil {
		return fail(err)
	}
	presentation, err := reader.ReadBlob(presentationRef)
	if err != nil {
		return fail(err)
	}
	inputRef, err := optionsOwnerInputRefV8(owner, problemOptionsInputArtifactV1)
	if err != nil {
		return fail(err)
	}
	input, err := readJSON[deliberate.ProblemOptionsInputV1](reader, inputRef)
	if err != nil {
		return fail(err)
	}
	answerRef, err := optionsOwnerInputRefV8(owner, "chorus-review.cue-response.v2")
	if err != nil {
		return fail(err)
	}
	answer, err := readJSON[problemOptionsAcceptedAnswerV8](reader, answerRef)
	if err != nil {
		return fail(err)
	}
	selectedSource, err := optionsOriginalBlobSourceV8(reader, inputRef, "selected-problem", problemOptionsInputArtifactV1)
	if err != nil {
		return fail(err)
	}
	original, err := optionsOriginalSourcesV8(reader, answer.Origin, answer.OriginRoot)
	if err != nil {
		return fail(err)
	}
	sources := append([]request.PresentedSourceV2{selectedSource}, original...)
	locations := make([]request.OptionsSourceLocationV8, 0, len(sources))
	for _, source := range sources {
		locations = append(locations, request.OptionsSourceLocationV8{Alias: source.Alias, SourceRef: source.DurableSourceRef, ArtifactRole: source.ArtifactRole})
	}
	refs := []request.ArtifactRef{}
	for _, ref := range owner.ConstructionInputRefs {
		if ref.ArtifactType != ConfigurationResolutionArtifactV8 {
			refs = append(refs, request.ArtifactRef{ArtifactType: ref.ArtifactType, Content: ref.Content})
		}
	}
	construction := request.OptionsConstructionV8{ReviewConstructionInputV3: request.ReviewConstructionInputV3{
		ProfileID: resolution.EffectiveProfile.ProfileID, FocusID: resolution.EffectiveFocus.FocusID,
		Role: catalog.Role{RoleID: owner.RoleID, Instruction: string(roleBytes)}, Target: target,
		AssignmentRef: row.AssignmentArtifactRef, AssignmentDecisionRef: *row.DecisionRef,
		ConstructionInputRefs: refs, ResolvedTargetRef: targetRef, ConfigurationResolutionRef: owner.ConfigurationResolutionRef,
		CanonicalResponseContractRef: owner.CanonicalResponseContractRef, GenerationProjectionRef: owner.GenerationProjectionRef,
		ResponseAuthorityRef: authorityRef, SourcePresentationContractRef: presentationRef, ReviewPrompt: prompt.Bytes,
		CanonicalSchema: canonical, GenerationProjection: request.GenerationProjection{ProjectionRef: owner.ProjectionRef, CanonicalSHA256: owner.CanonicalResponseContractRef.BlobRef, GenerationSchemaSHA256: owner.GenerationProjectionRef.BlobRef, GenerationSchema: projection, Enforcement: catalog.EnforcementSubmissionTool},
		ResponseAuthority: authority, SourcePresentationContract: presentation, Sources: sources,
	}, Prompt: prompt, EffectiveReviewInstructionRef: reviewRef, RoleInstructionRef: owner.RoleInstructionRef, TaskRef: owner.TaskRef, TargetCatalogSource: resolution.TargetCatalogSource, FixtureExecutionBinding: resolution.FixtureExecutionBinding}
	unitIndex := -1
	if owner.StepRef == "options_evaluate" || profile.OptionsChorus.GenerationContext == "framed_assigned" {
		frameRef, err := optionsOwnerInputRefV8(owner, optionsFrameV2)
		if err != nil {
			return fail(err)
		}
		frame, err := readJSON[optionsFrameWireV2](reader, frameRef)
		if err != nil {
			return fail(err)
		}
		for i, unit := range frame.Units {
			if unit.ContentRef == inputRef {
				unitIndex = i
				break
			}
		}
		if unitIndex < 0 {
			return fail(errors.New("Options unpublished request lacks its recorded Problem slot"))
		}
	}
	if owner.StepRef == "options_generate" {
		var assigned *deliberate.ProblemDirectionRef
		if profile.OptionsChorus.GenerationContext == "framed_assigned" {
			if unitIndex >= len(answer.AllocatedTilts) || memberIndex < 0 || memberIndex >= len(answer.AllocatedTilts[unitIndex]) {
				return fail(errors.New("Options unpublished request lacks its recorded allocated pair"))
			}
			pair := answer.AllocatedTilts[unitIndex][memberIndex]
			assigned = &pair
		}
		return request.BuildFramedOptionsGenerationV8(construction, request.OptionsGenerationInputV8{UnitRef: input.Problem.ProblemRef, Content: input, SourceLocations: locations, MaximumCandidates: profile.OptionsChorus.MaxCandidatesPerMember, AssignedTilt: assigned})
	}
	if owner.StepRef != "options_evaluate" {
		return fail(errors.New("Options unpublished request has unknown recorded stage"))
	}
	waveRef, err := optionsOwnerInputRefV8(owner, optionsGenerationWaveV2)
	if err != nil {
		return fail(err)
	}
	wave, err := readJSON[optionsGenerationWaveWireV2](reader, waveRef)
	if err != nil {
		return fail(err)
	}
	peers, err := optionsEvaluationPeersFromWaveV8(reader, wave, input.Problem.ProblemRef, unitIndex, memberIndex, memberCount)
	if err != nil {
		return fail(err)
	}
	return request.BuildFramedOptionsEvaluationV8(construction, request.OptionsEvaluationInputV8{UnitRef: input.Problem.ProblemRef, Content: input, SourceLocations: locations, PeerCandidates: peers, Criteria: request.OptionsEvaluationCriteriaV8()})
}
