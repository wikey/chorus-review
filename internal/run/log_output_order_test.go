package run

import (
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

func TestReduceOutputFactsRequireContiguousTypedRefsAndOwningStep(t *testing.T) {
	ref := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("a", 64), ByteLength: 1}
	step, stage := "review", "review"
	entries := []store.RunLogEntryV2{
		reducedTestEntry(t, 1, "run_created", `{"run_id":"r","layout_generation":"chorus-review.layout.shared-state.v1"}`, ref),
		reducedTestEntry(t, 2, "run_configured", `{"configuration_identity":"config"}`, ref),
		reducedTestEntry(t, 3, "stage_started", `{"stage":"review","step":"review","initial_input_count":0}`),
		reducedTestEntry(t, 4, "artifact_published", `{"step":"review","output_index":0,"artifact_type":"chorus-review.normalized-findings.v1"}`, ref),
		reducedTestEntry(t, 5, "artifact_published", `{"step":"review","output_index":1,"artifact_type":"chorus-review.review-candidate.v1"}`, ref),
	}
	for _, index := range []int{3, 4} {
		entries[index].StepRef, entries[index].StageRef = &step, &stage
	}
	correct, err := ReduceRunLog(entries)
	if err != nil || len(correct.Steps[step].Outputs) != 2 || correct.Steps[step].Outputs[1].ArtifactType != "chorus-review.review-candidate.v1" {
		t.Fatalf("ordered outputs missing: %+v err=%v", correct.Steps[step].Outputs, err)
	}
	for name, bad := range map[string]store.RunLogEntryV2{
		"missing index":  reducedTestEntry(t, 5, "artifact_published", `{"step":"review","output_index":2,"artifact_type":"candidate"}`, ref),
		"repeated index": reducedTestEntry(t, 5, "artifact_published", `{"step":"review","output_index":0,"artifact_type":"candidate"}`, ref),
		"unbound ref":    reducedTestEntry(t, 5, "artifact_published", `{"step":"review","output_index":1,"artifact_type":"candidate"}`),
	} {
		bad.StepRef, bad.StageRef = &step, &stage
		if _, err := ReduceRunLog(append(append([]store.RunLogEntryV2{}, entries[:4]...), bad)); err == nil {
			t.Errorf("accepted %s", name)
		}
	}
	wrongStage := entries[4]
	other := "framing"
	wrongStage.StageRef = &other
	if _, err := ReduceRunLog(append(append([]store.RunLogEntryV2{}, entries[:4]...), wrongStage)); err == nil {
		t.Fatal("accepted an output from a different stage")
	}
}
