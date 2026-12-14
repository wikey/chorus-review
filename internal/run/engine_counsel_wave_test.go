package run

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

func TestCounselWavePublicMixturesAndAcceptedTail(t *testing.T) {
	for _, scenario := range []string{"retry-supply", "retarget-supply", "all-supply", "all-supply-accepted-cut"} {
		t.Run(scenario, func(t *testing.T) {
			noop := func(*testing.T, string, string, string, State, semanticQuestionBriefV1) {}
			counter := filepath.Join(t.TempDir(), "mixture-launches")
			t.Setenv("CHORUS_FIXTURE_COUNT_FILE", counter)
			// The one-invocation seed dispatches Counsel inside the answers cue,
			// so the two failed members are planted before the seed.
			t.Setenv("CHORUS_FIXTURE_INVALID_TASKS", "framing-counsel-000008,framing-counsel-000009")
			after := func(t *testing.T, root, installed, path string, prior State, _ semanticQuestionBriefV1) {
				state := readRunState(t, path)
				reader := mustReader(t, path)
				log, err := ReadReducedRunLogV2(reader, path)
				if err != nil || log.FirstUnreadable != nil || state.PendingInteraction == nil {
					t.Fatal("native mixture recovery", err)
				}
				interaction := state.PendingInteraction.InteractionRef
				failures := log.State.Interactions[interaction].Recovery
				if failures == nil || len(failures.Failures) != 2 {
					t.Fatal("native mixture lacks exact two failures")
				}
				var exact []byte
				for _, row := range state.AssignmentExecution.Assignments {
					if row.Status != "selected" || row.SelectedValueRef == nil || len(row.AttemptRefs) == 0 {
						continue
					}
					owner, err := readJSON[AssignmentV1](reader, row.AssignmentArtifactRef)
					if err != nil {
						t.Fatal(err)
					}
					if owner.StepRef != "framing_counsel" {
						continue
					}
					attempt, err := readJSON[inferenceAttemptWire](reader, row.AttemptRefs[len(row.AttemptRefs)-1])
					if err != nil || attempt.AdmissionFactRef == nil {
						t.Fatal("admitted peer", err)
					}
					admission, err := readJSON[ModelCallAdmissionV1](reader, *attempt.AdmissionFactRef)
					if err != nil || admission.DesignatedContentRef == nil {
						t.Fatal("exact peer response", err)
					}
					exact, err = reader.ReadBlob(*admission.DesignatedContentRef)
					if err != nil {
						t.Fatal(err)
					}
					break
				}
				if len(exact) == 0 {
					t.Fatal("native mixture lacks a preserved admitted peer")
				}
				file := filepath.Join(root, "mixture-counsel.json")
				if err := os.WriteFile(file, exact, 0600); err != nil {
					t.Fatal(err)
				}
				sum := sha256.Sum256(exact)
				supply := func(ref store.ContentRef, digest string) map[string]any {
					return map[string]any{"assignment_ref": ref, "action": "operator_supply_response", "response_path": file, "response_sha256": digest, "preparation": "manual"}
				}
				actions := []any{supply(failures.Failures[0].Assignment, hex.EncodeToString(sum[:])), supply(failures.Failures[1].Assignment, hex.EncodeToString(sum[:]))}
				calls := 0
				if scenario == "retry-supply" || scenario == "retarget-supply" {
					first := map[string]any{"assignment_ref": failures.Failures[0].Assignment, "action": "retry_same_target"}
					if scenario == "retarget-supply" {
						target := ""
						for _, candidate := range failures.Failures[0].CompatibleTargets {
							if candidate != failures.Failures[0].Target {
								target = candidate
								break
							}
						}
						if target == "" {
							t.Fatal("native mixture lacks distinct advertised target")
						}
						first["action"], first["target_ref"] = "dispatch_target", target
					}
					actions[0], calls = first, 1
				}
				response := func(items []any) map[string]any {
					return map[string]any{"response_schema": "chorus-review.assignment-recovery-response.v1", "action": "resolve_assignments", "assignment_actions": items}
				}
				before := waveManagedSnapshot(t, path)
				launchesBefore, err := os.ReadFile(counter)
				if err != nil || bytes.Count(launchesBefore, []byte{'\n'}) < 3 {
					t.Fatal("native mixture launch witness", err)
				}
				bad := []any{actions[0], supply(failures.Failures[1].Assignment, hex.EncodeToString(make([]byte, 32)))}
				if _, err := submitReviewCue(t, path, interaction, response(bad)); err == nil {
					t.Fatal("late invalid Counsel supply admitted whole answer")
				}
				if !reflect.DeepEqual(before, waveManagedSnapshot(t, path)) {
					t.Fatal("late invalid Counsel supply changed managed operands")
				}
				launchesAfter, err := os.ReadFile(counter)
				if err != nil || !bytes.Equal(launchesBefore, launchesAfter) {
					t.Fatal("late invalid Counsel supply launched work", err)
				}
				answer := writeStructuredCue(t, root, "counsel-mixture.yaml", interaction, response(actions))
				t.Setenv("CHORUS_FIXTURE_INVALID_TASKS", "")
				ctx := context.Background()
				if scenario == "all-supply-accepted-cut" {
					cancelled, cancel := context.WithCancel(ctx)
					cancel()
					ctx = cancelled
				}
				if result, err := (Service{}).Cue(ctx, CueInput{RunPath: path, AnswerPath: answer}); err != nil || result.Outcome == "failed" {
					t.Fatalf("native Counsel mixture: %+v %v", result, err)
				}
				if scenario == "all-supply-accepted-cut" {
					captured, err := ReadReducedRunLogV2(reader, path)
					if err != nil || captured.FirstUnreadable != nil {
						t.Fatal(err)
					}
					wire, err := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
					if err != nil {
						t.Fatal(err)
					}
					boundary := 0
					for index, entry := range captured.Entries {
						if entry.Kind == "interaction_answered" && entry.Facts["interaction_id"] == interaction {
							boundary = index + 1
						}
					}
					if boundary == 0 {
						t.Fatal("all-supply lacked actual accepted answer")
					}
					// Synthetic legal-log cut of a genuine current accepted publication.
					if err := os.WriteFile(filepath.Join(path, store.RunLogV2Name), bytes.Join(bytes.SplitAfter(wire, []byte{'\n'})[:boundary], nil), 0600); err != nil {
						t.Fatal(err)
					}
					if err := os.Remove(answer); err != nil {
						t.Fatal(err)
					}
					if err := os.Remove(file); err != nil {
						t.Fatal(err)
					}
					if _, err := (Service{}).Continue(context.Background(), path); err != nil {
						t.Fatal("accepted Counsel tail reopened cue/supply", err)
					}
				}
				final, err := ReadReducedRunLogV2(reader, path)
				if err != nil || final.FirstUnreadable != nil {
					t.Fatal(err)
				}
				if final.State.Interactions[interaction].Answer == nil {
					t.Fatal("mixture lost admitted answer")
				}
				starts, settlements := 0, 0
				for _, entry := range final.Entries {
					if entry.StepRef == nil || *entry.StepRef != "framing_counsel" {
						continue
					}
					if entry.Kind == "attempt_started" {
						starts++
					}
					if entry.Kind == "wave_settled" {
						settlements++
					}
				}
				if starts != 3+calls || settlements != 1+calls {
					t.Fatalf("supplied member launched or actual wave resettled: starts=%d settled=%d", starts, settlements)
				}
				current := stateFromReducedRunLogV2(final.State)
				step := stepByRef(&current, "framing_counsel")
				accepted := final.State.Interactions[interaction]
				if accepted.Open || accepted.Answer == nil || accepted.Capture == nil || len(accepted.Supplies) != 2-calls {
					t.Fatal("whole Counsel answer lost actual admitted capture/supply indexes")
				}
				callMembers := []store.ContentRef{}
				for index, failure := range failures.Failures {
					original := current.AssignmentExecution.Assignments[failure.AssignmentIndex]
					if original.Status != "superseded" || original.SupersededBy == nil {
						t.Fatal("Counsel mixture lost original supersession")
					}
					var descendant AssignmentState
					for _, row := range current.AssignmentExecution.Assignments {
						if row.AssignmentRef == *original.SupersededBy {
							descendant = row
						}
					}
					if descendant.Status != "selected" || descendant.DecisionRef == nil {
						t.Fatal("Counsel descendant not current selected")
					}
					owner, err := readJSON[AssignmentV1](reader, descendant.AssignmentArtifactRef)
					if err != nil {
						t.Fatal(err)
					}
					old, err := readJSON[AssignmentV1](reader, failure.Assignment)
					if err != nil {
						t.Fatal(err)
					}
					decision, err := readJSON[AssignmentDecisionV1](reader, *descendant.DecisionRef)
					if err != nil {
						t.Fatal(err)
					}
					if owner.PredecessorAssignmentRef == nil || *owner.PredecessorAssignmentRef != old.AssignmentRef || owner.AttemptNumber != old.AttemptNumber+1 || decision.PredecessorAssignmentRef == nil || *decision.PredecessorAssignmentRef != failure.Assignment || decision.AnswerRef == nil || *decision.AnswerRef != *accepted.Answer || decision.OperatorInputRef == nil || *decision.OperatorInputRef != *accepted.Answer || decision.AssignmentRef != descendant.AssignmentArtifactRef {
						t.Fatal("Counsel mixture lost actual owner/decision/answer/predecessor joins")
					}
					if calls == 0 || index == 1 {
						if descendant.OperatorResponseRef == nil || len(descendant.AttemptRefs) != 0 {
							t.Fatal("Counsel supply acquired a provider attempt")
						}
						response, err := readJSON[OperatorStageResponseV1](reader, *descendant.OperatorResponseRef)
						if err != nil || response.AdmissionFactRef == nil || response.AnswerRef != *accepted.Answer || response.InteractionRef != interaction {
							t.Fatal("Counsel operator response lost actual answer", err)
						}
						fact, err := readJSON[ModelCallAdmissionV1](reader, *response.AdmissionFactRef)
						if err != nil || fact.Authorship != "operator" || fact.GenerationStatus != "not_observed" {
							t.Fatal("Counsel supply acquired provider attribution", err)
						}
						stored, err := reader.ReadBlob(response.ExactResponseRef)
						if err != nil || !bytes.Equal(stored, exact) {
							t.Fatal("exact Counsel supply bytes changed", err)
						}
						for _, row := range current.AssignmentExecution.Waves {
							wave, err := readJSON[AssignmentWaveV1](reader, row.ArtifactRef)
							if err != nil || slices.Contains(wave.AssignmentRefs, descendant.AssignmentArtifactRef) {
								t.Fatal("Counsel supply belongs to inference wave", err)
							}
						}
					} else {
						callMembers = append(callMembers, descendant.AssignmentArtifactRef)
						if descendant.OperatorResponseRef != nil || len(descendant.AttemptRefs) != 1 {
							t.Fatal("Counsel retry was not one ordinary inference invocation")
						}
						request, _, _, err := readCapturedFramingRequestV8(reader, descendant.AssignmentArtifactRef, step.Inputs)
						if err != nil {
							t.Fatal(err)
						}
						priorRequest, _, _, err := readCapturedFramingRequestV8(reader, failure.Assignment, step.Inputs)
						if err != nil {
							t.Fatal(err)
						}
						chosen := failure.Target
						if scenario == "retarget-supply" {
							chosen = actions[0].(map[string]any)["target_ref"].(string)
						}
						if owner.TaskRef == old.TaskRef || request.FreshInvocation == nil || request.FreshInvocation.CacheRead || request.AssignmentDecisionRef != *descendant.DecisionRef || request.AssignmentRef != descendant.AssignmentArtifactRef || !reflect.DeepEqual(request.ResponseContract, priorRequest.ResponseContract) || !bytes.Equal(request.RequestSuffixParts[1].Content, priorRequest.RequestSuffixParts[1].Content) || request.Target.TargetRef != chosen || decision.SelectedTargetRef != chosen || descendant.SelectedTargetRef != chosen {
							t.Fatal("Counsel retry changed task/contract meaning or current selected target")
						}
					}
				}
				waveCount := 0
				for _, input := range step.Inputs {
					if input.ArtifactType != AssignmentWaveArtifactV1 {
						continue
					}
					waveCount++
					if input.Content == failures.Wave {
						continue
					}
					wave, err := readJSON[AssignmentWaveV1](reader, input.Content)
					if err != nil || wave.InteractionRef == nil || *wave.InteractionRef != interaction || !reflect.DeepEqual(wave.AssignmentRefs, callMembers) {
						t.Fatal("Counsel retry did not use one calls-only recovery wave", err)
					}
				}
				if waveCount != 1+calls {
					t.Fatalf("Counsel supply invented an inference wave: %d", waveCount)
				}
				launchesAfter, err = os.ReadFile(counter)
				if err != nil || bytes.Count(launchesAfter, []byte{'\n'})-bytes.Count(launchesBefore, []byte{'\n'}) != calls {
					t.Fatal("Counsel actual launch witness differs from calls-only members", err)
				}
				if step.Status != "completed" || current.PendingInteraction == nil || final.State.Interactions[current.PendingInteraction.InteractionRef].Presentation != "framing_portfolio" {
					t.Fatal("mixture lost admitted Counsel completion/portfolio")
				}
			}
			exerciseCompositionLegacyCutoverWithAction(t, 4, false, false, "", noop, after)
		})
	}
}

// Each seed is a genuine current native run. The named rewind is a synthetic
// legal-log cut, not controller-death or original-provider qualification. One
// normal invocation advances healthy original Counsel through settlement,
// once-only publication and the portfolio boundary; re-entry neither replays
// producers nor resettles or republishes the wave.
func TestCounselWaveHealthyCommandYieldAndRecordedCompletion(t *testing.T) {
	for _, zero := range []bool{false, true} {
		for _, cut := range []bool{false, true} {
			name := "answered"
			if zero {
				name = "zero"
			}
			if cut {
				name += "-all-selected-before-settlement"
			}
			t.Run(name, func(t *testing.T) {
				_, path, state := questionNativeToGeneration051(t, "aria", zero)
				calls := questionAnswerCalls051(t, path)
				if zero {
					if state.PendingInteraction == nil || stepByRef(&state, "framing_counsel") == nil {
						t.Fatal("zero-cap fixture lacks its completed Counsel boundary")
					}
				} else {
					if state.PendingInteraction == nil || stepByRef(&state, "framing_counsel") != nil {
						t.Fatal("answered fixture lacks its Questions boundary")
					}
					response := questionAnswerResponse051(questionAnswerBrief051(t, path), "Require repeatability and a separately fixed correctness oracle for this correction.")
					result, err := questionNativeCue051(t, path, state.PendingInteraction.InteractionRef, response)
					if err != nil || result.Outcome == "failed" || result.Status == nil || *result.Status != "awaiting_input" || result.PendingInteraction == nil {
						t.Fatalf("answered Cue did not complete healthy original Counsel to the portfolio boundary: %+v %v", result, err)
					}
				}
				state = readRunState(t, path)
				step := stepByRef(&state, "framing_counsel")
				expected := calls
				if !zero {
					expected = calls + 1
				}
				if step == nil || step.Status != "completed" || state.PendingInteraction == nil || questionAnswerCalls051(t, path) != expected {
					t.Fatal("healthy completion lost actual Counsel dispatch/settlement")
				}
				if _, published := publishedStepOutput(step, "chorus-review.counsel-wave.v1"); !published {
					t.Fatal("healthy completion lost its Counsel result publication")
				}
				reader := mustReader(t, path)
				log, err := ReadReducedRunLogV2(reader, path)
				if err != nil || log.FirstUnreadable != nil {
					t.Fatal(err)
				}
				settled, boundary, publications := 0, 0, 0
				for index, entry := range log.Entries {
					if entry.Kind == "wave_settled" && entry.StepRef != nil && *entry.StepRef == "framing_counsel" {
						settled++
						boundary = index
					}
					if entry.Kind == "artifact_published" && entry.StepRef != nil && *entry.StepRef == "framing_counsel" && entry.Facts["artifact_type"] == "chorus-review.counsel-wave.v1" {
						publications++
					}
				}
				if settled != 1 || publications != 1 {
					t.Fatal("healthy completion lacks one actual settlement/publication")
				}
				if log.State.Interactions[state.PendingInteraction.InteractionRef].Presentation != "framing_portfolio" {
					t.Fatal("healthy completion lost actual portfolio boundary")
				}
				if cut {
					wire, err := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
					if err != nil {
						t.Fatal(err)
					}
					prefix := bytes.Join(bytes.SplitAfter(wire, []byte{'\n'})[:boundary], nil)
					if err := os.WriteFile(filepath.Join(path, store.RunLogV2Name), prefix, 0600); err != nil {
						t.Fatal(err)
					}
				}
				result, err := (Service{}).Continue(context.Background(), path)
				if err != nil || result.Status == nil || *result.Status != "awaiting_input" || result.PendingInteraction == nil {
					t.Fatalf("re-entry changed the retained portfolio boundary: %+v %v", result, err)
				}
				state = readRunState(t, path)
				if stepByRef(&state, "framing_counsel").Status != "completed" || questionAnswerCalls051(t, path) != expected {
					t.Fatal("boundary re-entry replayed captured Counsel")
				}
				log, err = ReadReducedRunLogV2(reader, path)
				if err != nil || log.FirstUnreadable != nil || log.State.Interactions[state.PendingInteraction.InteractionRef].Presentation != "framing_portfolio" {
					t.Fatal("re-entry lost actual portfolio boundary", err)
				}
				settled, publications = 0, 0
				for _, entry := range log.Entries {
					if entry.Kind == "wave_settled" && entry.StepRef != nil && *entry.StepRef == "framing_counsel" {
						settled++
					}
					if entry.Kind == "artifact_published" && entry.StepRef != nil && *entry.StepRef == "framing_counsel" && entry.Facts["artifact_type"] == "chorus-review.counsel-wave.v1" {
						publications++
					}
				}
				if settled != 1 || publications != 1 {
					t.Fatal("re-entry resettled or republished original Counsel")
				}
			})
		}
	}
}
