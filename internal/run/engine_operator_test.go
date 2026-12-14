package run

import (
	"slices"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

func TestOperatorSelectorAdmittedPublicationOrder(t *testing.T) {
	description := framingInputOperationDescription()
	answer := store.ContentRef{BlobRef: "answer", ByteLength: 6}
	result := store.ContentRef{BlobRef: "result", ByteLength: 6}
	position := operatorPosition{
		Owner:         &ReducedLogStep{Stage: "framing", Status: "open", Started: true},
		InteractionID: "interaction-000001",
		Interaction:   ReducedLogInteraction{Answer: &answer, Actions: []any{"use_presented"}},
		InputSuffix:   []ArtifactRef{{"chorus-review.cue-response.v2", answer}},
		OutputTypes:   []string{"selected", "outcome"}, ResultType: "outcome", FinishOutcome: "completed",
	}
	check := func(kind operatorActionKind, output string) {
		t.Helper()
		action, err := nextStageAction(description, stagePosition{Operator: &position}, nil)
		want := []operatorOutputSlot{}
		if output != "" {
			want = append(want, operatorOutputSlot{ArtifactType: output})
		}
		if err != nil || action.Operator.Kind != kind || !slices.Equal(action.Operator.Outputs, want) {
			t.Fatalf("action=%+v err=%v", action, err)
		}
	}
	check(operatorRootInputs, "")
	position.InputSuffix = nil
	check(operatorPublishOutput, "selected")
	position.Owner.Outputs = append(position.Owner.Outputs, ArtifactRef{"selected", result})
	check(operatorPublishOutput, "outcome")
	position.Owner.Outputs = append(position.Owner.Outputs, ArtifactRef{"outcome", result})
	check(operatorFinishOwner, "")
	position.Owner.Status, position.Owner.Outcome, position.Owner.Result = "closed", "completed", &result
	check(operatorReturnOutcome, "")
	wrong := store.ContentRef{BlobRef: "unpublished", ByteLength: 11}
	position.Owner.Result = &wrong
	if _, err := selectOperatorAction(description, position); err == nil {
		t.Fatal("closed owner accepted a result different from its publication")
	}
	position.Owner.Result = &result
	position.Owner.Outcome = "stopped"
	if _, err := selectOperatorAction(description, position); err == nil {
		t.Fatal("contradictory closed owner accepted")
	}
	position.Owner.Outcome = "completed"
	position.InputSuffix = []ArtifactRef{{"missing", answer}}
	if _, err := selectOperatorAction(description, position); err == nil {
		t.Fatal("closed owner accepted missing inputs")
	}
	if _, err := nextStageAction(description, stagePosition{Operator: &position, Wave: &wavePosition{}}, nil); err == nil {
		t.Fatal("mixed kind position accepted")
	}
	position.InputSuffix = nil
	position.Interaction.Open = true
	if _, err := selectOperatorAction(description, position); err == nil {
		t.Fatal("open interaction treated as admitted completion")
	}
}

func TestOperatorFramingAcceptedTailWithoutOriginalContracts(t *testing.T) {
	for _, action := range []string{"use_presented", "submit_alternate", "stop"} {
		for _, boundary := range []string{"interaction_answered", "artifact_published", "stage_finished"} {
			t.Run(action+"/"+boundary, func(t *testing.T) {
				t.Setenv("CHORUS_TEST_FRAMING_ACCEPTED_ORIGINALS_UNAVAILABLE", "1")
				testNativeFramingInput051(t, action, boundary)
			})
		}
	}
}

func TestOperatorSelectorPreservesRepeatedOutputOccurrences(t *testing.T) {
	answer := store.ContentRef{BlobRef: "answer", ByteLength: 6}
	first := store.ContentRef{BlobRef: "first", ByteLength: 5}
	position := operatorPosition{
		Owner:         &ReducedLogStep{Stage: "options", Status: "open", Started: true, Outputs: []ArtifactRef{{"part", first}}},
		InteractionID: "interaction-000001", Interaction: ReducedLogInteraction{Answer: &answer, Actions: []any{"authorize_complete_options_input"}},
		OutputTypes: []string{"part", "part", "result"}, ResultType: "result", FinishOutcome: "completed", PublishTogether: true,
	}
	action, err := selectOperatorAction(optionsInputOperationDescription(), position)
	want := []operatorOutputSlot{{ArtifactType: "part", Occurrence: 1}, {ArtifactType: "result"}}
	if err != nil || action.Kind != operatorPublishOutput || !slices.Equal(action.Outputs, want) {
		t.Fatalf("missing actual occurrence/batch=%+v err=%v", action, err)
	}
	if ref, present := publishedOperatorOutput(position, operatorOutputSlot{ArtifactType: "part", Occurrence: 0}); !present || ref != first {
		t.Fatal("published first occurrence was replaced")
	}
	if _, present := publishedOperatorOutput(position, operatorOutputSlot{ArtifactType: "part", Occurrence: 1}); present {
		t.Fatal("missing second occurrence inferred from first")
	}
}

func TestOperatorSelectorFreshPendingAndPlannedPrefix(t *testing.T) {
	description := framingInputOperationDescription()
	position := operatorPosition{Owner: &ReducedLogStep{Stage: "framing", Status: "open", Started: true}}
	action, err := selectOperatorAction(description, position)
	if err != nil || action.Kind != operatorPresent {
		t.Fatalf("fresh=%+v %v", action, err)
	}
	brief := store.ContentRef{BlobRef: "brief", ByteLength: 5}
	position.Pending = true
	position.Interaction = ReducedLogInteraction{Open: true, Presented: &brief}
	action, err = selectOperatorAction(description, position)
	if err != nil || action.Kind != operatorReturnOutcome || action.Outcome != StageAwaitingOperator {
		t.Fatalf("pending=%+v %v", action, err)
	}
	position.Pending, position.Interaction = false, ReducedLogInteraction{}
	position.Owner.Status, position.Owner.Started, position.Owner.ExpectedInputs = "pending", false, 2
	if _, err := selectOperatorAction(description, position); err == nil {
		t.Fatal("insufficient planned inputs authorized start")
	}
	position.Owner.Inputs = []ArtifactRef{{"one", brief}, {"two", brief}}
	action, err = selectOperatorAction(description, position)
	if err != nil || action.Kind != operatorStartOwner {
		t.Fatalf("recorded planned start=%+v %v", action, err)
	}
	position.Owner.Status, position.Owner.Started = "closed", true
	if _, err := selectOperatorAction(description, position); err == nil {
		t.Fatal("closed owner without admitted answer reopened presentation")
	}
}

func TestOperatorSelectorRequiresTypedSuccessorStartup(t *testing.T) {
	for _, description := range []OperationDescription{optionsInputOperationDescription(), optionChoiceOperationDescription()} {
		action, err := selectOperatorAction(description, operatorPosition{})
		if err != nil || action.Kind != operatorPresent {
			t.Fatalf("typed startup %s=%+v %v", description.ID, action, err)
		}
	}
	if _, err := selectOperatorAction(framingInputOperationDescription(), operatorPosition{}); err == nil {
		t.Fatal("unrooted Framing startup gained a typed predecessor")
	}
}
