package run

import (
	"context"
	"testing"
)

// Completing selected generation/evaluation now has exactly one additional
// operator-facing successor. Reentry after that distinct presentation is
// byte-idempotent and must not start or repeat a model call.
func assertCompletedOptionsChoicePresentation(t *testing.T, installed, path string) {
	t.Helper()
	before := readRunState(t, path)
	assignments, attempts := len(before.AssignmentExecution.Assignments), 0
	for _, step := range before.Steps {
		attempts += len(step.Attempts)
	}
	if before.PendingInteraction == nil {
		if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
			t.Fatalf("completed Options could not present separate choice: %s %v", out, e)
		}
	}
	pending := readRunState(t, path)
	if pending.PendingInteraction == nil || pending.NextStepRef == nil || *pending.NextStepRef != "option_choice" || len(pending.AssignmentExecution.Assignments) != assignments {
		t.Fatalf("completed Options did not reach choice without new assignments: %+v", pending.PendingInteraction)
	}
	nowAttempts := 0
	for _, step := range pending.Steps {
		nowAttempts += len(step.Attempts)
	}
	if nowAttempts != attempts {
		t.Fatalf("choice repeated a completed model call: before=%d after=%d", attempts, nowAttempts)
	}
	brief, e := readJSON[optionChoiceBriefWireV3](mustReader(t, path), pending.PendingInteraction.Brief)
	if e != nil || brief.Schema != optionChoiceBriefV3 || len(brief.Units) == 0 {
		t.Fatalf("choice presentation omitted selected facts: %+v %v", brief, e)
	}
	snapshot := managedBytes(t, path)
	if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil || !equalBytes(snapshot, managedBytes(t, path)) {
		t.Fatalf("pending choice reentry mutated managed bytes or dispatched: %s %v", out, e)
	}
}
