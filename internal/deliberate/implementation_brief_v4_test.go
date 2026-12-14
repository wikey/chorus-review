package deliberate

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/responsecontract"
	"github.com/wikey/chorus-review/internal/store"
	productschema "github.com/wikey/chorus-review/schemas"
)

func TestChosenAnswersBriefV4Contract(t *testing.T) {
	shape, err := productschema.Read("implementation-brief-v4.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	ref := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("a", 64), ByteLength: 1}
	optionsAnswer := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("b", 64), ByteLength: 1}
	solution := OptionSolutionV3{Title: "Resolve the problem", Approach: "Apply the accepted change", ImplementationCommitments: []string{"Make the change"}, VerificationExpectations: []string{"Check the change"}, Tradeoffs: []string{}, ResidualRisks: []string{"Monitor the boundary"}, SourceRefs: []string{"selected-problem"}}
	a := BriefOptionUnitV4{UnitRef: "A", WorkFrame: t051BriefWorkFrame("A"), Solution: solution, Origin: BriefOptionOriginV4{BriefOptionOriginV3: BriefOptionOriginV3{Kind: "chosen"}, OptionsInputAnswerRef: &optionsAnswer}}
	a.WorkFrame.Guidance = []ProblemGuidanceSelection{}
	a.WorkFrame.Exclusions = nil
	b := BriefOptionUnitV4{UnitRef: "B", FrameContentRef: &ref, WorkFrame: t051BriefWorkFrame("B"), Solution: solution, Origin: BriefOptionOriginV4{BriefOptionOriginV3: BriefOptionOriginV3{Kind: "authored", ChoiceAnswerRef: &ref}}}
	c := b
	c.UnitRef, c.WorkFrame = "C", t051BriefWorkFrame("C")
	candidate, provider := "recorded-candidate", "provider"
	c.Origin = BriefOptionOriginV4{BriefOptionOriginV3: BriefOptionOriginV3{Kind: "generated", CandidateRef: &candidate, GenerationResultRef: &ref, SelectedValueRef: &ref, AssignmentRef: &ref, Authorship: &provider}}

	for _, tc := range []struct {
		name   string
		units  []BriefOptionUnitV4
		choice *store.ContentRef
	}{
		{"ordinary", []BriefOptionUnitV4{b, c}, &ref},
		{"mixed", []BriefOptionUnitV4{a, b, c}, &ref},
		{"all-bound", []BriefOptionUnitV4{a}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			brief := BuildImplementationBriefV4("run-066", ref, ref, tc.choice, tc.choice, tc.units)
			wire, err := json.Marshal(brief)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := responsecontract.Validate(shape, wire); err != nil {
				t.Fatalf("v4 projection failed its schema: %v\n%s", err, wire)
			}
			if brief.Schema != ImplementationBriefV4 || brief.OptionsFrameRef != ref || brief.OptionsInputOutcomeRef != ref || len(brief.Obligations) != 2*len(tc.units) || len(brief.Risks) != len(tc.units) {
				t.Fatalf("wrong projected roots or ordinary body: %+v", brief)
			}
			for i, unit := range brief.Units {
				if unit.UnitIndex != i || unit.UnitRef != tc.units[i].UnitRef || brief.Obligations[2*i].Ref != fmt.Sprintf("obligation-%06d", 2*i+1) || brief.Obligations[2*i].UnitRef != unit.UnitRef || brief.Obligations[2*i].Kind != "implementation" || brief.Obligations[2*i+1].Kind != "verification" || brief.Risks[i].UnitRef != unit.UnitRef {
					t.Fatalf("wrong portfolio order or obligations at index %d", i)
				}
			}
			if tc.choice == nil && (strings.Contains(string(wire), `"choice_answer_ref"`) || strings.Contains(string(wire), `"choice_presentation_ref"`) || strings.Contains(string(wire), `"frame_content_ref"`)) {
				t.Fatalf("all-bound asserted Choice or open-frame evidence: %s", wire)
			}
		})
	}

	for _, tc := range []struct {
		name   string
		mutate func(*ImplementationBriefV4Wire)
	}{
		{"partial choice", func(b *ImplementationBriefV4Wire) { b.ChoicePresentationRef = nil }},
		{"all-bound choice", func(b *ImplementationBriefV4Wire) { b.Units = b.Units[:1] }},
		{"chosen frame", func(b *ImplementationBriefV4Wire) { b.Units[0].FrameContentRef = &ref }},
		{"chosen missing answer", func(b *ImplementationBriefV4Wire) { b.Units[0].Origin.OptionsInputAnswerRef = nil }},
		{"chosen inference", func(b *ImplementationBriefV4Wire) { b.Units[0].Origin.AssignmentRef = &ref }},
		{"chosen Choice answer", func(b *ImplementationBriefV4Wire) { b.Units[0].Origin.ChoiceAnswerRef = &ref }},
		{"chosen guidance", func(b *ImplementationBriefV4Wire) { b.Units[0].WorkFrame.Guidance = b.Units[1].WorkFrame.Guidance }},
		{"open missing frame", func(b *ImplementationBriefV4Wire) { b.Units[1].FrameContentRef = nil }},
		{"open chosen provenance", func(b *ImplementationBriefV4Wire) { b.Units[1].Origin.OptionsInputAnswerRef = &optionsAnswer }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			brief := BuildImplementationBriefV4("run-066", ref, ref, &ref, &ref, []BriefOptionUnitV4{a, b})
			tc.mutate(&brief)
			wire, err := json.Marshal(brief)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := responsecontract.Validate(shape, wire); err == nil {
				t.Fatalf("invalid v4 passed schema: %s", wire)
			}
		})
	}

	t.Run("authority members are required and nonblank", func(t *testing.T) {
		wire, err := json.Marshal(BuildImplementationBriefV4("run-066", ref, ref, nil, nil, []BriefOptionUnitV4{a}))
		if err != nil {
			t.Fatal(err)
		}
		for _, member := range []string{"purpose", "consumer", "authorizes", "does_not_authorize", "implementing_decision"} {
			for _, blank := range []bool{false, true} {
				var doc map[string]json.RawMessage
				var authority map[string]json.RawMessage
				if err := json.Unmarshal(wire, &doc); err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal(doc["authority"], &authority); err != nil {
					t.Fatal(err)
				}
				if blank {
					authority[member] = json.RawMessage(`" \t"`)
				} else {
					delete(authority, member)
				}
				doc["authority"], err = json.Marshal(authority)
				if err != nil {
					t.Fatal(err)
				}
				candidate, err := json.Marshal(doc)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := responsecontract.Validate(shape, candidate); err == nil {
					t.Errorf("invalid authority member %q passed validation (blank=%t)", member, blank)
				}
			}
		}
	})
}
