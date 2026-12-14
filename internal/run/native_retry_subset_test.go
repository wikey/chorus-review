package run

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/responsecontract"
	productschema "github.com/wikey/chorus-review/schemas"
)

func TestScopedRetrySubset057(t *testing.T) {
	t.Run("captured generation selects contract", func(t *testing.T) {
		if got := recoveryResponseContract(&ComputedRecoveryInteraction{RecoverySchema: sharedRecoveryInteractionSchemaV1}); got != "chorus-review.assignment-recovery-response.v1" {
			t.Fatalf("legacy capture changed: %s", got)
		}
		if got := recoveryResponseContract(&ComputedRecoveryInteraction{RecoverySchema: scopedRecoveryInteractionSchema}); got != scopedAssignmentRecoveryResponse {
			t.Fatalf("scoped capture chose wrong contract: %s", got)
		}
		if got := recoveryResponseContract(&ComputedRecoveryInteraction{RecoverySchema: "unknown"}); got != "" {
			t.Fatalf("unknown generation gained a contract: %s", got)
		}
	})
	a, b, c := parallelFixtureRef(1), parallelFixtureRef(2), parallelFixtureRef(3)
	menu := []ComputedRecoveryFailure{
		{Assignment: a, Target: "first", CompatibleTargets: []string{"first"}, Actions: []string{"retry"}},
		{Assignment: b, Target: "second", CompatibleTargets: []string{"second"}, Actions: []string{"supply"}},
		{Assignment: c, Target: "third", CompatibleTargets: []string{"third"}, Actions: []string{"retry", "supply"}},
	}
	retryA := assignmentRecoveryActionV1{AssignmentRef: a, Action: "retry_same_target"}
	retryC := assignmentRecoveryActionV1{AssignmentRef: c, Action: "retry_same_target"}
	supplyB := assignmentRecoveryActionV1{AssignmentRef: b, Action: "operator_supply_response", ResponsePath: "/owned/response.json", ResponseSHA256: strings.Repeat("a", 64), Preparation: "manual"}
	retarget := retryA
	retarget.Action, retarget.TargetRef = "dispatch_target", "third"
	foreign := retryA
	foreign.AssignmentRef = parallelFixtureRef(5)
	unoffered := retryA
	unoffered.AssignmentRef = b
	supplyA := supplyB
	supplyA.AssignmentRef = a
	malformedSupply := supplyB
	malformedSupply.ResponsePath = "relative"
	mixedDuplicate := supplyB
	mixedDuplicate.AssignmentRef = c
	schema, err := productschema.Read("assignment-recovery-response-v2.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, action      string
		entries           []assignmentRecoveryActionV1
		shape, selectable bool
		want              []int
	}{
		{"exact subset preserves disclosure order", "resolve_assignments", []assignmentRecoveryActionV1{retryC, retryA}, true, true, []int{0, 2}},
		{"selected supply stays a distinct action", "resolve_assignments", []assignmentRecoveryActionV1{supplyB}, true, true, []int{1}},
		{"foreign identity is rejected as a whole", "resolve_assignments", []assignmentRecoveryActionV1{retryA, foreign}, true, false, nil},
		{"unoffered retry", "resolve_assignments", []assignmentRecoveryActionV1{unoffered}, true, false, nil},
		{"unoffered supply", "resolve_assignments", []assignmentRecoveryActionV1{supplyA}, true, false, nil},
		{"duplicate exact action", "resolve_assignments", []assignmentRecoveryActionV1{retryA, retryA}, false, false, nil},
		{"duplicate member with different actions", "resolve_assignments", []assignmentRecoveryActionV1{retryC, mixedDuplicate}, true, false, nil},
		{"retarget", "resolve_assignments", []assignmentRecoveryActionV1{retarget}, false, false, nil},
		{"malformed supply", "resolve_assignments", []assignmentRecoveryActionV1{malformedSupply}, false, false, nil},
		{"empty selection", "resolve_assignments", nil, false, false, nil},
		{"retry_all", "retry_all", nil, false, false, nil},
		{"stop", "stop", nil, true, true, nil},
		{"stop with action", "stop", []assignmentRecoveryActionV1{retryC}, false, false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			answer := assignmentRecoveryResponseV1{ResponseSchema: scopedAssignmentRecoveryResponse, Action: tc.action, AssignmentActions: tc.entries}
			bytes, err := json.Marshal(answer)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := responsecontract.Validate(schema, bytes); (err == nil) != tc.shape {
				t.Fatalf("unexpected shape result: %v", err)
			}
			selection, err := selectScopedRetrySubset(menu, answer)
			if (err == nil) != tc.selectable || len(selection) != len(tc.want) {
				t.Fatalf("wrong typed exact set: %v %v", selection, err)
			}
			for idx, n := range tc.want {
				if selection[idx].member.Assignment != menu[n].Assignment || selection[idx].action.AssignmentRef != menu[n].Assignment {
					t.Fatalf("captured order or join changed: %+v", selection)
				}
			}
		})
	}
}
