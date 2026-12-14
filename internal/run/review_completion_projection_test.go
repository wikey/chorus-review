package run

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

// completedReviewJourneyPath drives the genuine Review-only fixture under the
// S2 capture identity to its factual completion and returns the run path.
func completedReviewJourneyPath(t *testing.T) string {
	t.Helper()
	path, _, _ := reviewCompletionJourneyFixture(t)
	out, err := executeReviewCompletionGraph(t, path)
	if err != nil || out.Kind != StageTerminal || out.Command != "sing" {
		t.Fatalf("satisfied completion journey outcome=%v command=%v err=%v", out.Kind, out.Command, err)
	}
	return path
}

// completedReviewJourneyRecord locates the published completion record of a
// completed journey.
func completedReviewJourneyRecord(t *testing.T, path string) (store.ContentRef, error) {
	t.Helper()
	admitted := reviewCompletionLog(t, path)
	state := stateFromReducedRunLogV2(admitted.State)
	if state.ReviewControl.CompletedReviewRef == nil {
		t.Fatal("completed journey did not bind its completion record")
	}
	return *state.ReviewControl.CompletedReviewRef, nil
}

// TestListenCompletionSummaryDerivesThroughTheCompletionRecord is the T014
// witness that the listen review summary derives from the admitted candidate
// through the reference-only completion record: the record's damage or a
// severed record-to-candidate reference must refuse listen rather than
// silently falling back to raw candidate material.
func TestListenCompletionSummaryDerivesThroughTheCompletionRecord(t *testing.T) {
	path := completedReviewJourneyPath(t)
	record, err := completedReviewJourneyRecord(t, path)
	if err != nil {
		t.Fatal(err)
	}
	reader := mustReader(t, path)
	data, _, err := Listen(path, "json")
	if err != nil {
		t.Fatalf("listen over a completed journey refused: %v", err)
	}
	var view struct {
		ReviewSummary *ReviewSummary    `json:"review_summary"`
		Review        *ReviewProjection `json:"review"`
	}
	if err := json.Unmarshal(data, &view); err != nil {
		t.Fatal(err)
	}
	if view.ReviewSummary == nil || view.Review == nil {
		t.Fatalf("completed journey listen lost its review summary: %s", data)
	}
	if view.ReviewSummary.SelectedCount != 1 || view.ReviewSummary.PendingRoleCount != 0 || !view.ReviewSummary.CompositionSatisfied || view.ReviewSummary.NormalizedFindingCount == 0 {
		t.Fatalf("completion summary differs from the admitted candidate: %+v", view.ReviewSummary)
	}
	if len(view.Review.RoleSelections) != 1 || view.Review.RoleSelections[0].State != "selected" || view.Review.RoleSelections[0].SelectionSource != "provider_attempt" {
		t.Fatalf("completion projection lost its role outcome or authorship: %+v", view.Review.RoleSelections)
	}
	// The derivation runs through the record: same-length byte damage that
	// leaves the log and candidate intact must refuse listen.
	blobPath, err := reader.BlobPath(record)
	if err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(blobPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(blobPath, bytes.Repeat([]byte(" "), len(original)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Listen(path, "json"); err == nil {
		t.Fatal("listen accepted a damaged completion record instead of refusing it")
	}
}

// TestListenRefusesACompletionRecordThatLostItsCandidate is the T014 witness
// that listen derives the summary through the record's final-candidate
// reference: a record whose reference no longer resolves must refuse rather
// than present raw step material as the completed result.
func TestListenRefusesACompletionRecordThatLostItsCandidate(t *testing.T) {
	path := completedReviewJourneyPath(t)
	record, err := completedReviewJourneyRecord(t, path)
	if err != nil {
		t.Fatal(err)
	}
	reader := mustReader(t, path)
	blobPath, err := reader.BlobPath(record)
	if err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(blobPath)
	if err != nil {
		t.Fatal(err)
	}
	// Flip the candidate reference's first blob digit in place: same record
	// bytes length, same log, but the reference no longer resolves.
	marker := bytes.Index(original, []byte("sha256:"))
	if marker < 0 || marker+len("sha256:")+1 > len(original) {
		t.Fatalf("record carries no flippable candidate reference: %s", original)
	}
	digit := original[marker+len("sha256:")]
	flipped := byte('1')
	if digit == '1' {
		flipped = '0'
	}
	mutated := append([]byte{}, original...)
	mutated[marker+len("sha256:")] = flipped
	if bytes.Equal(mutated, original) {
		t.Fatalf("candidate-reference mutation changed nothing: %s", original)
	}
	if len(mutated) != len(original) {
		t.Fatalf("candidate-reference mutation changed the record length")
	}
	if err := os.WriteFile(blobPath, mutated, 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Listen(path, "json"); err == nil {
		t.Fatal("listen accepted a completion record whose candidate reference does not resolve")
	}
}
