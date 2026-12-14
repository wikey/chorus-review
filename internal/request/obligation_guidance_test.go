package request

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
)

func TestOptionsObligationGuidanceUsesSelectedSchema(t *testing.T) {
	inventory, err := catalog.ActiveResponseSchemaInventory()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, entry := range inventory {
		if entry.ArtifactType != catalog.OptionCandidatesArtifactType && entry.ArtifactType != catalog.OptionEvaluationsArtifactType {
			continue
		}
		first, err := RenderOptionsObligationGuidance(entry.ProjectionSchema, entry.ProjectionBytes)
		if err != nil {
			t.Fatalf("%s: %v", entry.ContextRef, err)
		}
		second, err := RenderOptionsObligationGuidance(entry.ProjectionSchema, entry.ProjectionBytes)
		if err != nil || !bytes.Equal(first, second) {
			t.Fatalf("%s duplicate render differs: %v", entry.ContextRef, err)
		}
		if bytes.Count(first, []byte("Required response fields (derived from the submission schema):")) != 1 || bytes.Contains(first, []byte(entry.ProjectionSchema)) || !bytes.HasSuffix(first, []byte("\n")) {
			t.Fatalf("%s invalid framing: %q", entry.ContextRef, first)
		}
		for _, obligation := range entry.ProjectionObligations {
			line := "- " + obligation.Path + " — " + obligation.Description + "\n"
			if bytes.Count(first, []byte(line)) != 1 {
				t.Fatalf("%s missing or duplicate %q", entry.ContextRef, line)
			}
		}
		text := string(first)
		if entry.ArtifactType == catalog.OptionCandidatesArtifactType && !strings.Contains(text, `["source_refs"]`) || entry.ArtifactType == catalog.OptionEvaluationsArtifactType && (!strings.Contains(text, `["materially_distinct_from_peer_options"]`) || !strings.Contains(text, `["rationale"]`)) {
			t.Fatalf("%s lacks observed-defect obligations", entry.ContextRef)
		}
		if entry.ArtifactType == catalog.OptionCandidatesArtifactType && (!strings.Contains(text, "including when candidates rely only on advertised dimensions") || !strings.Contains(text, "add no separate note field to the closed stress-dimension object") || !strings.Contains(text, "use it only when no concrete source-grounded candidate can be proposed") || !strings.Contains(text, "the response contains only its declared candidate and stress-dimension fields") || !strings.Contains(text, "the home for any other explanation of the candidate") || !strings.Contains(text, "place any other candidate explanation in its implementation path summary")) {
			t.Fatalf("%s lacks truthful empty/boundary guidance", entry.ContextRef)
		}
		if entry.ContextRef == catalog.ContextOptionCandidatesGeneral {
			if !strings.Contains(text, "this context accepts any nonempty label") {
				t.Fatal("framed-general emphasis meaning is unreadable")
			}
			var schema map[string]any
			if json.Unmarshal(entry.ProjectionBytes, &schema) != nil || schema["properties"].(map[string]any)["candidates"].(map[string]any)["items"].(map[string]any)["properties"].(map[string]any)["stress_dimension_refs"].(map[string]any)["minItems"] != float64(1) {
				t.Fatal("framed-general dimension references can be empty")
			}
		}
		if entry.ArtifactType == catalog.OptionEvaluationsArtifactType && (!strings.Contains(text, "every advertised peer candidate, excluding the evaluator's own candidates") || !strings.Contains(text, "applicable Decision Frame constraints and the recorded operator alignment they express") || !strings.Contains(text, "the response contains only its declared evaluation field")) {
			t.Fatal("evaluation scope or root boundary is unreadable")
		}
		seen[entry.ContextRef] = true
	}
	if len(seen) != 4 {
		t.Fatalf("Options guidance contexts=%d", len(seen))
	}
}

func TestOptionsObligationGuidanceRendersConditionsExactly(t *testing.T) {
	schema := map[string]any{
		"type": "object", "description": "Root.", "additionalProperties": false,
		"properties": map[string]any{"optional": map[string]any{"type": "object", "description": "Optional facts.", "additionalProperties": false, "required": []any{"leaf"}, "properties": map[string]any{"leaf": map[string]any{"type": "string", "description": "Leaf fact."}}}},
	}
	data, _ := json.Marshal(schema)
	got, err := RenderOptionsObligationGuidance("synthetic", data)
	if err != nil {
		t.Fatal(err)
	}
	want := "\n\nRequired response fields (derived from the submission schema):\n- $[\"optional\"][\"leaf\"] [required when $[\"optional\"] is present] — Leaf fact.\n"
	if string(got) != want {
		t.Fatalf("guidance=%q", got)
	}
}
