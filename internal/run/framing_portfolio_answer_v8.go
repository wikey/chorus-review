package run

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/store"
)

// prepareOperatorAnswer admits and materializes the submitted portfolio once
// against its presented candidate inventory. It returns private bytes containing
// the normalized value, original response and bound candidates. The common
// publisher stores those bytes before answering. Completion only projects them.
func (problemPortfolioRecordedBindingV8) prepareOperatorAnswer(reader *store.Store, state State, log ReducedRunLog, header cueHeader, original []byte) (preparedOperatorAnswer, error) {
	prior := log.Interactions[header.InteractionRef]
	if !prior.Open || prior.Answer != nil || prior.Presented == nil || state.PendingInteraction == nil || *prior.Presented != state.PendingInteraction.Brief || prior.Presentation != "framing_portfolio" || prior.Revision != int64(state.Run.Revision) {
		return preparedOperatorAnswer{}, errors.New("portfolio cue differs from immutable presentation")
	}
	brief, e := readJSON[problemPortfolioBriefWireV1](reader, *prior.Presented)
	if e != nil {
		return preparedOperatorAnswer{}, errors.Join(errors.New("portfolio brief is not current F2a"), e)
	}
	resolution, e := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
	if e != nil {
		return preparedOperatorAnswer{}, e
	}
	shape, e := readOperatorResponseSchema(reader, brief.ResponseSchema)
	if e != nil {
		return preparedOperatorAnswer{}, e
	}
	var mapping map[string]any
	if e = header.Response.Decode(&mapping); e != nil || mapping == nil {
		return preparedOperatorAnswer{}, errors.New("invalid portfolio response mapping")
	}
	raw, e := json.Marshal(mapping)
	if e != nil {
		return preparedOperatorAnswer{}, e
	}
	// Decode the new response against its captured schema exactly once.
	response, e := deliberate.DecodeProblemPortfolio(raw, shape)
	if e != nil {
		return preparedOperatorAnswer{}, fmt.Errorf("invalid portfolio response: %w", e)
	}
	if response.FactsRef != brief.OriginRoot || !slices.Contains(brief.Actions, response.Action) {
		return preparedOperatorAnswer{}, errors.New("portfolio answer differs from advertised facts/actions")
	}
	// The once-normalized accepted value lives inside the answered event's
	// answer blob, together with the raw original response bytes and every
	// bound completion root. Stop records no materialized work.
	accepted := problemPortfolioAcceptedAnswerV8{CueSchema: header.CueSchema, InteractionRef: header.InteractionRef, Response: append(json.RawMessage(nil), raw...), Origin: brief.Origin, OriginRoot: brief.OriginRoot, PresentationRef: *prior.Presented, ConfigurationRef: state.Configuration.Resolution.Content, FramingStrategy: resolution.EffectiveProfile.FramingStrategy, OptionsEnabled: resolution.EffectiveProfile.OptionsMaxParallelCalls != nil, BuildProblemRefs: []string{}, BoundCandidateRefs: []store.ContentRef{}}
	if response.Action != "stop" {
		views, e := presentProblemOriginViewsV8(reader, state, resolution, brief.Origin, brief.OriginRoot)
		if e != nil {
			return preparedOperatorAnswer{}, e
		}
		portfolio, e := deliberate.MaterializeProblemPortfolioWithCandidates(response.ProblemPortfolioMaterializationInput, problemCandidateSources(views.Contributions), nil, views.Findings)
		if e != nil {
			return preparedOperatorAnswer{}, e
		}
		builds := []string{}
		for _, problem := range portfolio.Problems {
			if problem.Disposition == "build" {
				builds = append(builds, problem.ProblemRef)
			}
		}
		accepted.FramingInputRef = views.FramingInputRef
		accepted.SelectionRef = views.SelectionRef
		accepted.ProblemPortfolio = &portfolio
		accepted.BuildProblemRefs = builds
		accepted.BoundCandidateRefs = boundProblemCandidateRefsV8(response.ProblemPortfolioMaterializationInput)
	} else if response.BaseRef != nil || response.Portfolio != nil || response.PortfolioPatch != nil || response.ProblemPatches != nil || response.Replacements != nil || response.FinalOrder != nil || response.Preparation != "" {
		return preparedOperatorAnswer{}, errors.New("portfolio Stop contains unadvertised work")
	}
	canonical, e := json.Marshal(accepted)
	if e != nil {
		return preparedOperatorAnswer{}, e
	}
	return preparedOperatorAnswer{Canonical: canonical, Action: response.Action, RootInput: true}, nil
}

// boundProblemCandidateRefsV8 projects the candidate contribution identities
// the submitted work operation binds as its base and copies.
func boundProblemCandidateRefsV8(input deliberate.ProblemPortfolioMaterializationInput) []store.ContentRef {
	refs := []store.ContentRef{}
	if input.BaseRef != nil {
		refs = append(refs, *input.BaseRef)
	}
	for _, replacement := range input.Replacements {
		for _, problem := range replacement.Problems {
			if problem.CopyFrom != nil {
				refs = append(refs, problem.CopyFrom.PortfolioRef)
			}
		}
	}
	return refs
}
