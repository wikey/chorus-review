package deliberate

import "testing"

func TestImplementationReportV2AccountsFailuresAndGaps(t *testing.T) {
	gap := "There is no implementation or verification evidence yet."
	brief := ImplementationBriefV3Wire{Obligations: []BriefObligationV3{{Ref: "obligation-000001", UnitRef: "A", Kind: "implementation", Statement: "Build A"}, {Ref: "obligation-000002", UnitRef: "A", Kind: "verification", Statement: "Test A"}}, Risks: []BriefRiskV3{{Ref: "risk-000001", UnitRef: "A", Statement: "Residual A"}}}
	report := ImplementationReportPayloadV2{Summary: "The selected work remains unimplemented.", Preparation: "manual", Obligations: []ReportObligationV2{{ObligationRef: "obligation-000001", Kind: "implementation", Outcome: "not_implemented", Summary: "Work is not implemented.", Evidence: ReportEvidenceAccountingV2{EvidenceUnavailableReason: &gap}}, {ObligationRef: "obligation-000002", Kind: "verification", Performance: "not_performed", Summary: "Verification is not performed.", Evidence: ReportEvidenceAccountingV2{EvidenceUnavailableReason: &gap}}}, OriginalRisks: []ReportRiskV2{{RiskRef: "risk-000001", Exposure: "remaining", Summary: "Risk remains.", Evidence: ReportEvidenceAccountingV2{EvidenceUnavailableReason: &gap}}}, NewRisks: []ReportNewRiskV2{}}
	if _, e := ValidateImplementationReportV2(report, brief.Obligations, brief.Risks); e != nil {
		t.Fatal(e)
	}
	partial := report
	partial.Obligations = append([]ReportObligationV2(nil), report.Obligations...)
	partial.Obligations[0].Outcome = "partially_implemented"
	partial.Obligations[1].Performance = "performed"
	failed := "failed"
	partial.Obligations[1].Result = &failed
	if _, e := ValidateImplementationReportV2(partial, brief.Obligations, brief.Risks); e != nil {
		t.Fatalf("partial implementation and failed unverifiable check must remain reportable: %v", e)
	}
	shortened := report
	shortened.Obligations = shortened.Obligations[:1]
	if _, e := ValidateImplementationReportV2(shortened, brief.Obligations, brief.Risks); e == nil {
		t.Fatal("missing obligation admitted")
	}
	repeated := report
	repeated.Obligations = append([]ReportObligationV2(nil), report.Obligations...)
	repeated.Obligations[1] = repeated.Obligations[0]
	if _, e := ValidateImplementationReportV2(repeated, brief.Obligations, brief.Risks); e == nil {
		t.Fatal("duplicate obligation admitted")
	}
	invalid := report
	invalid.Obligations = append([]ReportObligationV2(nil), report.Obligations...)
	invalid.Obligations[1].Performance = "performed"
	if _, e := ValidateImplementationReportV2(invalid, brief.Obligations, brief.Risks); e == nil {
		t.Fatal("performed verification without result admitted")
	}
	noEvidence := report
	noEvidence.Obligations = append([]ReportObligationV2(nil), report.Obligations...)
	noEvidence.Obligations[0].Evidence = ReportEvidenceAccountingV2{}
	if _, e := ValidateImplementationReportV2(noEvidence, brief.Obligations, brief.Risks); e == nil {
		t.Fatal("uncited obligation without evidence gap admitted")
	}
	collision := report
	collision.NewRisks = []ReportNewRiskV2{{NewRiskRef: "risk-000001", Statement: "New risk", Exposure: "unknown", Summary: "Unknown", Evidence: ReportEvidenceAccountingV2{EvidenceUnavailableReason: &gap}}}
	if _, e := ValidateImplementationReportV2(collision, brief.Obligations, brief.Risks); e == nil {
		t.Fatal("new risk collided with original risk identity")
	}
	validNew := report
	validNew.NewRisks = []ReportNewRiskV2{{NewRiskRef: "risk-000002", Statement: "New risk", Exposure: "unknown", Summary: "Unknown", Evidence: ReportEvidenceAccountingV2{EvidenceUnavailableReason: &gap}}}
	if _, e := ValidateImplementationReportV2(validNew, brief.Obligations, brief.Risks); e != nil {
		t.Fatalf("distinct new risk refused: %v", e)
	}
}
