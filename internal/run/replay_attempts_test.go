package run

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// Compare exact attempted parent/auxiliary artifacts at every paired current-
// build read boundary, including two sides of a quiescence publication.
func TestReplayCapturedStepAttempts(t *testing.T) {
	dir := os.Getenv("SPEC046_REPLAY_CAPTURE_DIR")
	if dir == "" {
		t.Skip("set SPEC046_REPLAY_CAPTURE_DIR and generate on-build paired fixtures first")
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	count, differences := 0, 0
	for _, file := range files {
		if file.IsDir() || filepath.Ext(file.Name()) != ".json" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, file.Name()))
		if err != nil {
			t.Fatal(err)
		}
		var pair storedReplayBoundary
		if err := json.Unmarshal(data, &pair); err != nil {
			t.Fatal(err)
		}
		computed, err := ReduceRunLog(pair.Entries)
		if err != nil {
			t.Fatalf("%s/%s: %v", pair.Consumer, pair.Boundary, err)
		}
		count++
		for _, step := range pair.State.Steps {
			actual, exists := computed.Steps[step.StepRef]
			if !exists || !reflect.DeepEqual(actual.Attempts, step.Attempts) {
				differences++
				t.Logf("ATTEMPT_GAP consumer=%q boundary=%q step=%q stored=%d computed=%d", pair.Consumer, pair.Boundary, step.StepRef, len(step.Attempts), len(actual.Attempts))
			}
		}
	}
	if count < 62 || differences != 0 {
		t.Fatalf("captured attempt replay remains incomplete: boundaries=%d differences=%d", count, differences)
	}
}
