package run

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/wikey/chorus-review/internal/request"
)

func questionRetryFailure051(t *testing.T, inherited bool) (string, string, State, ComputedRecoveryFailure) {
	t.Helper()
	if !inherited {
		return questionSupplyFailure051(t)
	}
	t.Setenv("CHORUS_FIXTURE_INVALID_TASK", "framing-question-generation-000004")
	root, path, state := questionMCPToGeneration051(t, "aria", func(path string, state State) {
		cutReviewCompletionLog(t, path, "artifact_published", "review", "chorus-review.normalized-findings.v1")
		walkRetainedReviewSurface(t, path)
		state = readRunState(t, path)
		response := map[string]any{"response_schema": ReviewControlResponseV2, "action": "adjust_roles", "role_actions": []any{map[string]any{"role_id": "generalist", "action": "dispatch_target", "target_ref": "radical-pragmatist-primary"}}}
		result, err := questionNativeCue051(t, path, state.PendingInteraction.InteractionRef, response)
		if err != nil || result.FailureCode != nil {
			t.Fatalf("Review A to B: %+v %v", result, err)
		}
	})
	if state.PendingInteraction == nil {
		t.Fatal("inherited Questions failure absent")
	}
	log, err := ReadReducedRunLogV2(mustReader(t, path), path)
	if err != nil {
		t.Fatal(err)
	}
	interaction := log.State.Interactions[state.PendingInteraction.InteractionRef]
	if interaction.Recovery == nil || len(interaction.Recovery.Failures) != 1 {
		t.Fatal("inherited singleton recovery absent")
	}
	return root, path, state, interaction.Recovery.Failures[0]
}

func questionRetryRequests051(t *testing.T, path string, state State) []request.ExecutorRequestV8 {
	t.Helper()
	requests := []request.ExecutorRequestV8{}
	for _, input := range stepByRef(&state, "framing_questions").Inputs {
		if input.ArtifactType != request.ExecutorRequestSchemaV8 {
			continue
		}
		raw, err := mustReader(t, path).ReadBlob(input.Content)
		if err != nil {
			t.Fatal(err)
		}
		value, err := request.DecodeCapturedExecutorRequestV8(raw)
		if err != nil {
			t.Fatal(err)
		}
		requests = append(requests, value)
	}
	return requests
}

func questionRetryCue051(t *testing.T, ctx context.Context, path, id string, response any) (SingResult, error) {
	t.Helper()
	data, err := json.Marshal(map[string]any{"cue_schema": "chorus-review.cue-response.v2", "interaction_ref": id, "response": response})
	if err != nil {
		t.Fatal(err)
	}
	answer := filepath.Join(t.TempDir(), "retry.json")
	if err = os.WriteFile(answer, data, 0600); err != nil {
		t.Fatal(err)
	}
	return (Service{}).Cue(ctx, CueInput{RunPath: path, AnswerPath: answer})
}

func Test051QuestionRetryNative(t *testing.T) {
	for _, mode := range []string{"same_target", "remap", "inherited_remap", "cancelled_accepted"} {
		t.Run(mode, func(t *testing.T) {
			root, path, state, failure := questionRetryFailure051(t, mode == "inherited_remap")
			calls := questionAnswerCalls051(t, path)
			original := questionRetryRequests051(t, path, state)
			if len(original) != 1 {
				t.Fatal("initial request count")
			}
			expectedReview := "generalist-primary"
			if mode == "inherited_remap" {
				expectedReview = "radical-pragmatist-primary"
			}
			approval, err := readReviewAuthorityV8(mustReader(t, path), state)
			if err != nil || len(approval.FrozenRoster) != 1 || approval.FrozenRoster[0].DownstreamTargetRef != expectedReview || original[0].Target.TargetRef != expectedReview || failure.Target != expectedReview {
				t.Fatalf("Questions missed approved inherited target: %+v %v", approval, err)
			}
			expectedTarget := expectedReview
			action := map[string]any{"assignment_ref": failure.Assignment, "action": "retry_same_target"}
			if mode == "remap" || mode == "inherited_remap" {
				expectedTarget = "product-manager-primary"
				action["action"] = "dispatch_target"
				action["target_ref"] = expectedTarget
			}
			schema := questionRecoverySchema051(t, path, state)
			response := map[string]any{"response_schema": schema, "action": "resolve_assignments", "assignment_actions": []any{action}}
			if schema == scopedAssignmentRecoveryResponse && (mode == "remap" || mode == "inherited_remap") {
				before := questionAnswerLog051(t, path)
				result, err := questionRetryCue051(t, t.Context(), path, state.PendingInteraction.InteractionRef, response)
				if (err == nil && result.FailureCode == nil) || !bytes.Equal(before, questionAnswerLog051(t, path)) || questionAnswerCalls051(t, path) != calls {
					t.Fatal("scoped Questions remap did not refuse without effects", err)
				}
				return
			}
			questionAnswerRemove051(t, mustReader(t, path), *reviewAuthorityPinV8(state))
			for _, rel := range []string{"input", "config-home", "review-bundle.yaml"} {
				if err = os.RemoveAll(filepath.Join(root, rel)); err != nil {
					t.Fatal(err)
				}
			}
			ctx := context.Background()
			var cancelledPrefix AdmittedRunLogV2
			var cancelledLaunches int
			if mode == "cancelled_accepted" && schema == scopedAssignmentRecoveryResponse {
				var err error
				cancelledPrefix, err = ReadReducedRunLogV2(mustReader(t, path), path)
				if err != nil || cancelledPrefix.FirstUnreadable != nil {
					t.Fatal("unreadable pre-cancellation prefix", err)
				}
				cancelledLaunches = questionAttemptLaunches051(t, root)
			}
			if mode == "cancelled_accepted" {
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			result, err := questionRetryCue051(t, ctx, path, state.PendingInteraction.InteractionRef, response)
			if err != nil || result.FailureCode != nil {
				t.Fatalf("captured Questions retry: %+v %v", result, err)
			}
			if mode == "cancelled_accepted" {
				if !result.Interrupted || questionAnswerCalls051(t, path) != calls {
					t.Fatal("cancelled Cue started a call")
				}
				accepted := readRunState(t, path)
				if accepted.PendingInteraction != nil {
					t.Fatal("cancelled Cue reopened an already accepted answer")
				}
				if schema == scopedAssignmentRecoveryResponse {
					log, err := ReadReducedRunLogV2(mustReader(t, path), path)
					binding := log.State.Interactions[state.PendingInteraction.InteractionRef]
					if err != nil || log.FirstUnreadable != nil || binding.Open || binding.Answer == nil || binding.Capture == nil || binding.ScopedRetry == nil || binding.AnsweredSequence == 0 {
						t.Fatal("cancelled scoped Cue lost the answer or its prepared retry", err)
					}
					if len(questionRetryRequests051(t, path, accepted)) != 1 || questionAttemptLaunches051(t, root) != cancelledLaunches {
						t.Fatal("cancelled scoped Cue published a request or launched before restoring its accepted effects")
					}
					for _, effect := range log.Entries[len(cancelledPrefix.Entries):] {
						if effect.Kind == "attempt_scope_observed" || effect.Kind == "attempt_started" {
							t.Fatal("cancelled scoped Cue entered cleanup observation or launch")
						}
					}
				} else if len(questionRetryRequests051(t, path, accepted)) != 2 {
					t.Fatal("cancelled Cue lost accepted retry operands")
				}
				result, err = (Service{}).Continue(context.Background(), path)
				if err != nil {
					t.Fatalf("accepted-unstarted retry: %+v %v", result, err)
				}
			}
			final := readRunState(t, path)
			if _, found := publishedStepOutput(stepByRef(&final, "framing_questions"), semanticQuestionPresentationV1); !found || final.PendingInteraction == nil {
				t.Fatalf("retry did not publish Questions: %+v", result)
			}
			if questionAnswerCalls051(t, path) != calls+1 {
				t.Fatal("retry did not make exactly one fresh call")
			}
			if reviewAuthorityPinV8(final) == nil || *reviewAuthorityPinV8(final) != *reviewAuthorityPinV8(state) {
				t.Fatal("Questions remap changed Review approval")
			}
			requests := questionRetryRequests051(t, path, final)
			if len(requests) != 2 {
				t.Fatal("retry request inventory")
			}
			a, b := requests[0], requests[1]
			if b.Target.TargetRef != expectedTarget || b.FreshInvocation == nil || b.FreshInvocation.CacheRead || b.AssignmentRef == a.AssignmentRef || b.AssignmentDecisionRef == a.AssignmentDecisionRef {
				t.Fatal("new retry identity/target/freshness lost")
			}
			if b.RequestSuffixParts[0].PartRef == a.RequestSuffixParts[0].PartRef || !bytes.Equal(b.RequestSuffixParts[0].Content, a.RequestSuffixParts[0].Content) || !reflect.DeepEqual(b.RequestSuffixParts[1:], a.RequestSuffixParts[1:]) || !reflect.DeepEqual(b.ReusablePrefixParts, a.ReusablePrefixParts) || !reflect.DeepEqual(b.ResponseContract, a.ResponseContract) {
				t.Fatal("retry changed captured task/schema/instructions/sources rather than suffix0 identity")
			}
			attempts := 0
			for _, ref := range stepByRef(&final, "framing_questions").Attempts {
				if ref.ArtifactType == "chorus-review.inference-attempt.v2" {
					attempts++
				}
			}
			if attempts != 2 {
				t.Fatalf("Questions inference attempts=%d want2", attempts)
			}
			before := questionAnswerLog051(t, path)
			if _, err = (Service{}).Continue(context.Background(), path); err != nil || !bytes.Equal(before, questionAnswerLog051(t, path)) || questionAnswerCalls051(t, path) != calls+1 {
				t.Fatal("retried presentation reopen dispatched or mutated", err)
			}
		})
	}
}

func Test051QuestionRetryRefusals(t *testing.T) {
	_, path, state, failure := questionSupplyFailure051(t)
	schema := questionRecoverySchema051(t, path, state)
	before := questionAnswerLog051(t, path)
	snapshot, _ := json.Marshal(state)
	calls := questionAnswerCalls051(t, path)
	for _, mode := range []string{"foreign_target", "same_remap", "foreign_assignment", "duplicate_action", "supply_fields", "stale_interaction"} {
		t.Run(mode, func(t *testing.T) {
			action := map[string]any{"assignment_ref": failure.Assignment, "action": "retry_same_target"}
			id := state.PendingInteraction.InteractionRef
			switch mode {
			case "foreign_target":
				action["action"] = "dispatch_target"
				action["target_ref"] = "foreign"
			case "same_remap":
				action["action"] = "dispatch_target"
				action["target_ref"] = failure.Target
			case "foreign_assignment":
				action["assignment_ref"] = state.AssignmentExecution.Assignments[0].AssignmentArtifactRef
			case "supply_fields":
				action["response_path"] = "/not-a-retry-operand"
			case "stale_interaction":
				id += "-stale"
			}
			actions := []any{action}
			if mode == "duplicate_action" {
				actions = append(actions, action)
			}
			response := map[string]any{"response_schema": schema, "action": "resolve_assignments", "assignment_actions": actions}
			result, err := questionNativeCue051(t, path, id, response)
			if err == nil && result.FailureCode == nil {
				t.Fatalf("invalid retry accepted: %+v", result)
			}
			after, _ := json.Marshal(readRunState(t, path))
			if !bytes.Equal(before, questionAnswerLog051(t, path)) || !bytes.Equal(snapshot, after) || questionAnswerCalls051(t, path) != calls {
				t.Fatal("invalid retry changed committed state/dispatch")
			}
		})
	}
}
