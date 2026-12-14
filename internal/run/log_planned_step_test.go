package run

import (
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

func TestReducePendingStepBeforeNoCallOptionsInteractionAndReuseAtStageStart(t *testing.T) {
	root := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("a", 64), ByteLength: 1}
	brief := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("b", 64), ByteLength: 2}
	candidate := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("c", 64), ByteLength: 3}
	stepReview, stageReview := "review", "review"
	stepOptions, stageOptions := "options", "options"
	entries := []store.RunLogEntryV2{
		reducedTestEntry(t, 1, "run_created", `{"run_id":"r","layout_generation":"chorus-review.layout.shared-state.v1"}`, root),
		reducedTestEntry(t, 2, "run_configured", `{"configuration_identity":"config"}`, root),
		reducedTestEntry(t, 3, "stage_started", `{"stage":"review","step":"review","initial_input_count":0}`),
		reducedTestEntry(t, 4, "interaction_requested", `{"interaction_id":"interaction-000001","revision":2,"presentation":"review-control"}`, brief, candidate, root),
		reducedTestEntry(t, 5, "interaction_answered", `{"interaction_id":"interaction-000001","revision":2,"actions":["approve_review"]}`, root),
		reducedTestEntry(t, 6, "stage_finished", `{"stage":"review","step":"review","outcome":"completed"}`, root),
		reducedTestEntry(t, 7, "stage_finished", `{"stage":"framing","step":"framing","outcome":"omitted"}`),
		reducedTestEntry(t, 8, "step_planned", `{"stage":"options","step":"options","planned_input_count":2}`),
		reducedTestEntry(t, 9, "step_inputs_recorded", `{"step":"options","first_index":0,"inputs":[{"artifact_type":"chorus-review.review-record.v2","content":{"blob_ref":"`+root.BlobRef+`","byte_length":1}},{"artifact_type":"chorus-review.review-candidate.v1","content":{"blob_ref":"`+candidate.BlobRef+`","byte_length":3}}]}`, root, candidate),
		reducedTestEntry(t, 10, "interaction_requested", `{"interaction_id":"interaction-000002","revision":3,"presentation":"option_choice"}`, brief),
		reducedTestEntry(t, 11, "interaction_answered", `{"interaction_id":"interaction-000002","revision":3,"actions":["select_options"]}`, root),
		reducedTestEntry(t, 12, "stage_started", `{"stage":"options","step":"options","initial_input_count":2}`),
	}
	for _, index := range []int{3, 4} {
		entries[index].StepRef, entries[index].StageRef = &stepReview, &stageReview
	}
	for _, index := range []int{7, 8, 9, 10, 11} {
		entries[index].StepRef, entries[index].StageRef = &stepOptions, &stageOptions
	}
	planned, err := ReduceRunLog(entries[:9])
	if err != nil || !reflect.DeepEqual(planned.StepOrder, []string{"review", "framing", "options"}) || planned.Steps["options"].Status != "pending" || len(planned.Steps["options"].Inputs) != 2 || planned.NextStepRef == nil || *planned.NextStepRef != "options" {
		t.Fatalf("pending Options step missing before a stage start: %+v err=%v", planned, err)
	}
	noCall, err := ReduceRunLog(entries[:10])
	if err != nil || noCall.Steps["options"].Status != "awaiting_input" || noCall.PendingInteraction == nil {
		t.Fatalf("no-call presentation over pending step refused: %+v err=%v", noCall, err)
	}
	started, err := ReduceRunLog(entries)
	if err != nil || started.Steps["options"].Status != "pending" || !started.Steps["options"].Started || !reflect.DeepEqual(started.StepOrder, planned.StepOrder) || len(started.Steps["options"].Inputs) != 2 {
		t.Fatalf("future stage start duplicated or replaced planned step: %+v err=%v", started, err)
	}

	missingInputs := append([]store.RunLogEntryV2{}, entries[:8]...)
	attemptedStart := reducedTestEntry(t, 9, "stage_started", `{"stage":"options","step":"options","initial_input_count":2}`)
	attemptedStart.StepRef, attemptedStart.StageRef = &stepOptions, &stageOptions
	if _, err = ReduceRunLog(append(missingInputs, attemptedStart)); err == nil || !strings.Contains(err.Error(), "precedes completion") {
		t.Fatalf("accepted a planned step with incomplete initial inputs: %v", err)
	}
	duplicate := reducedTestEntry(t, 10, "step_planned", `{"stage":"options","step":"options","planned_input_count":2}`)
	duplicate.StepRef, duplicate.StageRef = &stepOptions, &stageOptions
	if _, err = ReduceRunLog(append(append([]store.RunLogEntryV2{}, entries[:9]...), duplicate)); err == nil || !strings.Contains(err.Error(), "already planned") {
		t.Fatalf("accepted a duplicate planned step: %v", err)
	}
	mismatched := reducedTestEntry(t, 10, "stage_started", `{"stage":"options","step":"options","initial_input_count":3}`)
	mismatched.StepRef, mismatched.StageRef = &stepOptions, &stageOptions
	if _, err = ReduceRunLog(append(append([]store.RunLogEntryV2{}, entries[:9]...), mismatched)); err == nil || !strings.Contains(err.Error(), "cannot start from its recorded plan") {
		t.Fatalf("accepted a stage start that invents an input: %v", err)
	}
}
