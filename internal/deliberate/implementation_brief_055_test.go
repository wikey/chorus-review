package deliberate

import (
	"reflect"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

func zeroRef() store.ContentRef { return store.ContentRef{} }

// Test055BriefRetainsSubmittedInput verifies the E-17 oracle: the
// implementation Brief carries the submitted selected-work input in full —
// the Problem statement, the operator-authored guidance with qualifications
// and use, and the exclusions — unchanged from the submitted input value, so
// the implementer sees the same wording the operator submitted.
func Test055BriefRetainsSubmittedInput(t *testing.T) {
	submitted := ProblemOptionsInputV1{
		Problem: ProblemV1{ProblemRef: "problem-joint", Purpose: "The operator authors the purpose.", Outcome: "The operator defines the completed outcome.", Boundaries: "The operator bounds this Problem.", Instructions: nil, FindingRefs: []string{"finding-1", "finding-2"}, Disposition: "build", DispositionRationale: "The operator selects this bounded correction."},
		Guidance: []ProblemGuidanceSelection{
			{GuidanceRef: "guidance-1", ProblemRef: "problem-joint", Text: "The operator's recorded exploration guidance.", Qualifications: []string{"Do not infer approval beyond the recorded answer."}, Use: "exploration"},
			{GuidanceRef: "guidance-2", ProblemRef: "problem-joint", Text: "Second operator-authored guidance entry.", Qualifications: []string{"Preserve the source requirement."}, Use: "direction"},
		},
		Exclusions: []ProblemExclusion{{ExclusionRef: "e-1", ProblemRef: "problem-joint", ExcludedMeaning: "Exclude the optional caching experiment from this phase."}},
	}
	unit := BriefOptionUnitV3{
		UnitRef:   "unit-1",
		UnitIndex: 0,
		WorkFrame: submitted,
		Solution:  OptionSolutionV3{Title: "Selected solution", Approach: "The selected approach.", ImplementationCommitments: []string{"Implement the bounded correction."}, VerificationExpectations: []string{"Compare a fixed expected result before closure."}, Tradeoffs: []string{"Defers the caching experiment."}, ResidualRisks: []string{"The verification oracle must stay separate."}, SourceRefs: []string{"original-requirements"}},
	}
	brief := BuildImplementationBriefV3("run-1", zeroRef(), zeroRef(), zeroRef(), zeroRef(), []BriefOptionUnitV3{unit})
	if len(brief.Units) != 1 {
		t.Fatalf("brief units=%d", len(brief.Units))
	}
	retained := brief.Units[0].WorkFrame
	if !reflect.DeepEqual(retained, submitted) {
		t.Errorf("submitted input changed in the Brief:\n got=%+v\nwant=%+v", retained, submitted)
	}
	if len(brief.Obligations) != 2 || brief.Obligations[0].Statement != "Implement the bounded correction." || brief.Obligations[1].Statement != "Compare a fixed expected result before closure." {
		t.Errorf("obligations=%+v", brief.Obligations)
	}
	if len(brief.Risks) != 1 || brief.Risks[0].Statement != "The verification oracle must stay separate." {
		t.Errorf("risks=%+v", brief.Risks)
	}
	// The clone is a deep copy: mutating the Brief never rewrites the
	// submitted input, and mutating the original never rewrites the Brief.
	brief.Units[0].WorkFrame.Guidance[0].Text = "mutated"
	if submitted.Guidance[0].Text != "The operator's recorded exploration guidance." {
		t.Error("Brief shares memory with the submitted input")
	}
	submitted.Problem.Purpose = "mutated"
	if brief.Units[0].WorkFrame.Problem.Purpose != "The operator authors the purpose." {
		t.Error("Brief shares memory with the submitted input")
	}
}
