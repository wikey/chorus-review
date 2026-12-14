package run

import (
	"errors"

	"github.com/wikey/chorus-review/internal/store"
)

// Follow the recorded successor chain for the original slot. Only the selected
// owner's content is needed; predecessor decisions and pins are already admitted.
func selectedOptionsAssignmentV8(reader *store.Store, state State, initial store.ContentRef, stepRef, role string) (AssignmentState, AssignmentV1, error) {
	current := initial
	seen := map[store.ContentRef]bool{}
	for {
		if seen[current] {
			return AssignmentState{}, AssignmentV1{}, errors.New("Options assignment successor cycle")
		}
		seen[current] = true
		var row *AssignmentState
		for i := range state.AssignmentExecution.Assignments {
			candidate := &state.AssignmentExecution.Assignments[i]
			if candidate.AssignmentArtifactRef == current {
				row = candidate
				break
			}
		}
		if row == nil {
			return AssignmentState{}, AssignmentV1{}, errors.New("Options selected slot lacks logged assignment")
		}
		if row.Status == "selected" {
			if row.SelectedValueRef == nil {
				return AssignmentState{}, AssignmentV1{}, errors.New("Options selected assignment lacks its value")
			}
			owner, err := readJSON[AssignmentV1](reader, current)
			return *row, owner, err
		}
		if row.Status != "superseded" || row.SupersededBy == nil {
			return AssignmentState{}, AssignmentV1{}, errors.New("Options original slot lacks a selected successor")
		}
		current = store.ContentRef{}
		for _, candidate := range state.AssignmentExecution.Assignments {
			if candidate.AssignmentRef == *row.SupersededBy {
				current = candidate.AssignmentArtifactRef
				break
			}
		}
		if current.BlobRef == "" {
			return AssignmentState{}, AssignmentV1{}, errors.New("Options predecessor names absent successor")
		}
	}
}
