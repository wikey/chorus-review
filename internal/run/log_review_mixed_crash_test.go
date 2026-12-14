package run

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

func TestReviewMixedSupplyRetryReopensPartialAnswer(t *testing.T) {
	for _, after := range []string{"interaction_answered", "assignment_recorded", "wave_recorded", "artifact_published", "call_authorized"} {
		t.Run(after, func(t *testing.T) { reviewMixedCrashAt(t, after) })
	}
}
func reviewMixedCrashAt(t *testing.T, afterKind string) {
	t.Helper()
	root := t.TempDir()
	helper := buildFixture(t)
	selection := contrastoSelection(t, root, helper, map[string]string{"documentation_writer": "malformed-fallback", "product_manager": "malformed-fallback"}, "")
	var fault string
	if runtime.GOOS == "darwin" {
		fault = filepath.Join(root, "malformed-review-response")
		if err := os.WriteFile(fault, nil, 0600); err != nil {
			t.Fatal(err)
		}
		marked := fixtureTargetV3(t, "malformed", "fixture-v2", helper, []string{"CHORUS_FIXTURE_MALFORM_WHEN_FILE=" + fault}, 20000)
		for i := range selection.Roles {
			for j, target := range selection.Roles[i].Targets {
				if target.TargetRef == "malformed" {
					selection.Roles[i].Targets[j] = marked
				}
			}
		}
	}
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
	recovery := pending.State.Interactions[id].Recovery
	if recovery == nil || len(recovery.Failures) != 2 {
		t.Fatalf("two failed Review calls not presented as one wave: %+v", recovery)
	}
	exact := []byte(`{"findings":[{"finding_type":"defect","severity":"medium","title":"Repair","concern":"Repair concern.","rationale":"Repair rationale.","evidence":[{"source_ref":"plan","quote":"plan evidence"}],"suggested_action":"Repair action."}]}`)
	path := filepath.Join(root, "repair.json")
	if err = os.WriteFile(path, exact, 0600); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(exact)
	retry := map[string]any{"assignment_ref": recovery.Failures[1].Assignment, "action": "dispatch_target", "target_ref": "ok"}
	if fault != "" {
		if err := os.Remove(fault); err != nil {
			t.Fatal(err)
		}
		retry = map[string]any{"assignment_ref": recovery.Failures[1].Assignment, "action": "retry_same_target"}
	}
	actions := []any{map[string]any{"assignment_ref": recovery.Failures[0].Assignment, "action": "operator_supply_response", "response_path": path, "response_sha256": hex.EncodeToString(digest[:]), "preparation": "manual"}, retry}
	accepted, err := submitReviewCue(t, *initial.Run, id, map[string]any{"response_schema": fixtureRecoveryResponseSchema(t, pending.State.Interactions[id]), "action": "resolve_assignments", "assignment_actions": actions})
	if err != nil {
		t.Fatal(err)
	}
	full, err := ReadReducedRunLogV2(reader, *accepted.Run)
	if err != nil || full.FirstUnreadable != nil {
		t.Fatalf("accepted mixed Review: %v %+v", err, full.FirstUnreadable)
	}
	assertAcceptedCaptureMatchesLog(t, reader, full, id)
	originalAttempts := len(full.State.Attempts)
	originalCalls := len(full.State.Calls)
	wire, err := os.ReadFile(filepath.Join(*accepted.Run, store.RunLogV2Name))
	if err != nil {
		t.Fatal(err)
	}
	answer, cut := 0, 0
	for i, e := range full.Entries {
		if e.Kind == "interaction_answered" && e.Facts["interaction_id"] == id {
			answer = i + 1
			if afterKind == "interaction_answered" {
				cut = answer
				break
			}
			continue
		}
		if answer > 0 && e.Kind == afterKind {
			cut = i + 1
			break
		}
	}
	if cut == 0 {
		t.Fatalf("mixed Review response has no %s", afterKind)
	}
	prefix := bytes.Join(bytes.SplitAfter(wire, []byte{'\n'})[:cut], nil)
	if err = os.WriteFile(filepath.Join(*accepted.Run, store.RunLogV2Name), prefix, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Lstat(filepath.Join(*accepted.Run, "state.yaml")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err = (Service{}).Continue(context.Background(), *accepted.Run); err != nil {
		t.Fatalf("mixed Review recovery lost admitted work after %s: %v", afterKind, err)
	}
	restored, err := ReadReducedRunLogV2(reader, *accepted.Run)
	if err != nil || restored.FirstUnreadable != nil || len(restored.State.Attempts) != originalAttempts || len(restored.State.Calls) != originalCalls {
		t.Fatalf("mixed Review recovery changed calls: %v %+v attempts=%d/%d calls=%d/%d", err, restored.FirstUnreadable, len(restored.State.Attempts), originalAttempts, len(restored.State.Calls), originalCalls)
	}
	state := stateFromReducedRunLogV2(restored.State)
	// The recovered mixed wave completes the run factually, so the final
	// candidate lives on its completed record.
	if state.ReviewControl.CompletedReviewRef == nil || state.ReviewControl.ApprovedReviewRecordRef != nil {
		t.Fatal("mixed Review never reached its completed record")
	}
	record, err := readJSON[ReviewCompletionRecordV1](reader, *state.ReviewControl.CompletedReviewRef)
	if err != nil || record.ProcessingOutcome != "completed" {
		t.Fatalf("mixed Review lost its completed record: %#v %v", record, err)
	}
	candidate, err := readJSON[reviewCandidateWire](reader, record.FinalCandidateRef)
	if err != nil || candidate.OperatorSelectedCount != 1 || !candidate.Composition.ApprovalReady {
		t.Fatalf("mixed Review lost supplied peer: %+v %v", candidate.Composition, err)
	}
	captureStoredReplayBoundary(t, *accepted.Run, "Service.Continue", "recovery/review-mixed-"+afterKind)
}
