package run

import (
	"errors"

	"github.com/wikey/chorus-review/internal/store"
)

// Lineage lookup follows recorded predecessor links through current superseded
// rows. The caller owns admission of a new recovery choice.
func validateCounselLineageV8(reader *store.Store, state State, current store.ContentRef, _ ballotRoleAuthorityV8) error {
	return validateFramingRecoveryLineageV8(reader, state, current, "framing_counsel")
}

func validateFramingRecoveryLineageV8(reader *store.Store, state State, current store.ContentRef, stepRef string) error {
	label := "counsel"
	if stepRef == "framing_questions" {
		label = "Questions"
	}
	if stepByRef(&state, stepRef) == nil {
		return errors.New(label + " lineage lacks its current step")
	}
	rows := make(map[string]AssignmentState, len(state.AssignmentExecution.Assignments))
	var row AssignmentState
	found := false
	for _, candidate := range state.AssignmentExecution.Assignments {
		if _, exists := rows[candidate.AssignmentRef]; exists {
			return errors.New(label + " lineage has duplicate assignment identity")
		}
		rows[candidate.AssignmentRef] = candidate
		if candidate.AssignmentArtifactRef == current {
			if found {
				return errors.New(label + " lineage has duplicate assignment content")
			}
			row, found = candidate, true
		}
	}
	if !found || row.Status != "unresolved" || row.SupersededBy != nil {
		return errors.New(label + " lineage does not name the current unresolved assignment")
	}
	seen := make(map[string]bool)
	for {
		if seen[row.AssignmentRef] {
			return errors.New(label + " recovery lineage cycle")
		}
		seen[row.AssignmentRef] = true
		if row.DecisionRef == nil {
			return errors.New(label + " lineage lacks its recorded decision")
		}
		owner, err := readJSON[AssignmentV1](reader, row.AssignmentArtifactRef)
		if err != nil {
			return err
		}
		if owner.PredecessorAssignmentRef == nil {
			return nil
		}
		prior, ok := rows[*owner.PredecessorAssignmentRef]
		if !ok || prior.Status != "superseded" || prior.SupersededBy == nil || *prior.SupersededBy != row.AssignmentRef {
			return errors.New(label + " lineage lacks its current superseded predecessor")
		}
		row = prior
	}
}
