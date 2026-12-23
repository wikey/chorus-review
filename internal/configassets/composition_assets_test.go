package configassets

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"go.yaml.in/yaml/v3"
)

func shaSource(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	return fmt.Sprintf("%x", sum)
}

// This inventory fixes canonical identities and bytes independently of generated
// trees, including the selected Problem displays and Options meaning prompts.
func TestCompositionCanonicalSourceAndExpectedInventory(t *testing.T) {
	root := filepath.Join(productRoot(t), "config", "review-semantics-source")
	// Independently frozen proposed bytes, captured before output generation.
	catalogs := map[string]string{
		"profiles.yaml": "211e357090395651d8498e3cc39bb1b15f30e6206625b727ddf20ebec6a798b0",
		"focuses.yaml":  "147ec48057da6da2b92200e1a20793a8b2e332102489b80bb1293aca581310ee",
		"prompts.yaml":  "75b8914f3a471c016f371f9f43959da1c08bc75a28858a76491b027ea2d0ea9c",
	}
	for name, want := range catalogs {
		actual := shaSource(t, filepath.Join(root, name))
		if actual != want {
			t.Fatalf("canonical %s changed: %s, want %s", name, actual, want)
		}
	}
	newHashes := map[string]string{
		"framing-question-generation-v1":        "9749839b6982e50fb60428aa222fc7dff90be0332dbfaa54ac9a907f7e6afa18",
		"framing-semantic-questions-display-v1": "75c3fac41225661f0b48205fca6c78945cbe8df3f35d9640252eae15e415a96a",
		"framing-problem-counsel-v1":            "d3ff5cccbb834f98213791884a550c700377f632f9258d0745b9349cd2e6cf10",
		"framing-input-display-v3":              "e6ecea8c56ba8b3a281c08989fb9044486f69fd930e8efc93d4d1b42c2d42769",
		"option-choice-display-v3":              "ff848193a3f48eff1aa23819af8172dbd0f98753045f946af66fce73f5e9cb5b",
		"implementation-report-display-v3":      "f1309d683dcf3a664e07b93a2337126d257a7e4316f3013beb43fa8a5f2610ed",
		"design-revision-report-display-v1":     "1f9a7e7359f09d4591c36d94367bafa04150da0ed7a295fb417f6b3c88fec7f9",
		"raw-finding-ballot-v3":                 "9a39cb72c03bf40967eecfaaae24e3766e38708e96af1e02f4e2d9809747c7fa",
		"options-generation-general-v3":         "45e6ec580626ab728e496f0aa273461189309c45e31a2962d475ff78d3bc3722",
		"options-generation-assigned-v3":        "97865c2fb8c3accfe4213d3e5a08033cbc6df98c1f01f3df20dfeeaa08a71561",
		"options-evaluation-v3":                 "de2063493c805f34075789c2a4a68d4efd907853c84fcfcdd247eed73116c284",
		"problem-options-input-display-v1":      "ebd5c2a34237b21f4e01b0c734c7f90da7882033371924fa1e95a0aee0cd75ef",
		"problem-portfolio-display-v1":          "2a009ad2e1664243ac770ad75f4a2bc62b5349061fadc8e2e9d451be3d49ea0d",
		"review-control-display-v2.0.0":         "d5b92709fb7b668fe9138ff011793f637fc853743ea4dd841345f9c4c7954683",
	}
	if len(newHashes) != 14 {
		t.Fatal("new prompt oracle count changed")
	}
	for stem, want := range newHashes {
		actual := shaSource(t, filepath.Join(root, "prompts", stem+".md"))
		if actual != want {
			t.Fatalf("canonical prompt %s changed: %s, want %s", stem, actual, want)
		}
	}
	expectedNew := []string{"framing-input-display-v3", "option-choice-display-v3", "implementation-report-display-v3", "design-revision-report-display-v1", "raw-finding-ballot-v3", "options-generation-general-v3", "options-generation-assigned-v3", "options-evaluation-v3", "problem-options-input-display-v1", "problem-portfolio-display-v1", "framing-problem-counsel-v1", "framing-question-generation-v1", "framing-semantic-questions-display-v1", "review-control-display-v2.0.0"}
	existing := []string{"decision-frame-display-v1.1.2", "focus-design-review-v1.1.0", "focus-implementation-readiness-v1.2.0", "framing-ballot-v1.0.0", "implementation-disposition-display-v1.0.2", "option-choice-display-v1.0.2", "option-generation-aria-v1.0.0", "option-generation-assigned-v1.0.0", "option-generation-v1.0.0", "option-peer-evaluation-v1.0.0", "persona-instruction-v1.1.0", "plan-review-aria-v1.1.0", "plan-review-contrasto-v1.1.0", "remediation-grouping-v1.0.0", "terminal-response-display-v1.0.1"}
	expect := map[string]bool{}
	for _, stem := range append(existing, expectedNew...) {
		expect[stem+".md"] = true
	}
	listed, e := os.ReadDir(filepath.Join(root, "prompts"))
	if e != nil {
		t.Fatal(e)
	}
	if len(listed) != len(expect) {
		t.Fatalf("canonical prompt path count %d, want independent %d", len(listed), len(expect))
	}
	for _, entry := range listed {
		if !expect[entry.Name()] || entry.IsDir() {
			t.Fatalf("unexpected or missing canonical prompt path %s", entry.Name())
		}
		delete(expect, entry.Name())
	}
	if len(expect) != 0 {
		t.Fatalf("missing canonical prompt paths: %v", expect)
	}
	for file, digest := range map[string]string{
		"prompts/persona-instruction-v1.1.0.md":            "5bdd08af053491589a77b2e350d54bcdec866d7e4e23866f3a5447c213a3e128",
		"prompts/focus-design-review-v1.1.0.md":            "2887886449fb0aead8686cc92610d590547ea9e455b368d2ab77d0589f92ef3b",
		"prompts/focus-implementation-readiness-v1.2.0.md": "6aacb62313a47cf539c0d056b6f0abf24a5b5be1021fd7d40bd6a3ac8462a6bf",
	} {
		data, e := os.ReadFile(filepath.Join(root, file))
		if e != nil {
			t.Fatal(e)
		}
		sum := sha256.Sum256(data)
		if fmt.Sprintf("%x", sum) != digest {
			t.Fatalf("unchanged S09 source %s drifted", file)
		}
	}
	var profiles struct {
		CatalogVersion int `yaml:"catalog_version"`
		Profiles       []struct {
			ProfileID       string `yaml:"profile_id"`
			FramingStrategy string `yaml:"framing_strategy"`
			Framing         *struct {
				MaxParallelCalls int `yaml:"max_parallel_calls"`
			} `yaml:"framing"`
			ReviewChorus struct {
				MaxParallelCalls int `yaml:"max_parallel_calls"`
			} `yaml:"review_chorus"`
			OptionsChorus struct {
				MaxParallelCalls       int    `yaml:"max_parallel_calls"`
				GenerationContext      string `yaml:"generation_context"`
				MaxCandidatesPerMember int    `yaml:"max_candidates_per_member"`
			} `yaml:"options_chorus"`
		} `yaml:"profiles"`
	}
	data, e := os.ReadFile(filepath.Join(root, "profiles.yaml"))
	if e != nil {
		t.Fatal(e)
	}
	if e = yaml.Unmarshal(data, &profiles); e != nil {
		t.Fatal(e)
	}
	if profiles.CatalogVersion != 4 {
		t.Fatalf("canonical profile version=%d, want 4", profiles.CatalogVersion)
	}
	if _, e = catalog.DecodeProfileCatalogV4(data, catalog.SemanticSourceUser); e != nil {
		t.Fatalf("canonical v4 profile not admitted: %v", e)
	}
	want := map[string]string{"aria": "component_preserving_chorus", "contrasto": "component_preserving_chorus", "ode": "component_preserving_chorus"}
	ids := []string{}
	for _, p := range profiles.Profiles {
		ids = append(ids, p.ProfileID)
		if p.FramingStrategy != want[p.ProfileID] || p.Framing == nil || p.Framing.MaxParallelCalls != 0 || p.ReviewChorus.MaxParallelCalls != 0 || p.OptionsChorus.MaxParallelCalls != 9 || p.OptionsChorus.MaxCandidatesPerMember != 2 {
			t.Fatalf("canonical %s strategy/capacity drift: %+v", p.ProfileID, p)
		}
		if p.OptionsChorus.GenerationContext != "framed_general" && p.OptionsChorus.GenerationContext != "framed_assigned" {
			t.Fatalf("canonical %s selects nonframed Options", p.ProfileID)
		}
	}
	sort.Strings(ids)
	if strings.Join(ids, ",") != "aria,contrasto,ode" {
		t.Fatalf("unexpected profile IDs: %v", ids)
	}
	for name, version := range map[string]int{"focuses.yaml": 2, "prompts.yaml": 2} {
		raw, e := os.ReadFile(filepath.Join(root, name))
		if e != nil {
			t.Fatal(e)
		}
		var head struct {
			CatalogVersion       int `yaml:"catalog_version"`
			PromptCatalogVersion int `yaml:"prompt_catalog_version"`
		}
		if e = yaml.Unmarshal(raw, &head); e != nil {
			t.Fatal(e)
		}
		got := head.CatalogVersion
		if name == "prompts.yaml" {
			got = head.PromptCatalogVersion
		}
		if got != version {
			t.Fatalf("%s version=%d, want %d", name, got, version)
		}
		if name == "focuses.yaml" {
			if _, e = catalog.DecodeFocusCatalogV2(raw, catalog.SemanticSourceUser); e != nil {
				t.Fatalf("canonical focus shape: %v", e)
			}
		} else {
			if _, e = catalog.DecodePromptCatalogV2(raw, catalog.SemanticSourceUser); e != nil {
				t.Fatalf("canonical prompt shape: %v", e)
			}
		}
	}
}

// Independently expected output paths/bytes come only from the separately
// frozen canonical source, never from the generator's returned Trees.
func TestCompositionCheckedInAssetsMatchFrozenSource(t *testing.T) {
	root := productRoot(t)
	source := filepath.Join(root, "config/review-semantics-source")
	promptData, e := os.ReadFile(filepath.Join(source, "prompts.yaml"))
	if e != nil {
		t.Fatal(e)
	}
	registry, e := catalog.DecodePromptCatalogV2(promptData, catalog.SemanticSourceUser)
	if e != nil {
		t.Fatal(e)
	}
	if len(registry.Prompts) != 29 {
		t.Fatalf("source registry identity count %d", len(registry.Prompts))
	}
	sourceProfilesData, e := os.ReadFile(filepath.Join(source, "profiles.yaml"))
	if e != nil {
		t.Fatal(e)
	}
	sourceProfiles, e := catalog.DecodeProfileCatalogV4(sourceProfilesData, catalog.SemanticSourceUser)
	if e != nil {
		t.Fatal(e)
	}
	sourceFocusesData, e := os.ReadFile(filepath.Join(source, "focuses.yaml"))
	if e != nil {
		t.Fatal(e)
	}
	sourceFocuses, e := catalog.DecodeFocusCatalogV2(sourceFocusesData, catalog.SemanticSourceUser)
	if e != nil {
		t.Fatal(e)
	}
	for _, fixture := range []bool{false, true} {
		name := "user-config-seed"
		wanted := 34
		sourceClass := catalog.SemanticSourceUser
		if fixture {
			name = "managed-fixture"
			wanted = 32
			sourceClass = catalog.SemanticSourceManagedFixture
		}
		base := filepath.Join(root, "packaging/assets", name)
		count := 0
		e = fs.WalkDir(os.DirFS(base), ".", func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if !entry.IsDir() {
				count++
			}
			return nil
		})
		if e != nil {
			t.Fatal(e)
		}
		if count != wanted {
			t.Fatalf("%s checked-in path count %d, want %d from frozen source", name, count, wanted)
		}
		raw, e := os.ReadFile(filepath.Join(base, "profiles.yaml"))
		if e != nil {
			t.Fatal(e)
		}
		profiles, e := catalog.DecodeProfileCatalogV4(raw, sourceClass)
		if e != nil {
			t.Fatal(e)
		}
		raw, e = os.ReadFile(filepath.Join(base, "focuses.yaml"))
		if e != nil {
			t.Fatal(e)
		}
		focuses, e := catalog.DecodeFocusCatalogV2(raw, sourceClass)
		if e != nil {
			t.Fatal(e)
		}
		raw, e = os.ReadFile(filepath.Join(base, "prompts.yaml"))
		if e != nil {
			t.Fatal(e)
		}
		prompts, e := catalog.DecodePromptCatalogV2(raw, sourceClass)
		if e != nil {
			t.Fatal(e)
		}
		if len(profiles.Profiles) != 3 || len(focuses.Focuses) != 2 || len(prompts.Prompts) != 29 {
			t.Fatalf("%s output catalogs incomplete", name)
		}
		if !fixture && (!reflect.DeepEqual(sourceProfiles, profiles) || !reflect.DeepEqual(sourceFocuses, focuses) || !reflect.DeepEqual(registry, prompts)) {
			t.Fatal("user seed changes frozen source values")
		}
		for i, original := range registry.Prompts {
			expectedID := original.PromptID
			expectedFile := original.File
			if fixture {
				expectedID += "-fixture"
				expectedFile = "prompts/managed-fixture/" + filepath.Base(original.File)
			}
			actual := prompts.Prompts[i]
			if actual.PromptID != expectedID || actual.File != expectedFile {
				t.Fatalf("%s prompt mapping %d changed", name, i)
			}
			src, e := os.ReadFile(filepath.Join(source, original.File))
			if e != nil {
				t.Fatal(e)
			}
			dst, e := os.ReadFile(filepath.Join(base, original.File))
			if e != nil {
				t.Fatal(e)
			}
			if !bytes.Equal(src, dst) {
				t.Fatalf("%s prompt %s changed frozen bytes", name, original.PromptID)
			}
		}
		if fixture {
			for i, p := range sourceProfiles.Profiles {
				m := profiles.Profiles[i]
				if m.ProfileID != p.ProfileID+"-fixture" || m.ReviewChorus.MaxParallelCalls != p.ReviewChorus.MaxParallelCalls || m.OptionsChorus.MaxParallelCalls != p.OptionsChorus.MaxParallelCalls {
					t.Fatalf("managed profile changed %s", p.ProfileID)
				}
				for j, f := range sourceFocuses.Focuses {
					mf := focuses.Focuses[j]
					if mf.FocusID != f.FocusID+"-fixture" || mf.ReviewPromptRef.PromptID != f.ReviewPromptRef.PromptID+"-fixture" {
						t.Fatalf("managed focus changed %s", f.FocusID)
					}
					original, e := catalog.EnabledPromptBindingsV3(p, f)
					if e != nil {
						t.Fatal(e)
					}
					mapped, e := catalog.EnabledPromptBindingsV3(m, mf)
					if e != nil {
						t.Fatal(e)
					}
					if len(mapped) != len(original) {
						t.Fatalf("managed binding count changed %s", p.ProfileID)
					}
					for k, b := range original {
						if mapped[k].Kind != b.Kind || mapped[k].PromptID != b.PromptID+"-fixture" {
							t.Fatalf("managed prompt binding %s differs", b.Kind)
						}
					}
				}
			}
		}
	}
}
