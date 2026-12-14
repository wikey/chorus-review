package run

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/store"
)

// rootConstructionV2 is immutable input to the root's *initial* event
// producer. It is neither a serialized State nor a reducer input: only a
// locked writer repairing an interrupted pre-dispatch prefix reads its bytes.
const rootConstructionSchemaV2 = "chorus-review.root-construction.v2"

type rootCapturedCallV2 struct {
	Role              string           `json:"role"`
	Target            string           `json:"target"`
	CompatibleTargets []string         `json:"compatible_targets"`
	Request           store.ContentRef `json:"request"`
	Assignment        store.ContentRef `json:"assignment"`
	Wave              store.ContentRef `json:"wave"`
}

type rootConstructionV2 struct {
	Schema                    string                `json:"schema"`
	RunID                     string                `json:"run_id"`
	SourceBaseDir             string                `json:"source_base_dir"`
	Blocked                   bool                  `json:"pre_dispatch_blocked"`
	GraphIdentity             string                `json:"graph_identity,omitempty"`
	ConfigurationArtifactType string                `json:"configuration_artifact_type,omitempty"`
	SourceRecords             []SourceRecord        `json:"source_records"`
	ReviewInputs              []ArtifactRef         `json:"review_inputs"`
	Assignments               []AssignmentState     `json:"assignments"`
	Waves                     []AssignmentWaveState `json:"waves"`
	Calls                     []rootCapturedCallV2  `json:"calls"`
}

func rootConstructionFromState(state State, calls []preparedCall, prepared catalog.Prepared) (rootConstructionV2, error) {
	return rootConstructionFromRoles(state, calls, prepared.Roles)
}

func rootConstructionFromRoles(state State, calls []preparedCall, roles []catalog.PreparedRole) (rootConstructionV2, error) {
	if len(state.Steps) != 1 || state.Steps[0].StepRef != "review" || state.Steps[0].StageRef != "review" || state.Run.Revision != 1 || state.Run.RunID == "" {
		return rootConstructionV2{}, errors.New("initial root construction must own exactly one Review step")
	}
	capture := rootConstructionV2{Schema: rootConstructionSchemaV2, RunID: state.Run.RunID, SourceBaseDir: state.SourcePackage.SourceBaseDir, Blocked: state.Run.Status == "failed", GraphIdentity: freshRunGraphIdentity, SourceRecords: append([]SourceRecord{}, state.SourcePackage.SourceRecords...), ReviewInputs: append([]ArtifactRef{}, state.Steps[0].Inputs...), Assignments: append([]AssignmentState{}, state.AssignmentExecution.Assignments...), Waves: append([]AssignmentWaveState{}, state.AssignmentExecution.Waves...), Calls: []rootCapturedCallV2{}}
	// Every root this code creates records the completion graph identity. The
	// identity is the sole flow discriminator: a run_created entry without it
	// belongs to an earlier capture contract and keeps that graph exactly.
	if state.Configuration.Resolution.ArtifactType == ConfigurationResolutionArtifactV8 {
		capture.ConfigurationArtifactType = ConfigurationResolutionArtifactV8
	} else if state.Configuration.Resolution.ArtifactType != "" && state.Configuration.Resolution.ArtifactType != ConfigurationResolutionArtifactV6 {
		return rootConstructionV2{}, errors.New("unknown typed root configuration")
	}
	if capture.Blocked && (state.Steps[0].Status != "failed" || len(calls) != 0 || len(capture.Assignments) != 0 || len(capture.Waves) != 0) || !capture.Blocked && state.Steps[0].Status != "running" {
		return rootConstructionV2{}, errors.New("root construction contradicts its blocked outcome")
	}
	for _, call := range calls {
		if call.RoleIndex < 0 || call.RoleIndex >= len(roles) {
			return rootConstructionV2{}, errors.New("root call lacks its admitted role")
		}
		compatible := append([]string{}, call.CompatibleTargetRefs...)
		if call.CompatibleTargetRefs == nil {
			for _, target := range roles[call.RoleIndex].Targets {
				compatible = append(compatible, target.TargetRef)
			}
		}
		capture.Calls = append(capture.Calls, rootCapturedCallV2{Role: call.Role.RoleID, Target: call.Target.TargetRef, CompatibleTargets: compatible, Request: call.RequestRef, Assignment: call.AssignmentRef, Wave: call.WaveRef})
	}
	return capture, nil
}

func captureRootCreationV2(storage *store.Store, state State, calls []preparedCall, prepared catalog.Prepared) (rootConstructionV2, store.ContentRef, error) {
	capture, err := rootConstructionFromState(state, calls, prepared)
	if err != nil {
		return rootConstructionV2{}, store.ContentRef{}, err
	}
	wire, err := json.Marshal(capture)
	if err != nil {
		return rootConstructionV2{}, store.ContentRef{}, err
	}
	ref, err := storage.PutBlob(wire)
	return capture, ref, err
}

func captureRootCreationV3(storage *store.Store, state State, calls []preparedCall, roles []catalog.PreparedRole) (rootConstructionV2, store.ContentRef, error) {
	capture, err := rootConstructionFromRoles(state, calls, roles)
	if err != nil {
		return rootConstructionV2{}, store.ContentRef{}, err
	}
	wire, err := json.Marshal(capture)
	if err != nil {
		return rootConstructionV2{}, store.ContentRef{}, err
	}
	ref, err := storage.PutBlob(wire)
	return capture, ref, err
}

func rootCaptureRef(capture rootConstructionV2) (store.ContentRef, error) {
	wire, err := json.Marshal(capture)
	if err != nil {
		return store.ContentRef{}, err
	}
	digest := sha256.Sum256(wire)
	return store.ContentRef{BlobRef: fmt.Sprintf("sha256:%x", digest), ByteLength: int64(len(wire))}, nil
}

type rootFactEmission func(string, any, []store.ContentRef, *string, *string) error

// forEachRootFact is shared by first publication and its crash-tail repair.
// There is one canonical ordering and one source of typed fact bytes.
func forEachRootFact(capture rootConstructionV2, refs []store.ContentRef, emit rootFactEmission) error {
	anchor, err := rootCaptureRef(capture)
	if err != nil {
		return err
	}
	if len(refs) < 9 || refs[len(refs)-1] != anchor || capture.Schema != rootConstructionSchemaV2 || capture.RunID == "" || capture.SourceBaseDir == "" {
		return errors.New("root envelope lacks exact durable construction capture")
	}
	creationFacts := map[string]any{"run_id": capture.RunID, "revision": 1, "pre_dispatch_blocked": capture.Blocked, "layout_generation": RunLocalLayoutGeneration, "source_count": len(capture.SourceRecords), "source_base_dir": capture.SourceBaseDir}
	if capture.GraphIdentity != "" {
		creationFacts["graph_identity"] = capture.GraphIdentity
	}
	if capture.ConfigurationArtifactType != "" {
		if capture.ConfigurationArtifactType != ConfigurationResolutionArtifactV8 {
			return errors.New("unknown root configuration fact")
		}
		creationFacts["configuration_artifact_type"] = capture.ConfigurationArtifactType
	}
	if err := emit("run_created", creationFacts, refs, nil, nil); err != nil {
		return err
	}
	if err := emit("run_configured", map[string]any{"configuration_identity": refs[7].BlobRef}, []store.ContentRef{refs[7], refs[6], refs[0]}, nil, nil); err != nil {
		return err
	}
	const fragmentSize = 24_576
	for index, source := range capture.SourceRecords {
		wire, err := json.Marshal(source)
		if err != nil {
			return err
		}
		count := (len(wire) + fragmentSize - 1) / fragmentSize
		if count < 1 || count > 1024 {
			return fmt.Errorf("source %d capture exceeds bounded fragment count", index)
		}
		for part := 0; part < count; part++ {
			start := part * fragmentSize
			end := start + fragmentSize
			if end > len(wire) {
				end = len(wire)
			}
			references := []store.ContentRef{}
			if part == 0 && source.Materialization.Content != nil {
				references = append(references, *source.Materialization.Content)
			}
			facts := map[string]any{"source_index": index, "fragment_index": part, "fragment_count": count, "fragment": base64.StdEncoding.EncodeToString(wire[start:end])}
			if err := emit("source_recorded", facts, references, nil, nil); err != nil {
				return err
			}
		}
	}
	for index, row := range capture.Assignments {
		if err := emit("assignment_recorded", map[string]any{"assignment_index": index, "assignment": row}, assignmentRowRefs(row), nil, nil); err != nil {
			return err
		}
	}
	for index, row := range capture.Waves {
		if err := emit("wave_recorded", map[string]any{"wave_index": index, "wave": row}, []store.ContentRef{row.ArtifactRef}, nil, nil); err != nil {
			return err
		}
	}
	step, stage := "review", "review"
	kind := "stage_started"
	if capture.Blocked {
		kind = "step_refused"
	}
	if err := emit(kind, map[string]any{"stage": stage, "step": step, "initial_input_count": len(capture.ReviewInputs)}, []store.ContentRef{}, &step, &stage); err != nil {
		return err
	}
	if err := forEachStepInputBatch(capture.ReviewInputs, 0, func(first int, batch []ArtifactRef, inputs []store.ContentRef) error {
		return emit("step_inputs_recorded", map[string]any{"step": step, "first_index": first, "inputs": batch}, inputs, &step, &stage)
	}); err != nil {
		return err
	}
	if capture.Blocked {
		return emit("run_terminal", map[string]any{"disposition": "failed", "run_status": "failed"}, []store.ContentRef{}, nil, nil)
	}
	for _, call := range capture.Calls {
		if err := emit("call_authorized", map[string]any{"step": step, "role": call.Role, "target": call.Target, "compatible_targets": call.CompatibleTargets}, []store.ContentRef{call.Request, call.Assignment, call.Wave}, &step, nil); err != nil {
			return err
		}
	}
	return nil
}

func assignmentRowRefs(row AssignmentState) []store.ContentRef {
	refs := []store.ContentRef{row.AssignmentArtifactRef}
	if row.DecisionRef != nil {
		refs = append(refs, *row.DecisionRef)
	}
	refs = append(refs, row.AttemptRefs...)
	if row.OperatorResponseRef != nil {
		refs = append(refs, *row.OperatorResponseRef)
	}
	if row.SelectedValueRef != nil {
		refs = append(refs, *row.SelectedValueRef)
	}
	return refs
}

// resumeIncompleteRootCaptureRunLogV2 admits the existing durable prefix,
// checks each of its facts against the immutable captured producer input, and
// appends only the missing tail. It never resolves original external sources,
// consults state.yaml, or launches a call.
func resumeIncompleteRootCaptureRunLogV2(writer *store.RunWriter, storage *store.Store, runDir string) error {
	admitted, err := ReadReducedRunLogV2(storage, runDir)
	if err != nil {
		return err
	}
	if admitted.FirstUnreadable != nil {
		return admitted.FirstUnreadable
	}
	if len(admitted.Entries) == 0 {
		return errors.New("absent or empty v2 log is incomplete")
	}
	first := admitted.Entries[0]
	if first.Kind != "run_created" || len(first.Refs) < 9 || admitted.State.RunID == "" {
		return errors.New("incomplete root has no captured creation identity")
	}
	// Root configuration and the Review bundle remain physically required.
	// Their payloads are not parsed/rebuilt to recertify admitted work; old
	// profile/focus/catalog construction operands remain irrelevant here.
	for _, index := range []int{0, 5} {
		if _, readErr := storage.ReadBlob(first.Refs[index]); readErr != nil {
			return fmt.Errorf("required run root content %s is unavailable: %w", first.Refs[index].BlobRef, readErr)
		}
	}
	// Once the actual source/input boundary is published, the admitted log is
	// authoritative. Do not reopen constructor inputs or rebuild/compare its
	// already-published facts. Any remaining call authorization belongs to the
	// current captured Wave effects, not a root-construction replay.
	if review, exists := admitted.State.Steps["review"]; exists && review.Stage == "review" && review.Started && review.ExpectedInputs >= 0 && len(review.Inputs) >= review.ExpectedInputs && !admitted.State.SourceFragmentActive && len(admitted.State.SourcePackage.SourceRecords) == admitted.State.ExpectedSources {
		complete := !admitted.State.BlockedRoot
		if !complete {
			for _, entry := range admitted.Entries {
				if entry.Kind == "run_terminal" {
					complete = true
					break
				}
			}
		}
		if complete {
			return nil
		}
	}
	// Root content is required for these repairs, not optional report evidence.
	// Obtain it before any missing publication can be appended.
	var wire []byte
	for index, ref := range first.Refs {
		data, readErr := storage.ReadBlob(ref)
		if readErr != nil {
			return fmt.Errorf("required run root content %s is unavailable: %w", ref.BlobRef, readErr)
		}
		if index == len(first.Refs)-1 {
			wire = data
		}
	}
	decoder := json.NewDecoder(bytes.NewReader(wire))
	decoder.DisallowUnknownFields()
	var capture rootConstructionV2
	if err := decoder.Decode(&capture); err != nil {
		return fmt.Errorf("root construction capture invalid: %w", err)
	}
	if decoder.Decode(new(any)) != io.EOF || capture.RunID != admitted.State.RunID {
		return errors.New("root construction capture identity or trailing bytes invalid")
	}
	observed, err := time.Parse("2006-01-02T15:04:05.000000Z", first.ObservedAt)
	if err != nil {
		return err
	}
	producer := &runLogProducer{state: admitted.State, restoredCleanup: restoredCleanupAtAdmission(admitted.Entries)}
	position := 0
	var pending []store.RunLogEntryV2
	err = forEachRootFact(capture, first.Refs, func(kind string, facts any, refs []store.ContentRef, step, stage *string) error {
		encoded, err := json.Marshal(facts)
		if err != nil {
			return err
		}
		layout := ""
		if position == 0 {
			layout = RunLocalLayoutGeneration
		}
		entry, err := store.NewRunLogEntryV2(position+1, observed, kind, step, stage, refs, encoded, layout)
		if err != nil {
			return err
		}
		if position < len(admitted.Entries) {
			original, err := json.Marshal(admitted.Entries[position])
			if err != nil {
				return err
			}
			expected, err := json.Marshal(entry)
			if err != nil {
				return err
			}
			if !bytes.Equal(original, expected) {
				return fmt.Errorf("captured root facts contradict log at sequence %d", position+1)
			}
		} else {
			pending = append(pending, entry)
		}
		position++
		return nil
	})
	if err != nil {
		return err
	}
	if len(pending) == 0 {
		return nil
	}
	if err := writer.BindRunLogV2Session(producer, admitted.State.LastSequence+1); err != nil {
		return err
	}
	for _, entry := range pending {
		if err := producer.append(writer, entry); err != nil {
			return err
		}
	}
	return nil
}
