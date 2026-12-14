package run

import (
	"errors"
	"reflect"

	"github.com/wikey/chorus-review/internal/store"
)

// This is an effect-owned join of actual admitted operands, not reconstruction
// of an approval or permission carried by a copied record/candidate header.
func readCurrentApprovedReviewV8(reader *store.Store, log ReducedRunLog, ref store.ContentRef) (ReviewRecordV2, reviewCandidateWire, error) {
	invalid := errors.New("invalid approved Review Record v2")
	record, err := readJSON[ReviewRecordV2](reader, ref)
	if err != nil {
		return record, reviewCandidateWire{}, err
	}
	candidate, err := readJSON[reviewCandidateWire](reader, record.FinalCandidateRef)
	if err != nil {
		return record, candidate, err
	}
	if err := validateCurrentApprovedReviewFieldsV8(log.Configuration.Resolution.Content, record, candidate); err != nil {
		return record, candidate, err
	}
	control := log.ReviewControl
	owner, exists := log.Steps["review"]
	if log.Configuration.Resolution.ArtifactType != ConfigurationResolutionArtifactV8 || !exists || owner.Stage != "review" || owner.Status != "closed" || owner.Outcome != "completed" || owner.Result == nil || *owner.Result != ref || !control.RosterFrozen || control.ApprovedReviewRecordRef == nil || *control.ApprovedReviewRecordRef != ref {
		return record, candidate, invalid
	}
	published := 0
	for _, output := range owner.Outputs {
		if output.ArtifactType == "chorus-review.review-record.v2" && output.Content == ref {
			published++
		}
	}
	if published != 1 || admittedCueInputCount(owner.Inputs, *record.ApprovalAnswerRef) != 1 {
		return record, candidate, invalid
	}
	accepted := 0
	for _, interaction := range log.Interactions {
		if interaction.Answer == nil || record.ApprovalAnswerRef == nil || *interaction.Answer != *record.ApprovalAnswerRef {
			continue
		}
		requested := interaction.Requested
		if interaction.Presentation != "review-control" || interaction.Recovery != nil || interaction.Open || requested == nil || requested.Stage != "review" || requested.Step != "review" || len(requested.Refs) != 3 || requested.Refs[1] != record.FinalCandidateRef || interaction.AnsweredSequence <= requested.Sequence || len(interaction.Actions) != 1 || interaction.Actions[0] != "approve_review" {
			return record, candidate, invalid
		}
		accepted++
	}
	if accepted != 1 {
		return record, candidate, invalid
	}
	return record, candidate, nil
}

func validateCurrentApprovedReviewFieldsV8(configuration store.ContentRef, record ReviewRecordV2, candidate reviewCandidateWire) error {
	invalid := errors.New("invalid approved Review Record v2")
	if record.ReviewRecordSchema != "chorus-review.review-record.v2" || record.Outcome != "approved" || !record.RosterFrozen || record.ApprovalAnswerRef == nil || record.StopAnswerRef != nil || candidate.ReviewCandidateSchema != ReviewCandidateArtifactV1 || record.ConfigurationResolutionRef != configuration || candidate.ConfigurationResolutionRef != record.ConfigurationResolutionRef || !candidate.Composition.ApprovalReady || !candidate.Composition.Coherent || candidate.Composition.UnresolvedCount != 0 || len(record.ExplicitlyOmittedRoles) != candidate.Composition.OmittedCount || candidate.Composition.SelectedCount+candidate.Composition.OmittedCount != len(candidate.RoleBranches) || record.ProviderSelectedCount != candidate.ProviderSelectedCount || record.OperatorSelectedCount != candidate.OperatorSelectedCount || record.CleanProviderRoster != candidate.CleanProviderSelection {
		return invalid
	}
	pins := make(map[string]FrozenReviewRoleV2, len(record.FrozenRoster))
	for _, pin := range record.FrozenRoster {
		if _, exists := pins[pin.RoleID]; exists {
			return invalid
		}
		pins[pin.RoleID] = pin
	}
	omitted := make(map[string]bool, len(record.ExplicitlyOmittedRoles))
	for _, role := range record.ExplicitlyOmittedRoles {
		if omitted[role] {
			return invalid
		}
		omitted[role] = true
	}
	seen := map[string]bool{}
	for _, branch := range candidate.RoleBranches {
		if seen[branch.RoleID] {
			return invalid
		}
		seen[branch.RoleID] = true
		if branch.Source == "omitted" {
			if !omitted[branch.RoleID] || branch.SelectedValueRef != nil || branch.SelectedTargetRef != "" {
				return invalid
			}
			delete(omitted, branch.RoleID)
			continue
		}
		if branch.SelectedValueRef == nil || (branch.Source != "provider_attempt" && branch.Source != "operator_response") {
			return invalid
		}
		want := FrozenReviewRoleV2{RoleID: branch.RoleID, SelectionSource: branch.Source, SelectedValueRef: *branch.SelectedValueRef, DownstreamTargetRef: branch.SelectedTargetRef, RequiredDownstreamProjectionRefs: append([]string{}, branch.RequiredDownstreamProjectionRefs...)}
		if pin, exists := pins[branch.RoleID]; !exists || !reflect.DeepEqual(pin, want) {
			return invalid
		}
		delete(pins, branch.RoleID)
	}
	if len(pins) != 0 || len(omitted) != 0 || len(record.FrozenRoster) != candidate.Composition.SelectedCount || candidate.Composition.SelectedCount != candidate.ProviderSelectedCount+candidate.OperatorSelectedCount {
		return invalid
	}
	return nil
}
