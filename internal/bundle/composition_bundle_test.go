package bundle

import (
	"bytes"
	"crypto/sha256"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
)

// Stage the actual runner, relocate it, and compare selected native contracts.
// Source expectations come from canonical files, not the generated manifest.
func TestCompositionPhysicalCandidateRelocatesWithSelectedContracts(t *testing.T) {
	repo, e := filepath.Abs("../..")
	if e != nil {
		t.Fatal(e)
	}
	release, binary := releaseBinary(t, repo)
	initial := filepath.Join(t.TempDir(), "stage")
	result, e := Stage(StageRequest{SourceRoot: repo, LayoutPath: filepath.Join(repo, "config/bundle-layout-v1.json"), BinaryPath: binary, OutputRoot: initial, Release: release})
	if e != nil {
		t.Fatal(e)
	}
	if result.MemberCount != 236 {
		t.Fatalf("physical member count %d, want 236", result.MemberCount)
	}
	relocated := filepath.Join(t.TempDir(), "relocated")
	if e = os.Rename(initial, relocated); e != nil {
		t.Fatal(e)
	}
	verified, e := VerifyRoot(relocated)
	if e != nil || verified.MemberCount != 236 {
		t.Fatalf("relocated physical verification: %+v %v", verified, e)
	}
	for _, name := range []string{"LICENSE", "COPYRIGHTS", "docs/agent-operating-instructions.md"} {
		assertCompositionExact(t, filepath.Join(repo, name), filepath.Join(relocated, name))
	}
	readme := filepath.Join(relocated, "README.md")
	assertCompositionExact(t, filepath.Join(repo, "docs/release-guide.md"), readme)
	guide, e := os.ReadFile(readme)
	if e != nil || !bytes.Contains(guide, []byte("](docs/agent-operating-instructions.md)")) {
		t.Fatalf("relocated release guide missing its relative instructions link: %v", e)
	}
	seed := filepath.Join(relocated, "share/chorus-review/config/user-config-seed")
	managed := filepath.Join(relocated, "share/chorus-review/config/managed-fixture")
	for _, entry := range []struct {
		dir    string
		source catalog.SemanticSourceClass
	}{{seed, catalog.SemanticSourceUser}, {managed, catalog.SemanticSourceManagedFixture}} {
		raw, e := os.ReadFile(filepath.Join(entry.dir, "profiles.yaml"))
		if e != nil {
			t.Fatal(e)
		}
		profiles, e := catalog.DecodeProfileCatalogV4(raw, entry.source)
		if e != nil || len(profiles.Profiles) != 3 {
			t.Fatalf("staged profiles: %v", e)
		}
		raw, e = os.ReadFile(filepath.Join(entry.dir, "focuses.yaml"))
		if e != nil {
			t.Fatal(e)
		}
		focuses, e := catalog.DecodeFocusCatalogV2(raw, entry.source)
		if e != nil || len(focuses.Focuses) != 2 {
			t.Fatalf("staged focuses: %v", e)
		}
		raw, e = os.ReadFile(filepath.Join(entry.dir, "prompts.yaml"))
		if e != nil {
			t.Fatal(e)
		}
		prompts, e := catalog.DecodePromptCatalogV2(raw, entry.source)
		if e != nil || len(prompts.Prompts) != 29 {
			t.Fatalf("staged registry: %v", e)
		}
		for _, p := range profiles.Profiles {
			for _, f := range focuses.Focuses {
				bindings, e := catalog.EnabledPromptBindingsV3(p, f)
				if e != nil {
					t.Fatal(e)
				}
				for _, b := range bindings {
					if strings.Contains(string(b.Kind), "grouping") || strings.Contains(string(b.Kind), "decision_frame") {
						t.Fatalf("fresh staged profile enables historical kind %s", b.Kind)
					}
				}
			}
		}
	}
	pairs := map[string][2]string{
		"framing-problem-counsel-v1":     {"problem-counsel-v1.schema.json", "generation/problem-counsel-v1.shared.schema.json"},
		"framing-question-generation-v1": {"semantic-framing-questions-v1.schema.json", "generation/semantic-framing-questions-v1.shared.schema.json"},
		"raw-finding-ballot-v3":          {"raw-finding-ballot-response-v2.schema.json", "generation/raw-finding-ballot-response-v2.shared.schema.json"},
		"options-generation-general-v3":  {"framed-option-candidates-v2.schema.json", "generation/framed-option-candidates-general-v2.shared.schema.json"},
		"options-generation-assigned-v3": {"framed-option-candidates-v2.schema.json", "generation/framed-option-candidates-assigned-v2.shared.schema.json"},
		"options-evaluation-v3":          {"framed-option-evaluations-v2.schema.json", "generation/framed-option-evaluations-v2.shared.schema.json"},
	}
	for stem, contracts := range pairs {
		canonical := filepath.Join(repo, "config/review-semantics-source/prompts", stem+".md")
		for _, dir := range []string{"user-config-seed", "managed-fixture"} {
			bundled := filepath.Join(relocated, "share/chorus-review/prompts", dir, stem+".md")
			assertCompositionExact(t, canonical, bundled)
		}
		for _, name := range contracts {
			assertCompositionExact(t, filepath.Join(repo, "schemas", name), filepath.Join(relocated, "share/chorus-review/schemas", name))
		}
	}
	for _, name := range []string{
		"profile-catalog-v3.schema.json", "profile-catalog-v4.schema.json", "focus-catalog-v2.schema.json",
		"prompt-catalog-v2.schema.json", "listen-result-v2.schema.json", "problem-options-input-response-v2.schema.json",
		"option-choice-outcome-v4.schema.json", "implementation-brief-v4.schema.json", "implementation-brief-v3.schema.json",
	} {
		assertCompositionExact(t, filepath.Join(repo, "schemas", name), filepath.Join(relocated, "share/chorus-review/schemas", name))
	}
	// Re-read is side-effect-free; a changed selected prompt cannot acquire
	// validity by being readable or by a previous successful verification.
	original := filepath.Join(relocated, "share/chorus-review/prompts/user-config-seed/framing-problem-counsel-v1.md")
	raw, e := os.ReadFile(original)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(original, append(raw, 'x'), 0644); e != nil {
		t.Fatal(e)
	}
	if _, e = VerifyRoot(relocated); e == nil {
		t.Fatal("mutated selected prompt verified after relocation")
	}
}
func assertCompositionExact(t *testing.T, source, destination string) {
	t.Helper()
	a, e := os.ReadFile(source)
	if e != nil {
		t.Fatal(e)
	}
	b, e := os.ReadFile(destination)
	if e != nil {
		t.Fatal(e)
	}
	if !bytes.Equal(a, b) {
		t.Fatalf("staged bytes changed %s: %x != %x", destination, sha256.Sum256(a), sha256.Sum256(b))
	}
}
