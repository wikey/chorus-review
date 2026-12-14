package run

import (
	"errors"

	"github.com/wikey/chorus-review/internal/store"
)

// reviewAuthorityPinV8 returns the run's downstream Review authority pin:
// the completed Review record when the run completed factually, else the
// historically approved record. It never discriminates flow on its own; the
// captured run identity owns flow selection, and callers keep the captured
// historical behavior when only the approved record is bound.
func reviewAuthorityPinV8(state State) *store.ContentRef {
	if state.ReviewControl.CompletedReviewRef != nil {
		return state.ReviewControl.CompletedReviewRef
	}
	return state.ReviewControl.ApprovedReviewRecordRef
}

// reviewAuthorityV8 is the shared downstream Review authority view: the
// authority pin plus the selected frozen roster the Framing and Options
// consumers derive their role authorities and downstream pins from. The
// completion basis derives its roster from the completion record's final
// candidate; the historical basis carries the approved record's frozen roster.
type reviewAuthorityV8 struct {
	CompletionBasis bool
	Pin             store.ContentRef
	FrozenRoster    []FrozenReviewRoleV2
}

// readReviewAuthorityV8 derives the shared Review authority view for the
// basis the run actually bound. A run that bound neither authority refuses;
// a completed run never consults the historical approved record, and a
// historically approved run never consults the completion record. The deep
// completion-step validation lives in the framing-input graph input; this
// read validates the records and the run's own control binding.
func readReviewAuthorityV8(reader *store.Store, state State) (reviewAuthorityV8, error) {
	pin := reviewAuthorityPinV8(state)
	if pin == nil {
		return reviewAuthorityV8{}, errors.New("Review control lacks its downstream authority pin")
	}
	if state.ReviewControl.CompletedReviewRef != nil {
		record, candidate, err := readCurrentCompletedReviewV8(reader, state, *pin)
		if err != nil {
			return reviewAuthorityV8{}, err
		}
		roster, err := completionFrozenRosterV8(state, record, candidate)
		if err != nil {
			return reviewAuthorityV8{}, err
		}
		return reviewAuthorityV8{CompletionBasis: true, Pin: *pin, FrozenRoster: roster}, nil
	}
	record, err := readJSON[ReviewRecordV2](reader, *state.ReviewControl.ApprovedReviewRecordRef)
	if err != nil {
		return reviewAuthorityV8{}, err
	}
	return reviewAuthorityV8{CompletionBasis: false, Pin: *state.ReviewControl.ApprovedReviewRecordRef, FrozenRoster: record.FrozenRoster}, nil
}

// readCurrentCompletedReviewV8 validates the completion record of the run's
// factual Review completion and its final candidate. The historical approval
// validator owns the approved basis; this validator owns the completion one.
func readCurrentCompletedReviewV8(reader *store.Store, state State, ref store.ContentRef) (ReviewCompletionRecordV1, reviewCandidateWire, error) {
	record, err := readJSON[ReviewCompletionRecordV1](reader, ref)
	if err != nil {
		return record, reviewCandidateWire{}, err
	}
	if record.CompletionSchema != ReviewCompletionArtifactV1 || record.ProcessingOutcome != reviewCompletionProcessingOutcome {
		return record, reviewCandidateWire{}, errors.New("invalid Review completion record")
	}
	candidate, err := readJSON[reviewCandidateWire](reader, record.FinalCandidateRef)
	if err != nil {
		return record, candidate, err
	}
	if candidate.ReviewCandidateSchema != ReviewCandidateArtifactV1 || candidate.ConfigurationResolutionRef != state.Configuration.Resolution.Content || !candidate.Composition.ApprovalReady || candidate.NormalizedPreviewRef == nil {
		return record, candidate, errors.New("completed Review candidate is not the admitted final candidate")
	}
	if state.ReviewControl.CompletedReviewRef == nil || *state.ReviewControl.CompletedReviewRef != ref {
		return record, candidate, errors.New("Review control did not bind this completion record")
	}
	return record, candidate, nil
}

// completionFrozenRosterV8 derives the frozen-roster projection of a
// completion record: every role branch the completed candidate selected
// factually, with its selected value, downstream target, and recorded
// selection source. Each selected branch must trace to a selected assignment
// disposition; omitted and unresolved branches are not roster members.
func completionFrozenRosterV8(state State, record ReviewCompletionRecordV1, candidate reviewCandidateWire) ([]FrozenReviewRoleV2, error) {
	roster := make([]FrozenReviewRoleV2, 0, len(candidate.RoleBranches))
	for _, branch := range candidate.RoleBranches {
		if branch.Source != "provider_attempt" && branch.Source != "operator_response" {
			continue
		}
		if branch.SelectedValueRef == nil || branch.SelectedTargetRef == "" {
			return nil, errors.New("completed Review roster branch lacks its selected disposition")
		}
		member := FrozenReviewRoleV2{RoleID: branch.RoleID, SelectionSource: branch.Source, SelectedValueRef: *branch.SelectedValueRef, DownstreamTargetRef: branch.SelectedTargetRef, RequiredDownstreamProjectionRefs: branch.RequiredDownstreamProjectionRefs}
		matched := false
		for _, assignment := range state.AssignmentExecution.Assignments {
			if assignment.Status == "selected" && assignment.SelectedTargetRef == member.DownstreamTargetRef && assignment.SelectedValueRef != nil && *assignment.SelectedValueRef == member.SelectedValueRef {
				matched = true
				break
			}
		}
		if !matched {
			return nil, errors.New("completed Review roster branch lacks a selected assignment disposition")
		}
		roster = append(roster, member)
	}
	if len(roster) == 0 {
		return nil, errors.New("completed Review froze no selected roles")
	}
	return roster, nil
}
