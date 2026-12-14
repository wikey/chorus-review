package inference

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// F1 (IFR-003): credential-shaped client output must be redacted at capture,
// so the ProcessResult — the only carrier any persistence path serializes —
// never holds raw credentials.
func TestClientOutputIsCredentialRedactedAtCapture(t *testing.T) {
	requireLinuxLauncherTest(t, "TestDarwinCatalogIdentityAndCredentialRedaction057")
	limits := Limits{TimeoutMS: 5000, TermGraceMS: 100, MaxStdoutBytes: 4096, MaxStderrBytes: 4096}
	argv := []string{"/bin/sh", "-c", `echo "OPENAI_API_KEY=sk-AAAAAAAAAAAAAAAAAAAA leaked" >&2; echo "stdout sk-BBBBBBBBBBBBBBBBBBBB token"`}
	result := LaunchClient(context.Background(), argv, []string{"PATH=/usr/bin:/bin"}, t.TempDir(), limits)
	if !result.Started || result.ExitCode == nil || *result.ExitCode != 0 {
		t.Fatalf("fixture client failed: %+v", result)
	}
	serialized, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(serialized), "sk-AAAA") || strings.Contains(string(serialized), "sk-BBBB") {
		t.Fatalf("raw credential survives serialization: %s", serialized)
	}
	if !strings.Contains(string(result.Stderr), "<redacted:credential-v1>") || !strings.Contains(string(result.Stdout), "<redacted:credential-v1>") {
		t.Fatalf("redaction markers missing: stdout=%q stderr=%q", result.Stdout, result.Stderr)
	}
	if result.RedactionRuleset != "credential-redaction-v1" || result.StderrRedactions < 1 || result.StdoutRedactions < 1 {
		t.Fatalf("redaction metadata missing: %+v", result)
	}
}

func TestPredecessorRunningIdentityRemainsReadableButFreshLaunchDoesNotSample(t *testing.T) {
	var historical ProcessResult
	if err := json.Unmarshal([]byte(`{"Started":true,"RunningIdentity":{"status":"observed","realpath":"/historical/client","sha256":"sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}}`), &historical); err != nil {
		t.Fatal(err)
	}
	if historical.RunningIdentity.Status != "observed" || historical.RunningIdentity.Realpath != "/historical/client" {
		t.Fatalf("predecessor running identity is unreadable: %#v", historical.RunningIdentity)
	}
	limits := Limits{TimeoutMS: 5000, TermGraceMS: 100, MaxStdoutBytes: 4096, MaxStderrBytes: 4096}
	t.Run("legacy launcher does not sample", func(t *testing.T) {
		requireLinuxLauncherTest(t, "TestDarwinCatalogIdentityAndCredentialRedaction057")
		result := LaunchClient(context.Background(), []string{"/bin/true"}, nil, t.TempDir(), limits)
		if !result.Started || result.RunningIdentity != (RunningIdentity{}) {
			t.Fatalf("fresh launch sampled predecessor running identity: %#v", result)
		}
	})
}
