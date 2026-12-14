//go:build darwin && arm64 && cgo

package inference

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestDarwinOwnerLifetimePipe057(t *testing.T) {
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer read.Close()
	defer write.Close()
	if _, err := takeDarwinOwnerPipe(int(write.Fd()), "incorrect lifetime direction", false, true); !errors.Is(err, unix.EINVAL) {
		t.Fatalf("write side accepted as lifetime input: %v", err)
	}
	ordinary, err := os.Open("/dev/null")
	if err != nil {
		t.Fatal(err)
	}
	defer ordinary.Close()
	if _, err := takeDarwinOwnerPipe(int(ordinary.Fd()), "not a lifetime pipe", false, true); !errors.Is(err, unix.EINVAL) {
		t.Fatalf("non-pipe accepted as lifetime input: %v", err)
	}
	fd, err := unix.Dup(int(read.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	_ = read.Close()
	owned, err := takeDarwinOwnerPipe(fd, "controller lifetime", false, true)
	if err != nil {
		_ = unix.Close(fd)
		t.Fatal(err)
	}
	defer owned.Close()
	flags, err := unix.FcntlInt(uintptr(fd), unix.F_GETFD, 0)
	if err != nil || flags&unix.FD_CLOEXEC == 0 {
		t.Fatalf("lifetime fd can leak across exec: flags=%d err=%v", flags, err)
	}
	if err := owned.SetReadDeadline(time.Now().Add(25 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	var b [1]byte
	if n, err := owned.Read(b[:]); n != 0 || !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("expected independent live writer at observation: n=%d err=%v", n, err)
	}
	if err := owned.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := write.Close(); err != nil {
		t.Fatal(err)
	}
	if n, err := owned.Read(b[:]); n != 0 || !errors.Is(err, io.EOF) {
		t.Fatalf("lifetime write endpoint close not observed: n=%d err=%v", n, err)
	}
}

func TestDarwinOwnerFixedDeadline057(t *testing.T) {
	if _, err := darwinWireDeadline(time.Now().Add(-time.Millisecond)); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expired request converted: %v", err)
	}
	if _, err := darwinLocalDeadline(0); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expired received deadline accepted: %v", err)
	}
	fixed := time.Now().Add(5 * time.Second)
	wire, err := darwinWireDeadline(fixed)
	if err != nil {
		t.Fatal(err)
	}
	converted, err := darwinLocalDeadline(wire)
	if err != nil {
		t.Fatal(err)
	}
	if converted.After(fixed) || fixed.Sub(converted) > time.Second {
		t.Fatalf("wire conversion changed original bound: delta=%v", fixed.Sub(converted))
	}
	for _, delta := range []time.Duration{0, time.Nanosecond, time.Millisecond} {
		exe, op, err := darwinWireBounds(fixed.Add(-delta), fixed)
		if err != nil || op-exe != int64(delta) {
			t.Fatalf("wire endpoint spacing changed: %d %d %v", exe, op, err)
		}
	}
}

func TestDarwinOwnerInvocation057(t *testing.T) {
	inv := darwinOwnerInvocation{
		Role: "owner", SenderPID: os.Getpid(), AttemptID: "held-attempt", ClientRef: "controlled-fixture",
		Argv: []string{"/bin/cat", ""}, WorkDir: "/private/case/client-work", EvidenceDir: "/private/case/evidence",
		ExecutionNS: 41, OperationNS: 42, GraceNS: 1,
	}
	data, err := marshalDarwinOwnerInvocation(inv)
	if err != nil {
		t.Fatal(err)
	}
	actual, err := readDarwinOwnerInvocation(bytes.NewReader(data), "owner", os.Getpid())
	if err != nil || actual.AttemptID != inv.AttemptID || len(actual.Argv) != 2 || actual.Argv[1] != "" || actual.GraceNS != inv.GraceNS {
		t.Fatalf("invocation mismatch: %#v %v", actual, err)
	}
	for _, bad := range [][]byte{
		data[:len(data)-1], append(bytes.Clone(data), data...), append([]byte(`{"role":"anchor",`), data[1:]...), append([]byte(`{"unknown":true,`), data[1:]...),
		bytes.Repeat([]byte{' '}, darwinInvocationBytes+1),
	} {
		if _, err := readDarwinOwnerInvocation(bytes.NewReader(bad), "owner", os.Getpid()); err == nil {
			t.Fatalf("invalid envelope accepted, len=%d", len(bad))
		}
	}
	if _, err := readDarwinOwnerInvocation(bytes.NewReader(data), "anchor", os.Getpid()); err == nil {
		t.Fatal("wrong owner channel role accepted")
	}
	if _, err := readDarwinOwnerInvocation(bytes.NewReader(data), "owner", os.Getpid()+1); err == nil {
		t.Fatal("wrong owner parent accepted")
	}
	inv.Argv[0] = "relative"
	if _, err := marshalDarwinOwnerInvocation(inv); err == nil {
		t.Fatal("non-absolute selected executable accepted")
	}
}

func TestDarwinOwnerAnchorBarrier057(t *testing.T) {
	const gateEnv = "CHORUS_DARWIN_ANCHOR_BARRIER_057"
	if wire := os.Getenv(gateEnv); wire != "" {
		when, err := strconv.ParseInt(wire, 10, 64)
		if err != nil {
			os.Exit(71)
		}
		if err = serveDarwinAnchor(when); err != nil {
			os.Exit(72)
		}
		os.Exit(0)
	}
	for _, tc := range []struct {
		name, release      string
		expired, wantStart bool
	}{
		{"withheld", "", false, false},
		{"extra-byte", "GG", false, false},
		{"deadline", "", true, false},
		{"authorized", "G", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
			defer cancel()
			operation := time.Now().Add(3 * time.Second)
			execution := operation.Add(-time.Second)
			if tc.expired {
				execution = time.Now().Add(500 * time.Millisecond)
			}
			exe, op, err := darwinWireBounds(execution, operation)
			if err != nil {
				t.Fatal(err)
			}
			root := t.TempDir()
			marker := filepath.Join(root, "selected-was-invoked")
			self, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.CommandContext(ctx, self, "-test.run=^TestDarwinOwnerAnchorBarrier057$")
			cmd.Env = []string{"PATH=/usr/bin:/bin", "LC_ALL=C", gateEnv + "=" + strconv.FormatInt(op, 10)}
			inv := darwinOwnerInvocation{Role: "anchor", SenderPID: os.Getpid(), AttemptID: "barrier-case", ClientRef: "fixture", Argv: []string{"/bin/mkdir", marker}, WorkDir: root, ExecutionNS: exe, OperationNS: op}
			p, err := prepareDarwinAnchor(cmd, inv)
			if p != nil {
				defer func() {
					_ = p.closeRelease()
					_ = p.status.Close()
					if !p.anchor.retired {
						_ = cmd.Wait()
					}
				}()
			}
			if err != nil {
				t.Fatal(err)
			}
			a := p.anchor
			next := func(kind string) darwinAnchorNotice {
				t.Helper()
				f, err := p.next()
				if err != nil || f.Kind != kind {
					t.Fatalf("expected %s, got %+v %v", kind, f, err)
				}
				return f
			}
			if _, err = os.Lstat(marker); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("before authentic start release the selected effect exists: %v", err)
			}
			if tc.wantStart {
				if possible, err := p.grant(); err != nil || !possible {
					t.Fatalf("start release: possible=%t err=%v", possible, err)
				}
				if possible, err := p.grant(); !errors.Is(err, syscall.EPERM) || possible {
					t.Fatalf("duplicate start release: possible=%t err=%v", possible, err)
				}
				next("started")
				exit := next("exited")
				if exit.ExitCode == nil || *exit.ExitCode != 0 || exit.ExitSignal != "" {
					t.Fatalf("selected status %+v", exit)
				}
				if st, err := os.Stat(marker); err != nil || !st.IsDir() {
					t.Fatalf("selected start marker unavailable: %v", err)
				}
			} else {
				if !tc.expired {
					if _, err = io.WriteString(p.release, tc.release); err != nil {
						t.Fatal(err)
					}
					if err = p.closeRelease(); err != nil {
						t.Fatal(err)
					}
				}
				next("not_started")
				if tc.expired {
					if possible, err := p.grant(); possible || !errors.Is(err, context.DeadlineExceeded) {
						t.Fatalf("expired start release: possible=%t err=%v", possible, err)
					}
				}
				if _, err = os.Lstat(marker); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("selected executable ran on refused release: %v", err)
				}
			}
			if _, err = p.next(); !errors.Is(err, io.EOF) {
				t.Fatalf("expected anchor status EOF: %v", err)
			}
			for {
				if err = a.join(); !errors.Is(err, syscall.EAGAIN) {
					if err != nil {
						t.Fatal(err)
					}
					break
				}
				select {
				case <-ctx.Done():
					t.Fatal("anchor did not join")
				case <-time.After(time.Millisecond):
				}
			}
		})
	}
}

func TestDarwinOwnerAnchorTransition057(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		liveErr, secondWaitErr error
		exited                 bool
		want                   error
		calls                  int
	}{
		{"still-live", nil, nil, false, nil, 1},
		{"safely-waitable", syscall.ESRCH, nil, true, nil, 2},
		{"exiting-interval", syscall.ESRCH, nil, false, syscall.EAGAIN, 2},
		{"lost-child", syscall.ESRCH, syscall.ECHILD, false, syscall.ECHILD, 2},
		{"different-scope", syscall.EINVAL, nil, false, syscall.EINVAL, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			exit, err := checkDarwinGroupAuthority(41, func(pid int) (bool, error) {
				if pid != 41 {
					t.Fatal("replaced child identity")
				}
				calls++
				if calls == 1 {
					return false, nil
				}
				return tc.exited, tc.secondWaitErr
			}, func(pid int) error {
				if pid != 41 {
					t.Fatal("replaced group identity")
				}
				return tc.liveErr
			})
			if exit != tc.exited || !errors.Is(err, tc.want) || calls != tc.calls {
				t.Fatalf("exit=%t err=%v waits=%d", exit, err, calls)
			}
		})
	}
}

func TestDarwinOwnerGroupAuthority057(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	waitChild := func() *darwinAnchor {
		t.Helper()
		cmd := exec.CommandContext(ctx, "/bin/cat")
		in, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		a, err := startDarwinAnchor(cmd)
		if err != nil {
			_ = in.Close()
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_ = in.Close()
			if !a.retired {
				_ = cmd.Wait()
			}
		})
		return a
	}
	owned, outside := waitChild(), waitChild()
	for _, a := range []*darwinAnchor{owned, outside} {
		if err := a.signalGroup(syscall.SIGKILL); !errors.Is(err, syscall.EPERM) {
			t.Fatalf("unauthenticated scope signal did not refuse: %v", err)
		}
		if _, err := a.sample(); !errors.Is(err, syscall.EPERM) {
			t.Fatalf("unauthenticated scope sample did not refuse: %v", err)
		}
	}
	if err := owned.authenticate(); err != nil {
		t.Fatal(err)
	}
	if err := owned.signalGroup(syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	for {
		live, err := owned.sample()
		if err == nil {
			if live != 0 {
				t.Fatalf("owned group sampled %d live members", live)
			}
			break
		}
		if !errors.Is(err, syscall.EAGAIN) {
			t.Fatal(err)
		}
		select {
		case <-ctx.Done():
			t.Fatal("owned group did not settle within the cell")
		case <-time.After(time.Millisecond):
		}
	}
	var exit *exec.ExitError
	if err := owned.join(); !errors.As(err, &exit) || exit.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
		t.Fatalf("wrong selected anchor wait status: %v", err)
	}
	if err := owned.signalGroup(syscall.SIGKILL); !errors.Is(err, syscall.EPERM) {
		t.Fatalf("retired anchor retained signal authority: %v", err)
	}
	if err := owned.authenticate(); !errors.Is(err, syscall.EPERM) {
		t.Fatalf("retired anchor regained signal authority: %v", err)
	}
	if ready, err := darwinChildWaitable(outside.cmd.Process.Pid); err != nil || ready {
		t.Fatalf("out-of-domain fixture did not remain live: ready=%t err=%v", ready, err)
	}
}

func TestDarwinOwnerRetainedPeer057(t *testing.T) {
	const actor = "CHORUS_DARWIN_RETAINED_PEER_TEST_057"
	if os.Getenv(actor) == "1" {
		peer := exec.Command("/bin/sleep", "3")
		peer.Env = []string{"PATH=/usr/bin:/bin", "LC_ALL=C"}
		if err := peer.Start(); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stdout.Write([]byte("ready")); err != nil {
			t.Fatal(err)
		}
		if _, err := io.Copy(io.Discard, os.Stdin); err != nil {
			t.Fatal(err)
		}
		// Deliberately leave this finite, known group member running across
		// anchor exit. Only the original group owner may tear the group down.
		return
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, self, "-test.run=^TestDarwinOwnerRetainedPeer057$")
	cmd.Env = []string{"PATH=/usr/bin:/bin", "LC_ALL=C", actor + "=1"}
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	a, err := startDarwinAnchor(cmd)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = in.Close()
		if !a.retired {
			// This is a test safety fallback, not an observation.
			_ = a.signalGroup(syscall.SIGKILL)
			_ = cmd.Wait()
		}
	}()
	var ready [5]byte
	if _, err = io.ReadFull(out, ready[:]); err != nil || string(ready[:]) != "ready" {
		t.Fatalf("peer start not witnessed: %q %v", ready, err)
	}
	if err = a.authenticate(); err != nil {
		t.Fatal(err)
	}
	if err = in.Close(); err != nil {
		t.Fatal(err)
	}
	waitForSample := func(want int) {
		t.Helper()
		var unresolved int
		for {
			n, e := a.sample()
			if e == nil && n == want {
				t.Logf("sampled %d live group members after %d unresolved samples", n, unresolved)
				return
			}
			// A peer can disappear between enumeration and its per-PID
			// observation. Keep the failing sample unknown and retry only
			// within the original bound while the anchor is still held.
			if e != nil {
				if !errors.Is(e, syscall.EAGAIN) && !errors.Is(e, syscall.ESRCH) && !errors.Is(e, syscall.EIO) {
					t.Fatal(e)
				}
				unresolved++
			}
			select {
			case <-ctx.Done():
				t.Fatalf("live group count = %d, want %d (%v)", n, want, e)
			case <-time.After(time.Millisecond):
			}
		}
	}
	waitForSample(1)
	if err = a.signalGroup(syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	waitForSample(0)
	if err = a.join(); err != nil {
		t.Fatalf("anchor should have exited cleanly before group teardown: %v", err)
	}
	if err = a.signalGroup(syscall.SIGKILL); !errors.Is(err, syscall.EPERM) {
		t.Fatalf("group authority retained after reap: %v", err)
	}
}

func TestDarwinOwnerUnreapedAnchor057(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", "printf ready; read line; exit 0")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Env = []string{"PATH=/usr/bin:/bin", "LC_ALL=C"}
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	joined := false
	defer func() {
		if !joined {
			_ = in.Close()
			_ = cmd.Wait()
		}
	}()
	var ready [5]byte
	if _, err := io.ReadFull(out, ready[:]); err != nil || string(ready[:]) != "ready" {
		t.Fatalf("owned child did not reach live barrier: %q %v", ready, err)
	}
	pid := cmd.Process.Pid
	if err := darwinLiveAnchor(pid); err != nil {
		t.Fatal(err)
	}
	if waitable, err := darwinChildWaitable(pid); err != nil || waitable {
		t.Fatalf("live child waitable=%v err=%v", waitable, err)
	}
	if _, err := darwinGroupLiveCount(pid); !errors.Is(err, syscall.EAGAIN) {
		t.Fatalf("live anchor accepted as final sample: %v", err)
	}
	if _, err := darwinGroupLiveCount(os.Getpid()); !errors.Is(err, syscall.ECHILD) {
		t.Fatalf("unowned current process accepted for sampling: %v", err)
	}
	if err := in.Close(); err != nil {
		t.Fatal(err)
	}
	for {
		ready, err := darwinChildWaitable(pid)
		if err != nil {
			t.Fatal(err)
		}
		if ready {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("owned child did not become waitable")
		case <-time.After(time.Millisecond):
		}
	}
	if live, err := darwinGroupLiveCount(pid); err != nil || live != 0 {
		t.Fatalf("sample with an unreaped anchor: live=%d err=%v", live, err)
	}
	if ready, err := darwinChildWaitable(pid); err != nil || !ready {
		t.Fatalf("sample reaped the anchor: ready=%v err=%v", ready, err)
	}
	err = cmd.Wait()
	joined = true
	if err != nil {
		t.Fatal(err)
	}
	if ready, err := darwinChildWaitable(pid); ready || !errors.Is(err, syscall.ECHILD) {
		t.Fatalf("reaped child retained authority: ready=%v err=%v", ready, err)
	}
}
