package inference

import (
	"context"
	"os"
	"testing"
	"time"
)

// The selected client supplies no private lifecycle reporter. Completion must
// come from the actual native owner, not from successful exit or this assertion.
func TestNativeExternalNoReceiptCompletion(t *testing.T) {
	requireLinuxLauncherTest(t, "TestDarwinOwnedSeparateExitAndStreams057 and TestDarwinOwnedDeadlineReportLoss057")
	server, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	controls := map[string]any{}
	profile := LaunchProfile{
		ClientRef:              "native-no-receipt",
		WiringKind:             WiringMCPStdio,
		ClientExecutablePath:   "/bin/true",
		ClientDeclaredControls: &controls,
		SubmissionWiring: map[string]any{
			"argv": []any{"{client_executable}"},
			"mcp_config": map[string]any{"mcpServers": map[string]any{"chorus": map[string]any{
				"command": "{server_binary}",
				"args":    []any{"mcp-submit", "{evidence_dir}", "{nonce}", "{schema_sha256}", "{lifetime_ms}"},
			}}},
		},
		Limits:        Limits{TimeoutMS: 2000, TermGraceMS: 100, MaxStdoutBytes: 4096, MaxStderrBytes: 4096},
		ClientOptions: map[string]string{},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result, err := RunAttemptV2(ctx, AttemptSpec{Profile: profile, SchemaBytes: []byte(`{"type":"object"}`), ServerBinary: server, AttemptRoot: t.TempDir()})
	if err != nil || result.Process == nil || !result.Process.Started || result.Process.ExitCode == nil || *result.Process.ExitCode != 0 || !result.Evidence.Cleanup.Clean {
		t.Fatalf("controlled external execution did not finish: err=%v result=%+v", err, result)
	}
	if result.Outcome != OutcomeWiringFailure {
		t.Fatalf("cleanup must not fabricate a semantic submission: %s", result.Outcome)
	}
	if !result.Cleanup.Established() {
		t.Fatalf("native completion still depends on the absent client receipt: %+v", result.Cleanup)
	}
}
