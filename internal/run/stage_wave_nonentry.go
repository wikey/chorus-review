package run

import (
	"errors"
	"slices"
	"sort"

	"github.com/wikey/chorus-review/internal/store"
)

// These are exact admitted-start coordinates, not a replay or cleanup token.
// Every source result is read afresh by effects; one old non-entry result cannot
// excuse a newer actual or uncertain invocation of the same assignment.
func waveNonEntryCoordinates(reader *store.Store, log ReducedRunLog, description OperationDescription, wave, assignment store.ContentRef) ([]attemptResultBinding, error) {
	attempts := []struct {
		id    string
		value ReducedLogAttempt
	}{}
	for id, attempt := range log.Attempts {
		if attempt.Assignment == assignment {
			attempts = append(attempts, struct {
				id    string
				value ReducedLogAttempt
			}{id, attempt})
		}
	}
	if len(attempts) == 0 {
		return nil, nil
	}
	// Ordinary, active or unbound histories cannot use this path. Do not
	// reopen an otherwise unnecessary owner merely to rediscover that fact.
	for _, actual := range attempts {
		attempt := actual.value
		if attempt.Status != "complete" || attempt.Outcome != "interrupted" || attempt.ClosedSequence == 0 || attempt.start == nil {
			return nil, nil
		}
	}
	var row *AssignmentState
	for _, candidate := range log.AssignmentExecution.Assignments {
		if candidate.AssignmentArtifactRef == assignment {
			if row != nil {
				return nil, errors.New("non-entry coordinates have duplicate actual assignment rows")
			}
			copy := candidate
			row = &copy
		}
	}
	if row == nil || len(row.AttemptRefs) != 0 || row.SelectedValueRef != nil || row.OperatorResponseRef != nil || row.SupersededBy != nil || row.DecisionRef == nil || row.Status != "authorized" && row.Status != "running" && row.Status != "unresolved" {
		return nil, nil
	}
	owner, err := readJSON[AssignmentV1](reader, assignment)
	if err != nil {
		return nil, err
	}
	if owner.AssignmentRef != row.AssignmentRef || owner.ConfigurationResolutionRef != log.Configuration.Resolution.Content || owner.StageRef != description.StageRef || owner.StepRef != description.StepRef {
		return nil, nil
	}
	waveFound := false
	for _, candidate := range log.AssignmentExecution.Waves {
		if candidate.ArtifactRef == wave {
			if waveFound || candidate.Status != "authorized" {
				return nil, nil
			}
			waveFound = true
		}
	}
	if !waveFound {
		return nil, nil
	}
	var call *ReducedLogCall
	for _, candidate := range log.Calls {
		if candidate.Assignment == assignment {
			if call != nil {
				return nil, nil
			}
			copy := candidate
			call = &copy
		}
	}
	if call == nil || call.Step != description.StepRef || call.Wave != wave || call.Role != owner.RoleID || !validContentRef(call.Request) || call.Target == "" {
		return nil, nil
	}
	coordinates := make([]attemptResultBinding, 0, len(attempts))
	for _, actual := range attempts {
		attempt := actual.value
		if attempt.Status != "complete" || attempt.Outcome != "interrupted" || attempt.ClosedSequence == 0 || attempt.Step != description.StepRef || attempt.Wave != wave || attempt.Target != call.Target || attempt.Request == nil || *attempt.Request != call.Request || attempt.start == nil {
			return nil, nil
		}
		binding := *attempt.start
		if binding.Attempt != actual.id || binding.Step != description.StepRef || binding.Assignment != assignment || binding.Wave != wave || binding.Request != call.Request || binding.Target != call.Target || binding.Sequence < 1 || binding.Sequence >= attempt.ClosedSequence {
			return nil, nil
		}
		_, notEntered, valid := readAttemptCompletionResult(reader, binding)
		if !valid || !notEntered {
			return nil, nil
		}
		coordinates = append(coordinates, binding)
	}
	sort.Slice(coordinates, func(i, j int) bool { return coordinates[i].Sequence < coordinates[j].Sequence })
	return coordinates, nil
}

func projectWaveNonEntryCoordinates(reader *store.Store, log ReducedRunLog, description OperationDescription, position *wavePosition) error {
	for i := range position.Members {
		coordinates, err := waveNonEntryCoordinates(reader, log, description, position.WaveRef, position.Members[i].Row.AssignmentArtifactRef)
		if err != nil {
			return err
		}
		position.Members[i].NonEntry = coordinates
	}
	for _, continuation := range position.Continuations {
		if continuation.Position != nil {
			if err := projectWaveNonEntryCoordinates(reader, log, description, continuation.Position); err != nil {
				return err
			}
		}
	}
	return nil
}

// A pure selector can recognize these coordinates, but only an effect's fresh
// actual-row/decision/request/plan/leaf/source-result joins can permit dispatch.
func waveMemberHasNonEntryCoordinates(member waveMemberPosition) bool {
	return len(member.NonEntry) > 0 && len(member.Attempts) == len(member.NonEntry) && len(member.Row.AttemptRefs) == 0 && member.Row.SelectedValueRef == nil && member.Row.OperatorResponseRef == nil && member.Row.SupersededBy == nil && member.Row.DecisionRef != nil && (member.Row.Status == "authorized" || member.Row.Status == "running" || member.Row.Status == "unresolved")
}

func recheckWaveNonEntryCoordinates(reader *store.Store, log ReducedRunLog, description OperationDescription, position wavePosition, member waveMemberPosition) (bool, error) {
	actual, err := waveNonEntryCoordinates(reader, log, description, position.WaveRef, member.Row.AssignmentArtifactRef)
	if err != nil {
		return false, err
	}
	if len(actual) == 0 {
		if len(member.NonEntry) != 0 {
			return false, errors.New("non-entry selection lost its actual source results")
		}
		return false, nil
	}
	if !waveMemberHasNonEntryCoordinates(member) || !slices.Equal(actual, member.NonEntry) {
		return false, errors.New("copied or stale non-entry coordinates cannot authorize Wave dispatch")
	}
	return true, nil
}
