package run

import (
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

func TestReduceStepInputBatchesRefuseIncompleteReorderedAndMismatchedContent(t *testing.T) {
	root := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("a", 64), ByteLength: 1}
	first := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("b", 64), ByteLength: 2}
	second := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("c", 64), ByteLength: 3}
	prefix := []store.RunLogEntryV2{
		reducedTestEntry(t, 1, "run_created", `{"run_id":"r","layout_generation":"chorus-review.layout.shared-state.v1"}`, root),
		reducedTestEntry(t, 2, "run_configured", `{"configuration_identity":"config"}`, root),
		reducedTestEntry(t, 3, "stage_started", `{"stage":"review","step":"review","initial_input_count":2}`),
		reducedTestEntry(t, 4, "step_inputs_recorded", `{"step":"review","first_index":0,"inputs":[{"artifact_type":"first","content":{"blob_ref":"`+first.BlobRef+`","byte_length":2}}]}`, first),
	}
	stepRef := "review"
	prefix[3].StepRef = &stepRef
	partial, err := ReduceRunLog(prefix)
	if err != nil || partial.Steps["review"].ExpectedInputs != 2 || len(partial.Steps["review"].Inputs) != 1 {
		t.Fatalf("durable input prefix must be incomplete and readable: %+v err=%v", partial, err)
	}
	badNext := reducedTestEntry(t, 5, "run_terminal", `{"disposition":"failed","run_status":"failed"}`)
	if _, err := ReduceRunLog(append(append([]store.RunLogEntryV2{}, prefix...), badNext)); err == nil {
		t.Fatal("unfinished declared initial inputs allowed next transition")
	}
	last := reducedTestEntry(t, 5, "step_inputs_recorded", `{"step":"review","first_index":1,"inputs":[{"artifact_type":"second","content":{"blob_ref":"`+second.BlobRef+`","byte_length":3}}]}`, second)
	last.StepRef = &stepRef
	complete, err := ReduceRunLog(append(append([]store.RunLogEntryV2{}, prefix...), last))
	if err != nil || len(complete.Steps["review"].Inputs) != 2 {
		t.Fatalf("complete input list did not replay: %+v err=%v", complete, err)
	}
	duplicate := last
	duplicate.Facts = map[string]any{"step": "review", "first_index": 0, "inputs": last.Facts["inputs"]}
	if _, err := ReduceRunLog(append(append([]store.RunLogEntryV2{}, prefix...), duplicate)); err == nil {
		t.Fatal("reordered or duplicate input batch admitted")
	}
	mismatched := last
	mismatched.Refs = []store.ContentRef{first}
	if _, err := ReduceRunLog(append(append([]store.RunLogEntryV2{}, prefix...), mismatched)); err == nil {
		t.Fatal("input batch nested ref mismatch admitted")
	}
}
