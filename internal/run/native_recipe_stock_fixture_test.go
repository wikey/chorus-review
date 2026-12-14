package run

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/netip"
	"net/url"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/inference"
)

const (
	stockPiClient                 = "native-pi-1.4.0"
	stockPiCompatibleClient       = "native-pi-1.4.0-compatible"
	stockPiSubscriptionClient     = "native-pi-1.4.0-codex-subscription"
	stockClaudeClient             = "native-claude-2.1.316"
	stockClaudeSubscriptionClient = "native-claude-2.1.316-subscription"
	stockPiProvider               = "chorus_native_openai"
	stockPiModel                  = "gpt-4.1"
	stockClaudeModel              = "claude-sonnet-4-6"
)

func stockNativeSelectionAvailable() bool {
	return runtime.GOOS == "darwin" && runtime.GOARCH == "arm64"
}

func stockNativeDefinitions(target catalog.ResolvedTarget) []installedNativeDefinition {
	if !stockNativeSelectionAvailable() {
		return nil
	}
	definition, _, ok := stockNativeDefinitionForTarget(target)
	if !ok {
		return nil
	}
	// The request already owns the numeric custody contract. Recheck it
	// independently of the vendor definition and retain the exact values.
	limits := target.Client.Limits
	if err := inference.AdmitClientLimits(limits, inference.ClientLimitPresence{Timeout: true, TermGrace: true, Stdout: true, Stderr: true}); err != nil {
		return nil
	}
	definition.target.profile.Limits = limits
	return []installedNativeDefinition{definition}
}

func stockNativeDefinitionForTarget(target catalog.ResolvedTarget) (installedNativeDefinition, map[string][]byte, bool) {
	if target.WiringKind == inference.WiringPiExtension && target.ClientRef == stockPiCompatibleClient {
		base := target.Client.ClientOptions["base_url"]
		if !validNativePiCompatibleURL(base) {
			return installedNativeDefinition{}, nil, false
		}
		return stockNativeDefinitionAtInput(target.WiringKind, target.Client.ClientExecutablePath, "", target.Model, false, base)
	}
	subscription := target.WiringKind == inference.WiringMCPStdio && target.ClientRef == stockClaudeSubscriptionClient ||
		target.WiringKind == inference.WiringPiExtension && target.ClientRef == stockPiSubscriptionClient
	origin := ""
	if !subscription {
		origin = stockNativeProviderOrigin(target.WiringKind)
	}
	return stockNativeDefinitionWithAuthAt(target.WiringKind, target.Client.ClientExecutablePath, origin, target.Model, subscription)
}

// stockNativeDefinition describes exact, opt-in installed recipes. Derive
// the portable local paths from the already registered executable. The
// expected settings are authored here, never read from the machine and then
// treated as expected. Actual bytes are observed in launch preparation.
func stockNativeDefinitionAt(wiring, executable, origin string) (installedNativeDefinition, map[string][]byte, bool) {
	return stockNativeDefinitionWithAuthAt(wiring, executable, origin, stockPiModel, false)
}

func stockNativeDefinitionWithAuthAt(wiring, executable, origin, piModel string, subscription bool) (installedNativeDefinition, map[string][]byte, bool) {
	return stockNativeDefinitionAtInput(wiring, executable, origin, piModel, subscription, "")
}

func stockNativeDefinitionAtInput(wiring, executable, origin, piModel string, subscription bool, compatibleBase string) (installedNativeDefinition, map[string][]byte, bool) {
	var none installedNativeDefinition
	vendor, ok := pinnedNativeVendor(wiring, executable)
	if !ok {
		return none, nil, false
	}
	if compatibleBase != "" {
		if subscription || origin != "" || wiring != inference.WiringPiExtension || !validNativePiCompatibleURL(compatibleBase) {
			return none, nil, false
		}
	} else if subscription && origin != "" || !subscription && origin == "" {
		return none, nil, false
	}
	role, suffix := "claude", pinnedClaude
	if wiring == inference.WiringPiExtension {
		role, suffix = "pi", pinnedPiNode
	}
	root := strings.TrimSuffix(executable, "/"+suffix)
	control := filepath.Join(root, "launch", role)
	home, tmp, agent := filepath.Join(control, "home"), filepath.Join(control, "tmp"), filepath.Join(control, "agent")
	if len(tmp) > 80 { // Leave room for app-owned Darwin Unix socket names.
		return none, nil, false
	}
	local := inference.NativeLocalConfiguration{
		PrivateDirectories: []string{control, home, tmp, agent},
		AbsentFiles:        []string{filepath.Join(control, ".env"), filepath.Join(home, ".env"), filepath.Join(agent, ".env")},
	}
	const piTool = "submit_chorus_result"
	const claudeTool = "mcp__chorus__submit_chorus_result"
	var client, provider, model, api string
	var credential inference.NativeCredentialChannel
	var args []string
	clientOptions := map[string]string{}
	environment := []string{"HOME=" + home, "TMPDIR=" + tmp, "PATH=/usr/bin:/bin:/usr/sbin:/sbin", "LC_ALL=C", "CI=true"}
	settings := map[string][]byte{}
	switch wiring {
	case inference.WiringPiExtension:
		if !nativePiLiteralModel(piModel) {
			return none, nil, false
		}
		client, provider, model, api = stockPiClient, "openai", piModel, "openai-completions"
		credential = inference.NativeCredentialPiOpenAIKey
		piProvider := stockPiProvider
		if subscription {
			client, provider, api = stockPiSubscriptionClient, "openai-codex", "openai-codex-responses"
			piProvider, credential = provider, inference.NativeCredentialPiSubscription
		}
		args = []string{"{client_executable}", vendor.entry, "--offline", "--no-extensions", "--extension", "{forwarder_shim}", "--no-mcp", "--no-skills", "--no-prompt-templates", "--no-themes", "--no-context-files", "--no-session", "--no-approve", "--no-builtin-tools", "--tools", piTool, "--provider", piProvider, "--model", model, "--thinking", "off", "-p", "@{prompt_file}"}
		environment = append(environment, "PI_CODING_AGENT_DIR="+agent, "PI_OFFLINE=1", "PI_SKIP_VERSION_CHECK=1", "PI_TELEMETRY=0")
		settings[filepath.Join(agent, "settings.json")] = []byte(`{"defaultProjectTrust":"never","packages":[]}`)
		if subscription {
			local.PiSubscriptionFile = filepath.Join(agent, "auth.json")
			local.AbsentFiles = append(local.AbsentFiles, filepath.Join(agent, "models.json"))
			local.EmptyPiStateFiles = []string{filepath.Join(agent, "models-store.json")}
			break
		}
		base, key := origin+"/v1", "${OPENAI_API_KEY}"
		if compatibleBase != "" {
			client, provider = stockPiCompatibleClient, "openai-compatible"
			base, key, credential = compatibleBase, "${CHORUS_PI_API_KEY}", inference.NativeCredentialPiCompatibleKey
			clientOptions["base_url"] = base
		}
		originJSON, err := json.Marshal(base)
		if err != nil {
			return none, nil, false
		}
		idJSON, err := json.Marshal(model)
		if err != nil {
			return none, nil, false
		}
		modelJSON := `{"id":` + string(idJSON) + `}`
		if model == stockPiModel {
			// Preserve the existing model metadata and exact settings bytes.
			modelJSON = `{"id":"gpt-4.1","name":"GPT-4.1","reasoning":false,"input":["text"],"contextWindow":1047576,"maxTokens":32768}`
		}
		settings[filepath.Join(agent, "models.json")] = []byte(`{"providers":{"chorus_native_openai":{"api":"openai-completions","apiKey":"` + key + `","baseUrl":` + string(originJSON) + `,"models":[` + modelJSON + `]}}}`)
		local.EmptyPiStateFiles = []string{filepath.Join(agent, "auth.json"), filepath.Join(agent, "models-store.json")}
	case inference.WiringMCPStdio:
		client, provider, model, api = stockClaudeClient, "anthropic", stockClaudeModel, "anthropic-messages"
		credential = inference.NativeCredentialClaudeAnthropicKey
		config := filepath.Join(control, "settings.json")
		settings[config] = []byte(`{"disableAllHooks":true,"enabledPlugins":{}}`)
		args = []string{"{client_executable}"}
		if subscription {
			// Bare mode omits OAuth. Keep subscription startup distinct
			// from direct API startup, including the default Anthropic origin.
			client, credential = stockClaudeSubscriptionClient, inference.NativeCredentialClaudeSubscription
		} else {
			args = append(args, "--bare")
		}
		args = append(args, "--restricted", "--print", "--output-format", "json", "--permission-mode", "dontAsk", "--setting-sources", "", "--settings", config, "--disable-slash-commands", "--no-session-persistence", "--strict-mcp-config", "--mcp-config", "{mcp_config}", "--tools", "", "--allowedTools", claudeTool, "--model", model, "--effort", "low")
		environment = append(environment, "CLAUDE_CONFIG_DIR="+agent, "CLAUDE_CODE_TMPDIR="+tmp, "XDG_RUNTIME_DIR="+tmp)
		if !subscription {
			environment = append(environment, "CLAUDE_CODE_SIMPLE=1")
		}
		environment = append(environment, "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1", "CLAUDE_CODE_SKIP_PROMPT_HISTORY=1", "DISABLE_AUTOUPDATER=1", "DISABLE_TELEMETRY=1", "DISABLE_ERROR_REPORTING=1")
		if !subscription {
			environment = append(environment, "ANTHROPIC_BASE_URL="+origin)
		}
		local.AbsentFiles = append(local.AbsentFiles, filepath.Join(agent, ".credentials.json"))
		local.UnmanagedClaude = true
	default:
		return none, nil, false
	}
	argv := make([]any, len(args))
	for i, arg := range args {
		argv[i] = arg
	}
	controls := map[string]any{}
	submission := map[string]any{"argv": argv, "mcp_config": map[string]any{"mcpServers": map[string]any{
		"chorus": map[string]any{"command": "{server_binary}", "args": []string{"mcp-submit", "{evidence_dir}", "{nonce}", "{schema_sha256}", "{lifetime_ms}"}},
	}}}
	wire, err := json.Marshal(submission)
	if err != nil {
		return none, nil, false
	}
	profile := inference.LaunchProfile{
		ClientRef: client, ClientExecutablePath: executable, WiringKind: wiring,
		ClientDeclaredControls: &controls, SubmissionWiring: submission, ClientOptions: clientOptions,
		Limits: inference.Limits{TimeoutMS: 120000, TermGraceMS: 1000, MaxStdoutBytes: 4194304, MaxStderrBytes: 1048576},
	}
	selected := inference.NativeRecipeInputs{Runtime: []string{}, Config: []string{}, Helpers: []string{}, Environment: environment, RuntimeTreePath: vendor.tree.Root}
	for _, pin := range vendor.runtime {
		selected.Runtime = append(selected.Runtime, pin.Path)
	}
	for name := range settings {
		selected.Config = append(selected.Config, name)
	}
	slices.Sort(selected.Config)
	pinnedConfig := make([]inference.NativeRecipeFile, 0, len(settings))
	for _, name := range selected.Config {
		pinnedConfig = append(pinnedConfig, inference.NativeRecipeFile{Path: name, SHA256: fmt.Sprintf("sha256:%x", sha256.Sum256(settings[name]))})
	}
	return installedNativeDefinition{
		target: nativeRecipeTarget{profile: profile, provider: provider, model: model, api: api},
		recipe: inference.NativeRecipe{
			Selected: selected, ID: client, CredentialChannel: credential, LocalConfiguration: local,
			Platform:   inference.NativeRecipePlatform{OS: "darwin", Arch: "arm64", Build: "26B131"},
			Executable: vendor.executable, Runtime: vendor.runtime, RuntimeTree: vendor.tree, Config: pinnedConfig, Helpers: []inference.NativeRecipeFile{},
			Arguments: slices.Clone(args), Environment: slices.Clone(environment), Wiring: fmt.Sprintf("%s:sha256:%x", wiring, sha256.Sum256(wire)),
		},
	}, settings, true
}

// The full compatible base URL is a non-secret, captured launch input.
// Allow plaintext for literal loopback only, with no ambient key reuse.
func validNativePiCompatibleURL(value string) bool {
	if value == "" || len(value) > 2048 || strings.TrimSpace(value) != value || strings.ContainsAny(value, "?#\x00\t\r\n") {
		return false
	}
	u, err := url.Parse(value)
	if err != nil || u.Opaque != "" || u.Hostname() == "" || u.User != nil || u.String() != value || strings.HasSuffix(u.Host, ":") {
		return false
	}
	if port := u.Port(); port != "" {
		if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
			return false
		}
	}
	if u.Scheme == "https" {
		return true
	}
	addr, err := netip.ParseAddr(u.Hostname())
	return u.Scheme == "http" && err == nil && addr.Zone() == "" && addr.Unmap().IsLoopback()
}

// Pi accepts CLI model *patterns*. A code-selected recipe uses a literal ID
// that it also declares in the private, single-model provider definition.
func nativePiLiteralModel(id string) bool {
	if len(id) == 0 || len(id) > 256 || id[0] == '-' {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_.:/@+", r)) {
			return false
		}
	}
	return true
}
