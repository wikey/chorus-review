package run

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// Exercise offline interaction construction for both focus values. The fixture
// changes live config after capture to prove the original binding still wins.
func TestDesignReportScopeCapturedWithFocus(t *testing.T) {
	read := func(name string) []byte {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(productTestPath(t, "."), "config/review-semantics-source/prompts", name))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	defaultDisplay := read("implementation-report-display-v3.md")
	designDisplay := read("design-revision-report-display-v1.md")
	for _, cell := range []struct {
		focus string
		want  []byte
	}{
		{"design-review", designDisplay},
		{"implementation-readiness", defaultDisplay},
	} {
		t.Run(cell.focus, func(t *testing.T) {
			_, path := start051ReportJourneyWithFocusAndDisplays(t, cell.focus, string(defaultDisplay), string(designDisplay))
			state := readRunState(t, path)
			brief, err := readJSON[implementationReportBriefWireV2](mustReader(t, path), state.PendingInteraction.Brief)
			if err != nil {
				t.Fatal(err)
			}
			captured, err := mustReader(t, path).ReadBlob(brief.DisplayPrompt)
			if err != nil || !bytes.Equal(captured, cell.want) {
				t.Fatalf("captured display differs: %v", err)
			}
			viewBytes, _, err := Listen(path, "json")
			var view ListenView
			if err != nil || json.Unmarshal(viewBytes, &view) != nil || view.SelectedFocus != cell.focus {
				t.Fatalf("listen lost selected focus %q: %s %v", cell.focus, viewBytes, err)
			}
		})
	}
}
