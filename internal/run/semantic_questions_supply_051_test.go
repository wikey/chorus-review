package run

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/deliberate"
)

func questionSupplyFailure051(t *testing.T) (string, string, State, ComputedRecoveryFailure) {
	t.Helper()
	t.Setenv("CHORUS_FIXTURE_INVALID_TASK", "framing-question-generation-000003")
	root, path, state := questionMCPToGeneration051(t, "aria")
	if state.PendingInteraction == nil {
		t.Fatal("missing captured Questions failure")
	}
	log, e := ReadReducedRunLogV2(mustReader(t, path), path)
	if e != nil {
		t.Fatal(e)
	}
	interaction := log.State.Interactions[state.PendingInteraction.InteractionRef]
	if interaction.Recovery == nil || len(interaction.Recovery.Failures) != 1 {
		t.Fatal("missing singleton failure")
	}
	assert072RecoveryDisplay(t, path)
	return root, path, state, interaction.Recovery.Failures[0]
}

func questionSupplyBody051() []byte {
	return []byte(`{"questions":[{"question_ref":"supplied-q","text":"Which bounded outcome should Counsel consider?","premise":"The captured findings remain advisory.","asking_now_reason":"The operator can qualify the intended correction before Counsel.","finding_refs":[],"support_refs":[],"offered_outcomes":[],"role_positions":[],"dependencies":[]}]}`)
}

func questionRecoverySchema051(t *testing.T, path string, state State) string {
	t.Helper()
	log, err := ReadReducedRunLogV2(mustReader(t, path), path)
	if err != nil || log.FirstUnreadable != nil || state.PendingInteraction == nil {
		t.Fatalf("unreadable Questions recovery: %v %+v", err, log.FirstUnreadable)
	}
	return fixtureRecoveryResponseSchema(t, log.State.Interactions[state.PendingInteraction.InteractionRef])
}

func questionSupplyResponse051(t *testing.T, root, schema string, failure ComputedRecoveryFailure, body []byte) map[string]any {
	t.Helper()
	file := filepath.Join(root, "supplied-questions.json")
	if e := os.WriteFile(file, body, 0600); e != nil {
		t.Fatal(e)
	}
	sum := sha256.Sum256(body)
	return map[string]any{"response_schema": schema, "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": failure.Assignment, "action": "operator_supply_response", "response_path": file, "response_sha256": hex.EncodeToString(sum[:]), "preparation": "manual"}}}
}

func Test051QuestionSupplyNative(t *testing.T) {
	root, path, state, failure := questionSupplyFailure051(t)
	calls := questionAnswerCalls051(t, path)
	response := questionSupplyResponse051(t, root, questionRecoverySchema051(t, path, state), failure, questionSupplyBody051())
	questionAnswerRemove051(t, mustReader(t, path), *reviewAuthorityPinV8(state))
	result, err := questionNativeCue051(t, path, state.PendingInteraction.InteractionRef, response)
	if err != nil {
		t.Fatalf("captured Questions supply: %+v %v", result, err)
	}
	final := readRunState(t, path)
	step := stepByRef(&final, "framing_questions")
	ref, found := publishedStepOutput(step, semanticQuestionPresentationV1)
	if !found || final.PendingInteraction == nil {
		t.Fatalf("supply did not reach semantic presentation: %+v", result)
	}
	presentation, err := readJSON[semanticQuestionPresentationWireV1](mustReader(t, path), ref)
	if err != nil {
		t.Fatal(err)
	}
	value, err := readJSON[deliberate.SemanticQuestionsV1](mustReader(t, path), presentation.QuestionnaireRef)
	if err != nil || len(value.Questions) != 1 || value.Questions[0].QuestionRef != "supplied-q" {
		t.Fatal("supplied result changed", err)
	}
	if questionAnswerCalls051(t, path) != calls {
		t.Fatal("supply dispatched inference")
	}
	if reviewAuthorityPinV8(final) == nil || *reviewAuthorityPinV8(final) != *reviewAuthorityPinV8(state) {
		t.Fatal("supply rewrote Review approval")
	}
	selected := 0
	for _, row := range final.AssignmentExecution.Assignments {
		if row.OperatorResponseRef == nil {
			continue
		}
		selected++
		wire, err := readJSON[OperatorStageResponseV1](mustReader(t, path), *row.OperatorResponseRef)
		if err != nil {
			t.Fatal(err)
		}
		if wire.StageSummary.ItemCount != 1 || wire.AssignmentRef != row.AssignmentArtifactRef || len(wire.SourceAttemptRefs) != 1 || wire.AdmissionFactRef == nil {
			t.Fatalf("supply count/provenance: %+v", wire)
		}
		source, err := readJSON[inferenceAttemptWire](mustReader(t, path), wire.SourceAttemptRefs[0])
		if err != nil || source.AssignmentRef != failure.Assignment || source.TargetRef != failure.Target {
			t.Fatal("supply lost failed call attribution", err)
		}
		exact, err := mustReader(t, path).ReadBlob(wire.ExactResponseRef)
		if err != nil || !bytes.Equal(exact, questionSupplyBody051()) {
			t.Fatal("exact supply lost", err)
		}
	}
	if selected != 1 {
		t.Fatalf("selected operator rows=%d", selected)
	}
	if err = os.Remove(filepath.Join(root, "supplied-questions.json")); err != nil {
		t.Fatal(err)
	}
	before := questionAnswerLog051(t, path)
	if _, err = (Service{}).Continue(context.Background(), path); err != nil || !bytes.Equal(before, questionAnswerLog051(t, path)) || questionAnswerCalls051(t, path) != calls {
		t.Fatal("supplied presentation reread operator file or dispatched", err)
	}
}

func Test051QuestionSupplyRefusals(t *testing.T) {
	root, path, state, failure := questionSupplyFailure051(t)
	schema := questionRecoverySchema051(t, path, state)
	before := questionAnswerLog051(t, path)
	snapshot, _ := json.Marshal(state)
	calls := questionAnswerCalls051(t, path)
	for _, name := range []string{"digest", "schema", "support", "finding", "role", "self_dependency", "stale_interaction", "foreign_assignment", "directory", "missing_request"} {
		t.Run(name, func(t *testing.T) {
			body := questionSupplyBody051()
			switch name {
			case "schema":
				body = []byte(`{"questions":null}`)
			case "support":
				body = bytes.Replace(body, []byte(`"support_refs":[]`), []byte(`"support_refs":["never-presented"]`), 1)
			case "finding":
				body = bytes.Replace(body, []byte(`"finding_refs":[]`), []byte(`"finding_refs":["never-presented"]`), 1)
			case "role":
				body = bytes.Replace(body, []byte(`"role_positions":[]`), []byte(`"role_positions":[{"role_ref":"foreign","ballot_refs":[],"position":"Recorded position.","qualifications":[]}]`), 1)
			case "self_dependency":
				body = bytes.Replace(body, []byte(`"dependencies":[]`), []byte(`"dependencies":[{"question_ref":"supplied-q","condition":"Self dependency."}]`), 1)
			}
			response := questionSupplyResponse051(t, root, schema, failure, body)
			action := response["assignment_actions"].([]any)[0].(map[string]any)
			id := state.PendingInteraction.InteractionRef
			switch name {
			case "digest":
				action["response_sha256"] = strings.Repeat("0", 64)
			case "stale_interaction":
				id += "-stale"
			case "foreign_assignment":
				action["assignment_ref"] = state.AssignmentExecution.Assignments[0].AssignmentArtifactRef
			case "directory":
				action["response_path"] = root
			case "missing_request":
				for _, row := range state.AssignmentExecution.Assignments {
					if row.AssignmentArtifactRef == failure.Assignment {
						attempt, err := readJSON[inferenceAttemptWire](mustReader(t, path), row.AttemptRefs[len(row.AttemptRefs)-1])
						if err != nil {
							t.Fatal(err)
						}
						questionAnswerRemove051(t, mustReader(t, path), attempt.RequestRef)
					}
				}
			}
			result, err := questionNativeCue051(t, path, id, response)
			if err == nil && result.FailureCode == nil {
				t.Fatalf("invalid supply accepted: %+v", result)
			}
			after, _ := json.Marshal(readRunState(t, path))
			if !bytes.Equal(before, questionAnswerLog051(t, path)) || !bytes.Equal(snapshot, after) || questionAnswerCalls051(t, path) != calls {
				t.Fatal("refusal changed committed state or dispatch")
			}
		})
	}
	response := questionSupplyResponse051(t, root, schema, failure, questionSupplyBody051())
	result, err := questionNativeCue051(t, path, state.PendingInteraction.InteractionRef, response)
	if err != nil || result.FailureCode != nil {
		t.Fatalf("valid supply after refusals: %+v %v", result, err)
	}
	final := readRunState(t, path)
	if _, found := publishedStepOutput(stepByRef(&final, "framing_questions"), semanticQuestionPresentationV1); !found {
		t.Fatal("valid supply did not publish")
	}
}

func Test051QuestionSupplyEmptyAndStop(t *testing.T) {
	for _, mode := range []string{"empty", "stop"} {
		t.Run(mode, func(t *testing.T) {
			root, path, state, failure := questionSupplyFailure051(t)
			calls := questionAnswerCalls051(t, path)
			schema := questionRecoverySchema051(t, path, state)
			response := questionSupplyResponse051(t, root, schema, failure, []byte(`{"questions":[]}`))
			if mode == "stop" {
				response = map[string]any{"response_schema": schema, "action": "stop"}
			}
			result, err := questionNativeCue051(t, path, state.PendingInteraction.InteractionRef, response)
			if err != nil || result.FailureCode != nil {
				t.Fatalf("%s: %+v %v", mode, result, err)
			}
			final := readRunState(t, path)
			step := stepByRef(&final, "framing_questions")
			// One-invocation boundary semantics: an accepted empty supply
			// leaves no Questions interaction, so the Cue completes Counsel
			// and lands on the portfolio boundary in the same invocation.
			// Stop still fails the run before Counsel.
			wantCalls, wantPending := calls+1, true
			if mode == "stop" {
				wantCalls, wantPending = calls, false
			} else if schema == scopedAssignmentRecoveryResponse {
				wantCalls = calls
			}
			if questionAnswerCalls051(t, path) != wantCalls || (final.PendingInteraction != nil) != wantPending {
				t.Fatal("empty/Stop dispatched outside the one Counsel handoff")
			}
			if mode == "stop" {
				if final.Run.Status != "failed" || step.Status != "failed" || stepByRef(&final, "framing_counsel") != nil {
					t.Fatal("recovery Stop must fail before Counsel")
				}
				before := questionAnswerLog051(t, path)
				if _, err = (Service{}).Continue(context.Background(), path); err != nil || !bytes.Equal(before, questionAnswerLog051(t, path)) {
					t.Fatal("terminal Stop reopen changed log", err)
				}
			} else {
				counsel := stepByRef(&final, "framing_counsel")
				if schema == scopedAssignmentRecoveryResponse {
					assertQuestionCounselOnward051(t, path, final)
					log, err := ReadReducedRunLogV2(mustReader(t, path), path)
					if err != nil || log.FirstUnreadable != nil {
						t.Fatal("unreadable empty supply log", err)
					}
					for _, entry := range log.Entries {
						if entry.Kind == "interaction_requested" && entry.StepRef != nil && *entry.StepRef == "framing_questions" && entry.Facts["presentation"] == "framing_questions" {
							t.Fatal("empty supply opened the nonempty Questions answer surface")
						}
					}
				} else if step.Status != "completed" || counsel == nil || counsel.Status != "completed" || len(counsel.Attempts) == 0 {
					t.Fatal("empty supply did not hand off without answers")
				}
				ref, found := publishedStepOutput(step, semanticQuestionPresentationV1)
				if !found {
					t.Fatal("empty presentation absent")
				}
				presentation, err := readJSON[semanticQuestionPresentationWireV1](mustReader(t, path), ref)
				if err != nil || len(presentation.PresentedQuestionRefs) != 0 {
					t.Fatal("empty supply presentation changed", err)
				}
			}
		})
	}
}

func Test051ScopedQuestionAnswersRequireCounselConsent(t *testing.T) {
	root, path, state, failure := questionSupplyFailure051(t)
	schema := questionRecoverySchema051(t, path, state)
	if schema != scopedAssignmentRecoveryResponse {
		t.Skip("requires the scoped Questions recovery path")
	}
	launches := questionAttemptLaunches051(t, root)
	result, err := questionNativeCue051(t, path, state.PendingInteraction.InteractionRef, questionSupplyResponse051(t, root, schema, failure, questionSupplyBody051()))
	if err != nil || result.FailureCode != nil || questionAttemptLaunches051(t, root) != launches {
		t.Fatal("nonempty supply did not present Questions without a launch", err)
	}
	brief := questionAnswerBrief051(t, path)
	const text = "Keep the bounded correction and independently verify the retained evidence."
	result, err = questionNativeCue051(t, path, brief.InteractionRef, questionAnswerResponse051(brief, text))
	if err != nil || result.FailureCode != nil || questionAttemptLaunches051(t, root) != launches {
		t.Fatal("admitted text answer started Counsel without consent", err)
	}
	_, packet := questionAnswerPacket051(t, path)
	if len(packet.Answers) != 1 || packet.Answers[0].Text != text || packet.QuestionnaireRef != brief.Facts.QuestionnaireRef {
		t.Fatal("admitted Questions packet lost its exact submitted text or context")
	}
	assertQuestionCounselOnward051(t, path, readRunState(t, path))
	before := questionAnswerLog051(t, path)
	if _, err = (Service{}).Continue(t.Context(), path); err != nil || !bytes.Equal(before, questionAnswerLog051(t, path)) || questionAttemptLaunches051(t, root) != launches {
		t.Fatal("reopened Counsel frontier changed the onward offer or started a call", err)
	}
}

func assertQuestionCounselOnward051(t *testing.T, path string, state State) {
	t.Helper()
	questions := stepByRef(&state, "framing_questions")
	counsel := stepByRef(&state, "framing_counsel")
	log, err := ReadReducedRunLogV2(mustReader(t, path), path)
	if err != nil || log.FirstUnreadable != nil || state.PendingInteraction == nil || questions == nil || questions.Status != "completed" || counsel == nil || len(counsel.Attempts) != 0 {
		t.Fatalf("Questions did not close before the unentered Counsel frontier: %v", err)
	}
	offer := log.State.Interactions[state.PendingInteraction.InteractionRef]
	if !offer.Open || offer.Answer != nil || offer.Onward == nil || offer.Onward.Scope.Step != "framing_counsel" || len(offer.Onward.Scope.Members) != 1 {
		t.Fatal("empty Questions did not disclose its separate exact Counsel onward choice")
	}
}

func Test051QuestionTypedItemCount(t *testing.T) {
	for _, n := range []int{0, 1, 3} {
		if got := stageItemCount(deliberate.SemanticQuestionsV1{Questions: make([]deliberate.SemanticQuestion, n)}); got != n {
			t.Errorf("Questions count=%d want%d", got, n)
		}
	}
}
