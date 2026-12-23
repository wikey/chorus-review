package deliberate

import "testing"

// These offline examples establish what the existing factual report contract
// can represent; they do not simulate a presenting agent or select a disposition.
func TestDesignRevisionReportExamples(t *testing.T) {
	obligations := []BriefObligationV3{
		{Ref: "obligation-000001", UnitRef: "A", Kind: "implementation", Statement: "Apply the selected revisions to planning documents."},
		{Ref: "obligation-000002", UnitRef: "A", Kind: "verification", Statement: "Run product verification."},
	}
	risks := []BriefRiskV3{{Ref: "risk-000001", UnitRef: "A", Statement: "Product behavior is unverified."}}
	docGap := "The example has no attached document evidence."
	checkGap := "Product checks were not performed."
	for _, scenario := range []struct{ name, outcome, summary string }{
		{"completed revisions", "implemented", "All selected planning document revisions were completed."},
		{"partial revisions", "partially_implemented", "Some selected planning document revisions remain."},
		{"missing revisions", "not_implemented", "The selected planning document revisions remain outstanding."},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			report := ImplementationReportPayloadV2{
				Summary: scenario.summary, Preparation: "manual",
				Obligations: []ReportObligationV2{
					{ObligationRef: obligations[0].Ref, Kind: "implementation", Outcome: scenario.outcome, Summary: scenario.summary, Evidence: ReportEvidenceAccountingV2{EvidenceUnavailableReason: &docGap}},
					{ObligationRef: obligations[1].Ref, Kind: "verification", Performance: "not_performed", Summary: checkGap, Evidence: ReportEvidenceAccountingV2{EvidenceUnavailableReason: &checkGap}},
				},
				OriginalRisks: []ReportRiskV2{{RiskRef: risks[0].Ref, Exposure: "remaining", Summary: checkGap, Evidence: ReportEvidenceAccountingV2{EvidenceUnavailableReason: &checkGap}}},
				NewRisks:      []ReportNewRiskV2{},
			}
			if _, err := ValidateImplementationReportV2(report, obligations, risks); err != nil {
				t.Fatalf("factual example rejected: %v", err)
			}
			report.Obligations = report.Obligations[:1]
			if _, err := ValidateImplementationReportV2(report, obligations, risks); err == nil {
				t.Fatal("omitted product verification accepted")
			}
		})
	}
}
