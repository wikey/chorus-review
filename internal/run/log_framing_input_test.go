package run

import (
	"fmt"
	"os"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

func TestFramingInputFromApprovedReview(t *testing.T) {
	for _, action := range []string{"use_presented", "submit_alternate", "stop"} {
		t.Run(action, func(t *testing.T) { testFramingInputProcess(t, action, "") })
	}
}

func TestCompositionGeneratedOptionsInputAfterAuthoredProblems(t *testing.T) {
	testFramingInputProcess(t, "use_presented", "options_enabled")
}

func TestCompositionSingleOptionsInvalidAndUnadvertisedCuesAreNonretained(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_CUE_NEGATIVE", "1")
	testFramingInputProcess(t, "use_presented", "options_enabled")
}
func TestCompositionGeneratedOptionsForeignBaseCueIsNonretained(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_INVALID", "1")
	testFramingInputProcess(t, "use_presented", "options_enabled")
}
func TestCompositionSingleOptionsReviseOrReplaceNoBuild(t *testing.T) {
	for _, action := range []string{"revise", "replace"} {
		t.Run(action, func(t *testing.T) {
			t.Setenv("CHORUS_TEST_OPTIONS_EDIT", action)
			testFramingInputProcess(t, "use_presented", "options_enabled")
		})
	}
}
func testCompositionSingleOptionsLateNoBuildHasDistinctTerminal(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_NO_BUILD", "1")
	testFramingInputProcess(t, "use_presented", "options_enabled")
}

func TestCompositionSingleOptionsStopHasDistinctTerminal(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_STOP", "1")
	testFramingInputProcess(t, "use_presented", "options_enabled")
}

func testCompositionSingleOptionsHeldGenerationCapacity(t *testing.T) {
	for _, cap := range []int{0, 1, 2} {
		t.Run(fmt.Sprintf("cap-%d", cap), func(t *testing.T) {
			t.Setenv("CHORUS_TEST_OPTIONS_ACCEPT", "1")
			t.Setenv("CHORUS_TEST_OPTIONS_HELD_CAP", fmt.Sprintf("%d", cap))
			testFramingInputProcess(t, "use_presented", "options_enabled")
		})
	}
}
func TestCompositionBinarySourceRefusedBeforeReviewDispatch(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_ACCEPT", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_BINARY_SOURCE", "1")
	testFramingInputProcess(t, "use_presented", "options_enabled")
}
func TestCompositionSingleOptionsInterruptedSameBatchPeerDrains(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_ACCEPT", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_UNCERTAIN_DRAIN", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_HELD_CAP", "2")
	testFramingInputProcess(t, "use_presented", "options_enabled")
}
func testCompositionSingleOptionsInterruptedDrainsOnlyUnstarted(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_ACCEPT", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_UNCERTAIN_DRAIN", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_HELD_CAP", "1")
	testFramingInputProcess(t, "use_presented", "options_enabled")
}
func TestCompositionSingleOptionsTypedSupplyAnswerCut(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_ACCEPT", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_FAILED", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_RECOVERY_SUPPLY", "1")
	testFramingInputProcess(t, "use_presented", "options_enabled", nativeFramingFixtureInputs051{generationCuts: nativeOptionsGenerationCutInputs051{recoveryCut: true}})
}
func TestCompositionSingleOptionsFailedCallTypedOperatorSupply(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_ACCEPT", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_FAILED", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_RECOVERY_SUPPLY", "1")
	testFramingInputProcess(t, "use_presented", "options_enabled")
}
func TestCompositionSingleOptionsThirdRecoveryRetryRetainsOriginalPin(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_ACCEPT", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_FAILED", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_RECOVERY_STREAK", "1")
	testFramingInputProcess(t, "use_presented", "options_enabled")
}
func TestCompositionSingleOptionsRetrySettlementCut(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_ACCEPT", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_FAILED", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_RECOVERY_RETRY", "1")
	testFramingInputProcess(t, "use_presented", "options_enabled", nativeFramingFixtureInputs051{generationCuts: nativeOptionsGenerationCutInputs051{retrySettlementCut: true}})
}
func TestCompositionSingleOptionsRecoveryAnswerCut(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_ACCEPT", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_FAILED", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_RECOVERY_RETRY", "1")
	testFramingInputProcess(t, "use_presented", "options_enabled", nativeFramingFixtureInputs051{generationCuts: nativeOptionsGenerationCutInputs051{recoveryCut: true}})
}
func TestCompositionSingleOptionsEditedGenerationPromptReachesRemap(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_ACCEPT", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_FAILED", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_RECOVERY_REMAP", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_GEN_PROMPT_EXTRA", "\nTest-owned suffix: use only admitted selected-unit source aliases; retain the canonical response shape.\n")
	t.Setenv("CHORUS_TEST_OPTIONS_EXPECT_EDITED_GEN", "1")
	testFramingInputProcess(t, "use_presented", "options_enabled")
}
func TestCompositionSingleOptionsFailedCallCompatibleRemap(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_ACCEPT", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_FAILED", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_RECOVERY_RETRY", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_RECOVERY_REMAP", "1")
	testFramingInputProcess(t, "use_presented", "options_enabled")
}
func TestCompositionSingleOptionsFailedCallOperatorRetry(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_ACCEPT", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_FAILED", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_RECOVERY_RETRY", "1")
	testFramingInputProcess(t, "use_presented", "options_enabled")
}
func TestCompositionSingleOptionsRepairsSemanticInvalidAttemptBeforeAssignment(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_ACCEPT", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_FAILED", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_HELD_CAP", "1")
	testFramingInputProcess(t, "use_presented", "options_enabled", nativeFramingFixtureInputs051{generationCuts: nativeOptionsGenerationCutInputs051{semanticFailureCut: true}})
}
func TestCompositionSingleOptionsFailedBatchDrainsAuthorizedPeers(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_ACCEPT", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_FAILED", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_HELD_CAP", "1")
	testFramingInputProcess(t, "use_presented", "options_enabled", nativeFramingFixtureInputs051{generationCuts: nativeOptionsGenerationCutInputs051{failedCut: true}})
}
func TestCompositionSingleOptionsFailedCallOffersRecoveryStop(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_ACCEPT", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_FAILED", "1")
	testFramingInputProcess(t, "use_presented", "options_enabled")
}
func TestCompositionSingleOptionsGeneratesAfterLiveSourceDeletion(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_ACCEPT", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_DELETE_BEFORE_GENERATION", "1")
	testFramingInputProcess(t, "use_presented", "options_enabled")
}
func TestCompositionSingleOptionsReplaysAfterLiveSourceDeletion(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_ACCEPT", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_DELETE_LIVE", "1")
	testFramingInputProcess(t, "use_presented", "options_enabled")
}
func TestCompositionSingleOptionsRepairsAcceptedAnswerPrefix(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_ACCEPT", "1")
	testFramingInputProcess(t, "use_presented", "options_enabled", nativeFramingFixtureInputs051{generationCuts: nativeOptionsGenerationCutInputs051{answerCut: true}})
}
func TestCompositionSingleOptionsRepairsAcceptedAttemptBeforeAssignment(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_ACCEPT", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_HELD_CAP", "1")
	testFramingInputProcess(t, "use_presented", "options_enabled", nativeFramingFixtureInputs051{generationCuts: nativeOptionsGenerationCutInputs051{artifactCut: true}})
}
func TestCompositionSingleOptionsRepairsRunningBeforeFirstStart(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_ACCEPT", "1")
	testFramingInputProcess(t, "use_presented", "options_enabled", nativeFramingFixtureInputs051{generationCuts: nativeOptionsGenerationCutInputs051{prestartCut: true}})
}
func TestCompositionSingleOptionsRepairsUnsettledGenerationWave(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_ACCEPT", "1")
	testFramingInputProcess(t, "use_presented", "options_enabled", nativeFramingFixtureInputs051{generationCuts: nativeOptionsGenerationCutInputs051{generationSettlementCut: true}})
}
func TestCompositionSingleOptionsRepairsLoggedGenerationWave(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_ACCEPT", "1")
	testFramingInputProcess(t, "use_presented", "options_enabled", nativeFramingFixtureInputs051{generationCuts: nativeOptionsGenerationCutInputs051{generationPlanCut: true}})
}
func TestCompositionSingleImplementationReportStopHasNoReport(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_ACCEPT", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_CHOICE", "1")
	t.Setenv("CHORUS_TEST_IMPLEMENTATION_REPORT_RED", "1")
	t.Setenv("CHORUS_TEST_IMPLEMENTATION_REPORT_STOP", "1")
	testFramingInputProcess(t, "use_presented", "options_enabled")
}
func TestCompositionSingleImplementationReportCrashCuts(t *testing.T) {
	for _, cut := range []string{"answer", "report", "outcome", "closure", "terminal"} {
		t.Run(cut, func(t *testing.T) {
			t.Setenv("CHORUS_TEST_OPTIONS_ACCEPT", "1")
			t.Setenv("CHORUS_TEST_OPTIONS_CHOICE", "1")
			t.Setenv("CHORUS_TEST_IMPLEMENTATION_REPORT_RED", "1")
			testFramingInputProcess(t, "use_presented", "options_enabled", nativeFramingFixtureInputs051{implementationReportCut: cut})
		})
	}
}
func TestCompositionSingleImplementationReportAfterSelectedBrief(t *testing.T) {
	t.Setenv("CHORUS_TEST_IMPLEMENTATION_REPORT_DISPLAY_EXTRA", "CUSTOM OPERATOR REPORT DISPLAY: account for every obligation.\n")
	t.Setenv("CHORUS_TEST_OPTIONS_DELETE_LIVE", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_ACCEPT", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_CHOICE", "1")
	t.Setenv("CHORUS_TEST_IMPLEMENTATION_REPORT_RED", "1")
	testFramingInputProcess(t, "use_presented", "options_enabled")
}
func TestCompositionSingleOptionsChoiceCrashCuts(t *testing.T) {
	for _, cut := range []string{"answer", "brief", "outcome", "closure", "successor_started", "successor_inputs"} {
		t.Run(cut, func(t *testing.T) {
			t.Setenv("CHORUS_TEST_OPTIONS_ACCEPT", "1")
			t.Setenv("CHORUS_TEST_OPTIONS_CHOICE", "1")
			testFramingInputProcess(t, "use_presented", "options_enabled", nativeFramingFixtureInputs051{optionsChoiceCut: cut})
		})
	}
}
func TestCompositionSingleOptionsChoiceStopHasNoReport(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_ACCEPT", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_CHOICE", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_CHOICE_STOP", "1")
	testFramingInputProcess(t, "use_presented", "options_enabled")
}
func TestCompositionSingleOptionsChoiceAfterRealGeneration(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_CHOICE_DISPLAY_EXTRA", "CUSTOM OPERATOR DISPLAY: select exactly one unit solution.\n")
	t.Setenv("CHORUS_TEST_OPTIONS_ACCEPT", "1")
	t.Setenv("CHORUS_TEST_OPTIONS_CHOICE", "1")
	testFramingInputProcess(t, "use_presented", "options_enabled")
}
func testCompositionSingleOptionsAcceptReachesRealGeneration(t *testing.T) {
	t.Setenv("CHORUS_TEST_OPTIONS_ACCEPT", "1")
	testFramingInputProcess(t, "use_presented", "options_enabled")
}

func TestNativeOptionalSingletonReviewCanApprove(t *testing.T) {
	testFramingInputProcess(t, "use_presented", "optional_review_only")
}

func TestNativeZeroResultReviewCannotApprove(t *testing.T) {
	testFramingInputProcess(t, "use_presented", "zero_review_results")
}

func TestFramingInputEmptyMaterializedSource(t *testing.T) {
	testFramingInputProcess(t, "use_presented", "empty_source")
}

func TestFramingInputDisplayOnlyEditAndSameByteDistinctIDs(t *testing.T) {
	for _, variant := range []string{"display_edit", "same_prompt_bytes"} {
		t.Run(variant, func(t *testing.T) { testFramingInputProcess(t, "use_presented", variant) })
	}
}

func TestFramingInputAfterSuppliedReviewV8(t *testing.T) {
	testFramingInputProcess(t, "use_presented", "review_supply_then_framing")
}

func TestFramingInputForwardCompletionCuts(t *testing.T) {
	for _, boundary := range []string{"interaction_answered", "artifact_published", "stage_finished"} {
		t.Run(boundary, func(t *testing.T) { testFramingInputProcess(t, "use_presented", boundary) })
	}
}

func testFramingInputProcess(t *testing.T, action, cutBoundary string, fixtureInputs ...nativeFramingFixtureInputs051) {
	t.Helper()
	if len(fixtureInputs) > 1 {
		t.Fatal("native fixture requires at most one input value")
	}
	inputs := nativeFramingFixtureInputs051{}
	if len(fixtureInputs) == 1 {
		inputs = fixtureInputs[0]
	}
	if inputs.reviewApprovalCut != "" && cutBoundary != "review_approval_cut" || (inputs.optionsChoiceCut != "" || inputs.implementationReportCut != "" || inputs.generationCuts != (nativeOptionsGenerationCutInputs051{})) && cutBoundary != "options_enabled" {
		t.Fatal("native fixture cut input does not match the selected mode")
	}
	if cutBoundary == "options_enabled" && os.Getenv("CHORUS_TEST_OPTIONS_BINARY_SOURCE") != "1" {
		t.Setenv("CHORUS_TEST_GENERATED_OPTIONS_CONTROLS", "1")
		testCompositionChorusOptionsInputWithInputs(t, os.Getenv("CHORUS_TEST_OPTIONS_ACCEPT") == "1", chorusOptionsFixtureInputs051{answerCut: inputs.generationCuts.answerCut}, func(t *testing.T, root, installed, path string, framingOutputRef store.ContentRef) {
			exerciseGeneratedOptionsControls051(t, root, installed, path, framingOutputRef, inputs)
		})
		return
	}
	switch cutBoundary {
	case "", "zero_review_results", "optional_review_only", "empty_source", "display_edit", "same_prompt_bytes", "review_supply_then_framing", "review_cue_negative", "review_approval_cut", "pending_collision", "interaction_answered", "artifact_published", "stage_finished", "options_enabled":
		testNativeFramingInput051(t, action, cutBoundary, fixtureInputs...)
	default:
		t.Fatalf("unsupported native Framing fixture mode %q", cutBoundary)
	}
}
