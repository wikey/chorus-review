package run

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/buildinfo"
	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/inference"
	"go.yaml.in/yaml/v3"
)

func runFixtureConfigRoot(home string) string {
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "Application Support", "chorus-review")
	}
	return filepath.Join(home, "chorus-review")
}

func setRunFixtureConfigHome(t *testing.T, home string) {
	t.Helper()
	if runtime.GOOS == "darwin" {
		t.Setenv("HOME", home)
	} else {
		t.Setenv("XDG_CONFIG_HOME", home)
	}
}

type currentReviewFixture struct {
	Input      SingInput
	InputPaths []string
}

// newCurrentReviewFixture writes current user inputs from Review test intent.
// Public preparation, not the fixture, creates the captured configuration and
// session binding. Older Framing/Options execution is not translated here.
func newCurrentReviewFixture(t *testing.T, storageRoot string, selected catalog.Prepared) currentReviewFixture {
	t.Helper()
	if selected.Profile.FramingChorus != nil || selected.Profile.OptionsChorus != nil || selected.Deliberation != nil {
		t.Fatal("current Review fixture requires explicit Review-only intent")
	}
	if len(selected.Roles) == 0 || selected.ProfileID == "" || selected.FocusID == "" {
		t.Fatal("current Review fixture lacks selected role/profile/focus intent")
	}
	root := t.TempDir()
	source := productTestPath(t, ".")
	command := exec.Command("git", "rev-parse", "HEAD")
	command.Dir = source
	raw, err := command.Output()
	if err != nil {
		t.Fatal(err)
	}
	release := buildinfo.Identity{Version: "v0.0.0-spec047-review-process", Commit: strings.TrimSpace(string(raw)), OperatingSystem: runtime.GOOS, Architecture: runtime.GOARCH}
	binary := filepath.Join(root, "candidate")
	command = exec.Command("go", "build", "-p=1", "-buildvcs=false", "-trimpath", "-ldflags", fmt.Sprintf("-X github.com/wikey/chorus-review/internal/buildinfo.version=%s -X github.com/wikey/chorus-review/internal/buildinfo.commit=%s", release.Version, release.Commit), "-o", binary, "./cmd/chorus-review")
	command.Dir = source
	if output, err := buildRunTestExecutable(t, command, binary); err != nil {
		t.Fatalf("build current fixture CLI: %v %s", err, output)
	}
	installed := stageParallelProcessBundle(t, root, source, binary, release)
	inputRoot := filepath.Join(filepath.Dir(storageRoot), "input")
	if err := os.MkdirAll(inputRoot, 0700); err != nil {
		t.Fatal(err)
	}
	configHome, err := os.MkdirTemp(inputRoot, "current-config-")
	if err != nil {
		t.Fatal(err)
	}
	configRoot := runFixtureConfigRoot(configHome)
	result := currentReviewFixture{}
	write := func(name string, data []byte) string {
		t.Helper()
		path := filepath.Join(configRoot, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		result.InputPaths = append(result.InputPaths, path)
		return path
	}
	writeYAML := func(name string, value any) string {
		t.Helper()
		data, err := yaml.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		return write(name, data)
	}
	clients := []inference.LaunchProfile{}
	clientProfiles := map[string]inference.LaunchProfile{}
	aliases := []catalog.AliasRealization{}
	seenAliases := map[string]catalog.TargetRealization{}
	addTarget := func(alias string, target catalog.ResolvedTarget) {
		t.Helper()
		if alias == "" || target.ClientRef == "" {
			t.Fatal("current fixture target lacks its declared alias/client")
		}
		if previous, ok := clientProfiles[target.ClientRef]; ok {
			if !reflect.DeepEqual(previous, target.Client) {
				t.Fatalf("conflicting fixture client %s", target.ClientRef)
			}
		} else {
			clientProfiles[target.ClientRef] = target.Client
			clients = append(clients, target.Client)
		}
		value := catalog.TargetRealization{ClientRef: target.ClientRef, Provider: target.Provider, Model: target.Model, API: target.API, ModelOptions: target.ModelOptions, SupportedProjectionRefs: append([]string(nil), target.SupportedProjectionRefs...), DispatchOptions: target.Dispatch}
		if len(value.SupportedProjectionRefs) == 0 {
			value.SupportedProjectionRefs = fixtureProjectionRefs()
		}
		if previous, ok := seenAliases[alias]; ok {
			if !reflect.DeepEqual(previous, value) {
				t.Fatalf("conflicting fixture alias %s", alias)
			}
			return
		}
		seenAliases[alias] = value
		aliases = append(aliases, catalog.AliasRealization{Alias: alias, Realization: value})
	}
	roles := []map[string]any{}
	for _, role := range selected.Roles {
		if len(role.Role.OrderedTargetAliases) != len(role.Targets) {
			t.Fatalf("fixture role %s lacks an explicit ordered target chain", role.Role.RoleID)
		}
		for index, target := range role.Targets {
			addTarget(role.Role.OrderedTargetAliases[index], target)
		}
		roles = append(roles, map[string]any{"role_id": role.Role.RoleID, "instruction": role.Role.Instruction, "ordered_inference_targets": append([]string(nil), role.Role.OrderedTargetAliases...)})
	}
	for _, target := range selected.CapturedTargets {
		addTarget(target.TargetRef, target)
	}
	promptRef := func(id string) map[string]string { return map[string]string{"prompt_id": id} }
	profile := map[string]any{
		"profile_id":    selected.ProfileID,
		"plan_support":  map[string]any{"goal_contract": selected.Profile.PlanSupport.GoalContract, "project_guidance": selected.Profile.PlanSupport.ProjectGuidance},
		"review_chorus": map[string]any{"roles": roles, "required_roles": selected.Profile.ReviewChorus.RequiredRoles, "min_successful_roles": selected.Profile.ReviewChorus.MinSuccessfulRoles, "automatic_fallback_tolerance": selected.Profile.ReviewChorus.AutomaticFallbackTolerance, "max_parallel_calls": selected.Profile.ReviewChorus.MaxParallelCalls},
		"prompt_refs":   map[string]any{"persona": promptRef("fixture-persona"), "review": promptRef("fixture-review"), "review_control_display": promptRef("fixture-review-control")},
	}
	writeYAML("profiles.yaml", map[string]any{"catalog_version": 4, "profiles": []any{profile}})
	focus := map[string]any{"focus_id": selected.FocusID, "version": selected.Focus.Version, "review_prompt_ref": promptRef("fixture-focus"), "required_artifact_roles": append([]string{}, selected.Focus.RequiredArtifactRoles...), "optional_artifact_roles": append([]string{}, selected.Focus.OptionalArtifactRoles...)}
	writeYAML("focuses.yaml", map[string]any{"catalog_version": 2, "focuses": []any{focus}})
	promptEntries := []map[string]string{}
	for _, prompt := range []struct {
		id   string
		body []byte
	}{{"fixture-persona", selected.PersonaPrompt}, {"fixture-review", selected.ReviewPrompt}, {"fixture-focus", selected.FocusPrompt}, {"fixture-review-control", selected.Contracts.ResolutionDisplay}} {
		if len(bytes.TrimSpace(prompt.body)) == 0 {
			t.Fatalf("current fixture prompt %s has no selected bytes", prompt.id)
		}
		name := "prompts/" + prompt.id + ".md"
		write(name, prompt.body)
		promptEntries = append(promptEntries, map[string]string{"prompt_id": prompt.id, "file": name})
	}
	writeYAML("prompts.yaml", map[string]any{"prompt_catalog_version": 2, "prompts": promptEntries})
	writeYAML("target-catalog.yaml", catalog.TargetCatalog{CatalogVersion: 4, Clients: clients, Aliases: aliases})
	// The staged root configuration retains any explicit test-owned fields
	// (currently goal_adapters registrations) while the fixture owns the
	// standard catalog wiring.
	rootConfiguration := selected.RootConfiguration
	rootConfiguration.ConfigurationVersion = 1
	rootConfiguration.ProfilesCatalog = "profiles.yaml"
	rootConfiguration.FocusesCatalog = "focuses.yaml"
	rootConfiguration.PromptsCatalog = "prompts.yaml"
	rootConfiguration.TargetCatalog = "target-catalog.yaml"
	rootConfiguration.StorageRoot = storageRoot
	writeYAML("config.yaml", rootConfiguration)
	sources := []catalog.SourceItemV2{}
	for _, source := range selected.Sources {
		item := catalog.SourceItemV2{SourceRef: source.SourceRef, ArtifactRole: source.ArtifactRole}
		if source.SelectionKind == "blob" {
			item.BlobRef = source.PresentedBlobRef
		} else {
			item.File = source.ConfiguredPath
			result.InputPaths = append(result.InputPaths, source.ReadPath)
		}
		sources = append(sources, item)
	}
	reviewBundle := writeYAML("review-bundle.yaml", catalog.ReviewBundleV1{ReviewBundleVersion: 1, SourceBaseDir: selected.SourceBaseDir, Sources: sources, GoalContract: selected.GoalContract, ProjectGuidance: selected.ProjectGuidance})
	setRunFixtureConfigHome(t, configHome)
	result.Input = SingInput{ExecutablePath: installed, Selection: catalog.InitialSelection{ProfileID: selected.ProfileID, FocusID: selected.FocusID, ReviewBundlePath: reviewBundle}}
	return result
}
