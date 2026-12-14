//go:build linux

package run

import (
	"bytes"
	"context"
	debugbuildinfo "debug/buildinfo"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/buildinfo"
	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/store"
	"golang.org/x/sys/unix"
)

// These cuts extend the candidate's C1 witness. Private barriers and pidfds
// control the experiment and are never inputs to product continuation.
func TestCleanupControllerDeathCapacityMatrix(t *testing.T) {
	root, source := t.TempDir(), productTestPath(t, ".")
	head := exec.Command("git", "rev-parse", "HEAD")
	head.Dir = source
	raw, err := head.Output()
	if err != nil {
		t.Fatal(err)
	}
	release := buildinfo.Identity{Version: "v0.0.0-spec049-capacity-matrix", Commit: strings.TrimSpace(string(raw)), OperatingSystem: "linux", Architecture: "amd64"}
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
			t.Fatalf("build actual capacity fixture: %s %v", output, err)
		}
	}
	installed := stageParallelProcessBundle(t, root, source, binary, release)
	for _, capacity := range []int{0, 1, 2, 4} {
		t.Run(fmt.Sprintf("capacity-%d", capacity), func(t *testing.T) {
			for _, cut := range []string{"launch-unknown", "accepted-result-unknown", "publication-complete", "partial-batch-unknown", "deadline-unknown"} {
				if capacity == 1 && cut != "deadline-unknown" {
					continue // The original native witness owns C1's other cuts.
				}
				t.Run(cut, func(t *testing.T) {
					private := t.TempDir()
					reviewBundle, profiles, catalog, held := parallelV3ProcessInputs(t, private, fixture, capacity)
					partial := cut == "partial-batch-unknown"
					deadlineCut := cut == "deadline-unknown"
					launchCut := cut == "launch-unknown" || partial || deadlineCut
					if partial || deadlineCut {
						data, err := os.ReadFile(catalog)
						if err != nil {
							t.Fatal(err)
						}
						if partial {
							data = []byte(strings.ReplaceAll(string(data), "same_prefix_follower_offset_ms: 0", "same_prefix_follower_offset_ms: 5000"))
						}
						if deadlineCut {
							data = []byte(strings.ReplaceAll(string(data), "timeout_ms: 60000", "timeout_ms: 1000"))
						}
						cleanupConsumerWrite(t, catalog, string(data), 0600)
					}
					cleanupConsumerWrite(t, filepath.Join(held, "release-all"), "", 0600)
					firstBatch := 3
					if capacity > 0 && capacity < firstBatch {
						firstBatch = capacity
					}
					work := filepath.Join(private, "owned-work")
					var worker *exec.Cmd
					if cut != "publication-complete" {
						cleanupConsumerWrite(t, filepath.Join(work, "enabled"), "", 0600)
						worker = startCleanupConsumerWork(t, work)
					}
					serverPIDs, serverRelease := filepath.Join(private, "server-pids"), filepath.Join(private, "server-release")
					server := ""
					if launchCut || cut == "accepted-result-unknown" {
						server = cleanupConsumerServer(t, private, installed, work)
						data, err := os.ReadFile(server)
						if err != nil {
							t.Fatal(err)
						}
						script := strings.Replace(string(data), "set -eu\n", "set -eu\nprintf '%s\\n' \"$$\" >> "+strconv.Quote(serverPIDs)+"\n", 1)
						if cut != "accepted-result-unknown" {
							script = strings.Replace(script, "fi\nexec ", "fi\nwhile [ ! -f "+strconv.Quote(serverRelease)+" ]; do sleep 0.005; done\nexec ", 1)
						}
						// A deadline can leave this deliberately uncharacterized shell
						// outside product custody. Its test hold ends with its task root,
						// even if teardown removes the release file before it polls.
						script = strings.ReplaceAll(script, "; do sleep 0.005; done", "; do [ -d "+strconv.Quote(private)+" ] || exit 98; sleep 0.005; done")
						cleanupConsumerWrite(t, server, script, 0700)
						data, err = os.ReadFile(catalog)
						if err != nil {
							t.Fatal(err)
						}
						cleanupConsumerWrite(t, catalog, string(bytesReplaceCleanupServer(data, server)), 0600)
					}
					starts, wrapper := filepath.Join(private, "client-starts"), filepath.Join(private, "offline-fixture")
					script, err := os.ReadFile(wrapper)
					if err != nil {
						t.Fatal(err)
					}
					header := "#!/bin/sh\nprintf '%s\\n' \"$$\" >> " + strconv.Quote(starts) + "\n"
					// Let the original first batch enter before one member can report
					// Unknown. The product cannot observe this test-only barrier.
					if !partial {
						header += "while [ \"$(wc -l < " + strconv.Quote(starts) + ")\" -lt " + strconv.Itoa(firstBatch) + " ]; do sleep 0.005; done\n"
					}
					clientScript := strings.Replace(string(script), "#!/bin/sh\n", header, 1)
					cleanupConsumerWrite(t, wrapper, clientScript, 0700)
					blocked, filled := cleanupReopenBlockedOutput(t)
					controller := exec.Command(installed, "sing", "--profile", "controlled-v3", "--focus", "controlled-v2", "--review-bundle", reviewBundle)
					controller.Stdout = blocked
					var diagnostic strings.Builder
					controller.Stderr = &diagnostic
					if err := controller.Start(); err != nil {
						t.Fatal(err)
					}
					done := make(chan error, 1)
					go func() { done <- controller.Wait() }()
					reaped := false
					var oracleFDs []int
					t.Cleanup(func() {
						if !reaped {
							_ = controller.Process.Kill()
							<-done
						}
						if err := os.WriteFile(serverRelease, nil, 0600); err != nil {
							t.Errorf("release private server hold: %v", err)
						}
						for _, fd := range oracleFDs {
							ready, err := unix.Poll([]unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}, 5000)
							if err != nil || ready == 0 {
								_ = unix.PidfdSendSignal(fd, unix.SIGKILL, nil, 0)
								ready, err = unix.Poll([]unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}, 5000)
							}
							if err != nil || ready == 0 {
								t.Errorf("exact native matrix process did not exit: %v", err)
							}
							_ = unix.Close(fd)
						}
					})
					retainLive := func(pid int) int {
						t.Helper()
						fd, err := unix.PidfdOpen(pid, 0)
						if err != nil {
							t.Fatal(err)
						}
						oracleFDs = append(oracleFDs, fd)
						if ready, err := unix.Poll([]unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}, 0); err != nil || ready != 0 {
							t.Fatalf("native matrix process not live at cut: pid=%d err=%v", pid, err)
						}
						return fd
					}
					controllerFD := retainLive(controller.Process.Pid)
					cleanupReopenWaitProjection(t, filepath.Join(private, "storage"), func(state State, logged AdmittedRunLogV2) bool {
						counts := cleanupConsumerCounts(logged.Entries, "review")
						if cut == "publication-complete" {
							return state.Terminal != nil && state.ReviewControl.CompletedReviewRef != nil && state.ReviewControl.ApprovedReviewRecordRef == nil && len(state.AssignmentExecution.Waves) == 1 && counts["attempt_artifacts_recorded"] == 3
						}
						if counts["attempt_started"] != firstBatch {
							return false
						}
						if deadlineCut {
							return counts["attempt_artifacts_recorded"] == firstBatch
						}
						if cut == "accepted-result-unknown" {
							return counts["attempt_artifacts_recorded"] == firstBatch && len(restoredCleanupAtAdmission(logged.Entries)) == firstBatch
						}
						data, _ := os.ReadFile(serverPIDs)
						wanted := firstBatch
						if partial {
							wanted = 1
						}
						return len(strings.Fields(string(data))) == wanted
					})
					path := cleanupConsumerOnlyRun(t, filepath.Join(private, "storage"))
					before := readRunState(t, path)
					logged, err := ReadReducedRunLogV2(mustReader(t, path), path)
					if err != nil || logged.FirstUnreadable != nil {
						t.Fatalf("native matrix cut unreadable: %v", err)
					}
					var plan ParallelCallPlanV1
					for _, input := range before.Steps[0].Inputs {
						if input.ArtifactType == ParallelCallPlanArtifactV1 {
							plan, err = readJSON[ParallelCallPlanV1](mustReader(t, path), input.Content)
							if err != nil {
								t.Fatal(err)
							}
						}
					}
					if plan.ConfiguredMaxParallelCalls != capacity || len(plan.Batches) == 0 || len(plan.Batches[0].Calls) != firstBatch || capacity == 2 && (len(plan.Batches) != 2 || len(plan.Batches[1].Calls) != 1) {
						t.Fatalf("captured original batches differ: %+v", plan)
					}
					beforeCounts := cleanupConsumerCounts(logged.Entries, "review")
					beforeStarts, err := os.ReadFile(starts)
					if err != nil {
						t.Fatal(err)
					}
					wantedStarts := firstBatch
					if cut == "publication-complete" {
						wantedStarts = 3
					}
					wantedLoggedStarts := wantedStarts
					if partial {
						wantedStarts = 1
						if plan.Batches[0].Calls[1].FollowerOffsetMS != 5000 {
							t.Fatal("partial cut lacks captured follower delay")
						}
					}
					if len(strings.Fields(string(beforeStarts))) != wantedStarts || beforeCounts["attempt_started"] != wantedLoggedStarts || beforeCounts["call_authorized"] != 3 {
						t.Fatalf("wrong actual original batch starts: %q counts=%v", beforeStarts, beforeCounts)
					}
					if launchCut && !deadlineCut {
						for _, file := range []string{starts, serverPIDs} {
							data, err := os.ReadFile(file)
							if err != nil {
								t.Fatal(err)
							}
							for _, value := range strings.Fields(string(data)) {
								pid, err := strconv.Atoi(value)
								if err != nil {
									t.Fatal(err)
								}
								retainLive(pid)
							}
						}
					}
					oracleServers, _ := os.ReadFile(serverPIDs)
					actualConfigs := map[string]string{}
					configs, err := filepath.Glob(filepath.Join(path, "attempts", "attempt-*", "client-work", "chorus-mcp-config.json"))
					if err != nil {
						t.Fatal(err)
					}
					for _, file := range configs {
						data, err := os.ReadFile(file)
						if err != nil {
							t.Fatal(err)
						}
						actualConfigs[file] = string(data)
					}
					if worker != nil {
						assertCleanupConsumerWorkLive(t, worker, work)
					}
					if ready, err := unix.Poll([]unix.PollFd{{Fd: int32(controllerFD), Events: unix.POLLIN}}, 0); err != nil || ready != 0 {
						t.Fatalf("controller exited before native matrix kill: %v", err)
					}
					if err := controller.Process.Kill(); err != nil {
						t.Fatal(err)
					}
					death := <-done
					reaped = true
					if death == nil {
						t.Fatal("native matrix controller was not killed")
					}
					beforeConfig, _ := json.Marshal(before.Configuration)
					beforePending, _ := json.Marshal(before.PendingInteraction)
					beforeAssignments, _ := json.Marshal(before.AssignmentExecution)
					reopenCtx, stopReopen := context.WithTimeout(context.Background(), 5*time.Second)
					out, runErr := parallelFixtureCLI(reopenCtx, installed, "sing", "--run", path)
					stopReopen()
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
					processes := []inferenceProcessRecordV2{}
					for _, attempt := range roleAttempts(t, path) {
						if attempt.ProcessObservationRef != nil {
							process, err := readJSON[inferenceProcessRecordV2](mustReader(t, path), *attempt.ProcessObservationRef)
							if err != nil {
								t.Fatal(err)
							}
							processes = append(processes, process)
						}
					}
					if deadlineCut {
						timedOut := false
						for _, process := range processes {
							timedOut = timedOut || process.Process != nil && process.Process.Started && process.Process.TimeLimitExceeded
						}
						if !timedOut {
							t.Fatal("native deadline cut lacks actual configured execution-timeout evidence")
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
					identities := map[string]inference.ObservedIdentity{}
					buildFacts := map[string]any{}
					for name, file := range map[string]string{"controller": installed, "finite_client": fixture, "client_wrapper": wrapper} {
						identities[name], err = inference.ObserveIdentity(file)
						if err != nil {
							t.Fatal(err)
						}
						if name != "client_wrapper" {
							buildFacts[name], err = debugbuildinfo.ReadFile(file)
							if err != nil {
								t.Fatal(err)
							}
						}
					}
					serverScript := []byte{}
					if server != "" {
						serverScript, err = os.ReadFile(server)
						if err != nil {
							t.Fatal(err)
						}
						identities["server_wrapper"], err = inference.ObserveIdentity(server)
						if err != nil {
							t.Fatal(err)
						}
					}
					workerPID := 0
					if worker != nil {
						assertCleanupConsumerWorkLive(t, worker, work)
						workerPID = worker.Process.Pid
					}
					facts, err := json.Marshal(map[string]any{
						"scope":    "actual native capacity/cut matrix; publication positive is post-existing-completion only; private oracle is not product authority",
						"capacity": capacity, "cut": cut, "release": release, "identities": identities, "actual_go_build_metadata": buildFacts, "captured_plan": plan,
						"server_wrapper": string(serverScript), "oracle_server_pids_at_cut": string(oracleServers), "actual_mcp_configs_at_cut": actualConfigs,
						"profile": string(profile), "catalog": string(catalogBytes), "client_wrapper": clientScript,
						"controller_pid": controller.Process.Pid, "controller_death": death.Error(), "surviving_owned_work_pid": workerPID,
						"surviving_owned_work_WNOWAIT_live": worker != nil, "test_stdout_backpressure_bytes": filled,
						"before_counts": beforeCounts, "after_counts": afterCounts, "before_run": before.Run, "after_run": after.Run,
						"before_pending": before.PendingInteraction, "after_pending": after.PendingInteraction,
						"before_assignments": before.AssignmentExecution, "after_assignments": after.AssignmentExecution,
						"actual_client_starts_before": string(beforeStarts), "actual_client_starts_after": string(afterStarts), "actual_process_evidence": processes,
						"reopened_output": string(out), "reopened_error": fmt.Sprint(runErr),
					})
					if err != nil {
						t.Fatal(err)
					}
					t.Logf("T004_CAPACITY_FACTS %s", facts)
					if string(beforeConfig) != string(afterConfig) || string(beforePending) != string(afterPending) || before.Run.Status != after.Run.Status || string(beforeStarts) != string(afterStarts) || fmt.Sprint(beforeCounts) != fmt.Sprint(afterCounts) {
						t.Fatalf("native matrix changed captured work/status/pending/counts/starts: before=%v after=%v output=%s", beforeCounts, afterCounts, out)
					}
					if cut == "publication-complete" {
						if runErr != nil || string(beforeAssignments) != string(afterAssignments) || len(processes) != 3 {
							t.Fatalf("postpublication continuation lost actual completed original work: %s %v", out, runErr)
						}
						return
					}
					if runErr == nil || after.PendingInteraction != nil || afterCounts["wave_settled"] != 0 || !(strings.Contains(string(out), "cleanup-capacity-unestablished") || strings.Contains(string(out), "parallel_dispatch_incomplete")) {
						t.Fatalf("native unknown did not refuse new effects: %s %v", out, runErr)
					}
					resultLine, _, _ := bytes.Cut(out, []byte{'\n'})
					var failed SingResult
					if err := json.Unmarshal(resultLine, &failed); err != nil || failed.SchemaVersion != "chorus-review.command-result.v2" || failed.Command != "sing" || failed.Outcome != "failed" || failed.FailureCode == nil || *failed.FailureCode != "sing_failed" || failed.Run == nil || *failed.Run != path || failed.Log == nil || *failed.Log != filepath.Join(path, store.RunLogV2Name) || failed.Status == nil || *failed.Status != before.Run.Status || failed.PendingInteraction != nil || failed.Report != nil {
						t.Fatalf("native cleanup refusal lost or invented its persisted failure projection: %+v err=%v output=%s", failed, err, out)
					}
					for _, wave := range after.AssignmentExecution.Waves {
						if wave.Status == "complete" {
							t.Fatal("native unknown allowed Complete wave")
						}
					}
					for _, selected := range before.AssignmentExecution.Assignments {
						if selected.Status != "selected" {
							continue
						}
						found := false
						for _, current := range after.AssignmentExecution.Assignments {
							if current.AssignmentRef == selected.AssignmentRef {
								a, _ := json.Marshal(selected)
								b, _ := json.Marshal(current)
								found = string(a) == string(b)
							}
						}
						if !found {
							t.Fatal("native unknown lost selected peer")
						}
					}
				})
			}
		})
	}
}
