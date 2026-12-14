//go:build linux

package run

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/buildinfo"
	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
	"golang.org/x/sys/unix"
)

// Mutation controls use unreferenced private blobs and check source joins only.
// They neither alter the admitted log nor establish physical completion.
func checkRestoredBuiltinResultIdentities(t *testing.T, reader *store.Store, entries []store.RunLogEntryV2) {
	t.Helper()
	pending := restoredCleanupAtAdmission(entries)
	if len(pending) != 1 {
		t.Fatalf("native prefix does not have one original obligation: %#v", pending)
	}
	base := pending[0]
	envelope, err := readJSON[request.ExecutorRequestV8](reader, base.request)
	if err != nil {
		t.Fatal(err)
	}
	process, err := readJSON[inferenceProcessRecordV2](reader, base.resultProcess)
	if err != nil {
		t.Fatal(err)
	}
	if nonce, ok := restoredBuiltinResult(reader, base); !ok || nonce != process.Nonce {
		t.Fatal("actual captured builtin result did not bind its nonce")
	}
	cases := []struct {
		name    string
		request func(*request.ExecutorRequestV8)
		process func(*inferenceProcessRecordV2)
	}{
		{name: "external wiring", request: func(r *request.ExecutorRequestV8) { r.Target.WiringKind = inference.WiringMCPStdio }},
		{name: "missing fixture closure", request: func(r *request.ExecutorRequestV8) { r.FixtureExecutionBinding = nil }},
		{name: "foreign behavior", request: func(r *request.ExecutorRequestV8) {
			b := *r.FixtureExecutionBinding
			b.BehaviorIdentity = "other"
			r.FixtureExecutionBinding = &b
		}},
		{name: "foreign target", request: func(r *request.ExecutorRequestV8) { r.Target.TargetRef = "other" }},
		{name: "foreign request schema", request: func(r *request.ExecutorRequestV8) { r.RequestSchema = "other" }},
		{name: "foreign process schema", process: func(r *inferenceProcessRecordV2) { r.Schema = "other" }},
		{name: "invalid nonce", process: func(r *inferenceProcessRecordV2) { r.Nonce = "../../foreign" }},
		{name: "uppercase nonce", process: func(r *inferenceProcessRecordV2) { r.Nonce = "ABCDEF" + r.Nonce[6:] }},
		{name: "external process", process: func(r *inferenceProcessRecordV2) { r.Process = &inference.ProcessResultV2{} }},
		{name: "external identity", process: func(r *inferenceProcessRecordV2) { r.Evidence.Identity.Kind = "external" }},
		{name: "foreign client", process: func(r *inferenceProcessRecordV2) { r.Evidence.Profile.ClientRef = "other" }},
		{name: "foreign profile", process: func(r *inferenceProcessRecordV2) { r.Evidence.Profile.RegistrationSHA256 = "other" }},
		{name: "contradictory cleanup", process: func(r *inferenceProcessRecordV2) { r.Evidence.Cleanup.Clean = true }},
	}
	put := func(value any) store.ContentRef {
		t.Helper()
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		ref, err := reader.PutBlob(data)
		if err != nil {
			t.Fatal(err)
		}
		return ref
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			obligation := base
			if tc.request != nil {
				changed := envelope
				tc.request(&changed)
				obligation.request = put(changed)
			}
			if tc.process != nil {
				changed := process
				tc.process(&changed)
				obligation.resultProcess = put(changed)
			}
			if _, ok := restoredBuiltinResult(reader, obligation); ok {
				t.Fatal("foreign source/result join was accepted")
			}
		})
	}
	started := base
	started.resultProcess = store.ContentRef{}
	if _, ok := restoredBuiltinResult(reader, started); ok {
		t.Fatal("unreferenced process blobs covered a started-only prefix")
	}
}

// The observer owns only private filesystem faults and the unreaped CLI child.
// Neither its directory search nor process handle is available to continuation.
func TestRestoredBuiltinDirectoryRecoveryNative(t *testing.T) {
	root := t.TempDir()
	source := productTestPath(t, ".")
	head := exec.Command("git", "rev-parse", "HEAD")
	head.Dir = source
	raw, err := head.Output()
	if err != nil {
		t.Fatal(err)
	}
	release := buildinfo.Identity{Version: "v0.0.0-spec049-builtin-directory", Commit: strings.TrimSpace(string(raw)), OperatingSystem: "linux", Architecture: "amd64"}
	buildCtx, stopBuild := context.WithTimeout(context.Background(), 180*time.Second)
	defer stopBuild()
	binary := filepath.Join(root, "candidate")
	build := exec.CommandContext(buildCtx, "go", "build", "-mod=readonly", "-p=1", "-buildvcs=false", "-trimpath", "-ldflags", fmt.Sprintf("-X github.com/wikey/chorus-review/internal/buildinfo.version=%s -X github.com/wikey/chorus-review/internal/buildinfo.commit=%s", release.Version, release.Commit), "-o", binary, "./cmd/chorus-review")
	build.Dir = source
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build actual builtin CLI: %s %v", out, err)
	}
	installed := stageParallelProcessBundle(t, root, source, binary, release)
	private := t.TempDir()
	bundle, _, _, _ := parallelProcessInputsSource(t, private, "/forbidden/external-client", true)
	input := filepath.Join(private, "input")
	cleanupConsumerWrite(t, filepath.Join(input, "spec.md"), "# Fixture feature\n\n## User Scenarios & Testing\n\n### User Story 1 - Review fixture configuration (Priority: P1)\n\nAs a contributor I want deterministic review evidence so that I can verify the fixture.\n", 0600)
	cleanupConsumerWrite(t, filepath.Join(input, "plan.md"), "# Fixture plan\n\nImplement the bounded fixture correction.\n", 0600)
	cleanupConsumerWrite(t, filepath.Join(input, "constitution.md"), "# Fixture Constitution\n\n## Core Principles\n\n### I. Deterministic Evidence\n\nFixture evidence remains deterministic.\n", 0600)
	cleanupConsumerWrite(t, bundle, fmt.Sprintf("review_bundle_version: 1\nsource_base_dir: %s\nsources:\n  - {source_ref: spec, artifact_role: spec, file: spec.md}\n  - {source_ref: plan, artifact_role: plan, file: plan.md}\n  - {source_ref: constitution, artifact_role: constitution, file: constitution.md}\ngoal_contract: {type: speckit, source_ref: spec}\nproject_guidance: {type: speckit, source_ref: constitution}\n", filepath.ToSlash(input)), 0600)
	storageRoot := filepath.Join(private, "storage")
	if err := os.MkdirAll(storageRoot, 0700); err != nil {
		t.Fatal(err)
	}
	blocked, filled := cleanupReopenBlockedOutput(t)
	command := exec.Command(installed, "sing", "--profile", "aria-fixture", "--focus", "design-review-fixture", "--review-bundle", bundle, "--catalog", "fixture")
	command.Stdout = blocked
	var stderr bytes.Buffer
	command.Stderr = &stderr
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	type faultResult struct {
		path string
		err  error
	}
	observed := make(chan faultResult, 1)
	observerDone := make(chan struct{})
	observeCtx, stopObserver := context.WithCancel(context.Background())
	go func() {
		defer close(observerDone)
		deadline := time.Now().Add(5 * time.Second)
		seen := map[string]bool{}
		for time.Now().Before(deadline) && observeCtx.Err() == nil {
			found := ""
			runs, _ := os.ReadDir(storageRoot)
			for _, run := range runs {
				attemptRoot := filepath.Join(storageRoot, run.Name(), "attempts")
				attempts, _ := os.ReadDir(attemptRoot)
				for _, attempt := range attempts {
					if !attempt.IsDir() || !strings.HasPrefix(attempt.Name(), "attempt-") || len(attempt.Name()) != len("attempt-")+32 {
						continue
					}
					path := filepath.Join(attemptRoot, attempt.Name())
					seen[path] = true
					_, workErr := os.Stat(filepath.Join(path, "client-work"))
					_, markerErr := os.Stat(filepath.Join(path, "evidence", "server-started.json"))
					if workErr == nil || errors.Is(markerErr, os.ErrNotExist) {
						found = path
						break
					}
				}
			}
			if found == "" {
				continue
			}
			if err := command.Process.Signal(syscall.SIGSTOP); err != nil {
				observed <- faultResult{err: err}
				return
			}
			stopped := false
			for time.Now().Before(deadline) {
				var info unix.Siginfo
				if err := unix.Waitid(unix.P_PID, command.Process.Pid, &info, unix.WSTOPPED|unix.WNOWAIT|unix.WNOHANG, nil); err != nil {
					observed <- faultResult{err: err}
					return
				}
				if info.Signo != 0 {
					stopped = true
					break
				}
				time.Sleep(time.Millisecond)
			}
			if !stopped {
				observed <- faultResult{err: errors.New("owned CLI did not stop within observation window")}
				return
			}
			_, workErr := os.Stat(filepath.Join(found, "client-work"))
			_, markerErr := os.Stat(filepath.Join(found, "evidence", "server-started.json"))
			if errors.Is(workErr, os.ErrNotExist) && markerErr == nil {
				observed <- faultResult{err: errors.New("owned CLI stopped after original workdir cleanup; no fault inserted")}
				return
			}
			// Preparation still creates its exclusive parent and writes its own
			// schema. Existing children allow a real parent-removal fault later.
			for _, child := range []string{"evidence", "client-work"} {
				if err := os.MkdirAll(filepath.Join(found, child), 0700); err != nil {
					observed <- faultResult{path: found, err: err}
					return
				}
			}
			if err := os.Chmod(found, 0500); err != nil {
				observed <- faultResult{path: found, err: err}
				return
			}
			observed <- faultResult{path: found, err: command.Process.Signal(syscall.SIGCONT)}
			return
		}
		observed <- faultResult{err: fmt.Errorf("native builtin preparation window was not observed; seen attempt directories=%v", seen)}
	}()
	joined := false
	faultDir := ""
	defer func() {
		stopObserver()
		<-observerDone
		if faultDir != "" {
			_ = os.Chmod(faultDir, 0700)
		}
		if !joined {
			_ = command.Process.Signal(syscall.SIGCONT)
			_ = command.Process.Kill()
			_ = command.Wait()
		}
	}()
	fault := <-observed
	stopObserver()
	faultDir = fault.path
	if fault.err != nil {
		_ = command.Process.Signal(syscall.SIGCONT)
		_ = command.Process.Kill()
		_ = command.Wait()
		joined = true
		t.Fatalf("native permission fault: %v stderr=%s", fault.err, stderr.String())
	}
	var processRef store.ContentRef
	var before State
	cleanupReopenWaitProjection(t, storageRoot, func(state State, admitted AdmittedRunLogV2) bool {
		for _, entry := range admitted.Entries {
			if entry.Kind != "attempt_artifacts_recorded" {
				continue
			}
			encoded, _ := json.Marshal(entry.Facts["artifacts"])
			var artifacts []ArtifactRef
			if json.Unmarshal(encoded, &artifacts) != nil {
				continue
			}
			for _, artifact := range artifacts {
				if artifact.ArtifactType != InferenceProcessArtifactV2 {
					continue
				}
				path := cleanupConsumerOnlyRun(t, storageRoot)
				reader, _, err := store.OpenReader(path)
				if err != nil {
					continue
				}
				// Stop the still-owned controller at the observed publication before
				// inspecting more blobs can allow the later assignment tail to race by.
				if err := command.Process.Signal(syscall.SIGSTOP); err != nil {
					t.Fatal(err)
				}
				stopped := false
				stopDeadline := time.Now().Add(5 * time.Second)
				for time.Now().Before(stopDeadline) {
					var info unix.Siginfo
					if err := unix.Waitid(unix.P_PID, command.Process.Pid, &info, unix.WSTOPPED|unix.WNOWAIT|unix.WNOHANG, nil); err != nil {
						t.Fatal(err)
					}
					if info.Signo != 0 {
						stopped = true
						break
					}
					time.Sleep(time.Millisecond)
				}
				if !stopped {
					t.Fatal("owned controller did not stop at recorded result publication")
				}
				process, err := readJSON[inferenceProcessRecordV2](reader, artifact.Content)
				if err == nil && process.Nonce == strings.TrimPrefix(filepath.Base(faultDir), "attempt-") && process.Evidence.Identity.Kind == inference.FixtureProcessKindV2 && process.Evidence.Outcome == inference.OutcomeAccepted && process.Evidence.Marker && process.Evidence.Submission.RecordState == inference.RecordValid && !process.Evidence.Cleanup.Clean && !process.Evidence.Cleanup.RemovalSucceeded && !process.Evidence.Cleanup.DirectoryAbsent {
					before, processRef = state, artifact.Content
					return true
				}
				if err := command.Process.Signal(syscall.SIGCONT); err != nil {
					t.Fatal(err)
				}
			}
		}
		return false
	})
	path := cleanupConsumerOnlyRun(t, storageRoot)
	if err := command.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	waitErr := command.Wait()
	joined = true
	waitStatus, ok := command.ProcessState.Sys().(syscall.WaitStatus)
	if waitErr == nil || !ok || !waitStatus.Signaled() || waitStatus.Signal() != syscall.SIGKILL {
		t.Fatalf("native controller was not killed and reaped: %v", waitErr)
	}
	if before.PendingInteraction != nil || before.Run.Status != "running" || processRef.BlobRef == "" {
		t.Fatalf("directory fault did not retain unfinished selected work: %+v", before.Run)
	}
	reader := mustReader(t, path)
	process, err := readJSON[inferenceProcessRecordV2](reader, processRef)
	if err != nil || filepath.Join(reader.AttemptRoot(), "attempt-"+process.Nonce) != faultDir {
		t.Fatalf("actual directory was not bound by admitted nonce: %s %#v %v", faultDir, process, err)
	}
	original, err := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
	if err != nil {
		t.Fatal(err)
	}
	actualCut, cutErr := ReadReducedRunLogV2(reader, path)
	if cutErr != nil || actualCut.FirstUnreadable != nil {
		t.Fatalf("actual builtin death prefix unreadable: %v %v", cutErr, actualCut.FirstUnreadable)
	}
	bindings := []map[string]any{}
	for _, pending := range restoredCleanupAtAdmission(actualCut.Entries) {
		nonce, applicable := restoredBuiltinResult(reader, pending)
		bindings = append(bindings, map[string]any{"attempt": pending.attempt, "sequence": pending.sequence, "step": pending.step, "target": pending.target, "process": pending.resultProcess, "diagnostic": pending.resultDiagnostic, "native_nonce": nonce, "native_applicable": applicable})
	}
	mode := func(file string) string {
		info, err := os.Stat(file)
		if err != nil {
			return err.Error()
		}
		return info.Mode().String()
	}
	cutFacts, _ := json.Marshal(map[string]any{"entries": actualCut.Entries, "counts": cleanupConsumerCounts(actualCut.Entries, "review"), "bindings": bindings, "fault_dir": faultDir, "fault_mode": mode(faultDir), "work_mode": mode(filepath.Join(faultDir, "client-work")), "selected_process": processRef, "selected_nonce": process.Nonce})
	t.Logf("T005_BUILTIN_DEATH_PREFIX %s", cutFacts)
	t.Run("protocol-result-before-assignment-preflight", func(t *testing.T) {
		// Construct only an in-memory protocol prefix. This neither rewrites
		// the actual death cut nor qualifies an unobserved physical boundary.
		for index, entry := range actualCut.Entries {
			if entry.Kind != "attempt_artifacts_recorded" {
				continue
			}
			prefix := actualCut.Entries[:index+1]
			pending := restoredCleanupAtAdmission(prefix)
			if len(pending) != 1 || pending[0].resultProcess != processRef {
				continue
			}
			reduced, err := ReduceRunLog(prefix)
			if err != nil {
				t.Fatal(err)
			}
			nonce, applicable := restoredBuiltinResult(reader, pending[0])
			if !applicable || nonce != process.Nonce {
				t.Fatal("protocol result lost the original native source binding")
			}
			projected := stateFromReducedRunLogV2(reduced)
			t.Logf("T005_BUILTIN_PROTOCOL_PREFIX sequence=%d assignments=%+v", entry.Sequence, projected.AssignmentExecution.Assignments)
			tail, changed, err := projectRecordedReviewResultTail(reader, projected, &reduced)
			if err != nil || !changed {
				t.Fatalf("captured prefix does not determine its missing result tail: %v %v", changed, err)
			}
			// A later actual row is an expected-effect oracle only, never an
			// input to the prefix projection or a source of recovery authority.
			actual := actualCut.State.AssignmentExecution
			if len(actual.Assignments) == 1 && len(actual.Assignments[0].AttemptRefs) > 0 && !reflect.DeepEqual(tail.Assignments, actual.Assignments) {
				t.Fatal("prefix-only result tail differs from the actual producer's later row")
			}
			if err := validateCapturedParallelism(reader, projected, &reduced); err != nil {
				t.Fatalf("recorded result was mistaken for replay eligibility before cleanup/result-tail handling: %v", err)
			}
			if now, _ := os.ReadFile(filepath.Join(path, store.RunLogV2Name)); !bytes.Equal(now, original) {
				t.Fatal("in-memory protocol projection changed the actual death prefix")
			}
			return
		}
		t.Fatal("actual admitted process capture missing from protocol probe")
	})
	out, err := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path)
	afterCut, afterCutErr := ReadReducedRunLogV2(reader, path)
	t.Logf("T005_BUILTIN_REOPEN_DIAGNOSTIC error=%v counts=%v read_error=%v fault_mode=%s work_mode=%s", err, cleanupConsumerCounts(afterCut.Entries, "review"), afterCutErr, mode(faultDir), mode(filepath.Join(faultDir, "client-work")))
	if err == nil || !bytes.Contains(out, []byte("cleanup-capacity-unestablished")) {
		t.Fatalf("unclean original directory was not refused: %s %v", out, err)
	}
	if now, _ := os.ReadFile(filepath.Join(path, store.RunLogV2Name)); !bytes.Equal(now, original) {
		t.Fatal("unknown builtin changed admitted log before actual cleanup")
	}
	if err := os.Chmod(faultDir, 0700); err != nil {
		t.Fatal(err)
	}
	admission, err := ReadReducedRunLogV2(reader, path)
	if err != nil || admission.FirstUnreadable != nil {
		t.Fatal(err)
	}
	checkRestoredBuiltinResultIdentities(t, reader, admission.Entries)
	processBytes, err := json.Marshal(process)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("literal native process evidence: %s", processBytes)
	if _, err := (Service{}).Continue(context.Background(), path); !errors.Is(err, errCleanupCapacityUnestablished) {
		t.Fatalf("generic direct caller inherited native-only source proof: %v", err)
	}
	bounded, stopBounded := context.WithTimeout(context.Background(), 5*time.Second)
	defer stopBounded()
	if _, err := (Service{}).ContinueNativeCLI(bounded, path); !errors.Is(err, errCleanupCapacityUnestablished) {
		t.Fatalf("bounded caller substituted a continuation deadline: %v", err)
	}
	if _, err := os.Stat(filepath.Join(faultDir, "client-work")); err != nil {
		t.Fatalf("generic/bounded caller performed directory cleanup: %v", err)
	}
	if now, _ := os.ReadFile(filepath.Join(path, store.RunLogV2Name)); !bytes.Equal(now, original) {
		t.Fatal("generic/bounded caller changed admitted evidence")
	}
	binding, err := readJSON[BundleBindingV1](reader, before.Configuration.BundleBinding.Content)
	if err != nil {
		t.Fatal(err)
	}
	heldBundle := binding.PhysicalRoot + ".held-by-validation-test"
	if err := os.Rename(binding.PhysicalRoot, heldBundle); err != nil {
		t.Fatal(err)
	}
	bundleHeld := true
	defer func() {
		if bundleHeld {
			_ = os.Rename(heldBundle, binding.PhysicalRoot)
		}
	}()
	_, custodyErr := (Service{}).ContinueNativeCLI(context.Background(), path)
	if err := os.Rename(heldBundle, binding.PhysicalRoot); err != nil {
		t.Fatal(err)
	}
	bundleHeld = false
	if custodyErr == nil || !strings.Contains(custodyErr.Error(), "bundle_relocated") {
		t.Fatalf("actual missing bundle custody was not refused: %v", custodyErr)
	}
	if _, err := (Service{}).cueAnswer(context.Background(), path, []byte(`{"cue_schema":"chorus-review.cue-response.v2","interaction_ref":"unadvertised","response":{}}`)); err == nil {
		t.Fatal("invalid cue was admitted")
	}
	if _, err := os.Stat(filepath.Join(faultDir, "client-work")); err != nil {
		t.Fatalf("custody/cue refusal performed directory cleanup: %v", err)
	}
	if now, _ := os.ReadFile(filepath.Join(path, store.RunLogV2Name)); !bytes.Equal(now, original) {
		t.Fatal("custody/cue refusal changed admitted evidence")
	}
	t.Logf("native builtin directory facts: controller=%d reaped=true nonce=%s process_ref=%s old_directory_present=true actual_parent_permission_restored=true filled_output=%d", command.Process.Pid, process.Nonce, processRef.BlobRef, filled)
	// Readable, unwritable blob directories force a real publication failure
	// after cleanup. The next writer must observe physical closure again.
	modes := map[string]os.FileMode{}
	restoreModes := func() {
		for dir, mode := range modes {
			if err := os.Chmod(dir, mode); err != nil {
				t.Errorf("restore private blob directory %s: %v", dir, err)
			}
		}
	}
	defer restoreModes()
	if err := filepath.WalkDir(filepath.Join(path, "blobs", "sha256"), func(dir string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.IsDir() {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		modes[dir] = info.Mode().Perm()
		return os.Chmod(dir, 0500)
	}); err != nil {
		t.Fatal(err)
	}
	recovery := exec.Command(installed, "sing", "--run", path)
	recovery.Stdout = blocked
	var recoveryStderr bytes.Buffer
	recovery.Stderr = &recoveryStderr
	if err := recovery.Start(); err != nil {
		t.Fatal(err)
	}
	recoveryJoined := false
	defer func() {
		if !recoveryJoined {
			_ = recovery.Process.Kill()
			_ = recovery.Wait()
		}
	}()
	cleanupReopenWaitProjection(t, storageRoot, func(_ State, admitted AdmittedRunLogV2) bool {
		if _, err := os.Stat(filepath.Join(faultDir, "client-work")); !errors.Is(err, os.ErrNotExist) {
			return false
		}
		for _, entry := range admitted.Entries {
			if _, complete := cleanupClosureWave(entry); complete {
				return false
			}
		}
		return true
	})
	if err := recovery.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	recoveryWait := recovery.Wait()
	recoveryJoined = true
	recoveryStatus, ok := recovery.ProcessState.Sys().(syscall.WaitStatus)
	if recoveryWait == nil || !ok || !recoveryStatus.Signaled() || recoveryStatus.Signal() != syscall.SIGKILL {
		t.Fatalf("post-cleanup controller was not killed and reaped: %v", recoveryWait)
	}
	restoreModes()
	modes = nil
	interrupted, err := ReadReducedRunLogV2(mustReader(t, path), path)
	if err != nil || interrupted.FirstUnreadable != nil || len(restoredCleanupAtAdmission(interrupted.Entries)) != 1 {
		t.Fatalf("physical observation became a durable cleanup lifecycle: %v", err)
	}
	t.Logf("native repeat-cut facts: controller=%d reaped=true old_workdir_absent=true complete_wave_absent=true original_obligation_retained=true stderr=%s", recovery.Process.Pid, recoveryStderr.String())
	out, err = parallelFixtureCLI(context.Background(), installed, "sing", "--run", path)
	if err != nil {
		t.Fatalf("actual builtin joined result still lacks later directory recovery: %s %v", out, err)
	}
	after := readRunState(t, path)
	if after.PendingInteraction == nil || after.Run.Status != "awaiting_input" || after.Configuration.Resolution != before.Configuration.Resolution {
		t.Fatalf("actual builtin continuation did not present its original Review: %+v", after.Run)
	}
	if _, err := os.Stat(filepath.Join(faultDir, "client-work")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("actual old directory cleanup not observed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(faultDir, "evidence", "generation-schema.json")); err != nil {
		t.Fatalf("later cleanup removed retained evidence: %v", err)
	}
	if now, _ := os.ReadFile(filepath.Join(path, store.RunLogV2Name)); !bytes.HasPrefix(now, original) {
		t.Fatal("native cleanup rewrote captured semantic evidence")
	}
	admitted, err := ReadReducedRunLogV2(mustReader(t, path), path)
	if err != nil || admitted.FirstUnreadable != nil {
		t.Fatal(err)
	}
	starts := 0
	for _, entry := range admitted.Entries {
		if entry.Kind == "attempt_started" {
			starts++
		}
	}
	if starts != 1 {
		t.Fatalf("builtin recorded result relaunched: %d starts", starts)
	}
}
