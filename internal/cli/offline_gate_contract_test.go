package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestOfflineGateSelectsFakeclientBeforeFlags(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "scripts", "offline-gate.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `go test ./... ./internal/inference/testdata/fakeclient -count=1 -skip "$HELD_TESTS" "$@"`) {
		t.Fatal("testdata fixture must be in the original package list before test flags; later positional arguments are passed to test binaries")
	}
}

func TestOfflineGatePreservesCallerIdentity(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "scripts", "offline-gate.sh"))
	if err != nil {
		t.Fatal(err)
	}
	script := string(data)
	if strings.Contains(script, "--map-root-user") {
		t.Fatal("offline gate elevates permission-fault witnesses to namespace root")
	}
	for _, command := range []string{
		`CHORUS_SC006_OUTER_TRACE=1 "$CHORUS_OFFLINE_REAL_STRACE" -f`,
		"unshare --net --map-current-user go test ./...",
		`unshare --net --map-current-user go test ./internal/run -run "$HELD_TESTS"`,
		"CHORUS_SC006_OUTER_TRACE=1 CHORUS_OFFLINE_HELD_CHECKPOINT=1 unshare --net --map-current-user",
		`require_held_passes "$HELD_TIMING" 'held fixture: original publication deadline'`,
		`require_held_passes "$HELD_RESULTS" 'held fixture: audited causal checkpoints'`,
		`audit_trace "$HELD_TRACE"`,
		"CHORUS_REQUIRE_OPEN_TRACE=1 CHORUS_REQUIRE_SOURCE_INTAKE_EFFECT_TRACE=1",
		`unshare --net --map-current-user go test ./internal/cli ./internal/run -run "$WITNESS_TESTS"`,
	} {
		if !strings.Contains(script, command) {
			t.Fatalf("offline gate lost caller-preserving suite or required witness command: %s", command)
		}
	}
}

func TestOfflineGateAuditsActualUringRecords(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("offline gate uses Linux strace")
	}
	data, err := os.ReadFile(filepath.Join("..", "..", "scripts", "offline-gate.sh"))
	if err != nil {
		t.Fatal(err)
	}
	const declaration = "audit_trace() {\n"
	_, rest, found := strings.Cut(string(data), declaration)
	body, _, closed := strings.Cut(rest, "\n}\n")
	if !found || !closed {
		t.Fatal("cannot locate offline gate audit function")
	}
	for _, tc := range []struct {
		name, trace string
		wantExit    int
	}{
		{"argv", `42 execve("/tmp/test-tracer", ["test-tracer", "io_uring_setup", "io_uring_enter("], 0x123) = 0`, 0},
		{"injected", "42 io_uring_setup(0, NULL) = -1 EPERM (Operation not permitted) (INJECTED)", 0},
		{"resumed_injected", "42 io_uring_setup(0, NULL <unfinished ...>\n42 <... io_uring_setup resumed>) = -1 EPERM (Operation not permitted) (INJECTED)", 0},
		{"not_injected", "42 <... io_uring_setup resumed>) = -1 ENOSYS (Function not implemented)", 1},
		{"enter", "42 io_uring_enter(-1, 0, 0, 0, NULL, 0) = -1 EBADF (Bad file descriptor)", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			trace := filepath.Join(t.TempDir(), "receipt.trace")
			if err := os.WriteFile(trace, []byte(tc.trace+"\n"), 0600); err != nil {
				t.Fatal(err)
			}
			command := declaration + body + "\n}\nCHORUS_CREDENTIAL_CANARIES= CREDENTIAL_OPEN_COUNT=0 PROVIDER_CALL_COUNT=0\naudit_trace \"$1\""
			cmd := exec.Command("/bin/sh", "-ec", command, "offline-audit-test", trace)
			out, err := cmd.CombinedOutput()
			code := 0
			if exit, ok := err.(*exec.ExitError); ok {
				code = exit.ExitCode()
			} else if err != nil {
				t.Fatal(err)
			}
			if code != tc.wantExit {
				t.Fatalf("audit exit=%d want=%d: %s", code, tc.wantExit, out)
			}
		})
	}
}

func TestOfflineWitnessTracerKeepsSpecificAndGlobalAudit(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("offline gate uses Linux strace")
	}
	root := t.TempDir()
	tracer := filepath.Join(root, "tracer")
	invocation := filepath.Join(root, "invocation")
	output := filepath.Join(root, "effects.trace")
	if err := os.WriteFile(tracer, []byte(`#!/bin/sh
printf '%s\n' "$@" >"$INVOCATION"
while [ "$1" != -o ]; do shift; done
printf 'known trace evidence\n' >"$2"
exit 17
`), 0700); err != nil {
		t.Fatal(err)
	}
	wrapper := filepath.Join("..", "..", "scripts", "offline-witness-strace.sh")
	run := func(args ...string) error {
		cmd := exec.Command("/bin/sh", append([]string{wrapper}, args...)...)
		cmd.Env = append(os.Environ(), "INVOCATION="+invocation,
			"CHORUS_OFFLINE_REAL_STRACE="+tracer, "CHORUS_OFFLINE_TRACE_DIR="+root,
			"CHORUS_OFFLINE_AUDIT_CALLS=openat,connect,io_uring_setup,io_uring_enter")
		return cmd.Run()
	}
	err := run("-f", "-qq", "-y", "-s", "4096", "-e", "trace=%file,write", "-o", output, "/bin/true")
	if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 17 {
		t.Fatalf("wrapper did not preserve tracer exit: %v", err)
	}
	args, err := os.ReadFile(invocation)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"trace=%file,write,openat,connect,io_uring_setup,io_uring_enter", "inject=io_uring_setup:error=EPERM", "-y\n--\n/bin/true\n"} {
		if !strings.Contains(string(args), want) {
			t.Fatalf("expected %q in tracer arguments: %s", want, args)
		}
	}
	evidence, err := os.ReadFile(output)
	receipts, globErr := filepath.Glob(filepath.Join(root, "witness.*"))
	if err != nil || globErr != nil || len(receipts) != 1 || string(evidence) != "known trace evidence\n" {
		t.Fatalf("missing witness or audit evidence: %q %v %v %v", evidence, err, receipts, globErr)
	}
	audit, err := os.ReadFile(receipts[0])
	if err != nil || string(audit) != string(evidence) {
		t.Fatalf("witness and audit trace differ: %q %v", audit, err)
	}
	for _, forbidden := range []string{"inject=io_uring_setup:retval=0", "trace=!openat"} {
		if exit, ok := run("-f", "-qq", "-s", "4096", "-e", forbidden, "-o", output, "/bin/true").(*exec.ExitError); !ok || exit.ExitCode() != 2 {
			t.Fatalf("witness did not reject non-additive trace argument %q", forbidden)
		}
	}
}
