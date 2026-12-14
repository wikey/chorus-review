package inference

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func darwinCatalogEquivalenceSpec(t *testing.T, cli, script string, limits Limits) (AttemptSpec, string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	client, marker := filepath.Join(root, "client"), filepath.Join(root, "launched")
	if err := os.WriteFile(client, []byte("#!/bin/sh\nset -eu\nprintf started > \"$1\"\n"+script+"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	profile := processV2ExternalProfile(client, []any{placeholderClientExecutable, marker}, limits.TimeoutMS)
	profile.Limits = limits
	evidence, err := EvidenceForV2(profile, "sha256:"+strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	return AttemptSpec{Profile: profile, ProfileEvidenceV2: evidence, AttemptRoot: root, ServerBinary: cli,
		SchemaBytes: []byte(`{"type":"object"}`), RenderedPrompt: []byte("catalog fixture prompt")}, marker
}

func runJoinedDarwinCatalogEquivalence(t *testing.T, ctx context.Context, spec AttemptSpec, marker string) AttemptResultV2 {
	t.Helper()
	entries := 0
	var binding NativeOwnerBinding
	got, err := RunCatalogNativeAttemptV2(ctx, spec, func(attempt Attempt, assessment LaunchAssessment) (NativeOwnerBinding, error) {
		entries++
		if _, err := os.Lstat(marker); !errors.Is(err, os.ErrNotExist) || !attempt.CatalogSubmissionBound || assessment != NativeCatalogLaunchAssessment() {
			t.Fatal("catalog launch did not reach its exact entry before starting")
		}
		binding = nativeOwnerBindingFixture057()
		binding.AttemptNonce, binding.RecipeID = attempt.Nonce, NativeCatalogOwnerID
		return binding, nil
	})
	if err != nil || entries != 1 || got.Process == nil || !got.Process.Started || got.Process.TimeLimitExceeded || got.Process.ExitCode == nil || *got.Process.ExitCode != 0 {
		t.Fatalf("controlled catalog actor did not finish normally: entries=%d outcome=%s err=%v", entries, got.Outcome, err)
	}
	if wire, err := os.ReadFile(marker); err != nil || string(wire) != "started" {
		t.Fatalf("missing selected actor effect: %v", err)
	}
	if !got.ScopedSupervisionJoined || !got.Evidence.Cleanup.Clean || got.Cleanup.Established() || got.Evidence.Profile.Limits != spec.Profile.Limits {
		t.Fatal("catalog evidence lost bound supervision or claimed full cleanup")
	}
	receipt, err := AdoptNativeOwnerReceipt(got.Attempt.EvidenceDir, binding, spec.Profile.ClientRef)
	if err != nil || receipt.LiveMembers != 0 || receipt.NonGroup != "unknown" || receipt.Trigger != "selected_exit" {
		t.Fatalf("missing bounded observation for exact catalog attempt: %v", err)
	}
	return got
}

// The Linux capture test uses the Linux launcher. These edges pass through the
// catalog handoff and the real Darwin owner instead, with no provider work.
func TestDarwinCatalogMaximumStreamCapture057(t *testing.T) {
	cli := darwinOwnerCLI(t)
	limits := Limits{TimeoutMS: 30000, TermGraceMS: 1000, MaxStdoutBytes: MaxClientStdoutBytes, MaxStderrBytes: MaxClientStderrBytes}
	for _, tc := range []struct {
		name           string
		stdout, stderr int
	}{
		{"stdout-at", MaxClientStdoutBytes, 7},
		{"stdout-over", MaxClientStdoutBytes + 1, 7},
		{"stderr-at", 7, MaxClientStderrBytes},
		{"stderr-over", 7, MaxClientStderrBytes + 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			spec, mark := darwinCatalogEquivalenceSpec(t, cli, fmt.Sprintf("/usr/bin/head -c %d /dev/zero\n/usr/bin/head -c %d /dev/zero >&2", tc.stdout, tc.stderr), limits)
			p := runJoinedDarwinCatalogEquivalence(t, t.Context(), spec, mark).Process
			if len(p.Stdout) != min(tc.stdout, limits.MaxStdoutBytes) || len(p.Stderr) != min(tc.stderr, limits.MaxStderrBytes) ||
				p.StdoutTruncated != (tc.stdout > limits.MaxStdoutBytes) || p.StderrTruncated != (tc.stderr > limits.MaxStderrBytes) ||
				p.StdoutRedactions != 0 || p.StderrRedactions != 0 || bytes.Count(p.Stdout, []byte{0}) != len(p.Stdout) || bytes.Count(p.Stderr, []byte{0}) != len(p.Stderr) {
				t.Fatalf("unexpected stream bounds: out=%d/%t err=%d/%t", len(p.Stdout), p.StdoutTruncated, len(p.Stderr), p.StderrTruncated)
			}
		})
	}
}

func TestDarwinCatalogGeneratedMCPLifetime057(t *testing.T) {
	cli := darwinOwnerCLI(t)
	limits := Limits{TimeoutMS: 3600000, TermGraceMS: 30000, MaxStdoutBytes: 1024, MaxStderrBytes: 1024}
	for _, name := range []string{"configured", "caller-clipped"} {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			if name == "caller-clipped" {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, 5*time.Second)
				defer cancel()
			}
			spec, mark := darwinCatalogEquivalenceSpec(t, cli, "exit 0", limits)
			got := runJoinedDarwinCatalogEquivalence(t, ctx, spec, mark)
			var config struct {
				Servers map[string]struct {
					Command string   `json:"command"`
					Args    []string `json:"args"`
				} `json:"mcpServers"`
			}
			if err := json.Unmarshal(got.MCPConfig, &config); err != nil {
				t.Fatal(err)
			}
			server := config.Servers["chorus"]
			if len(config.Servers) != 1 || server.Command != cli || len(server.Args) != 5 || server.Args[0] != "mcp-submit" ||
				server.Args[1] != got.Attempt.EvidenceDir || server.Args[2] != got.Attempt.Nonce || server.Args[3] != got.Attempt.GenerationSchemaSHA256 || server.Args[4] != "3630000" {
				t.Fatalf("wrong rendered finite server: %+v", server)
			}
			parsed, err := ParseMCPServerArgs(server.Args[1:])
			if err != nil || parsed.Lifetime != 3630000*time.Millisecond {
				t.Fatalf("rendered lifetime changed: %v %v", parsed.Lifetime, err)
			}
			var requested time.Duration
			timer := &timer056{}
			if code := runMCPServerWithTimer(parsed, strings.NewReader(""), io.Discard, func(d time.Duration, _ func()) mcpServerTimer { requested = d; return timer }); code != 0 || requested != parsed.Lifetime || !timer.stopped {
				t.Fatalf("rendered argv did not reach the correct timer: code=%d timer=%s stopped=%t", code, requested, timer.stopped)
			}
		})
	}
}

func TestDarwinCatalogIdentityAndCredentialRedaction057(t *testing.T) {
	t.Setenv("CHORUS_TEST_CATALOG_VALUE", "sk-AAAAAAAAAAAAAAAAAAAA")
	spec, mark := darwinCatalogEquivalenceSpec(t, darwinOwnerCLI(t), `printf '%s\n' "$CHORUS_TEST_CATALOG_VALUE"; printf 'OPENAI_API_KEY=%s\n' "$CHORUS_TEST_CATALOG_VALUE" >&2`, Limits{TimeoutMS: 5000, TermGraceMS: 100, MaxStdoutBytes: 1024, MaxStderrBytes: 1024})
	got := runJoinedDarwinCatalogEquivalence(t, t.Context(), spec, mark)
	p := got.Process
	if !bytes.Contains(p.Stdout, []byte("<redacted:credential-v1>")) || !bytes.Contains(p.Stderr, []byte("<redacted:credential-v1>")) ||
		bytes.Contains(p.Stdout, []byte("sk-AAAA")) || bytes.Contains(p.Stderr, []byte("sk-AAAA")) || p.StdoutRedactions != 1 || p.StderrRedactions != 1 || p.RedactionRuleset != "credential-redaction-v1" {
		t.Fatal("ordinary inherited client output did not retain exact redaction evidence")
	}
	identity, err := ObserveIdentity(spec.Profile.ClientExecutablePath)
	if err != nil || got.Evidence.Identity.RegisteredPath != spec.Profile.ClientExecutablePath || got.Evidence.Identity.ResolvedPath != identity.Realpath ||
		got.Evidence.Identity.ExecutableSHA256 != identity.ExecutableSHA256 || got.Evidence.EnvironmentMode != "inherited_unobserved" {
		t.Fatal("ordinary catalog process lost observed identity or inherited-environment mode")
	}
}

func TestDarwinCatalogIdentityDrift057(t *testing.T) {
	spec, mark := darwinCatalogEquivalenceSpec(t, darwinOwnerCLI(t), "exit 1", Limits{TimeoutMS: 5000, TermGraceMS: 200, MaxStdoutBytes: 1024, MaxStderrBytes: 1024})
	client := spec.Profile.ClientExecutablePath
	old, err := ObserveIdentity(client)
	if err != nil {
		t.Fatal(err)
	}
	// The changed actor refuses a version probe or a second invocation. Only
	// the one argument in the ordinary registration is allowed.
	if err := os.WriteFile(client, []byte(`#!/bin/sh
set -eu
[ "$#" = 1 ] && [ ! -e "$1" ]
printf started > "$1"
`), 0700); err != nil {
		t.Fatal(err)
	}
	got := runJoinedDarwinCatalogEquivalence(t, t.Context(), spec, mark)
	current, err := ObserveIdentity(client)
	if err != nil || current.ExecutableSHA256 == old.ExecutableSHA256 || got.Evidence.Identity.ExecutableSHA256 != current.ExecutableSHA256 || got.Evidence.Identity.FileIdentity == nil || got.Outcome != OutcomeWiringFailure {
		t.Fatalf("native launch did not retain the actual registered identity: %v", err)
	}
	wire, err := json.Marshal(got.Process)
	if err != nil || bytes.Contains(bytes.ToLower(wire), []byte("runningidentity")) || bytes.Contains(wire, []byte("running_identity")) {
		t.Fatal("native process evidence sampled predecessor running identity", err)
	}
}

func TestDarwinCatalogNoCommandBoundary057(t *testing.T) {
	cli := darwinOwnerCLI(t)
	for _, tc := range []struct{ name, script, outcome string }{
		{"empty-config", "exit 0", OutcomeWiringFailure},
		{"deadline-before-server", "exec /bin/sleep 10", OutcomeTimeLimitExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			spec, mark := darwinCatalogEquivalenceSpec(t, cli, tc.script, Limits{TimeoutMS: 1000, TermGraceMS: 200, MaxStdoutBytes: 1024, MaxStderrBytes: 1024})
			spec.Profile.SubmissionWiring["mcp_config"] = map[string]any{"mcpServers": map[string]any{}}
			evidence, err := EvidenceForV2(spec.Profile, "sha256:"+strings.Repeat("a", 64))
			if err != nil {
				t.Fatal(err)
			}
			spec.ProfileEvidenceV2 = evidence
			entries := 0
			got, err := RunCatalogNativeAttemptV2(t.Context(), spec, func(attempt Attempt, a LaunchAssessment) (NativeOwnerBinding, error) {
				entries++
				if attempt.CatalogSubmissionBound || a != NativeCatalogLaunchAssessment() {
					t.Fatal("empty configuration acquired finite submission authority")
				}
				binding := nativeOwnerBindingFixture057()
				binding.AttemptNonce, binding.RecipeID = attempt.Nonce, NativeCatalogOwnerID
				return binding, nil
			})
			if err != nil || entries != 1 || got.Process == nil || !got.Process.Started || got.Outcome != tc.outcome || got.Evidence.Marker || got.Evidence.Submission.RecordState != RecordAbsent || got.Cleanup.Established() {
				t.Fatalf("native no-command boundary changed: outcome=%s entries=%d error=%v", got.Outcome, entries, err)
			}
			if b, err := os.ReadFile(mark); err != nil || string(b) != "started" {
				t.Fatalf("no-command actor was not actually entered: %v", err)
			}
		})
	}
}

func TestDarwinCatalogProcessOutcomePrecedence057(t *testing.T) {
	cli := darwinOwnerCLI(t)
	const initialize = `printf '%s\n' '{"jsonrpc":"2.0","id":1,"method":"initialize"}'`
	const submit = `printf '%s\n' '{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"submit_chorus_result","arguments":{"value":"fixture"}}}'`
	const server = ` | "$2" mcp-submit "$3" "$4" "$5" "$6" >/dev/null; exit 7`
	for _, tc := range []struct {
		name, script, want string
		timeout            int
		started, marked    bool
	}{
		{"missing-executable", "exit 0", OutcomeLaunchRefused, 2000, false, false},
		{"no-initialize", "exit 0", OutcomeWiringFailure, 2000, true, false},
		{"deadline-before-initialize", "exec /bin/sleep 30", OutcomeTimeLimitExceeded, 1000, true, false},
		{"initialized-exit-without-record", initialize + server, OutcomeNoSubmission, 3000, true, true},
		{"accepted-record-before-abnormal-exit", "{ " + initialize + "; " + submit + "; }" + server, OutcomeAccepted, 3000, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			spec, mark := darwinCatalogEquivalenceSpec(t, cli, tc.script, Limits{TimeoutMS: tc.timeout, TermGraceMS: 200, MaxStdoutBytes: 1024, MaxStderrBytes: 1024})
			spec.Profile.SubmissionWiring["argv"] = []any{placeholderClientExecutable, mark, placeholderServerBinary, placeholderEvidenceDir, placeholderNonce, placeholderSchemaSHA256, placeholderLifetimeMS}
			wantEntries := 1
			if !tc.started {
				spec.Profile.ClientExecutablePath += "-missing"
				wantEntries = 0
			}
			evidence, err := EvidenceForV2(spec.Profile, "sha256:"+strings.Repeat("a", 64))
			if err != nil {
				t.Fatal(err)
			}
			spec.ProfileEvidenceV2 = evidence
			entries := 0
			got, err := RunCatalogNativeAttemptV2(t.Context(), spec, func(a Attempt, _ LaunchAssessment) (NativeOwnerBinding, error) {
				entries++
				b := nativeOwnerBindingFixture057()
				b.AttemptNonce, b.RecipeID = a.Nonce, NativeCatalogOwnerID
				return b, nil
			})
			if err != nil || got.Outcome != tc.want || got.Evidence.Marker != tc.marked || (got.Process != nil && got.Process.Started) != tc.started || entries != wantEntries || !got.Evidence.Cleanup.Clean {
				t.Fatalf("outcome=%s marker=%t entries=%d process=%t clean=%t err=%v", got.Outcome, got.Evidence.Marker, entries, got.Process != nil, got.Evidence.Cleanup.Clean, err)
			}
			if _, err := os.Lstat(mark); (err == nil) != tc.started || err != nil && !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("actual start marker disagrees with outcome: %v", err)
			}
			if tc.marked && (got.Process.ExitCode == nil || *got.Process.ExitCode != 7) {
				t.Fatal("marked fixture did not preserve the abnormal exit")
			}
			if tc.want == OutcomeTimeLimitExceeded && !got.Process.TimeLimitExceeded {
				t.Fatal("deadline lost process timing evidence")
			}
			if tc.want == OutcomeAccepted && !bytes.Equal(got.Admitted.Content, []byte(`{"value":"fixture"}`)) {
				t.Fatal("accepted catalog response lost its exact record bytes")
			}
			if tc.started && got.Cleanup.Established() {
				t.Fatal("catalog outcome made an unsupported full-cleanup claim")
			}
		})
	}
}

func TestDarwinCatalogPreparationFaults057(t *testing.T) {
	cli := darwinOwnerCLI(t)
	for _, fault := range []string{"prompt-write", "config-write", "config-marshal", "argv", "pre-cancelled"} {
		t.Run(fault, func(t *testing.T) {
			spec, mark := darwinCatalogEquivalenceSpec(t, cli, "exit 0", Limits{TimeoutMS: 5000, TermGraceMS: 100, MaxStdoutBytes: 1024, MaxStderrBytes: 1024})
			entries := 0
			spec.nativeRecipe = &nativeRecipePreparation{catalog: true, enter: func(Attempt, LaunchAssessment) (NativeOwnerBinding, error) {
				entries++
				return NativeOwnerBinding{}, errors.New("test cannot release a failed preparation")
			}}
			ctx := t.Context()
			switch fault {
			case "config-marshal":
				spec.Profile.SubmissionWiring["mcp_config"] = map[string]any{"unsupported": make(chan struct{})}
			case "argv":
				delete(spec.Profile.SubmissionWiring, "argv")
			case "pre-cancelled":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			prepare := func(root string, schema []byte) (Attempt, error) {
				a, err := PrepareAttempt(root, schema)
				if err != nil {
					return a, err
				}
				switch fault {
				case "prompt-write":
					err = os.Mkdir(filepath.Join(a.ClientWorkDir, promptFileName), 0700)
				case "config-write":
					err = os.Mkdir(filepath.Join(a.ClientWorkDir, mcpConfigFileName), 0700)
				}
				return a, err
			}
			got, err := runAttemptV2WithNative(ctx, spec, prepare, runNativeOwned)
			if err == nil || fault == "pre-cancelled" && !errors.Is(err, context.Canceled) || entries != 0 || got.Process != nil || got.ScopedSupervisionJoined || got.Evidence.Marker {
				t.Fatalf("failed preparation reached entry or invented a start: entries=%d outcome=%s err=%v", entries, got.Outcome, err)
			}
			if _, err := os.Lstat(mark); !errors.Is(err, os.ErrNotExist) || !got.Evidence.Cleanup.Clean {
				t.Fatalf("failed preparation started a client or failed private cleanup: %v", err)
			}
			if data, err := os.ReadFile(got.Attempt.GenerationSchemaPath); err != nil || !bytes.Equal(data, spec.SchemaBytes) {
				t.Fatalf("failed preparation lost original schema evidence: %v", err)
			}
		})
	}
}
