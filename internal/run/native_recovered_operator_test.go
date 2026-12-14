package run

import (
	"errors"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

func TestNativeRecoveredOperatorBoundaries057(t *testing.T) {
	for _, tc := range []struct {
		desc OperationDescription
		want nativeNonLaunchSegment
	}{
		{semanticAnswersOperationDescription(), nativeQuestionsSegment},
		{problemPortfolioOperationDescription(), nativeFramingSegment},
		{optionsInputOperationDescription(), nativeFramingSegment},
		{optionChoiceOperationDescription(), nativeOptionsSegment},
		{implementationReportOperationDescription(), nativeOptionsSegment},
		{framingInputOperationDescription(), 0},
		{optionsGenerationOperationDescription(), 0},
	} {
		t.Run(tc.desc.ID, func(t *testing.T) {
			if got := nativeRecoveredOperator(tc.desc); got != tc.want {
				t.Fatalf("segment=%d, want %d", got, tc.want)
			}
			shared := tc.desc
			shared.SharedOwner = true
			wrongStage := tc.desc
			wrongStage.StageRef = "review"
			wrongBinding := tc.desc
			wrongBinding.Operator = framingInputOperationDescription().Operator
			for _, refused := range []OperationDescription{shared, wrongStage, wrongBinding} {
				if nativeRecoveredOperator(refused) != 0 {
					t.Fatalf("mismatched operator admitted at %s/%s", refused.StageRef, refused.StepRef)
				}
			}
		})
	}
	frontier := optionsGenerationOperationDescription()
	wrongWave := frontier
	wrongWave.Wave = optionsEvaluationOperationDescription().Wave
	if !isNativeFramingLaunchFrontier(frontier) || isNativeFramingLaunchFrontier(wrongWave) || isNativeFramingLaunchFrontier(optionsEvaluationOperationDescription()) {
		t.Fatal("Framing may prepare only the exact Options generation frontier")
	}
	if !isNativeQuestionsSharedWave(semanticQuestionOperationDescription()) || isNativeQuestionsSharedWave(semanticAnswersOperationDescription()) || !isNativeQuestionsLaunchFrontier(counselOperationDescription()) || isNativeQuestionsLaunchFrontier(frontier) {
		t.Fatal("Questions segment lost its exact shared transfer or Counsel frontier")
	}
	stop := OperationDescription{ID: "options-input-stop", StageRef: "options", StepRef: "options_input", Kind: StepKindTerminal,
		Terminal: builtinTerminalBindingV8{Endpoint: "options-input-stop", StageRef: "options", StepRef: "options_input"}}
	wrongTerminal := stop
	wrongTerminal.Terminal = builtinTerminalBindingV8{Endpoint: "option-choice-stop", StageRef: "options", StepRef: "option_choice"}
	if !isNativeRecoveredOperatorTerminal(stop, nativeFramingSegment) || isNativeRecoveredOperatorTerminal(stop, nativeOptionsSegment) || isNativeRecoveredOperatorTerminal(wrongTerminal, nativeFramingSegment) {
		t.Fatal("terminal admitted outside its exact non-launch segment and owner")
	}
}

func TestNativeQuestionsSharedPresentationRequiresOpenNonemptyResult057(t *testing.T) {
	for _, tc := range []struct {
		name, owner, missing string
		published, empty     bool
		want                 bool
	}{
		{"nonempty", "running", "", true, false, true},
		{"empty", "running", "", true, true, false},
		{"completed empty locator", "completed", "", true, false, false},
		{"missing reader output", "running", semanticQuestionPresentationV1, true, false, false},
		{"missing result", "running", "", false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := wavePosition{Owner: &StepState{Status: tc.owner}, MissingReaderOutput: tc.missing, FinalOwningOperation: tc.empty}
			if tc.published {
				w.PublishedResult.BlobRef = "published-result"
			}
			if got := questionsSharedPresentationReady(&w); got != tc.want {
				t.Fatalf("ready=%t, want %t", got, tc.want)
			}
		})
	}
}

func TestNativeFramingFrontierDoesNotConsumeOnwardGrant057(t *testing.T) {
	for _, tc := range []struct {
		frontier, matchingGrant bool
		want                    nativeOnwardResume
	}{
		{true, true, nativeOnwardRefuse},
		{true, false, nativeOnwardOffer},
		{false, true, nativeOnwardDispatch},
		{false, false, nativeOnwardOffer},
	} {
		if got := nativeOnwardResumePolicy(tc.frontier, tc.matchingGrant); got != tc.want {
			t.Fatalf("frontier=%t matchingGrant=%t: got %d, want %d", tc.frontier, tc.matchingGrant, got, tc.want)
		}
	}
}

func TestRecoveredFramingAppendRetainsLegacyCleanup057(t *testing.T) {
	for _, desc := range []OperationDescription{semanticAnswersOperationDescription(), problemPortfolioOperationDescription(), optionsInputOperationDescription()} {
		t.Run(desc.ID, func(t *testing.T) {
			entry := store.RunLogEntryV2{Kind: "interaction_requested", StageRef: &desc.StageRef, StepRef: &desc.StepRef, Facts: map[string]any{"presentation": desc.StepRef}}
			producer := &runLogProducer{}
			if err := producer.checkAppendCleanup(entry); err != nil {
				t.Fatalf("clean legacy presentation refused: %v", err)
			}
			producer.restoredCleanup = []restoredCleanupObligation{{attempt: "legacy-attempt", step: "framing_counsel", sequence: 5, target: "legacy-target"}}
			want := producer.restoredCleanupErrorFor(nil, false)
			got := producer.checkAppendCleanup(entry)
			if !errors.Is(want, errCleanupCapacityUnestablished) || !errors.Is(got, errCleanupCapacityUnestablished) || got.Error() != want.Error() {
				t.Fatalf("legacy restored obligation changed: got %v, want %v", got, want)
			}
		})
	}
}
