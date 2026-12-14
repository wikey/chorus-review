package inference

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

func Test056MCPLifetimeDecode(t *testing.T) {
	maximum := int64(^uint64(0)>>1) / int64(time.Millisecond)
	for _, tc := range []struct {
		token string
		want  time.Duration
		valid bool
	}{
		{"1", time.Millisecond, true}, {"+5", 5 * time.Millisecond, true}, {"3630000", 3630000 * time.Millisecond, true}, {"3630001", 3630001 * time.Millisecond, true},
		{strconv.FormatInt(maximum, 10), time.Duration(maximum) * time.Millisecond, true},
		{strconv.FormatInt(maximum+1, 10), 0, false}, {"9223372036854775808", 0, false}, {"0", 0, false}, {"-1", 0, false}, {"1.5", 0, false}, {" 5", 0, false}, {"5 ", 0, false}, {"5ms", 0, false}, {"", 0, false},
	} {
		t.Run(tc.token, func(t *testing.T) {
			got, err := ParseMCPServerArgs([]string{"/unusable-schema", "nonce", "digest", tc.token})
			if (err == nil) != tc.valid || tc.valid && got.Lifetime != tc.want {
				t.Fatalf("token=%q config=%+v err=%v", tc.token, got, err)
			}
		})
	}
}

type timer056 struct{ stopped bool }

func (t *timer056) Stop() bool { t.stopped = true; return true }

func Test056MCPServingTimer(t *testing.T) {
	attempt, err := PrepareAttempt(t.TempDir(), []byte(`{"type":"object"}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, ms := range []string{"1", "3630000", "3630001", strconv.FormatInt(int64(^uint64(0)>>1)/int64(time.Millisecond), 10)} {
		t.Run(ms, func(t *testing.T) {
			config, err := ParseMCPServerArgs([]string{attempt.EvidenceDir, attempt.Nonce, attempt.GenerationSchemaSHA256, ms})
			if err != nil {
				t.Fatal(err)
			}
			var recorded time.Duration
			calls := 0
			timer := &timer056{}
			code := runMCPServerWithTimer(config, strings.NewReader(""), io.Discard, func(d time.Duration, f func()) mcpServerTimer {
				if f == nil {
					t.Fatal("nil expiry action")
				}
				calls++
				recorded = d
				return timer
			})
			if code != 0 || calls != 1 || recorded != config.Lifetime || !timer.stopped {
				t.Fatalf("timer=%v calls=%d stopped=%v code=%d", recorded, calls, timer.stopped, code)
			}
		})
	}
	bad := MCPServerConfig{EvidenceDir: t.TempDir(), Nonce: "nonce", SchemaSHA256: "wrong", Lifetime: time.Second}
	calls := 0
	if code := runMCPServerWithTimer(bad, strings.NewReader(""), io.Discard, func(time.Duration, func()) mcpServerTimer { calls++; return &timer056{} }); code != 1 || calls != 0 {
		t.Fatalf("invalid schema started timer: %d %d", code, calls)
	}
}

func Test056GeneratedMCPLifetime(t *testing.T) {
	requireLinuxLauncherTest(t, "TestDarwinCatalogGeneratedMCPLifetime057")
	// This over-ceiling sentinel is rendered only and is never dispatched.
	sentinel := AttemptSpec{Profile: LaunchProfile{Limits: Limits{TimeoutMS: 3600001}}}
	if got := sentinel.placeholders(Attempt{}, "", "")[placeholderLifetimeMS]; got != "3600001" {
		t.Fatalf("sentinel was normalized: %s", got)
	}
	template := map[string]any{"mcpServers": map[string]any{"chorus": map[string]any{"command": placeholderServerBinary, "args": []any{"mcp-submit", placeholderEvidenceDir, placeholderNonce, placeholderSchemaSHA256, placeholderLifetimeMS}}}}
	profile := processV2ExternalProfile("/bin/true", []any{placeholderClientExecutable}, 3600000)
	profile.Limits.TermGraceMS = 30000
	profile.SubmissionWiring["mcp_config"] = template
	evidence, err := EvidenceForV2(profile, "sha256:"+strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	spec := AttemptSpec{ServerBinary: "/server", Target: seamTarget(), SchemaBytes: testSchema, Profile: profile, ProfileEvidenceV2: evidence}
	var prior string
	for _, clipped := range []bool{false, true} {
		ctx := context.Background()
		cancel := func() {}
		if clipped {
			ctx, cancel = context.WithTimeout(ctx, 5*time.Second)
		}
		spec.AttemptRoot = t.TempDir()
		result, err := RunAttemptV2(ctx, spec)
		cancel()
		if err != nil || result.Process == nil || !result.Process.Started {
			t.Fatalf("actual attempt: %+v %v", result, err)
		}
		rendered := result.MCPConfig
		var config struct {
			Servers map[string]struct {
				Command string   `json:"command"`
				Args    []string `json:"args"`
			} `json:"mcpServers"`
		}
		if err := json.Unmarshal(rendered, &config); err != nil {
			t.Fatal(err)
		}
		server := config.Servers["chorus"]
		if server.Command != spec.ServerBinary || len(server.Args) != 5 || server.Args[0] != "mcp-submit" || server.Args[1] != result.Attempt.EvidenceDir || server.Args[2] != result.Attempt.Nonce || server.Args[3] != result.Attempt.GenerationSchemaSHA256 || server.Args[4] != "3630000" {
			t.Fatalf("rendered server: %+v", server)
		}
		if prior != "" && prior != server.Args[4] {
			t.Fatalf("caller deadline changed lifetime: %s vs %s", prior, server.Args[4])
		}
		prior = server.Args[4]
		parsed, err := ParseMCPServerArgs(server.Args[1:])
		if err != nil || parsed.Lifetime != 3630000*time.Millisecond {
			t.Fatalf("rendered argv parse: %+v %v", parsed, err)
		}
		var requested time.Duration
		timer := &timer056{}
		code := runMCPServerWithTimer(parsed, strings.NewReader(""), io.Discard, func(d time.Duration, f func()) mcpServerTimer { requested = d; return timer })
		if code != 0 || requested != parsed.Lifetime || !timer.stopped {
			t.Fatalf("rendered argv serving timer: code=%d duration=%v stopped=%v", code, requested, timer.stopped)
		}
	}
}

// The helper keeps stdin open after initialization so exit 2 identifies the
// real serving timer rather than EOF or argument refusal.
func Test056MCPLifetimeSubprocess(t *testing.T) {
	if os.Getenv("CHORUS_056_MCP_HELPER") == "1" {
		config, err := ParseMCPServerArgs(os.Args[len(os.Args)-4:])
		if err != nil {
			os.Exit(3)
		}
		os.Exit(RunMCPServer(config, os.Stdin, os.Stdout))
	}
	attempt, err := PrepareAttempt(t.TempDir(), []byte(`{"type":"object"}`))
	if err != nil {
		t.Fatal(err)
	}
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, "-test.run=^Test056MCPLifetimeSubprocess$", "--", attempt.EvidenceDir, attempt.Nonce, attempt.GenerationSchemaSHA256, "500")
	cmd.Env = append(os.Environ(), "CHORUS_056_MCP_HELPER=1")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer stdin.Close()
	if _, err = fmt.Fprintln(stdin, `{"jsonrpc":"2.0","id":1,"method":"initialize"}`); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil || !strings.Contains(line, `"protocolVersion"`) {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatalf("no initialize: %q %v %s", line, err, stderr.String())
	}
	err = cmd.Wait()
	var exit *exec.ExitError
	if !errorsAsExit056(err, &exit) || exit.ExitCode() != 2 || ctx.Err() != nil {
		t.Fatalf("timer exit: %v context=%v stderr=%s", err, ctx.Err(), stderr.String())
	}
}

func errorsAsExit056(err error, out **exec.ExitError) bool {
	value, ok := err.(*exec.ExitError)
	if ok {
		*out = value
	}
	return ok
}
