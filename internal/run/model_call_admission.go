package run

import (
	"encoding/json"
	"errors"

	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

const ModelCallAdmissionArtifactV1 = "chorus-review.model-call-admission.v1"

type ModelCallAdmissionV1 struct {
	AdmissionSchema      string            `json:"admission_schema"`
	AttemptID            string            `json:"attempt_id"`
	RequestRef           store.ContentRef  `json:"request_ref"`
	DesignatedContentRef *store.ContentRef `json:"designated_content_ref"`
	BindingRef           string            `json:"binding_ref"`
	ContextRef           string            `json:"context_ref"`
	SemanticPolicyRef    string            `json:"semantic_policy_ref"`
	Authorship           string            `json:"authorship"`
	GenerationStatus     string            `json:"generation_status"`
	CanonicalStatus      string            `json:"canonical_status"`
	SemanticStatus       string            `json:"semantic_status"`
	Outcome              string            `json:"outcome"`
	GenerationCode       *string           `json:"generation_code"`
	CanonicalCode        *string           `json:"canonical_code"`
	SemanticCode         *string           `json:"semantic_code"`
	StructuredValueRef   *store.ContentRef `json:"structured_value_ref"`
}

func validateModelCallAdmission(value ModelCallAdmissionV1) error {
	if value.AdmissionSchema != ModelCallAdmissionArtifactV1 || value.AttemptID == "" || !validContentRef(value.RequestRef) || value.BindingRef == "" || value.ContextRef == "" || value.SemanticPolicyRef == "" {
		return errors.New("invalid model-call admission identity")
	}
	if value.DesignatedContentRef != nil && !validContentRef(*value.DesignatedContentRef) || value.StructuredValueRef != nil && !validContentRef(*value.StructuredValueRef) {
		return errors.New("invalid model-call admission content ref")
	}
	code := func(value *string, expected string) bool { return value == nil || *value == expected }
	if !code(value.GenerationCode, "generation_schema_rejected") || !code(value.CanonicalCode, "canonical_schema_rejected") || !code(value.SemanticCode, "semantic_policy_rejected") {
		return errors.New("unbounded model-call admission code")
	}
	valid := false
	switch value.Authorship + "/" + value.Outcome {
	case "provider/absent", "operator/absent":
		valid = value.DesignatedContentRef == nil && value.GenerationStatus == "not_observed" && value.CanonicalStatus == "not_evaluated" && value.SemanticStatus == "not_evaluated" && value.GenerationCode == nil && value.CanonicalCode == nil && value.SemanticCode == nil && value.StructuredValueRef == nil
	case "provider/projection_invalid":
		valid = value.DesignatedContentRef != nil && value.GenerationStatus == "rejected" && value.CanonicalStatus == "not_evaluated" && value.SemanticStatus == "not_evaluated" && value.GenerationCode != nil && value.CanonicalCode == nil && value.SemanticCode == nil && value.StructuredValueRef == nil
	case "provider/canonical_invalid":
		valid = value.DesignatedContentRef != nil && value.GenerationStatus == "accepted" && value.CanonicalStatus == "rejected" && value.SemanticStatus == "not_evaluated" && value.GenerationCode == nil && value.CanonicalCode != nil && value.SemanticCode == nil && value.StructuredValueRef == nil
	case "provider/semantic_invalid":
		valid = value.DesignatedContentRef != nil && value.GenerationStatus == "accepted" && value.CanonicalStatus == "accepted" && value.SemanticStatus == "rejected" && value.GenerationCode == nil && value.CanonicalCode == nil && value.SemanticCode != nil && value.StructuredValueRef != nil
	case "provider/accepted":
		valid = value.DesignatedContentRef != nil && value.GenerationStatus == "accepted" && value.CanonicalStatus == "accepted" && (value.SemanticStatus == "accepted" || value.SemanticStatus == "not_applicable") && value.GenerationCode == nil && value.CanonicalCode == nil && value.SemanticCode == nil && value.StructuredValueRef != nil
	case "operator/canonical_invalid":
		valid = value.DesignatedContentRef != nil && value.GenerationStatus == "not_observed" && value.CanonicalStatus == "rejected" && value.SemanticStatus == "not_evaluated" && value.GenerationCode == nil && value.CanonicalCode != nil && value.SemanticCode == nil && value.StructuredValueRef == nil
	case "operator/semantic_invalid":
		valid = value.DesignatedContentRef != nil && value.GenerationStatus == "not_observed" && value.CanonicalStatus == "accepted" && value.SemanticStatus == "rejected" && value.GenerationCode == nil && value.CanonicalCode == nil && value.SemanticCode != nil && value.StructuredValueRef != nil
	case "operator/accepted":
		valid = value.DesignatedContentRef != nil && value.GenerationStatus == "not_observed" && value.CanonicalStatus == "accepted" && (value.SemanticStatus == "accepted" || value.SemanticStatus == "not_applicable") && value.GenerationCode == nil && value.CanonicalCode == nil && value.SemanticCode == nil && value.StructuredValueRef != nil
	}
	if !valid {
		return errors.New("incoherent model-call admission outcome")
	}
	return nil
}

type modelCallAdmissionResult struct {
	Fact             ModelCallAdmissionV1
	Value            any
	PolicyContentRef store.ContentRef
	CanonicalError   error
	SemanticError    error
}

// Callers designate content from their current attempt's ObservationV2. The
// submission writer has already decided generation conformance of those bytes.
func admitModelCall(storage *store.Store, attemptID string, requestRef store.ContentRef, contract request.ResponseContract, observation inference.WrapperObservationV2, contentRef *store.ContentRef, canonical func([]byte) (any, error), semantic func(any) error) (modelCallAdmissionResult, error) {
	binding := contract.ModelCallBinding
	if binding == nil {
		return modelCallAdmissionResult{}, errors.New("model-call admission requires captured binding")
	}
	policyRef, err := storage.PutBlob(binding.SemanticPolicy)
	if err != nil {
		return modelCallAdmissionResult{}, err
	}
	fact := ModelCallAdmissionV1{AdmissionSchema: ModelCallAdmissionArtifactV1, AttemptID: attemptID, RequestRef: requestRef, DesignatedContentRef: contentRef, BindingRef: binding.BindingRef, ContextRef: binding.ContextRef, SemanticPolicyRef: binding.SemanticPolicyRef, Authorship: "provider", GenerationStatus: "not_observed", CanonicalStatus: "not_evaluated", SemanticStatus: "not_evaluated", Outcome: "absent"}
	result := modelCallAdmissionResult{Fact: fact, PolicyContentRef: policyRef}
	if contentRef == nil {
		return result, validateModelCallAdmission(result.Fact)
	}
	result.Fact.GenerationStatus = "accepted"
	value, canonicalErr := canonical(observation.ProviderContent)
	if canonicalErr != nil {
		result.CanonicalError = canonicalErr
		code := "canonical_schema_rejected"
		result.Fact.CanonicalStatus = "rejected"
		result.Fact.Outcome = "canonical_invalid"
		result.Fact.CanonicalCode = &code
		return result, validateModelCallAdmission(result.Fact)
	}
	structured, err := json.Marshal(value)
	if err != nil {
		return modelCallAdmissionResult{}, err
	}
	structuredRef, err := storage.PutBlob(structured)
	if err != nil {
		return modelCallAdmissionResult{}, err
	}
	result.Value, result.Fact.CanonicalStatus, result.Fact.StructuredValueRef = value, "accepted", &structuredRef
	if semantic == nil {
		result.Fact.SemanticStatus = "not_applicable"
	} else if err = semantic(value); err != nil {
		result.SemanticError = err
		code := "semantic_policy_rejected"
		result.Fact.SemanticStatus = "rejected"
		result.Fact.Outcome = "semantic_invalid"
		result.Fact.SemanticCode = &code
		return result, validateModelCallAdmission(result.Fact)
	} else {
		result.Fact.SemanticStatus = "accepted"
	}
	result.Fact.Outcome = "accepted"
	return result, validateModelCallAdmission(result.Fact)
}

func applyAdmissionEvidenceReview(attempt *reviewAttemptWire, contract request.ResponseContract, result modelCallAdmissionResult, factRef store.ContentRef) {
	binding := contract.ModelCallBinding
	attempt.BindingRef, attempt.ContextRef, attempt.SemanticPromptRef = binding.BindingRef, binding.ContextRef, binding.SemanticPromptRef
	attempt.CanonicalDecoderRef, attempt.SemanticValidatorRef, attempt.SemanticPolicyRef = binding.CanonicalDecoderRef, binding.SemanticValidatorRef, binding.SemanticPolicyRef
	policyRef := result.PolicyContentRef
	attempt.SemanticPolicyContentRef, attempt.AdmissionFactRef = &policyRef, &factRef
}

func applyAdmissionEvidenceInference(attempt *inferenceAttemptWire, contract request.ResponseContract, result modelCallAdmissionResult, factRef store.ContentRef) {
	binding := contract.ModelCallBinding
	attempt.BindingRef, attempt.ContextRef, attempt.SemanticPromptRef = binding.BindingRef, binding.ContextRef, binding.SemanticPromptRef
	attempt.CanonicalDecoderRef, attempt.SemanticValidatorRef, attempt.SemanticPolicyRef = binding.CanonicalDecoderRef, binding.SemanticValidatorRef, binding.SemanticPolicyRef
	policyRef := result.PolicyContentRef
	attempt.SemanticPolicyContentRef, attempt.AdmissionFactRef = &policyRef, &factRef
}

func publishModelCallAdmission(storage *store.Store, value ModelCallAdmissionV1) (store.ContentRef, error) {
	if err := validateModelCallAdmission(value); err != nil {
		return store.ContentRef{}, err
	}
	return putJSON(storage, value)
}

func legacyParseStatus(outcome string) string {
	switch outcome {
	case "absent":
		return "absent"
	case "projection_invalid", "canonical_invalid":
		return "malformed"
	case "semantic_invalid", "accepted":
		return "parsed"
	}
	return ""
}
