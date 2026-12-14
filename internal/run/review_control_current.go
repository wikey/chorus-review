package run

import (
	"errors"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/normalize"
	"github.com/wikey/chorus-review/internal/store"
)

type reviewControlCueV2 struct {
	CueSchema      string                    `json:"cue_schema" yaml:"cue_schema"`
	InteractionRef string                    `json:"interaction_ref" yaml:"interaction_ref"`
	Response       reviewControlResponseWire `json:"response" yaml:"response"`
}
type reviewControlResponseWire struct {
	ResponseSchema string                    `json:"response_schema" yaml:"response_schema"`
	Action         string                    `json:"action" yaml:"action"`
	RoleActions    []reviewControlRoleAction `json:"role_actions,omitempty" yaml:"role_actions,omitempty"`
	CandidateRef   *store.ContentRef         `json:"candidate_ref,omitempty" yaml:"candidate_ref,omitempty"`
}
type reviewControlRoleAction struct {
	RoleID              string `json:"role_id" yaml:"role_id"`
	Action              string `json:"action" yaml:"action"`
	TargetRef           string `json:"target_ref,omitempty" yaml:"target_ref,omitempty"`
	ResponsePath        string `json:"response_path,omitempty" yaml:"response_path,omitempty"`
	ResponseSHA256      string `json:"response_sha256,omitempty" yaml:"response_sha256,omitempty"`
	Preparation         string `json:"preparation,omitempty" yaml:"preparation,omitempty"`
	DownstreamTargetRef string `json:"downstream_target_ref,omitempty" yaml:"downstream_target_ref,omitempty"`
}
type FrozenReviewRoleV2 struct {
	RoleID                           string           `json:"role_id"`
	SelectionSource                  string           `json:"selection_source"`
	SelectedValueRef                 store.ContentRef `json:"selected_value_ref"`
	DownstreamTargetRef              string           `json:"downstream_target_ref"`
	RequiredDownstreamProjectionRefs []string         `json:"required_downstream_projection_refs"`
}
type ReviewRecordV2 struct {
	ReviewRecordSchema         string               `json:"review_record_schema"`
	Outcome                    string               `json:"outcome"`
	ConfigurationResolutionRef store.ContentRef     `json:"configuration_resolution_ref"`
	FinalCandidateRef          store.ContentRef     `json:"final_candidate_ref"`
	RosterFrozen               bool                 `json:"roster_frozen"`
	ApprovalAnswerRef          *store.ContentRef    `json:"approval_answer_ref,omitempty"`
	StopAnswerRef              *store.ContentRef    `json:"stop_answer_ref,omitempty"`
	FrozenRoster               []FrozenReviewRoleV2 `json:"frozen_roster"`
	ExplicitlyOmittedRoles     []string             `json:"explicitly_omitted_roles"`
	ProviderSelectedCount      int                  `json:"provider_selected_count"`
	OperatorSelectedCount      int                  `json:"operator_selected_count"`
	CleanProviderRoster        bool                 `json:"clean_provider_roster"`
}

func applyCandidateSelections(roles []roleResult, candidate reviewCandidateWire) {
	for i, branch := range candidate.RoleBranches {
		switch branch.Source {
		case "provider_attempt":
			roles[i].Operator = nil
			roles[i].Selected = nil
			if branch.SelectedValueRef != nil {
				for n := range roles[i].Attempts {
					attempt := &roles[i].Attempts[n]
					if attempt.Attempt.StructuredValueRef != nil && *attempt.Attempt.StructuredValueRef == *branch.SelectedValueRef {
						roles[i].Selected = attempt
					}
				}
			}
		case "operator_response":
			roles[i].Selected = nil
		default:
			roles[i].Selected, roles[i].Operator = nil, nil
		}
	}
}

func validateTerminalReviewResponse(response reviewControlResponseWire, action string) error {
	if response.Action != action || len(response.RoleActions) != 0 {
		return errors.New("invalid terminal Review-control response")
	}
	if action == "approve_review" {
		if response.CandidateRef == nil {
			return errors.New("approval lacks Candidate ref")
		}
	} else if response.CandidateRef != nil {
		return errors.New("stop carries Candidate ref")
	}
	return nil
}

// The accepted-answer crash continuation uses this same deterministic record
// construction; only its already admitted log effects differ from a fresh Cue.
func buildApprovedReviewRecordV2(candidate reviewCandidateWire, candidateRef, answerRef store.ContentRef) (ReviewRecordV2, error) {
	record := ReviewRecordV2{ReviewRecordSchema: "chorus-review.review-record.v2", Outcome: "approved", ConfigurationResolutionRef: candidate.ConfigurationResolutionRef, FinalCandidateRef: candidateRef, RosterFrozen: true, ApprovalAnswerRef: &answerRef, FrozenRoster: []FrozenReviewRoleV2{}, ExplicitlyOmittedRoles: []string{}, ProviderSelectedCount: candidate.ProviderSelectedCount, OperatorSelectedCount: candidate.OperatorSelectedCount}
	for _, branch := range candidate.RoleBranches {
		if branch.Source == "omitted" {
			record.ExplicitlyOmittedRoles = append(record.ExplicitlyOmittedRoles, branch.RoleID)
			continue
		}
		if branch.SelectedValueRef == nil || branch.SelectedTargetRef == "" {
			return ReviewRecordV2{}, errors.New("approval branch lacks selected value or downstream pin")
		}
		record.FrozenRoster = append(record.FrozenRoster, FrozenReviewRoleV2{branch.RoleID, branch.Source, *branch.SelectedValueRef, branch.SelectedTargetRef, append([]string{}, branch.RequiredDownstreamProjectionRefs...)})
	}
	record.CleanProviderRoster = record.OperatorSelectedCount == 0
	return record, nil
}

// A captured Stop prefix materializes the same Review Record as a fresh Cue;
// its accepted answer itself, not a new operator action, owns that record.
func buildStoppedReviewRecordV2(candidate reviewCandidateWire, candidateRef, answerRef store.ContentRef) ReviewRecordV2 {
	return ReviewRecordV2{ReviewRecordSchema: "chorus-review.review-record.v2", Outcome: "stopped", ConfigurationResolutionRef: candidate.ConfigurationResolutionRef, FinalCandidateRef: candidateRef, RosterFrozen: false, StopAnswerRef: &answerRef, FrozenRoster: []FrozenReviewRoleV2{}, ExplicitlyOmittedRoles: omittedCandidateRoles(candidate), ProviderSelectedCount: candidate.ProviderSelectedCount, OperatorSelectedCount: candidate.OperatorSelectedCount, CleanProviderRoster: false}
}

func omittedCandidateRoles(candidate reviewCandidateWire) []string {
	out := []string{}
	for _, branch := range candidate.RoleBranches {
		if branch.Source == "omitted" {
			out = append(out, branch.RoleID)
		}
	}
	return out
}

type reviewAdjustmentSelection struct {
	EnforceCumulativeOmit bool // v8: no-dispatch adjustment must retain an approvable quorum
	CanOmit               func(reviewCandidateWire, string) bool
	RoleIndex             func(string) int
	Target                func(string) (catalog.ResolvedTarget, int, bool)
	Prepare               func(*store.Store, int, int, int, int, catalog.Role, catalog.ResolvedTarget, string, string, *store.ContentRef, *reviewCallAuthority) (preparedCall, error)
	Materialize           func(*store.Store, string, []preparedCall, []store.ContentRef, *string) (store.ContentRef, *ParallelCallPlanV1, store.ContentRef, error)
	RequestType           string
	ReviewSchema          []byte
	Finish                func(string, *store.RunWriter, *store.Store, string, []store.Warning, State, []roleResult, store.ContentRef, store.ContentRef, store.ContentRef, map[string]bool, string, AssignmentExecutionState) (SingResult, error)
}

// continueReviewControl consumes the already answered interaction and captured
// requests; it neither reopens response paths nor reapplies authorization.
type reviewControlContinuationSelection struct {
	Roles        []catalog.PreparedRole
	ReviewSchema []byte
	Limit        int
	RestorePlan  func(ParallelCallPlanV1) ([]preparedCall, error)
	Finish       func(State, []roleResult, store.ContentRef, store.ContentRef, store.ContentRef, map[string]bool, AssignmentExecutionState) (SingResult, error)
}

func latestAssignmentForRole(reader *store.Store, state State, role string) (store.ContentRef, error) {
	for i := len(state.AssignmentExecution.Assignments) - 1; i >= 0; i-- {
		item := state.AssignmentExecution.Assignments[i]
		value, err := readJSON[AssignmentV1](reader, item.AssignmentArtifactRef)
		if err == nil && value.RoleID == role {
			return item.AssignmentArtifactRef, nil
		}
	}
	return store.ContentRef{}, errors.New("role has no predecessor assignment")
}
func capturedTarget(prepared catalog.Prepared, ref string) (catalog.ResolvedTarget, int, bool) {
	for i, target := range prepared.CapturedTargets {
		if target.TargetRef == ref {
			return target, i, true
		}
	}
	return catalog.ResolvedTarget{}, -1, false
}
func targetSupports(prepared catalog.Prepared, ref string, projections []string) bool {
	target, _, ok := capturedTarget(prepared, ref)
	if !ok {
		return false
	}
	for _, projection := range projections {
		if !containsString(target.SupportedProjectionRefs, projection) {
			return false
		}
	}
	return true
}

func normalizeAdjustedReviewFromRoles(preparedRoles []catalog.PreparedRole, sources []catalog.MaterializedSource, roles []roleResult, omitted map[string]bool) normalize.Result {
	slots := []normalize.Slot{}
	for i, result := range roles {
		role := preparedRoles[i].Role.RoleID
		if omitted[role] {
			continue
		}
		if result.Operator != nil {
			slots = append(slots, normalize.Slot{Role: role, Response: result.Operator.Parsed})
		} else if result.Selected != nil {
			slots = append(slots, normalize.Slot{Role: role, Response: result.Selected.Parsed})
		} else {
			slots = append(slots, normalize.Slot{Role: role, Failed: true})
		}
	}
	selected, aliases := []normalize.Source{}, []normalize.Alias{}
	for _, source := range sources {
		if source.Content != nil {
			selected = append(selected, normalize.Source{SourceRef: source.SourceRef, Content: source.Content})
			aliases = append(aliases, normalize.Alias{Alias: source.RequestAlias, SourceRef: source.SourceRef})
		}
	}
	return normalize.Run(slots, selected, aliases)
}
