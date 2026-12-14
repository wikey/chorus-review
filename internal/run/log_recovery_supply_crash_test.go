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

func TestAcceptedOperatorSupplyReopensWithoutResponseFileOrStoredState(t *testing.T) {
	f := setupMixedRecoveryFixtureWithModes(t, map[string]string{"systems_architect": "ballot-invalid"})
	id := f.interaction
	sum := sha256.Sum256(f.exact)
	response := map[string]any{"response_schema": fixtureRecoveryResponseSchema(t, fixturePendingRecovery(t, f.run, id)), "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": f.brief.Facts.Unresolved[0].AssignmentRef, "action": "operator_supply_response", "response_path": f.responsePath, "response_sha256": hex.EncodeToString(sum[:]), "preparation": "manual"}}}
	completed, err := submitReviewCue(t, f.run, id, response)
	if err != nil || completed.Run == nil {
		t.Fatalf("native operator supply=%+v err=%v", completed, err)
	}
	captureStoredReplayBoundary(t, f.run, "Service.Cue", "recovery/accepted-operator-supply")
	completedState := readRunState(t, f.run)
	completedStep := stepByRef(&completedState, "framing_ballots")
	selectedBefore := allArtifacts[OperatorStageResponseV1](f.reader, *completedStep, "chorus-review.operator-stage-response.v1")
	if len(selectedBefore) != 1 || selectedBefore[0].StageSummary.State != "selected" {
		t.Fatal("native supply lacks selected operator evidence")
	}
	admitted, err := ReadReducedRunLogV2(f.reader, f.run)
	if err != nil || admitted.FirstUnreadable != nil {
		t.Fatal(err)
	}
	assertAcceptedCaptureMatchesLog(t, f.reader, admitted, id)
	logPath := filepath.Join(f.run, store.RunLogV2Name)
	wire, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	cut := 0
	for index, entry := range admitted.Entries {
		if entry.Kind == "interaction_answered" && entry.Facts["interaction_id"] == id {
			cut = index + 1
			break
		}
	}
	if cut == 0 || cut >= len(admitted.Entries) {
		t.Fatal("native supply lacks its pre-effect answer line")
	}
	// Native source, synthetic legal-log cut; no controller-death claim.
	if err := os.WriteFile(logPath, bytes.Join(bytes.SplitAfter(wire, []byte{'\n'})[:cut], nil), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(f.run, "state.yaml")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if info, err := os.Lstat(f.responsePath); err != nil || !info.Mode().IsRegular() {
		t.Fatal("exact operator file was not actually present", err)
	}
	if err := os.Remove(f.responsePath); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(f.responsePath); !os.IsNotExist(err) {
		t.Fatal("operator-file absence was not established", err)
	}
	resumed, err := (Service{}).Continue(context.Background(), f.run)
	if err != nil || resumed.Run == nil {
		t.Fatal("accepted supply reopened a vanished file", err)
	}
	captureStoredReplayBoundary(t, f.run, "Service.Continue", "recovery/accepted-operator-supply-reopened")
	recovered, err := ReadReducedRunLogV2(f.reader, f.run)
	if err != nil || recovered.FirstUnreadable != nil || recovered.State.PendingInteraction != nil && recovered.State.PendingInteraction.InteractionRef == id || len(recovered.State.Attempts) != len(admitted.State.Attempts) {
		t.Fatal("accepted operator response was lost or repeated provider work", err)
	}
	selectedAfter := allArtifacts[OperatorStageResponseV1](f.reader, *stepByRefStateFromLog(t, recovered.State, "framing_ballots"), "chorus-review.operator-stage-response.v1")
	if len(selectedAfter) != 1 || selectedAfter[0].StageSummary.State != "selected" || selectedAfter[0].ExactResponseRef.BlobRef != "sha256:"+hex.EncodeToString(sum[:]) || selectedAfter[0].AdmissionFactRef == nil {
		t.Fatal("accepted operator supply lost exact selected evidence")
	}
	fact, err := readJSON[ModelCallAdmissionV1](f.reader, *selectedAfter[0].AdmissionFactRef)
	if err != nil || fact.Authorship != "operator" || fact.GenerationStatus != "not_observed" {
		t.Fatal("recovered supply gained provider attribution", err)
	}
}

func stepByRefStateFromLog(t *testing.T, reduction ReducedRunLog, name string) *StepState {
	t.Helper()
	state := stateFromReducedRunLogV2(reduction)
	step := stepByRef(&state, name)
	if step == nil {
		t.Fatalf("reduced run lacks step %s", name)
	}
	return step
}
