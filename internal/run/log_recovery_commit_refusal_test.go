package run

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

func TestCapturedRecoveryMissingTrustAnchorRefusesWithoutAppending(t *testing.T) {
	f := setupMixedRecoveryFixture(t)
	if _, err := submitReviewCue(t, f.run, f.interaction, fixtureMixedRecoveryAcceptedAnswer(f)); err != nil {
		t.Fatal(err)
	}
	admitted, err := ReadReducedRunLogV2(f.reader, f.run)
	if err != nil {
		t.Fatal(err)
	}
	capture := admitted.State.Interactions[f.interaction].Capture
	if capture == nil {
		t.Fatal("no accepted capture")
	}
	wire, err := os.ReadFile(filepath.Join(f.run, store.RunLogV2Name))
	if err != nil {
		t.Fatal(err)
	}
	cut := 0
	for i, e := range admitted.Entries {
		if e.Kind == "interaction_answered" && e.Facts["interaction_id"] == f.interaction {
			cut = i + 1
			break
		}
	}
	if cut == 0 {
		t.Fatal("no accepted answer")
	}
	prefix := bytes.Join(bytes.SplitAfter(wire, []byte{'\n'})[:cut], nil)
	if err = os.WriteFile(filepath.Join(f.run, store.RunLogV2Name), prefix, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Lstat(filepath.Join(f.run, "state.yaml")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	blob, err := f.reader.BlobPath(*capture)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(blob); err != nil {
		t.Fatal(err)
	}
	if _, err = (Service{}).Continue(context.Background(), f.run); err == nil || !strings.Contains(err.Error(), "commit capture unreadable") {
		t.Fatalf("missing accepted trust anchor did not refuse: %v", err)
	}
	after, err := os.ReadFile(filepath.Join(f.run, store.RunLogV2Name))
	if err != nil || !bytes.Equal(after, prefix) {
		t.Fatalf("missing capture changed durable log: %v", err)
	}
}

func TestCapturedRecoveryCompleteLineAdmissionAndProjection(t *testing.T) {
	for _, status := range []string{"stopped", "invalid-recorded-status"} {
		t.Run(status, func(t *testing.T) {
			f := setupMixedRecoveryFixture(t)
			if _, err := submitReviewCue(t, f.run, f.interaction, fixtureMixedRecoveryAcceptedAnswer(f)); err != nil {
				t.Fatal(err)
			}
			admitted, err := ReadReducedRunLogV2(f.reader, f.run)
			if err != nil || admitted.FirstUnreadable != nil {
				t.Fatal(err, admitted.FirstUnreadable)
			}
			wire, err := os.ReadFile(filepath.Join(f.run, store.RunLogV2Name))
			if err != nil {
				t.Fatal(err)
			}
			lines := bytes.SplitAfter(wire, []byte{'\n'})
			answer, cut := 0, 0
			for i, e := range admitted.Entries {
				if e.Kind == "interaction_answered" && e.Facts["interaction_id"] == f.interaction {
					answer = i + 1
				}
				if answer > 0 && i+1 > answer && e.Kind == "assignment_recorded" {
					cut = i + 1
					break
				}
			}
			if cut == 0 {
				t.Fatal("no actual post-answer assignment")
			}
			entry := admitted.Entries[cut-1]
			index, err := factNonnegativeInt(entry, "assignment_index")
			if err != nil {
				t.Fatal(err)
			}
			row, ok := entry.Facts["assignment"].(map[string]any)
			if !ok {
				t.Fatal("typed assignment absent")
			}
			// This deliberate rewritten prefix tests admission versus projection.
			// A valid published value wins; the capture grants no dispatch permission.
			row["status"] = status
			changed, err := json.Marshal(entry)
			if err != nil {
				t.Fatal(err)
			}
			lines[cut-1] = append(changed, '\n')
			prefix := bytes.Join(lines[:cut], nil)
			if err = os.WriteFile(filepath.Join(f.run, store.RunLogV2Name), prefix, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err = os.Lstat(filepath.Join(f.run, "state.yaml")); !os.IsNotExist(err) {
				t.Fatal(err)
			}
			before, err := ReadReducedRunLogV2(f.reader, f.run)
			if err != nil {
				t.Fatal(err)
			}
			if status == "invalid-recorded-status" {
				if before.FirstUnreadable == nil || before.FirstUnreadable.Sequence != cut || !strings.Contains(before.FirstUnreadable.Error(), "invalid status") {
					t.Fatalf("malformed row did not refuse at log ingress: %+v", before.FirstUnreadable)
				}
				if _, err = (Service{}).Continue(context.Background(), f.run); err == nil || !strings.Contains(err.Error(), "invalid status") {
					t.Fatalf("malformed row was continued or misclassified: %v", err)
				}
				after, err := os.ReadFile(filepath.Join(f.run, store.RunLogV2Name))
				if err != nil || !bytes.Equal(after, prefix) {
					t.Fatalf("malformed row appended after refusal: %v", err)
				}
				return
			}
			if before.FirstUnreadable != nil || before.State.AssignmentExecution.Assignments[index].Status != status {
				t.Fatal("valid published row was not admitted", before.FirstUnreadable)
			}
			want := before.State.AssignmentExecution.Assignments[index]
			captureRef := before.State.Interactions[f.interaction].Capture
			if captureRef == nil {
				t.Fatal("accepted capture absent")
			}
			capture, err := readJSON[recoveryCommitCaptureV1](f.reader, *captureRef)
			if err != nil {
				t.Fatal(err)
			}
			reopen := func() AdmittedRunLogV2 {
				t.Helper()
				writer, reader, _, _, _, err := openLockedRun(f.run)
				if err != nil {
					t.Fatal(err)
				}
				defer writer.Close()
				result, err := ReadReducedRunLogV2(reader, f.run)
				if err != nil || result.FirstUnreadable != nil {
					t.Fatal(err, result.FirstUnreadable)
				}
				return result
			}
			after := reopen()
			if len(after.Entries) != answer+len(capture.PreDispatch) || !reflect.DeepEqual(after.State.AssignmentExecution.Assignments[index], want) {
				t.Fatal("missing suffix incomplete or published row replaced")
			}
			if !reflect.DeepEqual(after.State.Calls, before.State.Calls) || !reflect.DeepEqual(after.State.Attempts, before.State.Attempts) {
				t.Fatal("publication repair authorized or started a call")
			}
			completed, err := os.ReadFile(filepath.Join(f.run, store.RunLogV2Name))
			if err != nil || !bytes.HasPrefix(completed, prefix) {
				t.Fatal("published prefix rewritten", err)
			}
			again := reopen()
			repeated, err := os.ReadFile(filepath.Join(f.run, store.RunLogV2Name))
			if err != nil || !bytes.Equal(repeated, completed) || !reflect.DeepEqual(again.State, after.State) {
				t.Fatal("completed publication replay changed", err)
			}
		})
	}
}
