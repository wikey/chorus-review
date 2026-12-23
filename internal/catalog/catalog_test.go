package catalog

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"go.yaml.in/yaml/v3"
)

func productPath(t *testing.T, name string) string {
	t.Helper()
	path, err := filepath.Abs(filepath.Join("../..", name))
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func TestPackagedTargetCatalogV4MatchesClosedSchemaAndDecoder(t *testing.T) {
	data, err := os.ReadFile(productPath(t, "packaging/assets/target-catalog.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var candidate any
	if err = yaml.Unmarshal(data, &candidate); err != nil {
		t.Fatal(err)
	}
	schema, err := jsonschema.NewCompiler().Compile(productPath(t, "schemas/target-catalog-v4.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err = schema.Validate(normalizeYAML(candidate)); err != nil {
		t.Fatal(err)
	}
	if _, err = DecodeTargetCatalogV4ForSource(data, TargetCatalogSourceUser); err != nil {
		t.Fatal(err)
	}
}

func normalizeYAML(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		out := map[string]any{}
		for key, item := range typed {
			out[key] = normalizeYAML(item)
		}
		return out
	case map[any]any:
		out := map[string]any{}
		for key, item := range typed {
			out[fmt.Sprint(key)] = normalizeYAML(item)
		}
		return out
	case []any:
		for index, item := range typed {
			typed[index] = normalizeYAML(item)
		}
		return typed
	default:
		return value
	}
}

func TestActiveInteractionDisplayPromptsRequireOperatorEngagement(t *testing.T) {
	seedRoot := productPath(t, "packaging/assets/user-config-seed")
	profilesBytes, err := os.ReadFile(filepath.Join(seedRoot, "profiles.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	profiles, err := DecodeProfileCatalogV4(profilesBytes, SemanticSourceUser)
	if err != nil {
		t.Fatal(err)
	}
	promptsBytes, err := os.ReadFile(filepath.Join(seedRoot, "prompts.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	prompts, err := DecodePromptCatalogV2(promptsBytes, SemanticSourceUser)
	if err != nil {
		t.Fatal(err)
	}
	focusBytes, err := os.ReadFile(filepath.Join(seedRoot, "focuses.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	focuses, err := DecodeFocusCatalogV2(focusBytes, SemanticSourceUser)
	if err != nil {
		t.Fatal(err)
	}
	assetPaths := map[string]string{}
	for _, entry := range prompts.Prompts {
		assetPaths[entry.PromptID] = filepath.Join(seedRoot, filepath.FromSlash(entry.File))
	}
	active, layoutPaths := map[string]string{}, map[string]bool{}
	layoutBytes, err := os.ReadFile(productPath(t, "config/bundle-layout-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var layout struct {
		Members []struct {
			SourcePath string `json:"source_path"`
			BundlePath string `json:"bundle_path"`
		} `json:"members"`
	}
	if err = json.Unmarshal(layoutBytes, &layout); err != nil {
		t.Fatal(err)
	}
	for _, member := range layout.Members {
		layoutPaths[member.BundlePath] = true
	}
	for _, profile := range profiles.Profiles {
		for _, focus := range focuses.Focuses {
			bindings, e := EnabledPromptBindingsV3(profile, focus)
			if e != nil {
				t.Fatal(e)
			}
			for _, binding := range bindings {
				if !strings.HasSuffix(string(binding.Kind), "_display") {
					continue
				}
				identity := binding.PromptID
				path := assetPaths[identity]
				if path == "" {
					t.Fatalf("active display %s missing from v2 seed registry", identity)
				}
				if !layoutPaths["share/chorus-review/prompts/user-config-seed/"+filepath.Base(path)] {
					t.Fatalf("active display %s missing from physical custody", identity)
				}
				active[identity] = path
			}
		}
	}
	expected := map[string][]string{
		"review-control-display":                {"Read this prompt completely before acting.", "stop and wait for substantive operator engagement"},
		"framing-input-display-v3":              {"Wait for a substantive answer.", "Do not select for the operator"},
		"framing-semantic-questions-display-v1": {"Ask for substantive text for every presented question, or offer Stop.", "rather than converting it to a direction key or inferring a decision from the presentation", "Submit only the operator's complete response to the current interaction"},
		"problem-portfolio-display-v1":          {"once the operator supplies one complete decision", "Do not select work, complete missing fields on the operator's behalf"},
		"problem-options-input-display-v1":      {"once the operator supplies the final inputs", "do not select guidance, fill references or complete the answer on the operator's behalf"},
		"option-choice-display-v3":              {"After substantive choices cover every required unit", "Do not select or combine work on the operator's behalf"},
		"implementation-report-display-v3":      {"Wait for substantive operator facts", "Do not turn a score"},
		"design-revision-report-display-v1":     {"Wait for substantive operator facts", "Do not turn a score"},
	}
	if len(active) != len(expected) {
		t.Fatalf("active display count=%d, want %d: %#v", len(active), len(expected), active)
	}
	for identity, fragments := range expected {
		path := active[identity]
		if path == "" {
			t.Fatalf("required active display %s absent", identity)
		}
		data, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		for _, fragment := range fragments {
			if !bytes.Contains(data, []byte(fragment)) {
				t.Errorf("active display %s lacks operator boundary %q", identity, fragment)
			}
		}
	}
	for _, historical := range []string{"decision-frame-display", "remediation-grouping", "terminal-response-display", "remediation-portfolio-display-v3", "options-input-display-v3"} {
		if active[historical] != "" {
			t.Fatalf("inactive historical display %s enabled", historical)
		}
	}
}

func controlledCatalogV3(executable string) []byte {
	return []byte(fmt.Sprintf(`catalog_version: 3
clients:
  - client_ref: controlled
    wiring_kind: mcp_stdio
    client_executable_path: %s
    environment: []
    hermetic_controls: {}
    submission_wiring:
      stdin_source: executor_request
      argv: ["{client_executable}", "{mcp_config}"]
      mcp_config:
        mcpServers:
          chorus:
            command: "{server_binary}"
            args: ["mcp-submit", "{evidence_dir}", "{nonce}", "{schema_sha256}", "{lifetime_ms}"]
    limits: {timeout_ms: 1000, term_grace_ms: 1, max_stdout_bytes: 100, max_stderr_bytes: 100}
    client_options: {}
aliases:
  - alias: generalist-primary
    realization: {client_ref: controlled, model: controlled, supported_projection_refs: [review-response-v1-shared-v2, grouping-response-v1-shared, framing-ballot-response-v1-shared, option-candidates-response-v1-shared, option-candidates-implicit-shared.v1, option-candidates-framed-general-shared.v1, option-candidates-framed-assigned-shared.v1, option-evaluations-response-v1-shared], dispatch_options: {same_prefix_follower_offset_ms: 0}}
`, executable))
}

func controlledCatalogV4(executable string) []byte {
	data := controlledCatalogV3(executable)
	data = bytes.Replace(data, []byte("catalog_version: 3"), []byte("catalog_version: 4"), 1)
	data = bytes.Replace(data, []byte("    environment: []\n    hermetic_controls: {}\n"), []byte("    client_declared_controls: {}\n"), 1)
	return data
}

func TestProductionShapedExampleCannotPreparePackagedStockProfiles(t *testing.T) {
	data, err := os.ReadFile(productPath(t, "config/examples/production-target-catalog.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	targets, err := DecodeTargetCatalogV4ForSource(data, TargetCatalogSourceUser)
	if err != nil {
		t.Fatal(err)
	}
	profilesData, err := os.ReadFile(productPath(t, "packaging/assets/user-config-seed/profiles.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	profiles, err := DecodeProfileCatalogV4(profilesData, SemanticSourceUser)
	if err != nil {
		t.Fatal(err)
	}
	if len(profiles.Profiles) == 0 {
		t.Fatal("packaged stock profiles are absent")
	}
	for _, profile := range profiles.Profiles {
		t.Run(profile.ProfileID, func(t *testing.T) {
			_, _, _, _, err := resolvePreparedTargetSetV3(profile, targets)
			want := fmt.Sprintf("target alias %q lacks member projection %q", profile.ReviewChorus.Roles[0].OrderedTargetAliases[0], RawFindingBallotProjectionRef)
			if err == nil || err.Error() != want {
				t.Fatalf("stock target preparation error=%v, want %s", err, want)
			}
			t.Logf("stock target preparation refuses the partial example: %v", err)
		})
	}
}

func TestProductionShapedExampleClosesWithoutQualificationMetadata(t *testing.T) {
	data, err := os.ReadFile("../../config/examples/production-target-catalog.yaml")
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := DecodeTargetCatalogV4ForSource(data, TargetCatalogSourceUser)
	if err != nil {
		t.Fatal(err)
	}
	if len(catalog.Clients) != 4 || len(catalog.Aliases) != 10 {
		t.Fatalf("catalog clients=%d aliases=%d", len(catalog.Clients), len(catalog.Aliases))
	}
	argvByClient := map[string]string{}
	for _, client := range catalog.Clients {
		if client.Environment != nil || client.HermeticControls != nil || client.ClientDeclaredControls == nil {
			t.Fatalf("successor client carries predecessor launch fields: %#v", client)
		}
		raw := client.SubmissionWiring["argv"].([]any)
		argv := make([]string, len(raw))
		for index, value := range raw {
			argv[index], _ = value.(string)
		}
		joined := "\x00" + strings.Join(argv, "\x00") + "\x00"
		argvByClient[client.ClientRef] = joined
		if client.ClientRef == "operator-claude" && (strings.Contains(joined, "\x00--safe-mode\x00") || !strings.Contains(joined, "\x00--tools\x00\x00") || !strings.Contains(joined, "\x00--allowedTools\x00mcp__chorus__submit_chorus_result\x00")) {
			t.Fatalf("Claude controls are not exact: %#v", argv)
		}
	}
	aliases := map[string]TargetRealization{}
	for _, alias := range catalog.Aliases {
		aliases[alias.Alias] = alias.Realization
	}
	for _, want := range []struct{ alias, clientRef, provider, model string }{
		{"systems-architect-primary", "operator-pi-sol-6.2", "openai-codex", "gpt-6.2-sol"},
		{"systems-architect-6.1-sol", "operator-pi-sol", "openai-codex", "gpt-6.1-sol"},
		{"qa-contracts-primary", "operator-pi", "openai-codex", "gpt-5.6-sol"},
		{"security-research-primary", "operator-pi", "openai-codex", "gpt-5.6-sol"},
	} {
		got, ok := aliases[want.alias]
		argv := argvByClient[got.ClientRef]
		if !ok || got.ClientRef != want.clientRef || got.Provider != want.provider || got.Model != want.model || !strings.Contains(argv, "\x00--provider\x00"+got.Provider+"\x00") || !strings.Contains(argv, "\x00--model\x00"+got.Model+"\x00") {
			t.Fatalf("alias %q realization=%#v argv=%q, want client=%q provider=%q model=%q", want.alias, got, argv, want.clientRef, want.provider, want.model)
		}
	}
}
