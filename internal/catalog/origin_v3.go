package catalog

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"

	"github.com/wikey/chorus-review/internal/store"
)

// PromptBindingV3 names one raw ID at its enabled consumer. A predecessor
// PromptRef, version, or pair encoding cannot enter this binding.
type PromptBindingV3 struct {
	Kind     PromptKind `json:"prompt_kind"`
	PromptID string     `json:"prompt_id"`
}

// CompiledPromptV3 is the exact selected content and admitted origin of an
// enabled kind. Display-only bindings are kept even though no model uses them.
type CompiledPromptV3 struct {
	PromptKind       PromptKind          `json:"prompt_kind"`
	PromptID         string              `json:"prompt_id"`
	SourceClass      SemanticSourceClass `json:"source_class"`
	PromptCatalogRef store.ContentRef    `json:"prompt_catalog_ref"`
	OriginRef        string              `json:"origin_ref"`
	Content          store.ContentRef    `json:"content"`
	Bytes            []byte              `json:"-"`
}

func EnabledPromptBindingsV3(profile ProfileV3, focus FocusV2) ([]PromptBindingV3, error) {
	refs := profile.PromptRefs
	bindings := []PromptBindingV3{
		{Kind: PromptKindFocus, PromptID: focus.ReviewPromptRef.PromptID},
		{Kind: PromptKindPersona, PromptID: refs.Persona.PromptID},
		{Kind: PromptKindReview, PromptID: refs.Review.PromptID},
		{Kind: PromptKindReviewControlDisplay, PromptID: refs.ReviewControlDisplay.PromptID},
	}
	appendRequired := func(kind PromptKind, ref *promptIDV2) error {
		if ref == nil || ref.PromptID == "" {
			return errors.New("enabled prompt binding is missing: " + string(kind))
		}
		bindings = append(bindings, PromptBindingV3{Kind: kind, PromptID: ref.PromptID})
		return nil
	}
	if profile.Framing != nil {
		for _, entry := range []struct {
			kind PromptKind
			ref  *promptIDV2
		}{{PromptKindFramingInputDisplay, refs.FramingInputDisplay}} {
			if err := appendRequired(entry.kind, entry.ref); err != nil {
				return nil, err
			}
		}
		switch profile.FramingStrategy {
		case "component_preserving_chorus":
			if profile.QuestionPolicy == nil {
				return nil, errors.New("chorus Framing lacks its explicit Questions policy")
			}
			for _, entry := range []struct {
				kind PromptKind
				ref  *promptIDV2
			}{{PromptKindFramingBallot, refs.FramingBallot}, {PromptKindFramingCounsel, refs.FramingCounsel}, {PromptKindRemediationPortfolioDisplay, refs.RemediationPortfolioDisplay}} {
				if err := appendRequired(entry.kind, entry.ref); err != nil {
					return nil, err
				}
			}
			if profile.QuestionPolicy != nil && profile.QuestionPolicy.MaxImmediateQuestions > 0 {
				if err := appendRequired(PromptKindFramingQuestionGeneration, refs.FramingQuestionGeneration); err != nil {
					return nil, err
				}
				if err := appendRequired(PromptKindFramingQuestionsDisplay, refs.FramingQuestionsDisplay); err != nil {
					return nil, err
				}
			}
		default:
			return nil, errors.New("unknown Framing strategy")
		}
	}
	if profile.OptionsChorus != nil {
		var report *promptIDV2
		if display := refs.ImplementationDispositionDisplay; display != nil {
			report = &promptIDV2{PromptID: display.PromptID}
			if override, ok := display.ByFocus[focus.FocusID]; ok {
				report = &override
			}
		}
		for _, entry := range []struct {
			kind PromptKind
			ref  *promptIDV2
		}{{PromptKindOptionsInputDisplay, refs.OptionsInputDisplay}, {PromptKindOptionGeneration, refs.OptionGeneration}, {PromptKindOptionChoiceDisplay, refs.OptionChoiceDisplay}, {PromptKindImplementationDispositionDisplay, report}} {
			if err := appendRequired(entry.kind, entry.ref); err != nil {
				return nil, err
			}
		}
		if profile.Posture != nil && profile.Posture.OptionMode == "cross_scored" {
			if err := appendRequired(PromptKindOptionEvaluation, refs.OptionEvaluation); err != nil {
				return nil, err
			}
		}
	}
	for _, binding := range bindings {
		if binding.PromptID == "" {
			return nil, errors.New("enabled prompt binding is missing: " + string(binding.Kind))
		}
	}
	sort.Slice(bindings, func(i, j int) bool { return bindings[i].Kind < bindings[j].Kind })
	return bindings, nil
}

// ValidateReportDisplayReferences checks names across the selected profile and
// the admitted catalogs. Only the selected prompt file is read and captured.
func ValidateReportDisplayReferences(profile ProfileV3, focuses FocusCatalogV2, prompts PromptCatalogV2) error {
	display := profile.PromptRefs.ImplementationDispositionDisplay
	if display == nil || len(display.ByFocus) == 0 {
		return nil
	}
	focusIDs, promptIDs := map[string]bool{}, map[string]bool{}
	for _, focus := range focuses.Focuses {
		focusIDs[focus.FocusID] = true
	}
	for _, entry := range prompts.Prompts {
		promptIDs[entry.PromptID] = true
	}
	if !promptIDs[display.PromptID] {
		return fmt.Errorf("implementation_disposition_display default prompt %q is not registered", display.PromptID)
	}
	for _, focusID := range slices.Sorted(maps.Keys(display.ByFocus)) {
		if !focusIDs[focusID] {
			return fmt.Errorf("implementation_disposition_display.by_focus: focus %q is not registered", focusID)
		}
		if id := display.ByFocus[focusID].PromptID; !promptIDs[id] {
			return fmt.Errorf("implementation_disposition_display.by_focus[%q]: prompt %q is not registered", focusID, id)
		}
	}
	return nil
}
