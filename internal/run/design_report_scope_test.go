package run

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// Exercise actual offline interaction construction for both focus values. The
// presenting agent interprets the conditional; this test does not simulate it.
func TestDesignReportScopeCapturedWithFocus(t *testing.T) {
	display, err := os.ReadFile(filepath.Join(productTestPath(t, "."), "config/review-semantics-source/prompts/implementation-report-display-v3.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, focus := range []string{"design-review", "implementation-readiness"} {
		t.Run(focus, func(t *testing.T) {
			_, path := start051ReportJourneyWithFocusAndDisplay(t, focus, string(display))
			state := readRunState(t, path)
			brief, err := readJSON[implementationReportBriefWireV2](mustReader(t, path), state.PendingInteraction.Brief)
			if err != nil {
				t.Fatal(err)
			}
			captured, err := mustReader(t, path).ReadBlob(brief.DisplayPrompt)
			if err != nil || !bytes.Equal(captured, display) {
				t.Fatalf("captured display differs: %v", err)
			}
			viewBytes, _, err := Listen(path, "json")
			var view ListenView
			if err != nil || json.Unmarshal(viewBytes, &view) != nil || view.SelectedFocus != focus {
				t.Fatalf("listen lost selected focus %q: %s %v", focus, viewBytes, err)
			}
		})
	}
}
