package run

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/wikey/chorus-review/internal/deliberate"
)

func TestCompositionPortfolioStopDoesNotInventWork(t *testing.T) {
	counter := filepath.Join(t.TempDir(), "actual-launches")
	t.Setenv("CHORUS_FIXTURE_COUNT_FILE", counter)
	noop := func(*testing.T, string, string, string, State, semanticQuestionBriefV1) {}
	after := func(t *testing.T, root, installed, path string, _ State, _ semanticQuestionBriefV1) {
		for i := 0; i < 2; i++ {
			out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path)
			if e != nil {
				t.Fatalf("counsel/portfolio progression refused: %s %v", out, e)
			}
		}
		prior := readRunState(t, path)
		if prior.PendingInteraction == nil {
			t.Fatal("F2a has no pending Stop")
		}
		brief, e := readJSON[problemPortfolioBriefWireV1](mustReader(t, path), prior.PendingInteraction.Brief)
		if e != nil {
			t.Fatal(e)
		}
		calls, e := os.ReadFile(counter)
		if e != nil {
			t.Fatal(e)
		}
		cue := writeStructuredCue(t, root, "portfolio-stop.yaml", prior.PendingInteraction.InteractionRef, map[string]any{"response_schema": deliberate.ProblemPortfolioResponseV1Schema, "facts_ref": brief.OriginRoot, "action": "stop"})
		out, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", cue)
		if e != nil {
			t.Fatalf("F2a Stop refused: %s %v", out, e)
		}
		after := readRunState(t, path)
		if after.Run.Status != "terminal" || after.PendingInteraction != nil || stepByRef(&after, "framing_unit_factor") != nil || stepByRef(&after, "options_input") != nil {
			t.Fatal("F2a Stop fabricated work or failed to terminate")
		}
		afterCalls, e := os.ReadFile(counter)
		if e != nil || !bytes.Equal(calls, afterCalls) {
			t.Fatal("portfolio Stop launched an inference process", e)
		}
	}
	exerciseCompositionLegacyCutoverWithAction(t, 4, false, false, "", noop, after)
}
