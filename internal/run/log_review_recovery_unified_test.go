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

func fixtureRecoveryResponseSchema(t *testing.T, interaction ReducedLogInteraction) string {
	t.Helper()
	if interaction.Recovery == nil {
		t.Fatal("fixture lacks its captured recovery contract")
	}
	if interaction.Recovery.RecoverySchema == scopedRecoveryInteractionSchema {
		return scopedAssignmentRecoveryResponse
	}
	return "chorus-review.assignment-recovery-response.v1"
}

func fixturePendingRecovery(t *testing.T, path, id string) ReducedLogInteraction {
	t.Helper()
	log, err := ReadReducedRunLogV2(mustReader(t, path), path)
	if err != nil || log.FirstUnreadable != nil {
		t.Fatalf("cannot read fixture recovery contract: %v %+v", err, log.FirstUnreadable)
	}
	interaction := log.State.Interactions[id]
	if interaction.Recovery == nil {
		t.Fatalf("fixture lacks recovery interaction %q", id)
	}
	return interaction
}

// The accepted US2 recovery interaction is for the Review model-call stage as
// well as downstream stages. A failed Review role may not be hidden inside a
// candidate-only adjustment interaction while its required call is uncovered.
func TestReviewSharedSupplyRetainsConfiguredRoute(t *testing.T) {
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
	admitted, err := ReadReducedRunLogV2(reader, *initial.Run)
	if err != nil {
		t.Fatal(err)
	}
	id := admitted.State.PendingInteraction.InteractionRef
	failure := admitted.State.Interactions[id].Recovery.Failures[0]
	exact := []byte(`{"findings":[{"finding_type":"defect","severity":"medium","title":"Repair","concern":"Repair concern.","rationale":"Repair rationale.","evidence":[{"source_ref":"plan","quote":"plan evidence"}],"suggested_action":"Repair action."}]}`)
	path := filepath.Join(root, "repair.json")
	if err = os.WriteFile(path, exact, 0600); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(exact)
	response := map[string]any{"response_schema": fixtureRecoveryResponseSchema(t, admitted.State.Interactions[id]), "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": failure.Assignment, "action": "operator_supply_response", "response_path": path, "response_sha256": hex.EncodeToString(digest[:]), "preparation": "manual"}}}
	result, err := submitReviewCue(t, *initial.Run, id, response)
	if err != nil || result.Run == nil {
		t.Fatalf("accepted Review supply has no executable route under the shared action contract: %v", err)
	}
	after := readRunState(t, *result.Run)
	// The supplied role closes the wave, so the Review-only run completes
	// factually instead of parking a candidate for approval.
	if after.ReviewControl.CompletedReviewRef == nil || after.ReviewControl.ApprovedReviewRecordRef != nil || after.Terminal == nil {
		t.Fatalf("supplied Review content never reached factual completion: %+v", after.ReviewControl)
	}
	record, err := readJSON[ReviewCompletionRecordV1](reader, *after.ReviewControl.CompletedReviewRef)
	if err != nil || record.ProcessingOutcome != "completed" {
		t.Fatalf("supplied Review content lost its completed record: %#v %v", record, err)
	}
	candidate, err := readJSON[reviewCandidateWire](reader, record.FinalCandidateRef)
	if err != nil {
		t.Fatal(err)
	}
	if candidate.OperatorSelectedCount != 1 || candidate.ProviderSelectedCount != 5 || !candidate.Composition.ApprovalReady {
		t.Fatalf("supplied Review content did not cover its exact role: %+v", candidate.Composition)
	}
	for _, branch := range candidate.RoleBranches {
		if branch.RoleID == failure.Role && (branch.Source != "operator_response" || branch.SelectedTargetRef != failure.Target) {
			t.Fatalf("supply rerouted configured Review call: %+v want=%s", branch, failure.Target)
		}
	}
	captureStoredReplayBoundary(t, *result.Run, "Service.Cue", "recovery/review-supply-same-route")
}

func TestReviewAcceptedRetryResumesAfterAnswerLine(t *testing.T) {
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
	result, err := submitReviewCue(t, *initial.Run, id, map[string]any{"response_schema": fixtureRecoveryResponseSchema(t, pending.State.Interactions[id]), "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": failure.Assignment, "action": "retry_same_target"}}})
	if err != nil {
		t.Fatal(err)
	}
	uninterrupted, err := ReadReducedRunLogV2(reader, *result.Run)
	if err != nil || uninterrupted.FirstUnreadable != nil {
		t.Fatalf("completed Review retry: %v %+v", err, uninterrupted.FirstUnreadable)
	}
	assertAcceptedCaptureMatchesLog(t, reader, uninterrupted, id)
	wire, err := os.ReadFile(filepath.Join(*result.Run, store.RunLogV2Name))
	if err != nil {
		t.Fatal(err)
	}
	cut := 0
	for i, e := range uninterrupted.Entries {
		if e.Kind == "interaction_answered" && e.Facts["interaction_id"] == id {
			cut = i + 1
			break
		}
	}
	if cut == 0 {
		t.Fatal("missing Review accepted line")
	}
	prefix := bytes.Join(bytes.SplitAfter(wire, []byte{'\n'})[:cut], nil)
	if err = os.WriteFile(filepath.Join(*result.Run, store.RunLogV2Name), prefix, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Lstat(filepath.Join(*result.Run, "state.yaml")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if _, err = (Service{}).Continue(context.Background(), *result.Run); err != nil {
		t.Fatalf("captured Review answer failed to resume: %v", err)
	}
	recovered, err := ReadReducedRunLogV2(reader, *result.Run)
	if err != nil || recovered.FirstUnreadable != nil || len(recovered.State.Attempts) != len(uninterrupted.State.Attempts) {
		t.Fatalf("Review retry did not complete original fresh call: %v %+v attempts=%d want=%d", err, recovered.FirstUnreadable, len(recovered.State.Attempts), len(uninterrupted.State.Attempts))
	}
	captureStoredReplayBoundary(t, *result.Run, "Service.Continue", "recovery/review-answer-line")
}

func TestReviewRecoveryStopClosesWithoutModelCall(t *testing.T) {
	root := t.TempDir()
	selection := contrastoSelection(t, root, buildFixture(t), map[string]string{"documentation_writer": "malformed-fallback"}, "")
	selection.Profile.FramingChorus, selection.Profile.OptionsChorus, selection.Deliberation = nil, nil, nil
	result, err := (Service{}).Sing(context.Background(), newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection).Input)
	if err != nil || result.Run == nil {
		t.Fatalf("failed Review fixture: %v", err)
	}
	state := readRunState(t, *result.Run)
	reader, _, err := store.OpenReader(*result.Run)
	if err != nil {
		t.Fatal(err)
	}
	admitted, err := ReadReducedRunLogV2(reader, *result.Run)
	if err != nil {
		t.Fatal(err)
	}
	stopped, err := submitReviewCue(t, *result.Run, state.PendingInteraction.InteractionRef, map[string]any{"response_schema": fixtureRecoveryResponseSchema(t, admitted.State.Interactions[state.PendingInteraction.InteractionRef]), "action": "stop"})
	if err != nil || stopped.Status == nil || *stopped.Status != "failed" {
		t.Fatalf("Review stop: %v %+v", err, stopped)
	}
	after, err := ReadReducedRunLogV2(reader, *result.Run)
	if err != nil || after.FirstUnreadable != nil || after.State.Status != "failed" || len(after.State.Attempts) != len(admitted.State.Attempts) {
		t.Fatalf("Review stop invoked another model: %v %+v", err, after.FirstUnreadable)
	}
}

func TestReviewFailedModelCallOpensComputedSharedRecovery(t *testing.T) {
	root := t.TempDir()
	selection := contrastoSelection(t, root, buildFixture(t), map[string]string{"documentation_writer": "malformed-fallback"}, "")
	selection.Profile.FramingChorus, selection.Profile.OptionsChorus, selection.Deliberation = nil, nil, nil
	result, err := (Service{}).Sing(context.Background(), newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection).Input)
	if err != nil || result.Run == nil {
		t.Fatalf("failed Review call journey: %v %+v", err, result)
	}
	reader, _, err := store.OpenReader(*result.Run)
	if err != nil {
		t.Fatal(err)
	}
	admitted, err := ReadReducedRunLogV2(reader, *result.Run)
	if err != nil || admitted.FirstUnreadable != nil {
		t.Fatalf("Review log: %v %+v", err, admitted.FirstUnreadable)
	}
	state := stateFromReducedRunLogV2(admitted.State)
	if state.PendingInteraction == nil {
		t.Fatal("failed Review role had no operator interaction")
	}
	interaction := admitted.State.Interactions[state.PendingInteraction.InteractionRef]
	if interaction.Recovery == nil || len(interaction.Recovery.Failures) != 1 || interaction.Recovery.Failures[0].Step != "review" {
		t.Fatalf("failed Review role bypassed computed shared recovery: %+v", interaction)
	}
	answer := map[string]any{"response_schema": fixtureRecoveryResponseSchema(t, interaction), "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": interaction.Recovery.Failures[0].Assignment, "action": "retry_same_target"}}}
	retried, err := submitReviewCue(t, *result.Run, state.PendingInteraction.InteractionRef, answer)
	if err != nil || retried.Run == nil {
		t.Fatalf("Review recovery did not reuse its admitted call authority: %v %+v", err, retried)
	}
	reopened, err := ReadReducedRunLogV2(reader, *result.Run)
	if err != nil || reopened.FirstUnreadable != nil {
		t.Fatalf("accepted Review retry damaged log: %v %+v", err, reopened.FirstUnreadable)
	}
	if len(reopened.State.Attempts) <= len(admitted.State.Attempts) {
		t.Fatal("accepted Review recovery did not dispatch a fresh attempt")
	}
}
