//go:build linux

package run

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/buildinfo"
	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/store"
	"golang.org/x/sys/unix"
)

// These are ordinary offline CLI exercises, not provider qualification. The
// configured server requests separately test-owned work before execing the real
// MCP handler. Immediate child joins cannot establish that configured graph.
func TestInitialReviewCleanupConsumers(t *testing.T) {
	root := t.TempDir()
	source := productTestPath(t, ".")
	head := exec.Command("git", "rev-parse", "HEAD")
	head.Dir = source
	raw, err := head.Output()
	if err != nil {
		t.Fatal(err)
	}
	release := buildinfo.Identity{Version: "v0.0.0-spec049-cleanup-consumers", Commit: strings.TrimSpace(string(raw)), OperatingSystem: "linux", Architecture: "amd64"}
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
			t.Fatalf("build cleanup consumer fixture: %s %v", output, err)
		}
	}
	installed := stageParallelProcessBundle(t, root, source, binary, release)
	for _, cell := range []struct {
		name   string
		limit  int
		single bool
	}{{"unbounded-delayed-start", 0, false}, {"next-batch", 1, false}, {"spare-slot-delayed-start", 2, false}, {"final-role", 1, true}} {
		t.Run(cell.name, func(t *testing.T) {
			private := t.TempDir()
			reviewBundle, profiles, catalog, held := parallelV3ProcessInputs(t, private, fixture, cell.limit)
			cleanupConsumerWrite(t, filepath.Join(held, "release-all"), "", 0600)
			if cell.single {
				data, err := os.ReadFile(profiles)
				if err != nil {
					t.Fatal(err)
				}
				data = bytes.Replace(data, []byte("        - {role_id: product_manager, instruction: Inspect product scope., ordered_inference_targets: [product-manager-primary]}\n        - {role_id: documentation_writer, instruction: Inspect documentation., ordered_inference_targets: [documentation-writer-primary]}\n"), nil, 1)
				data = bytes.Replace(data, []byte("required_roles: [systems_architect, product_manager, documentation_writer]\n      min_successful_roles: 3"), []byte("required_roles: [systems_architect]\n      min_successful_roles: 1"), 1)
				cleanupConsumerWrite(t, profiles, string(data), 0600)
			}
			work := filepath.Join(private, "owned-work")
			server := cleanupConsumerServer(t, private, installed, work)
			cleanupConsumerWrite(t, filepath.Join(work, "enabled"), "", 0600)
			worker := startCleanupConsumerWork(t, work)
			data, err := os.ReadFile(catalog)
			if err != nil {
				t.Fatal(err)
			}
			data = bytes.ReplaceAll(data, []byte("command: \"{server_binary}\""), []byte("command: "+strconv.Quote(server)))
			data = bytes.ReplaceAll(data, []byte("same_prefix_follower_offset_ms: 0"), []byte("same_prefix_follower_offset_ms: 2000"))
			cleanupConsumerWrite(t, catalog, string(data), 0600)
			starts := filepath.Join(private, "client-starts")
			wrapper := filepath.Join(private, "offline-fixture")
			script, err := os.ReadFile(wrapper)
			if err != nil {
				t.Fatal(err)
			}
			cleanupConsumerWrite(t, wrapper, strings.Replace(string(script), "#!/bin/sh\n", "#!/bin/sh\nprintf '%s\\n' \"$$\" >> "+strconv.Quote(starts)+"\n", 1), 0700)
			output, runErr := parallelFixtureCLI(context.Background(), installed, "sing", "--profile", "controlled-v3", "--focus", "controlled-v2", "--review-bundle", reviewBundle)
			path := cleanupConsumerOnlyRun(t, filepath.Join(private, "storage"))
			state := readRunState(t, path)
			selected := 0
			for _, row := range state.AssignmentExecution.Assignments {
				if row.Status == "selected" {
					selected++
				}
			}
			if selected == 0 {
				t.Fatalf("unknown cleanup suppressed the actual accepted Review result: %s %v", output, runErr)
			}
			assertCleanupConsumerWorkLive(t, worker, work)
			assertCleanupConsumerUnsettled(t, path, "review")
			if runErr == nil {
				t.Fatalf("initial Review advanced after unknown cleanup: %s", output)
			}
			launches, err := os.ReadFile(starts)
			if err != nil {
				t.Fatal(err)
			}
			if count := len(strings.Fields(string(launches))); count != 1 {
				t.Fatalf("unknown cleanup allowed later/delayed actual starts: %d", count)
			}
		})
	}
}

// An uncharacterized configured command remains unknown even when the local
// client joins. A missing server marker does not prove that graph never ran.
func TestInitialReviewUncharacterizedFailureRefusesFallback(t *testing.T) {
	root := t.TempDir()
	helper := buildFixture(t)
	selection := fallbackSelection(t, root, helper, "wiring", 1)
	primary := &selection.Roles[0].Targets[0]
	primary.Client.SubmissionWiring["mcp_config"].(map[string]any)["mcpServers"].(map[string]any)["chorus"].(map[string]any)["command"] = "/nonexistent/opaque-server"
	var digestErr error
	primary.ClientProfileSHA256, digestErr = inference.ProfileDigest(primary.Client)
	if digestErr != nil {
		t.Fatal(digestErr)
	}
	selection.Target = *primary
	count := filepath.Join(root, "successor-count")
	selection.Roles[0].Targets[1] = fixtureTargetV3(t, "secondary", "fixture-v1", helper, []string{"CHORUS_FIXTURE_COUNT_FILE=" + count}, 15000)
	storageRoot := filepath.Join(root, "storage")
	_, err := (Service{}).Sing(context.Background(), newCurrentReviewFixture(t, storageRoot, selection).Input)
	if !errors.Is(err, errCleanupCapacityUnestablished) {
		t.Fatalf("unsupported executable did not retain physical refusal: %v", err)
	}
	path := cleanupConsumerOnlyRun(t, storageRoot)
	attempts := roleAttempts(t, path)
	if len(attempts) != 1 || attempts[0].PreInferenceFailure != "wiring_failure" || attempts[0].ProcessObservationRef == nil {
		t.Fatalf("refusal lost the original wiring-failure attempt or launched its successor: %#v", attempts)
	}
	record, err := readJSON[inferenceProcessRecordV2](mustReader(t, path), *attempts[0].ProcessObservationRef)
	if err != nil || record.Evidence.Outcome != "wiring_failure" || record.Evidence.Marker || record.Process == nil || !record.Process.Started {
		t.Fatalf("unsupported actual execution evidence changed: %#v %v", record, err)
	}
	if _, err := os.Stat(count); !os.IsNotExist(err) {
		t.Fatalf("unsupported executable allowed successor work: %v", err)
	}
	assertCleanupConsumerUnsettled(t, path, "review")
}

func TestInitialReviewForcedExitTimeoutRefusesTriage(t *testing.T) {
	root := t.TempDir()
	helper := buildFixture(t)
	selection := fallbackSelection(t, root, helper, "timeout-no-marker", 1)
	selection.Roles[0].Targets[0] = fixtureTargetV3(t, "primary", "fixture-v1", helper, []string{"CHORUS_FIXTURE_HANG_NO_SERVER=1"}, 1500)
	count := filepath.Join(root, "successor-count")
	selection.Roles[0].Targets[1] = fixtureTargetV3(t, "secondary", "fixture-v1", helper, []string{"CHORUS_FIXTURE_COUNT_FILE=" + count}, 15000)
	storageRoot := filepath.Join(root, "storage")
	result, err := (Service{}).Sing(context.Background(), newCurrentReviewFixture(t, storageRoot, selection).Input)
	if err != nil {
		t.Fatalf("joined forced-timeout client without server work remained physically unknown: %v", err)
	}
	path := cleanupConsumerOnlyRun(t, storageRoot)
	attempts := roleAttempts(t, path)
	if len(attempts) != 1 || attempts[0].PreInferenceFailure != "" || attempts[0].ProcessObservationRef == nil {
		t.Fatalf("forced timeout changed outcome or launched its successor: %#v", attempts)
	}
	record, err := readJSON[inferenceProcessRecordV2](mustReader(t, path), *attempts[0].ProcessObservationRef)
	if err != nil || record.Evidence.Outcome != "time_limit_exceeded" || record.Evidence.Marker || record.Process == nil || !record.Process.Started || !record.Process.TimeLimitExceeded {
		t.Fatalf("forced timeout evidence changed: %#v %v", record, err)
	}
	if _, err := os.Stat(count); !os.IsNotExist(err) {
		t.Fatalf("forced timeout allowed successor work: %v", err)
	}
	if result.Run == nil || readRunState(t, path).PendingInteraction == nil {
		t.Fatal("complete timeout result did not reach the existing Review recovery")
	}
}

func TestInitialReviewOriginalPiPhysicalCompletionAndBrokenServerUnknown(t *testing.T) {
	helper := buildFixture(t)
	for _, broken := range []bool{false, true} {
		t.Run(fmt.Sprintf("broken=%t", broken), func(t *testing.T) {
			root := t.TempDir()
			selection := fallbackSelection(t, root, helper, "launch-refused", 1)
			target := piShimTarget(t, "primary", broken)
			shim, err := filepath.Abs(filepath.Join("..", "..", "executors", "pi-shim", "extension.mjs"))
			if err != nil {
				t.Fatal(err)
			}
			argv := target.Client.SubmissionWiring["argv"].([]any)
			argv[2], argv[3] = shim, "--load-only"
			target.ClientProfileSHA256, err = inference.ProfileDigest(target.Client)
			if err != nil {
				t.Fatal(err)
			}
			selection.Roles[0].Targets[0], selection.Target = target, target
			count := filepath.Join(root, "successor-count")
			selection.Roles[0].Targets[1] = fixtureTargetV3(t, "secondary", "fixture-v1", helper, []string{"CHORUS_FIXTURE_COUNT_FILE=" + count}, 15000)
			storageRoot := filepath.Join(root, "storage")
			result, err := (Service{}).Sing(context.Background(), newCurrentReviewFixture(t, storageRoot, selection).Input)
			if broken && !errors.Is(err, errCleanupCapacityUnestablished) {
				t.Fatalf("broken configured server lost unknown refusal: %v", err)
			}
			if !broken && err != nil {
				t.Fatalf("joined original Pi client/server without a reporter remained unknown: %v", err)
			}
			path := cleanupConsumerOnlyRun(t, storageRoot)
			attempts := roleAttempts(t, path)
			failure, outcome := "", "no_submission"
			if broken {
				failure, outcome = "wiring_failure", "wiring_failure"
			}
			if len(attempts) != 1 || attempts[0].PreInferenceFailure != failure || attempts[0].ProcessObservationRef == nil {
				t.Fatalf("original Pi host lost its result or launched successor: %#v", attempts)
			}
			record, err := readJSON[inferenceProcessRecordV2](mustReader(t, path), *attempts[0].ProcessObservationRef)
			if err != nil || record.Evidence.Outcome != outcome || record.Evidence.Marker == broken || record.Process == nil || !record.Process.Started {
				t.Fatalf("original Pi actual evidence changed: %#v %v", record, err)
			}
			if _, err := os.Stat(count); !os.IsNotExist(err) {
				t.Fatalf("original Pi host allowed successor work: %v", err)
			}
			if broken {
				assertCleanupConsumerUnsettled(t, path, "review")
			} else if result.Run == nil || readRunState(t, path).PendingInteraction == nil {
				t.Fatal("complete no-submission Pi attempt did not reach its existing Review decision")
			}
		})
	}
}

func TestCapturedBallotCleanupConsumer(t *testing.T) {
	t.Setenv("CHORUS_FIXTURE_INVALID_TASK", "framing-ballot-000004")
	exerciseCompositionLegacyCutoverWithAction(t, 4, false, false, "cleanup_resume", func(t *testing.T, root, installed, path string, state State, _ semanticQuestionBriefV1) {
		work := filepath.Join(root, "owned-work")
		if path == "" {
			server := cleanupConsumerServer(t, root, installed, work)
			catalog := filepath.Join(root, "config-home/chorus-review/target-catalog.yaml")
			data, err := os.ReadFile(catalog)
			if err != nil {
				t.Fatal(err)
			}
			clients, aliases, ok := strings.Cut(string(data), "aliases:\n")
			if !ok {
				t.Fatal("native fixture lacks aliases")
			}
			_, client, ok := strings.Cut(clients, "clients:\n")
			if !ok {
				t.Fatal("native fixture lacks clients")
			}
			client = strings.Replace(client, "client_ref: controlled", "client_ref: uncharacterized", 1)
			client = strings.Replace(client, "command: \"{server_binary}\"", "command: "+strconv.Quote(server), 1)
			rows := strings.Split(aliases, "\n")
			if len(rows) < 2 {
				t.Fatal("native fixture lacks target row")
			}
			alias := "  - alias: uncharacterized-server\n" + strings.Replace(rows[1], "client_ref: controlled", "client_ref: uncharacterized", 1) + "\n"
			cleanupConsumerWrite(t, catalog, clients+client+"aliases:\n"+aliases+alias, 0600)
			profiles := filepath.Join(root, "config-home/chorus-review/profiles.yaml")
			profile, err := os.ReadFile(profiles)
			if err != nil {
				t.Fatal(err)
			}
			changed := bytes.Replace(profile, []byte("[systems-architect-primary, radical-pragmatist-primary]"), []byte("[systems-architect-primary, radical-pragmatist-primary, uncharacterized-server]"), 1)
			if bytes.Equal(profile, changed) {
				t.Fatal("native fixture did not capture its unused compatible target")
			}
			cleanupConsumerWrite(t, profiles, string(changed), 0600)
			return
		}
		admitted, err := ReadReducedRunLogV2(mustReader(t, path), path)
		if err != nil || admitted.FirstUnreadable != nil {
			t.Fatal(err)
		}
		interaction := admitted.State.Interactions[state.PendingInteraction.InteractionRef]
		if interaction.Recovery == nil || len(interaction.Recovery.Failures) != 1 || !slices.Contains(interaction.Recovery.Failures[0].CompatibleTargets, "uncharacterized-server") {
			t.Fatal("native recovery lacks its captured compatible custom target")
		}
		t.Setenv("CHORUS_FIXTURE_INVALID_TASK", "")
		answer := writeStructuredCue(t, root, "cleanup-ballot.yaml", state.PendingInteraction.InteractionRef, map[string]any{"response_schema": "chorus-review.assignment-recovery-response.v1", "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": interaction.Recovery.Failures[0].Assignment, "action": "dispatch_target", "target_ref": "uncharacterized-server"}}})
		// Real Cue authors the exact authority. This controlled command has no
		// delegated work yet; its root/client/MCP processes all return before
		// the cut. No live or lost handle is carried across the prefix rewind.
		_, cueErr := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", answer)
		if cueErr == nil {
			t.Fatal("generic ballot scheduler accepted an uncharacterized configured server")
		}
		full, err := ReadReducedRunLogV2(mustReader(t, path), path)
		if err != nil || full.FirstUnreadable != nil {
			t.Fatal(err)
		}
		cut := 0
		for i, entry := range full.Entries {
			if entry.Kind == "call_authorized" && entry.StepRef != nil && *entry.StepRef == "framing_ballots" {
				cut = i + 1
			}
		}
		if cut <= len(admitted.Entries) {
			t.Fatal("real Cue did not append its single captured authorization")
		}
		wire, err := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
		if err != nil {
			t.Fatal(err)
		}
		cleanupConsumerWrite(t, filepath.Join(path, store.RunLogV2Name), string(bytes.Join(bytes.SplitAfter(wire, []byte{'\n'})[:cut], nil)), 0600)
		before := cleanupConsumerCounts(full.Entries[:cut], "framing_ballots")
		cleanupConsumerWrite(t, filepath.Join(work, "enabled"), "", 0600)
		worker := startCleanupConsumerWork(t, work)
		output, runErr := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path)
		after, err := ReadReducedRunLogV2(mustReader(t, path), path)
		if err != nil || after.FirstUnreadable != nil {
			t.Fatal(err)
		}
		resumed := readRunState(t, path)
		accepted := false
		for _, row := range resumed.AssignmentExecution.Assignments {
			if row.SelectedTargetRef == "uncharacterized-server" && row.Status == "selected" {
				accepted = true
			}
		}
		if !accepted {
			t.Fatalf("captured ballot resume suppressed its accepted result: %s %v", output, runErr)
		}
		assertCleanupConsumerWorkLive(t, worker, work)
		assertCleanupConsumerUnsettled(t, path, "framing_ballots", before["wave_settled"])
		if runErr == nil {
			t.Fatalf("captured ballot resume advanced after unknown cleanup: %s", output)
		}
		counts := cleanupConsumerCounts(after.Entries, "framing_ballots")
		if counts["call_authorized"] != before["call_authorized"] || counts["attempt_started"] != before["attempt_started"]+1 || counts["stage_started"] != before["stage_started"] {
			t.Fatalf("captured ballot changed once/event authority: before=%v after=%v", before, counts)
		}
	})
}

func assertCleanupConsumerUnsettled(t *testing.T, path, step string, previousSettlements ...int) {
	t.Helper()
	state := readRunState(t, path)
	if state.PendingInteraction != nil {
		t.Fatal("unknown cleanup allowed a new operator presentation")
	}
	logged, err := ReadReducedRunLogV2(mustReader(t, path), path)
	if err != nil || logged.FirstUnreadable != nil {
		t.Fatal(err)
	}
	settled := 0
	if len(previousSettlements) == 1 {
		settled = previousSettlements[0]
	}
	if cleanupConsumerCounts(logged.Entries, step)["wave_settled"] != settled {
		t.Fatal("unknown cleanup allowed new wave settlement")
	}
}

func cleanupConsumerOnlyRun(t *testing.T, storage string) string {
	t.Helper()
	entries, err := os.ReadDir(storage)
	if err != nil || len(entries) != 1 || !entries[0].IsDir() {
		t.Fatalf("expected one actual run in %s: %v %v", storage, entries, err)
	}
	return filepath.Join(storage, entries[0].Name())
}

func cleanupConsumerWrite(t *testing.T, path, text string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
}

func cleanupConsumerServer(t *testing.T, root, binary, work string) string {
	t.Helper()
	server := filepath.Join(root, "configured-server")
	cleanupConsumerWrite(t, server, "#!/bin/sh\nset -eu\nif [ -f "+strconv.Quote(filepath.Join(work, "enabled"))+" ]; then\n  : > "+strconv.Quote(filepath.Join(work, "request"))+"\n  while [ ! -f "+strconv.Quote(filepath.Join(work, "active"))+" ]; do sleep 0.005; done\nfi\nexec "+strconv.Quote(binary)+" \"$@\"\n", 0700)
	return server
}

func startCleanupConsumerWork(t *testing.T, dir string) *exec.Cmd {
	t.Helper()
	command := exec.Command(os.Args[0], "-test.run=^TestCleanupConsumerOwnedWork$")
	command.Env = append(os.Environ(), "CHORUS_TEST_CLEANUP_OWNED_DIR="+dir)
	var diagnostic bytes.Buffer
	command.Stdout, command.Stderr = &diagnostic, &diagnostic
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	// Register immediately, including failure before the active receipt.
	t.Cleanup(func() {
		if err := os.WriteFile(filepath.Join(dir, "release"), nil, 0600); err != nil {
			t.Errorf("release owned work: %v", err)
		}
		if err := command.Wait(); err != nil {
			t.Errorf("owned work did not join: %v %s", err, diagnostic.Bytes())
		}
	})
	return command
}

func assertCleanupConsumerWorkLive(t *testing.T, command *exec.Cmd, dir string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(dir, "active")); err != nil {
		t.Fatal("configured server never activated its actual delegated work", err)
	}
	var info unix.Siginfo
	if err := unix.Waitid(unix.P_PID, command.Process.Pid, &info, unix.WEXITED|unix.WNOWAIT|unix.WNOHANG, nil); err != nil || info.Signo != 0 {
		t.Fatalf("exact owned work was not live after accepted publication: %v %+v", err, info)
	}
}

func TestCleanupConsumerOwnedWork(t *testing.T) {
	dir := os.Getenv("CHORUS_TEST_CLEANUP_OWNED_DIR")
	if dir == "" {
		t.Skip("test-owned finite work subprocess only")
	}
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(filepath.Join(dir, "release")); err == nil {
			return
		}
		if _, err := os.Stat(filepath.Join(dir, "request")); err == nil {
			cleanupConsumerWrite(t, filepath.Join(dir, "active"), "", 0600)
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("test-owned work reached its finite fallback deadline")
}
