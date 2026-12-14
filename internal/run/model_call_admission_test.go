package run

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

func admissionContract() request.ResponseContract {
	policy := []byte(`{"policy":"fixture"}`)
	return request.ResponseContract{ArtifactType: "fixture", GenerationProjection: &request.GenerationProjection{GenerationSchema: []byte(`{"type":"object"}`)}, ModelCallBinding: &request.ModelCallContextBinding{BindingRef: "binding.v1", ContextRef: "context.v1", SemanticPromptRef: "prompt", CanonicalDecoderRef: "decoder.v1", SemanticValidatorRef: "validator.v1", SemanticPolicyRef: "policy.v1", SemanticPolicy: policy}}
}

func TestModelCallAdmissionClosedRowsLegacyProjectionAndAcyclicSchema(t *testing.T) {
	ref := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("a", 64), ByteLength: 1}
	codeG, codeC, codeS := "generation_schema_rejected", "canonical_schema_rejected", "semantic_policy_rejected"
	rows := []ModelCallAdmissionV1{
		{AdmissionSchema: ModelCallAdmissionArtifactV1, AttemptID: "a", RequestRef: ref, BindingRef: "b", ContextRef: "c", SemanticPolicyRef: "p", Authorship: "provider", GenerationStatus: "not_observed", CanonicalStatus: "not_evaluated", SemanticStatus: "not_evaluated", Outcome: "absent"},
		{AdmissionSchema: ModelCallAdmissionArtifactV1, AttemptID: "a", RequestRef: ref, DesignatedContentRef: &ref, BindingRef: "b", ContextRef: "c", SemanticPolicyRef: "p", Authorship: "provider", GenerationStatus: "rejected", CanonicalStatus: "not_evaluated", SemanticStatus: "not_evaluated", Outcome: "projection_invalid", GenerationCode: &codeG},
		{AdmissionSchema: ModelCallAdmissionArtifactV1, AttemptID: "a", RequestRef: ref, DesignatedContentRef: &ref, BindingRef: "b", ContextRef: "c", SemanticPolicyRef: "p", Authorship: "provider", GenerationStatus: "accepted", CanonicalStatus: "rejected", SemanticStatus: "not_evaluated", Outcome: "canonical_invalid", CanonicalCode: &codeC},
		{AdmissionSchema: ModelCallAdmissionArtifactV1, AttemptID: "a", RequestRef: ref, DesignatedContentRef: &ref, BindingRef: "b", ContextRef: "c", SemanticPolicyRef: "p", Authorship: "provider", GenerationStatus: "accepted", CanonicalStatus: "accepted", SemanticStatus: "rejected", Outcome: "semantic_invalid", SemanticCode: &codeS, StructuredValueRef: &ref},
		{AdmissionSchema: ModelCallAdmissionArtifactV1, AttemptID: "a", RequestRef: ref, DesignatedContentRef: &ref, BindingRef: "b", ContextRef: "c", SemanticPolicyRef: "p", Authorship: "provider", GenerationStatus: "accepted", CanonicalStatus: "accepted", SemanticStatus: "accepted", Outcome: "accepted", StructuredValueRef: &ref},
		{AdmissionSchema: ModelCallAdmissionArtifactV1, AttemptID: "a", RequestRef: ref, DesignatedContentRef: &ref, BindingRef: "b", ContextRef: "c", SemanticPolicyRef: "p", Authorship: "operator", GenerationStatus: "not_observed", CanonicalStatus: "rejected", SemanticStatus: "not_evaluated", Outcome: "canonical_invalid", CanonicalCode: &codeC},
		{AdmissionSchema: ModelCallAdmissionArtifactV1, AttemptID: "a", RequestRef: ref, DesignatedContentRef: &ref, BindingRef: "b", ContextRef: "c", SemanticPolicyRef: "p", Authorship: "operator", GenerationStatus: "not_observed", CanonicalStatus: "accepted", SemanticStatus: "rejected", Outcome: "semantic_invalid", SemanticCode: &codeS, StructuredValueRef: &ref},
		{AdmissionSchema: ModelCallAdmissionArtifactV1, AttemptID: "a", RequestRef: ref, DesignatedContentRef: &ref, BindingRef: "b", ContextRef: "c", SemanticPolicyRef: "p", Authorship: "operator", GenerationStatus: "not_observed", CanonicalStatus: "accepted", SemanticStatus: "not_applicable", Outcome: "accepted", StructuredValueRef: &ref},
	}
	schema, err := jsonschema.NewCompiler().Compile("../../schemas/model-call-admission-v1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if err = validateModelCallAdmission(row); err != nil {
			t.Fatalf("%s/%s: %v", row.Authorship, row.Outcome, err)
		}
		data, _ := json.Marshal(row)
		var value any
		_ = json.Unmarshal(data, &value)
		if err = schema.Validate(value); err != nil {
			t.Fatalf("schema %s/%s: %v", row.Authorship, row.Outcome, err)
		}
		var object map[string]any
		_ = json.Unmarshal(data, &object)
		if _, cycle := object["attempt_ref"]; cycle {
			t.Fatal("admission fact contains attempt blob ref")
		}
		if got := legacyParseStatus(row.Outcome); got != map[string]string{"absent": "absent", "projection_invalid": "malformed", "canonical_invalid": "malformed", "semantic_invalid": "parsed", "accepted": "parsed"}[row.Outcome] {
			t.Fatalf("legacy %s=%s", row.Outcome, got)
		}
	}
	changed := rows[4]
	changed.GenerationStatus = "not_observed"
	if validateModelCallAdmission(changed) == nil {
		t.Fatal("incoherent provider acceptance admitted")
	}
}

func TestHistoricalAttemptsRemainWithoutInferredAdmissionIdentity(t *testing.T) {
	for name, target := range map[string]any{
		"review": &reviewAttemptWire{}, "inference": &inferenceAttemptWire{},
	} {
		if err := json.Unmarshal([]byte(`{"attempt_ref":"historical","parse_status":"parsed"}`), target); err != nil {
			t.Fatal(err)
		}
		data, _ := json.Marshal(target)
		var object map[string]any
		_ = json.Unmarshal(data, &object)
		for _, field := range []string{"binding_ref", "context_ref", "semantic_policy_ref", "semantic_policy_content_ref", "admission_fact_ref"} {
			if _, present := object[field]; present {
				t.Fatalf("%s inferred historical %s", name, field)
			}
		}
	}
}

func TestProviderAdmissionInvokesProductionLayerOrder(t *testing.T) {
	storage, _, err := store.OpenWriter(filepath.Join(t.TempDir(), "storage"))
	if err != nil {
		t.Fatal(err)
	}
	requestRef, _ := storage.PutBlob([]byte("request"))
	contract := admissionContract()
	canonicalCalls, semanticCalls := 0, 0
	canonical := func(content []byte) (any, error) {
		canonicalCalls++
		var value map[string]bool
		if json.Unmarshal(content, &value) != nil || value["canonical"] == false {
			return nil, errors.New("canonical")
		}
		return value, nil
	}
	semantic := func(value any) error {
		semanticCalls++
		if !value.(map[string]bool)["semantic"] {
			return errors.New("semantic")
		}
		return nil
	}
	// Operator authority is exercised through exact supply, not a synthetic
	// operator mode on this fresh provider consumer.
	cases := []struct {
		content             []byte
		outcome, writerErr  string
		canonical, semantic int
	}{
		{nil, "absent", "", 0, 0},
		{[]byte(`not-json`), "absent", inference.OutcomeSchemaInvalid, 0, 0},
		{[]byte(`{"canonical":false}`), "canonical_invalid", "", 1, 0},
		{[]byte(`{"canonical":true,"semantic":false}`), "semantic_invalid", "", 1, 1},
		{[]byte(`{"canonical":true,"semantic":true}`), "accepted", "", 1, 1},
	}
	for i, tc := range cases {
		canonicalCalls, semanticCalls = 0, 0
		observation, contentRef := generationFixtureObservation(t, storage, contract, tc.content)
		result, admitErr := admitModelCall(storage, "attempt", requestRef, contract, observation, contentRef, canonical, semantic)
		if admitErr != nil || observation.ErrorCode != tc.writerErr || result.Fact.Outcome != tc.outcome || canonicalCalls != tc.canonical || semanticCalls != tc.semantic {
			t.Fatalf("case %d fact=%#v calls=%d/%d err=%v", i, result.Fact, canonicalCalls, semanticCalls, admitErr)
		}
	}
}
