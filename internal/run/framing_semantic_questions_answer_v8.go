package run

import (
	"encoding/json"
	"errors"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/store"
	"slices"
)

const semanticQuestionOutcomeV1 = "chorus-review.semantic-question-outcome.v1"

type semanticQuestionOutcomeWireV1 struct {
	Schema          string           `json:"outcome_schema"`
	InteractionRef  string           `json:"interaction_ref"`
	AnswerRef       store.ContentRef `json:"answer_ref"`
	PresentationRef store.ContentRef `json:"presentation_ref"`
	Action          string           `json:"action"`
	ResultRefs      []ArtifactRef    `json:"result_refs"`
	Result          string           `json:"result"`
}

type semanticQuestionAcceptedCueV1 struct {
	CueSchema      string                               `json:"cue_schema"`
	InteractionRef string                               `json:"interaction_ref"`
	Response       deliberate.SemanticAnswersResponseV1 `json:"response"`
}

func (semanticAnswersRecordedBindingV8) prepareOperatorAnswer(reader *store.Store, state State, log ReducedRunLog, header cueHeader, original []byte) (preparedOperatorAnswer, error) {
	if len(original) > maxOperatorResponseBytes {
		return preparedOperatorAnswer{}, errors.New("Questions answer exceeds accepted cue limit")
	}
	prior := log.Interactions[header.InteractionRef]
	step := stepByRef(&state, "framing_questions")
	if state.PendingInteraction == nil || step == nil || step.Status != "awaiting_input" || !prior.Open || prior.Answer != nil || prior.Presented == nil || *prior.Presented != state.PendingInteraction.Brief || prior.Presentation != "framing_questions" || prior.Revision != int64(state.Run.Revision) {
		return preparedOperatorAnswer{}, errors.New("Questions cue differs from its current presentation")
	}
	brief, err := readJSON[semanticQuestionBriefV1](reader, *prior.Presented)
	if err != nil {
		return preparedOperatorAnswer{}, err
	}
	shape, err := readOperatorResponseSchema(reader, brief.ResponseSchema)
	if err != nil {
		return preparedOperatorAnswer{}, err
	}
	var value map[string]any
	if err = header.Response.Decode(&value); err != nil || value == nil {
		return preparedOperatorAnswer{}, errors.New("invalid Questions response mapping")
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return preparedOperatorAnswer{}, err
	}
	response, err := deliberate.DecodeSemanticAnswers(raw, shape, brief.Facts.QuestionnaireRef, brief.Facts.PresentedQuestionRefs)
	if err != nil {
		return preparedOperatorAnswer{}, err
	}
	if !slices.Contains(brief.Actions, response.Action) {
		return preparedOperatorAnswer{}, errors.New("Questions action is not advertised")
	}
	canonical, err := json.Marshal(semanticQuestionAcceptedCueV1{header.CueSchema, header.InteractionRef, response})
	if err != nil {
		return preparedOperatorAnswer{}, err
	}
	return preparedOperatorAnswer{Canonical: canonical, Action: response.Action}, nil
}
