package inference

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func test056ExternalAttempt(t *testing.T, limits Limits, command string) AttemptResultV2 {
	t.Helper()
	profile := processV2ExternalProfile("/bin/sh", []any{placeholderClientExecutable, "-c", command}, limits.TimeoutMS)
	profile.Limits = limits
	evidence, err := EvidenceForV2(profile, "sha256:"+strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	result, err := RunAttemptV2(context.Background(), AttemptSpec{Profile: profile, ProfileEvidenceV2: evidence, SchemaBytes: []byte(`{"type":"object"}`), ServerBinary: "/bin/true", AttemptRoot: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if result.Evidence.Profile.Limits != limits {
		t.Fatalf("process evidence changed limits: got=%+v want=%+v", result.Evidence.Profile.Limits, limits)
	}
	return result
}

func Test056ProcessLimitEvidence(t *testing.T) {
	// One millisecond is evidence, not a promise that the client starts.
	limits := Limits{TimeoutMS: 1, TermGraceMS: 0, MaxStdoutBytes: 12345, MaxStderrBytes: 6789}
	result := test056ExternalAttempt(t, limits, "exit 0")
	if len(result.MCPConfig) == 0 {
		t.Fatal("external attempt did not reach configured dispatch")
	}
	validateProcessV2Record(t, result)
}

func Test056MaximumStreamCapture(t *testing.T) {
	requireLinuxLauncherTest(t, "TestDarwinCatalogMaximumStreamCapture057")
	for _, tc := range []struct {
		name                             string
		stdout, stderr                   int
		stdoutTruncated, stderrTruncated bool
	}{
		{"stdout-at", MaxClientStdoutBytes, 7, false, false},
		{"stdout-over", MaxClientStdoutBytes + 1, 7, true, false},
		{"stderr-at", 7, MaxClientStderrBytes, false, false},
		{"stderr-over", 7, MaxClientStderrBytes + 1, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			limits := Limits{TimeoutMS: 30000, TermGraceMS: 1000, MaxStdoutBytes: MaxClientStdoutBytes, MaxStderrBytes: MaxClientStderrBytes}
			command := fmt.Sprintf("head -c %d /dev/zero; head -c %d /dev/zero >&2", tc.stdout, tc.stderr)
			result := test056ExternalAttempt(t, limits, command)
			if result.Process == nil || !result.Process.Started || result.Process.TimeLimitExceeded {
				t.Fatalf("controlled process did not finish: %+v", result.Process)
			}
			process := result.Process
			if len(process.Stdout) != min(tc.stdout, limits.MaxStdoutBytes) || len(process.Stderr) != min(tc.stderr, limits.MaxStderrBytes) || process.StdoutTruncated != tc.stdoutTruncated || process.StderrTruncated != tc.stderrTruncated || process.StdoutRedactions != 0 || process.StderrRedactions != 0 {
				t.Fatalf("stream capture: stdout=%d trunc=%v stderr=%d trunc=%v redactions=%d,%d", len(process.Stdout), process.StdoutTruncated, len(process.Stderr), process.StderrTruncated, process.StdoutRedactions, process.StderrRedactions)
			}
		})
	}
}
