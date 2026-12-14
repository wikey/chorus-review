//go:build darwin && arm64 && cgo

package run

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

func TestDarwinScopedResidualKeepsRetryWaveAndOriginalSeparate057(t *testing.T) {
	counter := filepath.Join(t.TempDir(), "starts")
	t.Setenv("CHORUS_FIXTURE_COUNT_FILE", counter)
	f := setupMixedRecoveryFixture(t)
	count := func() int {
		t.Helper()
		wire, err := os.ReadFile(counter)
		if err != nil {
			t.Fatal(err)
		}
		return len(strings.Fields(string(wire)))
	}
	pending := func() (string, ComputedRecoveryInteraction, ReducedRunLog) {
		t.Helper()
		log, err := ReadReducedRunLogV2(f.reader, f.run)
		if err != nil || log.FirstUnreadable != nil || log.State.PendingInteraction == nil {
			t.Fatalf("expected exact scoped recovery menu: %v %+v", err, log.FirstUnreadable)
		}
		id := log.State.PendingInteraction.InteractionRef
		rec := log.State.Interactions[id].Recovery
		if rec == nil || rec.RecoverySchema != scopedRecoveryInteractionSchema || checkScopedRecoveryRisk(log.State, rec) != nil {
			t.Fatal("menu is not bound to its current native risk")
		}
		return id, *rec, log.State
	}
	retry := func(id string, assignment store.ContentRef) {
		t.Helper()
		calls := count()
		answer := map[string]any{"response_schema": scopedAssignmentRecoveryResponse, "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": assignment, "action": "retry_same_target"}}}
		if _, err := submitReviewCue(t, f.run, id, answer); err != nil {
			t.Fatal(err)
		}
		if count() != calls+1 {
			t.Fatal("one scoped member did not cost exactly one fixture start")
		}
	}
	id, original, before := pending()
	if len(original.Failures) != 2 {
		t.Fatal("fixture needs two original failures")
	}
	omitted := original.Failures[1]
	unchanged := before.AssignmentExecution.Assignments[omitted.AssignmentIndex]
	// Fail only the new first retry. The original captured launch target
	// and original failed siblings are unchanged.
	t.Setenv("CHORUS_FIXTURE_INVALID_TASK", fmt.Sprintf("framing-ballot-%06d", before.AssignmentExecution.NextAssignmentNumber))
	retry(id, original.Failures[0].Assignment)
	next, retryMenu, first := pending()
	accept := first.Interactions[id].ScopedRetry
	if accept == nil || len(accept.Members) != 1 || retryMenu.Wave != accept.Wave || retryMenu.Wave == original.Wave || len(retryMenu.Failures) != 1 || retryMenu.Failures[0].Assignment != accept.Members[0].Replacement || !reflect.DeepEqual(first.AssignmentExecution.Assignments[omitted.AssignmentIndex], unchanged) {
		t.Fatal("failed retry combined its own wave with the omitted original member")
	}
	t.Setenv("CHORUS_FIXTURE_INVALID_TASK", "")
	retry(next, retryMenu.Failures[0].Assignment)
	finalID, residual, second := pending()
	if finalID == id || finalID == next || residual.Wave != original.Wave || len(residual.Failures) != 1 || residual.Failures[0].Assignment != omitted.Assignment || !reflect.DeepEqual(second.AssignmentExecution.Assignments[omitted.AssignmentIndex], unchanged) {
		t.Fatal("settled successful descendant did not offer its earlier omitted peer alone")
	}
	retry(finalID, omitted.Assignment)
	state := readRunState(t, f.run)
	if step := stepByRef(&state, "framing_ballots"); step == nil || step.Status != "completed" {
		t.Fatal("final exact member did not complete the Ballot result")
	}
}
