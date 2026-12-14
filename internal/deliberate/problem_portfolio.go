package deliberate

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/wikey/chorus-review/internal/responsecontract"
	"github.com/wikey/chorus-review/internal/store"
)

const ProblemPortfolioResponseV1Schema = "chorus-review.problem-portfolio-response.v1"

// CounselItemRef attributes an operator selection to one presented Counsel
// item. The contribution's recorded role supplies attribution; equal text from
// two roles does not merge identity.
type CounselItemRef struct {
	ContributionRef store.ContentRef `json:"contribution_ref"`
	ItemRef         string           `json:"item_ref"`
}

// ProblemV1 is one complete operator-authored Problem. Its identity belongs
// to the operator portfolio, is independent of suggested Counsel Problem
// identities and survives downstream. No Counsel rating is authored on it.
type ProblemV1 struct {
	ProblemRef           string   `json:"problem_ref"`
	Purpose              string   `json:"purpose"`
	Outcome              string   `json:"outcome"`
	Boundaries           string   `json:"boundaries"`
	Instructions         *string  `json:"instructions,omitempty"`
	FindingRefs          []string `json:"finding_refs"`
	Disposition          string   `json:"disposition"`
	DispositionRationale string   `json:"disposition_rationale"`
}

// ProblemPortfolioV1 is the complete operator-authored work boundary. It
// replaces the old semantic PortfolioWork payload while retaining its
// selection/refinement/complete-authoring operations and partition behavior.
type ProblemPortfolioV1 struct {
	Strategy              string      `json:"strategy"`
	ProblemCountRationale string      `json:"problem_count_rationale"`
	Problems              []ProblemV1 `json:"problems"`
}

// ProblemPortfolioSource is one explicitly supplied already-admitted portfolio
// value. No function here fetches, reads or re-admits source content itself;
// lookup maps project these values for binding newly submitted references.
type ProblemPortfolioSource struct {
	Ref       store.ContentRef
	Portfolio ProblemPortfolioV1
}

// ProblemFieldPatch carries ordinary portfolio field changes only.
type ProblemFieldPatch struct {
	Strategy              *string `json:"strategy,omitempty"`
	ProblemCountRationale *string `json:"problem_count_rationale,omitempty"`
}

// ProblemPatch carries ordinary field changes to one base Problem. It cannot
// express identity or membership changes; those use region replacements.
type ProblemPatch struct {
	ProblemRef           string  `json:"problem_ref"`
	Purpose              *string `json:"purpose,omitempty"`
	Outcome              *string `json:"outcome,omitempty"`
	Boundaries           *string `json:"boundaries,omitempty"`
	Instructions         *string `json:"instructions,omitempty"`
	Disposition          *string `json:"disposition,omitempty"`
	DispositionRationale *string `json:"disposition_rationale,omitempty"`
}

type ProblemSourceRef struct {
	PortfolioRef store.ContentRef `json:"portfolio_ref"`
	ProblemRef   string           `json:"problem_ref"`
}

// ProblemReplacement selects exactly one complete Problem or an exact copy.
type ProblemReplacement struct {
	Problem  *ProblemV1        `json:"problem,omitempty"`
	CopyFrom *ProblemSourceRef `json:"copy_from,omitempty"`
}

// ProblemRegionReplacement replaces a set of base Problems with new complete
// Problems, conserving their finding membership.
type ProblemRegionReplacement struct {
	BaseProblemRefs []string             `json:"base_problem_refs"`
	Problems        []ProblemReplacement `json:"problems"`
}

// ProblemPortfolioMaterializationInput is the submitted work operation. It
// retains base/refine, region replacement, complete authoring and order
// semantics; explicit complete work excludes every patch field.
type ProblemPortfolioMaterializationInput struct {
	BaseRef        *store.ContentRef          `json:"base_ref,omitempty"`
	Portfolio      *ProblemPortfolioV1        `json:"portfolio,omitempty"`
	PortfolioPatch *ProblemFieldPatch         `json:"portfolio_patch,omitempty"`
	ProblemPatches []ProblemPatch             `json:"problem_patches,omitempty"`
	Replacements   []ProblemRegionReplacement `json:"replacements,omitempty"`
	FinalOrder     []string                   `json:"final_order,omitempty"`
}

// ProblemPortfolioResponseV1 is the operator answer to the retained
// framing_portfolio interaction with ProblemPortfolioV1 work substituted for
// the old units. Stop carries no work; the caller owns that branch.
type ProblemPortfolioResponseV1 struct {
	ResponseSchema string           `json:"response_schema"`
	FactsRef       store.ContentRef `json:"facts_ref"`
	Action         string           `json:"action"`
	ProblemPortfolioMaterializationInput
	Preparation string `json:"preparation,omitempty"`
}

// DecodeProblemPortfolio decodes one operator Problem-portfolio response at its
// cue ingress against the caller's captured schema bytes, exactly once. It
// owns the external JSON and response shape, including required-field,
// nonempty-string, disposition and action-branch faults. Reference,
// membership and partition binding happen once in materialization with the
// explicit inventories; no later consumer re-admits this value.
func DecodeProblemPortfolio(data, schema []byte) (ProblemPortfolioResponseV1, error) {
	var value ProblemPortfolioResponseV1
	if err := ValidateFramingJSON(data); err != nil {
		return ProblemPortfolioResponseV1{}, err
	}
	if err := framingUnicodeEscapes(data); err != nil {
		return ProblemPortfolioResponseV1{}, fmt.Errorf("problem portfolio response text: %w", err)
	}
	if err := responsecontract.Decode(schema, data, &value); err != nil {
		return ProblemPortfolioResponseV1{}, err
	}
	return value, nil
}

// validateProblemPartition binds the newly submitted operation's finding
// partition: unique Problem identity, known and complete membership, nonempty
// coverage. Inherited values are preserved verbatim.
func validateProblemPartition(problems []ProblemV1, knownFindings map[string]bool) error {
	identities := map[string]bool{}
	membership := map[string]bool{}
	for _, problem := range problems {
		if strings.TrimSpace(problem.ProblemRef) == "" || identities[problem.ProblemRef] {
			return errors.New("problem portfolio lacks unique Problem identity")
		}
		identities[problem.ProblemRef] = true
		if len(problem.FindingRefs) == 0 {
			return errors.New("problem portfolio Problem has empty finding coverage")
		}
		for _, finding := range problem.FindingRefs {
			if !knownFindings[finding] || membership[finding] {
				return errors.New("problem portfolio lacks complete finding partition")
			}
			membership[finding] = true
		}
	}
	if len(membership) != len(knownFindings) {
		return errors.New("problem portfolio lacks complete finding partition")
	}
	return nil
}

// validateNewProblemMeaning refuses blank new submitted Problem meaning. It
// applies only to newly authored values, never to inherited admitted work.
func validateNewProblemMeaning(problem ProblemV1) error {
	if strings.TrimSpace(problem.ProblemRef) == "" ||
		strings.TrimSpace(problem.Purpose) == "" ||
		strings.TrimSpace(problem.Outcome) == "" ||
		strings.TrimSpace(problem.Boundaries) == "" ||
		strings.TrimSpace(problem.DispositionRationale) == "" {
		return errors.New("new problem portfolio Problem lacks complete meaning text")
	}
	if len(problem.FindingRefs) == 0 {
		return errors.New("new problem portfolio Problem has empty finding coverage")
	}
	return nil
}

func cloneProblem(value ProblemV1) ProblemV1 {
	value.FindingRefs = slices.Clone(value.FindingRefs)
	if value.Instructions != nil {
		instructions := *value.Instructions
		value.Instructions = &instructions
	}
	return value
}

// CloneProblemPortfolio returns a fully independent semantic snapshot.
func CloneProblemPortfolio(value ProblemPortfolioV1) ProblemPortfolioV1 {
	value.Problems = slices.Clone(value.Problems)
	for i := range value.Problems {
		value.Problems[i] = cloneProblem(value.Problems[i])
	}
	return value
}

// problemPortfolioSources projects already-admitted source values into a
// lookup map for binding newly submitted base and copy references. Repeated
// refs are idempotent; no source is re-validated or re-adjudicated here.
func problemPortfolioSources(sources []ProblemPortfolioSource) map[store.ContentRef]ProblemPortfolioV1 {
	bySource := make(map[store.ContentRef]ProblemPortfolioV1, len(sources))
	for _, source := range sources {
		if _, exists := bySource[source.Ref]; !exists {
			bySource[source.Ref] = source.Portfolio
		}
	}
	return bySource
}

// MaterializeProblemPortfolio returns one independent complete selected
// portfolio from the submitted first-ingress operation, using only explicitly
// supplied already-admitted source values and the selected finding inventory.
// The response decoder owns the external shape once; this materializer binds
// the new operation, its newly submitted references and the resulting finding
// partition, and preserves inherited admitted values without re-admitting
// them. Unknown or repeated submitted references are refused here once; stop
// is the caller's branch and supplies no materialization. This admitted-only
// entry never consumes partial candidate sources.
func MaterializeProblemPortfolio(input ProblemPortfolioMaterializationInput, sources []ProblemPortfolioSource, findings []string) (ProblemPortfolioV1, error) {
	return materializeProblemPortfolio(input, sources, findings)
}

// MaterializeProblemPortfolioWithCandidates is the authoring entry consuming
// both explicitly supplied partial candidate sources and complete admitted
// source inventories through the single shared operation/partition
// implementation. A candidate base is proposed work, not admitted work: newly
// selected candidate-derived meaning is completed once here — the operator
// supplies the required rationale and any missing prose — and only for
// Problems that survive or are copied into the resulting work. Removed or
// replaced incomplete Problems demand no filler rationale, copies never
// manufacture missing meaning, and admitted values (including their sentinel
// field values) are consumed verbatim without re-admission. There is no second
// authoring engine and no validation or trust mode.
func MaterializeProblemPortfolioWithCandidates(input ProblemPortfolioMaterializationInput, candidates []ProblemCandidateSource, sources []ProblemPortfolioSource, findings []string) (ProblemPortfolioV1, error) {
	return materializeProblemPortfolioWithCandidates(input, candidates, sources, findings)
}

func materializeProblemPortfolio(input ProblemPortfolioMaterializationInput, sources []ProblemPortfolioSource, findings []string) (ProblemPortfolioV1, error) {
	return materializeProblemPortfolioWithCandidates(input, nil, sources, findings)
}

func materializeProblemPortfolioWithCandidates(input ProblemPortfolioMaterializationInput, candidateSources []ProblemCandidateSource, sources []ProblemPortfolioSource, findings []string) (ProblemPortfolioV1, error) {
	fail := func(message string) (ProblemPortfolioV1, error) { return ProblemPortfolioV1{}, errors.New(message) }
	if (input.BaseRef == nil) == (input.Portfolio == nil) {
		return fail("problem portfolio requires one base or complete work")
	}
	knownFindings := problemFindingInventory(findings)
	var err error
	if input.Portfolio != nil {
		if input.PortfolioPatch != nil || input.ProblemPatches != nil || input.Replacements != nil || input.FinalOrder != nil {
			return fail("complete problem portfolio cannot carry refinement operations")
		}
		for _, problem := range input.Portfolio.Problems {
			if err = validateNewProblemMeaning(problem); err != nil {
				return ProblemPortfolioV1{}, err
			}
		}
		if strings.TrimSpace(input.Portfolio.Strategy) == "" || strings.TrimSpace(input.Portfolio.ProblemCountRationale) == "" {
			return fail("new problem portfolio lacks complete explanation")
		}
		if err = validateProblemPartition(input.Portfolio.Problems, knownFindings); err != nil {
			return ProblemPortfolioV1{}, err
		}
		return CloneProblemPortfolio(*input.Portfolio), nil
	}
	bySource := problemPortfolioSources(sources)
	proposed := problemCandidateSources(candidateSources)
	baseRef := *input.BaseRef
	base, ok := bySource[baseRef]
	candidateBase := false
	if ok {
		if _, ambiguous := proposed[baseRef]; ambiguous {
			return fail("problem portfolio base is ambiguous between admitted and candidate sources")
		}
	} else if candidate, proposedOK := proposed[baseRef]; proposedOK {
		// A candidate base is proposed work: it is projected mechanically and
		// its surviving meaning is completed once below, never re-admitted.
		base = problemPortfolioFromCandidate(candidate)
		candidateBase = true
	} else {
		return fail("problem portfolio base is not an available admitted or candidate source")
	}
	out := CloneProblemPortfolio(base)
	// Copied candidate Problems require completion. Surviving base candidates
	// are added after all region claims, so removing an old base identity cannot
	// erase the obligation of a replacement that uses the same final identity.
	completion := map[string]bool{}
	if patch := input.PortfolioPatch; patch != nil {
		if patch.Strategy == nil && patch.ProblemCountRationale == nil {
			return fail("problem portfolio field patch is empty")
		}
		if patch.Strategy != nil {
			if strings.TrimSpace(*patch.Strategy) == "" {
				return fail("problem portfolio patch strategy is blank")
			}
			out.Strategy = *patch.Strategy
		}
		if patch.ProblemCountRationale != nil {
			if strings.TrimSpace(*patch.ProblemCountRationale) == "" {
				return fail("problem portfolio patch rationale is blank")
			}
			out.ProblemCountRationale = *patch.ProblemCountRationale
		}
	}
	positions := map[string]int{}
	for i, problem := range base.Problems {
		positions[problem.ProblemRef] = i
	}
	patched := map[string]bool{}
	for _, patch := range input.ProblemPatches {
		pos, known := positions[patch.ProblemRef]
		if !known || patched[patch.ProblemRef] {
			return fail("problem portfolio patch has an unknown or repeated Problem")
		}
		patched[patch.ProblemRef] = true
		if err = applyProblemPatch(&out.Problems[pos], patch); err != nil {
			return ProblemPortfolioV1{}, err
		}
	}
	claimed := map[string]bool{}
	at := map[int][]ProblemV1{}
	for _, region := range input.Replacements {
		if len(region.BaseProblemRefs) == 0 || len(region.Problems) == 0 {
			return fail("problem portfolio region and replacements must be nonempty")
		}
		earliest := len(base.Problems)
		expected := map[string]bool{}
		for _, ref := range region.BaseProblemRefs {
			pos, known := positions[ref]
			if !known || claimed[ref] || patched[ref] {
				return fail("problem portfolio regions have unknown, overlapping or patched Problems")
			}
			claimed[ref] = true
			earliest = min(earliest, pos)
			for _, finding := range base.Problems[pos].FindingRefs {
				expected[finding] = true
			}
		}
		values := make([]ProblemV1, 0, len(region.Problems))
		membership := map[string]bool{}
		for _, replacement := range region.Problems {
			if (replacement.Problem == nil) == (replacement.CopyFrom == nil) {
				return fail("problem portfolio replacement requires one complete Problem or exact copy")
			}
			var value ProblemV1
			if replacement.Problem != nil {
				value = *replacement.Problem
				// A supplied replacement is newly submitted meaning; bind it here.
				if err = validateNewProblemMeaning(value); err != nil {
					return ProblemPortfolioV1{}, err
				}
			} else {
				copyRef := replacement.CopyFrom.PortfolioRef
				source, admitted := bySource[copyRef]
				_, candidateCopy := proposed[copyRef]
				switch {
				case admitted && candidateCopy:
					return fail("problem portfolio copy is ambiguous between admitted and candidate sources")
				case admitted:
					found := false
					for _, problem := range source.Problems {
						if problem.ProblemRef == replacement.CopyFrom.ProblemRef {
							// The copied value is already admitted; it is consumed
							// verbatim without re-admitting its meaning here.
							value, found = problem, true
							break
						}
					}
					if !found {
						return fail("problem portfolio copy has an unavailable admitted source Problem")
					}
				case candidateCopy:
					found := false
					for _, problem := range proposed[copyRef].Problems {
						if problem.ProblemRef == replacement.CopyFrom.ProblemRef {
							// An exact candidate copy is newly selected candidate-
							// derived meaning: it is carried verbatim and completed
							// once with the resulting work, never filled here.
							value = problemCandidateProblem(problem)
							completion[value.ProblemRef] = true
							found = true
							break
						}
					}
					if !found {
						return fail("problem portfolio copy has an unavailable candidate source Problem")
					}
				default:
					return fail("problem portfolio copy has an unavailable admitted or candidate source")
				}
			}
			for _, finding := range value.FindingRefs {
				if !expected[finding] || membership[finding] {
					return fail("problem portfolio replacement does not conserve its region")
				}
				membership[finding] = true
			}
			values = append(values, value)
		}
		if len(membership) != len(expected) {
			return fail("problem portfolio replacement does not conserve its region")
		}
		at[earliest] = values
	}
	problems := make([]ProblemV1, 0, len(out.Problems))
	for i, problem := range out.Problems {
		problems = append(problems, at[i]...)
		if !claimed[problem.ProblemRef] {
			problems = append(problems, problem)
		}
	}
	out.Problems = problems
	if input.FinalOrder != nil {
		if len(input.FinalOrder) != len(problems) {
			return fail("problem portfolio final order must cover each resulting Problem once")
		}
		byProblem := map[string]ProblemV1{}
		for _, problem := range problems {
			if _, exists := byProblem[problem.ProblemRef]; exists {
				return fail("problem portfolio resulting Problem references collide")
			}
			byProblem[problem.ProblemRef] = problem
		}
		out.Problems = make([]ProblemV1, 0, len(problems))
		for _, ref := range input.FinalOrder {
			problem, known := byProblem[ref]
			if !known {
				return fail("problem portfolio final order has an unknown or repeated Problem")
			}
			delete(byProblem, ref)
			out.Problems = append(out.Problems, problem)
		}
	}
	if candidateBase {
		for _, problem := range base.Problems {
			if !claimed[problem.ProblemRef] {
				completion[problem.ProblemRef] = true
			}
		}
	}
	// Complete newly selected candidate-derived meaning once: every surviving
	// or copied candidate Problem must carry its required operator text and
	// coverage. Admitted inherited values and discarded incomplete Problems are
	// exempt; nothing is filled, joined or invented here.
	if candidateBase && (strings.TrimSpace(out.Strategy) == "" || strings.TrimSpace(out.ProblemCountRationale) == "") {
		return fail("candidate problem portfolio lacks completed explanation")
	}
	for i := range out.Problems {
		if completion[out.Problems[i].ProblemRef] {
			if err = validateNewProblemMeaning(out.Problems[i]); err != nil {
				return ProblemPortfolioV1{}, err
			}
		}
	}
	// Bind the resulting operation's partition. Inherited admitted Problems
	// are preserved verbatim; their meaning is not re-admitted here.
	if err = validateProblemPartition(out.Problems, knownFindings); err != nil {
		return ProblemPortfolioV1{}, err
	}
	return CloneProblemPortfolio(out), nil
}

// problemFindingInventory projects the already-admitted selected findings for
// binding newly submitted membership references.
func problemFindingInventory(findings []string) map[string]bool {
	known := make(map[string]bool, len(findings))
	for _, ref := range findings {
		known[ref] = true
	}
	return known
}

// applyProblemPatch applies newly submitted ordinary field changes to one base
// Problem. Supplied strings must carry new meaning; an omitted field retains
// the admitted base value verbatim.
func applyProblemPatch(problem *ProblemV1, patch ProblemPatch) error {
	for _, field := range []struct{ destination, source *string }{
		{&problem.Purpose, patch.Purpose}, {&problem.Outcome, patch.Outcome}, {&problem.Boundaries, patch.Boundaries},
		{&problem.DispositionRationale, patch.DispositionRationale},
	} {
		if field.source != nil {
			if strings.TrimSpace(*field.source) == "" {
				return errors.New("problem portfolio Problem patch supplies blank text")
			}
			*field.destination = *field.source
		}
	}
	if patch.Instructions != nil {
		if strings.TrimSpace(*patch.Instructions) == "" {
			return errors.New("problem portfolio Problem patch supplies blank instructions")
		}
		instructions := *patch.Instructions
		problem.Instructions = &instructions
	}
	if patch.Disposition != nil {
		problem.Disposition = *patch.Disposition
	}
	return nil
}
