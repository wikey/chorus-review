package run

import (
	"reflect"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/store"
)

func assert051QuestionsPublications(t *testing.T, reader *store.Store, path, counter string, state State, answered bool) {
	t.Helper()
	resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
	if err != nil {
		t.Fatal(err)
	}
	questions := stepByRef(&state, "framing_questions")
	factsRef, ok := publishedStepOutput(questions, semanticQuestionPresentationV1)
	if !ok {
		t.Fatal("physical Questions prefix lacks its semantic presentation")
	}
	facts, err := readJSON[semanticQuestionPresentationWireV1](reader, factsRef)
	if err != nil {
		t.Fatal(err)
	}
	wave, err := readJSON[rawBallotWaveV2](reader, facts.BallotWaveRef)
	if err != nil {
		t.Fatal(err)
	}
	shapes := []store.ContentRef{}
	for _, name := range []string{"raw-ballot-wave-v2", "raw-finding-ballot-v2", "semantic-framing-questions-v1", "framing-text-answers-v1"} {
		ref, _, err := capturedForwardSchema(reader, resolution, name)
		if err != nil {
			t.Fatal(err)
		}
		shapes = append(shapes, ref)
	}
	var answer, brief store.ContentRef
	full, err := ReadReducedRunLogV2(reader, path)
	if err != nil || full.FirstUnreadable != nil {
		t.Fatal(err)
	}
	for _, interaction := range full.State.Interactions {
		if interaction.Presentation == "framing_questions" && interaction.Answer != nil {
			answer, brief = *interaction.Answer, *interaction.Presented
		}
	}
	counselCalls := 0
	for _, entry := range full.Entries {
		if entry.Kind == "call_authorized" && entry.StepRef != nil && *entry.StepRef == "framing_counsel" {
			counselCalls++
		}
	}
	cuts := []framingPublicationCut051{
		{"facts", "framing_questions", "artifact_published", semanticQuestionPresentationV1, false},
		{"closed", "framing_questions", "stage_finished", "", false},
		{"handoff", "framing_counsel", "stage_started", "", false},
	}
	if answered {
		cuts = append(cuts,
			framingPublicationCut051{"answered", "framing_questions", "interaction_answered", "", false},
			framingPublicationCut051{"packet", "framing_questions", "artifact_published", deliberate.SemanticAnswerPacketV1Schema, false},
			framingPublicationCut051{"outcome", "framing_questions", "artifact_published", semanticQuestionOutcomeV1, false})
	}
	for _, cut := range cuts {
		faults := []string{"ordinary", "internal schemas absent", "old profile absent"}
		if cut.name == "facts" || !answered {
			faults = append(faults, "old ballot values absent")
		}
		if answered && cut.name != "facts" {
			faults = append(faults, "old brief absent")
		}
		if answered && (cut.name == "packet" || cut.name == "outcome" || cut.name == "closed" || cut.name == "handoff") {
			faults = append(faults, "old answer operands absent", "needed handoff facts absent")
		}
		if cut.name == "facts" || cut.name == "answered" {
			faults = append(faults, "needed facts absent")
		}
		// A replay from any cut at or past the Questions closure now advances
		// through the one-invocation Counsel dispatch to the portfolio boundary;
		// only the pre-closure facts cut stops at the re-presented Questions.
		dispatchCuts := !(answered && cut.name == "facts")
		for _, fault := range faults {
			t.Run(cut.name+"/"+fault, func(t *testing.T) {
				remove := []store.ContentRef{}
				wantError := false
				switch fault {
				case "internal schemas absent":
					remove = append(remove, shapes...)
				case "old profile absent":
					remove = append(remove, resolution.EffectiveProfile.ResolvedProfileRef)
					wantError = dispatchCuts
				case "old ballot values absent":
					remove = append(remove, wave.ResponseRefs...)
					wantError = dispatchCuts
				case "old brief absent":
					remove = append(remove, brief)
				case "old answer operands absent":
					remove = append(remove, answer, facts.QuestionnaireRef, facts.BallotWaveRef)
					wantError = true
				case "needed facts absent", "needed handoff facts absent":
					remove, wantError = append(remove, factsRef), true
				}
				expectedCalls := map[string]int{}
				if dispatchCuts && !wantError {
					expectedCalls["framing_counsel"] = counselCalls
				}
				assert051PublicationReplay(t, reader, path, counter, cut, remove, wantError, expectedCalls, func(after State) {
					if answered && cut.name == "facts" {
						if after.PendingInteraction == nil || stepByRef(&after, "framing_questions").Status != "awaiting_input" {
							t.Fatal("published positive facts did not present the existing questions")
						}
						return
					}
					current, counsel := stepByRef(&after, "framing_questions"), stepByRef(&after, "framing_counsel")
					orig := stepByRef(&state, "framing_counsel")
					members := func(step *StepState) []ArtifactRef {
						refs := []ArtifactRef{}
						for _, output := range step.Outputs {
							if output.ArtifactType == catalog.ProblemCounselArtifactType {
								refs = append(refs, output)
							}
						}
						return refs
					}
					if current == nil || current.Status != "completed" || !reflect.DeepEqual(current.Outputs, questions.Outputs) || counsel == nil || counsel.Status != "completed" || len(counsel.Inputs) == 0 || counsel.Inputs[0] != orig.Inputs[0] || answered && (len(counsel.Inputs) < 2 || counsel.Inputs[1] != orig.Inputs[1]) || after.PendingInteraction == nil {
						t.Fatal("publication changed accepted facts/answers or lost the exact one-invocation Counsel completion")
					}
					// A redispatch legitimately re-records its own assignment
					// bookkeeping; the accepted member results stay exact.
					if !reflect.DeepEqual(members(counsel), members(orig)) {
						t.Fatal("publication replay changed accepted Counsel member results")
					}
					if _, published := publishedStepOutput(counsel, "chorus-review.counsel-wave.v1"); !published {
						t.Fatal("publication replay lost the Counsel result publication")
					}
				})
			})
		}
	}
}
