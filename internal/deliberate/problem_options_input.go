package deliberate

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/wikey/chorus-review/internal/responsecontract"
	"github.com/wikey/chorus-review/internal/store"
)

const ProblemOptionsInputResponseV1Schema = "chorus-review.problem-options-input-response.v1"
const ProblemOptionsInputResponseV2Schema = "chorus-review.problem-options-input-response.v2"

// ProblemGuidanceSelection is one explicitly selected guidance item. Its
// wording may qualify or combine Counsel views and remains distinguishable
// from the original contributions. Counsel provenance is supplied by the
// operator; reference admission binds supplied pairs and discovers neither
// hidden influence nor finding overlap.
type ProblemGuidanceSelection struct {
	GuidanceRef    string           `json:"guidance_ref"`
	ProblemRef     string           `json:"problem_ref"`
	Text           string           `json:"text"`
	Qualifications []string         `json:"qualifications"`
	Use            string           `json:"use"`
	CounselRefs    []CounselItemRef `json:"counsel_refs,omitzero"`
}

// ProblemExclusion records one explicit scoped exclusion. Omitted advice
// generates no exclusion record and no completeness claim.
type ProblemExclusion struct {
	ExclusionRef    string           `json:"exclusion_ref"`
	ProblemRef      string           `json:"problem_ref"`
	ExcludedMeaning string           `json:"excluded_meaning"`
	CounselRefs     []CounselItemRef `json:"counsel_refs,omitzero"`
}

// ProblemOptionsInputV1 is the one semantic value copied into Options requests
// and the Brief. It carries its complete Problem, explicit guidance (possibly
// empty) and optional scoped exclusions. No guidance is inherited
// automatically from any source.
type ProblemOptionsInputV1 struct {
	Problem    ProblemV1                  `json:"problem"`
	Guidance   []ProblemGuidanceSelection `json:"guidance"`
	Exclusions []ProblemExclusion         `json:"exclusions,omitzero"`
}

// ProblemOptionsInputResponseV1 is the operator answer to the retained
// options_input interaction. `inputs` holds one ordered complete submitted
// Options input for each resulting build Problem (an explicitly supplied empty
// list is preserved on the wire for the retained no-build outcome); explicit
// work edits are materialized here at ingress, never inferred from selected
// guidance.
type ProblemOptionsInputResponseV1 struct {
	ResponseSchema   string           `json:"response_schema"`
	FramingOutputRef store.ContentRef `json:"framing_output_ref"`
	Action           string           `json:"action"`
	ProblemPortfolioMaterializationInput
	Inputs      []ProblemOptionsInputV1 `json:"inputs,omitzero"`
	Preparation string                  `json:"preparation,omitempty"`
}

// ChosenProblemAnswerV2 is an operator decision bound to a complete final
// Problem. It does not describe an Options input or an assignment result.
type ChosenProblemAnswerV2 struct {
	Problem  ProblemV1        `json:"problem"`
	Solution OptionSolutionV3 `json:"solution"`
}

type ProblemOptionsInputResponseV2 struct {
	ProblemOptionsInputResponseV1
	ChosenAnswers []ChosenProblemAnswerV2 `json:"chosen_answers,omitzero"`
}

func DecodeProblemOptionsInputV2(data, schema []byte) (ProblemOptionsInputResponseV2, error) {
	var value ProblemOptionsInputResponseV2
	err := decodeOptionsInput(data, schema, &value)
	if err != nil {
		return ProblemOptionsInputResponseV2{}, err
	}
	return value, nil
}

// DecodeProblemOptionsInput decodes one operator Options-input response at its
// cue ingress against the caller's captured schema bytes, exactly once,
// including required-field, nonempty-string, use and action-branch faults.
// Problem, Counsel-reference and work binding happens once in materialization
// with the explicit inventories; no later consumer re-admits this value.
func DecodeProblemOptionsInput(data, schema []byte) (ProblemOptionsInputResponseV1, error) {
	var value ProblemOptionsInputResponseV1
	if err := decodeOptionsInput(data, schema, &value); err != nil {
		return ProblemOptionsInputResponseV1{}, err
	}
	return value, nil
}

func decodeOptionsInput(data, schema []byte, value any) error {
	if err := ValidateFramingJSON(data); err != nil {
		return err
	}
	if err := framingUnicodeEscapes(data); err != nil {
		return fmt.Errorf("problem options input response text: %w", err)
	}
	return responsecontract.Decode(schema, data, value)
}

// presentedCounselItems projects the already-admitted presented item pairs
// into a lookup map for binding newly submitted provenance references.
// Repeated identical pairs are idempotent; the presented inventory itself is
// never re-validated or re-adjudicated here.
func presentedCounselItems(presented []CounselItemRef) map[CounselItemRef]bool {
	known := make(map[CounselItemRef]bool, len(presented))
	for _, ref := range presented {
		known[ref] = true
	}
	return known
}

// bindCounselRefs binds newly submitted provenance pairs against the
// presented inventory. The response schema owns pair shape and uniqueness.
// This step binds each pair without judging semantic relevance.
func bindCounselRefs(refs []CounselItemRef, known map[CounselItemRef]bool) error {
	if len(refs) == 0 {
		return nil
	}
	for _, ref := range refs {
		if !known[ref] {
			return errors.New("selection provenance is not a presented counsel item")
		}
	}
	return nil
}

func validateProblemOptionsInput(input ProblemOptionsInputV1, knownCounsel map[CounselItemRef]bool) error {
	guidance := map[string]bool{}
	for _, selection := range input.Guidance {
		if strings.TrimSpace(selection.GuidanceRef) == "" || guidance[selection.GuidanceRef] {
			return errors.New("options guidance lacks unique selection identity")
		}
		guidance[selection.GuidanceRef] = true
		if selection.ProblemRef != input.Problem.ProblemRef {
			return errors.New("options guidance applies to another Problem")
		}
		if strings.TrimSpace(selection.Text) == "" {
			return errors.New("options guidance lacks substantive wording")
		}
		if err := bindCounselRefs(selection.CounselRefs, knownCounsel); err != nil {
			return err
		}
	}
	exclusions := map[string]bool{}
	for _, exclusion := range input.Exclusions {
		if strings.TrimSpace(exclusion.ExclusionRef) == "" || exclusions[exclusion.ExclusionRef] {
			return errors.New("options exclusion lacks unique identity")
		}
		exclusions[exclusion.ExclusionRef] = true
		if exclusion.ProblemRef != input.Problem.ProblemRef {
			return errors.New("options exclusion applies to another Problem")
		}
		if strings.TrimSpace(exclusion.ExcludedMeaning) == "" {
			return errors.New("options exclusion lacks its excluded meaning")
		}
		if err := bindCounselRefs(exclusion.CounselRefs, knownCounsel); err != nil {
			return err
		}
	}
	return nil
}

// cloneCounselRefs preserves nil versus empty.
func cloneCounselRefs(refs []CounselItemRef) []CounselItemRef {
	if refs == nil {
		return nil
	}
	return slices.Clone(refs)
}

// CloneProblemOptionsInput returns a fully independent semantic snapshot. It
// preserves nil versus supplied empty collections exactly: a nil collection
// stays nil and a supplied empty array stays empty.
func CloneProblemOptionsInput(value ProblemOptionsInputV1) ProblemOptionsInputV1 {
	out := ProblemOptionsInputV1{Problem: cloneProblem(value.Problem)}
	if value.Guidance != nil {
		out.Guidance = make([]ProblemGuidanceSelection, len(value.Guidance))
		for i, selection := range value.Guidance {
			if selection.Qualifications != nil {
				selection.Qualifications = slices.Clone(selection.Qualifications)
			}
			selection.CounselRefs = cloneCounselRefs(selection.CounselRefs)
			out.Guidance[i] = selection
		}
	}
	if value.Exclusions != nil {
		out.Exclusions = make([]ProblemExclusion, len(value.Exclusions))
		for i, exclusion := range value.Exclusions {
			exclusion.CounselRefs = cloneCounselRefs(exclusion.CounselRefs)
			out.Exclusions[i] = exclusion
		}
	}
	return out
}

// MaterializeProblemOptionsInputs materializes the final selected portfolio at
// the Options-input first ingress and returns it together with the ordered
// complete submitted inputs for its resulting build Problems, so one ingress
// publishes every recorded selected value, including non-build and refined
// work, without materializing twice. The partial candidate inventory is
// supplied separately before the admitted source inventory: proposed work is
// completed once through the single shared candidate-aware operation call,
// never turned into an admitted source or materialized twice. Each input's
// complete Problem binds exactly to the admitted build work, guidance and
// exclusion references resolve against the already-admitted presented Counsel
// item pairs, and nothing is re-admitted later. Stop is the caller's branch
// and supplies no materialization; no automatic guidance is inherited from any
// source and no runtime semantic classifier judges relevance.
func MaterializeProblemOptionsInputs(response ProblemOptionsInputResponseV1, candidates []ProblemCandidateSource, sources []ProblemPortfolioSource, findings []string, presented []CounselItemRef) (ProblemPortfolioV1, []ProblemOptionsInputV1, error) {
	portfolio, inputs, _, err := MaterializeProblemOptionsPartition(ProblemOptionsInputResponseV2{ProblemOptionsInputResponseV1: response}, candidates, sources, findings, presented, nil)
	return portfolio, inputs, err
}

// MaterializeProblemOptionsPartition admits the two disjoint lists after
// refinement and returns each in final build-portfolio order. The source
// aliases are the captured intake inventory, not a constructed model request.
func MaterializeProblemOptionsPartition(response ProblemOptionsInputResponseV2, candidates []ProblemCandidateSource, sources []ProblemPortfolioSource, findings []string, presented []CounselItemRef, chosenSources map[string]bool) (ProblemPortfolioV1, []ProblemOptionsInputV1, []ChosenProblemAnswerV2, error) {
	fail := func(message string) (ProblemPortfolioV1, []ProblemOptionsInputV1, []ChosenProblemAnswerV2, error) {
		return ProblemPortfolioV1{}, nil, nil, errors.New(message)
	}
	if response.Action != "authorize_selected_refinement" && response.Action != "authorize_complete_options_input" {
		return fail("problem options input action carries no materialization")
	}
	portfolio, err := materializeProblemPortfolioWithCandidates(response.ProblemPortfolioMaterializationInput, candidates, sources, findings)
	if err != nil {
		return ProblemPortfolioV1{}, nil, nil, err
	}
	byProblem := make(map[string]ChosenProblemAnswerV2, len(response.ChosenAnswers))
	for _, answer := range response.ChosenAnswers {
		ref := answer.Problem.ProblemRef
		if _, duplicate := byProblem[ref]; duplicate {
			return fail("chosen answer repeats a Problem")
		}
		byProblem[ref] = answer
	}
	builds := make([]ProblemV1, 0, len(portfolio.Problems))
	var chosen []ChosenProblemAnswerV2
	for _, problem := range portfolio.Problems {
		if problem.Disposition != "build" {
			continue
		}
		answer, settled := byProblem[problem.ProblemRef]
		if !settled {
			builds = append(builds, problem)
			continue
		}
		if !reflect.DeepEqual(answer.Problem, problem) {
			return fail("chosen answer Problem does not match its final admitted definition")
		}
		if err := ValidateOptionSolutionV3(answer.Solution, chosenSources); err != nil {
			return ProblemPortfolioV1{}, nil, nil, fmt.Errorf("chosen answer for %q: %w", problem.ProblemRef, err)
		}
		chosen = append(chosen, ChosenProblemAnswerV2{Problem: cloneProblem(problem), Solution: cloneBriefSolution(answer.Solution)})
		delete(byProblem, problem.ProblemRef)
	}
	if len(byProblem) != 0 {
		return fail("chosen answer names a Problem outside the resulting build work")
	}
	if len(response.Inputs) != len(builds) {
		return fail("problem options inputs do not cover the resulting open build Problems exactly once")
	}
	knownBuilds := make(map[string]bool, len(builds))
	for _, problem := range builds {
		knownBuilds[problem.ProblemRef] = true
	}
	for _, input := range response.Inputs {
		if !knownBuilds[input.Problem.ProblemRef] {
			return fail("problem options input names a Problem outside the resulting build work")
		}
	}
	knownCounsel := presentedCounselItems(presented)
	out := make([]ProblemOptionsInputV1, 0, len(response.Inputs))
	for i, input := range response.Inputs {
		// The retained selected-work binding: one submitted input per build
		// Problem, in the resulting portfolio order, carrying exactly the
		// admitted complete Problem.
		if !reflect.DeepEqual(input.Problem, builds[i]) {
			return fail("problem options input does not match its admitted build work in portfolio order")
		}
		if err := validateProblemOptionsInput(input, knownCounsel); err != nil {
			return ProblemPortfolioV1{}, nil, nil, err
		}
		out = append(out, CloneProblemOptionsInput(input))
	}
	return portfolio, out, chosen, nil
}
