package run

import (
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

func TestQuestionsWaveLogicalCompletionLeavesSharedOwnerOpen(t *testing.T) {
	description := semanticQuestionOperationDescription()
	result := store.ContentRef{BlobRef: "selected-questionnaire", ByteLength: 22}
	position := wavePosition{Owner: &StepState{StepRef: "framing_questions", StageRef: "framing", Status: "running"}, PublishedResult: result}
	action, err := selectWaveAction(description, position, nil)
	if err != nil || action.Kind != waveReturnOutcome || action.Outcome != StageCompleted || position.Owner.Status != "running" {
		t.Fatalf("shared logical result=%+v %v", action, err)
	}
	description.SharedOwner = false
	action, err = selectWaveAction(description, position, nil)
	if err != nil || action.Kind != waveFinishOwner {
		t.Fatalf("standalone result=%+v %v", action, err)
	}
	position.Pending = &ReducedLogInteraction{Open: true, Recovery: &ComputedRecoveryInteraction{}}
	if _, err := selectWaveAction(semanticQuestionOperationDescription(), position, nil); err == nil {
		t.Fatal("published result erased current recovery")
	}
}

func TestQuestionsWaveRequestCoordinatesSelectOnlyCurrentGroups(t *testing.T) {
	old := store.ContentRef{BlobRef: "ancestor", ByteLength: 8}
	current := store.ContentRef{BlobRef: "descendant", ByteLength: 10}
	inputs := []ArtifactRef{{AssignmentArtifactV1, old}, {"old", old}, {AssignmentArtifactV1, current}, {"current", current}}
	members := []waveMemberPosition{{Row: AssignmentState{AssignmentArtifactRef: current, Status: "authorized"}}}
	selected := semanticQuestionRequestsForMembersV8(inputs, members)
	if len(selected) != 2 || selected[0].Content != current || selected[1].Content != current {
		t.Fatalf("current data group=%+v", selected)
	}
	members[0].Attempts = []ReducedLogAttempt{{Status: "complete"}}
	if got := semanticQuestionRequestsForMembersV8(inputs, members); len(got) != 0 {
		t.Fatal("started member reopened an obsolete request", got)
	}
}

func TestQuestionsWaveRequiresReaderLinkBeforeFinalOwnerClosure(t *testing.T) {
	description := semanticQuestionOperationDescription()
	position := wavePosition{Owner: &StepState{StepRef: "framing_questions", StageRef: "framing", Status: "running"}, PublishedResult: store.ContentRef{BlobRef: "questionnaire", ByteLength: 13}, MissingReaderOutput: semanticQuestionPresentationV1}
	action, err := selectWaveAction(description, position, nil)
	if err != nil || action.Kind != wavePublishReaderOutput || action.OutputType != semanticQuestionPresentationV1 {
		t.Fatalf("reader publication=%+v %v", action, err)
	}
	position.MissingReaderOutput = ""
	position.FinalOwningOperation = true
	position.OwnerResult = store.ContentRef{BlobRef: "context", ByteLength: 7}
	action, err = selectWaveAction(description, position, nil)
	if err != nil || action.Kind != waveFinishOwner {
		t.Fatalf("empty final owner=%+v %v", action, err)
	}
	position.FinalOwningOperation = false
	action, err = selectWaveAction(description, position, nil)
	if err != nil || action.Kind != waveReturnOutcome || action.Outcome != StageCompleted {
		t.Fatalf("nonempty logical Wave=%+v %v", action, err)
	}
}
