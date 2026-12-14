//go:build linux

package inference

import (
	"context"
	"errors"
	"flag"
	"golang.org/x/sys/unix"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestLaunchClientCleanupBoundary(t *testing.T) {
	t.Run("pre-cancelled input never starts", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		root := t.TempDir()
		marker := filepath.Join(root, "launched")
		result := launchClientV2(ctx, []string{"/bin/sh", "-c", `echo launched > "$1"`, "controlled-client", marker}, root, Limits{TimeoutMS: 1000, TermGraceMS: 20, MaxStdoutBytes: 1024, MaxStderrBytes: 1024}, nil)
		if result.Started || !result.TimeLimitExceeded {
			t.Errorf("pre-cancelled input reached process start: %#v", result)
		}
		if _, err := os.Stat(marker); !os.IsNotExist(err) {
			t.Errorf("pre-cancelled process performed work: %v", err)
		}
	})
	for _, mode := range []string{"cancel", "deadline"} {
		t.Run(mode+" joins delayed signal", func(t *testing.T) {
			root := t.TempDir()
			executable, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			limits := Limits{TimeoutMS: 2000, TermGraceMS: 300, MaxStdoutBytes: 4096, MaxStderrBytes: 4096}
			if mode == "cancel" {
				limits.TimeoutMS = 60000
			}
			done := make(chan ProcessResultV2, 1)
			joined := make(chan struct{})
			go func() {
				defer close(joined)
				done <- launchClientV2(ctx, []string{executable, "-test.run=^TestCleanupLaunchSubprocess$", "--", "leader", root}, root, limits, nil)
			}()
			t.Cleanup(func() {
				cancel()
				<-joined
			})
			leader := waitCleanupPID(t, filepath.Join(root, "leader.pid"))
			peer := waitCleanupPID(t, filepath.Join(root, "peer.pid"))
			cancelAt := time.Now()
			if mode == "cancel" {
				cancel()
			}
			observationDeadline := time.Now().Add(3 * time.Second)
			for {
				var info unix.Siginfo
				err := unix.Waitid(unix.P_PID, leader, &info, unix.WEXITED|unix.WNOWAIT|unix.WNOHANG, nil)
				if err != nil {
					t.Errorf("signal target ownership expired during grace: leader=%d waitid=%v", leader, err)
					break
				}
				if info.Signo != 0 {
					break
				}
				if time.Now().After(observationDeadline) {
					t.Error("owned leader did not become waitable")
					break
				}
				time.Sleep(time.Millisecond)
			}
			select {
			case result := <-done:
				after := time.Since(cancelAt)
				t.Logf("mode=%s elapsed_ms=%d after_ready=%s leader=%d peer=%d", mode, result.ElapsedMS, after, leader, peer)
				if !result.Started || !result.TimeLimitExceeded || result.ElapsedMS < int64(limits.TermGraceMS) || mode == "cancel" && after < time.Duration(limits.TermGraceMS)*time.Millisecond || mode == "deadline" && result.ElapsedMS < int64(limits.TimeoutMS+limits.TermGraceMS) {
					t.Errorf("launcher returned before its delayed signal was joined: %#v after_ready=%s", result, after)
				}
				var info unix.Siginfo
				if err := unix.Waitid(unix.P_PID, leader, &info, unix.WEXITED|unix.WNOWAIT|unix.WNOHANG, nil); !errors.Is(err, unix.ECHILD) {
					t.Errorf("owned leader was not finally reaped: %v %#v", err, info)
				}
				// Inspect only this explicitly owned peer. A non-running/zombie
				// helper proves no client-wide or remote completion boundary.
				deadline := time.Now().Add(time.Second)
				for {
					raw, readErr := os.ReadFile("/proc/" + strconv.Itoa(peer) + "/stat")
					if os.IsNotExist(readErr) || readErr == nil && strings.HasPrefix(string(raw[strings.LastIndex(string(raw), ")")+1:]), " Z ") {
						break
					}
					if time.Now().After(deadline) {
						t.Fatalf("owned peer still running after signal join: %q %v", raw, readErr)
					}
					time.Sleep(time.Millisecond)
				}
			case <-time.After(4 * time.Second):
				t.Fatal("controlled launcher failed to return")
			}
		})
	}
}

func TestLaunchClientOwnedStreams(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"held-leader", "blocked-stdin"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			ops := defaultLaunchProcessOps()
			signalGroup := ops.signal
			signals, child := 0, 0
			ops.signal = func(pid int, signal syscall.Signal) error {
				child = pid
				signals++
				ready, err := waitLaunchedChild(pid)
				if err != nil || mode == "held-leader" && !ready {
					t.Errorf("signal lost its unreaped direct child: signal=%v ready=%t error=%v", signal, ready, err)
				}
				return signalGroup(pid, signal)
			}
			limits := Limits{TimeoutMS: 1000, TermGraceMS: 100, MaxStdoutBytes: 4096, MaxStderrBytes: 4096}
			result := launchClientModeWithOps(context.Background(), []string{executable, "-test.run=^TestCleanupLaunchSubprocess$", "--", mode, root}, nil, root, limits, make([]byte, 1<<20), ops)
			if !result.Started || !result.TimeLimitExceeded || signals != 2 || result.ElapsedMS < 1100 {
				t.Errorf("owned stream work escaped existing timeout/grace: %#v signals=%d", result, signals)
			}
			var info unix.Siginfo
			if err := unix.Waitid(unix.P_PID, child, &info, unix.WEXITED|unix.WNOWAIT|unix.WNOHANG, nil); !errors.Is(err, unix.ECHILD) {
				t.Errorf("direct child not finally reaped: %v", err)
			}
		})
	}
	t.Run("normal input closure preserves status and streams", func(t *testing.T) {
		result := launchClientMode(context.Background(), []string{"/bin/sh", "-c", "printf output; printf diagnostic >&2; exit 7"}, nil, t.TempDir(), Limits{TimeoutMS: 1000, TermGraceMS: 5, MaxStdoutBytes: 4096, MaxStderrBytes: 4096}, make([]byte, 1<<20))
		if !result.Started || result.TimeLimitExceeded || result.ExitCode == nil || *result.ExitCode != 7 || string(result.Stdout) != "output" || string(result.Stderr) != "diagnostic" || result.StdoutTruncated || result.StderrTruncated {
			t.Fatalf("normal pipe/status contract changed: %#v", result)
		}
	})
	for _, cut := range []string{"cancel", "deadline"} {
		t.Run(cut+" at ready exit", func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			ops := defaultLaunchProcessOps()
			observe := ops.waitable
			ops.waitable = func(pid int) (bool, error) {
				ready, err := observe(pid)
				if pid != os.Getpid() && ready && err == nil {
					if cut == "cancel" {
						cancel()
					} else {
						time.Sleep(20 * time.Millisecond)
					}
				}
				return ready, err
			}
			result := launchClientModeWithOps(ctx, []string{"/bin/true"}, nil, t.TempDir(), Limits{TimeoutMS: 20, TermGraceMS: 5, MaxStdoutBytes: 4096, MaxStderrBytes: 4096}, nil, ops)
			if !result.Started || !result.TimeLimitExceeded || result.ExitCode == nil || *result.ExitCode != 0 {
				t.Errorf("ready exit defeated prior live bound: %#v", result)
			}
		})
	}
}

func TestLaunchClientOwnershipFaults(t *testing.T) {
	limits := Limits{TimeoutMS: 1000, TermGraceMS: 5, MaxStdoutBytes: 4096, MaxStderrBytes: 4096}
	t.Run("unsupported wait refuses start", func(t *testing.T) {
		ops := defaultLaunchProcessOps()
		ops.waitable = func(int) (bool, error) { return false, unix.ENOSYS }
		ops.pipe = func() (*os.File, *os.File, error) {
			t.Error("unavailable wait allocated pipes")
			return nil, nil, unix.EIO
		}
		result := launchClientModeWithOps(context.Background(), []string{"/bin/true"}, nil, t.TempDir(), limits, nil, ops)
		if result.Started || result.TimeLimitExceeded || !strings.Contains(string(result.Stderr), "nonreaping child wait unavailable") {
			t.Fatalf("unsupported wait crossed start: %#v", result)
		}
	})
	for _, cut := range []int{1, 2, 3, 4} {
		t.Run("pipe or start fault "+strconv.Itoa(cut), func(t *testing.T) {
			ops := defaultLaunchProcessOps()
			var files []*os.File
			count := 0
			primary := errors.New("controlled pipe failure")
			ops.pipe = func() (*os.File, *os.File, error) {
				reader, writer, err := os.Pipe()
				if err != nil {
					t.Fatal(err)
				}
				files = append(files, reader, writer)
				count++
				if count == cut {
					return reader, writer, primary
				}
				return reader, writer, nil
			}
			argv := []string{"/bin/true"}
			if cut == 4 {
				argv[0] = filepath.Join(t.TempDir(), "absent-client")
			}
			result := launchClientModeWithOps(context.Background(), argv, nil, t.TempDir(), limits, []byte("finite input"), ops)
			if result.Started || result.TimeLimitExceeded || len(result.Stderr) == 0 || cut != 4 && !strings.Contains(string(result.Stderr), primary.Error()) {
				t.Errorf("partial setup/start altered failure: %#v", result)
			}
			for _, file := range files {
				if _, err := file.Stat(); !errors.Is(err, os.ErrClosed) {
					t.Errorf("partial pipe endpoint survives: %s %v", file.Name(), err)
				}
			}
		})
	}
	for _, fault := range []error{unix.ECHILD, unix.EINVAL} {
		t.Run("lost wait "+fault.Error(), func(t *testing.T) {
			executable, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			ops := defaultLaunchProcessOps()
			observe := ops.waitable
			child, signals := 0, 0
			ops.waitable = func(pid int) (bool, error) {
				if pid == os.Getpid() {
					return observe(pid)
				}
				child = pid
				return false, os.NewSyscallError("waitid", fault)
			}
			ops.signal = func(int, syscall.Signal) error { signals++; return nil }
			root := t.TempDir()
			result := launchClientModeWithOps(context.Background(), []string{executable, "-test.run=^TestCleanupLaunchSubprocess$", "--", "finite-exit", root}, nil, root, limits, make([]byte, 1<<20), ops)
			if !result.Started || signals != 0 || !result.StdoutTruncated || !result.StderrTruncated || !strings.Contains(string(result.Stderr), "cleanup process wait:") || !strings.Contains(string(result.Stderr), fault.Error()) {
				t.Errorf("invalid ownership retained signal/capture authority: %#v signals=%d", result, signals)
			}
			var info unix.Siginfo
			if err := unix.Waitid(unix.P_PID, child, &info, unix.WEXITED|unix.WNOWAIT|unix.WNOHANG, nil); !errors.Is(err, unix.ECHILD) {
				t.Errorf("fault path returned before final own wait: %v", err)
			}
		})
	}
}

func waitCleanupPID(t *testing.T, path string) int {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if raw, err := os.ReadFile(path); err == nil {
			if pid, err := strconv.Atoi(string(raw)); err == nil && pid > 0 {
				return pid
			}
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("owned helper did not become ready: %s", path)
	return 0
}

func TestCleanupLaunchSubprocess(t *testing.T) {
	args := flag.Args()
	if len(args) != 2 || args[0] != "leader" && args[0] != "peer" && args[0] != "held-leader" && args[0] != "blocked-stdin" && args[0] != "finite-exit" {
		t.Skip("controlled subprocess helper only")
	}
	mode, root := args[0], args[1]
	if mode == "finite-exit" {
		time.Sleep(100 * time.Millisecond)
		return
	}
	if mode == "blocked-stdin" {
		signal.Ignore(syscall.SIGTERM)
		time.Sleep(time.Hour)
		return
	}
	if mode == "peer" {
		signal.Ignore(syscall.SIGTERM)
	} else {
		term := make(chan os.Signal, 1)
		signal.Notify(term, syscall.SIGTERM)
		defer signal.Stop(term)
		executable, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		peer := exec.Command(executable, "-test.run=^TestCleanupLaunchSubprocess$", "--", "peer", root)
		// Held-stream controls inherit only this helper's explicit pipe ends.
		if mode == "held-leader" {
			peer.Stdin, peer.Stdout, peer.Stderr = os.Stdin, os.Stdout, os.Stderr
		}
		if err := peer.Start(); err != nil {
			t.Fatal(err)
		}
		go func() { _ = peer.Wait() }()
		if err := os.WriteFile(filepath.Join(root, "leader.pid"), []byte(strconv.Itoa(os.Getpid())), 0o600); err != nil {
			t.Fatal(err)
		}
		if mode == "held-leader" {
			waitCleanupPID(t, filepath.Join(root, "peer.pid"))
			return
		}
		<-term
		return
	}
	if err := os.WriteFile(filepath.Join(root, "peer.pid"), []byte(strconv.Itoa(os.Getpid())), 0o600); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Hour)
}
