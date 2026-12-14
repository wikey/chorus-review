package review

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/responsecontract"
)

func TestGenerationProjectionMatrixPreservesShapeAndCanonicalAuthority(t *testing.T) {
	cases := []struct {
		name, canonical, projection, digest       string
		positive, projectionValidCanonicalInvalid any
	}{
		{
			"review", "review-response-v1.schema.json", "review-response-v1.shared.schema.json", "b21e0af2384155e480a14b7cf89838a1db410aaf027f1246526e882a7e899ade",
			map[string]any{"findings": []any{}},
			map[string]any{"findings": []any{map[string]any{"finding_type": "defect", "severity": "low", "title": "", "concern": "", "rationale": "", "evidence": []any{}, "suggested_action": ""}}},
		},
		{
			"grouping", "v4-grouping-response-v1.schema.json", "v4-grouping-response-v1.shared.schema.json", "3ea515638c38267cc843cdb42c91b21c07d9dcf433bd7bc1b251b58930e343e6",
			map[string]any{"units": []any{map[string]any{"finding_aliases": []any{"F-000001"}, "canonical_concern": "Concern.", "grouping_basis": "One change."}}},
			map[string]any{"units": []any{map[string]any{"finding_aliases": []any{}, "canonical_concern": "", "grouping_basis": ""}}},
		},
		{
			"framing ballot", "v4-framing-ballot-response-v1.schema.json", "v4-framing-ballot-response-v1.shared.schema.json", "4d7cc92df1bb8ae3964b08a3e32f2e8724284e8918a834e7e307bc629a17e46d",
			map[string]any{"positions": []any{map[string]any{"unit_ref": "unit-000001", "disposition": "build", "rationale": "Build it.", "major_effort": true}}, "boundary_amendments": []any{}},
			map[string]any{"positions": []any{map[string]any{"unit_ref": "", "disposition": "build", "rationale": "", "major_effort": false}}, "boundary_amendments": []any{}},
		},
		{
			"option candidates", "v4-option-candidates-response-v1.schema.json", "v4-option-candidates-response-v1.shared.schema.json", "e01dcb325a191326178471106aa084675f7376072a9c8bb2409003e0ad85598a",
			map[string]any{"candidates": []any{map[string]any{"title": "Option", "implementation_path_summary": "Path.", "stress_dimension_refs": []any{"dimension-000001"}, "emphasis": "Exact.", "tradeoffs": []any{"Tradeoff."}, "expected_changes": []any{"Change."}, "verification_expectations": []any{"Verify."}, "residual_risks": []any{}, "source_refs": []any{"plan"}}}, "stress_dimensions": []any{}},
			map[string]any{"candidates": []any{map[string]any{"title": "", "implementation_path_summary": "", "stress_dimension_refs": []any{}, "emphasis": "", "tradeoffs": []any{}, "expected_changes": []any{}, "verification_expectations": []any{}, "residual_risks": []any{}, "source_refs": []any{}}}, "stress_dimensions": []any{}},
		},
		{
			"option evaluations", "v4-option-evaluations-response-v1.schema.json", "v4-option-evaluations-response-v1.shared.schema.json", "23b94523ade54478f5f140bb2950431cddd5821596ee02de811700fae0b98058",
			map[string]any{"evaluations": []any{map[string]any{"candidate_ref": "candidate-000001", "classifications": map[string]any{"not_supported_by_source_materials": "no", "addresses_group_concern": "yes", "plan_specific_implementation_path": "yes", "respects_operator_alignment": "yes", "verification_can_prove_closure": "yes", "residual_risk_is_post_resolution": "yes", "materially_distinct_from_peer_options": "yes"}, "rationale": "Valid."}}},
			map[string]any{"evaluations": []any{map[string]any{"candidate_ref": "", "classifications": map[string]any{"not_supported_by_source_materials": "no", "addresses_group_concern": "yes", "plan_specific_implementation_path": "yes", "respects_operator_alignment": "yes", "verification_can_prove_closure": "yes", "residual_risk_is_post_resolution": "yes", "materially_distinct_from_peer_options": "yes"}, "rationale": ""}}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			canonical := compileSchema(t, filepath.Join("../../schemas", tc.canonical))
			projectionPath := filepath.Join("../../schemas/generation", tc.projection)
			projection := compileSchema(t, projectionPath)
			data, err := os.ReadFile(projectionPath)
			if err != nil {
				t.Fatal(err)
			}
			sum := sha256.Sum256(data)
			if hex.EncodeToString(sum[:]) != tc.digest {
				t.Fatalf("projection digest = %x", sum)
			}
			if err := projection.Validate(tc.positive); err != nil {
				t.Fatalf("positive projection: %v", err)
			}
			if err := canonical.Validate(tc.positive); err != nil {
				t.Fatalf("positive canonical: %v", err)
			}
			if err := projection.Validate(tc.projectionValidCanonicalInvalid); err != nil {
				t.Fatalf("projection-valid fixture rejected: %v", err)
			}
			if err := canonical.Validate(tc.projectionValidCanonicalInvalid); err == nil {
				t.Fatal("projection-valid/canonical-invalid fixture acquired canonical meaning")
			}
			structuralNegative := cloneMap(t, tc.positive)
			structuralNegative["unexpected_projection_field"] = true
			if err := projection.Validate(structuralNegative); err == nil {
				t.Fatal("projection admitted a changed root shape")
			}
		})
	}
}

func TestFramingMajorEffortDescriptionMatchesLimitedMarkPrompt(t *testing.T) {
	const meaning = "Whether this unit receives one of the ballot's limited major-effort marks because implementation requires major effort under the presented project boundary."
	for _, path := range []string{"../../schemas/v4-framing-ballot-response-v1.schema.json", "../../schemas/generation/v4-framing-ballot-response-v1.shared.schema.json"} {
		data, err := os.ReadFile(path)
		if err != nil || strings.Count(string(data), meaning) != 1 {
			t.Fatalf("%s major-effort meaning mismatch: %v", path, err)
		}
	}
	prompt, err := os.ReadFile("../../prompts/framing-ballot-v1.1.0.md")
	if err != nil || !strings.Contains(string(prompt), "Mark no more than the configured major-effort limit") {
		t.Fatalf("ballot limit missing: %v", err)
	}
}

func TestSchemaObligationAnnotationsPreserveValidationShape(t *testing.T) {
	goldens := map[string]string{
		"review-response-v1.schema.json":                                        "5edf3b67afdee08f3a2482cca6cec35e640007602770b9a06d8444e39778bdbc",
		"generation/review-response-v1.shared-v2.schema.json":                   "d5fc43c2203fbb2764c84d778becf3f4e69bad98186479ecb5201c5586cf5131",
		"v4-grouping-response-v1.schema.json":                                   "3d5f83bf67bcda86170f04af6dfde4ee45594984e3005fee74e1284086e2a1e8",
		"generation/v4-grouping-response-v1.shared.schema.json":                 "19ede9334dcea861b0f45703ebb3ea826d032bba50c37b261f660def6fa97a57",
		"v4-framing-ballot-response-v1.schema.json":                             "607825eb19d6d13b3897db0d68ab5d2967ee293781ccf8d04c0791aa583c0666",
		"generation/v4-framing-ballot-response-v1.shared.schema.json":           "cedba252bc24fb5507b1ef348ac158ddd872483a9ef021de3129610c84c5430b",
		"v4-option-candidates-response-v1.schema.json":                          "18bdfadc9b8ce96a741ce5fbba04eaecae55549a832f1bc53c93e02df9e59956",
		"generation/v4-option-candidates-implicit-v1.shared.schema.json":        "77a41cedefc0cec64ac0ac3bdbcfdf881934cfd37ef9e2b47eaf3325a7f0c322",
		"generation/v4-option-candidates-framed-general-v1.shared.schema.json":  "b26776d4972e6c6918b187c8eb660ec9379d70abf1f736e1656dc094239abc87",
		"generation/v4-option-candidates-framed-assigned-v1.shared.schema.json": "24a86e56156d9cd68c537719fc23f9cd7715ccce66ca8a18eaf92313094e90c4",
		"v4-option-evaluations-response-v1.schema.json":                         "351804496e2a9feabdba35f02232aef9773c5b107e0204d69035887a2c315f8c",
		"generation/v4-option-evaluations-response-v1.shared.schema.json":       "4dbe46500b5e29734863f5a85d7209768a875eb032521d9c7766fdcd1fbf65cc",
	}
	for name, golden := range goldens {
		data, err := os.ReadFile(filepath.Join("../../schemas", name))
		var value any
		if err == nil {
			err = json.Unmarshal(data, &value)
		}
		if err != nil {
			t.Fatal(err)
		}
		stripSchemaAnnotations(value)
		normalized, _ := json.Marshal(value)
		sum := sha256.Sum256(normalized)
		if hex.EncodeToString(sum[:]) != golden {
			t.Fatalf("%s changed validation structure: %x", name, sum)
		}
	}
	synthetic := any(map[string]any{"type": "object", "description": "root", "properties": map[string]any{"description": map[string]any{"type": "string", "description": "field"}}})
	stripSchemaAnnotations(synthetic)
	properties := synthetic.(map[string]any)["properties"].(map[string]any)
	if _, ok := properties["description"]; !ok || !reflect.DeepEqual(properties["description"], map[string]any{"type": "string"}) {
		t.Fatalf("response property named description was stripped: %#v", properties)
	}
}

func stripSchemaAnnotations(value any) {
	object, ok := value.(map[string]any)
	if !ok {
		return
	}
	delete(object, "description")
	for _, keyword := range []string{"properties", "patternProperties", "$defs", "definitions", "dependentSchemas"} {
		if children, ok := object[keyword].(map[string]any); ok {
			for _, child := range children {
				stripSchemaAnnotations(child)
			}
		}
	}
	for _, keyword := range []string{"items", "additionalProperties", "contains", "propertyNames", "not", "if", "then", "else", "unevaluatedProperties"} {
		stripSchemaAnnotations(object[keyword])
	}
	for _, keyword := range []string{"allOf", "anyOf", "oneOf", "prefixItems"} {
		if children, ok := object[keyword].([]any); ok {
			for _, child := range children {
				stripSchemaAnnotations(child)
			}
		}
	}
}

func TestGenerationAssetsHaveReviewedAnnotationAndDialectShape(t *testing.T) {
	paths, err := filepath.Glob("../../schemas/generation/*.shared.schema.json")
	if err != nil || len(paths) != 15 {
		t.Fatalf("generation paths=%v err=%v", paths, err)
	}
	rawProjection, counselProjection, questionProjection := false, false, false
	framedGeneral, framedAssigned, framedEvaluation := false, false, false
	for _, path := range paths {
		data, err := os.ReadFile(path)
		var value any
		if err == nil {
			err = json.Unmarshal(data, &value)
		}
		if err != nil {
			t.Fatal(err)
		}
		keys, descriptions := schemaKeysAndDescriptions(value)
		if filepath.Base(path) == "problem-counsel-v1.shared.schema.json" || filepath.Base(path) == "semantic-framing-questions-v1.shared.schema.json" {
			root := value.(map[string]any)
			if keys["$schema"] != 1 || keys["$id"] != 1 || root["$schema"] != "https://json-schema.org/draft/2020-12/schema" || root["$id"] != "https://chorus-review.local/schemas/generation/"+filepath.Base(path) {
				t.Fatal("native projection root identity changed")
			}
		} else if keys["$schema"] != 0 || keys["$id"] != 0 {
			t.Fatalf("%s carries transport dialect annotations", path)
		}
		switch filepath.Base(path) {
		case "framed-option-candidates-general-v2.shared.schema.json":
			framedGeneral = true
			if len(descriptions) == 0 {
				t.Fatal("selected general Options projection lacks schema-owned descriptions")
			}
		case "framed-option-candidates-assigned-v2.shared.schema.json":
			framedAssigned = true
			if len(descriptions) == 0 {
				t.Fatal("selected assigned Options projection lacks schema-owned descriptions")
			}
		case "framed-option-evaluations-v2.shared.schema.json":
			framedEvaluation = true
			if len(descriptions) == 0 {
				t.Fatal("selected Options evaluation projection lacks schema-owned descriptions")
			}
		case "semantic-framing-questions-v1.shared.schema.json":
			questionProjection = true
			if len(descriptions) == 0 {
				t.Fatal("active Questions projection lacks schema-owned descriptions")
			}
		case "problem-counsel-v1.shared.schema.json":
			counselProjection = true
			if len(descriptions) == 0 {
				t.Fatal("active counsel projection lacks schema-owned descriptions")
			}
		case "raw-finding-ballot-response-v2.shared.schema.json":
			rawProjection = true
			if len(descriptions) == 0 {
				t.Fatal("active raw finding ballot projection has no schema-owned descriptions")
			}
		case "review-response-v1.shared.schema.json":
			if len(descriptions) != 5 || totalValues(descriptions) != 7 {
				t.Fatalf("predecessor Review descriptions=%v", descriptions)
			}
		case "v4-option-candidates-response-v1.shared.schema.json":
			if len(descriptions) != 0 {
				t.Fatalf("historical broad projection gained descriptions=%v", descriptions)
			}
		default:
			if len(descriptions) == 0 {
				t.Fatalf("active projection %s lacks descriptions", path)
			}
		}
	}
	if !rawProjection || !counselProjection || !questionProjection || !framedGeneral || !framedAssigned || !framedEvaluation {
		t.Fatal("captured Framing/Options generation projections missing from active schema set")
	}
	for _, name := range []string{"problem-counsel-v1.schema.json", "semantic-framing-questions-v1.schema.json"} {
		canonical, err := os.ReadFile(filepath.Join("../../schemas", name))
		var shape any
		if err == nil {
			err = json.Unmarshal(canonical, &shape)
		}
		if err != nil {
			t.Fatal(err)
		}
		_, descriptions := schemaKeysAndDescriptions(shape)
		if len(descriptions) == 0 {
			t.Fatalf("canonical %s lacks schema-owned descriptions", name)
		}
	}
	canonical, err := os.ReadFile("../../schemas/review-response-v1.schema.json")
	var value any
	if err == nil {
		err = json.Unmarshal(canonical, &value)
	}
	if err != nil {
		t.Fatal(err)
	}
	_, descriptions := schemaKeysAndDescriptions(value)
	if len(descriptions) == 0 {
		t.Fatal("canonical Review lacks schema-owned descriptions")
	}
}

func TestRequestProjectionDefinitionMatchesStandaloneContractAndRejectsReviewStrict(t *testing.T) {
	standaloneBytes, err := os.ReadFile("../../schemas/generation-projection-v1.schema.json")
	var standalone map[string]any
	if err == nil {
		err = json.Unmarshal(standaloneBytes, &standalone)
	}
	if err != nil {
		t.Fatal(err)
	}
	schema := compileSchema(t, "../../schemas/generation-projection-v1.schema.json")
	strictReview := map[string]any{
		"projection_ref": "review-response-v1-shared-v2", "canonical_sha256": "sha256:" + repeat64("a"),
		"generation_schema_sha256": "sha256:" + repeat64("b"), "generation_schema": "e30=", "enforcement": "strict_prefer",
	}
	if err := schema.Validate(strictReview); err == nil {
		t.Fatal("Review strict-prefer passed the request projection schema")
	}
	strictReview["enforcement"] = "submission_tool_v1"
	if err := schema.Validate(strictReview); err != nil {
		t.Fatalf("legal Review enforcement rejected: %v", err)
	}
}

func TestAttemptSchemasRejectPredecessorAndCloseSuccessorSubmissionEvidence(t *testing.T) {
	ref := map[string]any{"blob_ref": "sha256:" + repeat64("c"), "byte_length": float64(2)}
	resolvedTarget := map[string]any{
		"target_ref": "fixture", "client_ref": "controlled", "wiring_kind": "mcp_stdio",
		"client": map[string]any{
			"client_ref": "controlled", "wiring_kind": "mcp_stdio", "client_executable_path": "/fixture",
			"environment": []any{}, "hermetic_controls": map[string]any{}, "submission_wiring": map[string]any{},
			"limits":         map[string]any{"timeout_ms": float64(1), "term_grace_ms": float64(0), "max_stdout_bytes": float64(1), "max_stderr_bytes": float64(1)},
			"client_options": map[string]any{},
		},
		"client_profile_sha256": "sha256:" + repeat64("d"), "model": "fixture",
		"supported_projection_refs": []any{"review-response-v1-shared-v2"},
		"model_options":             map[string]any{}, "dispatch_options": map[string]any{"same_prefix_follower_offset_ms": float64(0)},
	}
	historicalReview := map[string]any{
		"attempt_schema": "chorus-review.review-attempt.v1", "attempt_ref": "attempt-role-0001", "role": "role", "target_ref": "fixture", "target_position": float64(0),
		"resolved_target": resolvedTarget, "request_ref": ref, "response_contract_ref": ref,
		"planned_start": "2026-08-22T00:00:00Z", "actual_start": "2026-08-22T00:00:00Z", "execution_source": "fresh", "routing_source": "profile_order",
		"availability": "other_failure", "parse_status": "absent", "parse_fact_ref": ref, "finding_count": float64(0),
		"assignment_ref": ref, "assignment_decision_ref": ref, "assignment_wave_ref": ref, "semantic_cache_key_ref": ref,
	}
	reviewSchema := compileSchema(t, "../../schemas/review-attempt-v2.schema.json")
	if err := reviewSchema.Validate(historicalReview); err == nil {
		t.Fatal("predecessor Review attempt accepted by successor schema")
	}
	newReview := cloneMap(t, historicalReview)
	newReview["attempt_schema"] = "chorus-review.review-attempt.v2"
	newReview["executor_kind"] = "mcp_stdio"
	newReview["projection_ref"] = "review-response-v1-shared-v2"
	newReview["schema_sha256"] = "sha256:" + repeat64("a")
	newReview["generation_schema_sha256"] = "sha256:" + repeat64("b")
	newReview["generation_contract_ref"] = ref
	newReview["generation_enforcement"] = "submission_tool_v1"
	newReview["generation_transformation"] = map[string]any{"name": "none", "observability": "submission_record"}
	if err := reviewSchema.Validate(newReview); err != nil {
		t.Fatalf("new Review attempt: %v", err)
	}
	newReview["generation_enforcement"] = "strict_prefer"
	if err := reviewSchema.Validate(newReview); err == nil {
		t.Fatal("attempt admitted predecessor enforcement")
	}

	historicalInference := map[string]any{
		"attempt_schema": "chorus-review.inference-attempt.v1", "attempt_ref": "attempt-task", "task_ref": "task", "stage_ref": "options", "role": "role", "target_ref": "fixture",
		"request_ref": ref, "response_contract_ref": ref, "execution_source": "fresh", "availability": "other_failure", "parse_status": "absent", "parse_fact_ref": ref,
	}
	inferenceSchema := compileSchema(t, "../../schemas/v4-inference-attempt-v2.schema.json")
	if err := inferenceSchema.Validate(historicalInference); err == nil {
		t.Fatal("pre-assignment inference attempt accepted")
	}
	newInference := cloneMap(t, historicalInference)
	newInference["attempt_schema"] = "chorus-review.inference-attempt.v2"
	newInference["assignment_ref"], newInference["assignment_decision_ref"], newInference["assignment_wave_ref"], newInference["routing_source"] = ref, ref, ref, "approved_pin"
	for key, value := range map[string]any{
		"executor_kind": "mcp_stdio", "projection_ref": "grouping-response-v1-shared", "schema_sha256": "sha256:" + repeat64("a"),
		"generation_schema_sha256": "sha256:" + repeat64("b"), "generation_contract_ref": ref, "generation_enforcement": "submission_tool_v1",
		"generation_transformation": map[string]any{"name": "none", "observability": "submission_record"},
	} {
		newInference[key] = value
	}
	if err := inferenceSchema.Validate(newInference); err != nil {
		t.Fatalf("new inference attempt: %v", err)
	}
}

func TestPinnedInvalidOptionsSubmissionsFailSuccessorGenerationSchemas(t *testing.T) {
	data, err := os.ReadFile("../../testdata/schema-obligation-clarity/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		ManifestSchema string `json:"manifest_schema"`
		Records        []struct {
			FixtureID                         string `json:"fixture_id"`
			DefectFamily                      string `json:"defect_family"`
			ContextRef                        string `json:"context_ref"`
			File                              string `json:"file"`
			SubmissionSHA256                  string `json:"submission_sha256"`
			PredecessorGenerationSchemaSHA256 string `json:"predecessor_generation_schema_sha256"`
			SubmissionBytes                   int    `json:"submission_bytes"`
		} `json:"records"`
	}
	if err = json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.ManifestSchema != "chorus-review.schema-obligation-invalid-fixtures.v1" || len(manifest.Records) != 7 {
		t.Fatalf("manifest=%#v", manifest)
	}
	families := map[string]int{}
	for _, fixture := range manifest.Records {
		submission, readErr := os.ReadFile(filepath.Join("../../testdata/schema-obligation-clarity", fixture.File))
		if readErr != nil {
			t.Fatal(readErr)
		}
		sum := sha256.Sum256(submission)
		if len(submission) != fixture.SubmissionBytes || "sha256:"+hex.EncodeToString(sum[:]) != fixture.SubmissionSHA256 {
			t.Fatalf("%s bytes changed", fixture.FixtureID)
		}
		binding, bindErr := catalog.ModelCallContractFor(fixture.ContextRef)
		if bindErr != nil {
			t.Fatal(bindErr)
		}
		generation, generationErr := catalog.GenerationContractForContext(binding.ArtifactType, fixture.ContextRef)
		if generationErr != nil {
			t.Fatal(generationErr)
		}
		if fixture.PredecessorGenerationSchemaSHA256 == "sha256:"+generation.ProjectionSHA256 {
			t.Fatalf("%s predecessor digest used as successor expectation", fixture.FixtureID)
		}
		if _, validateErr := responsecontract.Validate(generation.ProjectionBytes, submission); validateErr == nil {
			t.Fatalf("%s successor schema admitted pinned invalid submission", fixture.FixtureID)
		}
		families[fixture.DefectFamily]++
	}
	if len(families) != 3 {
		t.Fatalf("defect-family prefixes=%v", families)
	}
}

func compileSchema(t *testing.T, path string) *jsonschema.Schema {
	t.Helper()
	compiler := jsonschema.NewCompiler()
	compiler.DefaultDraft(jsonschema.Draft7)
	schema, err := compiler.Compile(path)
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

func cloneMap(t *testing.T, value any) map[string]any {
	t.Helper()
	data, err := json.Marshal(value)
	var out map[string]any
	if err == nil {
		err = json.Unmarshal(data, &out)
	}
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func schemaKeysAndDescriptions(value any) (map[string]int, map[string]int) {
	keys, descriptions := map[string]int{}, map[string]int{}
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for key, child := range x {
				keys[key]++
				if key == "description" {
					if text, ok := child.(string); ok {
						descriptions[text]++
					}
				}
				walk(child)
			}
		case []any:
			for _, child := range x {
				walk(child)
			}
		}
	}
	walk(value)
	return keys, descriptions
}

func totalValues(values map[string]int) int {
	total := 0
	for _, count := range values {
		total += count
	}
	return total
}

func repeat64(value string) string {
	out := ""
	for len(out) < 64 {
		out += value
	}
	return out[:64]
}
