package run

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/responsecontract"
)

type optionsCandidateEmphasisV8 struct {
	ProblemRef  *string `json:"problem_ref"`
	GuidanceRef *string `json:"guidance_ref"`
}
type optionsCandidateV8 struct {
	Title                     string                     `json:"title"`
	Approach                  string                     `json:"approach"`
	ImplementationCommitments []string                   `json:"implementation_commitments"`
	VerificationExpectations  []string                   `json:"verification_expectations"`
	Tradeoffs                 []string                   `json:"tradeoffs"`
	ResidualRisks             []string                   `json:"residual_risks"`
	SourceRefs                []string                   `json:"source_refs"`
	Emphasis                  optionsCandidateEmphasisV8 `json:"emphasis"`
}
type optionsCandidatesResponseV8 struct {
	Candidates []optionsCandidateV8 `json:"candidates"`
}

func (v optionsCandidateV8) solutionV3() deliberate.OptionSolutionV3 {
	return deliberate.OptionSolutionV3{Title: v.Title, Approach: v.Approach, ImplementationCommitments: v.ImplementationCommitments, VerificationExpectations: v.VerificationExpectations, Tradeoffs: v.Tradeoffs, ResidualRisks: v.ResidualRisks, SourceRefs: v.SourceRefs}
}

// optionsGenerationParsersV8 owns the fresh provider/supply result admission
// for one native Options generation call. A complete solution cites only
// presented sources; its emphasis is the nullable problem_ref/guidance_ref
// pair — a directed candidate carries the assigned pair exactly, and a free
// candidate carries both null. Candidate count stays within the captured
// member limit.
func optionsGenerationParsersV8(schema []byte, context string, input request.OptionsGenerationInputV8) (func([]byte) (any, error), func(any) error) {
	parse := func(raw []byte) (any, error) {
		if _, err := responsecontract.Validate(schema, raw); err != nil {
			return nil, err
		}
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()
		var value optionsCandidatesResponseV8
		if err := decoder.Decode(&value); err != nil {
			return nil, err
		}
		var extra any
		if err := decoder.Decode(&extra); err != io.EOF {
			return nil, errors.New("Options candidate result has trailing data")
		}
		return value, nil
	}
	semantic := func(raw any) error {
		response, ok := raw.(optionsCandidatesResponseV8)
		if !ok {
			return errors.New("Options response lacks typed complete candidates")
		}
		if err := catalog.ValidateFramedOptionsCandidateCount(context, input.MaximumCandidates, len(response.Candidates)); err != nil {
			return err
		}
		sources := map[string]bool{}
		for _, source := range input.SourceLocations {
			sources[source.Alias] = true
		}
		exploration := map[string]bool{}
		for _, guidance := range input.Content.Guidance {
			if guidance.Use == "exploration" {
				exploration[guidance.GuidanceRef] = true
			}
		}
		directed, free := 0, 0
		for index, candidate := range response.Candidates {
			if err := deliberate.ValidateOptionSolutionV3(candidate.solutionV3(), sources); err != nil {
				return fmt.Errorf("candidate %d: %w", index, err)
			}
			if (candidate.Emphasis.ProblemRef == nil) != (candidate.Emphasis.GuidanceRef == nil) {
				return fmt.Errorf("candidate %d has half an emphasis pair", index)
			}
			if candidate.Emphasis.ProblemRef == nil {
				free++
				continue
			}
			if *candidate.Emphasis.ProblemRef != input.Content.Problem.ProblemRef || !exploration[*candidate.Emphasis.GuidanceRef] {
				return fmt.Errorf("candidate %d has a foreign selected emphasis", index)
			}
			if input.AssignedTilt != nil && (*candidate.Emphasis.ProblemRef == input.AssignedTilt.ProblemRef && *candidate.Emphasis.GuidanceRef == input.AssignedTilt.GuidanceRef) {
				directed++
			} else if input.AssignedTilt != nil {
				return fmt.Errorf("candidate %d is not the assigned directed pair", index)
			} else {
				return fmt.Errorf("candidate %d claims an emphasis outside the assigned context", index)
			}
		}
		if context == catalog.ContextOptionCandidatesFramedAssignedV2 && (input.AssignedTilt == nil || directed != 1 || free != 1) {
			return errors.New("assigned Options did not return exactly one directed and one free complete solution")
		}
		if context == catalog.ContextOptionCandidatesFramedGeneralV2 && (input.AssignedTilt != nil || directed != 0) {
			return errors.New("general Options generation returned a directed emphasis outside the assigned context")
		}
		return nil
	}
	return parse, semantic
}
