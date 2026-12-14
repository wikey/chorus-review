package run

import (
	"context"
	"testing"
)

func TestCompositionCounselTwoFailuresRecoverTogether(t *testing.T) {
	// One-invocation boundary semantics: the answers Cue dispatches Counsel in
	// the same invocation, so the failed members are planted before the seed.
	// Members 8 and 9 fail in the Cue's wave; the first recovery retry draws
	// assignment 11, which fails again and narrows the next recovery set.
	t.Setenv("CHORUS_FIXTURE_INVALID_TASKS", "framing-counsel-000008,framing-counsel-000009,framing-counsel-000011")
	noop := func(*testing.T, string, string, string, State, semanticQuestionBriefV1) {}
	after := func(t *testing.T, root, installed, path string, prior State, _ semanticQuestionBriefV1) {
		pending := readRunState(t, path)
		if pending.PendingInteraction == nil {
			t.Fatal("two failures had no recovery")
		}
		firstAttemptCount := len(stepByRef(&pending, "framing_counsel").Attempts)
		admitted, e := ReadReducedRunLogV2(mustReader(t, path), path)
		if e != nil || admitted.FirstUnreadable != nil {
			t.Fatal(e)
		}
		failures := admitted.State.Interactions[pending.PendingInteraction.InteractionRef].Recovery
		if failures == nil || len(failures.Failures) != 2 {
			t.Fatalf("two failures not presented as one recovery set: %+v", failures)
		}
		actions := []any{}
		for _, failure := range failures.Failures {
			actions = append(actions, map[string]any{"assignment_ref": failure.Assignment, "action": "retry_same_target"})
		}
		answer := writeStructuredCue(t, root, "two-failed-counsel.yaml", pending.PendingInteraction.InteractionRef, map[string]any{"response_schema": fixtureRecoveryResponseSchema(t, admitted.State.Interactions[pending.PendingInteraction.InteractionRef]), "action": "resolve_assignments", "assignment_actions": actions})
		out, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", answer)
		if e != nil {
			t.Fatalf("two-counsel recovery refused: %s %v", out, e)
		}
		next := readRunState(t, path)
		if next.PendingInteraction == nil || stepByRef(&next, "framing_portfolio") != nil {
			t.Fatal("one repeated failed retry did not retain a new recovery")
		}
		second, e := ReadReducedRunLogV2(mustReader(t, path), path)
		if e != nil || second.FirstUnreadable != nil {
			t.Fatal(e)
		}
		repeat := second.State.Interactions[next.PendingInteraction.InteractionRef].Recovery
		if repeat == nil || len(repeat.Failures) != 1 {
			t.Fatalf("repeated failure not narrowed to exact one role: %+v", repeat)
		}
		t.Setenv("CHORUS_FIXTURE_INVALID_TASKS", "")
		answer = writeStructuredCue(t, root, "repeated-failed-counsel.yaml", next.PendingInteraction.InteractionRef, map[string]any{"response_schema": fixtureRecoveryResponseSchema(t, second.State.Interactions[next.PendingInteraction.InteractionRef]), "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": repeat.Failures[0].Assignment, "action": "retry_same_target"}}})
		out, e = parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", answer)
		if e != nil {
			t.Fatalf("repeated counselor recovery refused: %s %v", out, e)
		}
		final := readRunState(t, path)
		if final.PendingInteraction == nil || stepByRef(&final, "framing_portfolio") == nil || len(stepByRef(&final, "framing_counsel").Attempts) <= firstAttemptCount {
			t.Fatal("repeated counselor recovery lost peer or F2a selection")
		}
	}
	exerciseCompositionLegacyCutoverWithAction(t, 4, false, false, "", noop, after)
}
