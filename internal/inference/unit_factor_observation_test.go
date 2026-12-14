package inference

import (
	"encoding/json"
	"testing"
)

func TestUnitFactorSubmissionReadinessDoesNotInventModelObservations(t *testing.T) {
	target := SeamTarget{TargetRef: "captured-compiler", Provider: "configured-provider", Model: "configured-model", ExecutorKind: "mcp_stdio"}
	for _, tc := range []struct {
		name, outcome string
		marker        bool
	}{
		{"ready silent timeout", OutcomeTimeLimitExceeded, true},
		{"unready timeout", OutcomeTimeLimitExceeded, false},
		{"ready absent submission", OutcomeNoSubmission, true},
		{"observed schema rejection", OutcomeSchemaInvalid, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			observed := ObservationV2(target, AdmittedSubmission{}, AttemptEvidenceV2{Marker: tc.marker, Outcome: tc.outcome})
			if observed.OperationOutcome != "failed" || observed.ErrorCode != tc.outcome || observed.Availability != "other_failure" || len(observed.ProviderContent) != 0 || observed.PreInferenceFailure != "" || observed.ConfiguredIdentity.Model != "configured-model" || observed.GenerationObservability != "submission_record" {
				t.Fatalf("submission facts misrepresented: %+v", observed)
			}
			data, err := json.Marshal(observed)
			if err != nil {
				t.Fatal(err)
			}
			for _, key := range []string{"progress", "usage", "tokens", "cost", "call_count", "response_id", "stop_reason", "running_identity"} {
				if jsonContainsKey(data, key) {
					t.Fatalf("unavailable provider observation invented: %s in %s", key, data)
				}
			}
		})
	}
}
