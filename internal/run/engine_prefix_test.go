package run

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

func TestReviewRequestedOccurrencesRetainActualOwnerAndRefs(t *testing.T) {
	// Repeated review-control presentations live on the retained decision
	// surface: the cut completion log walked under the legacy graph identity
	// presents fresh candidates whose requested occurrences must stay owned by
	// the log entries that actually created them. Slice 3 owns making this
	// surface reachable for genuinely unresolved failures.
	root := t.TempDir()
	path, _, _, _, _ := presentRetainedReviewControl(t)
	requests := map[string]recordedInteractionRequest{}
	graph := reviewOccurrenceSelectionTestGraph()
	for round := 0; round < 3; round++ {
		admitted, err := ReadReducedRunLogV2(mustReader(t, path), path)
		if err != nil || admitted.FirstUnreadable != nil || admitted.State.PendingInteraction == nil {
			t.Fatalf("round%d current admitted Review: %v", round, err)
		}
		for id, previous := range requests {
			current := admitted.State.Interactions[id]
			if current.Requested == nil || !reflect.DeepEqual(*current.Requested, previous) {
				t.Fatal("new candidate rewrote earlier requested occurrence")
			}
		}
		id := admitted.State.PendingInteraction.InteractionRef
		interaction := admitted.State.Interactions[id]
		if interaction.Requested == nil || interaction.Requested.Sequence < 1 || interaction.Requested.Sequence > len(admitted.Entries) {
			t.Fatal("pending Review lacks actual requested coordinate")
		}
		actual := admitted.Entries[interaction.Requested.Sequence-1]
		if actual.StageRef == nil || actual.StepRef == nil || *actual.StageRef != interaction.Requested.Stage || *actual.StepRef != interaction.Requested.Step || !reflect.DeepEqual(actual.Refs, interaction.Requested.Refs) || actual.Facts["interaction_id"] != id {
			t.Fatal("requested projection substituted copied state metadata")
		}
		raw, err := json.Marshal(interaction)
		if err != nil {
			t.Fatal(err)
		}
		var public map[string]json.RawMessage
		if err := json.Unmarshal(raw, &public); err != nil {
			t.Fatal(err)
		}
		if _, exists := public["Requested"]; exists {
			t.Fatal("transient requested coordinate escaped serialization")
		}
		position, err := selectGraphOperation(graph, admitted.State)
		if err != nil || position.Operation.ID != "decision" || position.Operation.Occurrence.InteractionID != id || position.Operation.Occurrence.Sequence != interaction.Requested.Sequence || position.Operation.Occurrence.Operand != interaction.Requested.Refs[1] {
			t.Fatalf("round%d graph selected stale occurrence: %+v %v", round, position, err)
		}
		requests[id] = *interaction.Requested
		if round == 2 {
			answer := writeStructuredCue(t, root, "stop.yaml", id, map[string]any{"response_schema": ReviewControlResponseV2, "action": "stop"})
			body, err := os.ReadFile(answer)
			if err != nil {
				t.Fatal(err)
			}
			if accepted, err := (Service{}).cueAnswer(context.Background(), path, body); err != nil || !accepted.continueAfterCue {
				t.Fatalf("actual public stop admission: %+v %v", accepted, err)
			}
			walkRetainedReviewSurface(t, path)
			continue
		}
		brief, err := readJSON[reviewControlBriefWire](mustReader(t, path), admitted.State.PendingInteraction.Brief)
		if err != nil {
			t.Fatal(err)
		}
		fact := brief.Facts.RoleFacts[0]
		answer := writeStructuredCue(t, root, "adjust-"+id+".yaml", id, map[string]any{"response_schema": ReviewControlResponseV2, "action": "adjust_roles", "role_actions": []any{map[string]any{"role_id": fact.RoleID, "action": "dispatch_target", "target_ref": fact.CompatibleTargetRefs[0]}}})
		body, err := os.ReadFile(answer)
		if err != nil {
			t.Fatal(err)
		}
		if accepted, err := (Service{}).cueAnswer(context.Background(), path, body); err != nil || !accepted.continueAfterCue {
			t.Fatalf("actual public adjustment admission %d: %+v %v", round, accepted, err)
		}
		walkRetainedReviewSurface(t, path)
	}
	if len(requests) != 3 {
		t.Fatal("repeated adjustments collapsed requested occurrences")
	}
	final, err := ReadReducedRunLogV2(mustReader(t, path), path)
	if err != nil || final.FirstUnreadable != nil {
		t.Fatalf("final Review prefix: %v", err)
	}
	for id, expected := range requests {
		got := final.State.Interactions[id]
		if got.Open || got.Answer == nil || got.Requested == nil || !reflect.DeepEqual(*got.Requested, expected) {
			t.Fatal("answer/Stop discarded actual requested occurrence")
		}
	}
}

type occurrenceSelectionOnlyBinding struct{}

func (occurrenceSelectionOnlyBinding) locateWave(*store.Store, State, ReducedRunLog) (wavePosition, error) {
	panic("graph projection must not execute a Wave")
}
func (occurrenceSelectionOnlyBinding) locateOperator(*store.Store, State, ReducedRunLog) (operatorPosition, error) {
	panic("graph projection must not execute an Operator")
}
func (occurrenceSelectionOnlyBinding) prepareOperatorOutputs(*store.Store, State, ReducedRunLog, operatorPosition, []operatorOutputSlot) ([]ArtifactRef, []wavePreparedBlob, error) {
	panic("graph projection must not construct outputs")
}
func (occurrenceSelectionOnlyBinding) locateTerminal(*store.Store, State, ReducedRunLog) (terminalPosition, error) {
	panic("graph projection must not execute a Terminal")
}

func reviewOccurrenceSelectionTestGraph() StageGraph {
	binding := occurrenceSelectionOnlyBinding{}
	return StageGraph{Entry: "calls", Operations: []OperationDescription{
		{ID: "calls", StageRef: "review", StepRef: "review", Kind: StepKindWave, Wave: binding, Record: reviewCallsGraphRecordV8{}},
		{ID: "decision", StageRef: "review", StepRef: "review", Kind: StepKindOperator, Operator: binding, Record: reviewDecisionGraphRecordV8{}},
		{ID: "terminal", StageRef: "review", StepRef: "review", Kind: StepKindTerminal, Terminal: binding},
	}, Edges: []stageGraphEdge{
		{From: "calls", Outcome: "decision_ready", To: "decision"},
		{From: "decision", Outcome: "adjust_roles", To: "calls"},
		{From: "decision", Outcome: "approve_review", To: "terminal"},
		{From: "decision", Outcome: "stop", To: "terminal"},
	}}
}

type unchangedOccurrenceTestRecord struct{}

func (unchangedOccurrenceTestRecord) locateGraphRecord(_ ReducedRunLog, occurrence stageGraphOccurrence) (stageGraphRecord, error) {
	return stageGraphRecord{Outcome: "again", Completed: true, Next: occurrence}, nil
}

func TestStageGraphUnchangedOccurrenceCycleRefusesUnrelatedLogGrowth(t *testing.T) {
	binding := occurrenceSelectionOnlyBinding{}
	graph := StageGraph{Entry: "same", Operations: []OperationDescription{{ID: "same", StageRef: "review", StepRef: "review", Kind: StepKindWave, Wave: binding, Record: unchangedOccurrenceTestRecord{}}}, Edges: []stageGraphEdge{{From: "same", Outcome: "again", To: "same"}}}
	for _, sequence := range []int{0, 500} {
		if _, err := selectGraphOperation(graph, ReducedRunLog{Status: "running", LastSequence: sequence}); err == nil {
			t.Fatal("unrelated log growth authorized unchanged logical occurrence loop")
		}
	}
}
