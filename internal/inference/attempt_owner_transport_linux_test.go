//go:build linux

package inference

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func ownerTestFiles(t *testing.T) [3]*os.File {
	t.Helper()
	in, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	out, err := os.OpenFile(filepath.Join(t.TempDir(), "stdout"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		in.Close()
		t.Fatal(err)
	}
	errFile, err := os.OpenFile(filepath.Join(t.TempDir(), "stderr"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		in.Close()
		out.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() { in.Close(); out.Close(); errFile.Close() })
	return [3]*os.File{in, out, errFile}
}

func ownerInvocationForTest(t *testing.T, executable string, argv ...string) ownerInvocation {
	t.Helper()
	return ownerInvocation{AttemptNonce: "attempt-test-001", ClientRef: "fixture-client", Executable: executable, Argv: argv, WorkDir: t.TempDir()}
}

func prepareOwnerForTest(t *testing.T, inv ownerInvocation, execution, operation time.Duration) *preparedAttemptOwner {
	t.Helper()
	files := ownerTestFiles(t)
	execBound := time.Now().Add(execution)
	opBound := time.Now().Add(operation)
	owner, err := prepareAttemptOwner(context.Background(), inv, files, execBound, opBound, 100*time.Millisecond)
	if err != nil {
		if owner != nil {
			_ = owner.Cancel()
			_ = owner.Finish()
		}
		t.Fatalf("prepare private owner: %v", err)
	}
	t.Cleanup(func() {
		if owner != nil {
			_ = owner.conn.Close()
		}
	})
	return owner
}

func TestAttemptOwnerTransportRequiresTerminalSeal(t *testing.T) {
	owner := prepareOwnerForTest(t, ownerInvocationForTest(t, "/bin/true", "/bin/true"), 3*time.Second, 5*time.Second)
	if knowledge := owner.Start(context.Background()); knowledge != ownerKnownStarted {
		t.Fatalf("start knowledge=%v", knowledge)
	}
	for {
		frame, err := owner.receiveUntil(nil, owner.operationBound)
		if err != nil {
			_ = owner.Finish()
			t.Fatal(err)
		}
		if frame.Kind == "CLIENT_STATUS" {
			if err := owner.accept(frame, "CLIENT_STATUS"); err != nil {
				_ = owner.Finish()
				t.Fatal(err)
			}
			owner.rememberStatus(frame)
			continue
		}
		if frame.Kind != "SEAL_PROPOSE" {
			_ = owner.Finish()
			t.Fatalf("helper completed without proposing an ordered control seal: %s", frame.Kind)
		}
		owner.mu.Lock()
		owner.pending = &frame
		owner.mu.Unlock()
		result := owner.Finish()
		if !result.EstablishedComplete() {
			t.Fatalf("ordered seal did not establish complete ownership: %+v", result)
		}
		break
	}
}

func awaitOwnerSealProposal(t *testing.T, owner *preparedAttemptOwner) ownerFrame {
	t.Helper()
	for {
		frame, err := owner.receiveUntil(nil, owner.operationBound)
		if err != nil {
			t.Fatal(err)
		}
		if frame.Kind == "CLIENT_STATUS" {
			if err := owner.accept(frame, "CLIENT_STATUS"); err != nil {
				t.Fatal(err)
			}
			owner.rememberStatus(frame)
			continue
		}
		if frame.Kind != "SEAL_PROPOSE" {
			t.Fatalf("expected terminal proposal, got %s", frame.Kind)
		}
		return frame
	}
}

func TestAttemptOwnerTransportQueuedInvalidControlsCannotSealPositive(t *testing.T) {
	for _, mode := range []string{"duplicate-start", "malformed", "mismatched"} {
		t.Run(mode, func(t *testing.T) {
			owner := prepareOwnerForTest(t, ownerInvocationForTest(t, "/bin/true", "/bin/true"), 3*time.Second, 5*time.Second)
			if owner.Start(context.Background()) != ownerKnownStarted {
				t.Fatal("selected start was not acknowledged")
			}
			proposal := awaitOwnerSealProposal(t, owner)
			owner.mu.Lock()
			owner.pending = &proposal
			owner.mu.Unlock()
			switch mode {
			case "duplicate-start":
				if err := owner.send(ownerFrame{Kind: "START"}); err != nil {
					t.Fatal(err)
				}
			case "malformed":
				if _, _, err := owner.conn.WriteMsgUnix([]byte(`{"kind":`), nil, nil); err != nil {
					t.Fatal(err)
				}
			case "mismatched":
				frame := ownerFrame{Kind: "CANCEL", Sequence: 3, AttemptNonce: "wrong", ClientRef: owner.inv.ClientRef, RequestSHA256: owner.digest}
				if err := writeOwnerFrame(owner.conn, frame); err != nil {
					t.Fatal(err)
				}
			}
			if err := owner.sealControl(); err != nil {
				t.Fatal(err)
			}
			result := owner.Finish()
			if result.StartKnown != ownerKnownStarted || !result.LineageClosed || result.EstablishedComplete() || result.ProtocolValid {
				t.Fatalf("invalid queued prefix was admitted: %+v", result)
			}
		})
	}
}

func TestAttemptOwnerTransportCancelHistoryAcrossTerminalSeal(t *testing.T) {
	for _, phase := range []string{"prepared", "active", "after-seal"} {
		t.Run(phase, func(t *testing.T) {
			executable, argv := "/bin/true", []string{"/bin/true"}
			if phase == "active" {
				executable, argv = "/bin/sh", []string{"/bin/sh", "-c", "sleep 60 & exit 37"}
			}
			owner := prepareOwnerForTest(t, ownerInvocationForTest(t, executable, argv...), 3*time.Second, 5*time.Second)
			if phase == "prepared" {
				if err := owner.Cancel(); err != nil {
					t.Fatal(err)
				}
				if owner.Start(context.Background()) != ownerKnownNoStart {
					t.Fatal("prepared cancellation did not resolve no-start")
				}
			} else {
				if owner.Start(context.Background()) != ownerKnownStarted {
					t.Fatal("selected client start was not acknowledged")
				}
				if phase == "active" {
					if err := owner.Cancel(); err != nil {
						t.Fatal(err)
					}
				}
			}
			proposal := awaitOwnerSealProposal(t, owner)
			owner.mu.Lock()
			owner.pending = &proposal
			owner.mu.Unlock()
			if phase == "after-seal" {
				if err := owner.send(ownerFrame{Kind: "SEAL"}); err != nil {
					t.Fatal(err)
				}
			}
			if err := owner.send(ownerFrame{Kind: "CANCEL"}); err != nil {
				t.Fatal(err)
			}
			if phase == "after-seal" {
				owner.mu.Lock()
				owner.sealSent = true
				owner.mu.Unlock()
				if err := owner.conn.CloseWrite(); err != nil {
					t.Fatal(err)
				}
			} else if err := owner.sealControl(); err != nil {
				t.Fatal(err)
			}
			result := owner.Finish()
			if result.EstablishedComplete() || result.ProtocolValid {
				t.Fatalf("CANCEL history violation was admitted at %s: %+v", phase, result)
			}
		})
	}
}

func TestAttemptOwnerTransportCancelSealOrderIsStable(t *testing.T) {
	for _, sealFirst := range []bool{false, true} {
		t.Run(fmt.Sprintf("seal-first-%t", sealFirst), func(t *testing.T) {
			owner := prepareOwnerForTest(t, ownerInvocationForTest(t, "/bin/true", "/bin/true"), 3*time.Second, 5*time.Second)
			if owner.Start(context.Background()) != ownerKnownStarted {
				t.Fatal("selected start was not acknowledged")
			}
			proposal := awaitOwnerSealProposal(t, owner)
			owner.mu.Lock()
			owner.pending = &proposal
			owner.mu.Unlock()
			if sealFirst {
				if err := owner.sealControl(); err != nil {
					t.Fatal(err)
				}
				if err := owner.Cancel(); err != nil {
					t.Fatal(err)
				}
			} else {
				if err := owner.Cancel(); err != nil {
					t.Fatal(err)
				}
				if err := owner.sealControl(); err != nil {
					t.Fatal(err)
				}
			}
			result := owner.Finish()
			if !result.EstablishedComplete() {
				t.Fatalf("CANCEL/SEAL order lost valid prefix: %+v", result)
			}
		})
	}
}

func TestAttemptOwnerTransportStartStatusAndFDIsolation(t *testing.T) {
	inv := ownerInvocationForTest(t, "/bin/sh", "/bin/sh", "-c", "test ! -e /proc/self/fd/3 && test ! -e /proc/self/fd/4 && test ! -e /proc/self/fd/5 && test ! -e /proc/self/fd/6 && test ! -e /proc/self/fd/7")
	owner := prepareOwnerForTest(t, inv, 3*time.Second, 5*time.Second)
	if knowledge := owner.Start(context.Background()); knowledge != ownerKnownStarted {
		t.Fatalf("start knowledge=%v", knowledge)
	}
	result := owner.Finish()
	if result.StartKnown != ownerKnownStarted || !result.ProcessStatusKnown || result.ExitCode == nil || *result.ExitCode != 0 || !result.LineageClosed || result.HelperExitCode == nil || *result.HelperExitCode != 0 {
		t.Fatalf("actual process/helper result mismatch: %+v", result)
	}
}

func TestAttemptOwnerTransportRetainsNoStartDiagnostic(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing-selected-client")
	owner := prepareOwnerForTest(t, ownerInvocationForTest(t, missing, missing), 2*time.Second, 4*time.Second)
	if knowledge := owner.Start(context.Background()); knowledge != ownerKnownNoStart {
		t.Fatalf("start=%v", knowledge)
	}
	result := owner.Finish()
	if result.StartDiagnostic == "" || !result.LineageClosed || !result.EstablishedComplete() {
		t.Fatalf("exec failure diagnostic lost or conflated with cleanup: %+v", result)
	}
}

func TestAttemptOwnerTransportKnownNoStartAndPreparedCancel(t *testing.T) {
	t.Run("exec-failure", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "missing-client")
		owner := prepareOwnerForTest(t, ownerInvocationForTest(t, missing, missing), 2*time.Second, 4*time.Second)
		if knowledge := owner.Start(context.Background()); knowledge != ownerKnownNoStart {
			t.Fatalf("failed exec knowledge=%v", knowledge)
		}
		result := owner.Finish()
		if result.StartKnown != ownerKnownNoStart || result.ProcessStatusKnown || !result.LineageClosed || result.HelperExitCode == nil || *result.HelperExitCode != 0 {
			t.Fatalf("no-start result: %+v", result)
		}
	})
	for _, preCancelContext := range []bool{false, true} {
		t.Run(fmt.Sprintf("cancel-before-start-%t", preCancelContext), func(t *testing.T) {
			owner := prepareOwnerForTest(t, ownerInvocationForTest(t, "/bin/true", "/bin/true"), 2*time.Second, 4*time.Second)
			ctx := context.Background()
			if preCancelContext {
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			} else if err := owner.Cancel(); err != nil {
				t.Fatal(err)
			}
			if knowledge := owner.Start(ctx); knowledge != ownerKnownNoStart {
				t.Fatalf("cancelled prepared start resolved as %v", knowledge)
			}
			result := owner.Finish()
			if result.StartKnown != ownerKnownNoStart || !result.LineageClosed || result.ProcessStatusKnown {
				t.Fatalf("prepared cancel result: %+v", result)
			}
		})
	}
}

func TestAttemptOwnerTransportHeldChildAndCancellation(t *testing.T) {
	inv := ownerInvocationForTest(t, "/bin/sh", "/bin/sh", "-c", "sleep 60 & /bin/true; exit 0")
	owner := prepareOwnerForTest(t, inv, 10*time.Second, 13*time.Second)
	if knowledge := owner.Start(context.Background()); knowledge != ownerKnownStarted {
		t.Fatalf("start knowledge=%v", knowledge)
	}
	if err := owner.Cancel(); err != nil {
		t.Fatal(err)
	}
	result := owner.Finish()
	if result.StartKnown != ownerKnownStarted || !result.ProcessStatusKnown || (result.ExitCode == nil && result.ExitSignal == "") || !result.LineageClosed || result.HelperExitCode == nil || *result.HelperExitCode != 0 {
		t.Fatalf("cancelled lineage result: %+v", result)
	}
}

func TestAttemptOwnerTransportExpiredBeforeStartCannotLaunch(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "unexpected-start")
	inv := ownerInvocationForTest(t, "/bin/sh", "/bin/sh", "-c", "touch "+marker)
	executionBound := time.Now().Add(150 * time.Millisecond)
	owner, err := prepareAttemptOwner(context.Background(), inv, ownerTestFiles(t), executionBound, executionBound.Add(3*time.Second), 100*time.Millisecond)
	if err != nil {
		if owner != nil {
			_ = owner.Cancel()
			_ = owner.Finish()
		}
		t.Fatal(err)
	}
	if delay := time.Until(executionBound.Add(10 * time.Millisecond)); delay > 0 {
		time.Sleep(delay)
	}
	if knowledge := owner.Start(context.Background()); knowledge != ownerKnownNoStart {
		t.Fatalf("expired start knowledge=%v", knowledge)
	}
	result := owner.Finish()
	if result.StartKnown != ownerKnownNoStart || !result.LineageClosed {
		t.Fatalf("expired before start result: %+v", result)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("expired execution launched client: stat=%v", err)
	}
}

func TestAttemptOwnerTransportPreservesEarlierOperationBoundAndClippedGrace(t *testing.T) {
	inv := ownerInvocationForTest(t, "/bin/sh", "/bin/sh", "-c", "exec /bin/sleep 60")
	now := time.Now()
	executionBound := now.Add(5 * time.Second)
	operationBound := now.Add(4 * time.Second)
	owner, err := prepareAttemptOwner(context.Background(), inv, ownerTestFiles(t), executionBound, operationBound, 10*time.Second)
	if err != nil {
		if owner != nil {
			_ = owner.Cancel()
			_ = owner.Finish()
		}
		t.Fatalf("earlier outer bound / clipped grace rejected: %v", err)
	}
	if owner.Start(context.Background()) != ownerKnownStarted {
		t.Fatal("client did not start under distinct bounds")
	}
	if err := owner.Cancel(); err != nil {
		t.Fatal(err)
	}
	if result := owner.Finish(); !result.EstablishedComplete() {
		t.Fatalf("clipped cancellation did not retain original bounds: %+v", result)
	}
}

func TestAttemptOwnerTransportRejectsAlreadyExpiredSetup(t *testing.T) {
	inv := ownerInvocationForTest(t, "/bin/true", "/bin/true")
	files := ownerTestFiles(t)
	past := time.Now().Add(-time.Millisecond)
	if owner, err := prepareAttemptOwner(context.Background(), inv, files, past, past, 0); err == nil {
		if owner != nil {
			_ = owner.Cancel()
			_ = owner.Finish()
		}
		t.Fatal("already-expired setup was admitted")
	}
}

func TestAttemptOwnerTransportExecutionBoundAndControlLoss(t *testing.T) {
	t.Run("execution-bound", func(t *testing.T) {
		inv := ownerInvocationForTest(t, "/bin/sh", "/bin/sh", "-c", "sleep 60 & /bin/true; exit 0")
		owner := prepareOwnerForTest(t, inv, 250*time.Millisecond, 3*time.Second)
		if knowledge := owner.Start(context.Background()); knowledge != ownerKnownStarted {
			t.Fatalf("start knowledge=%v", knowledge)
		}
		result := owner.Finish()
		if result.StartKnown != ownerKnownStarted || !result.LineageClosed || result.ExitCode == nil || *result.ExitCode != 0 {
			t.Fatalf("fixed execution bound result: %+v", result)
		}
	})
	t.Run("lost-control-after-start", func(t *testing.T) {
		inv := ownerInvocationForTest(t, "/bin/sh", "/bin/sh", "-c", "sleep 60 & /bin/true; exit 0")
		owner := prepareOwnerForTest(t, inv, 10*time.Second, 13*time.Second)
		if knowledge := owner.Start(context.Background()); knowledge != ownerKnownStarted {
			t.Fatalf("start knowledge=%v", knowledge)
		}
		owner.closeControlForTest()
		result := owner.Finish()
		if result.StartKnown != ownerKnownStarted || result.LineageClosed || result.HelperExitCode == nil {
			t.Fatalf("lost control erased established start or claimed closure: %+v", result)
		}
	})
}

func TestAttemptOwnerTransportRetainsClientStatusWhenControlIsLost(t *testing.T) {
	inv := ownerInvocationForTest(t, "/bin/sh", "/bin/sh", "-c", "(/bin/sleep 60) & exit 37")
	owner := prepareOwnerForTest(t, inv, 10*time.Second, 13*time.Second)
	if knowledge := owner.Start(context.Background()); knowledge != ownerKnownStarted {
		t.Fatalf("start=%v", knowledge)
	}
	frame, err := owner.receiveUntil(nil, owner.operationBound)
	if err != nil {
		t.Fatal(err)
	}
	if frame.Kind != "CLIENT_STATUS" {
		t.Fatalf("selected client status was not separately observed before held-child cleanup: %s", frame.Kind)
	}
	if err := owner.accept(frame, "CLIENT_STATUS"); err != nil {
		t.Fatal(err)
	}
	owner.rememberStatus(frame)
	owner.closeControlForTest()
	result := owner.Finish()
	if result.StartKnown != ownerKnownStarted || !result.ProcessStatusKnown || result.ExitCode == nil || *result.ExitCode != 37 || result.LineageClosed {
		t.Fatalf("control loss erased already-observed client status: %+v", result)
	}
}

func TestAttemptOwnerTransportInvalidPacketsFailClosed(t *testing.T) {
	cases := []string{"wrong-identity", "truncated", "ancillary"}
	for _, mode := range cases {
		t.Run(mode, func(t *testing.T) {
			marker := filepath.Join(t.TempDir(), "client-started")
			inv := ownerInvocationForTest(t, "/bin/sh", "/bin/sh", "-c", "touch "+marker)
			owner := prepareOwnerForTest(t, inv, 3*time.Second, 5*time.Second)
			switch mode {
			case "wrong-identity":
				frame := ownerFrame{Kind: "START", Sequence: 2, AttemptNonce: "wrong", ClientRef: inv.ClientRef, RequestSHA256: owner.digest}
				if err := writeOwnerFrame(owner.conn, frame); err != nil {
					t.Fatal(err)
				}
			case "truncated":
				oversized := make([]byte, ownerFrameLimit+128)
				if _, _, err := owner.conn.WriteMsgUnix(oversized, nil, nil); err != nil {
					t.Fatal(err)
				}
			case "ancillary":
				file, err := os.Open(os.DevNull)
				if err != nil {
					t.Fatal(err)
				}
				defer file.Close()
				packet, _ := json.Marshal(ownerFrame{Kind: "START", Sequence: 2, AttemptNonce: inv.AttemptNonce, ClientRef: inv.ClientRef, RequestSHA256: owner.digest})
				if _, _, err := owner.conn.WriteMsgUnix(packet, unix.UnixRights(int(file.Fd())), nil); err != nil {
					t.Fatal(err)
				}
			}
			result := owner.Finish()
			if result.StartKnown != ownerStartUnknown || result.EstablishedComplete() || !result.HelperJoined {
				t.Fatalf("invalid packet was not unknown and joined: %+v", result)
			}
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Fatalf("invalid packet authorized selected client start: stat=%v", err)
			}
		})
	}
}

func TestAttemptOwnerTransportDuplicateStartFailsClosed(t *testing.T) {
	inv := ownerInvocationForTest(t, "/bin/sh", "/bin/sh", "-c", "sleep 60 & /bin/true; exit 0")
	owner := prepareOwnerForTest(t, inv, 10*time.Second, 13*time.Second)
	if knowledge := owner.Start(context.Background()); knowledge != ownerKnownStarted {
		t.Fatalf("start knowledge=%v", knowledge)
	}
	if err := owner.send(ownerFrame{Kind: "START"}); err != nil {
		t.Fatal(err)
	}
	result := owner.Finish()
	if result.StartKnown != ownerKnownStarted || result.EstablishedComplete() || result.HelperExitCode == nil {
		t.Fatalf("duplicate start erased established start or admitted an invalid prefix: %+v", result)
	}
}

func TestAttemptOwnerTransportHelperLossAfterStartedIsUnknown(t *testing.T) {
	stdinR, stdinW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer stdinW.Close()
	files := ownerTestFiles(t)
	files[0].Close()
	files[0] = stdinR
	marker := filepath.Join(t.TempDir(), "client-finished")
	command := "IFS= read -r x; printf done > '" + marker + "'"
	inv := ownerInvocationForTest(t, "/bin/sh", "/bin/sh", "-c", command)
	operation := time.Now().Add(5 * time.Second)
	owner, err := prepareAttemptOwner(context.Background(), inv, files, time.Now().Add(3*time.Second), operation, 100*time.Millisecond)
	if err != nil {
		if owner != nil {
			_ = owner.Cancel()
			_ = owner.Finish()
		}
		t.Fatal(err)
	}
	if knowledge := owner.Start(context.Background()); knowledge != ownerKnownStarted {
		t.Fatalf("start knowledge=%v", knowledge)
	}
	if err := owner.helper.Kill(); err != nil {
		t.Fatalf("test helper-loss cut: %v", err)
	}
	result := owner.Finish()
	if result.StartKnown != ownerKnownStarted || result.LineageClosed {
		t.Fatalf("helper loss erased established start or claimed closure: %+v", result)
	}
	if _, err := stdinW.Write([]byte("release\n")); err != nil {
		t.Fatal(err)
	}
	_ = stdinW.Close()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(marker); err == nil {
			time.Sleep(25 * time.Millisecond)
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("orphaned test client did not finish after its explicit input release")
}

func TestAttemptOwnerTransportSelectedClientHasOwnProcessGroup(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "selected-pid")
	inv := ownerInvocationForTest(t, "/bin/sh", "/bin/sh", "-c", "printf %s $$ > '"+marker+"'; exec /bin/sleep 60")
	owner := prepareOwnerForTest(t, inv, 10*time.Second, 13*time.Second)
	if owner.Start(context.Background()) != ownerKnownStarted {
		t.Fatal("selected-client start was not acknowledged")
	}
	deadline := time.Now().Add(time.Second)
	var pid int
	for time.Now().Before(deadline) {
		raw, err := os.ReadFile(marker)
		if err == nil {
			pid, _ = strconv.Atoi(strings.TrimSpace(string(raw)))
			break
		}
		time.Sleep(time.Millisecond)
	}
	if pid <= 0 {
		_ = owner.Cancel()
		_ = owner.Finish()
		t.Fatal("selected client did not publish its fixture PID")
	}
	pgid, err := unix.Getpgid(pid)
	if err != nil {
		t.Fatal(err)
	}
	if pgid != pid {
		_ = owner.Cancel()
		_ = owner.Finish()
		t.Fatalf("selected client inherited process group %d, want own group %d", pgid, pid)
	}
	if err := owner.Cancel(); err != nil {
		t.Fatal(err)
	}
	if result := owner.Finish(); !result.EstablishedComplete() {
		t.Fatalf("selected-client cancellation did not join: %+v", result)
	}
}

const ownerGroupFixtureEnv = "CHORUS_ATTEMPT_OWNER_SIGINT_FIXTURE"

func TestAttemptOwnerTransportSIGINTGroupFixture(t *testing.T) {
	if os.Getenv(ownerGroupFixtureEnv) == "" {
		return
	}
	ready := os.NewFile(3, "fixture-ready")
	command := os.NewFile(4, "fixture-command")
	ack := os.NewFile(5, "fixture-ack")
	if ready == nil || command == nil || ack == nil {
		t.Fatal("missing fixture barriers")
	}
	defer ready.Close()
	defer command.Close()
	defer ack.Close()
	first := prepareOwnerForTest(t, ownerInvocationForTest(t, "/bin/sh", "/bin/sh", "-c", "/bin/sleep 60 & /bin/true; exit 0"), 10*time.Second, 13*time.Second)
	second := prepareOwnerForTest(t, ownerInvocationForTest(t, "/bin/sh", "/bin/sh", "-c", "exec /bin/sleep 60"), 10*time.Second, 13*time.Second)
	if first.Start(context.Background()) != ownerKnownStarted || second.Start(context.Background()) != ownerKnownStarted {
		t.Fatal("fixture attempts did not start")
	}
	caught := make(chan os.Signal, 1)
	signal.Notify(caught, syscall.SIGINT)
	defer signal.Stop(caught)
	if _, err := ready.Write([]byte{1}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-caught:
	case <-time.After(4 * time.Second):
		t.Fatal("controller did not receive its process-group SIGINT")
	}
	if err := first.Cancel(); err != nil {
		t.Fatal(err)
	}
	if result := first.Finish(); !result.EstablishedComplete() {
		t.Fatalf("SIGINT-cancelled attempt did not join: %+v", result)
	}
	if _, err := ack.Write([]byte{'A'}); err != nil {
		t.Fatal(err)
	}
	_ = command.SetReadDeadline(time.Now().Add(4 * time.Second))
	var request [1]byte
	if _, err := command.Read(request[:]); err != nil || request[0] != 'C' {
		t.Fatalf("separate attempt control: %q %v", request, err)
	}
	if err := second.Cancel(); err != nil {
		t.Fatal(err)
	}
	if result := second.Finish(); !result.EstablishedComplete() {
		t.Fatalf("separate attempt was not responsive after SIGINT: %+v", result)
	}
	if _, err := ack.Write([]byte{'D'}); err != nil {
		t.Fatal(err)
	}
}

const ownerLateFixtureEnv = "CHORUS_ATTEMPT_OWNER_LATE_FINAL_FIXTURE"

func TestAttemptOwnerTransportLateFinalFixture(t *testing.T) {
	if os.Getenv(ownerLateFixtureEnv) == "" {
		return
	}
	ready := os.NewFile(3, "late-final-ready")
	if ready == nil {
		t.Fatal("missing late-final barrier")
	}
	defer ready.Close()
	operation := time.Now().Add(2 * time.Second)
	execution := operation.Add(-250 * time.Millisecond)
	owner, err := prepareAttemptOwner(context.Background(), ownerInvocationForTest(t, "/bin/true", "/bin/true"), ownerTestFiles(t), execution, operation, 0)
	if err != nil {
		if owner != nil {
			_ = owner.Cancel()
			_ = owner.Finish()
		}
		t.Fatal(err)
	}
	if owner.Start(context.Background()) != ownerKnownStarted {
		t.Fatal("late fixture start not established")
	}
	proposal := awaitOwnerSealProposal(t, owner)
	owner.mu.Lock()
	owner.pending = &proposal
	owner.mu.Unlock()
	if err := owner.sealControl(); err != nil {
		t.Fatal(err)
	}
	var deadline [8]byte
	binary.LittleEndian.PutUint64(deadline[:], uint64(operation.UnixNano()))
	if _, err := ready.Write(deadline[:]); err != nil {
		t.Fatal(err)
	}
	if err := unix.Kill(os.Getpid(), unix.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	result := owner.Finish()
	if result.StartKnown != ownerKnownStarted || !result.ProcessStatusKnown || result.ExitCode == nil || *result.ExitCode != 0 || result.EstablishedComplete() {
		t.Fatalf("late observation was admitted or earlier facts lost: %+v", result)
	}
}

func TestAttemptOwnerTransportRejectsLateFinalObservation(t *testing.T) {
	readyR, readyW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer readyR.Close()
	cmd := exec.Command(os.Args[0], "-test.run=^TestAttemptOwnerTransportLateFinalFixture$")
	cmd.Env = append(os.Environ(), ownerLateFixtureEnv+"=1")
	cmd.ExtraFiles = []*os.File{readyW}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	readyW.Close()
	defer func() { _ = unix.Kill(cmd.Process.Pid, unix.SIGCONT); _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	var raw [8]byte
	_ = readyR.SetReadDeadline(time.Now().Add(8 * time.Second))
	if _, err := readyR.Read(raw[:]); err != nil {
		t.Fatalf("late-final fixture barrier: %v", err)
	}
	deadline := time.Unix(0, int64(binary.LittleEndian.Uint64(raw[:]))).Add(25 * time.Millisecond)
	if delay := time.Until(deadline); delay > 0 {
		time.Sleep(delay)
	}
	if err := unix.Kill(cmd.Process.Pid, unix.SIGCONT); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("late-final fixture: %v", err)
	}
}

func TestAttemptOwnerTransportSIGINTIsolation(t *testing.T) {
	readyR, readyW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer readyR.Close()
	commandR, commandW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer commandW.Close()
	ackR, ackW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer ackR.Close()
	cmd := exec.Command(os.Args[0], "-test.run=^TestAttemptOwnerTransportSIGINTGroupFixture$")
	var fixtureOutput bytes.Buffer
	cmd.Stdout = &fixtureOutput
	cmd.Stderr = &fixtureOutput
	cmd.Env = append(os.Environ(), ownerGroupFixtureEnv+"=1")
	cmd.ExtraFiles = []*os.File{readyW, commandR, ackW}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	readyW.Close()
	commandR.Close()
	ackW.Close()
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	if pgid, err := unix.Getpgid(cmd.Process.Pid); err != nil || pgid != cmd.Process.Pid {
		t.Fatalf("fixture controller lacks private group: pgid=%d err=%v", pgid, err)
	}
	_ = readyR.SetReadDeadline(time.Now().Add(8 * time.Second))
	var ready [1]byte
	if _, err := readyR.Read(ready[:]); err != nil || ready[0] != 1 {
		t.Fatalf("fixture readiness: %v %v", ready, err)
	}
	if err := unix.Kill(-cmd.Process.Pid, unix.SIGINT); err != nil {
		t.Fatal(err)
	}
	_ = ackR.SetReadDeadline(time.Now().Add(8 * time.Second))
	var state [1]byte
	if _, err := ackR.Read(state[:]); err != nil || state[0] != 'A' {
		t.Fatalf("first attempt did not survive controller SIGINT: %q %v; fixture output: %s", state, err, fixtureOutput.String())
	}
	if _, err := commandW.Write([]byte{'C'}); err != nil {
		t.Fatal(err)
	}
	if _, err := ackR.Read(state[:]); err != nil || state[0] != 'D' {
		t.Fatalf("separate attempt failed explicit cancellation: %q %v", state, err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("SIGINT fixture controller: %v", err)
	}
}

func TestAttemptOwnerTransportHelperLeavesControllerProcessGroup(t *testing.T) {
	owner := prepareOwnerForTest(t, ownerInvocationForTest(t, "/bin/true", "/bin/true"), 3*time.Second, 5*time.Second)
	controllerPGID, err := unix.Getpgid(0)
	if err != nil {
		t.Fatal(err)
	}
	helperPGID, err := unix.Getpgid(owner.helper.Pid)
	if err != nil {
		t.Fatal(err)
	}
	if helperPGID == controllerPGID {
		_ = owner.Finish()
		t.Fatalf("helper inherited controller foreground process group %d", controllerPGID)
	}
	_ = owner.Cancel()
	_ = owner.Finish()
}

func TestAttemptOwnerTransportPreservesLargeArgvAndEqualBounds(t *testing.T) {
	for _, tc := range []struct {
		name        string
		equalBounds bool
		arg         string
	}{
		{name: "20KiB-argument", arg: strings.Repeat("x", 20<<10)},
		{name: "over-64KiB-request", arg: strings.Repeat("y", 20<<10) + strings.Repeat("z", 20<<10) + strings.Repeat("w", 20<<10) + strings.Repeat("q", 20<<10)},
		{name: "equal-bounds-zero-grace", equalBounds: true, arg: "small"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			argv := []string{"/bin/sh", "-c", "printf %s \"$@\"", "sh", tc.arg}
			workDir := t.TempDir()
			direct := exec.Command(argv[0], argv[1:]...)
			direct.Dir = workDir
			want, err := direct.Output()
			if err != nil {
				t.Fatalf("direct exec rejected valid fixture: %v", err)
			}
			files := ownerTestFiles(t)
			stdoutPath := files[1].Name()
			inv := ownerInvocationForTest(t, argv[0], argv...)
			inv.WorkDir = workDir
			execBound := time.Now().Add(4 * time.Second)
			opBound := execBound.Add(2 * time.Second)
			grace := 100 * time.Millisecond
			if tc.equalBounds {
				opBound = execBound
				grace = 0
			}
			owner, err := prepareAttemptOwner(context.Background(), inv, files, execBound, opBound, grace)
			if err != nil {
				if owner != nil {
					_ = owner.Cancel()
					_ = owner.Finish()
				}
				t.Fatalf("prepare valid exec argv/bounds: %v", err)
			}
			if knowledge := owner.Start(context.Background()); knowledge != ownerKnownStarted {
				_ = owner.Finish()
				t.Fatalf("start=%v", knowledge)
			}
			result := owner.Finish()
			if result.StartKnown != ownerKnownStarted || !result.ProcessStatusKnown || result.ExitCode == nil || *result.ExitCode != 0 || !result.LineageClosed || result.HelperExitCode == nil || *result.HelperExitCode != 0 {
				t.Fatalf("large argv/equal-bound result: %+v", result)
			}
			got, err := os.ReadFile(stdoutPath)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != string(want) {
				t.Fatalf("argv execution mismatch: got %d bytes want %d", len(got), len(want))
			}
		})
	}
}

func countAttemptOwnerFDs(t *testing.T) int {
	t.Helper()
	entries, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		t.Fatal(err)
	}
	return len(entries)
}

func TestAttemptOwnerTransportRejectsStreamSocketFraming(t *testing.T) {
	fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	leftFile, rightFile := os.NewFile(uintptr(fds[0]), "stream-left"), os.NewFile(uintptr(fds[1]), "stream-right")
	defer leftFile.Close()
	defer rightFile.Close()
	conn, err := asUnixConn(leftFile)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := readOwnerFrame(conn); err == nil {
		t.Fatal("stream socket admitted as private packet framing")
	}
}

func TestAttemptOwnerTransportRightsRejectionClosesReceivedFDs(t *testing.T) {
	for _, tc := range []struct {
		name      string
		rights    int
		malformed bool
	}{{"rights", 1, false}, {"truncated-malformed-rights", 96, true}} {
		t.Run(tc.name, func(t *testing.T) {
			leftFile, rightFile, err := newSeqpacketPair()
			if err != nil {
				t.Fatal(err)
			}
			left, err := asUnixConn(leftFile)
			if err != nil {
				t.Fatal(err)
			}
			right, err := asUnixConn(rightFile)
			if err != nil {
				t.Fatal(err)
			}
			defer left.Close()
			defer right.Close()
			leftFile.Close()
			rightFile.Close()
			files := make([]*os.File, tc.rights)
			rights := make([]int, tc.rights)
			for i := range files {
				files[i], err = os.Open(os.DevNull)
				if err != nil {
					t.Fatal(err)
				}
				rights[i] = int(files[i].Fd())
			}
			defer func() {
				for _, f := range files {
					_ = f.Close()
				}
			}()
			packet := []byte(`{"kind":`)
			if !tc.malformed {
				packet = []byte(`{"kind":"START","sequence":1,"attempt_nonce":"a","client_ref":"c","request_sha256":"d"}`)
			}
			before := countAttemptOwnerFDs(t)
			if _, _, err := right.WriteMsgUnix(packet, unix.UnixRights(rights...), nil); err != nil {
				t.Fatal(err)
			}
			if _, err := readOwnerFrame(left); err == nil {
				t.Fatal("ancillary frame accepted")
			}
			after := countAttemptOwnerFDs(t)
			if after != before {
				t.Fatalf("received SCM_RIGHTS leaked descriptors: before=%d after=%d", before, after)
			}
		})
	}
}

func TestAttemptOwnerTransportStrictPacketAndStateValidation(t *testing.T) {
	base := ownerFrame{Kind: "START", Sequence: 2, AttemptNonce: "a", ClientRef: "c", RequestSHA256: "d"}
	good, err := json.Marshal(base)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := decodeOwnerFrameBytes(good, 0); err != nil {
		t.Fatalf("valid frame rejected: %v", err)
	}
	for name, raw := range map[string][]byte{
		"unknown-field":   []byte(`{"kind":"START","sequence":2,"attempt_nonce":"a","client_ref":"c","request_sha256":"d","unexpected":true}`),
		"case-alias":      []byte(`{"kind":"CANCEL","Kind":"START","sequence":2,"attempt_nonce":"a","client_ref":"c","request_sha256":"d"}`),
		"null-field":      []byte(`{"kind":null,"sequence":2,"attempt_nonce":"a","client_ref":"c","request_sha256":"d"}`),
		"duplicate-field": []byte(`{"kind":"START","kind":"CANCEL","sequence":2,"attempt_nonce":"a","client_ref":"c","request_sha256":"d"}`),
		"trailing":        append(append([]byte(nil), good...), []byte(` {}`)...),
		"malformed":       []byte(`{"kind":`),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := decodeOwnerFrameBytes(raw, 0); err == nil {
				t.Fatal("invalid frame admitted")
			}
		})
	}
	var nested ownerInvocation
	if err := decodeCanonicalStrictJSON([]byte(`{"attempt_nonce":"a","AttemptNonce":"alias","client_ref":"c","executable":"/bin/true","argv":["/bin/true"],"work_dir":"/tmp"}`), &nested); err == nil {
		t.Fatal("case-variant invocation alias admitted")
	}
	if err := validateResponseFrame(ownerFrame{Kind: "STARTED", Started: boolPtr(false)}, "STARTED"); err == nil {
		t.Fatal("contradictory start acknowledgement admitted")
	}
	if err := validateResponseFrame(ownerFrame{Kind: "FINAL", Started: boolPtr(true), Closed: boolPtr(true), ControlValid: boolPtr(true), ObservedNS: 1}, "FINAL"); err != nil {
		t.Fatalf("valid FINAL rejected: %v", err)
	}
}
