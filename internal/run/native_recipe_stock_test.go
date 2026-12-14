package run

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/buildinfo"
	"github.com/wikey/chorus-review/internal/bundle"
	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/store"
)

func TestStockNativeDefinition057(t *testing.T) {
	digest := strings.Repeat("a", 64)
	binding := BundleBindingV1{
		BindingSchema: BundleBindingArtifactV1, PhysicalRoot: "/private/product",
		ManifestRef:    store.ContentRef{BlobRef: "sha256:" + digest, ByteLength: 100},
		ManifestSHA256: digest, SourceLayoutSHA256: digest,
		Release: buildinfo.Identity{Version: "v0.0.0-057", Commit: strings.Repeat("b", 40), OperatingSystem: "darwin", Architecture: "arm64"},
		SelectedMembers: []bundle.Member{
			{Path: "bin/chorus-review", Kind: "binary", Mode: "0755", ByteLength: 100, SHA256: digest},
			{Path: "share/chorus-review/executors/pi-shim/extension.mjs", Kind: "extension", Mode: "0644", ByteLength: 100, SHA256: digest},
		},
	}
	for _, tc := range []struct {
		name, wiring, member string
		subscription         bool
	}{
		{"pi", inference.WiringPiExtension, pinnedPiNode, false},
		{"pi-subscription", inference.WiringPiExtension, pinnedPiNode, true},
		{"claude", inference.WiringMCPStdio, pinnedClaude, false},
		{"claude-subscription", inference.WiringMCPStdio, pinnedClaude, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			exe := filepath.Join("/private/staged-client", tc.member)
			origin := stockNativeProviderOrigin(tc.wiring)
			if tc.subscription {
				origin = ""
			}
			definition, settings, ok := stockNativeDefinitionWithAuthAt(tc.wiring, exe, origin, stockPiModel, tc.subscription)
			if !ok || !definition.recipe.CredentialChannel.ValidFor(tc.wiring) || definition.recipe.Executable.Path != exe || len(settings) == 0 {
				t.Fatal("stock vendor definition refused its exact declared layout")
			}
			for _, pin := range definition.recipe.Config {
				if pin.SHA256 != "sha256:"+nativeReviewHex(settings[pin.Path]) || !json.Valid(settings[pin.Path]) || strings.Contains(string(settings[pin.Path]), nativeReviewFixtureKey) {
					t.Fatal("expected settings pin did not come from the code-authored, credential-free input")
				}
			}
			profile := definition.target.profile
			want := definition.target
			wire, err := json.Marshal(catalog.TargetCatalog{CatalogVersion: 4, Clients: []inference.LaunchProfile{profile}, Aliases: []catalog.AliasRealization{{
				Alias: "native", Realization: catalog.TargetRealization{ClientRef: profile.ClientRef, Provider: want.provider, Model: want.model, API: want.api, SupportedProjectionRefs: []string{catalog.SuccessorReviewProjectionRef}},
			}}})
			if err != nil {
				t.Fatal(err)
			}
			decoded, err := catalog.DecodeTargetCatalogV4ForSource(wire, catalog.TargetCatalogSourceUser)
			if err != nil || len(decoded.Clients) != 1 || len(decoded.Aliases) != 1 {
				t.Fatalf("stock definition requires more than one ordinary registration: %v", err)
			}
			profile = decoded.Clients[0]
			sha, err := inference.ProfileDigest(profile)
			if err != nil {
				t.Fatal(err)
			}
			realization := decoded.Aliases[0].Realization
			target := catalog.ResolvedTarget{Client: profile, ClientRef: profile.ClientRef, ClientProfileSHA256: sha, WiringKind: tc.wiring, Provider: realization.Provider, Model: realization.Model, API: realization.API}
			if got := selectInstalledNativeDefinition(target, binding, []installedNativeDefinition{definition}); got == nil || got.ID != definition.recipe.ID {
				t.Fatal("captured registration did not match its own definition")
			}
			if tc.subscription && tc.wiring == inference.WiringMCPStdio {
				api, _, ok := stockNativeDefinitionAt(tc.wiring, exe, stockNativeProviderOrigin(tc.wiring))
				if !ok || api.recipe.ID == definition.recipe.ID || definition.recipe.CredentialChannel != inference.NativeCredentialClaudeSubscription || !definition.recipe.LocalConfiguration.UnmanagedClaude {
					t.Fatal("subscription did not remain a distinct restricted recipe")
				}
				wantArgs := slices.Delete(slices.Clone(api.recipe.Arguments), 1, 2)
				if !slices.Equal(definition.recipe.Arguments, wantArgs) || slices.Contains(definition.recipe.Arguments, "--bare") {
					t.Fatal("subscription altered startup controls other than removing bare mode")
				}
				for _, entry := range definition.recipe.Environment {
					name, _, _ := strings.Cut(entry, "=")
					switch name {
					case "CLAUDE_CODE_SIMPLE", "CLAUDE_CODE_OAUTH_TOKEN", "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_BASE_URL":
						t.Fatalf("unexpected environment input %q in the subscription assessment", name)
					}
				}
				if selectInstalledNativeDefinition(target, binding, []installedNativeDefinition{api}) != nil {
					t.Fatal("subscription registration selected the API-key recipe")
				}
				if _, _, ok := stockNativeDefinitionWithAuthAt(tc.wiring, exe, "http://127.0.0.1:18888", stockPiModel, true); ok {
					t.Fatal("subscription definition accepted a custom origin")
				}
				changed := target
				changed.Client.SubmissionWiring = map[string]any{"argv": api.target.profile.SubmissionWiring["argv"], "mcp_config": profile.SubmissionWiring["mcp_config"]}
				changed.ClientProfileSHA256, err = inference.ProfileDigest(changed.Client)
				if err != nil || selectInstalledNativeDefinition(changed, binding, []installedNativeDefinition{definition}) != nil {
					t.Fatal("API-key argv obtained subscription scope")
				}
			}
			if tc.subscription && tc.wiring == inference.WiringPiExtension {
				if definition.recipe.CredentialChannel != inference.NativeCredentialPiSubscription || definition.recipe.ID != stockPiSubscriptionClient || definition.recipe.LocalConfiguration.PiSubscriptionFile == "" || len(settings) != 1 {
					t.Fatal("Pi subscription did not select one private OAuth slot and separate recipe")
				}
				if definition.target.provider != "openai-codex" || definition.target.api != "openai-codex-responses" || !slices.Contains(definition.recipe.Arguments, "openai-codex") {
					t.Fatal("Pi subscription is missing the bound runtime target gate")
				}
				changed := target
				changed.Model = "some-other-model"
				newDefinition, _, ok := stockNativeDefinitionForTarget(changed)
				if !ok || newDefinition.recipe.ID != definition.recipe.ID || !slices.Contains(newDefinition.recipe.Arguments, changed.Model) || newDefinition.target.model != changed.Model {
					t.Fatal("Pi subscription definition hard-coded its model")
				}
				if selectInstalledNativeDefinition(changed, binding, []installedNativeDefinition{newDefinition}) != nil {
					t.Fatal("modified subscription target matched stale model arguments")
				}
			}
			got := (Service{}).selectNativeRecipe(target, binding)
			if stockNativeSelectionAvailable() && (got == nil || got.ID != definition.recipe.ID || got.Executable != definition.recipe.Executable || !got.ProductHelpers) || !stockNativeSelectionAvailable() && got != nil {
				t.Fatal("stock selector did not preserve the exact definition and platform boundary")
			}
			bounded := target
			bounded.Client.Limits = inference.Limits{TimeoutMS: 8000, TermGraceMS: 200, MaxStdoutBytes: 1024, MaxStderrBytes: 1024}
			bounded.ClientProfileSHA256, err = inference.ProfileDigest(bounded.Client)
			if err != nil {
				t.Fatal(err)
			}
			if got := (Service{}).selectNativeRecipe(bounded, binding); stockNativeSelectionAvailable() != (got != nil) {
				t.Fatal("in-range captured bounds did not preserve stock selection on its platform")
			}
			for _, invalid := range []inference.Limits{
				{TimeoutMS: 0, TermGraceMS: 200, MaxStdoutBytes: 1024, MaxStderrBytes: 1024},
				{TimeoutMS: 8000, TermGraceMS: -1, MaxStdoutBytes: 1024, MaxStderrBytes: 1024},
				{TimeoutMS: 8000, TermGraceMS: 200, MaxStdoutBytes: 0, MaxStderrBytes: 1024},
				{TimeoutMS: 8000, TermGraceMS: 200, MaxStdoutBytes: 1024, MaxStderrBytes: 0},
			} {
				changed := target
				changed.Client.Limits = invalid
				changed.ClientProfileSHA256, err = inference.ProfileDigest(changed.Client)
				if err != nil {
					t.Fatal(err)
				}
				if (Service{}).selectNativeRecipe(changed, binding) != nil {
					t.Fatal("a freshly digested but inadmissible limit got a stock recipe")
				}
			}
			stale := target
			stale.Model += "-different"
			if (Service{}).selectNativeRecipe(stale, binding) != nil {
				t.Fatal("changed model with stale argv inherited stock recipe selection")
			}
			if tc.wiring == inference.WiringPiExtension && !tc.subscription {
				testStockNativePiModel057(t, binding, target, definition)
				testStockNativePiCompatible057(t, binding, target)
			}
			if _, _, ok := stockNativeDefinitionAt(tc.wiring, "/private/wrong-layout/shim", stockNativeProviderOrigin(tc.wiring)); ok {
				t.Fatal("a different declared launcher obtained a stock recipe")
			}
		})
	}
}

func testStockNativePiCompatible057(t *testing.T, binding BundleBindingV1, target catalog.ResolvedTarget) {
	t.Helper()
	target.ClientRef = stockPiCompatibleClient
	target.Provider = "openai-compatible"
	for _, base := range []string{"https://models.example.test/v1", "http://127.0.0.1:11434/v1", "http://[::1]:11434/v1"} {
		target.Client.ClientOptions = map[string]string{"base_url": base}
		definition, files, ok := stockNativeDefinitionForTarget(target)
		if !ok || definition.recipe.CredentialChannel != inference.NativeCredentialPiCompatibleKey {
			t.Fatalf("compatible endpoint refused: %s", base)
		}
		for path, wire := range files {
			if filepath.Base(path) == "models.json" && (!strings.Contains(string(wire), `"baseUrl":"`+base+`"`) || !strings.Contains(string(wire), `"apiKey":"${CHORUS_PI_API_KEY}"`) || strings.Contains(string(wire), "OPENAI_API_KEY")) {
				t.Fatal("compatible settings used another endpoint or credential source")
			}
		}
		target.Client = definition.target.profile
		var err error
		target.ClientProfileSHA256, err = inference.ProfileDigest(target.Client)
		if err != nil || selectInstalledNativeDefinition(target, binding, []installedNativeDefinition{definition}) == nil {
			t.Fatal("compatible target with exact registered settings did not select")
		}
		changed := target
		changed.Client.ClientOptions = map[string]string{"base_url": base, "extra": "arbitrary"}
		changed.ClientProfileSHA256, err = inference.ProfileDigest(changed.Client)
		if err != nil || selectInstalledNativeDefinition(changed, binding, []installedNativeDefinition{definition}) != nil {
			t.Fatal("extra arbitrary option selected a compatible recipe")
		}
		changed = target
		changed.API = "openai-responses"
		if selectInstalledNativeDefinition(changed, binding, []installedNativeDefinition{definition}) != nil {
			t.Fatal("a different protocol selected a compatible recipe")
		}
	}
	for _, bad := range []string{"", "https://user:secret@example.test/v1", "http://models.example.test/v1", "http://localhost/v1", "https://example.test/v1?key=secret", "https://example.test/v1#frag", "https://example.test:123456/v1", " https://example.test/v1"} {
		target.Client.ClientOptions = map[string]string{"base_url": bad}
		if _, _, ok := stockNativeDefinitionForTarget(target); ok {
			t.Fatalf("unadmitted endpoint produced a recipe: %q", bad)
		}
	}
}

func testStockNativePiModel057(t *testing.T, binding BundleBindingV1, target catalog.ResolvedTarget, original installedNativeDefinition) {
	t.Helper()
	exe := target.Client.ClientExecutablePath
	for _, id := range []string{"my-model-v2", "vendor/model:preview"} {
		changed := target
		changed.Model = id
		definition, settings, ok := stockNativeDefinitionForTarget(changed)
		if !ok || definition.target.model != id || definition.recipe.ID != original.recipe.ID {
			t.Fatalf("literal model %q did not keep the same launch controls", id)
		}
		var models struct {
			Providers map[string]struct {
				Models []struct {
					ID string `json:"id"`
				} `json:"models"`
			} `json:"providers"`
		}
		path := filepath.Join(strings.TrimSuffix(exe, "/"+pinnedPiNode), "launch/pi/agent/models.json")
		if err := json.Unmarshal(settings[path], &models); err != nil {
			t.Fatal(err)
		}
		registered := models.Providers[stockPiProvider].Models
		args := definition.recipe.Arguments
		i := slices.Index(args, "--model")
		if len(registered) != 1 || registered[0].ID != id || i < 0 || i+1 >= len(args) || args[i+1] != id {
			t.Fatalf("model %q did not reach exact private settings and argv", id)
		}
		if selectInstalledNativeDefinition(changed, binding, []installedNativeDefinition{definition}) != nil {
			t.Fatal("changed model selected with stale captured argv")
		}
		changed.Client = definition.target.profile
		var err error
		changed.ClientProfileSHA256, err = inference.ProfileDigest(changed.Client)
		if err != nil || selectInstalledNativeDefinition(changed, binding, []installedNativeDefinition{definition}) == nil {
			t.Fatal("correctly registered alternate Pi model did not select")
		}
	}
	for _, invalid := range []string{"", "--offline", "any*", "two models", "bad\nvalue", strings.Repeat("a", 257)} {
		changed := target
		changed.Model = invalid
		if _, _, ok := stockNativeDefinitionForTarget(changed); ok {
			t.Fatalf("invalid literal model %q produced a stock definition", invalid)
		}
	}
}
