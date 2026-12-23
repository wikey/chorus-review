package configassets

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// This is a deterministic prompt contract check, not a simulated model response.
// The agent reads selected_focus from listen; only the design branch asks it to
// present the scope after the heading and before accounting for obligations.
func TestDesignReportScopePrompt(t *testing.T) {
	root := productRoot(t)
	paths := []string{
		"config/review-semantics-source/prompts/implementation-report-display-v3.md",
		"packaging/assets/user-config-seed/prompts/implementation-report-display-v3.md",
		"packaging/assets/managed-fixture/prompts/implementation-report-display-v3.md",
	}
	var canonical []byte
	for _, name := range paths {
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		if canonical == nil {
			canonical = data
		} else if !bytes.Equal(data, canonical) {
			t.Fatalf("%s differs from canonical prompt", name)
		}
	}
	text := string(canonical)
	for _, want := range []string{
		"`selected_focus` is `design-review`",
		"immediately after the report heading and before asking for obligation accounting",
		"The goal of this step is to complete the design revisions. Here “implementation” means making the brief’s revisions in the planning documents. Report completed document revisions separately from product verification that has not been performed.",
		"Distinguish implemented, verified, partial, failed and unperformed work.",
		"Wait for substantive operator facts and risk decisions.",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("report prompt missing %q", want)
		}
	}
}
