package run

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

type preparedFramingRecoveryRecordsV8 struct {
	Assignment                                AssignmentV1
	Decision                                  AssignmentDecisionV1
	Envelope                                  request.ExecutorRequestV8
	AssignmentWire, DecisionWire, RequestWire []byte
	AssignmentRef, DecisionRef, RequestRef    store.ContentRef
	Recovery                                  stageRecoveryAuthority
}

func framingRecoveryRecordRef(wire []byte) store.ContentRef {
	return store.ContentRef{BlobRef: fmt.Sprintf("sha256:%x", sha256.Sum256(wire)), ByteLength: int64(len(wire))}
}

// Preparation computes bytes and addresses only; recorded consumers still own permission.
func prepareFramingRecoveryRecordsV8(envelope request.ExecutorRequestV8, retry stageRetryV8, number int, at time.Time) (preparedFramingRecoveryRecordsV8, error) {
	fail := func(err error) (preparedFramingRecoveryRecordsV8, error) {
		return preparedFramingRecoveryRecordsV8{}, err
	}
	if number < 1 || retry.AnswerRef.BlobRef == "" || len(envelope.RequestSuffixParts) < 2 {
		return fail(errors.New("framing recovery lacks its new identity, answer or captured task"))
	}
	var taskPrefix, partPrefix string
	taskIndex := 1
	switch retry.Prior.StepRef {
	case "framing_ballots":
		taskPrefix, partPrefix = "framing-ballot", "ballot-task:"
	case "framing_counsel":
		taskPrefix, partPrefix = "framing-counsel", "counsel-task:"
	case "framing_questions":
		taskPrefix, partPrefix, taskIndex = "framing-question-generation", "question-generation-task:", 0
	default:
		return fail(errors.New("framing recovery lacks its native owning step"))
	}
	return prepareStageRecoveryRecordsV8(envelope, retry, number, at, taskPrefix, partPrefix, taskIndex)
}

// This leaf computes byte addresses only; its typed caller supplies identity spelling.
func prepareStageRecoveryRecordsV8(envelope request.ExecutorRequestV8, retry stageRetryV8, number int, at time.Time, taskPrefix, partPrefix string, taskIndex int) (preparedFramingRecoveryRecordsV8, error) {
	fail := func(err error) (preparedFramingRecoveryRecordsV8, error) {
		return preparedFramingRecoveryRecordsV8{}, err
	}
	if number < 1 || retry.AnswerRef.BlobRef == "" || taskPrefix == "" || partPrefix == "" || taskIndex < 0 || taskIndex >= len(envelope.RequestSuffixParts) {
		return fail(errors.New("recovery records lack their new identity, answer or captured task"))
	}
	assignment := retry.Prior
	priorID := assignment.AssignmentRef
	assignment.AssignmentRef = fmt.Sprintf("assignment-%06d", number)
	assignment.TaskRef = fmt.Sprintf("%s-%06d", taskPrefix, number)
	assignment.TargetPolicySource = "recovery_pin"
	assignment.ApprovedDownstreamPinRef = &retry.AnswerRef
	assignment.PredecessorAssignmentRef = &priorID
	assignment.AttemptNumber++
	assignmentWire, err := json.Marshal(assignment)
	if err != nil {
		return fail(err)
	}
	assignmentRef := framingRecoveryRecordRef(assignmentWire)
	decision := AssignmentDecisionV1{DecisionSchema: AssignmentDecisionArtifactV1, DecisionRef: fmt.Sprintf("decision-%06d", number), AssignmentRef: assignmentRef, Source: "operator_cue", Action: retry.Action, SelectedTargetRef: retry.Target.TargetRef, PredecessorAssignmentRef: &retry.PriorRef, AnswerRef: &retry.AnswerRef, OperatorInputRef: &retry.AnswerRef, CommittedAt: at.UTC().Format(time.RFC3339Nano)}
	decisionWire, err := json.Marshal(decision)
	if err != nil {
		return fail(err)
	}
	decisionRef := framingRecoveryRecordRef(decisionWire)
	envelope.AssignmentRef, envelope.AssignmentDecisionRef = assignmentRef, decisionRef
	envelope.Target, envelope.ResolvedTargetRef = retry.Target, retry.TargetRef
	envelope.RequestSuffixParts = slices.Clone(envelope.RequestSuffixParts)
	envelope.RequestSuffixParts[taskIndex].PartRef = partPrefix + assignment.TaskRef
	envelope.FreshInvocation = &request.FreshInvocation{FreshnessRef: retry.InteractionRef + ":" + assignment.AssignmentRef, CacheRead: false}
	wire, err := json.Marshal(envelope)
	if err != nil {
		return fail(err)
	}
	return preparedFramingRecoveryRecordsV8{
		Assignment: assignment, Decision: decision, Envelope: envelope,
		AssignmentWire: assignmentWire, DecisionWire: decisionWire, RequestWire: wire,
		AssignmentRef: assignmentRef, DecisionRef: decisionRef, RequestRef: framingRecoveryRecordRef(wire),
		Recovery: stageRecoveryAuthority{InteractionRef: retry.InteractionRef, Action: retry.Action, AnswerRef: retry.AnswerRef, OperatorInputRef: retry.AnswerRef, PredecessorAssignmentRef: retry.PriorRef, PredecessorAssignmentID: retry.Prior.AssignmentRef},
	}, nil
}

func (prepared preparedFramingRecoveryRecordsV8) commit(reader *store.Store) error {
	for _, blob := range []struct {
		wire []byte
		ref  store.ContentRef
	}{{prepared.AssignmentWire, prepared.AssignmentRef}, {prepared.DecisionWire, prepared.DecisionRef}, {prepared.RequestWire, prepared.RequestRef}} {
		ref, err := reader.PutBlob(blob.wire)
		if err != nil {
			return err
		}
		if ref != blob.ref {
			return errors.New("prepared framing recovery record address changed")
		}
	}
	return nil
}

func hydratePreparedCounselRecoveryV8(reader *store.Store, bundleRef, waveRef store.ContentRef, prepared preparedFramingRecoveryRecordsV8) (counselCallV8, error) {
	row := AssignmentState{AssignmentRef: prepared.Assignment.AssignmentRef, AssignmentArtifactRef: prepared.AssignmentRef, DecisionRef: &prepared.DecisionRef}
	call, err := hydrateCounselCallFromOwnerV8(reader, row, prepared.Assignment, prepared.Envelope, bundleRef, waveRef, &prepared.Recovery)
	if err != nil {
		return counselCallV8{}, err
	}
	return counselCallV8{call: call, envelope: prepared.Envelope, wire: prepared.RequestWire, requestRef: prepared.RequestRef}, nil
}

func hydratePreparedBallotRecoveryV8(reader *store.Store, bundleRef, waveRef store.ContentRef, prepared preparedFramingRecoveryRecordsV8) (ballotCallV8, error) {
	row := AssignmentState{AssignmentRef: prepared.Assignment.AssignmentRef, AssignmentArtifactRef: prepared.AssignmentRef, DecisionRef: &prepared.DecisionRef}
	call, err := hydrateBallotCallFromOwnerV8(reader, row, prepared.Assignment, prepared.Envelope, bundleRef, waveRef)
	if err != nil {
		return ballotCallV8{}, err
	}
	call.Recovery = &prepared.Recovery
	return ballotCallV8{call: call, envelope: prepared.Envelope, wire: prepared.RequestWire, requestRef: prepared.RequestRef}, nil
}
