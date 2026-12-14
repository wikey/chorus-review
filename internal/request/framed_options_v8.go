package request

import (
	"encoding/json"
	"slices"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/store"
)

// OptionsConstructionV8 contains capture and assignment evidence, not permission
// to select a unit, member, prompt, route, or answer. The run reader owns those.
type OptionsConstructionV8 struct {
	ReviewConstructionInputV3
	Prompt                        catalog.CompiledPromptV3
	EffectiveReviewInstructionRef store.ContentRef
	RoleInstructionRef            store.ContentRef
	TaskRef                       string
	TargetCatalogSource           catalog.TargetCatalogSource
	FixtureExecutionBinding       *catalog.FixtureExecutionBindingV1
}

type OptionsSourceLocationV8 struct {
	Alias        string `json:"alias"`
	SourceRef    string `json:"source_ref"`
	ArtifactRole string `json:"artifact_role"`
}

type OptionsGenerationInputV8 struct {
	UnitRef           string                           `json:"unit_ref"`
	Content           deliberate.ProblemOptionsInputV1 `json:"content"`
	SourceLocations   []OptionsSourceLocationV8        `json:"source_locations"`
	MaximumCandidates int                              `json:"maximum_candidates"`
	AssignedTilt      *deliberate.ProblemDirectionRef  `json:"assigned_tilt,omitempty"`
}

type OptionsEvaluationPeerV8 struct {
	CandidateRef string          `json:"candidate_ref"`
	UnitRef      string          `json:"unit_ref"`
	Content      json.RawMessage `json:"content"`
}

type OptionsEvaluationInputV8 struct {
	UnitRef         string                           `json:"unit_ref"`
	Content         deliberate.ProblemOptionsInputV1 `json:"content"`
	SourceLocations []OptionsSourceLocationV8        `json:"source_locations"`
	PeerCandidates  []OptionsEvaluationPeerV8        `json:"peer_candidates"`
	Criteria        []string                         `json:"criteria"`
}

var optionsEvaluationCriteriaV8 = []string{
	"not_supported_by_selected_unit_content", "addresses_selected_unit_concern_and_work", "plan_specific_implementation_path", "respects_operator_alignment", "verification_can_prove_closure", "residual_risk_is_post_resolution", "materially_distinct_from_peer_options",
}

func OptionsEvaluationCriteriaV8() []string { return slices.Clone(optionsEvaluationCriteriaV8) }

// BuildFramedOptionsGenerationV8 projects one preselected unit/member
// generation call from the complete submitted Problem input and captured
// construction values. The submitted work, guidance, assigned direction,
// candidate count and sources were admitted at their first boundaries; this
// builder renders them without re-admission and dispatches nothing. The
// assigned member selects the distinct build-owned static context metadata.
func BuildFramedOptionsGenerationV8(construction OptionsConstructionV8, input OptionsGenerationInputV8) (ExecutorRequestV8, []byte, error) {
	context := catalog.ContextOptionCandidatesFramedGeneralV2
	if input.AssignedTilt != nil {
		context = catalog.ContextOptionCandidatesFramedAssignedV2
	}
	return buildFramedOptionsRequestV8(construction, context, catalog.FramedOptionCandidatesArtifactTypeV2, input)
}

// BuildFramedOptionsEvaluationV8 projects one evaluation call from the
// submitted Problem input, its admitted peers and the recorded rubric.
// Peer identity, source membership and rubric text were admitted at
// result/supply ingress; this builder renders them without re-admission.
func BuildFramedOptionsEvaluationV8(construction OptionsConstructionV8, input OptionsEvaluationInputV8) (ExecutorRequestV8, []byte, error) {
	return buildFramedOptionsRequestV8(construction, catalog.ContextOptionEvaluationsV2, catalog.FramedOptionEvaluationsArtifactTypeV2, input)
}

// buildFramedOptionsRequestV8 is the single pure projection for both Options
// calls: the captured canonical schema, generation projection and response
// authority are projected through ProjectCapturedModelResponseContractV8, the
// build-owned static context metadata supplies the binding identity, and the
// submitted task value is rendered verbatim beside the captured sources. It
// performs no frame, schema, target, peer, enum, count or equality reproof
// and no final envelope validation; the external decoder owns the envelope
// identity for stored bytes.
func buildFramedOptionsRequestV8(construction OptionsConstructionV8, context, artifact string, semantic any) (ExecutorRequestV8, []byte, error) {
	fail := func(err error) (ExecutorRequestV8, []byte, error) { return ExecutorRequestV8{}, nil, err }
	response := ProjectCapturedModelResponseContractV8(construction.CanonicalSchema, construction.GenerationProjection, construction.ResponseAuthority)
	sourceParts, err := renderFramingSourceParts(construction.Sources)
	if err != nil {
		return fail(err)
	}
	task, err := json.Marshal(semantic)
	if err != nil {
		return fail(err)
	}
	contract := responseContract(artifact, response)
	components := []PromptComponent{{Kind: "role-instruction", Identity: "role-instruction:" + construction.Role.RoleID + "@" + construction.RoleInstructionRef.BlobRef, Content: []byte(construction.Role.Instruction)}, {Kind: "stage-prompt", Identity: construction.Prompt.PromptID, Content: construction.Prompt.Bytes}, {Kind: "response-authority", Identity: "submit-chorus-result-authority.v1", Content: construction.ResponseAuthority}}
	static, err := catalog.ModelCallContractForArtifact(context, artifact)
	if err != nil {
		return fail(err)
	}
	binding, err := projectModelCallBinding(context, static, components, catalog.ModelCallContextBindingSchemaV3)
	if err != nil {
		return fail(err)
	}
	contract.ModelCallBinding = &binding
	provenance, lens := construction.EffectiveReviewInstructionRef, construction.RoleInstructionRef
	value := ExecutorRequestV8{SchemaVersion: 8, RequestSchema: ExecutorRequestSchemaV8, ProfileID: construction.ProfileID, FocusID: construction.FocusID, RoleID: construction.Role.RoleID, AssignmentRef: construction.AssignmentRef, AssignmentDecisionRef: construction.AssignmentDecisionRef, ConstructionInputRefs: append([]ArtifactRef{}, construction.ConstructionInputRefs...), Target: construction.Target, ResolvedTargetRef: construction.ResolvedTargetRef, ResponseContract: contract, ConfigurationResolutionRef: construction.ConfigurationResolutionRef, CanonicalResponseContractRef: construction.CanonicalResponseContractRef, GenerationProjectionRef: construction.GenerationProjectionRef, ResponseAuthorityRef: construction.ResponseAuthorityRef, EffectiveReviewInstructionRef: &provenance, OptionsRoleInstructionRef: &lens, ReusablePrefixParts: []PartV2{{Kind: PartKindReview, PartRef: "options-stage-prompt", Content: clone(construction.Prompt.Bytes)}}, RequestSuffixParts: []PartV2{{Kind: PartKindRoleInstruction, PartRef: "options-role-instruction", Content: []byte(construction.Role.Instruction)}, {Kind: PartKindSourceContent, PartRef: "options-task:" + construction.TaskRef, Content: append(task, '\n')}}, SourceAliases: []SourceAlias{}, Sources: []Source{}, FreshInvocation: construction.FreshInvocation}
	value.RequestSuffixParts = append(value.RequestSuffixParts, sourceParts...)
	value.RequestSuffixParts = append(value.RequestSuffixParts, PartV2{Kind: PartKindResponseAuthority, PartRef: "response-authority", Content: clone(construction.ResponseAuthority)})
	for _, source := range construction.Sources {
		value.SourceAliases = append(value.SourceAliases, SourceAlias{Alias: source.Alias, SourceRef: source.DurableSourceRef})
		value.Sources = append(value.Sources, Source{SourceRef: source.DurableSourceRef, ArtifactRole: source.ArtifactRole, Content: clone(source.Content)})
	}
	bindSemanticPartIdentities(&value, components)
	value.RenderedReusablePrefix = joinPartContent(value.ReusablePrefixParts)
	value.RenderedRequest = joinPartContent(append(append([]PartV2{}, value.ReusablePrefixParts...), value.RequestSuffixParts...))
	if construction.FixtureExecutionBinding != nil {
		binding := *construction.FixtureExecutionBinding
		value.FixtureExecutionBinding = &binding
	}
	wire, err := json.Marshal(value)
	if err != nil {
		return fail(err)
	}
	return value, wire, nil
}
