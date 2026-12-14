package run

import (
	"errors"
	"fmt"
	"time"

	"github.com/wikey/chorus-review/internal/store"
)

const (
	AssignmentArtifactV1         = "chorus-review.assignment.v1"
	AssignmentWaveArtifactV1     = "chorus-review.assignment-wave.v1"
	AssignmentDecisionArtifactV1 = "chorus-review.assignment-decision.v1"
)

type AssignmentV1 struct {
	AssignmentSchema                 string            `json:"assignment_schema"`
	AssignmentRef                    string            `json:"assignment_ref"`
	ConfigurationResolutionRef       store.ContentRef  `json:"configuration_resolution_ref"`
	StageRef                         string            `json:"stage_ref"`
	StepRef                          string            `json:"step_ref"`
	TaskRef                          string            `json:"task_ref"`
	MemberID                         string            `json:"member_id"`
	RoleID                           string            `json:"role_id"`
	RoleInstructionRef               store.ContentRef  `json:"role_instruction_ref"`
	CanonicalResponseContractRef     store.ContentRef  `json:"canonical_response_contract_ref"`
	GenerationProjectionRef          store.ContentRef  `json:"generation_projection_ref"`
	ProjectionRef                    string            `json:"projection_ref"`
	ConstructionInputRefs            []ArtifactRef     `json:"construction_input_refs"`
	TargetPolicySource               string            `json:"target_policy_source"`
	AutomaticTargetAliases           []string          `json:"automatic_target_aliases"`
	AutomaticTargetRefs              []string          `json:"automatic_target_refs"`
	ApprovedDownstreamPinRef         *store.ContentRef `json:"approved_downstream_pin_ref,omitempty"`
	CompatibleRegistryTargetRefs     []string          `json:"compatible_registry_target_refs"`
	RequiredDownstreamProjectionRefs []string          `json:"required_downstream_projection_refs"`
	ReviewMemberCompatibleTargetRefs []string          `json:"review_member_compatible_target_refs"`
	AutomaticTargetPosition          *int              `json:"automatic_target_position,omitempty"`
	FallbackChainRef                 *string           `json:"fallback_chain_ref,omitempty"`
	FallbackToleranceLimit           int               `json:"fallback_tolerance_limit"`
	FallbackUnitsConsumed            int               `json:"fallback_units_consumed"`
	FallbackUnitsRemaining           int               `json:"fallback_units_remaining"`
	AttemptNumber                    int               `json:"attempt_number"`
	PredecessorAssignmentRef         *string           `json:"predecessor_assignment_ref,omitempty"`
	AdvanceCause                     string            `json:"advance_cause,omitempty"`
	AdvanceTrigger                   string            `json:"advance_trigger,omitempty"`
	AdvanceFromPosition              *int              `json:"advance_from_position,omitempty"`
	AdvanceToPosition                *int              `json:"advance_to_position,omitempty"`
}
type reviewCallAuthority struct {
	AnswerRef        store.ContentRef
	OperatorInputRef store.ContentRef
	Action           string
}
type AssignmentDecisionV1 struct {
	DecisionSchema           string            `json:"decision_schema"`
	DecisionRef              string            `json:"decision_ref"`
	AssignmentRef            store.ContentRef  `json:"assignment_ref"`
	Source                   string            `json:"source"`
	Action                   string            `json:"action"`
	SelectedTargetRef        string            `json:"selected_target_ref,omitempty"`
	PredecessorAssignmentRef *store.ContentRef `json:"predecessor_assignment_ref,omitempty"`
	AnswerRef                *store.ContentRef `json:"answer_ref,omitempty"`
	OperatorInputRef         *store.ContentRef `json:"operator_input_ref,omitempty"`
	CommittedAt              string            `json:"committed_at"`
}
type plannedStartOffsetV1 struct {
	AssignmentRef store.ContentRef `json:"assignment_ref"`
	OffsetMS      int64            `json:"offset_ms"`
}
type AssignmentWaveV1 struct {
	WaveSchema          string                 `json:"wave_schema"`
	WaveRef             string                 `json:"wave_ref"`
	AssignmentRefs      []store.ContentRef     `json:"assignment_refs"`
	Mode                string                 `json:"mode"`
	PlannedStartOffsets []plannedStartOffsetV1 `json:"planned_start_offsets"`
	InteractionRef      *string                `json:"interaction_ref"`
}

func validateAssignment(value AssignmentV1) error {
	if value.AssignmentSchema != AssignmentArtifactV1 || value.AssignmentRef == "" || !validContentRef(value.ConfigurationResolutionRef) || value.StageRef == "" || value.StepRef == "" || value.TaskRef == "" || value.MemberID == "" || value.RoleID == "" || !validContentRef(value.RoleInstructionRef) || !validContentRef(value.CanonicalResponseContractRef) || !validContentRef(value.GenerationProjectionRef) || value.ProjectionRef == "" || len(value.ConstructionInputRefs) == 0 || len(value.AutomaticTargetAliases) != len(value.AutomaticTargetRefs) || len(value.CompatibleRegistryTargetRefs) == 0 || value.RequiredDownstreamProjectionRefs == nil || value.ReviewMemberCompatibleTargetRefs == nil || value.AttemptNumber < 1 {
		return errors.New("invalid assignment")
	}
	if value.AdvanceCause != "" {
		if value.AdvanceCause != "automatic" || (value.AdvanceTrigger != "launch_refused" && value.AdvanceTrigger != "wiring_failure") || value.PredecessorAssignmentRef == nil || value.AdvanceFromPosition == nil || value.AdvanceToPosition == nil || *value.AdvanceToPosition != *value.AdvanceFromPosition+1 || *value.AdvanceFromPosition < 0 || value.AutomaticTargetPosition == nil || *value.AdvanceToPosition != *value.AutomaticTargetPosition {
			return errors.New("automatic advance evidence is incomplete or inconsistent")
		}
	} else if value.AdvanceTrigger != "" || value.AdvanceFromPosition != nil || value.AdvanceToPosition != nil {
		return errors.New("advance fields require an automatic cause")
	}
	if value.TargetPolicySource != "profile_order" && value.TargetPolicySource != "approved_downstream_pin" && value.TargetPolicySource != "recovery_pin" || value.FallbackToleranceLimit < 0 || value.FallbackUnitsConsumed < 0 || value.FallbackUnitsRemaining < 0 || value.FallbackUnitsConsumed+value.FallbackUnitsRemaining != value.FallbackToleranceLimit {
		return errors.New("invalid assignment target policy or fallback accounting")
	}
	if value.TargetPolicySource == "profile_order" {
		if len(value.AutomaticTargetRefs) == 0 || value.ApprovedDownstreamPinRef != nil || value.FallbackChainRef == nil || value.AutomaticTargetPosition == nil || *value.AutomaticTargetPosition < 0 || *value.AutomaticTargetPosition >= len(value.AutomaticTargetRefs) || value.FallbackUnitsConsumed != *value.AutomaticTargetPosition || value.StageRef != "review" || len(value.ReviewMemberCompatibleTargetRefs) == 0 {
			return errors.New("invalid profile-order assignment")
		}
	} else if len(value.AutomaticTargetRefs) != 0 || value.ApprovedDownstreamPinRef == nil || value.FallbackChainRef != nil || value.AutomaticTargetPosition != nil || value.FallbackToleranceLimit != 0 {
		return errors.New("invalid pinned assignment")
	}
	if value.StageRef == "review" && len(value.ReviewMemberCompatibleTargetRefs) == 0 || value.StageRef != "review" && (len(value.RequiredDownstreamProjectionRefs) != 0 || len(value.ReviewMemberCompatibleTargetRefs) != 0) {
		return errors.New("invalid Review projection closure")
	}
	return nil
}
func validateAssignmentDecision(value AssignmentDecisionV1) error {
	if value.DecisionSchema != AssignmentDecisionArtifactV1 || value.DecisionRef == "" || !validContentRef(value.AssignmentRef) || value.Source != "profile_policy" && value.Source != "operator_cue" || value.Action != "dispatch_profile_target" && value.Action != "automatic_fallback" && value.Action != "dispatch_target" && value.Action != "retry_same_target" && value.Action != "operator_supply_response" || value.Action != "operator_supply_response" && value.SelectedTargetRef == "" {
		return errors.New("invalid assignment decision")
	}
	profileAction := value.Action == "dispatch_profile_target" || value.Action == "automatic_fallback"
	if profileAction != (value.Source == "profile_policy") || value.Action == "automatic_fallback" && value.PredecessorAssignmentRef == nil || (value.Action == "retry_same_target" || value.Action == "dispatch_target") && value.Source == "operator_cue" && value.PredecessorAssignmentRef == nil || value.Source == "profile_policy" && (value.AnswerRef != nil || value.OperatorInputRef != nil) || value.Source == "operator_cue" && (value.AnswerRef == nil || value.OperatorInputRef == nil) {
		return errors.New("invalid assignment decision authority")
	}
	if _, err := time.Parse(time.RFC3339Nano, value.CommittedAt); err != nil {
		return fmt.Errorf("invalid assignment decision time: %w", err)
	}
	return nil
}
