package run

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

// Current commands admit the captured v2 log with no state-cache member.
func TestContinueAndCueEnterFromCapturedV2LogWithNoStoredState(t *testing.T) {
	root := t.TempDir()
	// The approve-era approval cue retired, so the captured-log entry subject
	// runs through the shared recovery menu an unresolved Review member parks
	// at, and its operator supply completes the run factually.
	selection := contrastoSelection(t, root, buildFixture(t), map[string]string{"documentation_writer": "malformed-fallback"}, "")
	selection.Profile.FramingChorus, selection.Profile.OptionsChorus, selection.Deliberation = nil, nil, nil
	initial, err := (Service{NewID: func() (string, error) { return testRunID, nil }}).Sing(context.Background(), newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection).Input)
	if err != nil || initial.Run == nil || initial.PendingInteraction == nil {
		t.Fatalf("initial run: %+v, %v", initial, err)
	}
	runDir := *initial.Run
	statePath := filepath.Join(runDir, "state.yaml")
	if _, err := os.Lstat(statePath); !os.IsNotExist(err) {
		t.Fatalf("obsolete state cache exists: %v", err)
	}
	continued, err := (Service{}).Continue(context.Background(), runDir)
	if err != nil || continued.PendingInteraction == nil || continued.Status == nil || *continued.Status != "awaiting_input" {
		t.Fatalf("continue from log: %+v, %v", continued, err)
	}
	reader, _, err := store.OpenReader(runDir)
	if err != nil {
		t.Fatal(err)
	}
	admitted, err := ReadReducedRunLogV2(reader, runDir)
	if err != nil || admitted.FirstUnreadable != nil || admitted.State.PendingInteraction == nil {
		t.Fatalf("captured interaction: %v, %+v", err, admitted)
	}
	interaction := admitted.State.PendingInteraction
	if admitted.State.ReviewControl.CurrentCandidateRef != nil {
		t.Fatal("captured unresolved Review opened a candidate")
	}
	recovery := admitted.State.Interactions[interaction.InteractionRef].Recovery
	if recovery == nil || len(recovery.Failures) != 1 {
		t.Fatalf("captured recovery menu lacks its failed member: %+v", recovery)
	}
	exact := []byte(`{"findings":[{"finding_type":"defect","severity":"medium","title":"Repair","concern":"Repair concern.","rationale":"Repair rationale.","evidence":[{"source_ref":"plan","quote":"plan evidence"}],"suggested_action":"Repair action."}]}`)
	supplied := filepath.Join(root, "repair.json")
	if err := os.WriteFile(supplied, exact, 0600); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(exact)
	answer, _ := json.Marshal(map[string]any{"cue_schema": "chorus-review.cue-response.v2", "interaction_ref": interaction.InteractionRef, "response": map[string]any{"response_schema": recoveryResponseContract(recovery), "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": recovery.Failures[0].Assignment, "action": "operator_supply_response", "response_path": supplied, "response_sha256": hex.EncodeToString(digest[:]), "preparation": "manual"}}}})
	if err := os.Remove(statePath); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	answerPath := filepath.Join(root, "supply-from-recorded-log.json")
	if err := os.WriteFile(answerPath, answer, 0600); err != nil {
		t.Fatal(err)
	}
	// Public Cue includes graph progression; cueAnswer is now the deliberate
	// admitted-answer-only cut used by separate prefix-recovery witnesses.
	suppliedResult, err := (Service{}).Cue(context.Background(), CueInput{RunPath: runDir, AnswerPath: answerPath})
	if err != nil || suppliedResult.Run == nil {
		t.Fatalf("cue from log: %+v, %v", suppliedResult, err)
	}
	observed, err := ReadReducedRunLogV2(reader, runDir)
	if err != nil || observed.FirstUnreadable != nil || observed.State.ReviewControl.CompletedReviewRef == nil || observed.State.ReviewControl.ApprovedReviewRecordRef != nil {
		t.Fatalf("cue did not publish the admitted completed Review: %v, %+v", err, observed)
	}
}
