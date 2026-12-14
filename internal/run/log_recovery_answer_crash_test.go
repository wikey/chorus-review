package run

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

// Native production supplies the current bytes; legal-log cuts are synthetic,
// not controller-death evidence.
func TestAcceptedRecoveryAnswerReopensBeforeFreshDispatch(t *testing.T) {
	runRecoveryAnswerCrash(t, false)
}
func TestRecoveryAnswerCrashBeforeAcceptanceKeepsPending(t *testing.T) {
	runRecoveryAnswerCrash(t, true)
}

func runRecoveryAnswerCrash(t *testing.T, beforeAcceptance bool) {
	t.Helper()
	f := setupMixedRecoveryFixtureWithModes(t, map[string]string{"systems_architect": "ballot-invalid"})
	id := f.interaction
	pending := fixturePendingRecovery(t, f.run, id)
	schema := fixtureRecoveryResponseSchema(t, pending)
	decision := map[string]any{"assignment_ref": f.brief.Facts.Unresolved[0].AssignmentRef, "action": "dispatch_target", "target_ref": f.target}
	if schema == scopedAssignmentRecoveryResponse {
		f.target = pending.Recovery.Failures[0].Target
		decision = map[string]any{"assignment_ref": f.brief.Facts.Unresolved[0].AssignmentRef, "action": "retry_same_target"}
	}
	result, err := submitReviewCue(t, f.run, id, map[string]any{"response_schema": schema, "action": "resolve_assignments", "assignment_actions": []any{decision}})
	if err != nil || result.Run == nil {
		t.Fatal("native single retry", err)
	}
	logPath := filepath.Join(f.run, store.RunLogV2Name)
	wire, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	admitted, err := ReadReducedRunLogV2(f.reader, f.run)
	if err != nil || admitted.FirstUnreadable != nil {
		t.Fatal(err)
	}
	assertAcceptedCaptureMatchesLog(t, f.reader, admitted, id)
	completedAttempts := len(admitted.State.Attempts)
	originals := map[string]bool{}
	for name, attempt := range admitted.State.Attempts {
		if attempt.Step == "framing_ballots" && attempt.Target == f.target && attempt.Status == "complete" {
			originals[name] = true
		}
	}
	cut := 0
	for index, entry := range admitted.Entries {
		if entry.Kind == "interaction_answered" && entry.Facts["interaction_id"] == id {
			cut = index + 1
			if beforeAcceptance {
				cut--
			}
			break
		}
	}
	if cut == 0 || cut >= len(admitted.Entries) {
		t.Fatal("native retry lacks its accepted predispatch line")
	}
	if err := os.WriteFile(logPath, bytes.Join(bytes.SplitAfter(wire, []byte{'\n'})[:cut], nil), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(f.run, "state.yaml")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	prefix, err := ReadReducedRunLogV2(f.reader, f.run)
	if err != nil || prefix.FirstUnreadable != nil {
		t.Fatal(err)
	}
	if beforeAcceptance {
		if prefix.State.Interactions[id].Answer != nil || prefix.State.PendingInteraction == nil || prefix.State.PendingInteraction.InteractionRef != id || prefix.State.Interactions[id].Revision != int64(f.state.Run.Revision) {
			t.Fatal("pre-acceptance cut changed pending authority")
		}
		before := waveManagedSnapshot(t, f.run)
		resumed, err := (Service{}).Continue(context.Background(), f.run)
		if err != nil || resumed.PendingInteraction == nil {
			t.Fatal("pre-acceptance continuation skipped the operator", err)
		}
		again, err := ReadReducedRunLogV2(f.reader, f.run)
		if err != nil || again.FirstUnreadable != nil || again.State.PendingInteraction == nil || again.State.PendingInteraction.InteractionRef != id || len(again.State.Attempts) != len(prefix.State.Attempts) || !reflect.DeepEqual(before, waveManagedSnapshot(t, f.run)) {
			t.Fatal("pre-acceptance continuation changed pending bytes or repeated calls", err)
		}
		return
	}
	if prefix.State.Interactions[id].Answer == nil || prefix.State.PendingInteraction != nil {
		t.Fatal("complete accepted answer was lost")
	}
	if _, err := (Service{}).Continue(context.Background(), f.run); err != nil {
		t.Fatal("accepted retry could not resume", err)
	}
	captureStoredReplayBoundary(t, f.run, "Service.Continue", "recovery/accepted-retry-reopened")
	recovered, err := ReadReducedRunLogV2(f.reader, f.run)
	if err != nil || recovered.FirstUnreadable != nil || len(recovered.State.Attempts) != completedAttempts || recovered.State.PendingInteraction != nil && recovered.State.PendingInteraction.InteractionRef == id {
		t.Fatal("accepted retry lost/repeated its one fresh attempt", err)
	}
	found := 0
	for name, attempt := range recovered.State.Attempts {
		if attempt.Step == "framing_ballots" && attempt.Target == f.target && attempt.Status == "complete" {
			if !originals[name] {
				t.Fatal("accepted target acquired another attempt identity")
			}
			found++
		}
	}
	if found == 0 || found != len(originals) {
		t.Fatal("actual accepted target choice was lost or repeated")
	}
}
