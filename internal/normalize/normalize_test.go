package normalize

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/review"
)

func TestRunStableDedupeAliasAndGrounding(t *testing.T) {
	severity := "low"
	finding := review.Finding{FindingType: "defect", Severity: &severity, Title: "Stable", Concern: "Concern", Rationale: "Reason", Evidence: []review.Evidence{{SourceRef: "S1", Quote: "Exact quote."}, {SourceRef: "S1", Quote: "Curly \"quote\"."}, {SourceRef: "unknown", Quote: "x"}, {SourceRef: "S1", Location: "line 1"}}, SuggestedAction: "Act"}
	response := &review.Response{Findings: []review.Finding{finding}}
	got := Run([]Slot{{Role: "a", Response: response}, {Role: "b", Response: response}, {Role: "bad", Failed: true}}, []Source{{SourceRef: "plan", Content: []byte("Exact quote.\nCurly “quote”.\n")}}, []Alias{{Alias: "S1", SourceRef: "plan"}})
	if len(got.Findings) != 1 || len(got.Findings[0].DuplicatePositions) != 1 || got.Findings[0].StableFindingRef != "finding-v1-c273a59e4c4486ade5279d76505585a152c28f008e1ccbf13e1f0dda114d834b" {
		t.Fatalf("identity: %#v", got)
	}
	grounds := got.Findings[0].Grounding
	if len(grounds) != 4 || grounds[0].Status != "verbatim" || grounds[0].LineStart != 1 || grounds[1].Status != "fuzzy" || grounds[1].LineStart != 2 || grounds[2].Status != "not_found" || grounds[2].Diagnostics[0] != "unknown_source_alias" || grounds[3].Diagnostics[0] != "location_only_unsupported" {
		t.Fatalf("grounding: %#v", grounds)
	}
	if len(got.FailedSlots) != 1 || got.FailedSlots[0] != "bad" {
		t.Fatalf("failed slots: %#v", got.FailedSlots)
	}
}

func TestExtendDoesNotReprocessPriorAndMergesCrossBoundaryDuplicate(t *testing.T) {
	severity := "low"
	first := review.Finding{FindingType: "defect", Severity: &severity, Title: "Same", Concern: "Concern", Rationale: "Reason", Evidence: []review.Evidence{{SourceRef: "plan", Quote: "exact"}}, SuggestedAction: "Act"}
	base := Run([]Slot{{Role: "first", Response: &review.Response{Findings: []review.Finding{first}}}, {Role: "later", Failed: true}}, []Source{{SourceRef: "plan", Content: []byte("exact\nnew\n")}}, []Alias{{Alias: "plan", SourceRef: "plan"}})
	priorBytes, _ := json.Marshal(base)
	medium := "medium"
	second := first
	newFinding := review.Finding{FindingType: "defect", Severity: &medium, Title: "New", Concern: "Concern", Rationale: "Reason", Evidence: []review.Evidence{{SourceRef: "plan", Quote: "new"}}, SuggestedAction: "Act"}
	got := Extend(base, []Slot{{Role: "later", Response: &review.Response{Findings: []review.Finding{second, newFinding}}}}, []Source{{SourceRef: "plan", Content: []byte("exact\nnew\n")}}, []Alias{{Alias: "plan", SourceRef: "plan"}})
	if len(got.Findings) != 2 || len(got.Findings[0].DuplicatePositions) != 1 || got.Findings[0].DuplicatePositions[0].Role != "later" || len(got.FailedSlots) != 0 {
		t.Fatalf("extended=%#v", got)
	}
	if got.Findings[1].Grounding[0].Status != "verbatim" {
		t.Fatalf("new grounding=%#v", got.Findings[1].Grounding)
	}
	afterBytes, _ := json.Marshal(base)
	if !bytes.Equal(priorBytes, afterBytes) {
		t.Fatal("Extend mutated prior result")
	}
}

func TestGroundingUsesRetainedAliasAndNeverPresentationHeader(t *testing.T) {
	severity := "low"
	response := &review.Response{Findings: []review.Finding{{FindingType: "defect", Severity: &severity, Title: "Custody", Concern: "Concern", Rationale: "Reason", Evidence: []review.Evidence{{SourceRef: "S1", Quote: "exact durable text"}, {SourceRef: "S1", Quote: `CHORUS_SOURCE_V1 {"source_ref":"S1","artifact_role":"spec"}`}}, SuggestedAction: "Act"}}}
	got := Run([]Slot{{Role: "reviewer", Response: response}}, []Source{{SourceRef: "durable-spec", Content: []byte("exact durable text\n")}}, []Alias{{Alias: "S1", SourceRef: "durable-spec"}})
	if len(got.Findings) != 1 || got.Findings[0].Grounding[0].Status != "verbatim" || got.Findings[0].Grounding[0].SelectedSourceRef != "durable-spec" || got.Findings[0].Grounding[1].Status != "not_found" || got.Findings[0].Grounding[1].Diagnostics[0] != "quote_not_found" {
		t.Fatalf("grounding=%#v", got)
	}
}

func TestRunRetainsCanonicallyAdmittedLargeReviewCollections(t *testing.T) {
	severity := "low"
	findings := make([]review.Finding, 129)
	for i := range findings {
		evidence := []review.Evidence{{SourceRef: "S1", Quote: "quote"}}
		if i == 0 {
			evidence = make([]review.Evidence, 17)
			for n := range evidence {
				evidence[n] = review.Evidence{SourceRef: "S1", Quote: fmt.Sprintf("quote-%02d", n)}
			}
		}
		findings[i] = review.Finding{FindingType: "defect", Severity: &severity, Title: fmt.Sprintf("finding-%03d", i), Concern: "concern", Rationale: "rationale", Evidence: evidence, SuggestedAction: "act"}
	}
	got := Run([]Slot{{Role: "reviewer", Response: &review.Response{Findings: findings}}}, nil, nil)
	if len(got.Findings) != 129 || len(got.FailedSlots) != 0 {
		t.Fatalf("large Review normalization findings=%d failed=%v", len(got.Findings), got.FailedSlots)
	}
	evidence, ok := got.Findings[0].CanonicalizedFields["evidence"].([]review.Evidence)
	if !ok || len(evidence) != 17 || len(got.Findings[0].Grounding) != 1 || got.Findings[0].Grounding[0].Diagnostics[0] != "evidence_limit" {
		t.Fatalf("large evidence normalization=%#v", got.Findings[0])
	}
}

func TestRunAmbiguityAndBoundsRemainExplicit(t *testing.T) {
	severity := "medium"
	f := review.Finding{FindingType: "defect", Severity: &severity, Title: "A", Concern: "B", Rationale: "C", Evidence: []review.Evidence{{SourceRef: "plan", Quote: "repeat"}}, SuggestedAction: "D"}
	got := Run([]Slot{{Role: "r", Response: &review.Response{Findings: []review.Finding{f}}}}, []Source{{SourceRef: "plan", Content: []byte("repeat\nrepeat\n")}}, []Alias{{Alias: "plan", SourceRef: "plan"}})
	if got.Findings[0].Grounding[0].Status != "not_found" || got.Findings[0].Grounding[0].Diagnostics[0] != "multiple_verbatim_matches" {
		t.Fatalf("ambiguity: %#v", got)
	}
	tooLarge := []Source{{SourceRef: "x", Content: []byte(strings.Repeat("x", MaxSourceBytes+1))}}
	limited := Run(nil, tooLarge, nil)
	if len(limited.Diagnostics) != 1 || limited.Diagnostics[0] != "source_limit" {
		t.Fatalf("limit: %#v", limited)
	}
}
