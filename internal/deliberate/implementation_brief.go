package deliberate

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/wikey/chorus-review/internal/store"
)

const OptionChoiceResponseV3 = "chorus-review.option-choice-response.v3"
const ImplementationBriefV3 = "chorus-review.implementation-brief.v3"
const ImplementationBriefV4 = "chorus-review.implementation-brief.v4"

// OptionSolutionV3 is complete substantive work; neither author nor generator
// provenance is inferred from this content.
type OptionSolutionV3 struct {
	Title                     string   `json:"title"`
	Approach                  string   `json:"approach"`
	ImplementationCommitments []string `json:"implementation_commitments"`
	VerificationExpectations  []string `json:"verification_expectations"`
	Tradeoffs                 []string `json:"tradeoffs"`
	ResidualRisks             []string `json:"residual_risks"`
	SourceRefs                []string `json:"source_refs"`
}
type OptionChoiceSelectionV3 struct {
	UnitRef      string            `json:"unit_ref"`
	CandidateRef *string           `json:"candidate_ref,omitempty"`
	Solution     *OptionSolutionV3 `json:"solution,omitempty"`
	Preparation  *string           `json:"preparation,omitempty"`
}
type OptionChoiceResponseV3Wire struct {
	Schema          string                    `json:"response_schema"`
	OptionsFrameRef store.ContentRef          `json:"options_frame_ref"`
	Action          string                    `json:"action"`
	Selections      []OptionChoiceSelectionV3 `json:"selections,omitempty"`
}

type OptionChoiceUnitV3 struct {
	UnitRef        string
	Candidates     []string
	AllowedSources map[string]bool
}

// ValidateOptionChoiceV3 validates a complete ordered choice without writing
// blobs. The supplied candidate identities must have been proved from closed
// directly rooted selected generation results, not historical proposals.
func ValidateOptionChoiceV3(r OptionChoiceResponseV3Wire, frame store.ContentRef, units []OptionChoiceUnitV3) error {
	if r.Schema != OptionChoiceResponseV3 || r.OptionsFrameRef != frame || frame.BlobRef == "" || len(units) == 0 {
		return errors.New("option choice is not bound to selected frame")
	}
	if r.Action == "stop" {
		if r.Selections != nil {
			return errors.New("option choice Stop includes selections")
		}
		return nil
	}
	if r.Action != "select" || len(r.Selections) != len(units) {
		return errors.New("option choice does not cover every unit")
	}
	seen := map[string]bool{}
	for i, u := range units {
		v := r.Selections[i]
		if u.UnitRef == "" || v.UnitRef != u.UnitRef || seen[u.UnitRef] {
			return errors.New("option choice unit order or identity differs from selected frame")
		}
		seen[u.UnitRef] = true
		if (v.CandidateRef == nil) == (v.Solution == nil) {
			return errors.New("option choice requires exactly one generated or authored solution")
		}
		if v.CandidateRef != nil {
			if v.Preparation != nil || strings.TrimSpace(*v.CandidateRef) == "" || !slices.Contains(u.Candidates, *v.CandidateRef) {
				return errors.New("generated option choice is not offered or contains authored preparation")
			}
		} else {
			if v.Preparation != nil && *v.Preparation != "manual" && *v.Preparation != "local_agent_assisted" {
				return errors.New("authored option preparation is unsupported")
			}
			if e := ValidateOptionSolutionV3(*v.Solution, u.AllowedSources); e != nil {
				return e
			}
		}
	}
	return nil
}
func ValidateOptionSolutionV3(v OptionSolutionV3, sources map[string]bool) error {
	if strings.TrimSpace(v.Title) == "" || strings.TrimSpace(v.Approach) == "" || len(v.ImplementationCommitments) == 0 || len(v.VerificationExpectations) == 0 || v.Tradeoffs == nil || v.ResidualRisks == nil || v.SourceRefs == nil {
		return errors.New("option solution is incomplete")
	}
	for _, values := range [][]string{v.ImplementationCommitments, v.VerificationExpectations, v.Tradeoffs, v.ResidualRisks} {
		for _, s := range values {
			if strings.TrimSpace(s) == "" {
				return errors.New("option solution contains blank statement")
			}
		}
	}
	seen := map[string]bool{}
	for _, source := range v.SourceRefs {
		if source == "" || seen[source] || !sources[source] {
			return errors.New("option solution has foreign or repeated source")
		}
		seen[source] = true
	}
	return nil
}

type BriefOptionEvaluationV3 struct {
	EvaluatorMemberRef  string            `json:"evaluator_member_ref"`
	EvaluationResultRef store.ContentRef  `json:"evaluation_result_ref"`
	SelectedValueRef    store.ContentRef  `json:"selected_value_ref"`
	Authorship          string            `json:"authorship"`
	Classifications     map[string]string `json:"classifications"`
	Rationale           string            `json:"rationale"`
}
type BriefOptionOriginV3 struct {
	Kind                 string                    `json:"kind"`
	CandidateRef         *string                   `json:"candidate_ref,omitempty"`
	GenerationResultRef  *store.ContentRef         `json:"generation_result_ref,omitempty"`
	SelectedValueRef     *store.ContentRef         `json:"selected_value_ref,omitempty"`
	AssignmentRef        *store.ContentRef         `json:"assignment_ref,omitempty"`
	Authorship           *string                   `json:"authorship,omitempty"`
	OperatorResponseRef  *store.ContentRef         `json:"operator_response_ref,omitempty"`
	EvaluationResultRefs []store.ContentRef        `json:"evaluation_result_refs,omitempty"`
	Evaluations          []BriefOptionEvaluationV3 `json:"evaluations,omitempty"`
	ChoiceAnswerRef      *store.ContentRef         `json:"choice_answer_ref,omitempty"`
	Preparation          *string                   `json:"preparation,omitempty"`
}
type BriefOptionUnitV3 struct {
	UnitRef         string                `json:"unit_ref"`
	UnitIndex       int                   `json:"unit_index"`
	FrameContentRef store.ContentRef      `json:"frame_content_ref"`
	WorkFrame       ProblemOptionsInputV1 `json:"work_frame"`
	Solution        OptionSolutionV3      `json:"solution"`
	Origin          BriefOptionOriginV3   `json:"origin"`
}
type BriefObligationV3 struct {
	Ref       string `json:"obligation_ref"`
	UnitRef   string `json:"unit_ref"`
	Kind      string `json:"kind"`
	Statement string `json:"statement"`
}
type BriefRiskV3 struct {
	Ref       string `json:"risk_ref"`
	UnitRef   string `json:"unit_ref"`
	Statement string `json:"statement"`
}
type ImplementationBriefV3Wire struct {
	Schema                 string              `json:"implementation_brief_schema"`
	BriefRef               string              `json:"implementation_brief_ref"`
	RunID                  string              `json:"run_id"`
	OptionsFrameRef        store.ContentRef    `json:"options_frame_ref"`
	OptionsInputOutcomeRef store.ContentRef    `json:"options_input_outcome_ref"`
	ChoicePresentationRef  store.ContentRef    `json:"choice_presentation_ref"`
	ChoiceAnswerRef        store.ContentRef    `json:"choice_answer_ref"`
	Units                  []BriefOptionUnitV3 `json:"units"`
	Obligations            []BriefObligationV3 `json:"obligations"`
	Risks                  []BriefRiskV3       `json:"risks"`
}

// BuildImplementationBriefV3 is a pure projection of already-admitted
// selections: it deep-copies each unit's complete submitted Problem input and
// chosen solution, records the admitted roots and derives the stable
// Brief/obligation/risk identities from the admitted solution text. It
// revalidates no root, unit, origin, solution or evaluation; solution and
// origin admission belong to their first boundaries, and the native choice
// ingress owns the bindings.
func BuildImplementationBriefV3(runID string, frame, outcome, presentation, answer store.ContentRef, units []BriefOptionUnitV3) ImplementationBriefV3Wire {
	b := ImplementationBriefV3Wire{Schema: ImplementationBriefV3, BriefRef: "implementation-brief-000001", RunID: runID, OptionsFrameRef: frame, OptionsInputOutcomeRef: outcome, ChoicePresentationRef: presentation, ChoiceAnswerRef: answer, Units: []BriefOptionUnitV3{}, Obligations: []BriefObligationV3{}, Risks: []BriefRiskV3{}}
	for _, v := range units {
		v.WorkFrame = CloneProblemOptionsInput(v.WorkFrame)
		v.Solution = cloneBriefSolution(v.Solution)
		b.Units = append(b.Units, v)
		b.Obligations, b.Risks = appendBriefWork(b.Obligations, b.Risks, v.UnitRef, v.Solution)
	}
	return b
}

func cloneBriefSolution(value OptionSolutionV3) OptionSolutionV3 {
	value.ImplementationCommitments = slices.Clone(value.ImplementationCommitments)
	value.VerificationExpectations = slices.Clone(value.VerificationExpectations)
	value.Tradeoffs = slices.Clone(value.Tradeoffs)
	value.ResidualRisks = slices.Clone(value.ResidualRisks)
	value.SourceRefs = slices.Clone(value.SourceRefs)
	return value
}

func appendBriefWork(obligations []BriefObligationV3, risks []BriefRiskV3, unitRef string, solution OptionSolutionV3) ([]BriefObligationV3, []BriefRiskV3) {
	for _, statement := range solution.ImplementationCommitments {
		obligations = append(obligations, BriefObligationV3{fmt.Sprintf("obligation-%06d", len(obligations)+1), unitRef, "implementation", statement})
	}
	for _, statement := range solution.VerificationExpectations {
		obligations = append(obligations, BriefObligationV3{fmt.Sprintf("obligation-%06d", len(obligations)+1), unitRef, "verification", statement})
	}
	for _, statement := range solution.ResidualRisks {
		risks = append(risks, BriefRiskV3{fmt.Sprintf("risk-%06d", len(risks)+1), unitRef, statement})
	}
	return obligations, risks
}

// BriefAuthorityV4 describes the brief's planning purpose, not an operator's
// approval to start implementation or take release actions.
type BriefAuthorityV4 struct {
	Purpose              string `json:"purpose"`
	Consumer             string `json:"consumer"`
	Authorizes           string `json:"authorizes"`
	DoesNotAuthorize     string `json:"does_not_authorize"`
	ImplementingDecision string `json:"implementing_decision"`
}

type BriefOptionOriginV4 struct {
	BriefOptionOriginV3
	OptionsInputAnswerRef *store.ContentRef `json:"options_input_answer_ref,omitempty"`
}

type BriefOptionUnitV4 struct {
	UnitRef         string                `json:"unit_ref"`
	UnitIndex       int                   `json:"unit_index"`
	FrameContentRef *store.ContentRef     `json:"frame_content_ref,omitempty"`
	WorkFrame       ProblemOptionsInputV1 `json:"work_frame"`
	Solution        OptionSolutionV3      `json:"solution"`
	Origin          BriefOptionOriginV4   `json:"origin"`
}

type ImplementationBriefV4Wire struct {
	Schema                 string              `json:"implementation_brief_schema"`
	BriefRef               string              `json:"implementation_brief_ref"`
	RunID                  string              `json:"run_id"`
	OptionsFrameRef        store.ContentRef    `json:"options_frame_ref"`
	OptionsInputOutcomeRef store.ContentRef    `json:"options_input_outcome_ref"`
	ChoicePresentationRef  *store.ContentRef   `json:"choice_presentation_ref,omitempty"`
	ChoiceAnswerRef        *store.ContentRef   `json:"choice_answer_ref,omitempty"`
	Units                  []BriefOptionUnitV4 `json:"units"`
	Obligations            []BriefObligationV3 `json:"obligations"`
	Risks                  []BriefRiskV3       `json:"risks"`
	Authority              BriefAuthorityV4    `json:"authority"`
}

// BuildImplementationBriefV4 projects already admitted decisions in final
// portfolio order. The publisher supplies the real Choice references, if any;
// this function does not re-admit decisions or infer any missing provenance.
func BuildImplementationBriefV4(runID string, frame, outcome store.ContentRef, presentation, answer *store.ContentRef, units []BriefOptionUnitV4) ImplementationBriefV4Wire {
	b := ImplementationBriefV4Wire{
		Schema: ImplementationBriefV4, BriefRef: "implementation-brief-000001", RunID: runID,
		OptionsFrameRef: frame, OptionsInputOutcomeRef: outcome, ChoicePresentationRef: presentation, ChoiceAnswerRef: answer,
		Units: make([]BriefOptionUnitV4, 0, len(units)), Obligations: []BriefObligationV3{}, Risks: []BriefRiskV3{},
		Authority: BriefAuthorityV4{
			Purpose:              "Planning handoff of accepted operator decisions. Publication does not establish that a design or readiness gate passed.",
			Consumer:             "An agent revising specification, plan, and task documents.",
			Authorizes:           "Use the recorded decisions to revise specification, plan, and task documents.",
			DoesNotAuthorize:     "Product implementation, installation, activation, publication, or route changes.",
			ImplementingDecision: "Product implementation requires the operator's separate explicit decision after implementation readiness.",
		},
	}
	for i, v := range units {
		v.UnitIndex = i
		v.WorkFrame = CloneProblemOptionsInput(v.WorkFrame)
		v.Solution = cloneBriefSolution(v.Solution)
		b.Units = append(b.Units, v)
		b.Obligations, b.Risks = appendBriefWork(b.Obligations, b.Risks, v.UnitRef, v.Solution)
	}
	return b
}
