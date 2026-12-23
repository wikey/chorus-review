package configassets

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"reflect"
	"strings"

	"github.com/wikey/chorus-review/internal/catalog"
	"go.yaml.in/yaml/v3"
)

// The canonical source is a closed delta from the pinned predecessor.
// Compare retained files against that baseline, and enumerate every new path
// independently of the generated outputs. Caller-owned tests fix the exact
// expected bytes and semantics of both output trees.
func generateCompositionV3(source fs.FS, baselineBytes []byte) (Trees, error) {
	if digest(baselineBytes) != expectedBaselineSHA256 {
		return Trees{}, errors.New("canonical predecessor baseline digest changed")
	}
	baseline, err := DecodeBaseline(baselineBytes)
	if err != nil {
		return Trees{}, err
	}
	files, err := snapshot(source)
	if err != nil {
		return Trees{}, err
	}
	if err = validateCompositionSource(files, baseline); err != nil {
		return Trees{}, err
	}
	profiles, err := catalog.DecodeProfileCatalogV4(files["profiles.yaml"], catalog.SemanticSourceUser)
	if err != nil {
		return Trees{}, fmt.Errorf("canonical profiles.yaml: %w", err)
	}
	focuses, err := catalog.DecodeFocusCatalogV2(files["focuses.yaml"], catalog.SemanticSourceUser)
	if err != nil {
		return Trees{}, fmt.Errorf("canonical focuses.yaml: %w", err)
	}
	prompts, err := catalog.DecodePromptCatalogV2(files["prompts.yaml"], catalog.SemanticSourceUser)
	if err != nil {
		return Trees{}, fmt.Errorf("canonical prompts.yaml: %w", err)
	}
	if err = compositionPromptClosure(profiles, focuses, prompts, files); err != nil {
		return Trees{}, err
	}
	managedProfiles, err := compositionManagedProfiles(profiles, prompts)
	if err != nil {
		return Trees{}, err
	}
	managedFocuses, err := compositionManagedFocuses(focuses, prompts)
	if err != nil {
		return Trees{}, err
	}
	managedPrompts, err := compositionManagedPrompts(prompts)
	if err != nil {
		return Trees{}, err
	}
	editable, err := compositionFiles(profiles, focuses, prompts, files, false)
	if err != nil {
		return Trees{}, err
	}
	managed, err := compositionFiles(managedProfiles, managedFocuses, managedPrompts, files, true)
	if err != nil {
		return Trees{}, err
	}
	if err = compositionValidateOutput(editable, catalog.SemanticSourceUser, profiles, focuses, prompts); err != nil {
		return Trees{}, fmt.Errorf("editable output: %w", err)
	}
	if err = compositionValidateOutput(managed, catalog.SemanticSourceManagedFixture, managedProfiles, managedFocuses, managedPrompts); err != nil {
		return Trees{}, fmt.Errorf("managed output: %w", err)
	}
	if err = compositionPromptClosure(managedProfiles, managedFocuses, managedPrompts, compositionFileMap(managed)); err != nil {
		return Trees{}, err
	}
	editable = append(editable, File{Path: "config-template.yaml", Bytes: []byte("configuration_version: 1\nprofiles_catalog: profiles.yaml\nfocuses_catalog: focuses.yaml\nprompts_catalog: prompts.yaml\ntarget_catalog: target-catalog.yaml\nstorage_root: /absolute/path/to/chorus-review-runs\n")}, File{Path: "target-catalog.yaml", Bytes: []byte("catalog_version: 4\nclients: []\naliases: []\n")})
	editable, err = orderedFiles(editable)
	if err != nil {
		return Trees{}, err
	}
	return Trees{Editable: editable, Managed: managed}, nil
}

// Canonical source bytes are fixed independently of generated output by the
// test oracle. Problem displays and Options prompts use the same existing kinds.
var compositionDeltaSHA256 = map[string]string{
	"prompts/framing-question-generation-v1.md":        "9749839b6982e50fb60428aa222fc7dff90be0332dbfaa54ac9a907f7e6afa18",
	"prompts/framing-semantic-questions-display-v1.md": "75c3fac41225661f0b48205fca6c78945cbe8df3f35d9640252eae15e415a96a",
	"prompts/framing-problem-counsel-v1.md":            "d3ff5cccbb834f98213791884a550c700377f632f9258d0745b9349cd2e6cf10",
	"profiles.yaml":                                    "211e357090395651d8498e3cc39bb1b15f30e6206625b727ddf20ebec6a798b0",
	"focuses.yaml":                                     "147ec48057da6da2b92200e1a20793a8b2e332102489b80bb1293aca581310ee",
	"prompts.yaml":                                     "75b8914f3a471c016f371f9f43959da1c08bc75a28858a76491b027ea2d0ea9c",
	"prompts/review-control-display-v2.0.0.md":         "d5b92709fb7b668fe9138ff011793f637fc853743ea4dd841345f9c4c7954683",
	"prompts/framing-input-display-v3.md":              "e6ecea8c56ba8b3a281c08989fb9044486f69fd930e8efc93d4d1b42c2d42769",
	"prompts/option-choice-display-v3.md":              "ff848193a3f48eff1aa23819af8172dbd0f98753045f946af66fce73f5e9cb5b",
	"prompts/implementation-report-display-v3.md":      "f1309d683dcf3a664e07b93a2337126d257a7e4316f3013beb43fa8a5f2610ed",
	"prompts/design-revision-report-display-v1.md":     "1f9a7e7359f09d4591c36d94367bafa04150da0ed7a295fb417f6b3c88fec7f9",
	"prompts/raw-finding-ballot-v3.md":                 "9a39cb72c03bf40967eecfaaae24e3766e38708e96af1e02f4e2d9809747c7fa",
	"prompts/options-generation-general-v3.md":         "45e6ec580626ab728e496f0aa273461189309c45e31a2962d475ff78d3bc3722",
	"prompts/options-generation-assigned-v3.md":        "97865c2fb8c3accfe4213d3e5a08033cbc6df98c1f01f3df20dfeeaa08a71561",
	"prompts/options-evaluation-v3.md":                 "de2063493c805f34075789c2a4a68d4efd907853c84fcfcdd247eed73116c284",
	"prompts/problem-options-input-display-v1.md":      "ebd5c2a34237b21f4e01b0c734c7f90da7882033371924fa1e95a0aee0cd75ef",
	"prompts/problem-portfolio-display-v1.md":          "2a009ad2e1664243ac770ad75f4a2bc62b5349061fadc8e2e9d451be3d49ea0d",
}

func validateCompositionSource(files map[string][]byte, baseline Baseline) error {
	expected := map[string]bool{"profiles.yaml": true, "focuses.yaml": true, "prompts.yaml": true}
	for _, item := range baseline.Files {
		expected[item.Path] = true
		if _, changed := compositionDeltaSHA256[item.Path]; changed {
			continue
		}
		if digest(files[item.Path]) != item.SHA256 {
			return driftError(item.Path, item.SHA256, digest(files[item.Path]))
		}
	}
	for name, want := range compositionDeltaSHA256 {
		expected[name] = true
		if data, ok := files[name]; !ok {
			return driftError(name, want, "missing")
		} else if actual := digest(data); actual != want {
			return driftError(name, want, actual)
		}
	}
	for name := range expected {
		if _, ok := files[name]; !ok {
			return driftError(name, "present", "missing")
		}
	}
	for name := range files {
		if !expected[name] {
			return driftError(name, "absent", digest(files[name]))
		}
	}
	return nil
}
func compositionPromptClosure(profiles catalog.ProfileCatalogV4, focuses catalog.FocusCatalogV2, prompts catalog.PromptCatalogV2, files map[string][]byte) error {
	registry := map[string]string{}
	listed := map[string]bool{}
	for _, entry := range prompts.Prompts {
		file := entry.File
		if strings.HasPrefix(file, "prompts/managed-fixture/") {
			file = "prompts/" + path.Base(file)
		}
		if _, ok := files[file]; !ok {
			return fmt.Errorf("prompt %s has no source file %s", entry.PromptID, entry.File)
		}
		if listed[file] {
			return fmt.Errorf("duplicate prompt path %s", file)
		}
		listed[file] = true
		registry[entry.PromptID] = file
	}
	for name := range files {
		if strings.HasPrefix(name, "prompts/") && !listed[name] {
			return fmt.Errorf("unregistered prompt file %s", name)
		}
	}
	for _, profile := range profiles.Profiles {
		if err := catalog.ValidateReportDisplayReferences(profile, focuses, prompts); err != nil {
			return fmt.Errorf("profile %s: %w", profile.ProfileID, err)
		}
		for _, focus := range focuses.Focuses {
			bindings, err := catalog.EnabledPromptBindingsV3(profile, focus)
			if err != nil {
				return err
			}
			for _, binding := range bindings {
				file := registry[binding.PromptID]
				if file == "" {
					return fmt.Errorf("enabled prompt %s missing from registry", binding.PromptID)
				}
				if len(files[file]) == 0 {
					return fmt.Errorf("enabled prompt %s is empty", binding.PromptID)
				}
			}
		}
	}
	return nil
}
func compositionPromptMap(prompts catalog.PromptCatalogV2) (map[string]string, error) {
	mapped := map[string]string{}
	inverse := map[string]bool{}
	for _, entry := range prompts.Prompts {
		if strings.HasSuffix(entry.PromptID, "-fixture") {
			return nil, fmt.Errorf("canonical prompt %s is already fixture-suffixed", entry.PromptID)
		}
		id := entry.PromptID + "-fixture"
		if inverse[id] {
			return nil, fmt.Errorf("fixture prompt collision %s", id)
		}
		inverse[id] = true
		mapped[entry.PromptID] = id
	}
	return mapped, nil
}
func compositionManagedProfiles(profiles catalog.ProfileCatalogV4, prompts catalog.PromptCatalogV2) (catalog.ProfileCatalogV4, error) {
	mapping, err := compositionPromptMap(prompts)
	if err != nil {
		return catalog.ProfileCatalogV4{}, err
	}
	out, err := compositionClone(profiles)
	if err != nil {
		return out, err
	}
	for i := range out.Profiles {
		profile := &out.Profiles[i]
		if strings.HasSuffix(profile.ProfileID, "-fixture") {
			return catalog.ProfileCatalogV4{}, fmt.Errorf("canonical profile already fixture-suffixed: %s", profile.ProfileID)
		}
		profile.ProfileID += "-fixture"
		refs := &profile.PromptRefs
		report := refs.ImplementationDispositionDisplay
		refs.ImplementationDispositionDisplay = nil
		// Re-encode only present ID-only prompt refs. This covers optional and
		// inactive identities without naming private catalog field types here.
		raw, e := json.Marshal(refs)
		if e != nil {
			return catalog.ProfileCatalogV4{}, e
		}
		var values map[string]map[string]string
		if e = json.Unmarshal(raw, &values); e != nil {
			return catalog.ProfileCatalogV4{}, e
		}
		for kind, value := range values {
			if value == nil {
				continue
			}
			original := value["prompt_id"]
			next := mapping[original]
			if next == "" {
				return catalog.ProfileCatalogV4{}, fmt.Errorf("profile %s %s unmapped prompt %s", profile.ProfileID, kind, original)
			}
			value["prompt_id"] = next
		}
		translated, e := json.Marshal(values)
		if e != nil {
			return catalog.ProfileCatalogV4{}, e
		}
		if e = json.Unmarshal(translated, refs); e != nil {
			return catalog.ProfileCatalogV4{}, e
		}
		if report != nil {
			if next := mapping[report.PromptID]; next == "" {
				return catalog.ProfileCatalogV4{}, fmt.Errorf("profile %s unmapped default report prompt %s", profile.ProfileID, report.PromptID)
			} else {
				report.PromptID = next
			}
			overrides := maps.Clone(report.ByFocus)
			clear(report.ByFocus)
			for focusID, override := range overrides {
				next := mapping[override.PromptID]
				if next == "" {
					return catalog.ProfileCatalogV4{}, fmt.Errorf("profile %s unmapped report prompt %s", profile.ProfileID, override.PromptID)
				}
				override.PromptID = next
				report.ByFocus[focusID+"-fixture"] = override
			}
			refs.ImplementationDispositionDisplay = report
		}
	}
	return out, nil
}
func compositionManagedFocuses(focuses catalog.FocusCatalogV2, prompts catalog.PromptCatalogV2) (catalog.FocusCatalogV2, error) {
	mapping, err := compositionPromptMap(prompts)
	if err != nil {
		return catalog.FocusCatalogV2{}, err
	}
	out, err := compositionClone(focuses)
	if err != nil {
		return out, err
	}
	for i := range out.Focuses {
		focus := &out.Focuses[i]
		if strings.HasSuffix(focus.FocusID, "-fixture") {
			return catalog.FocusCatalogV2{}, fmt.Errorf("canonical focus already fixture-suffixed: %s", focus.FocusID)
		}
		focus.FocusID += "-fixture"
		next := mapping[focus.ReviewPromptRef.PromptID]
		if next == "" {
			return catalog.FocusCatalogV2{}, errors.New("focus prompt identity is unmapped")
		}
		focus.ReviewPromptRef.PromptID = next
	}
	return out, nil
}
func compositionManagedPrompts(prompts catalog.PromptCatalogV2) (catalog.PromptCatalogV2, error) {
	mapping, err := compositionPromptMap(prompts)
	if err != nil {
		return catalog.PromptCatalogV2{}, err
	}
	out, err := compositionClone(prompts)
	if err != nil {
		return out, err
	}
	for i := range out.Prompts {
		prompt := &out.Prompts[i]
		relative, ok := strings.CutPrefix(prompt.File, "prompts/")
		if !ok || relative == "" {
			return catalog.PromptCatalogV2{}, fmt.Errorf("invalid canonical prompt path %s", prompt.File)
		}
		id := mapping[prompt.PromptID]
		if id == "" {
			return catalog.PromptCatalogV2{}, errors.New("unmapped prompt identity")
		}
		prompt.PromptID = id
		prompt.File = "prompts/managed-fixture/" + relative
	}
	return out, nil
}
func compositionFiles(profiles catalog.ProfileCatalogV4, focuses catalog.FocusCatalogV2, prompts catalog.PromptCatalogV2, source map[string][]byte, managed bool) ([]File, error) {
	profilesData, err := yaml.Marshal(struct {
		CatalogVersion int                 `yaml:"catalog_version"`
		Profiles       []catalog.ProfileV3 `yaml:"profiles"`
	}{profiles.CatalogVersion, profiles.Profiles})
	if err != nil {
		return nil, err
	}
	focusesData, err := yaml.Marshal(focuses)
	if err != nil {
		return nil, err
	}
	promptsData, err := yaml.Marshal(prompts)
	if err != nil {
		return nil, err
	}
	out := []File{{Path: "profiles.yaml", Bytes: profilesData}, {Path: "focuses.yaml", Bytes: focusesData}, {Path: "prompts.yaml", Bytes: promptsData}}
	for _, entry := range prompts.Prompts {
		relative := strings.TrimPrefix(entry.File, "prompts/")
		outputPath := entry.File
		if managed {
			outputPath = "prompts/" + path.Base(relative)
		}
		data, ok := source["prompts/"+path.Base(relative)]
		if !ok {
			return nil, fmt.Errorf("missing prompt bytes for %s", entry.PromptID)
		}
		out = append(out, File{Path: outputPath, Bytes: append([]byte{}, data...)})
	}
	return orderedFiles(out)
}
func compositionValidateOutput(files []File, source catalog.SemanticSourceClass, wantProfiles catalog.ProfileCatalogV4, wantFocuses catalog.FocusCatalogV2, wantPrompts catalog.PromptCatalogV2) error {
	profiles, e := catalog.DecodeProfileCatalogV4(fileBytes(files, "profiles.yaml"), source)
	if e != nil {
		return e
	}
	focuses, e := catalog.DecodeFocusCatalogV2(fileBytes(files, "focuses.yaml"), source)
	if e != nil {
		return e
	}
	prompts, e := catalog.DecodePromptCatalogV2(fileBytes(files, "prompts.yaml"), source)
	if e != nil {
		return e
	}
	if !reflect.DeepEqual(profiles, wantProfiles) || !reflect.DeepEqual(focuses, wantFocuses) || !reflect.DeepEqual(prompts, wantPrompts) {
		return errors.New("generated catalogs changed decoded values")
	}
	return nil
}
func compositionFileMap(files []File) map[string][]byte {
	out := map[string][]byte{}
	for _, file := range files {
		out[file.Path] = file.Bytes
	}
	return out
}
func compositionClone[T any](value T) (T, error) {
	var clone T
	data, err := json.Marshal(value)
	if err == nil {
		err = json.Unmarshal(data, &clone)
	}
	return clone, err
}
