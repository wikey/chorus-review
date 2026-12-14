package run

import (
	"context"
	"testing"
)

// A selected brief has exactly one factual operator-report successor; pending
// reentry never launches a provider or fabricates a terminal answer.
func assertImplementationReportPendingFromBrief(t *testing.T, installed, path string) {
	t.Helper()
	before := readRunState(t, path)
	attempts := 0
	for _, step := range before.Steps {
		attempts += len(step.Attempts)
	}
	if before.PendingInteraction == nil {
		if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
			t.Fatalf("selected brief could not present report: %s %v", out, e)
		}
	}
	pending := readRunState(t, path)
	if pending.PendingInteraction == nil || pending.NextStepRef == nil || *pending.NextStepRef != "implementation_report" || pending.Terminal != nil {
		t.Fatalf("selected brief did not present one report interaction: %+v", pending.PendingInteraction)
	}
	report, e := readJSON[implementationReportBriefWireV2](mustReader(t, path), pending.PendingInteraction.Brief)
	if e != nil || report.Schema != implementationReportBriefV2 || len(report.Obligations) == 0 || len(report.Actions) != 2 || report.ImplementationBriefRef != stepByRef(&pending, "implementation_report").Inputs[0].Content {
		t.Fatalf("report changed selected brief: %+v %v", report, e)
	}
	nowAttempts := 0
	for _, step := range pending.Steps {
		nowAttempts += len(step.Attempts)
	}
	if nowAttempts != attempts {
		t.Fatalf("report presentation launched an extra model call: %d → %d", attempts, nowAttempts)
	}
	snapshot := managedBytes(t, path)
	if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil || !equalBytes(snapshot, managedBytes(t, path)) {
		t.Fatalf("pending report repeated request or added bytes: %s %v", out, e)
	}
}
