package run

import (
	"errors"
	"fmt"
	"strings"

	"github.com/wikey/chorus-review/internal/store"
)

// A captured Review result can precede the assignment row it determines. This
// projects only that missing publication. Rank and terminal ownership come from
// admitted log facts, with direct joins to the captured result; old request/value
// bodies are not re-admitted. This authorizes neither replay nor physical release.
func projectRecordedReviewResultTail(reader *store.Store, state State, log *ReducedRunLog) (AssignmentExecutionState, bool, error) {
	projected := captureExecutionBeforeMutation(state.AssignmentExecution)
	step := reviewStep(&state)
	if log == nil || log.PendingAttemptArtifact != "" || step == nil || step.Status != "running" {
		return projected, false, nil
	}
	changed := false
	seen := map[int]bool{}
	for _, item := range step.Attempts {
		if item.ArtifactType != ReviewAttemptArtifactV3 {
			continue
		}
		index, ok := log.AttemptRanks[item.Content]
		if !ok || index < 0 || index >= len(state.AssignmentExecution.Assignments) {
			return projected, false, errors.New("captured Review result lacks its recorded assignment rank")
		}
		original := state.AssignmentExecution.Assignments[index]
		if original.Status != "running" || len(original.AttemptRefs) != 0 {
			continue
		}
		if seen[index] {
			return projected, false, errors.New("missing Review assignment row has multiple captured parents")
		}
		seen[index] = true
		wire, err := readJSON[reviewAttemptWire](reader, item.Content)
		if err != nil || wire.AttemptSchema != ReviewAttemptArtifactV3 {
			return projected, false, fmt.Errorf("captured Review result is unavailable or invalid: %v", err)
		}
		var last ReducedLogAttempt
		lastID := ""
		found := false
		for id, attempt := range log.Attempts {
			if attempt.Assignment != original.AssignmentArtifactRef || attempt.Step != step.StepRef {
				continue
			}
			if attempt.Status == "running" {
				return projected, false, errors.New("captured Review result still has a live logged attempt")
			}
			if !found || attempt.ClosedSequence > last.ClosedSequence {
				last, lastID, found = attempt, id, true
			}
		}
		if !found || last.Status != "complete" || last.ClosedSequence == 0 || last.Outcome == "interrupted" {
			return projected, false, errors.New("captured Review result lacks terminal log authority")
		}
		sameDispatch := lastID == wire.AttemptRef || strings.HasPrefix(lastID, wire.AttemptRef+":dispatch-")
		sameResponse := last.Response == nil && wire.ProviderContentRef == nil || last.Response != nil && wire.ProviderContentRef != nil && *last.Response == *wire.ProviderContentRef
		if wire.AttemptRef == "" || !sameDispatch || !sameResponse || last.Request == nil || wire.RequestRef != *last.Request || wire.AssignmentRef != original.AssignmentArtifactRef || wire.AssignmentWaveRef != last.Wave || wire.TargetRef != last.Target || original.DecisionRef == nil || wire.AssignmentDecisionRef != *original.DecisionRef {
			return projected, false, errors.New("captured Review result differs from its original terminal source joins")
		}
		row := &projected.Assignments[index]
		row.Status = "unresolved"
		row.AttemptRefs = []store.ContentRef{item.Content}
		if wire.ParseStatus == "parsed" {
			if last.Outcome != "accepted" {
				return projected, false, errors.New("captured Review selection lacks accepted terminal authority")
			}
			if wire.StructuredValueRef == nil || wire.StructuredValueRef.BlobRef == "" {
				return projected, false, errors.New("captured Review selection lacks its recorded value")
			}
			row.Status, row.SelectedValueRef, row.SelectedTargetRef = "selected", wire.StructuredValueRef, wire.TargetRef
		}
		changed = true
	}
	return projected, changed, nil
}

// Custody and fresh physical observation precede this call in Continue. Keep the
// real projection unchanged while cleanup is Unknown; publishing an assignment
// row is never evidence that its original process released capacity.
func (s Service) completeRecordedReviewResultTail(writer *store.RunWriter, reader *store.Store, dir string, state State) (State, error) {
	producer, err := runLogProducerFor(writer, reader, dir)
	if err != nil {
		return state, err
	}
	projected, changed, err := projectRecordedReviewResultTail(reader, state, &producer.state)
	if err != nil || !changed {
		return state, err
	}
	if err := requireRestoredCleanup(writer, reader, dir); err != nil {
		return state, err
	}
	before := captureExecutionBeforeMutation(state.AssignmentExecution)
	if err := emitExecutionMutationRunLogV2(writer, reader, dir, s.now()(), before, projected); err != nil {
		return state, err
	}
	return stateFromReducedRunLogV2(producer.state), nil
}
