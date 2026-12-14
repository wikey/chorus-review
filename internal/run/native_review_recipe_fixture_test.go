package run

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/inference"
)

// These pins identify only the sealed provider-free native test payload.
// They are not a set of supported installations or a production selector.
const (
	nativeReviewAssetManifestSHA = "80cabfb8f6a0eaa16ad7ae017fee16aa1dcf25a13ac71a339ed6ef649c9588bb"
	nativeReviewAssetLinksSHA    = "d483cd4e362b6067c1386623db57e8ddd2ea6839e00bc9b1277e99f3ee539e0e"
	nativeReviewAssetCount       = 15148
	nativeReviewLinkCount        = 8
)

var fixturePiEntry = pinnedPiEntry

type nativeReviewAssetSet struct {
	root  string
	files map[string]inference.NativeRecipeFile
	order []string
	links map[string]string
}

func nativeReviewHex(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

// Parse expected identities, never derive them from the executable trees
// about to be assessed. The input manifest is the guest-sealed artifact.
func parseNativeReviewAssetSet(root string, manifest, links []byte, manifestSHA, linksSHA string, fileCount, linkCount int) (nativeReviewAssetSet, error) {
	var zero nativeReviewAssetSet
	if !nativeReviewPrivatePath(root) || len(manifest) > 3<<20 || len(links) > 8192 || fileCount < 1 || fileCount > 20000 || linkCount < 0 || linkCount > 16 || nativeReviewHex(manifest) != manifestSHA || nativeReviewHex(links) != linksSHA {
		return zero, errors.New("native fixture asset manifest differs from its bounded pin")
	}
	out := nativeReviewAssetSet{root: root, files: map[string]inference.NativeRecipeFile{}, links: map[string]string{}}
	for _, line := range strings.Split(strings.TrimSuffix(string(manifest), "\n"), "\n") {
		digest, name, ok := strings.Cut(line, "  ")
		if !ok || !nativeReviewAssetDigest(digest) || !nativeReviewFixtureAssetName(name) || len(out.order) != 0 && out.order[len(out.order)-1] >= name {
			return zero, errors.New("native fixture asset manifest has noncanonical entries")
		}
		out.files[name] = inference.NativeRecipeFile{Path: filepath.Join(root, filepath.FromSlash(name)), SHA256: "sha256:" + digest}
		out.order = append(out.order, name)
	}
	if len(links) != 0 {
		for _, line := range strings.Split(strings.TrimSuffix(string(links), "\n"), "\n") {
			link, target, ok := strings.Cut(line, "\t")
			resolved := path.Join(path.Dir(link), target)
			if !ok || !nativeReviewFixtureAssetName(link) || path.Dir(link) != "pi/node_modules/.bin" || path.IsAbs(target) || !strings.HasPrefix(resolved, "pi/node_modules/") || out.files[resolved].Path == "" || out.files[link].Path != "" || out.links[link] != "" {
				return zero, errors.New("native fixture link leaves its pinned runtime closure")
			}
			out.links[link] = resolved
		}
	}
	if len(out.order) != fileCount || len(out.links) != linkCount {
		return zero, errors.New("native fixture asset inventory count changed")
	}
	return out, nil
}

func nativeReviewPrivatePath(value string) bool {
	return value != "/" && filepath.IsAbs(value) && filepath.Clean(value) == value && !strings.ContainsAny(value, "\x00\r\n\t\"\\")
}

func nativeReviewAssetDigest(value string) bool {
	_, err := hex.DecodeString(value)
	return len(value) == 64 && err == nil && strings.ToLower(value) == value
}

func nativeReviewFixtureAssetName(name string) bool {
	return name != "." && fs.ValidPath(name) && !strings.ContainsAny(name, "\x00\r\n\t\\") &&
		(name == "node/bin/node" || name == "claude/claude" || name == "pi/package.json" || name == "pi/package-lock.json" || strings.HasPrefix(name, "pi/node_modules/"))
}

type nativeReviewFixtureControl struct {
	stockTarget *nativeRecipeTarget
	profile     inference.LaunchProfile
	recipe      inference.NativeRecipe
	settings    map[string][]byte
}

// This prepares data only. The closed guest harness will write settings once
// under its case root and inject the selector into the existing Service seam.
const nativeReviewExecutionMS = 8000
const nativeReviewGraceMS = 200

func prepareNativeReviewFixtureControl(protocol nativeReviewProtocol, assets nativeReviewAssetSet, root string, addr netip.AddrPort, server, shim inference.NativeRecipeFile) (nativeReviewFixtureControl, error) {
	var out nativeReviewFixtureControl
	if !nativeReviewPrivatePath(root) || !nativeReviewPrivatePath(assets.root) || root == assets.root || strings.HasPrefix(root, assets.root+"/") || strings.HasPrefix(assets.root, root+"/") || addr.Addr() != netip.MustParseAddr("127.0.0.1") || addr.Port() < 1024 || !fixtureNativeFilePin(server) {
		return out, errors.New("native Review test requires independent local roots, server pin and exact loopback endpoint")
	}
	files := assets.files
	endpoint := "http://" + addr.String()
	var args []string
	var exe inference.NativeRecipeFile
	var credential inference.NativeCredentialChannel
	var runtimeTree inference.NativeRuntimeTree
	var id, wiring string
	controls := map[string]any{}
	selected := inference.NativeRecipeInputs{Runtime: []string{}, Config: []string{}, Helpers: []string{}, Environment: []string{
		"HOME=" + filepath.Join(root, "home"), "TMPDIR=" + filepath.Join(root, "tmp"), "PATH=/usr/bin:/bin:/usr/sbin:/sbin", "LC_ALL=C", "CI=true",
	}}
	expectedRuntime := []inference.NativeRecipeFile{}
	expectedHelpers := []inference.NativeRecipeFile{server}
	out.settings = map[string][]byte{}
	encode := func(name string, value any) error {
		wire, err := json.Marshal(value)
		if err == nil {
			out.settings[name] = wire
		}
		return err
	}
	switch protocol {
	case piReviewProtocol:
		if !fixtureNativeFilePin(shim) || files[fixturePiEntry].Path == "" || files["pi/package-lock.json"].Path == "" {
			return out, errors.New("pinned Pi entry, dependency lock or forwarder absent")
		}
		expectedHelpers = append(expectedHelpers, shim)
		credential = inference.NativeCredentialPiOpenAIKey
		id, wiring, exe = "spec057-fixture-pi-1.4.0", inference.WiringPiExtension, files["node/bin/node"]
		args = []string{"{client_executable}", files[fixturePiEntry].Path, "--offline", "--no-extensions", "--extension", "{forwarder_shim}", "--no-mcp", "--no-skills", "--no-prompt-templates", "--no-themes", "--no-context-files", "--no-session", "--no-approve", "--no-builtin-tools", "--tools", piFixtureTool, "--provider", "owned_fixture", "--model", "fixture", "--thinking", "off", "-p", "@{prompt_file}"}
		agent := filepath.Join(root, "agent")
		selected.Environment = append(selected.Environment, "PI_CODING_AGENT_DIR="+agent, "PI_OFFLINE=1", "PI_SKIP_VERSION_CHECK=1", "PI_TELEMETRY=0")
		if err := encode(filepath.Join(agent, "settings.json"), map[string]any{"packages": []any{}, "defaultProjectTrust": "never"}); err != nil {
			return out, err
		}
		model := map[string]any{"id": "fixture", "name": "Fixed local fixture", "reasoning": false, "input": []string{"text"}, "contextWindow": 16384, "maxTokens": 256, "cost": map[string]int{"input": 0, "output": 0, "cacheRead": 0, "cacheWrite": 0}}
		if err := encode(filepath.Join(agent, "models.json"), map[string]any{"providers": map[string]any{"owned_fixture": map[string]any{"baseUrl": endpoint + "/v1", "api": "openai-completions", "apiKey": "${OPENAI_API_KEY}", "models": []any{model}}}}); err != nil {
			return out, err
		}
		if len(assets.files) == nativeReviewAssetCount && len(assets.links) == nativeReviewLinkCount {
			vendor, ok := pinnedNativeVendor(wiring, exe.Path)
			if !ok || vendor.executable != exe || vendor.entry != files[fixturePiEntry].Path || len(vendor.runtime) != 2 || vendor.runtime[0] != files["pi/package-lock.json"] || vendor.runtime[1] != files["pi/package.json"] {
				return out, errors.New("sealed Pi fixture differs from the code-owned vendor pins")
			}
			runtimeTree, selected.RuntimeTreePath = vendor.tree, vendor.tree.Root
			for _, known := range vendor.runtime {
				selected.Runtime = append(selected.Runtime, known.Path)
				expectedRuntime = append(expectedRuntime, known)
			}
		} else {
			for _, name := range assets.order {
				if strings.HasPrefix(name, "pi/") {
					selected.Runtime = append(selected.Runtime, files[name].Path)
					expectedRuntime = append(expectedRuntime, files[name])
				}
			}
			keys := make([]string, 0, len(assets.links))
			for key := range assets.links {
				keys = append(keys, key)
			}
			slices.Sort(keys)
			for _, key := range keys {
				selected.Helpers = append(selected.Helpers, filepath.Join(assets.root, filepath.FromSlash(key)))
				expectedHelpers = append(expectedHelpers, files[assets.links[key]])
			}
		}
	case claudeReviewProtocol:
		credential = inference.NativeCredentialClaudeAnthropicKey
		id, wiring, exe = "spec057-fixture-claude-2.1.316", inference.WiringMCPStdio, files["claude/claude"]
		if len(assets.files) == nativeReviewAssetCount && len(assets.links) == nativeReviewLinkCount {
			vendor, ok := pinnedNativeVendor(wiring, exe.Path)
			if !ok || vendor.executable != exe {
				return out, errors.New("sealed Claude fixture differs from the code-owned vendor pin")
			}
		}
		settings := filepath.Join(root, "settings.json")
		if err := encode(settings, map[string]any{"disableAllHooks": true, "enabledPlugins": map[string]any{}}); err != nil {
			return out, err
		}
		args = []string{"{client_executable}", "--bare", "--restricted", "--print", "--output-format", "json", "--permission-mode", "dontAsk", "--setting-sources", "", "--settings", settings, "--disable-slash-commands", "--no-session-persistence", "--strict-mcp-config", "--mcp-config", "{mcp_config}", "--tools", "", "--allowedTools", claudeFixtureTool, "--model", "claude-sonnet-4-6", "--effort", "low"}
		selected.Environment = append(selected.Environment, "CLAUDE_CONFIG_DIR="+filepath.Join(root, "agent"), "CLAUDE_CODE_TMPDIR="+filepath.Join(root, "tmp"), "XDG_RUNTIME_DIR="+filepath.Join(root, "tmp"), "CLAUDE_CODE_SIMPLE=1", "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1", "CLAUDE_CODE_SKIP_PROMPT_HISTORY=1", "DISABLE_AUTOUPDATER=1", "DISABLE_TELEMETRY=1", "DISABLE_ERROR_REPORTING=1", "ANTHROPIC_BASE_URL="+endpoint)
	default:
		return out, errors.New("unknown native Review fixture recipe")
	}
	if !fixtureNativeFilePin(exe) {
		return out, errors.New("native Review fixture executable absent from the pinned manifest")
	}
	settings := make([]string, 0, len(out.settings))
	for name := range out.settings {
		settings = append(settings, name)
	}
	slices.Sort(settings)
	expectedSettings := make([]inference.NativeRecipeFile, 0, len(settings))
	for _, name := range settings {
		expectedSettings = append(expectedSettings, inference.NativeRecipeFile{Path: name, SHA256: "sha256:" + nativeReviewHex(out.settings[name])})
	}
	selected.Config = settings
	argv := make([]any, len(args))
	for i, arg := range args {
		argv[i] = arg
	}
	submission := map[string]any{"argv": argv, "mcp_config": map[string]any{"mcpServers": map[string]any{"chorus": map[string]any{
		"command": "{server_binary}", "args": []string{"mcp-submit", "{evidence_dir}", "{nonce}", "{schema_sha256}", "{lifetime_ms}"},
	}}}}
	wire, err := json.Marshal(submission)
	if err != nil {
		return out, err
	}
	out.profile = inference.LaunchProfile{ClientRef: id, ClientExecutablePath: exe.Path, WiringKind: wiring, ClientDeclaredControls: &controls, SubmissionWiring: submission, ClientOptions: map[string]string{}, Limits: inference.Limits{TimeoutMS: nativeReviewExecutionMS, TermGraceMS: nativeReviewGraceMS, MaxStdoutBytes: 1 << 20, MaxStderrBytes: 1 << 20}}
	out.recipe = inference.NativeRecipe{ID: id, Selected: selected, ProductHelpers: true, CredentialChannel: credential, Platform: inference.NativeRecipePlatform{OS: "darwin", Arch: "arm64", Build: "26B131"}, Executable: exe, Runtime: expectedRuntime, RuntimeTree: runtimeTree, Config: expectedSettings, Helpers: expectedHelpers, Arguments: slices.Clone(args), Environment: slices.Clone(selected.Environment), Wiring: wiring + ":sha256:" + nativeReviewHex(wire)}
	return out, nil
}

func fixtureNativeFilePin(value inference.NativeRecipeFile) bool {
	digest, ok := strings.CutPrefix(value.SHA256, "sha256:")
	return ok && nativeReviewPrivatePath(value.Path) && nativeReviewAssetDigest(digest)
}

func (c nativeReviewFixtureControl) selectRecipe(target catalog.ResolvedTarget) *inference.NativeRecipe {
	if !c.expectedTarget().matches(target) {
		return nil
	}
	return &c.recipe
}

func (c nativeReviewFixtureControl) expectedTarget() nativeRecipeTarget {
	if c.stockTarget != nil {
		return *c.stockTarget
	}
	model := "fixture"
	if c.profile.WiringKind == inference.WiringMCPStdio {
		model = "claude-sonnet-4-6"
	}
	return nativeRecipeTarget{profile: c.profile, model: model}
}

const nativeFixtureReviewAlias = "spec057-native-review-only"

func nativeReviewFixtureTargetCatalog(control nativeReviewFixtureControl) ([]byte, error) {
	expected := control.expectedTarget()
	return json.Marshal(catalog.TargetCatalog{CatalogVersion: 4, Clients: []inference.LaunchProfile{control.profile}, Aliases: []catalog.AliasRealization{{
		Alias: nativeFixtureReviewAlias, Realization: catalog.TargetRealization{ClientRef: control.profile.ClientRef, Model: expected.model, Provider: expected.provider, API: expected.api, SupportedProjectionRefs: []string{catalog.SuccessorReviewProjectionRef}},
	}}})
}

func TestNativeReviewSealedFixtureManifest057(t *testing.T) {
	root := os.Getenv("CHORUS057_TEST_SEALED_MANIFEST_ROOT")
	if root == "" {
		t.Skip("exact sealed fixture manifest not selected")
	}
	if !nativeReviewPrivatePath(root) {
		t.Fatal("invalid verification root")
	}
	manifest, err := os.ReadFile(filepath.Join(root, "files.sha256"))
	if err != nil {
		t.Fatal(err)
	}
	links, err := os.ReadFile(filepath.Join(root, "links.txt"))
	if err != nil {
		t.Fatal(err)
	}
	assets, err := parseNativeReviewAssetSet("/Users/some/Chorus057-T012-assets-01/payload", manifest, links, nativeReviewAssetManifestSHA, nativeReviewAssetLinksSHA, nativeReviewAssetCount, nativeReviewLinkCount)
	if err != nil {
		t.Fatal(err)
	}
	if assets.files[fixturePiEntry].Path == "" || assets.files["node/bin/node"].Path == "" || assets.files["claude/claude"].Path == "" {
		t.Fatal("sealed manifest does not contain both real fixture launch inputs")
	}
	const caseDir = "/private/fixture-case"
	pin := inference.NativeRecipeFile{Path: "/private/test-driver/bin/chorus-review", SHA256: "sha256:" + strings.Repeat("a", 64)}
	shim := inference.NativeRecipeFile{Path: "/private/test-driver/share/extension.mjs", SHA256: pin.SHA256}
	for _, protocol := range []nativeReviewProtocol{piReviewProtocol, claudeReviewProtocol} {
		out, err := prepareNativeReviewFixtureControl(protocol, assets, caseDir, netip.MustParseAddrPort("127.0.0.1:22442"), pin, shim)
		if err != nil {
			t.Fatal(err)
		}
		if protocol == piReviewProtocol {
			if out.recipe.RuntimeTree.Root != filepath.Join(assets.root, "pi", "node_modules") || out.recipe.Selected.RuntimeTreePath != out.recipe.RuntimeTree.Root || len(out.recipe.Selected.Runtime) != 2 || len(out.recipe.Selected.Helpers) != 0 {
				t.Fatal("sealed Pi runtime is not one tree with separate package metadata and product helpers")
			}
		} else if out.recipe.RuntimeTree != (inference.NativeRuntimeTree{}) || out.recipe.Executable != assets.files[pinnedClaude] {
			t.Fatal("sealed Claude changed its exact executable pin")
		}
	}
}

func TestNativeReviewFixtureRecipeControls057(t *testing.T) {
	pin := strings.Repeat("a", 64)
	names := []string{"claude/claude", "node/bin/node", fixturePiEntry, "pi/package-lock.json"}
	slices.Sort(names)
	var manifest []byte
	for _, name := range names {
		manifest = append(manifest, []byte(pin+"  "+name+"\n")...)
	}
	links := []byte("pi/node_modules/.bin/pi\t../@earendil-works/pi-coding-agent/dist/bundle/cli.js\n")
	assets, err := parseNativeReviewAssetSet("/private/sealed", manifest, links, nativeReviewHex(manifest), nativeReviewHex(links), 4, 1)
	if err != nil || len(assets.files) != 4 || assets.links["pi/node_modules/.bin/pi"] != fixturePiEntry {
		t.Fatalf("wrong sealed fixture inventory: %+v %v", assets, err)
	}
	for _, wire := range [][]byte{append(slices.Clone(manifest), manifest...), []byte(pin + "  ../unsafe\n")} {
		if _, err := parseNativeReviewAssetSet("/private/sealed", wire, nil, nativeReviewHex(wire), nativeReviewHex(nil), 4, 0); err == nil {
			t.Fatal("noncanonical fixture inventory accepted")
		}
	}
	badLink := []byte("pi/node_modules/.bin/pi\t../../outside\n")
	if _, err := parseNativeReviewAssetSet("/private/sealed", manifest, badLink, nativeReviewHex(manifest), nativeReviewHex(badLink), 4, 1); err == nil {
		t.Fatal("fixture link gained a wider root")
	}
	server := inference.NativeRecipeFile{Path: "/private/controller/bin/controlled", SHA256: "sha256:" + pin}
	shim := inference.NativeRecipeFile{Path: "/private/controller/share/extension.mjs", SHA256: "sha256:" + pin}
	for _, protocol := range []nativeReviewProtocol{piReviewProtocol, claudeReviewProtocol} {
		scope, err := prepareNativeReviewFixtureControl(protocol, assets, "/private/case", netip.MustParseAddrPort("127.0.0.1:22442"), server, shim)
		if err != nil {
			t.Fatal(err)
		}
		wire, err := nativeReviewFixtureTargetCatalog(scope)
		if err != nil {
			t.Fatal(err)
		}
		decoded, err := catalog.DecodeTargetCatalogV4ForSource(wire, catalog.TargetCatalogSourceUser)
		if err != nil || len(decoded.Clients) != 1 || len(decoded.Aliases) != 1 || decoded.Aliases[0].Realization.ClientRef != scope.profile.ClientRef {
			t.Fatalf("fixture did not round-trip one ordinary registration: %+v %v", decoded, err)
		}
		profile := decoded.Clients[0]
		sha, err := inference.ProfileDigest(profile)
		if err != nil {
			t.Fatal(err)
		}
		target := catalog.ResolvedTarget{ClientRef: profile.ClientRef, WiringKind: profile.WiringKind, Client: profile, ClientProfileSHA256: sha, Model: decoded.Aliases[0].Realization.Model}
		if scope.selectRecipe(target) == nil || len(scope.recipe.Config) == 0 || len(scope.recipe.Helpers) == 0 {
			t.Fatal("exact sealed fixture registration lost its expected tuple")
		}
		for _, tc := range []struct {
			name   string
			change func(*catalog.ResolvedTarget)
		}{
			{"model", func(t *catalog.ResolvedTarget) { t.Model += "-different" }},
			{"provider", func(t *catalog.ResolvedTarget) { t.Provider = "different" }},
			{"api", func(t *catalog.ResolvedTarget) { t.API = "different" }},
			{"temperature", func(t *catalog.ResolvedTarget) { n := 0.25; t.ModelOptions.Temperature = &n }},
			{"tokens", func(t *catalog.ResolvedTarget) { n := 100; t.ModelOptions.MaxOutputTokens = &n }},
			{"reasoning", func(t *catalog.ResolvedTarget) { n := "high"; t.ModelOptions.ReasoningEffort = &n }},
			{"wiring", func(t *catalog.ResolvedTarget) { t.WiringKind = "different" }},
			{"profile", func(t *catalog.ResolvedTarget) { t.Client.Limits.TimeoutMS++ }},
			{"captured-profile-digest", func(t *catalog.ResolvedTarget) { t.ClientProfileSHA256 = "" }},
		} {
			changed := target
			tc.change(&changed)
			if scope.selectRecipe(changed) != nil {
				t.Fatalf("changed %s retained the sealed fixture tuple", tc.name)
			}
		}
		target.TargetRef = "captured-alias"
		target.Dispatch.SamePrefixFollowerOffsetMS++
		if scope.selectRecipe(target) == nil {
			t.Fatal("pure scheduler or target-reference metadata changed the fixture tuple")
		}
		if _, err := prepareNativeReviewFixtureControl(protocol, assets, "/private/case", netip.MustParseAddrPort("192.0.2.1:22442"), server, shim); err == nil {
			t.Fatal("test fixture preparation accepted a non-loopback provider")
		}
	}
}
