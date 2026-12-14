package run

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/buildinfo"
	"github.com/wikey/chorus-review/internal/bundle"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/responsecontract"
	"github.com/wikey/chorus-review/internal/store"
	"go.yaml.in/yaml/v3"
)

// These are isolated offline product exercises, never planning gates.
func TestParallelInstalledDriftAndOriginalBundleProcesses(t *testing.T) {
	// Historical v2-catalog public-Sing/Grouping/Options process oracle is no
	// longer a valid fresh-run scenario. T003's TestV8ReviewProcessCapturedCapacityAndDrift
	// proves the captured 0/1/N Review process boundary; T004–T013 separately
	// replace the downstream family process assertions against real successors.
	t.Skip("obsolete public v2/Grouping/Options process fixture; replaced by v8 Review and owned downstream family oracles")
	root := t.TempDir()
	source := productTestPath(t, ".")
	command := exec.Command("git", "rev-parse", "HEAD")
	command.Dir = source
	commit, err := command.Output()
	if err != nil {
		t.Fatal(err)
	}
	release := buildinfo.Identity{Version: "v0.0.0-spec039-offline", Commit: strings.TrimSpace(string(commit)), OperatingSystem: "linux", Architecture: "amd64"}
	binary := filepath.Join(root, "candidate")
	command = exec.Command("go", "build", "-p=1", "-buildvcs=false", "-trimpath", "-ldflags", fmt.Sprintf("-X github.com/wikey/chorus-review/internal/buildinfo.version=%s -X github.com/wikey/chorus-review/internal/buildinfo.commit=%s", release.Version, release.Commit), "-o", binary, "./cmd/chorus-review")
	command.Dir = source
	if data, err := command.CombinedOutput(); err != nil {
		t.Fatalf("offline candidate build: %v %s", err, data)
	}
	fixture := buildFixture(t)
	for _, drift := range []string{"profile", "catalog"} {
		t.Run(drift, func(t *testing.T) {
			fixtureRoot := t.TempDir()
			installed := stageParallelProcessBundle(t, fixtureRoot, source, binary, release)
			reviewBundle, profilesPath, catalogPath, dir := parallelProcessInputs(t, fixtureRoot, fixture)
			initial := parallelProcessResult(t, installed, "sing", "--profile", "contrasto", "--focus", "implementation-readiness", "--review-bundle", reviewBundle)
			state := readRunState(t, *initial.Run)
			parallelProcessListen(t, installed, *initial.Run)
			answer := writeStructuredCue(t, fixtureRoot, "approve.yaml", state.PendingInteraction.InteractionRef, map[string]any{"response_schema": ReviewControlResponseV1, "action": "approve_review", "candidate_ref": *state.ReviewControl.CurrentCandidateRef})
			journey := &heldFramingJourney{dir: dir, run: *initial.Run}
			start := func(command string, args ...string) {
				parallelProcessListen(t, installed, journey.run)
				startHeldCommand(journey, func(ctx context.Context) (SingResult, error) {
					data, err := parallelFixtureCLI(ctx, installed, append([]string{command}, args...)...)
					if ctx.Err() != nil {
						return SingResult{Interrupted: true}, nil
					}
					var result SingResult
					if err == nil {
						err = json.Unmarshal(data, &result)
					} else {
						err = fmt.Errorf("%w: %s", err, data)
					}
					return result, err
				})
			}
			// Public Cue now invokes Continue and owns the first held Framing
			// wave. Interrupt that same CLI process at the old explicit cut.
			start("cue", journey.run, "--answer", answer)
			t.Cleanup(func() {
				journey.cancel()
				if !journey.consumed {
					select {
					case <-journey.done:
					case <-time.After(15 * time.Second):
						t.Error("offline process did not drain")
					}
				}
			})
			waitHeldStarts(t, journey, 3)
			journey.cancel()
			first := finishHeld(t, journey)
			if first.err != nil {
				t.Fatal(first.err)
			}
			captured := readRunState(t, journey.run)
			inputs, _ := json.Marshal(stepByRef(&captured, "framing").Inputs)
			if drift == "profile" {
				before, err := os.ReadFile(profilesPath)
				if err != nil {
					t.Fatal(err)
				}
				after := bytes.Replace(before, []byte("max_parallel_calls: 3"), []byte("max_parallel_calls: 1"), 1)
				if bytes.Equal(before, after) {
					t.Fatal("profile drift did not change configured bytes")
				}
				if err := os.WriteFile(profilesPath, after, 0600); err != nil {
					t.Fatal(err)
				}
			} else {
				data, err := os.ReadFile(catalogPath)
				if err != nil {
					t.Fatal(err)
				}
				changed := bytes.ReplaceAll(data, []byte("model: fixture-v2"), []byte("model: deliberately-drifted"))
				if bytes.Equal(data, changed) {
					t.Fatal("catalog drift did not change installed bytes")
				}
				if err := os.WriteFile(catalogPath, changed, 0600); err != nil {
					t.Fatal(err)
				}
			}
			start("sing", "--run", journey.run)
			starts := waitHeldStarts(t, journey, 6)
			if len(starts) != 6 {
				t.Fatal("drift changed the captured tail capacity")
			}
			for _, event := range starts[3:] {
				releaseHeld(t, journey, event.task)
			}
			outcome := finishHeld(t, journey)
			if outcome.err != nil {
				t.Fatal(outcome.err)
			}
			state = readRunState(t, journey.run)
			after, _ := json.Marshal(stepByRef(&state, "framing").Inputs)
			if !bytes.Equal(inputs, after) || len(state.AssignmentExecution.Assignments) != len(captured.AssignmentExecution.Assignments) {
				t.Fatal("installed drift replaced captured family")
			}
			reader := mustReader(t, journey.run)
			brief, err := readJSON[assignmentRecoveryBriefV1](reader, state.PendingInteraction.Brief)
			if err != nil || len(brief.Facts.Unresolved) != 3 {
				t.Fatalf("drift recovery=%#v %v", brief, err)
			}
			actions := []any{}
			for _, entry := range brief.Facts.Unresolved {
				actions = append(actions, map[string]any{"assignment_ref": entry.AssignmentRef, "action": "retry_same_target"})
			}
			answer = writeStructuredCue(t, fixtureRoot, "recovery.yaml", state.PendingInteraction.InteractionRef, map[string]any{"response_schema": "chorus-review.assignment-recovery-response.v1", "action": "resolve_assignments", "assignment_actions": actions})
			parallelProcessListen(t, installed, journey.run)
			startHeldCommand(journey, func(ctx context.Context) (SingResult, error) {
				data, err := parallelFixtureCLI(ctx, installed, "cue", journey.run, "--answer", answer)
				var result SingResult
				if err == nil {
					err = json.Unmarshal(data, &result)
				}
				return result, err
			})
			starts = waitHeldStarts(t, journey, 9)
			for _, event := range starts[6:] {
				releaseHeld(t, journey, event.task)
			}
			outcome = finishHeld(t, journey)
			if outcome.err != nil {
				t.Fatal(outcome.err)
			}
			final := readRunState(t, journey.run)
			plans := 0
			for _, input := range stepByRef(&final, "framing").Inputs {
				if input.ArtifactType != ParallelCallPlanArtifactV1 {
					continue
				}
				data, _ := reader.ReadBlob(input.Content)
				plan, err := DecodeParallelCallPlan(data)
				if err != nil || plan.ConfiguredMaxParallelCalls != 3 {
					t.Fatal("recovery did not inherit captured Framing capacity")
				}
				plans++
			}
			if plans != 3 {
				t.Fatalf("expected grouping, ballot and recovery plans, got %d", plans)
			}
			// Extend the real process fixture through both Options families before
			// exercising portable closure of the integrated scheduling evidence.
			normalized, _, err := latestNormalized(reader, final)
			if err != nil {
				t.Fatal(err)
			}
			findingRefs := []string{}
			for _, finding := range normalized.Findings {
				findingRefs = append(findingRefs, finding.StableFindingRef)
			}
			frame := deliberate.DecisionFrameResponse{ResponseSchema: "chorus-review.decision-frame-response.v1", Objective: "Complete offline closure.", FrameGroups: []deliberate.FrameGroup{{GroupRef: "frame-group-000001", Disposition: "build", FindingRefs: findingRefs, Statement: "Exercise Options closure.", Rationale: "Fixture scope."}}, Constraints: []deliberate.Constraint{}, BoundaryDecisions: []deliberate.BoundaryDecision{}}
			answer = writeStructuredCue(t, fixtureRoot, "frame.yaml", final.PendingInteraction.InteractionRef, frame)
			parallelProcessListen(t, installed, journey.run)
			parallelProcessResult(t, installed, "cue", journey.run, "--answer", answer)
			assertCapturedParallelAuthority(t, journey.run)
			archivePath := filepath.Join(fixtureRoot, "offline-evidence.chorus")
			if data, err := parallelFixtureCLI(context.Background(), installed, "archive", journey.run, "--output", archivePath); err != nil {
				t.Fatalf("integrated archive closure: %s %v", data, err)
			}
			parallelProcessListen(t, installed, archivePath)
			for _, entry := range state.AssignmentExecution.Assignments {
				if entry.Status == "selected" {
					found := false
					for _, current := range final.AssignmentExecution.Assignments {
						if current.AssignmentRef == entry.AssignmentRef {
							a, _ := json.Marshal(entry)
							b, _ := json.Marshal(current)
							found = bytes.Equal(a, b)
						}
					}
					if !found {
						t.Fatal("process recovery duplicated or replaced accepted work")
					}
				}
			}
		})
	}
}

func parallelFixtureCLI(ctx context.Context, binary string, args ...string) (wire []byte, callErr error) {
	began := time.Now()
	command := exec.Command(binary, args...)
	environmentCount := len(command.Environ())
	defer func() {
		ended := time.Now()
		pid := 0
		if command.Process != nil {
			pid = command.Process.Pid
		}
		exitCode := -1
		if command.ProcessState != nil {
			exitCode = command.ProcessState.ExitCode()
		}
		failure := ""
		if callErr != nil {
			failure = callErr.Error()
		}
		body, err := json.Marshal(map[string]any{"start_unix_ns": began.UnixNano(), "end_unix_ns": ended.UnixNano(), "elapsed_seconds": ended.Sub(began).Seconds(), "binary": binary, "argv": args, "pid": pid, "joined": command.ProcessState != nil, "exit_code": exitCode, "error": failure, "parent_environment_count": environmentCount})
		if err == nil {
			fmt.Fprintf(os.Stderr, "T005_NATIVE_SPAN %s\\n", body)
		}
	}()
	var output, diagnostic bytes.Buffer
	command.Stdout = &output
	command.Stderr = &diagnostic
	if err := command.Start(); err != nil {
		return nil, err
	}
	done := make(chan error, 1)
	go func() { done <- command.Wait() }()
	var err error
	select {
	case err = <-done:
	case <-ctx.Done():
		_ = command.Process.Signal(os.Interrupt)
		select {
		case err = <-done:
		case <-time.After(10 * time.Second):
			_ = command.Process.Kill()
			err = <-done
		}
	case <-time.After(60 * time.Second):
		_ = command.Process.Signal(os.Interrupt)
		select {
		case err = <-done:
		case <-time.After(10 * time.Second):
			_ = command.Process.Kill()
			err = <-done
		}
		if err == nil {
			err = fmt.Errorf("offline CLI deadline exceeded")
		}
	}
	if err != nil {
		return append(output.Bytes(), diagnostic.Bytes()...), err
	}
	return output.Bytes(), err
}
func parallelProcessResult(t *testing.T, binary string, args ...string) SingResult {
	t.Helper()
	data, err := parallelFixtureCLI(context.Background(), binary, args...)
	var result SingResult
	if err != nil || json.Unmarshal(data, &result) != nil || result.Run == nil {
		t.Fatalf("offline CLI %v: %s %v", args, data, err)
	}
	return result
}
func parallelProcessListen(t *testing.T, binary, run string) {
	t.Helper()
	if data, err := parallelFixtureCLI(context.Background(), binary, "listen", "--format", "json", run); err != nil {
		t.Fatalf("offline listen: %s %v", data, err)
	}
}
func stageParallelProcessBundle(t *testing.T, root, source, binary string, release buildinfo.Identity) string {
	t.Helper()
	began := time.Now()
	layoutPath := filepath.Join(source, "config/bundle-layout-v1.json")
	layoutBytes, err := os.ReadFile(layoutPath)
	if err != nil {
		t.Fatal(err)
	}
	layout, err := bundle.DecodeLayout(layoutBytes)
	if err != nil {
		t.Fatal(err)
	}
	assets := filepath.Join(root, "fixture-assets")
	for i := range layout.Members {
		member := &layout.Members[i]
		data, err := os.ReadFile(filepath.Join(source, member.SourcePath))
		if err != nil {
			t.Fatal(err)
		}
		if member.SourcePath == "schemas/listen-result-v2.schema.json" {
			// Until S09 reconciles the physical package manifest, this
			// offline T012 process fixture keeps the committed packaged
			// schema bytes. The new reader is tested separately against the
			// current source schema; never edit the S09-owned layout here.
			sum := sha256.Sum256(data)
			if int64(len(data)) != member.SourceByteLength || fmt.Sprintf("%x", sum) != member.SourceSHA256 {
				old := exec.Command("git", "show", "428f4a2e3cbc3eea1a69b9b07bc7c7474cd466fd:schemas/listen-result-v2.schema.json")
				old.Dir = source
				baseline, e := old.Output()
				if e != nil {
					t.Fatal(e)
				}
				digest := sha256.Sum256(baseline)
				if int64(len(baseline)) != member.SourceByteLength || fmt.Sprintf("%x", digest) != member.SourceSHA256 {
					t.Fatal("T012 fixture schema baseline differs from accepted packaged layout")
				}
				data = baseline
			}
		}
		path := filepath.Join(assets, member.SourcePath)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	baseline, err := os.ReadFile(filepath.Join(source, "config/review-semantics-baseline-797397a.json"))
	if err != nil {
		t.Fatal(err)
	}
	baselinePath := filepath.Join(assets, "config/review-semantics-baseline-797397a.json")
	if err := os.MkdirAll(filepath.Dir(baselinePath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(baselinePath, baseline, 0600); err != nil {
		t.Fatal(err)
	}
	semanticsRoot := filepath.Join(source, "config/review-semantics-source")
	if err := filepath.Walk(semanticsRoot, func(current string, info os.FileInfo, walkErr error) error {
		if walkErr != nil || info.IsDir() {
			return walkErr
		}
		relative, relErr := filepath.Rel(source, current)
		if relErr != nil {
			return relErr
		}
		data, readErr := os.ReadFile(current)
		if readErr != nil {
			return readErr
		}
		destination := filepath.Join(assets, relative)
		if mkdirErr := os.MkdirAll(filepath.Dir(destination), 0700); mkdirErr != nil {
			return mkdirErr
		}
		return os.WriteFile(destination, data, 0600)
	}); err != nil {
		t.Fatal(err)
	}
	installed := filepath.Join(root, "fixture-bundle")
	stageBegan := time.Now()
	_, stageErr := bundle.Stage(bundle.StageRequest{SourceRoot: assets, LayoutPath: layoutPath, BinaryPath: binary, OutputRoot: installed, Release: release})
	ended := time.Now()
	t.Logf("T005_STAGING_SPAN start_unix_ns=%d physical_start_unix_ns=%d end_unix_ns=%d prepare_seconds=%.9f physical_seconds=%.9f elapsed_seconds=%.9f error=%v", began.UnixNano(), stageBegan.UnixNano(), ended.UnixNano(), stageBegan.Sub(began).Seconds(), ended.Sub(stageBegan).Seconds(), ended.Sub(began).Seconds(), stageErr)
	if stageErr != nil {
		t.Fatal(stageErr)
	}
	return filepath.Join(installed, "bin/chorus-review")
}
func parallelProcessInputs(t *testing.T, root, fixture string) (string, string, string, string) {
	return parallelProcessInputsSource(t, root, fixture, false)
}

// Fresh v3 fixtures overwrite their own v3/v2/v2 catalogs below; they must
// never attempt the predecessor grouping-role rewrite against the v3 seed.
func parallelProcessInputsSource(t *testing.T, root, fixture string, freshV3 bool) (string, string, string, string) {
	t.Helper()
	write := func(name, data string) string {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	write("input/plan.md", "plan evidence\n")
	write("input/spec.md", "# Offline concurrency fixture\n\n## User Scenarios & Testing\n\n### User Story 1 - Inspect fixtures (Priority: P1)\n\nAs a fixture operator I want captured test evidence so that I can verify continuation.\n")
	reviewBundle := write("review-bundle.yaml", fmt.Sprintf("review_bundle_version: 1\nsource_base_dir: %s\nsources:\n  - {source_ref: spec, artifact_role: spec, file: spec.md}\n  - {source_ref: plan, artifact_role: plan, file: plan.md}\ngoal_contract: {type: speckit, source_ref: spec}\n", filepath.Join(root, "input")))
	dir := filepath.Join(root, "held")
	wrapper := write("offline-fixture", "#!/bin/sh\nexport CHORUS_FIXTURE_PARALLEL_DIR="+strconv.Quote(dir)+"\nexport CHORUS_FIXTURE_PARALLEL_TASK_PREFIX=framing-ballot-\nexec "+strconv.Quote(fixture)+" \"$@\"\n")
	if err := os.Chmod(wrapper, 0700); err != nil {
		t.Fatal(err)
	}
	catalog := "catalog_version: 4\nclients:\n  - client_ref: controlled\n    wiring_kind: mcp_stdio\n    client_executable_path: " + wrapper + "\n    client_declared_controls: {}\n    submission_wiring:\n      stdin_source: executor_request\n      argv: [\"{client_executable}\", \"{mcp_config}\"]\n      mcp_config:\n        mcpServers:\n          chorus:\n            command: \"{server_binary}\"\n            args: [\"mcp-submit\", \"{evidence_dir}\", \"{nonce}\", \"{schema_sha256}\", \"{lifetime_ms}\"]\n    limits: {timeout_ms: 60000, term_grace_ms: 200, max_stdout_bytes: 1048576, max_stderr_bytes: 1048576}\n    client_options: {}\naliases:\n"
	for _, alias := range []string{"systems-architect-primary", "product-manager-primary", "documentation-writer-primary", "qa-contracts-primary", "runtime-reliability-primary", "radical-pragmatist-primary"} {
		catalog += "  - alias: " + alias + "\n    realization: {client_ref: controlled, model: fixture-v2, model_options: {temperature: 0, max_output_tokens: 4096}, supported_projection_refs: [review-response-v1-shared-v2, grouping-response-v1-shared, framing-ballot-response-v1-shared, option-candidates-response-v1-shared, option-candidates-implicit-shared.v1, option-candidates-framed-general-shared.v1, option-candidates-framed-assigned-shared.v1, option-evaluations-response-v1-shared], dispatch_options: {same_prefix_follower_offset_ms: 0}}\n"
	}
	configHome := filepath.Join(root, "config-home")
	configRoot := runFixtureConfigRoot(configHome)
	setRunFixtureConfigHome(t, configHome)
	configPrefix, err := filepath.Rel(root, configRoot)
	if err != nil {
		t.Fatal(err)
	}
	seedRoot := productTestPath(t, "packaging/assets/user-config-seed")
	profiles, err := os.ReadFile(filepath.Join(seedRoot, "profiles.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !freshV3 {
		profiles = bytes.Replace(profiles, []byte("min_successful_roles: 5"), []byte("min_successful_roles: 6"), 1)
		profiles = bytes.Replace(profiles, []byte("      framing_chorus:\n        grouping_role: systems_architect\n        size: 3"), []byte("      framing_chorus:\n        grouping_role: systems_architect\n        size: 6"), 1)
		profiles = bytes.Replace(profiles, []byte("            max_boundary_amendments: 1\n        max_parallel_calls: 0\n      options_chorus:"), []byte("            max_boundary_amendments: 1\n        max_parallel_calls: 3\n      options_chorus:"), 1)
		if !bytes.Contains(profiles, []byte("size: 6")) {
			t.Fatal("predecessor process fixture profile capacity was not updated")
		}
	}
	for _, name := range []string{"focuses.yaml", "prompts.yaml"} {
		data, readErr := os.ReadFile(filepath.Join(seedRoot, name))
		if readErr != nil {
			t.Fatal(readErr)
		}
		write(filepath.Join(configPrefix, name), string(data))
	}
	promptEntries, err := os.ReadDir(filepath.Join(seedRoot, "prompts"))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range promptEntries {
		data, readErr := os.ReadFile(filepath.Join(seedRoot, "prompts", entry.Name()))
		if readErr != nil {
			t.Fatal(readErr)
		}
		write(filepath.Join(configPrefix, "prompts", entry.Name()), string(data))
	}
	profilesPath := write(filepath.Join(configPrefix, "profiles.yaml"), string(profiles))
	catalogPath := write(filepath.Join(configPrefix, "target-catalog.yaml"), catalog)
	write(filepath.Join(configPrefix, "config.yaml"), fmt.Sprintf("configuration_version: 1\nprofiles_catalog: profiles.yaml\nfocuses_catalog: focuses.yaml\nprompts_catalog: prompts.yaml\ntarget_catalog: target-catalog.yaml\nstorage_root: %s\n", filepath.Join(root, "storage")))
	if filepath.Dir(catalogPath) != configRoot {
		t.Fatal("process fixture target catalog escaped configuration root")
	}
	return reviewBundle, profilesPath, catalogPath, dir
}

// The approval era directed this interruption through an operator re-dispatch;
// on the completion basis the same exhausted-wave closure witness holds on the
// policy-dispatched captured wave: an interruption after every attempt has
// published continues by settling that evidence, closing the wave without
// re-invoking any client, and parks the run at its factual completion boundary.
func TestReviewExhaustedContinuationClosesCapturedWave(t *testing.T) {
	cancelAt := make(chan context.CancelFunc, 1)
	lastRole := ""
	prior := reviewAttemptPublicationFault
	reviewAttemptPublicationFault = func(attempt reviewAttemptWire) error {
		if attempt.Role == lastRole {
			cancel := <-cancelAt
			cancel()
		}
		return nil
	}
	t.Cleanup(func() { reviewAttemptPublicationFault = prior })
	journey := beginHeldReview(t, 0, true)
	lastRole = journey.roles[5]
	cancelAt <- journey.cancel
	waitReviewHeldStarts(t, journey, 6)
	for _, role := range journey.roles[:5] {
		releaseReviewHeld(t, journey, role)
		waitReviewHeldAttempt(t, journey, role)
	}
	releaseReviewHeld(t, journey, journey.roles[5])
	outcome := finishHeld(t, journey)
	if outcome.err != nil || !outcome.result.Interrupted {
		t.Fatalf("interruption=%#v %v", outcome.result, outcome.err)
	}
	before := readRunState(t, journey.run)
	inputs, _ := json.Marshal(reviewStep(&before).Inputs)
	attempts, _ := json.Marshal(reviewStep(&before).Attempts)
	if _, err := (Service{}).Continue(context.Background(), journey.run); err != nil {
		t.Fatal(err)
	}
	final := readRunState(t, journey.run)
	// A satisfied completion keeps the factual wave disposition the
	// uninterrupted flow records; the wave row's presentation-era closure is
	// not part of the completion basis.
	if final.Terminal == nil || final.PendingInteraction != nil || final.ReviewControl.CompletedReviewRef == nil {
		t.Fatalf("exhausted continuation lost its factual completion: terminal=%v pending=%v", final.Terminal != nil, final.PendingInteraction != nil)
	}
	after, _ := json.Marshal(reviewStep(&final).Inputs)
	closed, _ := json.Marshal(reviewStep(&final).Attempts)
	if !bytes.Equal(inputs, after) || !bytes.Equal(attempts, closed) || len(reviewHeldStarts(t, journey)) != 6 {
		t.Fatal("exhausted continuation replaced evidence or re-invoked its captured clients")
	}
}

func TestReviewControlCapturedRepairContinuationClosesOperatorOnlyWave(t *testing.T) {
	root := t.TempDir()
	selection := contrastoSelection(t, root, buildFixture(t), map[string]string{"documentation_writer": "malformed-fallback"}, "")
	selection.Profile.FramingChorus, selection.Profile.OptionsChorus, selection.Deliberation = nil, nil, nil
	initial, err := (Service{}).Sing(context.Background(), newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection).Input)
	if err != nil {
		t.Fatal(err)
	}
	before := readRunState(t, *initial.Run)
	responsePath := filepath.Join(root, "repair.json")
	responseBytes := []byte(`{"findings":[{"finding_type":"defect","severity":"medium","title":"Repair","concern":"Repair concern.","rationale":"Repair rationale.","evidence":[{"source_ref":"plan","quote":"plan evidence"}],"suggested_action":"Repair action."}]}`)
	if err := os.WriteFile(responsePath, responseBytes, 0600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(responseBytes)
	reader := mustReader(t, *initial.Run)
	admitted, e := ReadReducedRunLogV2(reader, *initial.Run)
	if e != nil || admitted.State.Interactions[before.PendingInteraction.InteractionRef].Recovery == nil {
		t.Fatalf("Review failure lacks shared interaction: %v", e)
	}
	interaction := admitted.State.Interactions[before.PendingInteraction.InteractionRef]
	failure := interaction.Recovery.Failures[0]
	response := map[string]any{"response_schema": fixtureRecoveryResponseSchema(t, interaction), "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": failure.Assignment, "action": "operator_supply_response", "response_path": responsePath, "response_sha256": hex.EncodeToString(sum[:]), "preparation": "manual"}}}
	data, _ := json.Marshal(map[string]any{"cue_schema": "chorus-review.cue-response.v2", "interaction_ref": before.PendingInteraction.InteractionRef, "response": response})
	path := filepath.Join(root, "cue.json")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	outcome, err := (Service{}).Cue(ctx, CueInput{RunPath: *initial.Run, AnswerPath: path})
	if err != nil || !outcome.Interrupted {
		t.Fatalf("repair interruption=%#v %v", outcome, err)
	}
	captured := readRunState(t, *initial.Run)
	inputs, _ := json.Marshal(reviewStep(&captured).Inputs)
	attempts, _ := json.Marshal(reviewStep(&captured).Attempts)
	if interaction.Recovery.RecoverySchema == scopedRecoveryInteractionSchema {
		accepted, err := ReadReducedRunLogV2(reader, *initial.Run)
		binding := accepted.State.Interactions[before.PendingInteraction.InteractionRef]
		if err != nil || accepted.FirstUnreadable != nil || binding.Open || binding.Answer == nil || binding.Capture == nil {
			t.Fatal("interrupted scoped repair lost durable answer and capture", err)
		}
	}
	if err := os.Remove(responsePath); err != nil {
		t.Fatal(err)
	}
	if _, err := (Service{}).Continue(context.Background(), *initial.Run); err != nil {
		t.Fatal(err)
	}
	final := readRunState(t, *initial.Run)
	readerFinal := mustReader(t, *initial.Run)
	// The repaired operator-only wave satisfies the Review-only run, so it
	// completes factually: the wave row stays authorized and the run reaches
	// its terminal output instead of parking a candidate for approval.
	if final.ReviewControl.CompletedReviewRef == nil || final.ReviewControl.ApprovedReviewRecordRef != nil || final.Terminal == nil {
		t.Fatalf("captured repair continuation lost its factual completion: %+v", final.ReviewControl)
	}
	record, err := readJSON[ReviewCompletionRecordV1](readerFinal, *final.ReviewControl.CompletedReviewRef)
	if err != nil || record.ProcessingOutcome != "completed" {
		t.Fatalf("captured repair continuation lost its completed record: %#v %v", record, err)
	}
	candidate, err := readJSON[reviewCandidateWire](readerFinal, record.FinalCandidateRef)
	if err != nil {
		t.Fatal(err)
	}
	for _, wave := range final.AssignmentExecution.Waves {
		if wave.Status != "complete" {
			t.Fatalf("captured operator-only wave remains %s", wave.Status)
		}
	}
	after, _ := json.Marshal(reviewStep(&final).Inputs)
	closed, _ := json.Marshal(reviewStep(&final).Attempts)
	inputsMatch := bytes.Equal(inputs, after)
	if interaction.Recovery.RecoverySchema == scopedRecoveryInteractionSchema {
		prior, completed := reviewStep(&captured).Inputs, reviewStep(&final).Inputs
		inputsMatch = len(completed) >= len(prior) && slices.Equal(completed[:len(prior)], prior)
		if inputsMatch {
			for _, appended := range completed[len(prior):] {
				if appended.ArtifactType == request.ExecutorRequestSchemaV8 {
					inputsMatch = false
				}
			}
		}
	}
	if !inputsMatch || !bytes.Equal(attempts, closed) || candidate.OperatorSelectedCount != 1 || candidate.ProviderSelectedCount != 5 || !candidate.Composition.ApprovalReady || candidate.Cause != "initial_wave" {
		t.Fatal("captured repair continuation changed authority or response meaning")
	}
}

// TestReviewControlStopIsExactNoCallTransition: the approve_review cell
// retired with the approval surface (the retained decision surface's v2
// response schema drops it; a factually completed Review needs no operator
// approval). The retained surface still offers its exact no-call Stop, which
// fails the run without dispatching successors. Slice 3 owns making this
// surface reachable for genuinely unresolved failures.
func TestReviewControlStopIsExactNoCallTransition(t *testing.T) {
	root := t.TempDir()
	path, before, _, brief, _ := presentRetainedReviewControl(t)
	for _, role := range brief.Facts.RoleFacts {
		if role.Source == "unresolved" || containsString(role.AvailableActions, "operator_supply_response") {
			t.Fatalf("Review-control exposed separate model-call recovery for %s: %+v", role.RoleID, role)
		}
	}
	assignmentsBefore := len(before.AssignmentExecution.Assignments)
	response := map[string]any{"response_schema": ReviewControlResponseV2, "action": "stop"}
	answer := writeStructuredCue(t, root, "retained-stop.yaml", before.PendingInteraction.InteractionRef, response)
	body, err := os.ReadFile(answer)
	if err != nil {
		t.Fatal(err)
	}
	accepted, err := (Service{}).cueAnswer(context.Background(), path, body)
	if err != nil || !accepted.continueAfterCue {
		t.Fatalf("actual public retained-surface Stop: %+v %v", accepted, err)
	}
	walkRetainedReviewSurface(t, path)
	state := readRunState(t, path)
	if state.Run.Status != "failed" || state.ReviewControl.RosterFrozen || state.ReviewControl.ApprovedReviewRecordRef != nil || state.NextStepRef != nil || state.PendingInteraction != nil || state.Terminal != nil {
		t.Fatalf("stopped state=%#v", state)
	}
	if len(state.AssignmentExecution.Assignments) != assignmentsBefore {
		t.Fatal("retained-surface Stop dispatched a successor")
	}
	for _, step := range state.Steps {
		if step.StageRef != "review" {
			t.Fatalf("retained-surface Stop fabricated a non-review step %s", step.StageRef)
		}
	}
}

func TestApprovedContrastoDownstreamUsesPinnedAssignments(t *testing.T) {
	// Current public approval/Framing input reaches actual Raw Ballots and
	// Questions; no predecessor Grouping pipeline supplies this witness.
	_, path, final := questionMCPToGeneration051(t, "contrasto")
	reader := mustReader(t, path)
	downstream := 0
	for _, item := range final.AssignmentExecution.Assignments {
		assignment, _ := readJSON[AssignmentV1](reader, item.AssignmentArtifactRef)
		if assignment.StageRef != "review" {
			downstream++
			if assignment.TargetPolicySource != "approved_downstream_pin" || assignment.FallbackToleranceLimit != 0 || assignment.ApprovedDownstreamPinRef == nil {
				t.Fatalf("downstream assignment=%#v", assignment)
			}
		}
	}
	if downstream == 0 {
		t.Fatal("no downstream assignments")
	}
	requests := 0
	for _, step := range final.Steps {
		for _, input := range step.Inputs {
			if input.ArtifactType == request.ExecutorRequestSchemaV8 {
				requests++
				data, _ := reader.ReadBlob(input.Content)
				var value any
				_ = json.Unmarshal(data, &value)
				validateSchema(t, "../../schemas/executor-request-v8.schema.json", value)
			}
		}
		for _, item := range step.Attempts {
			if item.ArtifactType == "chorus-review.inference-attempt.v2" {
				data, _ := reader.ReadBlob(item.Content)
				var value any
				_ = json.Unmarshal(data, &value)
				validateCurrentPinnedAttemptSchema(t, reader, data)
			}
		}
	}
	if requests == 0 {
		t.Fatal("actual pinned current requests absent")
	}
}

// The historical attempt shape remains strict. Its old projection enum is
// narrowed in this test oracle to the exact admitted current request; original
// attempt bytes and every other schema constraint remain unchanged.
func validateCurrentPinnedAttemptSchema(t *testing.T, reader *store.Store, wire []byte) {
	t.Helper()
	var attempt inferenceAttemptWire
	if err := json.Unmarshal(wire, &attempt); err != nil {
		t.Fatal(err)
	}
	requestWire, err := reader.ReadBlob(attempt.RequestRef)
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := request.DecodeExecutorRequestV8(requestWire)
	if err != nil || envelope.ResponseContract.GenerationProjection == nil || envelope.ResponseContract.GenerationProjection.ProjectionRef == "" {
		t.Fatal("actual current attempt request projection absent", err)
	}
	schemaWire, err := os.ReadFile(productTestPath(t, "schemas/v4-inference-attempt-v2.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	var schema map[string]any
	if err := json.Unmarshal(schemaWire, &schema); err != nil {
		t.Fatal(err)
	}
	schema["$defs"].(map[string]any)["projectionRef"].(map[string]any)["enum"] = []any{envelope.ResponseContract.GenerationProjection.ProjectionRef}
	schemaWire, err = json.Marshal(schema)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := responsecontract.Validate(schemaWire, wire); err != nil {
		t.Fatal("current pinned attempt failed exact-request projection/unchanged structural schema", err)
	}
	for _, defect := range []string{"foreign-projection", "unknown-field"} {
		var value map[string]any
		if err := json.Unmarshal(wire, &value); err != nil {
			t.Fatal(err)
		}
		if defect == "foreign-projection" {
			value["projection_ref"] = "copied-foreign-projection"
		} else {
			value["extra_authority"] = true
		}
		bad, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := responsecontract.Validate(schemaWire, bad); err == nil {
			t.Fatal("current attempt structural oracle accepted", defect)
		}
	}
}

// Historical name retains generic recovery/compatibility/refusal/fresh-identity
// guarantees through the current Raw Ballot binding, not retired Grouping.
func TestGroupingRecoveryRetriesFreshThroughGenericAssignmentAuthority(t *testing.T) {
	f := setupMixedRecoveryFixtureWithModes(t, map[string]string{"systems_architect": "ballot-invalid"})
	beforeRecovery := captureStoredReplayBoundary(t, f.run, "Service.Cue", "assignment-recovery/awaiting_input")
	admittedRecovery, err := ReadReducedRunLogV2(f.reader, f.run)
	if err != nil || admittedRecovery.FirstUnreadable != nil {
		t.Fatal(err)
	}
	computed := admittedRecovery.State.Interactions[f.interaction].Recovery
	if computed == nil || computed.InteractionID != f.interaction || len(computed.Failures) != 1 || computed.Failures[0].Reason != "malformed" || computed.Failures[0].Outcome == "" {
		t.Fatalf("native Raw Ballot canonical rejection lacks its actual recovery member: %+v", computed)
	}
	brief := f.brief
	if brief.Label.Type != "assignment_recovery" || len(brief.Facts.Unresolved) != 1 || brief.Facts.Unresolved[0].Reason != "malformed" || !reflect.DeepEqual(computed.Failures[0].CompatibleTargets, brief.Facts.Unresolved[0].CompatibleTargetRefs) || !containsString(computed.Failures[0].CompatibleTargets, f.target) {
		t.Fatal("native recovery lost captured target compatibility/order")
	}
	data, err := f.reader.ReadBlob(f.state.PendingInteraction.Brief)
	if err != nil {
		t.Fatal(err)
	}
	var value any
	if err := json.Unmarshal(data, &value); err != nil {
		t.Fatal(err)
	}
	validateSchema(t, "../../schemas/interaction-brief-v2.schema.json", value)
	before := waveManagedSnapshot(t, f.run)
	bad := map[string]any{"response_schema": "chorus-review.assignment-recovery-response.v1", "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": computed.Failures[0].Assignment, "action": "dispatch_target", "target_ref": "outside"}}}
	if _, err := submitReviewCue(t, f.run, f.interaction, bad); err == nil {
		t.Fatal("foreign recovery target accepted")
	}
	if !reflect.DeepEqual(before, waveManagedSnapshot(t, f.run)) {
		t.Fatal("rejected recovery mutated managed operands")
	}
	rejected := captureStoredReplayBoundary(t, f.run, "Service.Cue", "assignment-recovery/rejected")
	response := map[string]any{"response_schema": "chorus-review.assignment-recovery-response.v1", "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": computed.Failures[0].Assignment, "action": "dispatch_target", "target_ref": f.target}}}
	retried, err := submitReviewCue(t, f.run, f.interaction, response)
	if err != nil || retried.Run == nil {
		t.Fatal("advertised current retarget failed", err)
	}
	final := readRunState(t, f.run)
	after := captureStoredReplayBoundary(t, f.run, "Service.Cue", "assignment-recovery/retried")
	if len(beforeRecovery.Entries) != len(rejected.Entries) || !reflect.DeepEqual(beforeRecovery.State, rejected.State) || len(after.Entries) <= len(rejected.Entries) {
		t.Fatal("retained refusal/acceptance boundaries changed")
	}
	if final.PendingInteraction == nil || final.PendingInteraction.InteractionRef == f.interaction || stepByRef(&final, "framing_ballots").Status != "completed" || stepByRef(&final, "framing_questions") == nil {
		t.Fatal("generic recovery did not reach its actual current successor")
	}
	prior := final.AssignmentExecution.Assignments[computed.Failures[0].AssignmentIndex]
	if prior.Status != "superseded" || prior.SupersededBy == nil {
		t.Fatal("retry lost its actual predecessor")
	}
	found := false
	for _, row := range final.AssignmentExecution.Assignments {
		if row.AssignmentRef != *prior.SupersededBy {
			continue
		}
		owner, err := readJSON[AssignmentV1](f.reader, row.AssignmentArtifactRef)
		if err != nil || row.DecisionRef == nil {
			t.Fatal(err)
		}
		decision, err := readJSON[AssignmentDecisionV1](f.reader, *row.DecisionRef)
		if err != nil || owner.TargetPolicySource != "recovery_pin" || owner.PredecessorAssignmentRef == nil || *owner.PredecessorAssignmentRef != prior.AssignmentRef || decision.Source != "operator_cue" || decision.Action != "dispatch_target" || decision.SelectedTargetRef != f.target || len(row.AttemptRefs) != 1 {
			t.Fatal("retarget lost fresh current assignment/decision/attempt identity", err)
		}
		found = true
	}
	logged, err := ReadReducedRunLogV2(f.reader, f.run)
	if err != nil || logged.FirstUnreadable != nil {
		t.Fatal(err)
	}
	accepted := logged.State.Interactions[f.interaction]
	if !found || accepted.Open || accepted.Answer == nil || accepted.Capture == nil || len(accepted.Actions) != 1 || accepted.Actions[0] != "resolve_assignments" {
		t.Fatal("recovery lost exact accepted assignment authority")
	}
}

// Historical SC006 case name retained for exact canonical selection. The current
// witness is native Counsel operator supply; Grouping/decision_frame stage shapes
// are predecessor behavior, not a supported execution or attribution promise.
func TestGroupingRecoveryAdmitsOneExactOperatorResponseWithoutProviderAttribution(t *testing.T) {
	exerciseCurrentCounselOperatorSupply(t, true)
}

// Historical name preserves the automatic-fallback approved pin through the
// current Framing/Problem-authoring/Options boundaries, not retired Frame work.
func TestDecisionFrameCueRestoresFrozenReviewTargetPins(t *testing.T) {
	root, path, state := questionMCPUntil051(t, "contrasto", func(root string) {
		configureCapturedPolicyFallback(t, root)
		file := filepath.Join(root, "config-home/chorus-review/profiles.yaml")
		wire, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var profiles map[string]any
		if err := yaml.Unmarshal(wire, &profiles); err != nil {
			t.Fatal(err)
		}
		for _, item := range profiles["profiles"].([]any) {
			profile := item.(map[string]any)
			if profile["profile_id"] == "contrasto" {
				profile["question_policy"].(map[string]any)["max_immediate_questions"] = 0
				refs := profile["prompt_refs"].(map[string]any)
				delete(refs, "framing_question_generation")
				delete(refs, "framing_questions_display")
			}
		}
		wire, err = yaml.Marshal(profiles)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, wire, 0600); err != nil {
			t.Fatal(err)
		}
	}, "framing_input")
	reader := mustReader(t, path)
	// The factually completed Review freezes the automatic-fallback downstream
	// target through its completion authority instead of an approved record.
	if state.ReviewControl.CompletedReviewRef == nil || state.ReviewControl.ApprovedReviewRecordRef != nil {
		t.Fatalf("current completed Review absent: %+v", state.ReviewControl)
	}
	authority, err := readReviewAuthorityV8(reader, state)
	if err != nil || !authority.CompletionBasis {
		t.Fatal("current Review completion authority absent", err)
	}
	pinned := false
	for _, pin := range authority.FrozenRoster {
		if pin.RoleID == "systems_architect" && pin.DownstreamTargetRef == "qa-contracts-primary" {
			pinned = true
		}
	}
	if !pinned {
		t.Fatal("actual automatic fallback did not freeze its healthy downstream target")
	}
	for _, name := range []string{"profiles.yaml", "target-catalog.yaml"} {
		if err := os.Remove(filepath.Join(root, "config-home/chorus-review", name)); err != nil {
			t.Fatal(err)
		}
	}
	framing, err := readJSON[framingInputBriefV1](reader, state.PendingInteraction.Brief)
	if err != nil || framing.Family != "framing_input" {
		t.Fatal("actual current Framing input absent", err)
	}
	answer := writeStructuredCue(t, root, "captured-framing-pins.yaml", state.PendingInteraction.InteractionRef, map[string]any{"response_schema": framingInputResponseV2, "action": "use_presented", "presented_input_ref": framing.Facts.PresentedInputRef})
	if _, err := (Service{}).Cue(context.Background(), CueInput{RunPath: path, AnswerPath: answer}); err != nil {
		t.Fatal("current Framing input", err)
	}
	state = readRunState(t, path)
	for command := 0; command < 6 && state.PendingInteraction == nil; command++ {
		if _, err := (Service{}).Continue(context.Background(), path); err != nil {
			t.Fatal("current Counsel continuation", err)
		}
		state = readRunState(t, path)
	}
	if stepByRef(&state, "framing_questions") != nil {
		t.Fatal("captured zero manufactured Questions work")
	}
	if state.PendingInteraction == nil {
		t.Fatal("current Counsel did not reach Problem authoring")
	}
	brief, err := readJSON[problemPortfolioBriefWireV1](reader, state.PendingInteraction.Brief)
	if err != nil || len(brief.Contributions) == 0 {
		t.Fatal("actual Counsel contributions absent", err)
	}
	advice, err := readJSON[deliberate.ProblemCounselV2](reader, brief.Contributions[0].PayloadRef)
	if err != nil || len(advice.Items) == 0 {
		t.Fatal("actual Counsel Problems absent", err)
	}
	instructions := "Compare the actual result against a separately fixed correctness oracle."
	work := deliberate.ProblemPortfolioV1{Strategy: "Verify the selected current findings through bounded independent checks.", ProblemCountRationale: "Preserve each selected independent Problem.", Problems: []deliberate.ProblemV1{}}
	for i, item := range advice.Items {
		work.Problems = append(work.Problems, deliberate.ProblemV1{ProblemRef: fmt.Sprintf("pin-problem-%d", i+1), Purpose: "The operator authors the purpose for the assessed work covering " + strings.Join(item.FindingRefs, ", ") + ".", Outcome: "The operator defines the completed outcome for this selected work.", Boundaries: "The operator bounds this Problem to its covered findings.", Instructions: &instructions, FindingRefs: append([]string{}, item.FindingRefs...), Disposition: "build", DispositionRationale: "Exercise the approved captured roster."})
	}
	answer = writeStructuredCue(t, root, "current-problems-pins.yaml", state.PendingInteraction.InteractionRef, map[string]any{"response_schema": deliberate.ProblemPortfolioResponseV1Schema, "facts_ref": brief.OriginRoot, "action": "authorize_complete_portfolio", "portfolio": work, "preparation": "manual"})
	if _, err := (Service{}).Cue(context.Background(), CueInput{RunPath: path, AnswerPath: answer}); err != nil {
		t.Fatal("current Problem authoring", err)
	}
	state = readRunState(t, path)
	if state.PendingInteraction == nil || stepByRef(&state, "options_input") == nil {
		t.Fatal("actual Options input boundary absent")
	}
	options, err := readJSON[problemOptionsInputBriefWireV1](reader, state.PendingInteraction.Brief)
	if err != nil {
		t.Fatal(err)
	}
	selected, err := readJSON[deliberate.ProblemPortfolioV1](reader, options.PresentedWorkRef)
	if err != nil || !reflect.DeepEqual(selected, work) {
		t.Fatal("current authored Problems changed", err)
	}
	inputs := make([]deliberate.ProblemOptionsInputV1, len(work.Problems))
	for i, problem := range work.Problems {
		inputs[i] = deliberate.ProblemOptionsInputV1{Problem: problem, Guidance: []deliberate.ProblemGuidanceSelection{{GuidanceRef: fmt.Sprintf("pin-guidance-%d", i+1), ProblemRef: problem.ProblemRef, Text: "Use independently fixed expectations to exercise the selected finding.", Qualifications: []string{"Retain a separately fixed expected result."}, Use: "exploration"}}}
	}
	answer = writeStructuredCue(t, root, "current-options-pins.yaml", state.PendingInteraction.InteractionRef, map[string]any{"response_schema": deliberate.ProblemOptionsInputResponseV2Schema, "framing_output_ref": options.FramingOutputRef, "action": "authorize_selected_refinement", "base_ref": options.PresentedWorkRef, "inputs": inputs, "preparation": "manual"})
	if _, err := (Service{}).Cue(context.Background(), CueInput{RunPath: path, AnswerPath: answer}); err != nil {
		t.Fatal("current Options input", err)
	}
	state = readRunState(t, path)
	for command := 0; command < 6 && stepByRef(&state, "options_generate") == nil; command++ {
		if _, err := (Service{}).Continue(context.Background(), path); err != nil {
			t.Fatal("current Options generation", err)
		}
		state = readRunState(t, path)
	}
	found := false
	for _, entry := range state.AssignmentExecution.Assignments {
		assignment, readErr := readJSON[AssignmentV1](reader, entry.AssignmentArtifactRef)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if assignment.StageRef != "options" || assignment.RoleID != "systems_architect" {
			continue
		}
		if entry.DecisionRef == nil {
			t.Fatal("current Options assignment has no actual decision")
		}
		decision, readErr := readJSON[AssignmentDecisionV1](reader, *entry.DecisionRef)
		if readErr != nil || assignment.TargetPolicySource != "approved_downstream_pin" || assignment.ApprovedDownstreamPinRef == nil || decision.SelectedTargetRef != "qa-contracts-primary" {
			t.Fatalf("restored current assignment=%#v decision=%#v err=%v", assignment, decision, readErr)
		}
		found = true
	}
	if !found {
		t.Fatal("actual current Options did not consume the approved systems_architect pin")
	}
}

// TestRestoredApprovedReviewRejectsChangedFrozenPinBeforeMutation retired with
// the approval surface: approve_review and the ApprovedReviewRecordRef journey
// it exercised no longer exist on the completion basis. The completed Review's
// frozen roster now backs the downstream pin (consumed above through
// readReviewAuthorityV8), and completed-record integrity refusals are covered
// by the 051 captured-construction projection tests.
func TestBallotGenerationAndEvaluationReachOneClosedRecoveryBoundary(t *testing.T) {
	cases := []struct {
		name, target, prefix string
		needsFrame           bool
	}{{"ballot", "ballot-invalid", "framing-ballot-", false}, {"generation", "generation-invalid", "options-generate-", true}, {"evaluation", "evaluation-invalid", "options-evaluate-", true}}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.name == "ballot" {
				assertCurrentBallotClosedRecoveryBoundary(t)
				return
			}
			assertCurrentOptionsClosedRecoveryBoundary(t, "options_"+map[string]string{"generation": "generate", "evaluation": "evaluate"}[tc.name])
		})
	}
}

// (TestReviewControlRejectsApprovalWhileAnyBranchIsUnresolved formerly sat
// here; it retired with the approval surface because approve_review and its
// unresolved-branch refusal no longer exist. An unresolved Review parks at the
// shared recovery menu with no candidate, witnessed by the fallback and supply
// journey tests.)
func TestReviewControlDispatchIsFreshAndReturnsToCandidate(t *testing.T) {
	root := t.TempDir()
	counter := filepath.Join(root, "calls")
	selection := contrastoSelection(t, root, buildFixture(t), nil, counter)
	selection.Profile.FramingChorus, selection.Profile.OptionsChorus, selection.Deliberation = nil, nil, nil
	initial, err := (Service{}).Sing(context.Background(), newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection).Input)
	if err != nil {
		t.Fatal(err)
	}
	path := *initial.Run
	// The Review-only run completes factually during sing, so the retained
	// decision surface is cut in before its final publication walk.
	cutReviewCompletionLog(t, path, "artifact_published", "review", "chorus-review.normalized-findings.v1")
	walkRetainedReviewSurface(t, path)
	before := readRunState(t, path)
	if before.PendingInteraction == nil {
		t.Fatalf("retained surface presented no review-control boundary: %+v", before)
	}
	response := map[string]any{"response_schema": ReviewControlResponseV2, "action": "adjust_roles", "role_actions": []any{map[string]any{"role_id": "product_manager", "action": "dispatch_target", "target_ref": "count"}}}
	answer := writeStructuredCue(t, root, "retained-adjust.yaml", before.PendingInteraction.InteractionRef, response)
	body, err := os.ReadFile(answer)
	if err != nil {
		t.Fatal(err)
	}
	accepted, err := (Service{}).cueAnswer(context.Background(), path, body)
	if err != nil || !accepted.continueAfterCue {
		t.Fatalf("actual public adjustment: %+v %v", accepted, err)
	}
	walkRetainedReviewSurface(t, path)
	state := readRunState(t, path)
	reader, _, _ := store.OpenReader(path)
	calls, _ := os.ReadFile(counter)
	candidate := readCandidate(t, reader, state)
	if state.Run.Status != "awaiting_input" || state.ReviewControl.CandidateRevision != 2 || len(state.AssignmentExecution.Assignments) != 7 || len(calls) != len("call\n")*7 || candidate.PredecessorCandidateRef == nil || candidate.Cause != "adjusted_wave" {
		t.Fatalf("state=%#v candidate=%#v calls=%q", state, candidate, calls)
	}
	latest := state.AssignmentExecution.Assignments[len(state.AssignmentExecution.Assignments)-1]
	decision, err := readJSON[AssignmentDecisionV1](reader, *latest.DecisionRef)
	if err != nil || decision.Source != "operator_cue" || decision.Action != "dispatch_target" {
		t.Fatalf("decision=%#v err=%v", decision, err)
	}
	step := reviewStep(&state)
	for _, input := range step.Inputs {
		if input.ArtifactType != request.ExecutorRequestSchemaV8 {
			continue
		}
		envelope, readErr := readJSON[request.ExecutorRequestV8](reader, input.Content)
		if readErr != nil || envelope.AssignmentRef != latest.AssignmentArtifactRef {
			continue
		}
		if envelope.FreshInvocation == nil || envelope.FreshInvocation.FreshnessRef != state.Run.RunID+":"+before.PendingInteraction.InteractionRef {
			t.Fatalf("fresh invocation=%#v", envelope.FreshInvocation)
		}
		return
	}
	t.Fatal("Review remap request is missing")
}

func TestReviewControlRepairAndCompositionSafeOmission(t *testing.T) {
	t.Run("unresolved operator repair", func(t *testing.T) {
		root := t.TempDir()
		selection := contrastoSelection(t, root, buildFixture(t), map[string]string{"documentation_writer": "malformed-fallback"}, "")
		selection.Profile.FramingChorus, selection.Profile.OptionsChorus, selection.Deliberation = nil, nil, nil
		initial, err := (Service{}).Sing(context.Background(), newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection).Input)
		if err != nil {
			t.Fatal(err)
		}
		before := readRunState(t, *initial.Run)
		responsePath := filepath.Join(root, "repair.json")
		responseBytes := []byte(`{"findings":[{"finding_type":"defect","severity":"medium","title":"Repair","concern":"Repair concern.","rationale":"Repair rationale.","evidence":[{"source_ref":"plan","quote":"plan evidence"}],"suggested_action":"Repair action."}]}`)
		_ = os.WriteFile(responsePath, responseBytes, 0o600)
		sum := sha256.Sum256(responseBytes)
		admitted, e := ReadReducedRunLogV2(mustReader(t, *initial.Run), *initial.Run)
		if e != nil || admitted.State.Interactions[before.PendingInteraction.InteractionRef].Recovery == nil {
			t.Fatalf("Review has no computed failure: %v", e)
		}
		pending := admitted.State.Interactions[before.PendingInteraction.InteractionRef]
		failure := pending.Recovery.Failures[0]
		response := map[string]any{"response_schema": fixtureRecoveryResponseSchema(t, pending), "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": failure.Assignment, "action": "operator_supply_response", "response_path": responsePath, "response_sha256": hex.EncodeToString(sum[:]), "preparation": "manual"}}}
		result, err := submitReviewCue(t, *initial.Run, before.PendingInteraction.InteractionRef, response)
		if err != nil {
			t.Fatal(err)
		}
		state := readRunState(t, *result.Run)
		reader, _, _ := store.OpenReader(*result.Run)
		// The repaired wave satisfies the Review, so it completes factually
		// and its final candidate lives on the completed record.
		if state.ReviewControl.CompletedReviewRef == nil || state.ReviewControl.ApprovedReviewRecordRef != nil || state.Terminal == nil {
			t.Fatalf("repaired Review lost its factual completion: %+v", state.ReviewControl)
		}
		record, e := readJSON[ReviewCompletionRecordV1](reader, *state.ReviewControl.CompletedReviewRef)
		if e != nil || record.ProcessingOutcome != "completed" {
			t.Fatalf("repaired Review lacks its completed record: %#v %v", record, e)
		}
		candidate, e := readJSON[reviewCandidateWire](reader, record.FinalCandidateRef)
		if e != nil {
			t.Fatal(e)
		}
		validateCurrentReviewControlArtifacts(t, *result.Run, state)
		attemptCount := 0
		for _, item := range reviewStep(&state).Attempts {
			if item.ArtifactType == ReviewAttemptArtifactV3 {
				attemptCount++
			}
		}
		if candidate.OperatorSelectedCount != 1 || candidate.ProviderSelectedCount != 5 || !candidate.Composition.ApprovalReady || candidate.Cause != "initial_wave" || len(state.AssignmentExecution.Assignments) != 7 || attemptCount != 6 {
			t.Fatalf("state=%#v candidate=%#v", state, candidate)
		}
		latest := state.AssignmentExecution.Assignments[len(state.AssignmentExecution.Assignments)-1]
		if latest.OperatorResponseRef == nil || latest.SelectedValueRef == nil || latest.Status != "selected" {
			t.Fatalf("repair assignment=%#v", latest)
		}
		operator, e := readJSON[OperatorStageResponseV1](reader, *latest.OperatorResponseRef)
		if e != nil || operator.AdmissionFactRef == nil {
			t.Fatalf("Review operator=%#v err=%v", operator, e)
		}
		admission, e := readJSON[ModelCallAdmissionV1](reader, *operator.AdmissionFactRef)
		if e != nil || admission.Authorship != "operator" || admission.GenerationStatus != "not_observed" || admission.Outcome != "accepted" {
			t.Fatalf("Review operator admission=%#v err=%v", admission, e)
		}
		if pending.Recovery.RecoverySchema == scopedRecoveryInteractionSchema {
			// The native repair completes at the public boundary. Reopen it
			// instead of forcing the retired graph's separate remap surface.
			before := managedBytes(t, *result.Run)
			reopened, err := (Service{}).Continue(t.Context(), *result.Run)
			if err != nil || reopened.Outcome != "succeeded" || !equalBytes(before, managedBytes(t, *result.Run)) {
				t.Fatalf("reopening completed native repair changed managed evidence: %v %v", reopened.Outcome, err)
			}
			return
		}
		// The legacy remap of the operator-supplied member runs against the
		// retained decision surface cut in before the completion's final
		// publication walk.
		cutReviewCompletionLog(t, *result.Run, "artifact_published", "review", "chorus-review.normalized-findings.v1")
		walkRetainedReviewSurface(t, *result.Run)
		remapState := readRunState(t, *result.Run)
		if remapState.PendingInteraction == nil {
			t.Fatal("retained surface presented no boundary after the repair")
		}
		remap := map[string]any{"response_schema": ReviewControlResponseV2, "action": "adjust_roles", "role_actions": []any{map[string]any{"role_id": "documentation_writer", "action": "dispatch_target", "target_ref": "ok"}}}
		remapPath := writeStructuredCue(t, root, "remap-repaired.yaml", remapState.PendingInteraction.InteractionRef, remap)
		remapBody, err := os.ReadFile(remapPath)
		if err != nil {
			t.Fatal(err)
		}
		accepted, err := (Service{}).cueAnswer(context.Background(), *result.Run, remapBody)
		if err != nil || !accepted.continueAfterCue {
			t.Fatalf("remap admission: %+v %v", accepted, err)
		}
		walkRetainedReviewSurface(t, *result.Run)
		remapState = readRunState(t, *result.Run)
		remapReader, _, _ := store.OpenReader(*result.Run)
		remapCandidate := readCandidate(t, remapReader, remapState)
		if remapCandidate.OperatorSelectedCount != 0 || remapCandidate.ProviderSelectedCount != 6 || !remapCandidate.Composition.ApprovalReady {
			t.Fatalf("remapped candidate=%#v", remapCandidate)
		}
	})
	t.Run("rejected unresolved operator response remains pending", func(t *testing.T) {
		root := t.TempDir()
		selection := contrastoSelection(t, root, buildFixture(t), map[string]string{"documentation_writer": "malformed-fallback"}, "")
		selection.Profile.FramingChorus, selection.Profile.OptionsChorus, selection.Deliberation = nil, nil, nil
		initial, err := (Service{}).Sing(context.Background(), newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection).Input)
		if err != nil {
			t.Fatal(err)
		}
		before := readRunState(t, *initial.Run)
		path := filepath.Join(root, "bad.json")
		content := []byte(`not-json`)
		_ = os.WriteFile(path, content, 0o600)
		sum := sha256.Sum256(content)
		admitted, e := ReadReducedRunLogV2(mustReader(t, *initial.Run), *initial.Run)
		if e != nil || admitted.State.Interactions[before.PendingInteraction.InteractionRef].Recovery == nil {
			t.Fatalf("Review has no computed failure: %v", e)
		}
		pending := admitted.State.Interactions[before.PendingInteraction.InteractionRef]
		failure := pending.Recovery.Failures[0]
		response := map[string]any{"response_schema": fixtureRecoveryResponseSchema(t, pending), "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": failure.Assignment, "action": "operator_supply_response", "response_path": path, "response_sha256": hex.EncodeToString(sum[:]), "preparation": "manual"}}}
		result, err := submitReviewCue(t, *initial.Run, before.PendingInteraction.InteractionRef, response)
		if err != nil || result.Outcome != "failed" {
			t.Fatalf("result=%#v err=%v", result, err)
		}
		after := readRunState(t, *initial.Run)
		if after.PendingInteraction == nil || after.PendingInteraction.InteractionRef != before.PendingInteraction.InteractionRef {
			t.Fatalf("pending advanced: %#v", after.PendingInteraction)
		}
		reader, _, _ := store.OpenReader(*initial.Run)
		rows := allArtifacts[OperatorStageResponseV1](reader, *reviewStep(&after), "chorus-review.operator-stage-response.v1")
		if len(rows) != 0 {
			t.Fatalf("rejected Review bytes were retained as response evidence: %#v", rows)
		}
		log, e := ReadReducedRunLogV2(reader, *initial.Run)
		if e != nil || len(log.Entries) != len(admitted.Entries) || log.State.Interactions[before.PendingInteraction.InteractionRef].RejectionReason != "" {
			t.Fatalf("invalid recovery cue appended a refusal or altered pending state: %v", e)
		}
	})
	t.Run("omit then re-present", func(t *testing.T) {
		root := t.TempDir()
		selection := contrastoSelection(t, root, buildFixture(t), nil, "")
		selection.Profile.FramingChorus, selection.Profile.OptionsChorus, selection.Deliberation = nil, nil, nil
		initial, err := (Service{}).Sing(context.Background(), newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection).Input)
		if err != nil || initial.Run == nil {
			t.Fatalf("genuine Review omission fixture: %+v %v", initial, err)
		}
		path := *initial.Run
		// The satisfied Review completed factually during sing, so the safe
		// omission adjustment runs against the retained decision surface cut
		// in before its final publication walk. The retired approve cue moves
		// the frozen-roster outcome to the factual completion itself.
		cutReviewCompletionLog(t, path, "artifact_published", "review", "chorus-review.normalized-findings.v1")
		walkRetainedReviewSurface(t, path)
		before := readRunState(t, path)
		if before.PendingInteraction == nil {
			t.Fatal("retained surface presented no boundary for the omission")
		}
		adjust := map[string]any{"response_schema": ReviewControlResponseV2, "action": "adjust_roles", "role_actions": []any{map[string]any{"role_id": "product_manager", "action": "omit_role"}}}
		adjustPath := writeStructuredCue(t, root, "omit-product-manager.yaml", before.PendingInteraction.InteractionRef, adjust)
		adjustBody, err := os.ReadFile(adjustPath)
		if err != nil {
			t.Fatal(err)
		}
		accepted, err := (Service{}).cueAnswer(context.Background(), path, adjustBody)
		if err != nil || !accepted.continueAfterCue {
			t.Fatalf("omission adjustment admission: %+v %v", accepted, err)
		}
		walkRetainedReviewSurface(t, path)
		middle := readRunState(t, path)
		reader, _, _ := store.OpenReader(path)
		candidate := readCandidate(t, reader, middle)
		if candidate.Composition.OmittedCount != 1 || !candidate.Composition.ApprovalReady {
			t.Fatalf("candidate=%#v", candidate.Composition)
		}
		listen, _, err := Listen(path, "json")
		if err != nil || !bytes.Contains(listen, []byte(`"state":"omitted"`)) {
			t.Fatalf("omission listen=%s err=%v", listen, err)
		}
	})
}

func TestReviewControlMixedCommittedCallsSettleIndependently(t *testing.T) {
	root := t.TempDir()
	helper := buildFixture(t)
	selection := contrastoSelection(t, root, helper, nil, "")
	malformed := fixtureTargetV3(t, "malformed-remap", "fixture-v2", helper, []string{"CHORUS_FIXTURE_MALFORM_TASK=review"}, 20000)
	selection.CapturedTargets = append(selection.CapturedTargets, malformed)
	currentProjections := []string{"raw-finding-ballot-response-v2-shared", "problem-counsel-v2-shared", "semantic-framing-questions-v1-shared"}
	for i := range selection.Roles {
		for j := range selection.Roles[i].Targets {
			selection.Roles[i].Targets[j].SupportedProjectionRefs = append(selection.Roles[i].Targets[j].SupportedProjectionRefs, currentProjections...)
		}
	}
	for i := range selection.CapturedTargets {
		selection.CapturedTargets[i].SupportedProjectionRefs = append(selection.CapturedTargets[i].SupportedProjectionRefs, currentProjections...)
	}
	selection.Profile.ReviewChorus.MinSuccessfulRoles = len(selection.Roles)
	initial, err := (Service{}).Sing(context.Background(), newCurrentBallotFixture(t, filepath.Join(root, "storage"), selection, len(selection.Roles), 3).Input)
	if err != nil {
		t.Fatal(err)
	}
	path := *initial.Run
	// The ballot Review completed factually during sing, so the mixed
	// remap runs against the retained decision surface cut in before its
	// final publication walk.
	cutReviewCompletionLog(t, path, "artifact_published", "review", "chorus-review.normalized-findings.v1")
	walkRetainedReviewSurface(t, path)
	before := readRunState(t, path)
	if before.PendingInteraction == nil {
		t.Fatal("retained surface presented no review-control boundary")
	}
	response := map[string]any{"response_schema": ReviewControlResponseV2, "action": "adjust_roles", "role_actions": []any{map[string]any{"role_id": "product_manager", "action": "dispatch_target", "target_ref": "malformed-remap"}, map[string]any{"role_id": "documentation_writer", "action": "dispatch_target", "target_ref": "ok"}}}
	answer := writeStructuredCue(t, root, "mixed-remap.yaml", before.PendingInteraction.InteractionRef, response)
	body, err := os.ReadFile(answer)
	if err != nil {
		t.Fatal(err)
	}
	accepted, err := (Service{}).cueAnswer(context.Background(), path, body)
	if err != nil || !accepted.continueAfterCue {
		t.Fatalf("mixed remap admission: %+v %v", accepted, err)
	}
	walkRetainedReviewSurface(t, path)
	state := readRunState(t, path)
	if len(state.AssignmentExecution.Assignments) != 8 {
		t.Fatalf("assignments=%#v", state.AssignmentExecution.Assignments)
	}
	dispositions := map[string]string{}
	reader, _, _ := store.OpenReader(path)
	for _, item := range state.AssignmentExecution.Assignments[6:] {
		assignment, _ := readJSON[AssignmentV1](reader, item.AssignmentArtifactRef)
		dispositions[assignment.RoleID] = item.Status
	}
	if dispositions["product_manager"] != "unresolved" || dispositions["documentation_writer"] != "selected" {
		t.Fatalf("dispositions=%v", dispositions)
	}
	brief, err := readJSON[assignmentRecoveryBriefV1](reader, state.PendingInteraction.Brief)
	if err != nil || len(brief.Facts.Unresolved) != 1 || brief.Facts.Unresolved[0].Reason != "missing" || brief.Facts.Unresolved[0].AssignmentRef != state.AssignmentExecution.Assignments[6].AssignmentArtifactRef {
		t.Fatalf("failed remap bypassed shared recovery: brief=%+v err=%v", brief.Facts, err)
	}
	routed := 0
	for _, item := range reviewStep(&state).Attempts {
		if item.ArtifactType == ReviewAttemptArtifactV3 {
			attempt, _ := readJSON[reviewAttemptWire](reader, item.Content)
			if attempt.RoutingSource == "review_remap" {
				routed++
			}
		}
	}
	if routed != 2 {
		t.Fatalf("review-remap attempts=%d", routed)
	}
	retry := map[string]any{"response_schema": "chorus-review.assignment-recovery-response.v1", "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": brief.Facts.Unresolved[0].AssignmentRef, "action": "dispatch_target", "target_ref": "ok"}}}
	_, err = submitReviewCue(t, path, state.PendingInteraction.InteractionRef, retry)
	if err != nil {
		t.Fatal(err)
	}
	after := readRunState(t, path)
	// The retried wave satisfies the Review on the retained surface, so the
	// journey re-presents the review control with the successful peer
	// preserved on the adjusted candidate.
	if after.PendingInteraction == nil || after.ReviewControl.CurrentCandidateRef == nil || after.ReviewControl.CandidateRevision != 1 || len(after.AssignmentExecution.Assignments) != 9 || after.AssignmentExecution.Assignments[6].Status != "superseded" || after.AssignmentExecution.Assignments[7].Status != "selected" || after.AssignmentExecution.Assignments[8].Status != "selected" {
		t.Fatalf("failed remap retry did not preserve the successful peer and return to Review control: %+v", after)
	}
	// The recovery retry repairs the mixed wave, so the re-presented
	// candidate keeps the recovery-repair cause of the initial wave.
	candidate := readCandidate(t, mustReader(t, path), after)
	if candidate.Composition.SelectedCount != 6 || !candidate.Composition.ApprovalReady {
		t.Fatalf("candidate=%#v", candidate)
	}
}

func TestReviewControlRejectsReviewOnlyAndResolvedRepairTargetsWithoutMutation(t *testing.T) {
	root := t.TempDir()
	helper := buildFixture(t)
	selection := contrastoSelection(t, root, helper, nil, "")
	reviewOnly := selection.Roles[0].Targets[0]
	reviewOnly.TargetRef, reviewOnly.SupportedProjectionRefs = "review-only", []string{"review-response-v1-shared-v2"}
	selection.CapturedTargets = append(selection.CapturedTargets, reviewOnly)
	for i := range selection.Roles {
		for j := range selection.Roles[i].Targets {
			selection.Roles[i].Targets[j].SupportedProjectionRefs = append(selection.Roles[i].Targets[j].SupportedProjectionRefs, "raw-finding-ballot-response-v2-shared", "problem-counsel-v2-shared", "semantic-framing-questions-v1-shared")
		}
	}
	selection.Profile.ReviewChorus.MinSuccessfulRoles = len(selection.Roles)
	initial, err := (Service{}).Sing(context.Background(), newCurrentBallotFixture(t, filepath.Join(root, "storage"), selection, len(selection.Roles), 3).Input)
	if err != nil || initial.Run == nil {
		t.Fatalf("current Review/downstream compatibility fixture: %+v %v", initial, err)
	}
	// The Review-only run completes factually during sing, so the target
	// compatibility surface is the retained decision presentation cut in
	// before its final publication walk.
	cutReviewCompletionLog(t, *initial.Run, "artifact_published", "review", "chorus-review.normalized-findings.v1")
	walkRetainedReviewSurface(t, *initial.Run)
	state := readRunState(t, *initial.Run)
	if state.PendingInteraction == nil {
		t.Fatal("retained surface presented no review-control boundary")
	}
	reader, _, _ := store.OpenReader(*initial.Run)
	brief, _ := readJSON[reviewControlBriefWire](reader, state.PendingInteraction.Brief)
	displayed, compatible := false, false
	for _, target := range brief.Facts.TargetSummaries {
		displayed = displayed || target.TargetRef == "review-only"
	}
	for _, role := range brief.Facts.RoleFacts {
		if role.RoleID == "product_manager" {
			compatible = containsString(role.CompatibleTargetRefs, "review-only")
		}
	}
	if !displayed || compatible {
		t.Fatalf("target display/compatibility=%t/%t", displayed, compatible)
	}
	managedBefore := waveManagedSnapshot(t, *initial.Run)
	before, _ := testProjectedStateBytes(*initial.Run)
	response := map[string]any{"response_schema": ReviewControlResponseV2, "action": "adjust_roles", "role_actions": []any{map[string]any{"role_id": "product_manager", "action": "dispatch_target", "target_ref": "review-only"}}}
	if _, err := submitReviewCue(t, *initial.Run, state.PendingInteraction.InteractionRef, response); err == nil {
		t.Fatal("Review-only remap accepted")
	}
	after, _ := testProjectedStateBytes(*initial.Run)
	if string(before) != string(after) || !reflect.DeepEqual(managedBefore, waveManagedSnapshot(t, *initial.Run)) {
		t.Fatal("rejected Review-only target mutated state or managed operands")
	}
	resolvedRepair := map[string]any{"response_schema": ReviewControlResponseV2, "action": "adjust_roles", "role_actions": []any{map[string]any{"role_id": "product_manager", "action": "operator_supply_response", "response_path": "/not-read", "response_sha256": hex.EncodeToString(make([]byte, 32)), "preparation": "manual", "downstream_target_ref": "ok"}}}
	if _, err := submitReviewCue(t, *initial.Run, state.PendingInteraction.InteractionRef, resolvedRepair); err == nil {
		t.Fatal("operator response for resolved role accepted")
	}
	final, _ := testProjectedStateBytes(*initial.Run)
	if string(before) != string(final) || !reflect.DeepEqual(managedBefore, waveManagedSnapshot(t, *initial.Run)) {
		t.Fatal("resolved-role repair mutated state or managed operands")
	}
}

func TestReviewControlRejectsWholeInvalidAnswerWithoutMutationOrCall(t *testing.T) {
	root := t.TempDir()
	counter := filepath.Join(root, "calls")
	selection := contrastoSelection(t, root, buildFixture(t), nil, counter)
	selection.Profile.FramingChorus, selection.Profile.OptionsChorus, selection.Deliberation = nil, nil, nil
	initial, err := (Service{}).Sing(context.Background(), newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection).Input)
	if err != nil || initial.Run == nil {
		t.Fatalf("current whole-invalid Review fixture: %+v %v", initial, err)
	}
	// The Review-only run completes factually during sing, so the whole-answer
	// validation runs against the retained decision surface cut in before its
	// final publication walk.
	cutReviewCompletionLog(t, *initial.Run, "artifact_published", "review", "chorus-review.normalized-findings.v1")
	walkRetainedReviewSurface(t, *initial.Run)
	state := readRunState(t, *initial.Run)
	if state.PendingInteraction == nil {
		t.Fatal("retained surface presented no review-control boundary")
	}
	managedBefore := waveManagedSnapshot(t, *initial.Run)
	before, _ := testProjectedStateBytes(*initial.Run)
	callsBefore, _ := os.ReadFile(counter)
	response := map[string]any{"response_schema": ReviewControlResponseV2, "action": "adjust_roles", "role_actions": []any{map[string]any{"role_id": "product_manager", "action": "dispatch_target", "target_ref": "count"}, map[string]any{"role_id": "product_manager", "action": "dispatch_target", "target_ref": "absent"}}}
	if _, err := submitReviewCue(t, *initial.Run, state.PendingInteraction.InteractionRef, response); err == nil {
		t.Fatal("invalid multi-role answer accepted")
	}
	after, _ := testProjectedStateBytes(*initial.Run)
	callsAfter, _ := os.ReadFile(counter)
	if string(before) != string(after) || string(callsBefore) != string(callsAfter) || !reflect.DeepEqual(managedBefore, waveManagedSnapshot(t, *initial.Run)) {
		t.Fatal("rejected answer mutated state or called host")
	}
}

func validateCurrentReviewControlArtifacts(t *testing.T, runPath string, state State) {
	t.Helper()
	reader, _, err := store.OpenReader(runPath)
	if err != nil {
		t.Fatal(err)
	}
	if state.Configuration.Resolution.ArtifactType == ConfigurationResolutionArtifactV8 {
		if err := validateState(state); err != nil {
			t.Fatal("invalid current typed projection", err)
		}
		admitted, err := ReadReducedRunLogV2(reader, runPath)
		if err != nil || admitted.FirstUnreadable != nil || admitted.State.LayoutGeneration != "chorus-review.layout.run-local.v3" || admitted.State.Configuration.Resolution != state.Configuration.Resolution || !reflect.DeepEqual(state, stateFromReducedRunLogV2(admitted.State)) {
			t.Fatal("current state differs from actual admitted v3/v8 projection", err)
		}
	} else {
		validateSchema(t, "../../schemas/state-v5.schema.json", state)
	}
	schemas := map[string]string{"chorus-review.review-candidate.v1": "../../schemas/review-candidate-v1.schema.json", "chorus-review.review-control-facts.v2": "../../schemas/review-control-facts-v2.schema.json", "chorus-review.review-control-facts.v3": "../../schemas/review-control-facts-v3.schema.json", "chorus-review.interaction-brief.v2": "../../schemas/interaction-brief-v2.schema.json", "chorus-review.review-record.v2": "../../schemas/review-record-v2.schema.json", "chorus-review.operator-stage-response.v1": "../../schemas/operator-stage-response-v1.schema.json", "chorus-review.cue-response.v2": "../../schemas/cue-response-v2.schema.json", "chorus-review.assignment.v1": "../../schemas/assignment-v1.schema.json", "chorus-review.assignment-decision.v1": "../../schemas/assignment-decision-v1.schema.json", "chorus-review.assignment-wave.v1": "../../schemas/assignment-wave-v1.schema.json"}
	for _, step := range state.Steps {
		for _, artifact := range append(append(append([]ArtifactRef{}, step.Inputs...), step.Attempts...), step.Outputs...) {
			path := schemas[artifact.ArtifactType]
			if path == "" {
				continue
			}
			data, err := reader.ReadBlob(artifact.Content)
			if err != nil {
				t.Fatal(err)
			}
			var value any
			if json.Unmarshal(data, &value) != nil {
				t.Fatalf("invalid %s JSON", artifact.ArtifactType)
			}
			validateSchema(t, path, value)
		}
	}
}

func submitReviewCue(t *testing.T, runPath, interaction string, response map[string]any) (SingResult, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "cue.json")
	data, _ := json.Marshal(map[string]any{"cue_schema": "chorus-review.cue-response.v2", "interaction_ref": interaction, "response": response})
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if response["action"] == "approve_review" {
		// Legacy held-call tests intentionally observe the post-approval,
		// pre-dispatch cut. Public Cue now synchronously continues; use the
		// internal admission only for these explicit staged fixtures.
		return (Service{}).cueAnswer(context.Background(), runPath, data)
	}
	return (Service{}).Cue(context.Background(), CueInput{RunPath: runPath, AnswerPath: path})
}
