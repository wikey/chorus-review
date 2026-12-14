package inference

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func shimPaths(t *testing.T) (node, shim, harness string) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node unavailable; shim journeys run where the Node gate runs")
	}
	_, file, _, _ := runtime.Caller(0)
	shim = filepath.Join(filepath.Dir(file), "..", "..", "executors", "pi-shim", "extension.mjs")
	harness = filepath.Join(filepath.Dir(file), "testdata", "fake-pi-harness.mjs")
	return node, shim, harness
}

// shimWorkDir writes the rendered chorus-mcp-config.json exactly the way the
// wiring render does and returns the working directory to run the client
// from — the only transport source the shim may read.
func shimWorkDir(t *testing.T, command string, args []string) string {
	t.Helper()
	dir := t.TempDir()
	rendered, err := json.Marshal(map[string]any{"mcpServers": map[string]any{"chorus": map[string]any{"command": command, "args": args}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "chorus-mcp-config.json"), rendered, 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func canonicalServerArgs(attempt Attempt, lifetimeMS int) []string {
	return []string{"mcp-submit", attempt.EvidenceDir, attempt.Nonce, attempt.GenerationSchemaSHA256, strconv.Itoa(lifetimeMS)}
}

// poisonedEnv carries retired transport names with hostile values: the shim
// must ignore inherited environment coordinates entirely (spec 032 retires
// the names; spec 031 conforms).
func poisonedEnv() []string {
	return append(os.Environ(),
		`CHORUS_MCP_SERVER_ARGV=["/nonexistent/poisoned-server"]`,
		"CHORUS_ATTEMPT_EVIDENCE_DIR=/nonexistent/poisoned-evidence")
}

// writeServerScript materializes an executable fake submission server.
func writeServerScript(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fake-submission-server")
	if err := os.WriteFile(path, []byte("#!/usr/bin/env node\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// processHoldingToken reports whether any live process (other than this one)
// carries token in its command line — the PID-level custody probe.
func processHoldingToken(t *testing.T, token string) bool {
	t.Helper()
	entries, err := os.ReadDir("/proc")
	if err != nil {
		t.Fatal(err)
	}
	self := strconv.Itoa(os.Getpid())
	for _, entry := range entries {
		if !entry.IsDir() || entry.Name() == self {
			continue
		}
		if _, err := strconv.Atoi(entry.Name()); err != nil {
			continue
		}
		cmdline, err := os.ReadFile(filepath.Join("/proc", entry.Name(), "cmdline"))
		if err != nil {
			continue
		}
		if strings.Contains(string(cmdline), token) {
			return true
		}
	}
	return false
}

func waitProcessGone(t *testing.T, token string) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("PID-level custody probe uses /proc")
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if !processHoldingToken(t, token) {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("a process still holds %q after the client exited", token)
}

// Journey 7: the Pi forwarder shim reads its transport from the rendered
// working-directory configuration (never the environment), reaches the
// identical Go server, validator, and record writer as every other client;
// the shim writes nothing and decides nothing.
func TestJourney7PiForwarderShim(t *testing.T) {
	node, shim, harness := shimPaths(t)
	attempt := fixtureAttempt(t)
	testExecutable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	workDir := shimWorkDir(t, testExecutable, canonicalServerArgs(attempt, 60000))
	args, _ := json.Marshal(map[string]any{"answer": "via-pi-forwarder"})
	command := exec.Command(node, harness, shim, string(args))
	command.Dir = workDir
	command.Env = poisonedEnv()
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("harness failed: %v\n%s", err, output)
	}
	if string(output) != neutralToolResultText {
		t.Fatalf("terminal text not forwarded verbatim: %q", output)
	}
	admitted, err := ReadRecord(attempt.EvidenceDir, attempt.Nonce, attempt.GenerationSchemaSHA256)
	if err != nil || admitted.AdmissionResult != AdmissionAccepted {
		t.Fatalf("admission through forwarder failed: %v %+v", err, admitted)
	}
	if admitted.Record.Writer != WriterMCPStdioServer {
		t.Fatalf("record writer must be the Go server, got %q", admitted.Record.Writer)
	}
	var value map[string]string
	_ = json.Unmarshal(admitted.Content, &value)
	if value["answer"] != "via-pi-forwarder" {
		t.Fatalf("candidate bytes not identical: %q", admitted.Content)
	}
	marker, _ := ReadStartedMarker(attempt.EvidenceDir, attempt.Nonce)
	if !marker {
		t.Fatal("server marker missing via forwarder path")
	}
}

// Two concurrent attempts prove that each Pi process resolves only the config,
// nonce, evidence directory, and server argv in its own cwd. Retired inherited
// coordinates are deliberately poisoned in both children.
func TestPiShimConcurrentAttemptIsolation(t *testing.T) {
	node, shim, harness := shimPaths(t)
	testExecutable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	type isolated struct {
		attempt Attempt
		workDir string
		answer  string
		output  []byte
		err     error
	}
	cases := []*isolated{}
	for _, answer := range []string{"isolated-alpha", "isolated-beta"} {
		attempt := fixtureAttempt(t)
		cases = append(cases, &isolated{attempt: attempt, workDir: shimWorkDir(t, testExecutable, canonicalServerArgs(attempt, 60000)), answer: answer})
	}
	var group sync.WaitGroup
	for _, tc := range cases {
		group.Add(1)
		go func(tc *isolated) {
			defer group.Done()
			args, _ := json.Marshal(map[string]any{"answer": tc.answer})
			command := exec.Command(node, harness, shim, string(args))
			command.Dir = tc.workDir
			command.Env = poisonedEnv()
			tc.output, tc.err = command.CombinedOutput()
		}(tc)
	}
	group.Wait()
	for _, tc := range cases {
		if tc.err != nil || string(tc.output) != neutralToolResultText {
			t.Fatalf("isolated attempt %s failed: %v %s", tc.answer, tc.err, tc.output)
		}
		admitted, readErr := ReadRecord(tc.attempt.EvidenceDir, tc.attempt.Nonce, tc.attempt.GenerationSchemaSHA256)
		if readErr != nil {
			t.Fatalf("isolated attempt %s record: %v", tc.answer, readErr)
		}
		var value map[string]string
		_ = json.Unmarshal(admitted.Content, &value)
		if value["answer"] != tc.answer {
			t.Fatalf("attempt crossed cwd boundary: want %q got %q", tc.answer, admitted.Content)
		}
	}
}

// Journey 3 handshake cases: a handshake failure before the marker commit
// terminates the client itself (Pi treats a factory rejection as a
// non-fatal load error) and leaves no marker and no record. The
// initialize-error server lingers on purpose so the load-error path proves
// the shim kills its child before exiting.
func TestPiShimHandshakeFailureTerminatesClient(t *testing.T) {
	node, shim, harness := shimPaths(t)
	initErrorServer := writeServerScript(t,
		`process.stdin.once("data", () => { process.stdout.write(JSON.stringify({jsonrpc: "2.0", id: 1, error: {code: -32000, message: "initialize refused"}}) + "\n"); });
setInterval(() => {}, 1000);
`)
	eofServer := writeServerScript(t, "process.exit(0);\n")
	cases := map[string]struct {
		command     string
		custodyScan bool
	}{
		"spawn_failure":    {command: "/nonexistent/chorus-submission-server"},
		"initialize_error": {command: initErrorServer, custodyScan: true},
		"pre_ready_eof":    {command: eofServer},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			attempt := fixtureAttempt(t)
			workDir := shimWorkDir(t, tc.command, canonicalServerArgs(attempt, 60000))
			command := exec.Command(node, harness, shim, "--load-only")
			command.Dir = workDir
			command.Env = poisonedEnv()
			output, runErr := command.CombinedOutput()
			exitCode := command.ProcessState.ExitCode()
			if runErr == nil || exitCode != 1 {
				t.Fatalf("handshake failure did not terminate the client: exit=%d output=%s", exitCode, output)
			}
			if !containsToken(string(output), "handshake failed") {
				t.Fatalf("termination did not name the handshake: %s", output)
			}
			marker, _ := ReadStartedMarker(attempt.EvidenceDir, attempt.Nonce)
			if marker {
				t.Fatal("marker present despite failed handshake")
			}
			if _, err := ReadRecord(attempt.EvidenceDir, attempt.Nonce, attempt.GenerationSchemaSHA256); err == nil {
				t.Fatal("record present despite failed handshake")
			}
			if tc.custodyScan {
				// The lingering server must be gone: the load-error path
				// kills the child before terminating the client.
				waitProcessGone(t, attempt.EvidenceDir)
			}
		})
	}
}

// Pre-initialize load exceptions must reach the same fatal path: a missing
// or malformed rendered configuration, or a missing generation schema,
// throws before the handshake and must still terminate the client — Pi
// would otherwise continue inference without the channel (IFR-001 F2).
func TestPiShimLoadConfigurationFailureTerminatesClient(t *testing.T) {
	node, shim, harness := shimPaths(t)
	testExecutable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	prepare := map[string]func(t *testing.T) string{
		"missing_config": func(t *testing.T) string {
			return t.TempDir()
		},
		"malformed_config": func(t *testing.T) string {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "chorus-mcp-config.json"), []byte("{"), 0o600); err != nil {
				t.Fatal(err)
			}
			return dir
		},
		"transport_shape_missing": func(t *testing.T) string {
			dir := t.TempDir()
			rendered, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{"chorus": map[string]any{"command": "relative-command", "args": []string{}}}})
			if err := os.WriteFile(filepath.Join(dir, "chorus-mcp-config.json"), rendered, 0o600); err != nil {
				t.Fatal(err)
			}
			return dir
		},
		"missing_schema": func(t *testing.T) string {
			return shimWorkDir(t, testExecutable, []string{"mcp-submit", t.TempDir(), "nonce", "digest", "60000"})
		},
	}
	for name, workDirFor := range prepare {
		t.Run(name, func(t *testing.T) {
			command := exec.Command(node, harness, shim, "--load-only")
			command.Dir = workDirFor(t)
			command.Env = poisonedEnv()
			output, runErr := command.CombinedOutput()
			exitCode := command.ProcessState.ExitCode()
			if runErr == nil || exitCode != 1 {
				t.Fatalf("load failure did not terminate the client: exit=%d output=%s", exitCode, output)
			}
			if !containsToken(string(output), "handshake failed") {
				t.Fatalf("termination did not name the handshake: %s", output)
			}
		})
	}
}

// Overlapping tool calls: the first settlement must not unref the child
// while the second request is pending (IFR-001 F3). The pacing server delays
// only the second call's response; without counted refs the client exits
// with no live handles before that response arrives.
func TestPiShimOverlappingRequestsKeepChildReferenced(t *testing.T) {
	node, shim, harness := shimPaths(t)
	attempt := fixtureAttempt(t)
	pacingServer := writeServerScript(t, `let calls = 0; let buffered = "";
process.stdin.on("data", (chunk) => {
  buffered += chunk;
  let index;
  while ((index = buffered.indexOf("\n")) >= 0) {
    const line = buffered.slice(0, index);
    buffered = buffered.slice(index + 1);
    if (!line) continue;
    const message = JSON.parse(line);
    const reply = JSON.stringify({ jsonrpc: "2.0", id: message.id, result: { content: [{ type: "text", text: "call-" + message.id }] } }) + "\n";
    if (message.method === "tools/call" && ++calls === 2) setTimeout(() => process.stdout.write(reply), 300);
    else process.stdout.write(reply);
  }
});
process.stdin.on("end", () => process.exit(0));
`)
	workDir := shimWorkDir(t, pacingServer, canonicalServerArgs(attempt, 60000))
	args, _ := json.Marshal(map[string]any{"answer": "overlap"})
	command := exec.Command(node, harness, shim, "--two-calls", string(args))
	command.Dir = workDir
	command.Env = poisonedEnv()
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("overlapping requests failed: %v\n%s", err, output)
	}
	if string(output) != "call-2|call-3" {
		t.Fatalf("second pending response lost (premature unref): %q", output)
	}
}

// Post-commit death: the handshake committed the marker at load; the server
// dies before the tool call, so the attempt ends with a marker and no
// record — the no_submission class, never a fallback trigger.
func TestPiShimPostCommitServerDeathLeavesMarkerWithoutRecord(t *testing.T) {
	node, shim, harness := shimPaths(t)
	attempt := fixtureAttempt(t)
	testExecutable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// The real server self-terminates at its lifetime (700ms); the harness
	// calls the tool only afterwards.
	workDir := shimWorkDir(t, testExecutable, canonicalServerArgs(attempt, 700))
	args, _ := json.Marshal(map[string]any{"answer": "too-late"})
	command := exec.Command(node, harness, shim, "--call-after=1500", string(args))
	command.Dir = workDir
	command.Env = poisonedEnv()
	output, runErr := command.CombinedOutput()
	if runErr == nil || command.ProcessState.ExitCode() != 3 {
		t.Fatalf("post-commit death case did not fail the tool call: exit=%d output=%s", command.ProcessState.ExitCode(), output)
	}
	marker, _ := ReadStartedMarker(attempt.EvidenceDir, attempt.Nonce)
	if !marker {
		t.Fatal("marker missing: the handshake committed before the death")
	}
	if _, err := ReadRecord(attempt.EvidenceDir, attempt.Nonce, attempt.GenerationSchemaSHA256); err == nil {
		t.Fatal("record present despite server death before the call")
	}
	if outcome := ResolveOutcome(ResolutionInput{MarkerPresent: true, RecordState: RecordAbsent}); outcome != OutcomeNoSubmission {
		t.Fatalf("post-commit death classification = %q", outcome)
	}
}

// Journey 6: with a healthy server the marker exists after extension load and
// before any tool call, and a no-tool client exits promptly on its own — the
// shim leaves no live handles, and the server terminates on stdin EOF (the
// PID-level custody proof). A post-handshake attempt with no submission
// classifies no_submission.
func TestPiShimLoadOnlyMarkerBeforeToolCallAndPromptExit(t *testing.T) {
	node, shim, harness := shimPaths(t)
	attempt := fixtureAttempt(t)
	testExecutable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	workDir := shimWorkDir(t, testExecutable, canonicalServerArgs(attempt, 60000))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, node, harness, shim, "--load-only")
	command.Dir = workDir
	command.Env = poisonedEnv()
	output, runErr := command.CombinedOutput()
	if runErr != nil || string(output) != "loaded" {
		t.Fatalf("load-only run failed (a hang here is a child-custody defect): %v %s", runErr, output)
	}
	marker, _ := ReadStartedMarker(attempt.EvidenceDir, attempt.Nonce)
	if !marker {
		t.Fatal("marker missing after load, before any tool call")
	}
	if _, err := ReadRecord(attempt.EvidenceDir, attempt.Nonce, attempt.GenerationSchemaSHA256); err == nil {
		t.Fatal("record present without a tool call")
	}
	// EOF custody: the spawned server (its argv names the evidence dir) must
	// be gone once the client has exited, well before its lifetime cap.
	waitProcessGone(t, attempt.EvidenceDir)
	if outcome := ResolveOutcome(ResolutionInput{MarkerPresent: true, RecordState: RecordAbsent}); outcome != OutcomeNoSubmission {
		t.Fatalf("post-handshake no-call classification = %q", outcome)
	}
}

// These finite hosts observe their one real ChildProcess close event and
// destroyed pipes. They do not characterize an installed Pi/provider route.
func TestPiShimShutdownJoinsOwnedTransport(t *testing.T) {
	node, shim, harness := shimPaths(t)
	for _, mode := range []string{"idle", "pending", "abort-error", "closed", "registration-failure"} {
		t.Run(mode, func(t *testing.T) {
			attempt := fixtureAttempt(t)
			server := writeServerScript(t, `let buffered = "";
setTimeout(() => process.exit(22), Number(process.argv[6]));
process.stdin.on("data", (chunk) => {
  buffered += chunk;
  let index;
  while ((index = buffered.indexOf("\n")) >= 0) {
    const line = buffered.slice(0, index); buffered = buffered.slice(index + 1);
    if (!line) continue;
    const message = JSON.parse(line);
    if (message.method === "initialize") {
      process.stdout.write(JSON.stringify({jsonrpc: "2.0", id: message.id, result: {}}) + "\n");
      if (process.argv[7] === "closed") setTimeout(() => process.exit(0), 20);
    }
    // A tools/call is deliberately held until stdin EOF or the finite cap.
  }
});
process.stdin.on("end", () => setTimeout(() => process.exit(0), 150));
`)
			serverArgs := append(canonicalServerArgs(attempt, 1500), mode)
			flag := "--shutdown-" + mode
			if mode == "registration-failure" {
				// Exercise the actual Go MCP server and fatal registration tail.
				var err error
				server, err = os.Executable()
				if err != nil {
					t.Fatal(err)
				}
				serverArgs = canonicalServerArgs(attempt, 1500)
				flag = "--registration-failure"
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			command := exec.CommandContext(ctx, node, harness, shim, flag)
			command.Dir = shimWorkDir(t, server, serverArgs)
			command.Env = poisonedEnv()
			output, err := command.CombinedOutput()
			if mode == "registration-failure" {
				if err == nil || command.ProcessState == nil || command.ProcessState.ExitCode() != 1 ||
					!strings.Contains(string(output), "handshake failed: controlled registration refusal") {
					t.Fatalf("fatal factory exit lost primary error or preceded child join: %v %s", err, output)
				}
				marker, _ := ReadStartedMarker(attempt.EvidenceDir, attempt.Nonce)
				if !marker {
					t.Fatal("registration refusal lost committed handshake marker")
				}
			} else if err != nil || string(output) != "shutdown_joined" {
				t.Fatalf("local shutdown did not join owned transport: %v %s", err, output)
			}
			if _, err := ReadRecord(attempt.EvidenceDir, attempt.Nonce, attempt.GenerationSchemaSHA256); err == nil {
				t.Fatal("shutdown manufactured a submission")
			}
		})
	}
}

// The shim lint: no validation, projection, write, or environment-transport
// authority in the forwarder source (SC-002 supporting check; spec 032
// retires the environment coordinate names).
func TestPiShimCarriesNoAuthority(t *testing.T) {
	_, file, _, _ := runtime.Caller(0)
	source, err := os.ReadFile(filepath.Join(filepath.Dir(file), "..", "..", "executors", "pi-shim", "extension.mjs"))
	if err != nil {
		t.Fatal(err)
	}
	code := ""
	for _, line := range splitLines(string(source)) {
		if trimmed := trimSpaceLeft(line); len(trimmed) >= 2 && trimmed[:2] == "//" {
			continue
		}
		code += line + "\n"
	}
	for _, forbidden := range []string{"writeFileSync", "createWriteStream", "appendFile", "jsonschema", "ajv", "validate(", "sha256", "createHash", "admission", "CHORUS_MCP_SERVER_ARGV", "CHORUS_ATTEMPT_EVIDENCE_DIR", "process.env"} {
		if containsToken(code, forbidden) {
			t.Fatalf("shim contains forbidden capability %q", forbidden)
		}
	}
}

func splitLines(source string) []string {
	var lines []string
	start := 0
	for i := 0; i < len(source); i++ {
		if source[i] == '\n' {
			lines = append(lines, source[start:i])
			start = i + 1
		}
	}
	return append(lines, source[start:])
}

func trimSpaceLeft(line string) string {
	for len(line) > 0 && (line[0] == ' ' || line[0] == '\t') {
		line = line[1:]
	}
	return line
}

func containsToken(source, token string) bool {
	return len(source) > 0 && len(token) > 0 && (stringIndex(source, token) >= 0)
}

func stringIndex(haystack, needle string) int {
	for i := 0; i+len(needle) <= len(haystack); i++ {
		if haystack[i:i+len(needle)] == needle {
			return i
		}
	}
	return -1
}
