package run

import (
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

// These synthetic admitted records isolate projection from repeated admission.
// They do not establish provider/supply ingress or complete managed journeys.
func Test051OptionsSelectedEvidenceProjection(t *testing.T) {
	missing := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("f", 64), ByteLength: 1}
	put := func(t *testing.T, reader *store.Store, value any) store.ContentRef {
		t.Helper()
		ref, err := putJSON(reader, value)
		if err != nil {
			t.Fatal(err)
		}
		return ref
	}
	t.Run("recorded successor needs only the selected owner", func(t *testing.T) {
		_, reader, _ := choiceRunFixture(t)
		owner := AssignmentV1{AssignmentSchema: "synthetic-admitted-marker", AssignmentRef: "selected", RoleID: "recorded-role", AttemptNumber: 19}
		ref := put(t, reader, owner)
		next := "selected"
		value := mustBlob(t, reader, "selected value")
		state := State{AssignmentExecution: AssignmentExecutionState{Assignments: []AssignmentState{
			{AssignmentRef: "original", AssignmentArtifactRef: missing, Status: "superseded", SupersededBy: &next},
			{AssignmentRef: next, AssignmentArtifactRef: ref, Status: "selected", SelectedValueRef: &value, DecisionRef: &missing},
		}}}
		row, got, err := selectedOptionsAssignmentV8(reader, state, missing, "options_generate", "old-role")
		if err != nil || row.AssignmentArtifactRef != ref || row.SelectedValueRef == nil || *row.SelectedValueRef != value || got.AssignmentSchema != owner.AssignmentSchema || got.RoleID != owner.RoleID || got.AttemptNumber != 19 {
			t.Fatalf("recorded successor was not projected: %+v %+v %v", row, got, err)
		}
	})
	t.Run("selected owner read faults remain errors", func(t *testing.T) {
		_, reader, _ := choiceRunFixture(t)
		for _, ref := range []store.ContentRef{missing, mustBlob(t, reader, "not JSON")} {
			value := mustBlob(t, reader, "value")
			state := State{AssignmentExecution: AssignmentExecutionState{Assignments: []AssignmentState{{AssignmentRef: "selected", AssignmentArtifactRef: ref, Status: "selected", SelectedValueRef: &value}}}}
			if _, _, err := selectedOptionsAssignmentV8(reader, state, ref, "options_generate", "member"); err == nil {
				t.Fatal("unreadable selected owner was accepted")
			}
		}
	})
	t.Run("unresolved absent and cyclic chains do not invent a selection", func(t *testing.T) {
		_, reader, _ := choiceRunFixture(t)
		next := "original"
		for _, rows := range [][]AssignmentState{
			{},
			{{AssignmentRef: "original", AssignmentArtifactRef: missing, Status: "unresolved"}},
			{{AssignmentRef: "original", AssignmentArtifactRef: missing, Status: "selected"}},
			{{AssignmentRef: "original", AssignmentArtifactRef: missing, Status: "superseded", SupersededBy: &next}},
		} {
			state := State{AssignmentExecution: AssignmentExecutionState{Assignments: rows}}
			if _, _, err := selectedOptionsAssignmentV8(reader, state, missing, "options_generate", "member"); err == nil {
				t.Fatal("unavailable selection was manufactured")
			}
		}
	})
	t.Run("provider attribution projects the recorded first attempt", func(t *testing.T) {
		_, reader, _ := choiceRunFixture(t)
		requestRef := mustBlob(t, reader, "captured request")
		value := mustBlob(t, reader, "selected value")
		attempt := put(t, reader, inferenceAttemptWire{RequestRef: requestRef, AdmissionFactRef: &missing, StageRef: "synthetic-stage", ContextRef: "synthetic-context", ParseStatus: "synthetic-status"})
		// The extra unavailable attempt is a synthetic marker. No latest-value
		// search or repeated cardinality proof belongs in this projection.
		row := AssignmentState{Status: "selected", SelectedValueRef: &value, AttemptRefs: []store.ContentRef{attempt, missing}}
		got, err := optionsSelectedResultEvidenceV8(reader, ReducedRunLog{}, State{}, StepState{}, row, "old-context", "options_generate", "old-role")
		if err != nil || got.AttemptRef != attempt || got.RequestRef != requestRef || got.AdmissionRef != missing || got.Authorship != "provider" || got.OperatorResponseRef != nil {
			t.Fatalf("provider attribution was re-admitted: %+v %v", got, err)
		}
	})
	t.Run("operator attribution needs neither recovery answer nor admission body", func(t *testing.T) {
		_, reader, _ := choiceRunFixture(t)
		requestRef := mustBlob(t, reader, "failed captured request")
		value := mustBlob(t, reader, "operator selected value")
		attempt := put(t, reader, inferenceAttemptWire{RequestRef: requestRef, StageRef: "synthetic-stage", ParseStatus: "synthetic-status"})
		operatorRef := put(t, reader, OperatorStageResponseV1{OperatorResponseSchema: "synthetic-admitted-marker", SourceAttemptRefs: []store.ContentRef{attempt, missing}, AdmissionFactRef: &missing, AnswerRef: missing, AssignmentRef: missing})
		row := AssignmentState{Status: "selected", SelectedValueRef: &value, OperatorResponseRef: &operatorRef}
		got, err := optionsSelectedResultEvidenceV8(reader, ReducedRunLog{}, State{}, StepState{}, row, "old-context", "options_evaluate", "old-role")
		if err != nil || got.AttemptRef != attempt || got.RequestRef != requestRef || got.AdmissionRef != missing || got.Authorship != "operator" || got.OperatorResponseRef == nil || *got.OperatorResponseRef != operatorRef {
			t.Fatalf("operator attribution was re-admitted: %+v %v", got, err)
		}
	})
	t.Run("missing attribution data and unreadable records remain errors", func(t *testing.T) {
		_, reader, _ := choiceRunFixture(t)
		value := mustBlob(t, reader, "value")
		requestRef := mustBlob(t, reader, "request")
		noAdmission := put(t, reader, inferenceAttemptWire{RequestRef: requestRef})
		noRequest := put(t, reader, inferenceAttemptWire{AdmissionFactRef: &missing})
		badJSON := mustBlob(t, reader, "not JSON")
		emptyOperator := put(t, reader, OperatorStageResponseV1{})
		noSource := put(t, reader, OperatorStageResponseV1{AdmissionFactRef: &missing})
		for _, row := range []AssignmentState{
			{Status: "unresolved"},
			{Status: "selected"},
			{Status: "selected", SelectedValueRef: &value},
			{Status: "selected", SelectedValueRef: &value, AttemptRefs: []store.ContentRef{missing}},
			{Status: "selected", SelectedValueRef: &value, AttemptRefs: []store.ContentRef{badJSON}},
			{Status: "selected", SelectedValueRef: &value, AttemptRefs: []store.ContentRef{noAdmission}},
			{Status: "selected", SelectedValueRef: &value, AttemptRefs: []store.ContentRef{noRequest}},
			{Status: "selected", SelectedValueRef: &value, OperatorResponseRef: &missing},
			{Status: "selected", SelectedValueRef: &value, OperatorResponseRef: &badJSON},
			{Status: "selected", SelectedValueRef: &value, OperatorResponseRef: &emptyOperator},
			{Status: "selected", SelectedValueRef: &value, OperatorResponseRef: &noSource},
		} {
			if _, err := optionsSelectedResultEvidenceV8(reader, ReducedRunLog{}, State{}, StepState{}, row, "context", "options_generate", "member"); err == nil {
				t.Fatalf("missing selected attribution was accepted: %+v", row)
			}
		}
	})
}
