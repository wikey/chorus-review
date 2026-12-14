package run

import (
	"encoding/json"
	"testing"

	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/responsecontract"
	"github.com/wikey/chorus-review/internal/store"
	"github.com/wikey/chorus-review/schemas"
)

func TestObservationV2IsClosedTelemetryFreeAndTriggerHonest(t *testing.T) {
	digest := "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	target := inference.SeamTarget{TargetRef: "target", Provider: "provider", Model: "model", API: "api", ExecutorKind: inference.WiringInProcessFixture, CanonicalSchemaSHA256: digest, ProjectionRef: "projection", GenerationSchemaSHA256: digest, GenerationEnforcement: "submission_tool_v1"}
	wrapped := inference.ObservationV2(target, inference.AdmittedSubmission{Content: []byte(`{"ok":true}`)}, inference.AttemptEvidenceV2{Outcome: inference.OutcomeAccepted})
	fact := materializeWrapperFactV2(wrapped)
	fact.ProviderContent = &store.ContentRef{BlobRef: digest, ByteLength: int64(len(wrapped.ProviderContent))}
	encoded := validateObservationV2(t, fact)
	for _, retired := range []string{"terminal_unavailable", "call_count", "usage", "cost", "response_id", "response_status", "stop_reason", "provider_error_class", "provider_error_message", "tool_name", "event_stream", "diagnostics"} {
		var value map[string]any
		_ = json.Unmarshal(encoded, &value)
		if _, exists := value[retired]; exists {
			t.Fatalf("retired field %q appeared: %s", retired, encoded)
		}
	}
	failed := inference.ObservationV2(target, inference.AdmittedSubmission{}, inference.AttemptEvidenceV2{Outcome: inference.OutcomeWiringFailure})
	failed.PreInferenceFailure = inference.OutcomeWiringFailure
	failedFact := materializeWrapperFactV2(failed)
	failedBytes := validateObservationV2(t, failedFact)
	if !observationJSONContainsKey(failedBytes, "pre_inference_failure") {
		t.Fatalf("initial trigger missing: %s", failedBytes)
	}
	failed.PreInferenceFailure = ""
	downstreamBytes := validateObservationV2(t, materializeWrapperFactV2(failed))
	if observationJSONContainsKey(downstreamBytes, "pre_inference_failure") {
		t.Fatalf("downstream trigger was synthesized: %s", downstreamBytes)
	}
	for _, outcome := range []string{inference.OutcomeNoSubmission, inference.OutcomeTimeLimitExceeded, inference.OutcomeProcessFailure, inference.OutcomeSchemaInvalid} {
		mapped := materializeWrapperFactV2(inference.ObservationV2(target, inference.AdmittedSubmission{}, inference.AttemptEvidenceV2{Outcome: outcome}))
		mappedBytes := validateObservationV2(t, mapped)
		if mapped.OperationOutcome != "failed" || mapped.ErrorCode != outcome || observationJSONContainsKey(mappedBytes, "pre_inference_failure") {
			t.Fatalf("outcome %q mapped incorrectly: %s", outcome, mappedBytes)
		}
	}
	schema, _ := schemas.Read("inference-observation-v2.schema.json")
	for label, field := range map[string]any{"unknown": map[string]any{"terminal_unavailable": true}, "null": map[string]any{"pre_inference_failure": nil}} {
		var candidate map[string]any
		_ = json.Unmarshal(downstreamBytes, &candidate)
		for key, value := range field.(map[string]any) {
			candidate[key] = value
		}
		invalid, _ := json.Marshal(candidate)
		if _, err := responsecontract.Validate(schema, invalid); err == nil {
			t.Fatalf("observation v2 accepted %s: %s", label, invalid)
		}
	}
}

func observationJSONContainsKey(encoded []byte, wanted string) bool {
	var value map[string]any
	if json.Unmarshal(encoded, &value) != nil {
		return false
	}
	_, ok := value[wanted]
	return ok
}

func validateObservationV2(t *testing.T, fact wrapperFact) []byte {
	t.Helper()
	encoded, err := json.Marshal(fact)
	if err != nil {
		t.Fatal(err)
	}
	schema, err := schemas.Read("inference-observation-v2.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = responsecontract.Validate(schema, encoded); err != nil {
		t.Fatalf("observation v2 schema rejection: %v\n%s", err, encoded)
	}
	return encoded
}
