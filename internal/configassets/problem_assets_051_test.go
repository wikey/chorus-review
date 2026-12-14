package configassets

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
)

// Canonical registrations and both generated trees retain identical Problem
// display and Options prompt bytes. Unregistered canonical files break staging.
func Test051GeneratedAssetClosure(t *testing.T) {
	root := productRoot(t)
	if _, err := CheckProductTree(root); err != nil {
		t.Fatal(err)
	}
	if got := shaSource(t, filepath.Join(root, "config/review-semantics-baseline-797397a.json")); got != "0fd4c6e900958c1d45186d8682d1f354b0b91033c36aa66e2d191a2a071cdd66" {
		t.Fatalf("historical baseline changed: %s", got)
	}
	for _, tree := range []struct {
		name   string
		suffix string
		source catalog.SemanticSourceClass
	}{
		{"user-config-seed", "", catalog.SemanticSourceUser},
		{"managed-fixture", "-fixture", catalog.SemanticSourceManagedFixture},
	} {
		t.Run(tree.name, func(t *testing.T) {
			base := filepath.Join(root, "packaging/assets", tree.name)
			raw, err := os.ReadFile(filepath.Join(base, "prompts.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			registry, err := catalog.DecodePromptCatalogV2(raw, tree.source)
			if err != nil {
				t.Fatal(err)
			}
			for _, id := range []string{"problem-portfolio-display-v1", "problem-options-input-display-v1", "options-generation-general-v3", "options-generation-assigned-v3", "options-evaluation-v3"} {
				wantPath := "prompts/" + id + ".md"
				if tree.suffix != "" {
					wantPath = "prompts/managed-fixture/" + id + ".md"
				}
				found := 0
				for _, entry := range registry.Prompts {
					if entry.PromptID == id+tree.suffix {
						found++
						if entry.File != wantPath {
							t.Fatalf("%s maps to %q, want %q", entry.PromptID, entry.File, wantPath)
						}
					}
				}
				if found != 1 {
					t.Fatalf("%s registration count: %d", id, found)
				}
				original, err := os.ReadFile(filepath.Join(root, "config/review-semantics-source/prompts", id+".md"))
				if err != nil {
					t.Fatal(err)
				}
				generated, err := os.ReadFile(filepath.Join(base, "prompts", id+".md"))
				if err != nil || !bytes.Equal(original, generated) {
					t.Fatalf("%s prompt differs from reviewed bytes: %v", id, err)
				}
			}
		})
	}
}
