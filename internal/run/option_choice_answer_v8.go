package run

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/responsecontract"
	"github.com/wikey/chorus-review/internal/store"
)

// optionChoiceAcceptedAnswerV8 stores the logical operator response and
// selected work together before the answered event. JSON formatting is not retained.
type optionChoiceAcceptedAnswerV8 struct {
	CueSchema              string                         `json:"cue_schema"`
	InteractionRef         string                         `json:"interaction_ref"`
	Response               json.RawMessage                `json:"response"`
	PresentationRef        store.ContentRef               `json:"presentation_ref"`
	OptionsFrameRef        store.ContentRef               `json:"options_frame_ref"`
	OptionsInputOutcomeRef store.ContentRef               `json:"options_input_outcome_ref"`
	GenerationWaveRef      store.ContentRef               `json:"generation_wave_ref"`
	EvaluationWaveRef      *store.ContentRef              `json:"evaluation_wave_ref,omitempty"`
	AdmittedUnits          []deliberate.BriefOptionUnitV3 `json:"admitted_units,omitempty"`
}

func optionChoiceUnitAuthorityV3(brief optionChoiceBriefWireV3) []deliberate.OptionChoiceUnitV3 {
	units := make([]deliberate.OptionChoiceUnitV3, len(brief.Units))
	for i, unit := range brief.Units {
		allowed := map[string]bool{}
		for _, alias := range unit.SourceAliases {
			allowed[alias] = true
		}
		candidates := make([]string, 0, len(unit.Offers))
		for _, offer := range unit.Offers {
			candidates = append(candidates, offer.CandidateRef)
		}
		units[i] = deliberate.OptionChoiceUnitV3{UnitRef: unit.UnitRef, Candidates: candidates, AllowedSources: allowed}
	}
	return units
}

func optionChoiceOfferByCandidateV8(unit optionChoiceUnitV3, candidate string) (optionChoiceOfferV3, bool) {
	for _, offer := range unit.Offers {
		if offer.CandidateRef == candidate {
			return offer, true
		}
	}
	return optionChoiceOfferV3{}, false
}

// normalizeOptionChoiceSelectionsV8 joins the fresh choice to its presented
// work and offers. The authored answer ref is filled after the answer hash exists.
func normalizeOptionChoiceSelectionsV8(reader *store.Store, brief optionChoiceBriefWireV3, answer deliberate.OptionChoiceResponseV3Wire) ([]deliberate.BriefOptionUnitV3, error) {
	units := make([]deliberate.BriefOptionUnitV3, 0, len(answer.Selections))
	for i, choice := range answer.Selections {
		fact := brief.Units[i]
		work, err := readJSON[deliberate.ProblemOptionsInputV1](reader, fact.FrameContentRef)
		if err != nil {
			return nil, err
		}
		unit := deliberate.BriefOptionUnitV3{UnitRef: fact.UnitRef, UnitIndex: fact.UnitIndex, FrameContentRef: fact.FrameContentRef, WorkFrame: work}
		if choice.CandidateRef != nil {
			offer, ok := optionChoiceOfferByCandidateV8(fact, *choice.CandidateRef)
			if !ok {
				return nil, errors.New("selected Options choice has no presented offer")
			}
			unit.Solution = offer.Solution
			ref := offer.CandidateRef
			generator, evidence, assignment, authorship := offer.GenerationResultRef, offer.SelectedValueRef, offer.AssignmentRef, offer.Authorship
			unit.Origin = deliberate.BriefOptionOriginV3{Kind: "generated", CandidateRef: &ref, GenerationResultRef: &generator, SelectedValueRef: &evidence, AssignmentRef: &assignment, Authorship: &authorship, OperatorResponseRef: offer.OperatorResponseRef, EvaluationResultRefs: append([]store.ContentRef(nil), offer.EvaluationResultRefs...)}
			for _, score := range offer.Evaluations {
				unit.Origin.Evaluations = append(unit.Origin.Evaluations, deliberate.BriefOptionEvaluationV3{EvaluatorMemberRef: score.EvaluatorMemberRef, EvaluationResultRef: score.EvaluationResultRef, SelectedValueRef: score.SelectedValueRef, Authorship: score.Authorship, Classifications: score.Classifications, Rationale: score.Rationale})
			}
		} else {
			unit.Solution = *choice.Solution
			unit.Origin = deliberate.BriefOptionOriginV3{Kind: "authored", Preparation: choice.Preparation}
		}
		units = append(units, unit)
	}
	return units, nil
}

// prepareOperatorAnswer is the choice's private answer preparation. It runs the
// fresh checks against the presented Brief and the response schema that
// Brief names, normalizes the selections once, stores the normalized value
// and only then records interaction_answered.
func (optionChoiceRecordedBindingV8) prepareOperatorAnswer(reader *store.Store, state State, log ReducedRunLog, header cueHeader, original []byte) (preparedOperatorAnswer, error) {
	if len(original) > maxOperatorResponseBytes {
		return preparedOperatorAnswer{}, errors.New("Options choice exceeds accepted input limit")
	}
	prior := log.Interactions[header.InteractionRef]
	if !prior.Open || prior.Answer != nil || prior.Presented == nil || state.PendingInteraction == nil || *prior.Presented != state.PendingInteraction.Brief || prior.Presentation != "option_choice" || prior.Revision != int64(state.Run.Revision) {
		return preparedOperatorAnswer{}, errors.New("Options choice differs from immutable presentation")
	}
	brief, err := readJSON[optionChoiceBriefWireV3](reader, *prior.Presented)
	if err != nil {
		return preparedOperatorAnswer{}, err
	}
	// The presented Brief names its own response contract; those named bytes
	// are the schema this admission validates against. No captured
	// configuration or forward-schema resolution participates here.
	shape, err := readOperatorResponseSchema(reader, brief.ResponseSchema)
	if err != nil {
		return preparedOperatorAnswer{}, err
	}
	var mapping map[string]any
	if err = header.Response.Decode(&mapping); err != nil || mapping == nil {
		return preparedOperatorAnswer{}, errors.New("invalid Options choice response mapping")
	}
	raw, err := json.Marshal(mapping)
	if err != nil {
		return preparedOperatorAnswer{}, err
	}
	if _, err = responsecontract.Validate(shape, raw); err != nil {
		return preparedOperatorAnswer{}, fmt.Errorf("invalid Options choice: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var answer deliberate.OptionChoiceResponseV3Wire
	if err = decoder.Decode(&answer); err != nil || !slices.Contains(brief.Actions, answer.Action) {
		return preparedOperatorAnswer{}, errors.Join(errors.New("Options choice differs from advertised action"), err)
	}
	// The fresh semantic checks run against the presented offers exactly as
	// recorded in the Brief; no closed selected results are re-collected and
	// no admitted presentation bytes are re-proved here.
	if err = deliberate.ValidateOptionChoiceV3(answer, brief.OptionsFrameRef, optionChoiceUnitAuthorityV3(brief)); err != nil {
		return preparedOperatorAnswer{}, err
	}
	var admitted []deliberate.BriefOptionUnitV3
	if answer.Action == "select" {
		if log.CapturedGraphIdentity != RunChosenAnswersGraphIdentityV1 {
			return preparedOperatorAnswer{}, errUnsupportedLegacyBrief
		}
		if admitted, err = normalizeOptionChoiceSelectionsV8(reader, brief, answer); err != nil {
			return preparedOperatorAnswer{}, err
		}
	}
	value := optionChoiceAcceptedAnswerV8{CueSchema: header.CueSchema, InteractionRef: header.InteractionRef, Response: raw, PresentationRef: *prior.Presented, OptionsFrameRef: brief.OptionsFrameRef, OptionsInputOutcomeRef: brief.OptionsInputOutcomeRef, GenerationWaveRef: brief.GenerationWaveRef, EvaluationWaveRef: brief.EvaluationWaveRef, AdmittedUnits: admitted}
	encoded, err := json.Marshal(value)
	if err != nil {
		return preparedOperatorAnswer{}, err
	}
	return preparedOperatorAnswer{Canonical: encoded, Action: answer.Action, RootInput: false}, nil
}
