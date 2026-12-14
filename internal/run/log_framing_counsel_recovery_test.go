package run

import (
	"context"
	"github.com/wikey/chorus-review/internal/catalog"
	"os"
	"testing"
)

func TestCompositionCounselFailedMemberRetainsPeersAndAdvertisesRecovery(t *testing.T) {
	// One-invocation boundary semantics: the answers Cue dispatches Counsel in
	// the same invocation, so the failed member is planted before the seed.
	t.Setenv("CHORUS_FIXTURE_INVALID_TASK", "framing-counsel-000008")
	noop := func(*testing.T, string, string, string, State, semanticQuestionBriefV1) {}
	after := func(t *testing.T, root, installed, path string, prior State, _ semanticQuestionBriefV1) {
		t.Setenv("CHORUS_FIXTURE_INVALID_TASK", "")
		state := readRunState(t, path)
		step := stepByRef(&state, "framing_counsel")
		if step == nil || len(step.Attempts) < 12 {
			t.Fatalf("failed counsel peer prevented independent attempts: %+v", step)
		}
		accepted := 0
		for _, ref := range step.Attempts {
			if ref.ArtifactType != "chorus-review.stage-parse-fact.v1" {
				continue
			}
			raw, e := mustReader(t, path).ReadBlob(ref.Content)
			if e != nil {
				t.Fatal(e)
			}
			if string(raw) == "{\"outcome\":\"accepted\",\"parsed\":true}" {
				accepted++
			}
		}
		if accepted != 2 {
			t.Fatalf("failed counsel peer lost successful role responses: %d", accepted)
		}
		next := state
		if next.PendingInteraction == nil || len(stepByRef(&next, "framing_counsel").Attempts) != len(step.Attempts) {
			t.Fatalf("failed counsel was redispatched or no recovery advertised: %+v", next.PendingInteraction)
		}
		admitted, e := ReadReducedRunLogV2(mustReader(t, path), path)
		if e != nil || admitted.FirstUnreadable != nil {
			t.Fatal(e)
		}
		interaction := admitted.State.Interactions[next.PendingInteraction.InteractionRef]
		failure := interaction.Recovery
		if failure == nil || len(failure.Failures) != 1 {
			t.Fatalf("failed counsel recovery lacks exact one member: %+v", failure)
		}
		assert072RecoveryDisplay(t, path)
		presentation, e := readJSON[genericBrief](mustReader(t, path), next.PendingInteraction.Brief)
		if e != nil {
			t.Fatal(e)
		}
		control, e := capturedPromptContentRef(mustReader(t, path), next, catalog.PromptKindReviewControlDisplay)
		if e != nil || presentation.DisplayPrompt != control {
			t.Fatalf("counsel recovery omitted captured Review Control display: %+v %v", presentation.DisplayPrompt, e)
		}
		if os.Getenv("CHORUS_TEST_RECOVERY_CUE_FAMILY") == "counsel" {
			assertV8RecoveryCueMatrix(t, installed, path, root, "counsel")
		}
		retry := writeStructuredCue(t, root, "retry-failed-counsel.yaml", next.PendingInteraction.InteractionRef, map[string]any{"response_schema": fixtureRecoveryResponseSchema(t, interaction), "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": failure.Failures[0].Assignment, "action": "retry_same_target"}}})
		out, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", retry)
		if e != nil {
			t.Fatalf("accepted counsel retry failed to reuse two selected peers: %s %v", out, e)
		}
		recovered := readRunState(t, path)
		if recovered.PendingInteraction == nil || stepByRef(&recovered, "framing_portfolio") == nil {
			t.Fatal("counsel retry did not reach actual F2a choice")
		}

	}
	exerciseCompositionLegacyCutoverWithAction(t, 4, false, false, "", noop, after)
}
