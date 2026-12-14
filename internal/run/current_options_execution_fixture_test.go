package run

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

// This starts with current public Problem authoring and Options-input capture.
// It creates no translated legacy tasks or synthetic admission authority.
func assertCurrentOptionsClosedRecoveryBoundary(t *testing.T, stepRef string) {
	t.Helper()
	// The existing current profile has three Problems and these two members.
	t.Setenv("CHORUS_TEST_OPTIONS_CROSS", "1")
	// One-invocation boundary semantics: the Options-input Cue dispatches the
	// selected Options wave in the same invocation, so the two failed members
	// are planted before the seed. Review, ballots, the question generator
	// and the three Counsel members consume assignments 1-10; each Options
	// wave runs six calls (three Problems, two members).
	prefix := strings.ReplaceAll(stepRef, "_", "-") + "-"
	first := 11
	if stepRef == "options_evaluate" {
		first = 17
	}
	t.Setenv("CHORUS_FIXTURE_SEMANTIC_BAD_TASKS", fmt.Sprintf("%s%06d,%s%06d", prefix, first, prefix, first+1))
	testCompositionChorusOptionsInput(t, true, func(t *testing.T, root, installed, path string, _ store.ContentRef) {
		t.Setenv("CHORUS_FIXTURE_SEMANTIC_BAD_TASKS", "")
		if stepRef == "options_evaluate" {
			state := readRunState(t, path)
			if step := stepByRef(&state, "options_generate"); step == nil || step.Status != "completed" {
				t.Fatal("evaluation lost selected generation barrier")
			}
		}
		state := readRunState(t, path)
		if state.PendingInteraction == nil {
			t.Fatal("current semantic failures lack recovery")
		}
		reader := mustReader(t, path)
		assert072RecoveryDisplay(t, path)
		brief, err := readJSON[assignmentRecoveryBriefV1](reader, state.PendingInteraction.Brief)
		if err != nil || brief.Label.Type != "assignment_recovery" || len(brief.Facts.Unresolved) != 2 {
			t.Fatalf("whole semantic failure set: %+v %v", brief, err)
		}
		logged, err := ReadReducedRunLogV2(reader, path)
		if err != nil || logged.FirstUnreadable != nil {
			t.Fatal(err)
		}
		interaction := logged.State.Interactions[state.PendingInteraction.InteractionRef]
		if interaction.Recovery == nil || framingWaveStatusV8(state, interaction.Recovery.Wave) != "complete" {
			t.Fatal("recovery preceded actual whole-wave closure")
		}
		for _, failure := range interaction.Recovery.Failures {
			if failure.Step != stepRef {
				t.Fatal("actual failure belongs to another step")
			}
		}
		calls := 0
		for _, attempt := range logged.State.Attempts {
			if attempt.Step == stepRef {
				calls++
				if attempt.Status != "complete" || attempt.ClosedSequence == 0 || attempt.Wave != interaction.Recovery.Wave {
					t.Fatal("recovery omitted an original open attempt")
				}
			}
		}
		if calls != 6 {
			t.Fatalf("original unit-major/member-minor family calls=%d want6 (three Problems/two members)", calls)
		}
		for _, failure := range brief.Facts.Unresolved {
			owner, err := readJSON[AssignmentV1](reader, failure.AssignmentRef)
			if err != nil || !strings.HasPrefix(owner.TaskRef, prefix) || containsString(failure.AvailableActions, "omit_assignment") || len(failure.SourceAttemptRefs) == 0 {
				t.Fatal("recovery changed original owner/menu", err)
			}
			attempt, err := readJSON[inferenceAttemptWire](reader, failure.SourceAttemptRefs[len(failure.SourceAttemptRefs)-1])
			if err != nil || attempt.AdmissionFactRef == nil || attempt.ParseStatus != "parsed" {
				t.Fatal("semantic failure lost canonical parsed response", err)
			}
			admission, err := readJSON[ModelCallAdmissionV1](reader, *attempt.AdmissionFactRef)
			if err != nil || admission.Outcome != "semantic_invalid" || admission.GenerationStatus != "accepted" || admission.CanonicalStatus != "accepted" || admission.SemanticStatus != "rejected" {
				t.Fatalf("semantic attribution: %+v %v", admission, err)
			}
		}
		if interaction.Recovery.RecoverySchema == scopedRecoveryInteractionSchema {
			assertScopedCurrentRecoverySubsetAndStop(t, path, state.PendingInteraction.InteractionRef, func(id string, answer map[string]any) error {
				cue := writeStructuredCue(t, root, "current-options-subset.yaml", id, answer)
				out, err := parallelFixtureCLI(t.Context(), installed, "cue", path, "--answer", cue)
				if err != nil {
					return fmt.Errorf("scoped current Options: %s: %w", out, err)
				}
				return nil
			})
			return
		}
		before := waveManagedSnapshot(t, path)
		partial := writeStructuredCue(t, root, "partial-current-options.yaml", state.PendingInteraction.InteractionRef, map[string]any{"response_schema": "chorus-review.assignment-recovery-response.v1", "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": brief.Facts.Unresolved[0].AssignmentRef, "action": "retry_same_target"}}})
		if _, err := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", partial); err == nil {
			t.Fatal("partial whole-answer recovery accepted")
		}
		if !reflect.DeepEqual(before, waveManagedSnapshot(t, path)) {
			t.Fatal("partial answer changed managed lstat operands")
		}
		stop := writeStructuredCue(t, root, "stop-current-options.yaml", state.PendingInteraction.InteractionRef, map[string]any{"response_schema": "chorus-review.assignment-recovery-response.v1", "action": "stop"})
		if out, err := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", stop); err != nil {
			t.Fatalf("actual Stop: %s %v", out, err)
		}
		final := readRunState(t, path)
		if final.Run.Status != "failed" || len(final.AssignmentExecution.Assignments) != len(state.AssignmentExecution.Assignments) {
			t.Fatal("Stop changed original call family or failed outcome")
		}
		after, err := ReadReducedRunLogV2(reader, path)
		if err != nil || len(after.State.Attempts) != len(logged.State.Attempts) {
			t.Fatal("partial answer/Stop launched another call", err)
		}
	})
}
