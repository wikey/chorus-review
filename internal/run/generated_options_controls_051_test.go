package run

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	productcatalog "github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

func exerciseGeneratedOptionsControls051(t *testing.T, root, installed, path string, framingOutputRef store.ContentRef, inputs nativeFramingFixtureInputs051) {
	t.Helper()
	dir := filepath.Join(root, "held")
	// One-invocation semantics: the accepted Options-input cue already ran the
	// generation wave before this hook, so both consumers of base address the
	// original generation rows by owner, not by total row count.
	base := -1
	for index, row := range readRunState(t, path).AssignmentExecution.Assignments {
		owner, e := readJSON[AssignmentV1](mustReader(t, path), row.AssignmentArtifactRef)
		if e != nil {
			t.Fatal(e)
		}
		if owner.StepRef == "options_generate" {
			base = index
			break
		}
	}
	if base < 0 {
		base = len(readRunState(t, path).AssignmentExecution.Assignments)
	}
	if freezeDir := os.Getenv("SPEC047_T008_CAPTURE_SELECTED_NO_DISPATCH"); freezeDir != "" {
		// This opt-in process witness exits before the first generation sing.
		// Request preparation is inert: only logged calls may dispatch.
		current := readRunState(t, path)
		log, e := ReadReducedRunLogV2(mustReader(t, path), path)
		if e != nil || log.FirstUnreadable != nil {
			t.Fatalf("selected capture lacks readable log: %v", e)
		}
		resolved, e := readJSON[ConfigurationResolutionV8](mustReader(t, path), current.Configuration.Resolution.Content)
		if e != nil {
			t.Fatal(e)
		}
		frame, e := readSelectedOptionsFrameV8(mustReader(t, path), log.State, current, resolved)
		if e != nil {
			t.Fatal(e)
		}
		prepared, _, e := restorePreparedV8(mustReader(t, path), current, *reviewStep(&current))
		if e != nil {
			t.Fatal(e)
		}
		members, e := readOptionsRoleAuthoritiesV8(mustReader(t, path), current, prepared, resolved, productcatalog.FramedOptionCandidatesGeneralProjectionRefV2)
		if e != nil || len(members) != 1 {
			t.Fatalf("capture has no member pin: %v", e)
		}
		call, e := prepareOptionsGenerationCallV8(mustReader(t, path), current, resolved, prepared, frame, members[0], 0, 0, 1, current.AssignmentExecution.NextAssignmentNumber, time.Now())
		if e != nil {
			t.Fatal(e)
		}
		if e = os.MkdirAll(freezeDir, 0700); e != nil {
			t.Fatal(e)
		}
		binding, e := json.MarshalIndent(call.envelope.ResponseContract.ModelCallBinding, "", "  ")
		if e != nil {
			t.Fatal(e)
		}
		for name, data := range map[string][]byte{"options-selected.v8.json": call.wire, "options-selected-rendered.bin": call.envelope.RenderedRequest, "options-selected-prompt.txt": call.envelope.ReusablePrefixParts[0].Content, "options-selected-canonical.json": call.envelope.ResponseContract.CanonicalSchema, "options-selected-projection.json": call.envelope.ResponseContract.GenerationProjection.GenerationSchema, "options-selected-binding.json": binding, "options-selected-authority.txt": call.envelope.RequestSuffixParts[len(call.envelope.RequestSuffixParts)-1].Content} {
			if e = os.WriteFile(filepath.Join(freezeDir, name), data, 0600); e != nil {
				t.Fatal(e)
			}
		}
		return
	}
	if os.Getenv("CHORUS_TEST_OPTIONS_DELETE_BEFORE_GENERATION") == "1" {
		if e := os.RemoveAll(filepath.Join(root, "input")); e != nil {
			t.Fatal(e)
		}
	}
	if os.Getenv("CHORUS_TEST_OPTIONS_UNCERTAIN_DRAIN") == "1" {
		if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
			t.Fatalf("Options selected fixture did not produce cut source: %s %v", out, e)
		}
		cutOptionsAfterFirstStarted(t, path, "options_generate")
		if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
			t.Fatalf("interrupted Options refused unstarted selected peers: %s %v", out, e)
		}
		if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
			t.Fatalf("drained Options cannot present started recovery: %s %v", out, e)
		}
		logged, e := ReadReducedRunLogV2(mustReader(t, path), path)
		if e != nil || logged.FirstUnreadable != nil {
			t.Fatalf("Options interrupted drain lacks readable log: %v", e)
		}
		state := stateFromReducedRunLogV2(logged.State)
		if state.PendingInteraction == nil {
			t.Fatal("Options uncertain original was silently re-dispatched or lost")
		}
		step := stepByRef(&state, "options_generate")
		brief, e := readJSON[assignmentRecoveryBriefV1](mustReader(t, path), step.Outputs[len(step.Outputs)-1].Content)
		if e != nil || len(brief.Facts.Unresolved) != 1 || containsString(brief.Facts.Unresolved[0].AvailableActions, "operator_supply_response") {
			t.Fatalf("uncertain Options advertised a nonexistent supplier artifact: %v", e)
		}
		actualAttempts := 0
		if step != nil {
			for _, item := range step.Attempts {
				if item.ArtifactType == "chorus-review.inference-attempt.v2" {
					actualAttempts++
				}
			}
		}
		if step == nil || actualAttempts != 2 || len(state.AssignmentExecution.Assignments) < base+3 || state.AssignmentExecution.Assignments[base].Status != "unresolved" || state.AssignmentExecution.Assignments[base+1].Status != "selected" || state.AssignmentExecution.Assignments[base+2].Status != "selected" {
			t.Fatalf("Options unstarted peers did not drain exactly once: attempts=%d rows=%d generation=%+v", actualAttempts, len(state.AssignmentExecution.Assignments), state.AssignmentExecution.Assignments[base:base+3])
		}
		before := managedBytes(t, path)
		if _, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil || !equalBytes(before, managedBytes(t, path)) {
			t.Fatalf("uncertain Options presentation restarted a call: %v", e)
		}
		return
	}
	if os.Getenv("CHORUS_TEST_OPTIONS_FAILED") == "1" {
		// One-invocation boundary semantics: the accepted Options-input Cue
		// dispatches the generation wave in the same invocation, so the failed
		// generation member is produced by holding the replay. Cut the legal
		// log just before the generation's first recorded entry and plant the
		// recorded first generation task before re-entering; the replayed wave
		// draws the same consecutive assignment numbers again.
		reader := mustReader(t, path)
		full, fullErr := ReadReducedRunLogV2(reader, path)
		if fullErr != nil || full.FirstUnreadable != nil {
			t.Fatalf("failed Options call lacks complete source log: %v", fullErr)
		}
		first := -1
		for _, attempt := range full.State.Attempts {
			if attempt.Step != "options_generate" {
				continue
			}
			owner, ownerErr := readJSON[AssignmentV1](reader, attempt.Assignment)
			if ownerErr != nil {
				t.Fatalf("failed Options call cannot read recorded assignment: %v", ownerErr)
			}
			if number, numberErr := strconv.Atoi(strings.TrimPrefix(owner.TaskRef, "options-generate-")); numberErr == nil && (first < 0 || number < first) {
				first = number
			}
		}
		if first < 0 {
			t.Fatal("failed Options call lacks its recorded generation wave")
		}
		cutOptionsBeforeStep(t, path, "options_generate")
		if os.Getenv("CHORUS_TEST_OPTIONS_RECOVERY_STREAK") == "1" {
			t.Setenv("CHORUS_FIXTURE_INVALID_TASKS", fmt.Sprintf("options-generate-%06d,options-generate-%06d,options-generate-%06d", first, first+3, first+4))
		} else if inputs.generationCuts.semanticFailureCut {
			t.Setenv("CHORUS_FIXTURE_SEMANTIC_BAD_TASK", fmt.Sprintf("options-generate-%06d", first))
		} else {
			t.Setenv("CHORUS_FIXTURE_INVALID_TASK", fmt.Sprintf("options-generate-%06d", first))
		}
		_, _ = parallelFixtureCLI(context.Background(), installed, "sing", "--run", path)
		if inputs.generationCuts.failedCut {
			cutOptionsAfterFirstFailedAssignment(t, path, "options_generate")
		}
		if inputs.generationCuts.semanticFailureCut {
			cutOptionsAfterFirstAttemptArtifacts(t, path, "options_generate")
		}
		t.Setenv("CHORUS_FIXTURE_INVALID_TASK", "")
		t.Setenv("CHORUS_FIXTURE_SEMANTIC_BAD_TASK", "")
		if inputs.generationCuts.semanticFailureCut && assertNativeOptionsAssignmentRepair(t, installed, path, "options_generate", "schema_invalid", func() int { return nativeFramingLaunches051(t, root) }, store.ContentRef{}) {
			return
		}
		if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
			t.Fatalf("failed Options call cannot present recovery: %s %v", out, e)
		}
		if inputs.generationCuts.semanticFailureCut {
			if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
				t.Fatalf("semantic failure cut cannot present actual failed-call recovery: %s %v", out, e)
			}
		}
		failed := readRunState(t, path)
		if inputs.generationCuts.semanticFailureCut {
			unresolved := 0
			for _, row := range failed.AssignmentExecution.Assignments {
				owner, e := readJSON[AssignmentV1](mustReader(t, path), row.AssignmentArtifactRef)
				if e != nil {
					t.Fatal(e)
				}
				if owner.StepRef != "options_generate" || row.Status != "unresolved" {
					continue
				}
				if row.SelectedValueRef != nil || len(row.AttemptRefs) != 1 {
					t.Fatal("semantically invalid selected value was accepted or lost its attempt")
				}
				attempt, e := readJSON[inferenceAttemptWire](mustReader(t, path), row.AttemptRefs[0])
				if e != nil || attempt.StructuredValueRef == nil {
					t.Fatalf("semantic failure did not preserve captured structured evidence: %v", e)
				}
				unresolved++
			}
			if unresolved != 1 {
				t.Fatalf("semantic failure did not present one exact failed assignment: %d", unresolved)
			}
		}
		if inputs.generationCuts.failedCut {
			selectedCount, failedCount := 0, 0
			for _, row := range failed.AssignmentExecution.Assignments {
				owner, e := readJSON[AssignmentV1](mustReader(t, path), row.AssignmentArtifactRef)
				if e != nil {
					t.Fatal(e)
				}
				if owner.StepRef != "options_generate" {
					continue
				}
				if row.Status == "selected" {
					selectedCount++
				}
				if row.Status == "unresolved" {
					failedCount++
				}
			}
			if selectedCount != 2 || failedCount != 1 {
				t.Fatalf("failed Options offered recovery before original authorized peers drained: selected=%d unresolved=%d", selectedCount, failedCount)
			}
		}
		if failed.PendingInteraction == nil {
			t.Fatalf("failed Options result did not present operator-owned recovery: %+v", failed.PendingInteraction)
		}
		if os.Getenv("CHORUS_TEST_OPTIONS_RECOVERY_STREAK") == "1" {
			for round := 0; round < 3; round++ {
				current := readRunState(t, path)
				if current.PendingInteraction == nil {
					t.Fatalf("Options retry %d lost operator-owned recovery", round)
				}
				log, e := ReadReducedRunLogV2(mustReader(t, path), path)
				if e != nil {
					t.Fatal(e)
				}
				pending := log.State.Interactions[current.PendingInteraction.InteractionRef]
				recovery := pending.Recovery
				if recovery == nil || len(recovery.Failures) != 1 {
					t.Fatalf("Options retry %d lacks exact failed member", round)
				}
				answer := writeStructuredCue(t, root, fmt.Sprintf("options-streak-%d.yaml", round), current.PendingInteraction.InteractionRef, map[string]any{"response_schema": fixtureRecoveryResponseSchema(t, pending), "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": recovery.Failures[0].Assignment, "action": "retry_same_target"}}})
				out, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", answer)
				if round == 2 && e != nil {
					t.Fatalf("third selected Options retry refused: %s %v", out, e)
				}
				if round < 2 {
					if _, e = parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
						t.Fatalf("Options retry %d cannot present next failed attempt: %v", round, e)
					}
				}
			}
			t.Setenv("CHORUS_FIXTURE_INVALID_TASKS", "")
			closed := readRunState(t, path)
			if step := stepByRef(&closed, "options_generate"); step == nil || step.Status != "completed" || step.Outputs[len(step.Outputs)-1].ArtifactType != optionsGenerationWaveV2 {
				t.Fatalf("third Options retry lost selected result: %+v", step)
			}
			return
		}
		if os.Getenv("CHORUS_TEST_OPTIONS_RECOVERY_RETRY") == "1" || os.Getenv("CHORUS_TEST_OPTIONS_RECOVERY_SUPPLY") == "1" {
			pending := fixturePendingRecovery(t, path, failed.PendingInteraction.InteractionRef)
			schema := fixtureRecoveryResponseSchema(t, pending)
			interaction := pending.Recovery
			if interaction == nil || len(interaction.Failures) != 1 {
				t.Fatal("Options retry lacks one logged failure")
			}
			beforeInvalid := managedBytes(t, path)
			invalid := writeStructuredCue(t, root, "unadvertised-options-retry.yaml", failed.PendingInteraction.InteractionRef, map[string]any{"response_schema": schema, "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": interaction.Failures[0].Assignment, "action": "invent_new_unit"}}})
			if _, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", invalid); e == nil || !equalBytes(beforeInvalid, managedBytes(t, path)) {
				t.Fatalf("invalid Options recovery Cue was retained or dispatched: %v", e)
			}
			for i, bad := range []struct {
				id       string
				decision map[string]any
			}{{failed.PendingInteraction.InteractionRef + "-stale", map[string]any{"assignment_ref": interaction.Failures[0].Assignment, "action": "retry_same_target"}}, {failed.PendingInteraction.InteractionRef, map[string]any{"assignment_ref": interaction.Failures[0].Assignment, "action": "dispatch_target", "target_ref": "foreign-target"}}} {
				before := managedBytes(t, path)
				answer := writeStructuredCue(t, root, fmt.Sprintf("bad-recovery-%d.yaml", i), bad.id, map[string]any{"response_schema": schema, "action": "resolve_assignments", "assignment_actions": []any{bad.decision}})
				if _, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", answer); e == nil || !equalBytes(before, managedBytes(t, path)) {
					t.Fatalf("invalid Options recovery choice %d retained bytes: %v", i, e)
				}
			}
			decision := map[string]any{"assignment_ref": interaction.Failures[0].Assignment, "action": "retry_same_target"}
			if os.Getenv("CHORUS_TEST_OPTIONS_RECOVERY_SUPPLY") == "1" {
				failedRow := failed.AssignmentExecution.Assignments[interaction.Failures[0].AssignmentIndex]
				attempt, e := readJSON[inferenceAttemptWire](mustReader(t, path), failedRow.AttemptRefs[0])
				if e != nil {
					t.Fatal(e)
				}
				wire, e := mustReader(t, path).ReadBlob(attempt.RequestRef)
				if e != nil {
					t.Fatal(e)
				}
				requestWire, e := request.DecodeExecutorRequestV8(wire)
				if e != nil {
					t.Fatal(e)
				}
				var input request.OptionsGenerationInputV8
				if e = json.Unmarshal(requestWire.RequestSuffixParts[1].Content, &input); e != nil {
					t.Fatal(e)
				}
				items := []optionsCandidateV8{}
				for i := 0; i < input.MaximumCandidates; i++ {
					emphasis := optionsCandidateEmphasisV8{}
					if input.AssignedTilt != nil && i == 0 {
						factor, direction := input.AssignedTilt.ProblemRef, input.AssignedTilt.GuidanceRef
						emphasis = optionsCandidateEmphasisV8{ProblemRef: &factor, GuidanceRef: &direction}
					}
					items = append(items, optionsCandidateV8{Title: fmt.Sprintf("Operator selected solution %d", i+1), Approach: "Implement selected complete unit.", ImplementationCommitments: []string{"Apply selected work."}, VerificationExpectations: []string{"Verify selected result."}, Tradeoffs: []string{"Limited scope."}, ResidualRisks: []string{}, SourceRefs: []string{input.SourceLocations[0].Alias}, Emphasis: emphasis})
				}
				data, e := json.Marshal(optionsCandidatesResponseV8{Candidates: items})
				if e != nil {
					t.Fatal(e)
				}
				filename := filepath.Join(root, "selected-operator-candidates.json")
				if e = os.WriteFile(filename, data, 0600); e != nil {
					t.Fatal(e)
				}
				digest := sha256.Sum256(data)
				decision = map[string]any{"assignment_ref": interaction.Failures[0].Assignment, "action": "operator_supply_response", "response_path": filename, "response_sha256": hex.EncodeToString(digest[:]), "preparation": "manual"}
			}
			if os.Getenv("CHORUS_TEST_OPTIONS_RECOVERY_REMAP") == "1" {
				decision["action"] = "dispatch_target"
				decision["target_ref"] = "radical-pragmatist-primary"
			}
			if os.Getenv("CHORUS_TEST_OPTIONS_RECOVERY_SUPPLY") == "1" {
				invalidDecision := map[string]any{}
				for key, value := range decision {
					invalidDecision[key] = value
				}
				invalidDecision["response_sha256"] = strings.Repeat("0", 64)
				bad := writeStructuredCue(t, root, "bad-options-supply-digest.yaml", failed.PendingInteraction.InteractionRef, map[string]any{"response_schema": schema, "action": "resolve_assignments", "assignment_actions": []any{invalidDecision}})
				before := managedBytes(t, path)
				if _, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", bad); e == nil || !equalBytes(before, managedBytes(t, path)) {
					t.Fatalf("invalid Options supplier bytes were retained: %v", e)
				}
			}
			answer := writeStructuredCue(t, root, "retry-failed-options.yaml", failed.PendingInteraction.InteractionRef, map[string]any{"response_schema": schema, "action": "resolve_assignments", "assignment_actions": []any{decision}})
			if schema == scopedAssignmentRecoveryResponse && decision["action"] == "dispatch_target" {
				before, starts := managedBytes(t, path), questionAttemptLaunches051(t, root)
				if out, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", answer); e == nil || !equalBytes(before, managedBytes(t, path)) || questionAttemptLaunches051(t, root) != starts {
					t.Fatalf("scoped Options remap did not refuse without effects: %s %v", out, e)
				}
				return
			}
			if out, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", answer); e != nil {
				t.Fatalf("Options operator retry could not start: %s %v", out, e)
			}
			beforeDuplicate := managedBytes(t, path)
			if _, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", answer); e == nil || !equalBytes(beforeDuplicate, managedBytes(t, path)) {
				t.Fatalf("duplicate Options recovery Cue reanswered or retained bytes: %v", e)
			}
			if inputs.generationCuts.retrySettlementCut {
				cutOptionsLogBeforeWaveSettlement(t, path, "options_generate")
				if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
					t.Fatalf("selected Options retry settlement cannot repair: %s %v", out, e)
				}
			}
			if inputs.generationCuts.recoveryCut {
				cutOptionsRecoveryAfterAnswer(t, path, "options_generate")
				if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
					t.Fatalf("accepted Options recovery answer cannot repair: %s %v", out, e)
				}
			}
			recovered := readRunState(t, path)
			step := stepByRef(&recovered, "options_generate")
			if os.Getenv("CHORUS_TEST_OPTIONS_EXPECT_EDITED_GEN") == "1" {
				count := 0
				for _, input := range step.Inputs {
					if input.ArtifactType != request.ExecutorRequestSchemaV8 {
						continue
					}
					wire, e := mustReader(t, path).ReadBlob(input.Content)
					if e != nil {
						t.Fatal(e)
					}
					env, e := request.DecodeExecutorRequestV8(wire)
					if e != nil {
						t.Fatal(e)
					}
					if env.ReusablePrefixParts[0].SemanticIdentity != "option-gen-v3" || !bytes.Contains(env.ReusablePrefixParts[0].Content, []byte(os.Getenv("CHORUS_TEST_OPTIONS_GEN_PROMPT_EXTRA"))) {
						t.Fatal("edited generation prompt missing from original or remapped request")
					}
					count++
				}
				if count < 4 {
					t.Fatalf("edited prompt did not reach original and remapped requests: %d", count)
				}
			}
			expectedOutputs := 5
			if os.Getenv("CHORUS_TEST_OPTIONS_RECOVERY_SUPPLY") == "1" {
				expectedOutputs++
			}
			if step == nil || step.Status != "completed" || len(step.Outputs) != expectedOutputs || step.Outputs[0].ArtifactType != "chorus-review.interaction-brief.v2" || step.Outputs[len(step.Outputs)-1].ArtifactType != optionsGenerationWaveV2 || len(recovered.AssignmentExecution.Assignments) != base+4 || recovered.AssignmentExecution.Assignments[base].Status != "superseded" || recovered.AssignmentExecution.Assignments[base+3].Status != "selected" {
				t.Fatalf("Options retry lacks attributed recovered generation result: step=%+v", step)
			}
			assertCompletedOptionsChoicePresentation(t, installed, path)
			return
		}
		pending := fixturePendingRecovery(t, path, failed.PendingInteraction.InteractionRef)
		stop := writeStructuredCue(t, root, "stop-failed-options.yaml", failed.PendingInteraction.InteractionRef, map[string]any{"response_schema": fixtureRecoveryResponseSchema(t, pending), "action": "stop"})
		if out, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", stop); e != nil {
			t.Fatalf("Options recovery Stop did not close: %s %v", out, e)
		}
		closed := readRunState(t, path)
		if closed.Run.Status != "failed" || closed.PendingInteraction != nil || stepByRef(&closed, "options_generate").Status != "failed" {
			t.Fatalf("failed Options recovery Stop did not close its failed step: status=%s", closed.Run.Status)
		}
		return
	}
	if cap := os.Getenv("CHORUS_TEST_OPTIONS_HELD_CAP"); cap != "" {
		n, e := strconv.Atoi(cap)
		if e != nil {
			t.Fatal(e)
		}
		runHeldOptionsGeneration(t, root, installed, path, dir, n)
	} else if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
		t.Fatalf("accepted Options input cannot continue selected generation: %s %v", out, e)
	}
	selected := readRunState(t, path)
	if inputs.generationCuts.artifactCut {
		var foreign store.ContentRef
		for _, item := range stepByRef(&selected, "options_generate").Attempts {
			if item.ArtifactType == "chorus-review.inference-attempt.v2" {
				foreign = item.Content // last member, not the first association
			}
		}
		cutOptionsAfterFirstAttemptArtifacts(t, path, "options_generate")
		if assertNativeOptionsAssignmentRepair(t, installed, path, "options_generate", "accepted", func() int { return nativeFramingLaunches051(t, root) }, foreign) {
			return
		}
		for i := 0; i < 3; i++ {
			if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
				t.Fatalf("accepted logged Options attempt or peers cannot repair at sing %d: %s %v", i, out, e)
			}
		}
		selected = readRunState(t, path)
	}
	if inputs.generationCuts.prestartCut {
		cutOptionsBeforeFirstCallAuthorized(t, path, "options_generate")
		if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
			t.Fatalf("running Options batch before first start cannot drain: %s %v", out, e)
		}
		selected = readRunState(t, path)
	}
	if inputs.generationCuts.answerCut {
		cutOptionsLogAfterAcceptedAnswer(t, path)
		for i := 0; i < 3; i++ {
			if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
				t.Fatalf("accepted Options answer prefix could not close: %s %v", out, e)
			}
		}
		selected = readRunState(t, path)
	}
	if inputs.generationCuts.generationSettlementCut {
		cutOptionsLogBeforeWaveSettlement(t, path, "options_generate")
		if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
			t.Fatalf("unsettled generation wave did not close: %s %v", out, e)
		}
		selected = readRunState(t, path)
	}
	if inputs.generationCuts.generationPlanCut {
		cutOptionsLogAtWave(t, path, "options_generate")
		if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
			t.Fatalf("logged generation plan could not resume: %s %v", out, e)
		}
		selected = readRunState(t, path)
	}
	reduced, e := ReadReducedRunLogV2(mustReader(t, path), path)
	if e != nil || reduced.FirstUnreadable != nil {
		t.Fatalf("selected Options result cannot replay: %v", e)
	}
	resolution, e := readJSON[ConfigurationResolutionV8](mustReader(t, path), selected.Configuration.Resolution.Content)
	if e != nil {
		t.Fatal(e)
	}
	frame, e := readSelectedOptionsFrameV8(mustReader(t, path), reduced.State, selected, resolution)
	if e != nil || len(frame.Contents) == 0 || frame.Frame.FramingOutputRef != framingOutputRef || frame.AcceptedAnswerRef.BlobRef == "" {
		t.Fatalf("selected Options frame lacks direct admitted unit cue: %+v %v", frame, e)
	}
	prepared, _, e := restorePreparedV8(mustReader(t, path), selected, *reviewStep(&selected))
	if e != nil {
		t.Fatal(e)
	}
	roles, e := readOptionsRoleAuthoritiesV8(mustReader(t, path), selected, prepared, resolution, productcatalog.FramedOptionCandidatesGeneralProjectionRefV2)
	if e != nil || len(roles) != 1 || roles[0].Role.RoleID != "systems_architect" {
		t.Fatalf("selected Options member lacks approved downstream target pin: %+v %v", roles, e)
	}
	construction, semantic, e := optionsGenerationInputsV8(mustReader(t, path), selected, resolution, prepared, frame, roles[0], 0, 0, len(roles), "offline-options-unit")
	if e != nil || construction.Prompt.PromptKind != productcatalog.PromptKindOptionGeneration || semantic.UnitRef != frame.Contents[0].Problem.ProblemRef || len(semantic.SourceLocations) < 2 || semantic.SourceLocations[0].Alias != "selected-problem" {
		t.Fatalf("selected Options request lacks captured unit, source and stage prompt: %+v %+v %v", construction, semantic, e)
	}
	generation := stepByRef(&selected, "options_generate")
	if stepByRef(&selected, "options_input").Status != "completed" || generation == nil || generation.Status != "completed" || len(generation.Attempts) == 0 || len(generation.Outputs) != len(frame.Contents)+1 || generation.Outputs[0].ArtifactType != optionsGenerationResultV2 || generation.Outputs[len(generation.Outputs)-1].ArtifactType != optionsGenerationWaveV2 {
		t.Fatalf("accepted generated-only Options input lacks a completed actual generation wave: %+v", generation)
	}
	if os.Getenv("CHORUS_TEST_OPTIONS_DELETE_LIVE") == "1" {
		if e := os.RemoveAll(filepath.Join(root, "input")); e != nil {
			t.Fatal(e)
		}
	}
	if os.Getenv("CHORUS_TEST_OPTIONS_CHOICE") == "1" {
		if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
			t.Fatalf("completed Options generation did not present choice: %s %v", out, e)
		}
		next := readRunState(t, path)
		if next.PendingInteraction == nil || next.NextStepRef == nil || *next.NextStepRef != "option_choice" {
			t.Fatalf("complete generated-only Options did not present one separate choice: %+v", next.PendingInteraction)
		}
		choice, e := readJSON[optionChoiceBriefWireV3](mustReader(t, path), next.PendingInteraction.Brief)
		if e != nil || choice.OptionsFrameRef != frame.FrameRef || len(choice.Units) != len(frame.Contents) || len(choice.Units) < 2 || len(choice.Units[0].Offers) == 0 {
			t.Fatalf("choice omitted selected unit/offer (expected frame=%+v; actual frame=%+v; units=%d): %v", frame.FrameRef, choice.OptionsFrameRef, len(choice.Units), e)
		}
		if extra := os.Getenv("CHORUS_TEST_OPTIONS_CHOICE_DISPLAY_EXTRA"); extra != "" {
			display, readErr := mustReader(t, path).ReadBlob(choice.DisplayPrompt)
			if readErr != nil || !bytes.Contains(display, []byte(extra)) {
				t.Fatalf("edited operator display did not reach choice: %v", readErr)
			}
			for _, input := range generation.Inputs {
				if input.ArtifactType == request.ExecutorRequestSchemaV8 {
					wire, readErr := mustReader(t, path).ReadBlob(input.Content)
					if readErr != nil || bytes.Contains(wire, []byte(extra)) {
						t.Fatalf("operator display leaked into model request: %v", readErr)
					}
				}
			}
		}
		if os.Getenv("CHORUS_TEST_FAMILY_CUE_MATRIX") == "option_choice" {
			assertCurrentV8CueMatrix(t, installed, path, root, "option_choice", map[string]any{"response_schema": "chorus-review.option-choice-response.v3", "options_frame_ref": choice.OptionsFrameRef, "action": "stop"})
		}
		if os.Getenv("CHORUS_TEST_OPTIONS_CHOICE_STOP") == "1" {
			stop := writeStructuredCue(t, root, "stop-options-choice.yaml", next.PendingInteraction.InteractionRef, map[string]any{"response_schema": "chorus-review.option-choice-response.v3", "options_frame_ref": choice.OptionsFrameRef, "action": "stop"})
			if out, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", stop); e != nil {
				t.Fatalf("Options choice Stop cannot close: %s %v", out, e)
			}
			stopped := readRunState(t, path)
			step := stepByRef(&stopped, "option_choice")
			if stopped.Run.Status != "terminal" || step == nil || step.Status != "completed" || len(step.Outputs) != 1 || step.Outputs[0].ArtifactType != optionChoiceOutcomeV4 || stepByRef(&stopped, "implementation_report") != nil {
				t.Fatalf("Options Stop fabricated brief or report: %+v", stopped)
			}
			return
		}
		selections := make([]any, len(choice.Units))
		for i, unit := range choice.Units {
			selections[i] = map[string]any{"unit_ref": unit.UnitRef, "candidate_ref": unit.Offers[0].CandidateRef}
		}
		// A complete operator-authored solution can coexist with selected generated work.
		selections[0] = map[string]any{"unit_ref": choice.Units[0].UnitRef, "solution": choice.Units[0].Offers[0].Solution, "preparation": "manual"}
		response := map[string]any{"response_schema": "chorus-review.option-choice-response.v3", "options_frame_ref": choice.OptionsFrameRef, "action": "select", "selections": selections}
		foreign := append([]any(nil), selections...)
		foreign[1] = map[string]any{"unit_ref": choice.Units[1].UnitRef, "candidate_ref": "unit-1-member-999-candidate-1"}
		for i, cell := range []struct {
			id   string
			body map[string]any
		}{
			{next.PendingInteraction.InteractionRef + "-old", response},
			{next.PendingInteraction.InteractionRef, map[string]any{"response_schema": "chorus-review.option-choice-response.v3", "options_frame_ref": choice.OptionsFrameRef, "action": "accept", "selections": response["selections"]}},
			{next.PendingInteraction.InteractionRef, map[string]any{"response_schema": "chorus-review.option-choice-response.v3", "options_frame_ref": choice.OptionsFrameRef, "action": "select", "selections": foreign}},
			{next.PendingInteraction.InteractionRef, map[string]any{"response_schema": "chorus-review.option-choice-response.v3", "options_frame_ref": choice.OptionsFrameRef, "action": "select", "checkpoint_ref": choice.OptionsFrameRef, "revision": 1, "selections": response["selections"]}},
		} {
			before := managedBytes(t, path)
			cue := writeStructuredCue(t, root, fmt.Sprintf("bad-choice-%d.yaml", i), cell.id, cell.body)
			if _, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", cue); e == nil || !equalBytes(before, managedBytes(t, path)) {
				t.Fatalf("invalid Options choice was retained (%d): %v", i, e)
			}
		}
		cue := writeStructuredCue(t, root, "select-choice.yaml", next.PendingInteraction.InteractionRef, response)
		if out, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", cue); e != nil {
			t.Fatalf("valid generated selection cannot publish brief: %s %v", out, e)
		}
		chosen := readRunState(t, path)
		step := stepByRef(&chosen, "option_choice")
		if step == nil || step.Status != "completed" || len(step.Outputs) != 2 || step.Outputs[0].ArtifactType != "chorus-review.implementation-brief.v4" || step.Outputs[1].ArtifactType != optionChoiceOutcomeV4 {
			t.Fatalf("selected choice did not publish exactly one brief/outcome: %+v", step)
		}
		published, e := readJSON[deliberate.ImplementationBriefV4Wire](mustReader(t, path), step.Outputs[0].Content)
		if e != nil || published.OptionsFrameRef != choice.OptionsFrameRef || len(published.Units) != len(choice.Units) || published.Units[0].Origin.Kind != "authored" || published.Units[0].Origin.ChoiceAnswerRef == nil || published.Units[1].Origin.Kind != "generated" || published.Units[1].Origin.CandidateRef == nil || *published.Units[1].Origin.CandidateRef != choice.Units[1].Offers[0].CandidateRef {
			t.Fatalf("published choice differs from mixed selected solutions: %+v %v", published, e)
		}
		if step := stepByRef(&chosen, "implementation_report"); step == nil || len(step.Inputs) != 1 || step.Inputs[0] != (ArtifactRef{"chorus-review.implementation-brief.v4", stepByRef(&chosen, "option_choice").Outputs[0].Content}) {
			t.Fatalf("report successor did not consume exact brief: %+v", step)
		}
		if cut := inputs.optionsChoiceCut; cut != "" {
			recorded, readErr := ReadReducedRunLogV2(mustReader(t, path), path)
			if readErr != nil || recorded.FirstUnreadable != nil {
				t.Fatalf("completed choice log unavailable for cut: %v", readErr)
			}
			target := 0
			for i, entry := range recorded.Entries {
				if entry.StepRef == nil {
					continue
				}
				if *entry.StepRef == "option_choice" {
					if cut == "answer" && entry.Kind == "interaction_answered" && entry.Facts["interaction_id"] == next.PendingInteraction.InteractionRef {
						target = i + 1
						break
					}
					if entry.Kind == "artifact_published" && ((cut == "brief" && entry.Facts["artifact_type"] == "chorus-review.implementation-brief.v4") || (cut == "outcome" && entry.Facts["artifact_type"] == optionChoiceOutcomeV4)) {
						target = i + 1
						break
					}
					if cut == "closure" && entry.Kind == "stage_finished" {
						target = i + 1
						break
					}
				}
				if *entry.StepRef == "implementation_report" && ((cut == "successor_started" && entry.Kind == "stage_started") || (cut == "successor_inputs" && entry.Kind == "step_inputs_recorded")) {
					target = i + 1
					break
				}
			}
			if target == 0 {
				t.Fatalf("missing Options choice cut boundary %s", cut)
			}
			logPath := filepath.Join(path, store.RunLogV2Name)
			raw, readErr := os.ReadFile(logPath)
			if readErr != nil {
				t.Fatal(readErr)
			}
			lines := bytes.SplitAfter(raw, []byte{'\n'})
			if target > len(lines) {
				t.Fatal("choice cut exceeds log length")
			}
			if e := os.WriteFile(logPath, bytes.Join(lines[:target], nil), 0600); e != nil {
				t.Fatal(e)
			}
			if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
				t.Fatalf("choice %s cut cannot finish from logged answer: %s %v", cut, out, e)
			}
			repaired := readRunState(t, path)
			owner := stepByRef(&repaired, "option_choice")
			handoff := stepByRef(&repaired, "implementation_report")
			if owner == nil || owner.Status != "completed" || len(owner.Outputs) != 2 || handoff == nil || len(handoff.Inputs) != 1 || handoff.Inputs[0] != (ArtifactRef{"chorus-review.implementation-brief.v4", owner.Outputs[0].Content}) {
				t.Fatalf("choice %s cut lost exact brief and successor: owner=%+v handoff=%+v", cut, owner, handoff)
			}
			after, readErr := ReadReducedRunLogV2(mustReader(t, path), path)
			if readErr != nil || after.FirstUnreadable != nil {
				t.Fatalf("repaired choice log is unreadable: %v", readErr)
			}
			outcomes, briefs, starts := 0, 0, 0
			for _, entry := range after.Entries {
				if entry.StepRef == nil {
					continue
				}
				if *entry.StepRef == "option_choice" && entry.Kind == "artifact_published" {
					if entry.Facts["artifact_type"] == optionChoiceOutcomeV4 {
						outcomes++
					}
					if entry.Facts["artifact_type"] == "chorus-review.implementation-brief.v4" {
						briefs++
					}
				}
				if *entry.StepRef == "implementation_report" && entry.Kind == "stage_started" {
					starts++
				}
			}
			if outcomes != 1 || briefs != 1 || starts != 1 {
				t.Fatalf("choice %s cut duplicated effects: brief=%d outcome=%d start=%d", cut, briefs, outcomes, starts)
			}
		}
		if os.Getenv("CHORUS_TEST_IMPLEMENTATION_REPORT_RED") == "1" {
			if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
				t.Fatalf("selected brief report successor cannot present: %s %v", out, e)
			}
			next := readRunState(t, path)
			if next.PendingInteraction == nil || next.NextStepRef == nil || *next.NextStepRef != "implementation_report" {
				t.Fatalf("selected exact brief did not present one factual implementation report: %+v", next.PendingInteraction)
			}
			reportBrief, e := readJSON[implementationReportBriefWireV2](mustReader(t, path), next.PendingInteraction.Brief)
			if e != nil || reportBrief.ImplementationBriefRef != stepByRef(&chosen, "option_choice").Outputs[0].Content || len(reportBrief.Obligations) != len(published.Obligations) || len(reportBrief.Risks) != len(published.Risks) {
				t.Fatalf("report presentation changed selected brief: %+v %v", reportBrief, e)
			}
			if os.Getenv("CHORUS_TEST_V8_READER") == "1" {
				assertCompositionReadOnlyListen(t, path, true, true, true, false)
			}
			if extra := os.Getenv("CHORUS_TEST_IMPLEMENTATION_REPORT_DISPLAY_EXTRA"); extra != "" {
				display, readErr := mustReader(t, path).ReadBlob(reportBrief.DisplayPrompt)
				if readErr != nil || !bytes.Contains(display, []byte(extra)) {
					t.Fatalf("custom report display did not reach presentation: %v", readErr)
				}
				for _, input := range generation.Inputs {
					if input.ArtifactType == request.ExecutorRequestSchemaV8 {
						wire, readErr := mustReader(t, path).ReadBlob(input.Content)
						if readErr != nil || bytes.Contains(wire, []byte(extra)) {
							t.Fatalf("report display leaked to model executor request: %v", readErr)
						}
					}
				}
			}
			if os.Getenv("CHORUS_TEST_FAMILY_CUE_MATRIX") == "implementation_report" {
				assertCurrentV8CueMatrix(t, installed, path, root, "implementation_report", map[string]any{"response_schema": "chorus-review.implementation-report-response.v2", "implementation_brief_ref": reportBrief.ImplementationBriefRef, "action": "stop"})
			}
			if os.Getenv("CHORUS_TEST_IMPLEMENTATION_REPORT_STOP") == "1" {
				stop := writeStructuredCue(t, root, "stop-implementation-report.yaml", next.PendingInteraction.InteractionRef, map[string]any{"response_schema": "chorus-review.implementation-report-response.v2", "implementation_brief_ref": reportBrief.ImplementationBriefRef, "action": "stop"})
				if out, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", stop); e != nil {
					t.Fatalf("report Stop could not close: %s %v", out, e)
				}
				stopped := readRunState(t, path)
				report := stepByRef(&stopped, "implementation_report")
				if stopped.Run.Status != "terminal" || stopped.PendingInteraction != nil || report == nil || len(report.Outputs) != 1 || report.Outputs[0].ArtifactType != implementationReportOutcomeV2 {
					t.Fatalf("report Stop fabricated report or re-prompted: %+v", stopped)
				}
				return
			}
			evidence := map[string]any{"evidence_unavailable_reason": "offline fixture has no implementation evidence"}
			obligations := make([]any, 0, len(reportBrief.Obligations))
			for _, item := range reportBrief.Obligations {
				row := map[string]any{"obligation_ref": item.Ref, "kind": item.Kind, "summary": "Work remains open in this fixture.", "evidence": evidence}
				if item.Kind == "implementation" {
					row["outcome"] = "not_implemented"
				} else {
					row["performance"] = "not_performed"
				}
				obligations = append(obligations, row)
			}
			risks := make([]any, 0, len(reportBrief.Risks))
			for _, item := range reportBrief.Risks {
				risks = append(risks, map[string]any{"risk_ref": item.Ref, "exposure": "remaining", "summary": "Risk remains in this fixture.", "evidence": evidence})
			}
			response := map[string]any{"response_schema": "chorus-review.implementation-report-response.v2", "implementation_brief_ref": reportBrief.ImplementationBriefRef, "action": "report", "terminal_disposition": "unresolved", "rationale": "The selected work has not been implemented or verified.", "accepted_risk_refs": []string{}, "report": map[string]any{"summary": "Implementation is unfinished.", "preparation": "manual", "obligations": obligations, "original_risks": risks, "new_risks": []any{}}}
			falseRef := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("0", 64), ByteLength: 1}
			bogus := append([]any(nil), obligations...)
			first := map[string]any{}
			for k, v := range obligations[0].(map[string]any) {
				first[k] = v
			}
			first["evidence"] = map[string]any{"evidence_refs": []any{map[string]any{"artifact_type": "chorus-review.nonexistent.v1", "content": falseRef}}}
			bogus[0] = first
			fakeEvidence := map[string]any{"summary": "Bogus citation", "preparation": "manual", "obligations": bogus, "original_risks": risks, "new_risks": []any{}}
			acceptedWithoutTerminal := map[string]any{"summary": "Omitted acceptance", "preparation": "manual", "obligations": obligations, "original_risks": risks, "new_risks": []any{}}
			if len(risks) > 0 {
				acceptedRisks := append([]any(nil), risks...)
				firstRisk := map[string]any{}
				for k, v := range risks[0].(map[string]any) {
					firstRisk[k] = v
				}
				firstRisk["exposure"] = "accepted"
				firstRisk["acceptance_decision_evidence"] = []any{map[string]any{"artifact_type": "chorus-review.cue-response.v2", "content": published.ChoiceAnswerRef}}
				acceptedRisks[0] = firstRisk
				acceptedWithoutTerminal["original_risks"] = acceptedRisks
			} else {
				acceptedWithoutTerminal["new_risks"] = []any{map[string]any{"new_risk_ref": "risk-000001", "statement": "New selected-work risk", "exposure": "accepted", "summary": "Explicit mock risk decision", "evidence": evidence, "acceptance_decision_evidence": []any{map[string]any{"artifact_type": "chorus-review.cue-response.v2", "content": published.ChoiceAnswerRef}}}}
			}
			for i, cell := range []struct {
				id   string
				body map[string]any
			}{
				{next.PendingInteraction.InteractionRef + "-stale", response},
				{next.PendingInteraction.InteractionRef, map[string]any{"response_schema": "chorus-review.implementation-report-response.v2", "implementation_brief_ref": reportBrief.ImplementationBriefRef, "action": "report", "terminal_disposition": "unresolved", "rationale": "Incomplete obligations", "accepted_risk_refs": []string{}, "report": map[string]any{"summary": "Incomplete", "preparation": "manual", "obligations": []any{}, "original_risks": risks, "new_risks": []any{}}}},
				{next.PendingInteraction.InteractionRef, map[string]any{"response_schema": "chorus-review.implementation-report-response.v2", "implementation_brief_ref": reportBrief.ImplementationBriefRef, "action": "confirm", "terminal_disposition": "unresolved", "rationale": "Unknown action", "accepted_risk_refs": []string{}, "report": response["report"]}},
				{next.PendingInteraction.InteractionRef, map[string]any{"response_schema": "chorus-review.implementation-report-response.v2", "implementation_brief_ref": reportBrief.ImplementationBriefRef, "action": "report", "terminal_disposition": "unresolved", "rationale": "Legacy checkpoint", "accepted_risk_refs": []string{}, "report": response["report"], "checkpoint_ref": reportBrief.ImplementationBriefRef, "revision": 1}},
				{next.PendingInteraction.InteractionRef, map[string]any{"response_schema": "chorus-review.implementation-report-response.v2", "implementation_brief_ref": reportBrief.ImplementationBriefRef, "action": "report", "terminal_disposition": "unresolved", "rationale": "Missing cited evidence", "accepted_risk_refs": []string{}, "report": fakeEvidence}},
				{next.PendingInteraction.InteractionRef, map[string]any{"response_schema": "chorus-review.implementation-report-response.v2", "implementation_brief_ref": reportBrief.ImplementationBriefRef, "action": "report", "terminal_disposition": "completed", "rationale": "Accepted risk omitted", "accepted_risk_refs": []string{}, "report": acceptedWithoutTerminal}},
			} {
				before := managedBytes(t, path)
				cue := writeStructuredCue(t, root, fmt.Sprintf("bad-report-%d.yaml", i), cell.id, cell.body)
				if _, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", cue); e == nil || !equalBytes(before, managedBytes(t, path)) {
					t.Fatalf("invalid report cue %d was retained: %v", i, e)
				}
			}
			cue := writeStructuredCue(t, root, "unfinished-report.yaml", next.PendingInteraction.InteractionRef, response)
			if out, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", cue); e != nil {
				t.Fatalf("complete factual report cannot close: %s %v", out, e)
			}
			terminal := readRunState(t, path)
			reportStep := stepByRef(&terminal, "implementation_report")
			if terminal.Run.Status != "terminal" || terminal.PendingInteraction != nil || reportStep == nil || reportStep.Status != "completed" || len(reportStep.Outputs) != 2 || reportStep.Outputs[0].ArtifactType != "chorus-review.implementation-report.v2" || reportStep.Outputs[1].ArtifactType != implementationReportOutcomeV2 {
				t.Fatalf("report did not publish exact report and linked terminal: %+v", terminal)
			}
			if os.Getenv("CHORUS_TEST_V8_READER") == "1" {
				assertCompositionReadOnlyListen(t, path, true, true, true, true)
				assertCompositionPublishedReport(t, path, true)
			}
			beforeDuplicate := managedBytes(t, path)
			if _, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", cue); e == nil || !equalBytes(beforeDuplicate, managedBytes(t, path)) {
				t.Fatalf("duplicate terminal report cue was retained or accepted: %v", e)
			}
			view, readErr := os.ReadFile(filepath.Join(path, "report.md"))
			if readErr != nil || !bytes.Contains(view, []byte("Factual implementation report")) || !bytes.Contains(view, []byte("not_implemented")) || !bytes.Contains(view, []byte("not_performed")) || !bytes.Contains(view, []byte("unresolved")) {
				t.Fatalf("report observer did not describe actual failed/unperformed accounting: %v", readErr)
			}
			if cut := inputs.implementationReportCut; cut != "" {
				logged, e := ReadReducedRunLogV2(mustReader(t, path), path)
				if e != nil || logged.FirstUnreadable != nil {
					t.Fatalf("report cut log is unreadable: %v", e)
				}
				at := 0
				for i, entry := range logged.Entries {
					if entry.StepRef == nil || *entry.StepRef != "implementation_report" {
						continue
					}
					if cut == "answer" && entry.Kind == "interaction_answered" && entry.Facts["interaction_id"] == next.PendingInteraction.InteractionRef {
						at = i + 1
						break
					}
					if entry.Kind == "artifact_published" && ((cut == "report" && entry.Facts["artifact_type"] == "chorus-review.implementation-report.v2") || (cut == "outcome" && entry.Facts["artifact_type"] == implementationReportOutcomeV2)) {
						at = i + 1
						break
					}
					if cut == "closure" && entry.Kind == "stage_finished" {
						at = i + 1
						break
					}
					if cut == "terminal" && entry.Kind == "run_terminal" {
						at = i + 1
						break
					}
				}
				if at == 0 {
					t.Fatalf("report cut %s has no logged boundary", cut)
				}
				file := filepath.Join(path, store.RunLogV2Name)
				raw, e := os.ReadFile(file)
				if e != nil {
					t.Fatal(e)
				}
				lines := bytes.SplitAfter(raw, []byte{'\n'})
				if at > len(lines) {
					t.Fatal("report cut exceeds log")
				}
				if e = os.WriteFile(file, bytes.Join(lines[:at], nil), 0600); e != nil {
					t.Fatal(e)
				}
				if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
					t.Fatalf("report %s cut cannot complete: %s %v", cut, out, e)
				}
				repaired := readRunState(t, path)
				owner := stepByRef(&repaired, "implementation_report")
				if repaired.Run.Status != "terminal" || owner == nil || len(owner.Outputs) != 2 || owner.Outputs[0] != reportStep.Outputs[0] || owner.Outputs[1] != reportStep.Outputs[1] {
					t.Fatalf("report %s cut lost exact output/terminal: %+v", cut, repaired)
				}
				suffix, e := ReadReducedRunLogV2(mustReader(t, path), path)
				if e != nil || suffix.FirstUnreadable != nil {
					t.Fatalf("repaired report log unreadable: %v", e)
				}
				reports, outcomes, terminals := 0, 0, 0
				for _, entry := range suffix.Entries {
					if entry.StepRef == nil || *entry.StepRef != "implementation_report" {
						continue
					}
					if entry.Kind == "artifact_published" {
						if entry.Facts["artifact_type"] == "chorus-review.implementation-report.v2" {
							reports++
						}
						if entry.Facts["artifact_type"] == implementationReportOutcomeV2 {
							outcomes++
						}
					}
					if entry.Kind == "run_terminal" {
						terminals++
					}
				}
				if reports != 1 || outcomes != 1 || terminals != 1 {
					t.Fatalf("report %s cut duplicated effects: report=%d outcome=%d terminal=%d", cut, reports, outcomes, terminals)
				}
			}
			if os.Getenv("CHORUS_TEST_V8_ARCHIVE") == "1" {
				assertCompositionArchiveParity(t, installed, path, "completed")
			}
			return
		}
		assertImplementationReportPendingFromBrief(t, installed, path)
		return
	}
	assertCompletedOptionsChoicePresentation(t, installed, path)
	return
}
