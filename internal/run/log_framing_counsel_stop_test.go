package run

import (
	"context"
	"testing"
)

func TestCompositionCounselRecoveryStopPreservesSelectedPeersWithoutInventedPortfolio(t *testing.T) {
	// One-invocation boundary semantics: the answers Cue dispatches Counsel in
	// the same invocation, so the failed member is planted before the seed.
	t.Setenv("CHORUS_FIXTURE_INVALID_TASK", "framing-counsel-000008")
	noop := func(*testing.T, string, string, string, State, semanticQuestionBriefV1) {}
	after := func(t *testing.T, root, installed, path string, prior State, _ semanticQuestionBriefV1) {
		pending := readRunState(t, path)
		if pending.PendingInteraction == nil {
			t.Fatal("failed counselor has no advertised stop")
		}
		before := stepByRef(&pending, "framing_counsel")
		if before == nil {
			t.Fatal("missing counsel")
		}
		log, err := ReadReducedRunLogV2(mustReader(t, path), path)
		if err != nil || log.FirstUnreadable != nil {
			t.Fatalf("unreadable Counsel recovery: %v %+v", err, log.FirstUnreadable)
		}
		cue := writeStructuredCue(t, root, "stop-failed-counsel.yaml", pending.PendingInteraction.InteractionRef, map[string]any{"response_schema": fixtureRecoveryResponseSchema(t, log.State.Interactions[pending.PendingInteraction.InteractionRef]), "action": "stop"})
		out, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", cue)
		if e != nil {
			t.Fatalf("counsel recovery Stop refused: %s %v", out, e)
		}
		done := readRunState(t, path)
		if done.Run.Status != "failed" || done.PendingInteraction != nil || stepByRef(&done, "framing_portfolio") != nil || len(stepByRef(&done, "framing_counsel").Attempts) != len(before.Attempts) {
			t.Fatalf("counsel Stop invented a portfolio or discarded admitted peers: status=%s pending=%+v portfolio=%+v before_attempts=%d after_attempts=%d", done.Run.Status, done.PendingInteraction, stepByRef(&done, "framing_portfolio"), len(before.Attempts), len(stepByRef(&done, "framing_counsel").Attempts))
		}
	}
	exerciseCompositionLegacyCutoverWithAction(t, 4, false, false, "", noop, after)
}
