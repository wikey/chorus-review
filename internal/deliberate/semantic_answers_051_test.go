package deliberate

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
	productschema "github.com/wikey/chorus-review/schemas"
)

func semanticAnswer051Schema(t *testing.T) []byte {
	t.Helper()
	shape, err := productschema.Read("framing-text-answers-v1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	return shape
}

func semanticAnswer051Questionnaire() store.ContentRef {
	return store.ContentRef{BlobRef: "sha256:" + strings.Repeat("e", 64), ByteLength: 321}
}

func semanticAnswer051Presented() []string {
	return []string{"q-1", "q-2", "q-3"}
}

func semanticAnswer051Entry(ref, text string) map[string]any {
	return map[string]any{"question_ref": ref, "text": text}
}

func semanticAnswer051Answers(refs []string, text string) []any {
	answers := make([]any, 0, len(refs))
	for _, ref := range refs {
		answers = append(answers, semanticAnswer051Entry(ref, text))
	}
	return answers
}

func semanticAnswer051Response(action string, answers []any) map[string]any {
	return map[string]any{
		"response_schema":   "chorus-review.framing-text-answers.v1",
		"action":            action,
		"questionnaire_ref": map[string]any{"blob_ref": semanticAnswer051Questionnaire().BlobRef, "byte_length": semanticAnswer051Questionnaire().ByteLength},
		"answers":           answers,
	}
}

func semanticAnswer051Wire(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func semanticAnswer051Admit(t *testing.T, value any) (SemanticAnswersResponseV1, error) {
	t.Helper()
	return DecodeSemanticAnswers(semanticAnswer051Wire(t, value), semanticAnswer051Schema(t), semanticAnswer051Questionnaire(), semanticAnswer051Presented())
}

func Test051SemanticTextAnswerAdmission(t *testing.T) {
	t.Run("continue_complete", func(t *testing.T) {
		value, err := semanticAnswer051Admit(t, semanticAnswer051Response("continue", semanticAnswer051Answers([]string{"q-1", "q-2", "q-3"}, "Resolved as stated.")))
		if err != nil {
			t.Fatal(err)
		}
		want := []SemanticTextAnswer{{QuestionRef: "q-1", Text: "Resolved as stated."}, {QuestionRef: "q-2", Text: "Resolved as stated."}, {QuestionRef: "q-3", Text: "Resolved as stated."}}
		if !reflect.DeepEqual(value.Answers, want) {
			t.Fatal("complete answer set was not admitted exactly as supplied")
		}
	})
	t.Run("continue_reordered_supplied_order", func(t *testing.T) {
		value, err := semanticAnswer051Admit(t, semanticAnswer051Response("continue", semanticAnswer051Answers([]string{"q-3", "q-1", "q-2"}, "Resolved as stated.")))
		if err != nil {
			t.Fatalf("an equality-to-presentation-order rule rejected supplied order: %v", err)
		}
		want := []SemanticTextAnswer{{QuestionRef: "q-3", Text: "Resolved as stated."}, {QuestionRef: "q-1", Text: "Resolved as stated."}, {QuestionRef: "q-2", Text: "Resolved as stated."}}
		if !reflect.DeepEqual(value.Answers, want) {
			t.Fatal("admission sorted or rewrote the supplied answer order")
		}
	})
	t.Run("continue_zero_presented", func(t *testing.T) {
		value, err := DecodeSemanticAnswers(semanticAnswer051Wire(t, semanticAnswer051Response("continue", []any{})), semanticAnswer051Schema(t), semanticAnswer051Questionnaire(), []string{})
		if err != nil {
			t.Fatal(err)
		}
		if len(value.Answers) != 0 {
			t.Fatal("empty presentation admitted answers")
		}
	})
	for _, fault := range []struct {
		name  string
		refs  []string
		extra []any
	}{
		{"missing_presented_ref", []string{"q-1", "q-2"}, nil},
		{"extra_unasked_ref", []string{"q-1", "q-2", "q-3"}, []any{semanticAnswer051Entry("q-4", "Resolved as stated.")}},
		{"duplicate_presented_ref", []string{"q-1", "q-2", "q-2", "q-3"}, nil},
	} {
		t.Run(fault.name, func(t *testing.T) {
			answers := append(semanticAnswer051Answers(fault.refs, "Resolved as stated."), fault.extra...)
			if _, err := semanticAnswer051Admit(t, semanticAnswer051Response("continue", answers)); err == nil {
				t.Fatal("answer set did not bind exactly the presented questions")
			}
		})
	}
	t.Run("wrong_questionnaire_ref", func(t *testing.T) {
		foreign := semanticAnswer051Response("continue", semanticAnswer051Answers([]string{"q-1", "q-2", "q-3"}, "Resolved as stated."))
		foreign["questionnaire_ref"].(map[string]any)["byte_length"] = int64(322)
		if _, err := semanticAnswer051Admit(t, foreign); err == nil {
			t.Fatal("answers for a different questionnaire admitted")
		}
	})
	for _, field := range []string{"response_schema", "action", "questionnaire_ref"} {
		for _, fault := range []string{"missing", "null"} {
			t.Run("required/"+field+"/"+fault, func(t *testing.T) {
				response := semanticAnswer051Response("continue", semanticAnswer051Answers([]string{"q-1", "q-2", "q-3"}, "Resolved as stated."))
				if fault == "missing" {
					delete(response, field)
				} else {
					response[field] = nil
				}
				if _, err := semanticAnswer051Admit(t, response); err == nil {
					t.Fatal("missing/null mandatory content admitted")
				}
			})
		}
	}
	t.Run("continue_without_answers", func(t *testing.T) {
		response := semanticAnswer051Response("continue", semanticAnswer051Answers([]string{"q-1", "q-2", "q-3"}, "Resolved as stated."))
		delete(response, "answers")
		if _, err := semanticAnswer051Admit(t, response); err == nil {
			t.Fatal("continue without an answer list admitted")
		}
	})
	t.Run("unknown_action", func(t *testing.T) {
		if _, err := semanticAnswer051Admit(t, semanticAnswer051Response("postpone", semanticAnswer051Answers([]string{"q-1", "q-2", "q-3"}, "Resolved as stated."))); err == nil {
			t.Fatal("action outside continue and stop admitted")
		}
	})
	t.Run("blank_question_ref", func(t *testing.T) {
		answers := semanticAnswer051Answers([]string{"q-1", "q-2", "q-3"}, "Resolved as stated.")
		answers[0].(map[string]any)["question_ref"] = " \n\t "
		if _, err := semanticAnswer051Admit(t, semanticAnswer051Response("continue", answers)); err == nil {
			t.Fatal("blank answer identity admitted")
		}
	})
	for i, blank := range []string{"", " \n\t ", "\u2003\u00a0"} {
		t.Run("blank_text/"+string(rune('a'+i)), func(t *testing.T) {
			answers := semanticAnswer051Answers([]string{"q-1", "q-2", "q-3"}, "Resolved as stated.")
			answers[0].(map[string]any)["text"] = blank
			if _, err := semanticAnswer051Admit(t, semanticAnswer051Response("continue", answers)); err == nil {
				t.Fatal("empty or whitespace-only answer text admitted")
			}
		})
	}
	t.Run("accepted_qualified_corrective_unresolved_and_offered_text", func(t *testing.T) {
		verbatim := "  Yes, provided the rebuild lands first — café 日本語.\nThe earlier premise is wrong; correct it. Undecided, and the offered outcome wording may be quoted verbatim.\t "
		value, err := semanticAnswer051Admit(t, semanticAnswer051Response("continue", semanticAnswer051Answers([]string{"q-1", "q-2", "q-3"}, verbatim)))
		if err != nil {
			t.Fatalf("substantive nonblank answers were refused: %v", err)
		}
		for _, answer := range value.Answers {
			if answer.Text != verbatim {
				t.Fatal("accepted answer text was trimmed or rewritten")
			}
		}
	})
	t.Run("stop_empty_answers", func(t *testing.T) {
		value, err := semanticAnswer051Admit(t, semanticAnswer051Response("stop", []any{}))
		if err != nil {
			t.Fatal(err)
		}
		if len(value.Answers) != 0 {
			t.Fatal("stop produced answers")
		}
	})
	t.Run("stop_absent_answers", func(t *testing.T) {
		response := semanticAnswer051Response("stop", nil)
		delete(response, "answers")
		if _, err := semanticAnswer051Admit(t, response); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("stop_with_hidden_nonempty_answers", func(t *testing.T) {
		response := semanticAnswer051Response("stop", semanticAnswer051Answers([]string{"q-1"}, "Resolved anyway."))
		if _, err := semanticAnswer051Admit(t, response); err == nil {
			t.Fatal("stop with a hidden nonempty answer set admitted")
		}
	})
	t.Run("invalid_json", func(t *testing.T) {
		if _, err := DecodeSemanticAnswers([]byte("{"), semanticAnswer051Schema(t), semanticAnswer051Questionnaire(), semanticAnswer051Presented()); err == nil {
			t.Fatal("malformed JSON admitted")
		}
	})
	t.Run("invalid_unicode", func(t *testing.T) {
		data := []byte(`{"response_schema":"chorus-review.framing-text-answers.v1","action":"continue","questionnaire_ref":{"blob_ref":"sha256:` + strings.Repeat("e", 64) + `","byte_length":321},"answers":[{"question_ref":"q-1","text":"\ud800 unpaired"},{"question_ref":"q-2","text":"ok"},{"question_ref":"q-3","text":"ok"}]}`)
		if _, err := DecodeSemanticAnswers(data, semanticAnswer051Schema(t), semanticAnswer051Questionnaire(), semanticAnswer051Presented()); err == nil {
			t.Fatal("unpaired Unicode surrogate admitted")
		}
	})
	t.Run("captured_schema_mutation_changes_fresh_admission", func(t *testing.T) {
		shape := semanticAnswer051Schema(t)
		loosened := bytes.Replace(shape, []byte(`"response_schema": {"const": "chorus-review.framing-text-answers.v1"}`), []byte(`"response_schema": {"const": "chorus-review.framing-text-answers.v2"}`), 1)
		if string(loosened) == string(shape) {
			t.Fatal("mutation did not change the captured schema")
		}
		foreign := semanticAnswer051Response("continue", semanticAnswer051Answers([]string{"q-1", "q-2", "q-3"}, "Resolved as stated."))
		foreign["response_schema"] = "chorus-review.framing-text-answers.v2"
		if _, err := semanticAnswer051Admit(t, foreign); err == nil {
			t.Fatal("foreign response identity admitted against the canonical schema")
		}
		if _, err := DecodeSemanticAnswers(semanticAnswer051Wire(t, foreign), loosened, semanticAnswer051Questionnaire(), semanticAnswer051Presented()); err != nil {
			t.Fatalf("fresh admission must follow the captured schema: %v", err)
		}
	})
	t.Run("plain_packet_reopens_without_fresh_admission", func(t *testing.T) {
		packet := SemanticAnswerPacketV1{
			PacketSchema:          SemanticAnswerPacketV1Schema,
			QuestionnaireRef:      semanticAnswer051Questionnaire(),
			PresentedQuestionRefs: semanticAnswer051Presented(),
			Answers: []SemanticTextAnswer{
				{QuestionRef: "q-2", Text: "  Corrected order is preserved — café 日本語.\n"},
				{QuestionRef: "q-1", Text: "Undecided pending operator input."},
				{QuestionRef: "q-3", Text: "Resolved as stated."},
			},
		}
		stored, err := json.Marshal(packet)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(stored), "chorus-review.semantic-answer-packet.v1") {
			t.Fatal("recorded packet lost its packet identity")
		}
		var reopened SemanticAnswerPacketV1
		if err := json.Unmarshal(stored, &reopened); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(reopened, packet) {
			t.Fatal("typed packet reopen changed the recorded value")
		}
	})
}
