package run

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

// Current run-local stores retain the same published immutable request bytes.
// Reusing that byte identity cannot turn an independent execution into a cache result.
func TestIdenticalCapturedRequestDispatchesFromTwoRunLocators(t *testing.T) {
	root := t.TempDir()
	counter := filepath.Join(root, "provider-launches")
	t.Setenv("CHORUS_FIXTURE_COUNT_FILE", counter)
	helper := buildFixture(t)
	selection, _ := fixtureSelection(t, root, helper, "review")
	storageRoot := filepath.Join(root, "storage")
	fixture := newCurrentReviewFixture(t, storageRoot, selection)
	first, err := (Service{}).Sing(context.Background(), fixture.Input)
	if err != nil || first.Run == nil {
		t.Fatalf("seed run=%#v err=%v", first, err)
	}
	second, err := (Service{}).Sing(context.Background(), fixture.Input)
	if err != nil || second.Run == nil || *first.Run == *second.Run {
		t.Fatalf("second run=%#v err=%v", second, err)
	}
	initial, err := os.ReadFile(counter)
	if err != nil {
		t.Fatal(err)
	}
	firstReader, _, err := store.OpenReader(*first.Run)
	if err != nil {
		t.Fatal(err)
	}
	firstState := readRunState(t, *first.Run)
	firstAttempt := readSingleReviewAttempt(t, *first.Run)
	canonical, err := firstReader.ReadBlob(firstAttempt.RequestRef)
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := request.DecodeCapturedExecutorRequestV8(canonical)
	if err != nil {
		t.Fatal(err)
	}
	resolution, err := readJSON[ConfigurationResolutionV8](firstReader, firstState.Configuration.Resolution.Content)
	if err != nil {
		t.Fatal(err)
	}
	reviewSchema, err := firstReader.ReadBlob(resolution.ReviewConstructionBinding.CanonicalReviewSchemaRef)
	if err != nil {
		t.Fatal(err)
	}
	binding, err := readJSON[BundleBindingV1](firstReader, firstState.Configuration.BundleBinding.Content)
	if err != nil {
		t.Fatal(err)
	}

	secondReader, _, err := store.OpenReader(*second.Run)
	if err != nil {
		t.Fatal(err)
	}
	copyRef, err := secondReader.PutBlob(canonical)
	if err != nil || copyRef != firstAttempt.RequestRef {
		t.Fatalf("request bytes differ between run locators: ref=%#v err=%v", copyRef, err)
	}
	readBack, err := secondReader.ReadBlob(copyRef)
	if err != nil || !bytes.Equal(canonical, readBack) {
		t.Fatalf("second run request differs: %v", err)
	}
	call := preparedCall{
		Role: catalog.Role{RoleID: envelope.RoleID}, Target: envelope.Target,
		Envelope: envelope, Canonical: canonical, RequestRef: copyRef,
		AssignmentRef: envelope.AssignmentRef, AssignmentDecisionRef: envelope.AssignmentDecisionRef,
		BundleBinding: binding,
	}
	if runtime.GOOS == "darwin" {
		assertIndependentOwnedRequest057(t, firstReader, *first.Run, firstAttempt.AttemptRef, reviewSchema, call)
	} else {
		for _, reader := range []*store.Store{firstReader, secondReader} {
			out := executeAttempt(context.Background(), reader, reviewSchema, call, time.Now().UTC(), &sync.Map{})
			if out.Err != nil || out.Attempt.ExecutionSource != "fresh" || out.Attempt.ProcessObservationRef == nil || out.Attempt.WrapperObservationRef == nil || out.Attempt.CacheRecordRef != nil || out.Attempt.SemanticCacheKeyRef != nil {
				t.Fatalf("identical request bypassed independent dispatch: %#v err=%v", out.Attempt, out.Err)
			}
			if _, err := reader.ReadBlob(*out.Attempt.ProcessObservationRef); err != nil {
				t.Fatal(err)
			}
		}
	}
	after, err := os.ReadFile(counter)
	if err != nil || !bytes.Equal(after, append(append([]byte{}, initial...), []byte("call\ncall\n")...)) {
		t.Fatalf("expected two new provider launches, before=%q after=%q err=%v", initial, after, err)
	}
	if _, err := os.Stat(filepath.Join(storageRoot, "cache")); !os.IsNotExist(err) {
		t.Fatalf("independent dispatch created a cache tree: %v", err)
	}
}

// Reuse the initial finite fixture's immutable pre-entry bytes, not its run
// identity, result or authority to launch. The two new prefixes are
// constructed fixtures. Entry, client execution and owner readback are real.
func assertIndependentOwnedRequest057(t *testing.T, seed *store.Store, seedDir, seedAttempt string, schema []byte, call preparedCall) {
	t.Helper()
	log, err := ReadReducedRunLogV2(seed, seedDir)
	if err != nil || log.FirstUnreadable != nil || len(log.State.Attempts) != 1 {
		t.Fatal("one captured Review entry required", err, log.FirstUnreadable)
	}
	a := log.State.Attempts[seedAttempt]
	if a.start == nil || a.start.Request != call.RequestRef || a.start.Assignment != call.AssignmentRef || a.start.Sequence <= 1 {
		t.Fatal("seed entry does not bind the exact request")
	}
	call.WaveRef, call.AttemptNumber = a.Wave, 1
	bindings := map[inference.NativeOwnerBinding]bool{}
	for i := 0; i < 2; i++ {
		func() {
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			storage, _, err := store.OpenWriter(filepath.Join(root, "storage"))
			if err != nil {
				t.Fatal(err)
			}
			id, err := newUUID()
			if err != nil || id == log.State.RunID {
				t.Fatal("distinct run identity required", err)
			}
			writer, dir, err := createRunFixture(storage, id)
			if err != nil {
				t.Fatal(err)
			}
			defer writer.Close()
			reader, err := storage.BoundRun(dir)
			if err != nil {
				t.Fatal(err)
			}
			admitted := newReducedRunLog()
			copied := map[store.ContentRef]bool{}
			for _, entry := range log.Entries[:a.start.Sequence-1] {
				for _, ref := range entry.Refs {
					if copied[ref] {
						continue
					}
					wire, err := seed.ReadBlob(ref)
					if err != nil {
						t.Fatal(err)
					}
					got, err := reader.PutBlob(wire)
					if err != nil || got != ref {
						t.Fatal("constructed test prefix changed captured bytes", err)
					}
					copied[ref] = true
				}
				if entry.Kind == "run_created" {
					facts := make(map[string]any, len(entry.Facts))
					for k, v := range entry.Facts {
						facts[k] = v
					}
					facts["run_id"] = id
					entry.Facts = facts
				}
				if _, err := writer.AppendRunLogV2(entry, nil, admitted.applyEntry); err != nil {
					t.Fatal(err)
				}
			}
			wire, err := reader.ReadBlob(call.RequestRef)
			if err != nil || !bytes.Equal(wire, call.Canonical) || len(admitted.Attempts) != 0 {
				t.Fatal("new run lost exact request bytes or borrowed an earlier attempt", err)
			}
			start := preparedNativeAttemptStart{stage: "review", step: "review", attempt: seedAttempt, target: call.Target.TargetRef, request: call.RequestRef, assignment: call.AssignmentRef, wave: call.WaveRef, catalog: true}
			at := time.Now().UTC()
			live := &nativeDispatchPreparation{attempt: seedAttempt, target: call.Target.TargetRef, client: call.Target.Client.ClientRef, request: call.RequestRef, catalog: true}
			live.enter = func(attempt inference.Attempt, assessment inference.LaunchAssessment) (inference.NativeOwnerBinding, error) {
				return enterPreparedNativeAttempt(writer, reader, dir, at, start, attempt, assessment)
			}
			out := executeAttempt(context.WithValue(t.Context(), nativeDispatchPreparationKey{}, live), reader, schema, call, at, &sync.Map{})
			if out.Err != nil || out.AdmissionOutcome != "accepted" || out.Attempt.ExecutionSource != "fresh" || out.Attempt.ProcessObservationRef == nil || out.Attempt.WrapperObservationRef == nil || out.Attempt.CacheRecordRef != nil || out.Attempt.SemanticCacheKeyRef != nil {
				t.Fatal("captured bytes did not dispatch a fresh native client", out.Err)
			}
			process, err := readJSON[inferenceProcessRecordV2](reader, *out.Attempt.ProcessObservationRef)
			if err != nil || process.Process == nil || !process.Process.Started || process.Nonce != live.binding.AttemptNonce || !live.supervisionJoined || out.Cleanup.Established() || live.binding.RunID != id || bindings[live.binding] {
				t.Fatal("did not observe distinct native execution ownership", err)
			}
			bindings[live.binding] = true
			if _, err := admitLiveNativeScope(writer, reader, dir, at, live); err != nil {
				t.Fatal(err)
			}
			after, err := ReadReducedRunLogV2(reader, dir)
			row := after.State.Attempts[seedAttempt]
			if err != nil || after.FirstUnreadable != nil || len(after.State.Attempts) != 1 || row.Request == nil || *row.Request != call.RequestRef || row.nativeScope == nil || !row.nativeScope.matches(live.binding) || !row.nativeScope.SupervisionJoined {
				t.Fatal("distinct run lost its owned result evidence", err, after.FirstUnreadable)
			}
			if _, err := os.Stat(filepath.Join(storage.Root(), "cache")); !os.IsNotExist(err) {
				t.Fatal("native request reuse created a cache tree", err)
			}
		}()
	}
}
