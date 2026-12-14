package inference

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPreparedNativeRecipeGate057(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	client := filepath.Join(root, "controlled-client")
	body := []byte("#!/bin/sh\nexit 89\n")
	if err := os.WriteFile(client, body, 0700); err != nil {
		t.Fatal(err)
	}
	profile := LaunchProfile{ClientRef: "controlled", ClientExecutablePath: client, WiringKind: WiringMCPStdio,
		SubmissionWiring: map[string]any{"argv": []any{placeholderClientExecutable, "fixture", "@" + placeholderPromptFile}},
	}
	platform := nativeRecipePlatform{OS: "darwin", Arch: "arm64", Build: "fixture-controlled"}
	wiring, err := json.Marshal(profile.SubmissionWiring)
	if err != nil {
		t.Fatal(err)
	}
	definition := nativeRecipeDefinition{id: "controlled-exact-recipe", facts: nativeRecipeFacts{
		platform: platform, executable: nativeRecipeFile{client, digestHex(body)}, runtime: []nativeRecipeFile{}, config: []nativeRecipeFile{}, helpers: []nativeRecipeFile{},
		arguments: []string{client, "fixture", "@" + placeholderPromptFile}, environment: []string{"LC_ALL=C"}, wiring: profile.WiringKind + ":" + digestHex(wiring),
	}}
	observations, launches := 0, 0
	plan := nativeRecipePreparation{selected: nativeRecipeInputs{Platform: platform, Runtime: []string{}, Config: []string{}, Helpers: []string{}, Environment: []string{"LC_ALL=C"}}, known: definition,
		observe: func(path string) (ObservedIdentity, error) { observations++; return ObserveIdentity(path) },
	}
	attempt, err := runAttemptV2WithNative(t.Context(), AttemptSpec{
		Profile: profile, ServerBinary: client, AttemptRoot: filepath.Join(root, "attempts"), SchemaBytes: []byte(`{"type":"object"}`), nativeRecipe: &plan,
	}, PrepareAttempt, func(context.Context, []string, string, Limits, []byte, int, int, string, string) (nativeLaunchResult, error) {
		launches++
		return nativeLaunchResult{}, errors.New("unexpected external launch")
	})
	if err != nil || attempt.RecipeAssessment == nil || *attempt.RecipeAssessment != (LaunchAssessment{RecipeID: definition.id, Support: LaunchSupportScoped}) || observations != 1 || launches != 0 || attempt.Attempt.Nonce == "" || attempt.Outcome != OutcomeLaunchRefused {
		t.Fatalf("prepare must produce one exact assessment without executable authority: %+v observations=%d launches=%d err=%v", attempt.RecipeAssessment, observations, launches, err)
	}
	if attempt.RenderedArgv[2] != "@"+filepath.Join(attempt.Attempt.ClientWorkDir, promptFileName) || definition.facts.arguments[2] != "@"+placeholderPromptFile {
		t.Fatal("prepared argument did not expand exactly or rewrote its expected template")
	}
	plan.known.facts.arguments = []string{client, "fixture", placeholderPromptFile}
	changed, err := runAttemptV2WithNative(t.Context(), AttemptSpec{
		Profile: profile, ServerBinary: client, AttemptRoot: filepath.Join(root, "attempts"), SchemaBytes: []byte(`{"type":"object"}`), nativeRecipe: &plan,
	}, PrepareAttempt, func(context.Context, []string, string, Limits, []byte, int, int, string, string) (nativeLaunchResult, error) {
		launches++
		return nativeLaunchResult{}, errors.New("unexpected external launch")
	})
	if err != nil || changed.RecipeAssessment == nil || *changed.RecipeAssessment != (LaunchAssessment{Support: LaunchSupportUnassessed, Facet: "arguments"}) || observations != 2 || launches != 0 {
		t.Fatalf("changed argument role was not refused: %+v observations=%d launches=%d err=%v", changed.RecipeAssessment, observations, launches, err)
	}
}

func TestNativeLaunchAssessment057(t *testing.T) {
	digest := func(c string) string { return "sha256:" + strings.Repeat(c, 64) }
	platform := nativeRecipePlatform{OS: "darwin", Arch: "arm64", Build: "26B131"}
	exe := nativeRecipeFile{Path: "/private/recipe/client", SHA256: digest("a")}
	setting := nativeRecipeFile{Path: "/private/recipe/config", SHA256: digest("b")}
	inputs := nativeRecipeInputs{
		Platform: platform, Executable: exe.Path, Runtime: []string{exe.Path}, Config: []string{setting.Path}, Helpers: []string{exe.Path},
		Arguments: []string{"controlled", "$PROMPT"}, Environment: []string{"LANG=C"}, Wiring: "mcp_stdio:controlled",
	}
	known := nativeRecipeDefinition{id: "known-controlled-fixture", facts: nativeRecipeFacts{
		platform: platform, executable: exe, runtime: []nativeRecipeFile{exe}, config: []nativeRecipeFile{setting}, helpers: []nativeRecipeFile{exe},
		arguments: []string{"controlled", "$PROMPT"}, environment: []string{"LANG=C"}, wiring: "mcp_stdio:controlled",
	}}
	calls := map[string]int{}
	observe := func(path string) (ObservedIdentity, error) {
		calls[path]++
		for _, f := range []nativeRecipeFile{exe, setting} {
			if f.Path == path {
				return ObservedIdentity{RegisteredPath: path, Realpath: f.Path, ExecutableSHA256: f.SHA256, FileIdentity: FileIdentity{Kind: "regular"}}, nil
			}
		}
		return ObservedIdentity{}, errors.New("unavailable recipe file")
	}
	actual, id := observeNativeRecipe(inputs, observe)
	if id.RegisteredPath != exe.Path || id.ExecutableSHA256 != exe.SHA256 || calls[exe.Path] != 1 || calls[setting.Path] != 1 || len(calls) != 2 {
		t.Fatalf("one observation per unique resource not established: id=%+v calls=%v", id, calls)
	}
	admitted := compareNativeRecipe(actual, known)
	if admitted != (LaunchAssessment{RecipeID: known.id, Support: LaunchSupportScoped}) {
		t.Fatalf("expected assessed scoped fixture: %+v", admitted)
	}
	changed := nativeRecipeFile{Path: "/private/recipe/different", SHA256: digest("c")}
	for _, tc := range []struct {
		facet  string
		mutate func(*nativeRecipeFacts)
	}{
		{"platform", func(f *nativeRecipeFacts) { f.platform.Build = "different" }},
		{"executable", func(f *nativeRecipeFacts) { f.executable = changed }},
		{"runtime", func(f *nativeRecipeFacts) { f.runtime = []nativeRecipeFile{changed} }},
		{"arguments", func(f *nativeRecipeFacts) { f.arguments = []string{"untrusted-argument"} }},
		{"environment", func(f *nativeRecipeFacts) { f.environment = []string{"SECRET=should-not-be-retained"} }},
		{"configuration", func(f *nativeRecipeFacts) { f.config = []nativeRecipeFile{changed} }},
		{"wiring", func(f *nativeRecipeFacts) { f.wiring = "changed-wiring" }},
		{"helpers", func(f *nativeRecipeFacts) { f.helpers = []nativeRecipeFile{changed} }},
	} {
		t.Run(tc.facet, func(t *testing.T) {
			local := actual
			tc.mutate(&local)
			got := compareNativeRecipe(local, known)
			if got != (LaunchAssessment{Support: LaunchSupportUnassessed, Facet: tc.facet}) {
				t.Fatalf("changed controlled input upgraded support: %+v", got)
			}
			b, err := json.Marshal(got)
			if err != nil || strings.Contains(string(b), "should-not-be-retained") || strings.Contains(string(b), changed.Path) {
				t.Fatalf("drift output contains unrelated values: %s %v", b, err)
			}
		})
	}
	if admitted.RecipeID != known.id || admitted.Support != LaunchSupportScoped || calls[exe.Path] != 1 || calls[setting.Path] != 1 {
		t.Fatal("the immutable assessment was changed or observed again")
	}
	actual.helpers = nil
	if got := compareNativeRecipe(actual, known); got != (LaunchAssessment{Support: LaunchSupportUnobserved, Facet: "helpers"}) {
		t.Fatalf("missing helper controls admitted: %+v", got)
	}
	inputs.Helpers = []string{}
	actual, _ = observeNativeRecipe(inputs, observe)
	known.facts.helpers = []nativeRecipeFile{}
	if got := compareNativeRecipe(actual, known); got.Support != LaunchSupportScoped {
		t.Fatalf("known absence was treated as missing helper observation: %+v", got)
	}
	inputs.Config = []string{"/private/recipe/missing"}
	actual, _ = observeNativeRecipe(inputs, observe)
	if got := compareNativeRecipe(actual, known); got != (LaunchAssessment{Support: LaunchSupportUnobserved, Facet: "configuration"}) {
		t.Fatalf("missing config bytes admitted: %+v", got)
	}
}
