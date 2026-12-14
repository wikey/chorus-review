package run

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

func TestCompositionPortfolioTornStartRestoresExactCounselRoots(t *testing.T) {
	noop := func(*testing.T, string, string, string, State, semanticQuestionBriefV1) {}
	after := func(t *testing.T, root, installed, path string, _ State, _ semanticQuestionBriefV1) {
		for i := 0; i < 2; i++ {
			out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path)
			if e != nil {
				t.Fatalf("counsel/F2a baseline: %s %v", out, e)
			}
		}
		original := readRunState(t, path)
		if original.PendingInteraction == nil {
			t.Fatal("no baseline F2a")
		}
		reduced, e := ReadReducedRunLogV2(mustReader(t, path), path)
		if e != nil || reduced.FirstUnreadable != nil {
			t.Fatal(e)
		}
		cut := 0
		for i, entry := range reduced.Entries {
			if entry.StepRef != nil && *entry.StepRef == "framing_portfolio" && entry.Kind == "stage_started" {
				cut = i + 1
				break
			}
		}
		if cut == 0 {
			t.Fatal("no F2a stage-start boundary")
		}
		locator := filepath.Join(path, store.RunLogV2Name)
		wire, e := os.ReadFile(locator)
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(locator, bytes.Join(bytes.SplitAfter(wire, []byte{'\n'})[:cut], nil), 0600); e != nil {
			t.Fatal(e)
		}
		_ = os.Remove(filepath.Join(root, "config-home", "chorus-review", "prompts.yaml"))
		out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path)
		if e != nil {
			t.Fatalf("torn F2a start cannot restore exact completed counsel roots: %s %v", out, e)
		}
		restored := readRunState(t, path)
		if restored.PendingInteraction == nil || restored.PendingInteraction.Brief != original.PendingInteraction.Brief {
			t.Fatalf("torn F2a start changed immutable brief: prior=%+v restored=%+v", original.PendingInteraction, restored.PendingInteraction)
		}
	}
	exerciseCompositionLegacyCutoverWithAction(t, 4, false, false, "", noop, after)
}
