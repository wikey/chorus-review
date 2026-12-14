package run

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"time"

	"github.com/wikey/chorus-review/internal/store"
)

// A recoveryCommitCaptureV1 holds actual prepared predispatch *effects*, not
// a State snapshot, response transcript or reducer authority. A locked writer
// alone may use it to finish missing prepared publications. The
// reducer retains only its required ref from interaction_answered.
const recoveryCommitCaptureSchemaV1 = "chorus-review.recovery-commit-capture.v1"

type recoveryCommitFactV1 struct {
	Kind     string             `json:"kind"`
	StepRef  *string            `json:"step_ref,omitempty"`
	StageRef *string            `json:"stage_ref,omitempty"`
	Refs     []store.ContentRef `json:"refs"`
	Facts    json.RawMessage    `json:"facts"`
}

type recoveryCommitCaptureV1 struct {
	Schema        string                 `json:"schema"`
	RunID         string                 `json:"run_id"`
	InteractionID string                 `json:"interaction_id"`
	AnswerRef     store.ContentRef       `json:"answer_ref"`
	Stage         string                 `json:"stage"`
	Step          string                 `json:"step"`
	PreDispatch   []recoveryCommitFactV1 `json:"pre_dispatch"`
}

func captureRecoveryCommitFact(kind string, step, stage *string, refs []store.ContentRef, facts any) (recoveryCommitFactV1, error) {
	wire, err := json.Marshal(facts)
	if err != nil {
		return recoveryCommitFactV1{}, err
	}
	return recoveryCommitFactV1{Kind: kind, StepRef: step, StageRef: stage, Refs: append([]store.ContentRef{}, refs...), Facts: wire}, nil
}

// recoveryCapturePreparedWave records exactly the typed effects the current
// publisher will emit before dispatch. It is built after the real content and
// in-memory deltas exist, not from a hoped-for provider or stored-state image.
func recoveryCapturePreparedWave(state State, step StepState, before AssignmentExecutionState, answer stageRecoveryAnswerTransition, firstWaveInput int, output *stageOutputTransition) (recoveryCommitCaptureV1, error) {
	capture := recoveryCommitCaptureV1{Schema: recoveryCommitCaptureSchemaV1, RunID: state.Run.RunID, InteractionID: answer.InteractionRef, AnswerRef: answer.AnswerRef, Stage: step.StageRef, Step: step.StepRef, PreDispatch: []recoveryCommitFactV1{}}
	add := func(kind string, stepRef, stageRef *string, refs []store.ContentRef, facts any) error {
		entry, err := captureRecoveryCommitFact(kind, stepRef, stageRef, refs, facts)
		if err == nil {
			capture.PreDispatch = append(capture.PreDispatch, entry)
		}
		return err
	}
	if len(answer.Inputs) == 0 || answer.Inputs[0] != (ArtifactRef{"chorus-review.cue-response.v2", answer.AnswerRef}) || answer.FirstInput+len(answer.Inputs) != firstWaveInput || firstWaveInput > len(step.Inputs) || len(before.Assignments) > len(state.AssignmentExecution.Assignments) || len(before.Waves) > len(state.AssignmentExecution.Waves) {
		return capture, errors.New("recovery predispatch capture lacks true accepted wave boundaries")
	}
	if err := add("revision_recorded", nil, nil, []store.ContentRef{}, map[string]any{"revision": state.Run.Revision}); err != nil {
		return capture, err
	}
	inputBatch := func(inputs []ArtifactRef, first int) error {
		return forEachStepInputBatch(inputs, first, func(index int, batch []ArtifactRef, refs []store.ContentRef) error {
			return add("step_inputs_recorded", &step.StepRef, &step.StageRef, refs, map[string]any{"step": step.StepRef, "first_index": index, "inputs": batch})
		})
	}
	if err := inputBatch(answer.Inputs[1:], answer.FirstInput+1); err != nil {
		return capture, err
	}
	for index, row := range state.AssignmentExecution.Assignments {
		if index >= len(before.Assignments) || !reflect.DeepEqual(row, before.Assignments[index]) {
			if err := add("assignment_recorded", nil, nil, assignmentRowRefs(row), map[string]any{"assignment_index": index, "assignment": row}); err != nil {
				return capture, err
			}
		}
	}
	for index, wave := range state.AssignmentExecution.Waves {
		if index >= len(before.Waves) || !reflect.DeepEqual(wave, before.Waves[index]) {
			if err := add("wave_recorded", nil, nil, []store.ContentRef{wave.ArtifactRef}, map[string]any{"wave_index": index, "wave": wave}); err != nil {
				return capture, err
			}
		}
	}
	if err := inputBatch(step.Inputs[firstWaveInput:], firstWaveInput); err != nil {
		return capture, err
	}
	if output != nil {
		for index, item := range output.Outputs {
			if err := add("artifact_published", &step.StepRef, &step.StageRef, []store.ContentRef{item.Content}, map[string]any{"step": step.StepRef, "output_index": output.First + index, "artifact_type": item.ArtifactType}); err != nil {
				return capture, err
			}
		}
	}
	return capture, capture.validateIdentity(state.Run.RunID, answer.InteractionRef, answer.AnswerRef)
}

func publishRecoveryCommitCaptureV1(reader *store.Store, capture recoveryCommitCaptureV1) (store.ContentRef, error) {
	if err := capture.validateIdentity(capture.RunID, capture.InteractionID, capture.AnswerRef); err != nil {
		return store.ContentRef{}, err
	}
	wire, err := json.Marshal(capture)
	if err != nil {
		return store.ContentRef{}, err
	}
	return reader.PutBlob(wire)
}

func emitAcceptedRecoveryCommitRunLogV2(writer *store.RunWriter, reader *store.Store, runDir string, at time.Time, stage, step string, answer stageRecoveryAnswerTransition, capture store.ContentRef) error {
	producer, err := runLogProducerFor(writer, reader, runDir)
	if err != nil {
		return err
	}
	interaction, ok := producer.state.Interactions[answer.InteractionRef]
	owning, hasStep := producer.state.Steps[step]
	if !ok || interaction.Recovery == nil || !interaction.Open || !hasStep || owning.Stage != stage || capture.BlobRef == "" {
		return errors.New("captured recovery answer is not pending at its owning step")
	}
	indexes := make([]int, 0, len(answer.Supplies))
	refs := []store.ContentRef{answer.AnswerRef}
	for _, s := range answer.Supplies {
		indexes = append(indexes, s.AssignmentIndex)
		refs = append(refs, s.AdmissionFactRef)
	}
	facts := map[string]any{"interaction_id": answer.InteractionRef, "revision": interaction.Revision, "actions": []string{"resolve_assignments"}, "answer_input_index": len(owning.Inputs), "supply_failure_indexes": indexes, "commit_capture_ref_index": len(refs)}
	if answer.ScopedRetry != nil {
		facts["scoped_retry"] = answer.ScopedRetry
	}
	refs = append(refs, capture)
	return appendAdmittedRunLogV2(writer, reader, runDir, at, "interaction_answered", &stage, &step, refs, facts)
}

// repairRecoveryCommitPrefix fills missing prepared publications by their log
// addresses. Published values win. Later execution or presentation owns the
// continuation. The capture never authorizes or starts a call.
func repairRecoveryCommitPrefix(writer *store.RunWriter, reader *store.Store, runDir string) error {
	missing, err := projectMissingRecoveryCommitEffects(reader, runDir, func(step string) bool { _, shared := sharedWaveDescriptionV8(step); return !shared })
	if err != nil {
		return err
	}
	return appendMissingRecoveryCommitEffects(writer, reader, runDir, missing)
}

// Projection identifies missing admitted addresses only. The current writer's
// effect consumer still owns publication; this result cannot dispatch a call.
func projectMissingRecoveryCommitEffects(reader *store.Store, runDir string, include func(string) bool) ([]recoveryCommitFactV1, error) {
	admitted, err := ReadReducedRunLogV2(reader, runDir)
	if err != nil {
		return nil, err
	}
	if admitted.FirstUnreadable != nil {
		return nil, admitted.FirstUnreadable
	}
	return projectMissingCapturedEffects(reader, admitted, include, false)
}

func projectMissingReviewAdjustmentEffects(reader *store.Store, runDir string) ([]recoveryCommitFactV1, error) {
	admitted, err := ReadReducedRunLogV2(reader, runDir)
	if err != nil {
		return nil, err
	}
	if admitted.FirstUnreadable != nil {
		return nil, admitted.FirstUnreadable
	}
	return projectMissingCapturedEffects(reader, admitted, func(step string) bool { return step == "review" }, true)
}

// Both accepted forms select prepared effects from an admitted coordinate.
// This projection has no writer, reconstruction or execution authority.
func projectMissingCapturedEffects(reader *store.Store, admitted AdmittedRunLogV2, include func(string) bool, reviewAdjustment bool) ([]recoveryCommitFactV1, error) {
	missing := []recoveryCommitFactV1{}
	inputCounts, outputCounts := map[string]int{}, map[string]int{}
	for id, step := range admitted.State.Steps {
		inputCounts[id], outputCounts[id] = len(step.Inputs), len(step.Outputs)
	}
	for i, entry := range admitted.Entries {
		if entry.Kind != "interaction_answered" || entry.StepRef == nil || !include(*entry.StepRef) {
			continue
		}
		id, ok := entry.Facts["interaction_id"].(string)
		if !ok {
			return nil, errors.New("answered recovery lacks an interaction identity")
		}
		interaction := admitted.State.Interactions[id]
		captureRef := interaction.Capture
		if reviewAdjustment {
			if interaction.Recovery != nil || interaction.Presentation != "review-control" || len(interaction.Actions) != 1 || interaction.Actions[0] != "adjust_roles" || interaction.Answer == nil {
				continue
			}
			captureRef = interaction.Answer
		}
		if captureRef == nil {
			continue
		}
		crossed, revision := false, false
		rows, waves := map[int]bool{}, map[int]bool{}
		for _, actual := range admitted.Entries[i+1:] {
			if actual.StepRef != nil && *entry.StepRef == *actual.StepRef {
				switch actual.Kind {
				case "call_authorized", "attempt_started", "interaction_requested", "stage_finished":
					crossed = true
				}
			}
			switch actual.Kind {
			case "revision_recorded":
				revision = true
			case "assignment_recorded", "wave_recorded":
				field, published := "assignment_index", rows
				if actual.Kind == "wave_recorded" {
					field, published = "wave_index", waves
				}
				index, err := factNonnegativeInt(actual, field)
				if err != nil {
					return nil, err
				}
				published[index] = true
			}
		}
		if crossed {
			continue
		}
		capture, err := readJSON[recoveryCommitCaptureV1](reader, *captureRef)
		if err != nil {
			return nil, fmt.Errorf("accepted recovery commit capture unreadable: %w", err)
		}
		if interaction.Answer == nil || entry.StageRef == nil || capture.PreDispatch == nil {
			return nil, errors.New("accepted recovery capture lacks its admitted answer or prepared effects")
		}
		if reviewAdjustment && len(capture.PreDispatch) != 0 && capture.PreDispatch[0].Kind == "revision_recorded" {
			var desired map[string]json.RawMessage
			if err := json.Unmarshal(capture.PreDispatch[0].Facts, &desired); err != nil {
				return nil, err
			}
			var expected *int
			if err := json.Unmarshal(desired["revision"], &expected); err != nil || expected == nil || *expected < 0 {
				return nil, errors.New("Review preparation lacks its revision address")
			}
			for _, actual := range admitted.Entries[:i+1] {
				if actual.Kind != "revision_recorded" {
					continue
				}
				value, err := factNonnegativeInt(actual, "revision")
				if err != nil {
					return nil, err
				}
				if value == *expected {
					revision = true
					break
				}
			}
		}
		// The answered fact already admitted this capture. Its descriptive
		// header is not a second admission or an execution capability.
		for _, effect := range capture.PreDispatch {
			switch effect.Kind {
			case "revision_recorded":
				if revision {
					continue
				}
				revision = true
			case "assignment_recorded", "wave_recorded":
				field, published := "assignment_index", rows
				if effect.Kind == "wave_recorded" {
					field, published = "wave_index", waves
				}
				var fields map[string]json.RawMessage
				if err := json.Unmarshal(effect.Facts, &fields); err != nil {
					return nil, err
				}
				var index *int
				if err := json.Unmarshal(fields[field], &index); err != nil || index == nil || *index < 0 {
					return nil, fmt.Errorf("recovery effect lacks %s", field)
				}
				if published[*index] {
					continue
				}
				published[*index] = true
			case "step_inputs_recorded":
				var input struct {
					Step   string        `json:"step"`
					First  *int          `json:"first_index"`
					Inputs []ArtifactRef `json:"inputs"`
				}
				if err := json.Unmarshal(effect.Facts, &input); err != nil {
					return nil, err
				}
				count, exists := inputCounts[input.Step]
				if !exists || input.First == nil || *input.First < 0 || *input.First > count || input.Inputs == nil || input.Step != *entry.StepRef {
					return nil, errors.New("recovery effect lacks its recorded input addresses")
				}
				consumed := min(len(input.Inputs), count-*input.First)
				if consumed == len(input.Inputs) {
					continue
				}
				if err := forEachStepInputBatch(input.Inputs[consumed:], *input.First+consumed, func(index int, batch []ArtifactRef, refs []store.ContentRef) error {
					fact, err := captureRecoveryCommitFact(effect.Kind, effect.StepRef, effect.StageRef, refs, map[string]any{"step": input.Step, "first_index": index, "inputs": batch})
					if err == nil {
						missing = append(missing, fact)
						inputCounts[input.Step] += len(batch)
					}
					return err
				}); err != nil {
					return nil, err
				}
				continue
			case "artifact_published":
				var output struct {
					Step  string `json:"step"`
					Index *int   `json:"output_index"`
				}
				if err := json.Unmarshal(effect.Facts, &output); err != nil {
					return nil, err
				}
				count, exists := outputCounts[output.Step]
				if !exists || output.Index == nil || *output.Index < 0 || *output.Index > count || output.Step != *entry.StepRef {
					return nil, errors.New("recovery effect lacks its recorded output address")
				}
				if *output.Index < count {
					continue
				}
				outputCounts[output.Step]++
			default:
				return nil, fmt.Errorf("recovery capture cannot publish %s", effect.Kind)
			}
			missing = append(missing, effect)
		}
	}
	return missing, nil
}

func appendMissingRecoveryCommitEffects(writer *store.RunWriter, reader *store.Store, runDir string, missing []recoveryCommitFactV1) error {
	for _, effect := range missing {
		if err := appendAdmittedRunLogV2(writer, reader, runDir, time.Now().UTC(), effect.Kind, effect.StageRef, effect.StepRef, effect.Refs, json.RawMessage(effect.Facts)); err != nil {
			return err
		}
	}
	return nil
}

func (capture recoveryCommitCaptureV1) validateIdentity(runID, id string, answer store.ContentRef) error {
	if capture.Schema != recoveryCommitCaptureSchemaV1 || capture.RunID != runID || capture.InteractionID != id || capture.AnswerRef != answer || capture.Stage == "" || capture.Step == "" || len(capture.PreDispatch) == 0 || capture.PreDispatch[0].Kind != "revision_recorded" {
		return errors.New("recovery commit capture lacks its admitted identity or first revision effect")
	}
	for i, entry := range capture.PreDispatch {
		switch entry.Kind {
		case "revision_recorded", "step_inputs_recorded", "assignment_recorded", "wave_recorded", "artifact_published":
		default:
			return fmt.Errorf("recovery commit effect %d has unsupported kind %s", i, entry.Kind)
		}
		if len(entry.Facts) == 0 || !json.Valid(entry.Facts) {
			return fmt.Errorf("recovery commit effect %d lacks valid typed facts", i)
		}
	}
	return nil
}
