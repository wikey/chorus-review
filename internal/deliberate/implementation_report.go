package deliberate

import (
	"errors"
	"regexp"
	"slices"
	"strings"

	"github.com/wikey/chorus-review/internal/store"
)

const ImplementationReportResponseV2 = "chorus-review.implementation-report-response.v2"
const ImplementationReportV2 = "chorus-review.implementation-report.v2"

type ReportEvidenceRefV2 struct {
	ArtifactType string           `json:"artifact_type"`
	Content      store.ContentRef `json:"content"`
}
type ReportEvidenceAccountingV2 struct {
	EvidenceRefs              []ReportEvidenceRefV2 `json:"evidence_refs,omitempty"`
	EvidenceUnavailableReason *string               `json:"evidence_unavailable_reason,omitempty"`
}
type ReportObligationV2 struct {
	ObligationRef string                     `json:"obligation_ref"`
	Kind          string                     `json:"kind"`
	Outcome       string                     `json:"outcome,omitempty"`
	Performance   string                     `json:"performance,omitempty"`
	Result        *string                    `json:"result,omitempty"`
	Summary       string                     `json:"summary"`
	Evidence      ReportEvidenceAccountingV2 `json:"evidence"`
}
type ReportRiskV2 struct {
	RiskRef                    string                     `json:"risk_ref"`
	Exposure                   string                     `json:"exposure"`
	Summary                    string                     `json:"summary"`
	Evidence                   ReportEvidenceAccountingV2 `json:"evidence"`
	AcceptanceDecisionEvidence []ReportEvidenceRefV2      `json:"acceptance_decision_evidence,omitempty"`
}
type ReportNewRiskV2 struct {
	NewRiskRef                 string                     `json:"new_risk_ref"`
	Statement                  string                     `json:"statement"`
	Exposure                   string                     `json:"exposure"`
	Summary                    string                     `json:"summary"`
	Evidence                   ReportEvidenceAccountingV2 `json:"evidence"`
	AcceptanceDecisionEvidence []ReportEvidenceRefV2      `json:"acceptance_decision_evidence,omitempty"`
}
type ImplementationReportPayloadV2 struct {
	Summary       string               `json:"summary"`
	Preparation   string               `json:"preparation"`
	Obligations   []ReportObligationV2 `json:"obligations"`
	OriginalRisks []ReportRiskV2       `json:"original_risks"`
	NewRisks      []ReportNewRiskV2    `json:"new_risks"`
}
type ImplementationReportResponseV2Wire struct {
	ResponseSchema         string                         `json:"response_schema"`
	ImplementationBriefRef store.ContentRef               `json:"implementation_brief_ref"`
	Action                 string                         `json:"action"`
	TerminalDisposition    string                         `json:"terminal_disposition,omitempty"`
	Rationale              string                         `json:"rationale,omitempty"`
	AcceptedRiskRefs       []string                       `json:"accepted_risk_refs,omitempty"`
	Report                 *ImplementationReportPayloadV2 `json:"report,omitempty"`
}
type ImplementationReportV2Wire struct {
	Schema                 string                        `json:"implementation_report_schema"`
	ReportRef              string                        `json:"implementation_report_ref"`
	RunID                  string                        `json:"run_id"`
	InteractionRef         string                        `json:"interaction_ref"`
	ImplementationBriefRef store.ContentRef              `json:"implementation_brief_ref"`
	PresentationRef        store.ContentRef              `json:"presentation_ref"`
	AnswerRef              store.ContentRef              `json:"answer_ref"`
	TerminalDisposition    string                        `json:"terminal_disposition"`
	AcceptedRiskRefs       []string                      `json:"accepted_risk_refs"`
	Report                 ImplementationReportPayloadV2 `json:"report"`
}

var reportRefPattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

func reportOneOf(value string, values ...string) bool {
	for _, item := range values {
		if item == value {
			return true
		}
	}
	return false
}
func validateReportEvidenceV2(v ReportEvidenceAccountingV2) error {
	if (v.EvidenceRefs == nil) == (v.EvidenceUnavailableReason == nil) || v.EvidenceRefs != nil && len(v.EvidenceRefs) == 0 || v.EvidenceUnavailableReason != nil && strings.TrimSpace(*v.EvidenceUnavailableReason) == "" {
		return errors.New("report needs cited evidence or an explicit evidence gap")
	}
	for _, ref := range v.EvidenceRefs {
		if strings.TrimSpace(ref.ArtifactType) == "" || !reportRefPattern.MatchString(ref.Content.BlobRef) || ref.Content.ByteLength < 0 {
			return errors.New("report evidence identity is invalid")
		}
	}
	return nil
}
func validateReportRiskV2(exposure string, evidence ReportEvidenceAccountingV2, decision []ReportEvidenceRefV2) error {
	if !reportOneOf(exposure, "mitigated", "remaining", "unknown", "accepted") {
		return errors.New("report risk exposure is invalid")
	}
	if e := validateReportEvidenceV2(evidence); e != nil {
		return e
	}
	if (exposure == "accepted") != (len(decision) > 0) || exposure != "accepted" && decision != nil {
		return errors.New("risk decision evidence differs from accepted exposure")
	}
	for _, ref := range decision {
		if ref.ArtifactType == "" || !reportRefPattern.MatchString(ref.Content.BlobRef) || ref.Content.ByteLength < 0 {
			return errors.New("risk decision evidence is invalid")
		}
	}
	return nil
}

// ValidateImplementationReportV2 accounts for every immutable obligation and
// original risk exactly once. A failed/unperformed result remains factual and
// is never turned into a claim that an implementation ran or passed.
func ValidateImplementationReportV2(report ImplementationReportPayloadV2, obligations []BriefObligationV3, originalRisks []BriefRiskV3) (ImplementationReportPayloadV2, error) {
	fail := func(message string) (ImplementationReportPayloadV2, error) {
		return ImplementationReportPayloadV2{}, errors.New(message)
	}
	if strings.TrimSpace(report.Summary) == "" || !reportOneOf(report.Preparation, "manual", "local_agent_assisted") || report.Obligations == nil || report.OriginalRisks == nil || report.NewRisks == nil {
		return fail("report needs complete summary, preparation and accounting arrays")
	}
	if len(report.Obligations) != len(obligations) || len(report.OriginalRisks) != len(originalRisks) {
		return fail("report does not account for every obligation and original risk")
	}
	expected := map[string]string{}
	for _, item := range obligations {
		if expected[item.Ref] != "" {
			return fail("brief repeats an obligation")
		}
		expected[item.Ref] = item.Kind
	}
	seen := map[string]bool{}
	for _, row := range report.Obligations {
		kind, ok := expected[row.ObligationRef]
		if !ok || seen[row.ObligationRef] || row.Kind != kind || strings.TrimSpace(row.Summary) == "" {
			return fail("report obligation identity or kind differs from brief")
		}
		seen[row.ObligationRef] = true
		if e := validateReportEvidenceV2(row.Evidence); e != nil {
			return ImplementationReportPayloadV2{}, e
		}
		if kind == "implementation" {
			if !reportOneOf(row.Outcome, "implemented", "partially_implemented", "not_implemented", "skipped", "deferred") || row.Performance != "" || row.Result != nil {
				return fail("implementation result is invalid")
			}
		} else if kind == "verification" {
			if row.Outcome != "" || !reportOneOf(row.Performance, "performed", "not_performed") {
				return fail("verification performance is invalid")
			}
			if row.Performance == "performed" {
				if row.Result == nil || !reportOneOf(*row.Result, "passed", "failed", "inconclusive") {
					return fail("performed verification needs a factual result")
				}
			} else if row.Result != nil {
				return fail("unperformed verification has a result")
			}
		} else {
			return fail("unknown brief obligation kind")
		}
	}
	risks := map[string]bool{}
	for _, item := range originalRisks {
		if risks[item.Ref] {
			return fail("brief repeats an original risk")
		}
		risks[item.Ref] = true
	}
	seen = map[string]bool{}
	for _, row := range report.OriginalRisks {
		if !risks[row.RiskRef] || seen[row.RiskRef] || strings.TrimSpace(row.Summary) == "" {
			return fail("report original risk identity differs from brief")
		}
		seen[row.RiskRef] = true
		if e := validateReportRiskV2(row.Exposure, row.Evidence, row.AcceptanceDecisionEvidence); e != nil {
			return ImplementationReportPayloadV2{}, e
		}
	}
	seen = map[string]bool{}
	for _, row := range report.NewRisks {
		if !regexp.MustCompile(`^risk-[0-9]{6}$`).MatchString(row.NewRiskRef) || risks[row.NewRiskRef] || seen[row.NewRiskRef] || strings.TrimSpace(row.Statement) == "" || strings.TrimSpace(row.Summary) == "" {
			return fail("report new risk identity is invalid")
		}
		seen[row.NewRiskRef] = true
		if e := validateReportRiskV2(row.Exposure, row.Evidence, row.AcceptanceDecisionEvidence); e != nil {
			return ImplementationReportPayloadV2{}, e
		}
	}
	copied := report
	copied.Obligations = slices.Clone(report.Obligations)
	copied.OriginalRisks = slices.Clone(report.OriginalRisks)
	copied.NewRisks = slices.Clone(report.NewRisks)
	return copied, nil
}
