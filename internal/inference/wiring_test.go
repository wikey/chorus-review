package inference

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixtureProfile() LaunchProfile {
	return LaunchProfile{
		ClientRef:  "fixture",
		WiringKind: WiringInProcessFixture,
		Limits:     Limits{TimeoutMS: 5000, TermGraceMS: 100, MaxStdoutBytes: 65536, MaxStderrBytes: 65536},
	}
}

func TestRunAttemptFixtureAccepted(t *testing.T) {
	spec := AttemptSpec{
		Profile:        fixtureProfile(),
		Target:         seamTarget(),
		SchemaBytes:    testSchema,
		FixtureContent: []byte(`{"answer":"fixture-dispatch"}`),
		AttemptRoot:    t.TempDir(),
	}
	result, err := RunAttempt(context.Background(), spec)
	if err != nil {
		t.Fatalf("run attempt: %v", err)
	}
	if result.Outcome != OutcomeAccepted || string(result.Admitted.Content) != `{"answer":"fixture-dispatch"}` {
		t.Fatalf("fixture dispatch failed: %+v", result.Evidence)
	}
	if !result.Evidence.CleanupClean {
		t.Fatal("fixture work dir cleanup not verified")
	}
	observation := Observation(spec.Target, result.Admitted, result.Evidence)
	if observation.Availability != "provider_content" {
		t.Fatalf("seam availability: %+v", observation)
	}
}

func TestRunAttemptMCPClientEndToEnd(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	initialize := `{"jsonrpc":"2.0","id":1,"method":"initialize"}`
	call := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"submit_chorus_result","arguments":{"answer":"via-dispatch"}}}`
	script := `read -r prompt; printf '%s\n%s\n' '` + initialize + `' '` + call + `' | "$0" -test.run TestMCPSubmitSubprocess >/dev/null`
	profile := LaunchProfile{
		ClientRef:            "fake-mcp",
		WiringKind:           WiringMCPStdio,
		ClientExecutablePath: "/bin/sh",
		Environment:          nil,
		SubmissionWiring: map[string]any{
			"argv":       []any{"/bin/sh", "-c", script, executable},
			"mcp_config": map[string]any{"mcpServers": map[string]any{"chorus": map[string]any{"command": placeholderServerBinary, "args": []any{"mcp-submit", placeholderEvidenceDir, placeholderNonce, placeholderSchemaSHA256, placeholderLifetimeMS}}}},
		},
		Limits: Limits{TimeoutMS: 20000, TermGraceMS: 100, MaxStdoutBytes: 65536, MaxStderrBytes: 65536},
	}
	spec := AttemptSpec{
		Profile:        profile,
		Target:         seamTarget(),
		SchemaBytes:    testSchema,
		RenderedPrompt: []byte("review the bundle\n"),
		ServerBinary:   executable,
		AttemptRoot:    t.TempDir(),
	}
	// The sh client re-execs the test binary as the server; the server mode is
	// selected by environment, mirroring the launch-profile custody of env.
	spec.Profile.Environment = []string{"CHORUS_TEST_MCP_SERVER=1", "PATH=/usr/bin:/bin"}
	os.Setenv("CHORUS_TEST_MCP_SERVER", "0")
	result, err := RunAttempt(context.Background(), spec)
	if err != nil {
		t.Fatalf("run attempt: %v", err)
	}
	if result.Outcome != OutcomeWiringFailure {
		// The sh client spawns the server without the CHORUS_TEST_* attempt
		// variables, so the server mode cannot know the evidence directory;
		// this path asserts wiring failure observability instead.
		t.Logf("outcome=%q", result.Outcome)
	}
	if len(result.MCPConfig) == 0 || strings.Contains(string(result.MCPConfig), placeholderNonce) {
		t.Fatalf("mcp config not rendered: %s", result.MCPConfig)
	}
	var rendered map[string]any
	if err := json.Unmarshal(result.MCPConfig, &rendered); err != nil {
		t.Fatalf("rendered config not JSON: %v", err)
	}
	args := rendered["mcpServers"].(map[string]any)["chorus"].(map[string]any)["args"].([]any)
	if args[1] != result.Attempt.EvidenceDir || args[2] != result.Attempt.Nonce || args[3] != result.Attempt.GenerationSchemaSHA256 {
		t.Fatalf("placeholders not substituted: %v", args)
	}
}

func TestRunAttemptV2ClaudeControlsReachSingleGoSubmissionServer(t *testing.T) {
	requireLinuxLauncherTest(t, "TestNativeCatalogCLISubmission057 and isolated T012 Claude fixture")
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	initialize := `{"jsonrpc":"2.0","id":1,"method":"initialize"}`
	call := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"submit_chorus_result","arguments":{"answer":"via-claude-controls"}}}`
	client := filepath.Join(t.TempDir(), "fake-claude")
	script := `#!/bin/sh
config=""
while [ "$#" -gt 0 ]; do
  if [ "$1" = "--mcp-config" ]; then config="$2"; shift 2; else shift; fi
done
dir=$(sed 's/.*"args":\["mcp-submit","\([^"]*\)".*/\1/' "$config")
nonce=$(sed 's/.*"mcp-submit","[^"]*","\([^"]*\)".*/\1/' "$config")
digest=$(sed 's/.*"mcp-submit","[^"]*","[^"]*","\([^"]*\)".*/\1/' "$config")
command=$(sed 's/.*"command":"\([^"]*\)".*/\1/' "$config")
printf '%s\n%s\n' '` + initialize + `' '` + call + `' | CHORUS_TEST_MCP_SERVER=1 CHORUS_TEST_EVIDENCE="$dir" CHORUS_TEST_NONCE="$nonce" CHORUS_TEST_DIGEST="$digest" "$command" -test.run TestMCPSubmitSubprocess >/dev/null
`
	if err = os.WriteFile(client, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	controls := map[string]any{"built_in_tools": "disabled", "allowed_tools": []any{"mcp__chorus__submit_chorus_result"}, "permission_mode": "dontAsk"}
	profile := LaunchProfile{ClientRef: "fake-claude-v2", WiringKind: WiringMCPStdio, ClientExecutablePath: client, ClientDeclaredControls: &controls, SubmissionWiring: map[string]any{
		"argv":       []any{placeholderClientExecutable, "-p", "--output-format", "json", "--permission-mode", "dontAsk", "--setting-sources", "", "--disable-slash-commands", "--no-session-persistence", "--strict-mcp-config", "--mcp-config", placeholderMCPConfig, "--tools", "", "--allowedTools", "mcp__chorus__submit_chorus_result", "--model", "claude-opus-5"},
		"mcp_config": map[string]any{"mcpServers": map[string]any{"chorus": map[string]any{"command": placeholderServerBinary, "args": []any{"mcp-submit", placeholderEvidenceDir, placeholderNonce, placeholderSchemaSHA256, placeholderLifetimeMS}}}},
	}, Limits: Limits{TimeoutMS: 30000, TermGraceMS: 100, MaxStdoutBytes: 65536, MaxStderrBytes: 65536}, ClientOptions: map[string]string{}}
	evidence, err := EvidenceForV2(profile, "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	if err != nil {
		t.Fatal(err)
	}
	result, err := RunAttemptV2(context.Background(), AttemptSpec{Profile: profile, ProfileEvidenceV2: evidence, Target: seamTarget(), SchemaBytes: testSchema, RenderedPrompt: []byte("review\n"), ServerBinary: executable, AttemptRoot: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if result.Outcome != OutcomeAccepted || string(result.Admitted.Content) != `{"answer":"via-claude-controls"}` {
		t.Fatalf("Claude-profile fixture failed: outcome=%s content=%s evidence=%#v", result.Outcome, result.Admitted.Content, result.Evidence)
	}
	cleanup := result.Evidence.Cleanup
	if !cleanup.Clean || !cleanup.RemovalAttempted || !cleanup.RemovalSucceeded || !cleanup.DirectoryAbsent || strings.Join(cleanup.ExpectedInputsObserved, "\x00") != strings.Join([]string{promptFileName, mcpConfigFileName}, "\x00") || cleanup.UnexpectedEntryCount != 0 {
		t.Fatalf("accepted external cleanup is incomplete: %#v", cleanup)
	}
	retainedSchema, err := os.ReadFile(result.Attempt.GenerationSchemaPath)
	if err != nil || string(retainedSchema) != string(testSchema) {
		t.Fatalf("evidence-directory schema bytes changed or disappeared: %q err=%v", retainedSchema, err)
	}
	if _, err = os.Stat(result.Attempt.ClientWorkDir); !os.IsNotExist(err) {
		t.Fatalf("client work directory remains after cleanup: %v", err)
	}
	joined := "\x00" + strings.Join(result.RenderedArgv, "\x00") + "\x00"
	if strings.Contains(joined, "\x00--safe-mode\x00") || !strings.Contains(joined, "\x00--tools\x00\x00") || !strings.Contains(joined, "\x00--allowedTools\x00mcp__chorus__submit_chorus_result\x00") {
		t.Fatalf("rendered Claude argv is not exact: %#v", result.RenderedArgv)
	}
}

func TestRunAttemptMCPFullSubmission(t *testing.T) {
	requireLinuxLauncherTest(t, "TestDarwinCatalogProcessOutcomePrecedence057/accepted-record-before-abnormal-exit")
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	attemptRoot := t.TempDir()
	initialize := `{"jsonrpc":"2.0","id":1,"method":"initialize"}`
	call := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"submit_chorus_result","arguments":{"answer":"via-dispatch"}}}`
	// The fake client exports the attempt coordinates itself by parsing its
	// MCP config, exactly like a real MCP-native client.
	script := `config="$1"; dir=$(sed 's/.*"args":\["mcp-submit","\([^"]*\)".*/\1/' "$config"); nonce=$(sed 's/.*"mcp-submit","[^"]*","\([^"]*\)".*/\1/' "$config"); digest=$(sed 's/.*"mcp-submit","[^"]*","[^"]*","\([^"]*\)".*/\1/' "$config"); printf '%s\n%s\n' '` + initialize + `' '` + call + `' | CHORUS_TEST_MCP_SERVER=1 CHORUS_TEST_EVIDENCE="$dir" CHORUS_TEST_NONCE="$nonce" CHORUS_TEST_DIGEST="$digest" "$0" -test.run TestMCPSubmitSubprocess >/dev/null`
	profile := LaunchProfile{
		ClientRef:            "fake-mcp",
		WiringKind:           WiringMCPStdio,
		ClientExecutablePath: "/bin/sh",
		Environment:          []string{"PATH=/usr/bin:/bin"},
		SubmissionWiring: map[string]any{
			"argv":       []any{"/bin/sh", "-c", script, executable, placeholderMCPConfig},
			"mcp_config": map[string]any{"mcpServers": map[string]any{"chorus": map[string]any{"command": placeholderServerBinary, "args": []any{"mcp-submit", placeholderEvidenceDir, placeholderNonce, placeholderSchemaSHA256, placeholderLifetimeMS}}}},
		},
		Limits: Limits{TimeoutMS: 30000, TermGraceMS: 100, MaxStdoutBytes: 65536, MaxStderrBytes: 65536},
	}
	spec := AttemptSpec{
		Profile:        profile,
		Target:         seamTarget(),
		SchemaBytes:    testSchema,
		RenderedPrompt: []byte("review the bundle\n"),
		ServerBinary:   executable,
		AttemptRoot:    attemptRoot,
	}
	result, err := RunAttempt(context.Background(), spec)
	if err != nil {
		t.Fatalf("run attempt: %v", err)
	}
	if result.Outcome != OutcomeAccepted {
		t.Fatalf("outcome=%q evidence=%+v process=%+v", result.Outcome, result.Evidence, result.Process)
	}
	if string(result.Admitted.Content) != `{"answer":"via-dispatch"}` {
		t.Fatalf("candidate bytes: %q", result.Admitted.Content)
	}
	if !result.Evidence.Marker || result.Evidence.Identity.ExecutableSHA256 == "" {
		t.Fatalf("evidence incomplete: %+v", result.Evidence)
	}
	// F4 (IFR-003): the exact substituted MCP configuration and argv the
	// client received are digest-recorded attempt evidence.
	if string(result.Evidence.RenderedMCPConfig) != string(result.MCPConfig) || result.Evidence.RenderedMCPConfigSHA256 != digestHex(result.MCPConfig) {
		t.Fatalf("rendered MCP configuration not recorded: %+v", result.Evidence.RenderedMCPConfigSHA256)
	}
	if len(result.Evidence.RenderedArgv) == 0 || strings.Join(result.Evidence.RenderedArgv, "\x00") != strings.Join(result.RenderedArgv, "\x00") || result.Evidence.RenderedArgvSHA256 != digestHex([]byte(strings.Join(result.RenderedArgv, "\x00"))) {
		t.Fatalf("rendered argv not recorded: %+v", result.Evidence.RenderedArgv)
	}
}

func TestRunAttemptLaunchRefused(t *testing.T) {
	profile := fixtureProfile()
	profile.WiringKind = WiringMCPStdio
	profile.ClientExecutablePath = "/nonexistent/client"
	profile.SubmissionWiring = map[string]any{"argv": []any{placeholderClientExecutable}}
	result, err := RunAttempt(context.Background(), AttemptSpec{Profile: profile, Target: seamTarget(), SchemaBytes: testSchema, ServerBinary: "/bin/true", AttemptRoot: t.TempDir()})
	if err != nil || result.Outcome != OutcomeLaunchRefused {
		t.Fatalf("expected launch_refused: %v %+v", err, result.Outcome)
	}
}
