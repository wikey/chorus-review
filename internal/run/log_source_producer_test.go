package run

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/store"
)

func TestSourceRecordProducerCoversAcceptedLongIdentitiesOnBlockedRoot(t *testing.T) {
	storage, _, err := store.OpenWriter(t.TempDir() + "/storage")
	if err != nil {
		t.Fatal(err)
	}
	const runID = "77777777-7777-4777-8777-777777777777"
	writer, runDir, err := createRunFixture(storage, runID)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	storage, err = storage.BoundRun(runDir)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := storage.PutBlob([]byte(`{"configuration_resolution_schema":"chorus-review.configuration-resolution.v8"}`))
	if err != nil {
		t.Fatal(err)
	}
	state := State{Run: RunState{RunID: runID, Revision: 1, Status: "failed"}, Configuration: ConfigurationState{Resolution: ArtifactRef{ArtifactType: ConfigurationResolutionArtifactV8, Content: ref}, BundleBinding: ArtifactRef{Content: ref}, Catalogs: CatalogRefs{RootConfiguration: ref}}, SourcePackage: SourcePackage{ReviewBundleContent: ref, SourceBaseDir: "/tmp", SourceRecords: make([]SourceRecord, catalog.MaxPresentedSources)}}
	for index := range state.SourcePackage.SourceRecords {
		state.SourcePackage.SourceRecords[index] = SourceRecord{
			SourceRef: fmt.Sprintf("%04d%s", index, strings.Repeat("x", 4092)), RequestAlias: fmt.Sprintf("S%d", index+1), ArtifactRole: "supplemental", Selection: SourceSelection{Kind: "file", ConfiguredPath: "missing.md"}, ComputedReadPath: "/tmp/missing.md", Materialization: Materialization{State: "unavailable", Diagnostics: []Diagnostic{{Code: "file_unavailable", Message: "source unavailable"}}},
		}
	}
	state.Steps = []StepState{{StepRef: "review", StageRef: "review", Status: "failed", Inputs: []ArtifactRef{}, Attempts: []ArtifactRef{}, Outputs: []ArtifactRef{}, Diagnostics: []ArtifactRef{}}}
	_, captureRef, err := captureRootCreationV2(storage, state, nil, catalog.Prepared{})
	if err != nil {
		t.Fatal(err)
	}
	if err := emitCreatedRunLogV2(writer, state, time.Unix(1, 0), []store.ContentRef{ref, ref, ref, ref, ref, ref, ref, ref, ref, captureRef}, nil, catalog.Prepared{}); err != nil {
		t.Fatalf("accepted 64-source creation: %v", err)
	}
	admitted, err := ReadReducedRunLogV2(storage, runDir)
	if err != nil || admitted.FirstUnreadable != nil {
		t.Fatalf("accepted source metadata not replayable: %v %+v", err, admitted.FirstUnreadable)
	}
	if len(admitted.State.SourcePackage.SourceRecords) != catalog.MaxPresentedSources || !reflect.DeepEqual(admitted.State.SourcePackage.SourceRecords, state.SourcePackage.SourceRecords) || admitted.State.Status != "failed" {
		t.Fatalf("root replay omitted or reordered source metadata: count=%d", len(admitted.State.SourcePackage.SourceRecords))
	}
	fragments := 0
	for _, entry := range admitted.Entries {
		if entry.Kind == "source_recorded" {
			fragments++
			if len(entry.Refs) != 0 {
				t.Fatalf("unavailable source gained content: %+v", entry.Refs)
			}
		}
	}
	if fragments != catalog.MaxPresentedSources {
		t.Fatalf("expected one fragment for each 4096-byte source, got %d", fragments)
	}
}

func TestSourceRecordProducerSplitsOneAcceptedSourceAboveLineLimit(t *testing.T) {
	storage, _, err := store.OpenWriter(t.TempDir() + "/storage")
	if err != nil {
		t.Fatal(err)
	}
	const runID = "77777777-7777-4777-8777-777777777777"
	writer, runDir, err := createRunFixture(storage, runID)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	storage, err = storage.BoundRun(runDir)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := storage.PutBlob([]byte(`{"configuration_resolution_schema":"chorus-review.configuration-resolution.v8"}`))
	if err != nil {
		t.Fatal(err)
	}
	record := SourceRecord{SourceRef: strings.Repeat("x", store.MaxRunLogEntryBytes+1024), RequestAlias: "S1", ArtifactRole: "supplemental", Selection: SourceSelection{Kind: "file", ConfiguredPath: "missing.md"}, ComputedReadPath: "/tmp/missing.md", Materialization: Materialization{State: "unavailable", Diagnostics: []Diagnostic{{Code: "file_unavailable", Message: "missing"}}}}
	state := State{Run: RunState{RunID: runID, Revision: 1, Status: "failed"}, Configuration: ConfigurationState{Resolution: ArtifactRef{ArtifactType: ConfigurationResolutionArtifactV8, Content: ref}, BundleBinding: ArtifactRef{Content: ref}, Catalogs: CatalogRefs{RootConfiguration: ref}}, SourcePackage: SourcePackage{ReviewBundleContent: ref, SourceBaseDir: "/tmp", SourceRecords: []SourceRecord{record}}}
	state.Steps = []StepState{{StepRef: "review", StageRef: "review", Status: "failed", Inputs: []ArtifactRef{}, Attempts: []ArtifactRef{}, Outputs: []ArtifactRef{}, Diagnostics: []ArtifactRef{}}}
	_, captureRef, err := captureRootCreationV2(storage, state, nil, catalog.Prepared{})
	if err != nil {
		t.Fatal(err)
	}
	if err := emitCreatedRunLogV2(writer, state, time.Unix(1, 0), []store.ContentRef{ref, ref, ref, ref, ref, ref, ref, ref, ref, captureRef}, nil, catalog.Prepared{}); err != nil {
		t.Fatalf("accepted single oversized identity: %v", err)
	}
	admitted, err := ReadReducedRunLogV2(storage, runDir)
	if err != nil || admitted.FirstUnreadable != nil || len(admitted.State.SourcePackage.SourceRecords) != 1 || admitted.State.SourcePackage.SourceRecords[0].SourceRef != record.SourceRef {
		t.Fatalf("segmented accepted identity did not replay: %v %+v", err, admitted.FirstUnreadable)
	}
	if len(admitted.Entries) < 6 {
		t.Fatalf("oversized identity unexpectedly fit in one record: %d entries", len(admitted.Entries))
	}
	partial, err := ReduceRunLog(admitted.Entries[:3])
	if err != nil || !partial.SourceFragmentActive || len(partial.SourcePackage.SourceRecords) != 0 {
		t.Fatalf("fragment boundary cannot masquerade as a complete source: %+v err=%v", partial, err)
	}
	assertIncompleteV2PrefixRefusesReopenedWriter(t, writer, storage, runDir, 3, "source capture")
}
