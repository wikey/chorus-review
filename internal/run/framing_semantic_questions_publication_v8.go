package run

import (
	"github.com/wikey/chorus-review/internal/store"
)

const semanticQuestionPresentationV1 = "chorus-review.semantic-question-presentation.v1"
const framingQuestionsBriefTypeV1 = "chorus-review.framing-questions-brief.v1"

type semanticQuestionPresentationWireV1 struct {
	Schema                string           `json:"presentation_schema"`
	QuestionnaireRef      store.ContentRef `json:"questionnaire_ref"`
	BallotWaveRef         store.ContentRef `json:"ballot_wave_ref"`
	PresentedQuestionRefs []string         `json:"presented_question_refs"`
}

type semanticQuestionBriefV1 struct {
	Schema         string                             `json:"schema"`
	InteractionRef string                             `json:"interaction_ref"`
	StageRef       string                             `json:"stage_ref"`
	StepRef        string                             `json:"step_ref"`
	Family         string                             `json:"family"`
	Actions        []string                           `json:"actions"`
	DisplayPrompt  store.ContentRef                   `json:"display_prompt"`
	ResponseSchema store.ContentRef                   `json:"response_schema"`
	Facts          semanticQuestionPresentationWireV1 `json:"facts"`
}
