package inference

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const validRegistration = `registration_schema: chorus-review.client-launch-profile.v1
profiles:
  - client_ref: fixture-default
    wiring_kind: in_process_fixture
    environment: []
    hermetic_controls: {}
    submission_wiring: {}
    limits: {timeout_ms: 5000, term_grace_ms: 100, max_stdout_bytes: 65536, max_stderr_bytes: 65536}
    client_options: {}
  - client_ref: fake-mcp-client
    wiring_kind: mcp_stdio
    client_executable_path: /bin/sh
    environment: [LANG=C.UTF-8, TZ=UTC]
    hermetic_controls: {no_session_persistence: true}
    submission_wiring: {server_subcommand: mcp-submit}
    limits: {timeout_ms: 5000, term_grace_ms: 100, max_stdout_bytes: 65536, max_stderr_bytes: 65536}
    client_options: {turn_cap: "1"}
`

func TestDecodeRegistrationAndEvidence(t *testing.T) {
	registration, err := DecodeRegistration([]byte(validRegistration))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(registration.Profiles) != 2 || !strings.HasPrefix(registration.SHA256, "sha256:") {
		t.Fatalf("unexpected registration: %+v", registration)
	}
	evidence, err := registration.Evidence("fake-mcp-client")
	if err != nil {
		t.Fatalf("evidence: %v", err)
	}
	if evidence.WiringKind != WiringMCPStdio || evidence.EnvironmentSHA256 == "" || evidence.HermeticControlsSHA256 == "" || evidence.SubmissionWiringSHA256 == "" {
		t.Fatalf("incomplete evidence digests: %+v", evidence)
	}
	if len(evidence.EnvironmentNames) != 2 || evidence.EnvironmentNames[0] != "LANG" {
		t.Fatalf("environment names not sorted/captured: %+v", evidence.EnvironmentNames)
	}
}

func TestRegistrationRejections(t *testing.T) {
	cases := map[string]string{
		"unknown_wiring":    strings.Replace(validRegistration, "in_process_fixture", "http_polling", 1),
		"fixture_with_path": strings.Replace(validRegistration, "wiring_kind: in_process_fixture", "wiring_kind: in_process_fixture\n    client_executable_path: /bin/sh", 1),
		"relative_path":     strings.Replace(validRegistration, "client_executable_path: /bin/sh", "client_executable_path: bin/sh", 1),
		"zero_timeout":      strings.Replace(validRegistration, "timeout_ms: 5000", "timeout_ms: 0", 1),
		"dup_env_name":      strings.Replace(validRegistration, "[LANG=C.UTF-8, TZ=UTC]", "[LANG=C.UTF-8, LANG=C]", 1),
		"unknown_field":     strings.Replace(validRegistration, "client_options: {}", "client_options: {}\n    version_floor: \"1.0\"", 1),
		"wrong_schema":      strings.Replace(validRegistration, "chorus-review.client-launch-profile.v1", "chorus-host-adapter.v1", 1),
		"dup_client_ref":    strings.Replace(validRegistration, "fake-mcp-client", "fixture-default", 1),
	}
	for label, body := range cases {
		if _, err := DecodeRegistration([]byte(body)); err == nil {
			t.Fatalf("registration %q was admitted", label)
		}
	}
}

func TestGateExecutablePath(t *testing.T) {
	dir := t.TempDir()
	missing := LaunchProfile{ClientRef: "x", WiringKind: WiringMCPStdio, ClientExecutablePath: filepath.Join(dir, "absent")}
	if err := GateExecutablePath(missing); err == nil {
		t.Fatal("missing path was not refused")
	}
	plain := filepath.Join(dir, "plain")
	if err := os.WriteFile(plain, []byte("#!/bin/sh\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := GateExecutablePath(LaunchProfile{ClientRef: "x", WiringKind: WiringMCPStdio, ClientExecutablePath: plain}); err == nil {
		t.Fatal("non-executable path was not refused")
	}
	if err := GateExecutablePath(LaunchProfile{ClientRef: "f", WiringKind: WiringInProcessFixture}); err != nil {
		t.Fatalf("fixture exemption failed: %v", err)
	}
}

func TestIdentityChangeIsEvidenceNotFailure(t *testing.T) {
	dir := t.TempDir()
	executable := filepath.Join(dir, "client")
	if err := os.WriteFile(executable, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	profile := LaunchProfile{ClientRef: "c", WiringKind: WiringMCPStdio, ClientExecutablePath: executable}
	if err := GateExecutablePath(profile); err != nil {
		t.Fatalf("gate: %v", err)
	}
	first, err := ObserveIdentity(executable)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(executable, []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err = GateExecutablePath(profile); err != nil {
		t.Fatalf("replaced executable was refused: %v", err)
	}
	second, err := ObserveIdentity(executable)
	if err != nil {
		t.Fatal(err)
	}
	if first.ExecutableSHA256 == second.ExecutableSHA256 {
		t.Fatal("identity change not visible in evidence")
	}
	if first.FileIdentity.Kind != "regular" || second.FileIdentity.Kind != "regular" {
		t.Fatalf("unexpected identity kinds: %+v %+v", first, second)
	}
}

func TestQualificationRecordAttachment(t *testing.T) {
	registration, err := DecodeRegistration([]byte(validRegistration))
	if err != nil {
		t.Fatal(err)
	}
	evidence, err := registration.Evidence("fake-mcp-client")
	if err != nil {
		t.Fatal(err)
	}
	identity := FixtureIdentity()
	if _, err = NewQualificationRecord("", evidence, identity, "v", []string{"e"}); err == nil {
		t.Fatal("missing route was admitted")
	}
	if _, err = NewQualificationRecord("route-1", ProfileEvidence{}, identity, "v", []string{"e"}); err == nil {
		t.Fatal("missing profile attachment was admitted")
	}
	if _, err = NewQualificationRecord("route-1", evidence, ObservedIdentity{}, "v", []string{"e"}); err == nil {
		t.Fatal("missing identity was admitted")
	}
	if _, err = NewQualificationRecord("route-1", evidence, identity, "v", nil); err == nil {
		t.Fatal("missing evidence refs were admitted")
	}
	record, err := NewQualificationRecord("route-1", evidence, identity, "client-reported 9.9.9", []string{"journey-1"})
	if err != nil {
		t.Fatalf("valid qualification record rejected: %v", err)
	}
	if record.ProfileSHA256 != registration.SHA256 || record.ClientRef != "fake-mcp-client" {
		t.Fatalf("attachment fields wrong: %+v", record)
	}
}

func TestPackagedExampleRegistrationDecodes(t *testing.T) {
	raw, err := os.ReadFile("../../config/examples/client-launch-profiles.yaml")
	if err != nil {
		t.Fatal(err)
	}
	registration, err := DecodeRegistrationV2(raw)
	if err != nil {
		t.Fatalf("packaged example rejected: %v", err)
	}
	for _, ref := range []string{"controlled-fixture", "operator-claude", "operator-pi"} {
		if _, ok := registration.Profiles[ref]; !ok {
			t.Fatalf("example missing profile %q", ref)
		}
	}
}
