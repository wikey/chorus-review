package catalog

import "errors"

const (
	ContextOptionCandidatesFramedGeneralV2        = "option_candidates.framed_general.v2"
	ContextOptionCandidatesFramedAssignedV2       = "option_candidates.framed_assigned.v2"
	ContextOptionEvaluationsV2                    = "option_evaluations.v2"
	FramedOptionCandidatesArtifactTypeV2          = "chorus-review.framed-option-candidates-response.v2"
	FramedOptionEvaluationsArtifactTypeV2         = "chorus-review.framed-option-evaluations-response.v2"
	FramedOptionCandidatesGeneralProjectionRefV2  = "framed-option-candidates-general-v2-shared"
	FramedOptionCandidatesAssignedProjectionRefV2 = "framed-option-candidates-assigned-v2-shared"
	FramedOptionEvaluationsProjectionRefV2        = "framed-option-evaluations-v2-shared"
)

func FramedOptionsContextFor(mode string, evaluation bool) (string, error) {
	if evaluation {
		if mode != "framed_general" && mode != "framed_assigned" {
			return "", errors.New("evaluation needs selected framed mode")
		}
		return ContextOptionEvaluationsV2, nil
	}
	switch mode {
	case "framed_general":
		return ContextOptionCandidatesFramedGeneralV2, nil
	case "framed_assigned":
		return ContextOptionCandidatesFramedAssignedV2, nil
	default:
		return "", errors.New("Options generation needs selected framed mode")
	}
}

// ValidateFramedOptionsCandidateCount applies the explicit captured v2 limit.
func ValidateFramedOptionsCandidateCount(context string, maximum, received int) error {
	switch context {
	case ContextOptionCandidatesFramedGeneralV2:
		if maximum < 1 || maximum > 4 || received < 1 || received > maximum {
			return errors.New("candidate count exceeds the captured complete-frame range")
		}
	case ContextOptionCandidatesFramedAssignedV2:
		if maximum != 2 || received != 2 {
			return errors.New("assigned candidates require the captured exact pair")
		}
	default:
		return errors.New("context has no framed Options candidate policy")
	}
	return nil
}

func framedOptionsPolicyForContext(context string) (SemanticPolicy, bool) {
	base := func(ref, validator string, rules ...string) SemanticPolicy {
		return SemanticPolicy{PolicySchema: SemanticPolicySchemaV1, PolicyRef: ref, ContextRef: context, ValidatorRef: validator, RuleClasses: rules}
	}
	switch context {
	case ContextOptionCandidatesFramedGeneralV2:
		value := base("option-candidates-framed-general-policy.v2", "framed-option-candidates-validator.v2", "exact_unit_binding", "complete_solution_content", "known_sources", "free_full_frame", "captured_positive_maximum")
		value.MinimumCandidates, value.MaximumCandidates = intValue(1), intValue(4)
		value.DimensionMode, value.SourceMode = "complete_frame_free", "selected_unit"
		return value, true
	case ContextOptionCandidatesFramedAssignedV2:
		value := base("option-candidates-framed-assigned-policy.v2", "framed-option-candidates-validator.v2", "exact_unit_binding", "complete_solution_content", "known_sources", "one_known_direction", "one_free_full_frame", "captured_exact_count")
		value.MinimumCandidates, value.MaximumCandidates = intValue(2), intValue(2)
		value.DimensionMode, value.SourceMode = "assigned_direction_and_free", "selected_unit"
		return value, true
	case ContextOptionEvaluationsV2:
		value := base("option-evaluations-policy.v2", "framed-option-evaluations-validator.v2", "exact_unit_binding", "complete_same_unit_peers", "known_unique_candidates", "complete_configured_rubric")
		value.SourceMode = "selected_unit_and_peers"
		return value, true
	default:
		return SemanticPolicy{}, false
	}
}
