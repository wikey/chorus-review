package review

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	productschema "github.com/wikey/chorus-review/schemas"
	"go.yaml.in/yaml/v3"
)

func TestAllProductSchemasCompile(t *testing.T) {
	paths, err := filepath.Glob("../../schemas/*.schema.json")
	if err != nil || len(paths) == 0 {
		t.Fatalf("schemas: %v, %v", paths, err)
	}
	for _, path := range paths {
		t.Run(filepath.Base(path), func(t *testing.T) {
			if _, err := jsonschema.NewCompiler().Compile(path); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestEmbeddedStageSchemasMatchPublicFiles(t *testing.T) {
	paths, _ := filepath.Glob("../../schemas/v4-*.schema.json")
	for _, name := range []string{"review-response-v1.schema.json", "generation-projection-v1.schema.json", "implementation-brief-v1.schema.json", "disposition-matrix-response-v1.schema.json", "disposition-matrix-v1.schema.json", "terminal-response-v1.schema.json", "implementation-disposition-facts-v1.schema.json", "terminal-response-facts-v1.schema.json", "fork-command-result-v2.schema.json", "archive-manifest-v2.schema.json", "archive-command-result-v1.schema.json", "listen-result-v1.schema.json"} {
		paths = append(paths, filepath.Join("../../schemas", name))
	}
	for _, path := range paths {
		public, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		embedded, err := productschema.Read(filepath.Base(path))
		if err != nil || string(public) != string(embedded) {
			t.Fatalf("embedded mismatch %s: %v", path, err)
		}
	}
	generationPaths, err := filepath.Glob("../../schemas/generation/*.shared.schema.json")
	if err != nil || len(generationPaths) != 15 {
		t.Fatalf("generation schemas: %v, %v", generationPaths, err)
	}
	rawProjection, counselProjection, questionProjection := false, false, false
	framedGeneral, framedAssigned, framedEvaluation := false, false, false
	for _, path := range generationPaths {
		if filepath.Base(path) == "semantic-framing-questions-v1.shared.schema.json" {
			questionProjection = true
		}
		if filepath.Base(path) == "raw-finding-ballot-response-v2.shared.schema.json" {
			rawProjection = true
		}
		if filepath.Base(path) == "problem-counsel-v1.shared.schema.json" {
			counselProjection = true
		}
		switch filepath.Base(path) {
		case "framed-option-candidates-general-v2.shared.schema.json":
			framedGeneral = true
		case "framed-option-candidates-assigned-v2.shared.schema.json":
			framedAssigned = true
		case "framed-option-evaluations-v2.shared.schema.json":
			framedEvaluation = true
		}
		public, err := os.ReadFile(path)
		embedded, embedErr := productschema.Read(filepath.Join("generation", filepath.Base(path)))
		if err != nil || embedErr != nil || string(public) != string(embedded) {
			t.Fatalf("embedded generation mismatch %s: read=%v embed=%v", path, err, embedErr)
		}
	}
	if !rawProjection || !counselProjection || !questionProjection || !framedGeneral || !framedAssigned || !framedEvaluation {
		t.Fatal("captured Framing/Options projection missing from embedded generation inventory")
	}
	for _, name := range []string{"problem-counsel-v1.schema.json", "semantic-framing-questions-v1.schema.json"} {
		public, readErr := os.ReadFile(filepath.Join("../../schemas", name))
		embedded, embedErr := productschema.Read(name)
		if readErr != nil || embedErr != nil || string(public) != string(embedded) {
			t.Fatalf("canonical %s differs from embedded bytes: read=%v embed=%v", name, readErr, embedErr)
		}
	}
	rawPublic, rawErr := os.ReadFile("../../schemas/raw-finding-ballot-response-v2.schema.json")
	rawEmbedded, rawEmbedErr := productschema.Read("raw-finding-ballot-response-v2.schema.json")
	if rawErr != nil || rawEmbedErr != nil || string(rawPublic) != string(rawEmbedded) {
		t.Fatalf("canonical raw ballot schema differs from embedded bytes: read=%v embed=%v", rawErr, rawEmbedErr)
	}
}

func TestV4ResponseFixtures(t *testing.T) {
	cases := []struct{ schema, fixture string }{{"v4-grouping-response-v1.schema.json", "grouping-response.json"}, {"v4-framing-ballot-response-v1.schema.json", "framing-ballot-response.json"}, {"v4-option-candidates-response-v1.schema.json", "option-candidates-response.json"}, {"v4-option-evaluations-response-v1.schema.json", "option-evaluations-response.json"}, {"v4-decision-frame-response-v1.schema.json", "decision-frame-response.json"}, {"v4-option-choice-response-v1.schema.json", "option-choice-response.json"}}
	for _, tc := range cases {
		s, err := jsonschema.NewCompiler().Compile(filepath.Join("../../schemas", tc.schema))
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join("../../testdata/v4", tc.fixture))
		var value any
		if err == nil {
			err = json.Unmarshal(data, &value)
		}
		if err != nil {
			t.Fatal(err)
		}
		if err = s.Validate(value); err != nil {
			t.Fatalf("%s: %v", tc.fixture, err)
		}
	}
}

func TestT004FramingInteractionFactsFixtures(t *testing.T) {
	schema, err := jsonschema.NewCompiler().Compile("../../schemas/v4-framing-interaction-facts-v1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		valid bool
	}{
		{"framing-interaction-facts-valid.json", true},
		{"framing-interaction-facts-invalid.json", false},
	} {
		data, err := os.ReadFile(filepath.Join("../../testdata/m2-profiles/framing", tc.name))
		var value any
		if err == nil {
			err = json.Unmarshal(data, &value)
		}
		if err != nil {
			t.Fatal(err)
		}
		err = schema.Validate(value)
		if tc.valid && err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if !tc.valid && err == nil {
			t.Fatalf("%s passed", tc.name)
		}
	}
}

func TestT002AdditiveSchemaContracts(t *testing.T) {
	candidateSchema, err := jsonschema.NewCompiler().Compile("../../schemas/v4-option-candidates-response-v1.schema.json")
	data, readErr := os.ReadFile("../../testdata/m2-profiles/aria/responses/option-generation.json")
	var response any
	if readErr == nil {
		readErr = json.Unmarshal(data, &response)
	}
	if err != nil || readErr != nil {
		t.Fatal(err, readErr)
	}
	if err = candidateSchema.Validate(response); err != nil {
		t.Fatalf("aria self-declared dimensions: %v", err)
	}
	factsSchema, err := jsonschema.NewCompiler().Compile("../../schemas/v4-option-choice-facts-v1.schema.json")
	if err == nil {
		err = factsSchema.Validate(map[string]any{"decision_frame_ref": nil, "frame_origin": "implicit_no_framing", "records": []any{}})
	}
	if err != nil {
		t.Fatalf("nullable option-choice facts: %v", err)
	}
	briefSchema, err := jsonschema.NewCompiler().Compile("../../schemas/implementation-brief-v1.schema.json")
	brief := map[string]any{"implementation_brief_schema": "chorus-review.implementation-brief.v1", "implementation_brief_ref": "implementation-brief-000001", "run_id": "00000000-0000-0000-0000-000000000000", "objective": "implicit", "decision_frame_ref": nil, "frame_origin": "implicit_no_framing", "option_choice_refs": []any{}, "elements": []any{}, "context_refs": []any{}}
	if err == nil {
		err = briefSchema.Validate(brief)
	}
	if err != nil {
		t.Fatalf("nullable implementation brief: %v", err)
	}
}

func TestM1TerminalResponseFixtures(t *testing.T) {
	cases := []struct {
		schema, fixture string
		valid           bool
	}{
		{"disposition-matrix-response-v1.schema.json", "disposition-complete.yaml", true},
		{"disposition-matrix-response-v1.schema.json", "disposition-incomplete.yaml", true},
		{"disposition-matrix-response-v1.schema.json", "disposition-stale.yaml", false},
		{"terminal-response-v1.schema.json", "terminal-completed.yaml", true},
		{"terminal-response-v1.schema.json", "terminal-completed-with-risk.yaml", true},
		{"terminal-response-v1.schema.json", "terminal-deferred.yaml", true},
		{"terminal-response-v1.schema.json", "terminal-unresolved.yaml", true},
		{"terminal-response-v1.schema.json", "terminal-failed.yaml", true},
		{"terminal-response-v1.schema.json", "terminal-cancelled.yaml", true},
	}
	for _, tc := range cases {
		t.Run(tc.fixture, func(t *testing.T) {
			schema, err := jsonschema.NewCompiler().Compile(filepath.Join("../../schemas", tc.schema))
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join("../../testdata/m1-terminal", tc.fixture))
			var value any
			if err == nil {
				err = yaml.Unmarshal(data, &value)
			}
			if err != nil {
				t.Fatal(err)
			}
			err = schema.Validate(value)
			if tc.valid && err != nil {
				t.Fatal(err)
			}
			if !tc.valid && err == nil {
				t.Fatal("invalid fixture passed schema")
			}
		})
	}
}

func TestV1FixtureSchemas(t *testing.T) {
	cases := []struct{ schema, fixture string }{
		{"../../schemas/review-response-v1.schema.json", "../../testdata/v1/provider-content.json"},
		{"../../schemas/review-response-v1.schema.json", "../../testdata/v2/contrasto-provider-content.json"},
	}
	for _, tc := range cases {
		t.Run(tc.fixture, func(t *testing.T) {
			schema, err := jsonschema.NewCompiler().Compile(tc.schema)
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(tc.fixture)
			if err != nil {
				t.Fatal(err)
			}
			var value any
			if err := json.Unmarshal(data, &value); err != nil {
				t.Fatal(err)
			}
			if err := schema.Validate(value); err != nil {
				t.Fatal(err)
			}
		})
	}
}
