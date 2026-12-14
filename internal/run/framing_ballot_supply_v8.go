package run

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/responsecontract"
	"github.com/wikey/chorus-review/internal/store"
)

// Validate an operator's exact raw ballot against the captured failed call;
// an invalid supplied response is rejected before any accepted Cue publication.
func prepareRawBallotSupplyV8(reader *store.Store, state State, _ catalog.PreparedConfigurationV3, failure assignmentRecoveryFailure, action assignmentRecoveryActionV1) (preparedStageSupply, error) {
	if action.TargetRef != "" || !validPreparation(action.Preparation) || len(failure.AttemptRefs) == 0 {
		return preparedStageSupply{}, errors.New("ballot supply lacks advertised failed attempt")
	}
	data, e := readOperatorResponse(action.ResponsePath)
	if e != nil {
		return preparedStageSupply{}, e
	}
	digest := sha256.Sum256(data)
	if hex.EncodeToString(digest[:]) != action.ResponseSHA256 {
		return preparedStageSupply{}, errors.New("ballot supply digest mismatch")
	}
	attempt, e := readJSON[inferenceAttemptWire](reader, failure.AttemptRefs[len(failure.AttemptRefs)-1])
	if e != nil || attempt.AssignmentRef != failure.AssignmentContent || attempt.TargetRef != failure.CurrentTarget {
		return preparedStageSupply{}, errors.New("ballot supply lacks captured failed attempt")
	}
	wire, e := reader.ReadBlob(attempt.RequestRef)
	if e != nil {
		return preparedStageSupply{}, e
	}
	source, e := request.DecodeCapturedExecutorRequestV8(wire)
	if e != nil {
		return preparedStageSupply{}, e
	}
	step := stepByRef(&state, "framing_ballots")
	if step == nil || step.Status != "awaiting_input" {
		return preparedStageSupply{}, errors.New("ballot supply lacks pending step")
	}
	if len(source.RequestSuffixParts) < 2 || len(source.ResponseContract.CanonicalSchema) == 0 {
		return preparedStageSupply{}, errors.New("ballot supply lacks its captured task or response schema")
	}
	var task struct {
		FindingRefs []string              `json:"finding_refs"`
		Limits      *catalog.BallotLimits `json:"member_ballot_limits"`
	}
	if e = json.Unmarshal(source.RequestSuffixParts[1].Content, &task); e != nil {
		return preparedStageSupply{}, e
	}
	if task.FindingRefs == nil || task.Limits == nil {
		return preparedStageSupply{}, errors.New("ballot supply lacks recorded findings or whole-ballot limits")
	}
	result := preparedStageSupply{Exact: data, RequestRef: attempt.RequestRef, Contract: source.ResponseContract}
	if _, e = responsecontract.Validate(source.ResponseContract.CanonicalSchema, data); e != nil {
		result.Rejected = true
		return result, nil
	}
	if e = checkExactOperatorResponse(data, true); e != nil {
		exactResponseRejection(&result, e)
		return result, nil
	}
	ballot, e := deliberate.DecodeAdmittedRawFindingBallot(data, task.FindingRefs, task.Limits.MaxMajorEffortSelections, task.Limits.MaxBoundaryAmendments)
	if e != nil {
		result.Rejected = true
		return result, nil
	}
	result.Parsed = ballot
	result.Structured, e = json.Marshal(ballot)
	return result, e
}
