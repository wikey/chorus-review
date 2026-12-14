package request

import (
	"encoding/json"
	"errors"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/store"
)

// FramingBallotConstructionInputV8 contains only selected, captured role and
// evidence bytes. The effective Review lens remains provenance, never the
// downstream instruction in this request.
type FramingBallotConstructionInputV8 struct {
	ReviewConstructionInputV3
	Prompts                       []catalog.CompiledPromptV3
	TargetCatalogSource           catalog.TargetCatalogSource
	FixtureExecutionBinding       *catalog.FixtureExecutionBindingV1
	EffectiveReviewInstructionRef store.ContentRef
	BallotRoleInstructionRef      store.ContentRef
	TaskRef                       string
	TaskInput                     any
	BallotLimits                  catalog.BallotLimits
}

func BuildFramingBallotV8(input FramingBallotConstructionInputV8) (ExecutorRequestV8, []byte, error) {
	fail := func(e error) (ExecutorRequestV8, []byte, error) { return ExecutorRequestV8{}, nil, e }
	selected := map[catalog.PromptKind]catalog.CompiledPromptV3{}
	for _, prompt := range input.Prompts {
		selected[prompt.PromptKind] = prompt
	}
	focus, ballot := selected[catalog.PromptKindFocus], selected[catalog.PromptKindFramingBallot]
	response := ProjectCapturedModelResponseContractV8(input.CanonicalSchema, input.GenerationProjection, input.ResponseAuthority)
	sourceParts, e := renderFramingSourceParts(input.Sources)
	if e != nil {
		return fail(e)
	}
	task, e := json.Marshal(input.TaskInput)
	if e != nil {
		return fail(e)
	}
	var taskObject map[string]json.RawMessage
	if e = json.Unmarshal(task, &taskObject); e != nil {
		return fail(e)
	}
	if taskObject == nil {
		return fail(errors.New("v8 ballot lacks its recorded task object"))
	}
	taskObject["member_ballot_limits"], e = json.Marshal(input.BallotLimits)
	if e != nil {
		return fail(e)
	}
	taskObject["ballot_limit_scope"] = json.RawMessage(`"whole_ballot"`)
	task, e = json.Marshal(taskObject)
	if e != nil {
		return fail(e)
	}
	contract := responseContract(catalog.RawFindingBallotArtifactType, response)
	roleBytes := []byte(input.Role.Instruction)
	components := []PromptComponent{
		{Kind: "focus", Identity: focus.PromptID, Content: input.FocusPrompt},
		{Kind: "role-instruction", Identity: contentIdentity("role-instruction:"+input.Role.RoleID, roleBytes), Content: roleBytes},
		{Kind: "stage-prompt", Identity: ballot.PromptID, Content: input.ReviewPrompt},
		{Kind: "response-authority", Identity: "submit-chorus-result-authority.v1", Content: input.ResponseAuthority},
	}
	static, e := catalog.ModelCallContractForArtifact(catalog.ContextFramingRawBallot, catalog.RawFindingBallotArtifactType)
	if e != nil {
		return fail(e)
	}
	binding, e := projectModelCallBinding(catalog.ContextFramingRawBallot, static, components, catalog.ModelCallContextBindingSchemaV3)
	if e != nil {
		return fail(e)
	}
	contract.ModelCallBinding = &binding
	reviewRef, roleRef := input.EffectiveReviewInstructionRef, input.BallotRoleInstructionRef
	value := ExecutorRequestV8{
		SchemaVersion: 8, RequestSchema: ExecutorRequestSchemaV8,
		ProfileID: input.ProfileID, FocusID: input.FocusID, RoleID: input.Role.RoleID,
		AssignmentRef: input.AssignmentRef, AssignmentDecisionRef: input.AssignmentDecisionRef,
		ConstructionInputRefs: append([]ArtifactRef{}, input.ConstructionInputRefs...),
		Target:                input.Target, ResolvedTargetRef: input.ResolvedTargetRef, ResponseContract: contract,
		ConfigurationResolutionRef: input.ConfigurationResolutionRef, CanonicalResponseContractRef: input.CanonicalResponseContractRef,
		GenerationProjectionRef: input.GenerationProjectionRef, ResponseAuthorityRef: input.ResponseAuthorityRef,
		EffectiveReviewInstructionRef: &reviewRef, BallotRoleInstructionRef: &roleRef,
		ReusablePrefixParts: []PartV2{{Kind: PartKindFocus, PartRef: "focus", Content: clone(input.FocusPrompt)}, {Kind: PartKindReview, PartRef: "ballot-stage-prompt", Content: clone(input.ReviewPrompt)}},
		RequestSuffixParts:  []PartV2{{Kind: PartKindRoleInstruction, PartRef: "ballot-role-instruction", Content: roleBytes}, {Kind: PartKindSourceContent, PartRef: "ballot-task:" + input.TaskRef, Content: append(task, '\n')}},
		SourceAliases:       []SourceAlias{}, Sources: []Source{}, RenderedReusablePrefix: []byte{}, RenderedRequest: []byte{}, FreshInvocation: input.FreshInvocation,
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
	wire, e := json.Marshal(value)
	return value, wire, e
}
