package run

import (
	"context"
	"testing"
)

func TestCompositionCounselCompatibleRemapRetainsPeers(t *testing.T) {
	// One-invocation boundary semantics: the answers Cue dispatches Counsel in
	// the same invocation, so the failed member is planted before the seed.
	t.Setenv("CHORUS_FIXTURE_INVALID_TASK", "framing-counsel-000008")
	noop := func(*testing.T, string, string, string, State, semanticQuestionBriefV1) {}
	after := func(t *testing.T, root, installed, path string, prior State, _ semanticQuestionBriefV1) {
		pending := readRunState(t, path)
		if pending.PendingInteraction == nil {
			t.Fatal("failed counsel lacks recovery")
		}
		reduced, e := ReadReducedRunLogV2(mustReader(t, path), path)
		if e != nil || reduced.FirstUnreadable != nil {
			t.Fatal(e)
		}
		failures := reduced.State.Interactions[pending.PendingInteraction.InteractionRef].Recovery
		if failures == nil || len(failures.Failures) != 1 {
			t.Fatal("counsel recovery lacks one failed role")
		}
		failure := failures.Failures[0]
		target := ""
		for _, candidate := range failure.CompatibleTargets {
			if candidate != failure.Target {
				target = candidate
				break
			}
		}
		if target == "" {
			t.Fatal("fixture lacks compatible captured remap")
		}
		t.Setenv("CHORUS_FIXTURE_INVALID_TASK", "")
		cue := writeStructuredCue(t, root, "remap-counsel.yaml", pending.PendingInteraction.InteractionRef, map[string]any{"response_schema": "chorus-review.assignment-recovery-response.v1", "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": failure.Assignment, "action": "dispatch_target", "target_ref": target}}})
		out, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", cue)
		if e != nil {
			t.Fatalf("compatible counsel remap refused: %s %v", out, e)
		}
		selected := readRunState(t, path)
		if stepByRef(&selected, "framing_portfolio") == nil || selected.PendingInteraction == nil {
			t.Fatal("counsel remap lost selected peers or F2a")
		}
	}
	exerciseCompositionLegacyCutoverWithAction(t, 4, false, false, "", noop, after)
}
