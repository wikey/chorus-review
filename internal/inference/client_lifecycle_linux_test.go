//go:build linux

package inference

import (
	"context"
	"errors"
	"fmt"
	"golang.org/x/sys/unix"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestClientLifecyclePiBoundary(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node is required for the actual finite Pi host boundary")
	}
	_, server := buildLifecycleExecutables(t)
	harness, err := filepath.Abs(filepath.Join("testdata", "fake-pi-harness.mjs"))
	if err != nil {
		t.Fatal(err)
	}
	shim, err := filepath.Abs(filepath.Join("..", "..", "executors", "pi-shim", "extension.mjs"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, mode, outcome, prefix, clientRef string
		complete, broken, unassociated         bool
	}{
		{name: "finite load", mode: "--finite-load-only", outcome: OutcomeNoSubmission, complete: true},
		{name: "finite failed start", mode: "--finite-load-only", outcome: OutcomeWiringFailure, broken: true},
		{name: "original nonparticipant", mode: "--load-only", outcome: OutcomeNoSubmission, complete: true},
		{name: "original hard fatal", mode: "--load-only", outcome: OutcomeWiringFailure, broken: true},
		{name: "missing host return", mode: "--finite-load-only-exit", outcome: OutcomeNoSubmission, complete: true},
		{name: "asserted foreign frame", mode: "--finite-load-only", outcome: OutcomeNoSubmission, prefix: "printf '{\"complete\":true}\\n' >&4\n", complete: true},
		{name: "unassociated module", mode: "--finite-load-only", outcome: OutcomeNoSubmission, unassociated: true, complete: true},
		{name: "canonical binding", mode: "--finite-load-only", outcome: OutcomeNoSubmission, complete: true, clientRef: "finite<&\u2028"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := node
			if tc.prefix != "" {
				client = filepath.Join(t.TempDir(), "wrapper")
				if err := os.WriteFile(client, []byte("#!/bin/sh\n"+tc.prefix+"exec '"+node+"' \"$@\"\n"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			spec := lifecycleSpec(t, client, server)
			spec.Profile.WiringKind = WiringPiExtension
			spec.ForwarderShim = shim
			spec.Profile.SubmissionWiring["argv"] = []any{placeholderClientExecutable, harness, placeholderForwarderShim, tc.mode}
			if tc.broken {
				config := spec.Profile.SubmissionWiring["mcp_config"].(map[string]any)
				config["mcpServers"].(map[string]any)["chorus"].(map[string]any)["command"] = "/nonexistent/finite-node-mcp-server"
			}
			if tc.unassociated {
				spec.ForwarderShim = shim + "-unassociated"
				spec.Profile.SubmissionWiring["argv"] = []any{placeholderClientExecutable, harness, shim, tc.mode}
			}
			if tc.clientRef != "" {
				spec.Profile.ClientRef = tc.clientRef
			}
			spec.ProfileEvidenceV2, err = EvidenceForV2(spec.Profile, "sha256:"+strings.Repeat("c", 64))
			if err != nil {
				t.Fatal(err)
			}
			var observations []CleanupObservation
			ctx := WithCleanupBoundary(context.Background(), CleanupBoundary{Observe: func(o CleanupObservation) { observations = append(observations, o) }})
			result, err := RunAttemptV2(ctx, spec)
			if err != nil || result.Outcome != tc.outcome || result.Process == nil || !result.Process.Started {
				t.Fatalf("actual Pi semantics changed: %v %#v", err, result)
			}
			validateProcessV2Record(t, result)
			if result.Cleanup.Established() != tc.complete || !result.Evidence.Cleanup.Clean || len(observations) != 1 || observations[0] != result.Cleanup || result.CleanupDone != nil {
				t.Fatalf("finite Pi resource conjunction=%#v observations=%#v", result.Cleanup, observations)
			}
			if result.Evidence.Marker == tc.broken || result.Evidence.Submission.RecordState != RecordAbsent {
				t.Fatalf("real Pi marker/record facts changed: %#v", result.Evidence)
			}
		})
	}
}

func TestClientLifecycleTimeoutBoundary(t *testing.T) {
	client, server := buildLifecycleExecutables(t)
	for _, expiredOuter := range []bool{false, true} {
		name := "execution_timeout_with_joined_cleanup"
		if expiredOuter {
			name = "expired_outer_operation"
		}
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			wrapper, pidPath := filepath.Join(root, "cooperative-client"), filepath.Join(root, "client.pid")
			script := "#!/bin/sh\nprintf '%s\\n' \"$$\" > '" + pidPath + "'\nexport CHORUS_FIXTURE_WAIT_TERM_BEFORE_INITIALIZE=1\nexec '" + client + "' \"$@\"\n"
			if err := os.WriteFile(wrapper, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			spec := lifecycleSpec(t, wrapper, server)
			// The expired outer operation deliberately returns unknown cleanup.
			// Teardown owns only this fixture, after all product-result assertions.
			t.Cleanup(func() {
				raw, err := os.ReadFile(pidPath)
				if os.IsNotExist(err) {
					return
				}
				pid, parseErr := strconv.Atoi(strings.TrimSpace(string(raw)))
				if err != nil || parseErr != nil || pid <= 0 {
					t.Errorf("fixture PID handoff: %v %v", err, parseErr)
					return
				}
				fd, err := unix.PidfdOpen(pid, 0)
				if errors.Is(err, unix.ESRCH) {
					return
				}
				if err != nil {
					t.Errorf("bind fixture teardown: %v", err)
					return
				}
				defer unix.Close(fd)
				poll := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
				if n, err := unix.Poll(poll, 0); err == nil && n > 0 {
					return
				}
				command, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
				args := strings.Split(string(command), "\x00")
				if err != nil || len(args) < 2 || args[0] != client || !strings.HasPrefix(args[1], spec.AttemptRoot+string(os.PathSeparator)) {
					t.Errorf("refuse teardown of foreign fixture PID %d: %v %q", pid, err, args)
					return
				}
				defer func() { _ = unix.PidfdSendSignal(fd, unix.SIGKILL, nil, 0) }()
				if err := unix.PidfdSendSignal(fd, unix.SIGTERM, nil, 0); errors.Is(err, unix.ESRCH) {
					return
				} else if err != nil {
					t.Errorf("terminate owned timeout fixture: %v", err)
					return
				}
				deadline := time.Now().Add(5 * time.Second)
				for {
					n, err := unix.Poll(poll, 100)
					if errors.Is(err, unix.EINTR) {
						continue
					}
					if err != nil || n == 0 && time.Now().After(deadline) {
						t.Errorf("timeout fixture teardown left selected client alive: pid=%d poll=%d err=%v", pid, n, err)
						return
					}
					if n > 0 {
						return
					}
				}
			})
			outer := 5 * time.Second
			if expiredOuter {
				outer = 1500 * time.Millisecond
			} else {
				spec.Profile.Limits.TimeoutMS = 1500
			}
			var err error
			spec.ProfileEvidenceV2, err = EvidenceForV2(spec.Profile, "sha256:"+strings.Repeat("c", 64))
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), outer)
			defer cancel()
			var observations []CleanupObservation
			ctx = WithCleanupBoundary(ctx, CleanupBoundary{Observe: func(o CleanupObservation) { observations = append(observations, o) }})
			result, err := RunAttemptV2(ctx, spec)
			if err != nil || result.Outcome != OutcomeTimeLimitExceeded || result.Process == nil || !result.Process.Started || !result.Process.TimeLimitExceeded || result.Evidence.Marker || result.Evidence.Submission.RecordState != RecordAbsent {
				t.Fatalf("real no-marker timeout changed: %v %#v", err, result)
			}
			validateProcessV2Record(t, result)
			if !expiredOuter && (result.Process.ExitCode == nil || *result.Process.ExitCode != 1 || result.Process.ExitSignal != "") {
				t.Fatalf("client did not return through actual resource joins: %#v", result.Process)
			}
			if expiredOuter && result.Cleanup.Established() && result.Process.ExitCode == nil && result.Process.ExitSignal == "" {
				t.Fatalf("joined cleanup has no observed terminal status: %#v", result.Process)
			}
			if result.Cleanup.Established() != !expiredOuter || !result.Evidence.Cleanup.Clean || len(observations) != 1 || observations[0] != result.Cleanup || result.CleanupDone != nil {
				t.Fatalf("timeout cleanup/outer bound conflated: %#v observations=%#v", result.Cleanup, observations)
			}
			if expiredOuter && ctx.Err() == nil || !expiredOuter && ctx.Err() != nil {
				t.Fatalf("outer deadline witness changed: %v", ctx.Err())
			}
		})
	}
}

func TestClientLifecycleCancelledBoundary(t *testing.T) {
	client, server := buildLifecycleExecutables(t)
	root := t.TempDir()
	ready, wrapper := filepath.Join(root, "term-ready"), filepath.Join(root, "cooperative-client")
	if err := os.WriteFile(wrapper, []byte("#!/bin/sh\nexport CHORUS_FIXTURE_WAIT_TERM_BEFORE_INITIALIZE=1\nexport CHORUS_FIXTURE_TERM_READY_FILE='"+ready+"'\nexec '"+client+"' \"$@\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	spec := lifecycleSpec(t, wrapper, server)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	deadline, _ := ctx.Deadline()
	var observations []CleanupObservation
	ctx = WithCleanupBoundary(ctx, CleanupBoundary{Observe: func(o CleanupObservation) { observations = append(observations, o) }})
	type returned struct {
		result AttemptResultV2
		err    error
	}
	done := make(chan returned, 1)
	go func() { result, err := RunAttemptV2(ctx, spec); done <- returned{result, err} }()
	joined := false
	t.Cleanup(func() {
		cancel()
		if !joined {
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				t.Error("cancelled finite client failed to join")
			}
		}
	})
	for {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		select {
		case got := <-done:
			joined = true
			t.Fatalf("client returned before actual MCP/signal readiness: %v %#v", got.err, got.result)
		default:
		}
		if time.Now().After(deadline.Add(-time.Second)) {
			t.Fatal("finite cancellation readiness not reached within original operation")
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
	got := <-done
	joined = true
	result := got.result
	if got.err != nil || result.Outcome != OutcomeTimeLimitExceeded || result.Process == nil || !result.Process.Started || !result.Process.TimeLimitExceeded || result.Process.ExitCode == nil || *result.Process.ExitCode != 1 || result.Process.ExitSignal != "" || result.Evidence.Marker || result.Evidence.Submission.RecordState != RecordAbsent {
		t.Fatalf("cancelled no-marker semantics changed: %v %#v", got.err, result)
	}
	validateProcessV2Record(t, result)
	if !errors.Is(ctx.Err(), context.Canceled) || !time.Now().Before(deadline) || !result.Evidence.Cleanup.Clean || len(observations) != 1 || observations[0] != result.Cleanup || result.CleanupDone != nil {
		t.Fatalf("cancelled operation lost its original bound or actual finalizers: %v %#v", ctx.Err(), result)
	}
	if !result.Cleanup.Established() {
		t.Fatalf("cancelled finite client dropped actual completed resource graph: %#v", result.Cleanup)
	}
}

func TestClientLifecycleOrdinaryBoundary(t *testing.T) {
	client, server := buildLifecycleExecutables(t)
	for _, tc := range []struct {
		name, script, outcome string
		complete              bool
		piWiring              bool
	}{
		{name: "ordinary", outcome: OutcomeAccepted, complete: true},
		{name: "export and exec", script: "export CHORUS_FIXTURE_CASE=owned\n", outcome: OutcomeAccepted, complete: true},
		{name: "nonzero client after accepted submission", script: "export CHORUS_FIXTURE_EXIT_AFTER_SUBMIT=1\n", outcome: OutcomeAccepted, complete: true},
		{name: "no submission", script: "export CHORUS_FIXTURE_SKIP_SUBMIT=1\n", outcome: OutcomeNoSubmission, complete: true},
		{name: "pre-initialize failure", script: "export CHORUS_FIXTURE_FAIL_BEFORE_INITIALIZE=1\n", outcome: OutcomeWiringFailure, complete: true},
		{name: "missing transport", script: "exec 3<&- 4>&-\n", outcome: OutcomeAccepted, complete: true},
		{name: "malformed transport", script: "printf '{}\\n' >&4\nexec 3<&- 4>&-\n", outcome: OutcomeAccepted, complete: true},
		{name: "assertion alone", script: "printf '{\"complete\":true}\\n' >&4\nexec 3<&- 4>&-\n", outcome: OutcomeAccepted, complete: true},
		{name: "finite producer under Pi wiring", outcome: OutcomeAccepted, complete: true, piWiring: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := client
			if tc.script != "" {
				path = filepath.Join(t.TempDir(), "wrapper")
				if err := os.WriteFile(path, []byte("#!/bin/sh\n"+tc.script+"exec '"+client+"' \"$@\"\n"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			spec := lifecycleSpec(t, path, server)
			if tc.piWiring {
				spec.Profile.WiringKind = WiringPiExtension
			}
			profileEvidence, evidenceErr := EvidenceForV2(spec.Profile, "sha256:"+strings.Repeat("c", 64))
			if evidenceErr != nil {
				t.Fatal(evidenceErr)
			}
			spec.ProfileEvidenceV2 = profileEvidence
			var observations []CleanupObservation
			ctx := WithCleanupBoundary(context.Background(), CleanupBoundary{Observe: func(o CleanupObservation) { observations = append(observations, o) }})
			result, err := RunAttemptV2(ctx, spec)
			if err != nil || result.Outcome != tc.outcome || result.Process == nil || !result.Process.Started {
				t.Fatalf("ordinary semantics changed: %v %#v", err, result)
			}
			validateProcessV2Record(t, result)
			if result.Cleanup.Established() != tc.complete || !result.Evidence.Cleanup.Clean || len(observations) != 1 || observations[0] != result.Cleanup || result.CleanupDone != nil {
				t.Fatalf("join conjunction=%#v observations=%#v", result.Cleanup, observations)
			}
			if result.Cleanup.AttemptID != result.Attempt.Nonce || result.Cleanup.ClientRef != spec.Profile.ClientRef {
				t.Fatal("foreign launch observation")
			}
			if tc.name == "pre-initialize failure" && (result.Evidence.Marker || result.Evidence.Submission.RecordState != "absent" || result.Process.ExitCode == nil || *result.Process.ExitCode != 1) {
				t.Fatalf("pre-initialize failure lost its genuine no-marker/no-submission/nonzero outcome: %#v", result)
			}
			if strings.HasPrefix(tc.name, "nonzero") && (result.Process.ExitCode == nil || *result.Process.ExitCode != 3) {
				t.Fatalf("client exit changed: %#v", result.Process)
			}
		})
	}
	for _, piClient := range []bool{false, true} {
		t.Run(fmt.Sprintf("configured server work outlives its direct child pi=%t", piClient), func(t *testing.T) {
			var node string
			if piClient {
				var err error
				node, err = exec.LookPath("node")
				if err != nil {
					t.Skip("Node required for the actual configured-server counterpart")
				}
			}
			root := t.TempDir()
			executable, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			worker := exec.Command(executable, "-test.run=^TestClientLifecycleServerWorkSubprocess$", "--", "--owned-server-work", root)
			if err := worker.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := os.WriteFile(filepath.Join(root, "release"), nil, 0600); err != nil {
					t.Error(err)
				}
				if err := worker.Wait(); err != nil {
					t.Errorf("join exactly owned delegated server work: %v", err)
				}
			})
			custom := filepath.Join(root, "custom-server")
			script := "#!/bin/sh\nprintf start > '" + root + "/start'\nwhile [ ! -f '" + root + "/active' ]; do sleep 0.01; done\nexec '" + server + "' \"$@\"\n"
			if err := os.WriteFile(custom, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			spec := lifecycleSpec(t, client, server)
			wantOutcome := OutcomeAccepted
			if piClient {
				harness, err := filepath.Abs(filepath.Join("testdata", "fake-pi-harness.mjs"))
				if err != nil {
					t.Fatal(err)
				}
				shim, err := filepath.Abs(filepath.Join("..", "..", "executors", "pi-shim", "extension.mjs"))
				if err != nil {
					t.Fatal(err)
				}
				spec.Profile.ClientExecutablePath = node
				spec.Profile.WiringKind = WiringPiExtension
				spec.ForwarderShim = shim
				spec.Profile.SubmissionWiring["argv"] = []any{placeholderClientExecutable, harness, placeholderForwarderShim, "--finite-load-only"}
				wantOutcome = OutcomeNoSubmission
			}
			config := spec.Profile.SubmissionWiring["mcp_config"].(map[string]any)
			config["mcpServers"].(map[string]any)["chorus"].(map[string]any)["command"] = custom
			profileEvidence, evidenceErr := EvidenceForV2(spec.Profile, "sha256:"+strings.Repeat("c", 64))
			if evidenceErr != nil {
				t.Fatal(evidenceErr)
			}
			spec.ProfileEvidenceV2 = profileEvidence
			result, err := RunAttemptV2(context.Background(), spec)
			if err != nil || result.Outcome != wantOutcome || !result.Evidence.Cleanup.Clean {
				t.Fatalf("custom command semantics changed: %v %#v", err, result)
			}
			if _, err := os.Stat(filepath.Join(root, "active")); err != nil {
				t.Fatal("configured server never started its delegated work")
			}
			var info unix.Siginfo
			if err := unix.Waitid(unix.P_PID, worker.Process.Pid, &info, unix.WEXITED|unix.WNOWAIT|unix.WNOHANG, nil); err != nil || info.Signo != 0 {
				t.Fatalf("delegated capacity work is not the exact owned live child: %v signo=%d", err, info.Signo)
			}
			if result.Cleanup.Established() {
				t.Fatal("direct child joins released uncharacterized configured server work")
			}
			if result.Cleanup.Reason != "configured_server_work_uncharacterized" {
				t.Fatalf("missing server graph not disclosed: %#v", result.Cleanup)
			}
		})
	}
	for _, cancelAttempt := range []bool{false, true} {
		name := fmt.Sprintf("held MCP child cancellation=%t", cancelAttempt)
		if cancelAttempt {
			name += " missing lifecycle observation"
		}
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			held := filepath.Join(root, "held-server")
			script := "#!/bin/sh\n'" + server + "' \"$@\"\ncode=$?\nexec 0<&- 1>&- 2>&-\nprintf held > '" + root + "/ready'\nwhile [ ! -f '" + root + "/release' ]; do sleep 0.01; done\nexit \"$code\"\n"
			if err := os.WriteFile(held, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			selectedClient := client
			if cancelAttempt {
				selectedClient = filepath.Join(root, "client-without-lifecycle-observation")
				if err := os.WriteFile(selectedClient, []byte("#!/bin/sh\nexec 3<&- 4>&-\nexec '"+client+"' \"$@\"\n"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			spec := lifecycleSpec(t, selectedClient, held)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var observations []CleanupObservation
			ctx = WithCleanupBoundary(ctx, CleanupBoundary{Observe: func(o CleanupObservation) { observations = append(observations, o) }})
			t.Cleanup(func() { _ = os.WriteFile(filepath.Join(root, "release"), nil, 0600) })
			type answer struct {
				result AttemptResultV2
				err    error
			}
			done := make(chan answer, 1)
			go func() { result, err := RunAttemptV2(ctx, spec); done <- answer{result, err} }()
			deadline := time.Now().Add(4 * time.Second)
			for {
				select {
				case result := <-done:
					t.Fatalf("held MCP child escaped Wait: %#v %v", result.result.Cleanup, result.err)
				default:
				}
				if _, err := os.Stat(filepath.Join(root, "ready")); err == nil {
					break
				}
				if time.Now().After(deadline) {
					cancel()
					<-done
					t.Fatal("real MCP server did not reach held join")
				}
				time.Sleep(time.Millisecond)
			}
			select {
			case <-done:
				t.Fatal("output closure manufactured resource reap")
			default:
			}
			if cancelAttempt {
				cancel()
			} else if err := os.WriteFile(filepath.Join(root, "release"), nil, 0600); err != nil {
				t.Fatal(err)
			}
			result := <-done
			if result.err != nil || result.result.Process == nil || !result.result.Process.Started {
				t.Fatalf("held join/cancellation=%t: %v %#v", cancelAttempt, result.err, result.result)
			}
			validateProcessV2Record(t, result.result)
			t.Logf("held cancellation=%t time_limit_exceeded=%t cleanup_state=%d reason=%s", cancelAttempt, result.result.Process.TimeLimitExceeded, result.result.Cleanup.State, result.result.Cleanup.Reason)
			if result.result.Process.TimeLimitExceeded != cancelAttempt {
				t.Fatal("existing normal/cancellation process outcome lost")
			}
			if !result.result.Evidence.Cleanup.Clean || len(observations) != 1 || observations[0] != result.result.Cleanup || result.result.Cleanup.AttemptID != result.result.Attempt.Nonce || result.result.Cleanup.ClientRef != spec.Profile.ClientRef {
				t.Fatalf("held cleanup observation lost its actual boundary: %#v observations=%#v", result.result, observations)
			}
			// The selected held server is the source-owned server fixture passed
			// as ServerBinary, not the foreign configured-command case above.
			// Closing the retired receipt FDs cannot defeat actual lineage joins.
			if !result.result.Cleanup.Established() || !cancelAttempt && result.result.Outcome != OutcomeAccepted {
				t.Fatalf("held outcome=%s cleanup=%#v", result.result.Outcome, result.result.Cleanup)
			}
		})
	}
}
