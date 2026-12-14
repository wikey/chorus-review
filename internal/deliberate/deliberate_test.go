package deliberate

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/normalize"
)

func TestGroupingSelectionAndBallotBoundaries(t *testing.T) {
	findings := normalize.Result{Findings: []normalize.Finding{
		{StableFindingRef: "f1", Lane: "defect", CanonicalizedFields: map[string]any{"finding_type": "defect", "severity": "critical"}, SourcePositions: []normalize.Position{{Role: "architect"}}},
		{StableFindingRef: "f2", Lane: "defect", CanonicalizedFields: map[string]any{"finding_type": "defect", "severity": "low"}, SourcePositions: []normalize.Position{{Role: "pragmatist"}}},
		{StableFindingRef: "f3", Lane: "misalignment", CanonicalizedFields: map[string]any{"finding_type": "misalignment"}, SourcePositions: []normalize.Position{{Role: "qa"}}},
	}}
	response := GroupingResponse{Units: []GroupingUnitResponse{{[]string{"F-000001"}, "A", "a"}, {[]string{"F-000002"}, "B", "b"}, {[]string{"F-000003"}, "C", "c"}}}
	grouping, err := Group(findings, response)
	if err != nil {
		t.Fatal(err)
	}
	eligible := map[string]bool{"architect": true, "pragmatist": true, "qa": true}
	selection := Select(grouping.Units, []string{"architect", "pragmatist", "qa"}, eligible, []string{"architect", "pragmatist"}, 3)
	if selection.Shortfall || len(selection.Selected) != 3 || selection.Selected[0] != "architect" || selection.Selected[1] != "pragmatist" {
		t.Fatalf("selection=%#v", selection)
	}
	positions := []BallotPosition{}
	for _, u := range grouping.Units {
		positions = append(positions, BallotPosition{UnitRef: u.UnitRef, Disposition: "build", Rationale: "r"})
	}
	if _, err = ValidateBallot(BallotResponse{Positions: positions}, "architect", grouping.Units, 2, 1); err != nil {
		t.Fatal(err)
	}
	positions[0].MajorEffort = true
	positions[1].MajorEffort = true
	positions[2].MajorEffort = true
	if _, err = ValidateBallot(BallotResponse{Positions: positions}, "architect", grouping.Units, 2, 1); err == nil {
		t.Fatal("over-limit ballot accepted")
	}
	response.Units[0].FindingAliases = append(response.Units[0].FindingAliases, "F-000002")
	if _, err = Group(findings, response); err == nil {
		t.Fatal("duplicate coverage accepted")
	}
}
func TestGroupingConstructionRemainsBoundedAboveHistoricalReviewLimit(t *testing.T) {
	findings := normalize.Result{NormalizedSchema: "chorus-review.normalized-findings.v1", Findings: make([]normalize.Finding, 129)}
	aliases := make([]string, len(findings.Findings))
	for i := range findings.Findings {
		findings.Findings[i] = normalize.Finding{StableFindingRef: fmt.Sprintf("finding-%03d", i), Lane: "defect", CanonicalizedFields: map[string]any{"finding_type": "defect", "severity": "low"}, SourcePositions: []normalize.Position{{Role: "reviewer", FindingIndex: i}}}
		aliases[i] = fmt.Sprintf("F-%06d", i+1)
	}
	advertised, err := json.Marshal(findings)
	if err != nil || len(advertised) >= 32<<20 {
		t.Fatalf("advertised Grouping input bytes=%d err=%v", len(advertised), err)
	}
	grouping, err := Group(findings, GroupingResponse{Units: []GroupingUnitResponse{{FindingAliases: aliases, CanonicalConcern: "shared concern", GroupingBasis: "same type"}}})
	if err != nil || len(grouping.Units) != 1 || len(grouping.Units[0].FindingRefs) != 129 {
		t.Fatalf("grouping=%#v err=%v", grouping, err)
	}
}

func TestFramingPresentationFactsAreCompleteAndStable(t *testing.T) {
	grouping := Grouping{Units: []Unit{
		{UnitRef: "unit-000002", FindingRefs: []string{"finding-2b", "finding-2a"}},
		{UnitRef: "unit-000001", FindingRefs: []string{"finding-1"}},
	}}
	selection := Selection{Selected: []string{"member-c", "member-a", "member-b"}}
	position := func(unit, disposition, rationale string) BallotPosition {
		return BallotPosition{UnitRef: unit, Disposition: disposition, Rationale: rationale}
	}
	amendment := func(ref, statement, rationale string, units ...string) BoundaryAmendment {
		return BoundaryAmendment{AmendmentRef: ref, Statement: statement, Rationale: rationale, MotivatingUnitRefs: units}
	}
	ballots := []Ballot{
		{Role: "member-c", Positions: []BallotPosition{position("unit-000001", "build", "c consensus"), position("unit-000002", "defer", "c defer")}, BoundaryAmendments: []BoundaryAmendment{amendment("amendment-a", "Separate concern", "c separate", "unit-000001")}},
		{Role: "member-a", Positions: []BallotPosition{position("unit-000002", "build", "a build"), position("unit-000001", "build", "a consensus")}, BoundaryAmendments: []BoundaryAmendment{amendment("amendment-z", "Variant beta", "a beta", "unit-000002")}},
		{Role: "member-b", Positions: []BallotPosition{position("unit-000001", "build", "b consensus"), position("unit-000002", "defer", "b defer")}, BoundaryAmendments: []BoundaryAmendment{amendment("amendment-z", "Variant alpha", "b alpha", "unit-000002")}},
	}
	record := FramingRecord{Consensus: map[string]string{"unit-000001": "build"}, Contested: map[string][]string{"unit-000002": {"defer", "build", "defer"}}}
	for _, ballot := range ballots {
		if _, err := ValidateBallot(BallotResponse{Positions: ballot.Positions, BoundaryAmendments: ballot.BoundaryAmendments}, ballot.Role, grouping.Units, 2, 1); err != nil {
			t.Fatalf("fixture ballot %s is not finalized: %v", ballot.Role, err)
		}
	}

	decisions, amendments := FramingPresentationFacts(grouping, selection, ballots, record)
	wantDecisions := []DecisionPoint{{
		UnitRef: "unit-000002", FindingRefs: []string{"finding-2a", "finding-2b"}, ObservedDispositions: []string{"build", "defer"},
		MemberPositions: []MemberPosition{{Role: "member-c", Disposition: "defer", Rationale: "c defer"}, {Role: "member-a", Disposition: "build", Rationale: "a build"}, {Role: "member-b", Disposition: "defer", Rationale: "b defer"}},
	}}
	wantAmendments := []AmendmentPoint{
		{AmendmentRef: "amendment-a", Variants: []AmendmentVariant{{Statement: "Separate concern", MotivatingUnitRefs: []string{"unit-000001"}, Supporters: []AmendmentSupporter{{Role: "member-c", Rationale: "c separate"}}}}, MembersWithoutProposal: []string{"member-a", "member-b"}, DeclineAll: true},
		{AmendmentRef: "amendment-z", Variants: []AmendmentVariant{
			{Statement: "Variant alpha", MotivatingUnitRefs: []string{"unit-000002"}, Supporters: []AmendmentSupporter{{Role: "member-b", Rationale: "b alpha"}}},
			{Statement: "Variant beta", MotivatingUnitRefs: []string{"unit-000002"}, Supporters: []AmendmentSupporter{{Role: "member-a", Rationale: "a beta"}}},
		}, MembersWithoutProposal: []string{"member-c"}, DeclineAll: true},
	}
	if !reflect.DeepEqual(decisions, wantDecisions) || !reflect.DeepEqual(amendments, wantAmendments) {
		t.Fatalf("decisions=%#v\namendments=%#v", decisions, amendments)
	}
	reversed := []Ballot{ballots[2], ballots[1], ballots[0]}
	againDecisions, againAmendments := FramingPresentationFacts(grouping, selection, reversed, record)
	if !reflect.DeepEqual(decisions, againDecisions) || !reflect.DeepEqual(amendments, againAmendments) {
		t.Fatalf("ballot completion order changed presentation facts")
	}
}

func TestPolicyChoiceAndBrief(t *testing.T) {
	candidates := []Candidate{{CandidateRef: "candidate-000001", GroupRef: "g", GeneratorRole: "a", CandidateValue: CandidateValue{ExpectedChanges: []string{"change"}, VerificationExpectations: []string{"verify"}}}, {CandidateRef: "candidate-000002", GroupRef: "g", GeneratorRole: "b", GeneratorOrder: 1}}
	good := map[string]string{}
	for _, k := range rubricCriteria {
		good[k] = "yes"
	}
	good["not_supported_by_source_materials"] = "no"
	bad := map[string]string{}
	for k, v := range good {
		bad[k] = v
	}
	bad["not_supported_by_source_materials"] = "yes"
	policy := Policy{Favorable: map[string]int{"yes": 1, "no": -1, "unclear": 0}, Adverse: map[string]int{"no": 1, "yes": -1, "unclear": 0}, HideUnsupported: true}
	record := Score("g", candidates, []EvaluationSet{{EvaluatorRole: "x", Evaluations: []Evaluation{{CandidateRef: "candidate-000001", Classifications: good, Rationale: "r"}, {CandidateRef: "candidate-000002", Classifications: bad, Rationale: "r"}}}}, policy)
	if len(record.VisibleCandidateRefs) != 1 || record.VisibleCandidateRefs[0] != "candidate-000001" || record.Candidates[1].Visible {
		t.Fatalf("record=%#v", record)
	}
	alt := "authored change"
	raw := OptionChoiceResponse{ResponseSchema: "chorus-review.option-choice-response.v1", Choices: []ChoiceValue{{GroupRef: "g", Origin: "operator_authored", OperatorAuthoredAlternative: &alt, Rationale: "r"}}}
	choices, err := ValidateChoices(raw, []OptionsRecord{{GroupRef: "g"}})
	if err != nil {
		t.Fatal(err)
	}
	frame := DecisionFrameResponse{Objective: "o", FrameGroups: []FrameGroup{{GroupRef: "g", Disposition: "build", Statement: "build", Rationale: "r"}}}
	artifacts := []OptionChoice{{OptionChoiceSchema: "chorus-review.option-choice.v1", AnswerRef: "answer", ChoiceValue: choices[0]}}
	brief := BuildBrief("run", "frame", frame, artifacts, map[string]Candidate{}, nil)
	if len(brief.Elements) != 2 || brief.Elements[1].Statement != alt {
		t.Fatalf("brief=%#v", brief)
	}
	data1, _ := json.Marshal(brief)
	data2, _ := json.Marshal(BuildBrief("run", "frame", frame, artifacts, map[string]Candidate{}, nil))
	if string(data1) != string(data2) {
		t.Fatal("brief is nondeterministic")
	}
}
func TestDynamicFarthestFirstAndNormalizedScoreOrdering(t *testing.T) {
	units := []Unit{{RoleSeverities: map[string]int{"a": 4}}, {RoleSeverities: map[string]int{"b": 1, "c": 4}}}
	selection := Select(units, []string{"c", "b", "a"}, map[string]bool{"a": true, "b": true, "c": true}, nil, 2)
	if selection.Shortfall || len(selection.Selected) != 2 || selection.Selected[0] != "c" || selection.Selected[1] != "a" {
		t.Fatalf("selection=%#v", selection)
	}
	values := func(favorable int) map[string]string {
		m := map[string]string{}
		for _, k := range rubricCriteria {
			m[k] = "unclear"
		}
		m["not_supported_by_source_materials"] = "no"
		if favorable > 0 {
			m["addresses_group_concern"] = "yes"
		}
		return m
	}
	policy := Policy{Favorable: map[string]int{"yes": 1, "no": -1, "unclear": 0}, Adverse: map[string]int{"no": 1, "yes": -1, "unclear": 0}}
	c := []Candidate{{CandidateRef: "candidate-000001", GeneratorOrder: 1}, {CandidateRef: "candidate-000002", GeneratorOrder: 0}}
	record := Score("g", c, []EvaluationSet{{Evaluations: []Evaluation{{CandidateRef: c[0].CandidateRef, Classifications: values(1), Rationale: "r"}, {CandidateRef: c[1].CandidateRef, Classifications: values(0), Rationale: "r"}}}}, policy)
	if record.VisibleCandidateRefs[0] != "candidate-000001" {
		t.Fatalf("score=%#v", record)
	}
}

func TestNMemberCoverageDegradedAndUnavailableOrdering(t *testing.T) {
	classifications := func(unsupported bool) map[string]string {
		values := map[string]string{}
		for _, criterion := range rubricCriteria {
			values[criterion] = "yes"
		}
		values["not_supported_by_source_materials"] = "no"
		if unsupported {
			values["not_supported_by_source_materials"] = "yes"
		}
		return values
	}
	policy := Policy{Favorable: map[string]int{"yes": 1, "no": -1, "unclear": 0}, Adverse: map[string]int{"no": 1, "yes": -1, "unclear": 0}, HideUnsupported: true}
	candidates := []Candidate{
		{CandidateRef: "candidate-000001", GeneratorOrder: 0, CandidateOrder: 0},
		{CandidateRef: "candidate-000002", GeneratorOrder: 1, CandidateOrder: 0},
		{CandidateRef: "candidate-000003", GeneratorOrder: 2, CandidateOrder: 0},
	}
	evaluation := func(ref string, unsupported bool) Evaluation {
		return Evaluation{CandidateRef: ref, Classifications: classifications(unsupported), Rationale: "fixture"}
	}
	t.Run("Ode one of two", func(t *testing.T) {
		record := Score("g", candidates[:1], []EvaluationSet{{EvaluatorRole: "peer", Evaluations: []Evaluation{evaluation(candidates[0].CandidateRef, true)}}}, policy, map[string]int{candidates[0].CandidateRef: 2})
		got := record.Candidates[0]
		if got.ExpectedEvaluators != 2 || got.Candidate.ReceivedEvaluators == nil || *got.Candidate.ReceivedEvaluators != 1 || got.Candidate.CoverageStatus != "degraded" || got.Candidate.RankingStatus != "provisional_degraded" || got.Candidate.Rank == nil || !got.Visible || len(record.VisibleCandidateRefs) != 1 {
			t.Fatalf("2/1 coverage=%#v", record)
		}
	})
	t.Run("four member two of three and received zero", func(t *testing.T) {
		sets := []EvaluationSet{
			{EvaluatorRole: "p1", Evaluations: []Evaluation{evaluation(candidates[0].CandidateRef, false), evaluation(candidates[1].CandidateRef, false)}},
			{EvaluatorRole: "p2", Evaluations: []Evaluation{evaluation(candidates[0].CandidateRef, false), evaluation(candidates[1].CandidateRef, false)}},
		}
		expected := map[string]int{}
		for _, candidate := range candidates {
			expected[candidate.CandidateRef] = 3
		}
		record := Score("g", candidates, sets, policy, expected)
		if *record.Candidates[0].Candidate.ReceivedEvaluators != 2 || record.Candidates[0].ExpectedEvaluators != 3 || record.Candidates[2].Candidate.CandidateRef != "candidate-000003" || *record.Candidates[2].Candidate.ReceivedEvaluators != 0 || record.Candidates[2].Candidate.Rank != nil || len(record.VisibleCandidateRefs) != 3 {
			t.Fatalf("4-member degraded ordering=%#v", record)
		}
	})
	t.Run("zero valid generation order no rank", func(t *testing.T) {
		record := Score("g", candidates, nil, policy, map[string]int{"candidate-000001": 2, "candidate-000002": 2, "candidate-000003": 2})
		for i, result := range record.Candidates {
			if result.Candidate.CandidateRef != candidates[i].CandidateRef || result.Candidate.Rank != nil || result.Candidate.RankingStatus != "evaluation_unavailable" || result.Candidate.ReceivedEvaluators == nil || *result.Candidate.ReceivedEvaluators != 0 || !result.Visible {
				t.Fatalf("zero-valid[%d]=%#v", i, result)
			}
		}
		choice := OptionChoiceResponse{ResponseSchema: "chorus-review.option-choice-response.v1", Choices: []ChoiceValue{{GroupRef: "g", Origin: "listed", SelectedCandidateRefs: []string{record.VisibleCandidateRefs[2]}, Rationale: "Operator choice is unconstrained by unavailable evaluation."}}}
		if _, err := ValidateChoices(choice, []OptionsRecord{record}); err != nil {
			t.Fatalf("zero-valid choice was constrained: %v", err)
		}
	})
}

func TestAssignedThreeDimensionCandidateShape(t *testing.T) {
	dimensions := []Dimension{{DimensionRef: "d1"}, {DimensionRef: "d2"}, {DimensionRef: "d3"}}
	base := CandidateValue{Title: "candidate", ImplementationPathSummary: "path", Tradeoffs: []string{"tradeoff"}, ExpectedChanges: []string{}, VerificationExpectations: []string{}, ResidualRisks: []string{}, SourceRefs: []string{"plan"}}
	focused, integrated := base, base
	focused.Emphasis, focused.StressDimensionRefs = SlotFocused, []string{"d2"}
	integrated.Emphasis, integrated.StressDimensionRefs = "integrated", []string{"d1", "d2", "d3"}
	policy, _, _, _ := catalog.SemanticPolicyForContext(catalog.ContextOptionCandidatesAssigned)
	got, err := ValidateAssignedCandidates(CandidateResponse{Candidates: []CandidateValue{focused, integrated}}, "g", "r", 1, dimensions, "d2", map[string]bool{"plan": true}, policy)
	if err != nil || len(got) != 2 {
		t.Fatalf("assigned candidates=%#v err=%v", got, err)
	}
	integrated.StressDimensionRefs = []string{"d2"}
	if got, err = ValidateAssignedCandidates(CandidateResponse{Candidates: []CandidateValue{focused, integrated}}, "g", "r", 1, dimensions, "d2", map[string]bool{"plan": true}, policy); err == nil || got != nil {
		t.Fatalf("invalid integrated candidate admitted: %#v %v", got, err)
	}
}

func TestImplementationBriefUsesFourOrderedLeafBlocks(t *testing.T) {
	frame := DecisionFrameResponse{Objective: "o", FrameGroups: []FrameGroup{{GroupRef: "g1", Disposition: "build", Statement: "one"}, {GroupRef: "g2", Disposition: "build", Statement: "two"}}, Constraints: []Constraint{{ConstraintRef: "c", Statement: "constraint"}}}
	choices := []OptionChoice{{OptionChoiceRef: "o1", ChoiceValue: ChoiceValue{GroupRef: "g1", Origin: "listed", SelectedCandidateRefs: []string{"a"}}}, {OptionChoiceRef: "o2", ChoiceValue: ChoiceValue{GroupRef: "g2", Origin: "listed", SelectedCandidateRefs: []string{"b"}}}}
	candidates := map[string]Candidate{
		"a": {CandidateValue: CandidateValue{ExpectedChanges: []string{"ca"}, VerificationExpectations: []string{"va"}}},
		"b": {CandidateValue: CandidateValue{ExpectedChanges: []string{"cb"}, VerificationExpectations: []string{"vb"}}},
	}
	brief := BuildBrief("run", "frame", frame, choices, candidates, nil)
	want := []string{"frame_disposition", "frame_disposition", "change", "change", "constraint", "verification", "verification"}
	for i, kind := range want {
		if brief.Elements[i].Kind != kind {
			t.Fatalf("elements=%#v", brief.Elements)
		}
	}
}

func TestImplicitCandidateDimensionsAreAtomicAndClosed(t *testing.T) {
	base := CandidateResponse{
		StressDimensions: []Dimension{{DimensionRef: "dimension-1", GroupRef: ImplicitGroupRef, Kind: "shared_frame", Statement: "Shared concern.", EvidenceRefs: []string{"finding-1"}}},
		Candidates:       []CandidateValue{{Title: "Focused", ImplementationPathSummary: "Implement.", StressDimensionRefs: []string{"dimension-1"}, Emphasis: SlotFocused, Tradeoffs: []string{"Tradeoff."}, ExpectedChanges: []string{"Change."}, VerificationExpectations: []string{"Verify."}, ResidualRisks: []string{}, SourceRefs: []string{"plan"}}},
	}
	policy, _, _, _ := catalog.SemanticPolicyForContext(catalog.ContextOptionCandidatesImplicit)
	validate := func(response CandidateResponse) ([]Candidate, error) {
		return ValidateImplicitCandidates(response, ImplicitGroupRef, "generalist", 0, map[string]bool{"finding-1": true}, map[string]bool{"plan": true}, policy)
	}
	if candidates, err := validate(base); err != nil || len(candidates) != 1 || candidates[0].Emphasis != SlotFocused {
		t.Fatalf("positive candidates=%#v err=%v", candidates, err)
	}
	cases := map[string]func(*CandidateResponse){
		"duplicate dimension": func(r *CandidateResponse) { r.StressDimensions = append(r.StressDimensions, r.StressDimensions[0]) },
		"foreign group":       func(r *CandidateResponse) { r.StressDimensions[0].GroupRef = "frame-group-foreign" },
		"unknown evidence":    func(r *CandidateResponse) { r.StressDimensions[0].EvidenceRefs = []string{"finding-unknown"} },
		"unresolved ref":      func(r *CandidateResponse) { r.Candidates[0].StressDimensionRefs = []string{"dimension-unknown"} },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			response := base
			response.StressDimensions = append([]Dimension{}, base.StressDimensions...)
			response.Candidates = append([]CandidateValue{}, base.Candidates...)
			mutate(&response)
			if candidates, err := validate(response); err == nil || candidates != nil {
				t.Fatalf("atomic rejection candidates=%#v err=%v", candidates, err)
			}
		})
	}
}

func TestCandidateSemanticPoliciesOwnFiniteContextRules(t *testing.T) {
	base := CandidateValue{Title: "candidate", ImplementationPathSummary: "path", StressDimensionRefs: []string{"d"}, Emphasis: "arbitrary emphasis", Tradeoffs: []string{"tradeoff"}, ExpectedChanges: []string{}, VerificationExpectations: []string{}, ResidualRisks: []string{}, SourceRefs: []string{"plan"}}
	general, _, _, _ := catalog.SemanticPolicyForContext(catalog.ContextOptionCandidatesGeneral)
	if got, err := ValidateCandidates(CandidateResponse{Candidates: []CandidateValue{base}}, "g", "r", 0, []Dimension{{DimensionRef: "d"}}, map[string]bool{"plan": true}, general); err != nil || len(got) != 1 {
		t.Fatalf("general emphasis rejected: %#v %v", got, err)
	}
	three := CandidateResponse{Candidates: []CandidateValue{base, base, base}}
	if got, err := ValidateCandidates(three, "g", "r", 0, []Dimension{{DimensionRef: "d"}}, map[string]bool{"plan": true}, general); err == nil || got != nil {
		t.Fatalf("general policy admitted three candidates: %#v %v", got, err)
	}
	implicit, _, _, _ := catalog.SemanticPolicyForContext(catalog.ContextOptionCandidatesImplicit)
	response := CandidateResponse{StressDimensions: []Dimension{{DimensionRef: "d", GroupRef: ImplicitGroupRef, Kind: "shared_frame", Statement: "dimension", EvidenceRefs: []string{"finding"}}}, Candidates: []CandidateValue{base}}
	if got, err := ValidateImplicitCandidates(response, ImplicitGroupRef, "r", 0, map[string]bool{"finding": true}, map[string]bool{"plan": true}, implicit); err == nil || got != nil {
		t.Fatalf("implicit policy admitted arbitrary emphasis: %#v %v", got, err)
	}
	response.Candidates[0].Emphasis = SlotOpen
	if got, err := ValidateImplicitCandidates(response, ImplicitGroupRef, "r", 0, map[string]bool{"finding": true}, map[string]bool{"plan": true}, implicit); err != nil || len(got) != 1 {
		t.Fatalf("implicit open rejected: %#v %v", got, err)
	}
	if got, err := ValidateCandidates(CandidateResponse{}, "g", "r", 0, nil, nil, implicit); err == nil || got != nil {
		t.Fatalf("wrong-context policy admitted by general validator: %#v %v", got, err)
	}
}

func TestGeneratedOptionsFactsHaveNoEvaluationOrScoreValues(t *testing.T) {
	candidates := []Candidate{{CandidateRef: "candidate-000001", GroupRef: ImplicitGroupRef, CandidateValue: CandidateValue{Title: "one"}}, {CandidateRef: "candidate-000002", GroupRef: ImplicitGroupRef, CandidateValue: CandidateValue{Title: "two"}}}
	record := GeneratedOptionsRecord(ImplicitGroupRef, candidates)
	if len(record.Candidates) != 0 || len(record.VisibleCandidateRefs) != 2 {
		t.Fatalf("generated record=%#v", record)
	}
	byRef := map[string]Candidate{}
	for _, candidate := range candidates {
		byRef[candidate.CandidateRef] = candidate
	}
	encoded, err := json.Marshal(GeneratedOptionsFacts([]OptionsRecord{record}, byRef))
	if err != nil || string(encoded) != `[{"group_ref":"frame-group-000001","candidates":[{"candidate_ref":"candidate-000001","group_ref":"frame-group-000001","generator_role":"","generator_order":0,"candidate_order":0,"title":"one","implementation_path_summary":"","stress_dimension_refs":null,"emphasis":"","tradeoffs":null,"expected_changes":null,"verification_expectations":null,"residual_risks":null,"source_refs":null},{"candidate_ref":"candidate-000002","group_ref":"frame-group-000001","generator_role":"","generator_order":0,"candidate_order":0,"title":"two","implementation_path_summary":"","stress_dimension_refs":null,"emphasis":"","tradeoffs":null,"expected_changes":null,"verification_expectations":null,"residual_risks":null,"source_refs":null}],"visible_candidate_refs":["candidate-000001","candidate-000002"]}]` {
		t.Fatalf("generated facts=%s err=%v", encoded, err)
	}
	for _, forbidden := range []string{"score", "evaluator", "rank"} {
		if strings.Contains(string(encoded), forbidden) {
			t.Fatalf("generated facts expose %q: %s", forbidden, encoded)
		}
	}
}

func TestImplicitAndFramedBriefProvenance(t *testing.T) {
	frame := DecisionFrameResponse{Objective: "framed", FrameGroups: []FrameGroup{{GroupRef: "g", Disposition: "defer", Statement: "defer"}}}
	framed := BuildBrief("run", "frame-ref", frame, nil, nil, nil)
	if framed.DecisionFrameRef == nil || *framed.DecisionFrameRef != "frame-ref" || framed.FrameOrigin != "" {
		t.Fatalf("framed provenance=%#v", framed)
	}
	implicit := BuildImplicitBrief("run", FrameGroup{GroupRef: ImplicitGroupRef, Origin: ImplicitFrameOrigin, Statement: "implicit"}, []OptionChoice{{ChoiceValue: ChoiceValue{GroupRef: ImplicitGroupRef, Origin: "operator_authored", OperatorAuthoredAlternative: stringPointer("change")}}}, nil, nil)
	if implicit.DecisionFrameRef != nil || implicit.FrameOrigin != ImplicitFrameOrigin {
		t.Fatalf("implicit provenance=%#v", implicit)
	}
}

func stringPointer(value string) *string { return &value }

func TestFrameCoverageAndEvaluationCoverage(t *testing.T) {
	findings := []normalize.Finding{{StableFindingRef: "f1"}, {StableFindingRef: "f2"}}
	frame := DecisionFrameResponse{ResponseSchema: "chorus-review.decision-frame-response.v1", Objective: "o", FrameGroups: []FrameGroup{{GroupRef: "g", Disposition: "build", FindingRefs: []string{"f1", "f2"}, Statement: "s", Rationale: "r"}}}
	if _, err := ValidateFrame(frame, findings, nil); err != nil {
		t.Fatal(err)
	}
	frame.FrameGroups[0].FindingRefs = []string{"f1"}
	if _, err := ValidateFrame(frame, findings, nil); err == nil {
		t.Fatal("partial frame accepted")
	}
	candidate := Candidate{CandidateRef: "candidate-000001"}
	values := map[string]string{}
	for _, k := range rubricCriteria {
		values[k] = "yes"
	}
	if _, err := ValidateEvaluations(EvaluationResponse{Evaluations: []Evaluation{{CandidateRef: candidate.CandidateRef, Classifications: values, Rationale: "r"}}}, []Candidate{candidate}); err != nil {
		t.Fatal(err)
	}
	candidateValue := CandidateValue{Title: "t", ImplementationPathSummary: "p", StressDimensionRefs: []string{"d", "d"}, Emphasis: "e", Tradeoffs: []string{"t"}}
	generalPolicy, _, _, _ := catalog.SemanticPolicyForContext(catalog.ContextOptionCandidatesGeneral)
	if _, err := ValidateCandidates(CandidateResponse{Candidates: []CandidateValue{candidateValue}}, "g", "r", 0, []Dimension{{DimensionRef: "d"}}, map[string]bool{}, generalPolicy); err == nil {
		t.Fatal("duplicate dimensions accepted")
	}
	choice := OptionChoiceResponse{ResponseSchema: "chorus-review.option-choice-response.v1", Choices: []ChoiceValue{{GroupRef: "g", Origin: "combined", SelectedCandidateRefs: []string{"candidate-000001", "candidate-000001"}, Rationale: "r"}}}
	if _, err := ValidateChoices(choice, []OptionsRecord{{GroupRef: "g", VisibleCandidateRefs: []string{"candidate-000001"}}}); err == nil {
		t.Fatal("duplicate choice refs accepted")
	}
}
