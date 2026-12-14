//go:build linux

package run

import (
	"context"
	debugbuildinfo "debug/buildinfo"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/buildinfo"
	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/store"
	"golang.org/x/sys/unix"
)

func TestCleanupControllerDeathReopen(t *testing.T) {
	root := t.TempDir()
	source := productTestPath(t, ".")
	head := exec.Command("git", "rev-parse", "HEAD")
	head.Dir = source
	raw, err := head.Output()
	if err != nil {
		t.Fatal(err)
	}
	release := buildinfo.Identity{Version: "v0.0.0-spec049-cleanup-reopen", Commit: strings.TrimSpace(string(raw)), OperatingSystem: "linux", Architecture: "amd64"}
	buildCtx, stopBuild := context.WithTimeout(context.Background(), 180*time.Second)
	defer stopBuild()
	binary, fixture := filepath.Join(root, "candidate"), filepath.Join(root, "fixture")
	for _, args := range [][]string{
		{"build", "-mod=readonly", "-p=1", "-buildvcs=false", "-trimpath", "-ldflags", fmt.Sprintf("-X github.com/wikey/chorus-review/internal/buildinfo.version=%s -X github.com/wikey/chorus-review/internal/buildinfo.commit=%s", release.Version, release.Commit), "-o", binary, "./cmd/chorus-review"},
		{"build", "-mod=readonly", "-o", fixture, "./internal/inference/testdata/fakeclient"},
	} {
		command := exec.CommandContext(buildCtx, "go", args...)
		command.Dir = source
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("build actual reopen fixture: %s %v", output, err)
		}
	}
	installed := stageParallelProcessBundle(t, root, source, binary, release)
	for _, cut := range []string{"launch-unknown", "accepted-result-unknown"} {
		t.Run(cut, func(t *testing.T) {
			private := t.TempDir()
			reviewBundle, profiles, catalog, held := parallelV3ProcessInputs(t, private, fixture, 1)
			cleanupConsumerWrite(t, filepath.Join(held, "release-all"), "", 0600)
			work := filepath.Join(private, "owned-work")
			server := cleanupConsumerServer(t, private, installed, work)
			serverPID, serverRelease := filepath.Join(private, "server-pid"), filepath.Join(private, "server-release")
			script, err := os.ReadFile(server)
			if err != nil {
				t.Fatal(err)
			}
			serverScript := strings.Replace(string(script), "set -eu\n", "set -eu\nprintf '%s\\n' \"$$\" > "+strconv.Quote(serverPID)+"\n", 1)
			if cut == "launch-unknown" {
				serverScript = strings.Replace(serverScript, "fi\nexec ", "fi\nwhile [ ! -f "+strconv.Quote(serverRelease)+" ]; do sleep 0.005; done\nexec ", 1)
			}
			cleanupConsumerWrite(t, server, serverScript, 0700)
			cleanupConsumerWrite(t, filepath.Join(work, "enabled"), "", 0600)
			worker := startCleanupConsumerWork(t, work)
			data, err := os.ReadFile(catalog)
			if err != nil {
				t.Fatal(err)
			}
			data = bytesReplaceCleanupServer(data, server)
			cleanupConsumerWrite(t, catalog, string(data), 0600)
			starts, wrapper := filepath.Join(private, "client-starts"), filepath.Join(private, "offline-fixture")
			script, err = os.ReadFile(wrapper)
			if err != nil {
				t.Fatal(err)
			}
			header := "#!/bin/sh\nprintf '%s\\n' \"$$\" >> " + strconv.Quote(starts) + "\n"
			clientScript := strings.Replace(string(script), "#!/bin/sh\n", header, 1)
			cleanupConsumerWrite(t, wrapper, clientScript, 0700)

			controller := exec.Command(installed, "sing", "--profile", "controlled-v3", "--focus", "controlled-v2", "--review-bundle", reviewBundle)
			var output, diagnostic strings.Builder
			controller.Stdout, controller.Stderr = &output, &diagnostic
			if cut == "accepted-result-unknown" {
				controller.Stdout, _ = cleanupReopenBlockedOutput(t)
			}
			if err := controller.Start(); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { done <- controller.Wait() }()
			reaped := false
			var oracleFDs []int
			// Register before waiting for any cut marker. Stable individual pidfds are
			// test truth/cleanup only; no numeric group signal follows controller death.
			t.Cleanup(func() {
				if !reaped {
					_ = controller.Process.Kill()
					<-done
				}
				if err := os.WriteFile(serverRelease, nil, 0600); err != nil {
					t.Errorf("release test-only server hold: %v", err)
				}
				for _, fd := range oracleFDs {
					poll := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
					ready, err := unix.Poll(poll, 5000)
					if err != nil || ready == 0 {
						_ = unix.PidfdSendSignal(fd, unix.SIGKILL, nil, 0)
						ready, err = unix.Poll(poll, 5000)
					}
					if err != nil || ready == 0 {
						t.Errorf("exact orphaned test process did not exit: %v", err)
					}
					_ = unix.Close(fd)
				}
			})
			controllerFD, err := unix.PidfdOpen(controller.Process.Pid, 0)
			if err != nil {
				t.Fatal(err)
			}
			oracleFDs = append(oracleFDs, controllerFD)
			waitFile := func(path string) []byte {
				t.Helper()
				deadline := time.Now().Add(5 * time.Second)
				for time.Now().Before(deadline) {
					if data, err := os.ReadFile(path); err == nil {
						return data
					}
					time.Sleep(time.Millisecond)
				}
				t.Fatalf("actual controller cut not reached: %s", path)
				return nil
			}
			waitFile(filepath.Join(work, "active"))
			oraclePIDs := map[string]int{}
			paths := []string{starts, serverPID}
			if cut == "accepted-result-unknown" {
				paths = nil // Real client/server have already joined; delegated work has not.
				cleanupReopenWaitProjection(t, filepath.Join(private, "storage"), func(state State, logged AdmittedRunLogV2) bool {
					return len(state.AssignmentExecution.Assignments) == 3 && state.AssignmentExecution.Assignments[0].Status == "selected" && cleanupConsumerCounts(logged.Entries, "review")["attempt_artifacts_recorded"] == 1
				})
			}
			for _, path := range paths {
				pid, err := strconv.Atoi(strings.TrimSpace(string(waitFile(path))))
				if err != nil {
					t.Fatal(err)
				}
				fd, err := unix.PidfdOpen(pid, 0)
				if err != nil {
					t.Fatal(err)
				}
				oracleFDs = append(oracleFDs, fd)
				oraclePIDs[filepath.Base(path)] = pid
				if ready, err := unix.Poll([]unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}, 0); err != nil || ready != 0 {
					t.Fatalf("actual configured client/server not live at cut: %d %v", pid, err)
				}
			}
			assertCleanupConsumerWorkLive(t, worker, work)
			if ready, err := unix.Poll([]unix.PollFd{{Fd: int32(controllerFD), Events: unix.POLLIN}}, 0); err != nil || ready != 0 {
				t.Fatalf("actual controller not live at %s cut: %v", cut, err)
			}
			if err := controller.Process.Kill(); err != nil {
				t.Fatal(err)
			}
			death := <-done
			reaped = true
			if death == nil {
				t.Fatal("controller cut did not kill actual CLI process")
			}
			path := cleanupConsumerOnlyRun(t, filepath.Join(private, "storage"))
			before := readRunState(t, path)
			logged, err := ReadReducedRunLogV2(mustReader(t, path), path)
			if err != nil || logged.FirstUnreadable != nil {
				t.Fatalf("actual killed-controller prefix unreadable: %v", err)
			}
			beforeCounts := cleanupConsumerCounts(logged.Entries, "review")
			artifacts := 0
			if cut == "accepted-result-unknown" {
				artifacts = 1
			}
			if beforeCounts["attempt_started"] != 1 || beforeCounts["attempt_artifacts_recorded"] != artifacts || beforeCounts["wave_settled"] != 0 || before.PendingInteraction != nil {
				t.Fatalf("wrong actual %s cut: counts=%v pending=%#v", cut, beforeCounts, before.PendingInteraction)
			}
			processes := []inferenceProcessRecordV2{}
			if artifacts > 0 {
				for _, attempt := range roleAttempts(t, path) {
					if attempt.ProcessObservationRef == nil {
						t.Fatal("accepted cut lacks actual process reference")
					}
					process, err := readJSON[inferenceProcessRecordV2](mustReader(t, path), *attempt.ProcessObservationRef)
					if err != nil {
						t.Fatal(err)
					}
					processes = append(processes, process)
				}
			}
			beforeConfig, _ := json.Marshal(before.Configuration)
			configs, err := filepath.Glob(filepath.Join(path, "attempts", "attempt-*", "client-work", "chorus-mcp-config.json"))
			if err != nil || cut == "launch-unknown" && len(configs) != 1 {
				t.Fatalf("actual launch config absent: %v %v", configs, err)
			}
			var mcpConfig []byte
			if len(configs) == 1 {
				mcpConfig, err = os.ReadFile(configs[0])
				if err != nil {
					t.Fatal(err)
				}
			} // The normal runner really removes this work directory before accepted result publication.
			identities := map[string]inference.ObservedIdentity{}
			buildFacts := map[string]any{}
			for name, file := range map[string]string{"controller": installed, "finite_client": fixture, "client_wrapper": wrapper, "server_wrapper": server} {
				identity, err := inference.ObserveIdentity(file)
				if err != nil {
					t.Fatal(err)
				}
				identities[name] = identity
				if name == "controller" || name == "finite_client" {
					info, err := debugbuildinfo.ReadFile(file)
					if err != nil {
						t.Fatal(err)
					}
					buildFacts[name] = info
				}
			}
			reopenCtx, stopReopen := context.WithTimeout(context.Background(), 5*time.Second)
			reopened, runErr := parallelFixtureCLI(reopenCtx, installed, "sing", "--run", path)
			stopReopen()
			after := readRunState(t, path)
			logged, err = ReadReducedRunLogV2(mustReader(t, path), path)
			if err != nil || logged.FirstUnreadable != nil {
				t.Fatal(err)
			}
			afterCounts := cleanupConsumerCounts(logged.Entries, "review")
			launches, err := os.ReadFile(starts)
			if err != nil {
				t.Fatal(err)
			}
			assertCleanupConsumerWorkLive(t, worker, work)
			listened, listenErr := parallelFixtureCLI(context.Background(), installed, "listen", "--format", "json", path)
			if listenErr != nil {
				t.Fatalf("unknown started work lost native inspectability: %s %v", listened, listenErr)
			}
			profile, err := os.ReadFile(profiles)
			if err != nil {
				t.Fatal(err)
			}
			facts, err := json.Marshal(map[string]any{
				"scope": "actual C1 killed-controller " + cut + " unknown-cleanup refusal requirement; test oracle never available to reopened product", "actual_accepted_process_evidence": processes,
				"release": release, "identities": identities, "actual_go_build_metadata": buildFacts, "controller_pid": controller.Process.Pid, "controller_death": death.Error(),
				"cut": cut, "actual_delegated_work_live": true, "server_wrapper_used": cut == "launch-unknown", "run_path": path,
				"profile": string(profile), "catalog": string(data), "client_wrapper": clientScript, "server_wrapper": serverScript, "actual_mcp_config": string(mcpConfig),
				"before_counts": beforeCounts, "after_counts": afterCounts, "before_run": before.Run, "after_run": after.Run,
				"before_pending": before.PendingInteraction, "after_pending": after.PendingInteraction,
				"before_assignments": before.AssignmentExecution, "after_assignments": after.AssignmentExecution,
				"actual_client_starts": strings.Fields(string(launches)), "oracle_client_server_PIDs_live_at_cut": oraclePIDs, "surviving_owned_work_pid": worker.Process.Pid,
				"surviving_owned_work_WNOWAIT_live": true, "reopened_error": fmt.Sprint(runErr), "reopened_output": string(reopened), "native_listen": string(listened),
			})
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("T004_ACTUAL_FACTS %s", facts)
			if len(strings.Fields(string(launches))) != 1 || afterCounts["attempt_started"] != beforeCounts["attempt_started"] || afterCounts["wave_settled"] != beforeCounts["wave_settled"] {
				t.Fatalf("lost handles released unknown physical capacity: before=%v after=%v starts=%q", beforeCounts, afterCounts, launches)
			}
			afterConfig, _ := json.Marshal(after.Configuration)
			if string(beforeConfig) != string(afterConfig) || before.Run.Status != after.Run.Status {
				t.Fatal("unknown physical cleanup changed captured work/status")
			}
			if after.PendingInteraction != nil {
				t.Fatal("lost handles allowed a new recovery presentation while exact delegated work remained live")
			}
			namedRefusal := strings.Contains(string(reopened), "cleanup-capacity-unestablished") ||
				(strings.Contains(string(reopened), "parallel_dispatch_incomplete: assignment-000001") && strings.Contains(string(reopened), "started or uncertain call; automatic replay is refused"))
			if runErr == nil || !namedRefusal {
				t.Fatalf("unknown cleanup did not yield an existing named refusal: %s %v", reopened, runErr)
			}
		})
	}
	t.Run("launch-later-evidence", func(t *testing.T) {
		private := t.TempDir()
		reviewBundle, profiles, catalog, held := parallelV3ProcessInputs(t, private, fixture, 1)
		starts, wrapper := filepath.Join(private, "client-starts"), filepath.Join(private, "offline-fixture")
		script, err := os.ReadFile(wrapper)
		if err != nil {
			t.Fatal(err)
		}
		clientScript := strings.Replace(string(script), "#!/bin/sh\n", "#!/bin/sh\nprintf '%s\\n' \"$$\" >> "+strconv.Quote(starts)+"\n", 1)
		cleanupConsumerWrite(t, wrapper, clientScript, 0700)
		controller := exec.Command(installed, "sing", "--profile", "controlled-v3", "--focus", "controlled-v2", "--review-bundle", reviewBundle)
		var output, diagnostic strings.Builder
		controller.Stdout, controller.Stderr = &output, &diagnostic
		if err := controller.Start(); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- controller.Wait() }()
		reaped, clientFD, controllerFD := false, -1, -1
		controllerFD, err = unix.PidfdOpen(controller.Process.Pid, 0)
		if err != nil {
			t.Fatal(err)
		}
		var retainedClientStreams []int
		t.Cleanup(func() {
			if !reaped {
				_ = controller.Process.Kill()
				<-done
			}
			if controllerFD >= 0 {
				_ = unix.Close(controllerFD)
			}
			if err := os.WriteFile(filepath.Join(held, "release-all"), nil, 0600); err != nil {
				t.Errorf("release original held client: %v", err)
			}
			if clientFD >= 0 {
				ready, err := unix.Poll([]unix.PollFd{{Fd: int32(clientFD), Events: unix.POLLIN}}, 5000)
				if err != nil || ready == 0 {
					_ = unix.PidfdSendSignal(clientFD, unix.SIGKILL, nil, 0)
					ready, err = unix.Poll([]unix.PollFd{{Fd: int32(clientFD), Events: unix.POLLIN}}, 5000)
				}
				if err != nil || ready == 0 {
					t.Errorf("original held native client did not exit: %v", err)
				}
				_ = unix.Close(clientFD)
			}
			for _, fd := range retainedClientStreams {
				_ = unix.Close(fd)
			}
		})
		var heldStart []byte
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			heldStart, _ = os.ReadFile(filepath.Join(held, "events"))
			if len(strings.Fields(string(heldStart))) == 4 {
				break
			}
			time.Sleep(time.Millisecond)
		}
		fields := strings.Fields(string(heldStart))
		if len(fields) != 4 || fields[0] != "start" {
			t.Fatalf("real held-before-MCP cut absent: %q", heldStart)
		}
		clientPID, err := strconv.Atoi(fields[3])
		if err != nil {
			t.Fatal(err)
		}
		clientFD, err = unix.PidfdOpen(clientPID, 0)
		if err != nil {
			t.Fatal(err)
		}
		path := cleanupConsumerOnlyRun(t, filepath.Join(private, "storage"))
		configs, err := filepath.Glob(filepath.Join(path, "attempts", "attempt-*", "client-work", "chorus-mcp-config.json"))
		if err != nil || len(configs) != 1 {
			t.Fatalf("held native actual config missing: %v %v", configs, err)
		}
		configBytes, err := os.ReadFile(configs[0])
		if err != nil {
			t.Fatal(err)
		}
		var config struct {
			Servers map[string]struct {
				Command string   `json:"command"`
				Args    []string `json:"args"`
			} `json:"mcpServers"`
		}
		if err := json.Unmarshal(configBytes, &config); err != nil || len(config.Servers) != 1 {
			t.Fatalf("actual standard config: %s %v", configBytes, err)
		}
		var args []string
		for _, server := range config.Servers {
			if server.Command != installed {
				t.Fatalf("not actual caller product MCP: %s", server.Command)
			}
			args = server.Args
		}
		if len(args) != 5 || args[0] != "mcp-submit" {
			t.Fatalf("wrong actual MCP args: %q", args)
		}
		if marker, _ := inference.ReadStartedMarker(args[1], args[2]); marker {
			t.Fatal("held launch had already initialized MCP")
		}
		if _, err := inference.ReadRecord(args[1], args[2], args[3]); !errors.Is(err, inference.ErrRecordAbsent) {
			t.Fatalf("held launch already had submission: %v", err)
		}
		readProcStatus := func(pid int) (map[string]string, error) {
			raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
			if err != nil {
				return nil, err
			}
			values := map[string]string{}
			for _, line := range strings.Split(string(raw), "\n") {
				key, value, ok := strings.Cut(line, ":")
				if ok {
					values[key] = strings.TrimSpace(value)
				}
			}
			return values, nil
		}
		clientStatus, err := readProcStatus(clientPID)
		if err != nil {
			t.Fatal(err)
		}
		clientParent := strings.Fields(clientStatus["PPid"])
		if len(clientParent) != 1 {
			t.Fatalf("actual selected client lacks one PPid: %v", clientStatus)
		}
		helperPID, err := strconv.Atoi(clientParent[0])
		if err != nil || helperPID <= 0 {
			t.Fatalf("actual selected client has no live private helper parent: status=%v err=%v", clientStatus, err)
		}
		helperCmdline, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", helperPID))
		if err != nil {
			t.Fatal(err)
		}
		helperArgs := strings.Split(strings.TrimSuffix(string(helperCmdline), "\x00"), "\x00")
		if len(helperArgs) < 3 || helperArgs[1] != "--chorus-private-attempt-owner-probe" || helperArgs[2] != "helper" {
			t.Fatalf("client parent is not the private owner transport helper: %q", helperArgs)
		}
		helperStatus, err := readProcStatus(helperPID)
		if err != nil || helperStatus["PPid"] != strconv.Itoa(controller.Process.Pid) {
			t.Fatalf("private helper is not a child of the actual controller: status=%v err=%v", helperStatus, err)
		}
		helperFD, err := unix.PidfdOpen(helperPID, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer unix.Close(helperFD)
		clientStatus, err = readProcStatus(clientPID)
		if err != nil || clientStatus["PPid"] != strconv.Itoa(helperPID) {
			t.Fatalf("client/helper association changed before pidfd-bound helper loss: status=%v err=%v", clientStatus, err)
		}
		helperCmdline, err = os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", helperPID))
		helperArgs = strings.Split(strings.TrimSuffix(string(helperCmdline), "\x00"), "\x00")
		helperStatus, statusErr := readProcStatus(helperPID)
		if err != nil || len(helperArgs) < 3 || helperArgs[1] != "--chorus-private-attempt-owner-probe" || helperArgs[2] != "helper" || statusErr != nil || helperStatus["PPid"] != strconv.Itoa(controller.Process.Pid) {
			t.Fatalf("bound helper identity/parent changed before loss: cmdline=%q status=%v err=%v statusErr=%v", helperCmdline, helperStatus, err, statusErr)
		}
		if ready, err := unix.Poll([]unix.PollFd{{Fd: int32(clientFD), Events: unix.POLLIN}, {Fd: int32(helperFD), Events: unix.POLLIN}}, 0); err != nil || ready != 0 {
			t.Fatalf("bound client/helper was not live immediately before helper loss: ready=%d err=%v", ready, err)
		}
		for _, stream := range []string{"1", "2"} {
			fd, err := unix.Open(fmt.Sprintf("/proc/%d/fd/%s", clientPID, stream), unix.O_RDONLY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
			if err != nil {
				t.Fatalf("retain exact client's output reader %s: %v", stream, err)
			}
			retainedClientStreams = append(retainedClientStreams, fd)
		}
		// The held original retains both output writers. Native stream joins
		// cannot complete after helper loss while those writers remain open,
		// so no process-group stop is needed to preserve this publication cut.
		if err := unix.PidfdSendSignal(helperFD, unix.SIGKILL, nil, 0); err != nil {
			t.Fatal(err)
		}
		helperExited := false
		helperDeadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(helperDeadline) {
			ready, err := unix.Poll([]unix.PollFd{{Fd: int32(helperFD), Events: unix.POLLIN}}, 10)
			if err != nil {
				t.Fatal(err)
			}
			if ready > 0 {
				helperExited = true
				break
			}
		}
		if !helperExited {
			t.Fatal("bound private helper did not terminate after pidfd SIGKILL")
		}
		if ready, err := unix.Poll([]unix.PollFd{{Fd: int32(clientFD), Events: unix.POLLIN}}, 0); err != nil || ready != 0 {
			t.Fatalf("original selected client did not remain alive across helper loss: %v", err)
		}
		if err := unix.PidfdSendSignal(controllerFD, unix.SIGKILL, nil, 0); err != nil {
			t.Fatal(err)
		}
		death := <-done
		reaped = true
		if death == nil {
			t.Fatal("late-evidence original controller was not killed")
		}
		if ready, err := unix.Poll([]unix.PollFd{{Fd: int32(clientFD), Events: unix.POLLIN}}, 0); err != nil || ready != 0 {
			t.Fatalf("original client did not survive root loss: %v", err)
		}
		before := readRunState(t, path)
		beforeLog, err := ReadReducedRunLogV2(mustReader(t, path), path)
		if err != nil || beforeLog.FirstUnreadable != nil {
			t.Fatal(err)
		}
		first, firstErr := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path)
		firstState := readRunState(t, path)
		// Test oracle releases existing fixture custody only. It provides neither
		// a completion flag nor an extra argument/handle to ordinary recovery.
		cleanupConsumerWrite(t, filepath.Join(held, "release-all"), "", 0600)
		if ready, err := unix.Poll([]unix.PollFd{{Fd: int32(clientFD), Events: unix.POLLIN}}, 5000); err != nil || ready == 0 {
			t.Fatalf("original standard native client did not exit after real release: %v", err)
		}
		later, recordErr := inference.ReadRecord(args[1], args[2], args[3])
		marker, revision := inference.ReadStartedMarker(args[1], args[2])
		heldAfter, heldErr := os.ReadFile(filepath.Join(held, "events"))
		if recordErr != nil || !later.SelfVerified || !later.NonceOK || !later.SchemaDigestOK || later.AdmissionResult != inference.AdmissionAccepted || !marker || heldErr != nil || !strings.Contains(string(heldAfter), "finish "+fields[1]+" "+fields[2]+" "+fields[3]) {
			t.Fatalf("later original native evidence not established: record=%+v err=%v marker=%v events=%q %v", later, recordErr, marker, heldAfter, heldErr)
		}
		workBefore, workErr := os.ReadDir(filepath.Dir(configs[0]))
		if workErr != nil {
			t.Fatal(workErr)
		}
		second, secondErr := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path)
		after := readRunState(t, path)
		afterLog, err := ReadReducedRunLogV2(mustReader(t, path), path)
		if err != nil || afterLog.FirstUnreadable != nil {
			t.Fatal(err)
		}
		launches, err := os.ReadFile(starts)
		if err != nil {
			t.Fatal(err)
		}
		profile, err := os.ReadFile(profiles)
		if err != nil {
			t.Fatal(err)
		}
		catalogBytes, err := os.ReadFile(catalog)
		if err != nil {
			t.Fatal(err)
		}
		identity, err := inference.ObserveIdentity(fixture)
		if err != nil {
			t.Fatal(err)
		}
		build, err := debugbuildinfo.ReadFile(fixture)
		if err != nil {
			t.Fatal(err)
		}
		beforeCounts, afterCounts := cleanupConsumerCounts(beforeLog.Entries, "review"), cleanupConsumerCounts(afterLog.Entries, "review")
		workNames := []string{}
		for _, entry := range workBefore {
			workNames = append(workNames, entry.Name())
		}
		facts, err := json.Marshal(map[string]any{"scope": "actual standard finite-Go late native evidence/missing-facts experiment, NOT expected positive or original SDK qualification", "release": release, "controller_pid": controller.Process.Pid, "original_client_held_streams_preserve_publication_window": true, "controller_death": death.Error(), "private_helper_pid": helperPID, "private_helper_cmdline_authenticated": true, "private_helper_parent_controller": true, "private_helper_pidfd_killed_and_terminated_before_controller_death": helperExited, "original_client_pid": clientPID, "original_client_parent_helper_reauthenticated": true, "client_stream_readers_retained_for_cleanup": len(retainedClientStreams), "original_client_pidfd_exited_after_release": true, "finite_client_identity": identity, "actual_client_go_build_metadata": build, "client_wrapper": clientScript, "profile": string(profile), "catalog": string(catalogBytes), "actual_mcp_config": string(configBytes), "original_held_start": string(heldStart), "later_real_held_events": string(heldAfter), "later_real_submission": later, "later_real_started_marker": marker, "later_marker_protocol_revision": revision, "dead_controller_workdir_still_contains": workNames, "before_assignments": before.AssignmentExecution, "after_assignments": after.AssignmentExecution, "before_pending": before.PendingInteraction, "after_pending": after.PendingInteraction, "before_run": before.Run, "after_run": after.Run, "before_counts": beforeCounts, "after_counts": afterCounts, "actual_client_starts": string(launches), "first_reopen_error": fmt.Sprint(firstErr), "first_reopen_output": string(first), "later_reopen_error": fmt.Sprint(secondErr), "later_reopen_output": string(second)})
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("T004_LATER_FACTS %s", facts)
		firstExecution, _ := json.Marshal(firstState.AssignmentExecution)
		beforeExecution, _ := json.Marshal(before.AssignmentExecution)
		afterExecution, _ := json.Marshal(after.AssignmentExecution)
		beforeConfig, _ := json.Marshal(before.Configuration)
		afterConfig, _ := json.Marshal(after.Configuration)
		if firstErr == nil || secondErr == nil || !strings.Contains(string(first), "cleanup-capacity-unestablished") || !strings.Contains(string(second), "cleanup-capacity-unestablished") || len(strings.Fields(string(launches))) != 1 || beforeCounts["attempt_started"] != 1 || afterCounts["attempt_started"] != 1 || beforeCounts["attempt_artifacts_recorded"] != 0 || afterCounts["attempt_artifacts_recorded"] != 0 || string(beforeExecution) != string(firstExecution) || string(beforeExecution) != string(afterExecution) || string(beforeConfig) != string(afterConfig) || before.Run.Status != after.Run.Status || after.PendingInteraction != nil {
			t.Fatalf("later insufficient facts changed captured work or unearned authority: first=%s %v second=%s %v before=%v after=%v", first, firstErr, second, secondErr, beforeCounts, afterCounts)
		}
	})
	t.Run("publication-complete", func(t *testing.T) {
		private := t.TempDir()
		reviewBundle, profiles, catalog, held := parallelV3ProcessInputs(t, private, fixture, 1)
		cleanupConsumerWrite(t, filepath.Join(held, "release-all"), "", 0600)
		starts, wrapper := filepath.Join(private, "client-starts"), filepath.Join(private, "offline-fixture")
		script, err := os.ReadFile(wrapper)
		if err != nil {
			t.Fatal(err)
		}
		clientScript := strings.Replace(string(script), "#!/bin/sh\n", "#!/bin/sh\nprintf '%s\\n' \"$$\" >> "+strconv.Quote(starts)+"\n", 1)
		cleanupConsumerWrite(t, wrapper, clientScript, 0700)
		writeEnd, filled := cleanupReopenBlockedOutput(t)
		controller := exec.Command(installed, "sing", "--profile", "controlled-v3", "--focus", "controlled-v2", "--review-bundle", reviewBundle)
		var diagnostic strings.Builder
		controller.Stdout, controller.Stderr = writeEnd, &diagnostic
		if err := controller.Start(); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- controller.Wait() }()
		reaped, controllerFD := false, -1
		t.Cleanup(func() {
			if !reaped {
				_ = controller.Process.Kill()
				<-done
			}
			if controllerFD >= 0 {
				_ = unix.Close(controllerFD)
			}
		})
		controllerFD, err = unix.PidfdOpen(controller.Process.Pid, 0)
		if err != nil {
			t.Fatal(err)
		}
		var path string
		var before State
		var logged, lastSnapshot *AdmittedRunLogV2
		// This bounds test observation, not the captured client/caller lifetime.
		// Three real race-built client/server pairs include race-runtime exit waits.
		deadline := time.Now().Add(15 * time.Second)
		for time.Now().Before(deadline) {
			entries, readErr := os.ReadDir(filepath.Join(private, "storage"))
			if readErr == nil && len(entries) == 1 && entries[0].IsDir() {
				path = filepath.Join(private, "storage", entries[0].Name())
				reader, _, openErr := store.OpenReader(path)
				if openErr == nil {
					value, readErr := ReadReducedRunLogV2(reader, path)
					if readErr == nil && value.FirstUnreadable == nil {
						lastSnapshot = &value
						state := stateFromReducedRunLogV2(value.State)
						// The satisfied Review completes factually: the wave row stays
						// authorized and the completion reference binds at the
						// publication boundary (the presentation-era "complete"
						// wave marking retired with the approval basis).
						if state.Terminal != nil && state.ReviewControl.CompletedReviewRef != nil && state.ReviewControl.ApprovedReviewRecordRef == nil && len(state.AssignmentExecution.Waves) == 1 {
							before, logged = state, &value
							break
						}
					}
				}
			}
			time.Sleep(time.Millisecond)
		}
		if logged == nil {
			_ = controller.Process.Kill()
			death := <-done
			reaped = true
			t.Logf("T004_PUBLICATION_SETUP_FAILURE death=%v stderr=%q last_actual_projection=%+v", death, diagnostic.String(), lastSnapshot)
			t.Fatal("actual durable completion publication not reached with backpressured result consumer")
		}
		// This is a published physical boundary only because current T003's
		// real resource gate dominates this existing wave completion, not because
		// selected semantics, launcher exit or path absence proves quiescence.
		processes := []inferenceProcessRecordV2{}
		for _, attempt := range roleAttempts(t, path) {
			if attempt.ProcessObservationRef == nil {
				t.Fatal("published completion lacks its actual process evidence")
			}
			process, err := readJSON[inferenceProcessRecordV2](mustReader(t, path), *attempt.ProcessObservationRef)
			if err != nil || process.Process == nil || !process.Process.Started || process.Process.ExitCode == nil || *process.Process.ExitCode != 0 {
				t.Fatalf("actual finite native process did not complete: %#v %v", process, err)
			}
			processes = append(processes, process)
		}
		if len(processes) != 3 {
			t.Fatalf("positive C1 cell did not execute all three original members: %d", len(processes))
		}
		if ready, err := unix.Poll([]unix.PollFd{{Fd: int32(controllerFD), Events: unix.POLLIN}}, 0); err != nil || ready != 0 {
			t.Fatalf("actual controller not live at postpublication cut: %v", err)
		}
		if err := controller.Process.Kill(); err != nil {
			t.Fatal(err)
		}
		death := <-done
		reaped = true
		if death == nil {
			t.Fatal("postpublication controller was not actually killed")
		}
		deathPrefix, err := ReadReducedRunLogV2(mustReader(t, path), path)
		if err != nil || deathPrefix.FirstUnreadable != nil {
			t.Fatalf("post-kill durable prefix unreadable: %v %v", err, deathPrefix.FirstUnreadable)
		}
		liveCounts, liveEntries := cleanupConsumerCounts(logged.Entries, "review"), len(logged.Entries)
		if len(deathPrefix.Entries) < liveEntries || !reflect.DeepEqual(logged.Entries, deathPrefix.Entries[:liveEntries]) {
			t.Fatal("actual killed prefix lost or changed the observed live prefix")
		}
		deathState := stateFromReducedRunLogV2(deathPrefix.State)
		if before.Run.Status != deathState.Run.Status || !reflect.DeepEqual(before.Configuration, deathState.Configuration) || !reflect.DeepEqual(before.PendingInteraction, deathState.PendingInteraction) || !reflect.DeepEqual(before.AssignmentExecution, deathState.AssignmentExecution) {
			t.Fatal("controller changed selected authority between observed completion and death")
		}
		// The live poll can precede the controller\'s final report publications.
		// Compare reopening with the actual durable cut after kill AND reap,
		// retaining the exact same-work counts/authority/start oracle below.
		before, logged = deathState, &deathPrefix
		t.Logf("T005_DEATH_PREFIX live_counts=%v death_counts=%v live_entries=%d death_entries=%d", liveCounts, cleanupConsumerCounts(logged.Entries, "review"), liveEntries, len(logged.Entries))
		beforeCounts := cleanupConsumerCounts(logged.Entries, "review")
		beforeConfig, _ := json.Marshal(before.Configuration)
		beforePending, _ := json.Marshal(before.PendingInteraction)
		beforeAssignments, _ := json.Marshal(before.AssignmentExecution)
		beforeStarts, err := os.ReadFile(starts)
		if err != nil {
			t.Fatal(err)
		}
		reopened, runErr := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path)
		after := readRunState(t, path)
		loggedAfter, err := ReadReducedRunLogV2(mustReader(t, path), path)
		if err != nil || loggedAfter.FirstUnreadable != nil {
			t.Fatal(err)
		}
		afterCounts := cleanupConsumerCounts(loggedAfter.Entries, "review")
		afterStarts, err := os.ReadFile(starts)
		if err != nil {
			t.Fatal(err)
		}
		afterConfig, _ := json.Marshal(after.Configuration)
		afterPending, _ := json.Marshal(after.PendingInteraction)
		afterAssignments, _ := json.Marshal(after.AssignmentExecution)
		identities, buildFacts := map[string]inference.ObservedIdentity{}, map[string]any{}
		for name, file := range map[string]string{"controller": installed, "finite_client": fixture, "client_wrapper": wrapper} {
			identity, err := inference.ObserveIdentity(file)
			if err != nil {
				t.Fatal(err)
			}
			identities[name] = identity
			if name != "client_wrapper" {
				info, err := debugbuildinfo.ReadFile(file)
				if err != nil {
					t.Fatal(err)
				}
				buildFacts[name] = info
			}
		}
		profile, err := os.ReadFile(profiles)
		if err != nil {
			t.Fatal(err)
		}
		catalogBytes, err := os.ReadFile(catalog)
		if err != nil {
			t.Fatal(err)
		}
		facts, err := json.Marshal(map[string]any{
			"scope":            "actual post-existing-completion-publication positive only; not earlier cut or later-evidence qualification",
			"live_poll_counts": liveCounts, "live_poll_entries": liveEntries, "actual_death_prefix_entries": len(logged.Entries),
			"release": release, "identities": identities, "actual_go_build_metadata": buildFacts,
			"controller_pid": controller.Process.Pid, "controller_death": death.Error(), "test_stdout_backpressure_bytes": filled,
			"run_path": path, "client_wrapper": clientScript, "profile": string(profile), "catalog": string(catalogBytes),
			"actual_process_evidence": processes, "before_counts": beforeCounts, "after_counts": afterCounts,
			"before_pending": before.PendingInteraction, "after_pending": after.PendingInteraction,
			"actual_client_starts_before": string(beforeStarts), "actual_client_starts_after": string(afterStarts),
			"before_assignments": before.AssignmentExecution, "after_assignments": after.AssignmentExecution,
			"reopened_error": fmt.Sprint(runErr), "reopened_output": string(reopened),
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("T004_PUBLICATION_FACTS %s", facts)
		if runErr != nil || string(beforeConfig) != string(afterConfig) || string(beforePending) != string(afterPending) || string(beforeAssignments) != string(afterAssignments) || string(beforeStarts) != string(afterStarts) || fmt.Sprint(beforeCounts) != fmt.Sprint(afterCounts) {
			t.Fatalf("actual postpublication same-work continuation changed authority/state/starts: before=%v after=%v output=%s err=%v", beforeCounts, afterCounts, reopened, runErr)
		}
	})
}

func bytesReplaceCleanupServer(data []byte, server string) []byte {
	return []byte(strings.ReplaceAll(string(data), "command: \"{server_binary}\"", "command: "+strconv.Quote(server)))
}

func cleanupReopenBlockedOutput(t *testing.T) (*os.File, int) {
	t.Helper()
	readEnd, writeEnd, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = writeEnd.Close(); _ = readEnd.Close() })
	fd, filled := int(writeEnd.Fd()), 0
	if err := unix.SetNonblock(fd, true); err != nil {
		t.Fatal(err)
	}
	for {
		n, err := unix.Write(fd, make([]byte, 4096))
		if n > 0 {
			filled += n
		}
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if errors.Is(err, unix.EAGAIN) {
			break
		}
		if err != nil || n == 0 {
			t.Fatalf("fill test-only result consumer: %d %v", n, err)
		}
	}
	if err := unix.SetNonblock(fd, false); err != nil {
		t.Fatal(err)
	}
	return writeEnd, filled
}

func cleanupReopenWaitProjection(t *testing.T, storageRoot string, predicate func(State, AdmittedRunLogV2) bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	var last *AdmittedRunLogV2
	for time.Now().Before(deadline) {
		entries, err := os.ReadDir(storageRoot)
		if err == nil && len(entries) == 1 && entries[0].IsDir() {
			path := filepath.Join(storageRoot, entries[0].Name())
			reader, _, openErr := store.OpenReader(path)
			if openErr == nil {
				value, readErr := ReadReducedRunLogV2(reader, path)
				if readErr == nil && value.FirstUnreadable == nil {
					last = &value
					if predicate(stateFromReducedRunLogV2(value.State), value) {
						return
					}
				}
			}
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("actual native cut projection not reached: %+v", last)
}
