package run

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/store"
)

// admittedProblemOptionsInputV8 carries the normalized values admitted at the
// native Options-input cue: the final Problem portfolio, the ordered complete
// submitted inputs and the ordinary allocated exploration pairs.
type admittedProblemOptionsInputV8 struct {
	Portfolio       deliberate.ProblemPortfolioV1
	Inputs          []deliberate.ProblemOptionsInputV1
	ChosenAnswers   []deliberate.ChosenProblemAnswerV2
	AllocatedTilts  [][]deliberate.ProblemDirectionRef
	FramingInputRef store.ContentRef
	SelectionRef    store.ContentRef
}

// materializeAdmittedProblemOptionsInputV8 admits the semantics of a newly
// submitted whole Options answer before its log acceptance. The response is
// decoded by its caller against the captured schema exactly once; this step
// materializes the final portfolio and ordered inputs once with the admitted
// source inventory and presented provenance pairs, then checks the assigned
// exploration scarcity for every build Problem before any irreversible
// answer or generation. PutBlob is prohibited here: an invalid Cue must not
// alter managed bytes.
func materializeAdmittedProblemOptionsInputV8(reader *store.Store, log ReducedRunLog, state State, resolution ConfigurationResolutionV8, brief problemOptionsInputBriefWireV1, response deliberate.ProblemOptionsInputResponseV2) (admittedProblemOptionsInputV8, error) {
	var zero admittedProblemOptionsInputV8
	output, err := readJSON[framingOutputWireV2](reader, brief.FramingOutputRef)
	if err != nil {
		return zero, err
	}
	if response.FramingOutputRef != brief.FramingOutputRef {
		return zero, errors.New("Options answer chose another framing output")
	}
	selected := admittedProblemOptionsInputV8{FramingInputRef: output.FramingInputRef, SelectionRef: output.SelectionRef}
	if response.Action == "stop" {
		return selected, nil
	}
	if response.Action != "authorize_selected_refinement" && response.Action != "authorize_complete_options_input" {
		return zero, errors.New("Options answer has an unknown action")
	}
	views, err := presentProblemOriginViewsV8(reader, state, resolution, brief.Origin, brief.OriginRoot)
	if err != nil {
		return zero, err
	}
	sources := []deliberate.ProblemPortfolioSource(nil)
	if brief.Origin == problemOriginCounselV1 {
		// The chorus flow's admitted inventory is the completed portfolio
		// published by the native Problem portfolio completion.
		portfolio, err := readJSON[deliberate.ProblemPortfolioV1](reader, brief.PresentedWorkRef)
		if err != nil {
			return zero, errors.Join(errors.New("Options admitted Problem portfolio is unavailable"), err)
		}
		sources = append(sources, deliberate.ProblemPortfolioSource{Ref: brief.PresentedWorkRef, Portfolio: portfolio})
	}
	var chosenSources map[string]bool
	if len(response.ChosenAnswers) != 0 {
		original, err := optionsOriginalSourcesV8(reader, brief.Origin, brief.OriginRoot)
		if err != nil {
			return zero, err
		}
		chosenSources = map[string]bool{"selected-problem": true}
		for _, source := range original {
			chosenSources[source.Alias] = true
		}
	}
	portfolio, inputs, chosen, err := deliberate.MaterializeProblemOptionsPartition(response, problemCandidateSources(views.Contributions), sources, views.Findings, presentedProblemCounselItems(views.Contributions), chosenSources)
	if err != nil {
		return zero, err
	}
	selected.Portfolio, selected.Inputs, selected.ChosenAnswers = portfolio, inputs, chosen
	// Choice A: check assigned exploration scarcity at fresh admission for
	// every build Problem, before recording an irreversible answer or
	// launching generation. Allocated pairs are ordinary recorded values,
	// projected by later builders; eligibility is never rerun downstream.
	prepared, _, err := restorePreparedV8(reader, state, *reviewStep(&state))
	if err != nil || prepared.Profile.OptionsChorus == nil {
		return zero, errors.Join(errors.New("Options answer lacks captured member policy"), err)
	}
	members := len(prepared.Profile.OptionsChorus.Roles)
	if members < 1 {
		return zero, errors.New("Options answer lacks captured members")
	}
	selected.AllocatedTilts = make([][]deliberate.ProblemDirectionRef, len(inputs))
	for i := range inputs {
		selected.AllocatedTilts[i] = []deliberate.ProblemDirectionRef{}
	}
	if prepared.Profile.OptionsChorus.GenerationContext == "framed_assigned" {
		for i, input := range inputs {
			pairs, err := deliberate.AllocateProblemOptionsAssignedTilts(input, members)
			if err != nil {
				return zero, err
			}
			selected.AllocatedTilts[i] = pairs
		}
	}
	return selected, nil
}

// prepareOperatorAnswer admits and materializes Options input once with its
// presented inventories and scarcity limits. It returns the private normalized
// portfolio, ordered inputs, allocations, original response and bound roots.
// The common publisher answers with those bytes. Completion only projects them.
func (optionsInputRecordedBindingV8) prepareOperatorAnswer(reader *store.Store, state State, log ReducedRunLog, header cueHeader, original []byte) (preparedOperatorAnswer, error) {
	if len(original) > maxOperatorResponseBytes {
		return preparedOperatorAnswer{}, errors.New("Options answer exceeds accepted input limit")
	}
	prior := log.Interactions[header.InteractionRef]
	if !prior.Open || prior.Answer != nil || prior.Presented == nil || state.PendingInteraction == nil || *prior.Presented != state.PendingInteraction.Brief || prior.Presentation != "options_input" || prior.Revision != int64(state.Run.Revision) {
		return preparedOperatorAnswer{}, errors.New("Options cue differs from immutable presentation")
	}
	brief, err := readJSON[problemOptionsInputBriefWireV1](reader, *prior.Presented)
	if err != nil {
		return preparedOperatorAnswer{}, errors.Join(errors.New("Options brief is not current"), err)
	}
	resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
	if err != nil {
		return preparedOperatorAnswer{}, err
	}
	shape, err := readOperatorResponseSchema(reader, brief.ResponseSchema)
	if err != nil {
		return preparedOperatorAnswer{}, err
	}
	var mapping map[string]any
	if err = header.Response.Decode(&mapping); err != nil || mapping == nil {
		return preparedOperatorAnswer{}, errors.New("invalid Options response mapping")
	}
	raw, err := json.Marshal(mapping)
	if err != nil {
		return preparedOperatorAnswer{}, err
	}
	// Decode the new response against its captured schema exactly once.
	var response deliberate.ProblemOptionsInputResponseV2
	chosenCapture := log.CapturedGraphIdentity == RunChosenAnswersGraphIdentityV1
	if chosenCapture {
		response, err = deliberate.DecodeProblemOptionsInputV2(raw, shape)
		if err == nil && response.ResponseSchema != deliberate.ProblemOptionsInputResponseV2Schema {
			err = errors.New("Options response is not the chosen-answers contract")
		}
	} else {
		response.ProblemOptionsInputResponseV1, err = deliberate.DecodeProblemOptionsInput(raw, shape)
	}
	if err != nil {
		return preparedOperatorAnswer{}, fmt.Errorf("invalid Options response: %w", err)
	}
	if !slices.Contains(brief.Actions, response.Action) {
		return preparedOperatorAnswer{}, errors.New("Options answer differs from advertised facts/actions")
	}
	selected, err := materializeAdmittedProblemOptionsInputV8(reader, log, state, resolution, brief, response)
	if err != nil {
		return preparedOperatorAnswer{}, err
	}
	// The once-normalized accepted value lives inside the answered event's
	// answer blob, together with the raw original response bytes and every
	// bound completion root. Stop records no materialized work; an explicit
	// empty submitted-input list survives remarshaling as [].
	accepted := problemOptionsAcceptedAnswerV8{CueSchema: header.CueSchema, InteractionRef: header.InteractionRef, Response: append(json.RawMessage(nil), raw...), Origin: brief.Origin, OriginRoot: brief.OriginRoot, PresentationRef: *prior.Presented, FramingStrategy: resolution.EffectiveProfile.FramingStrategy, FramingOutputRef: brief.FramingOutputRef, FramingInputRef: selected.FramingInputRef, SelectionRef: selected.SelectionRef, ConfigurationRef: state.Configuration.Resolution.Content, Inputs: []deliberate.ProblemOptionsInputV1{}, AllocatedTilts: [][]deliberate.ProblemDirectionRef{}}
	if chosenCapture {
		accepted.Action = response.Action
	}
	if response.Action == "stop" {
		if response.ChosenAnswers != nil || response.BaseRef != nil || response.Portfolio != nil || response.PortfolioPatch != nil || response.ProblemPatches != nil || response.Replacements != nil || response.FinalOrder != nil || len(response.Inputs) != 0 || response.Preparation != "" {
			return preparedOperatorAnswer{}, errors.New("Options Stop contains unadvertised work")
		}
	} else {
		accepted.ProblemPortfolio = &selected.Portfolio
		accepted.Inputs = selected.Inputs
		accepted.ChosenAnswers = selected.ChosenAnswers
		accepted.AllocatedTilts = selected.AllocatedTilts
	}
	canonical, e := json.Marshal(accepted)
	if e != nil {
		return preparedOperatorAnswer{}, e
	}
	return preparedOperatorAnswer{Canonical: canonical, Action: response.Action, RootInput: true}, nil
}
