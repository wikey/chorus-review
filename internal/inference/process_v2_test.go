package inference

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/responsecontract"
	"github.com/wikey/chorus-review/schemas"
)

func processV2FixtureProfile() LaunchProfile {
	controls := map[string]any{"fixture_only": true}
	return LaunchProfile{
		ClientRef:              "fixture-v2",
		WiringKind:             WiringInProcessFixture,
		ClientDeclaredControls: &controls,
		SubmissionWiring:       map[string]any{"kind": "fixture"},
		Limits:                 Limits{TimeoutMS: 1000, TermGraceMS: 100, MaxStdoutBytes: 1024, MaxStderrBytes: 1024},
		ClientOptions:          map[string]string{},
	}
}

func TestRunAttemptV2ProducesClosedFixtureEvidence(t *testing.T) {
	profile := processV2FixtureProfile()
	profileEvidence, err := EvidenceForV2(profile, "sha256:"+strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	generation := []byte(`{"type":"object","additionalProperties":false,"required":["value"],"properties":{"value":{"type":"string"}}}`)
	result, err := RunAttemptV2(context.Background(), AttemptSpec{Profile: profile, ProfileEvidenceV2: profileEvidence, SchemaBytes: generation, AttemptRoot: t.TempDir(), FixtureContent: []byte(`{"value":"accepted"}`)})
	if err != nil {
		t.Fatal(err)
	}
	if result.Outcome != OutcomeAccepted || result.Evidence.EnvironmentMode != "" || result.Evidence.Identity.Kind != "fixture" || result.Process != nil {
		t.Fatalf("unexpected fixture result: %#v", result)
	}
	if !result.Evidence.Cleanup.Clean || !result.Evidence.Cleanup.RemovalAttempted || !result.Evidence.Cleanup.DirectoryAbsent {
		t.Fatalf("cleanup was not closed: %#v", result.Evidence.Cleanup)
	}
	encoded := validateProcessV2Record(t, result)
	for _, retired := range []string{"environment_mode", "environment_names", "environment_sha256", "diagnostics", "running_identity", "version_self_description", "provider", "usage", "call_count", "rendered_argv", "rendered_mcp_config", "process"} {
		if jsonContainsKey(encoded, retired) {
			t.Fatalf("fixture process v2 contains %q: %s", retired, encoded)
		}
	}
	schema, _ := schemas.Read("inference-process-v2.schema.json")
	for label, mutate := range map[string]func(map[string]any){
		"unknown": func(record map[string]any) { record["terminal_unavailable"] = true },
		"null":    func(record map[string]any) { record["evidence"].(map[string]any)["environment_mode"] = nil },
	} {
		var record map[string]any
		_ = json.Unmarshal(encoded, &record)
		mutate(record)
		invalid, _ := json.Marshal(record)
		if _, err := responsecontract.Validate(schema, invalid); err == nil {
			t.Fatalf("process v2 accepted %s: %s", label, invalid)
		}
	}
}

func TestRunAttemptV2ExternalIdentityEnvironmentAndElapsedAreProportionate(t *testing.T) {
	requireLinuxLauncherTest(t, "TestDarwinCatalogIdentityAndCredentialRedaction057")
	controls := map[string]any{"fixture_client": true}
	profile := LaunchProfile{
		ClientRef:              "external-v2",
		WiringKind:             WiringMCPStdio,
		ClientExecutablePath:   "/bin/true",
		ClientDeclaredControls: &controls,
		SubmissionWiring: map[string]any{
			"argv":       []any{"{client_executable}"},
			"mcp_config": map[string]any{"mcpServers": map[string]any{"chorus": map[string]any{"command": "{server_binary}", "args": []any{"mcp-submit", "{evidence_dir}", "{nonce}", "{schema_sha256}", "{lifetime_ms}"}}}},
		},
		Limits:        Limits{TimeoutMS: 5000, TermGraceMS: 100, MaxStdoutBytes: 1024, MaxStderrBytes: 1024},
		ClientOptions: map[string]string{},
	}
	profileEvidence, err := EvidenceForV2(profile, "sha256:"+strings.Repeat("b", 64))
	if err != nil {
		t.Fatal(err)
	}
	result, err := RunAttemptV2(context.Background(), AttemptSpec{Profile: profile, ProfileEvidenceV2: profileEvidence, SchemaBytes: []byte(`{"type":"object"}`), RenderedPrompt: []byte("prompt"), ServerBinary: "/bin/true", AttemptRoot: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if result.Outcome != OutcomeWiringFailure || result.Evidence.EnvironmentMode != "inherited_unobserved" || result.Evidence.Identity.Kind != "external" || result.Evidence.Identity.RegisteredPath != "/bin/true" || result.Evidence.Identity.ResolvedPath == "" || result.Evidence.Identity.ExecutableSHA256 == "" || result.Evidence.Identity.FileIdentity == nil {
		t.Fatalf("external identity/evidence is incomplete: %#v", result)
	}
	if result.Process == nil || !result.Process.Started || result.Process.ElapsedMS < 0 {
		t.Fatalf("external process evidence is incomplete: %#v", result.Process)
	}
	encoded := validateProcessV2Record(t, result)
	for _, retired := range []string{"environment_names", "environment_sha256", "hermetic", "diagnostics", "running_identity", "version_self_description", "provider_call_count", "usage", "response_id", "stop_reason", "provider_error"} {
		if jsonContainsKey(encoded, retired) {
			t.Fatalf("external process v2 contains %q: %s", retired, encoded)
		}
	}
}

func TestRunAttemptV2ShebangNativeAndDriftIdentityRemainDiagnosticOnly(t *testing.T) {
	requireLinuxLauncherTest(t, "TestDarwinCatalogIdentityDrift057")
	generation := []byte(`{"type":"object"}`)
	run := func(t *testing.T, profile LaunchProfile) AttemptResultV2 {
		t.Helper()
		evidence, err := EvidenceForV2(profile, "sha256:"+strings.Repeat("d", 64))
		if err != nil {
			t.Fatal(err)
		}
		result, err := RunAttemptV2(context.Background(), AttemptSpec{Profile: profile, ProfileEvidenceV2: evidence, SchemaBytes: generation, RenderedPrompt: []byte("prompt"), ServerBinary: "/bin/true", AttemptRoot: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		validateProcessV2Record(t, result)
		return result
	}

	t.Run("native registered identity", func(t *testing.T) {
		profile := processV2ExternalProfile("/bin/true", []any{placeholderClientExecutable}, 1000)
		result := run(t, profile)
		identity := result.Evidence.Identity
		if result.Outcome != OutcomeWiringFailure || identity.Kind != "external" || identity.RegisteredPath != "/bin/true" || identity.ResolvedPath == "" || identity.ExecutableSHA256 == "" || identity.FileIdentity == nil {
			t.Fatalf("native identity=%#v outcome=%q", identity, result.Outcome)
		}
	})

	t.Run("shebang identity and zero version probes", func(t *testing.T) {
		root := t.TempDir()
		counter := filepath.Join(root, "calls")
		client := filepath.Join(root, "client")
		script := "#!/bin/sh\nprintf 'call:%s\\n' \"$*\" >> '" + counter + "'\nexit 0\n"
		if err := os.WriteFile(client, []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
		beforeDigest, err := fileDigest(client)
		if err != nil {
			t.Fatal(err)
		}
		result := run(t, processV2ExternalProfile(client, []any{placeholderClientExecutable}, 1000))
		identity := result.Evidence.Identity
		calls, err := os.ReadFile(counter)
		if err != nil {
			t.Fatal(err)
		}
		if result.Outcome != OutcomeWiringFailure || identity.RegisteredPath != client || identity.ResolvedPath != client || identity.ExecutableSHA256 != beforeDigest || identity.FileIdentity == nil || string(calls) != "call:\n" || strings.Contains(string(calls), "--version") {
			t.Fatalf("shebang identity=%#v calls=%q outcome=%q", identity, calls, result.Outcome)
		}
	})

	t.Run("registered path drift does not gate or retry", func(t *testing.T) {
		root := t.TempDir()
		counter := filepath.Join(root, "calls")
		client := filepath.Join(root, "client")
		write := func(exit int) {
			script := "#!/bin/sh\necho call >> '" + counter + "'\nexit " + fmt.Sprint(exit) + "\n"
			if err := os.WriteFile(client, []byte(script), 0o700); err != nil {
				t.Fatal(err)
			}
		}
		write(0)
		first, err := ObserveIdentity(client)
		if err != nil {
			t.Fatal(err)
		}
		write(7)
		result := run(t, processV2ExternalProfile(client, []any{placeholderClientExecutable}, 1000))
		calls, err := os.ReadFile(counter)
		if err != nil {
			t.Fatal(err)
		}
		if result.Evidence.Identity.ExecutableSHA256 == first.ExecutableSHA256 || result.Outcome != OutcomeWiringFailure || string(calls) != "call\n" {
			t.Fatalf("drift identity=%#v first=%#v outcome=%q calls=%q", result.Evidence.Identity, first, result.Outcome, calls)
		}
	})
}

func processV2ExternalProfile(path string, argv []any, timeoutMS int) LaunchProfile {
	controls := map[string]any{"controlled_fixture_client": true}
	return LaunchProfile{
		ClientRef:              "external-outcome-v2",
		WiringKind:             WiringMCPStdio,
		ClientExecutablePath:   path,
		ClientDeclaredControls: &controls,
		SubmissionWiring: map[string]any{
			"argv":       argv,
			"mcp_config": map[string]any{"mcpServers": map[string]any{"chorus": map[string]any{"command": placeholderServerBinary, "args": []any{"mcp-submit", placeholderEvidenceDir, placeholderNonce, placeholderSchemaSHA256, placeholderLifetimeMS}}}},
		},
		Limits:        Limits{TimeoutMS: timeoutMS, TermGraceMS: 50, MaxStdoutBytes: 4096, MaxStderrBytes: 4096},
		ClientOptions: map[string]string{},
	}
}

func TestRunAttemptV2OutcomePrecedenceAndObservationMatrix(t *testing.T) {
	requireLinuxLauncherTest(t, "TestDarwinCatalogProcessOutcomePrecedence057")
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	markerThenFail := `config="$1"; dir=$(sed 's/.*"args":\["mcp-submit","\([^"]*\)".*/\1/' "$config"); nonce=$(sed 's/.*"mcp-submit","[^"]*","\([^"]*\)".*/\1/' "$config"); digest=$(sed 's/.*"mcp-submit","[^"]*","[^"]*","\([^"]*\)".*/\1/' "$config"); printf '%s\n' '{"jsonrpc":"2.0","id":1,"method":"initialize"}' | CHORUS_TEST_MCP_SERVER=1 CHORUS_TEST_EVIDENCE="$dir" CHORUS_TEST_NONCE="$nonce" CHORUS_TEST_DIGEST="$digest" "$0" -test.run TestMCPSubmitSubprocess >/dev/null; exit 7`
	generation := []byte(`{"type":"object","additionalProperties":false,"required":["value"],"properties":{"value":{"type":"string"}}}`)
	cases := []struct {
		name, outcome string
		profile       LaunchProfile
		server        string
		fixture       []byte
		wantProcess   bool
		wantMarker    bool
		wantAbnormal  bool
	}{
		{name: "accepted fixture", outcome: OutcomeAccepted, profile: processV2FixtureProfile(), fixture: []byte(`{"value":"accepted"}`), wantMarker: true},
		{name: "launch refused", outcome: OutcomeLaunchRefused, profile: processV2ExternalProfile(filepath.Join(t.TempDir(), "missing"), []any{placeholderClientExecutable}, 1000), server: "/bin/true"},
		{name: "marker absent wiring failure", outcome: OutcomeWiringFailure, profile: processV2ExternalProfile("/bin/true", []any{placeholderClientExecutable}, 1000), server: "/bin/true", wantProcess: true},
		{name: "marker absent timeout outranks wiring", outcome: OutcomeTimeLimitExceeded, profile: processV2ExternalProfile("/bin/sh", []any{placeholderClientExecutable, "-c", "sleep 30"}, 100), server: "/bin/true", wantProcess: true},
		{name: "marker present abnormal exit retains no-submission precedence", outcome: OutcomeNoSubmission, profile: processV2ExternalProfile("/bin/sh", []any{placeholderClientExecutable, "-c", markerThenFail, executable, placeholderMCPConfig}, 5000), server: executable, wantProcess: true, wantMarker: true, wantAbnormal: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			profileEvidence, evidenceErr := EvidenceForV2(tc.profile, "sha256:"+strings.Repeat("c", 64))
			if evidenceErr != nil {
				t.Fatal(evidenceErr)
			}
			result, runErr := RunAttemptV2(context.Background(), AttemptSpec{Profile: tc.profile, ProfileEvidenceV2: profileEvidence, SchemaBytes: generation, RenderedPrompt: []byte("prompt"), ServerBinary: tc.server, AttemptRoot: t.TempDir(), FixtureContent: tc.fixture})
			if runErr != nil {
				t.Fatal(runErr)
			}
			if result.Outcome != tc.outcome || (result.Process != nil) != tc.wantProcess || result.Evidence.Marker != tc.wantMarker {
				t.Fatalf("result=%#v", result)
			}
			cleanup := result.Evidence.Cleanup
			if !cleanup.RemovalAttempted || !cleanup.RemovalSucceeded || !cleanup.DirectoryAbsent || !cleanup.Clean || cleanup.UnexpectedEntryCount != 0 {
				t.Fatalf("outcome %q did not close cleanup: %#v", tc.outcome, cleanup)
			}
			validateProcessV2Record(t, result)
			target := seamTarget()
			target.ExecutorKind = tc.profile.WiringKind
			observation := ObservationV2(target, result.Admitted, result.Evidence)
			wantOperation := "failed"
			if tc.outcome == OutcomeAccepted {
				wantOperation = "succeeded"
			}
			if observation.OperationOutcome != wantOperation || observation.PreInferenceFailure != "" || tc.outcome != OutcomeAccepted && observation.ErrorCode != tc.outcome {
				t.Fatalf("observation invented or changed outcome: %#v", observation)
			}
			if tc.outcome == OutcomeTimeLimitExceeded && (result.Process == nil || !result.Process.TimeLimitExceeded || result.Evidence.Marker) {
				t.Fatalf("timeout precedence evidence is incomplete: %#v", result)
			}
			if tc.wantAbnormal && (result.Process == nil || result.Process.ExitCode == nil || *result.Process.ExitCode == 0) {
				t.Fatalf("abnormal process evidence is incomplete: %#v", result.Process)
			}
		})
	}
	if outcome := ResolveOutcome(ResolutionInput{MarkerPresent: true, RecordState: RecordValid, Admission: "mechanical_failure", AbnormalExit: true}); outcome != OutcomeProcessFailure {
		t.Fatalf("represented process failure outcome=%q", outcome)
	}
	processFailure := ObservationV2(seamTarget(), AdmittedSubmission{}, AttemptEvidenceV2{Outcome: OutcomeProcessFailure})
	if processFailure.OperationOutcome != "failed" || processFailure.ErrorCode != OutcomeProcessFailure || processFailure.PreInferenceFailure != "" {
		t.Fatalf("process failure observation=%#v", processFailure)
	}
}

func TestLaunchClientV2InheritsEnvironmentWithoutObservingIt(t *testing.T) {
	requireLinuxLauncherTest(t, "TestDarwinCatalogIdentityAndCredentialRedaction057")
	t.Setenv("CHORUS_NONSECRET_SENTINEL", "inherited-value")
	result := launchClientV2(context.Background(), []string{"/bin/sh", "-c", `test "$CHORUS_NONSECRET_SENTINEL" = inherited-value`}, t.TempDir(), Limits{TimeoutMS: 5000, TermGraceMS: 100, MaxStdoutBytes: 1024, MaxStderrBytes: 1024}, nil)
	if !result.Started || result.ExitCode == nil || *result.ExitCode != 0 || result.ElapsedMS < 0 {
		t.Fatalf("inherited environment was unavailable: %#v", result)
	}
	encoded, _ := json.Marshal(result)
	if strings.Contains(string(encoded), "CHORUS_NONSECRET_SENTINEL") || strings.Contains(string(encoded), "inherited-value") || strings.Contains(string(encoded), "environment") || strings.Contains(string(encoded), "running_identity") {
		t.Fatalf("inherited environment became evidence: %s", encoded)
	}
}

func TestCleanupWorkDirV2CompleteStateMatrix(t *testing.T) {
	expected := []string{promptFileName, mcpConfigFileName}
	cases := []struct {
		name           string
		absent         bool
		entries        []string
		wantExpected   []string
		wantUnexpected int
		wantClean      bool
	}{
		{name: "absent directory", absent: true, wantExpected: []string{}, wantClean: true},
		{name: "empty directory", wantExpected: []string{}, wantClean: true},
		{name: "expected only", entries: expected, wantExpected: expected, wantClean: true},
		{name: "unexpected only", entries: []string{"client-residue"}, wantExpected: []string{}, wantUnexpected: 1},
		{name: "mixed", entries: []string{promptFileName, "client-residue"}, wantExpected: []string{promptFileName}, wantUnexpected: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			workDir := filepath.Join(t.TempDir(), "client-work")
			if !tc.absent {
				if err := os.Mkdir(workDir, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			for _, name := range tc.entries {
				if err := os.WriteFile(filepath.Join(workDir, name), []byte(name), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			result := CleanupWorkDirV2(workDir, expected)
			if strings.Join(result.ExpectedInputsObserved, "\x00") != strings.Join(tc.wantExpected, "\x00") || result.UnexpectedEntryCount != tc.wantUnexpected || result.Clean != tc.wantClean || !result.RemovalAttempted || !result.RemovalSucceeded || !result.DirectoryAbsent {
				t.Fatalf("cleanup result=%#v", result)
			}
		})
	}

	t.Run("removal failure", func(t *testing.T) {
		workDir := filepath.Join(t.TempDir(), "client-work")
		if err := os.Mkdir(workDir, 0o700); err != nil {
			t.Fatal(err)
		}
		result := cleanupWorkDirV2(workDir, expected, func(string) error { return errors.New("controlled removal failure") }, os.Stat)
		if result.Clean || !result.RemovalAttempted || result.RemovalSucceeded || result.DirectoryAbsent || result.UnexpectedEntryCount != 0 || len(result.ExpectedInputsObserved) != 0 {
			t.Fatalf("removal failure result=%#v", result)
		}
	})
}

func validateProcessV2Record(t *testing.T, result AttemptResultV2) []byte {
	t.Helper()
	record := map[string]any{"process_schema": "chorus-review.inference-process.v2", "attempt_nonce": result.Attempt.Nonce, "evidence": result.Evidence}
	if result.Process != nil {
		record["process"] = result.Process
	}
	encoded, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	schema, err := schemas.Read("inference-process-v2.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = responsecontract.Validate(schema, encoded); err != nil {
		t.Fatalf("process v2 schema rejection: %v\n%s", err, encoded)
	}
	return encoded
}

func jsonContainsKey(encoded []byte, wanted string) bool {
	var value any
	if json.Unmarshal(encoded, &value) != nil {
		return false
	}
	var walk func(any) bool
	walk = func(current any) bool {
		switch typed := current.(type) {
		case map[string]any:
			for key, child := range typed {
				if key == wanted || walk(child) {
					return true
				}
			}
		case []any:
			for _, child := range typed {
				if walk(child) {
					return true
				}
			}
		}
		return false
	}
	return walk(value)
}
