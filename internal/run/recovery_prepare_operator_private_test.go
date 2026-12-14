package run

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

func TestStageSupplyCommitRefusesLateFaultWithoutWrites(t *testing.T) {
	for _, defect := range []string{"admission-identity", "Review-typed-value", "rejected", "valid"} {
		t.Run(defect, func(t *testing.T) {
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
			ref := framingRecoveryRecordRef([]byte("request"))
			binding := &request.ModelCallContextBinding{BindingRef: "binding", ContextRef: "context", SemanticPolicyRef: "policy", SemanticPolicy: []byte("captured semantic policy")}
			supply := preparedRecoverySupply{
				Failure: assignmentRecoveryFailure{Assignment: AssignmentV1{StageRef: "framing", TaskRef: "framing-ballot-000007"}},
				Value:   preparedStageSupply{Exact: []byte("{}"), Structured: []byte("{}"), Parsed: struct{}{}, RequestRef: ref, Contract: request.ResponseContract{ModelCallBinding: binding}},
			}
			switch defect {
			case "admission-identity":
				binding.BindingRef = ""
			case "Review-typed-value":
				supply.Failure.Assignment.StageRef = "review"
			case "rejected":
				supply.Value.Rejected = true
			}
			before := managedBytes(t, root)
			_, prepareErr := prepareStageSupplyAdmission("interaction-000001", supply)
			if (defect == "valid") != (prepareErr == nil) || !reflect.DeepEqual(before, managedBytes(t, root)) {
				t.Fatalf("private supply admission %s failed or wrote managed bytes: %v", defect, prepareErr)
			}
			admitted, err := commitStageSupply(reader, "interaction-000001", supply)
			if defect != "valid" {
				if err == nil {
					t.Fatal("unaccepted supplied value committed")
				}
				if !reflect.DeepEqual(before, managedBytes(t, root)) {
					t.Fatalf("%s published blobs before its late preparation fault", defect)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if admitted.Admission.Fact.Authorship != "operator" || admitted.Admission.Fact.GenerationStatus != "not_observed" || admitted.Admission.Fact.RequestRef != ref || admitted.Admission.Fact.DesignatedContentRef == nil || admitted.Admission.Fact.StructuredValueRef == nil {
				t.Fatal("committed supply lost its exact operator admission identity")
			}
		})
	}
}
