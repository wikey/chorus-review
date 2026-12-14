package request

import (
	"encoding/json"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/store"
)

type SemanticQuestionsBallotInput struct {
	Alias     string                              `json:"alias"`
	RoleRef   string                              `json:"role_ref"`
	BallotRef store.ContentRef                    `json:"ballot_ref"`
	Response  deliberate.RawFindingBallotResponse `json:"response"`
}

// SemanticQuestionsTaskInput carries original selected evidence. It contains no
// future answer or presentation cap that could become a generation quota.
type SemanticQuestionsTaskInput struct {
	Findings       []deliberate.FramingFinding                 `json:"findings"`
	Ballots        []SemanticQuestionsBallotInput              `json:"ballots"`
	SupportAliases map[string]deliberate.CounselSourceLocation `json:"support_aliases"`
}

func (task SemanticQuestionsTaskInput) BallotBindings() map[string]deliberate.SemanticQuestionBallotBinding {
	bindings := make(map[string]deliberate.SemanticQuestionBallotBinding, len(task.Ballots))
	for _, ballot := range task.Ballots {
		bindings[ballot.Alias] = deliberate.SemanticQuestionBallotBinding{RoleRef: ballot.RoleRef, ContentRef: ballot.BallotRef}
	}
	return bindings
}

type SemanticQuestionsConstructionInputV8 struct {
	ReviewConstructionInputV3
	Prompts                       []catalog.CompiledPromptV3
	FixtureExecutionBinding       *catalog.FixtureExecutionBindingV1
	EffectiveReviewInstructionRef store.ContentRef
	TaskRef                       string
	TaskInput                     SemanticQuestionsTaskInput
}

// BuildSemanticQuestionsV8 projects captured operands. The native producer owns
// the complete-ballot barrier and current approved target. Review provenance is
// retained as a reference, while donor instructions are absent from rendering.
func BuildSemanticQuestionsV8(input SemanticQuestionsConstructionInputV8) (ExecutorRequestV8, []byte, error) {
	selected := map[catalog.PromptKind]catalog.CompiledPromptV3{}
	for _, prompt := range input.Prompts {
		selected[prompt.PromptKind] = prompt
	}
	response := ProjectCapturedModelResponseContractV8(input.CanonicalSchema, input.GenerationProjection, input.ResponseAuthority)
	sourceParts, err := renderFramingSourceParts(input.Sources)
	if err != nil {
		return ExecutorRequestV8{}, nil, err
	}
	task, err := json.Marshal(input.TaskInput)
	if err != nil {
		return ExecutorRequestV8{}, nil, err
	}
	contract := responseContract(catalog.SemanticQuestionsArtifactType, response)
	components := []PromptComponent{
		{Kind: "focus", Identity: selected[catalog.PromptKindFocus].PromptID, Content: input.FocusPrompt},
		{Kind: "stage-prompt", Identity: selected[catalog.PromptKindFramingQuestionGeneration].PromptID, Content: input.ReviewPrompt},
		{Kind: "response-authority", Identity: "submit-chorus-result-authority.v1", Content: input.ResponseAuthority},
	}
	static, err := catalog.ModelCallContractForArtifact(catalog.ContextSemanticQuestions, catalog.SemanticQuestionsArtifactType)
	if err != nil {
		return ExecutorRequestV8{}, nil, err
	}
	binding, err := projectModelCallBinding(catalog.ContextSemanticQuestions, static, components, catalog.ModelCallContextBindingSchemaV3)
	if err != nil {
		return ExecutorRequestV8{}, nil, err
	}
	contract.ModelCallBinding = &binding
	provenance := input.EffectiveReviewInstructionRef
	value := ExecutorRequestV8{
		SchemaVersion: 8, RequestSchema: ExecutorRequestSchemaV8,
		ProfileID: input.ProfileID, FocusID: input.FocusID, RoleID: input.Role.RoleID,
		AssignmentRef: input.AssignmentRef, AssignmentDecisionRef: input.AssignmentDecisionRef,
		ConstructionInputRefs: append([]ArtifactRef{}, input.ConstructionInputRefs...),
		Target:                input.Target, ResolvedTargetRef: input.ResolvedTargetRef, ResponseContract: contract,
		ConfigurationResolutionRef: input.ConfigurationResolutionRef, CanonicalResponseContractRef: input.CanonicalResponseContractRef,
		GenerationProjectionRef: input.GenerationProjectionRef, ResponseAuthorityRef: input.ResponseAuthorityRef,
		EffectiveReviewInstructionRef: &provenance,
		ReusablePrefixParts:           []PartV2{{Kind: PartKindFocus, PartRef: "focus", Content: clone(input.FocusPrompt)}, {Kind: PartKindReview, PartRef: "question-generation-stage-prompt", Content: clone(input.ReviewPrompt)}},
		RequestSuffixParts:            []PartV2{{Kind: PartKindSourceContent, PartRef: "question-generation-task:" + input.TaskRef, Content: append(task, '\n')}},
		SourceAliases:                 []SourceAlias{}, Sources: []Source{}, RenderedReusablePrefix: []byte{}, RenderedRequest: []byte{},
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
		binding := *input.FixtureExecutionBinding
		value.FixtureExecutionBinding = &binding
	}
	wire, err := json.Marshal(value)
	return value, wire, err
}
