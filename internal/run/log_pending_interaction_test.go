package run

import (
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

// The reducer leaves forward completion unclaimed until the actual result,
// stage outcome and successor events arrive; it never infers them from bytes.
func TestNativeAnswerProjectionNeedsActualForwardEvents(t *testing.T) {
	ref := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("b", 64), ByteLength: 1}
	step, stage := "framing", "framing"
	entries := []store.RunLogEntryV2{
		reducedTestEntry(t, 1, "run_created", `{"run_id":"r","layout_generation":"chorus-review.layout.shared-state.v1"}`, ref),
		reducedTestEntry(t, 2, "run_configured", `{"configuration_identity":"config"}`, ref),
		reducedTestEntry(t, 3, "stage_started", `{"stage":"framing","step":"framing","inputs":[]}`),
		reducedTestEntry(t, 4, "interaction_requested", `{"interaction_id":"interaction-000001","revision":2,"presentation":"decision_frame"}`, ref),
		reducedTestEntry(t, 5, "interaction_answered", `{"interaction_id":"interaction-000001","revision":2,"actions":["complete_framing"]}`, ref),
	}
	for i := 2; i < len(entries); i++ {
		entries[i].StepRef, entries[i].StageRef = &step, &stage
	}
	projection, err := ReduceRunLog(entries)
	if err != nil {
		t.Fatal(err)
	}
	if projection.Status != "running" || projection.PendingInteraction != nil || projection.Interactions["interaction-000001"].Answer == nil || projection.Steps[step].Status != "open" || projection.Steps[step].Result != nil || projection.NextStepRef == nil || *projection.NextStepRef != step {
		t.Fatal("accepted answer was re-asked or silently completed")
	}
	if _, exists := projection.Steps["options"]; exists {
		t.Fatal("reducer fabricated a successor")
	}
	// The old decision-frame frontier ladder is retired. Current Operator
	// ordering and accepted-prefix cuts are covered by engine_operator_test.go;
	// these live reducer assertions remain independent of effect selection.
}

func TestReduceInteractionTracksPendingBriefAndAwaitingStatusAtEachPrefix(t *testing.T) {
	ref := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("a", 64), ByteLength: 1}
	entries := []store.RunLogEntryV2{
		reducedTestEntry(t, 1, "run_created", `{"run_id":"r","layout_generation":"chorus-review.layout.shared-state.v1"}`, ref),
		reducedTestEntry(t, 2, "run_configured", `{"configuration_identity":"config"}`, ref),
		reducedTestEntry(t, 3, "stage_started", `{"stage":"review","step":"review","inputs":[]}`),
		reducedTestEntry(t, 4, "interaction_requested", `{"interaction_id":"interaction-000001","revision":2,"presentation":"review-control"}`, ref, ref, ref),
		reducedTestEntry(t, 5, "interaction_answered", `{"interaction_id":"interaction-000001","revision":2,"actions":["approve"]}`, ref),
	}
	step, stage := "review", "review"
	entries[3].StepRef, entries[3].StageRef = &step, &stage
	entries[4].StepRef, entries[4].StageRef = &step, &stage
	pending, err := ReduceRunLog(entries[:4])
	if err != nil {
		t.Fatal(err)
	}
	if pending.Status != "awaiting_input" || pending.Steps[step].Status != "awaiting_input" || pending.NextInteractionNumber != 2 || pending.PendingInteraction == nil || pending.PendingInteraction.InteractionRef != "interaction-000001" || pending.PendingInteraction.Brief != ref {
		t.Fatalf("pending boundary did not retain brief and statuses: %+v", pending)
	}
	answered, err := ReduceRunLog(entries)
	if err != nil {
		t.Fatal(err)
	}
	if answered.Status != "running" || answered.Steps[step].Status != "open" || answered.PendingInteraction != nil || answered.NextInteractionNumber != 2 {
		t.Fatalf("accepted answer did not clear pending state: %+v", answered)
	}
	refused := reducedTestEntry(t, 5, "interaction_rejected", `{"interaction_id":"interaction-000001","revision":2,"reason":"invalid"}`)
	refused.StepRef, refused.StageRef = &step, &stage
	prefix, err := ReduceRunLog(append(append([]store.RunLogEntryV2{}, entries[:4]...), refused))
	if err != nil || prefix.Status != "awaiting_input" || prefix.PendingInteraction == nil || prefix.Steps[step].Status != "awaiting_input" {
		t.Fatalf("refused answer did not preserve pending brief: %+v err=%v", prefix, err)
	}
	wrong := entries[3]
	wrong.Facts = map[string]any{"interaction_id": "interaction-000003", "revision": int64(2), "presentation": "review-control"}
	if _, err := ReduceRunLog(append(append([]store.RunLogEntryV2{}, entries[:3]...), wrong)); err == nil {
		t.Fatal("out-of-order interaction number admitted")
	}
}
