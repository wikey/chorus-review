package run

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/responsecontract"
	"github.com/wikey/chorus-review/internal/store"
)

func prepareSemanticQuestionSupplyV8(reader *store.Store, state State, failure assignmentRecoveryFailure, action assignmentRecoveryActionV1) (preparedStageSupply, error) {
	if action.TargetRef != "" || !validPreparation(action.Preparation) || len(failure.AttemptRefs) == 0 {
		return preparedStageSupply{}, errors.New("Questions supply lacks advertised failed attempt")
	}
	data, err := readOperatorResponse(action.ResponsePath)
	if err != nil {
		return preparedStageSupply{}, err
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != action.ResponseSHA256 {
		return preparedStageSupply{}, errors.New("Questions supply digest mismatch")
	}
	attempt, err := readJSON[inferenceAttemptWire](reader, failure.AttemptRefs[len(failure.AttemptRefs)-1])
	if err != nil || attempt.AssignmentRef != failure.AssignmentContent || attempt.TargetRef != failure.CurrentTarget {
		return preparedStageSupply{}, errors.New("Questions supply lacks exact captured failed attempt")
	}
	raw, err := reader.ReadBlob(attempt.RequestRef)
	if err != nil {
		return preparedStageSupply{}, err
	}
	source, err := request.DecodeCapturedExecutorRequestV8(raw)
	if err != nil {
		return preparedStageSupply{}, err
	}
	step := stepByRef(&state, "framing_questions")
	if step == nil || step.Status != "awaiting_input" {
		return preparedStageSupply{}, errors.New("Questions supply lacks pending step")
	}
	if len(source.RequestSuffixParts) == 0 || len(source.ResponseContract.CanonicalSchema) == 0 {
		return preparedStageSupply{}, errors.New("Questions supply lacks captured task or response schema")
	}
	var task request.SemanticQuestionsTaskInput
	if err = json.Unmarshal(source.RequestSuffixParts[0].Content, &task); err != nil {
		return preparedStageSupply{}, err
	}
	_, admitted, semantic := semanticQuestionResponseParsersV8(task, source.ResponseContract.CanonicalSchema)
	result := preparedStageSupply{Exact: data, RequestRef: attempt.RequestRef, Contract: source.ResponseContract}
	if _, err = responsecontract.Validate(source.ResponseContract.CanonicalSchema, data); err != nil {
		// This reader has always reported its schema diagnosis, which names the
		// violated field rather than echoing the supplied value.
		result.Rejected, result.RejectionReason = true, err.Error()
		return result, nil
	}
	if err = checkExactOperatorResponse(data, true); err != nil {
		exactResponseRejection(&result, err)
		return result, nil
	}
	value, err := admitted(data)
	if err != nil {
		result.Rejected, result.RejectionReason = true, err.Error()
		return result, nil
	}
	if err = semantic(value); err != nil {
		result.Rejected, result.RejectionReason = true, err.Error()
		return result, nil
	}
	result.Parsed = value
	result.Structured, err = json.Marshal(value)
	return result, err
}
