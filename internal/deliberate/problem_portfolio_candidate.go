package deliberate

import (
	"slices"

	"github.com/wikey/chorus-review/internal/store"
)

// ProblemCandidate carries a proposed Problem into first-turn base authoring.
// It is proposed work, not an admitted operator Problem. Each prose pointer
// records whether the source supplied that meaning. An absent field stays
// absent rather than being filled, joined or inferred from another field.
// Instructions belong to the operator and are structurally absent here.
type ProblemCandidate struct {
	ProblemRef           string   `json:"problem_ref"`
	Purpose              *string  `json:"purpose,omitempty"`
	Outcome              *string  `json:"outcome,omitempty"`
	Boundaries           *string  `json:"boundaries,omitempty"`
	FindingRefs          []string `json:"finding_refs"`
	Disposition          string   `json:"disposition"`
	DispositionRationale *string  `json:"disposition_rationale,omitempty"`
}

// ProblemPortfolioCandidate carries proposed work for first-turn base authoring.
// It cannot stand in for a complete admitted ProblemPortfolioV1 value.
type ProblemPortfolioCandidate struct {
	Strategy              *string            `json:"strategy,omitempty"`
	ProblemCountRationale *string            `json:"problem_count_rationale,omitempty"`
	Problems              []ProblemCandidate `json:"problems"`
}

// ProblemCandidateSource is one explicitly supplied partial candidate source.
// It is type-distinct from ProblemPortfolioSource: a candidate is proposed
// work awaiting operator completion, never admitted work.
type ProblemCandidateSource struct {
	Ref       store.ContentRef
	Candidate ProblemPortfolioCandidate
}

// problemCandidateSources projects supplied candidate inventories into a
// first-wins lookup map for binding newly submitted base and copy references.
// Repeated refs are idempotent, mirroring admitted sources; no candidate is
// fetched, re-validated or re-adjudicated here.
func problemCandidateSources(candidates []ProblemCandidateSource) map[store.ContentRef]ProblemPortfolioCandidate {
	bySource := make(map[store.ContentRef]ProblemPortfolioCandidate, len(candidates))
	for _, source := range candidates {
		if _, exists := bySource[source.Ref]; !exists {
			bySource[source.Ref] = source.Candidate
		}
	}
	return bySource
}

// candidateText projects explicit candidate presence into working text. An
// absent pointer becomes empty text; the caller tracks the candidate-derived
// identity so its meaning is demanded once, never completed here.
func candidateText(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// problemCandidateProblem projects one partial candidate Problem into the
// working complete-Problem shape used by the single shared operation
// implementation. No field is filled, joined or invented.
func problemCandidateProblem(problem ProblemCandidate) ProblemV1 {
	return ProblemV1{
		ProblemRef:           problem.ProblemRef,
		Purpose:              candidateText(problem.Purpose),
		Outcome:              candidateText(problem.Outcome),
		Boundaries:           candidateText(problem.Boundaries),
		FindingRefs:          slices.Clone(problem.FindingRefs),
		Disposition:          problem.Disposition,
		DispositionRationale: candidateText(problem.DispositionRationale),
	}
}

// problemPortfolioFromCandidate projects one partial candidate portfolio into
// the working portfolio shape. Identity, order and supplied text are carried
// exactly; absent required prose becomes empty working text that the shared
// materializer completes once for surviving or copied Problems.
func problemPortfolioFromCandidate(candidate ProblemPortfolioCandidate) ProblemPortfolioV1 {
	out := ProblemPortfolioV1{
		Strategy:              candidateText(candidate.Strategy),
		ProblemCountRationale: candidateText(candidate.ProblemCountRationale),
		Problems:              make([]ProblemV1, len(candidate.Problems)),
	}
	for i, problem := range candidate.Problems {
		out.Problems[i] = problemCandidateProblem(problem)
	}
	return out
}
