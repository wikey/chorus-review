package deliberate

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/normalize"
	"io"
	"sort"
	"strings"
)

type GroupingResponse struct {
	Units []GroupingUnitResponse `json:"units"`
}
type GroupingUnitResponse struct {
	FindingAliases   []string `json:"finding_aliases"`
	CanonicalConcern string   `json:"canonical_concern"`
	GroupingBasis    string   `json:"grouping_basis"`
}
type Unit struct {
	UnitRef          string         `json:"unit_ref"`
	FindingRefs      []string       `json:"finding_refs"`
	FindingType      string         `json:"finding_type"`
	CanonicalConcern string         `json:"canonical_concern"`
	GroupingBasis    string         `json:"grouping_basis"`
	RoleSeverities   map[string]int `json:"role_severities"`
}
type Grouping struct {
	GroupingSchema string `json:"grouping_schema"`
	Units          []Unit `json:"units"`
}
type Vector struct {
	ExclusiveCritical     int `json:"exclusive_critical"`
	ExclusiveHigh         int `json:"exclusive_high"`
	ExclusiveMedium       int `json:"exclusive_medium"`
	ExclusiveLow          int `json:"exclusive_low"`
	ExclusiveSeverityless int `json:"exclusive_severityless"`
	Gap3                  int `json:"shared_gap_3"`
	Gap2                  int `json:"shared_gap_2"`
	Gap1                  int `json:"shared_gap_1"`
	Agreement             int `json:"observed_agreement"`
}
type Pair struct {
	Left   string `json:"left"`
	Right  string `json:"right"`
	Vector Vector `json:"vector"`
}
type SelectionStep struct {
	SelectedBefore []string `json:"selected_before"`
	Chosen         string   `json:"chosen"`
	Nearest        Vector   `json:"nearest"`
	Aggregate      Vector   `json:"aggregate"`
	Reason         string   `json:"reason"`
}
type Selection struct {
	SelectionSchema string          `json:"selection_schema"`
	Eligible        []string        `json:"eligible"`
	Excluded        []string        `json:"excluded"`
	Pairs           []Pair          `json:"pairs"`
	Selected        []string        `json:"selected"`
	Steps           []SelectionStep `json:"steps"`
	Shortfall       bool            `json:"shortfall"`
}
type BallotResponse struct {
	Positions          []BallotPosition    `json:"positions"`
	BoundaryAmendments []BoundaryAmendment `json:"boundary_amendments"`
}
type BallotPosition struct {
	UnitRef     string `json:"unit_ref"`
	Disposition string `json:"disposition"`
	Rationale   string `json:"rationale"`
	MajorEffort bool   `json:"major_effort"`
}
type BoundaryAmendment struct {
	AmendmentRef       string   `json:"amendment_ref"`
	Statement          string   `json:"statement"`
	Rationale          string   `json:"rationale"`
	MotivatingUnitRefs []string `json:"motivating_unit_refs"`
}
type Ballot struct {
	Role               string              `json:"role"`
	Positions          []BallotPosition    `json:"positions"`
	BoundaryAmendments []BoundaryAmendment `json:"boundary_amendments"`
}
type FramingRecord struct {
	FramingRecordSchema string              `json:"framing_record_schema"`
	GroupingRef         string              `json:"grouping_ref"`
	SelectionRef        string              `json:"selection_ref"`
	Ballots             []string            `json:"ballot_refs"`
	Consensus           map[string]string   `json:"consensus"`
	Contested           map[string][]string `json:"contested"`
}

// DecisionPoint and AmendmentPoint are deterministic presentation evidence
// for the one authoritative Decision Frame interaction. They do not constrain
// or answer the existing DecisionFrameResponse contract.
type DecisionPoint struct {
	UnitRef              string           `json:"unit_ref"`
	FindingRefs          []string         `json:"finding_refs"`
	ObservedDispositions []string         `json:"observed_dispositions"`
	MemberPositions      []MemberPosition `json:"member_positions"`
}
type MemberPosition struct {
	Role        string `json:"role"`
	Disposition string `json:"disposition"`
	Rationale   string `json:"rationale"`
}
type AmendmentPoint struct {
	AmendmentRef           string             `json:"amendment_ref"`
	Variants               []AmendmentVariant `json:"variants"`
	MembersWithoutProposal []string           `json:"members_without_proposal"`
	DeclineAll             bool               `json:"decline_all"`
}
type AmendmentVariant struct {
	Statement          string               `json:"statement"`
	MotivatingUnitRefs []string             `json:"motivating_unit_refs"`
	Supporters         []AmendmentSupporter `json:"supporters"`
}
type AmendmentSupporter struct {
	Role      string `json:"role"`
	Rationale string `json:"rationale"`
}
type DecisionFrameResponse struct {
	ResponseSchema    string             `json:"response_schema" yaml:"response_schema"`
	Objective         string             `json:"objective" yaml:"objective"`
	FrameGroups       []FrameGroup       `json:"frame_groups" yaml:"frame_groups"`
	Constraints       []Constraint       `json:"constraints" yaml:"constraints"`
	BoundaryDecisions []BoundaryDecision `json:"boundary_decisions" yaml:"boundary_decisions"`
}
type FrameGroup struct {
	GroupRef    string   `json:"group_ref" yaml:"group_ref"`
	Origin      string   `json:"origin,omitempty" yaml:"origin,omitempty"`
	Disposition string   `json:"disposition" yaml:"disposition"`
	FindingRefs []string `json:"finding_refs" yaml:"finding_refs"`
	Statement   string   `json:"statement" yaml:"statement"`
	Rationale   string   `json:"rationale" yaml:"rationale"`
}
type Constraint struct {
	ConstraintRef      string   `json:"constraint_ref" yaml:"constraint_ref"`
	Statement          string   `json:"statement" yaml:"statement"`
	AppliesToGroupRefs []string `json:"applies_to_group_refs" yaml:"applies_to_group_refs"`
}
type BoundaryDecision struct {
	BoundaryRef   string   `json:"boundary_ref" yaml:"boundary_ref"`
	AmendmentRefs []string `json:"amendment_refs" yaml:"amendment_refs"`
	Decision      string   `json:"decision" yaml:"decision"`
	Statement     string   `json:"statement" yaml:"statement"`
	Rationale     string   `json:"rationale" yaml:"rationale"`
}
type DecisionFrame struct {
	DecisionFrameSchema string `json:"decision_frame_schema"`
	AnswerRef           string `json:"answer_ref"`
	FramingRecordRef    string `json:"framing_record_ref"`
	DecisionFrameResponse
}
type Dimension struct {
	DimensionRef string   `json:"dimension_ref"`
	GroupRef     string   `json:"group_ref"`
	Kind         string   `json:"kind"`
	Statement    string   `json:"statement"`
	EvidenceRefs []string `json:"evidence_refs"`
}
type DimensionBrief struct {
	DimensionBriefSchema string      `json:"dimension_brief_schema"`
	GroupRef             string      `json:"group_ref"`
	Dimensions           []Dimension `json:"dimensions"`
}
type CandidateResponse struct {
	Candidates       []CandidateValue `json:"candidates"`
	StressDimensions []Dimension      `json:"stress_dimensions,omitempty"`
}
type CandidateValue struct {
	Title                     string   `json:"title"`
	ImplementationPathSummary string   `json:"implementation_path_summary"`
	StressDimensionRefs       []string `json:"stress_dimension_refs"`
	Emphasis                  string   `json:"emphasis"`
	Tradeoffs                 []string `json:"tradeoffs"`
	ExpectedChanges           []string `json:"expected_changes"`
	VerificationExpectations  []string `json:"verification_expectations"`
	ResidualRisks             []string `json:"residual_risks"`
	SourceRefs                []string `json:"source_refs"`
}
type Candidate struct {
	CandidateRef       string `json:"candidate_ref"`
	GroupRef           string `json:"group_ref"`
	GeneratorRole      string `json:"generator_role"`
	GeneratorOrder     int    `json:"generator_order"`
	CandidateOrder     int    `json:"candidate_order"`
	ReceivedEvaluators *int   `json:"received_evaluators,omitempty"`
	CoverageStatus     string `json:"coverage_status,omitempty"`
	RankingStatus      string `json:"ranking_status,omitempty"`
	Rank               *int   `json:"rank,omitempty"`
	CandidateValue
}
type EvaluationResponse struct {
	Evaluations []Evaluation `json:"evaluations"`
}
type Evaluation struct {
	CandidateRef    string            `json:"candidate_ref"`
	Classifications map[string]string `json:"classifications"`
	Rationale       string            `json:"rationale"`
}
type EvaluationSet struct {
	EvaluatorRole string       `json:"evaluator_role"`
	Evaluations   []Evaluation `json:"evaluations"`
}
type Policy struct {
	PolicySchema    string         `json:"policy_schema" yaml:"policy_schema"`
	Favorable       map[string]int `json:"favorable" yaml:"favorable"`
	Adverse         map[string]int `json:"adverse" yaml:"adverse"`
	HideUnsupported bool           `json:"hide_unsupported_yes" yaml:"hide_unsupported_yes"`
}
type CandidateResult struct {
	Candidate          Candidate `json:"candidate"`
	ScoreNumerator     int       `json:"score_numerator"`
	ScoreDenominator   int       `json:"score_denominator"`
	ExpectedEvaluators int       `json:"expected_evaluators"`
	Visible            bool      `json:"visible"`
	HiddenReasons      []string  `json:"hidden_reasons"`
	Attention          []string  `json:"attention"`
}
type MemberFailure struct {
	Role   string `json:"role"`
	Phase  string `json:"phase"`
	Status string `json:"status"`
}
type OptionsRecord struct {
	OptionsRecordSchema  string            `json:"options_record_schema"`
	GroupRef             string            `json:"group_ref"`
	Candidates           []CandidateResult `json:"candidates"`
	VisibleCandidateRefs []string          `json:"visible_candidate_refs"`
	MemberFailures       []MemberFailure   `json:"member_failures"`
}
type OptionChoiceResponse struct {
	ResponseSchema string        `json:"response_schema" yaml:"response_schema"`
	Choices        []ChoiceValue `json:"choices" yaml:"choices"`
}
type ChoiceValue struct {
	GroupRef                    string   `json:"group_ref" yaml:"group_ref"`
	Origin                      string   `json:"origin" yaml:"origin"`
	SelectedCandidateRefs       []string `json:"selected_candidate_refs" yaml:"selected_candidate_refs"`
	OperatorAuthoredAlternative *string  `json:"operator_authored_alternative" yaml:"operator_authored_alternative"`
	Rationale                   string   `json:"rationale" yaml:"rationale"`
}
type OptionChoice struct {
	OptionChoiceSchema string `json:"option_choice_schema"`
	OptionChoiceRef    string `json:"option_choice_ref"`
	AnswerRef          string `json:"answer_ref"`
	ChoiceValue
}
type OriginRef struct {
	Kind string `json:"kind"`
	Ref  string `json:"ref"`
}
type BriefElement struct {
	ElementRef       string      `json:"element_ref"`
	Kind             string      `json:"kind"`
	ExpectedHandling string      `json:"expected_handling"`
	Statement        string      `json:"statement"`
	OriginRefs       []OriginRef `json:"origin_refs"`
	ExpectedEvidence []string    `json:"expected_evidence"`
}
type ImplementationBrief struct {
	ImplementationBriefSchema string         `json:"implementation_brief_schema"`
	ImplementationBriefRef    string         `json:"implementation_brief_ref"`
	RunID                     string         `json:"run_id"`
	Objective                 string         `json:"objective"`
	DecisionFrameRef          *string        `json:"decision_frame_ref"`
	FrameOrigin               string         `json:"frame_origin,omitempty"`
	OptionChoiceRefs          []string       `json:"option_choice_refs"`
	Elements                  []BriefElement `json:"elements"`
	ContextRefs               []string       `json:"context_refs"`
}

// Constants for the implicit Options path taken when a profile omits
// Framing. The implicit group identity, its provenance marker, and the
// user-facing skipped-stage note are fixed by the M2-A contract.
const (
	ImplicitGroupRef       = "frame-group-000001"
	ImplicitFrameOrigin    = "implicit_no_framing"
	StageSkippedNote       = "Stage skipped by profile configuration."
	ImplicitGroupStatement = "All normalized review findings form one implicit options group."
	// Candidate slot values packaged by the self-declared generation
	// variant (FR-007): every candidate carries one of these as its
	// emphasis. The 3-focused+1-open cardinality itself is packaged
	// prompt/fixture behavior, not a runtime rule.
	SlotFocused = "focused"
	SlotOpen    = "open"
)

var rubricCriteria = []string{"not_supported_by_source_materials", "addresses_group_concern", "plan_specific_implementation_path", "respects_operator_alignment", "verification_can_prove_closure", "residual_risk_is_post_resolution", "materially_distinct_from_peer_options"}

// RubricCriteria returns the one ordered rubric shared by request construction,
// response validation, and scoring.
func RubricCriteria() []string { return append([]string{}, rubricCriteria...) }

func Decode[T any](data []byte) (T, error) {
	var out T
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&out); err != nil {
		return out, err
	}
	var extra any
	if err := d.Decode(&extra); !errors.Is(err, io.EOF) {
		return out, errors.New("multiple JSON values")
	}
	return out, nil
}
func Group(findings normalize.Result, response GroupingResponse) (Grouping, error) {
	aliases := map[string]int{}
	for i := range findings.Findings {
		aliases[fmt.Sprintf("F-%06d", i+1)] = i
	}
	seen := map[string]bool{}
	out := Grouping{GroupingSchema: "chorus-review.grouping.v1", Units: []Unit{}}
	for i, raw := range response.Units {
		if blank(raw.CanonicalConcern) || blank(raw.GroupingBasis) || len(raw.FindingAliases) == 0 {
			return out, errors.New("invalid grouping unit")
		}
		u := Unit{UnitRef: fmt.Sprintf("unit-%06d", i+1), CanonicalConcern: raw.CanonicalConcern, GroupingBasis: raw.GroupingBasis, RoleSeverities: map[string]int{}}
		for _, alias := range raw.FindingAliases {
			index, ok := aliases[alias]
			if !ok || seen[alias] {
				return out, errors.New("grouping aliases must be known and unique")
			}
			seen[alias] = true
			f := findings.Findings[index]
			kind, _ := f.CanonicalizedFields["finding_type"].(string)
			if u.FindingType != "" && u.FindingType != kind {
				return out, errors.New("grouping unit mixes finding types")
			}
			u.FindingType = kind
			u.FindingRefs = append(u.FindingRefs, f.StableFindingRef)
			sev := severity(f.CanonicalizedFields["severity"])
			for _, p := range append(append([]normalize.Position{}, f.SourcePositions...), f.DuplicatePositions...) {
				if old, ok := u.RoleSeverities[p.Role]; !ok || sev > old {
					u.RoleSeverities[p.Role] = sev
				}
			}
		}
		out.Units = append(out.Units, u)
	}
	if len(seen) != len(aliases) {
		return out, errors.New("grouping does not cover every finding")
	}
	return out, nil
}
func severity(v any) int {
	switch v {
	case "critical":
		return 4
	case "high":
		return 3
	case "medium":
		return 2
	case "low":
		return 1
	}
	return 0
}
func vector(a, b string, units []Unit) Vector {
	var v Vector
	for _, u := range units {
		sa, oka := u.RoleSeverities[a]
		sb, okb := u.RoleSeverities[b]
		if oka != okb {
			s := sa
			if okb {
				s = sb
			}
			switch s {
			case 4:
				v.ExclusiveCritical++
			case 3:
				v.ExclusiveHigh++
			case 2:
				v.ExclusiveMedium++
			case 1:
				v.ExclusiveLow++
			default:
				v.ExclusiveSeverityless++
			}
			continue
		}
		if !oka {
			continue
		}
		gap := sa - sb
		if gap < 0 {
			gap = -gap
		}
		switch gap {
		case 3:
			v.Gap3++
		case 2:
			v.Gap2++
		case 1:
			v.Gap1++
		default:
			v.Agreement++
		}
	}
	return v
}
func vals(v Vector) []int {
	return []int{v.ExclusiveCritical, v.ExclusiveHigh, v.ExclusiveMedium, v.ExclusiveLow, v.ExclusiveSeverityless, v.Gap3, v.Gap2, v.Gap1, v.Agreement}
}
func compare(a, b Vector) int {
	av, bv := vals(a), vals(b)
	for i := 0; i < 9; i++ {
		if av[i] == bv[i] {
			continue
		}
		if i == 8 {
			if av[i] < bv[i] {
				return 1
			}
			return -1
		}
		if av[i] > bv[i] {
			return 1
		}
		return -1
	}
	return 0
}
func add(a, b Vector) Vector {
	av, bv := vals(a), vals(b)
	return Vector{av[0] + bv[0], av[1] + bv[1], av[2] + bv[2], av[3] + bv[3], av[4] + bv[4], av[5] + bv[5], av[6] + bv[6], av[7] + bv[7], av[8] + bv[8]}
}

// Select includes required eligible roles, then applies deterministic pairwise
// farthest-first selection without granting the selected members authority.
func Select(units []Unit, roster []string, eligible map[string]bool, required []string, size int) Selection {
	out := Selection{SelectionSchema: "chorus-review.framing-selection.v1", Eligible: []string{}, Excluded: []string{}, Pairs: []Pair{}, Selected: []string{}, Steps: []SelectionStep{}}
	for _, r := range roster {
		if eligible[r] {
			out.Eligible = append(out.Eligible, r)
		} else {
			out.Excluded = append(out.Excluded, r)
		}
	}
	pairs := map[string]Vector{}
	aggregate := map[string]Vector{}
	for i := 0; i < len(out.Eligible); i++ {
		for j := i + 1; j < len(out.Eligible); j++ {
			a, b := out.Eligible[i], out.Eligible[j]
			v := vector(a, b, units)
			out.Pairs = append(out.Pairs, Pair{a, b, v})
			pairs[a+"\x00"+b] = v
			pairs[b+"\x00"+a] = v
			aggregate[a] = add(aggregate[a], v)
			aggregate[b] = add(aggregate[b], v)
		}
	}
	choose := func(candidates []string, seeded bool) string {
		best := ""
		var nearest, agg Vector
		for _, c := range candidates {
			if contains(out.Selected, c) {
				continue
			}
			n := aggregate[c]
			if seeded {
				first := true
				for _, s := range out.Selected {
					v := pairs[c+"\x00"+s]
					if first || compare(v, n) < 0 {
						n = v
						first = false
					}
				}
			}
			if best == "" || compare(n, nearest) > 0 || compare(n, nearest) == 0 && (compare(aggregate[c], agg) > 0 || compare(aggregate[c], agg) == 0 && c < best) {
				best, nearest, agg = c, n, aggregate[c]
			}
		}
		if best != "" {
			before := append([]string{}, out.Selected...)
			out.Selected = append(out.Selected, best)
			reason := "farthest_first"
			if len(before) == 0 {
				reason = "aggregate_seed"
			}
			out.Steps = append(out.Steps, SelectionStep{before, best, nearest, agg, reason})
		}
		return best
	}
	for _, r := range required {
		if eligible[r] && !contains(out.Selected, r) {
			before := append([]string{}, out.Selected...)
			out.Selected = append(out.Selected, r)
			out.Steps = append(out.Steps, SelectionStep{before, r, Vector{}, aggregate[r], "required"})
		}
	}
	if len(out.Selected) == 0 {
		choose(out.Eligible, false)
	}
	for len(out.Selected) < size && len(out.Selected) < len(out.Eligible) {
		choose(out.Eligible, true)
	}
	out.Shortfall = len(out.Selected) != size
	order := map[string]int{}
	for i, r := range roster {
		order[r] = i
	}
	sort.SliceStable(out.Selected, func(i, j int) bool { return order[out.Selected[i]] < order[out.Selected[j]] })
	return out
}
func blank(v string) bool { return strings.TrimSpace(v) == "" }
func distinct(v []string) bool {
	seen := map[string]bool{}
	for _, x := range v {
		if blank(x) || seen[x] {
			return false
		}
		seen[x] = true
	}
	return true
}
func nonblank(v []string) bool {
	for _, x := range v {
		if blank(x) {
			return false
		}
	}
	return true
}
func contains(v []string, w string) bool {
	for _, x := range v {
		if x == w {
			return true
		}
	}
	return false
}
func ValidateBallot(raw BallotResponse, role string, units []Unit, maxEffort, maxAmend int) (Ballot, error) {
	out := Ballot{Role: role, Positions: raw.Positions, BoundaryAmendments: raw.BoundaryAmendments}
	if len(raw.Positions) != len(units) || len(raw.BoundaryAmendments) > maxAmend {
		return out, errors.New("ballot coverage or amendment limit")
	}
	seen := map[string]bool{}
	effort := 0
	for _, p := range raw.Positions {
		if seen[p.UnitRef] || !unitExists(units, p.UnitRef) || blank(p.Rationale) || (p.Disposition != "build" && p.Disposition != "defer" && p.Disposition != "reject") {
			return out, errors.New("invalid ballot position")
		}
		seen[p.UnitRef] = true
		if p.MajorEffort {
			effort++
		}
	}
	if effort > maxEffort {
		return out, errors.New("major effort limit")
	}
	am := map[string]bool{}
	for _, a := range raw.BoundaryAmendments {
		if blank(a.AmendmentRef) || am[a.AmendmentRef] || blank(a.Statement) || blank(a.Rationale) || len(a.MotivatingUnitRefs) == 0 {
			return out, errors.New("invalid amendment")
		}
		am[a.AmendmentRef] = true
		if !distinct(a.MotivatingUnitRefs) {
			return out, errors.New("duplicate amendment unit")
		}
		for _, u := range a.MotivatingUnitRefs {
			if !unitExists(units, u) {
				return out, errors.New("unknown amendment unit")
			}
		}
	}
	return out, nil
}
func unitExists(u []Unit, r string) bool {
	for _, x := range u {
		if x.UnitRef == r {
			return true
		}
	}
	return false
}

// FramingPresentationFacts projects finalized framing evidence into stable,
// closed operator-facing points. Member and variant order never depends on
// concurrent ballot completion order.
func FramingPresentationFacts(grouping Grouping, selection Selection, ballots []Ballot, record FramingRecord) ([]DecisionPoint, []AmendmentPoint) {
	units := map[string]Unit{}
	for _, unit := range grouping.Units {
		units[unit.UnitRef] = unit
	}
	byRole := map[string]Ballot{}
	for _, ballot := range ballots {
		byRole[ballot.Role] = ballot
	}
	roles := append([]string{}, selection.Selected...)

	unitRefs := make([]string, 0, len(record.Contested))
	for unitRef := range record.Contested {
		unitRefs = append(unitRefs, unitRef)
	}
	sort.Strings(unitRefs)
	decisionPoints := make([]DecisionPoint, 0, len(unitRefs))
	for _, unitRef := range unitRefs {
		point := DecisionPoint{UnitRef: unitRef, FindingRefs: append([]string{}, units[unitRef].FindingRefs...), ObservedDispositions: []string{}, MemberPositions: []MemberPosition{}}
		sort.Strings(point.FindingRefs)
		observed := map[string]bool{}
		for _, role := range roles {
			for _, position := range byRole[role].Positions {
				if position.UnitRef == unitRef {
					observed[position.Disposition] = true
					point.MemberPositions = append(point.MemberPositions, MemberPosition{Role: role, Disposition: position.Disposition, Rationale: position.Rationale})
					break
				}
			}
		}
		for _, disposition := range []string{"build", "defer", "reject"} {
			if observed[disposition] {
				point.ObservedDispositions = append(point.ObservedDispositions, disposition)
			}
		}
		decisionPoints = append(decisionPoints, point)
	}

	type proposal struct {
		role      string
		amendment BoundaryAmendment
	}
	proposals := map[string][]proposal{}
	for _, role := range roles {
		for _, amendment := range byRole[role].BoundaryAmendments {
			proposals[amendment.AmendmentRef] = append(proposals[amendment.AmendmentRef], proposal{role, amendment})
		}
	}
	amendmentRefs := make([]string, 0, len(proposals))
	for amendmentRef := range proposals {
		amendmentRefs = append(amendmentRefs, amendmentRef)
	}
	sort.Strings(amendmentRefs)
	amendmentPoints := make([]AmendmentPoint, 0, len(amendmentRefs))
	for _, amendmentRef := range amendmentRefs {
		point := AmendmentPoint{AmendmentRef: amendmentRef, Variants: []AmendmentVariant{}, MembersWithoutProposal: []string{}, DeclineAll: true}
		proposedBy := map[string]bool{}
		variants := map[string]*AmendmentVariant{}
		for _, proposal := range proposals[amendmentRef] {
			proposedBy[proposal.role] = true
			unitRefs := append([]string{}, proposal.amendment.MotivatingUnitRefs...)
			sort.Strings(unitRefs)
			keyBytes, _ := json.Marshal([]any{proposal.amendment.Statement, unitRefs})
			key := string(keyBytes)
			variant := variants[key]
			if variant == nil {
				variant = &AmendmentVariant{Statement: proposal.amendment.Statement, MotivatingUnitRefs: unitRefs, Supporters: []AmendmentSupporter{}}
				variants[key] = variant
			}
			variant.Supporters = append(variant.Supporters, AmendmentSupporter{Role: proposal.role, Rationale: proposal.amendment.Rationale})
		}
		for _, role := range roles {
			if !proposedBy[role] {
				point.MembersWithoutProposal = append(point.MembersWithoutProposal, role)
			}
		}
		for _, variant := range variants {
			point.Variants = append(point.Variants, *variant)
		}
		sort.Slice(point.Variants, func(i, j int) bool {
			if point.Variants[i].Statement != point.Variants[j].Statement {
				return point.Variants[i].Statement < point.Variants[j].Statement
			}
			return strings.Join(point.Variants[i].MotivatingUnitRefs, "\x00") < strings.Join(point.Variants[j].MotivatingUnitRefs, "\x00")
		})
		amendmentPoints = append(amendmentPoints, point)
	}
	return decisionPoints, amendmentPoints
}

func ValidateFrame(f DecisionFrameResponse, findings []normalize.Finding, amendments map[string]bool) (DecisionFrameResponse, error) {
	if f.ResponseSchema != "chorus-review.decision-frame-response.v1" || blank(f.Objective) {
		return f, errors.New("invalid frame header")
	}
	known := map[string]bool{}
	for _, x := range findings {
		known[x.StableFindingRef] = true
	}
	seen := map[string]bool{}
	groups := map[string]bool{}
	for _, g := range f.FrameGroups {
		if blank(g.GroupRef) || groups[g.GroupRef] || blank(g.Statement) || blank(g.Rationale) || (g.Disposition != "build" && g.Disposition != "defer" && g.Disposition != "reject") {
			return f, errors.New("invalid frame group")
		}
		groups[g.GroupRef] = true
		for _, r := range g.FindingRefs {
			if !known[r] || seen[r] {
				return f, errors.New("invalid frame finding coverage")
			}
			seen[r] = true
		}
	}
	if len(seen) != len(known) {
		return f, errors.New("incomplete frame")
	}
	cs := map[string]bool{}
	for _, c := range f.Constraints {
		if blank(c.ConstraintRef) || cs[c.ConstraintRef] || blank(c.Statement) {
			return f, errors.New("invalid constraint")
		}
		cs[c.ConstraintRef] = true
		if !distinct(c.AppliesToGroupRefs) {
			return f, errors.New("duplicate constraint group")
		}
		for _, g := range c.AppliesToGroupRefs {
			if !groups[g] {
				return f, errors.New("unknown constraint group")
			}
		}
	}
	bs := map[string]bool{}
	for _, b := range f.BoundaryDecisions {
		if blank(b.BoundaryRef) || bs[b.BoundaryRef] || blank(b.Statement) || blank(b.Rationale) || (b.Decision != "accept" && b.Decision != "decline" && b.Decision != "replace") {
			return f, errors.New("invalid boundary")
		}
		bs[b.BoundaryRef] = true
		if !distinct(b.AmendmentRefs) {
			return f, errors.New("duplicate amendment ref")
		}
		for _, a := range b.AmendmentRefs {
			if !amendments[a] {
				return f, errors.New("unknown amendment")
			}
		}
	}
	return f, nil
}
func ValidateCandidates(raw CandidateResponse, group, role string, roleOrder int, dimensions []Dimension, sourceRefs map[string]bool, policy catalog.SemanticPolicy) ([]Candidate, error) {
	if err := validateCandidatePolicy(raw, policy, catalog.ContextOptionCandidatesGeneral, "advertised_general"); err != nil {
		return nil, err
	}
	dims := map[string]bool{}
	for _, d := range dimensions {
		dims[d.DimensionRef] = true
	}
	out := []Candidate{}
	for i, c := range raw.Candidates {
		if err := validateCandidateValue(c, dims, sourceRefs); err != nil {
			return nil, err
		}
		out = append(out, Candidate{CandidateRef: fmt.Sprintf("candidate-%06d", 0), GroupRef: group, GeneratorRole: role, GeneratorOrder: roleOrder, CandidateOrder: i, CandidateValue: c})
	}
	return out, nil
}

// ValidateAssignedCandidates enforces the three-member Ode shape without a
// profile-name branch: one focused candidate covers only the member's assigned
// finalized dimension and one integrated candidate covers all three.
func ValidateAssignedCandidates(raw CandidateResponse, group, role string, roleOrder int, dimensions []Dimension, assigned string, sourceRefs map[string]bool, policy catalog.SemanticPolicy) ([]Candidate, error) {
	if err := validateCandidatePolicy(raw, policy, catalog.ContextOptionCandidatesAssigned, "assigned_and_integrated"); err != nil {
		return nil, err
	}
	dims := map[string]bool{}
	for _, dimension := range dimensions {
		dims[dimension.DimensionRef] = true
	}
	candidates := []Candidate{}
	for i, candidate := range raw.Candidates {
		if err := validateCandidateValue(candidate, dims, sourceRefs); err != nil {
			return nil, err
		}
		candidates = append(candidates, Candidate{CandidateRef: fmt.Sprintf("candidate-%06d", 0), GroupRef: group, GeneratorRole: role, GeneratorOrder: roleOrder, CandidateOrder: i, CandidateValue: candidate})
	}
	if len(dimensions) != 3 || assigned == "" {
		return nil, errors.New("assigned generation requires three finalized dimensions and one assignment")
	}
	all := make([]string, len(dimensions))
	for i := range dimensions {
		all[i] = dimensions[i].DimensionRef
	}
	focused, integrated := 0, 0
	for _, candidate := range candidates {
		switch candidate.Emphasis {
		case SlotFocused:
			focused++
			if len(candidate.StressDimensionRefs) != 1 || candidate.StressDimensionRefs[0] != assigned {
				return nil, errors.New("focused candidate does not cover its assigned dimension")
			}
		case "integrated":
			integrated++
			if !equalStrings(candidate.StressDimensionRefs, all) {
				return nil, errors.New("integrated candidate does not cover all finalized dimensions")
			}
		default:
			return nil, errors.New("assigned candidate slot must be focused or integrated")
		}
	}
	if focused != 1 || integrated != 1 {
		return nil, errors.New("assigned generation requires one focused and one integrated candidate")
	}
	return candidates, nil
}
func equalStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

// ValidateImplicitCandidates validates a self-declared generation response
// (the variant used when Framing is omitted): the response declares its own
// ordered unique stress_dimensions reusing the closed Dimension shape against
// the implicit group, every candidate carries a packaged focused|open slot,
// and every stress_dimension_ref resolves into that same response. Any
// duplicate, foreign-group, unknown-evidence, or unresolved ref rejects the
// whole member response atomically.
func ValidateImplicitCandidates(raw CandidateResponse, group, role string, roleOrder int, findings map[string]bool, sourceRefs map[string]bool, policy catalog.SemanticPolicy) ([]Candidate, error) {
	if err := validateCandidatePolicy(raw, policy, catalog.ContextOptionCandidatesImplicit, "self_declared"); err != nil {
		return nil, err
	}
	dims := map[string]bool{}
	seen := map[string]bool{}
	for _, d := range raw.StressDimensions {
		if blank(d.DimensionRef) || seen[d.DimensionRef] {
			return nil, errors.New("stress dimension refs must be unique and nonempty")
		}
		seen[d.DimensionRef] = true
		if d.GroupRef != group {
			return nil, errors.New("stress dimension belongs to a foreign group")
		}
		if d.Kind != "contested_disposition" && d.Kind != "role_exclusive" && d.Kind != "shared_frame" {
			return nil, errors.New("stress dimension kind outside the closed enum")
		}
		if blank(d.Statement) {
			return nil, errors.New("stress dimension statement is empty")
		}
		if len(d.EvidenceRefs) == 0 || !distinct(d.EvidenceRefs) {
			return nil, errors.New("stress dimension evidence must be nonempty and unique")
		}
		for _, e := range d.EvidenceRefs {
			if !findings[e] {
				return nil, errors.New("stress dimension evidence outside the group findings")
			}
		}
		dims[d.DimensionRef] = true
	}
	out := []Candidate{}
	for i, c := range raw.Candidates {
		if err := validateCandidateValue(c, dims, sourceRefs); err != nil {
			return nil, err
		}
		out = append(out, Candidate{CandidateRef: fmt.Sprintf("candidate-%06d", 0), GroupRef: group, GeneratorRole: role, GeneratorOrder: roleOrder, CandidateOrder: i, CandidateValue: c})
	}
	return out, nil
}
func validateCandidatePolicy(raw CandidateResponse, policy catalog.SemanticPolicy, context, dimensionMode string) error {
	if policy.PolicySchema != catalog.SemanticPolicySchemaV1 || policy.ContextRef != context || policy.ValidatorRef != "option-candidates-semantic-validator.v2" || policy.MinimumCandidates == nil || policy.MaximumCandidates == nil || policy.DimensionMode != dimensionMode || policy.SourceMode != "advertised" || len(raw.Candidates) < *policy.MinimumCandidates || len(raw.Candidates) > *policy.MaximumCandidates {
		return errors.New("candidate response does not match selected semantic policy")
	}
	if len(policy.AllowedEmphasis) == 0 {
		return nil
	}
	allowed := map[string]bool{}
	for _, value := range policy.AllowedEmphasis {
		allowed[value] = true
	}
	for _, candidate := range raw.Candidates {
		if !allowed[candidate.Emphasis] {
			return errors.New("candidate emphasis is outside selected semantic policy")
		}
	}
	return nil
}
func validateCandidateValue(c CandidateValue, dims map[string]bool, sourceRefs map[string]bool) error {
	if blank(c.Title) || blank(c.ImplementationPathSummary) || blank(c.Emphasis) || len(c.Tradeoffs) == 0 || len(c.StressDimensionRefs) == 0 || !distinct(c.StressDimensionRefs) || !distinct(c.SourceRefs) || !nonblank(c.Tradeoffs) || !nonblank(c.ExpectedChanges) || !nonblank(c.VerificationExpectations) || !nonblank(c.ResidualRisks) {
		return errors.New("invalid candidate")
	}
	for _, d := range c.StressDimensionRefs {
		if !dims[d] {
			return errors.New("unknown dimension")
		}
	}
	for _, r := range c.SourceRefs {
		if !sourceRefs[r] {
			return errors.New("unknown source")
		}
	}
	return nil
}
func ValidateEvaluations(raw EvaluationResponse, advertised []Candidate) ([]Evaluation, error) {
	if len(raw.Evaluations) != len(advertised) {
		return nil, errors.New("evaluation coverage")
	}
	known := map[string]bool{}
	for _, c := range advertised {
		known[c.CandidateRef] = true
	}
	seen := map[string]bool{}
	for _, e := range raw.Evaluations {
		if !known[e.CandidateRef] || seen[e.CandidateRef] || blank(e.Rationale) || len(e.Classifications) != len(rubricCriteria) {
			return nil, errors.New("invalid evaluation")
		}
		seen[e.CandidateRef] = true
		for _, k := range rubricCriteria {
			v := e.Classifications[k]
			if v != "yes" && v != "no" && v != "unclear" {
				return nil, errors.New("invalid classification")
			}
		}
	}
	return raw.Evaluations, nil
}

// Score projects valid evaluation sets into mechanical scores, coverage, ranks,
// and visibility while preserving degraded and evaluation-unavailable cases.
func Score(group string, candidates []Candidate, sets []EvaluationSet, policy Policy, coverage ...map[string]int) OptionsRecord {
	out := OptionsRecord{OptionsRecordSchema: "chorus-review.options-record.v1", GroupRef: group, Candidates: []CandidateResult{}, VisibleCandidateRefs: []string{}, MemberFailures: []MemberFailure{}}
	richCoverage := len(coverage) > 0
	expected := map[string]int{}
	if richCoverage {
		expected = coverage[0]
	}
	receivedTotal, degraded := 0, false
	for _, c := range candidates {
		want := 1
		if richCoverage {
			want = expected[c.CandidateRef]
		}
		r := CandidateResult{Candidate: c, ExpectedEvaluators: want, Visible: true, HiddenReasons: []string{}, Attention: []string{}}
		for _, set := range sets {
			for _, e := range set.Evaluations {
				if e.CandidateRef != c.CandidateRef {
					continue
				}
				r.ScoreDenominator++
				for _, k := range rubricCriteria {
					v := e.Classifications[k]
					points := policy.Favorable[v]
					if k == "not_supported_by_source_materials" {
						points = policy.Adverse[v]
						if v == "yes" && policy.HideUnsupported {
							r.Visible = false
							r.HiddenReasons = append(r.HiddenReasons, "unsupported_source")
						}
					}
					r.ScoreNumerator += points
					if v != "yes" && k != "not_supported_by_source_materials" || k == "not_supported_by_source_materials" && v != "no" {
						r.Attention = append(r.Attention, k+":"+v)
					}
				}
			}
		}
		if richCoverage {
			received := r.ScoreDenominator
			r.Candidate.ReceivedEvaluators = &received
			receivedTotal += received
			degraded = degraded || received != want
		}
		out.Candidates = append(out.Candidates, r)
	}
	if richCoverage {
		coverageStatus, rankingStatus := "complete", "ordinary"
		switch {
		case receivedTotal == 0 && len(candidates) > 0:
			coverageStatus, rankingStatus = "evaluation_unavailable", "evaluation_unavailable"
			for i := range out.Candidates {
				out.Candidates[i].Visible = true
			}
		case degraded:
			coverageStatus, rankingStatus = "degraded", "provisional_degraded"
			for i := range out.Candidates {
				out.Candidates[i].Visible = true
			}
		}
		for i := range out.Candidates {
			out.Candidates[i].Candidate.CoverageStatus = coverageStatus
			out.Candidates[i].Candidate.RankingStatus = rankingStatus
		}
	}
	if !richCoverage || receivedTotal > 0 {
		sort.SliceStable(out.Candidates, func(i, j int) bool {
			a, b := out.Candidates[i], out.Candidates[j]
			if a.Visible != b.Visible {
				return a.Visible
			}
			if a.ScoreDenominator == 0 || b.ScoreDenominator == 0 {
				if a.ScoreDenominator != b.ScoreDenominator {
					return a.ScoreDenominator > 0
				}
			} else {
				left, right := a.ScoreNumerator*b.ScoreDenominator, b.ScoreNumerator*a.ScoreDenominator
				if left != right {
					return left > right
				}
			}
			if a.Candidate.GeneratorOrder != b.Candidate.GeneratorOrder {
				return a.Candidate.GeneratorOrder < b.Candidate.GeneratorOrder
			}
			return a.Candidate.CandidateOrder < b.Candidate.CandidateOrder
		})
	}
	for i := range out.Candidates {
		if richCoverage && receivedTotal > 0 && out.Candidates[i].ScoreDenominator > 0 {
			rank := i + 1
			out.Candidates[i].Candidate.Rank = &rank
		}
		if out.Candidates[i].Visible {
			out.VisibleCandidateRefs = append(out.VisibleCandidateRefs, out.Candidates[i].Candidate.CandidateRef)
		}
	}
	return out
}
func ValidateChoices(raw OptionChoiceResponse, records []OptionsRecord) ([]ChoiceValue, error) {
	if raw.ResponseSchema != "chorus-review.option-choice-response.v1" || len(raw.Choices) != len(records) {
		return nil, errors.New("choice coverage")
	}
	by := map[string]OptionsRecord{}
	for _, r := range records {
		by[r.GroupRef] = r
	}
	seen := map[string]bool{}
	for i, c := range raw.Choices {
		if c.GroupRef != records[i].GroupRef {
			return nil, errors.New("choice order")
		}
		r, ok := by[c.GroupRef]
		if !ok || seen[c.GroupRef] || blank(c.Rationale) {
			return nil, errors.New("invalid choice")
		}
		seen[c.GroupRef] = true
		visible := map[string]bool{}
		for _, x := range r.VisibleCandidateRefs {
			visible[x] = true
		}
		switch c.Origin {
		case "listed":
			if len(c.SelectedCandidateRefs) != 1 || c.OperatorAuthoredAlternative != nil {
				return nil, errors.New("invalid listed choice")
			}
		case "combined":
			if len(c.SelectedCandidateRefs) == 0 || c.OperatorAuthoredAlternative != nil {
				return nil, errors.New("invalid combined choice")
			}
		case "operator_authored":
			if len(c.SelectedCandidateRefs) != 0 || c.OperatorAuthoredAlternative == nil || blank(*c.OperatorAuthoredAlternative) {
				return nil, errors.New("invalid authored choice")
			}
		default:
			return nil, errors.New("unknown choice origin")
		}
		if !distinct(c.SelectedCandidateRefs) {
			return nil, errors.New("duplicate selected candidate")
		}
		for _, x := range c.SelectedCandidateRefs {
			if !visible[x] {
				return nil, errors.New("hidden or unknown candidate")
			}
		}
		if len(visible) == 0 && c.Origin != "operator_authored" {
			return nil, errors.New("zero visible requires authored")
		}
	}
	return raw.Choices, nil
}
func BuildBrief(runID, frameRef string, frame DecisionFrameResponse, choices []OptionChoice, candidates map[string]Candidate, context []string) ImplementationBrief {
	b := ImplementationBrief{ImplementationBriefSchema: "chorus-review.implementation-brief.v1", ImplementationBriefRef: "implementation-brief-000001", RunID: runID, Objective: frame.Objective, DecisionFrameRef: &frameRef, OptionChoiceRefs: []string{}, Elements: []BriefElement{}, ContextRefs: context}
	add := func(kind, handling, statement string, origins []OriginRef, evidence []string) {
		b.Elements = append(b.Elements, BriefElement{fmt.Sprintf("element-%06d", len(b.Elements)+1), kind, handling, statement, origins, evidence})
	}
	choiceBy := map[string]OptionChoice{}
	for _, c := range choices {
		choiceBy[c.GroupRef] = c
		b.OptionChoiceRefs = append(b.OptionChoiceRefs, c.OptionChoiceRef)
	}
	for _, g := range frame.FrameGroups {
		h := map[string]string{"build": "implement", "defer": "defer", "reject": "exclude"}[g.Disposition]
		add("frame_disposition", h, g.Statement, []OriginRef{{"frame_group", g.GroupRef}}, []string{"decision"})
	}
	for _, g := range frame.FrameGroups {
		if g.Disposition != "build" {
			continue
		}
		c := choiceBy[g.GroupRef]
		if c.Origin == "operator_authored" {
			add("change", "implement", *c.OperatorAuthoredAlternative, []OriginRef{{"option_choice", c.OptionChoiceRef}}, []string{"code"})
			continue
		}
		for _, ref := range c.SelectedCandidateRefs {
			for _, s := range candidates[ref].ExpectedChanges {
				add("change", "implement", s, []OriginRef{{"option_choice", c.OptionChoiceRef}, {"option", ref}}, []string{"code"})
			}
		}
	}
	for _, c := range frame.Constraints {
		add("constraint", "preserve", c.Statement, []OriginRef{{"constraint", c.ConstraintRef}}, []string{"decision"})
	}
	for _, d := range frame.BoundaryDecisions {
		if d.Decision == "accept" || d.Decision == "replace" {
			add("constraint", "preserve", d.Statement, []OriginRef{{"boundary", d.BoundaryRef}}, []string{"decision"})
		}
	}
	for _, g := range frame.FrameGroups {
		if g.Disposition != "build" {
			continue
		}
		c := choiceBy[g.GroupRef]
		if c.Origin == "operator_authored" {
			continue
		}
		for _, ref := range c.SelectedCandidateRefs {
			for _, s := range candidates[ref].VerificationExpectations {
				add("verification", "verify", s, []OriginRef{{"option", ref}}, []string{"code"})
			}
		}
	}
	return b
}

// BuildImplicitBrief builds the Implementation Brief for the implicit Options
// path (Framing omitted): decision_frame_ref is null, frame_origin marks
// implicit_no_framing, and the one implicit group is carried as a
// frame_disposition element. The normal Framing path retains its prior bytes
// and never emits the implicit marker.
func BuildImplicitBrief(runID string, group FrameGroup, choices []OptionChoice, candidates map[string]Candidate, context []string) ImplementationBrief {
	b := ImplementationBrief{ImplementationBriefSchema: "chorus-review.implementation-brief.v1", ImplementationBriefRef: "implementation-brief-000001", RunID: runID, Objective: group.Statement, DecisionFrameRef: nil, FrameOrigin: ImplicitFrameOrigin, OptionChoiceRefs: []string{}, Elements: []BriefElement{}, ContextRefs: context}
	add := func(kind, handling, statement string, origins []OriginRef, evidence []string) {
		b.Elements = append(b.Elements, BriefElement{fmt.Sprintf("element-%06d", len(b.Elements)+1), kind, handling, statement, origins, evidence})
	}
	choiceBy := map[string]OptionChoice{}
	for _, c := range choices {
		choiceBy[c.GroupRef] = c
		b.OptionChoiceRefs = append(b.OptionChoiceRefs, c.OptionChoiceRef)
	}
	add("frame_disposition", "implement", group.Statement, []OriginRef{{"frame_group", group.GroupRef}}, []string{"decision"})
	choice := choiceBy[group.GroupRef]
	if choice.Origin == "operator_authored" {
		add("change", "implement", *choice.OperatorAuthoredAlternative, []OriginRef{{"option_choice", choice.OptionChoiceRef}}, []string{"code"})
	} else {
		for _, ref := range choice.SelectedCandidateRefs {
			for _, s := range candidates[ref].ExpectedChanges {
				add("change", "implement", s, []OriginRef{{"option_choice", choice.OptionChoiceRef}, {"option", ref}}, []string{"code"})
			}
		}
	}
	if choice.Origin != "operator_authored" {
		for _, ref := range choice.SelectedCandidateRefs {
			for _, s := range candidates[ref].VerificationExpectations {
				add("verification", "verify", s, []OriginRef{{"option", ref}}, []string{"code"})
			}
		}
	}
	return b
}

// GeneratedOptionsRecord records generated-only visibility without fabricating
// score or evaluator fields. Candidate bodies remain in option-candidates.v1;
// the option-choice facts use GeneratedOptionsFacts to present that ordered
// aggregation. This keeps the retained options-record schema valid (its
// candidate-result shape is scoring-specific) while recording no evaluators.
func GeneratedOptionsRecord(group string, candidates []Candidate) OptionsRecord {
	out := OptionsRecord{OptionsRecordSchema: "chorus-review.options-record.v1", GroupRef: group, Candidates: []CandidateResult{}, VisibleCandidateRefs: []string{}, MemberFailures: []MemberFailure{}}
	for _, c := range candidates {
		out.VisibleCandidateRefs = append(out.VisibleCandidateRefs, c.CandidateRef)
	}
	return out
}

type GeneratedOptionsFactsRecord struct {
	GroupRef             string      `json:"group_ref"`
	Candidates           []Candidate `json:"candidates"`
	VisibleCandidateRefs []string    `json:"visible_candidate_refs"`
}

// GeneratedOptionsFacts presents candidates in configured-member then
// candidate order, with no evaluation, score, expected-evaluator, or rank
// value. Records supplies group order; candidates supplies the admitted bodies.
func GeneratedOptionsFacts(records []OptionsRecord, candidates map[string]Candidate) []GeneratedOptionsFactsRecord {
	out := make([]GeneratedOptionsFactsRecord, 0, len(records))
	for _, record := range records {
		view := GeneratedOptionsFactsRecord{GroupRef: record.GroupRef, Candidates: []Candidate{}, VisibleCandidateRefs: append([]string{}, record.VisibleCandidateRefs...)}
		for _, ref := range record.VisibleCandidateRefs {
			if candidate, ok := candidates[ref]; ok {
				view.Candidates = append(view.Candidates, candidate)
			}
		}
		out = append(out, view)
	}
	return out
}
