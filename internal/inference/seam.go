package inference

import "encoding/json"

// WrapperIdentity is the configured target identity carried on the seam.
type WrapperIdentity struct {
	TargetRef string `json:"target_ref"`
	Provider  string `json:"provider,omitempty"`
	Model     string `json:"model"`
	API       string `json:"api,omitempty"`
}

// WrapperObservation is the preserved internal observation seam consumed by
// the run layer. The submission boundary constructs it from admitted receipt
// facts; no field gains semantic authority.
type WrapperObservation struct {
	SchemaVersion             int             `json:"schema_version"`
	WrapperSchema             string          `json:"wrapper_schema"`
	ExecutorKind              string          `json:"executor_kind"`
	Model                     string          `json:"model"`
	Availability              string          `json:"availability"`
	OperationOutcome          string          `json:"operation_outcome,omitempty"`
	PreInferenceFailure       string          `json:"pre_inference_failure,omitempty"`
	ConfiguredIdentity        WrapperIdentity `json:"configured_identity"`
	CanonicalSchemaSHA256     string          `json:"canonical_schema_sha256"`
	SchemaSHA256              string          `json:"schema_sha256"`
	ProjectionRef             string          `json:"projection_ref"`
	GenerationSchemaSHA256    string          `json:"generation_schema_sha256"`
	GenerationEnforcement     string          `json:"generation_enforcement"`
	GenerationTransformation  string          `json:"generation_transformation"`
	GenerationObservability   string          `json:"generation_observability"`
	ProviderContentProvenance string          `json:"provider_content_provenance"`
	ToolName                  string          `json:"tool_name,omitempty"`
	ToolChoiceMode            string          `json:"tool_choice_mode,omitempty"`
	StrictRequested           string          `json:"strict_requested,omitempty"`
	CallCount                 int             `json:"call_count"`
	StopReason                string          `json:"stop_reason,omitempty"`
	ResponseID                string          `json:"response_id,omitempty"`
	ResponseStatus            *int            `json:"response_status,omitempty"`
	ErrorCode                 string          `json:"error_code,omitempty"`
	ProviderErrorClass        string          `json:"provider_error_class,omitempty"`
	ProviderErrorMessage      string          `json:"provider_error_message,omitempty"`
	Usage                     json.RawMessage `json:"usage"`
	ProviderContent           []byte          `json:"provider_content,omitempty"`
}

// WrapperObservationV2 is the closed telemetry-free current seam. Raw
// ProviderContent is internal custody materialized as a content ref by run.
type WrapperObservationV2 struct {
	SchemaVersion               int             `json:"schema_version"`
	WrapperSchema               string          `json:"wrapper_schema"`
	ExecutorKind                string          `json:"executor_kind"`
	Model                       string          `json:"model"`
	Availability                string          `json:"availability"`
	OperationOutcome            string          `json:"operation_outcome"`
	PreInferenceFailure         string          `json:"pre_inference_failure,omitempty"`
	ConfiguredIdentity          WrapperIdentity `json:"configured_identity"`
	CanonicalSchemaSHA256       string          `json:"canonical_schema_sha256"`
	SchemaSHA256                string          `json:"schema_sha256"`
	ProjectionRef               string          `json:"projection_ref"`
	GenerationSchemaSHA256      string          `json:"generation_schema_sha256"`
	GenerationEnforcement       string          `json:"generation_enforcement"`
	GenerationTransformation    string          `json:"generation_transformation"`
	GenerationObservability     string          `json:"generation_observability"`
	DesignatedContentProvenance string          `json:"designated_content_provenance"`
	ErrorCode                   string          `json:"error_code,omitempty"`
	ProviderContent             []byte          `json:"-"`
}
