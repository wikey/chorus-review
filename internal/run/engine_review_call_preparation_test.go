package run

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/store"
)

func TestReviewCallCapturedPreparationIsPrivate(t *testing.T) {
	root := t.TempDir()
	selected, _ := fixtureSelection(t, root, buildFixture(t), "review")
	fixture := newCurrentReviewFixture(t, filepath.Join(root, "storage"), selected)
	initial, err := (Service{}).Sing(context.Background(), fixture.Input)
	if err != nil || initial.Run == nil {
		t.Fatalf("current Review fixture: %+v %v", initial, err)
	}
	path := *initial.Run
	state := readRunState(t, path)
	reader := mustReader(t, path)
	prepared, sources, err := restorePreparedV8(reader, state, *reviewStep(&state))
	if err != nil {
		t.Fatal(err)
	}
	role := prepared.Roles[0]
	before := waveManagedSnapshot(t, path)
	call, blobs, err := prepareReviewCallBytesV8(reader, prepared, sources, state.Configuration.Resolution.Content, 0, 0, state.AssignmentExecution.NextAssignmentNumber, 2, role.Role, role.Targets[0], "", "", nil, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, waveManagedSnapshot(t, path)) {
		t.Fatal("private Review construction wrote managed state")
	}
	if len(blobs) < 3 || call.Envelope.SchemaVersion != 8 || call.RequestRef.BlobRef == "" || call.AssignmentRef.BlobRef == "" || call.AssignmentDecisionRef.BlobRef == "" {
		t.Fatalf("incomplete private Review construction: %+v blobs=%d", call, len(blobs))
	}
	foundRequest, foundAssignment, foundDecision := false, false, false
	for _, blob := range blobs {
		if framingRecoveryRecordRef(blob.Wire) != blob.Ref {
			t.Fatal("private body differs from prepared content coordinate")
		}
		foundRequest = foundRequest || blob.Ref == call.RequestRef
		foundAssignment = foundAssignment || blob.Ref == call.AssignmentRef
		foundDecision = foundDecision || blob.Ref == call.AssignmentDecisionRef
	}
	if !foundRequest || !foundAssignment || !foundDecision {
		t.Fatal("private constructor omitted assignment/decision/request bytes")
	}
	if _, err := reader.ReadBlob(call.RequestRef); err == nil {
		t.Fatal("private new Review request was published")
	}
	inputCalls := []preparedCall{call}
	lookup := func(ref store.ContentRef) (AssignmentV1, error) {
		for _, blob := range blobs {
			if blob.Ref == ref {
				var value AssignmentV1
				if err := json.Unmarshal(blob.Wire, &value); err != nil {
					return value, err
				}
				return value, nil
			}
		}
		return AssignmentV1{}, errors.New("required private assignment missing")
	}
	interaction := "private-adjustment"
	family, err := prepareReviewFamilyBytes(prepared.Profile.ReviewChorus.MaxParallelCalls, "review-control-private", inputCalls, []store.ContentRef{call.AssignmentRef}, "review_control", &interaction, time.Now().UTC(), lookup)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, waveManagedSnapshot(t, path)) || inputCalls[0].WaveRef != call.WaveRef {
		t.Fatal("private family wrote managed state or mutated caller calls")
	}
	if family.Plan == nil || family.Plan.AssignmentWaveRef != family.WaveRef || len(family.Blobs) != 2 || len(family.Calls) != 1 || family.Calls[0].WaveRef != family.WaveRef || family.Plan.Batches[0].Calls[0].AssignmentRef != call.AssignmentRef {
		t.Fatal("private family lost exact wave/plan/member coordinates")
	}
	for _, blob := range family.Blobs {
		if framingRecoveryRecordRef(blob.Wire) != blob.Ref {
			t.Fatal("private family body differs from selected reference")
		}
		if _, err := reader.ReadBlob(blob.Ref); err == nil {
			t.Fatal("private family published new wave/plan")
		}
	}
	if _, err := prepareReviewFamilyBytes(0, "missing-private", inputCalls, nil, "profile_policy", nil, time.Now().UTC(), func(store.ContentRef) (AssignmentV1, error) {
		return AssignmentV1{}, errors.New("required private assignment missing")
	}); err == nil {
		t.Fatal("missing private assignment was inferred")
	}
	if !reflect.DeepEqual(before, waveManagedSnapshot(t, path)) {
		t.Fatal("missing private assignment caused writes")
	}
	resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
	if err != nil {
		t.Fatal(err)
	}
	schemaPath, err := reader.BlobPath(resolution.ReviewConstructionBinding.GenerationProjectionRef)
	if err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(schemaPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(schemaPath); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.WriteFile(schemaPath, original, 0600); err != nil {
			t.Error(err)
		}
	})
	missing := waveManagedSnapshot(t, path)
	if _, _, err := prepareReviewCallBytesV8(reader, prepared, sources, state.Configuration.Resolution.Content, 0, 0, state.AssignmentExecution.NextAssignmentNumber, 2, role.Role, role.Targets[0], "", "", nil, nil, ""); err == nil {
		t.Fatal("required captured schema loss became a private reconstruction opportunity")
	}
	if !reflect.DeepEqual(missing, waveManagedSnapshot(t, path)) {
		t.Fatal("required captured schema fault wrote private construction")
	}
}
