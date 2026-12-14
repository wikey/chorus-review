package store

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

func TestRunLogV2ClosedKindTableReconcilesContract(t *testing.T) {
	want := []string{
		"run_created", "run_configured", "source_recorded", "step_planned", "step_refused", "stage_started", "step_inputs_recorded", "stage_finished",
		"assignment_recorded", "wave_recorded", "call_authorized", "attempt_started", "attempt_finished", "process_interrupted", "attempt_artifacts_recorded",
		"wave_settled", "interaction_requested", "interaction_answered", "interaction_rejected",
		"artifact_published", "revision_recorded", "run_terminal", "attempt_scope_observed", "interaction_invalidated",
	}
	if got := RunLogKindsV2(); !reflect.DeepEqual(got, want) {
		t.Fatalf("v2 kind contract mismatch: %q", got)
	}
	for _, kind := range want {
		if _, err := NewRunLogEntryV2(2, time.Now(), kind, nil, nil, []ContentRef{}, json.RawMessage(`{}`), ""); err != nil {
			t.Fatalf("kind %s refused: %v", kind, err)
		}
	}
	for _, retired := range []string{"fork_created", "source_materialized", "cache_reused", "state_replaced", "report_published", "operation_failed", "future_unknown"} {
		if entry, err := NewRunLogEntryV2(2, time.Now(), retired, nil, nil, []ContentRef{}, json.RawMessage(`{}`), ""); err == nil {
			t.Fatalf("retired or unknown v2 kind admitted: %#v", entry)
		}
	}
}
