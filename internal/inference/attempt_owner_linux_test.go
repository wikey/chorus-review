//go:build linux

package inference

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"syscall"
	"testing"
	"time"
)

const attemptOwnerTestMode = "CHORUS_ATTEMPT_OWNER_TEST_MODE"

func runAttemptOwnerTestHelper() int {
	mode := os.Getenv(attemptOwnerTestMode)
	if mode == "" {
		return -1
	}
	owner, err := newAttemptChildOwner()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 21
	}
	defer owner.close()
	self, err := os.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 22
	}
	operationBound := time.Now().Add(10 * time.Second)
	if mode == "bound-unknown" {
		operationBound = time.Now().Add(250 * time.Millisecond)
	}
	if err := owner.preflight(self, operationBound); err != nil {
		fmt.Fprintln(os.Stderr, "private preflight:", err)
		return 23
	}
	if mode == "probe" {
		return 0
	}
	if mode == "other-thread" {
		return runAttemptOwnerOtherThread(owner, self)
	}
	if mode == "bound-unknown" {
		if _, err := owner.startClient("/bin/sh", []string{"sh", "-c", "sleep 60 & exit 0"}, "/", []*os.File{os.Stdin, os.Stdout, os.Stderr}); err != nil {
			return 24
		}
		owner.mu.Lock()
		owner.startsClosed = true
		owner.mu.Unlock()
		if time.Now().Before(operationBound) {
			time.Sleep(time.Until(operationBound))
		}
		if err := owner.close(); err == nil {
			return 25
		}
		if err := owner.cancel(operationBound, 0); err == nil {
			return 26
		}
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if err := owner.signalChildren(syscall.SIGKILL); err != nil {
				return 27
			}
			if err := owner.drain(); err == nil {
				return 0
			}
			time.Sleep(time.Millisecond)
		}
		return 28
	}
	if mode == "client-fd-bound" {
		files := []*os.File{os.Stdin, os.Stdout, os.Stderr, os.Stdin}
		result, err := owner.startClient("/bin/true", []string{"true"}, "/", files)
		if err == nil || result.Started {
			return 29
		}
		if _, err := owner.startClient("/bin/true", []string{"true"}, "/", []*os.File{os.Stdin, os.Stdout, os.Stderr}); err == nil {
			return 30
		}
		owner.mu.Lock()
		owner.startsClosed = true
		owner.mu.Unlock()
		if err := owner.close(); err != nil {
			return 31
		}
		return 0
	}
	if mode == "failed-start" {
		missing := "/definitely/not/a/client"
		result, err := owner.startClient(missing, []string{missing}, "/", []*os.File{os.Stdin, os.Stdout, os.Stderr})
		if err == nil || result.Started {
			fmt.Fprintf(os.Stderr, "failed exec result=%+v err=%v\n", result, err)
			return 29
		}
		if _, err := owner.startClient("/bin/true", []string{"true"}, "/", []*os.File{os.Stdin, os.Stdout, os.Stderr}); err == nil {
			return 30
		}
		owner.mu.Lock()
		owner.startsClosed = true
		owner.mu.Unlock()
		if err := owner.close(); err != nil {
			return 31
		}
		return 0
	}
	if mode != "barrier" {
		return 32
	}
	ready := os.NewFile(3, "test-ready")
	command := os.NewFile(4, "test-command")
	ack := os.NewFile(5, "test-ack")
	if ready == nil || command == nil || ack == nil {
		return 33
	}
	result, err := owner.startClient("/bin/sh", []string{"sh", "-c", "sleep 60 & /bin/true; exit 0"}, "/", []*os.File{os.Stdin, os.Stdout, os.Stderr})
	if err != nil || !result.Started {
		fmt.Fprintln(os.Stderr, "start:", result, err)
		return 34
	}
	owner.mu.Lock()
	owner.startsClosed = true
	owner.mu.Unlock()
	bound := time.Now().Add(5 * time.Second)
	for time.Now().Before(bound) {
		waitErr := owner.drain()
		if owner.lastPID == result.PID {
			status, known := owner.selectedClientStatus()
			if !known || !status.Exited() || status.ExitStatus() != 0 {
				return 35
			}
			if waitErr != errOwnerActive {
				fmt.Fprintln(os.Stderr, "expected active adopted child:", waitErr)
				return 36
			}
			if _, err := ready.Write([]byte{1}); err != nil {
				return 37
			}
			var action [1]byte
			if _, err := command.Read(action[:]); err != nil {
				return 38
			}
			if action[0] == 'V' {
				if active := owner.drain(); active != errOwnerActive {
					fmt.Fprintln(os.Stderr, "parallel child not active after peer joined:", active)
					return 39
				}
				if _, err := ack.Write([]byte{'A'}); err != nil {
					return 40
				}
				if _, err := command.Read(action[:]); err != nil {
					return 41
				}
			}
			if action[0] != 'C' {
				return 42
			}
			if err := owner.cancel(operationBound, 50*time.Millisecond); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 43
			}
			return 0
		}
		if waitErr != nil && waitErr != errOwnerActive {
			fmt.Fprintln(os.Stderr, waitErr)
			return 44
		}
		time.Sleep(time.Millisecond)
	}
	return 45
}

func runAttemptOwnerOtherThread(owner *attemptChildOwner, self string) int {
	barrierR, barrierW, err := os.Pipe()
	if err != nil {
		return 51
	}
	defer barrierW.Close()
	created := make(chan ownerStartResult, 1)
	release := make(chan struct{})
	joined := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		result, _ := owner.startProcessWithSys(self, []string{self, attemptOwnerPrivateMode, "leaf"}, "/", []*os.File{os.Stdin, os.Stdout, os.Stderr, barrierR}, nil)
		created <- result
		<-release
		runtime.UnlockOSThread()
		close(joined)
	}()
	result := <-created
	barrierR.Close()
	if !result.Started || result.PID <= 0 {
		return 52
	}
	owner.mu.Lock()
	owner.startsClosed = true
	owner.mu.Unlock()
	if err := owner.drain(); err != errOwnerActive {
		return 53
	}
	if _, err := barrierW.Write([]byte{1}); err != nil {
		return 54
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if err := owner.drain(); err == nil {
			if owner.lastPID != result.PID || !owner.lastStatus.Exited() || owner.lastStatus.ExitStatus() != 0 {
				return 55
			}
			close(release)
			<-joined
			return 0
		} else if err != errOwnerActive {
			return 56
		}
		time.Sleep(time.Millisecond)
	}
	close(release)
	<-joined
	return 57
}

func startAttemptOwnerSubprocess(t *testing.T, mode string) (*exec.Cmd, *os.File, *os.File, *os.File) {
	t.Helper()
	readyR, readyW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	commandR, commandW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	ackR, ackW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestAttemptOwnerSubprocessDispatch$")
	cmd.Env = append(os.Environ(), attemptOwnerTestMode+"="+mode)
	cmd.ExtraFiles = []*os.File{readyW, commandR, ackW}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	readyW.Close()
	commandR.Close()
	ackW.Close()
	return cmd, readyR, commandW, ackR
}

func awaitOwnerReady(t *testing.T, ready *os.File) {
	t.Helper()
	_ = ready.SetReadDeadline(time.Now().Add(6 * time.Second))
	var b [1]byte
	if _, err := ready.Read(b[:]); err != nil || b[0] != 1 {
		t.Fatalf("owner readiness barrier: byte=%v err=%v", b, err)
	}
	ready.Close()
}

func TestAttemptOwnerPrivateAdoptionProbe(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=^TestAttemptOwnerSubprocessDispatch$")
	cmd.Env = append(os.Environ(), attemptOwnerTestMode+"=probe")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("private probe subprocess: %v\n%s", err, output)
	}
}

func TestAttemptOwnerMixedUnseenAndParallelIsolation(t *testing.T) {
	first, firstReady, firstCommand, firstAck := startAttemptOwnerSubprocess(t, "barrier")
	second, secondReady, secondCommand, secondAck := startAttemptOwnerSubprocess(t, "barrier")
	awaitOwnerReady(t, firstReady)
	awaitOwnerReady(t, secondReady)
	if _, err := firstCommand.Write([]byte{'C'}); err != nil {
		t.Fatal(err)
	}
	firstCommand.Close()
	if err := first.Wait(); err != nil {
		t.Fatalf("first owner failed to join: %v", err)
	}
	if _, err := secondCommand.Write([]byte{'V'}); err != nil {
		t.Fatal(err)
	}
	_ = secondAck.SetReadDeadline(time.Now().Add(5 * time.Second))
	var ack [1]byte
	if _, err := secondAck.Read(ack[:]); err != nil || ack[0] != 'A' {
		t.Fatalf("second owner active barrier: %v %v", ack, err)
	}
	if _, err := secondCommand.Write([]byte{'C'}); err != nil {
		t.Fatal(err)
	}
	secondCommand.Close()
	secondAck.Close()
	firstAck.Close()
	secondReady.Close()
	if err := second.Wait(); err != nil {
		t.Fatalf("second owner failed to join: %v", err)
	}
}

func TestAttemptOwnerOtherThreadWaitDomain(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=^TestAttemptOwnerSubprocessDispatch$")
	cmd.Env = append(os.Environ(), attemptOwnerTestMode+"=other-thread")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("other-thread owner subprocess: %v\n%s", err, out)
	}
}

func TestAttemptOwnerNoSecondStartAndExpiredBound(t *testing.T) {
	for _, mode := range []string{"failed-start", "client-fd-bound", "bound-unknown"} {
		cmd := exec.Command(os.Args[0], "-test.run=^TestAttemptOwnerSubprocessDispatch$")
		cmd.Env = append(os.Environ(), attemptOwnerTestMode+"="+mode)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s subprocess: %v\n%s", mode, err, output)
		}
	}
}

func TestAttemptOwnerSubprocessDispatch(t *testing.T) {
	if code := runAttemptOwnerTestHelper(); code >= 0 {
		os.Exit(code)
	}
}
