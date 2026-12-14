package deliberate

import (
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

// counsel055CandidateSource is one role's prose-free v2 Counsel projection:
// every assessed item is a candidate with finding coverage, disposition and
// rationale, and no purpose/outcome/boundaries prose — the operator authors
// the meaning explicitly.
func counsel055CandidateSource(t *testing.T) (ProblemCandidateSource, ProblemCandidateSource, []string) {
	t.Helper()
	rationale := func(text string) *string { return &text }
	first := ProblemCandidateSource{Ref: store.ContentRef{BlobRef: "sha256:" + strings.Repeat("a", 64)}, Candidate: ProblemPortfolioCandidate{Problems: []ProblemCandidate{
		{ProblemRef: "problem-joint", FindingRefs: []string{"finding-1", "finding-2"}, Disposition: "build", DispositionRationale: rationale("The two observations name one correction surface the operator directed.")},
		{ProblemRef: "problem-standalone", FindingRefs: []string{"finding-3"}, Disposition: "defer", DispositionRationale: rationale("No failed user task is evidenced yet.")},
	}}}
	second := ProblemCandidateSource{Ref: store.ContentRef{BlobRef: "sha256:" + strings.Repeat("b", 64)}, Candidate: ProblemPortfolioCandidate{Problems: []ProblemCandidate{
		// One candidate carries its explicitly supplied meaning pointers (a
		// v1 problem-portfolio contribution), the other is prose-free (v2).
		{ProblemRef: "problem-investigative", Purpose: rationale("The investigative purpose was explicitly supplied."), Outcome: rationale("The investigative outcome was explicitly supplied."), Boundaries: rationale("The investigative boundaries were explicitly supplied."), FindingRefs: []string{"finding-3"}, Disposition: "build", DispositionRationale: rationale("The investigative path stays explicit.")},
	}}}
	return first, second, []string{"finding-1", "finding-2", "finding-3"}
}

func text(t *testing.T, value string) *string {
	t.Helper()
	return &value
}

// Test055PortfolioExplicitAuthoring verifies the E-13 single shared authoring
// engine over prose-free candidate bases: the operator explicitly completes
// every surviving candidate's meaning (nothing filled, joined or inferred),
// blank completion is refused, region replacements require complete explicit
// meaning and conserve their region, and an exact candidate copy is carried
// verbatim and completed once with the resulting work.
func Test055PortfolioExplicitAuthoring(t *testing.T) {
	first, _, findings := counsel055CandidateSource(t)
	base := first.Ref
	strategy := "Resolve each assessed item with an explicitly bounded correction."
	count := "One Problem per assessed item."
	instructions := "Require a fixed expected result and compare actual evidence before closure."

	t.Run("candidate_base_completed_by_patches", func(t *testing.T) {
		portfolio, err := MaterializeProblemPortfolioWithCandidates(ProblemPortfolioMaterializationInput{
			BaseRef:        &base,
			PortfolioPatch: &ProblemFieldPatch{Strategy: &strategy, ProblemCountRationale: &count},
			ProblemPatches: []ProblemPatch{
				{ProblemRef: "problem-joint", Purpose: text(t, "The operator authors the joint correction's purpose."), Outcome: text(t, "The operator defines the completed outcome."), Boundaries: text(t, "The operator bounds this Problem to its covered findings."), Instructions: text(t, instructions), DispositionRationale: text(t, "The operator confirms the selected correction.")},
				{ProblemRef: "problem-standalone", Purpose: text(t, "The operator authors the deferred item's purpose."), Outcome: text(t, "The operator defines the completed outcome."), Boundaries: text(t, "The operator bounds this Problem to its finding.")},
			},
		}, []ProblemCandidateSource{first}, nil, findings)
		if err != nil {
			t.Fatal(err)
		}
		if portfolio.Strategy != strategy || portfolio.ProblemCountRationale != count || len(portfolio.Problems) != 2 {
			t.Fatalf("portfolio=%+v", portfolio)
		}
		joint := portfolio.Problems[0]
		if joint.Purpose != "The operator authors the joint correction's purpose." || joint.Outcome == "" || joint.Boundaries == "" || joint.Instructions == nil || *joint.Instructions != instructions || joint.FindingRefs == nil || !reflect.DeepEqual(joint.FindingRefs, []string{"finding-1", "finding-2"}) {
			t.Errorf("completed joint problem=%+v", joint)
		}
		if joint.Disposition != "build" {
			t.Errorf("candidate disposition replaced by patch: %+v", joint)
		}
		if portfolio.Problems[1].Disposition != "defer" {
			t.Errorf("candidate disposition lost: %+v", portfolio.Problems[1])
		}
	})

	t.Run("uncompleted_candidate_meaning_refused", func(t *testing.T) {
		if _, err := MaterializeProblemPortfolioWithCandidates(ProblemPortfolioMaterializationInput{
			BaseRef:        &base,
			PortfolioPatch: &ProblemFieldPatch{Strategy: &strategy, ProblemCountRationale: &count},
		}, []ProblemCandidateSource{first}, nil, findings); err == nil || !strings.Contains(err.Error(), "complete meaning text") {
			t.Fatalf("uncompleted candidate accepted: %v", err)
		}
		if _, err := MaterializeProblemPortfolioWithCandidates(ProblemPortfolioMaterializationInput{BaseRef: &base}, []ProblemCandidateSource{first}, nil, findings); err == nil || !strings.Contains(err.Error(), "completed explanation") {
			t.Fatalf("blank explanation accepted: %v", err)
		}
	})

	t.Run("region_replacement_requires_explicit_meaning", func(t *testing.T) {
		replacement := ProblemV1{ProblemRef: "problem-merged", Purpose: "The operator authors the merged purpose.", Outcome: "The operator defines the completed outcome.", Boundaries: "The operator bounds the merged Problem.", FindingRefs: []string{"finding-1", "finding-2"}, Disposition: "build", DispositionRationale: "The operator selects the merged correction."}
		portfolio, err := MaterializeProblemPortfolioWithCandidates(ProblemPortfolioMaterializationInput{
			BaseRef:        &base,
			PortfolioPatch: &ProblemFieldPatch{Strategy: &strategy, ProblemCountRationale: &count},
			ProblemPatches: []ProblemPatch{{ProblemRef: "problem-standalone", Purpose: text(t, "The operator authors the deferred item's purpose."), Outcome: text(t, "The operator defines the completed outcome."), Boundaries: text(t, "The operator bounds this Problem to its finding.")}},
			Replacements:   []ProblemRegionReplacement{{BaseProblemRefs: []string{"problem-joint"}, Problems: []ProblemReplacement{{Problem: &replacement}}}},
		}, []ProblemCandidateSource{first}, nil, findings)
		if err != nil {
			t.Fatal(err)
		}
		if len(portfolio.Problems) != 2 || portfolio.Problems[0].ProblemRef != "problem-merged" || portfolio.Problems[1].ProblemRef != "problem-standalone" {
			t.Fatalf("region replacement result=%+v", portfolio.Problems)
		}
		blank := replacement
		blank.Purpose = "   "
		if _, err := MaterializeProblemPortfolioWithCandidates(ProblemPortfolioMaterializationInput{
			BaseRef:        &base,
			PortfolioPatch: &ProblemFieldPatch{Strategy: &strategy, ProblemCountRationale: &count},
			ProblemPatches: []ProblemPatch{{ProblemRef: "problem-standalone", Purpose: text(t, "The operator authors the deferred item's purpose."), Outcome: text(t, "The operator defines the completed outcome."), Boundaries: text(t, "The operator bounds this Problem to its finding.")}},
			Replacements:   []ProblemRegionReplacement{{BaseProblemRefs: []string{"problem-joint"}, Problems: []ProblemReplacement{{Problem: &blank}}}},
		}, []ProblemCandidateSource{first}, nil, findings); err == nil || !strings.Contains(err.Error(), "complete meaning text") {
			t.Fatalf("blank replacement accepted: %v", err)
		}
		leaky := replacement
		leaky.FindingRefs = []string{"finding-3"}
		if _, err := MaterializeProblemPortfolioWithCandidates(ProblemPortfolioMaterializationInput{
			BaseRef:        &base,
			PortfolioPatch: &ProblemFieldPatch{Strategy: &strategy, ProblemCountRationale: &count},
			ProblemPatches: []ProblemPatch{{ProblemRef: "problem-standalone", Purpose: text(t, "The operator authors the deferred item's purpose."), Outcome: text(t, "The operator defines the completed outcome."), Boundaries: text(t, "The operator bounds this Problem to its finding.")}},
			Replacements:   []ProblemRegionReplacement{{BaseProblemRefs: []string{"problem-joint"}, Problems: []ProblemReplacement{{Problem: &leaky}}}},
		}, []ProblemCandidateSource{first}, nil, findings); err == nil || !strings.Contains(err.Error(), "conserve its region") {
			t.Fatalf("non-conserving replacement accepted: %v", err)
		}
	})

	t.Run("candidate_copy_carried_verbatim_then_completed", func(t *testing.T) {
		_, second, _ := counsel055CandidateSource(t)
		complete := ProblemPatch{ProblemRef: "problem-standalone", Purpose: text(t, "The operator authors the deferred item's purpose."), Outcome: text(t, "The operator defines the completed outcome."), Boundaries: text(t, "The operator bounds this Problem to its finding.")}
		merge := ProblemV1{ProblemRef: "problem-merged", Purpose: "The operator authors the merged purpose.", Outcome: "The operator defines the completed outcome.", Boundaries: "The operator bounds the merged Problem.", FindingRefs: []string{"finding-1", "finding-2"}, Disposition: "build", DispositionRationale: "The operator selects the merged correction."}
		portfolio, err := MaterializeProblemPortfolioWithCandidates(ProblemPortfolioMaterializationInput{
			BaseRef:        &base,
			PortfolioPatch: &ProblemFieldPatch{Strategy: &strategy, ProblemCountRationale: &count},
			ProblemPatches: []ProblemPatch{complete},
			Replacements:   []ProblemRegionReplacement{{BaseProblemRefs: []string{"problem-joint"}, Problems: []ProblemReplacement{{Problem: &merge}}}},
		}, []ProblemCandidateSource{first, second}, nil, findings)
		if err != nil {
			t.Fatal(err)
		}
		if portfolio.Problems[0].ProblemRef != "problem-merged" || portfolio.Problems[1].DispositionRationale != "No failed user task is evidenced yet." {
			t.Fatalf("verbatim carry lost: %+v", portfolio.Problems)
		}
		copyPortfolio, err := MaterializeProblemPortfolioWithCandidates(ProblemPortfolioMaterializationInput{
			BaseRef:        &base,
			PortfolioPatch: &ProblemFieldPatch{Strategy: &strategy, ProblemCountRationale: &count},
			Replacements: []ProblemRegionReplacement{
				{BaseProblemRefs: []string{"problem-joint"}, Problems: []ProblemReplacement{{Problem: &merge}}},
				{BaseProblemRefs: []string{"problem-standalone"}, Problems: []ProblemReplacement{{CopyFrom: &ProblemSourceRef{PortfolioRef: second.Ref, ProblemRef: "problem-investigative"}}}},
			},
		}, []ProblemCandidateSource{first, second}, nil, findings)
		if err != nil {
			t.Fatal(err)
		}
		if len(copyPortfolio.Problems) != 2 || copyPortfolio.Problems[1].ProblemRef != "problem-investigative" || copyPortfolio.Problems[1].Purpose != "The investigative purpose was explicitly supplied." {
			t.Fatalf("candidate copy=%+v", copyPortfolio.Problems)
		}
		if copyPortfolio.Problems[1].DispositionRationale != "The investigative path stays explicit." {
			t.Errorf("copy was filled or re-admitted instead of carried: %+v", copyPortfolio.Problems[1])
		}
	})

	t.Run("prose_free_candidate_copy_refused_unless_meaning_supplied", func(t *testing.T) {
		// An exact copy of a prose-free v2 candidate is refused: the copy is
		// carried verbatim, so without explicitly supplied meaning the copy
		// has nothing to complete and nothing is filled, joined or invented.
		_, second, _ := counsel055CandidateSource(t)
		merge := ProblemV1{ProblemRef: "problem-merged", Purpose: "The operator authors the merged purpose.", Outcome: "The operator defines the completed outcome.", Boundaries: "The operator bounds the merged Problem.", FindingRefs: []string{"finding-1", "finding-2"}, Disposition: "build", DispositionRationale: "The operator selects the merged correction."}
		copyWithoutMeaning := second
		copyWithoutMeaning.Candidate.Problems[0].Purpose = nil
		copyWithoutMeaning.Candidate.Problems[0].Outcome = nil
		copyWithoutMeaning.Candidate.Problems[0].Boundaries = nil
		_, err := MaterializeProblemPortfolioWithCandidates(ProblemPortfolioMaterializationInput{
			BaseRef:        &base,
			PortfolioPatch: &ProblemFieldPatch{Strategy: &strategy, ProblemCountRationale: &count},
			Replacements: []ProblemRegionReplacement{
				{BaseProblemRefs: []string{"problem-joint"}, Problems: []ProblemReplacement{{Problem: &merge}}},
				{BaseProblemRefs: []string{"problem-standalone"}, Problems: []ProblemReplacement{{CopyFrom: &ProblemSourceRef{PortfolioRef: second.Ref, ProblemRef: "problem-investigative"}}}},
			},
		}, []ProblemCandidateSource{first, copyWithoutMeaning}, nil, findings)
		if err == nil || !strings.Contains(err.Error(), "complete meaning text") {
			t.Fatalf("prose-free copy without supplied meaning accepted: %v", err)
		}
	})
}
