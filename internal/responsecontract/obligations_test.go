package responsecontract

import (
	"encoding/json"
	"reflect"
	"testing"
)

func schemaBytes(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestExtractObligationsLocalRefsCompositionAndConditions(t *testing.T) {
	schema := map[string]any{
		"type": "object", "description": "Root facts.", "additionalProperties": false,
		"properties": map[string]any{
			"required": map[string]any{"description": "Required fact.", "type": "string"},
			"optional": map[string]any{"description": "Optional container.", "$ref": "#/$defs/container"},
			"choice": map[string]any{"description": "Alternative facts.", "oneOf": []any{
				map[string]any{"type": "object", "description": "First alternative.", "additionalProperties": false, "required": []any{"value"}, "properties": map[string]any{"value": map[string]any{"type": "string", "description": "First value."}}},
				map[string]any{"type": "object", "description": "Second alternative.", "additionalProperties": false, "required": []any{"value"}, "properties": map[string]any{"value": map[string]any{"type": "string", "description": "Second value."}}},
			}},
		},
		"required": []any{"required", "choice"},
		"$defs":    map[string]any{"container": map[string]any{"type": "object", "description": "Container facts.", "additionalProperties": false, "required": []any{"nested"}, "properties": map[string]any{"nested": map[string]any{"type": "array", "description": "Nested facts.", "items": map[string]any{"type": "object", "description": "Nested item.", "additionalProperties": false, "required": []any{"leaf"}, "properties": map[string]any{"leaf": map[string]any{"type": "string", "description": "Leaf fact."}}}}}}},
	}
	got, issues := ExtractObligations("synthetic", schemaBytes(t, schema), ExtractOptions{LineProjection: true})
	if len(issues) != 0 {
		t.Fatalf("issues=%v", issues)
	}
	paths := make([]string, len(got))
	for i := range got {
		paths[i] = got[i].Path
	}
	want := []string{`$["choice"]`, `$["choice"]::oneOf[0]["value"]`, `$["choice"]::oneOf[1]["value"]`, `$["optional"]["nested"]`, `$["optional"]["nested"][*]["leaf"]`, `$["required"]`}
	if !reflect.DeepEqual(paths, want) {
		t.Fatalf("paths=%v", paths)
	}
	if !reflect.DeepEqual(got[3].Conditions, []string{`$["optional"] is present`}) || !reflect.DeepEqual(got[1].Conditions, []string{`$["choice"]::oneOf[0] applies`}) {
		t.Fatalf("conditions=%#v", got)
	}
}

func TestExtractObligationsRejectsC1ControlInProjectedDescription(t *testing.T) {
	schema := []byte(`{"type":"object","description":"root","additionalProperties":false,"required":["value"],"properties":{"value":{"type":"string","description":"before\u0085after"}}}`)
	_, issues := ExtractObligations("c1", schema, ExtractOptions{LineProjection: true})
	if len(issues) != 1 || issues[0].Path != `$["value"]` || issues[0].Reason != "projected description is not a single line" {
		t.Fatalf("issues=%v", issues)
	}
}

func TestExtractObligationsReturnsClosedDeterministicIssues(t *testing.T) {
	schema := []byte(`{"type":"object","additionalProperties":false,"required":["missing","bad"],"properties":{"bad":{"type":"string","description":"line\nbreak"},"plain":{"type":"string"}},"if":{"required":["plain"]}}`)
	_, issues := ExtractObligations("broken", schema, ExtractOptions{LineProjection: true})
	got := make([]string, len(issues))
	for i := range issues {
		got[i] = issues[i].String()
	}
	want := []string{
		`broken: $: closed object description is absent`,
		`broken: $: schema construct is unsupported`,
		`broken: $["bad"]: projected description is not a single line`,
		`broken: $["missing"]: required property is undeclared`,
		`broken: $["plain"]: declared property description is absent`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("issues=%v", got)
	}
}

func TestExtractObligationsRejectsExternalAndCyclicReferences(t *testing.T) {
	for name, tc := range map[string]struct{ schema, reason string }{
		"external":       {`{"$ref":"other.json"}`, "schema reference is external"},
		"cycle":          {`{"$ref":"#/$defs/x","$defs":{"x":{"$ref":"#/$defs/x"}}}`, "schema reference cycle"},
		"property-cycle": {`{"type":"object","description":"Root facts.","additionalProperties":false,"properties":{"entry":{"$ref":"#/$defs/node"}},"$defs":{"node":{"type":"object","description":"Node facts.","additionalProperties":false,"required":["child"],"properties":{"child":{"$ref":"#/$defs/node"}}}}}`, "schema reference cycle"},
	} {
		t.Run(name, func(t *testing.T) {
			_, issues := ExtractObligations(name, []byte(tc.schema), ExtractOptions{})
			if len(issues) != 1 || issues[0].Reason != tc.reason {
				t.Fatalf("issues=%v want=%s", issues, tc.reason)
			}
		})
	}
}

func TestExtractObligationsRejectsRequiredVocabularyOutsideBoundedDialect(t *testing.T) {
	for name, schema := range map[string]string{
		"closed-conditional":           `{"if":{"properties":{"kind":{"const":"open_dimension"}},"required":["kind"]},"then":{"required":["directions"]},"else":{"not":{"required":["directions"]}}}`,
		"dependent-required":           `{"type":"object","description":"Root.","additionalProperties":false,"dependentRequired":{"a":["b"]}}`,
		"schema-additional-properties": `{"type":"object","description":"Root.","additionalProperties":{"type":"string"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, issues := ExtractObligations(name, []byte(schema), ExtractOptions{})
			if len(issues) != 1 || issues[0].Reason != "schema construct is unsupported" {
				t.Fatalf("issues=%v", issues)
			}
		})
	}
}
