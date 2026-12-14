package run

import (
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

func TestBlockedRootRecordsFailedReviewStepAndExactInitialInputsWithoutDispatch(t *testing.T) {
	ref := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("a", 64), ByteLength: 1}
	created := reducedTestEntry(t, 1, "run_created", `{"run_id":"r","revision":1,"layout_generation":"chorus-review.layout.shared-state.v1","pre_dispatch_blocked":true}`, ref)
	configured := reducedTestEntry(t, 2, "run_configured", `{"configuration_identity":"config"}`, ref)
	refused := reducedTestEntry(t, 3, "step_refused", `{"stage":"review","step":"review","initial_input_count":1}`)
	step, stage := "review", "review"
	refused.StepRef, refused.StageRef = &step, &stage
	inputs := reducedTestEntry(t, 4, "step_inputs_recorded", `{"step":"review","first_index":0,"inputs":[{"artifact_type":"chorus-review.configuration-resolution.v6","content":{"blob_ref":"`+ref.BlobRef+`","byte_length":1}}]}`, ref)
	inputs.StepRef, inputs.StageRef = &step, &stage
	terminal := reducedTestEntry(t, 5, "run_terminal", `{"disposition":"failed","run_status":"failed"}`)
	entries := []store.RunLogEntryV2{created, configured, refused, inputs, terminal}
	computed, err := ReduceRunLog(entries)
	if err != nil || computed.Status != "failed" || computed.NextStepRef != nil || len(computed.StepOrder) != 1 || computed.Steps["review"].Status != "failed" || computed.Steps["review"].Started || len(computed.Steps["review"].Inputs) != 1 {
		t.Fatalf("failed root step lost or invented dispatch: %+v err=%v", computed, err)
	}
	for name, candidate := range map[string][]store.RunLogEntryV2{
		"missing step":   {created, configured, reducedTestEntry(t, 3, "run_terminal", `{"disposition":"failed","run_status":"failed"}`)},
		"missing inputs": {created, configured, refused, reducedTestEntry(t, 4, "run_terminal", `{"disposition":"failed","run_status":"failed"}`)},
		"duplicate step": {created, configured, refused, refused, inputs, terminal},
		"invented start": {created, configured, reducedTestEntry(t, 3, "stage_started", `{"stage":"review","step":"review","initial_input_count":0}`), reducedTestEntry(t, 4, "run_terminal", `{"disposition":"failed","run_status":"failed"}`)},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ReduceRunLog(candidate); err == nil {
				t.Fatal("accepted incomplete or dispatched blocked root")
			}
		})
	}
	wrong := inputs
	wrong.Refs = []store.ContentRef{{BlobRef: "sha256:" + strings.Repeat("b", 64), ByteLength: 1}}
	if _, err := ReduceRunLog([]store.RunLogEntryV2{created, configured, refused, wrong, terminal}); err == nil {
		t.Fatal("accepted blocked root input fact with a mismatched required ref")
	}
}
