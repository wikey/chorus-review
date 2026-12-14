package deliberate

import (
	"strings"
	"testing"
)

func TestRawFindingBallotAdmissionV2(t *testing.T) {
	inventory := []string{"F-001", "F-002"}
	valid := `{"judgments":[{"finding_ref":"F-001","disposition":"build","major_effort":true,"rationale":"Preserve primary requirement.","amendments":[{"statement":"Conserve the existing scope.","rationale":"Avoid dropping affected work.","finding_refs":["F-001"]}]},{"finding_ref":"F-002","disposition":"defer","major_effort":false,"rationale":"Advisory consideration remains visible.","amendments":[]}]}`
	value, e := DecodeRawFindingBallot([]byte(valid), inventory, 1, 1)
	if e != nil || len(value.Judgments) != 2 || value.Judgments[0].FindingRef != "F-001" || value.Judgments[1].FindingRef != "F-002" {
		t.Fatalf("valid raw ballot lost selected finding order: %+v %v", value, e)
	}
	for name, input := range map[string]string{
		"empty":            `{"judgments":[]}`,
		"missing second":   `{"judgments":[{"finding_ref":"F-001","disposition":"build","major_effort":false,"rationale":"Keep.","amendments":[]}]}`,
		"duplicate first":  strings.Replace(valid, `"finding_ref":"F-002"`, `"finding_ref":"F-001"`, 1),
		"unknown citation": strings.Replace(valid, `"finding_refs":["F-001"]`, `"finding_refs":["foreign"]`, 1),
		"excess effort":    strings.Replace(valid, `"finding_ref":"F-002","disposition":"defer","major_effort":false`, `"finding_ref":"F-002","disposition":"defer","major_effort":true`, 1),
		"absent rationale": strings.Replace(valid, `"rationale":"Preserve primary requirement."`, `"rationale":""`, 1),
		"unknown member":   strings.Replace(valid, `"finding_ref":"F-002"`, `"finding_ref":"unknown"`, 1),
		"foreign field":    strings.Replace(valid, `"judgments":[`, `"untrusted":true,"judgments":[`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, e := DecodeRawFindingBallot([]byte(input), inventory, 1, 1); e == nil {
				t.Fatal("unadmitted raw ballot was accepted")
			}
		})
	}
	if _, e := DecodeRawFindingBallot([]byte(valid), inventory, 1, 0); e == nil {
		t.Fatal("ballot ignored captured amendment cap")
	}
}
