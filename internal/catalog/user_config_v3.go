package catalog

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// The 047 catalogs are intentionally separate from the predecessor decoders:
// decoding a prompt pair as an ID-only ref must fail before any run is created.
// Versions on Focus remain focus identities; they are not prompt revisions.
type promptIDV2 struct {
	PromptID string `yaml:"prompt_id" json:"prompt_id"`
}

type promptEntryV2 struct {
	PromptID string `yaml:"prompt_id" json:"prompt_id"`
	File     string `yaml:"file" json:"file"`
}

type PromptCatalogV2 struct {
	PromptCatalogVersion int             `yaml:"prompt_catalog_version" json:"prompt_catalog_version"`
	Prompts              []promptEntryV2 `yaml:"prompts" json:"prompts"`
}

func DecodePromptCatalogV2(data []byte, source SemanticSourceClass) (PromptCatalogV2, error) {
	var value PromptCatalogV2
	if !source.valid() {
		return value, fmt.Errorf("invalid semantic source class %q", source)
	}
	if err := decodeStrictYAML(data, &value); err != nil {
		return value, err
	}
	if value.PromptCatalogVersion != 2 || len(value.Prompts) == 0 {
		return value, errors.New("invalid prompt catalog v2 identity")
	}
	seen := map[string]bool{}
	for _, entry := range value.Prompts {
		if err := source.validateIdentity("prompt", entry.PromptID); err != nil {
			return value, err
		}
		if !canonicalRelativePath(entry.File) || source == SemanticSourceManagedFixture && !strings.HasPrefix(entry.File, "prompts/managed-fixture/") || seen[entry.PromptID] {
			return value, fmt.Errorf("invalid or duplicate prompt ID %q", entry.PromptID)
		}
		seen[entry.PromptID] = true
	}
	return value, nil
}

type FocusV2 struct {
	FocusID               string     `yaml:"focus_id" json:"focus_id"`
	Version               int        `yaml:"version" json:"version"`
	ReviewPromptRef       promptIDV2 `yaml:"review_prompt_ref" json:"review_prompt_ref"`
	RequiredArtifactRoles []string   `yaml:"required_artifact_roles" json:"required_artifact_roles"`
	OptionalArtifactRoles []string   `yaml:"optional_artifact_roles" json:"optional_artifact_roles"`
}

type FocusCatalogV2 struct {
	CatalogVersion int       `yaml:"catalog_version" json:"catalog_version"`
	Focuses        []FocusV2 `yaml:"focuses" json:"focuses"`
}

func DecodeFocusCatalogV2(data []byte, source SemanticSourceClass) (FocusCatalogV2, error) {
	var value FocusCatalogV2
	if !source.valid() {
		return value, fmt.Errorf("invalid semantic source class %q", source)
	}
	if err := decodeStrictYAML(data, &value); err != nil {
		return value, err
	}
	if value.CatalogVersion != 2 || len(value.Focuses) == 0 {
		return value, errors.New("invalid focus catalog v2 identity")
	}
	seen := map[string]bool{}
	for _, focus := range value.Focuses {
		if err := source.validateIdentity("focus", focus.FocusID); err != nil {
			return value, err
		}
		if err := source.validateIdentity("prompt", focus.ReviewPromptRef.PromptID); err != nil {
			return value, fmt.Errorf("focus %q: %w", focus.FocusID, err)
		}
		if focus.Version != 1 || seen[focus.FocusID] || focus.RequiredArtifactRoles == nil || focus.OptionalArtifactRoles == nil || duplicateOrEmpty(append(append([]string{}, focus.RequiredArtifactRoles...), focus.OptionalArtifactRoles...)) {
			return value, fmt.Errorf("invalid focus %q: artifact-role fields must be explicit and distinct", focus.FocusID)
		}
		seen[focus.FocusID] = true
	}
	return value, nil
}

// ProfileV3 deliberately has no per-profile version. It is the typed catalog
// shape, not an alias for the predecessor Profile (whose version is persisted).
type ProfileV3 struct {
	ProfileID       string              `yaml:"profile_id" json:"profile_id"`
	PlanSupport     rawPlanSupport      `yaml:"plan_support" json:"plan_support"`
	ReviewChorus    rawReviewChorus     `yaml:"review_chorus" json:"review_chorus"`
	FramingStrategy string              `yaml:"framing_strategy,omitempty" json:"framing_strategy,omitempty"`
	Framing         *framingPolicyV3    `yaml:"framing,omitempty" json:"framing,omitempty"`
	FramingChorus   *framingChorusV3    `yaml:"framing_chorus,omitempty" json:"framing_chorus,omitempty"`
	QuestionPolicy  *questionPolicyV3   `yaml:"question_policy,omitempty" json:"question_policy,omitempty"`
	OptionsChorus   *optionsChorusV3    `yaml:"options_chorus,omitempty" json:"options_chorus,omitempty"`
	Posture         *postureV3          `yaml:"posture,omitempty" json:"posture,omitempty"`
	PromptRefs      profilePromptRefsV3 `yaml:"prompt_refs" json:"prompt_refs"`
}

type postureV3 struct {
	OptionMode string `yaml:"option_mode" json:"option_mode"`
}
type optionsChorusV3 struct {
	Roles                  []string `yaml:"roles,omitempty" json:"roles,omitempty"`
	Size                   *int     `yaml:"size,omitempty" json:"size,omitempty"`
	GenerationContext      string   `yaml:"generation_context" json:"generation_context"`
	MaxCandidatesPerMember int      `yaml:"max_candidates_per_member" json:"max_candidates_per_member"`
	MaxParallelCalls       int      `yaml:"max_parallel_calls" json:"max_parallel_calls"`
}
type framingPolicyV3 struct {
	MaxParallelCalls int `yaml:"max_parallel_calls" json:"max_parallel_calls"`
}
type questionPolicyV3 struct {
	MaxImmediateQuestions int `yaml:"max_immediate_questions" json:"max_immediate_questions"`
}
type framingChorusV3 struct {
	QuestionReviewRole    string         `yaml:"question_review_role" json:"question_review_role"`
	Size                  int            `yaml:"size" json:"size"`
	RequiredRoles         []string       `yaml:"required_roles" json:"required_roles"`
	MemberBallotLimits    BallotLimits   `yaml:"member_ballot_limits" json:"member_ballot_limits"`
	CounselPriorityLimits map[string]int `yaml:"counsel_priority_limits" json:"counsel_priority_limits"`
}
type reportDisplayPromptV3 struct {
	PromptID string                `yaml:"prompt_id" json:"prompt_id"`
	ByFocus  map[string]promptIDV2 `yaml:"by_focus,omitempty" json:"by_focus,omitempty"`
}

type profilePromptRefsV3 struct {
	Persona                          promptIDV2             `yaml:"persona" json:"persona"`
	Review                           promptIDV2             `yaml:"review" json:"review"`
	ReviewControlDisplay             promptIDV2             `yaml:"review_control_display" json:"review_control_display"`
	FramingInputDisplay              *promptIDV2            `yaml:"framing_input_display,omitempty" json:"framing_input_display,omitempty"`
	FramingBallot                    *promptIDV2            `yaml:"framing_ballot,omitempty" json:"framing_ballot,omitempty"`
	FramingQuestionsDisplay          *promptIDV2            `yaml:"framing_questions_display,omitempty" json:"framing_questions_display,omitempty"`
	FramingQuestionGeneration        *promptIDV2            `yaml:"framing_question_generation,omitempty" json:"framing_question_generation,omitempty"`
	FramingCounsel                   *promptIDV2            `yaml:"framing_counsel,omitempty" json:"framing_counsel,omitempty"`
	RemediationPortfolioDisplay      *promptIDV2            `yaml:"remediation_portfolio_display,omitempty" json:"remediation_portfolio_display,omitempty"`
	OptionsInputDisplay              *promptIDV2            `yaml:"options_input_display,omitempty" json:"options_input_display,omitempty"`
	OptionGeneration                 *promptIDV2            `yaml:"option_generation,omitempty" json:"option_generation,omitempty"`
	OptionEvaluation                 *promptIDV2            `yaml:"option_evaluation,omitempty" json:"option_evaluation,omitempty"`
	OptionChoiceDisplay              *promptIDV2            `yaml:"option_choice_display,omitempty" json:"option_choice_display,omitempty"`
	ImplementationDispositionDisplay *reportDisplayPromptV3 `yaml:"implementation_disposition_display,omitempty" json:"implementation_disposition_display,omitempty"`
	// The three legacy keys have no new-run consumer, but their eventual
	// removal is separately owned. They are never required or compiled.
	Grouping                *promptIDV2 `yaml:"grouping,omitempty" json:"grouping,omitempty"`
	DecisionFrameDisplay    *promptIDV2 `yaml:"decision_frame_display,omitempty" json:"decision_frame_display,omitempty"`
	TerminalResponseDisplay *promptIDV2 `yaml:"terminal_response_display,omitempty" json:"terminal_response_display,omitempty"`
}

func (p *ProfileV3) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind != yaml.MappingNode {
		return errors.New("profile must be a mapping")
	}
	for _, key := range []string{"review_chorus", "framing", "framing_chorus", "question_policy", "options_chorus", "posture", "prompt_refs"} {
		if field := mappingValue(node.Content, key); field != nil && field.Kind != yaml.MappingNode {
			return fmt.Errorf("profile %s must be a non-null mapping", key)
		}
	}
	if refs := mappingValue(node.Content, "prompt_refs"); refs != nil && mappingValue(refs.Content, "terminal_response_display") != nil {
		return errors.New("terminal_response_display has no new-run consumer")
	}
	if options := mappingValue(node.Content, "options_chorus"); options != nil {
		roles, size := mappingValue(options.Content, "roles"), mappingValue(options.Content, "size")
		if roles != nil && (roles.Kind != yaml.SequenceNode || len(roles.Content) == 0) {
			return errors.New("options_chorus.roles must be a nonempty sequence when supplied")
		}
		if size != nil {
			if err := requiredNonnegativeInt(options, "size"); err != nil {
				return fmt.Errorf("options_chorus: %w", err)
			}
		}
		if roles != nil && size != nil {
			return errors.New("options_chorus roles and size are mutually exclusive")
		}
	}
	type plain ProfileV3
	return decodeStageChorus(node, (*plain)(p))
}

type profileCatalogV4 struct {
	CatalogVersion int         `yaml:"catalog_version"`
	Profiles       []ProfileV3 `yaml:"profiles"`
}

type ProfileCatalogV4 struct {
	CatalogVersion int         `json:"catalog_version"`
	Profiles       []ProfileV3 `json:"profiles"`
}

func DecodeProfileCatalogV4(data []byte, source SemanticSourceClass) (ProfileCatalogV4, error) {
	var out ProfileCatalogV4
	if !source.valid() {
		return out, fmt.Errorf("invalid semantic source class %q", source)
	}
	if err := validateProfileCatalogTokensV4(data); err != nil {
		return out, err
	}
	if err := validateProfileCatalogV4Capacities(data); err != nil {
		return out, err
	}
	var value profileCatalogV4
	if err := decodeStrictYAML(data, &value); err != nil {
		return out, err
	}
	if value.CatalogVersion != 4 || len(value.Profiles) == 0 {
		return out, errors.New("invalid profile catalog v4 identity")
	}
	seen := map[string]bool{}
	out.CatalogVersion = 4
	for _, raw := range value.Profiles {
		if err := source.validateIdentity("profile", raw.ProfileID); err != nil {
			return ProfileCatalogV4{}, err
		}
		if seen[raw.ProfileID] {
			return ProfileCatalogV4{}, fmt.Errorf("duplicate profile %q", raw.ProfileID)
		}
		if err := validateProfileV3(raw, source); err != nil {
			return ProfileCatalogV4{}, fmt.Errorf("profile %q: %w", raw.ProfileID, err)
		}
		seen[raw.ProfileID] = true
		out.Profiles = append(out.Profiles, raw)
	}
	return out, nil
}

// Source-node checks precede typed decoding: a supplied null, empty, or
// inapplicable field must not disappear behind a Go zero value/omitempty before
// the immutable profile schema sees the retained typed shape.
func validateProfileCatalogTokensV4(data []byte) error {
	var document yaml.Node
	if err := yaml.Unmarshal(data, &document); err != nil {
		return err
	}
	if len(document.Content) != 1 || document.Content[0].Kind != yaml.MappingNode {
		return errors.New("profile catalog must be a mapping")
	}
	profiles := mappingValue(document.Content[0].Content, "profiles")
	if profiles == nil || profiles.Kind != yaml.SequenceNode {
		return errors.New("profiles must be a sequence")
	}
	for _, profile := range profiles.Content {
		if profile.Kind != yaml.MappingNode {
			return errors.New("profile must be a mapping")
		}
		framing := mappingValue(profile.Content, "framing")
		strategy := mappingValue(profile.Content, "framing_strategy")
		if strategy != nil && (framing == nil || strategy.Kind != yaml.ScalarNode || strategy.ShortTag() != "!!str" || strings.TrimSpace(strategy.Value) == "") {
			return errors.New("framing_strategy requires enabled Framing and a nonempty value")
		}
		if review := mappingValue(profile.Content, "review_chorus"); review != nil && review.Kind == yaml.MappingNode {
			if roles := mappingValue(review.Content, "roles"); roles != nil && roles.Kind == yaml.SequenceNode {
				for _, role := range roles.Content {
					if role.Kind != yaml.MappingNode {
						continue // strict decoding validates the role shape
					}
					if field := mappingValue(role.Content, "review_instruction"); field != nil && (field.Kind != yaml.ScalarNode || field.ShortTag() != "!!str" || field.Value != "" && strings.TrimSpace(field.Value) == "") {
						return errors.New("review_chorus.roles.review_instruction must be a nonempty string when supplied")
					}
				}
			}
		}
		if chorus := mappingValue(profile.Content, "framing_chorus"); chorus != nil && chorus.Kind == yaml.MappingNode {
			if limits := mappingValue(chorus.Content, "member_ballot_limits"); limits != nil {
				for _, field := range []string{"max_major_effort_selections", "max_boundary_amendments"} {
					if err := requiredNonnegativeInt(limits, field); err != nil {
						return fmt.Errorf("framing_chorus.member_ballot_limits: %w", err)
					}
				}
			}
		}
		refs := mappingValue(profile.Content, "prompt_refs")
		if refs == nil || refs.Kind != yaml.MappingNode {
			continue // strict decoding rejects missing/malformed prompt refs
		}
		enabled := map[string]bool{"persona": true, "review": true, "review_control_display": true}
		if framing != nil {
			enabled["framing_input_display"] = true
			switch {
			case strategy != nil && strategy.Value == "component_preserving_chorus":
				for _, kind := range []string{"framing_ballot", "framing_counsel", "remediation_portfolio_display"} {
					enabled[kind] = true
				}
				if q := mappingValue(profile.Content, "question_policy"); q != nil && q.Kind == yaml.MappingNode {
					if cap := mappingValue(q.Content, "max_immediate_questions"); cap != nil {
						var value int
						if cap.Decode(&value) == nil && value > 0 {
							enabled["framing_questions_display"] = true
							enabled["framing_question_generation"] = true
						}
					}
				}
			}
		}
		if mappingValue(profile.Content, "options_chorus") != nil {
			for _, kind := range []string{"options_input_display", "option_generation", "option_choice_display", "implementation_disposition_display"} {
				enabled[kind] = true
			}
			if posture := mappingValue(profile.Content, "posture"); posture != nil && posture.Kind == yaml.MappingNode {
				if mode := mappingValue(posture.Content, "option_mode"); mode != nil && mode.Value == "cross_scored" {
					enabled["option_evaluation"] = true
				}
			}
		}
		for i := 0; i+1 < len(refs.Content); i += 2 {
			kind, field := refs.Content[i].Value, refs.Content[i+1]
			// Issue #49 owns removing legacy inactive fields. Their presence is
			// observational and never enables a new-run prompt consumer.
			if kind == "grouping" || kind == "decision_frame_display" {
				if field.Kind != yaml.MappingNode {
					return fmt.Errorf("inactive prompt_refs.%s must be an ID-only mapping", kind)
				}
				var historical promptIDV2
				if err := field.Decode(&historical); err != nil || historical.PromptID == "" {
					return fmt.Errorf("inactive prompt_refs.%s lacks a prompt ID", kind)
				}
				continue
			}
			if !enabled[kind] {
				return fmt.Errorf("prompt_refs.%s has no enabled new-run consumer", kind)
			}
			if field.Kind != yaml.MappingNode {
				return fmt.Errorf("prompt_refs.%s must be a non-null mapping", kind)
			}
			if kind == "implementation_disposition_display" {
				if overrides := mappingValue(field.Content, "by_focus"); overrides != nil {
					if overrides.Kind != yaml.MappingNode || len(overrides.Content) == 0 {
						return errors.New("implementation_disposition_display.by_focus must be a nonempty mapping")
					}
					for i := 0; i < len(overrides.Content); i += 2 {
						key, value := overrides.Content[i], overrides.Content[i+1]
						if key.Kind != yaml.ScalarNode || key.ShortTag() != "!!str" || value.Kind != yaml.MappingNode {
							return errors.New("implementation_disposition_display.by_focus requires string focus IDs and prompt mappings")
						}
					}
				}
			}
		}
	}
	return nil
}

// The new stage-capacity owner excludes the retired chorus-local alias. Token
// classes are inspected before typed decode so omission and null cannot both
// become a zero-valued Go int. The v2 diagnostic path remains unchanged.
func validateProfileCatalogV4Capacities(data []byte) error {
	var document yaml.Node
	if err := yaml.Unmarshal(data, &document); err != nil {
		return err
	}
	if len(document.Content) != 1 || document.Content[0].Kind != yaml.MappingNode {
		return errors.New("profile catalog must be a mapping")
	}
	profiles := mappingValue(document.Content[0].Content, "profiles")
	if profiles == nil || profiles.Kind != yaml.SequenceNode {
		return errors.New("profiles must be a sequence")
	}
	for _, profile := range profiles.Content {
		if profile.Kind != yaml.MappingNode {
			return errors.New("profile must be a mapping")
		}
		id := "<unknown>"
		if ref := mappingValue(profile.Content, "profile_id"); ref != nil {
			id = ref.Value
		}
		for _, stage := range []string{"review_chorus", "framing", "options_chorus"} {
			node := mappingValue(profile.Content, stage)
			if node == nil && stage != "review_chorus" {
				continue
			}
			if node == nil || node.Kind != yaml.MappingNode {
				return capacityError(id, "missing or invalid stage mapping", stage)
			}
			if err := requiredNonnegativeInt(node, "max_parallel_calls"); err != nil {
				return fmt.Errorf("profile %q %s: %w", id, stage, err)
			}
		}
		if chorus := mappingValue(profile.Content, "framing_chorus"); chorus != nil && mappingValue(chorus.Content, "max_parallel_calls") != nil {
			return fmt.Errorf("profile %q: retired framing_chorus.max_parallel_calls", id)
		}
		if questions := mappingValue(profile.Content, "question_policy"); questions != nil {
			if err := requiredNonnegativeInt(questions, "max_immediate_questions"); err != nil {
				return fmt.Errorf("profile %q question_policy: %w", id, err)
			}
		}
		if chorus := mappingValue(profile.Content, "framing_chorus"); chorus != nil {
			limits := mappingValue(chorus.Content, "counsel_priority_limits")
			if limits == nil || limits.Kind != yaml.MappingNode {
				return fmt.Errorf("profile %q framing_chorus: counsel_priority_limits requires a complete mapping", id)
			}
			for _, priority := range []string{"high", "medium", "low"} {
				if err := requiredNonnegativeInt(limits, priority); err != nil {
					return fmt.Errorf("profile %q framing_chorus counsel_priority_limits: %w", id, err)
				}
			}
			if len(limits.Content) != 6 {
				return fmt.Errorf("profile %q framing_chorus: counsel_priority_limits admits exactly high, medium, low", id)
			}
		}
	}
	return nil
}

func requiredNonnegativeInt(mapping *yaml.Node, key string) error {
	if mapping.Kind != yaml.MappingNode {
		return fmt.Errorf("%s requires a mapping", key)
	}
	var field *yaml.Node
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			if field != nil {
				return fmt.Errorf("duplicate %s", key)
			}
			field = mapping.Content[i+1]
		}
	}
	if field == nil {
		return fmt.Errorf("missing %s", key)
	}
	if field.Kind != yaml.ScalarNode || field.ShortTag() != "!!int" || field.Style&(yaml.SingleQuotedStyle|yaml.DoubleQuotedStyle) != 0 {
		return fmt.Errorf("%s requires an unquoted integer, got %s", key, yamlTokenClass(field))
	}
	var value int
	if err := field.Decode(&value); err != nil || value < 0 {
		return fmt.Errorf("%s must be a representable nonnegative Go int", key)
	}
	return nil
}

func validateProfileV3(p ProfileV3, source SemanticSourceClass) error {
	if p.PlanSupport.GoalContract == nil || p.PlanSupport.ProjectGuidance == nil || p.ReviewChorus.AutomaticFallbackTolerance == nil {
		return errors.New("Review and plan-support policies must be explicit")
	}
	// Share Review composition validation without assigning a product revision
	// or carrying the predecessor representation into the v3 catalog.
	review := Profile{ProfileID: p.ProfileID, PlanSupport: PlanSupportPolicy{
		GoalContract: *p.PlanSupport.GoalContract, ProjectGuidance: *p.PlanSupport.ProjectGuidance,
	}, ReviewChorus: ReviewChorus{
		Roles: p.ReviewChorus.Roles, RequiredRoles: p.ReviewChorus.RequiredRoles,
		MinSuccessfulRoles: p.ReviewChorus.MinSuccessfulRoles, AutomaticFallbackTolerance: *p.ReviewChorus.AutomaticFallbackTolerance,
		MaxParallelCalls: p.ReviewChorus.MaxParallelCalls,
	}}
	if err := validateProfile(review); err != nil {
		return err
	}
	if review.ReviewChorus.AutomaticFallbackTolerance > 8 {
		return errors.New("automatic fallback tolerance exceeds 8")
	}
	refs := map[string]*promptIDV2{"persona": &p.PromptRefs.Persona, "review": &p.PromptRefs.Review, "review_control_display": &p.PromptRefs.ReviewControlDisplay}
	if p.Framing == nil {
		if p.FramingStrategy != "" || p.FramingChorus != nil || p.QuestionPolicy != nil || p.OptionsChorus != nil || p.Posture != nil {
			return errors.New("Framing configuration required for enabled Framing or Options policy")
		}
	} else {
		refs["framing_input_display"] = p.PromptRefs.FramingInputDisplay
		switch p.FramingStrategy {
		case "component_preserving_chorus":
			if p.FramingChorus == nil || p.QuestionPolicy == nil {
				return errors.New("chorus Framing requires chorus and question policy")
			}
			if p.FramingChorus.QuestionReviewRole == "" || p.FramingChorus.Size < 1 || len(p.FramingChorus.RequiredRoles) == 0 || len(p.FramingChorus.RequiredRoles) > p.FramingChorus.Size || duplicateOrEmpty(p.FramingChorus.RequiredRoles) || p.FramingChorus.MemberBallotLimits.MaxMajorEffortSelections < 0 || p.FramingChorus.MemberBallotLimits.MaxBoundaryAmendments != MaxBoundaryAmendmentsCeiling {
				return errors.New("incomplete chorus roster, question review role, or ballot limits")
			}
			roles, required := map[string]bool{}, map[string]bool{}
			for _, role := range p.ReviewChorus.Roles {
				roles[role.RoleID] = true
			}
			for _, role := range p.ReviewChorus.RequiredRoles {
				required[role] = true
			}
			// Question generation inherits a role required in both choruses.
			if !required[p.FramingChorus.QuestionReviewRole] || !slices.Contains(p.FramingChorus.RequiredRoles, p.FramingChorus.QuestionReviewRole) || p.FramingChorus.Size > len(roles) || p.FramingChorus.Size > p.ReviewChorus.MinSuccessfulRoles {
				return errors.New("invalid chorus size or question review role")
			}
			for _, role := range p.FramingChorus.RequiredRoles {
				if !roles[role] || !required[role] {
					return errors.New("chorus required role must be required in Review")
				}
			}
			refs["framing_ballot"] = p.PromptRefs.FramingBallot
			refs["framing_counsel"] = p.PromptRefs.FramingCounsel
			refs["remediation_portfolio_display"] = p.PromptRefs.RemediationPortfolioDisplay
			if p.QuestionPolicy.MaxImmediateQuestions > 0 {
				refs["framing_question_generation"] = p.PromptRefs.FramingQuestionGeneration
				refs["framing_questions_display"] = p.PromptRefs.FramingQuestionsDisplay
			} else if p.QuestionPolicy.MaxImmediateQuestions == 0 && (p.PromptRefs.FramingQuestionGeneration != nil || p.PromptRefs.FramingQuestionsDisplay != nil) {
				return errors.New("disabled Questions generation/display prompts have no new-run consumer")
			}
		default:
			return errors.New("invalid Framing strategy")
		}
		if p.OptionsChorus == nil && p.Posture != nil {
			return errors.New("posture requires enabled Options")
		}
		if p.OptionsChorus != nil {
			if p.Posture == nil {
				return errors.New("enabled Options requires explicit posture")
			}
			options := p.OptionsChorus
			hasRoles, hasSize := len(options.Roles) > 0, options.Size != nil
			if hasRoles == hasSize {
				return errors.New("Options requires exactly one nonempty roles or size selection")
			}
			if hasSize && (p.FramingChorus == nil || *options.Size < 1 || *options.Size > p.FramingChorus.Size) {
				return errors.New("Options size requires a compatible Framing chorus")
			}
			if hasRoles {
				if duplicateOrEmpty(options.Roles) {
					return errors.New("Options roles must be nonempty and unique")
				}
				required := map[string]bool{}
				for _, role := range p.ReviewChorus.RequiredRoles {
					required[role] = true
				}
				for _, role := range options.Roles {
					if !required[role] {
						return errors.New("Options roles must be required Review members")
					}
				}
			}
			if p.Posture.OptionMode == "cross_scored" && hasRoles && len(options.Roles) < 2 || p.Posture.OptionMode == "cross_scored" && hasSize && *options.Size < 2 {
				return errors.New("cross-scored Options needs at least two members")
			}
			if options.MaxCandidatesPerMember != 2 {
				return errors.New("framed Options candidate limit must match selected family response contract")
			}
			if options.GenerationContext == "framed_assigned" && (p.FramingChorus == nil || !hasRoles || len(options.Roles) != 3) {
				return errors.New("framed-assigned Options requires three explicit roles and chorus Framing")
			}
			refs["options_input_display"] = p.PromptRefs.OptionsInputDisplay
			refs["option_generation"] = p.PromptRefs.OptionGeneration
			refs["option_choice_display"] = p.PromptRefs.OptionChoiceDisplay
			report := p.PromptRefs.ImplementationDispositionDisplay
			if report == nil {
				return errors.New("implementation_disposition_display is required by its enabled stage")
			}
			refs["implementation_disposition_display"] = &promptIDV2{PromptID: report.PromptID}
			for focusID, override := range report.ByFocus {
				if err := source.validateIdentity("focus", focusID); err != nil {
					return fmt.Errorf("implementation_disposition_display.by_focus: %w", err)
				}
				if err := source.validateIdentity("prompt", override.PromptID); err != nil {
					return fmt.Errorf("implementation_disposition_display.by_focus[%q]: %w", focusID, err)
				}
			}
			if p.Posture.OptionMode == "cross_scored" {
				refs["option_evaluation"] = p.PromptRefs.OptionEvaluation
			} else if p.Posture.OptionMode != "generated_only" {
				return errors.New("invalid Options mode")
			}
			if p.OptionsChorus.GenerationContext != "framed_general" && p.OptionsChorus.GenerationContext != "framed_assigned" {
				return errors.New("options_chorus.generation_context requires framed_general or framed_assigned")
			}
		}
	}
	for kind, ref := range refs {
		if ref == nil {
			return fmt.Errorf("%s is required by its enabled stage", kind)
		}
		if err := source.validateIdentity("prompt", ref.PromptID); err != nil {
			return fmt.Errorf("%s: %w", kind, err)
		}
	}
	if p.PromptRefs.TerminalResponseDisplay != nil {
		return errors.New("terminal_response_display has no new-run consumer")
	}
	return nil
}
