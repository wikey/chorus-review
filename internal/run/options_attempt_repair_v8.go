package run

import (
	"fmt"

	"github.com/wikey/chorus-review/internal/store"
)

func (s Service) repairCapturedStageAttemptV8(writer *store.RunWriter, reader *store.Store, dir string, warnings []store.Warning, state State, stepRef, label string) (SingResult, bool, error) {
	step := stepByRef(&state, stepRef)
	if step == nil {
		return SingResult{}, false, nil
	}
	producer, e := runLogProducerFor(writer, reader, dir)
	if e != nil {
		return SingResult{}, false, e
	}
	state.AssignmentExecution = captureExecutionBeforeMutation(state.AssignmentExecution)
	before := captureExecutionBeforeMutation(state.AssignmentExecution)
	changed := false
	for _, item := range step.Attempts {
		if item.ArtifactType != "chorus-review.inference-attempt.v2" {
			continue
		}
		index, ok := producer.state.AttemptRanks[item.Content]
		if !ok || index < 0 || index >= len(state.AssignmentExecution.Assignments) {
			return SingResult{}, true, fmt.Errorf("%s captured attempt lacks its recorded assignment", label)
		}
		row := &state.AssignmentExecution.Assignments[index]
		if row.Status != "running" || len(row.AttemptRefs) != 0 {
			continue
		}
		attempt, ok := optionsRecordedAttemptV8(producer.state, row.AssignmentArtifactRef, stepRef)
		if !ok || attempt.Status != "complete" || attempt.ClosedSequence == 0 {
			return SingResult{}, true, fmt.Errorf("%s captured attempt lacks closed log authority", label)
		}
		wire, e := readJSON[inferenceAttemptWire](reader, item.Content)
		if e != nil {
			return SingResult{}, true, e
		}
		if attempt.Outcome == "accepted" {
			if wire.StructuredValueRef == nil || wire.StructuredValueRef.BlobRef == "" {
				return SingResult{}, true, fmt.Errorf("%s accepted attempt lacks captured selected value", label)
			}
			if wire.AdmissionFactRef == nil || wire.AdmissionFactRef.BlobRef == "" {
				return SingResult{}, true, fmt.Errorf("%s accepted attempt lost admission fact", label)
			}
			row.Status, row.SelectedValueRef, row.SelectedTargetRef = "selected", wire.StructuredValueRef, wire.TargetRef
		} else {
			if wire.StructuredValueRef != nil && (wire.AdmissionFactRef == nil || wire.AdmissionFactRef.BlobRef == "") {
				return SingResult{}, true, fmt.Errorf("%s failed structured value lacks direct admission fact", label)
			}
			row.Status = "unresolved"
		}
		row.AttemptRefs = []store.ContentRef{item.Content}
		changed = true
	}
	if !changed {
		return SingResult{}, false, nil
	}
	if e = emitExecutionMutationRunLogV2(writer, reader, dir, s.now()(), before, state.AssignmentExecution); e != nil {
		return SingResult{}, true, e
	}
	latest, e := runLogProducerFor(writer, reader, dir)
	if e != nil {
		return SingResult{}, true, e
	}
	result, e := resultForState("sing", reader, dir, stateFromReducedRunLogV2(latest.state), warnings, false)
	return result, true, e
}
