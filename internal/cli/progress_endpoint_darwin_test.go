//go:build cgo

package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/progress"
	"github.com/wikey/chorus-review/internal/store"
	"golang.org/x/sys/unix"
)

func darwinProgressPTY(t *testing.T) (int, *os.File, func()) {
	t.Helper()
	master, err := unix.Open("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	closeMaster := func() {
		if master >= 0 {
			_ = unix.Close(master)
			master = -1
		}
	}
	t.Cleanup(closeMaster)
	for _, cmd := range []uint{unix.TIOCPTYGRANT, unix.TIOCPTYUNLK} {
		if err := unix.IoctlSetInt(master, cmd, 0); err != nil {
			t.Fatal(err)
		}
	}
	name := darwinPTYPeer(master)
	if !strings.HasPrefix(name, "/dev/") {
		t.Fatalf("cannot resolve fixture slave: %q", name)
	}
	fd, err := unix.Open(name, unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		t.Fatal(err)
	}
	slave := os.NewFile(uintptr(fd), name)
	t.Cleanup(func() { _ = slave.Close() })
	term, err := unix.IoctlGetTermios(fd, unix.TIOCGETA)
	if err != nil {
		t.Fatal(err)
	}
	term.Oflag &^= unix.OPOST // fixture captures literal line bytes
	if err := unix.IoctlSetTermios(fd, unix.TIOCSETA, term); err != nil {
		t.Fatal(err)
	}
	return master, slave, closeMaster
}

func darwinProgressFlags(t *testing.T, fd int) int {
	t.Helper()
	flags, err := unix.FcntlInt(uintptr(fd), unix.F_GETFL, 0)
	if err != nil {
		t.Fatal(err)
	}
	return flags
}

func requireDarwinProgressSink(t *testing.T, slave *os.File) *darwinProgressSink {
	t.Helper()
	fd := int(slave.Fd())
	q, ok := openAttachedProgress(fd).(*darwinProgressSink)
	if !ok {
		t.Fatalf("native PTY was not qualified (name=%q resolved=%q)", slave.Name(), darwinProgressTTYPath(fd))
	}
	t.Cleanup(q.Close)
	return q
}

// Drain a nonblocking master. With a finished channel, keep draining until
// both the child has joined and all currently readable terminal bytes are read.
func collectDarwinProgress(master int, finished <-chan struct{}) (string, error) {
	var out bytes.Buffer
	var b [4096]byte
	deadline := time.Now().Add(23 * time.Second)
	for time.Now().Before(deadline) {
		n, err := unix.Read(master, b[:])
		if n > 0 {
			out.Write(b[:n])
			continue
		}
		if err == unix.EINTR {
			continue
		}
		if err != nil && err != unix.EAGAIN && err != unix.EWOULDBLOCK {
			return out.String(), err
		}
		select {
		case <-finished:
			// If the child joined after the read, check once more.
			if finished != nil {
				finished = nil
				continue
			}
		default:
		}
		if finished == nil {
			return out.String(), nil
		}
		p := [1]unix.PollFd{{Fd: int32(master), Events: unix.POLLIN}}
		_, _ = unix.Poll(p[:], 10)
	}
	return out.String(), context.DeadlineExceeded
}

func TestDarwinProgressEndpointMatrix062(t *testing.T) {
	t.Run("independent terminal and close after acquisition", func(t *testing.T) {
		master, slave, closeMaster := darwinProgressPTY(t)
		fd := int(slave.Fd())
		before := darwinProgressFlags(t, fd)
		if q := openAttachedProgress(master); q != nil {
			q.Close()
			t.Fatal("master endpoint qualified")
		}
		q := requireDarwinProgressSink(t, slave)
		private := q.fd
		local, err := unix.FcntlInt(uintptr(private), unix.F_GETFD, 0)
		if private < 3 || private == fd || before&unix.O_NONBLOCK != 0 || before != darwinProgressFlags(t, fd) || darwinProgressFlags(t, private)&unix.O_NONBLOCK == 0 || err != nil || local&unix.FD_CLOEXEC == 0 {
			t.Fatal("private fd is not independently nonblocking and close-on-exec")
		}
		if b, err := exec.CommandContext(t.Context(), "/bin/sh", "-c", `test ! -e /dev/fd/"$1"`, "check", strconv.Itoa(private)).CombinedOutput(); err != nil {
			t.Fatalf("child inherited the private terminal: %q %v", b, err)
		}
		if !q.TryFrame("native frame\n") {
			t.Fatal("healthy terminal refused a frame")
		}
		if got, err := collectDarwinProgress(master, nil); err != nil || got != "native frame\n" {
			t.Fatalf("not the same terminal: %q %v", got, err)
		}
		closeMaster()
		display := progress.New(q)
		display.Mark(progress.Milestone{Kind: progress.Waiting})
		if q.fd != -1 || darwinProgressFlags(t, fd) != before {
			t.Fatal("post-acquisition closed peer failed to disable only the private fd")
		}
		if _, err := unix.FcntlInt(uintptr(private), unix.F_GETFD, 0); err != unix.EBADF {
			t.Fatalf("private fd remained open: %v", err)
		}
		display.Close()
	})

	t.Run("ordinary pipe and truncate and append files", func(t *testing.T) {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		defer w.Close()
		fd := int(w.Fd())
		before := darwinProgressFlags(t, fd)
		if q := openAttachedProgress(fd); q != nil {
			q.Close()
			t.Fatal("ordinary Darwin pipe qualified")
		}
		if before&unix.O_NONBLOCK != 0 || darwinProgressFlags(t, fd) != before {
			t.Fatal("ordinary pipe state changed")
		}
		for _, mode := range []int{os.O_TRUNC, os.O_APPEND} {
			path := filepath.Join(t.TempDir(), "diagnostic")
			if err := os.WriteFile(path, []byte("prior\n"), 0600); err != nil {
				t.Fatal(err)
			}
			f, err := os.OpenFile(path, os.O_WRONLY|mode, 0600)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			fd := int(f.Fd())
			before := darwinProgressFlags(t, fd)
			if q := openAttachedProgress(fd); q != nil {
				q.Close()
				t.Fatal("Darwin regular file qualified")
			}
			if pos, err := f.Seek(0, 1); err != nil || pos != 0 || darwinProgressFlags(t, fd) != before {
				t.Fatalf("redirect offset or flags changed: %d %v", pos, err)
			}
			if _, err := f.WriteString("diagnostic\n"); err != nil {
				t.Fatal(err)
			}
			want := "diagnostic\n"
			if mode == os.O_APPEND {
				want = "prior\n" + want
			}
			if b, err := os.ReadFile(path); err != nil || string(b) != want {
				t.Fatalf("redirect diagnostic bytes changed: %q %v", b, err)
			}
		}
	})
}

func saturateDarwinTTY(t *testing.T, fd int, frame string) int {
	t.Helper()
	queued := 0
	for range 1024 {
		n, err := unix.Write(fd, []byte(frame))
		if n > 0 {
			queued += n
		}
		if err == unix.EAGAIN || err == unix.EWOULDBLOCK {
			if queued > len(frame) {
				return queued
			}
			break
		}
		if err != nil || n <= 0 {
			t.Fatalf("cannot prepare saturated isolated terminal: n=%d %v", n, err)
		}
	}
	t.Fatal("terminal did not exhibit bounded nonblocking saturation")
	return 0
}

func TestDarwinSharedProgressCapacity062(t *testing.T) {
	frame := strings.Repeat("f", progress.MaxFrame-1) + "\n"
	const diagnostic = "ordinary diagnostic\n"
	calMaster, calibration, _ := darwinProgressPTY(t)
	q := requireDarwinProgressSink(t, calibration)
	capacity := saturateDarwinTTY(t, q.fd, frame)
	if got, err := collectDarwinProgress(calMaster, nil); err != nil || len(got) != capacity {
		t.Fatalf("cannot account for native terminal capacity fixture: wrote=%d drained=%d err=%v", capacity, len(got), err)
	}
	prefill := strings.Repeat("x", capacity-progress.MaxFrame)
	for _, progressEnabled := range []bool{false, true} {
		t.Run(fmt.Sprintf("progress=%t", progressEnabled), func(t *testing.T) {
			master, slave, closeMaster := darwinProgressPTY(t)
			q := requireDarwinProgressSink(t, slave)
			for filled := 0; filled < len(prefill); {
				n, err := unix.Write(q.fd, []byte(prefill[filled:]))
				if err != nil || n <= 0 {
					t.Fatalf("cannot prepare matched terminal capacity: %d %v", n, err)
				}
				filled += n
			}
			want := prefill + diagnostic
			if progressEnabled {
				if !q.TryFrame(frame) {
					t.Fatal("matched terminal could not accept the last progress frame")
				}
				display := progress.New(q)
				display.Mark(progress.Milestone{Kind: progress.Waiting})
				if q.fd != -1 {
					t.Fatal("full terminal did not disable progress immediately")
				}
				want = prefill + frame + diagnostic
			}
			began, joined := make(chan struct{}), make(chan struct{})
			var writeErr error
			go func() {
				close(began)
				var n int
				n, writeErr = slave.WriteString(diagnostic)
				if n != len(diagnostic) && writeErr == nil {
					writeErr = fmt.Errorf("only %d diagnostic bytes", n)
				}
				close(joined)
			}()
			defer func() {
				closeMaster()
				<-joined
			}()
			<-began
			if progressEnabled {
				select {
				case <-joined:
					t.Fatalf("diagnostic completed while the matched terminal remained full: %v", writeErr)
				case <-time.After(40 * time.Millisecond):
				}
			} else {
				select {
				case <-joined:
				case <-time.After(time.Second):
					t.Fatal("diagnostic-only control should complete before reader release")
				}
			}
			got, err := collectDarwinProgress(master, joined)
			if err != nil || writeErr != nil || got != want {
				t.Fatalf("native shared terminal altered diagnostic: got=%d want=%d read=%v write=%v", len(got), len(want), err, writeErr)
			}
		})
	}
}

func runDarwinProgressCLI(t *testing.T, binary string, master int, stderr *os.File, argv ...string) progressBaselineCapture {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, argv...)
	var out, diag bytes.Buffer
	cmd.Stdout = &out
	if stderr != nil {
		cmd.Stderr = stderr
	} else {
		cmd.Stderr = &diag
	}
	type capture struct {
		text string
		err  error
	}
	finished, collected := make(chan struct{}), make(chan capture, 1)
	if master >= 0 {
		go func() {
			text, err := collectDarwinProgress(master, finished)
			collected <- capture{text, err}
		}()
	}
	err := cmd.Run()
	close(finished)
	if master >= 0 {
		got := <-collected
		if got.err != nil {
			t.Fatal(got.err)
		}
		diag.WriteString(got.text)
	}
	exit := 0
	if err != nil {
		var status *exec.ExitError
		if !errors.As(err, &status) || ctx.Err() != nil {
			t.Fatalf("packaged %v: %s: %v", argv, diag.String(), err)
		}
		exit = status.ExitCode()
	}
	return progressBaselineCapture{Stdout: out.String(), Stderr: diag.String(), Exit: exit}
}

func assertPackagedDarwinDecision(t *testing.T, binary, path, label string) progressBaselineCapture {
	t.Helper()
	logPath := filepath.Join(path, store.RunLogV2Name)
	before, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	master, slave, _ := darwinProgressPTY(t)
	baseline := runDarwinProgressCLI(t, binary, -1, nil, "sing", "--run", path)
	enabled := runDarwinProgressCLI(t, binary, master, slave, "sing", "--run", path)
	quiet := runDarwinProgressCLI(t, binary, master, slave, "sing", "--run", path, "--quiet")
	prefix := "Waiting for your decision · " + label + "\n"
	if baseline.Exit != 0 || !strings.Contains(baseline.Stderr, "native choice: ") || baseline.Stdout != enabled.Stdout || baseline.Stdout != quiet.Stdout || enabled.Exit != 0 || quiet.Exit != 0 ||
		enabled.Stderr != prefix+baseline.Stderr || quiet.Stderr != baseline.Stderr {
		t.Fatalf("native disclosure/result changed: enabled=%q quiet=%q pipe=%q", enabled.Stderr, quiet.Stderr, baseline.Stderr)
	}
	after, err := os.ReadFile(logPath)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("continued pending disclosure wrote or launched work: %v", err)
	}
	return baseline
}

func TestPackagedDarwinOnwardProgress062(t *testing.T) {
	seen := false
	testAttachedUninterruptedSafety(t, func(t *testing.T, binary, path string) {
		seen = true
		assertPackagedDarwinDecision(t, binary, path, "Onward overlap")
	})
	if !seen {
		t.Fatal("fixture never verified physical onward disclosure")
	}
}

func TestPackagedDarwinScopedRetryProgress062(t *testing.T) {
	exerciseProgressRecoveryStreams062(t, true, false, func(t *testing.T, binary string, argv ...string) progressBaselineCapture {
		master, slave, _ := darwinProgressPTY(t)
		return runDarwinProgressCLI(t, binary, master, slave, argv...)
	})
}

func TestPackagedDarwinProgress062(t *testing.T) {
	t.Run("native waiting disclosure, quiet, no launch", func(t *testing.T) {
		argv := append([]string{"sing"}, fixtureArgs(t, t.TempDir(), "malformed")...)
		binary, err := executablePath()
		if err != nil {
			t.Fatal(err)
		}
		initial := runDarwinProgressCLI(t, binary, -1, nil, argv...)
		if initial.Exit != 0 || !strings.Contains(initial.Stderr, "native choice: ") || strings.Contains(initial.Stderr, "Waiting for your decision") {
			t.Fatalf("ordinary Darwin pipe lost the existing disclosure without progress: %+v", initial)
		}
		result := decodeResult(t, []byte(initial.Stdout))
		checkProgressBaselinePending(t, result, true)
		baseline := assertPackagedDarwinDecision(t, binary, result["run"].(string), "Assignment recovery")
		if baseline.Stderr != initial.Stderr {
			t.Fatalf("continued recovery changed the original disclosure: initial=%q continued=%q", initial.Stderr, baseline.Stderr)
		}
	})

	t.Run("healthy full closed and file redirects", func(t *testing.T) {
		binary := activateInstalledTestBundle(t)
		root := t.TempDir()
		installUserConfig(t, root, directCatalogYAML("/forbidden/external-client", []string{"generalist-primary"}))
		bundle := writeManagedFixtureReviewBundle(t, root)
		argv := []string{"sing", "--profile", "aria-fixture", "--focus", "design-review-fixture", "--review-bundle", bundle, "--catalog", "fixture"}
		master, slave, closeMaster := darwinProgressPTY(t)
		initial := runDarwinProgressCLI(t, binary, master, slave, argv...)
		const waiting = "Waiting for your decision · Framing input\n"
		if initial.Exit != 0 || !strings.Contains(initial.Stderr, "Review · 1 call planned\n") || !strings.HasSuffix(initial.Stderr, waiting) {
			t.Fatalf("physical packaged PTY did not deliver both ends of fresh Sing: %+v", initial)
		}
		result := decodeResult(t, []byte(initial.Stdout))
		path := result["run"].(string)
		args := []string{"sing", "--run", path}
		baseline := runDarwinProgressCLI(t, binary, -1, nil, args...)
		if baseline.Exit != 0 || baseline.Stderr != "" {
			t.Fatalf("ordinary blocking pipe did not omit progress: %+v", baseline)
		}
		q := requireDarwinProgressSink(t, slave)
		fd := int(slave.Fd())
		flags := darwinProgressFlags(t, fd)
		_ = saturateDarwinTTY(t, q.fd, strings.Repeat("f", progress.MaxFrame-1)+"\n")
		for _, cell := range []string{"full", "closed"} {
			if cell == "closed" {
				closeMaster()
			}
			x := runDarwinProgressCLI(t, binary, -1, slave, args...)
			if x.Stdout != baseline.Stdout || x.Exit != baseline.Exit || flags != darwinProgressFlags(t, fd) {
				t.Fatalf("%s packaged terminal changed result, return or inherited flags: %+v", cell, x)
			}
		}
		for _, mode := range []int{os.O_TRUNC, os.O_APPEND} {
			path := filepath.Join(t.TempDir(), "stderr")
			if err := os.WriteFile(path, []byte("prior\n"), 0600); err != nil {
				t.Fatal(err)
			}
			f, err := os.OpenFile(path, os.O_WRONLY|mode, 0600)
			if err != nil {
				t.Fatal(err)
			}
			x := runDarwinProgressCLI(t, binary, -1, f, args...)
			offset, offErr := f.Seek(0, 1)
			_ = f.Close()
			b, err := os.ReadFile(path)
			want := ""
			if mode == os.O_APPEND {
				want = "prior\n"
			}
			if err != nil || offErr != nil || offset != 0 || string(b) != want || x != baseline {
				t.Fatalf("packaged file mode or result changed: offset=%d stderr=%q err=%v %v", offset, b, err, offErr)
			}
		}
	})
}
