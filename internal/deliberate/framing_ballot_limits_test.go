package deliberate

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestRawBallotAggregateLimitEvidence(t *testing.T) {
	inventory := []string{"F-001", "F-002", "F-003"}
	ballot := RawFindingBallotResponse{Judgments: []RawFindingJudgment{}}
	for i, ref := range inventory {
		amendments := []FindingBoundaryAmendment{}
		if i < 2 {
			amendments = append(amendments, FindingBoundaryAmendment{Statement: "Preserve scope.", Rationale: "Source-backed concern.", FindingRefs: []string{ref}})
		}
		ballot.Judgments = append(ballot.Judgments, RawFindingJudgment{FindingRef: ref, Disposition: "build", MajorEffort: true, Rationale: "Independent advisory selection.", Amendments: amendments})
	}
	data, err := json.Marshal(ballot)
	if err != nil {
		t.Fatal(err)
	}
	_, err = DecodeRawFindingBallot(data, inventory, 2, 1)
	if err == nil || !strings.Contains(err.Error(), "major-effort selections: 3 > 2") || !strings.Contains(err.Error(), "boundary amendments: 2 > 1") {
		t.Fatalf("missing observed/allowed counts for whole-ballot violations: %v", err)
	}
	if _, err = DecodeRawFindingBallot(data, inventory, 3, 2); err != nil {
		t.Fatalf("exactly-at-limit ballot rejected: %v", err)
	}
	for i := range ballot.Judgments {
		ballot.Judgments[i].MajorEffort = false
		ballot.Judgments[i].Amendments = []FindingBoundaryAmendment{}
	}
	data, _ = json.Marshal(ballot)
	if _, err = DecodeRawFindingBallot(data, inventory, 0, 0); err != nil {
		t.Fatalf("zero-quota ballot rejected: %v", err)
	}
}

func TestRawBallotSingleQuotaAndStructuralRejectionsStayDistinct(t *testing.T) {
	inventory := []string{"F-001"}
	ballot := RawFindingBallotResponse{Judgments: []RawFindingJudgment{{FindingRef: inventory[0], Disposition: "build", Rationale: "Independent concern.", Amendments: []FindingBoundaryAmendment{}}}}
	ballot.Judgments[0].MajorEffort = true
	data, _ := json.Marshal(ballot)
	_, err := DecodeRawFindingBallot(data, inventory, 0, 1)
	var limit *RawBallotLimitError
	if !errors.As(err, &limit) || limit.MajorEffortSelections != 1 || limit.MaxMajorEffortSelections != 0 || strings.Contains(err.Error(), "boundary amendments:") {
		t.Fatalf("zero effort quota loses actual count or invents an amendment violation: %v", err)
	}
	ballot.Judgments[0].MajorEffort = false
	amendment := FindingBoundaryAmendment{Statement: "Preserve scope.", Rationale: "Source-backed concern.", FindingRefs: inventory}
	ballot.Judgments[0].Amendments = []FindingBoundaryAmendment{amendment}
	data, _ = json.Marshal(ballot)
	_, err = DecodeRawFindingBallot(data, inventory, 0, 0)
	limit = nil
	if !errors.As(err, &limit) || limit.BoundaryAmendments != 1 || limit.MaxBoundaryAmendments != 0 || strings.Contains(err.Error(), "major-effort selections:") {
		t.Fatalf("zero amendment quota loses actual count or invents an effort violation: %v", err)
	}
	ballot.Judgments[0].Amendments = []FindingBoundaryAmendment{amendment, amendment}
	data, _ = json.Marshal(ballot)
	_, err = DecodeRawFindingBallot(data, inventory, 0, 0)
	limit = nil
	if err == nil || errors.As(err, &limit) {
		t.Fatalf("per-finding schema failure was mistaken for an aggregate violation: %v", err)
	}
}
