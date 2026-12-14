package run

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

// storedReplayBoundary now observes a log prefix and its derived state. The
// accepted T058 fixtures are the last independent dual-written comparison;
// after state deletion these observations cannot establish equivalence.
type storedReplayBoundary struct {
	Consumer, Boundary   string
	StateBytes, LogBytes []byte
	State                State
	Entries              []store.RunLogEntryV2
}

func captureStoredReplayBoundary(t *testing.T, runDir, consumer, boundary string) storedReplayBoundary {
	t.Helper()
	if os.Getenv("SPEC046_REPLAY_CAPTURE_DIR") != "" {
		t.Fatal("paired state capture ended at T053; use the accepted pre-deletion T058 report")
	}
	reader, _, err := store.OpenReader(runDir)
	if err != nil {
		t.Fatal(err)
	}
	admitted, err := ReadReducedRunLogV2(reader, runDir)
	if err != nil || admitted.FirstUnreadable != nil || len(admitted.Entries) == 0 {
		t.Fatalf("%s/%s lacks a complete log prefix: %v %+v", consumer, boundary, err, admitted.FirstUnreadable)
	}
	logBytes, err := os.ReadFile(filepath.Join(runDir, store.RunLogV2Name))
	if err != nil || !bytes.HasSuffix(logBytes, []byte{'\n'}) || admitted.Entries[len(admitted.Entries)-1].Sequence != len(admitted.Entries) {
		t.Fatalf("%s/%s log bytes differ from admitted prefix: %v", consumer, boundary, err)
	}
	state := stateFromReducedRunLogV2(admitted.State)
	t.Logf("PREFIX_BOUNDARY consumer=%q boundary=%q sequence=%d status=%q", consumer, boundary, len(admitted.Entries), state.Run.Status)
	return storedReplayBoundary{Consumer: consumer, Boundary: boundary, LogBytes: logBytes, State: state, Entries: admitted.Entries}
}
