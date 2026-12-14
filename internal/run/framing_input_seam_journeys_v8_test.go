package run

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/store"
)

// beginCompletedDownstreamRun drives the genuinely downstream fixture (framing
// chorus plus Options chorus) through factual completion under the S2 capture
// identity and returns the awaiting framing-input presentation.
func beginCompletedDownstreamRun(t *testing.T) (string, State, framingInputBriefV1, store.ContentRef) {
	t.Helper()
	root := t.TempDir()
	selection, _ := fixtureSelection(t, root, buildFixture(t), "review")
	if len(selection.Roles) == 0 {
		t.Fatal("downstream completion fixture lacks its Review role")
	}
	for index := range selection.Roles {
		for target := range selection.Roles[index].Targets {
			selection.Roles[index].Targets[target].SupportedProjectionRefs = append(selection.Roles[index].Targets[target].SupportedProjectionRefs, "raw-finding-ballot-response-v2-shared", "problem-counsel-v2-shared", "semantic-framing-questions-v1-shared", "framed-option-candidates-general-v2-shared")
		}
	}
	fixture := newCurrentBallotFixture(t, filepath.Join(root, "storage"), selection, len(selection.Roles), 1)
	enableCompletionOptionsFixture(t, selection)
	initial, err := (Service{}).Sing(context.Background(), fixture.Input)
	if err != nil || initial.Run == nil {
		t.Fatalf("completed downstream journey refused its Framing input presentation: err=%v", err)
	}
	path := *initial.Run
	state := readRunState(t, path)
	if state.ReviewControl.CompletedReviewRef == nil || state.ReviewControl.ApprovedReviewRecordRef != nil {
		t.Fatalf("downstream completion journey bound the wrong Review authority: completed=%v approved=%v", state.ReviewControl.CompletedReviewRef, state.ReviewControl.ApprovedReviewRecordRef)
	}
	completion := *state.ReviewControl.CompletedReviewRef
	if state.Run.Status != "awaiting_input" || state.PendingInteraction == nil {
		t.Fatalf("completed downstream journey did not await its framing input: status=%q pending=%v", state.Run.Status, state.PendingInteraction)
	}
	brief, err := readJSON[framingInputBriefV1](mustReader(t, path), state.PendingInteraction.Brief)
	if err != nil || brief.Family != "framing_input" || brief.Facts.ReviewRecordRef != completion {
		t.Fatalf("completed downstream framing input brief: err=%v family=%q facts=%+v completion=%v", err, brief.Family, brief.Facts, completion)
	}
	return path, state, brief, completion
}

// assertNoFramingWorkOrPlanningGate asserts the shared seam invariants: no
// Framing call was launched (the awaiting boundary owns US2-AC5's zero-call
// rule), and the whole log records no planning-gate passage — no approve
// answer and no historical approval record artifact (US2-AC6).
func assertNoFramingWorkOrPlanningGate(t *testing.T, path string) {
	t.Helper()
	admitted, err := ReadReducedRunLogV2(mustReader(t, path), path)
	if err != nil || admitted.FirstUnreadable != nil {
		t.Fatal(err)
	}
	log := admitted.State
	for _, call := range log.Calls {
		if len(call.Step) >= 7 && call.Step[:7] == "framing" {
			t.Fatalf("Framing call %q launched before its admitted submission", call.Step)
		}
	}
	for _, outputs := range log.Artifacts {
		for _, item := range outputs {
			if item.ArtifactType == "chorus-review.review-record.v2" {
				t.Fatal("completed journey published a historical approval record")
			}
		}
	}
}

// seamAlternateResponse builds the complete admissible alternate for the
// submitted-material journey: the presented typed input with distinct exact
// bytes (indented) plus one operator attachment, both under the captured
// review context and bundle.
func seamAlternateResponse(t *testing.T, reader *store.Store, brief framingInputBriefV1) map[string]any {
	t.Helper()
	response := map[string]any{"response_schema": framingInputResponseV2, "action": "submit_alternate", "presented_input_ref": brief.Facts.PresentedInputRef}
	selectedBytes, err := reader.ReadBlob(brief.Facts.PresentedInputRef)
	if err != nil {
		t.Fatal(err)
	}
	var pretty bytes.Buffer
	if err = json.Indent(&pretty, selectedBytes, "", "  "); err != nil {
		t.Fatal(err)
	}
	selectedBytes = append(pretty.Bytes(), '\n')
	selectedHash := sha256.Sum256(selectedBytes)
	attachment := []byte("Captured completion-seam operator attachment.\n")
	attachHash := sha256.Sum256(attachment)
	response["alternate_input"] = map[string]any{
		"media_type": "application/json", "encoding": "base64", "byte_length": len(selectedBytes), "sha256": "sha256:" + hex.EncodeToString(selectedHash[:]), "data": base64.StdEncoding.EncodeToString(selectedBytes),
		"attachments": []any{map[string]any{"media_type": "text/plain", "encoding": "base64", "byte_length": len(attachment), "sha256": "sha256:" + hex.EncodeToString(attachHash[:]), "data": base64.StdEncoding.EncodeToString(attachment)}},
	}
	return response
}

// seamContinueToNextBoundary continues the run and requires it to reach the
// next operator boundary (an awaiting input) or a terminal outcome without
// refusal.
func seamContinueToNextBoundary(t *testing.T, path string) State {
	t.Helper()
	if _, err := (Service{}).Continue(context.Background(), path); err != nil {
		t.Fatalf("completed seam continuation refused: %v", err)
	}
	state := readRunState(t, path)
	if state.Run.Status == "awaiting_input" {
		if state.PendingInteraction == nil {
			t.Fatal("awaiting seam continuation lost its pending interaction")
		}
		return state
	}
	if state.Run.Status == "terminal" {
		return state
	}
	t.Fatalf("seam continuation parked in status %q", state.Run.Status)
	return state
}

// TestFramingInputSeamJourneysOnCompletedReview is the T018 witness for the
// completed-Review basis at the Framing-input seam: the three admitted choices
// (use the presented input, submit a complete admissible alternate, stop) with
// the submitted material determining the consumed material exactly, zero
// Framing calls before an admitted submission, and no completion evidence
// recording a planning-gate passage.
func TestFramingInputSeamJourneysOnCompletedReview(t *testing.T) {
	t.Run("presented", func(t *testing.T) {
		path, state, brief, completion := beginCompletedDownstreamRun(t)
		assertNoFramingWorkOrPlanningGate(t, path)
		if _, err := submitReviewCue(t, path, state.PendingInteraction.InteractionRef, map[string]any{"response_schema": framingInputResponseV2, "action": "use_presented", "presented_input_ref": brief.Facts.PresentedInputRef}); err != nil {
			t.Fatal(err)
		}
		seamContinueToNextBoundary(t, path)
		admitted, err := ReadReducedRunLogV2(mustReader(t, path), path)
		if err != nil || admitted.FirstUnreadable != nil {
			t.Fatal(err)
		}
		log := admitted.State
		if got := log.Steps["framing_input"].Outputs; len(got) == 0 || got[0] != (ArtifactRef{deliberate.FramingInputSchemaV2, brief.Facts.PresentedInputRef}) {
			t.Fatalf("presented seam consumed %v instead of the presented input", got)
		}
		ballots := log.Steps["framing_ballots"]
		if !ballots.Started || len(ballots.Inputs) == 0 || ballots.Inputs[0].Content != brief.Facts.PresentedInputRef {
			t.Fatalf("Framing ballots did not consume exactly the presented material: %+v", ballots)
		}
		for _, assignment := range readRunState(t, path).AssignmentExecution.Assignments {
			if assignment.AssignmentRef == "" {
				continue
			}
			artifact, err := readJSON[AssignmentV1](mustReader(t, path), assignment.AssignmentArtifactRef)
			if err != nil {
				t.Fatal(err)
			}
			if artifact.StageRef == "framing" && (artifact.TargetPolicySource != "approved_downstream_pin" || artifact.ApprovedDownstreamPinRef == nil || *artifact.ApprovedDownstreamPinRef != completion) {
				t.Fatalf("Framing assignment %s pinned %v instead of the completion record", artifact.AssignmentRef, artifact.ApprovedDownstreamPinRef)
			}
		}
	})

	t.Run("alternate", func(t *testing.T) {
		path, state, brief, _ := beginCompletedDownstreamRun(t)
		assertNoFramingWorkOrPlanningGate(t, path)
		response := seamAlternateResponse(t, mustReader(t, path), brief)
		if _, err := submitReviewCue(t, path, state.PendingInteraction.InteractionRef, response); err != nil {
			t.Fatal(err)
		}
		seamContinueToNextBoundary(t, path)
		admitted, err := ReadReducedRunLogV2(mustReader(t, path), path)
		if err != nil || admitted.FirstUnreadable != nil {
			t.Fatal(err)
		}
		log := admitted.State
		alternate, ok := response["alternate_input"].(map[string]any)
		if !ok {
			t.Fatal("alternate response lost its envelope")
		}
		consumed := ArtifactRef{deliberate.FramingInputSchemaV2, store.ContentRef{BlobRef: alternate["sha256"].(string), ByteLength: int64(alternate["byte_length"].(int))}}
		if got := log.Steps["framing_input"].Outputs; len(got) == 0 || got[0] != consumed {
			t.Fatalf("alternate seam consumed %v instead of the submitted alternate %v", got, consumed)
		}
		if ballots := log.Steps["framing_ballots"]; !ballots.Started || len(ballots.Inputs) == 0 || ballots.Inputs[0].Content != consumed.Content {
			t.Fatalf("Framing ballots did not consume exactly the submitted alternate: %+v", ballots)
		}
	})

	t.Run("stop", func(t *testing.T) {
		path, state, _, _ := beginCompletedDownstreamRun(t)
		assertNoFramingWorkOrPlanningGate(t, path)
		if _, err := submitReviewCue(t, path, state.PendingInteraction.InteractionRef, map[string]any{"response_schema": framingInputResponseV2, "action": "stop"}); err != nil {
			t.Fatal(err)
		}
		if _, err := (Service{}).Continue(context.Background(), path); err != nil {
			t.Fatal(err)
		}
		state = readRunState(t, path)
		if state.Run.Status != "terminal" || state.Terminal == nil {
			t.Fatalf("stop at the seam did not preserve a terminal outcome: status=%q", state.Run.Status)
		}
		assertNoFramingWorkOrPlanningGate(t, path)
		if state.ReviewControl.CompletedReviewRef == nil {
			t.Fatal("stop at the seam lost the completed Review result")
		}
		data, _, err := Listen(path, "json")
		if err != nil {
			t.Fatalf("listen after a seam stop refused: %v", err)
		}
		var view struct {
			ReviewSummary *ReviewSummary `json:"review_summary"`
		}
		if err := json.Unmarshal(data, &view); err != nil || view.ReviewSummary == nil {
			t.Fatalf("listen after a seam stop lost its completed review summary: %s %v", data, err)
		}
	})
}
