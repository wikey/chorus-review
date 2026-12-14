package catalog

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/wikey/chorus-review/internal/store"
)

type PromptKind string

const (
	PromptKindPersona                          PromptKind = "persona"
	PromptKindReview                           PromptKind = "review"
	PromptKindFocus                            PromptKind = "focus"
	PromptKindReviewControlDisplay             PromptKind = "review_control_display"
	PromptKindGrouping                         PromptKind = "grouping"
	PromptKindFramingBallot                    PromptKind = "framing_ballot"
	PromptKindDecisionFrameDisplay             PromptKind = "decision_frame_display"
	PromptKindOptionGeneration                 PromptKind = "option_generation"
	PromptKindOptionEvaluation                 PromptKind = "option_evaluation"
	PromptKindOptionChoiceDisplay              PromptKind = "option_choice_display"
	PromptKindImplementationDispositionDisplay PromptKind = "implementation_disposition_display"
	PromptKindTerminalResponseDisplay          PromptKind = "terminal_response_display"
	PromptKindFramingInputDisplay              PromptKind = "framing_input_display"
	PromptKindFramingQuestionsDisplay          PromptKind = "framing_questions_display"
	PromptKindFramingQuestionGeneration        PromptKind = "framing_question_generation"
	PromptKindFramingCounsel                   PromptKind = "framing_counsel"
	PromptKindRemediationPortfolioDisplay      PromptKind = "remediation_portfolio_display"
	PromptKindOptionsInputDisplay              PromptKind = "options_input_display"
)

const PromptContentArtifactType = "chorus-review.prompt-content.v1"
const ManagedFixtureBehaviorIdentityV1 = "chorus-review.managed-fixture-behavior.v1"

func (k PromptKind) Validate() error {
	switch k {
	case PromptKindPersona, PromptKindReview, PromptKindFocus, PromptKindReviewControlDisplay, PromptKindGrouping, PromptKindFramingBallot, PromptKindDecisionFrameDisplay, PromptKindOptionGeneration, PromptKindOptionEvaluation, PromptKindOptionChoiceDisplay, PromptKindImplementationDispositionDisplay, PromptKindTerminalResponseDisplay, PromptKindFramingInputDisplay, PromptKindFramingQuestionsDisplay, PromptKindFramingQuestionGeneration, PromptKindFramingCounsel, PromptKindRemediationPortfolioDisplay, PromptKindOptionsInputDisplay:
		return nil
	default:
		return fmt.Errorf("unknown prompt kind %q", k)
	}
}

type TargetCatalogSource string

const (
	TargetCatalogSourceUser            TargetCatalogSource = "user"
	TargetCatalogSourceVerifiedFixture TargetCatalogSource = "verified_fixture"
)

func (s TargetCatalogSource) Validate() error {
	if s != TargetCatalogSourceUser && s != TargetCatalogSourceVerifiedFixture {
		return fmt.Errorf("unknown target catalog source %q", s)
	}
	return nil
}

type PromptBinding struct {
	Kind PromptKind
	Ref  PromptRef
}

type CompiledPrompt struct {
	PromptKind       PromptKind          `json:"prompt_kind"`
	PromptID         string              `json:"prompt_id"`
	PromptVersion    string              `json:"prompt_version"`
	SourceClass      SemanticSourceClass `json:"source_class"`
	PromptCatalogRef store.ContentRef    `json:"prompt_catalog_ref"`
	OriginRef        string              `json:"origin_ref"`
	Content          store.ContentRef    `json:"content"`
	Pair             string              `json:"-"`
	Bytes            []byte              `json:"-"`
}

func (p CompiledPrompt) Ref() PromptRef {
	return PromptRef{PromptID: p.PromptID, PromptVersion: p.PromptVersion}
}

type ConfigurationInputKind string

const (
	ConfigurationInputRoot           ConfigurationInputKind = "root_configuration"
	ConfigurationInputProfileCatalog ConfigurationInputKind = "profile_catalog"
	ConfigurationInputFocusCatalog   ConfigurationInputKind = "focus_catalog"
	ConfigurationInputPromptCatalog  ConfigurationInputKind = "prompt_catalog"
	ConfigurationInputPrompt         ConfigurationInputKind = "prompt"
	ConfigurationInputTargetCatalog  ConfigurationInputKind = "target_catalog"
	ConfigurationInputReviewBundle   ConfigurationInputKind = "review_bundle"
)

type ConfigurationOriginClass string

const (
	OriginClassUser            ConfigurationOriginClass = "user"
	OriginClassManagedFixture  ConfigurationOriginClass = "managed_fixture"
	OriginClassVerifiedFixture ConfigurationOriginClass = "verified_fixture"
	OriginClassPresented       ConfigurationOriginClass = "presented"
)

type ConfigurationOriginV1 struct {
	OriginID         string                   `json:"origin_id"`
	InputKind        ConfigurationInputKind   `json:"input_kind"`
	OriginClass      ConfigurationOriginClass `json:"origin_class"`
	AbsolutePath     string                   `json:"absolute_path,omitempty"`
	BundleMemberPath string                   `json:"bundle_member_path,omitempty"`
	ContentRef       store.ContentRef         `json:"content_ref"`
}

type FixtureExecutionBindingV1 struct {
	TargetCatalogSource TargetCatalogSource `json:"target_catalog_source"`
	TargetCatalogRef    store.ContentRef    `json:"target_catalog_ref"`
	ManifestRef         store.ContentRef    `json:"manifest_ref"`
	BehaviorIdentity    string              `json:"behavior_identity"`
}

func (b FixtureExecutionBindingV1) Validate() error {
	if b.TargetCatalogSource != TargetCatalogSourceVerifiedFixture || !validOriginContentRef(b.TargetCatalogRef) || !validOriginContentRef(b.ManifestRef) || b.BehaviorIdentity != ManagedFixtureBehaviorIdentityV1 {
		return errors.New("invalid fixture execution binding v1")
	}
	return nil
}

var originIDPattern = regexp.MustCompile(`^configuration-origin-([0-9]{6})$`)

func ConfigurationOriginID(ordinal int) (string, error) {
	if ordinal < 1 || ordinal > 999999 {
		return "", errors.New("configuration origin ordinal must be between 1 and 999999")
	}
	return fmt.Sprintf("configuration-origin-%06d", ordinal), nil
}

func (o ConfigurationOriginV1) Validate() error {
	match := originIDPattern.FindStringSubmatch(o.OriginID)
	if len(match) != 2 {
		return errors.New("invalid configuration origin id")
	}
	ordinal, _ := strconv.Atoi(match[1])
	if ordinal == 0 || !validOriginContentRef(o.ContentRef) || (o.AbsolutePath == "") == (o.BundleMemberPath == "") {
		return errors.New("invalid configuration origin identity or locator")
	}
	abs := o.AbsolutePath != "" && cleanAbsoluteMemberPath(o.AbsolutePath)
	member := o.BundleMemberPath != "" && canonicalRelativePath(o.BundleMemberPath)
	if !abs && !member {
		return errors.New("invalid configuration origin locator path")
	}
	switch o.InputKind {
	case ConfigurationInputRoot:
		if o.OriginClass == OriginClassUser && abs {
			return nil
		}
	case ConfigurationInputProfileCatalog, ConfigurationInputFocusCatalog, ConfigurationInputPromptCatalog, ConfigurationInputPrompt:
		if (o.OriginClass == OriginClassUser && abs) || (o.OriginClass == OriginClassManagedFixture && member) {
			return nil
		}
	case ConfigurationInputTargetCatalog:
		if (o.OriginClass == OriginClassUser && abs) || (o.OriginClass == OriginClassVerifiedFixture && member) {
			return nil
		}
	case ConfigurationInputReviewBundle:
		if o.OriginClass == OriginClassPresented && abs {
			return nil
		}
	}
	return errors.New("configuration origin kind, class, and locator are not admitted")
}

func validOriginContentRef(ref store.ContentRef) bool {
	if ref.ByteLength < 0 || !strings.HasPrefix(ref.BlobRef, "sha256:") || len(ref.BlobRef) != len("sha256:")+64 {
		return false
	}
	for _, char := range strings.TrimPrefix(ref.BlobRef, "sha256:") {
		if char < '0' || char > '9' {
			if char < 'a' || char > 'f' {
				return false
			}
		}
	}
	return true
}
