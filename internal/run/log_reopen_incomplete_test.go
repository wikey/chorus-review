package run

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

// Retain only complete, already fsynced entries in an isolated test run. This
// models a process stop between two log appends, not an invalid partial line.
func assertIncompleteV2PrefixRefusesReopenedWriter(t *testing.T, writer *store.RunWriter, storage *store.Store, runDir string, entries int, reason string) {
	t.Helper()
	path := filepath.Join(runDir, store.RunLogV2Name)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.SplitAfter(data, []byte{'\n'})
	if entries < 1 || entries >= len(lines)-1 {
		t.Fatalf("invalid crash point %d of %d complete entries", entries, len(lines)-1)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, bytes.Join(lines[:entries], nil), 0600); err != nil {
		t.Fatal(err)
	}
	reopened, err := store.OpenRunWriter(runDir)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	partial, err := ReadReducedRunLogV2(storage, runDir)
	if err != nil || partial.FirstUnreadable != nil || len(partial.Entries) != entries {
		t.Fatalf("complete durable prefix should remain inspectable: %+v err=%v", partial.FirstUnreadable, err)
	}
	if producer, err := runLogProducerFor(reopened, storage, runDir); producer != nil || err == nil || !strings.Contains(err.Error(), reason) {
		t.Fatalf("reopened writer accepted incomplete %s capture: producer=%v err=%v", reason, producer, err)
	}
	if reopened.RunLogV2Session() != nil {
		t.Fatal("incomplete prefix bound an executable session")
	}
}
