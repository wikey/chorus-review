package run

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

// These are private record/hydration units, not native dispatch or cleanup proof.
func framingRecoveryPreparationOperands(t *testing.T) (request.ExecutorRequestV8, stageRetryV8, time.Time) {
	t.Helper()
	task, err := json.Marshal(capturedBallotTaskV8{FindingRefs: []string{}, Limits: &catalog.BallotLimits{}})
	if err != nil {
		t.Fatal(err)
	}
	ref := framingRecoveryRecordRef([]byte("captured operand"))
	prior := AssignmentV1{AssignmentSchema: AssignmentArtifactV1, AssignmentRef: "assignment-000007", StageRef: "framing", StepRef: "framing_ballots", TaskRef: "framing-ballot-000007", RoleID: "reviewer", AttemptNumber: 2, CompatibleRegistryTargetRefs: []string{"current", "alternate"}}
	envelope := request.ExecutorRequestV8{SchemaVersion: 8, RequestSchema: request.ExecutorRequestSchemaV8, Target: catalog.ResolvedTarget{TargetRef: "current"}, ResolvedTargetRef: ref, AssignmentRef: ref, AssignmentDecisionRef: ref, RequestSuffixParts: []request.PartV2{{PartRef: "role", Content: []byte("role")}, {PartRef: "ballot-task:framing-ballot-000007", Content: task}}, ResponseContract: request.ResponseContract{ArtifactType: "ballot-contract", CanonicalSchema: []byte(`{}`), ModelCallBinding: &request.ModelCallContextBinding{ContextRef: catalog.ContextFramingRawBallot}}}
	retry := stageRetryV8{InteractionRef: "interaction-000003", Action: "retry_same_target", AnswerRef: framingRecoveryRecordRef([]byte("answer")), PriorRef: ref, Prior: prior, Target: envelope.Target, TargetRef: envelope.ResolvedTargetRef}
	return envelope, retry, time.Unix(123, 456).In(time.FixedZone("fixture", 3600))
}

func TestFramingRecoveryRecordPreparationIsPrivate(t *testing.T) {
	envelope, retry, at := framingRecoveryPreparationOperands(t)
	beforeEnvelope, _ := json.Marshal(envelope)
	beforeRetry, _ := json.Marshal(retry)
	prepared, err := prepareFramingRecoveryRecordsV8(envelope, retry, 11, at)
	if err != nil {
		t.Fatal(err)
	}
	afterEnvelope, _ := json.Marshal(envelope)
	afterRetry, _ := json.Marshal(retry)
	if !bytes.Equal(beforeEnvelope, afterEnvelope) || !bytes.Equal(beforeRetry, afterRetry) {
		t.Fatal("private recovery preparation mutated captured operands")
	}
	if prepared.Assignment.AssignmentRef != "assignment-000011" || prepared.Assignment.TaskRef != "framing-ballot-000011" || prepared.Assignment.AttemptNumber != 3 || prepared.Assignment.PredecessorAssignmentRef == nil || *prepared.Assignment.PredecessorAssignmentRef != retry.Prior.AssignmentRef || prepared.Assignment.ApprovedDownstreamPinRef == nil || *prepared.Assignment.ApprovedDownstreamPinRef != retry.AnswerRef {
		t.Fatal("prepared descendant lost its new identity or current predecessor")
	}
	if !reflect.DeepEqual(prepared.Envelope.Target, envelope.Target) || prepared.Envelope.ResolvedTargetRef != envelope.ResolvedTargetRef || !reflect.DeepEqual(prepared.Envelope.ResponseContract, envelope.ResponseContract) || !bytes.Equal(prepared.Envelope.RequestSuffixParts[1].Content, envelope.RequestSuffixParts[1].Content) || prepared.Envelope.RequestSuffixParts[1].PartRef != "ballot-task:framing-ballot-000011" {
		t.Fatal("retry changed captured target, task meaning or response contract")
	}
	if prepared.Envelope.FreshInvocation == nil || prepared.Envelope.FreshInvocation.CacheRead || prepared.Envelope.FreshInvocation.FreshnessRef != "interaction-000003:assignment-000011" || prepared.Decision.CommittedAt != at.UTC().Format(time.RFC3339Nano) || prepared.Decision.AnswerRef == nil || *prepared.Decision.AnswerRef != retry.AnswerRef || prepared.Decision.PredecessorAssignmentRef == nil || *prepared.Decision.PredecessorAssignmentRef != retry.PriorRef {
		t.Fatal("private recovery preparation lost fresh invocation or answer/decision links")
	}
	for _, blob := range []struct {
		wire []byte
		ref  store.ContentRef
	}{{prepared.AssignmentWire, prepared.AssignmentRef}, {prepared.DecisionWire, prepared.DecisionRef}, {prepared.RequestWire, prepared.RequestRef}} {
		if framingRecoveryRecordRef(blob.wire) != blob.ref {
			t.Fatal("prepared reference does not address its exact bytes")
		}
	}
	if prepared.Envelope.AssignmentRef != prepared.AssignmentRef || prepared.Envelope.AssignmentDecisionRef != prepared.DecisionRef || prepared.Decision.AssignmentRef != prepared.AssignmentRef || prepared.RequestRef == retry.PriorRef {
		t.Fatal("prepared record identity closure is incomplete")
	}
	for _, defect := range []string{"number", "answer", "task", "step"} {
		t.Run(defect, func(t *testing.T) {
			input, recovery, now := framingRecoveryPreparationOperands(t)
			number := 11
			switch defect {
			case "number":
				number = 0
			case "answer":
				recovery.AnswerRef = store.ContentRef{}
			case "task":
				input.RequestSuffixParts = nil
			case "step":
				recovery.Prior.StepRef = "foreign"
			}
			if _, err := prepareFramingRecoveryRecordsV8(input, recovery, number, now); err == nil {
				t.Fatal("private recovery preparation accepted missing construction operands")
			}
		})
	}
}

func TestPreparedBallotHydrationBeforeRecordPublication(t *testing.T) {
	root := t.TempDir()
	storage, _, err := store.OpenWriter(filepath.Join(root, "storage"))
	if err != nil {
		t.Fatal(err)
	}
	writer, runDir, err := createRunFixture(storage, "77777777-7777-4777-8777-777777777777")
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	reader, err := storage.BoundRun(runDir)
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := putJSON(reader, BundleBindingV1{})
	if err != nil {
		t.Fatal(err)
	}
	for index, defect := range []string{"valid", "task", "schema", "bundle", "owner"} {
		t.Run(defect, func(t *testing.T) {
			envelope, retry, at := framingRecoveryPreparationOperands(t)
			bundleRef := bundle
			switch defect {
			case "task":
				envelope.RequestSuffixParts[1].Content = []byte("not-json")
			case "schema":
				envelope.ResponseContract.CanonicalSchema = nil
			case "bundle":
				bundleRef = framingRecoveryRecordRef([]byte("missing bundle"))
			case "owner":
				retry.Prior.StepRef = "framing_counsel"
			}
			before := managedBytes(t, root)
			prepared, err := prepareFramingRecoveryRecordsV8(envelope, retry, 11+index, at)
			if err != nil {
				t.Fatal(err)
			}
			call, err := hydratePreparedBallotRecoveryV8(reader, bundleRef, store.ContentRef{}, prepared)
			if (defect == "valid") != (err == nil) {
				t.Fatalf("private hydration %s: %v", defect, err)
			}
			if !reflect.DeepEqual(before, managedBytes(t, root)) {
				t.Fatal("private preparation/hydration published an unaccepted record")
			}
			if defect != "valid" {
				return
			}
			if call.call.AssignmentRef != prepared.AssignmentRef || call.requestRef != prepared.RequestRef || call.call.Recovery == nil || call.call.Recovery.AnswerRef != retry.AnswerRef {
				t.Fatal("private hydration lost its exact prepared descendant")
			}
			if err := prepared.commit(reader); err != nil {
				t.Fatal(err)
			}
			for _, blob := range []struct {
				wire []byte
				ref  store.ContentRef
			}{{prepared.AssignmentWire, prepared.AssignmentRef}, {prepared.DecisionWire, prepared.DecisionRef}, {prepared.RequestWire, prepared.RequestRef}} {
				wire, err := reader.ReadBlob(blob.ref)
				if err != nil || !bytes.Equal(wire, blob.wire) {
					t.Fatalf("committed prepared record differs: %v", err)
				}
			}
		})
	}
}
