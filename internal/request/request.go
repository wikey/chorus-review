package request

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/responsecontract"
	"github.com/wikey/chorus-review/internal/store"
	"io"
	"strings"
	"unicode/utf8"
)

type Part struct {
	PartRef string `json:"part_ref"`
	Content []byte `json:"content"`
}

const (
	ExecutorRequestSchemaV5 = "chorus-review.executor-request.v5"
	ExecutorRequestSchemaV6 = "chorus-review.executor-request.v6"
	ExecutorRequestSchemaV7 = "chorus-review.executor-request.v7"
)
const SourcePresentationContractV1 = "chorus-review.source-presentation.v1\n"

const (
	PartKindPersona                  = "persona"
	PartKindFocus                    = "focus"
	PartKindRoleInstruction          = "role-instruction"
	PartKindReview                   = "review"
	PartKindPlanSupport              = "plan-support"
	PartKindGoalContract             = "goal-contract"
	PartKindSourceOpen               = "source-open"
	PartKindSourceContent            = "source-content"
	PartKindSourceClose              = "source-close"
	PartKindSectionBoundary          = "section-boundary"
	PartKindResponseContractGuidance = "response-contract-guidance"
	PartKindResponseAuthority        = "response-authority"
)

type PartV2 struct {
	Kind             string `json:"kind"`
	PartRef          string `json:"part_ref"`
	SemanticIdentity string `json:"semantic_identity,omitempty"`
	Content          []byte `json:"content"`
}

// ExecutorRequestV3 is the sole active realized-call request envelope. Run-local
// authority refs remain explicit request evidence but are excluded from the
// separate semantic cache key.
type ExecutorRequestV3 struct {
	SchemaVersion                 int                                `json:"schema_version"`
	RequestSchema                 string                             `json:"request_schema"`
	ProfileID                     string                             `json:"profile_id"`
	FocusID                       string                             `json:"focus_id"`
	RoleID                        string                             `json:"role_id"`
	AssignmentRef                 store.ContentRef                   `json:"assignment_ref"`
	AssignmentDecisionRef         store.ContentRef                   `json:"assignment_decision_ref"`
	ConstructionInputRefs         []ArtifactRef                      `json:"construction_input_refs"`
	Target                        catalog.ResolvedTarget             `json:"target"`
	ResolvedTargetRef             store.ContentRef                   `json:"resolved_target_ref"`
	ResponseContract              ResponseContract                   `json:"response_contract"`
	ConfigurationResolutionRef    store.ContentRef                   `json:"configuration_resolution_ref"`
	CanonicalResponseContractRef  store.ContentRef                   `json:"canonical_response_contract_ref"`
	GenerationProjectionRef       store.ContentRef                   `json:"generation_projection_ref"`
	ResponseAuthorityRef          store.ContentRef                   `json:"response_authority_ref"`
	EffectiveReviewInstructionRef *store.ContentRef                  `json:"effective_review_instruction_ref,omitempty"`
	BallotRoleInstructionRef      *store.ContentRef                  `json:"ballot_role_instruction_ref,omitempty"`
	CounselRoleInstructionRef     *store.ContentRef                  `json:"counsel_role_instruction_ref,omitempty"`
	OptionsRoleInstructionRef     *store.ContentRef                  `json:"options_role_instruction_ref,omitempty"`
	ReusablePrefixParts           []PartV2                           `json:"reusable_prefix_parts"`
	RequestSuffixParts            []PartV2                           `json:"request_suffix_parts"`
	SourceAliases                 []SourceAlias                      `json:"source_aliases"`
	Sources                       []Source                           `json:"sources"`
	RenderedReusablePrefix        []byte                             `json:"rendered_reusable_prefix"`
	RenderedRequest               []byte                             `json:"rendered_request"`
	FixtureExecutionBinding       *catalog.FixtureExecutionBindingV1 `json:"fixture_execution_binding,omitempty"`
	FreshInvocation               *FreshInvocation                   `json:"fresh_invocation,omitempty"`
}

type Source struct {
	SourceRef    string `json:"source_ref"`
	ArtifactRole string `json:"artifact_role"`
	Content      []byte `json:"content"`
}
type SourceAlias struct {
	Alias     string `json:"alias"`
	SourceRef string `json:"source_ref"`
}

const SubmitToolName = "submit_chorus_result"

const AuthorityInstruction = "\n\nInvoke `submit_chorus_result` exactly once and follow its parameter schema exactly. Return only that tool call, with no assistant prose. Preserve JSON types: arrays contain direct schema values, not JSON-encoded strings. Do not add another wrapper around the schema root."

// RenderOptionsObligationGuidance derives the line-oriented section solely from
// the selected generation schema.
func RenderOptionsObligationGuidance(schemaIdentity string, schema []byte) ([]byte, error) {
	obligations, issues := responsecontract.ExtractObligations(schemaIdentity, schema, responsecontract.ExtractOptions{LineProjection: true, RequireClosedAnchors: true})
	if len(issues) != 0 {
		messages := make([]string, len(issues))
		for i := range issues {
			messages[i] = issues[i].String()
		}
		return nil, errors.New(strings.Join(messages, "\n"))
	}
	var out bytes.Buffer
	out.WriteString("\n\nRequired response fields (derived from the submission schema):\n")
	for _, obligation := range obligations {
		out.WriteString("- " + obligation.Path)
		if len(obligation.Conditions) != 0 {
			out.WriteString(" [required when " + strings.Join(obligation.Conditions, "; ") + "]")
		}
		out.WriteString(" — " + obligation.Description + "\n")
	}
	return out.Bytes(), nil
}

type GenerationProjection struct {
	ProjectionRef          string `json:"projection_ref"`
	CanonicalSHA256        string `json:"canonical_sha256"`
	GenerationSchemaSHA256 string `json:"generation_schema_sha256"`
	GenerationSchema       []byte `json:"generation_schema"`
	Enforcement            string `json:"enforcement"`
}

type ModelResponseContract struct {
	ToolName             string
	AuthorityInstruction string
	CanonicalSchema      []byte
	GenerationProjection GenerationProjection
}

type SemanticPromptPart struct {
	Kind     string `json:"kind"`
	Identity string `json:"identity,omitempty"`
	PromptID string `json:"prompt_id,omitempty"`
	SHA256   string `json:"sha256"`
}

type PromptComponent struct {
	Kind     string
	Identity string
	Content  []byte
}

type ModelCallContextBinding struct {
	BindingSchema           string               `json:"binding_schema"`
	BindingRef              string               `json:"binding_ref"`
	ContextRef              string               `json:"context_ref"`
	SemanticPromptRef       string               `json:"semantic_prompt_ref"`
	SemanticPromptSHA256    string               `json:"semantic_prompt_sha256"`
	SemanticPromptParts     []SemanticPromptPart `json:"semantic_prompt_parts"`
	CanonicalSchemaRef      string               `json:"canonical_schema_ref"`
	CanonicalDecoderRef     string               `json:"canonical_decoder_ref"`
	GenerationProjectionRef string               `json:"generation_projection_ref"`
	SemanticValidatorRef    string               `json:"semantic_validator_ref"`
	SemanticPolicyRef       string               `json:"semantic_policy_ref"`
	SemanticPolicySHA256    string               `json:"semantic_policy_sha256"`
	SemanticPolicy          []byte               `json:"semantic_policy"`
}

type ResponseContract struct {
	ArtifactType         string                   `json:"artifact_type"`
	SHA256               string                   `json:"sha256"`
	ToolName             string                   `json:"tool_name"`
	CanonicalSchema      []byte                   `json:"canonical_schema"`
	GenerationProjection *GenerationProjection    `json:"generation_projection,omitempty"`
	ModelCallBinding     *ModelCallContextBinding `json:"model_call_binding,omitempty"`
}
type FreshInvocation struct {
	FreshnessRef string `json:"freshness_ref"`
	CacheRead    bool   `json:"cache_read"`
}
type PresentedSourceV2 struct {
	DurableSourceRef string
	Alias            string
	ArtifactRole     string
	Content          []byte
}

type ArtifactRef struct {
	ArtifactType string           `json:"artifact_type"`
	Content      store.ContentRef `json:"content"`
}

type ReviewConstructionInputV3 struct {
	ProfileID, FocusID            string
	PersonaPromptIdentity         string
	FocusPromptIdentity           string
	ReviewPromptIdentity          string
	Role                          catalog.Role
	Target                        catalog.ResolvedTarget
	AssignmentRef                 store.ContentRef
	AssignmentDecisionRef         store.ContentRef
	ConstructionInputRefs         []ArtifactRef
	ResolvedTargetRef             store.ContentRef
	ManagedMemberRefs             []store.ContentRef
	ConfigurationResolutionRef    store.ContentRef
	CanonicalResponseContractRef  store.ContentRef
	GenerationProjectionRef       store.ContentRef
	ResponseAuthorityRef          store.ContentRef
	SourcePresentationContractRef store.ContentRef
	PersonaPrompt, FocusPrompt    []byte
	ReviewPrompt, PlanSupport     []byte
	GoalContract                  []byte
	CanonicalSchema               []byte
	GenerationProjection          GenerationProjection
	ResponseAuthority             []byte
	SourcePresentationContract    []byte
	Sources                       []PresentedSourceV2
	FreshInvocation               *FreshInvocation
}

type sourcePresentationMetadataV1 struct {
	SourceRef    string `json:"source_ref"`
	ArtifactRole string `json:"artifact_role"`
}

func sourcePresentationOpenV1(alias, artifactRole string) ([]byte, error) {
	metadata, err := json.Marshal(sourcePresentationMetadataV1{SourceRef: alias, ArtifactRole: artifactRole})
	if err != nil {
		return nil, err
	}
	return append(append([]byte("\n\nCHORUS_SOURCE_V1 "), metadata...), '\n'), nil
}

// ExecutorRequestV5 is the successor request identity. The wire shape extends
// v3 by requiring a complete model-call binding inside response_contract.
type ExecutorRequestV5 = ExecutorRequestV3

// ExecutorRequestV6 advances the closed request identity because its resolved
// target embeds the environment-free launch-profile v2 shape.
type ExecutorRequestV6 = ExecutorRequestV3

// ExecutorRequestV7 binds current recorded parts, captured prompts, response
// guidance and fixture authority in one request envelope.
type ExecutorRequestV7 = ExecutorRequestV3
type ModelCallContextBindingV2 = ModelCallContextBinding

type ReviewConstructionInputV7 struct {
	ReviewConstructionInputV3
	FixtureExecutionBinding *catalog.FixtureExecutionBindingV1
	Prompts                 []catalog.CompiledPrompt
	TargetCatalogSource     catalog.TargetCatalogSource
}

// BuildForRoleV3 creates one role-specific Review request from captured
// configuration and source facts and returns its exact canonical/cache bytes.
func BuildForRoleV3(input ReviewConstructionInputV3) (ExecutorRequestV3, []byte, error) {
	if err := validatePresentedSourcesV2(input.Sources); err != nil {
		return ExecutorRequestV3{}, nil, err
	}
	if input.ProfileID == "" || input.FocusID == "" || input.Role.RoleID == "" || input.Target.TargetRef == "" || input.Target.WiringKind == "" {
		return ExecutorRequestV3{}, nil, errors.New("incomplete successor Review construction")
	}
	targetBytes, err := json.Marshal(input.Target)
	if err != nil {
		return ExecutorRequestV3{}, nil, err
	}
	if !contentRefMatches(input.ResolvedTargetRef, targetBytes) || !contentRefMatches(input.CanonicalResponseContractRef, input.CanonicalSchema) || !contentRefMatches(input.GenerationProjectionRef, input.GenerationProjection.GenerationSchema) || !contentRefMatches(input.ResponseAuthorityRef, input.ResponseAuthority) || !contentRefMatches(input.SourcePresentationContractRef, input.SourcePresentationContract) || string(input.SourcePresentationContract) != SourcePresentationContractV1 || !validRequestContentRef(input.ConfigurationResolutionRef) || !validRequestContentRef(input.AssignmentRef) || !validRequestContentRef(input.AssignmentDecisionRef) || len(input.ConstructionInputRefs) == 0 {
		return ExecutorRequestV3{}, nil, errors.New("successor Review construction ref mismatch")
	}
	canonicalSum := sha256.Sum256(input.CanonicalSchema)
	projectionSum := sha256.Sum256(input.GenerationProjection.GenerationSchema)
	canonicalDigest, projectionDigest := "sha256:"+hex.EncodeToString(canonicalSum[:]), "sha256:"+hex.EncodeToString(projectionSum[:])
	if input.GenerationProjection.ProjectionRef == "" || input.GenerationProjection.CanonicalSHA256 != canonicalDigest || input.GenerationProjection.GenerationSchemaSHA256 != projectionDigest || len(input.CanonicalSchema) == 0 || !json.Valid(input.CanonicalSchema) || len(input.GenerationProjection.GenerationSchema) == 0 || !json.Valid(input.GenerationProjection.GenerationSchema) {
		return ExecutorRequestV3{}, nil, errors.New("invalid explicit successor response contract")
	}
	contract := ModelResponseContract{ToolName: SubmitToolName, AuthorityInstruction: string(input.ResponseAuthority), CanonicalSchema: clone(input.CanonicalSchema), GenerationProjection: input.GenerationProjection}
	envelope := ExecutorRequestV3{SchemaVersion: 5, RequestSchema: ExecutorRequestSchemaV5, ProfileID: input.ProfileID, FocusID: input.FocusID, RoleID: input.Role.RoleID, AssignmentRef: input.AssignmentRef, AssignmentDecisionRef: input.AssignmentDecisionRef, ConstructionInputRefs: append([]ArtifactRef{}, input.ConstructionInputRefs...), Target: input.Target, ResolvedTargetRef: input.ResolvedTargetRef, ResponseContract: responseContract("chorus-review.review-response.v1", contract), ConfigurationResolutionRef: input.ConfigurationResolutionRef, CanonicalResponseContractRef: input.CanonicalResponseContractRef, GenerationProjectionRef: input.GenerationProjectionRef, ResponseAuthorityRef: input.ResponseAuthorityRef, ReusablePrefixParts: []PartV2{{Kind: PartKindPersona, PartRef: "persona", Content: clone(input.PersonaPrompt)}, {Kind: PartKindFocus, PartRef: "focus", Content: clone(input.FocusPrompt)}}, RequestSuffixParts: []PartV2{{Kind: PartKindRoleInstruction, PartRef: "role-instruction", Content: []byte(input.Role.Instruction)}, {Kind: PartKindReview, PartRef: "review", Content: clone(input.ReviewPrompt)}}, SourceAliases: []SourceAlias{}, Sources: []Source{}, RenderedReusablePrefix: []byte{}, RenderedRequest: []byte{}, FreshInvocation: input.FreshInvocation}
	if len(input.PlanSupport) > 0 {
		envelope.RequestSuffixParts = append(envelope.RequestSuffixParts, PartV2{Kind: PartKindPlanSupport, PartRef: "plan-support", Content: clone(input.PlanSupport)})
	}
	if len(input.GoalContract) > 0 {
		envelope.RequestSuffixParts = append(envelope.RequestSuffixParts, PartV2{Kind: PartKindGoalContract, PartRef: "goal-contract", Content: clone(input.GoalContract)})
	}
	for _, source := range input.Sources {
		if source.Content == nil {
			continue
		}
		open, err := sourcePresentationOpenV1(source.Alias, source.ArtifactRole)
		if err != nil {
			return ExecutorRequestV3{}, nil, err
		}
		envelope.RequestSuffixParts = append(envelope.RequestSuffixParts,
			PartV2{Kind: PartKindSourceOpen, PartRef: "source-open:" + source.DurableSourceRef, Content: open},
			PartV2{Kind: PartKindSourceContent, PartRef: "source:" + source.DurableSourceRef, Content: clone(source.Content)},
			PartV2{Kind: PartKindSourceClose, PartRef: "source-close:" + source.DurableSourceRef, Content: []byte("\nCHORUS_SOURCE_V1_END\n")})
		envelope.SourceAliases = append(envelope.SourceAliases, SourceAlias{Alias: source.Alias, SourceRef: source.DurableSourceRef})
		envelope.Sources = append(envelope.Sources, Source{SourceRef: source.DurableSourceRef, ArtifactRole: source.ArtifactRole, Content: clone(source.Content)})
	}
	envelope.RequestSuffixParts = append(envelope.RequestSuffixParts, PartV2{Kind: PartKindResponseAuthority, PartRef: "response-authority", Content: clone(input.ResponseAuthority)})
	for _, part := range envelope.ReusablePrefixParts {
		envelope.RenderedReusablePrefix = append(envelope.RenderedReusablePrefix, part.Content...)
	}
	envelope.RenderedRequest = append(envelope.RenderedRequest, envelope.RenderedReusablePrefix...)
	for _, part := range envelope.RequestSuffixParts {
		envelope.RenderedRequest = append(envelope.RenderedRequest, part.Content...)
	}
	if err := validateExecutorRequestBase(envelope); err != nil {
		return ExecutorRequestV3{}, nil, err
	}
	canonical, err := json.Marshal(envelope)
	return envelope, canonical, err
}

func validatePresentedSourcesV2(sources []PresentedSourceV2) error {
	aliases, durable := map[string]bool{}, map[string]bool{}
	for _, source := range sources {
		identity := source.DurableSourceRef
		if identity == "" || !utf8.ValidString(identity) {
			return errors.New("source durable identity is empty or invalid UTF-8")
		}
		if durable[identity] {
			return fmt.Errorf("source %s durable ref is duplicate", identity)
		}
		durable[identity] = true
		if source.Alias == "" || !utf8.ValidString(source.Alias) || aliases[source.Alias] {
			return fmt.Errorf("source %s alias is empty, duplicate, or invalid UTF-8", identity)
		}
		aliases[source.Alias] = true
		if source.ArtifactRole == "" || !utf8.ValidString(source.ArtifactRole) {
			return fmt.Errorf("source %s artifact_role is empty or invalid UTF-8", identity)
		}
		if source.Content != nil && !utf8.Valid(source.Content) {
			return fmt.Errorf("source %s content is invalid UTF-8", identity)
		}
	}
	return nil
}

func contentRefMatches(ref store.ContentRef, data []byte) bool {
	sum := sha256.Sum256(data)
	return ref.BlobRef == "sha256:"+hex.EncodeToString(sum[:]) && ref.ByteLength == int64(len(data))
}

func DecodeExecutorRequest(data []byte) (ExecutorRequestV7, error) {
	return DecodeExecutorRequestV7(data)
}

func DecodeExecutorRequestV7(data []byte) (ExecutorRequestV7, error) {
	var value ExecutorRequestV7
	if err := decodeStrictJSONValue(data, &value); err != nil {
		return ExecutorRequestV7{}, err
	}
	if err := ValidateExecutorRequestV7(value); err != nil {
		return ExecutorRequestV7{}, err
	}
	return value, nil
}

func ValidateExecutorRequestV7(value ExecutorRequestV7) error {
	if err := validateExecutorRequestBound(value, 7, ExecutorRequestSchemaV7, true, catalog.ModelCallContextBindingSchemaV2, true); err != nil {
		return err
	}
	return validateCurrentV7PartLayout(value)
}

// Review and downstream calls have distinct closed layouts under the same v7
// identity; admitting an arbitrary union would not compose their contracts.
func validateCurrentV7PartLayout(value ExecutorRequestV7) error {
	binding := value.ResponseContract.ModelCallBinding
	if binding.ContextRef == catalog.ContextReview {
		prefix, suffix := value.ReusablePrefixParts, value.RequestSuffixParts
		if len(prefix) != 2 || prefix[0].Kind != PartKindPersona || prefix[0].PartRef != "persona" || prefix[1].Kind != PartKindFocus || prefix[1].PartRef != "focus" || len(suffix) < 3 || suffix[0].Kind != PartKindRoleInstruction || suffix[0].PartRef != "role-instruction" || suffix[1].Kind != PartKindReview || suffix[1].PartRef != "review" {
			return errors.New("invalid Review request v7 closed part layout")
		}
		index := 2
		for _, optional := range []struct{ kind, ref string }{{PartKindPlanSupport, "plan-support"}, {PartKindGoalContract, "goal-contract"}} {
			if index < len(suffix) && suffix[index].Kind == optional.kind && suffix[index].PartRef == optional.ref {
				index++
			}
		}
		if len(suffix)-index != len(value.Sources)*3+1 || suffix[len(suffix)-1].Kind != PartKindResponseAuthority || suffix[len(suffix)-1].PartRef != "response-authority" {
			return errors.New("invalid Review request v7 suffix layout")
		}
	} else {
		options := value.ResponseContract.ArtifactType == catalog.OptionCandidatesArtifactType || value.ResponseContract.ArtifactType == catalog.OptionEvaluationsArtifactType
		want := []struct{ kind, ref, content string }{{PartKindSectionBoundary, "stage-role-boundary", "\n\nRole lens:\n"}, {PartKindRoleInstruction, "stage-role-instruction", ""}, {PartKindSectionBoundary, "stage-input-boundary", "\n\nStage input:\n"}, {PartKindSourceContent, "stage-input:", ""}}
		if options {
			want = append(want, struct{ kind, ref, content string }{PartKindResponseContractGuidance, "stage-response-contract-guidance", ""})
		}
		want = append(want, struct{ kind, ref, content string }{PartKindResponseAuthority, "stage-response-authority", AuthorityInstruction})
		if len(value.ReusablePrefixParts) != 1 || value.ReusablePrefixParts[0].Kind != PartKindReview || value.ReusablePrefixParts[0].PartRef != "stage-prompt" || len(value.ReusablePrefixParts[0].Content) == 0 || len(value.RequestSuffixParts) != len(want) {
			return errors.New("invalid downstream request v7 closed part layout")
		}
		for i, expected := range want {
			part := value.RequestSuffixParts[i]
			if part.Kind != expected.kind || (expected.ref == "stage-input:" && (!strings.HasPrefix(part.PartRef, expected.ref) || len(part.PartRef) == len(expected.ref))) || (expected.ref != "stage-input:" && part.PartRef != expected.ref) || len(part.Content) == 0 || (expected.content != "" && string(part.Content) != expected.content) || (part.Kind != PartKindReview && part.Kind != PartKindResponseAuthority && part.SemanticIdentity != "") {
				return errors.New("invalid downstream request v7 suffix part")
			}
		}
		if options {
			guidance, err := RenderOptionsObligationGuidance(value.ResponseContract.GenerationProjection.ProjectionRef, value.ResponseContract.GenerationProjection.GenerationSchema)
			if err != nil || !bytes.Equal(guidance, value.RequestSuffixParts[4].Content) {
				return errors.New("executor request v7 guidance differs from selected schema")
			}
		}
	}
	suffix := value.RequestSuffixParts
	if !bytes.Equal(suffix[len(suffix)-1].Content, []byte(AuthorityInstruction)) || !contentRefMatches(value.ResponseAuthorityRef, suffix[len(suffix)-1].Content) || !bytes.Equal(value.RenderedReusablePrefix, joinPartContent(value.ReusablePrefixParts)) || !bytes.Equal(value.RenderedRequest, joinPartContent(append(append([]PartV2{}, value.ReusablePrefixParts...), suffix...))) {
		return errors.New("executor request v7 rendering equation failed")
	}
	return nil
}

func validateExecutorRequestBound(value ExecutorRequestV3, version int, identity string, profileV2 bool, bindingSchema string, allowFixture bool) error {
	if value.SchemaVersion != version || value.RequestSchema != identity || value.ResponseContract.ModelCallBinding == nil {
		return fmt.Errorf("invalid executor request v%d identity", version)
	}
	if !allowFixture && value.FixtureExecutionBinding != nil {
		return fmt.Errorf("executor request v%d cannot carry fixture execution binding", version)
	}
	if profileV2 {
		if _, err := inference.ValidateProfilesV2([]inference.LaunchProfile{value.Target.Client}); err != nil {
			return fmt.Errorf("executor request v%d target: %w", version, err)
		}
	}
	base := value
	base.ReusablePrefixParts, base.RequestSuffixParts = clonePartsWithoutSemanticIdentity(value.ReusablePrefixParts), clonePartsWithoutSemanticIdentity(value.RequestSuffixParts)
	if err := validateExecutorRequestBaseForVersion(base, allowFixture); err != nil {
		return err
	}
	var contractErr error
	if version <= 6 {
		contractErr = validateRequestResponseContract(value.ResponseContract, value.Target, true)
	} else {
		contractErr = validateResponseContractForBinding(value.ResponseContract, value.Target, bindingSchema)
	}
	if err := contractErr; err != nil {
		return err
	}
	components := executorPromptComponents(value)
	for _, component := range components {
		if component.Kind == "role-instruction" && !strings.HasPrefix(component.Identity, "role-instruction:"+value.RoleID+"@") {
			return errors.New("role instruction semantic identity does not match request role")
		}
	}
	if len(components) != len(value.ResponseContract.ModelCallBinding.SemanticPromptParts) {
		return errors.New("executor request v4 semantic prompt composition is incomplete")
	}
	var bindingErr error
	if version <= 6 {
		bindingErr = validateModelCallBinding(value.ResponseContract, components, version == 6, true)
	} else {
		bindingErr = validateModelCallBindingForSchema(value.ResponseContract, components, bindingSchema)
	}
	if err := bindingErr; err != nil {
		return err
	}
	if !allowFixture {
		return nil
	}
	if err := validateSuccessorTarget(value.Target, value.ResponseContract.GenerationProjection.ProjectionRef); err != nil {
		return err
	}
	if value.Target.ClientRef != value.Target.Client.ClientRef || value.Target.WiringKind != value.Target.Client.WiringKind {
		return errors.New("executor request v7 target/client identity mismatch")
	}
	profileDigest, err := inference.ProfileDigest(value.Target.Client)
	if err != nil || value.Target.ClientProfileSHA256 != profileDigest {
		return errors.New("executor request v7 client profile digest mismatch")
	}
	targetBytes, err := json.Marshal(value.Target)
	if err != nil || !contentRefMatches(value.ResolvedTargetRef, targetBytes) {
		return errors.New("executor request v7 resolved target ref mismatch")
	}
	fixtureTarget := value.Target.WiringKind == inference.WiringInProcessFixture
	if fixtureTarget != (value.FixtureExecutionBinding != nil) {
		return errors.New("executor request v7 fixture binding presence mismatch")
	}
	if value.FixtureExecutionBinding != nil {
		if err := value.FixtureExecutionBinding.Validate(); err != nil {
			return err
		}
		if value.Target.Provider != "" || value.Target.API != "" {
			return errors.New("executor request v7 fixture target has provider or API authority")
		}
	}
	if value.FreshInvocation != nil && (value.FreshInvocation.FreshnessRef == "" || value.FreshInvocation.CacheRead) {
		return errors.New("executor request v7 fresh invocation is invalid")
	}
	var renderedPrefix, rendered []byte
	for _, part := range value.ReusablePrefixParts {
		renderedPrefix = append(renderedPrefix, part.Content...)
	}
	rendered = append(rendered, renderedPrefix...)
	var authority []byte
	for _, part := range value.RequestSuffixParts {
		rendered = append(rendered, part.Content...)
		if part.Kind == PartKindResponseAuthority {
			if authority != nil {
				return errors.New("executor request v7 has duplicate response authority")
			}
			authority = part.Content
		}
	}
	if !bytes.Equal(renderedPrefix, value.RenderedReusablePrefix) || !bytes.Equal(rendered, value.RenderedRequest) || authority == nil || !contentRefMatches(value.ResponseAuthorityRef, authority) {
		return errors.New("executor request v7 rendered or authority bytes mismatch")
	}
	return nil
}

func validateExecutorRequestBase(value ExecutorRequestV5) error {
	return validateExecutorRequestBaseForVersion(value, false)
}
func validateExecutorRequestBaseForVersion(value ExecutorRequestV5, v7 bool) error {
	if value.ProfileID == "" || value.FocusID == "" || value.RoleID == "" || value.Target.TargetRef == "" || value.Target.WiringKind == "" || !validRequestContentRef(value.AssignmentRef) || !validRequestContentRef(value.AssignmentDecisionRef) || len(value.ConstructionInputRefs) == 0 {
		return errors.New("invalid executor request identity")
	}
	if value.ResponseContract.GenerationProjection == nil || !contentRefMatches(value.CanonicalResponseContractRef, value.ResponseContract.CanonicalSchema) || !contentRefMatches(value.GenerationProjectionRef, value.ResponseContract.GenerationProjection.GenerationSchema) {
		return errors.New("executor request v2 response contract/ref mismatch")
	}
	refs := []store.ContentRef{value.AssignmentRef, value.AssignmentDecisionRef, value.ResolvedTargetRef, value.ConfigurationResolutionRef, value.CanonicalResponseContractRef, value.GenerationProjectionRef, value.ResponseAuthorityRef}
	for _, input := range value.ConstructionInputRefs {
		if input.ArtifactType == "" {
			return errors.New("executor request v3 construction input type is empty")
		}
		refs = append(refs, input.Content)
	}
	lengths := map[string]int64{}
	for _, ref := range refs {
		if !validRequestContentRef(ref) {
			return errors.New("missing executor request v3 ref")
		}
		if prior, ok := lengths[ref.BlobRef]; ok && prior != ref.ByteLength {
			return errors.New("digest-inconsistent executor request v3 ref")
		}
		lengths[ref.BlobRef] = ref.ByteLength
	}
	sourceRefs := map[string]bool{}
	for _, source := range value.Sources {
		if source.SourceRef == "" || sourceRefs[source.SourceRef] || !utf8.ValidString(source.SourceRef) || source.ArtifactRole == "" || !utf8.ValidString(source.ArtifactRole) || !utf8.Valid(source.Content) {
			return errors.New("invalid or duplicate executor request v3 source")
		}
		sourceRefs[source.SourceRef] = true
	}
	aliases, aliasedSources := map[string]bool{}, map[string]bool{}
	for _, alias := range value.SourceAliases {
		if alias.Alias == "" || !utf8.ValidString(alias.Alias) || aliases[alias.Alias] || !sourceRefs[alias.SourceRef] || aliasedSources[alias.SourceRef] {
			return errors.New("invalid or non-bijective executor request v3 alias map")
		}
		aliases[alias.Alias], aliasedSources[alias.SourceRef] = true, true
	}
	if len(aliases) != len(sourceRefs) {
		return errors.New("incomplete executor request v3 alias map")
	}
	seen := map[string]bool{}
	for _, part := range append(append([]PartV2{}, value.ReusablePrefixParts...), value.RequestSuffixParts...) {
		if part.PartRef == "" || part.SemanticIdentity != "" || seen[part.PartRef] || (!validPartKind(part.Kind) && !(v7 && validV7PartKind(part.Kind))) {
			return errors.New("invalid or duplicate executor request v3 part")
		}
		seen[part.PartRef] = true
	}
	if value.ReusablePrefixParts == nil || value.RequestSuffixParts == nil || value.SourceAliases == nil || value.Sources == nil || value.RenderedReusablePrefix == nil || value.RenderedRequest == nil {
		return errors.New("nil executor request v3 collection")
	}
	if err := validateSourcePresentationV1(value); err != nil {
		return err
	}
	return nil
}

func validateSourcePresentationV1(value ExecutorRequestV3) error {
	isSourceMarker := func(part PartV2) bool {
		return part.Kind == PartKindSourceOpen || part.Kind == PartKindSourceClose || strings.HasPrefix(part.PartRef, "source-open:") || strings.HasPrefix(part.PartRef, "source:") || strings.HasPrefix(part.PartRef, "source-close:")
	}
	for _, part := range value.ReusablePrefixParts {
		if isSourceMarker(part) {
			return errors.New("executor request source presentation is outside the request suffix")
		}
	}
	start := -1
	for index, part := range value.RequestSuffixParts {
		if isSourceMarker(part) {
			start = index
			break
		}
	}
	presentationLength := len(value.Sources) * 3
	if len(value.SourceAliases) != len(value.Sources) ||
		(presentationLength == 0 && start >= 0) ||
		(presentationLength > 0 && (start < 0 || start+presentationLength > len(value.RequestSuffixParts))) {
		return errors.New("executor request source presentation is incomplete")
	}
	if presentationLength == 0 {
		return nil
	}
	for index, part := range value.RequestSuffixParts {
		if isSourceMarker(part) != (index >= start && index < start+presentationLength) {
			return errors.New("executor request source presentation is not one contiguous suffix block")
		}
	}
	presentation := value.RequestSuffixParts[start : start+presentationLength]
	for index, source := range value.Sources {
		alias := value.SourceAliases[index]
		if source.Content == nil || alias.SourceRef != source.SourceRef {
			return errors.New("executor request source presentation differs from typed sources")
		}
		open, err := sourcePresentationOpenV1(alias.Alias, source.ArtifactRole)
		if err != nil {
			return err
		}
		parts := presentation[index*3 : index*3+3]
		if parts[0].Kind != PartKindSourceOpen || parts[0].PartRef != "source-open:"+source.SourceRef || !bytes.Equal(parts[0].Content, open) ||
			parts[1].Kind != PartKindSourceContent || parts[1].PartRef != "source:"+source.SourceRef || parts[1].Content == nil || !bytes.Equal(parts[1].Content, source.Content) ||
			parts[2].Kind != PartKindSourceClose || parts[2].PartRef != "source-close:"+source.SourceRef || !bytes.Equal(parts[2].Content, []byte("\nCHORUS_SOURCE_V1_END\n")) {
			return errors.New("executor request source presentation differs from typed sources")
		}
	}
	return nil
}

// SemanticCacheKeyV5 deliberately excludes assignment, decision,
// configuration-resolution, and freshness identity. Those remain attempt
// authority/evidence rather than semantic reuse identity.
type SemanticCacheKeyV5 struct {
	CacheKeySchema         string                 `json:"cache_key_schema"`
	ProfileID              string                 `json:"profile_id"`
	FocusID                string                 `json:"focus_id"`
	RoleID                 string                 `json:"role_id"`
	ConcreteTarget         catalog.ResolvedTarget `json:"concrete_target"`
	ConstructionInputRefs  []ArtifactRef          `json:"construction_input_refs"`
	ResponseContract       ResponseContract       `json:"response_contract"`
	RenderedReusablePrefix []byte                 `json:"rendered_reusable_prefix"`
	RenderedRequest        []byte                 `json:"rendered_request"`
}

// SemanticCacheKeyV6 advances with the concrete environment-free target/profile.
type SemanticCacheKeyV6 = SemanticCacheKeyV5

// SemanticCacheKeyV7 retains effective rendered bytes and fixture identity.
const SemanticCacheKeySchemaV7 = "chorus-review.semantic-cache-key.v7"

type FixtureExecutionCacheIdentityV1 struct {
	TargetCatalogSource catalog.TargetCatalogSource `json:"target_catalog_source"`
	BehaviorIdentity    string                      `json:"behavior_identity"`
}

type SemanticCacheKeyV7 struct {
	CacheKeySchema           string                           `json:"cache_key_schema"`
	ProfileID                string                           `json:"profile_id"`
	FocusID                  string                           `json:"focus_id"`
	RoleID                   string                           `json:"role_id"`
	ConcreteTarget           catalog.ResolvedTarget           `json:"concrete_target"`
	ConstructionInputRefs    []ArtifactRef                    `json:"construction_input_refs"`
	ResponseContract         ResponseContract                 `json:"response_contract"`
	RenderedReusablePrefix   []byte                           `json:"rendered_reusable_prefix"`
	RenderedRequest          []byte                           `json:"rendered_request"`
	FixtureExecutionIdentity *FixtureExecutionCacheIdentityV1 `json:"fixture_execution_identity,omitempty"`
}

func joinPartContent(parts []PartV2) []byte {
	var out []byte
	for _, part := range parts {
		out = append(out, part.Content...)
	}
	return out
}
func validV7PartKind(kind string) bool {
	return kind == PartKindSectionBoundary || kind == PartKindResponseContractGuidance
}

func validateSuccessorTarget(target catalog.ResolvedTarget, projection string) error {
	if target.Model == "" || len(target.SupportedProjectionRefs) == 0 {
		return errors.New("successor target model and supported projections are required")
	}
	seen := make(map[string]bool, len(target.SupportedProjectionRefs))
	supported := false
	for _, ref := range target.SupportedProjectionRefs {
		if ref == "" || seen[ref] {
			return errors.New("successor target supported projections contain an empty or duplicate ref")
		}
		seen[ref] = true
		supported = supported || ref == projection
	}
	if !supported {
		return errors.New("successor target does not support the response projection")
	}
	return nil
}

func validPartKind(kind string) bool {
	switch kind {
	case PartKindPersona, PartKindFocus, PartKindRoleInstruction, PartKindReview, PartKindPlanSupport, PartKindGoalContract, PartKindSourceOpen, PartKindSourceContent, PartKindSourceClose, PartKindResponseAuthority:
		return true
	default:
		return false
	}
}

func validRequestContentRef(ref store.ContentRef) bool {
	if len(ref.BlobRef) != 71 || !strings.HasPrefix(ref.BlobRef, "sha256:") || ref.ByteLength < 0 {
		return false
	}
	_, err := hex.DecodeString(strings.TrimPrefix(ref.BlobRef, "sha256:"))
	return err == nil
}

type StageEnvelope struct {
	SchemaVersion    int                    `json:"schema_version"`
	StageRef         string                 `json:"stage_ref"`
	TaskRef          string                 `json:"task_ref"`
	RoleID           string                 `json:"role_id"`
	Target           catalog.ResolvedTarget `json:"target"`
	ResponseContract ResponseContract       `json:"response_contract"`
	Prompt           []byte                 `json:"prompt"`
	Input            []byte                 `json:"input"`
	RenderedPrefix   []byte                 `json:"rendered_prefix"`
	RenderedSuffix   []byte                 `json:"rendered_suffix"`
	RenderedRequest  []byte                 `json:"rendered_request"`
}

// ProjectCapturedModelResponseContractV8 copies the admitted schema, projection
// and authority for request construction. Target selection owns compatibility
// and enforcement. The returned byte slices are independent of the inputs.
func ProjectCapturedModelResponseContractV8(canonical []byte, projection GenerationProjection, authority []byte) ModelResponseContract {
	cloned := projection
	cloned.GenerationSchema = clone(projection.GenerationSchema)
	return ModelResponseContract{
		ToolName: SubmitToolName, AuthorityInstruction: string(clone(authority)),
		CanonicalSchema: clone(canonical), GenerationProjection: cloned,
	}
}

func responseContract(artifactType string, contract ModelResponseContract) ResponseContract {
	sum := sha256.Sum256(contract.CanonicalSchema)
	projection := contract.GenerationProjection
	projection.GenerationSchema = clone(projection.GenerationSchema)
	return ResponseContract{
		ArtifactType: artifactType, SHA256: "sha256:" + hex.EncodeToString(sum[:]), ToolName: contract.ToolName,
		CanonicalSchema: clone(contract.CanonicalSchema), GenerationProjection: &projection,
	}
}

// ValidateResponseContract rechecks the complete request-local identity before
// process launch. Historical decoded envelopes may omit generation_projection,
// but newly dispatched requests may not.
func ValidateResponseContract(contract ResponseContract, target catalog.ResolvedTarget) error {
	return validateResponseContractForBinding(contract, target, catalog.ModelCallContextBindingSchemaV1)
}

func ValidateResponseContractV2(contract ResponseContract, target catalog.ResolvedTarget) error {
	return validateResponseContractForBinding(contract, target, catalog.ModelCallContextBindingSchemaV2)
}

func ValidateResponseContractV3(contract ResponseContract, target catalog.ResolvedTarget) error {
	return validateResponseContractForBinding(contract, target, catalog.ModelCallContextBindingSchemaV3)
}

func validateResponseContractForBinding(contract ResponseContract, target catalog.ResolvedTarget, bindingSchema string) error {
	if contract.ToolName != SubmitToolName || contract.GenerationProjection == nil {
		return errors.New("new model request requires the standard tool and generation projection")
	}
	mapping, err := catalog.GenerationContractFor(contract.ArtifactType)
	if contract.ModelCallBinding != nil {
		mapping, err = catalog.GenerationContractForContext(contract.ArtifactType, contract.ModelCallBinding.ContextRef)
	}
	if err != nil {
		return err
	}
	if err = catalog.ValidateGenerationContract(mapping, contract.CanonicalSchema); err != nil {
		return err
	}
	projection := contract.GenerationProjection
	canonicalDigest := "sha256:" + mapping.CanonicalSHA256
	generationDigest := "sha256:" + mapping.ProjectionSHA256
	if contract.SHA256 != canonicalDigest || projection.CanonicalSHA256 != canonicalDigest ||
		projection.ProjectionRef != mapping.ProjectionRef || projection.GenerationSchemaSHA256 != generationDigest ||
		!bytes.Equal(projection.GenerationSchema, mapping.ProjectionBytes) {
		return errors.New("response contract canonical/projection identity mismatch")
	}
	enforcement, err := catalog.GenerationEnforcementFor(target, contract.ArtifactType)
	if err != nil {
		return err
	}
	if projection.Enforcement != enforcement {
		return errors.New("response contract has illegal executor enforcement")
	}
	if contract.ModelCallBinding != nil {
		if err = validateModelCallBindingForSchema(contract, nil, bindingSchema); err != nil {
			return err
		}
	}
	return nil
}

var predecessorResponseContractDigests = map[string][2]string{
	catalog.ContextReview:                   {"sha256:d5766bd2a3e7ef9dfb3fd326811b593eb2f4ce1febddc1014deba035cf80a202", "sha256:007e67f1d1910ae24104def76b06f2421a9d2575adeab6f694a73219779f63bc"},
	catalog.ContextGrouping:                 {"sha256:adfd68e8130ee37f3aff48dfcbaeee69dbde02535261c8114d214a8da038a220", "sha256:bf0408a80169edc22f8bc795c7cca0d5edded6ee64643d73e17b96d6447f295d"},
	catalog.ContextFramingBallot:            {"sha256:1476ea823fef08782d5dc703885882a376cb11d90ea9fa4a804773614813a491", "sha256:10a8e68942c7528fddbfc35f2f98ceb2cd51baee489b68146d0684770dcd8603"},
	catalog.ContextOptionCandidatesImplicit: {"sha256:ec54ec2a3c781539d460eefe621a45f4c389f949df64dbd1394dab2f764bcc28", "sha256:1e37b28f5ef0fe224ced4998d3c0aafae3fc6210860c27f2bd0716f128181446"},
	catalog.ContextOptionCandidatesGeneral:  {"sha256:ec54ec2a3c781539d460eefe621a45f4c389f949df64dbd1394dab2f764bcc28", "sha256:790eefd90da59190bd820572e7d8ddbbe8c3c7e21755921fad590b907255272b"},
	catalog.ContextOptionCandidatesAssigned: {"sha256:ec54ec2a3c781539d460eefe621a45f4c389f949df64dbd1394dab2f764bcc28", "sha256:0810ca67664d7a0276614977728925bac5d42f203183bb667c4971f4ddd36798"},
	catalog.ContextOptionEvaluations:        {"sha256:a973bc79c0f5d93a6e497a3175f87df0917f08b77ffe983d45b2a5b758e42c5b", "sha256:26cb8d93216e0c875084e9285810e6ec281d8ecfebcf752f698012f51380acb2"},
}

func validateRequestResponseContract(contract ResponseContract, target catalog.ResolvedTarget, historical bool) error {
	if err := ValidateResponseContract(contract, target); err == nil || !historical {
		return err
	}
	projection := contract.GenerationProjection
	if contract.ToolName != SubmitToolName || projection == nil || contract.ModelCallBinding == nil || !json.Valid(contract.CanonicalSchema) || !json.Valid(projection.GenerationSchema) || contract.SHA256 != digest(contract.CanonicalSchema) || projection.CanonicalSHA256 != contract.SHA256 || projection.GenerationSchemaSHA256 != digest(projection.GenerationSchema) {
		return errors.New("historical response contract identity mismatch")
	}
	expected, ok := predecessorResponseContractDigests[contract.ModelCallBinding.ContextRef]
	if !ok || expected != [2]string{contract.SHA256, projection.GenerationSchemaSHA256} {
		return errors.New("historical response contract identity mismatch")
	}
	enforcement, err := catalog.GenerationEnforcementFor(target, contract.ArtifactType)
	if err != nil {
		return err
	}
	if projection.Enforcement != enforcement {
		return errors.New("historical response contract has illegal executor enforcement")
	}
	return nil
}

func buildModelCallBindingForSchema(context string, contract ResponseContract, components []PromptComponent, bindingSchema string) (ModelCallContextBinding, error) {
	return buildModelCallBindingForSchemaBound(context, contract, components, bindingSchema, false)
}

func buildModelCallBindingForSchemaBound(context string, contract ResponseContract, components []PromptComponent, bindingSchema string, legacyFraming bool) (ModelCallContextBinding, error) {
	static, err := catalog.ModelCallContractForArtifact(context, contract.ArtifactType)
	if err != nil {
		return ModelCallContextBinding{}, err
	}
	if contract.ArtifactType != static.ArtifactType || contract.GenerationProjection == nil || contract.GenerationProjection.ProjectionRef != static.ProjectionRef {
		return ModelCallContextBinding{}, errors.New("model-call context does not match response contract")
	}
	if len(components) != len(static.AdmissiblePromptKinds) {
		return ModelCallContextBinding{}, errors.New("semantic prompt composition has wrong cardinality")
	}
	for i, component := range components {
		admitted := promptComponentAllowed(context, component, legacyFraming, false)
		if bindingSchema == catalog.ModelCallContextBindingSchemaV2 {
			admitted = catalog.PromptComponentAdmittedV2(context, component.Kind, component.Identity, component.Content)
		} else if bindingSchema == catalog.ModelCallContextBindingSchemaV3 {
			admitted = catalog.PromptComponentAdmittedV3(context, component.Kind, component.Identity, component.Content)
		}
		if component.Kind != static.AdmissiblePromptKinds[i] || !admitted || len(component.Content) == 0 {
			return ModelCallContextBinding{}, errors.New("semantic prompt component is not admitted by context")
		}
	}
	return projectModelCallBinding(context, static, components, bindingSchema)
}

// projectModelCallBinding is the pure binding-part/metadata projection shared
// by guarded callers and native captured construction: it records each
// component's identity and digest together with the build-owned static
// context metadata. It performs no captured comparison and no
// prompt-component admission; callers own those checks where an external
// boundary exists.
func projectModelCallBinding(context string, static catalog.StaticModelCallContract, components []PromptComponent, bindingSchema string) (ModelCallContextBinding, error) {
	parts := make([]SemanticPromptPart, 0, len(components))
	for _, component := range components {
		part := SemanticPromptPart{Kind: component.Kind, Identity: component.Identity, SHA256: digest(component.Content)}
		if bindingSchema == catalog.ModelCallContextBindingSchemaV3 && (component.Kind == "persona" || component.Kind == "focus" || component.Kind == "profile-review" || component.Kind == "stage-prompt") {
			part.Identity, part.PromptID = "", component.Identity
		}
		parts = append(parts, part)
	}
	partsBytes, err := json.Marshal(parts)
	if err != nil {
		return ModelCallContextBinding{}, err
	}
	return ModelCallContextBinding{
		BindingSchema: bindingSchema, BindingRef: static.BindingRef, ContextRef: static.ContextRef,
		SemanticPromptRef: digest(partsBytes), SemanticPromptSHA256: digest(joinPromptComponents(components)), SemanticPromptParts: parts,
		CanonicalSchemaRef: static.ArtifactType, CanonicalDecoderRef: static.CanonicalDecoderRef, GenerationProjectionRef: static.ProjectionRef,
		SemanticValidatorRef: static.SemanticValidatorRef, SemanticPolicyRef: static.SemanticPolicyRef,
		SemanticPolicySHA256: static.SemanticPolicySHA256, SemanticPolicy: clone(static.SemanticPolicyBytes),
	}, nil
}

func promptComponentAllowed(context string, component PromptComponent, legacyFraming, predecessor bool) bool {
	if catalog.PromptComponentAdmitted(context, component.Kind, component.Identity, component.Content) || predecessor && catalog.PromptComponentReadable(context, component.Kind, component.Identity, component.Content) {
		return true
	}
	return legacyFraming && context == catalog.ContextFramingBallot && component.Kind == "stage-prompt" && component.Identity == "framing-ballot@1.0.0" && digest(component.Content) == "sha256:337c640582e89ef2efafd03cc53d9d10ff3dc681e0863a9ba29eeb37fc509c16"
}

func validateModelCallBinding(contract ResponseContract, components []PromptComponent, compatibility ...bool) error {
	legacyFraming, predecessor := len(compatibility) > 0 && compatibility[0], len(compatibility) > 1 && compatibility[1]
	return validateModelCallBindingForSchemaBound(contract, components, catalog.ModelCallContextBindingSchemaV1, legacyFraming, predecessor)
}

func validateModelCallBindingForSchema(contract ResponseContract, components []PromptComponent, bindingSchema string) error {
	return validateModelCallBindingForSchemaBound(contract, components, bindingSchema, false, false)
}

func validateModelCallBindingForSchemaBound(contract ResponseContract, components []PromptComponent, bindingSchema string, legacyFraming, predecessor bool) error {
	binding := contract.ModelCallBinding
	if binding == nil || binding.BindingSchema != bindingSchema {
		return errors.New("model-call binding is absent or unknown")
	}
	static, err := catalog.ModelCallContractForArtifact(binding.ContextRef, contract.ArtifactType)
	if err != nil {
		return err
	}
	if binding.BindingRef != static.BindingRef || contract.ArtifactType != static.ArtifactType || binding.CanonicalSchemaRef != static.ArtifactType || binding.CanonicalDecoderRef != static.CanonicalDecoderRef || binding.GenerationProjectionRef != static.ProjectionRef || binding.SemanticValidatorRef != static.SemanticValidatorRef || binding.SemanticPolicyRef != static.SemanticPolicyRef || binding.SemanticPolicySHA256 != static.SemanticPolicySHA256 || !bytes.Equal(binding.SemanticPolicy, static.SemanticPolicyBytes) || contract.GenerationProjection == nil || contract.GenerationProjection.ProjectionRef != binding.GenerationProjectionRef {
		return errors.New("model-call binding identity mismatch")
	}
	if len(binding.SemanticPromptParts) != len(static.AdmissiblePromptKinds) {
		return errors.New("model-call prompt part count mismatch")
	}
	for i, part := range binding.SemanticPromptParts {
		promptKind := part.Kind == "persona" || part.Kind == "focus" || part.Kind == "profile-review" || part.Kind == "stage-prompt"
		if part.Kind != static.AdmissiblePromptKinds[i] || !validDigest(part.SHA256) || bindingSchema == catalog.ModelCallContextBindingSchemaV3 && promptKind && (part.PromptID == "" || part.Identity != "") || bindingSchema == catalog.ModelCallContextBindingSchemaV3 && !promptKind && (part.PromptID != "" || part.Identity == "") || bindingSchema != catalog.ModelCallContextBindingSchemaV3 && (part.Identity == "" || part.PromptID != "") {
			return errors.New("model-call prompt part mismatch")
		}
		if bindingSchema == catalog.ModelCallContextBindingSchemaV2 {
			switch part.Kind {
			case "persona", "focus", "profile-review", "stage-prompt":
				if _, err := catalog.DecodePromptPair(part.Identity); err != nil {
					return errors.New("model-call prompt pair is not canonical")
				}
			case "role-instruction":
				separator := strings.LastIndex(part.Identity, "@sha256:")
				if separator < len("role-instruction:") || !strings.HasPrefix(part.Identity, "role-instruction:") || !validDigest(part.Identity[separator+1:]) {
					return errors.New("model-call role instruction identity is invalid")
				}
			case "response-authority":
				if part.Identity != "submit-chorus-result-authority.v1" {
					return errors.New("model-call response authority identity is invalid")
				}
			}
		}
	}
	partBytes, err := json.Marshal(binding.SemanticPromptParts)
	if err != nil || binding.SemanticPromptRef != digest(partBytes) || !validDigest(binding.SemanticPromptSHA256) {
		return errors.New("model-call prompt identity mismatch")
	}
	if components == nil {
		return nil
	}
	if len(components) != len(binding.SemanticPromptParts) {
		return errors.New("model-call prompt content count mismatch")
	}
	for i, component := range components {
		part := binding.SemanticPromptParts[i]
		admitted := promptComponentAllowed(binding.ContextRef, component, legacyFraming, predecessor)
		if bindingSchema == catalog.ModelCallContextBindingSchemaV2 {
			admitted = catalog.PromptComponentAdmittedV2(binding.ContextRef, component.Kind, component.Identity, component.Content)
		}
		if bindingSchema == catalog.ModelCallContextBindingSchemaV3 {
			admitted = catalog.PromptComponentAdmittedV3(binding.ContextRef, component.Kind, component.Identity, component.Content)
		}
		identity := part.Identity
		if bindingSchema == catalog.ModelCallContextBindingSchemaV3 && (part.Kind == "persona" || part.Kind == "focus" || part.Kind == "profile-review" || part.Kind == "stage-prompt") {
			identity = part.PromptID
		}
		if component.Kind != part.Kind || component.Identity != identity || !admitted || digest(component.Content) != part.SHA256 {
			return errors.New("model-call prompt content mismatch")
		}
	}
	if binding.SemanticPromptSHA256 != digest(joinPromptComponents(components)) {
		return errors.New("model-call materialized prompt digest mismatch")
	}
	return nil
}

func clonePartsWithoutSemanticIdentity(parts []PartV2) []PartV2 {
	out := append([]PartV2{}, parts...)
	for i := range out {
		out[i].SemanticIdentity = ""
	}
	return out
}

func bindSemanticPartIdentities(value *ExecutorRequestV5, components []PromptComponent) {
	wireKind := map[string]string{"persona": PartKindPersona, "focus": PartKindFocus, "role-instruction": PartKindRoleInstruction, "profile-review": PartKindReview, "stage-prompt": PartKindReview, "response-authority": PartKindResponseAuthority}
	all := []*[]PartV2{&value.ReusablePrefixParts, &value.RequestSuffixParts}
	for _, component := range components {
		for _, parts := range all {
			for i := range *parts {
				if (*parts)[i].Kind == wireKind[component.Kind] {
					(*parts)[i].SemanticIdentity = component.Identity
				}
			}
		}
	}
}

func executorPromptComponents(value ExecutorRequestV5) []PromptComponent {
	if value.ResponseContract.ModelCallBinding == nil {
		return nil
	}
	all := append(append([]PartV2{}, value.ReusablePrefixParts...), value.RequestSuffixParts...)
	wireKind := map[string]string{"persona": PartKindPersona, "focus": PartKindFocus, "role-instruction": PartKindRoleInstruction, "profile-review": PartKindReview, "stage-prompt": PartKindReview, "response-authority": PartKindResponseAuthority}
	components := make([]PromptComponent, 0, len(value.ResponseContract.ModelCallBinding.SemanticPromptParts))
	for _, semantic := range value.ResponseContract.ModelCallBinding.SemanticPromptParts {
		var content []byte
		count := 0
		identity := semantic.Identity
		if semantic.PromptID != "" {
			identity = semantic.PromptID
		}
		for _, part := range all {
			if part.Kind == wireKind[semantic.Kind] {
				content, count = part.Content, count+1
				if part.SemanticIdentity != identity {
					return nil
				}
			}
		}
		if count != 1 {
			return nil
		}
		components = append(components, PromptComponent{Kind: semantic.Kind, Identity: identity, Content: content})
	}
	return components
}

func joinPromptComponents(components []PromptComponent) []byte {
	var result []byte
	for _, component := range components {
		result = append(result, component.Content...)
	}
	return result
}

func contentIdentity(prefix string, content []byte) string { return prefix + "@" + digest(content) }

func digest(content []byte) string {
	sum := sha256.Sum256(content)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func validDigest(value string) bool {
	if len(value) != 71 || !strings.HasPrefix(value, "sha256:") {
		return false
	}
	_, err := hex.DecodeString(strings.TrimPrefix(value, "sha256:"))
	return err == nil
}

func clone(value []byte) []byte { return append([]byte{}, value...) }

func decodeStrictJSONValue(data []byte, out any) error {
	if err := rejectDuplicateJSONKeys(data); err != nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(out); err != nil {
		return err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return errors.New("trailing JSON value is not allowed")
		}
		return err
	}
	return nil
}

func rejectDuplicateJSONKeys(data []byte) error {
	if !json.Valid(data) {
		return nil
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	var parse func() error
	parse = func() error {
		token, err := decoder.Token()
		if err != nil {
			return err
		}
		delim, ok := token.(json.Delim)
		if !ok {
			return nil
		}
		switch delim {
		case '{':
			seen := map[string]bool{}
			for decoder.More() {
				keyToken, err := decoder.Token()
				if err != nil {
					return err
				}
				key := keyToken.(string)
				if seen[key] {
					return fmt.Errorf("duplicate JSON key %q", key)
				}
				seen[key] = true
				if err := parse(); err != nil {
					return err
				}
			}
			_, err = decoder.Token()
			return err
		case '[':
			for decoder.More() {
				if err := parse(); err != nil {
					return err
				}
			}
			_, err = decoder.Token()
			return err
		default:
			return errors.New("invalid JSON delimiter")
		}
	}
	return parse()
}
