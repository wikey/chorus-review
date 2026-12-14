package review

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestParseStrictFindingLanesAndParsedEmpty(t *testing.T) {
	fact := Parse([]byte(`{"findings":[]}`))
	if !fact.Parsed || !fact.ParsedEmpty || fact.FindingCount != 0 || fact.Error != "" {
		t.Fatalf("empty parse fact = %#v", fact)
	}
	for _, body := range []string{
		`{"findings":[{"finding_type":"defect","severity":"high","title":"t","concern":"c","rationale":"r","evidence":[{"source_ref":"S1","quote":"q"}],"suggested_action":"a"}]}`,
		`{"findings":[{"finding_type":"misalignment","title":"t","concern":"c","rationale":"r","evidence":[{"source_ref":"S1","location":"L1"}],"suggested_action":"a","context_ref":"A01","property_under_strain":"cost"}]}`,
	} {
		fact = Parse([]byte(body))
		if !fact.Parsed || fact.ParsedEmpty || fact.FindingCount != 1 {
			t.Fatalf("finding parse fact = %#v", fact)
		}
	}
}

func TestCanonicalReviewAdmissionHasNoUndeclaredItemMaxima(t *testing.T) {
	severity := "low"
	findings := make([]Finding, 129)
	for i := range findings {
		findings[i] = Finding{FindingType: "defect", Severity: &severity, Title: fmt.Sprintf("finding-%03d", i), Concern: "concern", Rationale: "rationale", Evidence: []Evidence{{SourceRef: "S1", Quote: "quote"}}, SuggestedAction: "act"}
	}
	data, err := json.Marshal(Response{Findings: findings})
	if err != nil {
		t.Fatal(err)
	}
	fact, response := Decode(data)
	if !fact.Parsed || response == nil || len(response.Findings) != 129 {
		t.Fatalf("129-finding admission=%#v", fact)
	}
	evidence := make([]Evidence, 17)
	for i := range evidence {
		evidence[i] = Evidence{SourceRef: "S1", Quote: fmt.Sprintf("quote-%02d", i)}
	}
	data, err = json.Marshal(Response{Findings: []Finding{{FindingType: "defect", Severity: &severity, Title: "finding", Concern: "concern", Rationale: "rationale", Evidence: evidence, SuggestedAction: "act"}}})
	if err != nil {
		t.Fatal(err)
	}
	fact, response = Decode(data)
	if !fact.Parsed || response == nil || len(response.Findings[0].Evidence) != 17 {
		t.Fatalf("17-evidence admission=%#v", fact)
	}
}

func TestParseRejectsSeverityUnknownTrailingAndLaneMismatch(t *testing.T) {
	for _, body := range []string{
		`{"findings":[{"finding_type":"defect","severity":"info","title":"t","concern":"c","rationale":"r","evidence":[{"source_ref":"S","quote":"q"}],"suggested_action":"a"}]}`,
		`{"findings":[{"finding_type":"misalignment","severity":"low","title":"t","concern":"c","rationale":"r","evidence":[{"source_ref":"S","quote":"q"}],"suggested_action":"a","context_ref":"A01","property_under_strain":"cost"}]}`,
		`{"findings":[],"extra":true}`,
		`{"findings":[]} {"findings":[]}`,
	} {
		fact := Parse([]byte(body))
		if fact.Parsed || fact.Error == "" {
			t.Fatalf("invalid content accepted: %s => %#v", body, fact)
		}
	}
	if fact := Parse([]byte(`{"findings":[{"finding_type":"defect","severity":"warning","title":"t","concern":"c","rationale":"r","evidence":[{"source_ref":"S","quote":"q"}],"suggested_action":"a"}]}`)); !strings.Contains(fact.Error, "severity") {
		t.Fatalf("severity error = %q", fact.Error)
	}
}
