package run

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"go.yaml.in/yaml/v3"
)

// This authors an explicit current Raw Ballot profile before public preparation.
// It does not translate a legacy run, Grouping task or response contract.
func newCurrentBallotFixture(t *testing.T, storage string, selected catalog.Prepared, count, limit int) currentReviewFixture {
	t.Helper()
	if count < 1 || count > 64 || len(selected.Roles) != count || limit < 0 {
		t.Fatal("current Ballot fixture lacks its explicit roster/capacity")
	}
	reviewOnly := selected
	reviewOnly.Profile.FramingChorus, reviewOnly.Profile.OptionsChorus, reviewOnly.Deliberation = nil, nil, nil
	fixture := newCurrentReviewFixture(t, storage, reviewOnly)
	configHome, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(configHome, "chorus-review")
	profilesPath := filepath.Join(config, "profiles.yaml")
	wire, err := os.ReadFile(profilesPath)
	if err != nil {
		t.Fatal(err)
	}
	var profiles struct {
		Version  int              `yaml:"catalog_version"`
		Profiles []map[string]any `yaml:"profiles"`
	}
	if err := yaml.Unmarshal(wire, &profiles); err != nil || len(profiles.Profiles) != 1 {
		t.Fatal("current profile input", err)
	}
	roles := []string{}
	for _, role := range selected.Roles {
		roles = append(roles, role.Role.RoleID)
	}
	profile := profiles.Profiles[0]
	review, ok := profile["review_chorus"].(map[string]any)
	if !ok {
		t.Fatal("current fixture lacks Review roster")
	}
	review["required_roles"] = roles
	profile["framing_strategy"] = "component_preserving_chorus"
	profile["framing"] = map[string]any{"max_parallel_calls": limit}
	profile["framing_chorus"] = map[string]any{"question_review_role": roles[0], "size": count, "required_roles": roles, "member_ballot_limits": map[string]int{"max_major_effort_selections": 1, "max_boundary_amendments": 1}, "counsel_priority_limits": map[string]int{"high": 2, "medium": 4, "low": 100}}
	profile["question_policy"] = map[string]int{"max_immediate_questions": 4}
	refs, ok := profile["prompt_refs"].(map[string]any)
	if !ok {
		t.Fatal("current profile lacks prompt refs")
	}
	promptsPath := filepath.Join(config, "prompts.yaml")
	promptsWire, err := os.ReadFile(promptsPath)
	if err != nil {
		t.Fatal(err)
	}
	var prompts struct {
		Version int                 `yaml:"prompt_catalog_version"`
		Prompts []map[string]string `yaml:"prompts"`
	}
	if err := yaml.Unmarshal(promptsWire, &prompts); err != nil {
		t.Fatal(err)
	}
	for _, pair := range []struct{ kind, id string }{{"framing_input_display", "fixture-framing-input"}, {"framing_ballot", "fixture-raw-ballot"}, {"framing_counsel", "fixture-problem-counsel"}, {"framing_question_generation", "fixture-questions-generation"}, {"framing_questions_display", "fixture-questions-display"}, {"remediation_portfolio_display", "fixture-portfolio"}} {
		refs[pair.kind] = map[string]string{"prompt_id": pair.id}
		relative := "prompts/" + pair.id + ".md"
		body := []byte("Captured current " + pair.kind + " fixture.\n")
		if pair.kind == "framing_question_generation" {
			body, err = os.ReadFile(productTestPath(t, "config/review-semantics-source/prompts/framing-question-generation-v1.md"))
			if err != nil {
				t.Fatal(err)
			}
		}
		path := filepath.Join(config, relative)
		if err := os.WriteFile(path, body, 0600); err != nil {
			t.Fatal(err)
		}
		fixture.InputPaths = append(fixture.InputPaths, path)
		prompts.Prompts = append(prompts.Prompts, map[string]string{"prompt_id": pair.id, "file": relative})
	}
	wire, err = yaml.Marshal(profiles)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(profilesPath, wire, 0600); err != nil {
		t.Fatal(err)
	}
	wire, err = yaml.Marshal(prompts)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(promptsPath, wire, 0600); err != nil {
		t.Fatal(err)
	}
	return fixture
}
