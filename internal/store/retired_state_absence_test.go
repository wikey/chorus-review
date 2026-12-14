package store

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Historical state.yaml is read only as a predecessor header by the run
// opener. Current store code must not offer a state/log publication path.
func TestRetiredStatePublicationAndSnapshotAreAbsent(t *testing.T) {
	_, here, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("source path unavailable")
	}
	dir := filepath.Dir(here)
	if _, err := os.Lstat(filepath.Join(dir, "snapshot.go")); !os.IsNotExist(err) {
		t.Fatalf("legacy state snapshot remains: %v", err)
	}
	for _, check := range []struct {
		file   string
		absent []string
	}{
		{"store.go", []string{"func (w *RunWriter) Publish(", "func (s *Store) CreateRun(", "func decodeLogPrefix(", "func validLogKind(", "func readLogPrefix("}},
		{"report.go", []string{"func PublishReport("}},
	} {
		data, err := os.ReadFile(filepath.Join(dir, check.file))
		if err != nil {
			t.Fatal(err)
		}
		for _, symbol := range check.absent {
			if strings.Contains(string(data), symbol) {
				t.Errorf("%s retains %s", check.file, symbol)
			}
		}
	}
}
