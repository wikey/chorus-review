package run

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

// rewriteCapturedV2Ref tests digest-valid but semantically inconsistent log
// claims. These are explicitly test-owned fixtures; production never rewrites
// an admitted log. Root configuration changes must preserve the root capture
// ref and the typed run_configured relationship.
func rewriteCapturedV2Ref(t *testing.T, runDir string, original, changed store.ContentRef, rootConfiguration bool) {
	t.Helper()
	path := filepath.Join(runDir, store.RunLogV2Name)
	prior, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.WriteFile(path, prior, 0600); err != nil {
			t.Errorf("restore v2 fixture: %v", err)
		}
	})
	lines := bytes.SplitAfter(prior, []byte{'\n'})
	oldJSON, err := json.Marshal(original)
	if err != nil {
		t.Fatal(err)
	}
	newJSON, err := json.Marshal(changed)
	if err != nil {
		t.Fatal(err)
	}
	mutated := false
	for i, line := range lines {
		if len(line) == 0 {
			continue
		}
		var entry store.RunLogEntryV2
		if err := json.Unmarshal(line, &entry); err != nil {
			t.Fatal(err)
		}
		if rootConfiguration && i > 1 || !rootConfiguration && i <= 1 {
			continue
		}
		updated := bytes.ReplaceAll(line, oldJSON, newJSON)
		if !bytes.Equal(updated, line) {
			lines[i] = updated
			mutated = true
		}
		if rootConfiguration && i == 1 {
			// run_configured repeats the configuration digest in its facts.
			lines[i] = bytes.ReplaceAll(lines[i], []byte(original.BlobRef), []byte(changed.BlobRef))
		}
	}
	if !mutated {
		t.Fatal("fixture contains no selected captured ref")
	}
	if err := os.WriteFile(path, bytes.Join(lines, nil), 0600); err != nil {
		t.Fatal(err)
	}
}
