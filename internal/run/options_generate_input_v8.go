package run

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"unicode/utf8"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

// Input construction is non-dispatching. It projects the submitted Problem,
// recorded allocated pair, captured assets and original selected sources.
// The caller records the assignment and decision before dispatch.
func optionsGenerationInputsV8(reader *store.Store, state State, resolution ConfigurationResolutionV8, p catalog.PreparedConfigurationV3, selected selectedOptionsFrameV8, principal ballotRoleAuthorityV8, unitIndex int, memberIndex int, memberCount int, task string) (request.OptionsConstructionV8, request.OptionsGenerationInputV8, error) {
	fail := func(err error) (request.OptionsConstructionV8, request.OptionsGenerationInputV8, error) {
		return request.OptionsConstructionV8{}, request.OptionsGenerationInputV8{}, err
	}
	if p.Profile.OptionsChorus == nil || unitIndex < 0 || unitIndex >= len(selected.Contents) || unitIndex >= len(selected.ContentRefs) || memberIndex < 0 || task == "" || principal.TargetRef.BlobRef == "" {
		return fail(errors.New("Options candidate construction lacks its selected input or captured target"))
	}
	generation := p.Profile.OptionsChorus.GenerationContext
	context, err := catalog.FramedOptionsContextFor(generation, false)
	if err != nil {
		return fail(err)
	}
	mapping, err := catalog.GenerationContractForContext(catalog.FramedOptionCandidatesArtifactTypeV2, context)
	if err != nil {
		return fail(err)
	}
	canonicalRef, canonical, err := capturedForwardSchema(reader, resolution, "framed-option-candidates-v2")
	if err != nil {
		return fail(err)
	}
	projectionName := "framed-option-candidates-general-v2"
	if generation == "framed_assigned" {
		projectionName = "framed-option-candidates-assigned-v2"
	}
	projectionRef, projection, err := capturedForwardSchema(reader, resolution, projectionName)
	if err != nil {
		return fail(err)
	}
	var prompt catalog.CompiledPromptV3
	for _, item := range resolution.PromptBindings {
		if item.PromptKind == catalog.PromptKindOptionGeneration {
			prompt = item
			break
		}
	}
	if prompt.PromptID == "" {
		return fail(errors.New("Options generation stage prompt is not captured"))
	}
	prompt.Bytes, err = reader.ReadBlob(prompt.Content)
	if err != nil {
		return fail(err)
	}
	binding := resolution.ReviewConstructionBinding
	authority, err := reader.ReadBlob(binding.ResponseAuthorityRef)
	if err != nil {
		return fail(err)
	}
	presentation, err := reader.ReadBlob(binding.SourcePresentationContractRef)
	if err != nil {
		return fail(err)
	}
	cue := selected.Contents[unitIndex]
	inputRef := selected.ContentRefs[unitIndex]
	inputSource, err := optionsOriginalBlobSourceV8(reader, inputRef, "selected-problem", problemOptionsInputArtifactV1)
	if err != nil {
		return fail(err)
	}
	original, err := optionsOriginalSourcesV8(reader, selected.Origin, selected.OriginRoot)
	if err != nil {
		return fail(err)
	}
	sources := append([]request.PresentedSourceV2{inputSource}, original...)
	locations := make([]request.OptionsSourceLocationV8, 0, len(sources))
	for _, source := range sources {
		locations = append(locations, request.OptionsSourceLocationV8{Alias: source.Alias, SourceRef: source.DurableSourceRef, ArtifactRole: source.ArtifactRole})
	}
	var assigned *deliberate.ProblemDirectionRef
	if generation == "framed_assigned" {
		if unitIndex >= len(selected.AllocatedTilts) || memberIndex >= len(selected.AllocatedTilts[unitIndex]) {
			return fail(errors.New("Options assigned member lacks its recorded allocated pair"))
		}
		pair := selected.AllocatedTilts[unitIndex][memberIndex]
		assigned = &pair
	}
	selectedInput := request.OptionsGenerationInputV8{UnitRef: cue.Problem.ProblemRef, Content: cue, SourceLocations: locations, MaximumCandidates: p.Profile.OptionsChorus.MaxCandidatesPerMember, AssignedTilt: assigned}
	projectionValue := request.GenerationProjection{ProjectionRef: mapping.ProjectionRef, CanonicalSHA256: canonicalRef.BlobRef, GenerationSchemaSHA256: projectionRef.BlobRef, GenerationSchema: projection, Enforcement: catalog.EnforcementSubmissionTool}
	construction := []request.ArtifactRef{{ArtifactType: framingOutputV2, Content: selected.Frame.FramingOutputRef}, {ArtifactType: optionsFrameV2, Content: selected.FrameRef}, {ArtifactType: problemOptionsOutcomeV1, Content: selected.OutcomeRef}, {ArtifactType: "chorus-review.cue-response.v2", Content: selected.AcceptedAnswerRef}, {ArtifactType: problemOptionsInputArtifactV1, Content: inputRef}, {ArtifactType: catalog.PromptContentArtifactType, Content: prompt.Content}, {ArtifactType: "chorus-review.member-role-instruction.v1", Content: principal.Resolved.RoleInstructionRef}, {ArtifactType: "chorus-review.review-instruction.v1", Content: principal.Resolved.ReviewInstructionRef}, {ArtifactType: "chorus-review.framed-option-candidates-v2.schema", Content: canonicalRef}, {ArtifactType: "chorus-review." + projectionName + ".schema", Content: projectionRef}, {ArtifactType: "chorus-review.response-authority.v1", Content: binding.ResponseAuthorityRef}, {ArtifactType: "chorus-review.source-presentation.v1", Content: binding.SourcePresentationContractRef}}
	base := request.ReviewConstructionInputV3{ProfileID: resolution.EffectiveProfile.ProfileID, FocusID: resolution.EffectiveFocus.FocusID, Role: principal.Role, Target: principal.Target, ConstructionInputRefs: construction, ResolvedTargetRef: principal.TargetRef, ConfigurationResolutionRef: state.Configuration.Resolution.Content, CanonicalResponseContractRef: canonicalRef, GenerationProjectionRef: projectionRef, ResponseAuthorityRef: binding.ResponseAuthorityRef, SourcePresentationContractRef: binding.SourcePresentationContractRef, ReviewPrompt: prompt.Bytes, CanonicalSchema: canonical, GenerationProjection: projectionValue, ResponseAuthority: authority, SourcePresentationContract: presentation, Sources: sources}
	return request.OptionsConstructionV8{ReviewConstructionInputV3: base, Prompt: prompt, EffectiveReviewInstructionRef: principal.Resolved.ReviewInstructionRef, RoleInstructionRef: principal.Resolved.RoleInstructionRef, TaskRef: task, TargetCatalogSource: resolution.TargetCatalogSource, FixtureExecutionBinding: resolution.FixtureExecutionBinding}, selectedInput, nil
}

func optionsOriginalBlobSourceV8(reader CapturedBlobReader, ref store.ContentRef, alias, artifact string) (request.PresentedSourceV2, error) {
	content, err := reader.ReadBlob(ref)
	if err != nil {
		return request.PresentedSourceV2{}, err
	}
	if !utf8.Valid(content) {
		content = []byte("base64:" + base64.StdEncoding.EncodeToString(content))
		artifact += "-base64"
	}
	return request.PresentedSourceV2{DurableSourceRef: ref.BlobRef, Alias: alias, ArtifactRole: artifact, Content: content}, nil
}

// Upstream requests retain exactly the selected original sources and findings.
// Reuse their namespace and bytes, not the current filesystem or a rebuilt
// selection. The ordinary origin record preserves distinct contribution roles
// when multiple roles submitted identical payload bytes.
func optionsOriginalSourcesV8(reader CapturedBlobReader, origin string, root store.ContentRef) ([]request.PresentedSourceV2, error) {
	originBytes, err := reader.ReadBlob(root)
	if err != nil {
		return nil, err
	}
	var requestRef store.ContentRef
	contributions := []request.PresentedSourceV2{}
	switch origin {
	case problemOriginCounselV1:
		var wave counselWaveResultV8
		if err := json.Unmarshal(originBytes, &wave); err != nil {
			return nil, err
		}
		if len(wave.Roles) == 0 {
			return nil, errors.New("Options original Counsel lacks its recorded request")
		}
		requestRef = wave.Roles[0].RequestRef
		contributions = append(contributions, request.PresentedSourceV2{DurableSourceRef: root.BlobRef, Alias: "original-counsel-wave", ArtifactRole: "chorus-review.counsel-wave.v1", Content: originBytes})
		seen := map[store.ContentRef]bool{}
		for i, role := range wave.Roles {
			if seen[role.ResponseRef] {
				continue
			}
			seen[role.ResponseRef] = true
			source, err := optionsOriginalBlobSourceV8(reader, role.ResponseRef, fmt.Sprintf("original-counsel-%d", i+1), catalog.ProblemCounselArtifactType)
			if err != nil {
				return nil, err
			}
			contributions = append(contributions, source)
		}
	default:
		return nil, errors.New("Options lacks its recorded original source kind")
	}
	wire, err := reader.ReadBlob(requestRef)
	if err != nil {
		return nil, err
	}
	envelope, err := request.DecodeCapturedExecutorRequestV8(wire)
	if err != nil {
		return nil, err
	}
	byRef := map[string]request.Source{}
	for _, source := range envelope.Sources {
		byRef[source.SourceRef] = source
	}
	sources := make([]request.PresentedSourceV2, 0, len(envelope.SourceAliases)+len(contributions))
	for _, alias := range envelope.SourceAliases {
		source, exists := byRef[alias.SourceRef]
		if !exists {
			return nil, errors.New("Options original source bytes are unavailable")
		}
		sources = append(sources, request.PresentedSourceV2{DurableSourceRef: alias.SourceRef, Alias: alias.Alias, ArtifactRole: source.ArtifactRole, Content: append([]byte{}, source.Content...)})
	}
	return append(sources, contributions...), nil
}
