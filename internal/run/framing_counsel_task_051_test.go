package run

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/normalize"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

// counselWaveRoles051 returns the recorded role ids of the Counsel handoff's
// ballot wave, for role-local task probes.
func counselWaveRoles051(t *testing.T, reader *store.Store, state State) []string {
	t.Helper()
	step := stepByRef(&state, "framing_counsel")
	if step == nil || len(step.Inputs) == 0 {
		t.Fatal("counsel handoff absent")
	}
	waveRef := step.Inputs[0].Content
	if step.Inputs[0].ArtifactType == semanticQuestionPresentationV1 {
		presentation, err := readJSON[semanticQuestionPresentationWireV1](reader, waveRef)
		if err != nil {
			t.Fatal(err)
		}
		waveRef = presentation.BallotWaveRef
	}
	wave, err := readJSON[rawBallotWaveV2](reader, waveRef)
	if err != nil || len(wave.BallotRefs) == 0 {
		t.Fatal("ballot wave unavailable", err)
	}
	roles := []string{}
	for _, ref := range wave.BallotRefs {
		ballot, err := readJSON[rawFindingBallotV2](reader, ref)
		if err != nil {
			t.Fatal(err)
		}
		roles = append(roles, ballot.RoleID)
	}
	return roles
}

// This stored-state probe covers task projection, not initial run preparation.
func Test051CounselTaskCapture(t *testing.T) {
	for _, variant := range []string{"no_questions", "answered", "qualified_answer", "all_zero"} {
		t.Run(variant, func(t *testing.T) {
			reader, _, err := store.OpenWriter(filepath.Join(t.TempDir(), "run"))
			if err != nil {
				t.Fatal(err)
			}
			put := func(value any) store.ContentRef {
				t.Helper()
				ref, err := putJSON(reader, value)
				if err != nil {
					t.Fatal(err)
				}
				return ref
			}
			input := deliberate.FramingInputV2{ReviewContextRef: put(deliberate.ReviewContext{}), Findings: []deliberate.FramingFinding{{Finding: normalize.Finding{StableFindingRef: "f1", CanonicalizedFields: map[string]any{"description": "Complete finding — Ω."}}}}}
			inputRef := put(input)
			response := deliberate.RawFindingBallotResponse{Judgments: []deliberate.RawFindingJudgment{{FindingRef: "f1", Disposition: "build", MajorEffort: true, Rationale: "Keep the original ballot's qualification.", Amendments: []deliberate.FindingBoundaryAmendment{}}}}
			responseRef := put(response)
			ballotRef := put(rawFindingBallotV2{RoleID: "systems_architect", ResponseRef: responseRef})
			waveRef := put(rawBallotWaveV2{BallotRefs: []store.ContentRef{ballotRef}})
			question := deliberate.SemanticQuestion{QuestionRef: "q1", Text: "How should the bounded change preserve Ω?", Premise: "The original finding remains relevant.", AskingNowReason: "The operator can qualify the selected work.", FindingRefs: []string{"f1"}, SupportRefs: []deliberate.CounselSourceLocation{{ContentRef: inputRef, Pointer: "/findings/0"}}, OfferedOutcomes: []deliberate.SemanticQuestionOutcome{}, Dependencies: []deliberate.SemanticQuestionDependency{}}
			questionnaireRef := put(deliberate.SemanticQuestionsV1{Questions: []deliberate.SemanticQuestion{question}})
			presentation := semanticQuestionPresentationWireV1{Schema: semanticQuestionPresentationV1, QuestionnaireRef: questionnaireRef, BallotWaveRef: waveRef, PresentedQuestionRefs: []string{}}
			answered := variant == "answered" || variant == "qualified_answer"
			if answered {
				presentation.PresentedQuestionRefs = []string{"q1"}
			}
			presentationRef := put(presentation)
			text := "  Preserve the observed qualification Ω.  "
			if variant == "qualified_answer" {
				text = "Implement the bounded correction.\nKeep the remaining uncertainty explicit."
			}
			answers := []deliberate.SemanticTextAnswer{{QuestionRef: "q1", Text: text}}
			packetRef := put(deliberate.SemanticAnswerPacketV1{PacketSchema: deliberate.SemanticAnswerPacketV1Schema, QuestionnaireRef: questionnaireRef, PresentedQuestionRefs: presentation.PresentedQuestionRefs, Answers: answers})
			inputs := []ArtifactRef{{ArtifactType: semanticQuestionPresentationV1, Content: presentationRef}}
			if answered {
				inputs = append(inputs, ArtifactRef{ArtifactType: deliberate.SemanticAnswerPacketV1Schema, Content: packetRef})
			}
			state := State{Steps: []StepState{
				{StepRef: "framing_input", Status: "completed"},
				{StepRef: "framing_ballots", Status: "completed", Inputs: []ArtifactRef{{ArtifactType: deliberate.FramingInputSchemaV2, Content: inputRef}, {ArtifactType: framingInputFamilyV8.ResultType, Content: put(interactionOutcomeV2{Action: "use_presented"})}}},
				{StepRef: "framing_questions", Status: "completed"},
				{StageRef: "framing", StepRef: "framing_counsel", Status: "running", Inputs: inputs},
			}}
			limits := map[string]int{"high": 2, "medium": 4, "low": 100}
			if variant == "all_zero" {
				limits = map[string]int{"high": 0, "medium": 0, "low": 0}
			}
			resolution := ConfigurationResolutionV8{EffectiveProfile: EffectiveProfileV8{CounselPriorityLimits: limits}}
			task, err := readCounselTaskInputV8(reader, state, resolution, "systems_architect")
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(task.PriorityLimits, limits) {
				t.Fatalf("captured limits missing or changed: %#v", task.PriorityLimits)
			}
			limits["high"] = 99
			if task.PriorityLimits["high"] == 99 {
				t.Fatal("task aliases the resolution's mutable limit map")
			}
			if !reflect.DeepEqual(task.Findings, input.Findings) || task.OwnBallot == nil || !reflect.DeepEqual(*task.OwnBallot, request.SemanticQuestionsBallotInput{Alias: "ballot:systems_architect", RoleRef: "systems_architect", BallotRef: ballotRef, Response: response}) {
				t.Fatal("selected findings or original ballot changed")
			}
			want := map[string]deliberate.CounselSourceLocation{"finding:f1": {ContentRef: inputRef, Pointer: "/findings/0"}, "ballot:systems_architect": {ContentRef: responseRef}}
			context := request.CounselSemanticContext{Questions: []request.CounselSemanticQuestion{}, Answers: []deliberate.SemanticTextAnswer{}}
			if answered {
				want["question:q1"] = deliberate.CounselSourceLocation{ContentRef: questionnaireRef, Pointer: "/questions/0"}
				want["answer:q1"] = deliberate.CounselSourceLocation{ContentRef: packetRef, Pointer: "/answers/0"}
				context.Questions = []request.CounselSemanticQuestion{{QuestionRef: question.QuestionRef, Text: question.Text, Premise: question.Premise, AskingNowReason: question.AskingNowReason, FindingRefs: question.FindingRefs, SupportRefs: question.SupportRefs, OfferedOutcomes: question.OfferedOutcomes, Dependencies: question.Dependencies}}
				context.Answers = answers
			}
			if !reflect.DeepEqual(task.QuestionContext, &context) {
				t.Fatalf("presented Questions or logical answers changed: %#v", task.QuestionContext)
			}
			if !reflect.DeepEqual(task.SupportAliases, want) {
				t.Fatalf("task location table: %#v, want %#v", task.SupportAliases, want)
			}
			// A role without its own recorded ballot is unavailable required
			// input: no peer fallback, omission or summary is supplied.
			if _, err := readCounselTaskInputV8(reader, state, resolution, "peer_without_ballot"); err == nil {
				t.Fatal("missing own ballot admitted a peer-free task")
			}
		})
	}
}
