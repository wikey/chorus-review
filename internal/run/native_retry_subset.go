package run

import (
	"encoding/hex"
	"errors"
	"path/filepath"
	"strings"

	"github.com/wikey/chorus-review/internal/store"
)

const scopedAssignmentRecoveryResponse = "chorus-review.assignment-recovery-response.v2"
const scopedRecoveryInteractionSchema = "chorus-review.assignment-recovery-interaction.v2"

func recoveryResponseContract(recovery *ComputedRecoveryInteraction) string {
	if recovery == nil {
		return ""
	}
	switch recovery.RecoverySchema {
	case sharedRecoveryInteractionSchemaV1:
		return "chorus-review.assignment-recovery-response.v1"
	case scopedRecoveryInteractionSchema:
		return scopedAssignmentRecoveryResponse
	default:
		return ""
	}
}

type scopedRetrySelection struct {
	member ComputedRecoveryFailure
	action assignmentRecoveryActionV1
}

// selectScopedRetrySubset checks the whole supplied scope against one current
// menu before any supply preparation or retry construction. It returns only
// explicitly selected rows, in captured order. The caller still owns binding
// the menu, answer and effects to the exact current interaction under custody.
func selectScopedRetrySubset(menu []ComputedRecoveryFailure, answer assignmentRecoveryResponseV1) ([]scopedRetrySelection, error) {
	if answer.ResponseSchema != scopedAssignmentRecoveryResponse {
		return nil, errors.New("scoped retry answer has a different response contract")
	}
	if answer.Action == "stop" && len(answer.AssignmentActions) == 0 {
		return nil, nil
	}
	if answer.Action != "resolve_assignments" || len(answer.AssignmentActions) == 0 || len(answer.AssignmentActions) > len(menu) {
		return nil, errors.New("scoped retry answer requires an explicit nonempty subset or stop")
	}
	chosen := make(map[store.ContentRef]assignmentRecoveryActionV1, len(answer.AssignmentActions))
	for _, action := range answer.AssignmentActions {
		if _, ok := chosen[action.AssignmentRef]; ok || !validContentRef(action.AssignmentRef) || action.TargetRef != "" {
			return nil, errors.New("scoped retry answer repeats or changes an assignment or target")
		}
		chosen[action.AssignmentRef] = action
	}
	selected := make([]scopedRetrySelection, 0, len(chosen))
	seen := make(map[store.ContentRef]bool, len(menu))
	for _, member := range menu {
		if seen[member.Assignment] || !validContentRef(member.Assignment) {
			return nil, errors.New("scoped retry menu has conflicting assignment identities")
		}
		seen[member.Assignment] = true
		action, ok := chosen[member.Assignment]
		if !ok {
			continue
		}
		switch action.Action {
		case "retry_same_target":
			if !containsString(member.Actions, "retry") || member.Target == "" || !containsString(member.CompatibleTargets, member.Target) || action.ResponsePath != "" || action.ResponseSHA256 != "" || action.Preparation != "" {
				return nil, errors.New("selected same-target retry was not offered")
			}
		case "operator_supply_response":
			if !containsString(member.Actions, "supply") || !filepath.IsAbs(action.ResponsePath) || !validPreparation(action.Preparation) || len(action.ResponseSHA256) != 64 || strings.ToLower(action.ResponseSHA256) != action.ResponseSHA256 {
				return nil, errors.New("selected operator supply was not offered or lacks its exact input")
			}
			if _, err := hex.DecodeString(action.ResponseSHA256); err != nil {
				return nil, errors.New("selected operator supply digest is invalid")
			}
		default:
			return nil, errors.New("scoped retry action was not offered")
		}
		selected = append(selected, scopedRetrySelection{member, action})
	}
	if len(selected) != len(chosen) {
		return nil, errors.New("scoped retry answer includes a member outside the current menu")
	}
	return selected, nil
}
