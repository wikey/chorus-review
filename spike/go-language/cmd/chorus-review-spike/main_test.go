package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestDecisionCommandWritesBothReports(t *testing.T) {
	dir := t.TempDir()
	jsonPath := filepath.Join(dir, "go-decision.json")
	markdownPath := filepath.Join(dir, "go-decision.md")
	cmd := exec.Command("go", "run", ".", "decision",
		"--input", "../../testdata/decision/early-rejection-template.json",
		"--json-out", jsonPath,
		"--markdown-out", markdownPath,
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("decision failed: %v\n%s", err, out)
	}
	if len(out) != 0 {
		t.Fatalf("unexpected command output: %q", out)
	}
	for _, path := range []string{jsonPath, markdownPath} {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), "python_fallback") {
			t.Fatalf("%s does not select Python", path)
		}
	}
}
