package run

import (
	"errors"

	"github.com/wikey/chorus-review/internal/store"
)

func selectedFramingWaveMemberV8(state State, original store.ContentRef) (AssignmentState, AssignmentState, error) {
	var prior, chosen AssignmentState
	found := false
	for _, row := range state.AssignmentExecution.Assignments {
		if row.AssignmentArtifactRef == original {
			if found {
				return prior, chosen, errors.New("Framing result has duplicate original member")
			}
			chosen, found = row, true
		}
	}
	if !found {
		return prior, chosen, errors.New("Framing result lacks original member")
	}
	seen := map[string]bool{}
	for chosen.Status == "superseded" && chosen.SupersededBy != nil {
		if seen[chosen.AssignmentRef] {
			return prior, chosen, errors.New("Framing result lineage has a cycle")
		}
		seen[chosen.AssignmentRef] = true
		prior, found = chosen, false
		for _, row := range state.AssignmentExecution.Assignments {
			if row.AssignmentRef == *prior.SupersededBy {
				if found {
					return prior, chosen, errors.New("Framing result has duplicate successor")
				}
				chosen, found = row, true
			}
		}
		if !found {
			return prior, chosen, errors.New("Framing result lacks its current successor")
		}
	}
	if chosen.Status != "selected" || chosen.SupersededBy != nil || chosen.SelectedValueRef == nil || chosen.SelectedValueRef.BlobRef == "" || chosen.AssignmentArtifactRef.BlobRef == "" {
		return prior, chosen, errors.New("Framing result lacks a current selected value")
	}
	return prior, chosen, nil
}

func admittedProviderFramingResultV8(reader *store.Store, roleID string, chosen AssignmentState) (counselRoleResultV8, error) {
	if len(chosen.AttemptRefs) == 0 {
		return counselRoleResultV8{}, errors.New("selected Framing provider result lacks its recorded attempt")
	}
	attemptRef := chosen.AttemptRefs[len(chosen.AttemptRefs)-1]
	attempt, err := readJSON[inferenceAttemptWire](reader, attemptRef)
	if err != nil {
		return counselRoleResultV8{}, err
	}
	if attempt.RequestRef.BlobRef == "" || attempt.AdmissionFactRef == nil || attempt.AdmissionFactRef.BlobRef == "" {
		return counselRoleResultV8{}, errors.New("selected Framing provider result lacks recorded attribution")
	}
	return counselRoleResultV8{roleID, chosen.AssignmentArtifactRef, attempt.RequestRef, attemptRef, *attempt.AdmissionFactRef, *chosen.SelectedValueRef}, nil
}
