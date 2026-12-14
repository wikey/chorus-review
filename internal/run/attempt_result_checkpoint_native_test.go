//go:build linux

package run

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/store"
	"golang.org/x/sys/unix"
)

// The fault selects a real post-runner/pre-log window. Pidfds, event files and
// permission changes are private test observations, never continuation inputs.
func TestAttemptResultCheckpointControllerDeath(t *testing.T) {
	private := t.TempDir()
	events := filepath.Join(private, "events")
	t.Setenv("CHORUS_FIXTURE_CONCURRENCY_DIR", private)
	t.Setenv("CHORUS_FIXTURE_CONCURRENCY_TASK_PREFIX", "framing-counsel-")
	t.Setenv("CHORUS_FIXTURE_CONCURRENCY_DELAY_MS", "1000")
	noop := func(*testing.T, string, string, string, State, semanticQuestionBriefV1) {}
	after := func(t *testing.T, root, installed, path string, prior State, _ semanticQuestionBriefV1) {
		reader := mustReader(t, path)
		readLog := func() AdmittedRunLogV2 {
			t.Helper()
			log, err := ReadReducedRunLogV2(reader, path)
			if err != nil || log.FirstUnreadable != nil {
				t.Fatalf("native admitted log: %v %v", err, log.FirstUnreadable)
			}
			return log
		}
		logPath := filepath.Join(path, store.RunLogV2Name)
		config, _ := json.Marshal(prior.Configuration)
		var workParent string
		t.Cleanup(func() {
			_ = os.Chmod(logPath, 0600)
			if workParent != "" {
				_ = os.Chmod(workParent, 0700)
			}
		})
		type blockedController struct {
			command *exec.Cmd
			stderr  *bytes.Buffer
			joined  bool
		}
		startBlocked := func() (*blockedController, int) {
			t.Helper()
			output, filled := cleanupReopenBlockedOutput(t)
			c := &blockedController{command: exec.Command(installed, "sing", "--run", path), stderr: &bytes.Buffer{}}
			c.command.Stdout, c.command.Stderr = output, c.stderr
			c.command.WaitDelay = 10 * time.Second
			if err := c.command.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if !c.joined {
					_ = c.command.Process.Kill()
					_ = c.command.Wait()
					c.joined = true
				}
			})
			return c, filled
		}
		killJoin := func(c *blockedController) string {
			t.Helper()
			if err := c.command.Process.Kill(); err != nil {
				t.Fatal(err)
			}
			err := c.command.Wait()
			c.joined = true
			if err == nil || c.command.ProcessState == nil {
				t.Fatal("controller was not killed and reaped")
			}
			return err.Error()
		}
		// One-invocation boundary semantics: the answers Cue already ran the
		// Counsel wave, so the controller-death fault is produced by holding
		// the replay. Cut the legal log just before Counsel's first recorded
		// entry and reset the private start-event observation; the blocked
		// reopen re-dispatches the wave and its first client enters the
		// private cut delay again.
		cutOptionsBeforeStep(t, path, "framing_counsel")
		if e := os.WriteFile(events, nil, 0600); e != nil {
			t.Fatal(e)
		}
		first, filled := startBlocked()
		deadline := time.Now().Add(5 * time.Second)
		var firstTask string
		for time.Now().Before(deadline) {
			raw, _ := os.ReadFile(events)
			for _, line := range strings.Split(string(raw), "\n") {
				fields := strings.Fields(line)
				if len(fields) == 3 && fields[0] == "start" {
					firstTask = fields[1]
				}
			}
			if firstTask != "" {
				break
			}
			time.Sleep(time.Millisecond)
		}
		if firstTask == "" {
			t.Fatal("actual first Counsel client did not enter its private cut delay")
		}
		childrenOf := func(pid int) map[int]bool {
			t.Helper()
			tasks, err := os.ReadDir(fmt.Sprintf("/proc/%d/task", pid))
			if err != nil {
				t.Fatal(err)
			}
			children := map[int]bool{}
			for _, task := range tasks {
				raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/task/%s/children", pid, task.Name()))
				if err != nil && !errors.Is(err, os.ErrNotExist) {
					t.Fatal(err)
				}
				for _, field := range strings.Fields(string(raw)) {
					child, err := strconv.Atoi(field)
					if err != nil {
						t.Fatal(err)
					}
					children[child] = true
				}
			}
			return children
		}
		custodians := childrenOf(first.command.Process.Pid)
		if len(custodians) != 1 {
			t.Fatalf("native C1 controller lacks exactly one per-attempt custodian: %v", custodians)
		}
		custodianPID := 0
		for pid := range custodians {
			custodianPID = pid
		}
		clients := childrenOf(custodianPID)
		if len(clients) != 1 {
			t.Fatalf("native C1 custodian lacks exactly one actual selected client: %v", clients)
		}
		clientPID := 0
		for pid := range clients {
			clientPID = pid
		}
		custodianFD, err := unix.PidfdOpen(custodianPID, 0)
		if err != nil {
			t.Fatal(err)
		}
		clientFD, err := unix.PidfdOpen(clientPID, 0)
		if err != nil {
			_ = unix.Close(custodianFD)
			t.Fatal(err)
		}
		t.Cleanup(func() {
			for _, fd := range []int{custodianFD, clientFD} {
				poll := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
				if _, err := unix.Poll(poll, 0); err == nil && poll[0].Revents&unix.POLLIN == 0 {
					_ = unix.PidfdSendSignal(fd, unix.SIGKILL, nil, 0)
				}
				_ = unix.Close(fd)
			}
		})
		clientBinary, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", clientPID))
		if err != nil {
			t.Fatal(err)
		}
		identity, err := inference.ObserveIdentity(clientBinary)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(logPath, 0400); err != nil {
			t.Fatal(err)
		}
		var checkpoint attemptResultCheckpoint
		var prefix AdmittedRunLogV2
		cleanupReopenWaitProjection(t, filepath.Dir(path), func(_ State, log AdmittedRunLogV2) bool {
			pending := restoredCleanupAtAdmission(log.Entries)
			if len(pending) != 1 || pending[0].step != "framing_counsel" {
				return false
			}
			p := pending[0]
			binding := attemptResultBinding{p.startSHA256, p.sequence, p.attempt, p.step, p.target, p.request, p.assignment, p.wave}
			value, ok := readAttemptResultCheckpoint(reader, binding)
			if ok {
				checkpoint, prefix = value, log
			}
			return ok
		})
		process, err := readJSON[inferenceProcessRecordV2](reader, checkpoint.Process)
		if err != nil || process.Process == nil || !process.Process.Started || process.Process.ExitCode == nil || *process.Process.ExitCode != 0 || !process.Evidence.Marker || process.Evidence.Submission.AdmissionResult != "accepted" || !process.Evidence.Cleanup.Clean {
			t.Fatalf("actual finite process did not complete its ordinary result: %+v %v", process, err)
		}
		registeredIdentity, err := inference.ObserveIdentity(process.Evidence.Identity.RegisteredPath)
		if err != nil || process.Evidence.Identity.Kind != "external" || process.Evidence.Identity.ResolvedPath != registeredIdentity.Realpath || process.Evidence.Identity.ExecutableSHA256 != registeredIdentity.ExecutableSHA256 {
			t.Fatalf("registered client identity differs from pre-launch evidence: observed=%+v source=%+v err=%v", registeredIdentity, process.Evidence.Identity, err)
		}
		poll := []unix.PollFd{{Fd: int32(clientFD), Events: unix.POLLIN}}
		if _, err := unix.Poll(poll, 0); err != nil || poll[0].Revents&unix.POLLIN == 0 {
			t.Fatal("result checkpoint preceded actual selected-client exit")
		}
		custodianPoll := []unix.PollFd{{Fd: int32(custodianFD), Events: unix.POLLIN}}
		if _, err := unix.Poll(custodianPoll, 0); err != nil || custodianPoll[0].Revents&unix.POLLIN == 0 {
			t.Fatal("result checkpoint preceded per-attempt custodian termination")
		}
		firstCounts := cleanupConsumerCounts(prefix.Entries, "framing_counsel")
		if firstCounts["attempt_started"] != 1 || firstCounts["attempt_finished"] != 0 || firstCounts["attempt_artifacts_recorded"] != 0 || firstCounts["wave_settled"] != 0 {
			t.Fatalf("terminal window already published the Counsel result: %v", firstCounts)
		}
		firstDeath := killJoin(first)
		if err := os.Chmod(logPath, 0600); err != nil {
			t.Fatal(err)
		}
		countOriginal := func() int {
			raw, _ := os.ReadFile(events)
			count := 0
			for _, line := range strings.Split(string(raw), "\n") {
				fields := strings.Fields(line)
				if len(fields) == 3 && fields[0] == "start" && fields[1] == firstTask {
					count++
				}
			}
			return count
		}
		refuse := func() string {
			t.Helper()
			before := readRunState(t, path)
			beforeCounts := cleanupConsumerCounts(readLog().Entries, "framing_counsel")
			out, err := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path)
			current := readRunState(t, path)
			afterCounts := cleanupConsumerCounts(readLog().Entries, "framing_counsel")
			beforePending, _ := json.Marshal(before.PendingInteraction)
			afterPending, _ := json.Marshal(current.PendingInteraction)
			currentConfig, _ := json.Marshal(current.Configuration)
			if err == nil || !strings.Contains(string(out), errCleanupCapacityUnestablished.Error()) || before.Run.Status != current.Run.Status || !bytes.Equal(beforePending, afterPending) || !bytes.Equal(config, currentConfig) || beforeCounts["attempt_started"] != afterCounts["attempt_started"] || beforeCounts["wave_settled"] != afterCounts["wave_settled"] || beforeCounts["interaction_requested"] != afterCounts["interaction_requested"] || countOriginal() != 1 {
				t.Fatalf("missing observation changed work or failed to refuse: %s %v", out, err)
			}
			return string(out)
		}
		checkpointPath, _ := attemptResultCheckpointPath(reader, checkpoint.Dispatch)
		withheld := checkpointPath + ".withheld"
		if err := os.Rename(checkpointPath, withheld); err != nil {
			t.Fatal(err)
		}
		missingResultOutput := refuse()
		if err := os.Rename(withheld, checkpointPath); err != nil {
			t.Fatal(err)
		}
		workParent = filepath.Join(reader.AttemptRoot(), "attempt-"+checkpoint.Nonce)
		work := filepath.Join(workParent, "client-work")
		installDirectoryFault := func() {
			t.Helper()
			if err := os.Mkdir(work, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(workParent, 0500); err != nil {
				t.Fatal(err)
			}
		}
		installDirectoryFault()
		firstDirectoryOutput := refuse()
		if err := os.Chmod(workParent, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(logPath, 0400); err != nil {
			t.Fatal(err)
		}
		repeated, _ := startBlocked()
		deadline = time.Now().Add(5 * time.Second)
		removed := false
		for time.Now().Before(deadline) {
			if _, err := os.Stat(work); errors.Is(err, os.ErrNotExist) {
				removed = true
				break
			}
			time.Sleep(time.Millisecond)
		}
		if !removed {
			t.Fatal("fresh native writer did not actually reobserve directory cleanup")
		}
		repeatDeath := killJoin(repeated)
		if err := os.Chmod(logPath, 0600); err != nil {
			t.Fatal(err)
		}
		installDirectoryFault()
		repeatedDirectoryOutput := refuse()
		if err := os.Chmod(workParent, 0700); err != nil {
			t.Fatal(err)
		}
		out, err := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path)
		resumed := readRunState(t, path)
		if err != nil || resumed.PendingInteraction == nil || countOriginal() != 1 {
			t.Fatalf("ordinary reopen did not recover original captured Counsel work: %s %v", out, err)
		}
		admitted := readLog()
		recovery := admitted.State.Interactions[resumed.PendingInteraction.InteractionRef].Recovery
		if recovery == nil || len(recovery.Failures) != 1 {
			t.Fatalf("captured interrupted member/never-started peers were lost: %+v", recovery)
		}
		retry := writeStructuredCue(t, root, "native-result-retry.yaml", resumed.PendingInteraction.InteractionRef, map[string]any{"response_schema": "chorus-review.assignment-recovery-response.v1", "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": recovery.Failures[0].Assignment, "action": "retry_same_target"}}})
		retryOutput, retryErr := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", retry)
		settled := readRunState(t, path)
		if retryErr != nil || stepByRef(&settled, "framing_portfolio") == nil || settled.PendingInteraction == nil {
			t.Fatalf("native recovered retry did not preserve peers and reach portfolio: %s %v", retryOutput, retryErr)
		}
		currentConfig, _ := json.Marshal(settled.Configuration)
		if !bytes.Equal(config, currentConfig) {
			t.Fatal("native result recovery changed captured configuration")
		}
		var startEntry store.RunLogEntryV2
		for _, entry := range prefix.Entries {
			if entry.Sequence == checkpoint.Dispatch.Sequence {
				startEntry = entry
			}
		}
		var plan ParallelCallPlanV1
		for _, input := range prefix.State.Steps["framing_counsel"].Inputs {
			if input.ArtifactType == ParallelCallPlanArtifactV1 {
				var planErr error
				plan, planErr = readJSON[ParallelCallPlanV1](reader, input.Content)
				if planErr != nil {
					t.Fatal(planErr)
				}
			}
		}
		if plan.ConfiguredMaxParallelCalls != 1 || len(plan.Batches) == 0 {
			t.Fatalf("native witness lost its original captured C1 plan: %+v", plan)
		}
		clientBuild, err := exec.Command("go", "version", "-m", "-json", clientBinary).Output()
		if err != nil {
			t.Fatal(err)
		}
		controllerBuild, err := exec.Command("go", "version", "-m", "-json", installed).Output()
		if err != nil {
			t.Fatal(err)
		}
		facts, err := json.Marshal(map[string]any{
			"first_controller_pid": first.command.Process.Pid, "first_controller_killed_and_reaped": firstDeath,
			"repeat_controller_pid": repeated.command.Process.Pid, "repeat_controller_killed_and_reaped": repeatDeath,
			"per_attempt_custodian_pid": custodianPID, "custodian_pidfd_exited_before_checkpoint": true,
			"actual_client_pid": clientPID, "actual_client_pidfd_exited_before_checkpoint": true, "actual_client_identity_from_live_exe": identity,
			"registered_selected_client_identity": registeredIdentity,
			"captured_selected_target_ref":        checkpoint.Dispatch.Target,
			"captured_start_entry":                startEntry, "start_only_counsel_counts": firstCounts, "checkpoint": checkpoint, "ordinary_process": process,
			"captured_configuration": prior.Configuration, "captured_plan": plan, "actual_client_build": json.RawMessage(clientBuild), "actual_controller_build": json.RawMessage(controllerBuild),
			"actual_mcp_config":      string(process.Evidence.RenderedMCPConfig),
			"missing_result_refusal": missingResultOutput, "directory_fault_refusal": firstDirectoryOutput,
			"repeat_directory_fault_refusal": repeatedDirectoryOutput, "ordinary_positive_reopen": string(out), "retry": string(retryOutput),
			"original_task": firstTask, "original_task_actual_starts_after_operator_retry": countOriginal(), "original_task_actual_starts_before_operator_retry": 1, "actual_events": string(mustReadCheckpointEvents(t, events)),
			"initial_stderr": first.stderr.String(), "repeat_stderr": repeated.stderr.String(), "backpressured_bytes": filled,
			"scope": "real C1 finite-Go terminal-window controller death; source checkpoint and fresh directory operations, not test handles or deleted suffix; no claim for death before runner completion",
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("T004_ATTEMPT_RESULT_FACTS %s", facts)
	}
	exerciseCompositionLegacyCutoverWithCapacity(t, 4, false, false, "", 1, noop, after)
}
