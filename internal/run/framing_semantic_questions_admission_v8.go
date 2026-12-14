package run

import (
	"errors"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
)

func semanticQuestionAdmissionCallbacksV8(task request.SemanticQuestionsTaskInput, schema []byte) (func([]byte) (any, error), func(any) error) {
	raw, _, semantic := semanticQuestionResponseParsersV8(task, schema)
	return raw, semantic
}

func semanticQuestionResponseParsersV8(task request.SemanticQuestionsTaskInput, schema []byte) (raw, admitted func([]byte) (any, error), semantic func(any) error) {
	findings := make([]string, len(task.Findings))
	for i, item := range task.Findings {
		findings[i] = item.Finding.StableFindingRef
	}
	ballots := task.BallotBindings()
	raw = func(body []byte) (any, error) {
		return deliberate.DecodeSemanticQuestions(body, schema, task.SupportAliases, ballots)
	}
	admitted = func(body []byte) (any, error) {
		return deliberate.DecodeAdmittedSemanticQuestions(body, schema, task.SupportAliases, ballots)
	}
	semantic = func(value any) error {
		payload, ok := value.(deliberate.SemanticQuestionsV1)
		if !ok {
			return errors.New("Questions result lacks admitted typed payload")
		}
		return deliberate.ValidateAdmittedSemanticQuestions(payload, findings)
	}
	return raw, admitted, semantic
}
