package run

import (
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

func TestReduceReviewControlCandidateAndApprovalOnlyFromOwnTransitions(t *testing.T) {
	ref := func(letter string, n int64) store.ContentRef {
		return store.ContentRef{BlobRef: "sha256:" + strings.Repeat(letter, 64), ByteLength: n}
	}
	root, brief, candidate, facts, answer, record := ref("a", 1), ref("b", 2), ref("c", 3), ref("d", 4), ref("e", 5), ref("f", 6)
	stage, step := "review", "review"
	entries := []store.RunLogEntryV2{
		reducedTestEntry(t, 1, "run_created", `{"run_id":"r","layout_generation":"chorus-review.layout.shared-state.v1"}`, root),
		reducedTestEntry(t, 2, "run_configured", `{"configuration_identity":"config"}`, root),
		reducedTestEntry(t, 3, "stage_started", `{"stage":"review","step":"review","initial_input_count":0}`),
		reducedTestEntry(t, 4, "interaction_requested", `{"interaction_id":"interaction-000001","revision":2,"presentation":"review-control"}`, brief, candidate, facts),
		reducedTestEntry(t, 5, "interaction_answered", `{"interaction_id":"interaction-000001","revision":2,"actions":["approve_review"]}`, answer),
		reducedTestEntry(t, 6, "stage_finished", `{"stage":"review","step":"review","outcome":"completed"}`, record),
	}
	for _, index := range []int{3, 4, 5} {
		entries[index].StageRef, entries[index].StepRef = &stage, &step
	}
	before, err := ReduceRunLog(entries[:4])
	if err != nil || before.ReviewControl.CurrentCandidateRef == nil || *before.ReviewControl.CurrentCandidateRef != candidate || before.ReviewControl.CandidateRevision != 1 || before.ReviewControl.ApprovedReviewRecordRef != nil || before.ReviewControl.RosterFrozen {
		t.Fatalf("candidate presentation invented or lost Review-control facts: %+v err=%v", before.ReviewControl, err)
	}
	answered, err := ReduceRunLog(entries[:5])
	if err != nil || answered.ReviewControl.RosterFrozen || answered.ReviewControl.ApprovedReviewRecordRef != nil {
		t.Fatalf("answer alone froze roster before its approved record: %+v err=%v", answered.ReviewControl, err)
	}
	approved, err := ReduceRunLog(entries)
	if err != nil || !approved.ReviewControl.RosterFrozen || approved.ReviewControl.ApprovedReviewRecordRef == nil || *approved.ReviewControl.ApprovedReviewRecordRef != record {
		t.Fatalf("completed Review result did not bind its approval: %+v err=%v", approved.ReviewControl, err)
	}
	withoutCandidate := append([]store.RunLogEntryV2{}, entries[:3]...)
	missing := entries[3]
	missing.Refs = []store.ContentRef{brief}
	if _, err := ReduceRunLog(append(withoutCandidate, missing)); err == nil {
		t.Fatal("accepted a Review-control presentation lacking its captured candidate and facts")
	}
	stopped := append([]store.RunLogEntryV2{}, entries...)
	stopped[5] = reducedTestEntry(t, 6, "stage_finished", `{"stage":"review","step":"review","outcome":"stopped"}`, record)
	stopped[5].StageRef, stopped[5].StepRef = &stage, &step
	stopState, err := ReduceRunLog(stopped)
	if err != nil || stopState.ReviewControl.RosterFrozen || stopState.ReviewControl.ApprovedReviewRecordRef != nil {
		t.Fatalf("stopped Review acquired approval: %+v err=%v", stopState.ReviewControl, err)
	}
}
