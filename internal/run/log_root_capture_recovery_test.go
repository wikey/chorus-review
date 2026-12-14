package run

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/store"
)

func TestReopenRootCaptureBetweenDurableFragmentsOrInitialInputBatches(t *testing.T) {
	for _, tc := range []struct {
		name, stopKind string
		failed         bool
	}{
		{"after-created", "run_created", false}, {"source-fragment", "source_recorded", true}, {"initial-input-batch", "step_inputs_recorded", false}, {"v8-after-created", "run_created", false}, {"v8-initial-input-batch", "step_inputs_recorded", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			storage, _, err := store.OpenWriter(filepath.Join(t.TempDir(), "storage"))
			if err != nil {
				t.Fatal(err)
			}
			const runID = "66666666-6666-4666-8666-666666666666"
			writer, runDir, err := createRunFixture(storage, runID)
			if err != nil {
				t.Fatal(err)
			}
			storage, err = storage.BoundRun(runDir)
			if err != nil {
				t.Fatal(err)
			}
			ref, err := storage.PutBlob([]byte(`{"configuration_resolution_schema":"chorus-review.configuration-resolution.v8"}`))
			if err != nil {
				t.Fatal(err)
			}
			state := State{Run: RunState{RunID: runID, Revision: 1, Status: "running"}, Configuration: ConfigurationState{Resolution: ArtifactRef{ArtifactType: ConfigurationResolutionArtifactV8, Content: ref}, BundleBinding: ArtifactRef{Content: ref}, Catalogs: CatalogRefs{RootConfiguration: ref}}, SourcePackage: SourcePackage{ReviewBundleContent: ref, SourceBaseDir: "/captured", SourceRecords: []SourceRecord{}}, AssignmentExecution: AssignmentExecutionState{NextAssignmentNumber: 1, Assignments: []AssignmentState{}, Waves: []AssignmentWaveState{}}}
			inputs := make([]ArtifactRef, 0, 64)
			for i := 0; i < 64; i++ {
				inputs = append(inputs, ArtifactRef{ArtifactType: fmt.Sprintf("captured-input-%d", i), Content: ref})
			}
			if tc.failed {
				state.Run.Status = "failed"
				state.SourcePackage.SourceRecords = []SourceRecord{{SourceRef: strings.Repeat("r", store.MaxRunLogEntryBytes+1024), RequestAlias: "S1", ArtifactRole: "supplemental", Selection: SourceSelection{Kind: "file", ConfiguredPath: "missing.md"}, ComputedReadPath: "/captured/missing.md", Materialization: Materialization{State: "unavailable", Diagnostics: []Diagnostic{{Code: "file_unavailable", Message: "captured unavailable"}}}}}
				state.Steps = []StepState{{StepRef: "review", StageRef: "review", Status: "failed", Inputs: inputs, Attempts: []ArtifactRef{}, Outputs: []ArtifactRef{}, Diagnostics: []ArtifactRef{}}}
			} else {
				state.Steps = []StepState{{StepRef: "review", StageRef: "review", Status: "running", Inputs: inputs, Attempts: []ArtifactRef{}, Outputs: []ArtifactRef{}, Diagnostics: []ArtifactRef{}}}
			}
			capture, captureRef, err := captureRootCreationV3(storage, state, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			refs := []store.ContentRef{ref, ref, ref, ref, ref, ref, ref, ref, ref, captureRef}
			err = emitCreatedRunLogV3(writer, state, time.Unix(1, 0), refs, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			full, err := storage.ReadRunLogV2(runDir)
			if err != nil || full.FirstUnreadable != nil {
				t.Fatalf("full root: %v %+v", err, full.FirstUnreadable)
			}
			stopAt := 0
			for i, entry := range full.Entries {
				if entry.Kind == tc.stopKind {
					stopAt = i + 1
					break
				}
			}
			if stopAt == 0 {
				t.Fatal("no bounded root capture entry")
			}
			wire, err := os.ReadFile(filepath.Join(runDir, store.RunLogV2Name))
			if err != nil {
				t.Fatal(err)
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			lines := bytes.SplitAfter(wire, []byte{'\n'})
			if err := os.WriteFile(filepath.Join(runDir, store.RunLogV2Name), bytes.Join(lines[:stopAt], nil), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(runDir, "state.yaml")); !os.IsNotExist(err) {
				t.Fatalf("test should have no stored state: %v", err)
			}
			reopened, err := store.OpenRunWriter(runDir)
			if err != nil {
				t.Fatal(err)
			}
			defer reopened.Close()
			if err := resumeIncompleteRootCaptureRunLogV2(reopened, storage, runDir); err != nil {
				t.Fatalf("log-only root repair: %v", err)
			}
			admitted, err := ReadReducedRunLogV2(storage, runDir)
			if err != nil || admitted.FirstUnreadable != nil || len(admitted.Entries) != len(full.Entries) || !reflect.DeepEqual(admitted.State.SourcePackage.SourceRecords, capture.SourceRecords) || !reflect.DeepEqual(admitted.State.Steps["review"].Inputs, inputs) {
				t.Fatalf("recovered exact captured root facts: entries=%d want=%d err=%v damage=%v", len(admitted.Entries), len(full.Entries), err, admitted.FirstUnreadable)
			}
			if admitted.State.Configuration.Resolution.ArtifactType != ConfigurationResolutionArtifactV8 {
				t.Fatalf("root reducer lost typed configuration fact: %s", admitted.State.Configuration.Resolution.ArtifactType)
			}
			if admitted.State.Status != state.Run.Status || (tc.failed && admitted.State.Steps["review"].Status != "failed") {
				t.Fatalf("repaired root changed outcome: %+v", admitted.State)
			}
		})
	}
}
