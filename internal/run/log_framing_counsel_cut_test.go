package run

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

func TestCompositionCounselAuthorizedPlanResumesCapturedCalls(t *testing.T) {
	for _, boundary := range []string{"first_assignment", "first_wave_before_inputs", "plan_before_calls", "first_authorized_before_start", "first_started_uncertain", "first_started_uncertain_zero", "first_started_uncertain_three", "second_started_uncertain_three", "first_started_uncertain_three_bad_peer", "first_selected_remaining_authorized"} {
		t.Run(boundary, func(t *testing.T) {
			noop := func(*testing.T, string, string, string, State, semanticQuestionBriefV1) {}
			after := func(t *testing.T, root, installed, path string, prior State, _ semanticQuestionBriefV1) {
				// The one-invocation seed already captured the Counsel baseline.
				out, e := []byte(nil), error(nil)
				full, e := ReadReducedRunLogV2(mustReader(t, path), path)
				if e != nil || full.FirstUnreadable != nil {
					t.Fatal(e)
				}
				cut := 0
				firstFinished := false
				counselPlanning := false
				startedCounsel := 0
				chosenAssignment := 0
				for i, item := range full.Entries {
					if item.StepRef != nil && *item.StepRef == "framing_counsel" && item.Kind == "stage_started" {
						counselPlanning = true
					}
					if counselPlanning && boundary == "first_assignment" && item.Kind == "assignment_recorded" {
						cut = i + 1
						break
					}
					if counselPlanning && boundary == "first_wave_before_inputs" && item.Kind == "wave_recorded" {
						cut = i + 1
						break
					}
					if boundary == "first_selected_remaining_authorized" && firstFinished && item.Kind == "assignment_recorded" {
						chosenAssignment = i + 1
						break
					}
					if item.StepRef == nil || *item.StepRef != "framing_counsel" {
						continue
					}
					if boundary == "plan_before_calls" && item.Kind == "step_inputs_recorded" {
						cut = i + 1
					}
					if boundary == "first_authorized_before_start" && item.Kind == "call_authorized" {
						cut = i + 1
						break
					}
					if item.Kind == "attempt_started" {
						startedCounsel++
						if boundary == "second_started_uncertain_three" && startedCounsel == 2 || (boundary == "first_started_uncertain" || boundary == "first_started_uncertain_zero" || boundary == "first_started_uncertain_three" || boundary == "first_started_uncertain_three_bad_peer") && startedCounsel == 1 {
							cut = i + 1
							break
						}
					}
					if boundary == "plan_before_calls" && item.Kind == "call_authorized" {
						break
					}
					if item.Kind == "attempt_finished" {
						firstFinished = true
					}
				}
				if boundary == "first_selected_remaining_authorized" {
					cut = chosenAssignment
				}
				if cut == 0 {
					t.Fatalf("counsel lacks complete captured %s cut", boundary)
				}
				location := filepath.Join(path, store.RunLogV2Name)
				raw, e := os.ReadFile(location)
				if e != nil {
					t.Fatal(e)
				}
				if e = os.WriteFile(location, bytes.Join(bytes.SplitAfter(raw, []byte{'\n'})[:cut], nil), 0600); e != nil {
					t.Fatal(e)
				}
				before := managedBytes(t, path)
				if boundary == "first_started_uncertain_three_bad_peer" {
					// The one-invocation seed already dispatched the capacity-3
					// Counsel wave (members 8-10); the planted bad peer is the
					// third member, re-dispatched by the resumed replay.
					t.Setenv("CHORUS_FIXTURE_INVALID_TASK", "framing-counsel-000010")
				}
				out, e = parallelFixtureCLI(context.Background(), installed, "sing", "--run", path)
				if boundary == "first_assignment" {
					if e == nil || !equalBytes(before, managedBytes(t, path)) {
						t.Fatalf("incomplete initial counsel decision invented authority or changed managed bytes: %s %v", out, e)
					}
					return
				}
				if e != nil {
					t.Fatalf("captured counsel %s plan rebuilt or refused: %s %v", boundary, out, e)
				}
				resumed := readRunState(t, path)
				step := stepByRef(&resumed, "framing_counsel")
				if boundary == "first_started_uncertain" || boundary == "first_started_uncertain_zero" || boundary == "first_started_uncertain_three" || boundary == "second_started_uncertain_three" || boundary == "first_started_uncertain_three_bad_peer" {
					minAttempts := 8
					if boundary == "second_started_uncertain_three" {
						minAttempts = 4
					}
					if resumed.PendingInteraction == nil || len(step.Attempts) < minAttempts {
						t.Fatalf("started uncertain counselor did not retain selected peers and advertise recovery: pending=%v attempts=%d", resumed.PendingInteraction, len(step.Attempts))
					}
					admitted, e := ReadReducedRunLogV2(mustReader(t, path), path)
					if e != nil || admitted.FirstUnreadable != nil {
						t.Fatal(e)
					}
					failures := admitted.State.Interactions[resumed.PendingInteraction.InteractionRef].Recovery
					wanted := 1
					if boundary == "second_started_uncertain_three" || boundary == "first_started_uncertain_three_bad_peer" {
						wanted = 2
					}
					if failures == nil || len(failures.Failures) != wanted {
						t.Fatalf("uncertain counsel lacked complete started-call recovery: %+v", failures)
					}
					assert072RecoveryDisplay(t, path)
					wrapped, e := readJSON[struct {
						Facts assignmentRecoveryFactsV1 `json:"facts"`
					}](mustReader(t, path), resumed.PendingInteraction.Brief)
					facts := wrapped.Facts
					if e != nil || len(facts.Unresolved) != wanted {
						t.Fatalf("uncertain counselor recovery presentation incomplete: %+v %v", facts, e)
					}
					actions := []any{}
					for i, failure := range failures.Failures {
						if len(facts.Unresolved[i].SourceAttemptRefs) == 0 && (containsString(facts.Unresolved[i].AvailableActions, "operator_supply_response") || containsString(failure.Actions, "supply")) {
							t.Fatalf("uncertain counselor advertised impossible supply: %+v", failure)
						}
						actions = append(actions, map[string]any{"assignment_ref": failure.Assignment, "action": "retry_same_target"})
					}
					t.Setenv("CHORUS_FIXTURE_INVALID_TASK", "")
					cue := writeStructuredCue(t, root, "retry-interrupted-counsel.yaml", resumed.PendingInteraction.InteractionRef, map[string]any{"response_schema": "chorus-review.assignment-recovery-response.v1", "action": "resolve_assignments", "assignment_actions": actions})
					out, e = parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", cue)
					if e != nil {
						t.Fatalf("uncertain counselor recovery stranded two unstarted peers: %s %v", out, e)
					}
					settled := readRunState(t, path)
					if stepByRef(&settled, "framing_portfolio") == nil || settled.PendingInteraction == nil {
						t.Fatal("uncertain counselor recovery did not run two unstarted peers into F2a")
					}
					return
				}
				if step == nil || len(step.Attempts) < 12 {
					t.Fatalf("captured counsel %s plan lost admitted assignments: %+v", boundary, step)
				}
			}
			capacity := 1
			if boundary == "first_started_uncertain_zero" {
				capacity = 0
			}
			if boundary == "first_started_uncertain_three" || boundary == "second_started_uncertain_three" || boundary == "first_started_uncertain_three_bad_peer" {
				capacity = 3
			}
			exerciseCompositionLegacyCutoverWithCapacity(t, 4, false, false, "", capacity, noop, after)
		})
	}
}
