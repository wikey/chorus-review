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
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/buildinfo"
	"github.com/wikey/chorus-review/internal/store"
)

// This fresh-run process oracle owns the v3 Review roster boundary. The old
// Grouping/ballot/Options process chain is intentionally not projected into a
// new Review-only run; those families acquire their own oracles in S03–S08.
func testV8ReviewProcessCapturedCapacityAndDrift(t *testing.T) {
	root := t.TempDir()
	source := productTestPath(t, ".")
	command := exec.Command("git", "rev-parse", "HEAD")
	command.Dir = source
	raw, err := command.Output()
	if err != nil {
		t.Fatal(err)
	}
	release := buildinfo.Identity{Version: "v0.0.0-spec047-review-process", Commit: strings.TrimSpace(string(raw)), OperatingSystem: runtime.GOOS, Architecture: runtime.GOARCH}
	binary := filepath.Join(root, "candidate")
	command = exec.Command("go", "build", "-p=1", "-buildvcs=false", "-trimpath", "-ldflags", fmt.Sprintf("-X github.com/wikey/chorus-review/internal/buildinfo.version=%s -X github.com/wikey/chorus-review/internal/buildinfo.commit=%s", release.Version, release.Commit), "-o", binary, "./cmd/chorus-review")
	command.Dir = source
	if output, err := buildRunTestExecutable(t, command, binary); err != nil {
		t.Fatalf("build v8 review process fixture: %v %s", err, output)
	}
	fixture := buildFixture(t)
	for _, limit := range []int{0, 1, 2} {
		t.Run(fmt.Sprintf("capacity-%d", limit), func(t *testing.T) {
			fixtureRoot := t.TempDir()
			installed := stageParallelProcessBundle(t, fixtureRoot, source, binary, release)
			reviewBundle, profilesPath, catalogPath, dir := parallelV3ProcessInputs(t, fixtureRoot, fixture, limit)
			journey := &heldFramingJourney{dir: dir}
			startHeldCommand(journey, func(ctx context.Context) (SingResult, error) {
				data, e := parallelFixtureCLI(ctx, installed, "sing", "--profile", "controlled-v3", "--focus", "controlled-v2", "--review-bundle", reviewBundle)
				var result SingResult
				if e == nil {
					e = json.Unmarshal(data, &result)
				} else {
					e = fmt.Errorf("%w: %s", e, data)
				}
				return result, e
			})
			t.Cleanup(func() {
				if journey.cancel != nil {
					journey.cancel()
				}
				if !journey.consumed {
					select {
					case <-journey.done:
					case <-time.After(15 * time.Second):
						t.Error("v8 process fixture did not drain")
					}
				}
			})
			first := 3
			if limit > 0 {
				first = limit
			}
			starts := waitHeldStarts(t, journey, first)
			if len(starts) != first {
				t.Fatalf("captured capacity=%d launched %d before a predecessor batch closed, want %d", limit, len(starts), first)
			}
			before, err := os.ReadFile(profilesPath)
			if err != nil {
				t.Fatal(err)
			}
			after := bytes.Replace(before, []byte(fmt.Sprintf("max_parallel_calls: %d", limit)), []byte("max_parallel_calls: 9"), 1)
			if bytes.Equal(before, after) {
				t.Fatal("v3 profile mutation did not change bytes")
			}
			if err = os.WriteFile(profilesPath, after, 0600); err != nil {
				t.Fatal(err)
			}
			catalogBytes, err := os.ReadFile(catalogPath)
			if err != nil {
				t.Fatal(err)
			}
			changed := bytes.ReplaceAll(catalogBytes, []byte("model: fixture-v2"), []byte("model: drifted-model"))
			if bytes.Equal(catalogBytes, changed) {
				t.Fatal("target registry mutation did not change bytes")
			}
			if err = os.WriteFile(catalogPath, changed, 0600); err != nil {
				t.Fatal(err)
			}
			for i := 0; i < first; i++ {
				releaseHeld(t, journey, starts[i].task+"-"+starts[i].role)
			}
			for done := first; done < 3; done++ {
				starts = waitHeldStarts(t, journey, done+1)
				releaseHeld(t, journey, starts[done].task+"-"+starts[done].role)
			}
			outcome := finishHeld(t, journey)
			if outcome.err != nil || outcome.result.Run == nil {
				t.Fatalf("v8 held Review result=%+v %v", outcome.result, outcome.err)
			}
			path := *outcome.result.Run
			state := readRunState(t, path)
			// The satisfied Review-only run completes factually, so its held
			// journey ends at the captured terminal output, not a Control pending.
			if state.Configuration.Resolution.ArtifactType != ConfigurationResolutionArtifactV8 || state.Terminal == nil || state.ReviewControl.CompletedReviewRef == nil || len(state.Steps) != 2 || stepByRef(&state, "review_completion") == nil {
				t.Fatalf("v8 held Review did not complete factually: %+v", state.Run)
			}
			if len(heldStarts(t, dir)) != 3 {
				t.Fatal("captured capacity changed Review call count")
			}
			reader := mustReader(t, path)
			plans := 0
			for _, input := range state.Steps[0].Inputs {
				if input.ArtifactType != ParallelCallPlanArtifactV1 {
					continue
				}
				plans++
				plan, e := readJSON[ParallelCallPlanV1](reader, input.Content)
				if e != nil || plan.ConfiguredMaxParallelCalls != limit {
					t.Fatalf("captured Review plan cap=%d want=%d err=%v", plan.ConfiguredMaxParallelCalls, limit, e)
				}
				want := []int{3}
				if limit == 1 {
					want = []int{1, 1, 1}
				} else if limit == 2 {
					want = []int{2, 1}
				}
				if len(plan.Batches) != len(want) {
					t.Fatalf("captured capacity=%d batch count=%d want=%d", limit, len(plan.Batches), len(want))
				}
				for i, batch := range plan.Batches {
					if len(batch.Calls) != want[i] {
						t.Fatalf("captured capacity=%d batch[%d]=%d want=%d", limit, i, len(batch.Calls), want[i])
					}
				}
			}
			if plans != 1 {
				t.Fatalf("Review root plan count=%d", plans)
			}
			parallelProcessListen(t, installed, path)
			if data, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
				t.Fatalf("v8 captured-only continuation after profile/registry drift: %s %v", data, e)
			}
			reopened := readRunState(t, path)
			if reopened.Terminal == nil || reopened.ReviewControl.CompletedReviewRef == nil || len(heldStarts(t, dir)) != 3 {
				t.Fatal("captured Review continuation re-admitted a live target or duplicated a call")
			}
			if _, err := reader.ReadBlob(state.Configuration.Resolution.Content); err != nil {
				t.Fatal(err)
			}
			_ = store.RunLogV2Name
		})
	}
}

// TestV8ReviewControlInterruptedAdjustmentCapturedOnly retired with the
// approval surface: its held adjustment cue answered the approve-era Review
// Control pending that the satisfied Review completes away. The captured-only
// restart authority it exercised survives in
// TestV8ReviewContinueAfterHeldInterruptAndSourceDeletion, the retained-surface
// adjustment crash-resume is witnessed in-process by
// TestReviewGraphPublicRepeatedAdjustmentAndAcceptedTerminalTail, and the
// unresolved-failure adjustment recovery moves to slice 3.

func TestV8ReviewContinueAfterHeldInterruptAndSourceDeletion(t *testing.T) {
	for _, action := range []string{"stop", "retry_same_target", "dispatch_target", "operator_supply_response", "retry_interrupted"} {
		t.Run(action, func(t *testing.T) {
			root := t.TempDir()
			countPath := filepath.Join(root, "calls")
			if err := os.WriteFile(countPath, nil, 0600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("CHORUS_FIXTURE_COUNT_FILE", countPath)
			source := productTestPath(t, ".")
			head := exec.Command("git", "rev-parse", "HEAD")
			head.Dir = source
			raw, err := head.Output()
			if err != nil {
				t.Fatal(err)
			}
			release := buildinfo.Identity{Version: "v0.0.0-spec047-review-resume", Commit: strings.TrimSpace(string(raw)), OperatingSystem: runtime.GOOS, Architecture: runtime.GOARCH}
			binary := filepath.Join(root, "candidate")
			build := exec.Command("go", "build", "-p=1", "-buildvcs=false", "-trimpath", "-ldflags", fmt.Sprintf("-X github.com/wikey/chorus-review/internal/buildinfo.version=%s -X github.com/wikey/chorus-review/internal/buildinfo.commit=%s", release.Version, release.Commit), "-o", binary, "./cmd/chorus-review")
			build.Dir = source
			if output, e := buildRunTestExecutable(t, build, binary); e != nil {
				t.Fatalf("build v8 continuation fixture: %v %s", e, output)
			}
			fixture := buildFixture(t)
			installed := stageParallelProcessBundle(t, root, source, binary, release)
			bundle, profiles, catalog, dir := parallelV3ProcessInputs(t, root, fixture, 1, true)
			journey := &heldFramingJourney{dir: dir}
			startHeldCommand(journey, func(ctx context.Context) (SingResult, error) {
				data, e := parallelFixtureCLI(ctx, installed, "sing", "--profile", "controlled-v3", "--focus", "controlled-v2", "--review-bundle", bundle)
				var result SingResult
				if e == nil {
					if decodeErr := json.Unmarshal(data, &result); decodeErr != nil {
						return result, decodeErr
					}
				}
				return result, e
			})
			t.Cleanup(func() {
				if journey.cancel != nil {
					journey.cancel()
				}
				if !journey.consumed {
					select {
					case <-journey.done:
					case <-time.After(15 * time.Second):
						t.Error("held v8 continuation did not drain")
					}
				}
			})
			starts := waitHeldStarts(t, journey, 1)
			if len(starts) != 1 {
				t.Fatalf("capacity-1 v8 initial starts=%d", len(starts))
			}
			for _, path := range []string{profiles, catalog, filepath.Join(filepath.Dir(profiles), "focuses.yaml"), filepath.Join(filepath.Dir(profiles), "prompts.yaml"), filepath.Join(root, "input/spec.md"), filepath.Join(root, "input/plan.md")} {
				if e := os.Remove(path); e != nil {
					t.Fatal(e)
				}
			}
			journey.cancel()
			outcome := finishHeld(t, journey)
			if outcome.err == nil || !strings.Contains(outcome.err.Error(), "exit status 130") {
				t.Fatalf("held v8 Sing did not interrupt: %+v %v", outcome.result, outcome.err)
			}
			runs, e := filepath.Glob(filepath.Join(root, "storage", "*"))
			if e != nil || len(runs) != 1 {
				t.Fatalf("interrupted v8 run count=%d err=%v", len(runs), e)
			}
			path := runs[0]
			state := readRunState(t, path)
			if state.Configuration.Resolution.ArtifactType != ConfigurationResolutionArtifactV8 || len(state.Steps) != 1 {
				t.Fatalf("interrupted root lost v8 resolution or Review plan: %+v", state.Run)
			}
			if e := os.WriteFile(filepath.Join(dir, "release-all"), nil, 0600); e != nil {
				t.Fatal(e)
			}
			data, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path)
			if e != nil {
				t.Fatalf("captured-only v8 Review resume refused: %s %v", data, e)
			}
			state = continueFixtureOnward(t, root, installed, path, readRunState(t, path), "review", 2)
			if state.PendingInteraction == nil || state.Run.Status != "awaiting_input" || state.Configuration.Resolution.ArtifactType != ConfigurationResolutionArtifactV8 {
				t.Fatalf("resumed v8 Review lacks an admitted next interaction: %+v", state.Run)
			}
			// An interrupted held subprocess may yield a failed Review attempt and
			// assignment recovery rather than a Review Control candidate. Neither
			// disposition permits a new read of the deleted live configuration.
			if state.ReviewControl.CurrentCandidateRef != nil {
				t.Fatal("interrupted held Review unexpectedly approved an output")
			}
			interaction := fixturePendingRecovery(t, path, state.PendingInteraction.InteractionRef)
			schema := fixtureRecoveryResponseSchema(t, interaction)
			wantFacts := "chorus-review.assignment-recovery-facts.v1"
			if schema == scopedAssignmentRecoveryResponse {
				wantFacts = scopedAssignmentRecoveryFacts
			}
			rawBrief, e := mustReader(t, path).ReadBlob(state.PendingInteraction.Brief)
			if e != nil {
				t.Fatal(e)
			}
			checkInteractionBriefSchema057(t, fixtureInteractionBriefSchema057(t, installed), rawBrief, wantFacts)
			response := map[string]any{"response_schema": schema, "action": "stop"}
			if action != "stop" {
				if len(interaction.Recovery.Failures) != 1 {
					t.Fatalf("expected one failed Review call: %+v", interaction.Recovery)
				}
				selectedAction := action
				if action == "retry_interrupted" {
					selectedAction = "retry_same_target"
				}
				step := map[string]any{"assignment_ref": interaction.Recovery.Failures[0].Assignment, "action": selectedAction}
				if action == "operator_supply_response" {
					exact := []byte(`{"findings":[{"finding_type":"defect","severity":"medium","title":"Repair","concern":"Repair concern.","rationale":"Repair rationale.","evidence":[{"source_ref":"plan","quote":"plan evidence"}],"suggested_action":"Repair action."}]}`)
					responsePath := filepath.Join(root, "repair.json")
					if e := os.WriteFile(responsePath, exact, 0600); e != nil {
						t.Fatal(e)
					}
					sum := sha256.Sum256(exact)
					step["response_path"], step["response_sha256"], step["preparation"] = responsePath, hex.EncodeToString(sum[:]), "manual"
				}
				if action == "dispatch_target" {
					failure := interaction.Recovery.Failures[0]
					targets := failure.CompatibleTargets
					if schema == scopedAssignmentRecoveryResponse {
						owner, e := readJSON[AssignmentV1](mustReader(t, path), failure.Assignment)
						if e != nil {
							t.Fatal(e)
						}
						targets = owner.CompatibleRegistryTargetRefs
					}
					for _, target := range targets {
						if target != failure.Target {
							step["target_ref"] = target
							break
						}
					}
					if step["target_ref"] == nil {
						t.Fatalf("no alternate compatible captured Review target: %+v", failure)
					}
				}
				response = map[string]any{"response_schema": schema, "action": "resolve_assignments", "assignment_actions": []any{step}}
			}
			cue := writeStructuredCue(t, root, "recovery.yaml", state.PendingInteraction.InteractionRef, response)
			if schema == scopedAssignmentRecoveryResponse && action == "dispatch_target" {
				before, starts := managedBytes(t, path), len(heldStarts(t, dir))
				if out, e := parallelFixtureCLI(t.Context(), installed, "cue", path, "--answer", cue); e == nil || !equalBytes(before, managedBytes(t, path)) || len(heldStarts(t, dir)) != starts {
					t.Fatalf("scoped Review remap did not refuse without effects: %s %v", out, e)
				}
				return
			}
			if action == "retry_interrupted" {
				if e := os.Remove(filepath.Join(dir, "release-all")); e != nil {
					t.Fatal(e)
				}
				retrying := &heldFramingJourney{dir: dir}
				startHeldCommand(retrying, func(ctx context.Context) (SingResult, error) {
					data, e := parallelFixtureCLI(ctx, installed, "cue", path, "--answer", cue)
					var result SingResult
					if e == nil {
						e = json.Unmarshal(data, &result)
					}
					return result, e
				})
				t.Cleanup(func() {
					if retrying.cancel != nil {
						retrying.cancel()
					}
					if !retrying.consumed {
						select {
						case <-retrying.done:
						case <-time.After(15 * time.Second):
							t.Error("v8 held retry did not drain")
						}
					}
				})
				starts := waitHeldStarts(t, retrying, 4)
				if len(starts) != 4 {
					t.Fatalf("accepted v8 retry started %d calls, want four", len(starts))
				}
				retrying.cancel()
				outcome := finishHeld(t, retrying)
				if outcome.err == nil || !strings.Contains(outcome.err.Error(), "exit status 130") {
					t.Fatalf("accepted v8 retry did not interrupt: %+v %v", outcome.result, outcome.err)
				}
				if e := os.WriteFile(filepath.Join(dir, "release-all"), nil, 0600); e != nil {
					t.Fatal(e)
				}
				data, e = parallelFixtureCLI(context.Background(), installed, "sing", "--run", path)
			} else {
				data, e = parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", cue)
			}
			if e != nil {
				t.Fatalf("captured v8 recovery %s refused after source deletion: %s %v", action, data, e)
			}
			state = readRunState(t, path)
			if action == "stop" {
				if state.Run.Status != "failed" || state.PendingInteraction != nil {
					t.Fatalf("v8 recovery stop did not publish terminal state: %+v", state.Run)
				}
			} else if action == "retry_interrupted" {
				if state.PendingInteraction == nil || state.Run.Status != "awaiting_input" {
					t.Fatalf("resumed v8 accepted retry lacks a next interaction: %+v", state.Run)
				}
			} else {
				// The accepted recovery completes the Review factually, so the
				// run reaches its captured terminal output instead of a
				// Control candidate.
				if state.ReviewControl.CompletedReviewRef == nil || state.ReviewControl.ApprovedReviewRecordRef != nil || state.Terminal == nil || state.PendingInteraction != nil {
					t.Fatalf("v8 accepted recovery lost its factual completion: %+v", state.Run)
				}
			}
		})
	}
}

// TestV8AdjustedReviewFailureRecovery retired with the approval surface: its
// fifteen-cell matrix adjusted an approve-era Control pending and replayed its
// approval/stop answer-prefix cuts, and an adjusted wave's unresolved failure is
// slice 3's unresolved-failure recovery surface. The shared recovery menu's
// crash-prefix journey survives in the supply and mixed-crash tests, and the
// retained-surface adjustment is witnessed in-process by the dispatch and
// repeated-adjustment graph tests.

func TestV8CumulativeOmissionAdmission(t *testing.T) {
	root := t.TempDir()
	source := productTestPath(t, ".")
	head := exec.Command("git", "rev-parse", "HEAD")
	head.Dir = source
	raw, err := head.Output()
	if err != nil {
		t.Fatal(err)
	}
	release := buildinfo.Identity{Version: "v0.0.0-spec047-cumulative-omit", Commit: strings.TrimSpace(string(raw)), OperatingSystem: runtime.GOOS, Architecture: runtime.GOARCH}
	binary := filepath.Join(root, "candidate")
	build := exec.Command("go", "build", "-p=1", "-buildvcs=false", "-trimpath", "-ldflags", fmt.Sprintf("-X github.com/wikey/chorus-review/internal/buildinfo.version=%s -X github.com/wikey/chorus-review/internal/buildinfo.commit=%s", release.Version, release.Commit), "-o", binary, "./cmd/chorus-review")
	build.Dir = source
	if output, e := buildRunTestExecutable(t, build, binary); e != nil {
		t.Fatalf("build cumulative omission fixture: %v %s", e, output)
	}
	fixtureRoot := t.TempDir()
	installed := stageParallelProcessBundle(t, fixtureRoot, source, binary, release)
	bundle, profiles, _, dir := parallelV3ProcessInputs(t, fixtureRoot, buildFixture(t), 0)
	data, err := os.ReadFile(profiles)
	if err != nil {
		t.Fatal(err)
	}
	changed := bytes.Replace(data, []byte("        - {role_id: documentation_writer, instruction: Inspect documentation., ordered_inference_targets: [documentation-writer-primary]}"), []byte("        - {role_id: documentation_writer, instruction: Inspect documentation., ordered_inference_targets: [documentation-writer-primary]}\n        - {role_id: qa_contracts, instruction: Inspect QA., ordered_inference_targets: [qa-contracts-primary]}"), 1)
	changed = bytes.Replace(changed, []byte("required_roles: [systems_architect, product_manager, documentation_writer]"), []byte("required_roles: [systems_architect, product_manager]"), 1)
	if bytes.Equal(data, changed) {
		t.Fatal("four-role roster was not constructed")
	}
	if err := os.WriteFile(profiles, changed, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "release-all"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	data, err = parallelFixtureCLI(context.Background(), installed, "sing", "--profile", "controlled-v3", "--focus", "controlled-v2", "--review-bundle", bundle)
	var result SingResult
	if err != nil || json.Unmarshal(data, &result) != nil || result.Run == nil {
		t.Fatalf("four-role Review refused: %s %v", data, err)
	}
	path := *result.Run
	// The four-role Review completes factually during sing, so the cumulative
	// omission control runs against the retained decision surface cut in
	// before its final publication walk.
	cutReviewCompletionLog(t, path, "artifact_published", "review", "chorus-review.normalized-findings.v1")
	walkRetainedReviewSurface(t, path)
	state := readRunState(t, path)
	if state.PendingInteraction == nil || len(heldStarts(t, dir)) != 4 {
		t.Fatalf("four Review roles did not finish before the retained surface: %+v", state.Run)
	}
	before, err := ReadReducedRunLogV2(mustReader(t, path), path)
	if err != nil || before.FirstUnreadable != nil {
		t.Fatalf("four-role log is not admitted: %v", err)
	}
	cue := writeStructuredCue(t, fixtureRoot, "omit-both.yaml", state.PendingInteraction.InteractionRef, map[string]any{"response_schema": ReviewControlResponseV2, "action": "adjust_roles", "role_actions": []any{map[string]any{"role_id": "documentation_writer", "action": "omit_role"}, map[string]any{"role_id": "qa_contracts", "action": "omit_role"}}})
	data, err = parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", cue)
	if err == nil {
		t.Fatalf("combined omissions below required quorum were admitted: %s", data)
	}
	after, readErr := ReadReducedRunLogV2(mustReader(t, path), path)
	state = readRunState(t, path)
	if readErr != nil || after.FirstUnreadable != nil || after.State.LastSequence != before.State.LastSequence || state.PendingInteraction == nil || state.PendingInteraction.InteractionRef != before.State.PendingInteraction.InteractionRef || len(heldStarts(t, dir)) != 4 {
		t.Fatalf("invalid combined omission changed log, question or dispatch: %v before=%d after=%d", readErr, before.State.LastSequence, after.State.LastSequence)
	}
}

func parallelV3ProcessInputs(t *testing.T, root, fixture string, limit int, cooperative ...bool) (string, string, string, string) {
	reviewBundle, profilesPath, catalogPath, dir := parallelProcessInputsSource(t, root, fixture, true)
	configRoot := filepath.Dir(profilesPath)
	write := func(name, text string) {
		path := filepath.Join(configRoot, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	profile := fmt.Sprintf(`catalog_version: 4
profiles:
  - profile_id: controlled-v3
    plan_support: {goal_contract: optional, project_guidance: optional}
    review_chorus:
      roles:
        - {role_id: systems_architect, instruction: Inspect system design., ordered_inference_targets: [systems-architect-primary, radical-pragmatist-primary]}
        - {role_id: product_manager, instruction: Inspect product scope., ordered_inference_targets: [product-manager-primary]}
        - {role_id: documentation_writer, instruction: Inspect documentation., ordered_inference_targets: [documentation-writer-primary]}
      required_roles: [systems_architect, product_manager, documentation_writer]
      min_successful_roles: 3
      automatic_fallback_tolerance: 0
      max_parallel_calls: %d
    prompt_refs:
      persona: {prompt_id: persona-v3}
      review: {prompt_id: review-v3}
      review_control_display: {prompt_id: control-v3}
`, limit)
	write("profiles.yaml", profile)
	write("focuses.yaml", "catalog_version: 2\nfocuses:\n  - focus_id: controlled-v2\n    version: 1\n    review_prompt_ref: {prompt_id: focus-v3}\n    required_artifact_roles: [plan]\n    optional_artifact_roles: [spec]\n")
	write("prompts.yaml", "prompt_catalog_version: 2\nprompts:\n  - {prompt_id: persona-v3, file: prompts/persona-v3.md}\n  - {prompt_id: review-v3, file: prompts/review-v3.md}\n  - {prompt_id: control-v3, file: prompts/control-v3.md}\n  - {prompt_id: focus-v3, file: prompts/focus-v3.md}\n")
	for _, name := range []string{"persona-v3", "review-v3", "control-v3", "focus-v3"} {
		write("prompts/"+name+".md", "Captured "+name+".\n")
	}
	// Recovery and Review Control share this selected display. Exercise the
	// shipped meaning rather than admitting an inert placeholder as evidence.
	control, err := os.ReadFile(productTestPath(t, "config/review-semantics-source/prompts/review-control-display-v2.0.0.md"))
	if err != nil {
		t.Fatal(err)
	}
	write("prompts/control-v3.md", string(control))
	wrapper := filepath.Join(root, "offline-fixture")
	script, err := os.ReadFile(wrapper)
	if err != nil {
		t.Fatal(err)
	}
	changed := bytes.Replace(script, []byte("CHORUS_FIXTURE_PARALLEL_TASK_PREFIX=framing-ballot-"), []byte("CHORUS_FIXTURE_PARALLEL_TASK_PREFIX=review\nexport CHORUS_FIXTURE_MALFORM_WHEN_FILE="+fmt.Sprintf("%q", filepath.Join(dir, "malform-review"))), 1)
	if bytes.Equal(script, changed) {
		t.Fatal("held fixture did not enable Review process waiting")
	}
	if len(cooperative) == 1 && cooperative[0] {
		changed = bytes.Replace(changed, []byte("#!/bin/sh\n"), []byte("#!/bin/sh\nexport CHORUS_FIXTURE_COOPERATIVE_HOLD=1\n"), 1)
	}
	if os.Getenv("CHORUS_TEST_FULL_CALL_AUDIT") == "1" {
		changed = bytes.Replace(changed, []byte("CHORUS_FIXTURE_PARALLEL_TASK_PREFIX=review\n"), []byte("CHORUS_FIXTURE_PARALLEL_TASK_PREFIX=\n"), 1)
		if e := os.MkdirAll(dir, 0700); e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(filepath.Join(dir, "release-all"), nil, 0600); e != nil {
			t.Fatal(e)
		}
	}
	if err := os.WriteFile(wrapper, changed, 0700); err != nil {
		t.Fatal(err)
	}
	return reviewBundle, profilesPath, catalogPath, dir
}
