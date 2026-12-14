package run

import (
	"fmt"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

// A 64-role profile and 64 presented sources are both accepted. The ordered
// root step's typed input refs must fit the fixed per-entry limit without
// silently narrowing either accepted input envelope.
func TestRootStageInputsCoverAcceptedRolesAndSourcesWithinEntryBound(t *testing.T) {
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
	ref, err := storage.PutBlob([]byte("durable input"))
	if err != nil {
		t.Fatal(err)
	}
	configuration := mustBlob(t, storage, `{"configuration_resolution_schema":"chorus-review.configuration-resolution.v8"}`)
	state := State{Run: RunState{RunID: runID, Revision: 1, Status: "running"}, Configuration: ConfigurationState{Resolution: ArtifactRef{ArtifactType: ConfigurationResolutionArtifactV8, Content: configuration}, BundleBinding: ArtifactRef{Content: ref}, Catalogs: CatalogRefs{RootConfiguration: ref}}, SourcePackage: SourcePackage{ReviewBundleContent: ref, SourceBaseDir: "/tmp", SourceRecords: make([]SourceRecord, catalog.MaxPresentedSources)}}
	inputs := make([]ArtifactRef, 0, 10+catalog.MaxPresentedSources*4)
	for range 10 {
		inputs = append(inputs, ArtifactRef{ArtifactType: catalog.PromptContentArtifactType, Content: ref})
	}
	for i := range catalog.MaxPresentedSources {
		state.SourcePackage.SourceRecords[i] = SourceRecord{SourceRef: fmt.Sprintf("s%d", i), RequestAlias: fmt.Sprintf("S%d", i+1), ArtifactRole: "supplemental", Selection: SourceSelection{Kind: "file", ConfiguredPath: "missing.md"}, ComputedReadPath: "/tmp/missing.md", Materialization: Materialization{State: "materialized", Content: &ref, Diagnostics: []Diagnostic{}}}
		inputs = append(inputs, ArtifactRef{ArtifactType: AssignmentArtifactV1, Content: ref}, ArtifactRef{ArtifactType: AssignmentDecisionArtifactV1, Content: ref}, ArtifactRef{ArtifactType: request.ExecutorRequestSchemaV7, Content: ref}, ArtifactRef{ArtifactType: "chorus-review.source-content.v1", Content: ref})
	}
	state.Steps = []StepState{{StepRef: "review", StageRef: "review", Status: "running", Inputs: inputs}}
	_, captureRef, err := captureRootCreationV2(storage, state, nil, catalog.Prepared{})
	if err != nil {
		t.Fatal(err)
	}
	refs := []store.ContentRef{ref, ref, ref, ref, ref, ref, ref, configuration, ref, captureRef}
	if err := emitCreatedRunLogV2(writer, state, time.Unix(1, 0), refs, nil, catalog.Prepared{}); err != nil {
		t.Fatalf("accepted root stage input set cannot be logged: %v", err)
	}
	admitted, err := ReadReducedRunLogV2(storage, runDir)
	if err != nil || admitted.FirstUnreadable != nil || len(admitted.State.Steps["review"].Inputs) != len(inputs) {
		t.Fatalf("accepted root input replay failed: %v %+v", err, admitted.FirstUnreadable)
	}
	for position, entry := range admitted.Entries {
		if entry.Kind == "step_inputs_recorded" {
			assertIncompleteV2PrefixRefusesReopenedWriter(t, writer, storage, runDir, position+1, "initial inputs")
			return
		}
	}
	t.Fatal("root stage entry lacks its first bounded input batch")
}
