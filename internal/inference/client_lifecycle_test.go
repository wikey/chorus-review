package inference

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func buildLifecycleExecutables(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	for name, pkg := range map[string]string{"client": "./internal/inference/testdata/fakeclient", "server": "./cmd/chorus-review"} {
		ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
		command := exec.CommandContext(ctx, "go", "build", "-mod=readonly", "-o", filepath.Join(root, name), pkg)
		command.Dir = filepath.Join("..", "..")
		output, err := command.CombinedOutput()
		cancel()
		if err != nil {
			t.Fatalf("build %s: %v\n%s", name, err, output)
		}
	}
	return filepath.Join(root, "client"), filepath.Join(root, "server")
}

func lifecycleSpec(t *testing.T, client, server string) AttemptSpec {
	t.Helper()
	profile := processV2ExternalProfile(client, []any{placeholderClientExecutable, placeholderMCPConfig}, 5000)
	profile.SubmissionWiring["stdin_source"] = "executor_request"
	evidence, err := EvidenceForV2(profile, "sha256:"+strings.Repeat("c", 64))
	if err != nil {
		t.Fatal(err)
	}
	return AttemptSpec{Profile: profile, ProfileEvidenceV2: evidence, SchemaBytes: []byte(`{"type":"object"}`), EnvelopeBytes: []byte(`{"role_id":"finite"}`), ServerBinary: server, AttemptRoot: t.TempDir()}
}

func TestClientLifecycleServerConfig(t *testing.T) {
	attempt := Attempt{EvidenceDir: "/owned/evidence", Nonce: strings.Repeat("a", 32), GenerationSchemaSHA256: "sha256:" + strings.Repeat("b", 64)}
	limits := Limits{TimeoutMS: 1000, TermGraceMS: 5}
	server := "/owned/product"
	args := []string{"mcp-submit", attempt.EvidenceDir, attempt.Nonce, attempt.GenerationSchemaSHA256, "1005"}
	encode := func(command string, arguments []string, extra bool) []byte {
		entry := map[string]any{"command": command, "args": arguments}
		if extra {
			entry["env"] = map[string]string{"UNCHARACTERIZED": "true"}
		}
		raw, err := json.Marshal(map[string]any{"mcpServers": map[string]any{"chorus": entry}})
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	good := encode(server, args, false)
	if !finiteMCPServerConfig(good, server, attempt, limits) {
		t.Fatal("own product MCP invocation lost its source graph")
	}
	cases := map[string][]byte{
		"missing":                     nil,
		"other command":               encode("/other/server", args, false),
		"other arguments":             encode(server, []string{"other"}, false),
		"uncharacterized environment": encode(server, args, true),
		"multiple values":             append(append([]byte(nil), good...), []byte(" {}")...),
		"multiple servers":            []byte(`{"mcpServers":{"one":{"command":"/owned/product","args":[]},"two":{"command":"/other","args":[]}}}`),
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			if finiteMCPServerConfig(raw, server, attempt, limits) {
				t.Fatal("uncharacterized configured server accepted")
			}
		})
	}
}

func TestClientLifecycleServerWorkSubprocess(t *testing.T) {
	if len(os.Args) < 3 || os.Args[len(os.Args)-2] != "--owned-server-work" {
		t.Skip("owned delegated-work subprocess only")
	}
	root := os.Args[len(os.Args)-1]
	deadline := time.Now().Add(30 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(root, "release")); err == nil {
			return
		}
		if _, err := os.Stat(filepath.Join(root, "start")); err == nil {
			if err := os.WriteFile(filepath.Join(root, "active"), []byte("active"), 0600); err != nil {
				os.Exit(90)
			}
		}
		if time.Now().After(deadline) {
			os.Exit(91)
		}
		time.Sleep(time.Millisecond)
	}
}
