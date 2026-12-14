package run

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

func assert051InitialPlanProjection(t *testing.T, reader *store.Store, path, counter string, original, count []byte, family string) {
	t.Helper()
	stepRef := "framing_ballots"
	if family == "counsel" {
		stepRef = "framing_counsel"
	}
	full, err := ReadReducedRunLogV2(reader, path)
	if err != nil || full.FirstUnreadable != nil {
		t.Fatal(err)
	}
	cut := -1
	for i, entry := range full.Entries {
		if entry.Kind == "step_inputs_recorded" && entry.StepRef != nil && *entry.StepRef == stepRef {
			cut = i
		}
	}
	if cut < 0 {
		t.Fatal("captured prefix lacks initial plan publication")
	}
	prefix := bytes.Join(bytes.SplitAfter(original, []byte{'\n'})[:cut], nil)
	logPath := filepath.Join(path, store.RunLogV2Name)
	t.Cleanup(func() {
		if err := os.WriteFile(logPath, original, 0600); err != nil {
			t.Fatal(err)
		}
	})
	for _, name := range []string{"ordinary", "captured decision schema", "copied wave metadata", "missing wave", "missing wave and missing captured roster", "closed wave", "started member", "pending interaction", "closed step", "needed construction schema absent"} {
		t.Run(name, func(t *testing.T) {
			localPrefix := bytes.Clone(prefix)
			if err := os.WriteFile(logPath, localPrefix, 0600); err != nil {
				t.Fatal(err)
			}
			log, err := ReadReducedRunLogV2(reader, path)
			if err != nil || log.FirstUnreadable != nil {
				t.Fatal("synthetic initial cut unreadable", err)
			}
			state := stateFromReducedRunLogV2(log.State)
			var member AssignmentState
			for _, row := range state.AssignmentExecution.Assignments {
				owner, err := readJSON[AssignmentV1](reader, row.AssignmentArtifactRef)
				if err != nil {
					t.Fatal(err)
				}
				if owner.StepRef == stepRef {
					member = row
					break
				}
			}
			if member.DecisionRef == nil {
				t.Fatal("initial cut lacks recorded member decision")
			}
			var wave AssignmentWaveV1
			var waveRef store.ContentRef
			for _, row := range state.AssignmentExecution.Waves {
				value, err := readJSON[AssignmentWaveV1](reader, row.ArtifactRef)
				if err != nil {
					t.Fatal(err)
				}
				if len(value.AssignmentRefs) > 0 && value.AssignmentRefs[0] == member.AssignmentArtifactRef {
					wave, waveRef = value, row.ArtifactRef
				}
			}
			if waveRef.BlobRef == "" {
				t.Fatal("initial cut lacks original wave")
			}
			replace := func(old store.ContentRef, value any) store.ContentRef {
				ref, err := putJSON(reader, value)
				if err != nil {
					t.Fatal(err)
				}
				before, err := json.Marshal(old)
				if err != nil {
					t.Fatal(err)
				}
				after, err := json.Marshal(ref)
				if err != nil || !bytes.Contains(localPrefix, before) {
					t.Fatal("synthetic log lacks exact ref encoding", err)
				}
				localPrefix = bytes.ReplaceAll(localPrefix, before, after)
				return ref
			}
			refusal := false
			switch name {
			case "captured decision schema":
				decision, err := readJSON[AssignmentDecisionV1](reader, *member.DecisionRef)
				if err != nil {
					t.Fatal(err)
				}
				decision.DecisionSchema = "synthetic-captured-decision"
				if validateAssignmentDecision(decision) == nil {
					t.Fatal("fresh decision validator accepted invalid new schema")
				}
				ref := replace(*member.DecisionRef, decision)
				member.DecisionRef = &ref
			case "copied wave metadata":
				wave.Mode, wave.InteractionRef = "synthetic-captured-mode", stringPtr("captured-copy")
				waveRef = replace(waveRef, wave)
			case "missing wave", "missing wave and missing captured roster":
				found := false
				for i, entry := range log.Entries {
					if entry.Kind == "wave_recorded" && len(entry.Refs) == 1 && entry.Refs[0] == waveRef {
						localPrefix = bytes.Join(bytes.SplitAfter(localPrefix, []byte{'\n'})[:i], nil)
						found = true
						break
					}
				}
				if !found {
					t.Fatal("missing-wave cut not selected")
				}
			}
			if err := os.WriteFile(logPath, localPrefix, 0600); err != nil {
				t.Fatal(err)
			}
			log, err = ReadReducedRunLogV2(reader, path)
			if err != nil || log.FirstUnreadable != nil {
				t.Fatal("consistent synthetic metadata prefix unreadable", err)
			}
			state = stateFromReducedRunLogV2(log.State)
			state.AssignmentExecution = captureExecutionBeforeMutation(state.AssignmentExecution)
			switch name {
			case "closed wave":
				for i := range state.AssignmentExecution.Waves {
					if state.AssignmentExecution.Waves[i].ArtifactRef == waveRef {
						state.AssignmentExecution.Waves[i].Status = "completed"
					}
				}
				refusal = true
			case "started member":
				for i := range state.AssignmentExecution.Assignments {
					if state.AssignmentExecution.Assignments[i].AssignmentArtifactRef == member.AssignmentArtifactRef {
						state.AssignmentExecution.Assignments[i].Status = "running"
					}
				}
				refusal = true
			case "pending interaction":
				state.PendingInteraction, refusal = &PendingInteraction{InteractionRef: "pending"}, true
			case "closed step":
				stepByRef(&state, stepRef).Status, refusal = "completed", true
			case "missing wave and missing captured roster":
				// The completion basis pins the factual completion record.
				ref := *state.ReviewControl.CompletedReviewRef
				data, err := reader.ReadBlob(ref)
				if err != nil {
					t.Fatal(err)
				}
				file, err := reader.BlobPath(ref)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(file); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					if got, err := reader.PutBlob(data); err != nil || got != ref {
						t.Fatal("restore required original roster", err)
					}
				})
				refusal = true
			case "needed construction schema absent":
				owner, err := readJSON[AssignmentV1](reader, member.AssignmentArtifactRef)
				if err != nil {
					t.Fatal(err)
				}
				ref := owner.CanonicalResponseContractRef
				data, err := reader.ReadBlob(ref)
				if err != nil {
					t.Fatal(err)
				}
				file, err := reader.BlobPath(ref)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(file); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					got, err := reader.PutBlob(data)
					if err != nil || got != ref {
						t.Fatal("restore needed construction schema", err)
					}
				})
				refusal = true
			}
			writer, err := store.OpenRunWriter(path)
			if err != nil {
				t.Fatal(err)
			}
			defer writer.Close()
			description := rawBallotOperationDescription()
			if family == "counsel" {
				description = counselOperationDescription()
			}
			before := waveManagedSnapshot(t, path)
			handled, err := prepareCommonInitialWaveProbe(t, writer, reader, path, state, log.State, description)
			after, logErr := os.ReadFile(logPath)
			calls, callErr := os.ReadFile(counter)
			if logErr != nil || callErr != nil || !bytes.Equal(calls, count) {
				t.Fatal("cancelled initial repair launched a process or lost evidence", logErr, callErr)
			}
			if refusal {
				if handled && err == nil || !bytes.Equal(after, localPrefix) || !reflect.DeepEqual(before, waveManagedSnapshot(t, path)) {
					t.Fatalf("initial repair concealed permission or needed data: handled=%t err=%v", handled, err)
				}
				return
			}
			if !handled || err != nil {
				t.Fatalf("initial repair re-admitted captured metadata: handled=%t err=%v", handled, err)
			}
			admitted, err := ReadReducedRunLogV2(reader, path)
			if err != nil || admitted.FirstUnreadable != nil {
				t.Fatal("repaired publication unreadable", err)
			}
			next := stateFromReducedRunLogV2(admitted.State)
			if !reflect.DeepEqual(next.AssignmentExecution.Assignments, state.AssignmentExecution.Assignments) || next.AssignmentExecution.NextAssignmentNumber != state.AssignmentExecution.NextAssignmentNumber {
				t.Fatal("initial repair invented/replaced an assignment or decision identity")
			}
			if name == "missing wave" {
				found := 0
				for _, row := range next.AssignmentExecution.Waves {
					if row.ArtifactRef == waveRef {
						found++
					}
				}
				if found != 1 || len(next.AssignmentExecution.Waves) != len(state.AssignmentExecution.Waves)+1 {
					t.Fatal("sufficient prefix replaced/duplicated its deterministic original wave")
				}
			}
			inputs := stepByRef(&next, stepRef).Inputs
			for _, ref := range wave.AssignmentRefs {
				request, _, _, e := readCapturedFramingRequestV8(reader, ref, inputs)
				if e != nil {
					t.Fatal("initial repair lost original member", e)
				}
				for _, row := range state.AssignmentExecution.Assignments {
					if row.AssignmentArtifactRef == ref && (row.DecisionRef == nil || request.AssignmentDecisionRef != *row.DecisionRef) {
						t.Fatal("initial repair replaced the recorded decision")
					}
				}
			}
		})
	}
}
