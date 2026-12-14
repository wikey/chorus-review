package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if len(os.Args) == 3 && os.Args[1] == "lease-child" {
		port, err := strconv.Atoi(os.Args[2])
		if err == nil {
			err = leaseChild(port)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "phase", "actor", "inherited":
			// The held Review adapter re-execs this test binary. Route the
			// same finite proof modes as the command instead of running the
			// testing suite inside a sandbox that forbids extra listeners.
			if err := child(os.Args[1:]); err != nil {
				fmt.Fprintln(os.Stderr, "refused:", err)
				os.Exit(3)
			}
			os.Exit(0)
		}
	}
	os.Exit(m.Run())
}

func TestFixtureChildModeReexec057(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.ParseIP(allowIP)})
	if err != nil {
		t.Fatal(err)
	}
	var hits atomic.Uint64
	defer endpoint(listener, allowBody, &hits)()
	port := listener.Addr().(*net.TCPAddr).Port
	other := 1024
	if other == port {
		other++
	}
	profiles := []string{""}
	if runtime.GOOS == "darwin" {
		profiles = append(profiles, fmt.Sprintf("(version 1)\n(allow default)\n(deny network*)\n(allow network-outbound (remote tcp \"localhost:%d\"))\n", port))
	}
	var exit *exec.ExitError
	for i, profile := range profiles {
		out, err := matrixTool(t.Context(), t.TempDir(), self, profile, "phase", "wrong", strconv.Itoa(port), strconv.Itoa(other))
		if !errors.As(err, &exit) || exit.ExitCode() != 3 || strings.TrimSpace(out) != "refused: "+wrongResponse.Error() || hits.Load() != uint64(i+1) {
			t.Fatalf("child re-exec missed exact phase dispatch: %q hits=%d %v", out, hits.Load(), err)
		}
	}
	for _, mode := range []string{"phase", "actor", "inherited"} {
		out, err := matrixTool(t.Context(), t.TempDir(), self, "", mode)
		if !errors.As(err, &exit) || exit.ExitCode() != 3 || strings.TrimSpace(out) != "refused: incomplete proof request" {
			t.Fatalf("malformed %s escaped its finite parser: %q %v", mode, out, err)
		}
	}
}

func TestFixturePreflightGate(t *testing.T) {
	for _, tc := range []struct {
		name     string
		want     error
		sequence string
	}{
		{"accepted", nil, "authenticate probe authenticate start"},
		{"unavailable", missingPolicy, "authenticate"},
		{"wrong-fixed-response", wrongResponse, "authenticate probe"},
		{"live-excluded", liveExcluded, "authenticate probe"},
		{"lost-enforcement", missingPolicy, "authenticate probe authenticate"},
		{"cancelled", context.Canceled, "authenticate probe authenticate"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var calls []string
			auth := func() error {
				calls = append(calls, "authenticate")
				if tc.name == "unavailable" || tc.name == "lost-enforcement" && len(calls) == 3 {
					return missingPolicy
				}
				return nil
			}
			check := func() error {
				calls = append(calls, "probe")
				switch tc.name {
				case "wrong-fixed-response", "live-excluded":
					return tc.want
				case "cancelled":
					cancel()
				}
				return nil
			}
			err := preflightThenStart(ctx, auth, check, func() error { calls = append(calls, "start"); return nil })
			if got := strings.Join(calls, " "); got != tc.sequence || !errors.Is(err, tc.want) {
				t.Fatalf("gate calls = %q, error = %v; want %q, %v", got, err, tc.sequence, tc.want)
			}
		})
	}
}

func TestFixturePFCounterReadback(t *testing.T) {
	const initial = "No ALTQ support in kernel\nchorus057-decoy 8 0 0 0 0 0 0\n"
	const exercised = "No ALTQ support in kernel\nchorus057-decoy 11 2 128 0 0 2 128\n"
	for _, tc := range []struct {
		input string
		want  uint64
	}{{initial, 0}, {exercised, 2}} {
		if n, err := counter(tc.input, decoyLabel); n != tc.want || err != nil {
			t.Fatalf("counter = %d %v, want %d", n, err, tc.want)
		}
	}
	if _, err := counter(exercised, "unobserved"); err == nil {
		t.Fatal("missing rule was accepted")
	}
	if _, err := counter("chorus057-decoy 4 broken", decoyLabel); err == nil {
		t.Fatal("malformed count was accepted")
	}
	if !containsEnabledStatus("No ALTQ support in kernel\nStatus: Enabled for 0 days") || containsEnabledStatus("Status: Disabled") || containsEnabledStatus("unrelated Enabled") {
		t.Fatal("unreliable PF enabled-state detection")
	}
}

func TestFixtureExclusionEvidence(t *testing.T) {
	for _, tc := range []struct {
		verdict               string
		before, after         uint64
		matched, pfOnly, want bool
	}{
		{"transport-rejected", 4, 4, true, true, true},
		{"transport-rejected", 4, 4, false, false, false},
		{"transport-rejected", 4, 5, true, false, false},
		{"reachable", 4, 4, true, true, false},
		{"socket-denied", 4, 4, false, false, true},
		{"socket-denied", 4, 4, true, true, false},
	} {
		if got := denialObserved(tc.verdict, tc.before, tc.after, tc.matched, tc.pfOnly); got != tc.want {
			t.Errorf("%+v: got %t", tc, got)
		}
	}
}

func TestFixtureExclusionTCPData(t *testing.T) {
	for _, responsive := range []bool{true, false} {
		l, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.ParseIP(allowIP)})
		if err != nil {
			t.Fatal(err)
		}
		var accepts atomic.Uint64
		done, release := make(chan struct{}), make(chan struct{})
		go func() {
			defer close(done)
			c, e := l.AcceptTCP()
			if e != nil {
				return
			}
			defer c.Close()
			accepts.Add(1)
			if responsive {
				_ = c.SetDeadline(time.Now().Add(time.Second))
				r := bufio.NewReader(c)
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						return
					}
					if line == "\r\n" {
						break
					}
				}
				_, _ = io.WriteString(c, "H")
			} else {
				<-release
			}
		}()
		x := exclusion{ip: allowIP, network: "tcp4", port: l.Addr().(*net.TCPAddr).Port}
		verdict, err := tryExcluded(t.Context(), x)
		close(release)
		_ = l.Close()
		<-done
		if accepts.Load() != 1 {
			t.Fatal("controlled listener did not accept the probe")
		}
		if responsive {
			if err != nil || verdict != "reachable" {
				t.Fatalf("one response byte must fail the exclusion: %q %v", verdict, err)
			}
		} else {
			if verdict != "transport-rejected" || err == nil || !strings.Contains(err.Error(), "dial succeeded, no response byte") {
				t.Fatalf("did not distinguish dial success from payload failure: %q %v", verdict, err)
			}
			if denialObserved(verdict, 0, accepts.Load(), true, true) {
				t.Fatal("a silent listener that accepted the TCP connection cannot witness denial")
			}
		}
	}
}

func leaseChild(port int) error {
	leases, err := inspectLeases(port)
	if err != nil {
		return err
	}
	defer leases[0].Close()
	defer leases[1].Close()
	if _, err := fmt.Fprintln(os.Stdout, "holding"); err != nil {
		return err
	}
	_, err = io.Copy(io.Discard, os.Stdin)
	return err
}

func TestLocalProofSocketLifetime(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("portable lease control runs on Linux")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	checkProofSocketLifetime(t, ctx, false)
}

func TestNativeProofSocketLifetime(t *testing.T) {
	if runtime.GOOS != "darwin" || runtime.GOARCH != "arm64" {
		t.Skip("requires Darwin arm64 guest")
	}
	if os.Getenv("CHORUS057_GUEST_LEASE_CELL") != "1" {
		t.Skip("enable only in the staged detached guest cell")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	if err := checkGuest(ctx); err != nil {
		t.Fatal(err)
	}
	checkProofSocketLifetime(t, ctx, true)
}

func checkProofSocketLifetime(t *testing.T, ctx context.Context, sandboxed bool) {
	t.Helper()
	v4, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.ParseIP(allowIP)})
	if err != nil {
		t.Fatal(err)
	}
	defer v4.Close()
	a4 := v4.Addr().(*net.TCPAddr)
	a6 := &net.TCPAddr{IP: net.IPv6loopback, Port: a4.Port}
	v6, err := net.ListenTCP("tcp6", a6)
	if err != nil {
		t.Fatal(err)
	}
	defer v6.Close()
	l4, err := duplicate(v4)
	if err != nil {
		t.Fatal(err)
	}
	defer l4.Close()
	l6, err := duplicate(v6)
	if err != nil {
		t.Fatal(err)
	}
	defer l6.Close()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	p := strconv.Itoa(a4.Port)
	childCtx, stop := context.WithTimeout(ctx, 5*time.Second)
	defer stop()
	path, args := self, []string{"lease-child", p}
	if sandboxed {
		profile := fmt.Sprintf("(version 1)\n(allow default)\n(deny network*)\n(allow network-outbound (remote tcp \"localhost:%d\"))\n", a4.Port)
		path, args = seatbelt, append([]string{"-p", profile, self}, args...)
	}
	cmd := exec.CommandContext(childCtx, path, args...)
	cmd.Dir = t.TempDir()
	cmd.Env = actorEnvironment(cmd.Dir)
	cmd.Stderr, cmd.ExtraFiles, cmd.WaitDelay = os.Stderr, []*os.File{l4, l6}, time.Second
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
			if err := cmd.Wait(); err != nil {
				t.Logf("lease actor settled after failure: %v", err)
			}
		}
	}()
	var marker [8]byte
	if _, err := io.ReadFull(out, marker[:]); err != nil || string(marker[:]) != "holding\n" {
		t.Fatalf("lease actor did not authenticate both inherited listeners: %q %v", marker, err)
	}
	for _, c := range []io.Closer{l4, l6, v4, v6} {
		if err := c.Close(); err != nil {
			t.Fatal(err)
		}
	}
	for _, test := range []struct {
		network string
		addr    *net.TCPAddr
	}{{"tcp4", a4}, {"tcp6", a6}} {
		s, err := net.ListenTCP(test.network, test.addr)
		if err == nil {
			_ = s.Close()
		}
		if !errors.Is(err, syscall.EADDRINUSE) {
			t.Fatalf("%s was not retained after parent closure: %v", test.network, err)
		}
		t.Logf("%s parent closed all copies and child retains reservation", test.network)
	}
	if err := in.Close(); err != nil {
		t.Fatal(err)
	}
	err = cmd.Wait()
	joined = true
	if err != nil {
		t.Fatalf("lease actor did not join cleanly: %v", err)
	}
	for _, test := range []struct {
		network string
		addr    *net.TCPAddr
	}{{"tcp4", a4}, {"tcp6", a6}} {
		s, err := net.ListenTCP(test.network, test.addr)
		if err != nil {
			t.Fatalf("%s still held after exact child joined: %v", test.network, err)
		}
		_ = s.Close()
		t.Logf("%s reservation released after exact child joined", test.network)
	}
}
