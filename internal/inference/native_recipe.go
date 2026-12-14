package inference

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

type LaunchSupport string

const (
	LaunchSupportUnobserved LaunchSupport = "unobserved"
	LaunchSupportUnassessed LaunchSupport = "unassessed"
	LaunchSupportScoped     LaunchSupport = "assessed_scoped"
)

// LaunchAssessment is the bounded fact prepared for a single launch. A
// scoped assessment does not authorize launch or prove a process has stopped.
// It carries no raw arguments, configuration bytes or environment values.
type LaunchAssessment struct {
	RecipeID string        `json:"recipe_id,omitempty"`
	Support  LaunchSupport `json:"support"`
	Facet    string        `json:"facet,omitempty"`
}

// Valid checks the compact fact shape, not whether a launch is permitted.
func (a LaunchAssessment) Valid() bool {
	switch a.Support {
	case LaunchSupportScoped:
		if a.RecipeID == "" || len(a.RecipeID) > 160 || a.Facet != "" {
			return false
		}
		for _, r := range a.RecipeID {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.' || r == ':') {
				return false
			}
		}
		return true
	case LaunchSupportUnobserved, LaunchSupportUnassessed:
		if a.RecipeID != "" {
			return false
		}
		switch a.Facet {
		case "platform", "executable", "runtime", "arguments", "environment", "configuration", "wiring", "helpers", "definition":
			return true
		}
	}
	return false
}

type NativeRecipePlatform struct{ OS, Arch, Build string }
type NativeRecipeFile struct{ Path, SHA256 string }

// NativeRuntimeTree pins one relocatable package layout and its regular file
// content. Root is the exact code-selected installation directory.
type NativeRuntimeTree struct{ Root, ShapeSHA256, ContentsSHA256 string }

// NativeLocalConfiguration names code-selected local inputs. Only the exact
// Pi state slots are read for shape. They contribute no bytes to evidence.
type NativeLocalConfiguration struct {
	PrivateDirectories []string
	AbsentFiles        []string
	EmptyPiStateFiles  []string
	PiSubscriptionFile string
	UnmanagedClaude    bool
}

func (c NativeLocalConfiguration) required() bool {
	return len(c.PrivateDirectories) != 0 || len(c.AbsentFiles) != 0 || len(c.EmptyPiStateFiles) != 0 || c.PiSubscriptionFile != "" || c.UnmanagedClaude
}

type nativeRecipePlatform = NativeRecipePlatform
type nativeRecipeFile = NativeRecipeFile

// The caller supplies resources selected by the actual launch preparation.
// Do not discover configuration or environment entries from the machine.
// Explicit empty slices declare observed absence, not missing evidence.
type NativeRecipeInputs struct {
	Platform                 nativeRecipePlatform
	Executable               string
	Runtime, Config, Helpers []string
	RuntimeTreePath          string
	Arguments, Environment   []string
	Wiring                   string
}

type nativeRecipeInputs = NativeRecipeInputs

// NativeRecipe is an in-code pair of selected inputs and independently
// assessed expectations. It is not part of the target registration format.
type NativeRecipe struct {
	Selected NativeRecipeInputs
	// ProductHelpers binds the actual controller first and the Pi forwarder
	// second (for Pi wiring), before other Selected.Helpers. Helpers contains
	// the independently pinned files in that same order.
	ProductHelpers bool
	// CredentialChannel is an opaque launch handoff after effective recipe
	// assessment. It does not import environment values into Selected.
	CredentialChannel        NativeCredentialChannel
	LocalConfiguration       NativeLocalConfiguration
	ID                       string
	Platform                 NativeRecipePlatform
	Executable               NativeRecipeFile
	Runtime, Config, Helpers []NativeRecipeFile
	RuntimeTree              NativeRuntimeTree
	Arguments, Environment   []string
	Wiring                   string
}

// RunPreparedNativeAttemptV2 does not choose a recipe or a target. The
// controller supplies the exact independently admitted execution entry after
// one preparation and before private owner start release.
func RunPreparedNativeAttemptV2(ctx context.Context, spec AttemptSpec, recipe NativeRecipe, enter func(Attempt, LaunchAssessment) (NativeOwnerBinding, error)) (AttemptResultV2, error) {
	selected := recipe.Selected
	selected.Platform = nativeLaunchPlatform()
	spec.nativeRecipe = &nativeRecipePreparation{
		selected:       selected,
		productHelpers: recipe.ProductHelpers,
		credential:     recipe.CredentialChannel,
		local:          recipe.LocalConfiguration,
		known: nativeRecipeDefinition{id: recipe.ID, facts: nativeRecipeFacts{
			platform: recipe.Platform, executable: recipe.Executable, runtime: recipe.Runtime, config: recipe.Config,
			helpers: recipe.Helpers, runtimeTree: recipe.RuntimeTree, arguments: recipe.Arguments, environment: recipe.Environment, wiring: recipe.Wiring,
		}},
		enter: enter,
	}
	return RunAttemptV2(ctx, spec)
}

// NativeCatalogOwnerID binds an ordinary catalog launch to its private owner
// receipt. It names the dispatch protocol, not a verified client recipe.
const NativeCatalogOwnerID = "darwin-catalog-owner-v1"

func NativeCatalogOwnerAvailable() bool { return nativePreparedOwnerAvailable }

// NativeCatalogLaunchAssessment records the limit of the prelaunch check.
// An owner observation, if later admitted, is separate from this fact.
func NativeCatalogLaunchAssessment() LaunchAssessment {
	return LaunchAssessment{Support: LaunchSupportUnassessed, Facet: "configuration"}
}

// RunCatalogNativeAttemptV2 uses the captured launch profile and preserves the
// ordinary inherited client environment. Owner custody does not verify other
// client settings or prove that unobserved work is absent.
func RunCatalogNativeAttemptV2(ctx context.Context, spec AttemptSpec, enter func(Attempt, LaunchAssessment) (NativeOwnerBinding, error)) (AttemptResultV2, error) {
	spec.nativeRecipe = &nativeRecipePreparation{catalog: true, enter: enter}
	return RunAttemptV2(ctx, spec)
}

// Traces exist only during launch preparation. A disagreement becomes a
// facet, not a serialization or digest of the disagreeing private value.
type nativeRecipeFacts struct {
	platform                 nativeRecipePlatform
	executable               nativeRecipeFile
	runtime, config, helpers []nativeRecipeFile
	runtimeTree              NativeRuntimeTree
	arguments, environment   []string
	wiring                   string
}

// Definitions are exact audited tuples selected in owned route code. A
// launch profile's claims alone cannot define scoped support.
type nativeRecipeDefinition struct {
	id    string
	facts nativeRecipeFacts
}

// This plan exists only for an internally selected native preparation, never
// an operator-provided claim in a catalog or registration file.
type nativeRecipePreparation struct {
	catalog        bool
	selected       nativeRecipeInputs
	productHelpers bool
	credential     NativeCredentialChannel
	local          NativeLocalConfiguration
	known          nativeRecipeDefinition
	observe        func(string) (ObservedIdentity, error)
	enter          func(Attempt, LaunchAssessment) (NativeOwnerBinding, error)
}

func validNativeRecipeEnvironment(environment []string) bool {
	if environment == nil {
		return false
	}
	keys := make(map[string]bool, len(environment))
	for _, entry := range environment {
		key, _, ok := strings.Cut(entry, "=")
		if !ok || key == "" || keys[key] || !utf8.ValidString(entry) || strings.ContainsRune(entry, 0) {
			return false
		}
		keys[key] = true
	}
	return true
}

func prepareNativeLaunchAssessment(ctx context.Context, plan nativeRecipePreparation, profile LaunchProfile, argv []string) (LaunchAssessment, ObservedIdentity) {
	inputs := plan.selected
	inputs.Executable = profile.ClientExecutablePath
	inputs.Arguments = argv
	// If actual invocation begins with a separate launcher, include that
	// resolved resource along with the other known wrapper/runtime inputs.
	if len(argv) > 0 && argv[0] != inputs.Executable && inputs.Runtime != nil {
		inputs.Runtime = append([]string{argv[0]}, inputs.Runtime...)
	}
	if wiring, err := json.Marshal(profile.SubmissionWiring); err == nil && profile.WiringKind != "" {
		inputs.Wiring = profile.WiringKind + ":" + digestHex(wiring)
	} else {
		inputs.Wiring = ""
	}
	observe := plan.observe
	if observe == nil {
		observe = ObserveIdentity
	}
	facts, id := observeNativeRecipe(inputs, observe)
	var emptyTree NativeRuntimeTree
	if inputs.RuntimeTreePath != "" {
		if plan.known.facts.runtimeTree == emptyTree {
			return LaunchAssessment{Support: LaunchSupportUnassessed, Facet: "runtime"}, id
		}
		facts.runtimeTree = observeNativeRuntimeTree(ctx, inputs.RuntimeTreePath, plan.known.facts.runtimeTree)
	}
	assessment := compareNativeRecipe(facts, plan.known)
	if assessment.Support == LaunchSupportScoped && plan.local.required() {
		if support := observeNativeLocalConfiguration(plan.local); support != LaunchSupportScoped {
			return LaunchAssessment{Support: support, Facet: "configuration"}, id
		}
	}
	return assessment, id
}

func validNativeRecipeFile(f nativeRecipeFile) bool {
	if !filepath.IsAbs(f.Path) || filepath.Clean(f.Path) != f.Path {
		return false
	}
	digest, ok := strings.CutPrefix(f.SHA256, "sha256:")
	if !ok || len(digest) != 64 || strings.ToLower(digest) != digest {
		return false
	}
	_, err := hex.DecodeString(digest)
	return err == nil
}

func observeNativeRecipe(inputs nativeRecipeInputs, observe func(string) (ObservedIdentity, error)) (nativeRecipeFacts, ObservedIdentity) {
	memo := make(map[string]ObservedIdentity)
	file := func(path string) (nativeRecipeFile, ObservedIdentity) {
		if observe == nil || !filepath.IsAbs(path) || filepath.Clean(path) != path {
			return nativeRecipeFile{}, ObservedIdentity{}
		}
		if _, found := memo[path]; !found {
			id, err := observe(path)
			if err != nil || id.RegisteredPath != path || id.FileIdentity.Kind != "regular" {
				id = ObservedIdentity{}
			}
			memo[path] = id
		}
		id := memo[path]
		f := nativeRecipeFile{id.Realpath, id.ExecutableSHA256}
		if !validNativeRecipeFile(f) {
			return nativeRecipeFile{}, ObservedIdentity{}
		}
		return f, id
	}
	files := func(paths []string) []nativeRecipeFile {
		if paths == nil {
			return nil
		}
		out := make([]nativeRecipeFile, 0, len(paths))
		for _, path := range paths {
			f, _ := file(path)
			out = append(out, f)
		}
		return out
	}
	executable, id := file(inputs.Executable)
	return nativeRecipeFacts{
		platform: inputs.Platform, executable: executable, runtime: files(inputs.Runtime), config: files(inputs.Config), helpers: files(inputs.Helpers),
		arguments: slices.Clone(inputs.Arguments), environment: slices.Clone(inputs.Environment), wiring: inputs.Wiring,
	}, id
}

func compareNativeRecipe(actual nativeRecipeFacts, known nativeRecipeDefinition) LaunchAssessment {
	expected := known.facts
	var emptyTree NativeRuntimeTree
	treeDefined := expected.runtimeTree == emptyTree || (validNativeRecipeFile(nativeRecipeFile{expected.runtimeTree.Root, expected.runtimeTree.ShapeSHA256}) && validNativeRecipeFile(nativeRecipeFile{expected.runtimeTree.Root, expected.runtimeTree.ContentsSHA256}))
	platformPresent := func(p nativeRecipePlatform) bool { return p.OS != "" && p.Arch != "" && p.Build != "" }
	filesPresent := func(files []nativeRecipeFile) bool {
		if files == nil {
			return false
		}
		for _, file := range files {
			if !validNativeRecipeFile(file) {
				return false
			}
		}
		return true
	}
	for _, facet := range []struct {
		name                       string
		observed, defined, matches bool
	}{
		{"platform", platformPresent(actual.platform), platformPresent(expected.platform), actual.platform == expected.platform},
		{"executable", validNativeRecipeFile(actual.executable), validNativeRecipeFile(expected.executable), actual.executable == expected.executable},
		{"runtime", filesPresent(actual.runtime) && (expected.runtimeTree == emptyTree || actual.runtimeTree != emptyTree), filesPresent(expected.runtime) && treeDefined, slices.Equal(actual.runtime, expected.runtime) && actual.runtimeTree == expected.runtimeTree},
		{"arguments", actual.arguments != nil, expected.arguments != nil, slices.Equal(actual.arguments, expected.arguments)},
		{"environment", validNativeRecipeEnvironment(actual.environment), validNativeRecipeEnvironment(expected.environment), slices.Equal(actual.environment, expected.environment)},
		{"configuration", filesPresent(actual.config), filesPresent(expected.config), slices.Equal(actual.config, expected.config)},
		{"wiring", actual.wiring != "", expected.wiring != "", actual.wiring == expected.wiring},
		{"helpers", filesPresent(actual.helpers), filesPresent(expected.helpers), slices.Equal(actual.helpers, expected.helpers)},
	} {
		if !facet.observed {
			return LaunchAssessment{Support: LaunchSupportUnobserved, Facet: facet.name}
		}
		if !facet.defined || !facet.matches {
			return LaunchAssessment{Support: LaunchSupportUnassessed, Facet: facet.name}
		}
	}
	assessment := LaunchAssessment{RecipeID: known.id, Support: LaunchSupportScoped}
	if !assessment.Valid() {
		return LaunchAssessment{Support: LaunchSupportUnassessed, Facet: "definition"}
	}
	return assessment
}
