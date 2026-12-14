package run

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/store"
	terminaldomain "github.com/wikey/chorus-review/internal/terminal"
)

func questionAnswerResponse051(brief semanticQuestionBriefV1, text string) deliberate.SemanticAnswersResponseV1 {
	return deliberate.SemanticAnswersResponseV1{ResponseSchema: deliberate.FramingTextAnswersV1Schema, Action: "continue", QuestionnaireRef: brief.Facts.QuestionnaireRef, Answers: []deliberate.SemanticTextAnswer{{QuestionRef: brief.Facts.PresentedQuestionRefs[0], Text: text}}}
}
func questionAnswerBrief051(t *testing.T, path string) semanticQuestionBriefV1 {
	t.Helper()
	state := readRunState(t, path)
	if state.PendingInteraction == nil {
		t.Fatal("Questions is not pending")
	}
	v, e := readJSON[semanticQuestionBriefV1](mustReader(t, path), state.PendingInteraction.Brief)
	if e != nil {
		t.Fatal(e)
	}
	return v
}
func questionAnswerPacket051(t *testing.T, path string) (store.ContentRef, deliberate.SemanticAnswerPacketV1) {
	t.Helper()
	state := readRunState(t, path)
	ref, ok := publishedStepOutput(stepByRef(&state, "framing_questions"), deliberate.SemanticAnswerPacketV1Schema)
	if !ok {
		t.Fatal("accepted text answer packet absent")
	}
	v, e := readJSON[deliberate.SemanticAnswerPacketV1](mustReader(t, path), ref)
	if e != nil {
		t.Fatal(e)
	}
	return ref, v
}
func questionAnswerCalls051(t *testing.T, path string) int {
	t.Helper()
	v, e := mustReader(t, path).ReadRunLogV2(path)
	if e != nil {
		t.Fatal(e)
	}
	n := 0
	for _, entry := range v.Entries {
		if entry.Kind == "call_authorized" {
			n++
		}
	}
	return n
}
func questionAnswerLog051(t *testing.T, path string) []byte {
	t.Helper()
	b, e := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func questionAnswerRemove051(t *testing.T, reader *store.Store, ref store.ContentRef) {

	t.Helper()
	p, e := reader.BlobPath(ref)
	if e != nil {
		t.Fatal(e)
	}
	b, e := os.ReadFile(p)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.Remove(p); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() {
		if e := os.WriteFile(p, b, 0600); e != nil {
			t.Error(e)
		}
	})
}

func Test051TextAnswerNative(t *testing.T) {
	for _, text := range []string{
		"Require repeatability only for this correction.",
		"Use recorded deterministic seeds and compare with independently authored expected outputs.",
		"  Prefer repeatability for this boundary, provided a separate oracle checks correctness.\nΩ  ",
		"The premise is incomplete: repeatable output can still be wrong. Keep that distinction explicit.",
		"This remains unresolved until the data owner identifies an independent reference; carry the uncertainty forward.",
	} {
		t.Run(text, func(t *testing.T) {
			_, path, state := questionNativeToGeneration051(t, "aria", false)
			brief := questionAnswerBrief051(t, path)
			calls := questionAnswerCalls051(t, path)
			response := questionAnswerResponse051(brief, text)
			result, err := questionNativeCue051(t, path, state.PendingInteraction.InteractionRef, response)
			if err != nil || result.Outcome == "failed" {
				t.Fatalf("substantive text answer refused: %+v %v", result, err)
			}
			_, packet := questionAnswerPacket051(t, path)
			if packet.PacketSchema != deliberate.SemanticAnswerPacketV1Schema || packet.QuestionnaireRef != brief.Facts.QuestionnaireRef || !reflect.DeepEqual(packet.Answers, response.Answers) || !reflect.DeepEqual(packet.PresentedQuestionRefs, brief.Facts.PresentedQuestionRefs) {
				t.Fatalf("verbatim answer changed: %+v", packet)
			}
			state = readRunState(t, path)
			counsel := stepByRef(&state, "framing_counsel")
			if result.Status == nil || *result.Status != "awaiting_input" || state.PendingInteraction == nil || stepByRef(&state, "framing_questions").Status != "completed" || counsel == nil || counsel.Status != "completed" || len(counsel.Inputs) < 2 || counsel.Inputs[0].ArtifactType != semanticQuestionPresentationV1 || counsel.Inputs[1].ArtifactType != deliberate.SemanticAnswerPacketV1Schema || questionAnswerCalls051(t, path) != calls+1 {
				t.Fatalf("answer handoff lost its one-invocation Counsel completion: %+v %+v", result, counsel)
			}
		})
	}
}

func Test051TextAnswerFreshRefusals(t *testing.T) {
	_, path, state := questionNativeToGeneration051(t, "aria", false)
	brief := questionAnswerBrief051(t, path)
	id := state.PendingInteraction.InteractionRef
	for _, change := range []struct {
		name   string
		mutate func(*deliberate.SemanticAnswersResponseV1)
	}{
		{"omitted", func(v *deliberate.SemanticAnswersResponseV1) { v.Answers = nil }},
		{"duplicate", func(v *deliberate.SemanticAnswersResponseV1) { v.Answers = append(v.Answers, v.Answers[0]) }},
		{"foreign", func(v *deliberate.SemanticAnswersResponseV1) { v.Answers[0].QuestionRef = "unpresented" }},
		{"blank", func(v *deliberate.SemanticAnswersResponseV1) { v.Answers[0].Text = " \n\t" }},
		{"stale questionnaire", func(v *deliberate.SemanticAnswersResponseV1) { v.QuestionnaireRef = brief.ResponseSchema }},
		{"hidden Stop answers", func(v *deliberate.SemanticAnswersResponseV1) { v.Action = "stop" }},
		{"unsupported action", func(v *deliberate.SemanticAnswersResponseV1) { v.Action = "skip" }},
	} {
		t.Run(change.name, func(t *testing.T) {
			response := questionAnswerResponse051(brief, "Keep reference correctness unresolved.")
			change.mutate(&response)
			before := questionAnswerLog051(t, path)
			result, e := questionNativeCue051(t, path, id, response)
			if e == nil && result.Outcome != "failed" {
				t.Fatalf("invalid response admitted: %+v", result)
			}
			if !bytes.Equal(before, questionAnswerLog051(t, path)) || !reflect.DeepEqual(state, readRunState(t, path)) {
				t.Fatal("refusal changed committed log/state")
			}
		})
	}
	t.Run("stale interaction", func(t *testing.T) {
		before := questionAnswerLog051(t, path)
		result, e := questionNativeCue051(t, path, id+"-stale", questionAnswerResponse051(brief, "Keep this unresolved."))
		if e == nil && result.Outcome != "failed" {
			t.Fatal("stale interaction admitted")
		}
		if !bytes.Equal(before, questionAnswerLog051(t, path)) {
			t.Fatal("stale Cue changed log")
		}
	})
	t.Run("missing captured schema", func(t *testing.T) {
		questionAnswerRemove051(t, mustReader(t, path), brief.ResponseSchema)
		before := questionAnswerLog051(t, path)
		result, e := questionNativeCue051(t, path, id, questionAnswerResponse051(brief, "Keep this unresolved."))
		if e == nil && result.Outcome != "failed" {
			t.Fatal("missing captured schema replaced by builtin")
		}
		if !bytes.Equal(before, questionAnswerLog051(t, path)) {
			t.Fatal("missing schema changed log")
		}
	})
	result, e := questionNativeCue051(t, path, id, questionAnswerResponse051(brief, "Keep this unresolved until an independent oracle is named."))
	if e != nil || result.Outcome == "failed" {
		t.Fatalf("valid answer after refusals: %+v %v", result, e)
	}
}

// Two recorded publication rows are a synthetic reader/answer fixture, not a
// claim that the finite generator produced two questions.
func questionAnswerTwoRecorded051(t *testing.T, path string) semanticQuestionBriefV1 {
	t.Helper()
	reader := mustReader(t, path)
	state := readRunState(t, path)
	brief := questionAnswerBrief051(t, path)
	oldQuestionnaire := brief.Facts.QuestionnaireRef
	questions, e := readJSON[deliberate.SemanticQuestionsV1](reader, oldQuestionnaire)
	if e != nil {
		t.Fatal(e)
	}
	second := questions.Questions[0]
	second.QuestionRef = "recorded-second-question"
	second.Text = "Which scope qualification should apply?"
	second.OfferedOutcomes = []deliberate.SemanticQuestionOutcome{}
	questions.Questions = append(questions.Questions, second)
	questionnaire, e := putJSON(reader, questions)
	if e != nil {
		t.Fatal(e)
	}
	oldPresentation, ok := publishedStepOutput(stepByRef(&state, "framing_questions"), semanticQuestionPresentationV1)
	if !ok {
		t.Fatal("missing presentation")
	}
	brief.Facts.QuestionnaireRef = questionnaire
	brief.Facts.PresentedQuestionRefs = append(slices.Clone(brief.Facts.PresentedQuestionRefs), second.QuestionRef)
	presentation, e := putJSON(reader, brief.Facts)
	if e != nil {
		t.Fatal(e)
	}
	newBrief, e := putJSON(reader, brief)
	if e != nil {
		t.Fatal(e)
	}
	replacements := map[store.ContentRef]store.ContentRef{oldQuestionnaire: questionnaire, oldPresentation: presentation, state.PendingInteraction.Brief: newBrief}
	log, e := reader.ReadRunLogV2(path)
	if e != nil {
		t.Fatal(e)
	}
	var data []byte
	for _, entry := range log.Entries {
		if entry.StepRef != nil && *entry.StepRef == "framing_questions" && (entry.Kind == "artifact_published" || entry.Kind == "interaction_requested") {
			for i, ref := range entry.Refs {
				if next, ok := replacements[ref]; ok {
					entry.Refs[i] = next
				}
			}
		}
		b, e := json.Marshal(entry)
		if e != nil {
			t.Fatal(e)
		}
		data = append(data, b...)
		data = append(data, '\n')
	}
	if e = os.WriteFile(filepath.Join(path, store.RunLogV2Name), data, 0600); e != nil {
		t.Fatal(e)
	}
	return questionAnswerBrief051(t, path)
}
func Test051TextAnswerSuppliedOrder(t *testing.T) {
	_, path, _ := questionNativeToGeneration051(t, "aria", false)
	brief := questionAnswerTwoRecorded051(t, path)
	state := readRunState(t, path)
	response := questionAnswerResponse051(brief, "  The first premise is too broad.\nPreserve this correction. ")
	response.Answers = append([]deliberate.SemanticTextAnswer{{QuestionRef: brief.Facts.PresentedQuestionRefs[1], Text: "Unresolved pending a separate oracle."}}, response.Answers...)
	result, e := questionNativeCue051(t, path, state.PendingInteraction.InteractionRef, response)
	if e != nil || result.Outcome == "failed" {
		t.Fatalf("supplied order refused: %+v %v", result, e)
	}
	_, packet := questionAnswerPacket051(t, path)
	if !reflect.DeepEqual(packet.Answers, response.Answers) || !reflect.DeepEqual(packet.PresentedQuestionRefs, brief.Facts.PresentedQuestionRefs) {
		t.Fatalf("answer order changed: %+v", packet)
	}
}

func Test051TextAnswerPublicationCuts(t *testing.T) {
	for _, boundary := range []string{"accepted", "packet", "outcome", "closed"} {
		t.Run(boundary, func(t *testing.T) {
			_, path, state := questionNativeToGeneration051(t, "aria", false)
			reader := mustReader(t, path)
			brief := questionAnswerBrief051(t, path)
			id := state.PendingInteraction.InteractionRef
			calls := questionAnswerCalls051(t, path)
			response := questionAnswerResponse051(brief, "  Require a separate correctness oracle; repeatability alone is insufficient.\nUnresolved until that oracle is named.  ")
			result, e := questionNativeCue051(t, path, id, response)
			if e != nil || result.Outcome == "failed" {
				t.Fatalf("Cue: %+v %v", result, e)
			}
			wantRef, wantPacket := questionAnswerPacket051(t, path)
			log, e := ReadReducedRunLogV2(reader, path)
			if e != nil {
				t.Fatal(e)
			}
			cut := 0
			for i, entry := range log.Entries {
				if entry.StepRef == nil || *entry.StepRef != "framing_questions" {
					continue
				}
				if boundary == "accepted" && entry.Kind == "interaction_answered" || boundary == "packet" && entry.Kind == "artifact_published" && entry.Facts["artifact_type"] == deliberate.SemanticAnswerPacketV1Schema || boundary == "outcome" && entry.Kind == "artifact_published" && entry.Facts["artifact_type"] == semanticQuestionOutcomeV1 || boundary == "closed" && entry.Kind == "stage_finished" {
					cut = i + 1
					break
				}
			}
			if cut == 0 {
				t.Fatalf("missing cut %s", boundary)
			}
			raw := questionAnswerLog051(t, path)
			if e = os.WriteFile(filepath.Join(path, store.RunLogV2Name), bytes.Join(bytes.SplitAfter(raw, []byte{'\n'})[:cut], nil), 0600); e != nil {
				t.Fatal(e)
			}
			// One-invocation boundary semantics: Continue re-derives the
			// truncated Counsel tail in the same invocation, and its recorded
			// input chain re-reads the questionnaire. The schema and the raw
			// operator answer stay removable: the packet repair reuses the
			// published packet, and nothing re-reads the captured schema.
			questionAnswerRemove051(t, reader, brief.ResponseSchema)
			if boundary != "accepted" {
				questionAnswerRemove051(t, reader, *log.State.Interactions[id].Answer)
			}
			result, e = (Service{}).Continue(context.Background(), path)
			if e != nil || result.Outcome == "failed" {
				t.Fatalf("cut repair: %+v %v", result, e)
			}
			gotRef, gotPacket := questionAnswerPacket051(t, path)
			// The cut removed exactly the Counsel call; one-invocation
			// re-entry re-derives that one Counsel dispatch in the same
			// invocation. The Questions packet repair itself adds no call.
			if gotRef != wantRef || !reflect.DeepEqual(gotPacket, wantPacket) || questionAnswerCalls051(t, path) != calls+1 {
				t.Fatal("cut changed accepted packet or regenerated")
			}
			state = readRunState(t, path)
			if stepByRef(&state, "framing_counsel") == nil {
				t.Fatal("cut lost Counsel handoff")
			}
		})
	}
}

func Test051TextAnswerStop(t *testing.T) {
	for _, boundary := range []string{"complete", "accepted", "outcome", "closed"} {
		t.Run(boundary, func(t *testing.T) {
			_, path, state := questionNativeToGeneration051(t, "aria", false)
			reader := mustReader(t, path)
			brief := questionAnswerBrief051(t, path)
			calls := questionAnswerCalls051(t, path)
			response := deliberate.SemanticAnswersResponseV1{ResponseSchema: deliberate.FramingTextAnswersV1Schema, Action: "stop", QuestionnaireRef: brief.Facts.QuestionnaireRef}
			result, e := questionNativeCue051(t, path, state.PendingInteraction.InteractionRef, response)
			if e != nil || result.Outcome == "failed" {
				t.Fatalf("Stop: %+v %v", result, e)
			}
			if boundary != "complete" {
				log, e := reader.ReadRunLogV2(path)
				if e != nil {
					t.Fatal(e)
				}
				cut := 0
				for i, entry := range log.Entries {
					if entry.StepRef == nil || *entry.StepRef != "framing_questions" {
						continue
					}
					if boundary == "accepted" && entry.Kind == "interaction_answered" || boundary == "outcome" && entry.Kind == "artifact_published" && entry.Facts["artifact_type"] == semanticQuestionOutcomeV1 || boundary == "closed" && entry.Kind == "stage_finished" {
						cut = i + 1
						break
					}
				}
				if cut == 0 {
					t.Fatal("missing Stop cut")
				}
				raw := questionAnswerLog051(t, path)
				if e = os.WriteFile(filepath.Join(path, store.RunLogV2Name), bytes.Join(bytes.SplitAfter(raw, []byte{'\n'})[:cut], nil), 0600); e != nil {
					t.Fatal(e)
				}
				result, e = (Service{}).Continue(context.Background(), path)
				if e != nil || result.Outcome == "failed" {
					t.Fatalf("Stop repair: %+v %v", result, e)
				}
			}
			state = readRunState(t, path)
			if state.Run.Status != "terminal" || state.Terminal == nil || stepByRef(&state, "framing_counsel") != nil {
				t.Fatal("Stop continued to Counsel")
			}
			terminal, e := readJSON[terminaldomain.TerminalResponse](reader, state.Terminal.Content)
			if e != nil || terminal.Disposition != "cancelled" {
				t.Fatalf("Stop terminal: %+v %v", terminal, e)
			}
			if _, ok := publishedStepOutput(stepByRef(&state, "framing_questions"), deliberate.SemanticAnswerPacketV1Schema); ok {
				t.Fatal("Stop fabricated answers")
			}
			before := questionAnswerLog051(t, path)
			result, e = (Service{}).Continue(context.Background(), path)
			if e != nil || result.Outcome == "failed" || !bytes.Equal(before, questionAnswerLog051(t, path)) || questionAnswerCalls051(t, path) != calls {
				t.Fatalf("Stop reopen changed state: %+v %v", result, e)
			}
		})
	}
}
