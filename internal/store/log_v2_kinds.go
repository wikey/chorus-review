package store

// The ordered run-log kind table keeps legacy rows in place and appends
// native scoped evidence. Every admitted kind has a reducer effect.
var runLogKindsV2 = [...]string{
	"run_created", "run_configured", "source_recorded", "step_planned", "step_refused", "stage_started", "step_inputs_recorded", "stage_finished",
	"assignment_recorded", "wave_recorded", "call_authorized", "attempt_started", "attempt_finished", "process_interrupted", "attempt_artifacts_recorded",
	"wave_settled", "interaction_requested", "interaction_answered", "interaction_rejected",
	"artifact_published", "revision_recorded", "run_terminal", "attempt_scope_observed", "interaction_invalidated",
}

const RunLogKindCountV2 = len(runLogKindsV2)

func RunLogKindsV2() []string {
	return append([]string{}, runLogKindsV2[:]...)
}

func validRunLogKindV2(kind string) bool {
	for _, known := range runLogKindsV2 {
		if kind == known {
			return true
		}
	}
	return false
}
