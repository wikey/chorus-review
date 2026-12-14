package inference

import (
	"bufio"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeMCPClient struct {
	writer  io.Writer
	scanner *bufio.Scanner
	next    int
}

func newFakeClient(writer io.Writer, reader io.Reader) *fakeMCPClient {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 64<<10), 16<<20)
	return &fakeMCPClient{writer: writer, scanner: scanner}
}

func (c *fakeMCPClient) call(t *testing.T, method string, params any) map[string]any {
	t.Helper()
	c.next++
	payload := map[string]any{"jsonrpc": "2.0", "id": c.next, "method": method}
	if params != nil {
		payload["params"] = params
	}
	encoded, _ := json.Marshal(payload)
	if _, err := c.writer.Write(append(encoded, '\n')); err != nil {
		t.Fatalf("client write: %v", err)
	}
	if !c.scanner.Scan() {
		t.Fatalf("no response to %s", method)
	}
	var response map[string]any
	if err := json.Unmarshal(c.scanner.Bytes(), &response); err != nil {
		t.Fatalf("bad response: %v", err)
	}
	return response
}

func (c *fakeMCPClient) notify(t *testing.T, method string) {
	t.Helper()
	encoded, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": method})
	if _, err := c.writer.Write(append(encoded, '\n')); err != nil {
		t.Fatal(err)
	}
}

func startInProcessServer(t *testing.T, attempt Attempt) (*fakeMCPClient, func()) {
	t.Helper()
	clientToServer, serverIn := io.Pipe()
	serverOut, serverToClient := io.Pipe()
	var wait sync.WaitGroup
	wait.Add(1)
	go func() {
		defer wait.Done()
		RunMCPServer(MCPServerConfig{EvidenceDir: attempt.EvidenceDir, Nonce: attempt.Nonce, SchemaSHA256: attempt.GenerationSchemaSHA256, Lifetime: time.Minute}, clientToServer, serverToClient)
		serverToClient.Close()
	}()
	client := newFakeClient(serverIn, serverOut)
	return client, func() { serverIn.Close(); wait.Wait() }
}

// Journey 6: an MCP-native fake client completes the accepted journey through
// the real handshake, and additive unknown vocabulary does not disturb it.
func TestJourney6MCPNativeAcceptedWithAdditiveVocabulary(t *testing.T) {
	attempt := fixtureAttempt(t)
	client, shutdown := startInProcessServer(t, attempt)
	defer shutdown()
	initialize := client.call(t, "initialize", map[string]any{"protocolVersion": MCPProtocolRevision, "capabilities": map[string]any{}})
	result := initialize["result"].(map[string]any)
	if result["protocolVersion"] != MCPProtocolRevision {
		t.Fatalf("protocol revision mismatch: %v", result)
	}
	marker, revision := ReadStartedMarker(attempt.EvidenceDir, attempt.Nonce)
	if !marker || revision != MCPProtocolRevision {
		t.Fatalf("started marker missing after initialize")
	}
	client.notify(t, "notifications/initialized")
	listed := client.call(t, "tools/list", nil)
	tools := listed["result"].(map[string]any)["tools"].([]any)
	if len(tools) != 1 || tools[0].(map[string]any)["name"] != SubmissionToolName || tools[0].(map[string]any)["description"] != "Submit the one complete Chorus result for this assignment." {
		t.Fatalf("tool surface not restricted: %v", tools)
	}
	// Additive future vocabulary: an unknown method must not disturb serving.
	unknown := client.call(t, "future/telemetry", map[string]any{"model": "fake"})
	if unknown["error"] == nil {
		t.Fatalf("unknown method should return method-not-found")
	}
	args := map[string]any{"answer": "via-mcp"}
	call := client.call(t, "tools/call", map[string]any{"name": SubmissionToolName, "arguments": args})
	text := call["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"]
	if text != "Chorus result recorded." {
		t.Fatalf("tool result not neutral: %v", text)
	}
	admitted, err := ReadRecord(attempt.EvidenceDir, attempt.Nonce, attempt.GenerationSchemaSHA256)
	if err != nil || admitted.AdmissionResult != AdmissionAccepted {
		t.Fatalf("admission failed: %v %+v", err, admitted)
	}
	expected, _ := json.Marshal(args)
	if string(admitted.Content) != string(expected) {
		t.Fatalf("candidate bytes differ: %q vs %q", admitted.Content, expected)
	}
	if admitted.Record.Writer != WriterMCPStdioServer {
		t.Fatalf("writer identity wrong: %q", admitted.Record.Writer)
	}
}

// The neutral terminal result is identical for invalid and duplicate
// submissions; admission facts still distinguish them.
func TestNeutralResultForInvalidAndDuplicate(t *testing.T) {
	attempt := fixtureAttempt(t)
	client, shutdown := startInProcessServer(t, attempt)
	defer shutdown()
	client.call(t, "initialize", nil)
	invalidArgs := map[string]any{"wrong": true}
	invalid := client.call(t, "tools/call", map[string]any{"name": SubmissionToolName, "arguments": invalidArgs})
	first, err := ReadRecord(attempt.EvidenceDir, attempt.Nonce, attempt.GenerationSchemaSHA256)
	if err != nil {
		t.Fatal(err)
	}
	exactInvalid, _ := json.Marshal(invalidArgs)
	if first.AdmissionResult != AdmissionSchemaInvalid || string(first.Content) != string(exactInvalid) {
		t.Fatalf("invalid bytes/admission changed: %+v %q", first, first.Content)
	}
	valid := client.call(t, "tools/call", map[string]any{"name": SubmissionToolName, "arguments": map[string]any{"answer": "x"}})
	for _, response := range []map[string]any{invalid, valid} {
		text := response["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"]
		if text != "Chorus result recorded." {
			t.Fatalf("result varies with submission content: %v", text)
		}
	}
	admitted, err := ReadRecord(attempt.EvidenceDir, attempt.Nonce, attempt.GenerationSchemaSHA256)
	if err != nil {
		t.Fatal(err)
	}
	if admitted.AdmissionResult != AdmissionSchemaInvalid || admitted.DuplicateCount != 1 || admitted.RecordSHA256 != first.RecordSHA256 || string(admitted.Content) != string(exactInvalid) {
		t.Fatalf("first-wins or duplicate retention broken: %+v", admitted)
	}
	outcome := ResolveOutcome(ResolutionInput{MarkerPresent: true, RecordState: RecordValid, DuplicateCount: admitted.DuplicateCount, Admission: admitted.AdmissionResult})
	if outcome != OutcomeDuplicate {
		t.Fatalf("outcome=%q", outcome)
	}
}

func TestMCPNeutralResultPinsAuthorityDescriptionAndActivePhrase(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	requestSource, err := os.ReadFile(filepath.Join(root, "internal/request/request.go"))
	if err != nil {
		t.Fatal(err)
	}
	var authority string
	for _, line := range strings.Split(string(requestSource), "\n") {
		constPrefix := "const AuthorityInstruction = "
		if strings.HasPrefix(line, constPrefix) {
			authority, err = strconv.Unquote(strings.TrimPrefix(line, constPrefix))
			break
		}
	}
	if err != nil || len(authority) != 273 || fmt.Sprintf("%x", sha256.Sum256([]byte(authority))) != "e0cb12c14fd69f67375b020c824338a143989cb3b4e06100309d37e591928a15" {
		t.Fatal("response authority changed")
	}
	description := "Submit the one complete Chorus result for this assignment."
	if len(description) != 58 || fmt.Sprintf("%x", sha256.Sum256([]byte(description))) != "6844a6784be4c1ffc794c5dd5f70d7fa29539ee898e2ca6ca5363b40fe09437c" {
		t.Fatal("tool description changed")
	}
	forbidden := strings.Join([]string{"Chorus result ", "accepted."}, "")
	err = filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, _ := filepath.Rel(root, path)
		if entry.IsDir() {
			if rel == ".git" || rel == "docs" || rel == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		activeGo := filepath.Ext(path) == ".go" && !strings.HasSuffix(path, "_test.go")
		activeAsset := false
		for _, directory := range []string{"config", "packaging", "prompts", "schemas"} {
			activeAsset = activeAsset || strings.HasPrefix(rel, directory+string(filepath.Separator))
		}
		if !activeGo && !activeAsset {
			return nil
		}
		content, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		if strings.Contains(string(content), forbidden) {
			t.Errorf("predecessor receipt remains in active behavior: %s", rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Journey 3 wiring variant: a schema-digest mismatch refuses service with a
// handshake diagnostic and no started marker.
func TestJourney3WiringFailureHandshake(t *testing.T) {
	attempt := fixtureAttempt(t)
	code := RunMCPServer(MCPServerConfig{EvidenceDir: attempt.EvidenceDir, Nonce: attempt.Nonce, SchemaSHA256: digestHex([]byte("other")), Lifetime: time.Minute}, bufio.NewReader(os.Stdin), io.Discard)
	if code != 1 {
		t.Fatalf("expected refusal, got %d", code)
	}
	if marker, _ := ReadStartedMarker(attempt.EvidenceDir, attempt.Nonce); marker {
		t.Fatal("marker written despite handshake failure")
	}
	if _, err := os.Stat(filepath.Join(attempt.EvidenceDir, handshakeFailureFileName)); err != nil {
		t.Fatal("handshake diagnostic missing")
	}
	if outcome := ResolveOutcome(ResolutionInput{MarkerPresent: false, RecordState: RecordAbsent}); outcome != OutcomeWiringFailure {
		t.Fatal("wiring_failure not resolved")
	}
}

// Journey 9: concurrent attempts share nothing, and a nonce mismatch fails
// admission at the nonce gate.
func TestJourney9ConcurrencyAndNonceMismatch(t *testing.T) {
	first := fixtureAttempt(t)
	second := fixtureAttempt(t)
	if first.Nonce == second.Nonce || first.EvidenceDir == second.EvidenceDir {
		t.Fatal("attempts share correlation identity or directories")
	}
	var wait sync.WaitGroup
	for _, attempt := range []Attempt{first, second} {
		wait.Add(1)
		go func(attempt Attempt) {
			defer wait.Done()
			client, shutdown := startInProcessServer(t, attempt)
			defer shutdown()
			client.call(t, "initialize", nil)
			client.call(t, "tools/call", map[string]any{"name": SubmissionToolName, "arguments": map[string]any{"answer": attempt.Nonce}})
		}(attempt)
	}
	wait.Wait()
	for _, attempt := range []Attempt{first, second} {
		admitted, err := ReadRecord(attempt.EvidenceDir, attempt.Nonce, attempt.GenerationSchemaSHA256)
		if err != nil {
			t.Fatalf("admission: %v", err)
		}
		var value map[string]string
		_ = json.Unmarshal(admitted.Content, &value)
		if value["answer"] != attempt.Nonce {
			t.Fatalf("cross-attempt contamination: %q in %q", value["answer"], attempt.Nonce)
		}
	}
	if _, err := ReadRecord(first.EvidenceDir, second.Nonce, first.GenerationSchemaSHA256); err == nil {
		t.Fatal("nonce mismatch admitted")
	}
}

// The CLI subcommand serves real stdio MCP as a subprocess (re-exec pattern).
func TestMCPSubmitSubprocess(t *testing.T) {
	if os.Getenv("CHORUS_TEST_MCP_SERVER") == "1" {
		config, err := ParseMCPServerArgs([]string{os.Getenv("CHORUS_TEST_EVIDENCE"), os.Getenv("CHORUS_TEST_NONCE"), os.Getenv("CHORUS_TEST_DIGEST"), "60000"})
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		os.Exit(RunMCPServer(config, os.Stdin, os.Stdout))
	}
	attempt := fixtureAttempt(t)
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	command := exec.Command(executable, "-test.run", "TestMCPSubmitSubprocess")
	command.Env = append(os.Environ(),
		"CHORUS_TEST_MCP_SERVER=1",
		"CHORUS_TEST_EVIDENCE="+attempt.EvidenceDir,
		"CHORUS_TEST_NONCE="+attempt.Nonce,
		"CHORUS_TEST_DIGEST="+attempt.GenerationSchemaSHA256)
	stdin, _ := command.StdinPipe()
	stdout, _ := command.StdoutPipe()
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	client := newFakeClient(stdin, stdout)
	client.call(t, "initialize", nil)
	client.call(t, "tools/call", map[string]any{"name": SubmissionToolName, "arguments": map[string]any{"answer": "subprocess"}})
	stdin.Close()
	_ = command.Wait()
	admitted, err := ReadRecord(attempt.EvidenceDir, attempt.Nonce, attempt.GenerationSchemaSHA256)
	if err != nil || admitted.AdmissionResult != AdmissionAccepted {
		t.Fatalf("subprocess journey failed: %v %+v", err, admitted)
	}
}
