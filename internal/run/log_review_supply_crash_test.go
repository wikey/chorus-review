package run

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

func TestReviewSupplyResumesAfterPartialAcceptedFactsWithoutOperatorFile(t *testing.T) {
	for _, afterKind := range []string{"interaction_answered", "revision_recorded", "assignment_recorded", "step_inputs_recorded", "artifact_published"} {
		t.Run(afterKind, func(t *testing.T) { reviewSupplyCrashAt(t, afterKind) })
	}
}

func reviewSupplyCrashAt(t *testing.T, afterKind string) {
	t.Helper()
	exact := []byte(`{"findings":[{"finding_type":"defect","severity":"medium","title":"Repair","concern":"Repair concern.","rationale":"Repair rationale.","evidence":[{"source_ref":"plan","quote":"plan evidence"}],"suggested_action":"Repair action."}]}`)
	reviewSupplyCrashAtWithResponse(t, afterKind, exact)
}

func reviewSupplyCrashAtWithResponse(t *testing.T, afterKind string, exact []byte) {
	t.Helper()
	root := t.TempDir()
	selection := contrastoSelection(t, root, buildFixture(t), map[string]string{"documentation_writer": "malformed-fallback"}, "")
	selection.Profile.FramingChorus, selection.Profile.OptionsChorus, selection.Deliberation = nil, nil, nil
	initial, err := (Service{}).Sing(context.Background(), newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection).Input)
	if err != nil {
		t.Fatal(err)
	}
	reader, _, err := store.OpenReader(*initial.Run)
	if err != nil {
		t.Fatal(err)
	}
	pending, err := ReadReducedRunLogV2(reader, *initial.Run)
	if err != nil {
		t.Fatal(err)
	}
	id := pending.State.PendingInteraction.InteractionRef
	failure := pending.State.Interactions[id].Recovery.Failures[0]
	oldAttempts := len(pending.State.Attempts)
	path := filepath.Join(root, "repair.json")
	if err = os.WriteFile(path, exact, 0600); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(exact)
	supplied, err := submitReviewCue(t, *initial.Run, id, map[string]any{"response_schema": fixtureRecoveryResponseSchema(t, pending.State.Interactions[id]), "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": failure.Assignment, "action": "operator_supply_response", "response_path": path, "response_sha256": hex.EncodeToString(digest[:]), "preparation": "manual"}}})
	if err != nil {
		t.Fatal(err)
	}
	uninterrupted, err := ReadReducedRunLogV2(reader, *supplied.Run)
	if err != nil || uninterrupted.FirstUnreadable != nil {
		t.Fatalf("complete supply log: %v %+v", err, uninterrupted.FirstUnreadable)
	}
	assertAcceptedCaptureMatchesLog(t, reader, uninterrupted, id)
	wire, err := os.ReadFile(filepath.Join(*supplied.Run, store.RunLogV2Name))
	if err != nil {
		t.Fatal(err)
	}
	answer, cut := 0, 0
	for i, entry := range uninterrupted.Entries {
		if entry.Kind == "interaction_answered" && entry.Facts["interaction_id"] == id {
			answer = i + 1
			if afterKind == "interaction_answered" {
				cut = answer
				break
			}
			continue
		}
		if answer > 0 && entry.Kind == afterKind {
			cut = i + 1
			break
		}
	}
	if cut == 0 {
		t.Fatalf("no actual %s fact after accepted Review supply", afterKind)
	}
	prefix := bytes.Join(bytes.SplitAfter(wire, []byte{'\n'})[:cut], nil)
	if err = os.WriteFile(filepath.Join(*supplied.Run, store.RunLogV2Name), prefix, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Lstat(filepath.Join(*supplied.Run, "state.yaml")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	continued, err := (Service{}).Continue(context.Background(), *supplied.Run)
	if err != nil || continued.Run == nil {
		t.Fatalf("accepted Review content was lost after %s: %v", afterKind, err)
	}
	recovered, err := ReadReducedRunLogV2(reader, *supplied.Run)
	if err != nil || recovered.FirstUnreadable != nil || len(recovered.State.Attempts) != oldAttempts {
		t.Fatalf("supply reopened provider or lost state: %v %+v attempts=%d want=%d", err, recovered.FirstUnreadable, len(recovered.State.Attempts), oldAttempts)
	}
	state := stateFromReducedRunLogV2(recovered.State)
	// The recovered supply closes the wave, so the Review-only run completes
	// factually: the final candidate lives on its completed record.
	if state.ReviewControl.CompletedReviewRef == nil || state.ReviewControl.ApprovedReviewRecordRef != nil {
		t.Fatal("selected supplied content never reached the completed Review")
	}
	record, err := readJSON[ReviewCompletionRecordV1](reader, *state.ReviewControl.CompletedReviewRef)
	if err != nil || record.ProcessingOutcome != "completed" {
		t.Fatalf("accepted supply lost its completed record: %#v %v", record, err)
	}
	candidate, err := readJSON[reviewCandidateWire](reader, record.FinalCandidateRef)
	if err != nil {
		t.Fatal(err)
	}
	if candidate.OperatorSelectedCount != 1 || !candidate.Composition.ApprovalReady {
		t.Fatalf("accepted supply lost selected Review role: %+v", candidate.Composition)
	}
	for _, branch := range candidate.RoleBranches {
		if branch.RoleID == failure.Role && branch.SelectedTargetRef != failure.Target {
			t.Fatalf("supply switched configured route %s to %s", failure.Target, branch.SelectedTargetRef)
		}
	}
	captureStoredReplayBoundary(t, *supplied.Run, "Service.Continue", "recovery/review-supply-"+afterKind)
}
