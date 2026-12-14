package run

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/store"
	"go.yaml.in/yaml/v3"
)

func TestReviewOperatorPresentationUsesActualRequestedSuffix(t *testing.T) {
	for _, cut := range []string{"before-request", "after-request", "after-request-missing-brief"} {
		t.Run(cut, func(t *testing.T) {
			// The review-control presentation lives on the retained decision
			// surface: the cut completion log walked under the legacy graph
			// identity presents it, and the operator stage must rebuild or
			// reuse exactly that presentation from the durable log.
			path, state, full, _, fixture := presentRetainedReviewControl(t)
			_ = state
			reader := mustReader(t, path)
			id := full.State.PendingInteraction.InteractionRef
			requested := full.State.Interactions[id].Requested
			if requested == nil {
				t.Fatal("actual native request coordinate absent")
			}
			brief, err := readJSON[reviewControlBriefWire](reader, full.State.PendingInteraction.Brief)
			if err != nil {
				t.Fatal(err)
			}
			resolution, err := readJSON[ConfigurationResolutionV8](reader, full.State.Configuration.Resolution.Content)
			if err != nil {
				t.Fatal(err)
			}
			wire, err := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
			if err != nil {
				t.Fatal(err)
			}
			stop := requested.Sequence
			if cut == "before-request" {
				stop -= 2
			}
			lines := bytes.SplitAfter(wire, []byte{'\n'})
			if err := os.WriteFile(filepath.Join(path, store.RunLogV2Name), bytes.Join(lines[:stop], nil), 0600); err != nil {
				t.Fatal(err)
			}
			if cut != "before-request" {
				missing := []store.ContentRef{brief.ResponseSchema, resolution.ReviewConstructionBinding.PersonaPromptRef}
				if cut == "after-request-missing-brief" {
					missing = append(missing, full.State.PendingInteraction.Brief)
				}
				for _, ref := range missing {
					name, err := reader.BlobPath(ref)
					if err != nil {
						t.Fatal(err)
					}
					if err := os.Remove(name); err != nil {
						t.Fatal(err)
					}
				}
				for _, name := range fixture.InputPaths {
					if err := os.Remove(name); err != nil && !os.IsNotExist(err) {
						t.Fatal(err)
					}
				}
			}
			writer, current, _, runDir, err := openRunCustody(path)
			if err != nil {
				t.Fatal(err)
			}
			defer writer.Close()
			description := reviewDecisionOperationDescription()
			if cut != "before-request" {
				description.Occurrence = stageGraphOccurrence{Sequence: requested.Sequence, InteractionID: id, Operand: requested.Refs[1]}
			}
			out, err := runStageEngine(waveRun{ctx: context.Background(), service: Service{}, writer: writer, reader: current, runDir: runDir, operatorEffects: ordinaryOperatorEffects{}}, description)
			if cut == "after-request-missing-brief" {
				if !errors.Is(err, os.ErrNotExist) || out.Kind != StageRefused {
					t.Fatalf("required pending reader body loss was not a read fault: kind=%v err=%v", out.Kind, err)
				}
				faulted, readErr := ReadReducedRunLogV2(current, runDir)
				if readErr != nil || faulted.FirstUnreadable != nil || len(faulted.State.Attempts) != len(full.State.Attempts) || faulted.State.PendingInteraction == nil || faulted.State.PendingInteraction.InteractionRef != id || faulted.State.Status != "awaiting_input" {
					t.Fatal("required reader fault launched, erased pending work or terminalized the run")
				}
				return
			}
			if err != nil || out.Kind != StageAwaitingOperator {
				t.Fatalf("common Review presentation kind=%v err=%v", out.Kind, err)
			}
			after, err := ReadReducedRunLogV2(current, runDir)
			if err != nil || after.FirstUnreadable != nil {
				t.Fatal(err)
			}
			if len(after.State.Attempts) != len(full.State.Attempts) || !reflect.DeepEqual(after.State.Steps["review"].Outputs, full.State.Steps["review"].Outputs) || after.State.PendingInteraction == nil || after.State.PendingInteraction.InteractionRef != id || after.State.PendingInteraction.Brief != full.State.PendingInteraction.Brief {
				t.Fatal("common presentation changed selected values, pending identity or model calls")
			}
			for _, row := range after.State.AssignmentExecution.Waves {
				if row.Status != "complete" {
					t.Fatal("presentation left original model Wave unsettled")
				}
			}
			before := waveManagedSnapshot(t, runDir)
			out, err = runStageEngine(waveRun{ctx: context.Background(), service: Service{}, writer: writer, reader: current, runDir: runDir, operatorEffects: ordinaryOperatorEffects{}}, description)
			if err != nil || out.Kind != StageAwaitingOperator || !reflect.DeepEqual(before, waveManagedSnapshot(t, runDir)) {
				t.Fatalf("pending presentation repeated effects: %+v %v", out, err)
			}
		})
	}
}

func TestReviewOperatorAcceptedRecordCompletesWithoutOriginalAdmission(t *testing.T) {
	// The approve_review cell retired with the approval-era publication basis:
	// the retained decision surface presents the v2 response contract, whose
	// closed action vocabulary keeps operator approval out of the recovery
	// surface because a satisfied Review has already completed factually.
	for _, action := range []string{"stop"} {
		t.Run(action, func(t *testing.T) {
			// The retained decision surface owns accepted terminal answers: the
			// legacy-identity walk presents the boundary and the operator stage
			// must close the Review from the recorded answer alone.
			path, state, log, brief, _ := presentRetainedReviewControl(t)
			reader := mustReader(t, path)
			id := state.PendingInteraction.InteractionRef
			requested := log.State.Interactions[id].Requested
			cue := reviewControlCueV2{CueSchema: "chorus-review.cue-response.v2", InteractionRef: id, Response: reviewControlResponseWire{ResponseSchema: ReviewControlResponseV2, Action: action}}
			raw, err := json.Marshal(cue)
			if err != nil {
				t.Fatal(err)
			}
			var header cueHeader
			if err := yaml.Unmarshal(raw, &header); err != nil {
				t.Fatal(err)
			}
			prepared, err := prepareReviewControlAnswerV8(reader, state, log.State, header, raw)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(prepared.Canonical, raw) || !prepared.RecordRevision {
				t.Fatal("terminal Review raw answer identity or cadence changed")
			}
			writer, current, _, runDir, err := openRunCustody(path)
			if err != nil {
				t.Fatal(err)
			}
			defer writer.Close()
			answer, err := current.PutBlob(prepared.Canonical)
			if err != nil {
				t.Fatal(err)
			}
			at := time.Now().UTC()
			if err := appendAdmittedRunLogV2(writer, current, runDir, at, "revision_recorded", nil, nil, []store.ContentRef{}, map[string]any{"revision": state.Run.Revision + 1}); err != nil {
				t.Fatal(err)
			}
			if err := emitAnsweredInteractionRunLogV2(writer, current, runDir, at, "review", "review", id, action, answer); err != nil {
				t.Fatal(err)
			}
			resolution, err := readJSON[ConfigurationResolutionV8](current, state.Configuration.Resolution.Content)
			if err != nil {
				t.Fatal(err)
			}
			for _, ref := range []store.ContentRef{state.PendingInteraction.Brief, brief.ResponseSchema, resolution.ReviewConstructionBinding.PersonaPromptRef} {
				name, err := current.BlobPath(ref)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(name); err != nil {
					t.Fatal(err)
				}
			}
			description := reviewDecisionOperationDescription()
			description.Occurrence = stageGraphOccurrence{Sequence: requested.Sequence, InteractionID: id, Operand: requested.Refs[1]}
			out, err := runStageEngine(waveRun{ctx: context.Background(), service: Service{}, writer: writer, reader: current, runDir: runDir, operatorEffects: ordinaryOperatorEffects{}}, description)
			if err != nil || out.Kind != StageCompleted {
				t.Fatalf("accepted common Review result %+v %v", out, err)
			}
			actual, err := ReadReducedRunLogV2(current, runDir)
			if err != nil {
				t.Fatal(err)
			}
			owner := actual.State.Steps["review"]
			want := "completed"
			if action == "stop" {
				want = "stopped"
			}
			if owner.Status != "closed" || owner.Outcome != want || owner.Result == nil || len(actual.State.Attempts) != len(log.State.Attempts) {
				t.Fatal("accepted Review owner result changed status, disposition or model work")
			}
			record, err := readJSON[ReviewRecordV2](current, *owner.Result)
			if err != nil {
				t.Fatal(err)
			}
			if record.FinalCandidateRef != requested.Refs[1] || record.StopAnswerRef == nil || *record.StopAnswerRef != answer {
				t.Fatal("common Review completion lost exact admitted answer/candidate")
			}
			before := waveManagedSnapshot(t, runDir)
			if _, err := runStageEngine(waveRun{ctx: context.Background(), service: Service{}, writer: writer, reader: current, runDir: runDir, operatorEffects: ordinaryOperatorEffects{}}, description); err != nil || !reflect.DeepEqual(before, waveManagedSnapshot(t, runDir)) {
				t.Fatalf("accepted Review record repeated completion: %v", err)
			}
		})
	}
}
