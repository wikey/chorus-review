package run

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

func Test051QuestionSupplyPublication(t *testing.T) {
	for _, boundary := range []string{"accepted", "revision", "predecessor", "selected", "inputs", "operator_output", "accepted_empty", "operator_output_empty"} {
		t.Run(boundary, func(t *testing.T) {
			empty := strings.HasSuffix(boundary, "_empty")
			boundary = strings.TrimSuffix(boundary, "_empty")
			root, path, failed, failure := questionSupplyFailure051(t)
			reader := mustReader(t, path)
			body := questionSupplyBody051()
			if empty {
				body = []byte(`{"questions":[]}`)
			}
			interaction := failed.PendingInteraction.InteractionRef
			calls := questionAttemptLaunches051(t, root)
			schema := questionRecoverySchema051(t, path, failed)
			scoped := schema == scopedAssignmentRecoveryResponse
			result, err := questionNativeCue051(t, path, interaction, questionSupplyResponse051(t, root, schema, failure, body))
			if err != nil || result.FailureCode != nil {
				t.Fatal("supply setup", result, err)
			}
			complete := readRunState(t, path)
			step := stepByRef(&complete, "framing_questions")
			var selected AssignmentState
			for _, row := range complete.AssignmentExecution.Assignments {
				if row.OperatorResponseRef != nil {
					selected = row
				}
			}
			if selected.OperatorResponseRef == nil || selected.DecisionRef == nil {
				t.Fatal("supply lacks selected row and decision")
			}
			log, err := ReadReducedRunLogV2(reader, path)
			if err != nil {
				t.Fatal(err)
			}
			accepted, cut := false, 0
			for i, entry := range log.Entries {
				if entry.Kind == "interaction_answered" && entry.Facts["interaction_id"] == interaction {
					accepted = true
					if boundary == "accepted" {
						cut = i + 1
						break
					}
				}
				if !accepted {
					continue
				}
				if boundary == "revision" && entry.Kind == "revision_recorded" || boundary == "inputs" && entry.Kind == "step_inputs_recorded" && entry.StepRef != nil && *entry.StepRef == step.StepRef {
					cut = i + 1
					break
				}
				if entry.Kind == "assignment_recorded" && len(entry.Refs) > 0 && (boundary == "predecessor" && entry.Refs[0] == failure.Assignment || boundary == "selected" && entry.Refs[0] == selected.AssignmentArtifactRef) {
					cut = i + 1
					break
				}
				if boundary == "operator_output" && entry.Kind == "artifact_published" && len(entry.Refs) == 1 && entry.Refs[0] == *selected.OperatorResponseRef {
					cut = i + 1
					break
				}
			}
			// One-invocation boundary semantics: an empty supply leaves no
			// Questions interaction, so the Cue completes the Counsel handoff
			// (exactly one wave) in the same invocation. A non-empty supply
			// still stops at its Questions interaction and may create no wave.
			wantWaves := len(failed.AssignmentExecution.Waves)
			if empty {
				wantWaves++
			}
			if len(complete.AssignmentExecution.Waves) != wantWaves {
				t.Fatal("all-supply created an inference wave")
			}
			afterAnswer, waves := false, 0
			for _, entry := range log.Entries {
				if entry.Kind == "interaction_answered" && entry.Facts["interaction_id"] == interaction {
					afterAnswer = true
				}
				if afterAnswer && entry.Kind == "wave_recorded" {
					waves++
				}
			}
			// The empty handoff records the resolved-assignment bookkeeping
			// wave and the one Counsel wave; nothing else may dispatch.
			wantRecorded := 0
			if empty {
				wantRecorded = 2
				if scoped {
					// There is one authorization record for the fresh Counsel
					// wave, but no settlement because it awaits onward consent.
					wantRecorded = 1
					assertQuestionCounselOnward051(t, path, complete)
				}
			}
			if waves != wantRecorded {
				t.Fatalf("all-supply bookkeeping recorded %d waves, wanted %d", waves, wantRecorded)
			}
			if cut == 0 {
				t.Fatal("missing supply boundary", boundary)
			}
			prefix := bytes.Join(bytes.SplitAfter(questionAnswerLog051(t, path), []byte{'\n'})[:cut], nil)
			if err = os.WriteFile(filepath.Join(path, store.RunLogV2Name), prefix, 0600); err != nil {
				t.Fatal(err)
			}
			if err = os.Remove(filepath.Join(root, "supplied-questions.json")); err != nil {
				t.Fatal(err)
			}
			// For the empty boundaries Continue re-derives the truncated
			// Counsel tail, whose input chain re-reads the review record; the
			// removal stays a witness only where Continue stops before Counsel.
			if !empty {
				questionAnswerRemove051(t, reader, *reviewAuthorityPinV8(failed))
			}
			owner, err := readJSON[AssignmentV1](reader, failure.Assignment)
			if err != nil {
				t.Fatal(err)
			}
			questionAnswerRemove051(t, reader, owner.CanonicalResponseContractRef)
			requests := 0
			for _, input := range step.Inputs {
				if input.ArtifactType == request.ExecutorRequestSchemaV8 {
					questionAnswerRemove051(t, reader, input.Content)
					requests++
				}
			}
			if requests != 1 {
				t.Fatal("missing exact original request removal", requests)
			}
			capture := log.State.Interactions[interaction].Capture
			if boundary == "accepted" {
				if capture == nil {
					t.Fatal("accepted supply lacks its prepared publication capture")
				}
				blob, err := reader.BlobPath(*capture)
				if err != nil {
					t.Fatal(err)
				}
				wire, err := os.ReadFile(blob)
				if err != nil {
					t.Fatal(err)
				}
				if err = os.Remove(blob); err != nil {
					t.Fatal(err)
				}
				_, missing := (Service{}).Continue(context.Background(), path)
				if err = os.WriteFile(blob, wire, 0600); err != nil {
					t.Fatal(err)
				}
				// The Cue's own one-invocation Counsel dispatch (empty
				// boundaries) is already counted; the failed repair adds none.
				probeLaunches := calls
				if empty && !scoped {
					probeLaunches++
				}
				if missing == nil || !bytes.Equal(prefix, questionAnswerLog051(t, path)) || questionAttemptLaunches051(t, root) != probeLaunches {
					t.Fatal("missing capture was reconstructed or dispatched")
				}
			}
			result, err = (Service{}).Continue(context.Background(), path)
			if err != nil || result.FailureCode != nil {
				t.Fatalf("Questions supplied publication %s: %+v %v", boundary, result, err)
			}
			current := readRunState(t, path)
			actual := stepByRef(&current, step.StepRef)
			wantLaunches := calls
			if empty && !scoped {
				// The Cue's Counsel dispatch plus its one re-derivation.
				wantLaunches += 2
			}
			if !reflect.DeepEqual(actual.Inputs, step.Inputs) || !reflect.DeepEqual(actual.Outputs, step.Outputs) || len(current.AssignmentExecution.Assignments) != len(complete.AssignmentExecution.Assignments) || questionAttemptLaunches051(t, root) != wantLaunches {
				t.Fatalf("supplied continuation changed: inputs=%d/%d outputs=%d/%d assignments=%d/%d launches=%d/%d pending=%+v", len(actual.Inputs), len(step.Inputs), len(actual.Outputs), len(step.Outputs), len(current.AssignmentExecution.Assignments), len(complete.AssignmentExecution.Assignments), questionAttemptLaunches051(t, root), wantLaunches, current.PendingInteraction)
			}
			if empty && scoped {
				assertQuestionCounselOnward051(t, path, current)
				return
			}
			if empty {
				// The re-derived Counsel tail re-lands on the portfolio
				// boundary with the same published member substance.
				counsel := stepByRef(&current, "framing_counsel")
				pre := stepByRef(&complete, "framing_counsel")
				var preMembers, postMembers []store.ContentRef
				for _, out := range pre.Outputs {
					if out.ArtifactType == "chorus-review.problem-counsel.v2" {
						preMembers = append(preMembers, out.Content)
					}
				}
				for _, out := range counsel.Outputs {
					if out.ArtifactType == "chorus-review.problem-counsel.v2" {
						postMembers = append(postMembers, out.Content)
					}
				}
				if actual.Status != "completed" || counsel == nil || counsel.Status != "completed" || len(counsel.Attempts) == 0 || current.PendingInteraction == nil || len(preMembers) == 0 || !reflect.DeepEqual(preMembers, postMembers) {
					t.Fatal("empty supplied result missed its one-invocation Counsel handoff")
				}
				return
			}
			if current.PendingInteraction == nil || current.PendingInteraction.Brief != complete.PendingInteraction.Brief {
				t.Fatal("supplied questionnaire identity changed")
			}
			before := questionAnswerLog051(t, path)
			if _, err = (Service{}).Continue(context.Background(), path); err != nil || !bytes.Equal(before, questionAnswerLog051(t, path)) || questionAttemptLaunches051(t, root) != calls {
				t.Fatal("supplied pending reopen changed state", err)
			}
		})
	}
}
