package run

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestReplayCapturedAssignmentExecution(t *testing.T) {
	dir := os.Getenv("SPEC046_REPLAY_CAPTURE_DIR")
	if dir == "" {
		t.Skip("set SPEC046_REPLAY_CAPTURE_DIR and generate on-build paired fixtures first")
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	count, mismatched := 0, 0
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
		stored := pair.State.AssignmentExecution
		actual := computed.AssignmentExecution
		if !reflect.DeepEqual(stored, actual) {
			mismatched++
			t.Logf("ASSIGNMENT_GAP consumer=%q boundary=%q stored=(%d,%d,%d) computed=(%d,%d,%d)", pair.Consumer, pair.Boundary, stored.NextAssignmentNumber, len(stored.Assignments), len(stored.Waves), actual.NextAssignmentNumber, len(actual.Assignments), len(actual.Waves))
		}
	}
	if count < 62 || mismatched != 0 {
		t.Fatalf("captured assignment replay remains incomplete: boundaries=%d differences=%d", count, mismatched)
	}
}
