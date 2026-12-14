package catalog

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"math"
	"math/big"
	"path/filepath"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/wikey/chorus-review/internal/buildinfo"
	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/store"
)

const (
	SuccessorPersonaPromptID             = "persona-instruction"
	SuccessorPersonaPromptVersion        = "1.1.0"
	SuccessorReadinessFocusPromptID      = "focus-implementation-readiness"
	SuccessorReadinessFocusPromptVersion = "1.3.0"
	SuccessorDesignFocusPromptID         = "focus-design-review"
	SuccessorDesignFocusPromptVersion    = "1.2.0"
	ReviewSchemaDigest                   = "1f4efd85d497e5faa4956d01d7dee3ec85bfea90b0ebb347603511d5686a819f"
	FactsSchemaDigest                    = "52907987cf8455f0aa5a090d304f2f6a2a71b14f04bf189125c176032bd73b4d"
	ResolutionSchemaDigest               = "91272fc54f41e04b05327bb64ca51ddefc0b0d9dcc14bd19f2112a463873dd25"
	CompletionFactsSchemaDigest          = "292353cbb3a538d5ee8e9a06e281dee039a4e10efcd8389a375641e1463e08f7"
	CompletionResponseSchemaDigest       = "ca3545e384ec68f90221be78f9163635a3318b9fa15fe21c2cff51856a910c6c"
	ResolutionDisplayDigest              = "c34e8ee3d0441f5abca3b769321e58d472835450ca606d7be3cdf7870bd82e7a"
)

// MaxBoundaryAmendmentsCeiling mirrors boundary_amendments.maxItems in
// v4-framing-ballot-response-v1.schema.json. Raising the profile limit past it would admit
// ballots the canonical schema then rejects, so both must move together.
const MaxBoundaryAmendmentsCeiling = 1

type PromptRef struct {
	PromptID      string `yaml:"prompt_id" json:"prompt_id"`
	PromptVersion string `yaml:"prompt_version" json:"prompt_version"`
}

type Role struct {
	RoleID               string   `yaml:"role_id" json:"role_id"`
	Instruction          string   `yaml:"instruction" json:"instruction"`
	ReviewInstruction    string   `yaml:"review_instruction,omitempty" json:"review_instruction,omitempty"`
	OrderedTargetAliases []string `yaml:"ordered_inference_targets" json:"ordered_target_aliases"`
}

// EffectiveReviewInstruction returns the Review-only override when configured.
// Instruction remains the stage-neutral lens delivered to downstream stages.
func (r Role) EffectiveReviewInstruction() string {
	if r.ReviewInstruction != "" {
		return r.ReviewInstruction
	}
	return r.Instruction
}

type ReviewChorus struct {
	Roles                      []Role   `json:"roles"`
	RequiredRoles              []string `json:"required_roles"`
	MinSuccessfulRoles         int      `json:"min_successful_roles"`
	AutomaticFallbackTolerance int      `json:"automatic_fallback_tolerance"`
	MaxParallelCalls           int      `json:"max_parallel_calls"`
}
type PlanSupportPolicy struct {
	GoalContract    string `json:"goal_contract"`
	ProjectGuidance string `json:"project_guidance"`
}
type BallotLimits struct {
	MaxMajorEffortSelections int `yaml:"max_major_effort_selections" json:"max_major_effort_selections"`
	MaxBoundaryAmendments    int `yaml:"max_boundary_amendments" json:"max_boundary_amendments"`
}
type FramingChorus struct {
	GroupingRole       string       `yaml:"grouping_role" json:"grouping_role"`
	Size               int          `yaml:"size" json:"size"`
	RequiredRoles      []string     `yaml:"required_roles" json:"required_roles"`
	MemberBallotLimits BallotLimits `yaml:"member_ballot_limits" json:"member_ballot_limits"`
	MaxParallelCalls   int          `yaml:"max_parallel_calls" json:"max_parallel_calls"`
}

func (f *FramingChorus) UnmarshalYAML(node *yaml.Node) error {
	type plain FramingChorus
	return decodeStageChorus(node, (*plain)(f))
}

type OptionsChorus struct {
	Roles                  []string `yaml:"roles" json:"roles"`
	Size                   int      `yaml:"size" json:"size,omitempty"`
	GenerationContext      string   `yaml:"generation_context" json:"generation_context"`
	MaxCandidatesPerMember int      `yaml:"max_candidates_per_member" json:"max_candidates_per_member"`
	MaxParallelCalls       int      `yaml:"max_parallel_calls" json:"max_parallel_calls"`
	sizeDeclared           bool
}

func (o *OptionsChorus) UnmarshalYAML(node *yaml.Node) error {
	type raw struct {
		Roles                  []string `yaml:"roles"`
		Size                   *int     `yaml:"size"`
		GenerationContext      string   `yaml:"generation_context"`
		MaxCandidatesPerMember int      `yaml:"max_candidates_per_member"`
		MaxParallelCalls       int      `yaml:"max_parallel_calls"`
	}
	var value raw
	if err := decodeStageChorus(node, &value); err != nil {
		return err
	}
	o.Roles, o.GenerationContext, o.MaxCandidatesPerMember = value.Roles, value.GenerationContext, value.MaxCandidatesPerMember
	o.MaxParallelCalls = value.MaxParallelCalls
	o.Size = 0
	o.sizeDeclared = value.Size != nil
	if value.Size != nil {
		o.Size = *value.Size
	}
	return nil
}

type Profile struct {
	ProfileID     string            `json:"profile_id"`
	Version       int               `json:"version"`
	PlanSupport   PlanSupportPolicy `json:"plan_support"`
	ReviewChorus  ReviewChorus      `json:"review_chorus"`
	FramingChorus *FramingChorus    `json:"framing_chorus,omitempty"`
	OptionsChorus *OptionsChorus    `json:"options_chorus,omitempty"`
	OptionMode    string            `json:"option_mode,omitempty"`
	PromptRefs    struct {
		Persona, Review, Grouping, FramingBallot, DecisionFrameDisplay PromptRef
		OptionGeneration, OptionEvaluation, OptionChoiceDisplay        PromptRef
		ImplementationDispositionDisplay, TerminalResponseDisplay      PromptRef
		ReviewControlDisplay                                           PromptRef `json:"ReviewControlDisplay,omitzero"`
	} `json:"prompt_refs"`
}
type rawPlanSupport struct {
	GoalContract    *string `yaml:"goal_contract" json:"goal_contract"`
	ProjectGuidance *string `yaml:"project_guidance" json:"project_guidance"`
}
type rawReviewChorus struct {
	Roles                      []Role   `yaml:"roles" json:"roles"`
	RequiredRoles              []string `yaml:"required_roles" json:"required_roles"`
	MinSuccessfulRoles         int      `yaml:"min_successful_roles" json:"min_successful_roles"`
	AutomaticFallbackTolerance *int     `yaml:"automatic_fallback_tolerance" json:"automatic_fallback_tolerance"`
	MaxParallelCalls           int      `yaml:"max_parallel_calls" json:"max_parallel_calls"`
}

func (r *rawReviewChorus) UnmarshalYAML(node *yaml.Node) error {
	type plain rawReviewChorus
	return decodeStageChorus(node, (*plain)(r))
}

// Null must be rejected at the stage mapping: YAML skips value unmarshallers
// for null. Decode the plain stage type strictly so nested fields and duplicate
// keys retain the installed catalog's validation rules.
func decodeStageChorus(node *yaml.Node, out any) error {
	if node.Kind != yaml.MappingNode {
		return errors.New("chorus configuration must be a mapping")
	}
	for i := 0; i < len(node.Content); i += 2 {
		if node.Content[i].Value == "max_parallel_calls" && node.Content[i+1].ShortTag() != "!!int" {
			return errors.New("max_parallel_calls must be a non-negative integer; null is not omission")
		}
	}
	data, err := yaml.Marshal(node)
	if err != nil {
		return err
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	return decoder.Decode(out)
}

type rawProfile struct {
	ProfileID     string          `yaml:"profile_id"`
	Version       int             `yaml:"version"`
	PlanSupport   rawPlanSupport  `yaml:"plan_support"`
	ReviewChorus  rawReviewChorus `yaml:"review_chorus"`
	FramingChorus *FramingChorus  `yaml:"framing_chorus"`
	OptionsChorus *OptionsChorus  `yaml:"options_chorus"`
	Posture       struct {
		OptionMode string `yaml:"option_mode"`
	} `yaml:"posture"`
	PromptRefs struct {
		Persona                          PromptRef `yaml:"persona"`
		Review                           PromptRef `yaml:"review"`
		ReviewControlDisplay             PromptRef `yaml:"review_control_display"`
		Grouping                         PromptRef `yaml:"grouping"`
		FramingBallot                    PromptRef `yaml:"framing_ballot"`
		DecisionFrameDisplay             PromptRef `yaml:"decision_frame_display"`
		OptionGeneration                 PromptRef `yaml:"option_generation"`
		OptionEvaluation                 PromptRef `yaml:"option_evaluation"`
		OptionChoiceDisplay              PromptRef `yaml:"option_choice_display"`
		ImplementationDispositionDisplay PromptRef `yaml:"implementation_disposition_display"`
		TerminalResponseDisplay          PromptRef `yaml:"terminal_response_display"`
	} `yaml:"prompt_refs"`
}
type profileCatalog struct {
	CatalogVersion int `yaml:"catalog_version"`
	Defaults       struct {
		PlanSupport  rawPlanSupport `yaml:"plan_support"`
		ReviewChorus struct {
			AutomaticFallbackTolerance *int `yaml:"automatic_fallback_tolerance"`
		} `yaml:"review_chorus"`
	} `yaml:"defaults"`
	Profiles []rawProfile `yaml:"profiles"`
}
type ExecutionOptions struct {
	Argv           []string `yaml:"argv,omitempty" json:"argv"`
	Environment    []string `yaml:"environment,omitempty" json:"environment,omitempty"`
	TimeoutMS      int      `yaml:"timeout_ms" json:"timeout_ms"`
	TermGraceMS    int      `yaml:"term_grace_ms" json:"term_grace_ms"`
	MaxStdoutBytes int      `yaml:"max_stdout_bytes" json:"max_stdout_bytes"`
	MaxStderrBytes int      `yaml:"max_stderr_bytes" json:"max_stderr_bytes"`
}
type executionPatch struct {
	Argv           *[]string `yaml:"argv" json:"argv,omitempty"`
	Environment    *[]string `yaml:"environment" json:"environment,omitempty"`
	TimeoutMS      *int      `yaml:"timeout_ms" json:"timeout_ms,omitempty"`
	TermGraceMS    *int      `yaml:"term_grace_ms" json:"term_grace_ms,omitempty"`
	MaxStdoutBytes *int      `yaml:"max_stdout_bytes" json:"max_stdout_bytes,omitempty"`
	MaxStderrBytes *int      `yaml:"max_stderr_bytes" json:"max_stderr_bytes,omitempty"`
}
type ModelOptions struct {
	Temperature     *float64 `yaml:"temperature,omitempty" json:"temperature,omitempty"`
	MaxOutputTokens *int     `yaml:"max_output_tokens,omitempty" json:"max_output_tokens,omitempty"`
	ReasoningEffort *string  `yaml:"reasoning_effort,omitempty" json:"reasoning_effort,omitempty"`
}
type DispatchOptions struct {
	SamePrefixFollowerOffsetMS int `yaml:"same_prefix_follower_offset_ms" json:"same_prefix_follower_offset_ms"`
}
type dispatchPatch struct {
	SamePrefixFollowerOffsetMS *int `yaml:"same_prefix_follower_offset_ms" json:"same_prefix_follower_offset_ms,omitempty"`
}
type optionsLayer struct {
	ExecutionOptions executionPatch `yaml:"execution_options" json:"execution_options"`
	ModelOptions     ModelOptions   `yaml:"model_options" json:"model_options"`
	DispatchOptions  dispatchPatch  `yaml:"dispatch_options" json:"dispatch_options"`
}
type Focus struct {
	FocusID               string    `yaml:"focus_id" json:"focus_id"`
	Version               int       `yaml:"version" json:"version"`
	ReviewPromptRef       PromptRef `yaml:"review_prompt_ref" json:"review_prompt_ref"`
	RequiredArtifactRoles []string  `yaml:"required_artifact_roles" json:"required_artifact_roles"`
	OptionalArtifactRoles []string  `yaml:"optional_artifact_roles" json:"optional_artifact_roles"`
}
type focusCatalog struct {
	CatalogVersion int     `yaml:"catalog_version"`
	Focuses        []Focus `yaml:"focuses"`
}
type SupportBinding struct {
	Type      string `yaml:"type" json:"type"`
	SourceRef string `yaml:"source_ref" json:"source_ref"`
}
type ResolvedTarget struct {
	TargetRef               string                  `json:"target_ref"`
	ClientRef               string                  `json:"client_ref"`
	WiringKind              string                  `json:"wiring_kind"`
	Client                  inference.LaunchProfile `json:"client"`
	ClientProfileSHA256     string                  `json:"client_profile_sha256"`
	Provider                string                  `json:"provider,omitempty"`
	Model                   string                  `json:"model"`
	API                     string                  `json:"api,omitempty"`
	SupportedProjectionRefs []string                `json:"supported_projection_refs"`
	ModelOptions            ModelOptions            `json:"model_options"`
	Dispatch                DispatchOptions         `json:"dispatch_options"`
}
type MaterializedSource struct {
	SourceRef, RequestAlias, ArtifactRole, SelectionKind, ConfiguredPath, PresentedBlobRef, ReadPath string
	Content                                                                                          []byte
	UnavailableError                                                                                 string
}
type InputBytes struct {
	RootConfiguration, Profiles, Focuses, PromptCatalog, TargetCatalog, ReviewBundle []byte
}
type ContractBytes struct {
	Review, ResolutionFacts, ResolutionResponse, ResolutionDisplay []byte
	// CompletionFacts and CompletionResponse are the review-control
	// interaction contract generation for the completion capture identity:
	// they retire the final approval requirement from the facts and response
	// contract. The retained family fields stay byte-identical for supported
	// pending captures.
	CompletionFacts, CompletionResponse []byte
}
type DeliberationAssets struct {
	Manifest []byte
	Prompts  map[string][]byte
	Policy   []byte
	Schemas  map[string][]byte
}
type PreparedRole struct {
	Role    Role
	Targets []ResolvedTarget
}
type Prepared struct {
	ProfileID, FocusID                                        string
	Profile                                                   Profile
	Focus                                                     Focus
	Roles                                                     []PreparedRole
	CapturedTargets                                           []ResolvedTarget
	TargetAliases                                             map[string]string
	Role                                                      Role
	Target                                                    ResolvedTarget
	InputBytes                                                InputBytes
	Contracts                                                 ContractBytes
	PersonaPrompt, ReviewPrompt, FocusPrompt                  []byte
	PlanSupportBytes, GoalContractBytes, ProjectGuidanceBytes []byte
	Deliberation                                              *DeliberationAssets
	Sources                                                   []MaterializedSource
	SourceBaseDir                                             string
	GoalContract, ProjectGuidance                             *SupportBinding
	RootConfiguration                                         RootConfigurationV1
	SemanticSourceClass                                       SemanticSourceClass
	TargetCatalogSource                                       TargetCatalogSource
	CapturedInputs                                            []CapturedConfigurationInput
	Prompts                                                   []CompiledPrompt
	TargetCatalogRef, ReviewBundleRef                         store.ContentRef
	ReviewBundle                                              ReviewBundleV1
	FixtureExecutionBinding                                   *FixtureExecutionBindingV1
	TargetFacts                                               map[string]ClientFacts
	Session                                                   *InstalledSession
}

func (p Prepared) InputContentRef(kind ConfigurationInputKind) store.ContentRef {
	for _, input := range p.CapturedInputs {
		if input.Origin.InputKind == kind {
			return input.Origin.ContentRef
		}
	}
	return store.ContentRef{}
}

func validateProfile(p Profile) error {
	if p.ReviewChorus.MaxParallelCalls < 0 || p.FramingChorus != nil && p.FramingChorus.MaxParallelCalls < 0 || p.OptionsChorus != nil && p.OptionsChorus.MaxParallelCalls < 0 {
		return errors.New("max_parallel_calls must be a non-negative integer")
	}
	if p.ProfileID == "" || !requirement(p.PlanSupport.GoalContract) || !requirement(p.PlanSupport.ProjectGuidance) {
		return errors.New("invalid profile identity or plan-support requirement")
	}
	if len(p.ReviewChorus.Roles) == 0 || len(p.ReviewChorus.Roles) > 64 || p.ReviewChorus.MinSuccessfulRoles < 1 || p.ReviewChorus.MinSuccessfulRoles > len(p.ReviewChorus.Roles) || p.ReviewChorus.AutomaticFallbackTolerance < 0 {
		return errors.New("incoherent review composition")
	}
	roles, required := map[string]bool{}, map[string]bool{}
	for _, role := range p.ReviewChorus.Roles {
		if role.RoleID == "" || role.Instruction == "" || role.ReviewInstruction != "" && strings.TrimSpace(role.ReviewInstruction) == "" || roles[role.RoleID] || len(role.OrderedTargetAliases) == 0 || duplicateOrEmpty(role.OrderedTargetAliases) {
			return errors.New("review roles, instructions, and target refs must be nonempty and unique")
		}
		roles[role.RoleID] = true
	}
	for _, id := range p.ReviewChorus.RequiredRoles {
		if id == "" || required[id] || !roles[id] {
			return errors.New("required roles must be unique roster members")
		}
		required[id] = true
	}
	if len(required) > p.ReviewChorus.MinSuccessfulRoles {
		return errors.New("required roles exceed minimum successful roles")
	}
	if p.FramingChorus != nil {
		limits := p.FramingChorus.MemberBallotLimits
		if p.FramingChorus.GroupingRole == "" || !roles[p.FramingChorus.GroupingRole] || !required[p.FramingChorus.GroupingRole] {
			return errors.New("grouping_role must be a required Review role")
		}
		if p.FramingChorus.Size < 2 || p.FramingChorus.Size > p.ReviewChorus.MinSuccessfulRoles {
			return errors.New("incoherent framing size")
		}
		if duplicateOrEmpty(p.FramingChorus.RequiredRoles) || len(p.FramingChorus.RequiredRoles) > p.FramingChorus.Size {
			return errors.New("framing required roles exceed framing size")
		}
		if limits.MaxMajorEffortSelections < 0 || limits.MaxBoundaryAmendments < 0 {
			return errors.New("framing ballot limits must be non-negative")
		}
		if limits.MaxBoundaryAmendments != MaxBoundaryAmendmentsCeiling {
			return errors.New("max_boundary_amendments must match the framing ballot projection")
		}
		for _, id := range p.FramingChorus.RequiredRoles {
			if !required[id] {
				return errors.New("framing required role must be required in Review")
			}
		}
		for _, ref := range []PromptRef{p.PromptRefs.Grouping, p.PromptRefs.FramingBallot, p.PromptRefs.DecisionFrameDisplay} {
			if ref.PromptID == "" || ref.PromptVersion == "" {
				return errors.New("missing prompt ref for enabled Framing stage")
			}
		}
	}
	if p.OptionsChorus != nil {
		if p.OptionMode != "generated_only" && p.OptionMode != "cross_scored" {
			return errors.New("invalid option mode")
		}
		hasRoles := len(p.OptionsChorus.Roles) > 0
		hasSize := p.OptionsChorus.sizeDeclared || p.OptionsChorus.Size > 0
		if !hasRoles && !hasSize {
			return errors.New("Options requires roles or size")
		}
		if hasRoles && hasSize {
			return errors.New("Options roles and size are mutually exclusive")
		}
		if hasSize && p.FramingChorus == nil {
			return errors.New("options_chorus.size requires Framing")
		}
		if hasSize && (p.OptionsChorus.Size < 1 || p.OptionsChorus.Size > p.FramingChorus.Size) {
			return errors.New("options_chorus.size must be between 1 and framing_chorus.size")
		}
		if hasRoles {
			if duplicateOrEmpty(p.OptionsChorus.Roles) {
				return errors.New("incoherent Options composition")
			}
			for _, id := range p.OptionsChorus.Roles {
				if !required[id] {
					return errors.New("Options role must be required in Review")
				}
			}
		}
		context, contextErr := ModelCallContextFor(p, OptionCandidatesArtifactType)
		candidatePolicy, _, _, policyErr := SemanticPolicyForContext(context)
		if contextErr != nil || policyErr != nil || candidatePolicy.MaximumCandidates == nil || p.OptionsChorus.MaxCandidatesPerMember != *candidatePolicy.MaximumCandidates {
			return errors.New("Options generation context and candidate limit are incoherent")
		}
		switch p.OptionsChorus.GenerationContext {
		case "implicit":
			if p.FramingChorus != nil || p.OptionMode != "generated_only" {
				return errors.New("implicit Options context requires generated-only without Framing")
			}
		case "framed_general":
			if p.FramingChorus == nil {
				return errors.New("framed-general Options context requires Framing")
			}
		case "framed_assigned":
			if p.FramingChorus == nil || !hasRoles || len(p.OptionsChorus.Roles) != 3 {
				return errors.New("framed-assigned Options context requires three explicit roles and Framing")
			}
		}
		memberCount := len(p.OptionsChorus.Roles)
		if hasSize {
			memberCount = p.OptionsChorus.Size
		}
		if p.OptionMode == "cross_scored" && memberCount < 2 {
			return errors.New("cross_scored requires at least two Options members")
		}
		optionRefs := []PromptRef{p.PromptRefs.OptionGeneration, p.PromptRefs.OptionChoiceDisplay, p.PromptRefs.ImplementationDispositionDisplay, p.PromptRefs.TerminalResponseDisplay}
		if p.OptionMode == "cross_scored" {
			optionRefs = append(optionRefs, p.PromptRefs.OptionEvaluation)
		}
		for _, ref := range optionRefs {
			if ref.PromptID == "" || ref.PromptVersion == "" {
				return errors.New("missing prompt ref for enabled Options stage")
			}
		}
	}
	return nil
}
func (p Profile) RequiredByEnabledStages(role string) []string {
	out := []string{}
	if contains(p.ReviewChorus.RequiredRoles, role) {
		out = append(out, "review")
	}
	if p.FramingChorus != nil && contains(p.FramingChorus.RequiredRoles, role) {
		out = append(out, "framing")
	}
	if p.OptionsChorus != nil && contains(p.OptionsChorus.Roles, role) {
		out = append(out, "options")
	}
	return out
}

// EnabledPromptRefs returns the prompt refs required for the profile's
// enabled downstream stages (Framing and/or Options), in the fixed M1
// slot order. The persona and review refs are not included (they are
// handled by the explicit CLI flags). Returns nil for a Review-only
// profile (no Framing or Options).
func (p Profile) EnabledPromptRefs() []PromptRef {
	var refs []PromptRef
	if p.FramingChorus != nil {
		refs = append(refs, p.PromptRefs.Grouping, p.PromptRefs.FramingBallot, p.PromptRefs.DecisionFrameDisplay)
	}
	if p.OptionsChorus != nil {
		refs = append(refs, p.PromptRefs.OptionGeneration)
		if p.OptionMode == "cross_scored" {
			refs = append(refs, p.PromptRefs.OptionEvaluation)
		}
		refs = append(refs, p.PromptRefs.OptionChoiceDisplay, p.PromptRefs.ImplementationDispositionDisplay, p.PromptRefs.TerminalResponseDisplay)
	}
	return refs
}
func resolveSourcePath(base, configured string) (string, error) {
	if !filepath.IsAbs(base) {
		return "", errors.New("source_base_dir must be absolute")
	}
	if configured == "" {
		return "", errors.New("source file path is empty")
	}
	if filepath.IsAbs(configured) {
		return filepath.Clean(configured), nil
	}
	return filepath.Clean(filepath.Join(base, configured)), nil
}
func selectUnique[T any](all []T, want, kind string, id func(T) string) (T, error) {
	var zero, found T
	matched := false
	seen := map[string]bool{}
	for _, item := range all {
		key := id(item)
		if key == "" || seen[key] {
			return zero, fmt.Errorf("%s IDs must be nonempty and unique", kind)
		}
		seen[key] = true
		if key == want {
			found, matched = item, true
		}
	}
	if !matched {
		return zero, fmt.Errorf("selected %s %q not found", kind, want)
	}
	return found, nil
}

func requirement(v string) bool { return v == "optional" || v == "required" }
func duplicateOrEmpty(v []string) bool {
	seen := map[string]bool{}
	for _, x := range v {
		if x == "" || seen[x] {
			return true
		}
		seen[x] = true
	}
	return false
}
func contains(v []string, w string) bool {
	for _, x := range v {
		if x == w {
			return true
		}
	}
	return false
}

type SourceItemV2 struct {
	SourceRef    string `yaml:"source_ref" json:"source_ref"`
	ArtifactRole string `yaml:"artifact_role" json:"artifact_role"`
	File         string `yaml:"file,omitempty" json:"file,omitempty"`
	BlobRef      string `yaml:"blob_ref,omitempty" json:"blob_ref,omitempty"`
}
type TargetCatalog struct {
	CatalogVersion int                       `yaml:"catalog_version" json:"catalog_version"`
	Clients        []inference.LaunchProfile `yaml:"clients" json:"clients"`
	Aliases        []AliasRealization        `yaml:"aliases" json:"aliases"`
}

var ErrUnconfiguredTargetCatalog = errors.New("unconfigured_target_catalog")

// AliasRealization is one stable model-lane alias directly owning its
// complete inference-model realization (issue #26 shape): list order in
// profile roles expresses preference, and the realization moves between
// models, providers, or clients through a catalog-only update.
type AliasRealization struct {
	Alias       string            `yaml:"alias" json:"alias"`
	Realization TargetRealization `yaml:"realization" json:"realization"`
}
type TargetRealization struct {
	ClientRef               string          `yaml:"client_ref" json:"client_ref"`
	Provider                string          `yaml:"provider,omitempty" json:"provider,omitempty"`
	Model                   string          `yaml:"model" json:"model"`
	API                     string          `yaml:"api,omitempty" json:"api,omitempty"`
	ModelOptions            ModelOptions    `yaml:"model_options" json:"model_options"`
	SupportedProjectionRefs []string        `yaml:"supported_projection_refs" json:"supported_projection_refs"`
	DispatchOptions         DispatchOptions `yaml:"dispatch_options" json:"dispatch_options"`
}

// ClientFacts is the bounded per-client configuration evidence captured at
// resolution; observed executable identity is per-attempt evidence, never a
// resolution-time gate.
type ClientFacts struct {
	ClientRef            string `json:"client_ref"`
	WiringKind           string `json:"wiring_kind"`
	ClientExecutablePath string `json:"client_executable_path,omitempty"`
	ClientProfileSHA256  string `json:"client_profile_sha256"`
}
type InstalledSession struct {
	PhysicalRoot, ManifestSHA256, SourceLayoutSHA256 string
	RootDevice, RootInode                            uint64
	ManifestBytes                                    []byte
	Release                                          buildinfo.Identity
	Members                                          []InstalledMember
	// ManagedFixtureBehaviorIdentity is a verified manifest-v2 projection;
	// T007's bundle adapter populates it when the successor path is activated.
	ManagedFixtureBehaviorIdentity string
	ReadMember                     func(string) ([]byte, error)
}

type InstalledMember struct {
	Path, Kind, Mode, SHA256 string
	ByteLength               int64
}

func DecodeTargetCatalogV4ForSource(data []byte, source TargetCatalogSource) (TargetCatalog, error) {
	var value TargetCatalog
	if err := source.Validate(); err != nil {
		return value, err
	}
	node, err := decodeStrictYAMLWithNode(data, &value)
	if err != nil {
		return value, err
	}
	if source == TargetCatalogSourceUser && value.CatalogVersion == 4 && value.Clients != nil && len(value.Clients) == 0 && value.Aliases != nil && len(value.Aliases) == 0 {
		return value, ErrUnconfiguredTargetCatalog
	}
	if value.CatalogVersion != 4 || len(value.Clients) == 0 || len(value.Aliases) == 0 {
		return value, errors.New("invalid target catalog v4 identity")
	}
	if err := admitCatalogClientLimits(node, value.Clients); err != nil {
		return value, err
	}
	clients, err := inference.ValidateProfilesV2(value.Clients)
	if err != nil {
		return value, err
	}
	for _, client := range value.Clients {
		if source == TargetCatalogSourceUser && client.WiringKind == inference.WiringInProcessFixture {
			return value, errors.New("ordinary target catalog cannot declare in_process_fixture")
		}
		if source == TargetCatalogSourceVerifiedFixture && client.WiringKind != inference.WiringInProcessFixture {
			return value, errors.New("verified fixture target catalog requires in_process_fixture")
		}
	}
	seen := map[string]bool{}
	for _, alias := range value.Aliases {
		realization := alias.Realization
		if alias.Alias == "" || seen[alias.Alias] || strings.ContainsAny(alias.Alias, "*?$\r\n") {
			return value, errors.New("invalid or duplicate target catalog v4 alias")
		}
		if _, ok := clients[realization.ClientRef]; !ok || realization.Model == "" || realization.DispatchOptions.SamePrefixFollowerOffsetMS < 0 || realization.DispatchOptions.SamePrefixFollowerOffsetMS > 10000 || duplicateOrEmpty(realization.SupportedProjectionRefs) || len(realization.SupportedProjectionRefs) == 0 {
			return value, errors.New("invalid target catalog v4 realization")
		}
		if source == TargetCatalogSourceVerifiedFixture && (realization.Provider != "" || realization.API != "") {
			return value, errors.New("verified fixture target catalog cannot declare provider or API authority")
		}
		for _, projection := range realization.SupportedProjectionRefs {
			if !knownProjectionRef(projection) {
				return value, errors.New("realization names an unknown generation projection")
			}
		}
		seen[alias.Alias] = true
	}
	return value, nil
}

// catalogClientLimitError identifies a decoded range fault by catalog order.
// It carries no raw catalog text or client identifier.
type catalogClientLimitError struct {
	entry int
	limit *inference.ClientLimitError
}

func (e *catalogClientLimitError) Error() string {
	return fmt.Sprintf("client entry %d: %s", e.entry, e.limit.Error())
}

func (e *catalogClientLimitError) Unwrap() error { return e.limit }

// catalogClientLimitsError contains only typed, safe diagnostics. A separate
// flag records unrepresentable input without retaining its original token.
type catalogClientLimitsError struct {
	limits          []*catalogClientLimitError
	unrepresentable bool
}

func (e *catalogClientLimitsError) Error() string {
	var text strings.Builder
	for _, limit := range e.limits {
		if text.Len() > 0 {
			text.WriteString(" | ")
		}
		text.WriteString(limit.Error())
	}
	if e.unrepresentable {
		if text.Len() == 0 {
			return "invalid limits"
		}
		text.WriteString(" | other numeric limits could not be represented")
	}
	return text.String()
}

func (e *catalogClientLimitsError) Unwrap() []error {
	result := make([]error, len(e.limits))
	for i, limit := range e.limits {
		result[i] = limit
	}
	return result
}

func admitCatalogClientLimits(doc *yaml.Node, clients []inference.LaunchProfile) error {
	if doc == nil || len(doc.Content) == 0 {
		return nil
	}
	root := doc.Content[0]
	clientNodes := mappingValue(root.Content, "clients")
	if clientNodes == nil || clientNodes.Kind != yaml.SequenceNode {
		return nil
	}
	var faults catalogClientLimitsError
	for i, clientNode := range clientNodes.Content {
		if i >= len(clients) || clientNode.Kind != yaml.MappingNode {
			continue
		}
		limits := mappingValue(clientNode.Content, "limits")
		if limits == nil || limits.Kind != yaml.MappingNode {
			continue
		}
		for _, field := range []struct {
			name     string
			presence inference.ClientLimitPresence
		}{
			{"timeout_ms", inference.ClientLimitPresence{Timeout: true}},
			{"term_grace_ms", inference.ClientLimitPresence{TermGrace: true}},
			{"max_stdout_bytes", inference.ClientLimitPresence{Stdout: true}},
			{"max_stderr_bytes", inference.ClientLimitPresence{Stderr: true}},
		} {
			n := mappingValue(limits.Content, field.name)
			if n == nil || n.Kind != yaml.ScalarNode || (n.ShortTag() != "!!int" && n.ShortTag() != "!!float") {
				continue
			}
			if !catalogNumericFieldRepresentable(n) {
				faults.unrepresentable = true
				continue
			}
			if err := inference.AdmitClientLimits(clients[i].Limits, field.presence); err != nil {
				var limitErr *inference.ClientLimitError
				if !errors.As(err, &limitErr) {
					return err
				}
				faults.limits = append(faults.limits, &catalogClientLimitError{entry: i + 1, limit: limitErr})
			}
		}
	}
	if len(faults.limits) == 0 && !faults.unrepresentable {
		return nil
	}
	return &faults
}

// catalogNumericFieldRepresentable preserves the existing typed decoder's
// classification when its float-to-int conversion overflows. It observes the
// already validated node and never changes the decoded value. An unrepresentable
// token takes a generic refusal so saturation on another architecture cannot
// turn it into an admitted value.
func catalogNumericFieldRepresentable(n *yaml.Node) bool {
	if n == nil || n.Kind != yaml.ScalarNode {
		return false
	}
	if n.ShortTag() == "!!int" {
		return true // the typed decode has already succeeded
	}
	if n.ShortTag() != "!!float" {
		return false
	}
	text := strings.ReplaceAll(n.Value, "_", "")
	f, err := strconv.ParseFloat(text, 64)
	bound := math.Ldexp(1, strconv.IntSize-1)
	if err != nil || math.IsNaN(f) || f < -bound || f >= bound {
		return false
	}
	if f != -bound {
		return true
	}
	// Values just below the negative bound can round up to it as float64.
	exact, ok := new(big.Rat).SetString(text)
	if !ok {
		return false
	}
	max := int64(^uint(0) >> 1)
	return exact.Cmp(new(big.Rat).SetInt64(-max-1)) >= 0
}

func resolveAlias(clients map[string]inference.LaunchProfile, alias AliasRealization) (ResolvedTarget, ClientFacts, error) {
	client := clients[alias.Realization.ClientRef]
	digest, err := inference.ProfileDigest(client)
	if err != nil {
		return ResolvedTarget{}, ClientFacts{}, err
	}
	resolved := ResolvedTarget{
		TargetRef:               alias.Alias,
		ClientRef:               client.ClientRef,
		WiringKind:              client.WiringKind,
		Client:                  client,
		ClientProfileSHA256:     digest,
		Provider:                alias.Realization.Provider,
		Model:                   alias.Realization.Model,
		API:                     alias.Realization.API,
		SupportedProjectionRefs: append([]string{}, alias.Realization.SupportedProjectionRefs...),
		ModelOptions:            alias.Realization.ModelOptions,
		Dispatch:                alias.Realization.DispatchOptions,
	}
	facts := ClientFacts{ClientRef: client.ClientRef, WiringKind: client.WiringKind, ClientExecutablePath: client.ClientExecutablePath, ClientProfileSHA256: digest}
	return resolved, facts, nil
}

func knownProjectionRef(value string) bool {
	switch value {
	case SuccessorReviewProjectionRef, "grouping-response-v1-shared", "framing-ballot-response-v1-shared", "option-candidates-response-v1-shared", OptionCandidatesImplicitProjectionRef, OptionCandidatesFramedGeneralProjectionRef, OptionCandidatesFramedAssignedProjectionRef, "option-evaluations-response-v1-shared", "raw-finding-ballot-response-v2-shared", ProblemCounselProjectionRef, SemanticQuestionsProjectionRef, "framed-option-candidates-general-v2-shared", "framed-option-candidates-assigned-v2-shared", "framed-option-evaluations-v2-shared":
		return true
	default:
		return false
	}
}

func cleanAbsolutePath(value string) bool {
	return filepath.IsAbs(value) && filepath.Clean(value) == value
}

func requireConfiguredRoles(required []string, sources []SourceItemV2) error {
	present := map[string]bool{}
	for _, source := range sources {
		present[source.ArtifactRole] = true
	}
	for _, role := range required {
		if !present[role] {
			return fmt.Errorf("required artifact role %q is not selected", role)
		}
	}
	return nil
}

const (
	managedProfilesMember      = "share/chorus-review/config/managed-fixture/profiles.yaml"
	managedFocusesMember       = "share/chorus-review/config/managed-fixture/focuses.yaml"
	managedPromptsMember       = "share/chorus-review/config/managed-fixture/prompts.yaml"
	managedTargetCatalogMember = "share/chorus-review/config/managed-fixture/target-catalog.yaml"
	managedMemberRoot          = "share/chorus-review"
	managedOptionsPolicyMember = "share/chorus-review/config/options-policy.yaml"
)

type InitialSelection struct {
	ProfileID        string
	FocusID          string
	ReviewBundlePath string
	FixtureCatalog   bool
}

type CapturedConfigurationInput struct {
	Origin ConfigurationOriginV1
	Bytes  []byte
}

type PreparedConfiguration struct {
	RootConfigurationPath   string
	ReviewBundlePath        string
	RootConfiguration       RootConfigurationV1
	StorageRoot             string
	SemanticSourceClass     SemanticSourceClass
	TargetCatalogSource     TargetCatalogSource
	Profile                 Profile
	Focus                   Focus
	Roles                   []PreparedRole
	CapturedTargets         []ResolvedTarget
	TargetAliases           map[string]string
	TargetFacts             map[string]ClientFacts
	TargetCatalog           TargetCatalog
	TargetCatalogRef        store.ContentRef
	ReviewBundle            ReviewBundleV1
	ReviewBundleRef         store.ContentRef
	CapturedInputs          []CapturedConfigurationInput
	Prompts                 []CompiledPrompt
	FixtureExecutionBinding *FixtureExecutionBindingV1
	Contracts               ContractBytes
	Deliberation            *DeliberationAssets
	Session                 *InstalledSession
	ledger                  *captureLedger
}

type preparationRawInput struct {
	kind         ConfigurationInputKind
	class        ConfigurationOriginClass
	absolutePath string
	memberPath   string
	bytes        []byte
	ref          store.ContentRef
}

func initialSourceClasses(selection InitialSelection) (SemanticSourceClass, TargetCatalogSource, error) {
	target := TargetCatalogSourceUser
	if selection.FixtureCatalog {
		target = TargetCatalogSourceVerifiedFixture
	}
	if selection.ProfileID == "" || selection.FocusID == "" {
		return "", "", &PreparationError{Class: PreparationSelectionFailed, ProfileID: selection.ProfileID, FocusID: selection.FocusID, TargetSource: target, SafeDetail: "profile and focus must be selected explicitly"}
	}
	profileManaged := strings.HasSuffix(selection.ProfileID, "-fixture")
	focusManaged := strings.HasSuffix(selection.FocusID, "-fixture")
	if profileManaged != focusManaged {
		return "", "", &PreparationError{Class: PreparationSelectionFailed, ProfileID: selection.ProfileID, FocusID: selection.FocusID, TargetSource: target, SafeDetail: "profile and focus semantic source classes cannot be mixed"}
	}
	if profileManaged && !selection.FixtureCatalog {
		return "", "", &PreparationError{Class: PreparationSelectionFailed, ProfileID: selection.ProfileID, FocusID: selection.FocusID, TargetSource: target, SafeDetail: "managed semantics require verified fixture targets"}
	}
	semantic := SemanticSourceUser
	if profileManaged {
		semantic = SemanticSourceManagedFixture
	}
	return semantic, target, nil
}

func captureSemanticCatalog(ledger *captureLedger, session *InstalledSession, rootPath string, root RootConfigurationV1, source SemanticSourceClass, kind ConfigurationInputKind) (preparationRawInput, error) {
	managedMember := map[ConfigurationInputKind]string{
		ConfigurationInputProfileCatalog: managedProfilesMember,
		ConfigurationInputFocusCatalog:   managedFocusesMember,
		ConfigurationInputPromptCatalog:  managedPromptsMember,
	}[kind]
	if managedMember == "" {
		return preparationRawInput{}, errors.New("unknown semantic catalog input kind")
	}
	if source == SemanticSourceManagedFixture {
		return readManagedPreparationInput(session, kind, OriginClassManagedFixture, managedMember)
	}
	configured := map[ConfigurationInputKind]string{
		ConfigurationInputProfileCatalog: root.ProfilesCatalog,
		ConfigurationInputFocusCatalog:   root.FocusesCatalog,
		ConfigurationInputPromptCatalog:  root.PromptsCatalog,
	}[kind]
	captureType := map[ConfigurationInputKind]captureKind{
		ConfigurationInputProfileCatalog: captureProfileCatalog,
		ConfigurationInputFocusCatalog:   captureFocusCatalog,
		ConfigurationInputPromptCatalog:  capturePromptCatalog,
	}[kind]
	return captureUserPreparationInput(ledger, rootPath, configured, kind, captureType)
}

func captureUserPreparationInput(ledger *captureLedger, root, configured string, kind ConfigurationInputKind, captureType captureKind) (preparationRawInput, error) {
	absolute, err := resolveConfigurationPath(root, configured)
	if err != nil {
		return preparationRawInput{}, &PreparationError{Class: PreparationPathRejected, InputKind: kind, OriginClass: OriginClassUser, Reference: configured, Cause: err}
	}
	data, ref, err := ledger.capture(absolute, root, captureType)
	if err != nil {
		return preparationRawInput{}, preparationCaptureError(kind, OriginClassUser, configured, absolute, "", err)
	}
	return preparationRawInput{kind: kind, class: OriginClassUser, absolutePath: absolute, bytes: data, ref: ref}, nil
}

func readManagedPreparationInput(session *InstalledSession, kind ConfigurationInputKind, class ConfigurationOriginClass, member string) (preparationRawInput, error) {
	data, err := session.ReadMember(member)
	if err != nil {
		return preparationRawInput{}, preparationCaptureError(kind, class, "", "", member, err)
	}
	return preparationRawInput{kind: kind, class: class, memberPath: member, bytes: append([]byte{}, data...), ref: contentRefForBytes(data)}, nil
}

func captureSelectedTargetCatalog(ledger *captureLedger, session *InstalledSession, rootPath string, root RootConfigurationV1, source TargetCatalogSource) (preparationRawInput, error) {
	if source == TargetCatalogSourceVerifiedFixture {
		return readManagedPreparationInput(session, ConfigurationInputTargetCatalog, OriginClassVerifiedFixture, managedTargetCatalogMember)
	}
	return captureUserPreparationInput(ledger, rootPath, root.TargetCatalog, ConfigurationInputTargetCatalog, captureTargetCatalog)
}

func loadInitialContracts(session *InstalledSession, reviewControlDisplay []byte) (ContractBytes, error) {
	review, err := session.ReadMember("share/chorus-review/schemas/review-response-v1.schema.json")
	if err != nil {
		return ContractBytes{}, err
	}
	facts, err := session.ReadMember("share/chorus-review/schemas/review-control-facts-v2.schema.json")
	if err != nil {
		return ContractBytes{}, err
	}
	response, err := session.ReadMember("share/chorus-review/schemas/review-control-response-v1.schema.json")
	if err != nil {
		return ContractBytes{}, err
	}
	completionFacts, err := session.ReadMember("share/chorus-review/schemas/review-control-facts-v3.schema.json")
	if err != nil {
		return ContractBytes{}, err
	}
	completionResponse, err := session.ReadMember("share/chorus-review/schemas/review-control-response-v2.schema.json")
	if err != nil {
		return ContractBytes{}, err
	}
	if len(reviewControlDisplay) == 0 {
		return ContractBytes{}, errors.New("selected Review Control display prompt is empty")
	}
	for _, contract := range []struct {
		data   []byte
		digest string
	}{{review, ReviewSchemaDigest}, {facts, FactsSchemaDigest}, {response, ResolutionSchemaDigest}, {completionFacts, CompletionFactsSchemaDigest}, {completionResponse, CompletionResponseSchemaDigest}} {
		sum := sha256.Sum256(contract.data)
		if fmt.Sprintf("%x", sum) != contract.digest {
			return ContractBytes{}, errors.New("installed initial contract does not match stage-owned digest")
		}
	}
	return ContractBytes{Review: review, ResolutionFacts: facts, ResolutionResponse: response, ResolutionDisplay: append([]byte{}, reviewControlDisplay...), CompletionFacts: completionFacts, CompletionResponse: completionResponse}, nil
}

func (s *InstalledSession) fixtureExecutionBinding(targetCatalogRef store.ContentRef) (*FixtureExecutionBindingV1, error) {
	if s == nil || len(s.ManifestBytes) == 0 || s.ManifestSHA256 == "" {
		return nil, errors.New("verified manifest identity is unavailable")
	}
	manifestRef := contentRefForBytes(s.ManifestBytes)
	if manifestRef.BlobRef != "sha256:"+s.ManifestSHA256 {
		return nil, errors.New("verified manifest bytes do not match the session identity")
	}
	binding := &FixtureExecutionBindingV1{TargetCatalogSource: TargetCatalogSourceVerifiedFixture, TargetCatalogRef: targetCatalogRef, ManifestRef: manifestRef, BehaviorIdentity: s.ManagedFixtureBehaviorIdentity}
	if err := binding.Validate(); err != nil {
		return nil, err
	}
	return binding, nil
}

var deliberationSchemaNames = []string{"v4-grouping-response-v1.schema.json", "v4-framing-ballot-response-v1.schema.json", "v4-decision-frame-response-v1.schema.json", "v4-framing-interaction-facts-v1.schema.json", "v4-option-choice-facts-v1.schema.json", "v4-option-candidates-response-v1.schema.json", "v4-option-evaluations-response-v1.schema.json", "v4-option-choice-response-v1.schema.json", "v4-framing-record-v1.schema.json", "v4-decision-frame-v1.schema.json", "v4-dimension-brief-v1.schema.json", "v4-options-policy-v1.schema.json", "v4-options-record-v1.schema.json", "v4-option-choice-v1.schema.json", "v4-inference-attempt-v2.schema.json", "implementation-brief-v1.schema.json", "disposition-matrix-response-v1.schema.json", "disposition-matrix-v1.schema.json", "terminal-response-v1.schema.json", "implementation-disposition-facts-v1.schema.json", "terminal-response-facts-v1.schema.json", "assignment-recovery-facts-v1.schema.json", "assignment-recovery-response-v1.schema.json", "operator-stage-response-v1.schema.json", "model-call-admission-v1.schema.json", "interaction-brief-v2.schema.json", "cue-response-v2.schema.json"}
