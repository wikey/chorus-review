package run

import (
	"errors"

	"github.com/wikey/chorus-review/internal/store"
)

// Review owns interpretation of its closed attempts; shared recovery owns the
// failure identities and answer mechanics. Neither code interprets an attempt
// identifier as an assignment or request reference.
func reviewUncoveredFailures(reader *store.Store, state State, roles []roleResult) ([]assignmentRecoveryFailure, error) {
	failures := []assignmentRecoveryFailure{}
	var wave store.ContentRef
	seenAssignments := map[store.ContentRef]bool{}
	for _, role := range roles {
		if len(role.Attempts) == 0 {
			if role.Selected != nil || role.Operator != nil {
				continue
			}
			// The current assignment may have an admitted interruption closure
			// but no captured Review artifact; the exact assignment is resolved
			// from the assignment/wave records below.
			continue
		}
		last := role.Attempts[len(role.Attempts)-1]
		attempt := last.Attempt
		rowIndex := -1
		for i, row := range state.AssignmentExecution.Assignments {
			if row.AssignmentArtifactRef == attempt.AssignmentRef {
				rowIndex = i
				break
			}
		}
		if rowIndex < 0 {
			return nil, errors.New("Review failed role has no captured assignment")
		}
		row := state.AssignmentExecution.Assignments[rowIndex]
		seenAssignments[row.AssignmentArtifactRef] = true
		if row.Status != "unresolved" || len(row.AttemptRefs) == 0 {
			if role.Selected != nil || role.Operator != nil {
				continue
			}
			// A subsequent v8 adjustment preserves an explicitly omitted role's
			// historical selected attempt. That role is not an open failure.
			if row.Status == "selected" && state.Configuration.Resolution.ArtifactType == ConfigurationResolutionArtifactV8 && state.ReviewControl.CurrentCandidateRef != nil {
				candidate, readErr := readJSON[reviewCandidateWire](reader, *state.ReviewControl.CurrentCandidateRef)
				if readErr != nil {
					return nil, readErr
				}
				if containsString(omittedCandidateRoles(candidate), attempt.Role) {
					continue
				}
			}
			return nil, errors.New("Review failed role is not unresolved with an admitted attempt")
		}
		if wave.BlobRef != "" && wave != attempt.AssignmentWaveRef {
			continue
		} // present one quiescent wave at a time
		wave = attempt.AssignmentWaveRef
		assignment, err := readJSON[AssignmentV1](reader, row.AssignmentArtifactRef)
		if err != nil {
			return nil, err
		}
		reason := "invalid"
		switch attempt.ParseStatus {
		case "malformed":
			reason = "malformed"
		case "absent":
			reason = "missing"
		case "parsed":
			if attempt.FindingCount == 0 {
				reason = "empty"
			}
		}
		failures = append(failures, assignmentRecoveryFailure{Assignment: assignment, AssignmentContent: row.AssignmentArtifactRef, Reason: reason, AttemptRefs: append([]store.ContentRef{}, row.AttemptRefs...), WaveRef: wave, CurrentTarget: attempt.TargetRef})
	}

	// Publication can fail after the native owner has established physical
	// closure but before Review artifacts are captured. Reopen records that
	// dispatch as interrupted, so project only current unresolved Review rows
	// with no captured attempt; never manufacture semantic attempt data.
	for _, row := range state.AssignmentExecution.Assignments {
		if seenAssignments[row.AssignmentArtifactRef] || row.Status != "unresolved" || len(row.AttemptRefs) != 0 || row.SupersededBy != nil {
			continue
		}
		assignment, err := readJSON[AssignmentV1](reader, row.AssignmentArtifactRef)
		if err != nil {
			return nil, err
		}
		if assignment.StageRef != "review" || assignment.StepRef != "review" {
			continue
		}
		waveRef, err := interruptedReviewWaveForAssignment(reader, state, row.AssignmentArtifactRef)
		if err != nil {
			return nil, err
		}
		if wave.BlobRef != "" && wave != waveRef {
			continue
		}
		wave = waveRef
		if row.DecisionRef == nil {
			return nil, errors.New("interrupted Review assignment lacks its admitted decision coordinate")
		}
		decision, err := readJSON[AssignmentDecisionV1](reader, *row.DecisionRef)
		if err != nil || decision.AssignmentRef != row.AssignmentArtifactRef || decision.SelectedTargetRef == "" {
			return nil, errors.New("interrupted Review assignment lacks its exact admitted target decision")
		}
		failures = append(failures, assignmentRecoveryFailure{Assignment: assignment, AssignmentContent: row.AssignmentArtifactRef, Reason: "interrupted", AttemptRefs: []store.ContentRef{}, WaveRef: waveRef, CurrentTarget: decision.SelectedTargetRef})
		seenAssignments[row.AssignmentArtifactRef] = true
	}
	return failures, nil
}

func interruptedReviewWaveForAssignment(reader *store.Store, state State, assignment store.ContentRef) (store.ContentRef, error) {
	var found store.ContentRef
	for _, row := range state.AssignmentExecution.Waves {
		if row.Status != "complete" {
			continue
		}
		wave, err := readJSON[AssignmentWaveV1](reader, row.ArtifactRef)
		if err != nil {
			return store.ContentRef{}, err
		}
		for _, member := range wave.AssignmentRefs {
			if member == assignment {
				if found.BlobRef != "" {
					return store.ContentRef{}, errors.New("interrupted Review assignment has ambiguous wave coordinates")
				}
				found = row.ArtifactRef
			}
		}
	}
	if found.BlobRef == "" {
		return store.ContentRef{}, errors.New("interrupted Review assignment lacks its settled wave coordinates")
	}
	return found, nil
}
