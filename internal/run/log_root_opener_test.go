package run

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

func TestNextWriterOpenerUsesCapturedV2RootWithoutStoredState(t *testing.T) {
	for _, prefix := range []bool{false, true} {
		name := "complete-log"
		if prefix {
			name = "interrupted-root"
		}
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			selection, _ := fixtureSelection(t, root, buildFixture(t), "review")
			result, err := (Service{NewID: func() (string, error) { return testRunID, nil }}).Sing(context.Background(), newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection).Input)
			if err != nil || result.Run == nil {
				t.Fatalf("sing=%+v err=%v", result, err)
			}
			runDir := *result.Run
			storage, _, err := store.OpenReader(runDir)
			if err != nil {
				t.Fatal(err)
			}
			full, err := ReadReducedRunLogV2(storage, runDir)
			if err != nil || full.FirstUnreadable != nil {
				t.Fatalf("full log: %v, %v", err, full.FirstUnreadable)
			}
			original := stateFromReducedRunLogV2(full.State)
			if prefix {
				stop := 1
				for i, e := range full.Entries {
					if e.Kind == "source_recorded" || e.Kind == "step_inputs_recorded" {
						stop = i + 1
						break
					}
				}
				logPath := filepath.Join(runDir, store.RunLogV2Name)
				wire, err := os.ReadFile(logPath)
				if err != nil {
					t.Fatal(err)
				}
				lines := bytes.SplitAfter(wire, []byte{'\n'})
				if err := os.WriteFile(logPath, bytes.Join(lines[:stop], nil), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := os.Lstat(filepath.Join(runDir, "state.yaml")); !os.IsNotExist(err) {
				t.Fatalf("obsolete state cache exists: %v", err)
			}
			writer, _, recovered, _, _, err := openLockedRun(runDir)
			if err != nil {
				t.Fatalf("no-state opener: %v", err)
			}
			defer writer.Close()
			if !prefix && !reflect.DeepEqual(recovered, original) {
				t.Fatalf("reopened complete prefix changed projection: recovered=%+v original=%+v", recovered, original)
			}
			if prefix && (recovered.Run.RunID != original.Run.RunID || recovered.Run.Status != "running" || len(recovered.Steps) != 1 || recovered.Steps[0].StepRef != "review" || !reflect.DeepEqual(recovered.Steps[0].Inputs, original.Steps[0].Inputs) || !reflect.DeepEqual(recovered.SourcePackage.SourceRecords, original.SourcePackage.SourceRecords)) {
				t.Fatalf("repaired initial root was not reconstructed: %+v", recovered)
			}
		})
	}
}
