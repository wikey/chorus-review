package run

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

func TestRecoveryStopSurvivesCompleteAnswerLineWithoutStoredState(t *testing.T) {
	f := setupMixedRecoveryFixtureWithModes(t, map[string]string{"systems_architect": "ballot-invalid"})
	id := f.interaction
	stopped, err := submitReviewCue(t, f.run, id, map[string]any{"response_schema": fixtureRecoveryResponseSchema(t, fixturePendingRecovery(t, f.run, id)), "action": "stop"})
	if err != nil || stopped.Status == nil || *stopped.Status != "failed" {
		t.Fatalf("stop=%+v err=%v", stopped, err)
	}
	captureStoredReplayBoundary(t, f.run, "Service.Cue", "recovery/stop")
	admitted, err := ReadReducedRunLogV2(f.reader, f.run)
	if err != nil || admitted.FirstUnreadable != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(f.run, store.RunLogV2Name)
	wire, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	cut := 0
	for index, entry := range admitted.Entries {
		if entry.Kind == "interaction_answered" && entry.Facts["interaction_id"] == id {
			cut = index + 1
			break
		}
	}
	if cut == 0 {
		t.Fatal("native stop lacks its complete answer line")
	}
	// Legal-log rewind of genuine current native bytes, not a death claim.
	if err := os.WriteFile(logPath, bytes.Join(bytes.SplitAfter(wire, []byte{'\n'})[:cut], nil), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(f.run, "state.yaml")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	prefix, err := ReadReducedRunLogV2(f.reader, f.run)
	if err != nil || prefix.FirstUnreadable != nil || prefix.State.Status != "failed" || prefix.State.PendingInteraction != nil || len(prefix.State.Attempts) != len(admitted.State.Attempts) {
		t.Fatal("complete stop line lost its decision", err)
	}
	resumed, err := (Service{}).Continue(context.Background(), f.run)
	if err != nil || resumed.Status == nil || *resumed.Status != "failed" {
		t.Fatalf("stop reopened as active: %+v %v", resumed, err)
	}
}
