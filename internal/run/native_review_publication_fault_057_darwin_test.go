//go:build darwin && arm64 && cgo

package run

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/inference"
)

// This is an injected result-publication failure, not a natural crash. The
// finite native clients, ordered entry, owner sample and reopened run are real.
func TestDarwinReviewPublicationFailureKeepsScopedEvidence057(t *testing.T) {
	root := t.TempDir()
	counter := filepath.Join(root, "client-starts")
	t.Setenv("CHORUS_FIXTURE_COUNT_FILE", counter)
	selected, _ := fixtureSelection(t, root, buildFixture(t), "review")
	peer, faulted := selected.Roles[0], selected.Roles[0]
	peer.Role.RoleID, faulted.Role.RoleID = "completed-peer", "faulted-peer"
	selected.Roles = []catalog.PreparedRole{peer, faulted}
	selected.Profile.ReviewChorus = catalog.ReviewChorus{
		Roles: []catalog.Role{peer.Role, faulted.Role}, RequiredRoles: []string{peer.Role.RoleID, faulted.Role.RoleID},
		MinSuccessfulRoles: 2, MaxParallelCalls: 1,
	}
	fixture := newCurrentReviewFixture(t, filepath.Join(root, "storage"), selected)
	injected := errors.New("injected native Review result publication fault")
	var captured reviewAttemptWire
	faults := 0
	prior := reviewAttemptPublicationFault
	reviewAttemptPublicationFault = func(attempt reviewAttemptWire) error {
		if attempt.Role != faulted.Role.RoleID {
			return nil
		}
		faults++
		captured = attempt
		return injected
	}
	defer func() { reviewAttemptPublicationFault = prior }()
	result, err := (Service{}).Sing(t.Context(), fixture.Input)
	reviewAttemptPublicationFault = prior
	if !errors.Is(err, injected) || result.Run == nil || faults != 1 || captured.ProcessObservationRef == nil || captured.ProviderContentRef == nil {
		t.Fatalf("run lost the post-runner fault or its captured diagnostics: faults=%d err=%v", faults, err)
	}
	path := *result.Run
	reader := mustReader(t, path)
	read := func() AdmittedRunLogV2 {
		t.Helper()
		log, err := ReadReducedRunLogV2(reader, path)
		if err != nil || log.FirstUnreadable != nil {
			t.Fatal("publication failure damaged the admitted log", err, log.FirstUnreadable)
		}
		return log
	}
	physicalStarts := func() int {
		t.Helper()
		wire, err := os.ReadFile(counter)
		if err != nil {
			t.Fatal(err)
		}
		return bytes.Count(wire, []byte("call\n"))
	}
	prefix := read()
	attempt := prefix.State.Attempts[captured.AttemptRef]
	binding, ok := nativeScopeBinding(prefix.State.RunID, attempt)
	if !ok || physicalStarts() != 2 || len(prefix.State.Attempts) != 2 || attempt.Status != "running" || attempt.Response != nil || attempt.nativeScope != nil || attempt.nativeProcess.BlobRef != "" || prefix.State.PendingInteraction != nil {
		t.Fatal("fault did not stop after one exact native entry and before result publication")
	}
	process, err := readJSON[inferenceProcessRecordV2](reader, *captured.ProcessObservationRef)
	if err != nil || process.Nonce != binding.AttemptNonce || process.Process == nil || !process.Process.Started || process.Process.ExitCode == nil || *process.Process.ExitCode != 0 || process.Evidence.Submission.AdmissionResult != "accepted" {
		t.Fatal("fault did not follow a returned native client with an admitted submission", err)
	}
	processBytes, err := reader.ReadBlob(*captured.ProcessObservationRef)
	if err != nil {
		t.Fatal(err)
	}
	responseBytes, err := reader.ReadBlob(*captured.ProviderContentRef)
	if err != nil {
		t.Fatal(err)
	}
	receiptPath := filepath.Join(reader.AttemptRoot(), "attempt-"+binding.AttemptNonce, "evidence", "darwin-owner-observation.json")
	receiptBytes, err := os.ReadFile(receiptPath)
	if err != nil {
		t.Fatal(err)
	}
	var receipt inference.NativeOwnerReceipt
	if err = json.Unmarshal(receiptBytes, &receipt); err != nil || receipt.Binding == nil || *receipt.Binding != binding || receipt.LiveMembers != 0 || receipt.NonGroup != "unknown" || receipt.Trigger != "selected_exit" || receipt.SampleNS <= 0 {
		t.Fatal("fault lost the exact owned-domain sample", err)
	}
	var preserved AssignmentState
	for _, row := range prefix.State.AssignmentExecution.Assignments {
		if row.Status == "selected" && row.AssignmentArtifactRef != captured.AssignmentRef {
			preserved = row
		}
	}
	peerAttempt := prefix.State.Attempts["attempt-"+peer.Role.RoleID+"-0001"]
	if preserved.SelectedValueRef == nil || len(preserved.AttemptRefs) != 1 || peerAttempt.Assignment != preserved.AssignmentArtifactRef || !nativeOrdinaryCoverage(prefix.State.RunID, peerAttempt) || peerAttempt.ClosedSequence >= binding.EntrySequence {
		t.Fatal("the first peer did not close under joined native ownership before the faulted entry")
	}

	reopened, err := (Service{}).Continue(t.Context(), path)
	if err != nil || reopened.PendingInteraction == nil || reopened.FailureCode != nil || physicalStarts() != 2 {
		t.Fatal("fresh reopen did not reach non-launch recovery", reopened, err)
	}
	log := read()
	row := log.State.Attempts[captured.AttemptRef]
	if row.Status != "complete" || row.Outcome != "interrupted" || row.Response != nil || row.nativeScope == nil || !row.nativeScope.matches(binding) || row.nativeScope.SupervisionJoined || nativeOrdinaryCoverage(log.State.RunID, row) || log.State.PendingInteraction == nil {
		t.Fatal("reopen promoted a raw sample or an uncommitted result to ordinary advancement")
	}
	recovery := log.State.Interactions[log.State.PendingInteraction.InteractionRef].Recovery
	if len(log.State.Attempts) != 2 || recovery == nil || recovery.RecoverySchema != scopedRecoveryInteractionSchema || len(recovery.Failures) != 1 || recovery.Failures[0].Assignment != captured.AssignmentRef || checkScopedRecoveryRisk(log.State, recovery) != nil {
		t.Fatal("reopen lost the exact failed publication's informed recovery")
	}
	if len(recovery.NativeRisks) != 1 || recovery.NativeRisks[0].Attempt != captured.AttemptRef || recovery.NativeRisks[0].Observation != "owned_group_sample_supervision_unestablished" {
		t.Fatal("recovery did not distinguish the raw owned-group sample from joined supervision")
	}
	index, err := assignmentIndexAtAttempt(log.State.AssignmentExecution.Assignments, preserved.AssignmentArtifactRef)
	if err != nil || !reflect.DeepEqual(preserved, log.State.AssignmentExecution.Assignments[index]) {
		t.Fatal("fault or reopen changed the already-published peer", err)
	}
	if got, err := reader.ReadBlob(*captured.ProcessObservationRef); err != nil || !bytes.Equal(got, processBytes) {
		t.Fatal("reopen changed retained process diagnostics", err)
	}
	if got, err := reader.ReadBlob(*captured.ProviderContentRef); err != nil || !bytes.Equal(got, responseBytes) {
		t.Fatal("reopen changed retained submission evidence", err)
	}
	before := questionAnswerLog051(t, path)
	if _, err := (Service{}).Continue(t.Context(), path); err != nil || !bytes.Equal(before, questionAnswerLog051(t, path)) || physicalStarts() != 2 {
		t.Fatal("a second reopen rewrote the fault boundary or replayed the native start", err)
	}
	if stopped, err := submitReviewCue(t, path, log.State.PendingInteraction.InteractionRef, map[string]any{"response_schema": scopedAssignmentRecoveryResponse, "action": "stop"}); err != nil || stopped.PendingInteraction != nil || physicalStarts() != 2 {
		t.Fatal("Stop after publication fault created a launch", stopped, err)
	}
}
