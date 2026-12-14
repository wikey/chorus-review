package responsecontract_test

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/responsecontract"
	productschema "github.com/wikey/chorus-review/schemas"
)

type parityExceptionManifest struct {
	Weaker []struct {
		ID       string   `json:"id"`
		Contexts []string `json:"contexts"`
	} `json:"weaker_projection_exceptions"`
	Malformed []struct {
		Authorship      string `json:"authorship"`
		ExpectedLayer   string `json:"expected_layer"`
		ExpectedOutcome string `json:"expected_outcome"`
	} `json:"malformed_json"`
}

func readExceptionManifest(t *testing.T) parityExceptionManifest {
	t.Helper()
	data, err := os.ReadFile("../../testdata/response-contract-parity/behavior-manifest-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var manifest parityExceptionManifest
	if err = json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	return manifest
}

func candidateMap(emphasis string, refs ...string) map[string]any {
	return map[string]any{"title": "title", "implementation_path_summary": "path", "stress_dimension_refs": refs, "emphasis": emphasis, "tradeoffs": []string{"tradeoff"}, "expected_changes": []string{"change"}, "verification_expectations": []string{"verify"}, "residual_risks": []string{"risk"}, "source_refs": []string{"source"}}
}

func optionMap(context string, count int) map[string]any {
	candidates := make([]any, 0, count)
	for i := 0; i < count; i++ {
		emphasis, refs := "focused", []string{"d"}
		if context == "framed_general" {
			emphasis = "arbitrary"
		}
		if context == "framed_assigned" {
			if i == 1 {
				emphasis, refs = "integrated", []string{"d1", "d2", "d3"}
			} else {
				refs = []string{"d2"}
			}
		}
		candidates = append(candidates, candidateMap(emphasis, refs...))
	}
	dimension := map[string]any{"dimension_ref": "d", "group_ref": deliberate.ImplicitGroupRef, "kind": "shared_frame", "statement": "dimension", "evidence_refs": []string{"finding"}}
	return map[string]any{"candidates": candidates, "stress_dimensions": []any{dimension}}
}

func contextRef(name string) string {
	return map[string]string{"implicit": catalog.ContextOptionCandidatesImplicit, "framed_general": catalog.ContextOptionCandidatesGeneral, "framed_assigned": catalog.ContextOptionCandidatesAssigned}[name]
}

func semanticOption(name string, value map[string]any) error {
	data, _ := json.Marshal(value)
	raw, err := deliberate.Decode[deliberate.CandidateResponse](data)
	if err != nil {
		return err
	}
	policy, _, _, err := catalog.SemanticPolicyForContext(contextRef(name))
	if err != nil {
		return err
	}
	switch name {
	case "implicit":
		_, err = deliberate.ValidateImplicitCandidates(raw, deliberate.ImplicitGroupRef, "role", 0, map[string]bool{"finding": true}, map[string]bool{"source": true}, policy)
	case "framed_general":
		_, err = deliberate.ValidateCandidates(raw, "group", "role", 0, []deliberate.Dimension{{DimensionRef: "d"}}, map[string]bool{"source": true}, policy)
	case "framed_assigned":
		_, err = deliberate.ValidateAssignedCandidates(raw, "group", "role", 0, []deliberate.Dimension{{DimensionRef: "d1"}, {DimensionRef: "d2"}, {DimensionRef: "d3"}}, "d2", map[string]bool{"source": true}, policy)
	}
	return err
}

func TestThreeWayOptionCandidateCardinalityAndEmphasisParity(t *testing.T) {
	canonical, _ := productschema.Read("v4-option-candidates-response-v1.schema.json")
	bounds := map[string][2]int{"implicit": {0, 4}, "framed_general": {0, 2}, "framed_assigned": {2, 2}}
	for name, bound := range bounds {
		projection, err := catalog.GenerationContractForContext(catalog.OptionCandidatesArtifactType, contextRef(name))
		if err != nil {
			t.Fatal(err)
		}
		for count := 0; count <= 10; count++ {
			value := optionMap(name, count)
			data, _ := json.Marshal(value)
			projectionOK := func() bool { _, e := responsecontract.Validate(projection.ProjectionBytes, data); return e == nil }()
			canonicalOK := func() bool { _, e := responsecontract.Validate(canonical, data); return e == nil }()
			semanticOK := semanticOption(name, value) == nil
			wantProjection := count >= bound[0] && count <= bound[1]
			if projectionOK != wantProjection || semanticOK != wantProjection || canonicalOK != (count <= 9) {
				t.Fatalf("%s count=%d projection=%v canonical=%v semantic=%v", name, count, projectionOK, canonicalOK, semanticOK)
			}
		}
	}
	for _, tc := range []struct {
		name, emphasis                  string
		projection, canonical, semantic bool
	}{
		{"implicit", "focused", true, true, true}, {"implicit", "open", true, true, true}, {"implicit", "arbitrary", false, true, false},
		{"framed_general", "arbitrary", true, true, true}, {"framed_general", "", false, false, false},
		{"framed_assigned", "open", false, true, false},
	} {
		value := optionMap(tc.name, map[string]int{"implicit": 1, "framed_general": 1, "framed_assigned": 2}[tc.name])
		value["candidates"].([]any)[0].(map[string]any)["emphasis"] = tc.emphasis
		data, _ := json.Marshal(value)
		projection, _ := catalog.GenerationContractForContext(catalog.OptionCandidatesArtifactType, contextRef(tc.name))
		projectionOK := func() bool { _, e := responsecontract.Validate(projection.ProjectionBytes, data); return e == nil }()
		canonicalOK := func() bool { _, e := responsecontract.Validate(canonical, data); return e == nil }()
		semanticOK := semanticOption(tc.name, value) == nil
		if projectionOK != tc.projection || canonicalOK != tc.canonical || semanticOK != tc.semantic {
			t.Fatalf("%s/%q projection=%v canonical=%v semantic=%v", tc.name, tc.emphasis, projectionOK, canonicalOK, semanticOK)
		}
	}
	assigned := optionMap("framed_assigned", 2)
	assigned["candidates"].([]any)[1].(map[string]any)["emphasis"] = "focused"
	assigned["candidates"].([]any)[1].(map[string]any)["stress_dimension_refs"] = []string{"d2"}
	data, _ := json.Marshal(assigned)
	projection, _ := catalog.GenerationContractForContext(catalog.OptionCandidatesArtifactType, catalog.ContextOptionCandidatesAssigned)
	if _, err := responsecontract.Validate(projection.ProjectionBytes, data); err != nil {
		t.Fatal(err)
	}
	if _, err := responsecontract.Validate(canonical, data); err != nil {
		t.Fatal(err)
	}
	if semanticOption("framed_assigned", assigned) == nil {
		t.Fatal("assigned cross-input split was not policy-owned")
	}
}

func mutateException(id string, value map[string]any) bool {
	candidate := value["candidates"].([]any)[0].(map[string]any)
	dimension := value["stress_dimensions"].([]any)[0].(map[string]any)
	switch id {
	case "candidate-title-empty":
		candidate["title"] = ""
	case "candidate-summary-empty":
		candidate["implementation_path_summary"] = ""
	case "candidate-dimensions-empty":
		candidate["stress_dimension_refs"] = []string{}
	case "candidate-dimension-ref-empty":
		candidate["stress_dimension_refs"] = []string{""}
	case "candidate-dimension-refs-duplicate":
		candidate["stress_dimension_refs"] = []string{"d", "d"}
	case "candidate-tradeoffs-empty":
		candidate["tradeoffs"] = []string{}
	case "candidate-tradeoff-empty":
		candidate["tradeoffs"] = []string{""}
	case "candidate-change-empty":
		candidate["expected_changes"] = []string{""}
	case "candidate-verification-empty":
		candidate["verification_expectations"] = []string{""}
	case "candidate-risk-empty":
		candidate["residual_risks"] = []string{""}
	case "candidate-source-ref-empty":
		candidate["source_refs"] = []string{""}
	case "candidate-source-refs-duplicate":
		candidate["source_refs"] = []string{"source", "source"}
	case "dimension-ref-empty":
		dimension["dimension_ref"] = ""
	case "dimension-group-ref-empty":
		dimension["group_ref"] = ""
	case "dimension-statement-empty":
		dimension["statement"] = ""
	case "dimension-evidence-empty":
		dimension["evidence_refs"] = []string{}
	case "dimension-evidence-ref-empty":
		dimension["evidence_refs"] = []string{""}
	case "dimension-evidence-refs-duplicate":
		dimension["evidence_refs"] = []string{"finding", "finding"}
	default:
		return false
	}
	return true
}

func ballotMap() map[string]any {
	return map[string]any{"positions": []any{map[string]any{"unit_ref": "unit-000001", "disposition": "build", "rationale": "reason", "major_effort": false}}, "boundary_amendments": []any{}}
}

func TestEveryWeakerProjectionKeywordIsAnExecutableException(t *testing.T) {
	manifest := readExceptionManifest(t)
	canonicalOption, _ := productschema.Read("v4-option-candidates-response-v1.schema.json")
	canonicalBallot, _ := productschema.Read("v4-framing-ballot-response-v1.schema.json")
	ballotProjection, _ := catalog.GenerationContractForContext(catalog.FramingBallotArtifactType, catalog.ContextFramingBallot)
	seen := map[string]bool{}
	for _, exception := range manifest.Weaker {
		for _, name := range exception.Contexts {
			var value map[string]any
			var projection, canonical []byte
			if name == "framing_ballot" {
				value = ballotMap()
				projection, canonical = ballotProjection.ProjectionBytes, canonicalBallot
				switch exception.ID {
				case "ballot-unit-ref-pattern":
					value["positions"].([]any)[0].(map[string]any)["unit_ref"] = "bad"
				case "ballot-rationale-empty":
					value["positions"].([]any)[0].(map[string]any)["rationale"] = ""
				case "ballot-boundary-max":
					value["boundary_amendments"] = []any{map[string]any{"amendment_ref": "a", "statement": "s", "rationale": "r", "motivating_unit_refs": []string{"unit-000001"}}, map[string]any{"amendment_ref": "b", "statement": "s", "rationale": "r", "motivating_unit_refs": []string{"unit-000001"}}}
				case "ballot-positions-max":
					positions := make([]any, 1001)
					for i := range positions {
						positions[i] = map[string]any{"unit_ref": "unit-000001", "disposition": "build", "rationale": "reason", "major_effort": false}
					}
					value["positions"] = positions
				case "ballot-amendment-ref-empty", "ballot-amendment-statement-empty", "ballot-amendment-rationale-empty", "ballot-motivating-units-empty", "ballot-motivating-units-duplicate", "ballot-motivating-unit-pattern":
					amendment := map[string]any{"amendment_ref": "a", "statement": "s", "rationale": "r", "motivating_unit_refs": []string{"unit-000001"}}
					value["boundary_amendments"] = []any{amendment}
					switch exception.ID {
					case "ballot-amendment-ref-empty":
						amendment["amendment_ref"] = ""
					case "ballot-amendment-statement-empty":
						amendment["statement"] = ""
					case "ballot-amendment-rationale-empty":
						amendment["rationale"] = ""
					case "ballot-motivating-units-empty":
						amendment["motivating_unit_refs"] = []string{}
					case "ballot-motivating-units-duplicate":
						amendment["motivating_unit_refs"] = []string{"unit-000001", "unit-000001"}
					case "ballot-motivating-unit-pattern":
						amendment["motivating_unit_refs"] = []string{"bad"}
					}
				}
			} else {
				value = optionMap(name, map[string]int{"implicit": 1, "framed_general": 1, "framed_assigned": 2}[name])
				mapping, _ := catalog.GenerationContractForContext(catalog.OptionCandidatesArtifactType, contextRef(name))
				projection, canonical = mapping.ProjectionBytes, canonicalOption
				if !mutateException(exception.ID, value) {
					t.Fatalf("unimplemented exception %s", exception.ID)
				}
			}
			data, _ := json.Marshal(value)
			if _, err := responsecontract.Validate(projection, data); err != nil {
				t.Fatalf("%s/%s projection unexpectedly rejected: %v", exception.ID, name, err)
			}
			if _, err := responsecontract.Validate(canonical, data); err == nil {
				t.Fatalf("%s/%s canonical unexpectedly accepted", exception.ID, name)
			}
		}
		seen[exception.ID] = true
	}
	if len(seen) != 26 {
		t.Fatalf("executable weaker exceptions=%d, want 26", len(seen))
	}
}

func TestRequiredNullabilityAndDiscriminatorsAgreeAtStructuralOwners(t *testing.T) {
	canonical, _ := productschema.Read("v4-option-candidates-response-v1.schema.json")
	for _, name := range []string{"implicit", "framed_general", "framed_assigned"} {
		mapping, _ := catalog.GenerationContractForContext(catalog.OptionCandidatesArtifactType, contextRef(name))
		count := map[string]int{"implicit": 1, "framed_general": 1, "framed_assigned": 2}[name]
		mutations := map[string]func(map[string]any){"missing candidates": func(v map[string]any) { delete(v, "candidates") }, "null candidates": func(v map[string]any) { v["candidates"] = nil }, "missing emphasis": func(v map[string]any) { delete(v["candidates"].([]any)[0].(map[string]any), "emphasis") }, "null emphasis": func(v map[string]any) { v["candidates"].([]any)[0].(map[string]any)["emphasis"] = nil }, "invalid dimension discriminator": func(v map[string]any) { v["stress_dimensions"].([]any)[0].(map[string]any)["kind"] = "unknown" }}
		for label, mutate := range mutations {
			value := optionMap(name, count)
			mutate(value)
			data, _ := json.Marshal(value)
			if _, err := responsecontract.Validate(mapping.ProjectionBytes, data); err == nil {
				t.Fatalf("%s/%s projection accepted", name, label)
			}
			if _, err := responsecontract.Validate(canonical, data); err == nil {
				t.Fatalf("%s/%s canonical accepted", name, label)
			}
		}
		value := optionMap(name, count)
		delete(value, "stress_dimensions")
		data, _ := json.Marshal(value)
		if _, err := responsecontract.Validate(mapping.ProjectionBytes, data); err == nil {
			t.Fatalf("%s projection accepted missing generation catalog", name)
		}
		if _, err := responsecontract.Validate(canonical, data); err != nil {
			t.Fatalf("%s canonical rejected optional stress_dimensions: %v", name, err)
		}
	}
}

func TestFramingBallotRequiredNullabilityAndDiscriminatorParity(t *testing.T) {
	canonical, _ := productschema.Read("v4-framing-ballot-response-v1.schema.json")
	projection, _ := catalog.GenerationContractForContext(catalog.FramingBallotArtifactType, catalog.ContextFramingBallot)
	mutations := map[string]func(map[string]any){
		"missing disposition": func(v map[string]any) { delete(v["positions"].([]any)[0].(map[string]any), "disposition") },
		"null major effort":   func(v map[string]any) { v["positions"].([]any)[0].(map[string]any)["major_effort"] = nil },
		"unknown disposition": func(v map[string]any) { v["positions"].([]any)[0].(map[string]any)["disposition"] = "unknown" },
		"null positions":      func(v map[string]any) { v["positions"] = nil },
		"null amendments":     func(v map[string]any) { v["boundary_amendments"] = nil },
	}
	for name, mutate := range mutations {
		value := ballotMap()
		mutate(value)
		data, _ := json.Marshal(value)
		if _, err := responsecontract.Validate(projection.ProjectionBytes, data); err == nil {
			t.Fatalf("%s projection accepted", name)
		}
		if _, err := responsecontract.Validate(canonical, data); err == nil {
			t.Fatalf("%s canonical accepted", name)
		}
	}
}

func TestMalformedJSONClassificationStartsAtAuthorshipLayer(t *testing.T) {
	manifest := readExceptionManifest(t)
	malformed := []byte(`{"candidates":`)
	projection, _ := catalog.GenerationContractForContext(catalog.OptionCandidatesArtifactType, catalog.ContextOptionCandidatesImplicit)
	canonical, _ := productschema.Read("v4-option-candidates-response-v1.schema.json")
	for _, row := range manifest.Malformed {
		var err error
		switch row.Authorship {
		case "provider":
			_, err = responsecontract.Validate(projection.ProjectionBytes, malformed)
			if row.ExpectedLayer != "generation" || row.ExpectedOutcome != "projection_invalid" {
				t.Fatalf("provider row=%#v", row)
			}
		case "operator":
			_, err = responsecontract.Validate(canonical, malformed)
			if row.ExpectedLayer != "canonical" || row.ExpectedOutcome != "canonical_invalid" {
				t.Fatalf("operator row=%#v", row)
			}
		}
		if err == nil {
			t.Fatalf("%s malformed JSON admitted", row.Authorship)
		}
	}
}

func FuzzExactResponseAdmissionBounded(f *testing.F) {
	canonical, _ := productschema.Read("v4-option-candidates-response-v1.schema.json")
	projection, _ := catalog.GenerationContractForContext(catalog.OptionCandidatesArtifactType, catalog.ContextOptionCandidatesImplicit)
	for _, seed := range [][]byte{[]byte(`{"candidates":[],"stress_dimensions":[]}`), []byte(`{"candidates":`), nil} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 4096 {
			return
		}
		_, _ = responsecontract.Validate(projection.ProjectionBytes, data)
		_, _ = responsecontract.Validate(canonical, data)
	})
}
