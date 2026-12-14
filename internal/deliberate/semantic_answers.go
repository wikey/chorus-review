package deliberate

import (
	"fmt"
	"strings"

	"github.com/wikey/chorus-review/internal/responsecontract"
	"github.com/wikey/chorus-review/internal/store"
)

const FramingTextAnswersV1Schema = "chorus-review.framing-text-answers.v1"

const SemanticAnswerPacketV1Schema = "chorus-review.semantic-answer-packet.v1"

// SemanticTextAnswer is one presented question and its substantive answer.
// The text is carried verbatim, including leading and trailing whitespace,
// multiple lines and any offered-outcome wording. No stance, decisiveness or
// selected-direction classification is introduced.
type SemanticTextAnswer struct {
	QuestionRef string `json:"question_ref"`
	Text        string `json:"text"`
}

// SemanticAnswersResponseV1 is the operator's answer to the presented
// questionnaire, or a stop that ends it. Continue answers exactly the
// presented question set once each in supplied order. Stop carries no answers.
type SemanticAnswersResponseV1 struct {
	ResponseSchema   string               `json:"response_schema"`
	Action           string               `json:"action"`
	QuestionnaireRef store.ContentRef     `json:"questionnaire_ref"`
	Answers          []SemanticTextAnswer `json:"answers,omitzero"`
}

// SemanticAnswerPacketV1 records the presented identities and verbatim answers.
// Callers bind the current interaction at fresh admission and use its logged
// answer for later publication. Readers project this typed value rather than
// repeating admission or reconstructing answers from offered-outcome keys.
type SemanticAnswerPacketV1 struct {
	PacketSchema          string               `json:"packet_schema"`
	QuestionnaireRef      store.ContentRef     `json:"questionnaire_ref"`
	PresentedQuestionRefs []string             `json:"presented_question_refs"`
	Answers               []SemanticTextAnswer `json:"answers,omitzero"`
}

// DecodeSemanticAnswers admits one operator answer response against the
// captured schema exactly once. It binds the response to the actual captured
// questionnaire and the presented question set: continue answers every
// presented identity once each with nonblank verbatim text, in supplied order
// rather than presentation order, and stop refuses a hidden nonempty answer
// set. It does not trim, sort, classify or translate any supplied text, and no
// second parser engine or live source read occurs.
func DecodeSemanticAnswers(data, schema []byte, questionnaire store.ContentRef, presented []string) (SemanticAnswersResponseV1, error) {
	var value SemanticAnswersResponseV1
	if err := ValidateFramingJSON(data); err != nil {
		return SemanticAnswersResponseV1{}, err
	}
	if err := framingUnicodeEscapes(data); err != nil {
		return SemanticAnswersResponseV1{}, fmt.Errorf("semantic answer text: %w", err)
	}
	if err := responsecontract.Decode(schema, data, &value); err != nil {
		return SemanticAnswersResponseV1{}, err
	}
	if value.QuestionnaireRef != questionnaire {
		return SemanticAnswersResponseV1{}, fmt.Errorf("semantic answers do not answer the presented questionnaire")
	}
	answered := make(map[string]bool, len(presented))
	for _, answer := range value.Answers {
		if strings.TrimSpace(answer.QuestionRef) == "" {
			return SemanticAnswersResponseV1{}, fmt.Errorf("semantic answer question_ref must contain nonblank text")
		}
		if strings.TrimSpace(answer.Text) == "" {
			return SemanticAnswersResponseV1{}, fmt.Errorf("semantic answer to %q must contain nonblank text", answer.QuestionRef)
		}
		if answered[answer.QuestionRef] {
			return SemanticAnswersResponseV1{}, fmt.Errorf("semantic answers repeat question %q", answer.QuestionRef)
		}
		answered[answer.QuestionRef] = true
	}
	switch value.Action {
	case "continue":
		asked := make(map[string]bool, len(presented))
		for _, ref := range presented {
			asked[ref] = true
		}
		for _, answer := range value.Answers {
			if !asked[answer.QuestionRef] {
				return SemanticAnswersResponseV1{}, fmt.Errorf("semantic answers include unasked question %q", answer.QuestionRef)
			}
		}
		for _, ref := range presented {
			if !answered[ref] {
				return SemanticAnswersResponseV1{}, fmt.Errorf("semantic answers lack presented question %q", ref)
			}
		}
	case "stop":
		if len(value.Answers) != 0 {
			return SemanticAnswersResponseV1{}, fmt.Errorf("stopped questionnaire also carries a nonempty answer set")
		}
	default:
		return SemanticAnswersResponseV1{}, fmt.Errorf("semantic answer action %q is neither continue nor stop", value.Action)
	}
	return value, nil
}
