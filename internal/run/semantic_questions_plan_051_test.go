package run

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

func Test051QuestionInitialPlan(t *testing.T) {
	for _, boundary := range []string{"assignment", "wave", "input1", "input2", "input3", "input4", "plan", "batch", "authorized", "inherited_assignment", "inherited_input3"} {
		t.Run(boundary, func(t *testing.T) {
			expectedTarget := "generalist-primary"
			callbacks := []func(string, State){}
			if strings.HasPrefix(boundary, "inherited_") {
				boundary = strings.TrimPrefix(boundary, "inherited_")
				expectedTarget = "radical-pragmatist-primary"
				callbacks = append(callbacks, func(path string, state State) {
					cutReviewCompletionLog(t, path, "artifact_published", "review", "chorus-review.normalized-findings.v1")
					walkRetainedReviewSurface(t, path)
					state = readRunState(t, path)
					response := map[string]any{"response_schema": ReviewControlResponseV2, "action": "adjust_roles", "role_actions": []any{map[string]any{"role_id": "generalist", "action": "dispatch_target", "target_ref": expectedTarget}}}
					result, err := questionNativeCue051(t, path, state.PendingInteraction.InteractionRef, response)
					if err != nil || result.FailureCode != nil {
						t.Fatal("Review remap", result, err)
					}
				})
			}
			root, path, complete := questionMCPToGeneration051(t, "aria", callbacks...)
			reader := mustReader(t, path)
			step := stepByRef(&complete, "framing_questions")
			requests := questionRetryRequests051(t, path, complete)
			if len(requests) != 1 {
				t.Fatal("initial request inventory")
			}
			envelope := requests[0]
			if envelope.Target.TargetRef != expectedTarget {
				t.Fatal("initial Questions missed approved target")
			}
			log, err := ReadReducedRunLogV2(reader, path)
			if err != nil {
				t.Fatal(err)
			}
			rootCount := log.State.Steps[step.StepRef].ExpectedInputs
			var waveRef store.ContentRef
			for _, input := range step.Inputs {
				if input.ArtifactType == AssignmentWaveArtifactV1 {
					waveRef = input.Content
				}
			}
			cut := 0
			var partial []byte
			for i, entry := range log.Entries {
				if entry.Kind == "assignment_recorded" && len(entry.Refs) > 0 && entry.Refs[0] == envelope.AssignmentRef {
					status := entry.Facts["assignment"].(map[string]any)["status"]
					if boundary == "assignment" && status == "authorized" || boundary == "batch" && status == "running" {
						cut = i + 1
						break
					}
				}
				if boundary == "wave" && entry.Kind == "wave_recorded" && len(entry.Refs) == 1 && entry.Refs[0] == waveRef {
					cut = i + 1
					break
				}
				if entry.StepRef == nil || *entry.StepRef != step.StepRef {
					continue
				}
				if boundary == "authorized" && entry.Kind == "call_authorized" {
					cut = i + 1
					break
				}
				if entry.Kind == "step_inputs_recorded" {
					first, err := factNonnegativeInt(entry, "first_index")
					if err != nil || first != rootCount {
						continue
					}
					if strings.HasPrefix(boundary, "input") {
						n, err := strconv.Atoi(strings.TrimPrefix(boundary, "input"))
						if err != nil {
							t.Fatal(err)
						}
						entry.Refs = entry.Refs[:n]
						entry.Facts["inputs"] = entry.Facts["inputs"].([]any)[:n]
						partial, err = json.Marshal(entry)
						if err != nil {
							t.Fatal(err)
						}
						partial = append(partial, '\n')
						cut = i + 1
						break
					}
					if boundary == "plan" {
						cut = i + 1
						break
					}
				}
			}
			if cut == 0 {
				t.Fatal("missing initial plan boundary", boundary)
			}
			lines := bytes.SplitAfter(questionAnswerLog051(t, path), []byte{'\n'})[:cut]
			if partial != nil {
				lines[cut-1] = partial
				t.Log("synthetic partial typed input batch; not an original log-line cut")
			}
			if err = os.WriteFile(filepath.Join(path, store.RunLogV2Name), bytes.Join(lines, nil), 0600); err != nil {
				t.Fatal(err)
			}
			questionAnswerRemove051(t, reader, *reviewAuthorityPinV8(complete))
			for _, rel := range []string{"input", "config-home", "review-bundle.yaml"} {
				if err = os.RemoveAll(filepath.Join(root, rel)); err != nil {
					t.Fatal(err)
				}
			}
			if boundary == "input3" || boundary == "input4" || boundary == "plan" || boundary == "batch" || boundary == "authorized" {
				removed := 0
				for _, input := range step.Inputs[:rootCount] {
					if input.ArtifactType == rawBallotWaveV2Type || input.ArtifactType == deliberate.FramingInputSchemaV2 {
						questionAnswerRemove051(t, reader, input.Content)
						removed++
					}
				}
				if removed != 2 {
					t.Fatal("missing exact input/wave removal witnesses", removed)
				}
			}
			calls := questionAttemptLaunches051(t, root)
			if boundary == "assignment" || boundary == "input3" {
				needed := envelope.AssignmentDecisionRef
				if boundary == "input3" {
					needed = step.Inputs[rootCount+2].Content
				}
				blob, err := reader.BlobPath(needed)
				if err != nil {
					t.Fatal(err)
				}
				body, err := os.ReadFile(blob)
				if err != nil {
					t.Fatal(err)
				}
				before := questionAnswerLog051(t, path)
				if err = os.Remove(blob); err != nil {
					t.Fatal(err)
				}
				_, missing := (Service{}).Continue(context.Background(), path)
				if err = os.WriteFile(blob, body, 0600); err != nil {
					t.Fatal(err)
				}
				if missing == nil || !bytes.Equal(before, questionAnswerLog051(t, path)) || questionAttemptLaunches051(t, root) != calls {
					t.Fatal("missing initial-plan operand was guessed or dispatched")
				}
			}
			result, err := (Service{}).Continue(context.Background(), path)
			if err != nil || result.FailureCode != nil {
				t.Fatalf("initial Questions plan %s: %+v %v", boundary, result, err)
			}
			current := readRunState(t, path)
			if current.PendingInteraction == nil || !reflect.DeepEqual(stepByRef(&current, step.StepRef).Inputs, step.Inputs) || questionAttemptLaunches051(t, root) != calls+1 {
				t.Fatal("repaired plan changed recorded identities/order or call count")
			}
			found := 0
			for _, input := range stepByRef(&current, step.StepRef).Inputs {
				if input.ArtifactType == request.ExecutorRequestSchemaV8 {
					wire, err := reader.ReadBlob(input.Content)
					if err != nil {
						t.Fatal(err)
					}
					value, err := request.DecodeCapturedExecutorRequestV8(wire)
					if err != nil || !reflect.DeepEqual(value, envelope) {
						t.Fatal("repair replaced captured request/decision/target", err)
					}
					found++
				}
			}
			if found != 1 {
				t.Fatal("repair duplicated initial request")
			}
			before := questionAnswerLog051(t, path)
			if _, err = (Service{}).Continue(context.Background(), path); err != nil || !bytes.Equal(before, questionAnswerLog051(t, path)) || questionAttemptLaunches051(t, root) != calls+1 {
				t.Fatal("repaired plan pending reopen changed state", err)
			}
		})
	}
}
