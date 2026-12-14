package run

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/store"
)

func TestRootCaptureRepairRefusesMissingOrContradictoryDurableInput(t *testing.T) {
	for _, removeAnchor := range []bool{false, true} {
		t.Run(map[bool]string{false: "contradictory fact", true: "missing capture"}[removeAnchor], func(t *testing.T) {
			storage, _, err := store.OpenWriter(filepath.Join(t.TempDir(), "storage"))
			if err != nil {
				t.Fatal(err)
			}
			writer, runDir, err := createRunFixture(storage, "66666666-6666-4666-8666-666666666666")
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
			source := SourceRecord{SourceRef: strings.Repeat("s", store.MaxRunLogEntryBytes+1024), RequestAlias: "S1", ArtifactRole: "supplemental", Selection: SourceSelection{Kind: "file", ConfiguredPath: "missing"}, ComputedReadPath: "/original/missing", Materialization: Materialization{State: "unavailable", Diagnostics: []Diagnostic{{Code: "file_unavailable", Message: "unavailable"}}}}
			state := State{Run: RunState{RunID: "66666666-6666-4666-8666-666666666666", Revision: 1, Status: "failed"}, Configuration: ConfigurationState{Resolution: ArtifactRef{ArtifactType: ConfigurationResolutionArtifactV8, Content: ref}, BundleBinding: ArtifactRef{Content: ref}, Catalogs: CatalogRefs{RootConfiguration: ref}}, SourcePackage: SourcePackage{ReviewBundleContent: ref, SourceBaseDir: "/original", SourceRecords: []SourceRecord{source}}, AssignmentExecution: AssignmentExecutionState{NextAssignmentNumber: 1, Assignments: []AssignmentState{}, Waves: []AssignmentWaveState{}}, Steps: []StepState{{StepRef: "review", StageRef: "review", Status: "failed", Inputs: []ArtifactRef{}, Attempts: []ArtifactRef{}, Outputs: []ArtifactRef{}, Diagnostics: []ArtifactRef{}}}}
			_, anchor, err := captureRootCreationV3(storage, state, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			if err := emitCreatedRunLogV3(writer, state, time.Unix(1, 0), []store.ContentRef{ref, ref, ref, ref, ref, ref, ref, ref, ref, anchor}, nil, nil); err != nil {
				t.Fatal(err)
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(runDir, store.RunLogV2Name)
			wire, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			lines := bytes.SplitAfter(wire, []byte{'\n'})
			if len(lines) < 5 {
				t.Fatalf("source should span multiple entries: %d", len(lines))
			}
			if removeAnchor {
				blobPath, err := storage.BlobPath(anchor)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(blobPath); err != nil {
					t.Fatal(err)
				}
			} else {
				var entry store.RunLogEntryV2
				if err := json.Unmarshal(lines[2], &entry); err != nil {
					t.Fatal(err)
				}
				entry.Facts["fragment"] = "Zm9yZ2Vk" // valid base64, false captured bytes
				changed, err := json.Marshal(entry)
				if err != nil {
					t.Fatal(err)
				}
				lines[2] = append(changed, '\n')
			}
			if err := os.WriteFile(path, bytes.Join(lines[:3], nil), 0600); err != nil {
				t.Fatal(err)
			}
			reopened, err := store.OpenRunWriter(runDir)
			if err != nil {
				t.Fatal(err)
			}
			defer reopened.Close()
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			repairErr := resumeIncompleteRootCaptureRunLogV2(reopened, storage, runDir)
			if repairErr == nil || removeAnchor && !errors.Is(repairErr, os.ErrNotExist) || !removeAnchor && !strings.Contains(repairErr.Error(), "captured root facts contradict") {
				t.Fatalf("missing/contradictory capture did not reach its owning refusal: %v", repairErr)
			}
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(before, after) || reopened.RunLogV2Session() != nil {
				t.Fatalf("repair refusal mutated log or session: err=%v", err)
			}
		})
	}
}
