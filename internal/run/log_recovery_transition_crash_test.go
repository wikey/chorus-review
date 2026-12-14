package run

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

func TestRecoveryPresentationReopensAfterCompleteLineBeforeAnswer(t *testing.T) {
	runRecoveryPresentationCrash(t, false)
}

func TestRecoveryPresentationReopensAfterRevisionBeforeInteraction(t *testing.T) {
	runRecoveryPresentationCrash(t, true)
}

func runRecoveryPresentationCrash(t *testing.T, beforeInteraction bool) {
	t.Helper()
	f := setupMixedRecoveryFixtureWithModes(t, map[string]string{"systems_architect": "ballot-invalid"})
	logPath := filepath.Join(f.run, store.RunLogV2Name)
	wire, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	admitted, err := ReadReducedRunLogV2(f.reader, f.run)
	if err != nil || admitted.FirstUnreadable != nil {
		t.Fatal(err)
	}
	cut := 0
	for index, entry := range admitted.Entries {
		if entry.Kind == "interaction_requested" && entry.Facts["presentation"] == "recovery" && entry.Facts["interaction_id"] == f.interaction {
			cut = index + 1
			if beforeInteraction {
				cut--
			}
			break
		}
	}
	if cut == 0 || admitted.State.PendingInteraction == nil {
		t.Fatal("native fixture lacks one-line recovery presentation")
	}
	originalRevision := admitted.State.Interactions[f.interaction].Revision
	originalAttempts := len(admitted.State.Attempts)
	// The complete-line rewind is synthetic, not actual controller death.
	if err := os.WriteFile(logPath, bytes.Join(bytes.SplitAfter(wire, []byte{'\n'})[:cut], nil), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(f.run, "state.yaml")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	resumed, err := (Service{}).Continue(context.Background(), f.run)
	if err != nil || resumed.PendingInteraction == nil {
		t.Fatalf("recovery presentation stranded: %+v %v", resumed, err)
	}
	recovered, err := ReadReducedRunLogV2(f.reader, f.run)
	if err != nil || recovered.FirstUnreadable != nil || recovered.State.PendingInteraction == nil || recovered.State.PendingInteraction.InteractionRef != f.interaction || recovered.State.Interactions[f.interaction].Revision != originalRevision || len(recovered.State.Attempts) != originalAttempts {
		t.Fatal("presentation cut changed revision/interaction or repeated an attempt", err)
	}
}

// A valid cue closes its writer and synchronously enters the same executor as
// sing --run; the caller does not have to provide a second completion command.
func TestNativeForwardCueSynchronouslyContinues(t *testing.T) {
	root, run, state := questionMCPUntil051(t, "aria", nil, "framing_input")
	if state.PendingInteraction == nil || stepByRef(&state, "framing_input") == nil {
		t.Fatal("current native ingress did not stop at Framing input")
	}
	id := state.PendingInteraction.InteractionRef
	reader := mustReader(t, run)
	brief, err := readJSON[framingInputBriefV1](reader, state.PendingInteraction.Brief)
	if err != nil {
		t.Fatal(err)
	}
	cue := writeStructuredCue(t, root, "native-forward.yaml", id, map[string]any{"response_schema": framingInputResponseV2, "action": "use_presented", "presented_input_ref": brief.Facts.PresentedInputRef})
	result, err := (Service{}).Cue(context.Background(), CueInput{RunPath: run, AnswerPath: cue})
	if err != nil || result.Command != "cue" || result.Status == nil || *result.Status != "awaiting_input" {
		t.Fatalf("Cue did not synchronously reach Questions answers: %+v %v", result, err)
	}
	admitted, err := ReadReducedRunLogV2(reader, run)
	if err != nil || admitted.FirstUnreadable != nil {
		t.Fatalf("forward log: %v %v", err, admitted.FirstUnreadable)
	}
	log := admitted.State
	if log.Steps["framing_input"].Status != "closed" || log.Steps["framing_ballots"].Status != "closed" || !log.Steps["framing_questions"].Started || log.Interactions[id].Answer == nil || log.PendingInteraction == nil || log.PendingInteraction.InteractionRef == id || log.Interactions[log.PendingInteraction.InteractionRef].Presentation != "framing_questions" {
		t.Fatal("Cue did not complete its actual current successors or re-asked its admitted answer")
	}
	calls, answered := 0, 0
	for _, entry := range admitted.Entries {
		if entry.Kind == "call_authorized" && entry.StepRef != nil && *entry.StepRef == "framing_questions" {
			calls++
		}
		if entry.Kind == "interaction_answered" && entry.Facts["interaction_id"] == id {
			answered++
		}
	}
	if calls != 1 || answered != 1 {
		t.Fatalf("actual single Questions call/once answer=%d/%d", calls, answered)
	}
	final := readRunState(t, run)
	if _, present := publishedStepOutput(stepByRef(&final, "framing_questions"), semanticQuestionPresentationV1); !present {
		t.Fatal("synchronous forward lacked its required published reader context")
	}
}

// TestReviewApprovalCueSynchronouslyContinues retired with the approval
// surface: the satisfied Review completes factually during sing and presents
// its framing_input successor in the same command, so no approve-review cue
// remains to continue synchronously (the synchronous presentation is witnessed
// by the composition legacy-cutover fixture). Unresolved-failure approval
// reachability moves to slice 3's recovery surface.
