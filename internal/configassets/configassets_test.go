package configassets

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/wikey/chorus-review/internal/catalog"
)

func TestGenerateCanonicalSemanticTreesDeterministically(t *testing.T) {
	root := productRoot(t)
	baseline, err := os.ReadFile(filepath.Join(root, "config/review-semantics-baseline-797397a.json"))
	if err != nil {
		t.Fatal(err)
	}
	source := os.DirFS(filepath.Join(root, "config/review-semantics-source"))
	first, err := Generate(source, baseline)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Generate(source, baseline)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatal("identical source did not generate byte-identical trees")
	}
	for name, files := range map[string][]File{"editable": first.Editable, "managed": first.Managed} {
		wantCount := map[string]int{"editable": 33, "managed": 31}[name]
		if len(files) != wantCount {
			t.Fatalf("%s file count = %d, want %d", name, len(files), wantCount)
		}
		for index := 1; index < len(files); index++ {
			if files[index-1].Path >= files[index].Path {
				t.Fatalf("%s output is not strictly path ordered", name)
			}
		}
	}

	editableProfiles, e := catalog.DecodeProfileCatalogV4(outputBytes(t, first.Editable, "profiles.yaml"), catalog.SemanticSourceUser)
	if e != nil {
		t.Fatal(e)
	}
	managedProfiles, e := catalog.DecodeProfileCatalogV4(outputBytes(t, first.Managed, "profiles.yaml"), catalog.SemanticSourceManagedFixture)
	if e != nil {
		t.Fatal(e)
	}
	if len(editableProfiles.Profiles) != 3 || len(managedProfiles.Profiles) != 3 {
		t.Fatal("expected all three canonical profiles")
	}
	editableFocuses, e := catalog.DecodeFocusCatalogV2(outputBytes(t, first.Editable, "focuses.yaml"), catalog.SemanticSourceUser)
	if e != nil {
		t.Fatal(e)
	}
	managedFocuses, e := catalog.DecodeFocusCatalogV2(outputBytes(t, first.Managed, "focuses.yaml"), catalog.SemanticSourceManagedFixture)
	if e != nil {
		t.Fatal(e)
	}
	if len(editableFocuses.Focuses) != 2 || len(managedFocuses.Focuses) != 2 {
		t.Fatal("expected both canonical focuses")
	}
	for i, p := range editableProfiles.Profiles {
		m := managedProfiles.Profiles[i]
		if m.ProfileID != p.ProfileID+"-fixture" || m.ReviewChorus.MaxParallelCalls != p.ReviewChorus.MaxParallelCalls || m.OptionsChorus.MaxParallelCalls != p.OptionsChorus.MaxParallelCalls || m.FramingStrategy != p.FramingStrategy {
			t.Fatalf("managed profile changed beyond identity: %s", p.ProfileID)
		}
		for j, focus := range editableFocuses.Focuses {
			original, e := catalog.EnabledPromptBindingsV3(p, focus)
			if e != nil {
				t.Fatal(e)
			}
			transformed, e := catalog.EnabledPromptBindingsV3(m, managedFocuses.Focuses[j])
			if e != nil {
				t.Fatal(e)
			}
			if len(original) != len(transformed) {
				t.Fatalf("managed binding count changed for %s", p.ProfileID)
			}
			for k, ref := range original {
				if transformed[k].Kind != ref.Kind || transformed[k].PromptID != ref.PromptID+"-fixture" {
					t.Fatalf("managed binding changed: %s %s", p.ProfileID, ref.Kind)
				}
			}
		}
	}
	editablePrompts, e := catalog.DecodePromptCatalogV2(outputBytes(t, first.Editable, "prompts.yaml"), catalog.SemanticSourceUser)
	if e != nil {
		t.Fatal(e)
	}
	managedPrompts, e := catalog.DecodePromptCatalogV2(outputBytes(t, first.Managed, "prompts.yaml"), catalog.SemanticSourceManagedFixture)
	if e != nil {
		t.Fatal(e)
	}
	if len(editablePrompts.Prompts) != 28 || len(managedPrompts.Prompts) != 28 {
		t.Fatal("expected exactly 28 prompt identities in both outputs")
	}
	for i, prompt := range editablePrompts.Prompts {
		managed := managedPrompts.Prompts[i]
		if managed.PromptID != prompt.PromptID+"-fixture" || managed.File != "prompts/managed-fixture/"+filepath.Base(prompt.File) {
			t.Fatalf("managed prompt identity/path differs: %s", prompt.PromptID)
		}
		if !bytes.Equal(outputBytes(t, first.Editable, prompt.File), outputBytes(t, first.Managed, "prompts/"+filepath.Base(prompt.File))) {
			t.Fatalf("managed prompt bytes changed: %s", prompt.PromptID)
		}
	}
}

func TestCheckProductTreeRequiresExactCheckedInGeneratedTrees(t *testing.T) {
	root := productRoot(t)
	first, err := CheckProductTree(root)
	if err != nil {
		t.Fatal(err)
	}
	second, err := CheckProductTree(root)
	if err != nil || !reflect.DeepEqual(first, second) {
		t.Fatalf("second=%#v err=%v", second, err)
	}
	if len(first.Editable) != 33 || len(first.Managed) != 31 {
		t.Fatalf("generated counts=%d/%d", len(first.Editable), len(first.Managed))
	}
}

func TestGenerateRejectsDriftAndIncompleteIdentityMapsBeforeOutput(t *testing.T) {
	root := productRoot(t)
	baseline, err := os.ReadFile(filepath.Join(root, "config/review-semantics-baseline-797397a.json"))
	if err != nil {
		t.Fatal(err)
	}
	source := loadMapFS(t, filepath.Join(root, "config/review-semantics-source"))
	for name, mutate := range map[string]func(fstest.MapFS){
		"prompt bytes": func(files fstest.MapFS) {
			entry := files["prompts/persona-instruction-v1.1.0.md"]
			entry.Data = append(append([]byte{}, entry.Data...), []byte("changed")...)
		},
		"profile semantics": func(files fstest.MapFS) {
			entry := files["profiles.yaml"]
			entry.Data = []byte(strings.Replace(string(entry.Data), "generalist-primary", "changed-primary", 1))
		},
		"predecessor version": func(files fstest.MapFS) {
			entry := files["profiles.yaml"]
			entry.Data = []byte(strings.Replace(string(entry.Data), "catalog_version: 4", "catalog_version: 3", 1))
		},
		"missing file": func(files fstest.MapFS) {
			delete(files, "prompts/persona-instruction-v1.1.0.md")
		},
		"extra file": func(files fstest.MapFS) {
			files["prompts/extra.md"] = &fstest.MapFile{Data: []byte("extra")}
		},
	} {
		t.Run(name, func(t *testing.T) {
			candidate := cloneMapFS(source)
			mutate(candidate)
			got, err := Generate(candidate, baseline)
			if err == nil || len(got.Editable) != 0 || len(got.Managed) != 0 {
				t.Fatalf("drift emitted output: %#v, %v", got, err)
			}
			for _, part := range []string{"expected", "actual", "authorized deltas"} {
				if !strings.Contains(err.Error(), part) {
					t.Fatalf("diagnostic %q lacks %q", err, part)
				}
			}
		})
	}
}

func TestGenerateRejectsIdentityRefPathAndSemanticDriftWithExactDiagnostics(t *testing.T) {
	root := productRoot(t)
	baseline, err := os.ReadFile(filepath.Join(root, "config/review-semantics-baseline-797397a.json"))
	if err != nil {
		t.Fatal(err)
	}
	source := loadMapFS(t, filepath.Join(root, "config/review-semantics-source"))
	tests := []struct {
		name, asset, old, replacement string
	}{
		{name: "identity", asset: "prompts.yaml", old: "prompt_id: persona-instruction", replacement: "prompt_id: changed-persona"},
		{name: "reference", asset: "profiles.yaml", old: "prompt_id: plan-review-aria", replacement: "prompt_id: changed-review-ref"},
		{name: "path", asset: "prompts.yaml", old: "file: prompts/persona-instruction-v1.1.0.md", replacement: "file: prompts/relocated-persona.md"},
		{name: "semantic bytes", asset: "prompts/persona-instruction-v1.1.0.md", replacement: "unauthorized semantic change\n"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			candidate := cloneMapFS(source)
			entry := candidate[test.asset]
			original := append([]byte{}, entry.Data...)
			if test.old == "" {
				entry.Data = append(append([]byte{}, entry.Data...), []byte(test.replacement)...)
			} else {
				entry.Data = []byte(strings.Replace(string(entry.Data), test.old, test.replacement, 1))
			}
			if bytes.Equal(original, entry.Data) {
				t.Fatal("mutation changed no bytes")
			}
			got, generateErr := Generate(candidate, baseline)
			if generateErr == nil || len(got.Editable) != 0 || len(got.Managed) != 0 {
				t.Fatalf("%s drift emitted output: %#v, %v", test.name, got, generateErr)
			}
			for _, part := range []string{test.asset, digest(original), digest(entry.Data), "authorized deltas"} {
				if !strings.Contains(generateErr.Error(), part) {
					t.Fatalf("diagnostic %q lacks %q", generateErr, part)
				}
			}
		})
	}
}

func TestGenerateRejectsChangedV3SemanticsEvenWithUpdatedCallerBaseline(t *testing.T) {
	root := productRoot(t)
	baselineBytes, err := os.ReadFile(filepath.Join(root, "config/review-semantics-baseline-797397a.json"))
	if err != nil {
		t.Fatal(err)
	}
	source := loadMapFS(t, filepath.Join(root, "config/review-semantics-source"))
	entry := source["profiles.yaml"]
	entry.Data = []byte(strings.Replace(string(entry.Data), "generalist-primary", "changed-primary", 1))

	// Rehashing the caller-owned baseline cannot grant authority to new v3
	// semantic bytes. The pinned predecessor digest refuses first.
	baseline := baselineForFS(t, source, baselineBytes)
	got, err := Generate(source, baseline)
	if err == nil || len(got.Editable) != 0 || len(got.Managed) != 0 {
		t.Fatalf("semantic drift emitted output: %#v, %v", got, err)
	}
	for _, part := range []string{"canonical predecessor baseline digest changed"} {
		if !strings.Contains(err.Error(), part) {
			t.Fatalf("diagnostic %q lacks %q", err, part)
		}
	}
}

func TestGenerateRejectsSelfAuthorizedPromptBaselineDrift(t *testing.T) {
	root := productRoot(t)
	baselineBytes, err := os.ReadFile(filepath.Join(root, "config/review-semantics-baseline-797397a.json"))
	if err != nil {
		t.Fatal(err)
	}
	source := loadMapFS(t, filepath.Join(root, "config/review-semantics-source"))
	prompt := source["prompts/plan-review-aria-v1.1.0.md"]
	prompt.Data = append(append([]byte{}, prompt.Data...), []byte("unauthorized drift\n")...)
	mutatedBaseline := baselineForFS(t, source, baselineBytes)
	got, err := Generate(source, mutatedBaseline)
	if err == nil || len(got.Editable) != 0 || len(got.Managed) != 0 {
		t.Fatalf("self-authorized baseline emitted output: %#v, %v", got, err)
	}
	for _, part := range []string{"canonical predecessor baseline digest changed"} {
		if !strings.Contains(err.Error(), part) {
			t.Fatalf("diagnostic %q lacks %q", err, part)
		}
	}
}

// Test the live closure independently of the earlier pinned-source drift gate.
func TestCurrentCompositionRejectsDanglingAndPreSuffixedCanonicalIdentity(t *testing.T) {
	root := productRoot(t)
	files, err := snapshot(os.DirFS(filepath.Join(root, "config/review-semantics-source")))
	if err != nil {
		t.Fatal(err)
	}
	focuses, err := catalog.DecodeFocusCatalogV2(files["focuses.yaml"], catalog.SemanticSourceUser)
	if err != nil {
		t.Fatal(err)
	}
	prompts, err := catalog.DecodePromptCatalogV2(files["prompts.yaml"], catalog.SemanticSourceUser)
	if err != nil {
		t.Fatal(err)
	}
	for _, identity := range []string{"absent-persona", "persona-instruction-fixture"} {
		t.Run(identity, func(t *testing.T) {
			profiles, err := catalog.DecodeProfileCatalogV4(files["profiles.yaml"], catalog.SemanticSourceUser)
			if err != nil {
				t.Fatal(err)
			}
			profiles.Profiles[0].PromptRefs.Persona.PromptID = identity
			if err := compositionPromptClosure(profiles, focuses, prompts, files); err == nil {
				t.Fatal("current closure admitted a missing or fixture-suffixed ordinary identity")
			}
		})
	}
}

func TestCompositionMapsUnreferencedIdentitySharingPromptBytes(t *testing.T) {
	root := productRoot(t)
	raw, err := os.ReadFile(filepath.Join(root, "config/review-semantics-source/prompts.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	raw = append(raw, []byte("- prompt_id: unreferenced\n  file: prompts/persona-instruction-v1.1.0.md\n")...)
	prompts, err := catalog.DecodePromptCatalogV2(raw, catalog.SemanticSourceUser)
	if err != nil {
		t.Fatal(err)
	}
	mapped, err := compositionManagedPrompts(prompts)
	if err != nil {
		t.Fatal(err)
	}
	if len(mapped.Prompts) != 29 {
		t.Fatalf("mapped count %d", len(mapped.Prompts))
	}
	seen := false
	for _, entry := range mapped.Prompts {
		if entry.PromptID == "unreferenced-fixture" && entry.File == "prompts/managed-fixture/persona-instruction-v1.1.0.md" {
			seen = true
		}
	}
	if !seen {
		t.Fatal("distinct inactive identity was collapsed")
	}
}

func TestCompositionAllowsInactiveEmptyPromptButRejectsEnabledEmpty(t *testing.T) {
	root := productRoot(t)
	base := filepath.Join(root, "config/review-semantics-source")
	source := loadMapFS(t, base)
	prompts := source["prompts.yaml"]
	prompts.Data = append(prompts.Data, []byte("- prompt_id: empty-unreferenced\n  file: prompts/empty.md\n")...)
	source["prompts/empty.md"] = &fstest.MapFile{Data: []byte{}, Mode: 0o644}
	registry, err := catalog.DecodePromptCatalogV2(prompts.Data, catalog.SemanticSourceUser)
	if err != nil {
		t.Fatal(err)
	}
	profiles, err := catalog.DecodeProfileCatalogV4(source["profiles.yaml"].Data, catalog.SemanticSourceUser)
	if err != nil {
		t.Fatal(err)
	}
	focuses, err := catalog.DecodeFocusCatalogV2(source["focuses.yaml"].Data, catalog.SemanticSourceUser)
	if err != nil {
		t.Fatal(err)
	}
	files, err := snapshot(source)
	if err != nil {
		t.Fatal(err)
	}
	if err = compositionPromptClosure(profiles, focuses, registry, files); err != nil {
		t.Fatal(err)
	}
	mapped, err := compositionManagedPrompts(registry)
	if err != nil {
		t.Fatal(err)
	}
	if mapped.Prompts[len(mapped.Prompts)-1].PromptID != "empty-unreferenced-fixture" {
		t.Fatal("inactive empty identity was not mapped")
	}
	// A registered but enabled empty prompt is a materially different condition.
	source["prompts/persona-instruction-v1.1.0.md"].Data = []byte{}
	files, err = snapshot(source)
	if err != nil {
		t.Fatal(err)
	}
	if err = compositionPromptClosure(profiles, focuses, registry, files); err == nil || !strings.Contains(err.Error(), "enabled prompt persona-instruction is empty") {
		t.Fatalf("enabled empty prompt admitted: %v", err)
	}
}

func productRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func outputBytes(t *testing.T, files []File, name string) []byte {
	t.Helper()
	for _, file := range files {
		if file.Path == name {
			return file.Bytes
		}
	}
	t.Fatalf("output lacks %s", name)
	return nil
}

func loadMapFS(t *testing.T, root string) fstest.MapFS {
	t.Helper()
	out := fstest.MapFS{}
	err := filepath.WalkDir(root, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		relative, err := filepath.Rel(root, name)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		out[filepath.ToSlash(relative)] = &fstest.MapFile{Data: data, Mode: 0o644}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func cloneMapFS(source fstest.MapFS) fstest.MapFS {
	out := fstest.MapFS{}
	for name, entry := range source {
		copy := *entry
		copy.Data = append([]byte{}, entry.Data...)
		out[name] = &copy
	}
	return out
}

func baselineForFS(t *testing.T, source fstest.MapFS, original []byte) []byte {
	t.Helper()
	baseline, err := DecodeBaseline(original)
	if err != nil {
		t.Fatal(err)
	}
	baseline.Files = baseline.Files[:0]
	for name, entry := range source {
		digest := sha256.Sum256(entry.Data)
		baseline.Files = append(baseline.Files, BaselineFile{Path: name, SHA256: fmt.Sprintf("%x", digest)})
	}
	slices.SortFunc(baseline.Files, func(left, right BaselineFile) int { return strings.Compare(left.Path, right.Path) })
	data, err := json.MarshalIndent(baseline, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return data
}
