package run

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

// The committing event for factual Review completion is the completion record's
// artifact_published event at the review_completion step (D6). The binding is
// published-once, mirroring the approved-record rule, and the reducer uses the
// admitted reference without decoding record content: no operator-attributed
// event carries completion, and no new log kind exists.

func TestReduceCompletionRecordBindsOnceFromCommittingEvent(t *testing.T) {
	ref := func(letter string, n int64) store.ContentRef {
		return store.ContentRef{BlobRef: "sha256:" + strings.Repeat(letter, 64), ByteLength: n}
	}
	root, record, result := ref("a", 1), ref("b", 2), ref("c", 3)
	step, stage := reviewCompletionStepRef, "review"
	entries := []store.RunLogEntryV2{
		reducedTestEntry(t, 1, "run_created", `{"run_id":"r","layout_generation":"chorus-review.layout.shared-state.v1"}`, root),
		reducedTestEntry(t, 2, "run_configured", `{"configuration_identity":"config"}`, root),
		reducedTestEntry(t, 3, "stage_started", `{"stage":"review","step":"`+reviewCompletionStepRef+`","initial_input_count":0}`),
		reducedTestEntry(t, 4, "artifact_published", `{"step":"`+reviewCompletionStepRef+`","output_index":0,"artifact_type":"`+ReviewCompletionArtifactV1+`"}`, record),
	}
	for _, index := range []int{2, 3} {
		entries[index].StepRef, entries[index].StageRef = &step, &stage
	}
	// The completion publication binds the record reference published-once from
	// its committing event. A clean completion presents no interaction, so the
	// binding must not require a presented review-control candidate, and no
	// operator-attributed event participates.
	completed, err := ReduceRunLog(entries)
	if err != nil {
		t.Fatalf("completion publication refused: %v", err)
	}
	if completed.ReviewControl.CompletedReviewRef == nil || *completed.ReviewControl.CompletedReviewRef != record {
		t.Fatalf("completed Review result did not bind its record: %+v", completed.ReviewControl)
	}
	if completed.ReviewControl.CurrentCandidateRef != nil {
		t.Fatalf("completion binding invented a presented candidate: %+v", completed.ReviewControl)
	}
	if completed.PendingInteraction != nil {
		t.Fatalf("completion binding required an operator interaction: %+v", completed.PendingInteraction)
	}

	// Re-admission replays the same admitted publication events and keeps
	// exactly one CompletedReviewRef with the step closed on its recorded
	// result and outputs, the state the graph-generic restoration path reads.
	committed := append(append([]store.RunLogEntryV2{}, entries...), reducedTestEntry(t, 5, "stage_finished", `{"stage":"review","step":"`+reviewCompletionStepRef+`","outcome":"completed"}`, result))
	committed[4].StepRef, committed[4].StageRef = &step, &stage
	firstPass, err := ReduceRunLog(committed)
	if err != nil {
		t.Fatalf("committed completion sequence refused: %v", err)
	}
	secondPass, err := ReduceRunLog(committed)
	if err != nil {
		t.Fatalf("completion re-admission refused: %v", err)
	}
	if firstPass.ReviewControl.CompletedReviewRef == nil || secondPass.ReviewControl.CompletedReviewRef == nil || *firstPass.ReviewControl.CompletedReviewRef != record || *secondPass.ReviewControl.CompletedReviewRef != record {
		t.Fatalf("re-admission lost the single completion record: %+v %+v", firstPass.ReviewControl, secondPass.ReviewControl)
	}
	if closed := firstPass.Steps[reviewCompletionStepRef]; closed.Status != "closed" || closed.Outcome != "completed" || closed.Result == nil || *closed.Result != result || len(closed.Outputs) != 1 || closed.Outputs[0].ArtifactType != ReviewCompletionArtifactV1 {
		t.Fatalf("completion step did not close on its recorded result and outputs: %+v", closed)
	}

	// Published-once: a second completion record publication at the same step
	// duplicates its record and refuses.
	duplicate := append(append([]store.RunLogEntryV2{}, committed...), reducedTestEntry(t, 6, "artifact_published", `{"step":"`+reviewCompletionStepRef+`","output_index":1,"artifact_type":"`+ReviewCompletionArtifactV1+`"}`, record))
	duplicate[5].StepRef, duplicate[5].StageRef = &step, &stage
	if _, err := ReduceRunLog(duplicate); err == nil || !strings.Contains(err.Error(), "duplicates its record") {
		t.Fatalf("duplicate completion publication accepted: %v", err)
	}

	// The binding is scoped to the committing step and its typed artifact: the
	// same artifact type published by another review step does not complete the
	// Review, and another artifact type at the completion step does not bind.
	otherStep := "review"
	elsewhere := append([]store.RunLogEntryV2{}, entries[0], entries[1])
	elsewhere = append(elsewhere, reducedTestEntry(t, 3, "stage_started", `{"stage":"review","step":"review","initial_input_count":0}`))
	elsewhere = append(elsewhere, reducedTestEntry(t, 4, "artifact_published", `{"step":"review","output_index":0,"artifact_type":"`+ReviewCompletionArtifactV1+`"}`, record))
	elsewhere[2].StepRef, elsewhere[2].StageRef = &otherStep, &stage
	elsewhere[3].StepRef, elsewhere[3].StageRef = &otherStep, &stage
	misplaced, err := ReduceRunLog(elsewhere)
	if err != nil {
		t.Fatalf("unrelated publication refused: %v", err)
	}
	if misplaced.ReviewControl.CompletedReviewRef != nil {
		t.Fatalf("publication outside the completion step completed the Review: %+v", misplaced.ReviewControl)
	}
}

func TestReduceCompletionPublicationFaultsNameTheirBoundary(t *testing.T) {
	ref := func(letter string, n int64) store.ContentRef {
		return store.ContentRef{BlobRef: "sha256:" + strings.Repeat(letter, 64), ByteLength: n}
	}
	root, record := ref("a", 1), ref("b", 2)
	base := []store.RunLogEntryV2{
		reducedTestEntry(t, 1, "run_created", `{"run_id":"r","layout_generation":"chorus-review.layout.shared-state.v1"}`, root),
		reducedTestEntry(t, 2, "run_configured", `{"configuration_identity":"config"}`, root),
	}
	step, stage := reviewCompletionStepRef, "review"

	// Covered read fault: publishing before the step exists. Mutation: the
	// stage_started event is absent. Reading boundary: the reduced step table.
	// Observed fault: the output has no matching step at its next index.
	orphan := append(append([]store.RunLogEntryV2{}, base...), reducedTestEntry(t, 3, "artifact_published", `{"step":"`+reviewCompletionStepRef+`","output_index":0,"artifact_type":"`+ReviewCompletionArtifactV1+`"}`, record))
	orphan[2].StepRef, orphan[2].StageRef = &step, &stage
	if _, err := ReduceRunLog(orphan); err == nil || !strings.Contains(err.Error(), "has no matching step") {
		t.Fatalf("unowned completion publication accepted: %v", err)
	}

	// Covered read fault: a repeated output index. Mutation: the committing
	// event replays index 0. Reading boundary: the step's recorded outputs.
	// Observed fault: the output index is not the next index.
	started := append(append([]store.RunLogEntryV2{}, base...), reducedTestEntry(t, 3, "stage_started", `{"stage":"review","step":"`+reviewCompletionStepRef+`","initial_input_count":0}`))
	started[2].StepRef, started[2].StageRef = &step, &stage
	repeated := append(append([]store.RunLogEntryV2{}, started...), reducedTestEntry(t, 4, "artifact_published", `{"step":"`+reviewCompletionStepRef+`","output_index":0,"artifact_type":"`+ReviewCompletionArtifactV1+`"}`, record), reducedTestEntry(t, 5, "artifact_published", `{"step":"`+reviewCompletionStepRef+`","output_index":0,"artifact_type":"`+ReviewCompletionArtifactV1+`"}`, record))
	repeated[3].StepRef, repeated[3].StageRef = &step, &stage
	repeated[4].StepRef, repeated[4].StageRef = &step, &stage
	if _, err := ReduceRunLog(repeated); err == nil || !strings.Contains(err.Error(), "next index") {
		t.Fatalf("repeated completion output index accepted: %v", err)
	}
}

func TestReviewCompletionRecordCarriesOnlyItsThreeAdmittedFacts(t *testing.T) {
	candidate := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("c", 64), ByteLength: 3}
	record := newReviewCompletionRecordV1(candidate)
	if record.CompletionSchema != ReviewCompletionArtifactV1 || record.FinalCandidateRef != candidate || record.ProcessingOutcome != "completed" {
		t.Fatalf("completion record lost its schema, candidate, or processing attribution: %+v", record)
	}
	// US1-AC3: the record bytes carry exactly schema, final candidate
	// reference, and processing-outcome attribution, with no approval-answer
	// reference and no operator attribution anywhere in the serialized value.
	encoded, err := json.Marshal(record)
	if err != nil {
		t.Fatalf("completion record did not serialize: %v", err)
	}
	var facts map[string]any
	if err := json.Unmarshal(encoded, &facts); err != nil {
		t.Fatalf("completion record bytes are not a JSON object: %v", err)
	}
	if len(facts) != 3 || facts["completion_schema"] != ReviewCompletionArtifactV1 {
		t.Fatalf("completion record bytes lost their three-fact shape: %s", encoded)
	}
	if strings.Contains(string(encoded), "approv") || strings.Contains(string(encoded), "operator") || strings.Contains(string(encoded), "answer") {
		t.Fatalf("completion record bytes carry approval or operator attribution: %s", encoded)
	}
	if facts["final_candidate_ref"] == nil || facts["processing_outcome"] != "completed" {
		t.Fatalf("completion record bytes lost their candidate or processing attribution: %s", encoded)
	}
}
