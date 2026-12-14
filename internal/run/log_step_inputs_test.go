package run

import (
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

func TestReduceStageStartedKeepsOriginalInputAndStepOrder(t *testing.T) {
	root := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("a", 64), ByteLength: 1}
	input := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("b", 64), ByteLength: 2}
	created := reducedTestEntry(t, 1, "run_created", `{"run_id":"r-1","layout_generation":"chorus-review.layout.shared-state.v1"}`, root)
	configured := reducedTestEntry(t, 2, "run_configured", `{"configuration_identity":"config-1"}`, root)
	started := reducedTestEntry(t, 3, "stage_started", `{"stage":"review","step":"step-b","initial_input_count":1}`)
	batch := reducedTestEntry(t, 4, "step_inputs_recorded", `{"step":"step-b","first_index":0,"inputs":[{"artifact_type":"chorus-review.input.v1","content":{"blob_ref":"`+input.BlobRef+`","byte_length":2}}]}`, input)
	stepRef := "step-b"
	batch.StepRef = &stepRef
	second := reducedTestEntry(t, 5, "stage_started", `{"stage":"framing","step":"step-a","initial_input_count":0}`)
	state, err := ReduceRunLog([]store.RunLogEntryV2{created, configured, started, batch, second})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(state.StepOrder, []string{"step-b", "step-a"}) || !reflect.DeepEqual(state.Steps["step-b"].Inputs, []ArtifactRef{{ArtifactType: "chorus-review.input.v1", Content: input}}) || len(state.Steps["step-a"].Inputs) != 0 {
		t.Fatalf("ordered stage inputs: order=%v steps=%+v", state.StepOrder, state.Steps)
	}
	missing := started
	missing.Facts = map[string]any{"stage": "review", "step": "step-b"}
	if _, err := ReduceRunLog([]store.RunLogEntryV2{created, configured, missing}); err == nil {
		t.Fatal("missing initial input count admitted")
	}
	mismatch := batch
	mismatch.Refs = []store.ContentRef{root}
	if _, err := ReduceRunLog([]store.RunLogEntryV2{created, configured, started, mismatch}); err == nil {
		t.Fatal("nested input content not equal to entry ref admitted")
	}
	short := batch
	short.Refs = []store.ContentRef{}
	if _, err := ReduceRunLog([]store.RunLogEntryV2{created, configured, started, short}); err == nil {
		t.Fatal("initial input lacking execution-required ref admitted")
	}
}
