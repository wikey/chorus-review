package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os/exec"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
	productschema "github.com/wikey/chorus-review/schemas"
)

// Only the test-owned installed bundle and its in-process managed catalog run.
// This checks actual initial capture, not a complete Options journey.
func Test051NativeCapturedAssets(t *testing.T) {
	binary := activateInstalledTestBundle(t)
	for _, profile := range []string{"aria-fixture", "contrasto-fixture", "ode-fixture"} {
		t.Run(profile, func(t *testing.T) {
			root := t.TempDir()
			bundle := writeManagedFixtureReviewBundle(t, root)
			installUserConfig(t, root, directCatalogYAML("/forbidden/external-client", []string{"generalist-primary"}))
			command := exec.CommandContext(context.Background(), binary, "sing", "--profile", profile, "--focus", "design-review-fixture", "--review-bundle", bundle, "--catalog", "fixture")
			out, e := command.Output()
			if e != nil {
				t.Fatalf("initial capture failed: %v %s", e, out)
			}
			var result run.SingResult
			if e = json.Unmarshal(out, &result); e != nil || result.Run == nil {
				t.Fatal("initial result", e)
			}
			state := readState(t, *result.Run)
			reader, _, e := store.OpenReader(*result.Run)
			if e != nil {
				t.Fatal(e)
			}
			wire, e := reader.ReadBlob(state.Configuration.Resolution.Content)
			if e != nil {
				t.Fatal(e)
			}
			var resolution run.ConfigurationResolutionV8
			if e = json.Unmarshal(wire, &resolution); e != nil {
				t.Fatal(e)
			}
			for _, name := range []string{"problem-portfolio-v1", "problem-portfolio-response-v1", "problem-options-input-v1", "problem-options-input-response-v2", "implementation-brief-v4", "option-choice-outcome-v4"} {
				t.Run(name, func(t *testing.T) {
					expected, e := productschema.Read(name + ".schema.json")
					if e != nil {
						t.Fatal(e)
					}
					found := 0
					for _, item := range resolution.DeliberationBinding {
						if item.ArtifactType == "chorus-review."+name+".schema" {
							captured, e := reader.ReadBlob(item.Content)
							if e != nil || !bytes.Equal(captured, expected) {
								t.Fatal("captured schema differs", e)
							}
							found++
						}
					}
					if found != 1 {
						t.Fatalf("captured schema count=%d", found)
					}
				})
			}
			for _, binding := range []struct {
				kind catalog.PromptKind
				id   string
			}{{catalog.PromptKindOptionsInputDisplay, "problem-options-input-display-v1-fixture"}, {catalog.PromptKindRemediationPortfolioDisplay, "problem-portfolio-display-v1-fixture"}} {
				t.Run(string(binding.kind), func(t *testing.T) {
					found := false
					for _, item := range resolution.PromptBindings {
						if item.PromptKind == binding.kind {
							found = true
							if item.PromptID != binding.id {
								t.Fatalf("captured display %s want %s", item.PromptID, binding.id)
							}
						}
					}
					if !found {
						t.Fatal("display binding absent")
					}
				})
			}
			if profile == "aria-fixture" {
				captured, e := reader.ReadBlob(resolution.EffectiveProfile.ResolvedProfileRef)
				if e != nil {
					t.Fatal(e)
				}
				var selected struct {
					Posture struct {
						OptionMode string `json:"option_mode"`
					} `json:"posture"`
				}
				if e = json.Unmarshal(captured, &selected); e != nil {
					t.Fatal(e)
				}
				if resolution.EffectiveProfile.FramingStrategy != "component_preserving_chorus" || resolution.EffectiveProfile.QuestionReviewRole != "generalist" || selected.Posture.OptionMode != "generated_only" {
					t.Fatal("Aria lacks common Framing, its Questions role or generated-only Options")
				}
			}
		})
	}
}
