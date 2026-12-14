package terminal

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/wikey/chorus-review/internal/store"
)

const (
	ImplementationBriefRef = "implementation-brief-000001"
	DispositionSchema      = "chorus-review.disposition-response.v1"
	MatrixSchema           = "chorus-review.disposition-matrix.v1"
	TerminalResponseSchema = "chorus-review.terminal-response.v1"
)

var (
	elementRefPattern = regexp.MustCompile(`^element-[0-9]{6}$`)
	riskRefPattern    = regexp.MustCompile(`^risk-[0-9]{6}$`)
	Dispositions      = []string{"completed", "completed_with_risk", "deferred", "unresolved", "failed", "cancelled"}
)

type Citation struct {
	Kind  string `json:"kind" yaml:"kind"`
	Value string `json:"value" yaml:"value"`
}

type Risk struct {
	RiskRef   string     `json:"risk_ref" yaml:"risk_ref"`
	Statement string     `json:"statement" yaml:"statement"`
	Citations []Citation `json:"citations" yaml:"citations"`
}

type Row struct {
	ElementRef      string     `json:"element_ref" yaml:"element_ref"`
	Disposition     string     `json:"disposition" yaml:"disposition"`
	Citations       []Citation `json:"citations" yaml:"citations"`
	RemainingRisks  []Risk     `json:"remaining_risks" yaml:"remaining_risks"`
	IntroducedRisks []Risk     `json:"introduced_risks" yaml:"introduced_risks"`
}

type DispositionResponse struct {
	DispositionResponseSchema string     `json:"disposition_response_schema" yaml:"disposition_response_schema"`
	ImplementationBriefRef    string     `json:"implementation_brief_ref" yaml:"implementation_brief_ref"`
	Elements                  []Row      `json:"elements" yaml:"elements"`
	RevisedArtifactRefs       []Citation `json:"revised_artifact_refs" yaml:"revised_artifact_refs"`
	DiffRefs                  []Citation `json:"diff_refs" yaml:"diff_refs"`
}

type Coverage struct {
	ExpectedCount        int      `json:"expected_count" yaml:"expected_count"`
	ReceivedCount        int      `json:"received_count" yaml:"received_count"`
	MissingElementRefs   []string `json:"missing_element_refs" yaml:"missing_element_refs"`
	DuplicateElementRefs []string `json:"duplicate_element_refs" yaml:"duplicate_element_refs"`
	UnknownElementRefs   []string `json:"unknown_element_refs" yaml:"unknown_element_refs"`
	Complete             bool     `json:"complete" yaml:"complete"`
}

type Matrix struct {
	DispositionMatrixSchema string           `json:"disposition_matrix_schema" yaml:"disposition_matrix_schema"`
	ImplementationBriefRef  string           `json:"implementation_brief_ref" yaml:"implementation_brief_ref"`
	ImplementationBrief     store.ContentRef `json:"implementation_brief" yaml:"implementation_brief"`
	Submission              store.ContentRef `json:"submission" yaml:"submission"`
	Elements                []Row            `json:"elements" yaml:"elements"`
	RevisedArtifactRefs     []Citation       `json:"revised_artifact_refs" yaml:"revised_artifact_refs"`
	DiffRefs                []Citation       `json:"diff_refs" yaml:"diff_refs"`
	Coverage                Coverage         `json:"coverage" yaml:"coverage"`
}

type ImplementationDispositionFacts struct {
	FactsSchema            string           `json:"facts_schema"`
	ImplementationBriefRef string           `json:"implementation_brief_ref"`
	ImplementationBrief    store.ContentRef `json:"implementation_brief"`
	ExpectedCount          int              `json:"expected_count"`
}

type TerminalResponseFacts struct {
	FactsSchema            string             `json:"facts_schema"`
	ImplementationBriefRef string             `json:"implementation_brief_ref"`
	ImplementationBrief    store.ContentRef   `json:"implementation_brief"`
	Submission             store.ContentRef   `json:"submission"`
	Matrix                 store.ContentRef   `json:"matrix"`
	Coverage               Coverage           `json:"coverage"`
	Risks                  []Risk             `json:"risks"`
	UniqueRiskRefs         []string           `json:"unique_risk_refs"`
	DuplicateRiskRefs      []string           `json:"duplicate_risk_refs"`
	EvidenceRefs           []TypedArtifactRef `json:"evidence_refs"`
}

type TypedArtifactRef struct {
	ArtifactType string           `json:"artifact_type" yaml:"artifact_type"`
	Content      store.ContentRef `json:"content" yaml:"content"`
}

type TerminalResponse struct {
	TerminalResponseSchema string             `json:"terminal_response_schema" yaml:"terminal_response_schema"`
	Disposition            string             `json:"disposition" yaml:"disposition"`
	Rationale              string             `json:"rationale" yaml:"rationale"`
	AcceptedRiskRefs       []string           `json:"accepted_risk_refs" yaml:"accepted_risk_refs"`
	EvidenceRefs           []TypedArtifactRef `json:"evidence_refs" yaml:"evidence_refs"`
}

// BuildMatrix preserves submitted rows and computes only exact expected,
// missing, duplicate, unknown, and complete coverage facts.
func BuildMatrix(expected []string, brief, submission store.ContentRef, response DispositionResponse) (Matrix, error) {
	if response.DispositionResponseSchema != DispositionSchema || response.ImplementationBriefRef != ImplementationBriefRef {
		return Matrix{}, errors.New("disposition response identity does not match the Implementation Brief")
	}
	if response.Elements == nil || response.RevisedArtifactRefs == nil || response.DiffRefs == nil {
		return Matrix{}, errors.New("disposition response requires element, revised-artifact, and diff arrays")
	}
	if err := validateRows(response.Elements); err != nil {
		return Matrix{}, err
	}
	if err := validateCitations(response.RevisedArtifactRefs); err != nil {
		return Matrix{}, err
	}
	if err := validateCitations(response.DiffRefs); err != nil {
		return Matrix{}, err
	}

	want := make(map[string]bool, len(expected))
	counts := make(map[string]int, len(response.Elements))
	for _, ref := range expected {
		if !elementRefPattern.MatchString(ref) || want[ref] {
			return Matrix{}, errors.New("Implementation Brief element refs must be valid and unique")
		}
		want[ref] = true
	}
	duplicates, unknown, seenDuplicate, seenUnknown := []string{}, []string{}, map[string]bool{}, map[string]bool{}
	for _, row := range response.Elements {
		counts[row.ElementRef]++
		if counts[row.ElementRef] == 2 && !seenDuplicate[row.ElementRef] {
			duplicates = append(duplicates, row.ElementRef)
			seenDuplicate[row.ElementRef] = true
		}
		if !want[row.ElementRef] && !seenUnknown[row.ElementRef] {
			unknown = append(unknown, row.ElementRef)
			seenUnknown[row.ElementRef] = true
		}
	}
	missing := []string{}
	for _, ref := range expected {
		if counts[ref] == 0 {
			missing = append(missing, ref)
		}
	}
	coverage := Coverage{
		ExpectedCount: len(expected), ReceivedCount: len(response.Elements),
		MissingElementRefs: missing, DuplicateElementRefs: duplicates, UnknownElementRefs: unknown,
	}
	coverage.Complete = len(missing) == 0 && len(duplicates) == 0 && len(unknown) == 0
	return Matrix{
		DispositionMatrixSchema: MatrixSchema, ImplementationBriefRef: ImplementationBriefRef,
		ImplementationBrief: brief, Submission: submission, Elements: cloneRows(response.Elements),
		RevisedArtifactRefs: append([]Citation{}, response.RevisedArtifactRefs...), DiffRefs: append([]Citation{}, response.DiffRefs...), Coverage: coverage,
	}, nil
}

func RiskIndex(matrix Matrix) (risks []Risk, unique, duplicate []string) {
	risks, unique, duplicate = []Risk{}, []string{}, []string{}
	counts, order := map[string]int{}, []string{}
	for _, row := range matrix.Elements {
		for _, group := range [][]Risk{row.RemainingRisks, row.IntroducedRisks} {
			for _, risk := range group {
				risks = append(risks, risk)
				if counts[risk.RiskRef] == 0 {
					order = append(order, risk.RiskRef)
				}
				counts[risk.RiskRef]++
			}
		}
	}
	for _, ref := range order {
		if counts[ref] == 1 {
			unique = append(unique, ref)
		} else {
			duplicate = append(duplicate, ref)
		}
	}
	return risks, unique, duplicate
}

// ValidateTerminal enforces explicit disposition, accepted-risk, and advertised-
// evidence references without judging implementation or citation truth.
func ValidateTerminal(response TerminalResponse, uniqueRiskRefs []string, advertised []TypedArtifactRef) error {
	if response.TerminalResponseSchema != TerminalResponseSchema || strings.TrimSpace(response.Rationale) == "" {
		return errors.New("invalid terminal response identity or rationale")
	}
	if response.AcceptedRiskRefs == nil || response.EvidenceRefs == nil {
		return errors.New("terminal response requires accepted-risk and evidence arrays")
	}
	allowedDisposition := map[string]bool{"completed": true, "completed_with_risk": true, "deferred": true, "unresolved": true, "failed": true, "cancelled": true}
	if !allowedDisposition[response.Disposition] {
		return errors.New("invalid terminal disposition")
	}
	if response.Disposition == "completed_with_risk" {
		if len(response.AcceptedRiskRefs) == 0 {
			return errors.New("completed_with_risk requires accepted risk refs")
		}
	} else if len(response.AcceptedRiskRefs) != 0 {
		return errors.New("only completed_with_risk accepts risk refs")
	}
	unique := map[string]bool{}
	for _, ref := range uniqueRiskRefs {
		unique[ref] = true
	}
	seenRisk := map[string]bool{}
	for _, ref := range response.AcceptedRiskRefs {
		if !riskRefPattern.MatchString(ref) || !unique[ref] || seenRisk[ref] {
			return fmt.Errorf("accepted risk ref %q is unknown, ambiguous, or duplicated", ref)
		}
		seenRisk[ref] = true
	}
	allowedEvidence := map[TypedArtifactRef]bool{}
	for _, ref := range advertised {
		allowedEvidence[ref] = true
	}
	seenEvidence := map[TypedArtifactRef]bool{}
	for _, ref := range response.EvidenceRefs {
		if ref.ArtifactType == "" || ref.Content.BlobRef == "" || !allowedEvidence[ref] || seenEvidence[ref] {
			return errors.New("terminal evidence ref is unadvertised or duplicated")
		}
		seenEvidence[ref] = true
	}
	return nil
}

func validateRows(rows []Row) error {
	allowedDisposition := map[string]bool{"implemented": true, "partially_implemented": true, "not_implemented": true, "skipped": true, "deferred": true}
	for _, row := range rows {
		if !elementRefPattern.MatchString(row.ElementRef) || !allowedDisposition[row.Disposition] {
			return errors.New("invalid disposition row")
		}
		if row.Citations == nil || row.RemainingRisks == nil || row.IntroducedRisks == nil {
			return errors.New("disposition rows require citation and risk arrays")
		}
		if err := validateCitations(row.Citations); err != nil {
			return err
		}
		for _, group := range [][]Risk{row.RemainingRisks, row.IntroducedRisks} {
			for _, risk := range group {
				if !riskRefPattern.MatchString(risk.RiskRef) || strings.TrimSpace(risk.Statement) == "" || risk.Citations == nil {
					return errors.New("invalid disposition risk")
				}
				if err := validateCitations(risk.Citations); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func validateCitations(values []Citation) error {
	allowed := map[string]bool{"code": true, "commit": true, "issue": true, "owner": true, "decision": true}
	for _, value := range values {
		if !allowed[value.Kind] || strings.TrimSpace(value.Value) == "" {
			return errors.New("invalid disposition citation")
		}
	}
	return nil
}

func cloneRows(values []Row) []Row {
	out := make([]Row, len(values))
	copy(out, values)
	return out
}
