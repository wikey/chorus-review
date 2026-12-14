package run

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

func waveMatrixActions(t *testing.T, f mixedRecoveryFixture, modes []string) []any {
	t.Helper()
	admitted, err := ReadReducedRunLogV2(f.reader, f.run)
	if err != nil || admitted.FirstUnreadable != nil {
		t.Fatal(err)
	}
	failures := admitted.State.Interactions[f.interaction].Recovery.Failures
	if len(failures) != len(modes) {
		t.Fatal("matrix does not cover the whole current unresolved set")
	}
	actions := []any{}
	for index, failure := range failures {
		action := map[string]any{"assignment_ref": failure.Assignment, "action": "retry_same_target"}
		switch modes[index] {
		case "supply":
			action["action"], action["response_path"], action["response_sha256"], action["preparation"] = "operator_supply_response", f.responsePath, fmt.Sprintf("%x", sha256.Sum256(f.exact)), "manual"
		case "retarget":
			action["action"] = "dispatch_target"
			targets := failure.CompatibleTargets
			if f.brief.Facts.FactsSchema == scopedAssignmentRecoveryFacts {
				owner, err := readJSON[AssignmentV1](f.reader, failure.Assignment)
				if err != nil {
					t.Fatal(err)
				}
				targets = owner.CompatibleRegistryTargetRefs
			}
			for _, target := range targets {
				if target != failure.Target {
					action["target_ref"] = target
					break
				}
			}
			if action["target_ref"] == nil {
				t.Fatal("matrix lacks an advertised distinct compatible target")
			}
		case "retry":
		default:
			t.Fatal("unknown matrix action")
		}
		actions = append(actions, action)
	}
	return actions
}

func TestCommonWavePublicThreeMemberRecoveryMatrix(t *testing.T) {
	modes := []string{"retry", "retarget", "supply"}
	for _, first := range modes {
		for _, second := range modes {
			for _, third := range modes {
				t.Run(first+"/"+second+"/"+third, func(t *testing.T) {
					counter := filepath.Join(t.TempDir(), "starts")
					t.Setenv("CHORUS_FIXTURE_COUNT_FILE", counter)
					f := setupMixedRecoveryFixtureWithModes(t, map[string]string{"systems_architect": "ballot-three-invalid", "product_manager": "ballot-three-invalid", "radical_pragmatist": "ballot-three-invalid"})
					choices := []string{first, second, third}
					actions := waveMatrixActions(t, f, choices)
					before, err := ReadReducedRunLogV2(f.reader, f.run)
					if err != nil {
						t.Fatal(err)
					}
					pending := before.State.Interactions[f.interaction]
					original := pending.Recovery
					schema := fixtureRecoveryResponseSchema(t, pending)
					answer := map[string]any{"response_schema": schema, "action": "resolve_assignments", "assignment_actions": actions}
					if schema == scopedAssignmentRecoveryResponse && slices.Contains(choices, "retarget") {
						files := managedBytes(t, f.run)
						starts, err := os.ReadFile(counter)
						if err != nil || len(starts) == 0 {
							t.Fatal("missing model call fixture evidence", err)
						}
						result, rejected := submitReviewCue(t, f.run, f.interaction, answer)
						after, err := os.ReadFile(counter)
						if (rejected == nil && result.Outcome != "failed") || err != nil || !equalBytes(files, managedBytes(t, f.run)) || !bytes.Equal(starts, after) {
							t.Fatalf("mixed scoped remap admitted effects: %+v %v %v", result, rejected, err)
						}
						return
					}
					result, err := submitReviewCue(t, f.run, f.interaction, answer)
					if err != nil || result.PendingInteraction == nil {
						t.Fatal("required public complete-answer recovery", err)
					}
					admitted, err := ReadReducedRunLogV2(f.reader, f.run)
					if err != nil || admitted.FirstUnreadable != nil {
						t.Fatal(err)
					}
					state := stateFromReducedRunLogV2(admitted.State)
					step := stepByRef(&state, "framing_ballots")
					if step == nil || step.Status != "completed" || state.PendingInteraction == nil {
						t.Fatal("public Wave lost completed result or external successor")
					}
					accepted := admitted.State.Interactions[f.interaction]
					if accepted.Open || accepted.Answer == nil || accepted.Capture == nil {
						t.Fatal("matrix lost its actual accepted answer/capture joins")
					}
					calls, supplies := 0, 0
					callMembers := []store.ContentRef{}
					for index, failure := range original.Failures {
						prior := state.AssignmentExecution.Assignments[failure.AssignmentIndex]
						if prior.Status != "superseded" || prior.SupersededBy == nil {
							t.Fatal("matrix lost predecessor supersession")
						}
						var descendant AssignmentState
						for _, row := range state.AssignmentExecution.Assignments {
							if row.AssignmentRef == *prior.SupersededBy {
								descendant = row
							}
						}
						if descendant.Status != "selected" || descendant.DecisionRef == nil {
							t.Fatal("current descendant was not selected")
						}
						owner, err := readJSON[AssignmentV1](f.reader, descendant.AssignmentArtifactRef)
						if err != nil {
							t.Fatal(err)
						}
						old, err := readJSON[AssignmentV1](f.reader, failure.Assignment)
						if err != nil {
							t.Fatal(err)
						}
						decision, err := readJSON[AssignmentDecisionV1](f.reader, *descendant.DecisionRef)
						if err != nil {
							t.Fatal(err)
						}
						if owner.PredecessorAssignmentRef == nil || *owner.PredecessorAssignmentRef != old.AssignmentRef || owner.AttemptNumber != old.AttemptNumber+1 || decision.PredecessorAssignmentRef == nil || *decision.PredecessorAssignmentRef != failure.Assignment || decision.AnswerRef == nil || *decision.AnswerRef != *accepted.Answer || decision.OperatorInputRef == nil || *decision.OperatorInputRef != *accepted.Answer || decision.AssignmentRef != descendant.AssignmentArtifactRef {
							t.Fatal("matrix lost actual owner/decision/answer/predecessor joins")
						}
						if choices[index] == "supply" {
							supplies++
							if descendant.OperatorResponseRef == nil || len(descendant.AttemptRefs) != 0 {
								t.Fatal("supply acquired a provider attempt")
							}
							response, err := readJSON[OperatorStageResponseV1](f.reader, *descendant.OperatorResponseRef)
							if err != nil || response.AdmissionFactRef == nil || response.AnswerRef != *accepted.Answer || response.InteractionRef != f.interaction {
								t.Fatal("operator response lost admitted answer", err)
							}
							fact, err := readJSON[ModelCallAdmissionV1](f.reader, *response.AdmissionFactRef)
							if err != nil || fact.Authorship != "operator" || fact.GenerationStatus != "not_observed" {
								t.Fatal("operator supply acquired provider attribution", err)
							}
							exact, err := f.reader.ReadBlob(response.ExactResponseRef)
							if err != nil || !bytes.Equal(exact, f.exact) {
								t.Fatal("operator exact bytes changed", err)
							}
							for _, row := range state.AssignmentExecution.Waves {
								wave, err := readJSON[AssignmentWaveV1](f.reader, row.ArtifactRef)
								if err != nil || slices.Contains(wave.AssignmentRefs, descendant.AssignmentArtifactRef) {
									t.Fatal("supply was put into an inference wave", err)
								}
							}
						} else {
							calls++
							callMembers = append(callMembers, descendant.AssignmentArtifactRef)
							if descendant.OperatorResponseRef != nil || len(descendant.AttemptRefs) != 1 {
								t.Fatal("retry was not one ordinary inference invocation")
							}
							request, _, _, err := readCapturedFramingRequestV8(f.reader, descendant.AssignmentArtifactRef, step.Inputs)
							if err != nil {
								t.Fatal(err)
							}
							priorRequest, _, _, err := readCapturedFramingRequestV8(f.reader, failure.Assignment, step.Inputs)
							if err != nil {
								t.Fatal(err)
							}
							if owner.TaskRef == old.TaskRef || request.FreshInvocation == nil || request.FreshInvocation.CacheRead || request.AssignmentDecisionRef != *descendant.DecisionRef || request.AssignmentRef != descendant.AssignmentArtifactRef || !reflect.DeepEqual(request.ResponseContract, priorRequest.ResponseContract) || !bytes.Equal(request.RequestSuffixParts[1].Content, priorRequest.RequestSuffixParts[1].Content) {
								t.Fatal("retry changed task/contract meaning or reused invocation identity")
							}
							chosen := failure.Target
							if choices[index] == "retarget" {
								chosen = actions[index].(map[string]any)["target_ref"].(string)
							}
							if request.Target.TargetRef != chosen || decision.SelectedTargetRef != chosen || descendant.SelectedTargetRef != chosen {
								t.Fatal("retry did not retain its current target or actual retarget choice")
							}
						}
					}
					if len(accepted.Supplies) != supplies {
						t.Fatal("accepted supply indexes differ from the whole answer")
					}
					waveCount := 0
					for _, input := range step.Inputs {
						if input.ArtifactType != AssignmentWaveArtifactV1 {
							continue
						}
						waveCount++
						if input.Content == original.Wave {
							continue
						}
						wave, err := readJSON[AssignmentWaveV1](f.reader, input.Content)
						if err != nil || wave.InteractionRef == nil || *wave.InteractionRef != f.interaction || wave.Mode != "recovery" || !reflect.DeepEqual(wave.AssignmentRefs, callMembers) {
							t.Fatal("retry/retarget members did not share one ordinary recovery wave", err)
						}
					}
					wantWaves := 1
					if calls > 0 {
						wantWaves++
					}
					starts, settlements := 0, 0
					for _, entry := range admitted.Entries {
						if entry.StepRef != nil && *entry.StepRef == "framing_ballots" {
							if entry.Kind == "attempt_started" {
								starts++
							}
							if entry.Kind == "wave_settled" {
								settlements++
							}
						}
					}
					if waveCount != wantWaves || starts != 3+calls || settlements != wantWaves {
						t.Fatalf("matrix replayed/resettled or invented a supply wave: waves=%d starts=%d settlements=%d", waveCount, starts, settlements)
					}
				})
			}
		}
	}
}

// Metadata substitutions and log rewinds are synthetic; the source capture and
// continued clients are actual current native executions.
func TestCommonWaveCapturedMetadataUsesActualAuthority(t *testing.T) {
	for _, scenario := range []string{"original-wave-before-inputs", "original-wave-captured", "original-plan-captured", "recovery-wave-captured", "recovery-plan-captured"} {
		t.Run(scenario, func(t *testing.T) {
			f := setupMixedRecoveryFixture(t)
			recovery := scenario == "recovery-wave-captured" || scenario == "recovery-plan-captured"
			if recovery {
				if _, err := submitReviewCue(t, f.run, f.interaction, mixedRecoveryAnswer(f, "dispatch_target")); err != nil {
					t.Fatal(err)
				}
			}
			admitted, err := ReadReducedRunLogV2(f.reader, f.run)
			if err != nil || admitted.FirstUnreadable != nil {
				t.Fatal(err)
			}
			state := stateFromReducedRunLogV2(admitted.State)
			step := stepByRef(&state, "framing_ballots")
			var waveRef, planRef store.ContentRef
			for _, input := range step.Inputs {
				if input.ArtifactType == AssignmentWaveArtifactV1 {
					waveRef = input.Content
					if !recovery {
						break
					}
				}
			}
			for _, input := range step.Inputs {
				if input.ArtifactType == ParallelCallPlanArtifactV1 {
					plan, err := readJSON[ParallelCallPlanV1](f.reader, input.Content)
					if err != nil {
						t.Fatal(err)
					}
					if plan.AssignmentWaveRef == waveRef {
						planRef = input.Content
					}
				}
			}
			if waveRef.BlobRef == "" || planRef.BlobRef == "" {
				t.Fatal("native source lacks selected wave and plan")
			}
			cut := 0
			for index, entry := range admitted.Entries {
				if scenario == "original-wave-before-inputs" && entry.Kind == "wave_recorded" && slices.Contains(entry.Refs, waveRef) {
					cut = index + 1
					break
				}
				if scenario != "original-wave-before-inputs" && entry.Kind == "call_authorized" && entry.StepRef != nil && *entry.StepRef == "framing_ballots" && slices.Contains(entry.Refs, waveRef) {
					cut = index
					break
				}
			}
			if cut == 0 {
				t.Fatal("native source lacks selected metadata cut")
			}
			logPath := filepath.Join(f.run, store.RunLogV2Name)
			wire, err := os.ReadFile(logPath)
			if err != nil {
				t.Fatal(err)
			}
			prefix := bytes.Join(bytes.SplitAfter(wire, []byte{'\n'})[:cut], nil)
			old, changed := waveRef, store.ContentRef{}
			if scenario == "original-plan-captured" || scenario == "recovery-plan-captured" {
				plan, err := readJSON[ParallelCallPlanV1](f.reader, planRef)
				if err != nil {
					t.Fatal(err)
				}
				plan.Mode, plan.InteractionRef = "copied-plan-metadata", stringPtr("copied-only")
				changed, err = putJSON(f.reader, plan)
				if err != nil {
					t.Fatal(err)
				}
				old = planRef
			} else {
				wave, err := readJSON[AssignmentWaveV1](f.reader, waveRef)
				if err != nil {
					t.Fatal(err)
				}
				wave.Mode, wave.InteractionRef = "copied-wave-metadata", stringPtr("copied-only")
				changed, err = putJSON(f.reader, wave)
				if err != nil {
					t.Fatal(err)
				}
				if scenario != "original-wave-before-inputs" {
					// Preserve the plan’s actual wave-reference join while only
					// substituting copied wave metadata.
					plan, err := readJSON[ParallelCallPlanV1](f.reader, planRef)
					if err != nil {
						t.Fatal(err)
					}
					plan.AssignmentWaveRef = changed
					coherentPlan, err := putJSON(f.reader, plan)
					if err != nil {
						t.Fatal(err)
					}
					before, _ := json.Marshal(planRef)
					after, _ := json.Marshal(coherentPlan)
					if !bytes.Contains(prefix, before) {
						t.Fatal("metadata-only cut lacks its plan reference")
					}
					prefix = bytes.ReplaceAll(prefix, before, after)
				}
			}
			beforeRef, _ := json.Marshal(old)
			afterRef, _ := json.Marshal(changed)
			if !bytes.Contains(prefix, beforeRef) {
				t.Fatal("synthetic metadata ref replacement has no actual operand")
			}
			prefix = bytes.ReplaceAll(prefix, beforeRef, afterRef)
			if err := os.WriteFile(logPath, prefix, 0600); err != nil {
				t.Fatal(err)
			}
			readable, err := ReadReducedRunLogV2(f.reader, f.run)
			if err != nil || readable.FirstUnreadable != nil {
				t.Fatal("metadata-only synthetic prefix is not legal", err)
			}
			t.Setenv("CHORUS_FIXTURE_INVALID_TASKS", "")
			result, err := (Service{}).Continue(context.Background(), f.run)
			if err != nil || result.PendingInteraction == nil {
				t.Fatal("captured metadata became fresh execution policy", err)
			}
			next := readRunState(t, f.run)
			owner := stepByRef(&next, "framing_ballots")
			if owner.Status != "completed" {
				t.Fatal("captured metadata stranded the current owner")
			}
			wanted := waveRef
			if old == waveRef {
				wanted = changed
			}
			found, count := false, 0
			for _, input := range owner.Inputs {
				if input.ArtifactType == AssignmentWaveArtifactV1 {
					count++
					found = found || input.Content == wanted
				}
			}
			wantCount := 1
			if recovery {
				wantCount++
			}
			if !found || count != wantCount {
				t.Fatal("metadata copy caused a replacement/carry wave instead of retaining actual admitted authority")
			}
		})
	}
}

func TestCommonWaveCancelledPublicCueCommitsOnlyPreparedAuthority(t *testing.T) {
	f := setupMixedRecoveryFixture(t)
	actions := waveMatrixActions(t, f, []string{"supply", "retry"})
	schema := fixtureRecoveryResponseSchema(t, fixturePendingRecovery(t, f.run, f.interaction))
	path := writeStructuredCue(t, filepath.Dir(f.responsePath), "cancelled-common-answer.yaml", f.interaction, map[string]any{"response_schema": schema, "action": "resolve_assignments", "assignment_actions": actions})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result, err := (Service{}).Cue(ctx, CueInput{RunPath: f.run, AnswerPath: path})
	if err != nil || !result.Interrupted {
		t.Fatal("cancelled valid Cue did not retain accepted authority", err)
	}
	admitted, err := ReadReducedRunLogV2(f.reader, f.run)
	if err != nil || admitted.FirstUnreadable != nil {
		t.Fatal(err)
	}
	accepted := admitted.State.Interactions[f.interaction]
	if accepted.Answer == nil || accepted.Capture == nil || accepted.Open {
		t.Fatal("cancelled valid Cue lost prepared answer")
	}
	starts := 0
	for _, attempt := range admitted.State.Attempts {
		if attempt.Step == "framing_ballots" {
			starts++
		}
	}
	if starts != 3 {
		t.Fatal("cancelled Cue entered a fresh client")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(f.responsePath); err != nil {
		t.Fatal(err)
	}
	result, err = (Service{}).Continue(context.Background(), f.run)
	if err != nil || result.PendingInteraction == nil {
		t.Fatal("captured continuation reopened deleted cue or supply", err)
	}
	state := readRunState(t, f.run)
	if stepByRef(&state, "framing_ballots").Status != "completed" {
		t.Fatal("captured continuation did not complete the same owner")
	}
}
