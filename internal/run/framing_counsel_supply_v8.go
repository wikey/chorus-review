package run

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/responsecontract"
	"github.com/wikey/chorus-review/internal/store"
)

// Supply is only for one recorded failed call; the exact captured counsel
// request owns its schema, role, answer inventory and selected source roots.
func prepareCounselSupplyV8(reader *store.Store, state State, _ catalog.PreparedConfigurationV3, failure assignmentRecoveryFailure, action assignmentRecoveryActionV1) (preparedStageSupply, error) {
	if action.TargetRef != "" || !validPreparation(action.Preparation) || len(failure.AttemptRefs) == 0 {
		return preparedStageSupply{}, errors.New("counsel supply lacks advertised failed attempt")
	}
	data, e := readOperatorResponse(action.ResponsePath)
	if e != nil {
		return preparedStageSupply{}, e
	}
	digest := sha256.Sum256(data)
	if hex.EncodeToString(digest[:]) != action.ResponseSHA256 {
		return preparedStageSupply{}, errors.New("counsel supply digest mismatch")
	}
	attempt, e := readJSON[inferenceAttemptWire](reader, failure.AttemptRefs[len(failure.AttemptRefs)-1])
	if e != nil || attempt.AssignmentRef != failure.AssignmentContent || attempt.TargetRef != failure.CurrentTarget {
		return preparedStageSupply{}, errors.New("counsel supply lacks exact captured failed attempt")
	}
	wire, e := reader.ReadBlob(attempt.RequestRef)
	if e != nil {
		return preparedStageSupply{}, e
	}
	source, e := request.DecodeCapturedExecutorRequestV8(wire)
	if e != nil {
		return preparedStageSupply{}, e
	}
	step := stepByRef(&state, "framing_counsel")
	if step == nil || step.Status != "awaiting_input" {
		return preparedStageSupply{}, errors.New("counsel supply lacks pending step")
	}
	if len(source.RequestSuffixParts) < 2 || len(source.ResponseContract.CanonicalSchema) == 0 {
		return preparedStageSupply{}, errors.New("counsel supply lacks its captured task or response schema")
	}
	var task request.CounselTaskInput
	if e = json.Unmarshal(source.RequestSuffixParts[1].Content, &task); e != nil {
		return preparedStageSupply{}, e
	}
	if task.Findings == nil {
		return preparedStageSupply{}, errors.New("counsel supply lacks its recorded finding inventory")
	}
	if task.OwnBallot == nil {
		return preparedStageSupply{}, errors.New("counsel supply lacks its recorded role-local ballot task")
	}
	_, admitted, semantic := counselResponseParsersV8(task, source.ResponseContract.CanonicalSchema)
	result := preparedStageSupply{Exact: data, RequestRef: attempt.RequestRef, Contract: source.ResponseContract}
	if _, e = responsecontract.Validate(source.ResponseContract.CanonicalSchema, data); e != nil {
		// This reader has always reported its schema diagnosis, which names the
		// violated field rather than echoing the supplied value.
		result.Rejected, result.RejectionReason = true, e.Error()
		return result, nil
	}
	if e = checkExactOperatorResponse(data, true); e != nil {
		exactResponseRejection(&result, e)
		return result, nil
	}
	portfolio, e := admitted(data)
	if e != nil {
		result.Rejected, result.RejectionReason = true, e.Error()
		return result, nil
	}
	if e = semantic(portfolio); e != nil {
		result.Rejected, result.RejectionReason = true, e.Error()
		return result, nil
	}
	result.Parsed = portfolio
	result.Structured, e = json.Marshal(portfolio)
	return result, e
}
