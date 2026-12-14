package run

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

// The caller supplies a real completed native supply. Reopening its predecessor
// as pending below is an explicit synthetic preparation probe, not log replay.
func assert051FramingSupplyCapturedRequest(t *testing.T, reader *store.Store, completed State, prepared catalog.PreparedConfigurationV3, original AssignmentState, operator OperatorStageResponseV1, family string) {
	t.Helper()
	owner, err := readJSON[AssignmentV1](reader, original.AssignmentArtifactRef)
	if err != nil {
		t.Fatal(err)
	}
	attemptRef := operator.SourceAttemptRefs[len(operator.SourceAttemptRefs)-1]
	attempt, err := readJSON[inferenceAttemptWire](reader, attemptRef)
	if err != nil {
		t.Fatal(err)
	}
	requestWire, err := reader.ReadBlob(attempt.RequestRef)
	if err != nil {
		t.Fatal(err)
	}
	exact, err := reader.ReadBlob(operator.ExactResponseRef)
	if err != nil {
		t.Fatal(err)
	}
	expected, err := reader.ReadBlob(*operator.StructuredValueRef)
	if err != nil {
		t.Fatal(err)
	}
	pending := completed
	pending.Steps = append([]StepState{}, completed.Steps...)
	stepByRef(&pending, owner.StepRef).Status = "awaiting_input"
	pending.AssignmentExecution = captureExecutionBeforeMutation(completed.AssignmentExecution)
	for i := range pending.AssignmentExecution.Assignments {
		row := &pending.AssignmentExecution.Assignments[i]
		if row.AssignmentArtifactRef == original.AssignmentArtifactRef {
			row.Status, row.SupersededBy = "unresolved", nil
		}
	}
	failure := assignmentRecoveryFailure{Assignment: owner, AssignmentContent: original.AssignmentArtifactRef, AttemptRefs: []store.ContentRef{attemptRef}, CurrentTarget: attempt.TargetRef, Reason: "invalid"}
	put := func(t *testing.T, value any) store.ContentRef {
		t.Helper()
		ref, err := putJSON(reader, value)
		if err != nil {
			t.Fatal(err)
		}
		return ref
	}
	remove := func(t *testing.T, ref store.ContentRef) {
		t.Helper()
		data, err := reader.ReadBlob(ref)
		if err != nil {
			t.Fatal(err)
		}
		path, err := reader.BlobPath(ref)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			restored, err := reader.PutBlob(data)
			if err != nil || restored != ref {
				t.Fatal("restore test-owned blob", err)
			}
		})
	}
	for _, name := range []string{"ordinary complete response", "captured envelope metadata", "copied envelope identities", "unavailable old configuration", "old approved pin absent", "old prepared roles absent", "new schema refusal", "new finding refusal", "wrong digest", "unapproved preparation", "supply cannot remap", "step is not pending", "wrong failed call", "unreadable request", "malformed request", "missing captured task", "malformed captured task", "missing captured schema"} {
		t.Run(name, func(t *testing.T) {
			state, p, f, source := pending, prepared, failure, attempt
			state.Steps = append([]StepState{}, pending.Steps...)
			envelope, err := request.DecodeCapturedExecutorRequestV8(requestWire)
			if err != nil {
				t.Fatal(err)
			}
			data := append([]byte{}, exact...)
			wantError, wantRejected, rewriteRequest := false, false, false
			action := assignmentRecoveryActionV1{AssignmentRef: original.AssignmentArtifactRef, Action: "operator_supply_response", Preparation: "manual"}
			switch name {
			case "captured envelope metadata":
				envelope.SchemaVersion, envelope.RequestSchema = -1, "synthetic-admitted-envelope"
				rewriteRequest = true
			case "copied envelope identities":
				envelope.AssignmentRef, envelope.ConfigurationResolutionRef = store.ContentRef{}, store.ContentRef{}
				envelope.RoleID, envelope.Target.TargetRef = "synthetic-admitted-role", "synthetic-admitted-target"
				rewriteRequest = true
			case "unavailable old configuration":
				remove(t, state.Configuration.Resolution.Content)
			case "old approved pin absent":
				state.ReviewControl.ApprovedReviewRecordRef = nil
			case "old prepared roles absent":
				p = catalog.PreparedConfigurationV3{}
			case "new schema refusal":
				data, wantRejected = []byte(`{}`), true
			case "new finding refusal":
				var value map[string]any
				if err := json.Unmarshal(data, &value); err != nil {
					t.Fatal(err)
				}
				if family == "counsel" {
					items, ok := value["items"].([]any)
					if !ok || len(items) == 0 {
						t.Fatal("native supplied Counsel lacks assessed items")
					}
					item, ok := items[0].(map[string]any)
					if !ok {
						t.Fatal("native supplied assessed item is not an object")
					}
					item["finding_refs"] = []any{"not-a-captured-finding"}
				} else {
					judgments, ok := value["judgments"].([]any)
					if !ok || len(judgments) == 0 {
						t.Fatal("native supplied fixture lacks finding judgments")
					}
					judgment, ok := judgments[0].(map[string]any)
					if !ok {
						t.Fatal("native supplied judgment is not an object")
					}
					judgment["finding_ref"] = "not-a-captured-finding"
				}
				data, err = json.Marshal(value)
				if err != nil {
					t.Fatal(err)
				}
				wantRejected = true
			case "wrong digest":
				wantError = true
			case "unapproved preparation":
				action.Preparation, wantError = "unapproved", true
			case "supply cannot remap":
				action.TargetRef, wantError = "other-target", true
			case "step is not pending":
				stepByRef(&state, owner.StepRef).Status, wantError = "completed", true
			case "wrong failed call":
				f.AssignmentContent, wantError = store.ContentRef{}, true
			case "unreadable request":
				remove(t, attempt.RequestRef)
				wantError = true
			case "malformed request":
				source.RequestRef, wantError = mustBlob(t, reader, "not JSON"), true
			case "missing captured task":
				envelope.RequestSuffixParts, rewriteRequest, wantError = nil, true, true
			case "malformed captured task":
				envelope.RequestSuffixParts[1].Content, rewriteRequest, wantError = []byte("not JSON"), true, true
			case "missing captured schema":
				envelope.ResponseContract.CanonicalSchema, rewriteRequest, wantError = nil, true, true
			}
			if rewriteRequest {
				source.RequestRef = put(t, envelope)
			}
			if source.RequestRef != attempt.RequestRef {
				f.AttemptRefs = []store.ContentRef{put(t, source)}
			}
			file := filepath.Join(t.TempDir(), "whole-response.json")
			if err := os.WriteFile(file, data, 0600); err != nil {
				t.Fatal(err)
			}
			digest := sha256.Sum256(data)
			action.ResponsePath, action.ResponseSHA256 = file, hex.EncodeToString(digest[:])
			if name == "wrong digest" {
				action.ResponseSHA256 = strings.Repeat("0", 64)
			}
			var got preparedStageSupply
			if family == "ballot" {
				got, err = prepareRawBallotSupplyV8(reader, state, p, f, action)
			} else {
				got, err = prepareCounselSupplyV8(reader, state, p, f, action)
			}
			if wantError {
				if err == nil {
					t.Fatal("supply preparation concealed missing data or live/fresh refusal")
				}
				return
			}
			if err != nil {
				t.Fatalf("supply readmitted its captured request or old context: %v", err)
			}
			if got.Rejected != wantRejected {
				t.Fatalf("new supplied response rejection=%t want %t", got.Rejected, wantRejected)
			}
			if wantRejected {
				if family == "counsel" && name == "new finding refusal" && got.RejectionReason != `Counsel finding "not-a-captured-finding" is not in the selected inventory` {
					t.Fatalf("new finding did not reach its typed policy: %s", got.RejectionReason)
				}
				return
			}
			if got.RequestRef != source.RequestRef || !bytes.Equal(got.Exact, data) || !bytes.Equal(got.Structured, expected) {
				t.Fatal("supply lost the captured request, exact new bytes or admitted value")
			}
		})
	}
}
