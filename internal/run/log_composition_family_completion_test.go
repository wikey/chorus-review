package run

import (
	"testing"

	"github.com/wikey/chorus-review/internal/deliberate"
)

// Each run uses a real pending Cue boundary and resumes its positive answer.
func TestCompositionFamilyCueNegativeMatrix(t *testing.T) {
	t.Setenv("CHORUS_TEST_FULL_CALL_AUDIT", "1")
	t.Run("framing_input", func(t *testing.T) {
		t.Setenv("CHORUS_TEST_FAMILY_CUE_MATRIX", "framing_input")
		testFramingInputProcess(t, "use_presented", "")
	})
	t.Run("positive_framing_questions", func(t *testing.T) {
		t.Setenv("CHORUS_TEST_FAMILY_CUE_MATRIX", "framing_questions")
		exerciseCompositionLegacyCutoverWithAction(t, 4, false, false, "", func(t *testing.T, root, installed, path string, state State, brief semanticQuestionBriefV1) {
			assertCurrentV8CueMatrix(t, installed, path, root, "framing_questions", map[string]any{"response_schema": deliberate.FramingTextAnswersV1Schema, "action": "stop", "questionnaire_ref": brief.Facts.QuestionnaireRef})
		})
	})
	t.Run("framing_portfolio", func(t *testing.T) {
		t.Setenv("CHORUS_TEST_FAMILY_CUE_MATRIX", "framing_portfolio")
		TestCompositionCounselFollowsActualF1Handoff(t)
	})
	t.Run("single_options_input", func(t *testing.T) {
		t.Setenv("CHORUS_TEST_FAMILY_CUE_MATRIX", "single_options_input")
		t.Setenv("CHORUS_TEST_OPTIONS_STOP", "1")
		testFramingInputProcess(t, "use_presented", "options_enabled")
	})
	t.Run("chorus_options_input", func(t *testing.T) {
		t.Setenv("CHORUS_TEST_FAMILY_CUE_MATRIX", "chorus_options_input")
		t.Setenv("CHORUS_TEST_OPTIONS_STOP", "1")
		testCompositionChorusOptionsInput(t, false)
	})
	t.Run("option_choice", func(t *testing.T) {
		t.Setenv("CHORUS_TEST_FAMILY_CUE_MATRIX", "option_choice")
		TestCompositionSingleOptionsChoiceAfterRealGeneration(t)
	})
	t.Run("implementation_report", func(t *testing.T) {
		t.Setenv("CHORUS_TEST_FAMILY_CUE_MATRIX", "implementation_report")
		TestCompositionSingleImplementationReportAfterSelectedBrief(t)
	})
}

// T011 starts with the actual Review-approval prefix before a Framing-enabled
// continuation. The process helper cuts the admitted log, not a State cache.
func TestCompositionNativeReviewCueMatrixLeavesPendingUnchanged(t *testing.T) {
	t.Setenv("CHORUS_TEST_REVIEW_CUE_NEGATIVE", "1")
	testFramingInputProcess(t, "use_presented", "review_cue_negative")
}
func TestCompositionSelectedChorusOptionsInputPublicationCuts(t *testing.T) {
	for _, cut := range []string{"content", "frame", "outcome", "closure"} {
		t.Run(cut, func(t *testing.T) {
			testCompositionChorusOptionsInputWithInputs(t, true, chorusOptionsFixtureInputs051{publicationCut: cut})
		})
	}
}

// TestCompositionReviewApprovalDuplicateInputRefused,
// TestCompositionReviewApprovalForeignPlanRefused and
// TestCompositionReviewApprovalAnswerCutReachesFraming retired with the
// approval surface: their duplicate-input and foreign-plan refusals and
// approval-prefix replay cuts exercised the approve-era approval cue that the
// satisfied Review completes away. The retained-surface equivalents move to
// slice 3's unresolved-failure recovery surface, as recorded in
// native_framing_input_051_test.go.
