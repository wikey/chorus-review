package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
)

// dualWrittenBoundary now observes one log prefix and its derived state.
// The pre-deletion T058 report owns independent dual-written comparisons;
// this helper cannot export or claim new equivalence evidence.
type dualWrittenBoundary struct {
	Consumer, Boundary   string
	StateBytes, LogBytes []byte
	State                run.State
	Entries              []store.RunLogEntryV2
}

func captureDualWrittenBoundary(t *testing.T, runDir, consumer, boundary string) dualWrittenBoundary {
	t.Helper()
	if os.Getenv("SPEC046_REPLAY_CAPTURE_DIR") != "" {
		t.Fatal("paired state capture ended at T053; use the accepted pre-deletion T058 report")
	}
	reader, _, err := store.OpenReader(runDir)
	if err != nil {
		t.Fatal(err)
	}
	admitted, err := run.ReadReducedRunLogV2(reader, runDir)
	if err != nil || admitted.FirstUnreadable != nil || len(admitted.Entries) == 0 {
		t.Fatalf("%s/%s has no admitted log prefix: %v %+v", consumer, boundary, err, admitted.FirstUnreadable)
	}
	logBytes, err := os.ReadFile(filepath.Join(runDir, store.RunLogV2Name))
	if err != nil || !bytes.HasSuffix(logBytes, []byte{'\n'}) || admitted.Entries[len(admitted.Entries)-1].Sequence != len(admitted.Entries) {
		t.Fatalf("%s/%s log prefix is not complete: %v", consumer, boundary, err)
	}
	state := run.StateFromReducedRunLogV2(admitted.State)
	t.Logf("PREFIX_BOUNDARY consumer=%q boundary=%q sequence=%d status=%q", consumer, boundary, len(admitted.Entries), state.Run.Status)
	return dualWrittenBoundary{Consumer: consumer, Boundary: boundary, LogBytes: logBytes, State: state, Entries: admitted.Entries}
}
