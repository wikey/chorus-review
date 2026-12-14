package run

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/store"
)

func TestAccepted64Role64SourceRootCarriesTypedRecoveryCallIdentityWithinEntryLimit(t *testing.T) {
	storage, _, err := store.OpenWriter(filepath.Join(t.TempDir(), "storage"))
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
	request, err := storage.PutBlob([]byte("request"))
	if err != nil {
		t.Fatal(err)
	}
	waveRef, err := storage.PutBlob([]byte("wave"))
	if err != nil {
		t.Fatal(err)
	}
	configuration := mustBlob(t, storage, `{"configuration_resolution_schema":"chorus-review.configuration-resolution.v8"}`)
	state := State{Run: RunState{RunID: runID, Revision: 1, Status: "running"}, Configuration: ConfigurationState{Resolution: ArtifactRef{ArtifactType: ConfigurationResolutionArtifactV8, Content: configuration}, BundleBinding: ArtifactRef{Content: request}, Catalogs: CatalogRefs{RootConfiguration: request}}, SourcePackage: SourcePackage{ReviewBundleContent: request, SourceBaseDir: "/sources", SourceRecords: make([]SourceRecord, catalog.MaxPresentedSources)}, AssignmentExecution: AssignmentExecutionState{NextAssignmentNumber: 65, Assignments: make([]AssignmentState, 0, 64), Waves: []AssignmentWaveState{{WaveRef: "review-wave-000001", ArtifactRef: waveRef, Status: "authorized"}}}}
	for i := range state.SourcePackage.SourceRecords {
		state.SourcePackage.SourceRecords[i] = SourceRecord{SourceRef: fmt.Sprintf("%04d%s", i, strings.Repeat("x", 4092)), RequestAlias: fmt.Sprintf("S%d", i+1), ArtifactRole: "supplemental", Selection: SourceSelection{Kind: "file", ConfiguredPath: "missing.md"}, ComputedReadPath: "/sources/missing.md", Materialization: Materialization{State: "unavailable", Diagnostics: []Diagnostic{{Code: "file_unavailable", Message: "source unavailable"}}}}
	}
	prepared := catalog.Prepared{Roles: make([]catalog.PreparedRole, 0, 64)}
	calls := make([]preparedCall, 0, 64)
	inputs := make([]ArtifactRef, 0, 64*3)
	for i := 0; i < 64; i++ {
		ref, err := storage.PutBlob([]byte(fmt.Sprintf("assignment-%d", i)))
		if err != nil {
			t.Fatal(err)
		}
		role := catalog.Role{RoleID: fmt.Sprintf("role-%02d", i)}
		target := catalog.ResolvedTarget{TargetRef: "target"}
		prepared.Roles = append(prepared.Roles, catalog.PreparedRole{Role: role, Targets: []catalog.ResolvedTarget{target}})
		calls = append(calls, preparedCall{RoleIndex: i, Role: role, Target: target, RequestRef: request, AssignmentRef: ref, WaveRef: waveRef})
		state.AssignmentExecution.Assignments = append(state.AssignmentExecution.Assignments, AssignmentState{AssignmentRef: fmt.Sprintf("assignment-%06d", i+1), AssignmentArtifactRef: ref, Status: "authorized", AttemptRefs: []store.ContentRef{}})
		for n := 0; n < 3; n++ {
			inputs = append(inputs, ArtifactRef{ArtifactType: fmt.Sprintf("captured-role-%d-input-%d", i, n), Content: request})
		}
	}
	state.Steps = []StepState{{StepRef: "review", StageRef: "review", Status: "running", Inputs: inputs, Attempts: []ArtifactRef{}, Outputs: []ArtifactRef{}, Diagnostics: []ArtifactRef{}}}
	_, anchor, err := captureRootCreationV2(storage, state, calls, prepared)
	if err != nil {
		t.Fatal(err)
	}
	refs := []store.ContentRef{request, request, request, request, request, request, request, configuration, request, waveRef, anchor}
	if err := emitCreatedRunLogV2(writer, state, time.Unix(1, 0), refs, calls, prepared); err != nil {
		t.Fatal(err)
	}
	admitted, err := ReadReducedRunLogV2(storage, runDir)
	if err != nil || admitted.FirstUnreadable != nil || len(admitted.State.Calls) != 64 || len(admitted.State.SourcePackage.SourceRecords) != 64 || len(admitted.State.Steps["review"].Inputs) != 192 {
		t.Fatalf("bounded full root lost exact facts: err=%v damage=%v calls=%d sources=%d inputs=%d", err, admitted.FirstUnreadable, len(admitted.State.Calls), len(admitted.State.SourcePackage.SourceRecords), len(admitted.State.Steps["review"].Inputs))
	}
	for i, call := range admitted.State.Calls {
		if call.Assignment != calls[i].AssignmentRef || call.Wave != waveRef {
			t.Fatalf("call %d lacks typed link: %+v", i, call)
		}
	}
}
