package run

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"unicode/utf8"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/responsecontract"
	"github.com/wikey/chorus-review/internal/review"
	"github.com/wikey/chorus-review/internal/store"
)

// preparedStageSupply is transient. In particular, a rejected response is
// never installed into the content store by preparation.
type preparedStageSupply struct {
	Exact, Structured []byte
	Parsed            any
	RequestRef        store.ContentRef
	Contract          request.ResponseContract
	Rejected          bool
	RejectionReason   string
	// DuplicateMember is the one approved exact-file refusal cause. It is
	// transient and becomes an ordinary recorded interaction rejection.
	DuplicateMember bool
}

// duplicateOperatorResponse is the fixed non-echoing diagnostic for a
// complete operator body with a repeated decoded member name. It carries no
// key text, value or input bytes.
const duplicateOperatorResponse = "operator response contains a duplicate JSON member name"

// checkExactOperatorResponse applies only the guards the failed route already
// owns, then the shared duplicate check. Strict Framing routes keep their UTF-8
// precedence; a tolerant route gains no encoding refusal. Bound, digest,
// authority and schema failures are earlier by construction.
func checkExactOperatorResponse(data []byte, utf8Strict bool) error {
	if utf8Strict && !utf8.Valid(data) {
		return errFramingUTF8
	}
	if errors.Is(responsecontract.CheckExactResponseJSON(data), responsecontract.ErrDuplicateResponseMember) {
		return responsecontract.ErrDuplicateResponseMember
	}
	return nil
}

func exactResponseRejection(result *preparedStageSupply, err error) {
	result.Rejected = true
	if errors.Is(err, responsecontract.ErrDuplicateResponseMember) {
		result.DuplicateMember = true
		result.RejectionReason = duplicateOperatorResponse
	}
}

// prepareStageSupply checks the operator's exact bytes using the *stage's*
// captured parser and semantic validator. It only reads existing inputs. A
// rejected parse is distinct from an invalid action: the former will be a
// single interaction rejection at the T022 commit boundary, while the latter
// changes nothing.
func prepareStageSupply(reader *store.Store, state State, prepared catalog.Prepared, failure assignmentRecoveryFailure, action assignmentRecoveryActionV1) (preparedStageSupply, error) {
	return prepareStageSupplyWithRoute(reader, state, prepared, failure, action, request.DecodeExecutorRequest, func(ref string, projections []string) bool { return targetSupports(prepared, ref, projections) })
}
func prepareStageSupplyV8(reader *store.Store, state State, p catalog.PreparedConfigurationV3, failure assignmentRecoveryFailure, action assignmentRecoveryActionV1) (preparedStageSupply, error) {
	if failure.Assignment.StepRef == "framing_ballots" && failure.Assignment.StageRef == "framing" {
		return prepareRawBallotSupplyV8(reader, state, p, failure, action)
	}
	if failure.Assignment.StepRef == "framing_counsel" && failure.Assignment.StageRef == "framing" {
		return prepareCounselSupplyV8(reader, state, p, failure, action)
	}
	if failure.Assignment.StepRef == "framing_questions" && failure.Assignment.StageRef == "framing" {
		return prepareSemanticQuestionSupplyV8(reader, state, failure, action)
	}
	if failure.Assignment.StageRef != "review" {
		return preparedStageSupply{}, errors.New("v8 operator supply has no supported stage")
	}
	supports := func(ref string, projections []string) bool {
		for _, target := range p.CapturedTargets {
			if target.TargetRef != ref {
				continue
			}
			for _, projection := range projections {
				found := false
				for _, supported := range target.SupportedProjectionRefs {
					if supported == projection {
						found = true
						break
					}
				}
				if !found {
					return false
				}
			}
			return true
		}
		return false
	}
	return prepareStageSupplyWithRoute(reader, state, catalog.Prepared{}, failure, action, request.DecodeExecutorRequestV8, supports)
}
func prepareStageSupplyWithRoute(reader *store.Store, state State, prepared catalog.Prepared, failure assignmentRecoveryFailure, action assignmentRecoveryActionV1, decode func([]byte) (request.ExecutorRequestV3, error), supports func(string, []string) bool) (preparedStageSupply, error) {
	if action.TargetRef != "" || !validPreparation(action.Preparation) {
		return preparedStageSupply{}, errors.New("invalid operator response action")
	}
	data, err := readOperatorResponse(action.ResponsePath)
	if err != nil {
		return preparedStageSupply{}, err
	}
	sum := sha256.Sum256(data)
	if action.ResponseSHA256 != hex.EncodeToString(sum[:]) {
		return preparedStageSupply{}, errors.New("operator response digest mismatch")
	}
	if len(failure.AttemptRefs) == 0 {
		return preparedStageSupply{}, errors.New("source attempt missing")
	}
	requestRef := store.ContentRef{}
	if failure.Assignment.StageRef == "review" {
		attempt, readErr := readJSON[reviewAttemptWire](reader, failure.AttemptRefs[len(failure.AttemptRefs)-1])
		if readErr != nil || attempt.AssignmentRef != failure.AssignmentContent || attempt.TargetRef != failure.CurrentTarget {
			return preparedStageSupply{}, errors.New("Review supply differs from its captured failed call")
		}
		if !supports(attempt.TargetRef, failure.Assignment.RequiredDownstreamProjectionRefs) {
			return preparedStageSupply{}, errors.New("Review supply captured route cannot serve required downstream projections")
		}
		requestRef = attempt.RequestRef
	} else {
		attempt, readErr := readJSON[inferenceAttemptWire](reader, failure.AttemptRefs[len(failure.AttemptRefs)-1])
		if readErr != nil {
			return preparedStageSupply{}, readErr
		}
		requestRef = attempt.RequestRef
	}
	raw, err := reader.ReadBlob(requestRef)
	if err != nil {
		return preparedStageSupply{}, err
	}
	source, err := decode(raw)
	if err != nil {
		return preparedStageSupply{}, errors.New("source request invalid")
	}
	if source.ResponseContract.ModelCallBinding == nil {
		return preparedStageSupply{}, errors.New("operator response lacks captured model-call binding")
	}
	result := preparedStageSupply{Exact: data, RequestRef: requestRef, Contract: source.ResponseContract}
	if _, err = responsecontract.Validate(source.ResponseContract.CanonicalSchema, data); err != nil {
		result.Rejected = true
		return result, nil
	}
	if err = checkExactOperatorResponse(data, failure.Assignment.StageRef != "review"); err != nil {
		exactResponseRejection(&result, err)
		return result, nil
	}
	if failure.Assignment.StageRef == "review" {
		fact, parsed := review.Decode(data)
		if !fact.Parsed || parsed == nil {
			result.Rejected = true
			return result, nil
		}
		result.Parsed = *parsed
	} else {
		parse, parseErr := parserForStageArtifact(responseArtifactForTask(failure.Assignment.TaskRef))
		if parseErr != nil {
			return preparedStageSupply{}, parseErr
		}
		result.Parsed, err = parse(data)
		if err != nil {
			result.Rejected = true
			return result, nil
		}
		if err = validateStageOperatorSemantic(reader, state, prepared, failure, result.Parsed); err != nil {
			result.Rejected = true
			return result, nil
		}
	}
	result.Structured, err = json.Marshal(result.Parsed)
	if err != nil {
		return preparedStageSupply{}, err
	}
	return result, nil
}

type preparedStageSupplyCommit struct {
	Admitted admittedStageOperatorResponse
	Policy   []byte
}

func prepareStageSupplyAdmission(interaction string, supplied preparedRecoverySupply) (preparedStageSupplyCommit, error) {
	value := supplied.Value
	if value.Rejected || value.Contract.ModelCallBinding == nil || len(value.Structured) == 0 {
		return preparedStageSupplyCommit{}, errors.New("unaccepted operator supply cannot commit")
	}
	binding := value.Contract.ModelCallBinding
	policyRef := framingRecoveryRecordRef(binding.SemanticPolicy)
	exactRef := framingRecoveryRecordRef(value.Exact)
	structuredRef := framingRecoveryRecordRef(value.Structured)
	fact := ModelCallAdmissionV1{AdmissionSchema: ModelCallAdmissionArtifactV1, AttemptID: "operator-" + interaction + "-" + supplied.Failure.Assignment.TaskRef, RequestRef: value.RequestRef, DesignatedContentRef: &exactRef, BindingRef: binding.BindingRef, ContextRef: binding.ContextRef, SemanticPolicyRef: binding.SemanticPolicyRef, Authorship: "operator", GenerationStatus: "not_observed", CanonicalStatus: "accepted", SemanticStatus: "accepted", Outcome: "accepted", StructuredValueRef: &structuredRef}
	if err := validateModelCallAdmission(fact); err != nil {
		return preparedStageSupplyCommit{}, err
	}
	parseFactValue := any(map[string]any{"parsed": true, "item_count": stageItemCount(value.Parsed), "outcome": "accepted"})
	if supplied.Failure.Assignment.StageRef == "review" {
		parsed, ok := value.Parsed.(review.Response)
		if !ok {
			return preparedStageSupplyCommit{}, errors.New("Review supply lacks accepted parsed findings")
		}
		parseFactValue = review.ParseFact{SchemaVersion: 1, Parsed: true, ParsedEmpty: len(parsed.Findings) == 0, FindingCount: len(parsed.Findings)}
	}
	parseFact, err := json.Marshal(parseFactValue)
	if err != nil {
		return preparedStageSupplyCommit{}, err
	}
	admitted := admittedStageOperatorResponse{Prior: supplied.Failure, Action: supplied.Action, Exact: value.Exact, Structured: value.Structured, ParseFact: parseFact, Parsed: value.Parsed, Admission: modelCallAdmissionResult{Fact: fact, Value: value.Parsed, PolicyContentRef: policyRef}}
	return preparedStageSupplyCommit{Admitted: admitted, Policy: binding.SemanticPolicy}, nil
}

func (prepared preparedStageSupplyCommit) commit(reader *store.Store) (admittedStageOperatorResponse, error) {
	for _, wire := range [][]byte{prepared.Policy, prepared.Admitted.Exact, prepared.Admitted.Structured} {
		if _, err := reader.PutBlob(wire); err != nil {
			return admittedStageOperatorResponse{}, err
		}
	}
	return prepared.Admitted, nil
}

// commitStageSupply materializes only previously prepared, accepted exact and
// parsed bytes. It does not reopen the operator path or rerun the stage parser.
func commitStageSupply(reader *store.Store, interaction string, supplied preparedRecoverySupply) (admittedStageOperatorResponse, error) {
	prepared, err := prepareStageSupplyAdmission(interaction, supplied)
	if err != nil {
		return admittedStageOperatorResponse{}, err
	}
	return prepared.commit(reader)
}
