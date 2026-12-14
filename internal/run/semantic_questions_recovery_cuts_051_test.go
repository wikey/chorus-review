package run

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

func Test051QuestionRecoveryPublication(t *testing.T) {
	for _, mode := range []string{"same_target", "inherited_remap"} {
		t.Run(mode, func(t *testing.T) {
			for _, boundary := range []string{"accepted", "revision", "predecessor", "new_row", "wave", "inputs", "batch", "authorized"} {
				t.Run(boundary, func(t *testing.T) {
					root, path, failed, failure := questionRetryFailure051(t, mode == "inherited_remap")
					reader := mustReader(t, path)
					expectedTarget := failure.Target
					action := map[string]any{"assignment_ref": failure.Assignment, "action": "retry_same_target"}
					schema := questionRecoverySchema051(t, path, failed)
					if mode == "inherited_remap" && schema != scopedAssignmentRecoveryResponse {
						expectedTarget = "product-manager-primary"
						action["action"], action["target_ref"] = "dispatch_target", expectedTarget
					}
					id := failed.PendingInteraction.InteractionRef
					response := map[string]any{"response_schema": schema, "action": "resolve_assignments", "assignment_actions": []any{action}}
					result, err := questionNativeCue051(t, path, id, response)
					if err != nil || result.FailureCode != nil {
						t.Fatal("retry setup", result, err)
					}
					complete := readRunState(t, path)
					step := stepByRef(&complete, "framing_questions")
					requests := questionRetryRequests051(t, path, complete)
					requestRefs, planRefs := []store.ContentRef{}, []store.ContentRef{}
					for _, input := range step.Inputs {
						switch input.ArtifactType {
						case request.ExecutorRequestSchemaV8:
							requestRefs = append(requestRefs, input.Content)
						case ParallelCallPlanArtifactV1:
							planRefs = append(planRefs, input.Content)
						}
					}
					if len(requests) != 2 || len(requestRefs) != 2 || len(planRefs) != 2 || requests[1].Target.TargetRef != expectedTarget {
						t.Fatal("retry request/plan inventory")
					}
					envelope := requests[1]
					log, err := ReadReducedRunLogV2(reader, path)
					if err != nil {
						t.Fatal(err)
					}
					accepted, cut := false, 0
					for i, entry := range log.Entries {
						if entry.Kind == "interaction_answered" && entry.Facts["interaction_id"] == id {
							accepted = true
							if boundary == "accepted" {
								cut = i + 1
								break
							}
						}
						if !accepted {
							continue
						}
						if boundary == "revision" && entry.Kind == "revision_recorded" || boundary == "wave" && entry.Kind == "wave_recorded" || boundary == "inputs" && entry.Kind == "step_inputs_recorded" && entry.StepRef != nil && *entry.StepRef == step.StepRef || boundary == "authorized" && entry.Kind == "call_authorized" {
							cut = i + 1
							break
						}
						if entry.Kind == "assignment_recorded" && len(entry.Refs) > 0 {
							if boundary == "predecessor" && entry.Refs[0] == failure.Assignment {
								cut = i + 1
								break
							}
							status := entry.Facts["assignment"].(map[string]any)["status"]
							if entry.Refs[0] == envelope.AssignmentRef && (boundary == "new_row" && status == "authorized" || boundary == "batch" && status == "running") {
								cut = i + 1
								break
							}
						}
					}
					if cut == 0 {
						t.Fatal("missing retry boundary", boundary)
					}
					prefix := bytes.Join(bytes.SplitAfter(questionAnswerLog051(t, path), []byte{'\n'})[:cut], nil)
					if err = os.WriteFile(filepath.Join(path, store.RunLogV2Name), prefix, 0600); err != nil {
						t.Fatal(err)
					}
					t.Logf("retired request=%+v plan=%+v", requestRefs[0], planRefs[0])
					questionAnswerRemove051(t, reader, requestRefs[0])
					questionAnswerRemove051(t, reader, planRefs[0])
					questionAnswerRemove051(t, reader, *reviewAuthorityPinV8(failed))
					calls := questionAttemptLaunches051(t, root)
					if boundary == "inputs" {
						for _, needed := range []store.ContentRef{requestRefs[1], planRefs[1]} {
							blob, err := reader.BlobPath(needed)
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
							if missing == nil || !bytes.Equal(prefix, questionAnswerLog051(t, path)) || questionAttemptLaunches051(t, root) != calls {
								t.Fatal("missing current retry input was guessed or dispatched")
							}
						}
					}
					result, err = (Service{}).Continue(context.Background(), path)
					if err != nil || result.FailureCode != nil {
						t.Fatalf("retry publication %s: %+v %v", boundary, result, err)
					}
					current := readRunState(t, path)
					actual := stepByRef(&current, step.StepRef)
					wantPresentation, _ := publishedStepOutput(step, semanticQuestionPresentationV1)
					gotPresentation, found := publishedStepOutput(actual, semanticQuestionPresentationV1)
					if launches := questionAttemptLaunches051(t, root); !found || gotPresentation != wantPresentation || !reflect.DeepEqual(actual.Inputs, step.Inputs) || current.PendingInteraction == nil || launches != calls+1 || !reflect.DeepEqual(current.ReviewControl, failed.ReviewControl) {
						t.Fatalf("retry changed captured replay: published=%v same_presentation=%v same_inputs=%v pending=%v launches=%d want=%d same_review=%v", found, gotPresentation == wantPresentation, reflect.DeepEqual(actual.Inputs, step.Inputs), current.PendingInteraction != nil, launches, calls+1, reflect.DeepEqual(current.ReviewControl, failed.ReviewControl))
					}
					selected := 0
					for _, row := range current.AssignmentExecution.Assignments {
						if row.AssignmentArtifactRef == envelope.AssignmentRef {
							if row.DecisionRef == nil || *row.DecisionRef != envelope.AssignmentDecisionRef || row.Status != "selected" || row.SelectedTargetRef != expectedTarget || len(row.AttemptRefs) != 1 {
								t.Fatal("retry replaced decision/target or missed selected leaf")
							}
							selected++
						}
					}
					if selected != 1 {
						t.Fatal("retry lost its current assignment")
					}
					before := questionAnswerLog051(t, path)
					if _, err = (Service{}).Continue(context.Background(), path); err != nil || !bytes.Equal(before, questionAnswerLog051(t, path)) || questionAttemptLaunches051(t, root) != calls+1 {
						t.Fatal("retry pending reopen changed state", err)
					}
				})
			}
		})
	}
}

func Test051QuestionRetryAfterRetiredRequest(t *testing.T) {
	t.Setenv("CHORUS_FIXTURE_INVALID_TASKS", "framing-question-generation-000004")
	root, path, first, failure := questionSupplyFailure051(t)
	response := map[string]any{"response_schema": questionRecoverySchema051(t, path, first), "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": failure.Assignment, "action": "retry_same_target"}}}
	result, err := questionNativeCue051(t, path, first.PendingInteraction.InteractionRef, response)
	if err != nil || result.FailureCode != nil {
		t.Fatal("first retry", result, err)
	}
	current := readRunState(t, path)
	reader := mustReader(t, path)
	log, err := ReadReducedRunLogV2(reader, path)
	if err != nil || current.PendingInteraction == nil {
		t.Fatal("second failed generation", err)
	}
	recovery := log.State.Interactions[current.PendingInteraction.InteractionRef].Recovery
	if recovery == nil || len(recovery.Failures) != 1 || recovery.Failures[0].Assignment == failure.Assignment {
		t.Fatal("current failed leaf absent")
	}
	removed := 0
	for _, input := range stepByRef(&first, "framing_questions").Inputs {
		if input.ArtifactType == request.ExecutorRequestSchemaV8 || input.ArtifactType == ParallelCallPlanArtifactV1 {
			t.Log("retired", input.ArtifactType, input.Content)
			questionAnswerRemove051(t, reader, input.Content)
			removed++
		}
	}
	if removed != 2 {
		t.Fatal("retired request/plan removal count", removed)
	}
	questionAnswerRemove051(t, reader, *reviewAuthorityPinV8(current))
	calls := questionAttemptLaunches051(t, root)
	expectedTarget := "product-manager-primary"
	response["response_schema"] = fixtureRecoveryResponseSchema(t, log.State.Interactions[current.PendingInteraction.InteractionRef])
	response["assignment_actions"] = []any{map[string]any{"assignment_ref": recovery.Failures[0].Assignment, "action": "dispatch_target", "target_ref": expectedTarget}}
	if response["response_schema"] == scopedAssignmentRecoveryResponse {
		before := questionAnswerLog051(t, path)
		result, err = questionNativeCue051(t, path, current.PendingInteraction.InteractionRef, response)
		if (err == nil && result.FailureCode == nil) || !bytes.Equal(before, questionAnswerLog051(t, path)) || questionAttemptLaunches051(t, root) != calls {
			t.Fatal("remap of the current scoped leaf did not refuse without effects", err)
		}
		expectedTarget = recovery.Failures[0].Target
		response["assignment_actions"] = []any{map[string]any{"assignment_ref": recovery.Failures[0].Assignment, "action": "retry_same_target"}}
	}
	result, err = questionNativeCue051(t, path, current.PendingInteraction.InteractionRef, response)
	if err != nil || result.FailureCode != nil {
		t.Fatal("current leaf depended on retired request", result, err)
	}
	final := readRunState(t, path)
	if _, found := publishedStepOutput(stepByRef(&final, "framing_questions"), semanticQuestionPresentationV1); !found || final.PendingInteraction == nil || questionAttemptLaunches051(t, root) != calls+1 || !reflect.DeepEqual(final.ReviewControl, first.ReviewControl) {
		t.Fatal("second retry did not reach Questions exactly once with unchanged Review pin")
	}
	last := final.AssignmentExecution.Assignments[len(final.AssignmentExecution.Assignments)-1]
	if last.Status != "selected" || last.SelectedTargetRef != expectedTarget {
		t.Fatal("second retry lost the selected target")
	}
}
