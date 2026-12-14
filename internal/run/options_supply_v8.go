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

// Validate exact operator bytes with the *failed request's* canonical schema
// and selected semantic input, before committing any run-owned content.
func prepareOptionsSupplyV8(reader *store.Store, failure assignmentRecoveryFailure, action assignmentRecoveryActionV1) (preparedStageSupply, error) {
	if action.TargetRef != "" || !validPreparation(action.Preparation) || len(failure.AttemptRefs) == 0 {
		return preparedStageSupply{}, errors.New("Options supply lacks a failed selected request")
	}
	data, e := readOperatorResponse(action.ResponsePath)
	if e != nil {
		return preparedStageSupply{}, e
	}
	digest := sha256.Sum256(data)
	if hex.EncodeToString(digest[:]) != action.ResponseSHA256 {
		return preparedStageSupply{}, errors.New("Options supply digest differs from submitted operator response")
	}
	attempt, e := readJSON[inferenceAttemptWire](reader, failure.AttemptRefs[0])
	if e != nil {
		return preparedStageSupply{}, e
	}
	wire, e := reader.ReadBlob(attempt.RequestRef)
	if e != nil {
		return preparedStageSupply{}, e
	}
	source, e := request.DecodeCapturedExecutorRequestV8(wire)
	if e != nil {
		return preparedStageSupply{}, e
	}
	if len(source.RequestSuffixParts) < 2 {
		return preparedStageSupply{}, errors.New("Options supply lacks its captured task")
	}
	if len(source.ResponseContract.CanonicalSchema) == 0 {
		return preparedStageSupply{}, errors.New("Options supply lacks its captured response schema")
	}
	result := preparedStageSupply{Exact: data, RequestRef: attempt.RequestRef, Contract: source.ResponseContract}
	if _, e = responsecontract.Validate(source.ResponseContract.CanonicalSchema, data); e != nil {
		result.Rejected = true
		return result, nil
	}
	if e = checkExactOperatorResponse(data, false); e != nil {
		exactResponseRejection(&result, e)
		return result, nil
	}
	var parse func([]byte) (any, error)
	var semantic func(any) error
	switch failure.Assignment.StepRef {
	case "options_generate":
		if source.ResponseContract.ModelCallBinding == nil || source.ResponseContract.ModelCallBinding.ContextRef == "" {
			return preparedStageSupply{}, errors.New("Options supply lacks its captured generation context")
		}
		var input request.OptionsGenerationInputV8
		if e = json.Unmarshal(source.RequestSuffixParts[1].Content, &input); e != nil {
			return preparedStageSupply{}, e
		}
		parse, semantic = optionsGenerationParsersV8(source.ResponseContract.CanonicalSchema, source.ResponseContract.ModelCallBinding.ContextRef, input)
	case "options_evaluate":
		var input request.OptionsEvaluationInputV8
		if e = json.Unmarshal(source.RequestSuffixParts[1].Content, &input); e != nil {
			return preparedStageSupply{}, e
		}
		parse, semantic = optionsEvaluationParsersV8(source.ResponseContract.CanonicalSchema, input)
	default:
		return preparedStageSupply{}, errors.New("Options supply has unknown selected stage")
	}
	parsed, e := parse(data)
	if e != nil {
		result.Rejected = true
		return result, nil
	}
	if e = semantic(parsed); e != nil {
		result.Rejected = true
		return result, nil
	}
	result.Parsed = parsed
	result.Structured, e = json.Marshal(parsed)
	return result, e
}
