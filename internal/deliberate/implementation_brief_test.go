package deliberate

import (
	"github.com/wikey/chorus-review/internal/store"
	"testing"
)

func TestOptionChoiceV3MixedCompleteAndBrief(t *testing.T) {
	ref := store.ContentRef{BlobRef: "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ByteLength: 1}
	generated := "unit-1-member-1-candidate-1"
	manual := "manual"
	authored := OptionSolutionV3{Title: "Chosen authored solution", Approach: "Complete selected unit", ImplementationCommitments: []string{"Implement B"}, VerificationExpectations: []string{"Prove B"}, Tradeoffs: []string{}, ResidualRisks: []string{"Monitor B"}, SourceRefs: []string{"selected-unit"}}
	units := []OptionChoiceUnitV3{{UnitRef: "A", Candidates: []string{generated}, AllowedSources: map[string]bool{"selected-unit": true}}, {UnitRef: "B", Candidates: []string{"unit-2-member-1-candidate-1"}, AllowedSources: map[string]bool{"selected-unit": true}}}
	choice := OptionChoiceResponseV3Wire{Schema: OptionChoiceResponseV3, OptionsFrameRef: ref, Action: "select", Selections: []OptionChoiceSelectionV3{{UnitRef: "A", CandidateRef: &generated}, {UnitRef: "B", Solution: &authored, Preparation: &manual}}}
	if err := ValidateOptionChoiceV3(choice, ref, units); err != nil {
		t.Fatal(err)
	}
	invalid := []OptionChoiceResponseV3Wire{}
	a := choice
	a.Selections = a.Selections[:1]
	invalid = append(invalid, a)
	a = choice
	a.Selections = []OptionChoiceSelectionV3{choice.Selections[1], choice.Selections[0]}
	invalid = append(invalid, a)
	a = choice
	a.Selections = append([]OptionChoiceSelectionV3(nil), choice.Selections...)
	foreign := "unit-5-member-1-candidate-1"
	a.Selections[0].CandidateRef = &foreign
	invalid = append(invalid, a)
	a = choice
	a.Selections = append([]OptionChoiceSelectionV3(nil), choice.Selections...)
	a.Selections[0].Solution = &authored
	invalid = append(invalid, a)
	a = choice
	a.Selections = append([]OptionChoiceSelectionV3(nil), choice.Selections...)
	bad := authored
	bad.SourceRefs = []string{"unselected"}
	a.Selections[1].Solution = &bad
	invalid = append(invalid, a)
	a = choice
	a.Action = "stop"
	invalid = append(invalid, a)
	for i, bad := range invalid {
		if err := ValidateOptionChoiceV3(bad, ref, units); err == nil {
			t.Fatalf("invalid complete choice %d accepted", i)
		}
	}
	selected := []BriefOptionUnitV3{}
	for i, unit := range units {
		work := ProblemOptionsInputV1{Problem: t051Problem(unit.UnitRef), Guidance: []ProblemGuidanceSelection{}}
		selected = append(selected, BriefOptionUnitV3{UnitRef: unit.UnitRef, UnitIndex: i, FrameContentRef: ref, WorkFrame: work, Solution: authored, Origin: BriefOptionOriginV3{Kind: "authored", ChoiceAnswerRef: &ref, Preparation: &manual}})
	}
	selected[0].Origin = BriefOptionOriginV3{Kind: "generated", CandidateRef: &generated, GenerationResultRef: &ref, SelectedValueRef: &ref, AssignmentRef: &ref, Authorship: ptrString("provider")}
	brief := BuildImplementationBriefV3("run", ref, ref, ref, ref, selected)
	if len(brief.Units) != 2 || len(brief.Obligations) != 4 || len(brief.Risks) != 2 || brief.Obligations[0].Ref != "obligation-000001" || brief.Obligations[3].Ref != "obligation-000004" {
		t.Fatalf("mixed exact brief: %+v", brief)
	}
}
func ptrString(value string) *string { return &value }
