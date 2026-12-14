package run

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/store"
	"go.yaml.in/yaml/v3"
)

func accessorTestRef(name string) store.ContentRef {
	return store.ContentRef{BlobRef: "sha256:" + name, ByteLength: 64}
}

// enableCompletionOptionsFixture adds the captured Options chorus and its four
// required prompts to the fixture profile the ballot fixture wrote, so the
// completed downstream journey captures a genuinely downstream profile.
func enableCompletionOptionsFixture(t *testing.T, selected catalog.Prepared) {
	t.Helper()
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
		t.Fatal("completion options fixture input", err)
	}
	profile := profiles.Profiles[0]
	roles := []string{}
	for _, role := range selected.Roles {
		roles = append(roles, role.Role.RoleID)
	}
	profile["posture"] = map[string]any{"option_mode": "generated_only"}
	profile["options_chorus"] = map[string]any{"roles": roles, "generation_context": "framed_general", "max_candidates_per_member": 2, "max_parallel_calls": 1}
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
	refs, ok := profile["prompt_refs"].(map[string]any)
	if !ok {
		t.Fatal("completion options fixture lacks prompt refs")
	}
	for _, pair := range []struct{ kind, id string }{{"options_input_display", "fixture-options-input"}, {"option_generation", "fixture-option-generation"}, {"option_choice_display", "fixture-option-choice"}, {"implementation_disposition_display", "fixture-implementation-disposition"}} {
		refs[pair.kind] = map[string]string{"prompt_id": pair.id}
		relative := "prompts/" + pair.id + ".md"
		if err := os.WriteFile(filepath.Join(config, relative), []byte("Captured completion "+pair.kind+" fixture.\n"), 0600); err != nil {
			t.Fatal(err)
		}
		prompts.Prompts = append(prompts.Prompts, map[string]string{"prompt_id": pair.id, "file": relative})
	}
	if out, err := yaml.Marshal(&profiles); err != nil || os.WriteFile(profilesPath, out, 0600) != nil {
		t.Fatal("completion options fixture profile write", err)
	}
	if out, err := yaml.Marshal(&prompts); err != nil || os.WriteFile(promptsPath, out, 0600) != nil {
		t.Fatal("completion options fixture prompts write", err)
	}
}

// TestCompletedDownstreamJourneyPresentsFramingInputWithCompletionBasis is the
// T017 witness for the shared Review-basis accessor. A downstream-enabled run
// under the S2 capture identity completes its Review factually and must
// present the Framing input through the completion basis: the pending brief,
// the ballot authorities, the semantic-question principal, and the Options
// authorities all carry the completion record pin, never the historical
// approved record (which the completed run never bound).
func TestCompletedDownstreamJourneyPresentsFramingInputWithCompletionBasis(t *testing.T) {
	path, state, _, completion := beginCompletedDownstreamRun(t)
	if stepByRef(&state, "review_completion") == nil || stepByRef(&state, "framing_input") == nil {
		t.Fatalf("downstream completion journey lacks its completion and framing input steps")
	}
	reader := mustReader(t, path)
	resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
	if err != nil {
		t.Fatal(err)
	}
	prepared, _, err := restorePreparedV8(reader, state, *reviewStep(&state))
	if err != nil {
		t.Fatal(err)
	}
	roles, err := readBallotRoleAuthoritiesV8(reader, state, prepared, resolution)
	if err != nil || len(roles) == 0 {
		t.Fatalf("completed run ballot authorities refused the completion basis: err=%v roles=%d", err, len(roles))
	}
	for _, authority := range roles {
		if authority.Pin != completion {
			t.Fatalf("ballot authority carried %v instead of the completion record %v", authority.Pin, completion)
		}
	}
	principal, err := readSemanticQuestionPrincipalV8(reader, state, resolution)
	if err != nil || principal.Pin != completion {
		t.Fatalf("semantic question principal carried %v instead of the completion record: err=%v", principal.Pin, err)
	}
	optionsPrepared := prepared
	if optionsPrepared.Profile.OptionsChorus == nil {
		t.Fatal("downstream completion fixture lost its captured Options chorus")
	}
	options, err := readOptionsRoleAuthoritiesV8(reader, state, optionsPrepared, resolution, "")
	if err != nil || len(options) == 0 {
		t.Fatalf("completed run Options authorities refused the completion basis: err=%v members=%d", err, len(options))
	}
	for _, authority := range options {
		if authority.Pin != completion {
			t.Fatalf("Options authority carried %v instead of the completion record %v", authority.Pin, completion)
		}
	}
}

// TestReviewAuthorityPinV8PrefersCompletionElseApproval pins the accessor's
// contract: the completion record when the run completed factually, the
// historical approved record otherwise, nil only when the run bound neither.
// The accessor never discriminates flow; the captured run identity owns that.
func TestReviewAuthorityPinV8PrefersCompletionElseApproval(t *testing.T) {
	completed := accessorTestRef("completion-record")
	approved := accessorTestRef("approved-record")
	if pin := reviewAuthorityPinV8(State{}); pin != nil {
		t.Fatalf("empty Review control produced a pin %v", *pin)
	}
	historic := State{}
	historic.ReviewControl.ApprovedReviewRecordRef = &approved
	if pin := reviewAuthorityPinV8(historic); pin == nil || *pin != approved {
		t.Fatal("historical approval pin was not the approved record")
	}
	factual := State{}
	factual.ReviewControl.CompletedReviewRef = &completed
	if pin := reviewAuthorityPinV8(factual); pin == nil || *pin != completed {
		t.Fatal("completion pin was not the completed record")
	}
	both := State{}
	both.ReviewControl.CompletedReviewRef = &completed
	both.ReviewControl.ApprovedReviewRecordRef = &approved
	if pin := reviewAuthorityPinV8(both); pin == nil || *pin != completed {
		t.Fatal("accessor did not prefer the completion record when both were bound")
	}
}
