package deliberate

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

// t051BriefWorkFrame builds one complete submitted Problem input whose full
// meaning must survive Brief projection: optional instructions, qualified
// guidance with supplied provenance, and a scoped exclusion with an explicit
// empty provenance array.
func t051BriefWorkFrame(problemRef string) ProblemOptionsInputV1 {
	counsel := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("e", 64), ByteLength: 16}
	instructions := "Keep the retained timeout boundary"
	return ProblemOptionsInputV1{
		Problem: ProblemV1{ProblemRef: problemRef, Purpose: "Resolve the selected concern", Outcome: "The concern is resolved", Boundaries: "Stay within the selected findings", Instructions: &instructions, FindingRefs: []string{"finding-a"}, Disposition: "build", DispositionRationale: "Operator selected this work"},
		Guidance: []ProblemGuidanceSelection{{
			GuidanceRef: "g1", ProblemRef: problemRef, Text: "Explore the retry budget interplay",
			Qualifications: []string{"Only within the retained timeout boundary", "Respect the storage contract"},
			Use:            "exploration",
			CounselRefs:    []CounselItemRef{{ContributionRef: counsel, ItemRef: "advice-1"}},
		}},
		Exclusions: []ProblemExclusion{{ExclusionRef: "x1", ProblemRef: problemRef, ExcludedMeaning: "Ruled out: rewriting the storage layer", CounselRefs: []CounselItemRef{}}},
	}
}

// Test051BriefCarriesCompleteSubmittedInput proves the Brief is a pure
// projection of admitted selections: the complete submitted Problem input is
// deep-copied and survives Brief serialization with its qualifiers,
// provenance, exclusions, optional instructions and empty arrays; stable
// Brief/obligation/risk identities are derived from the admitted solution;
// and no source, unit, solution, origin or evaluation is revalidated here.
func Test051BriefCarriesCompleteSubmittedInput(t *testing.T) {
	ref := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("a", 64), ByteLength: 1}
	frame := t051BriefWorkFrame("p1")
	pristine := CloneProblemOptionsInput(frame)
	solution := OptionSolutionV3{Title: "Chosen solution", Approach: "Complete the selected change", ImplementationCommitments: []string{"Implement the change"}, VerificationExpectations: []string{"Run the check"}, Tradeoffs: []string{}, ResidualRisks: []string{"Monitor the boundary"}, SourceRefs: []string{"selected-problem"}}
	manual := "manual"
	unit := BriefOptionUnitV3{UnitRef: "p1", UnitIndex: 0, FrameContentRef: ref, WorkFrame: frame, Solution: solution, Origin: BriefOptionOriginV3{Kind: "authored", ChoiceAnswerRef: &ref, Preparation: &manual}}
	brief := BuildImplementationBriefV3("run-051", ref, ref, ref, ref, []BriefOptionUnitV3{unit})
	if brief.Schema != ImplementationBriefV3 || brief.BriefRef != "implementation-brief-000001" || brief.RunID != "run-051" || brief.OptionsFrameRef != ref || brief.OptionsInputOutcomeRef != ref || brief.ChoicePresentationRef != ref || brief.ChoiceAnswerRef != ref {
		t.Fatalf("brief roots were not projected: %+v", brief)
	}
	if len(brief.Units) != 1 || brief.Units[0].UnitRef != "p1" {
		t.Fatal("brief lost its selected unit")
	}
	if len(brief.Obligations) != 2 || brief.Obligations[0].Ref != "obligation-000001" || brief.Obligations[0].Kind != "implementation" || brief.Obligations[1].Ref != "obligation-000002" || brief.Obligations[1].Kind != "verification" {
		t.Fatalf("stable obligation identities were not derived: %+v", brief.Obligations)
	}
	if len(brief.Risks) != 1 || brief.Risks[0].Ref != "risk-000001" || brief.Risks[0].UnitRef != "p1" || brief.Risks[0].Statement != "Monitor the boundary" {
		t.Fatalf("stable risk identities were not derived: %+v", brief.Risks)
	}
	// The submitted input is deep-copied, not aliased.
	frame.Problem.Purpose = "mutated after build"
	frame.Guidance[0].Text = "mutated after build"
	frame.Guidance[0].Qualifications[0] = "mutated after build"
	frame.Exclusions[0].ExcludedMeaning = "mutated after build"
	if !reflect.DeepEqual(brief.Units[0].WorkFrame, pristine) {
		t.Fatal("brief work frame aliases the submitted input")
	}
	// The complete logical input survives Brief serialization, including the
	// supplied empty provenance array and optional instructions.
	wire, err := json.Marshal(brief)
	if err != nil {
		t.Fatal(err)
	}
	for _, witness := range []string{`"qualifications":[`, `"counsel_refs":[{`, `"exclusions":[{`, `"counsel_refs":[]`, `"instructions":"`} {
		if !strings.Contains(string(wire), witness) {
			t.Fatalf("brief wire lost the submitted input witness %s: %s", witness, wire)
		}
	}
	var read ImplementationBriefV3Wire
	if err = json.Unmarshal(wire, &read); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(read.Units[0].WorkFrame, pristine) {
		t.Fatalf("brief serialization lost the complete submitted input: %+v", read.Units[0].WorkFrame)
	}
	if read.Units[0].WorkFrame.Exclusions[0].CounselRefs == nil || len(read.Units[0].WorkFrame.Exclusions[0].CounselRefs) != 0 {
		t.Fatal("supplied empty provenance array was not preserved through the wire")
	}
	if read.Units[0].WorkFrame.Problem.Instructions == nil || *read.Units[0].WorkFrame.Problem.Instructions != "Keep the retained timeout boundary" {
		t.Fatal("optional instructions were lost through the wire")
	}
	// No re-admission: a solution that the external validator refuses, a unit
	// whose Problem identity differs from its ref, and an unknown origin are
	// projected without being revalidated here; their first boundaries own
	// admission. Sentinel values make the absence of reproof observable.
	foreign := unit
	foreign.Solution = solution
	foreign.Solution.SourceRefs = []string{"foreign-source"}
	foreign.UnitRef = "p2"
	foreign.WorkFrame = t051BriefWorkFrame("p2")
	foreign.Origin = BriefOptionOriginV3{Kind: "unadvertised-origin"}
	reprojected := BuildImplementationBriefV3("run-051", ref, ref, ref, ref, []BriefOptionUnitV3{foreign})
	if reprojected.Units[0].Solution.SourceRefs[0] != "foreign-source" || reprojected.Units[0].UnitRef != "p2" || reprojected.Units[0].Origin.Kind != "unadvertised-origin" {
		t.Fatal("brief construction re-admitted an already admitted selection")
	}
	if err = ValidateOptionSolutionV3(foreign.Solution, map[string]bool{"selected-problem": true}); err == nil {
		t.Fatal("sentinel solution unexpectedly passed the unchanged external validator")
	}
	// An empty selection still yields the stable empty wire value.
	empty := BuildImplementationBriefV3("run-051", ref, ref, ref, ref, nil)
	if empty.Units == nil || len(empty.Units) != 0 || empty.Obligations == nil || len(empty.Obligations) != 0 || empty.Risks == nil || len(empty.Risks) != 0 || empty.BriefRef != "implementation-brief-000001" {
		t.Fatalf("empty brief projection lost its stable shape: %+v", empty)
	}
}
