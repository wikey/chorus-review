package configassets

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDesignReportScopePrompt(t *testing.T) {
	root := filepath.Join(productRoot(t), "config/review-semantics-source/prompts")
	read := func(name string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	defaultDisplay := read("implementation-report-display-v3.md")
	designDisplay := read("design-revision-report-display-v1.md")
	const heading = "# Report implementation facts\n\n"
	const scope = "Say this immediately after the report heading and before asking for obligation accounting:\n\n" +
		"> The goal of this step is to complete the design revisions. Here “implementation” means making the brief’s revisions in the planning documents. Report completed document revisions separately from product verification that has not been performed.\n\n"
	if !strings.HasPrefix(defaultDisplay, heading) || designDisplay != heading+scope+strings.TrimPrefix(defaultDisplay, heading) {
		t.Fatal("design display must lead with the unconditional scope and preserve the shared report instructions")
	}
}
