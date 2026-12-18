package cli

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/progress"
	"golang.org/x/sys/unix"
)

func linuxProgressPipe(t *testing.T) (r, w int) {
	t.Helper()
	var fds [2]int
	if err := unix.Pipe2(fds[:], unix.O_CLOEXEC); err != nil {
		t.Fatal(err)
	}
	return fds[0], fds[1]
}

func linuxTTYPair(t *testing.T) (master, slave int, closeMaster func()) {
	t.Helper()
	master, err := unix.Open("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	closed := false
	closeMaster = func() {
		if !closed {
			_ = unix.Close(master)
			closed = true
		}
	}
	t.Cleanup(closeMaster)
	if err := unix.IoctlSetPointerInt(master, unix.TIOCSPTLCK, 0); err != nil {
		t.Fatal(err)
	}
	n, err := unix.IoctlGetInt(master, unix.TIOCGPTN)
	if err != nil {
		t.Fatal(err)
	}
	slave, err = unix.Open("/dev/pts/"+strconv.Itoa(n), unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	term, err := unix.IoctlGetTermios(slave, unix.TCGETS)
	if err != nil {
		unix.Close(slave)
		t.Fatal(err)
	}
	term.Oflag &^= unix.OPOST // read the actual LF, not tty newline conversion
	if err := unix.IoctlSetTermios(slave, unix.TCSETS, term); err != nil {
		unix.Close(slave)
		t.Fatal(err)
	}
	return master, slave, closeMaster
}

func getProgressFlags(t *testing.T, fd int) int {
	t.Helper()
	flags, err := unix.FcntlInt(uintptr(fd), unix.F_GETFL, 0)
	if err != nil {
		t.Fatal(err)
	}
	return flags
}

func TestNativeProgressEndpointMatrix(t *testing.T) {
	t.Run("eligible anonymous pipe and closed peer", func(t *testing.T) {
		r, w := linuxProgressPipe(t)
		defer unix.Close(w)
		defer func() {
			if r >= 0 {
				unix.Close(r)
			}
		}()
		before := getProgressFlags(t, w)
		if before&unix.O_NONBLOCK != 0 || openAttachedProgress(r) != nil || openLinuxProgress(w, filepath.Join(t.TempDir(), "absent")) != nil || openLinuxProgress(w, t.TempDir()) != nil {
			t.Fatal("read-only fd or invalid/unavailable proc directory qualified")
		}
		qualified, ok := openAttachedProgress(w).(*linuxProgressSink)
		if !ok {
			t.Fatal("writable anonymous pipe omitted despite available procfs")
		}
		defer qualified.Close()
		privateFD := qualified.fd
		if privateFD < 3 || privateFD == w || getProgressFlags(t, privateFD)&unix.O_NONBLOCK == 0 || getProgressFlags(t, w) != before {
			t.Fatal("status flags or descriptor identity changed")
		}
		if flags, err := unix.FcntlInt(uintptr(privateFD), unix.F_GETFD, 0); err != nil || flags&unix.FD_CLOEXEC == 0 {
			t.Fatalf("private descriptor can escape exec: %#x %v", flags, err)
		}
		if got, err := exec.CommandContext(t.Context(), "/bin/sh", "-c", `test ! -e /proc/self/fd/"$1"`, "check", strconv.Itoa(privateFD)).CombinedOutput(); err != nil {
			t.Fatalf("child inherited private descriptor: %q %v", got, err)
		}
		if !qualified.TryFrame("one frame\n") {
			t.Fatal("healthy pipe refused one frame")
		}
		b := make([]byte, 32)
		if n, err := unix.Read(r, b); err != nil || string(b[:n]) != "one frame\n" {
			t.Fatalf("frame went to the wrong pipe: n=%d %v", n, err)
		}
		unix.Close(r)
		r = -1
		// linuxProgressSink.write must survive SIGPIPE even after the private
		// reopen has succeeded. Session failure closes only the private fd.
		display := progress.New(qualified)
		display.Mark(progress.Milestone{Kind: progress.Waiting})
		display.Close()
		if qualified.fd != -1 || getProgressFlags(t, w) != before {
			t.Fatal("closed-peer failure changed inherited stderr")
		}
		if _, err := unix.FcntlInt(uintptr(privateFD), unix.F_GETFD, 0); err != unix.EBADF {
			t.Fatalf("private descriptor leaked: %v", err)
		}
		if sink := openAttachedProgress(w); sink != nil {
			sink.Close()
			t.Fatal("pipe reopened with no reader")
		}
	})

	t.Run("named FIFO and both file offsets are untouched", func(t *testing.T) {
		root := t.TempDir()
		fifo := filepath.Join(root, "named")
		if err := unix.Mkfifo(fifo, 0600); err != nil {
			t.Fatal(err)
		}
		fd, err := unix.Open(fifo, unix.O_RDWR|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer unix.Close(fd)
		if sink := openAttachedProgress(fd); sink != nil {
			sink.Close()
			t.Fatal("named FIFO qualified as an anonymous pipe")
		}
		for _, flag := range []int{os.O_TRUNC, os.O_APPEND} {
			path := filepath.Join(root, strconv.Itoa(flag))
			if err := os.WriteFile(path, []byte("old\n"), 0600); err != nil {
				t.Fatal(err)
			}
			f, err := os.OpenFile(path, os.O_WRONLY|flag, 0600)
			if err != nil {
				t.Fatal(err)
			}
			fd := int(f.Fd())
			flags := getProgressFlags(t, fd)
			if sink := openAttachedProgress(fd); sink != nil {
				sink.Close()
				t.Fatal("regular file qualified")
			}
			if off, err := f.Seek(0, 1); err != nil || off != 0 || flags != getProgressFlags(t, fd) {
				t.Fatalf("file offset or flags changed: %d %v", off, err)
			}
			if _, err := f.WriteString("diagnostic\n"); err != nil {
				t.Fatal(err)
			}
			f.Close()
			want := "diagnostic\n"
			if flag == os.O_APPEND {
				want = "old\n" + want
			}
			if b, err := os.ReadFile(path); err != nil || string(b) != want {
				t.Fatalf("baseline diagnostic file changed: %q %v", b, err)
			}
		}
	})

	t.Run("exact PTY and bounded saturation", func(t *testing.T) {
		master, slave, _ := linuxTTYPair(t)
		defer unix.Close(slave)
		if sink := openAttachedProgress(master); sink != nil {
			sink.Close()
			t.Fatal("ptmx master qualified as a reopenable terminal")
		}
		before := getProgressFlags(t, slave)
		q := openAttachedProgress(slave)
		if q == nil {
			t.Fatal("test PTY slave did not qualify")
		}
		defer q.Close()
		if !q.TryFrame("pty frame\n") {
			t.Fatal("healthy PTY did not deliver")
		}
		var b [64]byte
		if n, err := unix.Read(master, b[:]); err != nil || string(b[:n]) != "pty frame\n" {
			t.Fatalf("PTY frame went elsewhere: n=%d err=%v", n, err)
		}
		large := strings.Repeat("x", progress.MaxFrame-1) + "\n"
		for i := range 1024 {
			if !q.TryFrame(large) {
				if i == 0 || getProgressFlags(t, slave) != before {
					t.Fatal("unexpected refusal or inherited tty mutation")
				}
				return
			}
		}
		t.Fatal("held PTY never refused progress")
	})

	t.Run("closed PTY keeps private close separate", func(t *testing.T) {
		_, slave, closeMaster := linuxTTYPair(t)
		defer unix.Close(slave)
		before := getProgressFlags(t, slave)
		q := openAttachedProgress(slave)
		if q == nil {
			t.Fatal("test PTY did not qualify before closing its peer")
		}
		defer q.Close()
		closeMaster()
		if q.TryFrame("closed peer\n") || getProgressFlags(t, slave) != before {
			t.Fatal("closed terminal accepted output or modified inherited flags")
		}
	})
}

func TestLinuxSharedProgressCapacity(t *testing.T) {
	frame := strings.Repeat("f", progress.MaxFrame-1) + "\n"
	const diagnostic = "diagnostic\n"
	for _, enabled := range []bool{false, true} {
		t.Run(fmt.Sprintf("progress=%t", enabled), func(t *testing.T) {
			r, w := linuxProgressPipe(t)
			defer unix.Close(r)
			defer unix.Close(w)
			cap, err := unix.FcntlInt(uintptr(w), unix.F_GETPIPE_SZ, 0)
			if err != nil || cap <= progress.MaxFrame {
				t.Fatalf("pipe capacity %d: %v", cap, err)
			}
			filler := bytes.Repeat([]byte{'x'}, cap-progress.MaxFrame)
			if n, err := unix.Write(w, filler); err != nil || n != len(filler) {
				t.Fatalf("cannot prepare matched remaining capacity: n=%d %v", n, err)
			}
			want := string(filler) + diagnostic
			if enabled {
				q := openAttachedProgress(w)
				if q == nil {
					t.Fatal("fixture pipe not qualified")
				}
				defer q.Close()
				if !q.TryFrame(frame) || q.TryFrame("saturated\n") {
					t.Fatal("last frame did not fit or saturated pipe accepted another")
				}
				want = string(filler) + frame + diagnostic
			}
			started, finished := make(chan struct{}), make(chan error, 1)
			go func() {
				close(started)
				if n, err := unix.Write(w, []byte(diagnostic)); n != len(diagnostic) {
					finished <- fmt.Errorf("ordinary diagnostic wrote %d: %w", n, err)
				} else {
					finished <- err
				}
			}()
			<-started
			if enabled {
				select {
				case err := <-finished:
					t.Fatalf("diagnostic completed before the held reader was released: %v", err)
				case <-time.After(40 * time.Millisecond):
				}
			}
			read := func() string {
				b := make([]byte, len(want))
				for off := 0; off < len(b); {
					n, err := unix.Read(r, b[off:])
					if err != nil || n <= 0 {
						t.Fatalf("reading matched diagnostic: n=%d %v", n, err)
					}
					off += n
				}
				return string(b)
			}
			var observed string
			if enabled {
				observed = read() // release reader before waiting for diagnostic
			}
			select {
			case err := <-finished:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(time.Second):
				t.Fatal("diagnostic did not finish in the matched control or after reader release")
			}
			if !enabled {
				observed = read()
			}
			if observed != want {
				t.Fatalf("diagnostic bytes changed: got %q", observed[len(filler):])
			}
		})
	}
}

func runLinuxAttachedFixture(t *testing.T, binary string, inherited *os.File, args ...string) (string, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, binary, args...)
	var out, diagnostic bytes.Buffer
	c.Stdout, c.Stderr = &out, &diagnostic
	if inherited != nil {
		c.Stderr = inherited
	}
	if err := c.Run(); err != nil {
		t.Fatalf("packaged CLI %v: %v; stderr=%q", args, err, diagnostic.String())
	}
	return out.String(), diagnostic.String()
}

func TestPackagedLinuxProgressAndQuiet(t *testing.T) {
	binary := activateInstalledTestBundle(t)
	root := t.TempDir()
	installUserConfig(t, root, directCatalogYAML("/forbidden/external-client", []string{"generalist-primary"}))
	bundle := writeManagedFixtureReviewBundle(t, root)
	argv := []string{"sing", "--profile", "aria-fixture", "--focus", "design-review-fixture", "--review-bundle", bundle, "--catalog", "fixture"}
	stdout, stderr := runLinuxAttachedFixture(t, binary, nil, argv...)
	quietOut, quietStderr := runLinuxAttachedFixture(t, binary, nil, append(argv, "--quiet")...)
	wait := "Waiting for your decision · Framing input\n"
	if !strings.Contains(stderr, "Review · 1 call planned\n") || !strings.HasSuffix(stderr, wait) || quietStderr != "" {
		t.Fatalf("pipe or quiet fresh Sing failed: default=%q quiet=%q", stderr, quietStderr)
	}
	initial, quiet := decodeResult(t, []byte(stdout)), decodeResult(t, []byte(quietOut))
	path, quietPath := initial["run"].(string), quiet["run"].(string)
	for _, raw := range []string{stdout, quietOut} {
		validateCLIJSON(t, "../../schemas/command-result-v2.schema.json", []byte(raw))
	}
	continued, progressText := runLinuxAttachedFixture(t, binary, nil, "sing", "--run", path)
	quietContinued, noText := runLinuxAttachedFixture(t, binary, nil, "sing", "--quiet", "--run", path)
	if continued != quietContinued || progressText != wait || noText != "" {
		t.Fatal("same captured checkpoint did not preserve exact result or quiet continuation")
	}

	master, slave, _ := linuxTTYPair(t)
	peer := os.NewFile(uintptr(slave), "isolated-pty-slave")
	defer peer.Close()
	before := getProgressFlags(t, slave)
	terminalOut, _ := runLinuxAttachedFixture(t, binary, peer, "sing", "--run", path)
	var b [256]byte
	n, err := unix.Read(master, b[:])
	if err != nil || n < 0 || string(b[:n]) != wait || terminalOut != continued || before != getProgressFlags(t, slave) {
		t.Fatalf("packaged PTY transport changed endpoint or result: n=%d err=%v", n, err)
	}

	for _, disposition := range []string{"closed", "full"} {
		t.Run(disposition+" packaged pipe", func(t *testing.T) {
			r, w := linuxProgressPipe(t)
			peer := os.NewFile(uintptr(w), "isolated-pipe-write")
			defer peer.Close()
			if disposition == "closed" {
				unix.Close(r)
			} else {
				defer unix.Close(r)
				cap, err := unix.FcntlInt(uintptr(w), unix.F_GETPIPE_SZ, 0)
				if err != nil {
					t.Fatal(err)
				}
				if n, err := unix.Write(w, bytes.Repeat([]byte{'x'}, cap)); err != nil || n != cap {
					t.Fatalf("could not saturate progress endpoint: %d %v", n, err)
				}
			}
			before := getProgressFlags(t, w)
			if blocked, _ := runLinuxAttachedFixture(t, binary, peer, "sing", "--run", path); blocked != continued || before != getProgressFlags(t, w) {
				t.Fatal("refused progress changed result or inherited write mode")
			}
		})
	}

	var cues [2]map[string]any
	for i, p := range []string{path, quietPath} {
		j := boundaryJourney{t: t, binary: binary, path: p, root: root}
		j.boundary("framing", "framing_input", "framing_input")
		j.command = func(args ...string) map[string]any {
			if i == 1 {
				args = append(args, "--quiet")
			}
			out, diag := runLinuxAttachedFixture(t, binary, nil, args...)
			if (i == 0 && !strings.Contains(diag, "Framing · Raw ballots")) || (i == 1 && diag != "") {
				t.Fatalf("actual Cue --quiet=%t: stderr=%q", i == 1, diag)
			}
			cues[i] = decodeResult(t, []byte(out))
			return cues[i]
		}
		j.answerDefault("quiet-pair-framing")
		state := j.boundary("framing", "framing_questions", "framing_questions")
		if requests, _ := journeyStepRequests(state, "framing_ballots"); requests != 1 || cues[i]["status"] != "awaiting_input" || cues[i]["outcome"] != "succeeded" {
			t.Fatalf("quiet changed authorized work or returned result: %+v", cues[i])
		}
	}
}
