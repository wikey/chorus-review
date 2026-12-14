package run

import (
	"errors"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
)

// All fresh Counsel responses use the captured task and schema. Decoding binds
// support aliases once. The semantic callback checks the resulting typed value.
func counselAdmissionCallbacksV8(task request.CounselTaskInput, schema []byte) (func([]byte) (any, error), func(any) error) {
	raw, _, semantic := counselResponseParsersV8(task, schema)
	return raw, semantic
}

func counselResponseParsersV8(task request.CounselTaskInput, schema []byte) (raw, admitted func([]byte) (any, error), semantic func(any) error) {
	findings := make([]string, len(task.Findings))
	for i, item := range task.Findings {
		findings[i] = item.Finding.StableFindingRef
	}
	raw = func(body []byte) (any, error) {
		return deliberate.DecodeProblemCounselV2(body, schema, task.SupportAliases)
	}
	admitted = func(body []byte) (any, error) {
		return deliberate.DecodeAdmittedProblemCounselV2(body, schema, task.SupportAliases)
	}
	semantic = func(value any) error {
		payload, ok := value.(deliberate.ProblemCounselV2)
		if !ok {
			return errors.New("counsel result lacks admitted typed payload")
		}
		return deliberate.ValidateAdmittedProblemCounselV2(payload, findings, task.PriorityLimits)
	}
	return raw, admitted, semantic
}
