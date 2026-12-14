package catalog

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"

	"go.yaml.in/yaml/v3"
)

func counselProfile051Source(t *testing.T, profileID string, limits any) []byte {
	t.Helper()
	raw, err := os.ReadFile(productPath(t, "config/review-semantics-source/profiles.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var catalog map[string]any
	if err := yaml.Unmarshal(raw, &catalog); err != nil {
		t.Fatal(err)
	}
	catalog["catalog_version"] = 4
	var selected map[string]any
	for _, item := range catalog["profiles"].([]any) {
		profile := item.(map[string]any)
		if profile["profile_id"] == profileID {
			selected = profile
		}
	}
	if selected == nil {
		t.Fatal("unknown fixture profile")
	}
	if chorus, ok := selected["framing_chorus"].(map[string]any); ok {
		if limits == "missing" {
			delete(chorus, "counsel_priority_limits")
		} else {
			chorus["counsel_priority_limits"] = limits
		}
	}
	catalog["profiles"] = []any{selected}
	out, err := yaml.Marshal(catalog)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func Test051CounselProfileLimits(t *testing.T) {
	for _, profile := range []string{"aria", "contrasto", "ode"} {
		for _, fixture := range []struct {
			name   string
			limits map[string]int
		}{
			{"defaults", map[string]int{"high": 2, "medium": 4, "low": 100}},
			{"custom", map[string]int{"high": 7, "medium": 3, "low": 11}},
			{"all_zero", map[string]int{"high": 0, "medium": 0, "low": 0}},
		} {
			t.Run(profile+"/"+fixture.name, func(t *testing.T) {
				raw := counselProfile051Source(t, profile, fixture.limits)
				// The v4 decoder is the sole fresh admission entry.
				value, err := DecodeProfileCatalogV4(raw, SemanticSourceUser)
				if err != nil {
					t.Fatalf("complete v4 Counsel limits must be admitted: %v", err)
				}
				if value.CatalogVersion != 4 {
					t.Fatal("admission replaced the declared catalog version")
				}
				data, err := json.Marshal(value)
				if err != nil {
					t.Fatal(err)
				}
				var projected map[string]any
				if err := json.Unmarshal(data, &projected); err != nil {
					t.Fatal(err)
				}
				got := projected["profiles"].([]any)[0].(map[string]any)["framing_chorus"].(map[string]any)["counsel_priority_limits"]
				gotJSON, _ := json.Marshal(got)
				wantJSON, _ := json.Marshal(fixture.limits)
				if !bytes.Equal(gotJSON, wantJSON) {
					t.Fatalf("limits changed: %s != %s", gotJSON, wantJSON)
				}
				if _, err := validateCapturedCatalogShape("profile-catalog-v4.schema.json", value); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
	for _, fixture := range []struct {
		name   string
		limits any
	}{
		{"missing", "missing"}, {"null", nil}, {"empty", map[string]any{}},
		{"partial", map[string]any{"high": 2, "low": 100}},
		{"negative", map[string]any{"high": -1, "medium": 4, "low": 100}},
		{"fractional", map[string]any{"high": 1.5, "medium": 4, "low": 100}},
		{"string", map[string]any{"high": "2", "medium": 4, "low": 100}},
		{"null_value", map[string]any{"high": nil, "medium": 4, "low": 100}},
		{"unknown_key", map[string]any{"high": 2, "medium": 4, "low": 100, "urgent": 1}},
		{"sequence", []int{2, 4, 100}},
	} {
		t.Run("invalid/"+fixture.name, func(t *testing.T) {
			if _, err := DecodeProfileCatalogV4(counselProfile051Source(t, "contrasto", fixture.limits), SemanticSourceUser); err == nil {
				t.Fatal("invalid fresh priority map admitted")
			}
		})
	}
}
