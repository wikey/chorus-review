package request

import (
	"encoding/json"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/store"
)

type FramingCounselConstructionInputV8 struct {
	ReviewConstructionInputV3
	Prompts                       []catalog.CompiledPromptV3
	TargetCatalogSource           catalog.TargetCatalogSource
	FixtureExecutionBinding       *catalog.FixtureExecutionBindingV1
	EffectiveReviewInstructionRef store.ContentRef
	CounselRoleInstructionRef     store.ContentRef
	TaskRef                       string
	TaskInput                     CounselTaskInput
}

func BuildFramingCounselV8(input FramingCounselConstructionInputV8) (ExecutorRequestV8, []byte, error) {
	selected := map[catalog.PromptKind]catalog.CompiledPromptV3{}
	for _, prompt := range input.Prompts {
		selected[prompt.PromptKind] = prompt
	}
	first := selected[catalog.PromptKindPersona]
	response := ProjectCapturedModelResponseContractV8(input.CanonicalSchema, input.GenerationProjection, input.ResponseAuthority)
	sourceParts, err := renderFramingSourceParts(input.Sources)
	if err != nil {
		return ExecutorRequestV8{}, nil, err
	}
	task, err := json.Marshal(input.TaskInput)
	if err != nil {
		return ExecutorRequestV8{}, nil, err
	}
	contract := responseContract(catalog.ProblemCounselArtifactType, response)
	roleBytes := []byte(input.Role.Instruction)
	components := []PromptComponent{
		{Kind: "persona", Identity: first.PromptID, Content: input.PersonaPrompt},
		{Kind: "focus", Identity: selected[catalog.PromptKindFocus].PromptID, Content: input.FocusPrompt},
		{Kind: "role-instruction", Identity: contentIdentity("role-instruction:"+input.Role.RoleID, roleBytes), Content: roleBytes},
		{Kind: "stage-prompt", Identity: selected[catalog.PromptKindFramingCounsel].PromptID, Content: input.ReviewPrompt},
		{Kind: "response-authority", Identity: "submit-chorus-result-authority.v1", Content: input.ResponseAuthority},
	}
	static, err := catalog.ModelCallContractForArtifact(catalog.ContextProblemCounsel, catalog.ProblemCounselArtifactType)
	if err != nil {
		return ExecutorRequestV8{}, nil, err
	}
	binding, err := projectModelCallBinding(catalog.ContextProblemCounsel, static, components, catalog.ModelCallContextBindingSchemaV3)
	if err != nil {
		return ExecutorRequestV8{}, nil, err
	}
	contract.ModelCallBinding = &binding
	reviewRef, roleRef := input.EffectiveReviewInstructionRef, input.CounselRoleInstructionRef
	value := ExecutorRequestV8{
		SchemaVersion: 8, RequestSchema: ExecutorRequestSchemaV8,
		ProfileID: input.ProfileID, FocusID: input.FocusID, RoleID: input.Role.RoleID,
		AssignmentRef: input.AssignmentRef, AssignmentDecisionRef: input.AssignmentDecisionRef,
		ConstructionInputRefs: append([]ArtifactRef{}, input.ConstructionInputRefs...),
		Target:                input.Target, ResolvedTargetRef: input.ResolvedTargetRef, ResponseContract: contract,
		ConfigurationResolutionRef: input.ConfigurationResolutionRef, CanonicalResponseContractRef: input.CanonicalResponseContractRef,
		GenerationProjectionRef: input.GenerationProjectionRef, ResponseAuthorityRef: input.ResponseAuthorityRef,
		EffectiveReviewInstructionRef: &reviewRef, CounselRoleInstructionRef: &roleRef,
		ReusablePrefixParts: []PartV2{{Kind: PartKindPersona, PartRef: "persona", Content: clone(input.PersonaPrompt)}, {Kind: PartKindFocus, PartRef: "focus", Content: clone(input.FocusPrompt)}, {Kind: PartKindReview, PartRef: "counsel-stage-prompt", Content: clone(input.ReviewPrompt)}},
		RequestSuffixParts:  []PartV2{{Kind: PartKindRoleInstruction, PartRef: "counsel-role-instruction", Content: roleBytes}, {Kind: PartKindSourceContent, PartRef: "counsel-task:" + input.TaskRef, Content: append(task, '\n')}},
		SourceAliases:       []SourceAlias{}, Sources: []Source{}, RenderedReusablePrefix: []byte{}, RenderedRequest: []byte{},
		FreshInvocation: input.FreshInvocation,
	}
	value.RequestSuffixParts = append(value.RequestSuffixParts, sourceParts...)
	value.RequestSuffixParts = append(value.RequestSuffixParts, PartV2{Kind: PartKindResponseAuthority, PartRef: "response-authority", Content: clone(input.ResponseAuthority)})
	for _, source := range input.Sources {
		value.SourceAliases = append(value.SourceAliases, SourceAlias{Alias: source.Alias, SourceRef: source.DurableSourceRef})
		value.Sources = append(value.Sources, Source{SourceRef: source.DurableSourceRef, ArtifactRole: source.ArtifactRole, Content: clone(source.Content)})
	}
	bindSemanticPartIdentities(&value, components)
	for _, part := range value.ReusablePrefixParts {
		value.RenderedReusablePrefix = append(value.RenderedReusablePrefix, part.Content...)
	}
	value.RenderedRequest = append(value.RenderedRequest, value.RenderedReusablePrefix...)
	for _, part := range value.RequestSuffixParts {
		value.RenderedRequest = append(value.RenderedRequest, part.Content...)
	}
	if input.FixtureExecutionBinding != nil {
		copy := *input.FixtureExecutionBinding
		value.FixtureExecutionBinding = &copy
	}
	canonical, err := json.Marshal(value)
	return value, canonical, err
}
