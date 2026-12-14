package run

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/buildinfo"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/store"
)

// This process fixture starts at the verified physical bundle, not a fabricated
// State checkpoint or a Grouping-derived ballot. The first RED establishes
// whether a captured chorus roster can even present the selected R1 input.
func TestCompositionLegacyCutover(t *testing.T) { exerciseCompositionLegacyCutover(t, 4, false) }

// The old prompt files exist at genuine catalog selectors but must never be
// selected or read by a fresh v3 Review/Framing/Options path.
func TestCompositionPoisonedObsoletePromptFilesStayInactive(t *testing.T) {
	t.Setenv("CHORUS_TEST_POISON_OLD_PROMPTS", "1")
	exerciseCompositionLegacyCutover(t, 4, false)
}

// Both captured Review and downstream Framing requests must refuse altered
// carried fixture authority at the real attempt/restoration admission boundary.
func TestCompositionV8FixtureBindingTamperRefusesBeforeDispatch(t *testing.T) {
	exerciseNativeFixtureBindingTamper(t)
}

// A replayed prefix can require a separately accepted native scope where
// the uninterrupted path had no outstanding ownership uncertainty.
func continueFixtureOnward(t *testing.T, root, installed, path string, state State, step string, count int) State {
	t.Helper()
	return continueCountedFixtureOnward(t, root, installed, path, state, step, count, func() int { return questionAttemptLaunches051(t, root) })
}

func continueCountedFixtureOnward(t *testing.T, root, installed, path string, state State, step string, count int, launches func() int) State {
	t.Helper()
	if state.PendingInteraction == nil {
		return state
	}
	id := state.PendingInteraction.InteractionRef
	log, err := ReadReducedRunLogV2(mustReader(t, path), path)
	if err != nil || log.FirstUnreadable != nil {
		t.Fatalf("unreadable onward replay prefix: %v %+v", err, log.FirstUnreadable)
	}
	pending := log.State.Interactions[id]
	if pending.Onward == nil {
		return state
	}
	scope := pending.Onward.Scope
	if scope.Step != step || len(scope.Members) != count {
		t.Fatalf("replay offered %s with %d members, want %s with %d", scope.Step, len(scope.Members), step, count)
	}
	rawBrief, err := mustReader(t, path).ReadBlob(state.PendingInteraction.Brief)
	if err != nil {
		t.Fatal(err)
	}
	checkInteractionBriefSchema057(t, fixtureInteractionBriefSchema057(t, installed), rawBrief, nativeOnwardCatalogFactsSchema)
	before, starts := managedBytes(t, path), launches()
	if out, err := parallelFixtureCLI(t.Context(), installed, "sing", "--run", path); err != nil || !equalBytes(before, managedBytes(t, path)) || launches() != starts {
		t.Fatalf("pending replay scope was not stable: %s %v", out, err)
	}
	digest, err := prepareWaveJSON(&scope)
	if err != nil {
		t.Fatal(err)
	}
	answer := writeStructuredCue(t, root, "proceed-"+step+".yaml", id, nativeOnwardResponse{nativeOnwardResponseSchema, "proceed", pending.Revision, digest.Ref.BlobRef})
	if out, err := parallelFixtureCLI(t.Context(), installed, "cue", path, "--answer", answer); err != nil {
		t.Fatalf("replay could not proceed with its exact %s scope: %s %v", step, out, err)
	}
	if got := launches() - starts; got != count {
		t.Fatalf("replay started %d calls after consent for %d", got, count)
	}
	return readRunState(t, path)
}

func exerciseCompositionLegacyCutover(t *testing.T, questionCap int, consensus bool, beforeAnswer ...func(*testing.T, string, string, string, State, semanticQuestionBriefV1)) {
	exerciseCompositionLegacyCutoverWithAction(t, questionCap, consensus, false, "", beforeAnswer...)
}

func exerciseCompositionLegacyCutoverWithAction(t *testing.T, questionCap int, consensus, stopF1 bool, ballotFailureMode string, beforeAnswer ...func(*testing.T, string, string, string, State, semanticQuestionBriefV1)) {
	exerciseCompositionLegacyCutoverWithCapacity(t, questionCap, consensus, stopF1, ballotFailureMode, 0, beforeAnswer...)
}

func exerciseCompositionLegacyCutoverWithCapacity(t *testing.T, questionCap int, consensus, stopF1 bool, ballotFailureMode string, parallelCapacity int, beforeAnswer ...func(*testing.T, string, string, string, State, semanticQuestionBriefV1)) {
	root := currentCompositionCaptureRoot(t)
	if ballotFailureMode == "cut_ballots_partial_first" || strings.HasPrefix(ballotFailureMode, "retry_cut_") || ballotFailureMode == "remap" || os.Getenv("CHORUS_TEST_OPTIONS_RECOVERY_REMAP") == "1" || os.Getenv("CHORUS_TEST_OPTIONS_GEN_FAIL") == "1" || os.Getenv("CHORUS_TEST_OPTIONS_EVAL_FAILED_CUT_COUNTER") == "1" {
		t.Setenv("CHORUS_FIXTURE_COUNT_FILE", filepath.Join(root, "calls"))
	}
	source := productTestPath(t, ".")
	head := exec.Command("git", "rev-parse", "HEAD")
	head.Dir = source
	raw, e := head.Output()
	if e != nil {
		t.Fatal(e)
	}
	release := buildinfo.Identity{Version: "v0.0.0-spec047-ballots", Commit: strings.TrimSpace(string(raw)), OperatingSystem: runtime.GOOS, Architecture: runtime.GOARCH}
	binary := filepath.Join(root, "candidate")
	build := exec.Command("go", "build", "-p=1", "-buildvcs=false", "-trimpath", "-ldflags", fmt.Sprintf("-X github.com/wikey/chorus-review/internal/buildinfo.version=%s -X github.com/wikey/chorus-review/internal/buildinfo.commit=%s", release.Version, release.Commit), "-o", binary, "./cmd/chorus-review")
	build.Dir = source
	if out, e := buildRunTestExecutable(t, build, binary); e != nil {
		t.Fatalf("build: %s: %v", out, e)
	}
	installed := stageParallelProcessBundle(t, root, source, binary, release)
	bundle, profiles, catalog, held := parallelV3ProcessInputs(t, root, buildFixture(t), 0)
	profile, e := os.ReadFile(profiles)
	if e != nil {
		t.Fatal(e)
	}
	profile = bytes.Replace(profile, []byte("    prompt_refs:\n"), []byte(`    framing_strategy: component_preserving_chorus
    framing: {max_parallel_calls: 0}
    framing_chorus:
      question_review_role: systems_architect
      size: 3
      required_roles: [systems_architect, product_manager, documentation_writer]
      member_ballot_limits: {max_major_effort_selections: 1, max_boundary_amendments: 1}
      counsel_priority_limits: {high: 2, medium: 4, low: 100}
    question_policy: {max_immediate_questions: 4}
    prompt_refs:
      framing_input_display: {prompt_id: framing-display-v3}
      framing_ballot: {prompt_id: ballot-v3}
      framing_counsel: {prompt_id: counsel-v3}
      framing_question_generation: {prompt_id: question-generation-v1}
      framing_questions_display: {prompt_id: questions-v3}
      remediation_portfolio_display: {prompt_id: portfolio-v3}
`), 1)
	if low := os.Getenv("CHORUS_TEST_COUNSEL_LOW_LIMIT"); low != "" {
		profile = bytes.Replace(profile, []byte("counsel_priority_limits: {high: 2, medium: 4, low: 100}"), []byte("counsel_priority_limits: {high: 2, medium: 4, low: "+low+"}"), 1)
	}
	if effort := os.Getenv("CHORUS_TEST_BALLOT_EFFORT_LIMIT"); effort != "" {
		profile = bytes.Replace(profile, []byte("max_major_effort_selections: 1"), []byte("max_major_effort_selections: "+effort), 1)
	}
	profile = bytes.Replace(profile, []byte("framing: {max_parallel_calls: 0}"), []byte(fmt.Sprintf("framing: {max_parallel_calls: %d}", parallelCapacity)), 1)
	if os.Getenv("CHORUS_TEST_OPTIONS_INPUT") == "1" {
		profile = bytes.Replace(profile, []byte("    prompt_refs:\n"), []byte("    options_chorus:\n      roles: [systems_architect]\n      generation_context: framed_general\n      max_candidates_per_member: 2\n      max_parallel_calls: 0\n    posture: {option_mode: generated_only}\n    prompt_refs:\n      options_input_display: {prompt_id: options-input-v3}\n      option_generation: {prompt_id: option-gen-v3}\n      option_choice_display: {prompt_id: option-choice-v3}\n      implementation_disposition_display: {prompt_id: impl-display-v3}\n"), 1)
		if cap := os.Getenv("CHORUS_TEST_OPTIONS_HELD_CAP"); cap != "" {
			profile = bytes.Replace(profile, []byte("max_candidates_per_member: 2\n      max_parallel_calls: 0"), []byte("max_candidates_per_member: 2\n      max_parallel_calls: "+cap), 1)
		}
		if os.Getenv("CHORUS_TEST_OPTIONS_CROSS") == "1" {
			profile = bytes.Replace(profile, []byte("roles: [systems_architect]\n      generation_context: framed_general"), []byte("roles: [systems_architect, product_manager]\n      generation_context: framed_general"), 1)
			profile = bytes.Replace(profile, []byte("posture: {option_mode: generated_only}"), []byte("posture: {option_mode: cross_scored}"), 1)
			profile = bytes.Replace(profile, []byte("      option_generation: {prompt_id: option-gen-v3}\n"), []byte("      option_generation: {prompt_id: option-gen-v3}\n      option_evaluation: {prompt_id: option-eval-v3}\n"), 1)
		}
	}
	profile = bytes.Replace(profile, []byte("question_policy: {max_immediate_questions: 4}"), []byte(fmt.Sprintf("question_policy: {max_immediate_questions: %d}", questionCap)), 1)
	if questionCap == 0 {
		profile = bytes.Replace(profile, []byte("      framing_questions_display: {prompt_id: questions-v3}\n"), nil, 1)
		profile = bytes.Replace(profile, []byte("      framing_question_generation: {prompt_id: question-generation-v1}\n"), nil, 1)
	}
	if e := os.WriteFile(profiles, profile, 0600); e != nil {
		t.Fatal(e)
	}
	prompts := filepath.Join(filepath.Dir(profiles), "prompts.yaml")
	initial, e := os.ReadFile(prompts)
	if e != nil {
		t.Fatal(e)
	}
	ids := []string{"framing-display-v3", "ballot-v3", "counsel-v3", "question-generation-v1", "questions-v3", "portfolio-v3"}
	if os.Getenv("CHORUS_TEST_OPTIONS_INPUT") == "1" {
		ids = append(ids, "options-input-v3", "option-gen-v3", "option-choice-v3", "impl-display-v3")
		if os.Getenv("CHORUS_TEST_OPTIONS_CROSS") == "1" {
			ids = append(ids, "option-eval-v3")
		}
	}
	for _, id := range ids {
		initial = append(initial, []byte("  - {prompt_id: "+id+", file: prompts/"+id+".md}\n")...)
		content := []byte("Captured " + id + ".\n")
		if family := os.Getenv("CHORUS_TEST_FAMILY_CUE_MATRIX"); family == "framing_questions" && id == "questions-v3" || family == "framing_portfolio" && id == "portfolio-v3" || (family == "chorus_options_input" || family == "single_options_input") && id == "options-input-v3" || family == "option_choice" && id == "option-choice-v3" || family == "implementation_report" && id == "impl-display-v3" {
			content = append(content, []byte(v8CueDisplayMarker)...)
		}
		if id == "option-eval-v3" {
			content, e = os.ReadFile(filepath.Join(source, "internal", "run", "testdata", "options-evaluation-v3.md"))
			if e != nil {
				t.Fatal(e)
			}
		}
		if id == "option-gen-v3" && os.Getenv("CHORUS_TEST_OPTIONS_INPUT") == "1" {
			content, e = os.ReadFile(filepath.Join(source, "internal", "run", "testdata", "options-generation-general-v3.md"))
			if e != nil {
				t.Fatal(e)
			}
			if extra := os.Getenv("CHORUS_TEST_OPTIONS_GEN_PROMPT_EXTRA"); extra != "" {
				content = append(content, []byte(extra)...)
			}
		}
		if id == "option-eval-v3" {
			if extra := os.Getenv("CHORUS_TEST_OPTIONS_EVAL_PROMPT_EXTRA"); extra != "" {
				content = append(content, []byte(extra)...)
			}
		}
		if id == "option-choice-v3" {
			content = append(content, []byte(os.Getenv("CHORUS_TEST_OPTIONS_CHOICE_DISPLAY_EXTRA"))...)
		}
		if id == "impl-display-v3" {
			content = append(content, []byte(os.Getenv("CHORUS_TEST_IMPLEMENTATION_REPORT_DISPLAY_EXTRA"))...)
		}
		if id == "question-generation-v1" {
			content, e = os.ReadFile(filepath.Join(source, "config", "review-semantics-source", "prompts", "framing-question-generation-v1.md"))
			if e != nil {
				t.Fatal(e)
			}
		}
		if id == "counsel-v3" {
			content, e = os.ReadFile(filepath.Join(source, "config", "review-semantics-source", "prompts", "framing-problem-counsel-v1.md"))
			if e != nil {
				t.Fatal(e)
			}
		}
		if e := os.WriteFile(filepath.Join(filepath.Dir(profiles), "prompts", id+".md"), content, 0600); e != nil {
			t.Fatal(e)
		}
	}
	if os.Getenv("CHORUS_TEST_POISON_OLD_PROMPTS") == "1" {
		for _, retired := range []struct{ id, file string }{{"remediation-grouping", "remediation-grouping-v1.0.0.md"}, {"decision-frame-display", "decision-frame-display-v1.1.2.md"}} {
			initial = append(initial, []byte("  - {prompt_id: "+retired.id+", file: prompts/"+retired.file+"}\n")...)
			if e = os.WriteFile(filepath.Join(filepath.Dir(profiles), "prompts", retired.file), []byte{0xff, 0xfe, 0x00}, 0600); e != nil {
				t.Fatal(e)
			}
		}
	}
	if e := os.WriteFile(prompts, initial, 0600); e != nil {
		t.Fatal(e)
	}
	if custom := os.Getenv("CHORUS_TEST_CONTROL_DISPLAY_EXTRA"); custom != "" {
		path := filepath.Join(filepath.Dir(profiles), "prompts", "control-v3.md")
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(path, append(raw, []byte(custom)...), 0600); err != nil {
			t.Fatal(err)
		}
	}
	target, e := os.ReadFile(catalog)
	if e != nil {
		t.Fatal(e)
	}
	target = bytes.ReplaceAll(target, []byte("[review-response-v1-shared-v2, grouping-"), []byte("[review-response-v1-shared-v2, raw-finding-ballot-response-v2-shared, problem-counsel-v2-shared, semantic-framing-questions-v1-shared, grouping-"))
	if os.Getenv("CHORUS_TEST_OPTIONS_INPUT") == "1" {
		target = bytes.ReplaceAll(target, []byte("semantic-framing-questions-v1-shared, grouping-"), []byte("semantic-framing-questions-v1-shared, framed-option-candidates-general-v2-shared, grouping-"))
		if os.Getenv("CHORUS_TEST_OPTIONS_CROSS") == "1" {
			target = bytes.ReplaceAll(target, []byte("framed-option-candidates-general-v2-shared, grouping-"), []byte("framed-option-candidates-general-v2-shared, framed-option-evaluations-v2-shared, grouping-"))
		}
	}
	if e := os.WriteFile(catalog, target, 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.MkdirAll(held, 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(held, "release-all"), nil, 0600); e != nil {
		t.Fatal(e)
	}
	if ballotFailureMode == "cleanup_resume" {
		if len(beforeAnswer) != 1 {
			t.Fatal("cleanup resume fixture needs preparation and recovery observer")
		}
		beforeAnswer[0](t, root, installed, "", State{}, semanticQuestionBriefV1{})
	}
	bundle = relocateCompositionCaptureInputs(t, root, bundle)
	data, e := parallelFixtureCLI(context.Background(), installed, "sing", "--profile", "controlled-v3", "--focus", "controlled-v2", "--review-bundle", bundle)
	var initialRun SingResult
	if e != nil || json.Unmarshal(data, &initialRun) != nil || initialRun.Run == nil {
		t.Fatalf("chorus Review did not reach actual Control: %s %v", data, e)
	}
	path := *initialRun.Run
	state := readRunState(t, path)
	reader := mustReader(t, path)
	resolution, e := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
	if e != nil {
		t.Fatal(e)
	}
	if os.Getenv("CHORUS_TEST_POISON_OLD_PROMPTS") == "1" {
		for _, binding := range resolution.PromptBindings {
			if binding.PromptID == "remediation-grouping" || binding.PromptID == "decision-frame-display" {
				t.Fatalf("poisoned predecessor prompt selected: %s", binding.PromptID)
			}
		}
	}
	schemaNames := []string{"forward-interaction-brief-v1", "framing-input-response-v2", "framing-input-v2", "interaction-outcome-v2", "review-context-v1", "framing-output-v2", "problem-portfolio-v1", "problem-portfolio-response-v1", "problem-options-input-v1", "problem-options-input-response-v1", "raw-finding-ballot-response-v2", "raw-finding-ballot-generation-v2", "problem-counsel-v2", "problem-counsel-generation-v2", "semantic-framing-questions-v1", "semantic-framing-questions-generation-v1", "raw-finding-ballot-v2", "raw-ballot-wave-v2", "counsel-wave-v1", "framing-text-answers-v1"}
	if os.Getenv("CHORUS_TEST_OPTIONS_INPUT") == "1" {
		schemaNames = append(schemaNames, "options-frame-v2", "options-generation-result-v2", "options-generation-wave-v2", "options-evaluation-result-v2", "options-evaluation-wave-v2", "option-choice-response-v3", "option-choice-brief-v3", "option-choice-outcome-v3", "implementation-brief-v3", "implementation-report-response-v2", "implementation-report-brief-v2", "implementation-report-v2", "implementation-report-outcome-v2", "framed-option-candidates-v2", "framed-option-candidates-general-v2")
		if os.Getenv("CHORUS_TEST_OPTIONS_CROSS") == "1" {
			schemaNames = append(schemaNames, "framed-option-evaluations-v2", "framed-option-evaluations-v2-shared")
		}
	}
	if freshRunGraphIdentity == RunChosenAnswersGraphIdentityV1 {
		for i, name := range schemaNames {
			switch name {
			case "problem-options-input-response-v1":
				schemaNames[i] = "problem-options-input-response-v2"
			case "option-choice-outcome-v3":
				schemaNames[i] = "option-choice-outcome-v4"
			case "implementation-brief-v3":
				schemaNames[i] = "implementation-brief-v4"
			}
		}
	}
	if len(resolution.DeliberationBinding) != len(schemaNames) {
		t.Fatalf("native capture has %d schema bindings, want %d", len(resolution.DeliberationBinding), len(schemaNames))
	}
	for _, name := range schemaNames {
		ref, bytes, e := capturedForwardSchema(reader, resolution, name)
		if e != nil || ref.BlobRef == "" || len(bytes) == 0 {
			t.Fatalf("native schema %s lacks captured root: %v", name, e)
		}
	}
	if ref, _, e := capturedForwardSchema(reader, resolution, "single-framing-recommendation-v2"); e == nil || ref.BlobRef != "" {
		t.Fatal("chorus root captured a disabled single-proposer recommendation schema")
	}
	if state.PendingInteraction == nil || stepByRef(&state, "framing_input") == nil {
		t.Fatalf("satisfied chorus Review did not present captured framing_input during sing: %+v", state)
	}
	if state.ReviewControl.CompletedReviewRef == nil || state.ReviewControl.ApprovedReviewRecordRef != nil {
		t.Fatalf("satisfied chorus Review lacks its factual completion: %+v", state.ReviewControl)
	}
	brief, err := readJSON[framingInputBriefV1](mustReader(t, path), state.PendingInteraction.Brief)
	if err != nil || brief.Facts.PresentedInputRef.BlobRef == "" {
		t.Fatalf("chorus choice lacks admitted selected input: %+v %v", brief, err)
	}
	selection := map[string]any{"response_schema": framingInputResponseV2, "action": "use_presented", "presented_input_ref": brief.Facts.PresentedInputRef}
	if os.Getenv("CHORUS_TEST_COUNSEL_ATTACHMENT") == "1" {
		input, err := readJSON[deliberate.FramingInputV2](reader, brief.Facts.PresentedInputRef)
		if err != nil || len(input.Findings) == 0 {
			t.Fatal("attachment fixture lacks presented findings", err)
		}
		attachment := []byte("native Counsel attachment: Ω\n\x00\xff")
		digest := sha256.Sum256(attachment)
		ref := store.ContentRef{BlobRef: "sha256:" + hex.EncodeToString(digest[:]), ByteLength: int64(len(attachment))}
		input.Findings[0].SourceRefs = append(input.Findings[0].SourceRefs, ref)
		wire, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		inputDigest := sha256.Sum256(wire)
		selection["action"] = "submit_alternate"
		selection["alternate_input"] = map[string]any{"media_type": "application/json", "encoding": "base64", "byte_length": len(wire), "sha256": "sha256:" + hex.EncodeToString(inputDigest[:]), "data": base64.StdEncoding.EncodeToString(wire), "attachments": []any{map[string]any{"media_type": "application/octet-stream", "encoding": "base64", "byte_length": len(attachment), "sha256": ref.BlobRef, "data": base64.StdEncoding.EncodeToString(attachment)}}}
	}
	selected := writeStructuredCue(t, root, "select-chorus-input.yaml", state.PendingInteraction.InteractionRef, selection)
	if ballotFailureMode == "held" {
		script := filepath.Join(root, "offline-fixture")
		wrapper, err := os.ReadFile(script)
		if err != nil {
			t.Fatal(err)
		}
		modified := bytes.Replace(wrapper, []byte("CHORUS_FIXTURE_PARALLEL_TASK_PREFIX=review"), []byte("CHORUS_FIXTURE_PARALLEL_TASK_PREFIX=framing-ballot-"), 1)
		if bytes.Equal(wrapper, modified) {
			t.Fatal("held ballot fixture did not switch off completed Review")
		}
		if err = os.WriteFile(script, modified, 0700); err != nil {
			t.Fatal(err)
		}
		if err = os.Remove(filepath.Join(held, "release-all")); err != nil {
			t.Fatal(err)
		}
		type commandResult struct {
			data []byte
			err  error
		}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan commandResult, 1)
		consumed := false
		go func() {
			out, err := parallelFixtureCLI(ctx, installed, "cue", path, "--answer", selected)
			done <- commandResult{out, err}
		}()
		t.Cleanup(func() {
			cancel()
			if consumed {
				return
			}
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				t.Error("held ballot process failed to drain")
			}
		})
		journey := &heldFramingJourney{dir: held, run: path}
		starts := func() []heldFixtureEvent {
			current := []heldFixtureEvent{}
			for _, event := range heldStarts(t, held) {
				if strings.HasPrefix(event.task, "framing-ballot-") {
					current = append(current, event)
				}
			}
			return current
		}
		wait := func(want int) []heldFixtureEvent {
			deadline := time.Now().Add(15 * time.Second)
			for {
				current := starts()
				if len(current) >= want {
					return current
				}
				if time.Now().After(deadline) {
					t.Fatalf("held ballots started %d/%d at cap %d", len(current), want, parallelCapacity)
				}
				time.Sleep(3 * time.Millisecond)
			}
		}
		if parallelCapacity == 1 {
			for index := 1; index <= 3; index++ {
				current := wait(index)
				if len(current) != index {
					t.Fatalf("cap 1 started next ballot before releasing prior: %+v", current)
				}
				if index == 1 {
					time.Sleep(25 * time.Millisecond)
					if len(starts()) != 1 {
						t.Fatal("cap 1 started overlapping peer")
					}
				}
				releaseHeld(t, journey, current[index-1].task)
			}
		} else {
			current := wait(3)
			if len(current) != 3 {
				t.Fatalf("cap %d admitted wrong number of independent peer starts: %+v", parallelCapacity, current)
			}
			for _, event := range current {
				releaseHeld(t, journey, event.task)
			}
		}
		select {
		case result := <-done:
			consumed = true
			data, e = result.data, result.err
		case <-time.After(15 * time.Second):
			t.Fatal("released ballots failed to drain")
		}
	} else {
		data, e = parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", selected)
	}
	if e != nil {
		t.Fatalf("accepted chorus selected input did not start raw ballots: %s %v", data, e)
	}
	state = readRunState(t, path)
	ballots := stepByRef(&state, "framing_ballots")
	assertCapturedRawBallotLimits(t, mustReader(t, path), state)
	if strings.HasPrefix(ballotFailureMode, "cut_ballots_") {
		boundary := strings.TrimPrefix(ballotFailureMode, "cut_ballots_")
		full, err := ReadReducedRunLogV2(mustReader(t, path), path)
		if err != nil || full.FirstUnreadable != nil {
			t.Fatal(err)
		}
		cut := 0
		firstFinished := false
		seenBallot := false
		assignCount := 0
		for i, entry := range full.Entries {
			if entry.Kind == "stage_started" && entry.StepRef != nil && *entry.StepRef == "framing_ballots" {
				seenBallot = true
			}
			if seenBallot && entry.Kind == "assignment_recorded" {
				assignCount++
				if boundary == "assignment_first" && assignCount == 1 || boundary == "assignment_last" && assignCount == 3 {
					cut = i + 1
					break
				}
			}
			if boundary == "preinputs" && seenBallot && entry.Kind == "wave_recorded" {
				cut = i + 1
				break
			}
			if boundary == "partial_first" && firstFinished && entry.Kind == "assignment_recorded" {
				cut = i + 1
				break
			}
			if entry.StepRef == nil || *entry.StepRef != "framing_ballots" {
				continue
			}
			if boundary == "initial_plan" && entry.Kind == "call_authorized" {
				break
			}
			if boundary == "partial_first" && entry.Kind == "attempt_finished" {
				firstFinished = true
			}
			if boundary == "initial_plan" && entry.Kind == "step_inputs_recorded" || boundary == "settled" && entry.Kind == "wave_settled" || boundary == "outputs" && entry.Kind == "artifact_published" || boundary == "finished" && entry.Kind == "stage_finished" {
				cut = i + 1
				if boundary != "initial_plan" {
					break
				}
			}
		}
		if cut == 0 {
			t.Fatalf("missing ballot %s log cut", boundary)
		}
		logPath := filepath.Join(path, store.RunLogV2Name)
		raw, err := os.ReadFile(logPath)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(logPath, bytes.Join(bytes.SplitAfter(raw, []byte{'\n'})[:cut], nil), 0600); err != nil {
			t.Fatal(err)
		}
		out, reopened := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path)
		if reopened != nil {
			t.Fatalf("ballot %s cut stranded admitted F1: %s %v", boundary, out, reopened)
		}
		resumed := readRunState(t, path)
		if boundary == "partial_first" {
			resumed = continueFixtureOnward(t, root, installed, path, resumed, "framing_ballots", 2)
			resumed = continueFixtureOnward(t, root, installed, path, resumed, "framing_questions", 1)
		}
		assertCapturedRawBallotLimits(t, mustReader(t, path), resumed)
		if stepByRef(&resumed, "framing_ballots").Status != "completed" || resumed.PendingInteraction == nil || stepByRef(&resumed, "framing_questions") == nil {
			t.Fatalf("ballot %s cut lost one admitted F1 successor: ballot_status=%s next=%v pending=%+v result=%s", boundary, stepByRef(&resumed, "framing_ballots").Status, resumed.NextStepRef, resumed.PendingInteraction, out)
		}
		return
	}
	if ballotFailureMode != "" && ballotFailureMode != "held" {
		if ballots == nil || ballots.Status != "awaiting_input" || len(ballots.Attempts) < 3 || state.PendingInteraction == nil {
			t.Fatalf("failed ballot did not retain peers and recovery: ballots=%+v pending=%+v", ballots, state.PendingInteraction)
		}
		if ballotFailureMode == "capture_pending_mixed" {
			if len(beforeAnswer) != 1 {
				t.Fatal("native mixed fixture requires one pending-capture observer")
			}
			beforeAnswer[0](t, root, installed, path, state, semanticQuestionBriefV1{})
			return
		}
		selectedCount, unresolvedCount := 0, 0
		for _, row := range state.AssignmentExecution.Assignments {
			if row.Status == "selected" {
				selectedCount++
			}
			if row.Status == "unresolved" {
				unresolvedCount++
			}
		}
		multiFailure := ballotFailureMode == "multi" || ballotFailureMode == "multi_twice" || strings.HasPrefix(ballotFailureMode, "multi_cut_")
		if !multiFailure && selectedCount != 5 || !multiFailure && unresolvedCount != 1 || multiFailure && (selectedCount != 3 || unresolvedCount != 3) {
			t.Fatalf("failed ballot lost successful Review/ballot peers: selected=%d unresolved=%d", selectedCount, unresolvedCount)
		}
		before := managedBytes(t, path)
		output, continued := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path)
		if continued != nil || !equalBytes(before, managedBytes(t, path)) {
			t.Fatalf("reopening failed ballot replayed a model call or changed pending recovery: %s %v", output, continued)
		}
		if os.Getenv("CHORUS_TEST_RECOVERY_CUE_FAMILY") == "ballots" {
			assertV8RecoveryCueMatrix(t, installed, path, root, "ballots")
		}
		if ballotFailureMode == "observe" {
			return
		}
		if ballotFailureMode == "cleanup_resume" {
			beforeAnswer[0](t, root, installed, path, state, semanticQuestionBriefV1{})
			return
		}
		if ballotFailureMode == "limit_evidence" {
			assertRawBallotLimitEvidence(t, path, state)
			t.Setenv("CHORUS_FIXTURE_BALLOT_COUNTS_TASK", "")
		}
		if os.Getenv("CHORUS_TEST_EDIT_LIVE_BALLOT_LIMITS") == "1" {
			changed := bytes.Replace(profile, []byte("max_major_effort_selections: 1"), []byte("max_major_effort_selections: 7"), 1)
			if bytes.Equal(changed, profile) {
				t.Fatal("live limit edit did not change the original profile")
			}
			if err := os.WriteFile(profiles, changed, 0600); err != nil {
				t.Fatal(err)
			}
		}
		if multiFailure {
			admitted, err := ReadReducedRunLogV2(mustReader(t, path), path)
			if err != nil || admitted.FirstUnreadable != nil {
				t.Fatal(err)
			}
			pending := admitted.State.Interactions[state.PendingInteraction.InteractionRef]
			schema := fixtureRecoveryResponseSchema(t, pending)
			failures := pending.Recovery.Failures
			if len(failures) != 3 {
				t.Fatalf("three failed ballot roles have %d advertised failures", len(failures))
			}
			actions := []any{}
			for _, failure := range failures {
				actions = append(actions, map[string]any{"assignment_ref": failure.Assignment, "action": "retry_same_target"})
			}
			if ballotFailureMode != "multi_twice" {
				t.Setenv("CHORUS_FIXTURE_MALFORM_PREFIX", "")
			}
			answer := writeStructuredCue(t, root, "retry-all-ballots.yaml", state.PendingInteraction.InteractionRef, map[string]any{"response_schema": schema, "action": "resolve_assignments", "assignment_actions": actions})
			output, retried := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", answer)
			if retried != nil {
				t.Fatalf("all three advertised ballot retries were refused: %s %v", output, retried)
			}
			final := readRunState(t, path)
			assertCapturedRawBallotLimits(t, mustReader(t, path), final)
			if ballotFailureMode == "multi_twice" {
				if final.PendingInteraction == nil || stepByRef(&final, "framing_ballots").Status != "awaiting_input" {
					t.Fatal("second failed multi-ballot wave lacked advertised recovery")
				}
				second, err := ReadReducedRunLogV2(mustReader(t, path), path)
				if err != nil || second.FirstUnreadable != nil {
					t.Fatal(err)
				}
				pending := second.State.Interactions[final.PendingInteraction.InteractionRef]
				schema := fixtureRecoveryResponseSchema(t, pending)
				failures := pending.Recovery.Failures
				if len(failures) != 3 {
					t.Fatalf("second wave has %d failures", len(failures))
				}
				actions := []any{}
				for _, failure := range failures {
					actions = append(actions, map[string]any{"assignment_ref": failure.Assignment, "action": "retry_same_target"})
				}
				t.Setenv("CHORUS_FIXTURE_MALFORM_PREFIX", "")
				retry := writeStructuredCue(t, root, "retry-second-ballot-wave.yaml", final.PendingInteraction.InteractionRef, map[string]any{"response_schema": schema, "action": "resolve_assignments", "assignment_actions": actions})
				out, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", retry)
				if e != nil {
					t.Fatalf("second ballot retry did not follow captured lineage: %s %v", out, e)
				}
				final = readRunState(t, path)
				if len(final.AssignmentExecution.Assignments) != 13 || stepByRef(&final, "framing_ballots").Status != "completed" {
					t.Fatal("second multi-ballot wave lost selected roster")
				}
				return
			}
			if len(final.AssignmentExecution.Assignments) != 10 || stepByRef(&final, "framing_ballots").Status != "completed" {
				t.Fatalf("multi-ballot recovery lost selected peers: %+v", final)
			}
			if ballotFailureMode == "multi" && len(beforeAnswer) > 0 {
				brief, err := readJSON[semanticQuestionBriefV1](mustReader(t, path), final.PendingInteraction.Brief)
				if err != nil {
					t.Fatal(err)
				}
				beforeAnswer[0](t, root, installed, path, final, brief)
			}
			if strings.HasPrefix(ballotFailureMode, "multi_cut_") {
				boundary := strings.TrimPrefix(ballotFailureMode, "multi_cut_")
				admitted, err := ReadReducedRunLogV2(mustReader(t, path), path)
				if err != nil || admitted.FirstUnreadable != nil {
					t.Fatal(err)
				}
				cut := 0
				answered := false
				for index, entry := range admitted.Entries {
					if entry.StepRef == nil || *entry.StepRef != "framing_ballots" {
						continue
					}
					if entry.Kind == "interaction_answered" {
						answered = true
					}
					if boundary == "answer" && entry.Kind == "interaction_answered" || answered && boundary == "authorized" && entry.Kind == "call_authorized" || answered && strings.HasPrefix(boundary, "started") && entry.Kind == "attempt_started" {
						cut = index + 1
						break
					}
				}
				if cut == 0 {
					t.Fatal("multi retry lacks log cut")
				}
				logPath := filepath.Join(path, store.RunLogV2Name)
				wire, err := os.ReadFile(logPath)
				if err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(logPath, bytes.Join(bytes.SplitAfter(wire, []byte{'\n'})[:cut], nil), 0600); err != nil {
					t.Fatal(err)
				}
				result, reopened := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path)
				if reopened != nil {
					t.Fatalf("multi retry %s cut lost captured answer: %s %v", boundary, result, reopened)
				}
				resumed := readRunState(t, path)
				assertCapturedRawBallotLimits(t, mustReader(t, path), resumed)
				if strings.HasPrefix(boundary, "started") {
					if stepByRef(&resumed, "framing_ballots").Status != "awaiting_input" || resumed.PendingInteraction == nil || resumed.AssignmentExecution.Assignments[6].Status != "unresolved" || resumed.AssignmentExecution.Assignments[7].Status != "selected" || resumed.AssignmentExecution.Assignments[8].Status != "selected" {
						t.Fatalf("uncertain ballot lost governed peer drain or honest operator recovery: %s/%s/%s", resumed.AssignmentExecution.Assignments[6].Status, resumed.AssignmentExecution.Assignments[7].Status, resumed.AssignmentExecution.Assignments[8].Status)
					}
					logged, err := ReadReducedRunLogV2(mustReader(t, path), path)
					if err != nil || logged.FirstUnreadable != nil {
						t.Fatal(err)
					}
					// Spec049 drains the two genuinely unstarted captured peers
					// before presenting the one uncertain descendant.
					var recoveryWave store.ContentRef
					for index := 6; index <= 8; index++ {
						starts := 0
						for _, attempt := range logged.State.Attempts {
							if attempt.Assignment == resumed.AssignmentExecution.Assignments[index].AssignmentArtifactRef {
								starts++
								if recoveryWave.BlobRef == "" {
									recoveryWave = attempt.Wave
								}
								if recoveryWave != attempt.Wave {
									t.Fatal("drain manufactured a carry wave")
								}
							}
						}
						if starts != 1 {
							t.Fatal("captured descendant replayed or peer was not actually dispatched")
						}
					}
					wave, err := readJSON[AssignmentWaveV1](mustReader(t, path), recoveryWave)
					if err != nil {
						t.Fatal(err)
					}
					settlements := 0
					for _, entry := range logged.Entries {
						if entry.Kind == "wave_settled" && entry.Facts["wave_ref"] == wave.WaveRef {
							settlements++
						}
					}
					if settlements != 1 {
						t.Fatal("actual drained recovery wave was not settled exactly once")
					}
					if boundary == "started_answered" {
						pending := logged.State.Interactions[resumed.PendingInteraction.InteractionRef]
						if pending.Recovery == nil || len(pending.Recovery.Failures) != 1 {
							t.Fatal("uncertain call lacks one honest recovery failure")
						}
						answer := writeStructuredCue(t, root, "retry-interrupted-ballot.yaml", resumed.PendingInteraction.InteractionRef, map[string]any{"response_schema": fixtureRecoveryResponseSchema(t, pending), "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": pending.Recovery.Failures[0].Assignment, "action": "retry_same_target"}}})
						out, retryErr := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", answer)
						if retryErr != nil {
							t.Fatalf("answered interruption stranded unstarted peers: %s %v", out, retryErr)
						}
						settled := readRunState(t, path)
						if stepByRef(&settled, "framing_ballots").Status != "completed" {
							t.Fatal("answered interruption did not complete previously authorized peers")
						}
					}
				} else if stepByRef(&resumed, "framing_ballots").Status != "completed" || len(resumed.AssignmentExecution.Assignments) != 10 {
					t.Fatal("multi retry cut did not complete one accepted wave")
				}
			}
			return
		}
		if ballotFailureMode == "supply" || strings.HasPrefix(ballotFailureMode, "supply_cut_") {
			admitted, readErr := ReadReducedRunLogV2(mustReader(t, path), path)
			if readErr != nil || admitted.FirstUnreadable != nil {
				t.Fatal(readErr)
			}
			pending := admitted.State.Interactions[state.PendingInteraction.InteractionRef]
			schema := fixtureRecoveryResponseSchema(t, pending)
			failure := pending.Recovery.Failures[0]
			var response []byte
			for _, row := range state.AssignmentExecution.Assignments {
				if row.Status != "selected" || row.SelectedValueRef == nil {
					continue
				}
				owner, err := readJSON[AssignmentV1](mustReader(t, path), row.AssignmentArtifactRef)
				if err == nil && owner.StepRef == "framing_ballots" {
					response, err = mustReader(t, path).ReadBlob(*row.SelectedValueRef)
					if err != nil {
						t.Fatal(err)
					}
					break
				}
			}
			if len(response) == 0 {
				t.Fatal("supply fixture lacks an authentic accepted raw ballot")
			}
			suppliedPath := filepath.Join(root, "operator-ballot.json")
			if err := os.WriteFile(suppliedPath, response, 0600); err != nil {
				t.Fatal(err)
			}
			digest := sha256.Sum256(response)
			supply := writeStructuredCue(t, root, "supply-ballot.yaml", state.PendingInteraction.InteractionRef, map[string]any{"response_schema": schema, "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": failure.Assignment, "action": "operator_supply_response", "response_path": suppliedPath, "response_sha256": hex.EncodeToString(digest[:]), "preparation": "manual"}}})
			output, supplied := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", supply)
			if supplied != nil {
				t.Fatalf("admitted ballot operator supply was refused: %s %v", output, supplied)
			}
			final := readRunState(t, path)
			if stepByRef(&final, "framing_ballots").Status != "completed" || final.PendingInteraction == nil {
				t.Fatalf("ballot supply did not yield F1 from accepted peers: %+v", final)
			}
			if ballotFailureMode == "supply" && len(beforeAnswer) > 0 {
				brief, err := readJSON[semanticQuestionBriefV1](mustReader(t, path), final.PendingInteraction.Brief)
				if err != nil {
					t.Fatal(err)
				}
				beforeAnswer[0](t, root, installed, path, final, brief)
			}
			if strings.HasPrefix(ballotFailureMode, "supply_cut_") {
				boundary := strings.TrimPrefix(ballotFailureMode, "supply_cut_")
				full, e := ReadReducedRunLogV2(mustReader(t, path), path)
				if e != nil || full.FirstUnreadable != nil {
					t.Fatal(e)
				}
				position := 0
				answeredLogged := false
				// Spec049 retires per-supply waves. The historical "wave" cut
				// now witnesses the prepared-input suffix with zero new waves.
				originalWaves := []store.ContentRef{}
				for _, input := range ballots.Inputs {
					if input.ArtifactType == AssignmentWaveArtifactV1 {
						originalWaves = append(originalWaves, input.Content)
					}
				}
				for _, recorded := range final.AssignmentExecution.Waves {
					wave, err := readJSON[AssignmentWaveV1](mustReader(t, path), recorded.ArtifactRef)
					if err != nil {
						t.Fatal(err)
					}
					for _, member := range wave.AssignmentRefs {
						owner, err := readJSON[AssignmentV1](mustReader(t, path), member)
						if err != nil {
							t.Fatal(err)
						}
						if owner.StepRef == "framing_ballots" && !slices.Contains(originalWaves, recorded.ArtifactRef) {
							t.Fatal("all-supply answer created a Ballot inference wave")
						}
					}
					if slices.Contains(wave.AssignmentRefs, final.AssignmentExecution.Assignments[6].AssignmentArtifactRef) {
						t.Fatal("operator-supplied member belongs to an inference wave")
					}
				}
				for i, entry := range full.Entries {
					if entry.Kind == "interaction_answered" && entry.Facts["interaction_id"] == state.PendingInteraction.InteractionRef {
						answeredLogged = true
					}
					if !answeredLogged {
						continue
					}
					if boundary == "predecessor" && entry.Kind == "assignment_recorded" && slices.Contains(entry.Refs, final.AssignmentExecution.Assignments[3].AssignmentArtifactRef) {
						position = i + 1
						break
					}
					if boundary == "wave" && entry.Kind == "step_inputs_recorded" && entry.StepRef != nil && *entry.StepRef == "framing_ballots" {
						position = i + 1
						break
					}
					if boundary == "selected_row" && entry.Kind == "assignment_recorded" && slices.Contains(entry.Refs, final.AssignmentExecution.Assignments[6].AssignmentArtifactRef) {
						position = i + 1
						break
					}
					if entry.StepRef == nil || *entry.StepRef != "framing_ballots" {
						continue
					}
					if boundary == "answered" && entry.Kind == "interaction_answered" || boundary == "operator_output" && entry.Kind == "artifact_published" && len(entry.Refs) == 1 && entry.Refs[0] == *final.AssignmentExecution.Assignments[6].OperatorResponseRef {
						position = i + 1
						break
					}
				}
				if position == 0 {
					t.Fatalf("missing ballot supply cut %s", boundary)
				}
				logPath := filepath.Join(path, store.RunLogV2Name)
				raw, e := os.ReadFile(logPath)
				if e != nil {
					t.Fatal(e)
				}
				if e = os.WriteFile(logPath, bytes.Join(bytes.SplitAfter(raw, []byte{'\n'})[:position], nil), 0600); e != nil {
					t.Fatal(e)
				}
				if e = os.Remove(suppliedPath); e != nil {
					t.Fatal(e)
				}
				result, reopened := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path)
				if reopened != nil {
					t.Fatalf("accepted ballot supply %s cut reread deleted file or lost logged admission: %s %v", boundary, result, reopened)
				}
				recovered := readRunState(t, path)
				if stepByRef(&recovered, "framing_ballots").Status != "completed" || recovered.PendingInteraction == nil {
					t.Fatalf("accepted ballot supply %s cut lost F1 successor", boundary)
				}
			}
			return
		}
		if ballotFailureMode == "invalid" {
			pending := fixturePendingRecovery(t, path, state.PendingInteraction.InteractionRef)
			schema := fixtureRecoveryResponseSchema(t, pending)
			bad := writeStructuredCue(t, root, "invalid-ballot-recovery.yaml", state.PendingInteraction.InteractionRef, map[string]any{"response_schema": schema, "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": state.AssignmentExecution.Assignments[0].AssignmentArtifactRef, "action": "retry_same_target"}}})
			output, rejected := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", bad)
			if rejected == nil || !equalBytes(before, managedBytes(t, path)) {
				t.Fatalf("unadvertised ballot retry changed managed bytes: %s %v", output, rejected)
			}
			stop := writeStructuredCue(t, root, "stop-ballot-recovery.yaml", state.PendingInteraction.InteractionRef, map[string]any{"response_schema": schema, "action": "stop"})
			output, stopped := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", stop)
			if stopped != nil || readRunState(t, path).Run.Status != "failed" {
				t.Fatalf("advertised ballot Stop failed: %s %v", output, stopped)
			}
			return
		}
		admitted, readErr := ReadReducedRunLogV2(mustReader(t, path), path)
		if readErr != nil || admitted.FirstUnreadable != nil {
			t.Fatal(readErr)
		}
		interaction := admitted.State.Interactions[state.PendingInteraction.InteractionRef]
		if interaction.Recovery == nil || len(interaction.Recovery.Failures) != 1 {
			t.Fatalf("one failed ballot lacks advertised recovery: %+v", interaction)
		}
		schema := fixtureRecoveryResponseSchema(t, interaction)
		retry := map[string]any{"assignment_ref": interaction.Recovery.Failures[0].Assignment, "action": "retry_same_target"}
		if ballotFailureMode == "remap" {
			targets := interaction.Recovery.Failures[0].CompatibleTargets
			if schema == scopedAssignmentRecoveryResponse {
				owner, err := readJSON[AssignmentV1](mustReader(t, path), interaction.Recovery.Failures[0].Assignment)
				if err != nil {
					t.Fatal(err)
				}
				targets = owner.CompatibleRegistryTargetRefs
			}
			for _, target := range targets {
				if target != interaction.Recovery.Failures[0].Target {
					retry["action"] = "dispatch_target"
					retry["target_ref"] = target
					break
				}
			}
			if retry["action"] != "dispatch_target" {
				t.Fatal("ballot fixture lacks a captured compatible remap")
			}
		}
		t.Setenv("CHORUS_FIXTURE_INVALID_TASK", "")
		answer := writeStructuredCue(t, root, "retry-chorus-ballot.yaml", state.PendingInteraction.InteractionRef, map[string]any{"response_schema": schema, "action": "resolve_assignments", "assignment_actions": []any{retry}})
		if schema == scopedAssignmentRecoveryResponse && ballotFailureMode == "remap" {
			starts := questionAttemptLaunches051(t, root)
			response, retryErr := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", answer)
			if retryErr == nil || !equalBytes(before, managedBytes(t, path)) || questionAttemptLaunches051(t, root) != starts {
				t.Fatalf("scoped Ballot remap did not refuse without effects: %s %v", response, retryErr)
			}
			return
		}
		response, retryErr := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", answer)
		if retryErr != nil {
			t.Fatalf("captured ballot recovery did not retry only failed peer: %s %v", response, retryErr)
		}
		state = readRunState(t, path)
		assertCapturedRawBallotLimits(t, mustReader(t, path), state)
		ballots = stepByRef(&state, "framing_ballots")
		if ballots == nil || ballots.Status != "completed" || len(state.AssignmentExecution.Assignments) != 8 || len(ballots.Attempts) < 4 {
			t.Fatalf("ballot recovery failed to retain successful peers: ballots=%+v assignments=%d", ballots, len(state.AssignmentExecution.Assignments))
		}
		if ballotFailureMode == "retry" && len(beforeAnswer) > 0 {
			brief, err := readJSON[semanticQuestionBriefV1](mustReader(t, path), state.PendingInteraction.Brief)
			if err != nil {
				t.Fatal(err)
			}
			beforeAnswer[0](t, root, installed, path, state, brief)
		}
		if strings.HasPrefix(ballotFailureMode, "retry_cut_") {
			boundary := strings.TrimPrefix(ballotFailureMode, "retry_cut_")
			full, cutErr := ReadReducedRunLogV2(mustReader(t, path), path)
			if cutErr != nil || full.FirstUnreadable != nil {
				t.Fatal(cutErr)
			}
			cut := 0
			answered := false
			for i, entry := range full.Entries {
				if entry.StepRef == nil || *entry.StepRef != "framing_ballots" {
					continue
				}
				if entry.Kind == "interaction_answered" {
					answered = true
				}
				if boundary == "answer" && entry.Kind == "interaction_answered" || answered && (boundary == "authorized" && entry.Kind == "call_authorized" || boundary == "started" && entry.Kind == "attempt_started") {
					cut = i + 1
					break
				}
			}
			if cut == 0 {
				t.Fatalf("ballot retry lacks %s cut", boundary)
			}
			wire, cutErr := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
			if cutErr != nil {
				t.Fatal(cutErr)
			}
			if cutErr = os.WriteFile(filepath.Join(path, store.RunLogV2Name), bytes.Join(bytes.SplitAfter(wire, []byte{'\n'})[:cut], nil), 0600); cutErr != nil {
				t.Fatal(cutErr)
			}
			cutOutput, cutCallErr := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path)
			if cutCallErr != nil {
				partial, err := ReadReducedRunLogV2(mustReader(t, path), path)
				if err == nil {
					for _, row := range partial.State.AssignmentExecution.Assignments {
						t.Logf("cut row %s %s attempts %d", row.AssignmentRef, row.Status, len(row.AttemptRefs))
					}
				}
				t.Fatalf("ballot retry %s cut cannot reopen: %s %v", boundary, cutOutput, cutCallErr)
			}
			resumed := readRunState(t, path)
			if boundary != "started" {
				resumed = continueFixtureOnward(t, root, installed, path, resumed, "framing_questions", 1)
			}
			assertCapturedRawBallotLimits(t, mustReader(t, path), resumed)
			retryStep := stepByRef(&resumed, "framing_ballots")
			wantAssignments := 8
			if boundary == "started" {
				wantAssignments = 7
			}
			if retryStep == nil || len(resumed.AssignmentExecution.Assignments) != wantAssignments {
				t.Fatalf("ballot retry %s cut lost exact assignment lineage: rows=%d want=%d", boundary, len(resumed.AssignmentExecution.Assignments), wantAssignments)
			}
			if boundary != "started" {
				if resumed.PendingInteraction == nil {
					t.Fatal("completed ballot retry lacks its Questions presentation")
				}
				brief, err := readJSON[semanticQuestionBriefV1](mustReader(t, path), resumed.PendingInteraction.Brief)
				if err != nil || brief.Family != "framing_questions" || brief.Facts.QuestionnaireRef.BlobRef == "" {
					t.Fatalf("completed ballot retry did not generate semantic Questions: family=%q pending=%+v result=%s err=%v", brief.Family, resumed.PendingInteraction, cutOutput, err)
				}
			}
			attemptCount := 0
			for _, artifact := range retryStep.Attempts {
				if artifact.ArtifactType == "chorus-review.inference-attempt.v2" {
					attemptCount++
				}
			}
			if boundary == "started" {
				if retryStep.Status != "awaiting_input" || resumed.PendingInteraction == nil || attemptCount != 3 {
					t.Fatalf("started ballot retry was redispatched or not advertised for recovery: status=%s pending=%v attempts=%d", retryStep.Status, resumed.PendingInteraction != nil, attemptCount)
				}
				logged, err := ReadReducedRunLogV2(mustReader(t, path), path)
				if err != nil || logged.FirstUnreadable != nil {
					t.Fatal(err)
				}
				interaction := logged.State.Interactions[resumed.PendingInteraction.InteractionRef]
				if interaction.Recovery == nil || len(interaction.Recovery.Failures) != 1 || slices.Contains(interaction.Recovery.Failures[0].Actions, "supply") {
					t.Fatal("uncertain ballot offered an impossible operator response supply")
				}
			} else if retryStep.Status != "completed" || resumed.PendingInteraction == nil || attemptCount != 4 {
				t.Fatalf("authorized ballot retry %s did not finish exactly one captured call: status=%s pending=%v attempts=%d", boundary, retryStep.Status, resumed.PendingInteraction != nil, attemptCount)
			}
			return
		}
		return
	}
	if ballots == nil {
		t.Fatal("accepted chorus omitted raw ballot step")
	}
	selectedInput, e := readSelectedBallotInputV8(mustReader(t, path), state)
	if e != nil || selectedInput.InputRef != ballots.Inputs[0].Content {
		t.Fatalf("ballots lack directly selected R1 authority: %+v %v choice=%+v ballots=%+v cue=%s", selectedInput, e, stepByRef(&state, "framing_input"), ballots, data)
	}
	prepared, sources, e := restorePreparedV8(mustReader(t, path), state, *reviewStep(&state))
	if e != nil {
		t.Fatal(e)
	}
	authorized, e := readBallotRoleAuthoritiesV8(mustReader(t, path), state, prepared, resolution)
	if e != nil || len(authorized) != 3 {
		t.Fatalf("ballots lack three frozen approved role pins: %d %v", len(authorized), e)
	}
	for i, role := range authorized {
		call, envelope, wire, ref, buildErr := prepareBallotCallV8(mustReader(t, path), state, prepared, sources, resolution, selectedInput, role, state.AssignmentExecution.NextAssignmentNumber+i)
		if buildErr != nil || len(wire) == 0 || ref.BlobRef == "" || envelope.SchemaVersion != 8 || call.Role != role.Role.RoleID {
			t.Fatalf("captured raw ballot %s lacks actual v8 constructor: %v", role.Role.RoleID, buildErr)
		}
	}
	if os.Getenv("CHORUS_TEST_POISON_OLD_PROMPTS") == "1" && stepByRef(&state, "decision_frame") != nil {
		t.Fatal("poisoned predecessor frame step became native")
	}
	if len(ballots.Attempts) == 0 || len(state.AssignmentExecution.Assignments) <= 3 || stepByRef(&state, "framing_proposal") != nil || stepByRef(&state, "grouping") != nil {
		t.Fatalf("raw ballot selection has no genuine ballot attempt or revived Grouping/proposal: ballots=%v assignment_count=%d proposal=%t grouping=%t", ballots, len(state.AssignmentExecution.Assignments), stepByRef(&state, "framing_proposal") != nil, stepByRef(&state, "grouping") != nil)
	}
	if questionCap == 0 {
		counsel := stepByRef(&state, "framing_counsel")
		if stepByRef(&state, "framing_questions") != nil || counsel == nil || state.PendingInteraction == nil || len(counsel.Inputs) < 1 || counsel.Inputs[0].ArtifactType != rawBallotWaveV2Type || len(counsel.Attempts) == 0 || len(ballots.Outputs) < 3 {
			t.Fatal("disabled Questions lacks its one-invocation raw-ballot Counsel handoff")
		}
		waveRoot, exists := publishedStepOutput(ballots, rawBallotWaveV2Type)
		if !exists || counsel.Inputs[0].Content != waveRoot {
			t.Fatal("disabled handoff differs from current Raw wave")
		}
		if counsel.Status == "completed" {
			if _, published := publishedStepOutput(counsel, "chorus-review.counsel-wave.v1"); !published {
				t.Fatal("completed disabled Counsel lost its result publication")
			}
		}
		task, err := readCounselTaskInputV8(mustReader(t, path), state, resolution, authorized[0].Role.RoleID)
		if err != nil || task.QuestionContext != nil || len(task.Findings) != len(selectedInput.Input.Findings) || task.OwnBallot == nil || task.OwnBallot.RoleRef != authorized[0].Role.RoleID {
			t.Fatal("disabled Counsel lost full Findings/original ballots", err)
		}
		if len(beforeAnswer) > 0 {
			beforeAnswer[0](t, root, installed, path, state, semanticQuestionBriefV1{})
		}
		return
	}
	questions := stepByRef(&state, "framing_questions")
	if len(ballots.Outputs) < 3 || questions == nil {
		t.Fatalf("admitted ballot peers lack three direct selected outputs and log-derived F1 successor: outputs=%+v F1=%+v", ballots.Outputs, questions)
	}
	presentationRef, published := publishedStepOutput(questions, semanticQuestionPresentationV1)
	if !published {
		t.Fatal("Questions lacks its recorded semantic presentation")
	}
	presentation, e := readJSON[semanticQuestionPresentationWireV1](mustReader(t, path), presentationRef)
	if e != nil || presentation.QuestionnaireRef.BlobRef == "" {
		t.Fatal("Questions lacks its generated questionnaire", e)
	}
	if len(presentation.PresentedQuestionRefs) == 0 {
		counsel := stepByRef(&state, "framing_counsel")
		if state.PendingInteraction == nil || questions.Status != "completed" || counsel == nil || counsel.Status != "completed" || len(counsel.Inputs) < 1 || counsel.Inputs[0] != (ArtifactRef{semanticQuestionPresentationV1, presentationRef}) {
			t.Fatalf("no-question handoff fabricated a question or lost semantic presentation: Questions=%+v pending=%+v counsel=%+v", questions, state.PendingInteraction, counsel)
		}
		if _, published := publishedStepOutput(counsel, "chorus-review.counsel-wave.v1"); !published {
			t.Fatal("no-question Counsel completion lost its result publication")
		}
		for _, output := range questions.Outputs {
			if output.ArtifactType == deliberate.SemanticAnswerPacketV1Schema || output.ArtifactType == semanticQuestionOutcomeV1 {
				t.Fatalf("no-question handoff fabricated an answer outcome: %+v", output)
			}
		}
		if len(beforeAnswer) > 0 {
			beforeAnswer[0](t, root, installed, path, state, semanticQuestionBriefV1{})
		}
		return
	}
	if questionCap == 0 || state.PendingInteraction == nil {
		t.Fatalf("semantic Questions lost its captured presentation policy: Questions=%+v", questions)
	}
	questionBrief, e := readJSON[semanticQuestionBriefV1](mustReader(t, path), state.PendingInteraction.Brief)
	if e != nil || questionBrief.Facts.QuestionnaireRef != presentation.QuestionnaireRef || !slices.Equal(questionBrief.Facts.PresentedQuestionRefs, presentation.PresentedQuestionRefs) {
		t.Fatal("Questions brief differs from recorded presentation", e)
	}
	if len(beforeAnswer) > 0 {
		beforeAnswer[0](t, root, installed, path, state, questionBrief)
	}
	if stopF1 {
		stop := writeStructuredCue(t, root, "stop-chorus-questions.yaml", state.PendingInteraction.InteractionRef, map[string]any{"response_schema": deliberate.FramingTextAnswersV1Schema, "action": "stop", "questionnaire_ref": questionBrief.Facts.QuestionnaireRef})
		output, stopErr := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", stop)
		if stopErr != nil {
			t.Fatalf("actual F1 Stop was not terminal: %s %v", output, stopErr)
		}
		closed := readRunState(t, path)
		if closed.Run.Status != "terminal" || closed.PendingInteraction != nil || stepByRef(&closed, "framing_counsel") != nil {
			t.Fatalf("F1 Stop fabricated counsel or failed to close: %+v", closed)
		}
		if len(beforeAnswer) > 1 {
			beforeAnswer[1](t, root, installed, path, closed, questionBrief)
		}
		return
	}
	answers := []deliberate.SemanticTextAnswer{}
	for _, ref := range questionBrief.Facts.PresentedQuestionRefs {
		answers = append(answers, deliberate.SemanticTextAnswer{QuestionRef: ref, Text: "Require repeatability and a separately fixed correctness oracle for this correction."})
	}
	response := map[string]any{"response_schema": deliberate.FramingTextAnswersV1Schema, "action": "continue", "questionnaire_ref": questionBrief.Facts.QuestionnaireRef, "answers": answers}
	answer := writeStructuredCue(t, root, "answer-chorus-questions.yaml", state.PendingInteraction.InteractionRef, response)
	data, e = parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", answer)
	if e != nil {
		t.Fatalf("actual positive F1 answer lacks authorized log-derived handoff: %s %v", data, e)
	}
	assertHandoff := func(current State) {
		if next := stepByRef(&current, "framing_counsel"); next == nil || len(next.Inputs) < 2 || next.Inputs[0] != (ArtifactRef{semanticQuestionPresentationV1, presentationRef}) || next.Inputs[1].ArtifactType != deliberate.SemanticAnswerPacketV1Schema {
			t.Fatalf("Questions Cue lost its packet-bound Counsel input: %+v", next)
		}
	}
	state = readRunState(t, path)
	assertHandoff(state)
	if len(beforeAnswer) > 1 {
		beforeAnswer[1](t, root, installed, path, state, questionBrief)
	}
	if os.Getenv("CHORUS_TEST_V8_ARCHIVE") == "1" {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("archive witness did not remove the original run", err)
		}
		return
	}
	assertHandoff(readRunState(t, path))
}
