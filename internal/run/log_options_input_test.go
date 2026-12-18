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
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	productcatalog "github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

// The operator completes a Problem portfolio before the separate Options
// question. The selected input then owns real generation and recovery.
func TestCompositionChorusOptionsInputAfterAuthoredProblems(t *testing.T) {
	testCompositionChorusOptionsInput(t, false)
}
func TestCompositionChorusOptionsInvalidAndUnadvertisedCuesAreNonretained(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_CUE_NEGATIVE", "1")
	testCompositionChorusOptionsInput(t, false)
}
func TestCompositionChorusOptionsForeignPortfolioCueIsNonretained(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_INVALID", "1")
	testCompositionChorusOptionsInput(t, false)
}
func testCompositionChorusOptionsLateNoBuildFromCompleteSelection(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_NO_BUILD", "1")
	testCompositionChorusOptionsInput(t, false)
}
func TestCompositionChorusOptionsStopHasDistinctTerminal(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_STOP", "1")
	testCompositionChorusOptionsInput(t, false)
}
func TestCompositionChorusOptionsAuthoredBuildReachesRealGeneration(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_AUTHOR_BUILD", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_RUN", "1")
	testCompositionChorusOptionsInput(t, true)
}
func TestCompositionChorusOptionsAuthoredBuildBeforeDispatch(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_AUTHOR_BUILD", "1")
	testCompositionChorusOptionsInput(t, true)
}
func TestCompositionChorusOptionsSourcesRetainSelectedInputAndOriginals(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_FIELD_SCOPE_ASSERT", "1")
	testCompositionChorusOptionsInput(t, true)
}
func TestCompositionChorusOptionsSelectedFrameBeforeDispatch(t *testing.T) {
	testCompositionChorusOptionsInput(t, true)
}
func TestCompositionChorusRepairsAcceptedOptionsAnswerPrefix(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_RUN", "1")
	testCompositionChorusOptionsInputWithInputs(t, true, chorusOptionsFixtureInputs051{answerCut: true})
}
func testCompositionChorusEvaluationInterruptedDrainsOnlyUnstarted(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_CROSS", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_RUN", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_EVAL_UNCERTAIN_DRAIN", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_HELD_CAP", "1")
	testCompositionChorusOptionsInput(t, true)
}
func TestCompositionChorusMixedOperatorSupplyAndRetry(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_CROSS", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_RUN", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_GEN_FAIL", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_GEN_SUPPLY", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_GEN_MIXED", "1")
	testCompositionChorusOptionsInput(t, true)
}
func TestCompositionChorusCrossScoredOperatorCandidateReachesEvaluation(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_CROSS", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_RUN", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_GEN_FAIL", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_GEN_SUPPLY", "1")
	testCompositionChorusOptionsInput(t, true)
}
func testCompositionChorusInterruptedRecoveryWaveCombinesFailedPeer(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_RUN", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_CROSS", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_GEN_FAIL", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_GEN_MIXED", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_RECOVERY_UNCERTAIN", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_RECOVERY_PEER_FAIL", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_HELD_CAP", "2")
	testCompositionChorusOptionsInput(t, true)
}
func testCompositionChorusInterruptedRecoveryWaveDrainsOnlyUnstarted(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_RUN", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_CROSS", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_GEN_FAIL", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_GEN_MIXED", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_RECOVERY_UNCERTAIN", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_HELD_CAP", "2")
	testCompositionChorusOptionsInput(t, true)
}
func TestCompositionChorusCrossScoredGenerationRetryReachesEvaluation(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_CROSS", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_RUN", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_GEN_FAIL", "1")
	testCompositionChorusOptionsInput(t, true)
}
func testCompositionChorusHeldEvaluationCapacity(t *testing.T) {
	for _, cap := range []int{0, 1, 2} {
		t.Run(fmt.Sprintf("cap-%d", cap), func(t *testing.T) {
			t.Setenv("CHORUS_TEST_OPTIONS_CROSS", "1")
			t.Setenv("CHORUS_TEST_OPTIONS_RUN", "1")
			t.Setenv("CHORUS_TEST_OPTIONS_HELD_CAP", fmt.Sprintf("%d", cap))
			testCompositionChorusOptionsInput(t, true)
		})
	}
}
func TestCompositionChorusEvaluationTypedSupplyAnswerCut(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_CROSS", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_RUN", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_EVAL_FAILURE", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_EVAL_SUPPLY", "1")
	testCompositionChorusOptionsInputWithInputs(t, true, chorusOptionsFixtureInputs051{evaluationCuts: nativeOptionsEvaluationCutInputs051{recoveryCut: true}})
}
func TestCompositionChorusFailedEvaluationTypedOperatorSupply(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_CROSS", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_RUN", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_EVAL_FAILURE", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_EVAL_SUPPLY", "1")
	testCompositionChorusOptionsInput(t, true)
}
func TestCompositionChorusEditedEvaluationPromptReachesInitialAndRetry(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_CROSS", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_RUN", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_EVAL_FAILURE", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_EVAL_RETRY", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_EVAL_PROMPT_EXTRA", "\nTest-owned suffix: classify every presented admitted same-unit non-self peer; retain canonical evaluation fields.\n")
	t.Setenv("CHORUS_TEST_OPTIONS_EXPECT_EDITED_EVAL", "1")
	testCompositionChorusOptionsInput(t, true)
}
func testCompositionChorusEvaluationStartedRecoveryCallRequiresOperator(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_CROSS", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_RUN", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_EVAL_FAILURE", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_EVAL_RETRY", "1")
	testCompositionChorusOptionsInputWithInputs(t, true, chorusOptionsFixtureInputs051{evaluationCuts: nativeOptionsEvaluationCutInputs051{recoveryStartedCut: true}})
}
func TestCompositionChorusEvaluationRetrySettlementCut(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_CROSS", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_RUN", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_EVAL_FAILURE", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_EVAL_RETRY", "1")
	testCompositionChorusOptionsInputWithInputs(t, true, chorusOptionsFixtureInputs051{evaluationCuts: nativeOptionsEvaluationCutInputs051{retrySettlementCut: true}})
}
func TestCompositionChorusEvaluationRecoveryAnswerCut(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_CROSS", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_RUN", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_EVAL_FAILURE", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_EVAL_RETRY", "1")
	testCompositionChorusOptionsInputWithInputs(t, true, chorusOptionsFixtureInputs051{evaluationCuts: nativeOptionsEvaluationCutInputs051{recoveryCut: true}})
}
func TestCompositionChorusFailedEvaluationOperatorRetry(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_CROSS", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_RUN", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_EVAL_FAILURE", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_EVAL_RETRY", "1")
	testCompositionChorusOptionsInput(t, true)
}
func TestCompositionChorusFailedEvaluationDrainsAuthorizedPeers(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_EVAL_FAILED_CUT_COUNTER", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_CROSS", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_RUN", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_EVAL_FAILURE", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_HELD_CAP", "1")
	testCompositionChorusOptionsInputWithInputs(t, true, chorusOptionsFixtureInputs051{evaluationCuts: nativeOptionsEvaluationCutInputs051{failedCut: true}})
}
func TestCompositionChorusFailedEvaluationOffersRecoveryStop(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_CROSS", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_RUN", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_EVAL_FAILURE", "1")
	testCompositionChorusOptionsInput(t, true)
}
func TestCompositionChorusRepairsUnsettledEvaluationWave(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_CROSS", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_RUN", "1")
	testCompositionChorusOptionsInputWithInputs(t, true, chorusOptionsFixtureInputs051{evaluationCuts: nativeOptionsEvaluationCutInputs051{settlementCut: true}})
}
func TestCompositionChorusRepairsAcceptedEvaluationAttemptBeforeAssignment(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_CROSS", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_RUN", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_HELD_CAP", "1")
	testCompositionChorusOptionsInputWithInputs(t, true, chorusOptionsFixtureInputs051{evaluationCuts: nativeOptionsEvaluationCutInputs051{artifactCut: true}})
}
func TestCompositionChorusRepairsEvaluationRunningBeforeFirstStart(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_CROSS", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_RUN", "1")
	testCompositionChorusOptionsInputWithInputs(t, true, chorusOptionsFixtureInputs051{evaluationCuts: nativeOptionsEvaluationCutInputs051{prestartCut: true}})
}
func TestCompositionChorusRepairsLoggedEvaluationWave(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_CROSS", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_RUN", "1")
	testCompositionChorusOptionsInputWithInputs(t, true, chorusOptionsFixtureInputs051{evaluationCuts: nativeOptionsEvaluationCutInputs051{planCut: true}})
}
func TestCompositionChorusCrossScoredReportAfterDeletedSource(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_CROSS", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_RUN", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_DELETE_LIVE", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_CHOICE", "1")
	t.Setenv("CHORUS_TEST_IMPLEMENTATION_REPORT_CROSS", "1")
	testCompositionChorusOptionsInput(t, true)
}
func TestCompositionChorusCrossScoredChoiceAfterDeletedSource(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_CROSS", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_RUN", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_DELETE_LIVE", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_CHOICE", "1")
	testCompositionChorusOptionsInput(t, true)
}
func testCompositionChorusCrossScoredGenerationBarrier(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_CROSS", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_RUN", "1")
	testCompositionChorusOptionsInput(t, true)
}
func TestCompositionChorusCrossScoredGeneratesAndEvaluatesAfterLiveSourceDeletion(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_CROSS", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_RUN", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_DELETE_BEFORE_GENERATION", "1")
	testCompositionChorusOptionsInput(t, true)
}
func TestCompositionChorusOptionsReplaysAfterLiveSourceDeletion(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_RUN", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_DELETE_LIVE", "1")
	testCompositionChorusOptionsInput(t, true)
}
func testCompositionChorusEditedGenerationPromptReachesSelectedRequest(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_RUN", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_GEN_PROMPT_EXTRA", "\nTest-owned suffix: use only admitted selected-unit source aliases; retain the canonical response shape.\n")
	t.Setenv("CHORUS_TEST_OPTIONS_EXPECT_EDITED_GEN", "1")
	testCompositionChorusOptionsInput(t, true)
}
func TestCompositionSelectedOptionsInstructionsEditReachesRealTaskCue(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_STRATEGY_EDIT", "1")
	testCompositionChorusOptionsInput(t, true)
}

func testCompositionChorusOptionsSelectionReachesRealGeneration(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_RUN", "1")
	testCompositionChorusOptionsInput(t, true)
}

type nativeOptionsEvaluationCutInputs051 struct {
	artifactCut        bool
	failedCut          bool
	planCut            bool
	prestartCut        bool
	recoveryCut        bool
	recoveryStartedCut bool
	retrySettlementCut bool
	settlementCut      bool
}

type chorusOptionsFixtureInputs051 struct {
	atPending      func(*testing.T, string, string, string, State, problemOptionsInputBriefWireV1, deliberate.ProblemPortfolioV1)
	mixedChosen    bool
	selectedCue    func(*testing.T, string, string, string)
	publicationCut string
	answerCut      bool
	evaluationCuts nativeOptionsEvaluationCutInputs051
}

func testCompositionChorusOptionsInput(t *testing.T, accept bool, afterSelection ...func(*testing.T, string, string, string, store.ContentRef)) {
	t.Helper()
	testCompositionChorusOptionsInputWithInputs(t, accept, chorusOptionsFixtureInputs051{}, afterSelection...)
}

func testCompositionChorusOptionsInputWithInputs(t *testing.T, accept bool, inputs chorusOptionsFixtureInputs051, afterSelection ...func(*testing.T, string, string, string, store.ContentRef)) {
	t.Helper()
	t.Setenv("CHORUS_TEST_OPTIONS_INPUT", "1")
	noop := func(*testing.T, string, string, string, State, semanticQuestionBriefV1) {}
	after := func(t *testing.T, root, installed, path string, _ State, _ semanticQuestionBriefV1) {
		if inputs.evaluationCuts.artifactCut {
			t.Setenv("CHORUS_FIXTURE_COUNT_FILE", filepath.Join(root, "calls"))
		}
		for i := 0; i < 2; i++ {
			if out, err := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); err != nil {
				t.Fatalf("counsel/F2a: %s %v", out, err)
			}
		}
		pending := readRunState(t, path)
		if pending.PendingInteraction == nil {
			t.Fatal("chorus lacks actual Problem authoring before Options")
		}
		brief, err := readJSON[problemPortfolioBriefWireV1](mustReader(t, path), pending.PendingInteraction.Brief)
		if err != nil || len(brief.Contributions) != 3 {
			t.Fatalf("chorus lacks original Counsel contributions: %+v %v", brief, err)
		}
		advice, err := readJSON[deliberate.ProblemCounselV2](mustReader(t, path), brief.Contributions[0].PayloadRef)
		if err != nil || !inputs.mixedChosen && len(advice.Items) != 3 || inputs.mixedChosen && len(advice.Items) < 5 {
			t.Fatal("controlled Counsel lacks three Problems", err)
		}
		instructions := "Require a fixed expected result and compare actual evidence before closure."
		work := deliberate.ProblemPortfolioV1{Strategy: "Resolve each selected finding with an explicitly scoped verification correction.", ProblemCountRationale: "One Problem per independent finding.", Problems: []deliberate.ProblemV1{}}
		for i, item := range advice.Items {
			if inputs.mixedChosen && i >= 5 {
				work.Problems[4].FindingRefs = append(work.Problems[4].FindingRefs, item.FindingRefs...)
				continue
			}
			work.Problems = append(work.Problems, deliberate.ProblemV1{ProblemRef: fmt.Sprintf("selected-problem-%d", i+1), Purpose: "The operator authors the purpose for the assessed work covering " + strings.Join(item.FindingRefs, ", ") + ".", Outcome: "The operator defines the completed outcome for this selected work.", Boundaries: "The operator bounds this Problem to its covered findings.", Instructions: &instructions, FindingRefs: append([]string{}, item.FindingRefs...), Disposition: "build", DispositionRationale: "The operator selects this bounded correction and its verification."})
		}
		response := writeStructuredCue(t, root, "select-build-before-options.yaml", pending.PendingInteraction.InteractionRef, map[string]any{"response_schema": deliberate.ProblemPortfolioResponseV1Schema, "facts_ref": brief.OriginRoot, "action": "authorize_complete_portfolio", "portfolio": work, "preparation": "manual"})
		if out, err := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", response); err != nil {
			t.Fatalf("Problem authoring: %s %v", out, err)
		}
		if out, err := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); err != nil {
			t.Fatalf("Options: %s %v", out, err)
		}
		state := readRunState(t, path)
		portfolio := stepByRef(&state, "framing_portfolio")
		input := stepByRef(&state, "options_input")
		if stepByRef(&state, "framing_unit_factor") != nil || stepByRef(&state, "framing_proposal") != nil || portfolio == nil || portfolio.Status != "completed" || state.Run.Status != "awaiting_input" || state.Terminal != nil || state.PendingInteraction == nil || input == nil || input.Status != "awaiting_input" || len(input.Inputs) != 1 || input.Inputs[0] != portfolio.Outputs[len(portfolio.Outputs)-1] {
			t.Fatalf("completed authored Problems did not root distinct Options input: portfolio=%+v options=%+v status=%s", portfolio, input, state.Run.Status)
		}
		presented, err := readJSON[problemOptionsInputBriefWireV1](mustReader(t, path), state.PendingInteraction.Brief)
		if err != nil || presented.Origin != problemOriginCounselV1 || presented.FramingOutputRef != input.Inputs[0].Content || presented.PresentedWorkRef.BlobRef == "" || presented.DisplayPrompt.BlobRef == "" || presented.ResponseSchema.BlobRef == "" {
			t.Fatalf("Options brief lacks actual authored work and captured contracts: %+v %v", presented, err)
		}
		output, err := readJSON[framingOutputWireV2](mustReader(t, path), presented.FramingOutputRef)
		if err != nil || output.PortfolioRef == nil || *output.PortfolioRef != presented.PresentedWorkRef {
			t.Fatalf("Options roots differ from native Framing output: %+v %v", output, err)
		}
		outputFields, err := readJSON[map[string]json.RawMessage](mustReader(t, path), presented.FramingOutputRef)
		if err != nil || outputFields["single_recommendation_ref"] != nil || outputFields["unit_factor_wave_ref"] != nil {
			t.Fatal("Options rooted a Framing output with retired producer fields", err)
		}
		recordedWork, err := readJSON[deliberate.ProblemPortfolioV1](mustReader(t, path), presented.PresentedWorkRef)
		if err != nil || !reflect.DeepEqual(recordedWork, work) {
			t.Fatalf("Framing changed the authored Problems: %+v %v", recordedWork, err)
		}
		if inputs.atPending != nil {
			inputs.atPending(t, root, installed, path, state, presented, work)
			return
		}
		submitted := make([]deliberate.ProblemOptionsInputV1, len(work.Problems))
		for i, problem := range work.Problems {
			submitted[i] = deliberate.ProblemOptionsInputV1{Problem: problem, Guidance: []deliberate.ProblemGuidanceSelection{{GuidanceRef: fmt.Sprintf("selected-exploration-%d", i+1), ProblemRef: problem.ProblemRef, Text: "Explore a deterministic check against independently fixed expectations.", Qualifications: []string{"Keep the expected result independent of the implementation under test."}, Use: "exploration"}}}
		}
		if os.Getenv("CHORUS_TEST_GENERATED_OPTIONS_CONTROLS") == "1" {
			for _, live := range []string{filepath.Join(root, "input"), filepath.Join(root, "config-home", "chorus-review")} {
				if err := os.RemoveAll(live); err != nil {
					t.Fatal(err)
				}
			}
			if os.Getenv("CHORUS_TEST_V8_READER") == "1" {
				assertCompositionReadOnlyListen(t, path, true, false, false, false)
			}
		}
		if family := os.Getenv("CHORUS_TEST_FAMILY_CUE_MATRIX"); family == "chorus_options_input" || family == "single_options_input" {
			assertCurrentV8CueMatrix(t, installed, path, root, family, map[string]any{"response_schema": deliberate.ProblemOptionsInputResponseV2Schema, "framing_output_ref": presented.FramingOutputRef, "action": "stop"})
		}
		if os.Getenv("CHORUS_TEST_OPTIONS_CUE_NEGATIVE") == "1" {
			foreign := append([]deliberate.ProblemOptionsInputV1{}, submitted...)
			foreign[0].Problem.ProblemRef = "foreign-problem"
			for i, cell := range []struct {
				id   string
				body map[string]any
			}{{state.PendingInteraction.InteractionRef + "-stale", map[string]any{"response_schema": deliberate.ProblemOptionsInputResponseV2Schema, "framing_output_ref": presented.FramingOutputRef, "action": "stop"}}, {state.PendingInteraction.InteractionRef, map[string]any{"response_schema": deliberate.ProblemOptionsInputResponseV2Schema, "framing_output_ref": presented.FramingOutputRef, "action": "authorize_any_frame"}}, {state.PendingInteraction.InteractionRef, map[string]any{"response_schema": deliberate.ProblemOptionsInputResponseV2Schema, "framing_output_ref": presented.FramingOutputRef, "action": "authorize_selected_refinement", "base_ref": presented.PresentedWorkRef, "inputs": foreign, "preparation": "manual"}}} {
				before := managedBytes(t, path)
				answer := writeStructuredCue(t, root, fmt.Sprintf("bad-chorus-options-%d.yaml", i), cell.id, cell.body)
				if _, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", answer); e == nil || !equalBytes(before, managedBytes(t, path)) {
					t.Fatalf("invalid chorus Options cue %d retained bytes or admitted: %v", i, e)
				}
			}
			return
		}
		if os.Getenv("CHORUS_TEST_OPTIONS_INVALID") == "1" {
			before := managedBytes(t, path)
			answer := writeStructuredCue(t, root, "foreign-chorus-portfolio.yaml", state.PendingInteraction.InteractionRef, map[string]any{"response_schema": deliberate.ProblemOptionsInputResponseV2Schema, "framing_output_ref": presented.FramingOutputRef, "action": "authorize_selected_refinement", "base_ref": presented.FramingOutputRef, "inputs": submitted, "preparation": "manual"})
			if _, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", answer); e == nil || !equalBytes(before, managedBytes(t, path)) {
				t.Fatalf("foreign chorus Options portfolio was retained or accepted: %v", e)
			}
			return
		}
		if os.Getenv("CHORUS_TEST_OPTIONS_NO_BUILD") == "1" || os.Getenv("CHORUS_TEST_OPTIONS_EDIT") != "" {
			patches := []deliberate.ProblemPatch{}
			for i := range work.Problems {
				work.Problems[i].Disposition = "defer"
				patches = append(patches, deliberate.ProblemPatch{ProblemRef: work.Problems[i].ProblemRef, Disposition: stringPtr("defer")})
			}
			body := map[string]any{"response_schema": deliberate.ProblemOptionsInputResponseV2Schema, "framing_output_ref": presented.FramingOutputRef, "action": "authorize_complete_options_input", "portfolio": work, "inputs": []any{}, "preparation": "manual"}
			if os.Getenv("CHORUS_TEST_OPTIONS_EDIT") == "revise" {
				delete(body, "portfolio")
				body["action"], body["base_ref"], body["problem_patches"] = "authorize_selected_refinement", presented.PresentedWorkRef, patches
				body["portfolio_patch"] = map[string]any{"strategy": "reviewed selected deferral"}
			}
			answer := writeStructuredCue(t, root, "author-no-build-options.yaml", state.PendingInteraction.InteractionRef, body)
			if out, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", answer); e != nil {
				t.Fatalf("chorus late no-build selection cannot close: %s %v", out, e)
			}
			closed := readRunState(t, path)
			input := stepByRef(&closed, "options_input")
			if closed.Run.Status != "terminal" || closed.Terminal == nil || stepByRef(&closed, "options_generate") != nil || input == nil || len(input.Outputs) != 3 || input.Outputs[1].ArtifactType != optionsFrameV2 || input.Outputs[2].ArtifactType != problemOptionsOutcomeV1 {
				t.Fatalf("chorus no-build lost distinct completed input or invented generation: %+v", closed)
			}
			before := managedBytes(t, path)
			if _, err := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); err != nil || !equalBytes(before, managedBytes(t, path)) {
				t.Fatal("no-build changed captured effects on reopen", err)
			}
			if os.Getenv("CHORUS_TEST_V8_READER") == "1" {
				assertCompositionReadOnlyListen(t, path, true, true, false, false)
				assertCompositionPublishedReport(t, path, false)
			}
			if os.Getenv("CHORUS_TEST_V8_ARCHIVE") == "1" {
				assertCompositionArchiveParity(t, installed, path, "no_build")
			}
			return
		}
		if os.Getenv("CHORUS_TEST_OPTIONS_STOP") == "1" {
			answer := writeStructuredCue(t, root, "stop-chorus-options.yaml", state.PendingInteraction.InteractionRef, map[string]any{"response_schema": deliberate.ProblemOptionsInputResponseV2Schema, "framing_output_ref": presented.FramingOutputRef, "action": "stop"})
			if out, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", answer); e != nil {
				t.Fatalf("chorus Options Stop did not close: %s %v", out, e)
			}
			closed := readRunState(t, path)
			if closed.Run.Status != "terminal" || closed.Terminal == nil || stepByRef(&closed, "options_generate") != nil || stepByRef(&closed, "options_input").Status != "completed" {
				t.Fatalf("chorus Stop fabricated generation or lacks terminal: %+v", closed)
			}
			before := managedBytes(t, path)
			if _, err := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); err != nil || !equalBytes(before, managedBytes(t, path)) {
				t.Fatal("Options Stop repeated effects on reopen", err)
			}
			if os.Getenv("CHORUS_TEST_V8_READER") == "1" {
				assertCompositionStoppedReader(t, path)
			}
			if os.Getenv("CHORUS_TEST_V8_ARCHIVE") == "1" {
				assertCompositionArchiveParity(t, installed, path, "stopped")
			}
			return
		}
		if accept {
			answerBody := map[string]any{"response_schema": deliberate.ProblemOptionsInputResponseV2Schema, "framing_output_ref": presented.FramingOutputRef, "action": "authorize_selected_refinement", "base_ref": presented.PresentedWorkRef, "inputs": submitted, "preparation": "manual"}
			if os.Getenv("CHORUS_TEST_OPTIONS_AUTHOR_BUILD") == "1" {
				answerBody["action"] = "authorize_complete_options_input"
				delete(answerBody, "base_ref")
				answerBody["portfolio"] = work
			}
			if os.Getenv("CHORUS_TEST_OPTIONS_STRATEGY_EDIT") == "1" {
				text := "Use the independent oracle only for this selected plan verification gap; do not use repeat-run."
				submitted[0].Problem.Instructions = &text
				answerBody["portfolio_patch"] = map[string]any{"strategy": text}
				answerBody["problem_patches"] = []deliberate.ProblemPatch{{ProblemRef: submitted[0].Problem.ProblemRef, Instructions: &text}}
			}
			if inputs.mixedChosen {
				submitted = submitMixedChosenFixture(t, root, installed, path, state, presented, answerBody, submitted)
			}
			answer := writeStructuredCue(t, root, "select-authored-options.yaml", state.PendingInteraction.InteractionRef, answerBody)
			if inputs.selectedCue != nil {
				inputs.selectedCue(t, installed, path, answer)
			} else if out, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", answer); e != nil {
				t.Fatalf("chorus selected Options frame could not complete before generation: %s %v", out, e)
			}
			state = readRunState(t, path)
			if cut := inputs.publicationCut; cut != "" {
				original := stepByRef(&state, "options_input")
				if original == nil || original.Status != "completed" || len(original.Outputs) < 3 {
					t.Fatalf("selected Options input lacks directly rooted outputs: %+v", original)
				}
				logged, e := ReadReducedRunLogV2(mustReader(t, path), path)
				if e != nil || logged.FirstUnreadable != nil {
					t.Fatal(e)
				}
				at := 0
				for i, entry := range logged.Entries {
					if entry.StepRef == nil || *entry.StepRef != "options_input" {
						continue
					}
					kind := entry.Facts["artifact_type"]
					if cut == "content" && entry.Kind == "artifact_published" && kind == original.Outputs[0].ArtifactType || cut == "frame" && entry.Kind == "artifact_published" && kind == optionsFrameV2 || cut == "outcome" && entry.Kind == "artifact_published" && kind == problemOptionsOutcomeV1 || cut == "closure" && entry.Kind == "stage_finished" {
						at = i + 1
						break
					}
				}
				if at == 0 {
					t.Fatalf("selected Options input %s publication not logged", cut)
				}
				file := filepath.Join(path, store.RunLogV2Name)
				raw, e := os.ReadFile(file)
				if e != nil {
					t.Fatal(e)
				}
				if e = os.WriteFile(file, bytes.Join(bytes.SplitAfter(raw, []byte{'\n'})[:at], nil), 0600); e != nil {
					t.Fatal(e)
				}
				if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
					t.Fatalf("selected Options input %s cut cannot resume: %s %v", cut, out, e)
				}
				repaired := readRunState(t, path)
				step := stepByRef(&repaired, "options_input")
				if step == nil || step.Status != "completed" || len(step.Outputs) != len(original.Outputs) {
					t.Fatalf("selected Options input %s cut changed output count: %+v", cut, step)
				}
				for i, want := range original.Outputs {
					if step.Outputs[i] != want {
						t.Fatalf("selected Options input %s changed exact output %d", cut, i)
					}
				}
				after, e := ReadReducedRunLogV2(mustReader(t, path), path)
				if e != nil || after.FirstUnreadable != nil {
					t.Fatal(e)
				}
				answers, outputs := 0, 0
				for _, entry := range after.Entries {
					if entry.StepRef == nil || *entry.StepRef != "options_input" {
						continue
					}
					if entry.Kind == "interaction_answered" {
						answers++
					}
					if entry.Kind == "artifact_published" {
						outputs++
					}
				}
				if answers != 1 || outputs != len(original.Outputs) {
					t.Fatalf("Options input %s cut replayed accepted work: answers=%d outputs=%d", cut, answers, outputs)
				}
				return
			}
			admitted, e := ReadReducedRunLogV2(mustReader(t, path), path)
			if e != nil || admitted.FirstUnreadable != nil {
				t.Fatalf("chorus accepted frame cannot replay: %v", e)
			}
			resolved, e := readJSON[ConfigurationResolutionV8](mustReader(t, path), state.Configuration.Resolution.Content)
			if e != nil {
				t.Fatal(e)
			}
			selected, e := readSelectedOptionsFrameV8(mustReader(t, path), admitted.State, state, resolved)
			if e != nil || !reflect.DeepEqual(selected.Contents, submitted) || selected.Frame.FramingOutputRef != presented.FramingOutputRef {
				t.Fatalf("chorus selected frame changed complete submitted Problem inputs: %+v %v", selected, e)
			}
			if len(afterSelection) != 0 {
				if len(afterSelection) != 1 {
					t.Fatal("Options fixture requires one selected-input consumer")
				}
				afterSelection[0](t, root, installed, path, presented.FramingOutputRef)
				return
			}
			if os.Getenv("CHORUS_TEST_OPTIONS_STRATEGY_EDIT") == "1" {
				want := "Use the independent oracle only for this selected plan verification gap; do not use repeat-run."
				if selected.Work.Strategy != want || selected.Work.ProblemCountRationale != "One Problem per independent finding." {
					t.Fatalf("admitted operator strategy missing from real model-task cue: %+v", selected.Work)
				}
				prepared, _, e := restorePreparedV8(mustReader(t, path), state, *reviewStep(&state))
				if e != nil {
					t.Fatal(e)
				}
				roles, e := readOptionsRoleAuthoritiesV8(mustReader(t, path), state, prepared, resolved, productcatalog.FramedOptionCandidatesGeneralProjectionRefV2)
				if e != nil {
					t.Fatal(e)
				}
				call, e := prepareOptionsGenerationCallV8(mustReader(t, path), state, resolved, prepared, selected, roles[0], 0, 0, len(roles), state.AssignmentExecution.NextAssignmentNumber, time.Now())
				if e != nil {
					t.Fatal(e)
				}
				found := false
				for _, part := range call.envelope.RequestSuffixParts {
					if strings.HasPrefix(part.PartRef, "options-task:") {
						var body struct {
							Content struct {
								Problem deliberate.ProblemV1 `json:"problem"`
							} `json:"content"`
						}
						if json.Unmarshal(part.Content, &body) != nil || body.Content.Problem.Instructions == nil || *body.Content.Problem.Instructions != want {
							t.Fatalf("actual generated task dropped selected operator Instructions: %s", part.Content)
						}
						found = true
					}
				}
				if !found {
					t.Fatal("actual Options generator has no model-visible task")
				}
				return
			}
			if os.Getenv("CHORUS_TEST_OPTIONS_FIELD_SCOPE_ASSERT") == "1" {
				prep, _, err := restorePreparedV8(mustReader(t, path), state, *reviewStep(&state))
				if err != nil {
					t.Fatal(err)
				}
				roster, err := readOptionsRoleAuthoritiesV8(mustReader(t, path), state, prep, resolved, productcatalog.FramedOptionCandidatesGeneralProjectionRefV2)
				if err != nil {
					t.Fatal(err)
				}
				call, err := prepareOptionsGenerationCallV8(mustReader(t, path), state, resolved, prep, selected, roster[0], 0, 0, len(roster), state.AssignmentExecution.NextAssignmentNumber, time.Now())
				if err != nil {
					t.Fatal(err)
				}
				assertNativeOptionsSources051(t, mustReader(t, path), selected, call.envelope)
				return
			}
			if os.Getenv("CHORUS_TEST_OPTIONS_DELETE_BEFORE_GENERATION") == "1" {
				if e := os.RemoveAll(filepath.Join(root, "input")); e != nil {
					t.Fatal(e)
				}
			}
			if os.Getenv("CHORUS_TEST_OPTIONS_RUN") == "1" {
				if os.Getenv("CHORUS_TEST_OPTIONS_GEN_FAIL") == "1" {
					// One-invocation semantics: the accepted Options-input cue
					// already dispatched generation, so the failed members come
					// from a legal replay. Cut before the generation stage's
					// first entry; the replay re-dispatches the wave with the
					// planted failures.
					cutOptionsBeforeStep(t, path, "options_generate")
					original := readRunState(t, path)
					first := fmt.Sprintf("options-generate-%06d", original.AssignmentExecution.NextAssignmentNumber)
					if os.Getenv("CHORUS_TEST_OPTIONS_GEN_MIXED") == "1" {
						t.Setenv("CHORUS_FIXTURE_INVALID_TASKS", first+","+fmt.Sprintf("options-generate-%06d", original.AssignmentExecution.NextAssignmentNumber+1))
					} else {
						t.Setenv("CHORUS_FIXTURE_INVALID_TASK", first)
					}
					_, _ = parallelFixtureCLI(context.Background(), installed, "sing", "--run", path)
					t.Setenv("CHORUS_FIXTURE_INVALID_TASK", "")
					t.Setenv("CHORUS_FIXTURE_INVALID_TASKS", "")
					if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
						t.Fatalf("cross-scored generation failure lacks recovery: %s %v", out, e)
					}
					failed := readRunState(t, path)
					if failed.PendingInteraction == nil {
						t.Fatal("cross-scored generator lacks recovery interaction")
					}
					pending := fixturePendingRecovery(t, path, failed.PendingInteraction.InteractionRef)
					recovery := pending.Recovery
					failureCount := 1
					if os.Getenv("CHORUS_TEST_OPTIONS_GEN_MIXED") == "1" {
						failureCount = 2
					}
					if recovery == nil || len(recovery.Failures) != failureCount {
						t.Fatalf("cross-scored generator lacks selected failed roles: %+v", recovery)
					}
					if os.Getenv("CHORUS_TEST_RECOVERY_CUE_FAMILY") == "generation" {
						assertV8RecoveryCueMatrix(t, installed, path, root, "generation")
					}
					decision := map[string]any{"assignment_ref": recovery.Failures[0].Assignment, "action": "retry_same_target"}
					if os.Getenv("CHORUS_TEST_OPTIONS_GEN_SUPPLY") == "1" {
						row := failed.AssignmentExecution.Assignments[recovery.Failures[0].AssignmentIndex]
						attempt, e := readJSON[inferenceAttemptWire](mustReader(t, path), row.AttemptRefs[0])
						if e != nil {
							t.Fatal(e)
						}
						wire, e := mustReader(t, path).ReadBlob(attempt.RequestRef)
						if e != nil {
							t.Fatal(e)
						}
						envelope, e := request.DecodeExecutorRequestV8(wire)
						if e != nil {
							t.Fatal(e)
						}
						var input request.OptionsGenerationInputV8
						if e = json.Unmarshal(envelope.RequestSuffixParts[1].Content, &input); e != nil {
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
						filename := filepath.Join(root, "selected-cross-operator-candidates.json")
						if e = os.WriteFile(filename, data, 0600); e != nil {
							t.Fatal(e)
						}
						digest := sha256.Sum256(data)
						decision = map[string]any{"assignment_ref": recovery.Failures[0].Assignment, "action": "operator_supply_response", "response_path": filename, "response_sha256": hex.EncodeToString(digest[:]), "preparation": "manual"}
					}
					actions := []any{decision}
					if os.Getenv("CHORUS_TEST_OPTIONS_GEN_MIXED") == "1" {
						actions = append(actions, map[string]any{"assignment_ref": recovery.Failures[1].Assignment, "action": "retry_same_target"})
					}
					answer := writeStructuredCue(t, root, "retry-cross-generation.yaml", failed.PendingInteraction.InteractionRef, map[string]any{"response_schema": fixtureRecoveryResponseSchema(t, pending), "action": "resolve_assignments", "assignment_actions": actions})
					if out, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", answer); e != nil {
						t.Fatalf("cross-scored generator retry could not complete: %s %v", out, e)
					}
					if os.Getenv("CHORUS_TEST_OPTIONS_RECOVERY_UNCERTAIN") == "1" {
						if os.Getenv("CHORUS_TEST_OPTIONS_RECOVERY_PEER_FAIL") == "1" {
							// One-invocation semantics: the recovery cue already
							// settled the two-member retry wave; the peer is that
							// wave's second member, re-dispatched by the replay.
							reader := mustReader(t, path)
							current := readRunState(t, path)
							var retryWave *AssignmentWaveV1
							for i := len(current.AssignmentExecution.Waves) - 1; i >= 0; i-- {
								candidate, e := readJSON[AssignmentWaveV1](reader, current.AssignmentExecution.Waves[i].ArtifactRef)
								if e != nil {
									t.Fatal(e)
								}
								if candidate.Mode == "recovery" {
									retryWave = &candidate
									break
								}
							}
							if retryWave == nil || len(retryWave.AssignmentRefs) != 2 {
								t.Fatalf("peer-fail recovery lacks a two-member retry wave: %+v", retryWave)
							}
							peer, e := readJSON[AssignmentV1](reader, retryWave.AssignmentRefs[1])
							if e != nil {
								t.Fatal(e)
							}
							t.Setenv("CHORUS_FIXTURE_INVALID_TASK", peer.TaskRef)
						}
						cutOptionsAfterRecoveryFirstStarted(t, path, "options_generate")
						if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
							t.Fatalf("interrupted recovery peers did not drain: %s %v", out, e)
						}
						pending := readRunState(t, path)
						if pending.PendingInteraction == nil {
							t.Fatal("interrupted recovery call lost operator-owned boundary")
						}
						if os.Getenv("CHORUS_TEST_OPTIONS_RECOVERY_PEER_FAIL") == "1" {
							t.Setenv("CHORUS_FIXTURE_INVALID_TASK", "")
							log, e := ReadReducedRunLogV2(mustReader(t, path), path)
							if e != nil {
								t.Fatal(e)
							}
							inter := log.State.Interactions[pending.PendingInteraction.InteractionRef].Recovery
							if inter == nil || len(inter.Failures) != 2 {
								t.Fatalf("mixed uncertain/failed retry did not present both genuine roles: %+v", inter)
							}
						}
						wave := pending.AssignmentExecution.Waves[len(pending.AssignmentExecution.Waves)-1]
						two, e := readJSON[AssignmentWaveV1](mustReader(t, path), wave.ArtifactRef)
						if e != nil || two.Mode != "recovery" || len(two.AssignmentRefs) != 2 {
							t.Fatalf("interrupted retry lacks accepted two-member wave: %v", e)
						}
						statuses := map[store.ContentRef]string{}
						for _, row := range pending.AssignmentExecution.Assignments {
							statuses[row.AssignmentArtifactRef] = row.Status
						}
						expectedPeerStatus := "selected"
						if os.Getenv("CHORUS_TEST_OPTIONS_RECOVERY_PEER_FAIL") == "1" {
							expectedPeerStatus = "unresolved"
						}
						if statuses[two.AssignmentRefs[0]] != "unresolved" || statuses[two.AssignmentRefs[1]] != expectedPeerStatus {
							t.Fatalf("started retry replayed or unstarted peer stranded: %+v", statuses)
						}
						before := managedBytes(t, path)
						if _, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil || !equalBytes(before, managedBytes(t, path)) {
							t.Fatalf("interrupted Options recovery automatically relaunched started call: %v", e)
						}
						return
					}
				}
				evalOnwardBriefs := 0
				if os.Getenv("CHORUS_TEST_OPTIONS_GEN_FAIL") == "1" && os.Getenv("CHORUS_TEST_OPTIONS_CROSS") == "1" {
					before := readRunState(t, path)
					starts := questionAttemptLaunches051(t, root)
					continueFixtureOnward(t, root, installed, path, before, "options_evaluate", len(selected.Contents)*2)
					if questionAttemptLaunches051(t, root) != starts {
						evalOnwardBriefs = 1
					}
				}
				if inputs.answerCut {
					cutOptionsLogAfterAcceptedAnswer(t, path)
					for i := 0; i < 2; i++ {
						if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
							t.Fatalf("chorus accepted answer could not repair: %s %v", out, e)
						}
					}
				}
				if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
					t.Fatalf("accepted chorus Options cannot start native generation: %s %v", out, e)
				}
				if os.Getenv("CHORUS_TEST_OPTIONS_SELECTED_PREFIX_FAMILY") == "generate" && assertOptionsSelectedPrefixResume051(t, installed, path, "options_generate") {
					return
				}
				generated := readRunState(t, path)
				step := stepByRef(&generated, "options_generate")
				if os.Getenv("CHORUS_TEST_OPTIONS_AUTHOR_BUILD") == "1" {
					requests := 0
					for _, input := range step.Inputs {
						if input.ArtifactType != request.ExecutorRequestSchemaV8 {
							continue
						}
						raw, e := mustReader(t, path).ReadBlob(input.Content)
						if e != nil {
							t.Fatal(e)
						}
						env, e := request.DecodeExecutorRequestV8(raw)
						if e != nil {
							t.Fatal(e)
						}
						assertNativeOptionsSources051(t, mustReader(t, path), selected, env)
						requests++
					}
					if requests != len(selected.Contents) {
						t.Fatalf("authored Options build lacked selected-only genuine generation: %d", requests)
					}
				}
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
						envelope, e := request.DecodeExecutorRequestV8(wire)
						if e != nil {
							t.Fatal(e)
						}
						if envelope.ReusablePrefixParts[0].SemanticIdentity != "option-gen-v3" || !bytes.Contains(envelope.ReusablePrefixParts[0].Content, []byte(os.Getenv("CHORUS_TEST_OPTIONS_GEN_PROMPT_EXTRA"))) {
							t.Fatal("edited Options prompt was not captured at the actual selected generation consumer")
						}
						count++
					}
					if count == 0 {
						t.Fatal("no selected Options generation request carried the edited prompt")
					}
				}

				attempts := 0
				if step != nil {
					for _, root := range step.Attempts {
						if root.ArtifactType == "chorus-review.inference-attempt.v2" {
							attempts++
						}
					}
				}
				members := 1
				if os.Getenv("CHORUS_TEST_OPTIONS_CROSS") == "1" {
					members = 2
				}
				expectedAttempts := len(selected.Contents) * members
				if os.Getenv("CHORUS_TEST_OPTIONS_GEN_FAIL") == "1" && (os.Getenv("CHORUS_TEST_OPTIONS_GEN_SUPPLY") != "1" || os.Getenv("CHORUS_TEST_OPTIONS_GEN_MIXED") == "1") {
					expectedAttempts++
				}
				expectedOutputs := attempts + 1
				if os.Getenv("CHORUS_TEST_OPTIONS_GEN_SUPPLY") == "1" {
					expectedOutputs += 2
					if os.Getenv("CHORUS_TEST_OPTIONS_GEN_MIXED") == "1" {
						expectedOutputs--
					}
				}
				if step == nil || step.Status != "completed" || attempts != expectedAttempts || len(step.Outputs) != expectedOutputs || step.Outputs[len(step.Outputs)-1].ArtifactType != optionsGenerationWaveV2 {
					t.Fatalf("chorus selected build units lack completed real generation results: attempts=%d expected=%d outputs=%d status=%s", attempts, expectedAttempts, len(step.Outputs), step.Status)
				}
				if members == 2 {
					prep, _, e := restorePreparedV8(mustReader(t, path), generated, *reviewStep(&generated))
					if e != nil {
						t.Fatal(e)
					}
					roster, e := readOptionsRoleAuthoritiesV8(mustReader(t, path), generated, prep, resolved, productcatalog.FramedOptionCandidatesGeneralProjectionRefV2)
					if e != nil || len(roster) != 2 {
						t.Fatalf("cross-scored roster is not captured: %v", e)
					}
					for unitIndex := range selected.Contents {
						for memberIndex := range roster {
							peers, e := optionsEvaluationPeersV8(mustReader(t, path), generated, resolved, selected, roster, unitIndex, memberIndex)
							if e != nil || len(peers) != 2 {
								t.Fatalf("cross-scored member %d unit %d did not receive admitted same-unit non-self peers: %+v %v", memberIndex, unitIndex, peers, e)
							}
							for _, peer := range peers {
								if peer.UnitRef != selected.Contents[unitIndex].Problem.ProblemRef {
									t.Fatalf("cross-scored peer mixed unit: %+v", peer)
								}
							}
							if unitIndex == 0 && memberIndex == 0 {
								forged := readRunState(t, path)
								gen := stepByRef(&forged, "options_generate")
								offset := 0
								for gen.Outputs[offset].ArtifactType == "chorus-review.interaction-brief.v2" || gen.Outputs[offset].ArtifactType == "chorus-review.operator-stage-response.v1" {
									offset++
								}
								selfResult, e := readJSON[optionsGenerationResultWireV2](mustReader(t, path), gen.Outputs[offset].Content)
								if e != nil {
									t.Fatal(e)
								}
								peerResult, e := readJSON[optionsGenerationResultWireV2](mustReader(t, path), gen.Outputs[offset+1].Content)
								if e != nil {
									t.Fatal(e)
								}
								peerResult.SelectedValueRef = selfResult.SelectedValueRef
								foreign, e := putJSON(mustReader(t, path), peerResult)
								if e != nil {
									t.Fatal(e)
								}
								wave, e := readJSON[optionsGenerationWaveWireV2](mustReader(t, path), gen.Outputs[len(gen.Outputs)-1].Content)
								if e != nil {
									t.Fatal(e)
								}
								wave.ResultRefs[1] = foreign
								foreignWave, e := putJSON(mustReader(t, path), wave)
								if e != nil {
									t.Fatal(e)
								}
								gen.Outputs[offset+1].Content = foreign
								gen.Outputs[len(gen.Outputs)-1].Content = foreignWave
								projected, e := optionsEvaluationPeersV8(mustReader(t, path), forged, resolved, selected, roster, unitIndex, memberIndex)
								if e != nil || len(projected) != len(peers) {
									t.Fatal("recorded peer value was re-admitted", e)
								}
								literal, e := readJSON[struct {
									Candidates []json.RawMessage `json:"candidates"`
								}](mustReader(t, path), selfResult.SelectedValueRef)
								if e != nil || len(literal.Candidates) != len(projected) {
									t.Fatal("recorded candidate fixture", e)
								}
								for n := range projected {
									if projected[n].CandidateRef != peers[n].CandidateRef || projected[n].UnitRef != peers[n].UnitRef || !bytes.Equal(projected[n].Content, literal.Candidates[n]) {
										t.Fatal("recorded peer slot or literal value changed")
									}
								}
								call, e := prepareOptionsEvaluationCallV8(mustReader(t, path), generated, resolved, prep, selected, roster[memberIndex], unitIndex, memberIndex, len(roster), generated.AssignmentExecution.NextAssignmentNumber, time.Now(), peers)
								if e != nil {
									t.Fatalf("selected cross-scored evaluation request is not constructible: %v", e)
								}
								if freezeDir := os.Getenv("SPEC047_T008_CAPTURE_SELECTED_EVALUATION_NO_DISPATCH"); freezeDir != "" {
									if e = os.MkdirAll(freezeDir, 0700); e != nil {
										t.Fatal(e)
									}
									binding, e := json.MarshalIndent(call.envelope.ResponseContract.ModelCallBinding, "", "  ")
									if e != nil {
										t.Fatal(e)
									}
									for name, bytes := range map[string][]byte{"options-selected-evaluation.v8.json": call.wire, "options-selected-evaluation-rendered.bin": call.envelope.RenderedRequest, "options-selected-evaluation-prompt.txt": call.envelope.ReusablePrefixParts[0].Content, "options-selected-evaluation-canonical.json": call.envelope.ResponseContract.CanonicalSchema, "options-selected-evaluation-projection.json": call.envelope.ResponseContract.GenerationProjection.GenerationSchema, "options-selected-evaluation-binding.json": binding, "options-selected-evaluation-authority.txt": call.envelope.RequestSuffixParts[len(call.envelope.RequestSuffixParts)-1].Content} {
										if e = os.WriteFile(filepath.Join(freezeDir, name), bytes, 0600); e != nil {
											t.Fatal(e)
										}
									}
								}
							}

						}
					}
				}
				if os.Getenv("CHORUS_TEST_OPTIONS_CROSS") == "1" {
					if os.Getenv("CHORUS_TEST_OPTIONS_EVAL_CAPTURE_ONLY") == "1" {
						return
					}
					if os.Getenv("CHORUS_TEST_OPTIONS_EVAL_FAILURE") == "1" {
						// One-invocation boundary semantics: the Options-input
						// Cue dispatches generation and cross-scored evaluation
						// in the same invocation, so the failed evaluator is
						// produced by holding the replay. Cut the legal log just
						// before the evaluation's first recorded entry and plant
						// the recorded first evaluator as invalid before
						// re-entering.
						full, e := ReadReducedRunLogV2(mustReader(t, path), path)
						if e != nil || full.FirstUnreadable != nil {
							t.Fatalf("failed evaluator lacks complete source log: %v", e)
						}
						reader := mustReader(t, path)
						first := ""
						for _, attempt := range full.State.Attempts {
							if attempt.Step != "options_evaluate" {
								continue
							}
							owner, e := readJSON[AssignmentV1](reader, attempt.Assignment)
							if e != nil {
								t.Fatalf("failed evaluator cannot read recorded assignment: %v", e)
							}
							if first == "" || owner.TaskRef < first {
								first = owner.TaskRef
							}
						}
						if first == "" {
							t.Fatal("failed evaluator lacks its recorded evaluation wave")
						}
						cutOptionsBeforeStep(t, path, "options_evaluate")
						t.Setenv("CHORUS_FIXTURE_INVALID_TASK", first)
						_, _ = parallelFixtureCLI(context.Background(), installed, "sing", "--run", path)
						if inputs.evaluationCuts.failedCut {
							cutOptionsAfterFirstFailedAssignment(t, path, "options_evaluate")
						}
						t.Setenv("CHORUS_FIXTURE_INVALID_TASK", "")
						var startsBeforeCutResume int
						if inputs.evaluationCuts.failedCut {
							startsBeforeCutResume = questionAttemptLaunches051(t, root)
						}
						if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
							t.Fatalf("failed evaluator cannot present recovery: %s %v", out, e)
						}
						failed := readRunState(t, path)
						if inputs.evaluationCuts.failedCut {
							if failed.PendingInteraction != nil {
								log, e := ReadReducedRunLogV2(mustReader(t, path), path)
								if e != nil || log.FirstUnreadable != nil {
									t.Fatalf("unreadable evaluator cut: %v %+v", e, log.FirstUnreadable)
								}
								pending := log.State.Interactions[failed.PendingInteraction.InteractionRef]
								if pending.Onward != nil {
									// A cap-one cut leaves no other controlled peer. The
									// captured tail needs its own choice before it starts.
									if pending.Onward.Scope.Cap != 1 || questionAttemptLaunches051(t, root) != startsBeforeCutResume {
										t.Fatal("cap-one evaluator resume launched a tail member before consent")
									}
									failed = continueFixtureOnward(t, root, installed, path, failed, "options_evaluate", len(selected.Contents)*2-1)
								}
							}
							selectedCount, failedCount := 0, 0
							for _, row := range failed.AssignmentExecution.Assignments {
								owner, e := readJSON[AssignmentV1](mustReader(t, path), row.AssignmentArtifactRef)
								if e != nil {
									t.Fatal(e)
								}
								if owner.StepRef != "options_evaluate" {
									continue
								}
								if row.Status == "selected" {
									selectedCount++
								}
								if row.Status == "unresolved" {
									failedCount++
								}
							}
							if selectedCount != len(selected.Contents)*2-1 || failedCount != 1 {
								t.Fatalf("failed evaluator presented recovery before draining original authorized peers: selected=%d failed=%d", selectedCount, failedCount)
							}
						}
						if failed.PendingInteraction == nil {
							t.Fatal("failed evaluator lacks operator-owned recovery interaction")
						}
						if os.Getenv("CHORUS_TEST_RECOVERY_CUE_FAMILY") == "evaluation" {
							assertV8RecoveryCueMatrix(t, installed, path, root, "evaluation")
						}
						if os.Getenv("CHORUS_TEST_OPTIONS_EVAL_RETRY") == "1" || os.Getenv("CHORUS_TEST_OPTIONS_EVAL_SUPPLY") == "1" {
							pending := fixturePendingRecovery(t, path, failed.PendingInteraction.InteractionRef)
							schema := fixtureRecoveryResponseSchema(t, pending)
							recovery := pending.Recovery
							if recovery == nil || len(recovery.Failures) != 1 {
								t.Fatal("evaluation retry lacks one logged failure")
							}
							decision := map[string]any{"assignment_ref": recovery.Failures[0].Assignment, "action": "retry_same_target"}
							if os.Getenv("CHORUS_TEST_OPTIONS_EVAL_SUPPLY") == "1" {
								row := failed.AssignmentExecution.Assignments[recovery.Failures[0].AssignmentIndex]
								attempt, e := readJSON[inferenceAttemptWire](mustReader(t, path), row.AttemptRefs[0])
								if e != nil {
									t.Fatal(e)
								}
								wire, e := mustReader(t, path).ReadBlob(attempt.RequestRef)
								if e != nil {
									t.Fatal(e)
								}
								envelope, e := request.DecodeExecutorRequestV8(wire)
								if e != nil {
									t.Fatal(e)
								}
								var input request.OptionsEvaluationInputV8
								if e = json.Unmarshal(envelope.RequestSuffixParts[1].Content, &input); e != nil {
									t.Fatal(e)
								}
								values := []any{}
								for _, peer := range input.PeerCandidates {
									classes := map[string]string{}
									for _, criterion := range input.Criteria {
										classes[criterion] = "yes"
									}
									values = append(values, map[string]any{"candidate_ref": peer.CandidateRef, "classifications": classes, "rationale": "Operator authored selected peer evaluation."})
								}
								data, e := json.Marshal(map[string]any{"evaluations": values})
								if e != nil {
									t.Fatal(e)
								}
								filename := filepath.Join(root, "selected-operator-evaluations.json")
								if e = os.WriteFile(filename, data, 0600); e != nil {
									t.Fatal(e)
								}
								digest := sha256.Sum256(data)
								decision = map[string]any{"assignment_ref": recovery.Failures[0].Assignment, "action": "operator_supply_response", "response_path": filename, "response_sha256": hex.EncodeToString(digest[:]), "preparation": "manual"}
							}
							for i, bad := range []struct {
								id     string
								action map[string]any
							}{{failed.PendingInteraction.InteractionRef + "-stale", map[string]any{"assignment_ref": recovery.Failures[0].Assignment, "action": "retry_same_target"}}, {failed.PendingInteraction.InteractionRef, map[string]any{"assignment_ref": recovery.Failures[0].Assignment, "action": "dispatch_target", "target_ref": "foreign-target"}}, {failed.PendingInteraction.InteractionRef, map[string]any{"assignment_ref": recovery.Failures[0].Assignment, "action": "invent_peer"}}} {
								before := managedBytes(t, path)
								reject := writeStructuredCue(t, root, fmt.Sprintf("bad-evaluation-recovery-%d.yaml", i), bad.id, map[string]any{"response_schema": schema, "action": "resolve_assignments", "assignment_actions": []any{bad.action}})
								if _, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", reject); e == nil || !equalBytes(before, managedBytes(t, path)) {
									t.Fatalf("invalid Options evaluator recovery %d retained bytes: %v", i, e)
								}
							}
							answer := writeStructuredCue(t, root, "retry-evaluation.yaml", failed.PendingInteraction.InteractionRef, map[string]any{"response_schema": schema, "action": "resolve_assignments", "assignment_actions": []any{decision}})
							if out, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", answer); e != nil {
								t.Fatalf("selected evaluator retry cannot complete: %s %v", out, e)
							}
							beforeDuplicate := managedBytes(t, path)
							if _, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", answer); e == nil || !equalBytes(beforeDuplicate, managedBytes(t, path)) {
								t.Fatalf("duplicate evaluator Cue was retained or answered twice: %v", e)
							}
							if inputs.evaluationCuts.recoveryStartedCut {
								cutOptionsAfterRecoveryFirstStarted(t, path, "options_evaluate")
								if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
									t.Fatalf("started evaluator recovery reentry must present operator recovery: %s %v", out, e)
								}
								pending := readRunState(t, path)
								if pending.PendingInteraction == nil || pending.NextStepRef == nil || *pending.NextStepRef != "options_evaluate" {
									t.Fatalf("started evaluator recovery lost operator boundary: %+v", pending.PendingInteraction)
								}
								before := managedBytes(t, path)
								if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil || !equalBytes(before, managedBytes(t, path)) {
									t.Fatalf("started evaluator call automatically reran or mutated on second reentry: %s %v", out, e)
								}
								return
							}
							if inputs.evaluationCuts.retrySettlementCut {
								cutOptionsLogBeforeWaveSettlement(t, path, "options_evaluate")
								if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
									t.Fatalf("selected Options evaluator retry settlement cannot repair: %s %v", out, e)
								}
							}
							if inputs.evaluationCuts.recoveryCut {
								cutOptionsRecoveryAfterAnswer(t, path, "options_evaluate")
								if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
									t.Fatalf("accepted evaluator recovery cannot repair: %s %v", out, e)
								}
							}
							closed := readRunState(t, path)
							if os.Getenv("CHORUS_TEST_OPTIONS_EXPECT_EDITED_EVAL") == "1" {
								eval := stepByRef(&closed, "options_evaluate")
								requests := 0
								for _, input := range eval.Inputs {
									if input.ArtifactType != request.ExecutorRequestSchemaV8 {
										continue
									}
									wire, e := mustReader(t, path).ReadBlob(input.Content)
									if e != nil {
										t.Fatal(e)
									}
									envelope, e := request.DecodeExecutorRequestV8(wire)
									if e != nil {
										t.Fatal(e)
									}
									if envelope.ReusablePrefixParts[0].SemanticIdentity != "option-eval-v3" || !bytes.Contains(envelope.ReusablePrefixParts[0].Content, []byte(os.Getenv("CHORUS_TEST_OPTIONS_EVAL_PROMPT_EXTRA"))) {
										t.Fatal("edited evaluator prompt was absent from captured initial/retry request")
									}
									requests++
								}
								if requests < 3 {
									t.Fatalf("edited evaluator prompt did not reach initial and recovery requests: %d", requests)
								}
							}
							if eval := stepByRef(&closed, "options_evaluate"); eval == nil || eval.Status != "completed" || eval.Outputs[len(eval.Outputs)-1].ArtifactType != optionsEvaluationWaveV2 {
								t.Fatalf("evaluator retry lacks complete result wave: %+v", eval)
							}
							return
						}
						pending := fixturePendingRecovery(t, path, failed.PendingInteraction.InteractionRef)
						stop := writeStructuredCue(t, root, "stop-failed-eval.yaml", failed.PendingInteraction.InteractionRef, map[string]any{"response_schema": fixtureRecoveryResponseSchema(t, pending), "action": "stop"})
						if out, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", stop); e != nil {
							t.Fatalf("evaluator recovery Stop did not close: %s %v", out, e)
						}
						closed := readRunState(t, path)
						if closed.Run.Status != "failed" || stepByRef(&closed, "options_evaluate").Status != "failed" {
							t.Fatalf("evaluator Stop did not preserve failed status: %s", closed.Run.Status)
						}
						return
					}
					if cap := os.Getenv("CHORUS_TEST_OPTIONS_HELD_CAP"); cap != "" {
						n, e := strconv.Atoi(cap)
						if e != nil {
							t.Fatal(e)
						}
						runHeldOptionsWave(t, root, installed, path, filepath.Join(root, "held"), "options_evaluate", attempts, n)
					} else if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
						t.Fatalf("admitted cross-scored peers cannot evaluate: %s %v", out, e)
					}
					if os.Getenv("CHORUS_TEST_OPTIONS_EVAL_UNCERTAIN_DRAIN") == "1" {
						cutOptionsAfterFirstStarted(t, path, "options_evaluate")
						if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
							t.Fatalf("interrupted evaluator refused unstarted selected peers: %s %v", out, e)
						}
						if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
							t.Fatalf("drained evaluator cannot present started recovery: %s %v", out, e)
						}
						log, e := ReadReducedRunLogV2(mustReader(t, path), path)
						if e != nil || log.FirstUnreadable != nil {
							t.Fatalf("evaluator drain lacks readable log: %v", e)
						}
						reduced := stateFromReducedRunLogV2(log.State)
						eval := stepByRef(&reduced, "options_evaluate")
						actual := 0
						for _, item := range eval.Attempts {
							if item.ArtifactType == "chorus-review.inference-attempt.v2" {
								actual++
							}
						}
						if reduced.PendingInteraction == nil || actual != len(selected.Contents)*members-1 {
							t.Fatalf("evaluator drain did not preserve only the uncertain member: %d", actual)
						}
						before := managedBytes(t, path)
						if _, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil || !equalBytes(before, managedBytes(t, path)) {
							t.Fatalf("uncertain evaluator was relaunched: %v", e)
						}
						return
					}
					if os.Getenv("CHORUS_TEST_OPTIONS_SELECTED_PREFIX_FAMILY") == "evaluate" && assertOptionsSelectedPrefixResume051(t, installed, path, "options_evaluate") {
						return
					}
					closed := readRunState(t, path)
					if inputs.evaluationCuts.artifactCut {
						cutOptionsAfterFirstAttemptArtifacts(t, path, "options_evaluate")
						if assertNativeOptionsAssignmentRepair(t, installed, path, "options_evaluate", "accepted", func() int { return questionAttemptLaunches051(t, root) }, store.ContentRef{}) {
							return
						}
						for i := 0; i < 3; i++ {
							if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
								t.Fatalf("logged evaluator attempt repair at sing %d refused: %s %v", i, out, e)
							}
						}
						closed = readRunState(t, path)
					}
					if inputs.evaluationCuts.prestartCut {
						cutOptionsBeforeFirstCallAuthorized(t, path, "options_evaluate")
						if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
							t.Fatalf("running evaluation batch before first start cannot drain: %s %v", out, e)
						}
						closed = readRunState(t, path)
					}
					if inputs.evaluationCuts.settlementCut {
						cutOptionsLogBeforeWaveSettlement(t, path, "options_evaluate")
						if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
							t.Fatalf("unsettled evaluation wave cannot close: %s %v", out, e)
						}
						closed = readRunState(t, path)
					}
					if inputs.evaluationCuts.planCut {
						cutOptionsLogAtWave(t, path, "options_evaluate")
						if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
							t.Fatalf("logged evaluation wave cannot resume: %s %v", out, e)
						}
						closed = readRunState(t, path)
					}
					eval := stepByRef(&closed, "options_evaluate")
					if eval == nil || eval.Status != "completed" || len(eval.Outputs) != len(selected.Contents)*members+1+evalOnwardBriefs || eval.Outputs[len(eval.Outputs)-1].ArtifactType != optionsEvaluationWaveV2 {
						t.Fatalf("cross-scored evaluation did not complete genuine member wave: %+v", eval)
					}
					if os.Getenv("CHORUS_TEST_OPTIONS_DELETE_LIVE") == "1" {
						if e := os.RemoveAll(filepath.Join(root, "input")); e != nil {
							t.Fatal(e)
						}
					}
					if os.Getenv("CHORUS_TEST_OPTIONS_CHOICE") == "1" {
						if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
							t.Fatalf("cross-scored choice did not present from captured results after deletion: %s %v", out, e)
						}
						pending := readRunState(t, path)
						if pending.PendingInteraction == nil {
							t.Fatal("cross-scored choice omitted separate decision")
						}
						choice, e := readJSON[optionChoiceBriefWireV3](mustReader(t, path), pending.PendingInteraction.Brief)
						if e != nil || choice.EvaluationWaveRef == nil || len(choice.Units) != len(selected.Contents) {
							t.Fatalf("cross-scored choice lost evaluated units: %+v %v", choice, e)
						}
						for _, unit := range choice.Units {
							for _, offer := range unit.Offers {
								if len(offer.EvaluationResultRefs) == 0 {
									t.Fatalf("selected candidate %s has no rooted peer evaluation", offer.CandidateRef)
								}
							}
						}
						selections := make([]any, 0, len(choice.Units))
						for _, unit := range choice.Units {
							selections = append(selections, map[string]any{"unit_ref": unit.UnitRef, "candidate_ref": unit.Offers[0].CandidateRef})
						}
						answer := writeStructuredCue(t, root, "cross-choice.yaml", pending.PendingInteraction.InteractionRef, map[string]any{"response_schema": "chorus-review.option-choice-response.v3", "options_frame_ref": choice.OptionsFrameRef, "action": "select", "selections": selections})
						if out, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", answer); e != nil {
							t.Fatalf("cross-scored selection cannot store brief: %s %v", out, e)
						}
						chosen := readRunState(t, path)
						step := stepByRef(&chosen, "option_choice")
						if step == nil || step.Status != "completed" || len(step.Outputs) != 2 {
							t.Fatalf("cross-scored brief is not directly rooted: %+v", step)
						}
						log, e := ReadReducedRunLogV2(mustReader(t, path), path)
						if e != nil || log.FirstUnreadable != nil {
							t.Fatalf("choice log cannot replay after source deletion: %v", e)
						}
						ref, e := selectedImplementationBriefRefV8(log.State)
						if e != nil || ref != step.Outputs[0] {
							t.Fatalf("report reader cannot reconstruct exact selected brief after deletion: %+v %v", ref, e)
						}
						if report := stepByRef(&chosen, "implementation_report"); report == nil || len(report.Inputs) != 1 || report.Inputs[0] != ref {
							t.Fatalf("report successor lost exact brief: %+v", report)
						}
						if os.Getenv("CHORUS_TEST_IMPLEMENTATION_REPORT_CROSS") == "1" {
							if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
								t.Fatalf("cross report did not present after source deletion: %s %v", out, e)
							}
							active := readRunState(t, path)
							if active.PendingInteraction == nil || active.NextStepRef == nil || *active.NextStepRef != "implementation_report" {
								t.Fatalf("cross report interaction missing: %+v", active.PendingInteraction)
							}
							visible, e := readJSON[implementationReportBriefWireV2](mustReader(t, path), active.PendingInteraction.Brief)
							if e != nil || visible.ImplementationBriefRef != ref.Content {
								t.Fatalf("cross report lost selected exact brief: %+v %v", visible, e)
							}
							gap := map[string]any{"evidence_unavailable_reason": "Offline fixture has no implementation or verification evidence."}
							rows := []any{}
							for _, item := range visible.Obligations {
								row := map[string]any{"obligation_ref": item.Ref, "kind": item.Kind, "summary": "Unperformed selected work.", "evidence": gap}
								if item.Kind == "implementation" {
									row["outcome"] = "not_implemented"
								} else {
									row["performance"] = "not_performed"
								}
								rows = append(rows, row)
							}
							risks := []any{}
							for _, item := range visible.Risks {
								risks = append(risks, map[string]any{"risk_ref": item.Ref, "exposure": "remaining", "summary": "Residual risk remains.", "evidence": gap})
							}
							cue := writeStructuredCue(t, root, "cross-report.yaml", active.PendingInteraction.InteractionRef, map[string]any{"response_schema": "chorus-review.implementation-report-response.v2", "implementation_brief_ref": ref.Content, "action": "report", "terminal_disposition": "unresolved", "rationale": "Selected work remains unimplemented and unverified.", "accepted_risk_refs": []string{}, "report": map[string]any{"summary": "Selected work remains open.", "preparation": "manual", "obligations": rows, "original_risks": risks, "new_risks": []any{}}})
							if out, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", cue); e != nil {
								t.Fatalf("cross report cannot close: %s %v", out, e)
							}
							terminal := readRunState(t, path)
							reported := stepByRef(&terminal, "implementation_report")
							if terminal.Run.Status != "terminal" || reported == nil || len(reported.Outputs) != 2 || reported.Outputs[0].ArtifactType != "chorus-review.implementation-report.v2" {
								t.Fatalf("cross report did not publish one report and terminal: %+v", terminal)
							}
						}
						return
					}
					assertCompletedOptionsChoicePresentation(t, installed, path)
					return
				}
				if os.Getenv("CHORUS_TEST_OPTIONS_DELETE_LIVE") == "1" {
					if e := os.RemoveAll(filepath.Join(root, "input")); e != nil {
						t.Fatal(e)
					}
				}
				assertCompletedOptionsChoicePresentation(t, installed, path)
				return
			}
			if freezeDir := os.Getenv("SPEC047_T008_CAPTURE_CHORUS_NO_DISPATCH"); freezeDir != "" {
				prepared, _, e := restorePreparedV8(mustReader(t, path), state, *reviewStep(&state))
				if e != nil {
					t.Fatal(e)
				}
				members, e := readOptionsRoleAuthoritiesV8(mustReader(t, path), state, prepared, resolved, productcatalog.FramedOptionCandidatesGeneralProjectionRefV2)
				if e != nil || len(members) != 1 {
					t.Fatalf("chorus selected target is not captured: %v", e)
				}
				call, e := prepareOptionsGenerationCallV8(mustReader(t, path), state, resolved, prepared, selected, members[0], 0, 0, 1, state.AssignmentExecution.NextAssignmentNumber, time.Now())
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
			}
			return
		}
		before := managedBytes(t, path)
		if out, err := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); err != nil || !equalBytes(before, managedBytes(t, path)) {
			t.Fatalf("pending Options input fabricated selection or call on replay: %s %v", out, err)
		}
	}
	exerciseCompositionLegacyCutover(t, 4, false, noop, after)
}

func assertNativeOptionsSources051(t *testing.T, reader *store.Store, selected selectedOptionsFrameV8, envelope request.ExecutorRequestV8) {
	t.Helper()
	var task request.OptionsGenerationInputV8
	if len(envelope.RequestSuffixParts) < 2 || json.Unmarshal(envelope.RequestSuffixParts[1].Content, &task) != nil {
		t.Fatal("Options request lacks its submitted input")
	}
	index := -1
	for i, input := range selected.Contents {
		if input.Problem.ProblemRef == task.UnitRef {
			index = i
		}
	}
	if index < 0 || !reflect.DeepEqual(task.Content, selected.Contents[index]) {
		t.Fatal("Options request changed the complete submitted Problem input")
	}
	wave, err := readJSON[counselWaveResultV8](reader, selected.OriginRoot)
	if err != nil || len(wave.Roles) != 3 {
		t.Fatal("Options origin lacks its three original contributions", err)
	}
	wire, err := reader.ReadBlob(wave.Roles[0].RequestRef)
	if err != nil {
		t.Fatal(err)
	}
	original, err := request.DecodeCapturedExecutorRequestV8(wire)
	if err != nil {
		t.Fatal(err)
	}
	expected := map[string]request.Source{}
	for _, alias := range original.SourceAliases {
		for _, source := range original.Sources {
			if source.SourceRef == alias.SourceRef {
				expected[alias.Alias] = source
			}
		}
	}
	if len(expected) != len(original.SourceAliases) {
		t.Fatal("original Counsel request has unavailable source aliases")
	}
	add := func(alias, kind string, ref store.ContentRef) {
		body, err := reader.ReadBlob(ref)
		if err != nil {
			t.Fatal(err)
		}
		expected[alias] = request.Source{SourceRef: ref.BlobRef, ArtifactRole: kind, Content: body}
	}
	add("selected-problem", problemOptionsInputArtifactV1, selected.ContentRefs[index])
	add("original-counsel-wave", "chorus-review.counsel-wave.v1", selected.OriginRoot)
	seen := map[store.ContentRef]bool{}
	for i, role := range wave.Roles {
		if !seen[role.ResponseRef] {
			add(fmt.Sprintf("original-counsel-%d", i+1), productcatalog.ProblemCounselArtifactType, role.ResponseRef)
			seen[role.ResponseRef] = true
		}
	}
	actual := map[string]request.Source{}
	for _, source := range envelope.Sources {
		actual[source.SourceRef] = source
	}
	wantedRefs := map[string]bool{}
	if len(envelope.SourceAliases) != len(expected) || len(task.SourceLocations) != len(expected) {
		t.Fatal("Options lost original source or contribution aliases")
	}
	for i, alias := range envelope.SourceAliases {
		want, ok := expected[alias.Alias]
		if !ok || alias.SourceRef != want.SourceRef || !reflect.DeepEqual(actual[alias.SourceRef], want) {
			t.Fatalf("Options changed captured source %s", alias.Alias)
		}
		location := request.OptionsSourceLocationV8{Alias: alias.Alias, SourceRef: want.SourceRef, ArtifactRole: want.ArtifactRole}
		if task.SourceLocations[i] != location {
			t.Fatal("Options changed source location order or attribution")
		}
		wantedRefs[want.SourceRef] = true
	}
	if len(actual) != len(wantedRefs) {
		t.Fatal("Options imported a source outside its selected input and original context")
	}
}
