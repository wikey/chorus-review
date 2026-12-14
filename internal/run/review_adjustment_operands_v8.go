package run

import (
	"errors"
	"fmt"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/store"
)

// admittedReviewAdjustmentV8 carries the adjusted-review derivation operands
// the retained presentation and the completion publication node share.
type admittedReviewAdjustmentV8 struct {
	Omitted  map[string]bool
	Previous *store.ContentRef
}

// admittedReviewAdjustmentOperandsV8 reconstructs the adjusted-review operands
// exactly as the retained presentation does: the admitted adjust cue, the
// prior candidate's omissions, the admitted omit actions, the stale-selection
// clearing for admitted re-dispatches, and the uncovered required-role
// refusal. The occurrence is the answered coordinate the re-settled wave
// carries. The completion publication node passes the same operands, so an
// adjusted completion derives the same candidate the retained presentation
// presents — one derivation, no second candidate semantics.
func admittedReviewAdjustmentOperandsV8(reader *store.Store, state State, log ReducedRunLog, prepared catalog.PreparedConfigurationV3, roles []roleResult, occurrence stageGraphOccurrence, label string) ([]roleResult, admittedReviewAdjustmentV8, error) {
	fail := func(err error) ([]roleResult, admittedReviewAdjustmentV8, error) {
		return nil, admittedReviewAdjustmentV8{}, err
	}
	omitted := map[string]bool{}
	var previous *store.ContentRef
	interaction, exists := log.Interactions[occurrence.InteractionID]
	if !exists || interaction.Answer == nil || interaction.Requested == nil || len(interaction.Requested.Refs) != 3 || interaction.AnsweredSequence != occurrence.Sequence {
		return fail(fmt.Errorf("adjusted Review %s lost its actual predecessor answer", label))
	}
	cue, _, err := readAdmittedReviewControlCue(reader, *interaction.Answer)
	if err != nil {
		return fail(err)
	}
	if cue.Response.Action != "adjust_roles" || cue.InteractionRef != occurrence.InteractionID {
		return fail(fmt.Errorf("adjusted Review %s lacks its admitted action", label))
	}
	ref := interaction.Requested.Refs[1]
	previous = &ref
	prior, err := readJSON[reviewCandidateWire](reader, ref)
	if err != nil {
		return fail(err)
	}
	for _, role := range omittedCandidateRoles(prior) {
		omitted[role] = true
	}
	for _, action := range cue.Response.RoleActions {
		if action.Action == "omit_role" {
			omitted[action.RoleID] = true
		}
		if action.Action != "dispatch_target" {
			continue
		}
		current, err := latestAssignmentForRole(reader, state, action.RoleID)
		if err != nil {
			return fail(err)
		}
		var row *AssignmentState
		for i := range state.AssignmentExecution.Assignments {
			if state.AssignmentExecution.Assignments[i].AssignmentArtifactRef == current {
				row = &state.AssignmentExecution.Assignments[i]
				break
			}
		}
		if row == nil {
			return fail(errors.New("adjusted Review lacks its actual selected descendant row"))
		}
		for i, role := range prepared.Roles {
			if role.Role.RoleID != action.RoleID {
				continue
			}
			if row.Status != "selected" {
				roles[i].Selected, roles[i].Operator = nil, nil
			}
			if roles[i].Selected != nil && roles[i].Selected.Attempt.AssignmentRef != current {
				roles[i].Selected = nil
			}
			if row.OperatorResponseRef == nil {
				roles[i].Operator = nil
			}
		}
	}
	for _, id := range prepared.Profile.ReviewChorus.RequiredRoles {
		index := -1
		for i, role := range prepared.Roles {
			if role.Role.RoleID == id {
				index = i
				break
			}
		}
		if index < 0 || roles[index].Selected == nil && roles[index].Operator == nil {
			return fail(errors.New("adjusted Review retains an uncovered required role"))
		}
	}
	return roles, admittedReviewAdjustmentV8{Omitted: omitted, Previous: previous}, nil
}
