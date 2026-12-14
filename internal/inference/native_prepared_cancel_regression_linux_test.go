package inference

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Caller cancellation is not socket or helper loss. A future original bound
// permits the actual no-start control, lineage and stream observations to join.
func TestNativeCanceledPreparationRetainsNoStartCustody(t *testing.T) {
	ctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	root := t.TempDir()
	marker := filepath.Join(root, "must-not-start")
	limits := Limits{TimeoutMS: 2000, TermGraceMS: 100, MaxStdoutBytes: 4096, MaxStderrBytes: 4096}
	result, err := runNativeOwned(ctx, []string{"/bin/sh", "-c", "touch '" + marker + "'"}, root, limits, nil, 4096, 4096, "canceled-before-ready", "bounded-client")
	if !errors.Is(err, context.Canceled) || result.start != ownerKnownNoStart || !result.complete || result.process.Started || result.process.ExitCode != nil || result.process.ExitSignal != "" {
		t.Fatalf("cancellation discarded intact no-start custody: err=%v result=%+v", err, result)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("selected client entered despite pre-READY cancellation: %v", err)
	}
	server, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	controls := map[string]any{}
	profile := LaunchProfile{ClientRef: "canceled-native-producer", WiringKind: WiringMCPStdio, ClientExecutablePath: "/bin/true", ClientDeclaredControls: &controls, Limits: limits, ClientOptions: map[string]string{}, SubmissionWiring: map[string]any{
		"argv":       []any{"{client_executable}"},
		"mcp_config": map[string]any{"mcpServers": map[string]any{"chorus": map[string]any{"command": "{server_binary}", "args": []any{"mcp-submit", "{evidence_dir}", "{nonce}", "{schema_sha256}", "{lifetime_ms}"}}}},
	}}
	produced, err := RunAttemptV2(ctx, AttemptSpec{Profile: profile, SchemaBytes: []byte(`{"type":"object"}`), ServerBinary: server, AttemptRoot: t.TempDir()})
	if err != nil || !produced.Cleanup.Established() || produced.Process != nil || !produced.Evidence.Cleanup.Clean {
		t.Fatalf("producer discarded complete no-start facts for cancellation: err=%v cleanup=%+v process=%+v", err, produced.Cleanup, produced.Process)
	}
}
