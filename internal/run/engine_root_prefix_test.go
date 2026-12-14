package run

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

func currentPublishedRootFixture(t *testing.T) (string, *store.Store, AdmittedRunLogV2) {
	t.Helper()
	root := t.TempDir()
	selected, _ := fixtureSelection(t, root, buildFixture(t), "review")
	selected.Profile.FramingChorus, selected.Profile.OptionsChorus, selected.Deliberation = nil, nil, nil
	initial, err := (Service{}).Sing(context.Background(), newCurrentReviewFixture(t, filepath.Join(root, "storage"), selected).Input)
	if err != nil || initial.Run == nil {
		t.Fatal("genuine current root", err)
	}
	reader := mustReader(t, *initial.Run)
	log, err := ReadReducedRunLogV2(reader, *initial.Run)
	// The Review-only run completes factually during sing: the published root
	// construction stays captured and the run reaches its terminal output
	// instead of parking a candidate for approval.
	published := stateFromReducedRunLogV2(log.State)
	if err != nil || log.FirstUnreadable != nil || log.State.RootCaptureRef == nil || published.Terminal == nil || published.ReviewControl.CompletedReviewRef == nil || published.ReviewControl.ApprovedReviewRecordRef != nil {
		t.Fatal("genuine published root has no actual construction/completed boundary", err)
	}
	return *initial.Run, reader, log
}

func TestPublishedCurrentRootDoesNotReopenInitialConstruction(t *testing.T) {
	// The approve-era "adjusted" cell submitted a review-control adjust_roles
	// cue to the parked candidate; a factually completed run parks nothing, and
	// unresolved-failure adjustment moves to slice 3's recovery surface.
	for _, fault := range []string{"unchanged", "missing", "malformed", "changed"} {
		t.Run(fault, func(t *testing.T) {
			path, reader, before := currentPublishedRootFixture(t)
			capture := *before.State.RootCaptureRef
			original, err := reader.ReadBlob(capture)
			if err != nil {
				t.Fatal(err)
			}
			file, err := reader.BlobPath(capture)
			if err != nil {
				t.Fatal(err)
			}
			if fault != "unchanged" {
				if err := os.Remove(file); err != nil {
					t.Fatal(err)
				}
				if fault != "missing" && fault != "adjusted" {
					wire := []byte("malformed initial construction")
					if fault == "changed" {
						wire = bytes.Replace(original, []byte(before.State.RunID), []byte("different-run-identity"), 1)
					}
					if err := os.WriteFile(file, wire, 0400); err != nil {
						t.Fatal(err)
					}
				}
			}
			snapshot := waveManagedSnapshot(t, path)
			result, err := (Service{}).Continue(context.Background(), path)
			if err != nil || result.PendingInteraction != nil {
				t.Fatal("already-published root reopened construction input", err)
			}
			after, err := ReadReducedRunLogV2(reader, path)
			if err != nil || after.FirstUnreadable != nil || !reflect.DeepEqual(snapshot, waveManagedSnapshot(t, path)) || !reflect.DeepEqual(before.State, after.State) {
				t.Fatal("published root changed current authority or repeated effects", err)
			}
		})
	}
}

// These cuts are controlled legal durable prefixes, not controller-death or
// arbitrary-provider qualification. The missing tail still requires its input.
func TestIncompleteCurrentRootRetainsRequiredConstructionTail(t *testing.T) {
	for _, missing := range []bool{false, true} {
		name := "available"
		if missing {
			name = "missing"
		}
		t.Run(name, func(t *testing.T) {
			path, reader, log := currentPublishedRootFixture(t)
			file := filepath.Join(path, store.RunLogV2Name)
			wire, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			lines := bytes.SplitAfter(wire, []byte{'\n'})
			if len(lines) < 3 {
				t.Fatal("native root has no configured prefix")
			}
			if err := os.WriteFile(file, bytes.Join(lines[:2], nil), 0600); err != nil {
				t.Fatal(err)
			}
			captured, err := readJSON[rootConstructionV2](reader, *log.State.RootCaptureRef)
			if err != nil {
				t.Fatal(err)
			}
			if missing {
				capture, err := reader.BlobPath(*log.State.RootCaptureRef)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(capture); err != nil {
					t.Fatal(err)
				}
			}
			before := waveManagedSnapshot(t, path)
			writer, _, state, _, _, err := openLockedRun(path)
			if missing {
				if err == nil {
					writer.Close()
					t.Fatal("missing required root-tail construction was rebuilt without input")
				}
				if !errors.Is(err, os.ErrNotExist) {
					t.Fatal("required physical root-tail fault replaced", err)
				}
				if !reflect.DeepEqual(before, waveManagedSnapshot(t, path)) {
					t.Fatal("missing root-tail input appended effects")
				}
				return
			}
			if err != nil {
				t.Fatal("genuine missing root suffix failed", err)
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			after, err := ReadReducedRunLogV2(reader, path)
			if err != nil || after.FirstUnreadable != nil || len(after.Entries) <= 2 || len(after.State.Attempts) != 0 || len(after.State.Calls) != len(captured.Calls) || reviewStep(&state) == nil || len(state.SourcePackage.SourceRecords) != after.State.ExpectedSources {
				t.Fatal("root-tail construction dispatched or lost actual source/input authority", err)
			}
		})
	}
}
