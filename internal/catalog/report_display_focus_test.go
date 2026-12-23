package catalog

import (
	"os"
	"strings"
	"testing"
)

func TestReportDisplayFocusSelectionAndReferences(t *testing.T) {
	data, err := os.ReadFile("../../config/review-semantics-source/profiles.yaml")
	if err != nil {
		t.Fatal(err)
	}
	const byFocus = "      by_focus:\n        design-review:\n          prompt_id: design-revision-report-display-v1\n"
	profiles, err := DecodeProfileCatalogV4([]byte(strings.Replace(string(data), byFocus, "      by_focus:\n        custom-focus: {prompt_id: custom-report}\n", 1)), SemanticSourceUser)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := validateCapturedCatalogShape("profile-catalog-v4.schema.json", profiles); err != nil {
		t.Fatal(err)
	}
	focuses := FocusCatalogV2{Focuses: []FocusV2{
		{FocusID: "custom-focus", ReviewPromptRef: promptIDV2{PromptID: "review-focus"}},
		{FocusID: "design-review", ReviewPromptRef: promptIDV2{PromptID: "design-focus"}},
	}}
	promptCatalog := PromptCatalogV2{Prompts: []promptEntryV2{
		{PromptID: "implementation-report-display-v3"},
		{PromptID: "custom-report"},
		{PromptID: "design-revision-report-display-v1"},
	}}
	for _, cell := range []struct {
		profile, focus int
		want           string
	}{
		{0, 0, "custom-report"},
		{0, 1, "implementation-report-display-v3"},
		{1, 0, "implementation-report-display-v3"},
		{1, 1, "design-revision-report-display-v1"},
	} {
		profile := profiles.Profiles[cell.profile]
		focus := focuses.Focuses[cell.focus]
		if err := ValidateReportDisplayReferences(profile, focuses, promptCatalog); err != nil {
			t.Fatal(err)
		}
		bindings, err := EnabledPromptBindingsV3(profile, focus)
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		for _, binding := range bindings {
			if binding.Kind == PromptKindImplementationDispositionDisplay {
				if got != "" {
					t.Fatal("more than one report display binding")
				}
				got = binding.PromptID
			}
		}
		if got != cell.want {
			t.Errorf("%s/%s selected %q, want %q", profile.ProfileID, focus.FocusID, got, cell.want)
		}
	}
	if err := ValidateReportDisplayReferences(profiles.Profiles[0], FocusCatalogV2{Focuses: focuses.Focuses[1:]}, promptCatalog); err == nil || !strings.Contains(err.Error(), `focus "custom-focus" is not registered`) {
		t.Fatalf("unknown focus override: %v", err)
	}
	if err := ValidateReportDisplayReferences(profiles.Profiles[0], focuses, PromptCatalogV2{Prompts: promptCatalog.Prompts[:1]}); err == nil || !strings.Contains(err.Error(), `prompt "custom-report" is not registered`) {
		t.Fatalf("unknown override prompt: %v", err)
	}
	if err := ValidateReportDisplayReferences(profiles.Profiles[0], focuses, PromptCatalogV2{Prompts: promptCatalog.Prompts[1:]}); err == nil || !strings.Contains(err.Error(), `default prompt "implementation-report-display-v3" is not registered`) {
		t.Fatalf("unknown default prompt: %v", err)
	}
	for _, cell := range []struct{ name, replacement string }{
		{"null mapping", "      by_focus: null\n"},
		{"empty mapping", "      by_focus: {}\n"},
		{"non-string key", "      by_focus: {42: {prompt_id: report}}\n"},
		{"null override", "      by_focus: {custom-focus: null}\n"},
		{"duplicate key", "      by_focus: {custom-focus: {prompt_id: report}, custom-focus: {prompt_id: report}}\n"},
		{"extra override field", "      by_focus: {custom-focus: {prompt_id: report, extra: true}}\n"},
	} {
		t.Run(cell.name, func(t *testing.T) {
			if _, err := DecodeProfileCatalogV4([]byte(strings.Replace(string(data), byFocus, cell.replacement, 1)), SemanticSourceUser); err == nil {
				t.Fatal("malformed override accepted")
			}
		})
	}
}
