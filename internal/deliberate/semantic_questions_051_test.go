package deliberate

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
	productschema "github.com/wikey/chorus-review/schemas"
)

func semanticQuestion051Schema(t *testing.T) []byte {
	t.Helper()
	shape, err := productschema.Read("semantic-framing-questions-v1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	return shape
}

func semanticQuestion051Supports() map[string]CounselSourceLocation {
	source := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("a", 64), ByteLength: 123}
	return map[string]CounselSourceLocation{
		"source":         {ContentRef: source},
		"finding-source": {ContentRef: source, Pointer: "/findings/0"},
	}
}

func semanticQuestion051Ballots() map[string]SemanticQuestionBallotBinding {
	generalist := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("c", 64), ByteLength: 77}
	architect := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("d", 64), ByteLength: 88}
	return map[string]SemanticQuestionBallotBinding{
		"generalist-ballot": {RoleRef: "generalist", ContentRef: generalist},
		"architect-ballot":  {RoleRef: "systems_architect", ContentRef: architect},
	}
}

func semanticQuestion051(questionRef string) map[string]any {
	return map[string]any{
		"question_ref":      questionRef,
		"text":              "Should the stored comparison be rebuilt before release?",
		"premise":           "The current comparison was fixed independently.",
		"asking_now_reason": "The release boundary decides whether operators see the change.",
		"finding_refs":      []any{"finding"},
		"support_refs":      []any{"source", "finding-source"},
		"offered_outcomes": []any{map[string]any{
			"outcome_ref":  "outcome-" + questionRef,
			"stance":       "Rebuild the comparison now, keeping the existing evidence.",
			"consequences": []any{"Operators compare against a rebuilt result."},
			"conditions":   []any{"The rebuild preserves accepted behavior."},
			"uncertainty":  "The affected surface has not been measured.",
		}},
		"role_positions": []any{map[string]any{
			"role_ref":       "generalist",
			"ballot_refs":    []any{"generalist-ballot"},
			"position":       "The comparison should be rebuilt while the evidence is fresh.",
			"qualifications": []any{"Do not infer implementation approval."},
		}},
		"dependencies": []any{},
	}
}

func semanticQuestion051Dependency(question map[string]any, ref, condition string) map[string]any {
	question["dependencies"] = []any{map[string]any{"question_ref": ref, "condition": condition}}
	return question
}

func semanticQuestion051Wire(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func semanticQuestion051Admit(t *testing.T, value any) error {
	t.Helper()
	decoded, err := DecodeSemanticQuestions(semanticQuestion051Wire(t, value), semanticQuestion051Schema(t), semanticQuestion051Supports(), semanticQuestion051Ballots())
	if err != nil {
		return err
	}
	return ValidateAdmittedSemanticQuestions(decoded, []string{"finding"})
}

func semanticQuestion051Part(value map[string]any, part string) map[string]any {
	if part == "root" {
		return value
	}
	question := value["questions"].([]any)[0].(map[string]any)
	switch part {
	case "question":
		return question
	case "outcome":
		return question["offered_outcomes"].([]any)[0].(map[string]any)
	case "position":
		return question["role_positions"].([]any)[0].(map[string]any)
	case "dependency":
		return question["dependencies"].([]any)[0].(map[string]any)
	}
	return question
}

func Test051SemanticQuestionAdmission(t *testing.T) {
	t.Run("empty", func(t *testing.T) {
		if err := semanticQuestion051Admit(t, map[string]any{"questions": []any{}}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("substantive", func(t *testing.T) {
		if err := semanticQuestion051Admit(t, map[string]any{"questions": []any{semanticQuestion051("q1")}}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("no_invented_count_quota", func(t *testing.T) {
		questions := make([]any, 0, 7)
		for i := 0; i < 7; i++ {
			questions = append(questions, semanticQuestion051(fmt.Sprintf("q%d", i)))
		}
		if err := semanticQuestion051Admit(t, map[string]any{"questions": questions}); err != nil {
			t.Fatalf("a question-count refusal was invented: %v", err)
		}
	})
	t.Run("same_finding_in_multiple_questions", func(t *testing.T) {
		questions := []any{semanticQuestion051("q1"), semanticQuestion051("q2")}
		if err := semanticQuestion051Admit(t, map[string]any{"questions": questions}); err != nil {
			t.Fatalf("an invented finding partition was imposed: %v", err)
		}
	})
	for _, required := range []struct{ part, fields string }{
		{"root", "questions"},
		{"question", "question_ref text premise asking_now_reason finding_refs support_refs offered_outcomes role_positions dependencies"},
		{"outcome", "outcome_ref stance consequences conditions uncertainty"},
		{"position", "role_ref ballot_refs position qualifications"},
		{"dependency", "question_ref condition"},
	} {
		for _, field := range strings.Fields(required.fields) {
			for _, fault := range []string{"missing", "null"} {
				t.Run(required.part+"/"+field+"/"+fault, func(t *testing.T) {
					value := map[string]any{"questions": []any{semanticQuestion051("q1")}}
					if required.part == "dependency" {
						value["questions"] = append(value["questions"].([]any), semanticQuestion051("other"))
						semanticQuestion051Dependency(semanticQuestion051Part(value, "question"), "other", "The other judgment bounds this one.")
					}
					if err := semanticQuestion051Admit(t, value); err != nil {
						t.Fatalf("invalid pre-mutation baseline: %v", err)
					}
					node := semanticQuestion051Part(value, required.part)
					if fault == "missing" {
						delete(node, field)
					} else {
						node[field] = nil
					}
					if err := semanticQuestion051Admit(t, value); err == nil {
						t.Fatal("missing/null mandatory content admitted")
					}
				})
			}
		}
	}
	for _, required := range []struct{ part, fields string }{
		{"question", "question_ref text premise asking_now_reason"},
		{"outcome", "outcome_ref stance uncertainty"},
		{"position", "role_ref position"},
		{"dependency", "question_ref condition"},
	} {
		for _, field := range strings.Fields(required.fields) {
			for i, blank := range []string{"", " \n\t ", "\u2003\u00a0"} {
				t.Run(fmt.Sprintf("blank/%s/%s/%d", required.part, field, i), func(t *testing.T) {
					value := map[string]any{"questions": []any{semanticQuestion051("q1")}}
					if required.part == "dependency" {
						value["questions"] = append(value["questions"].([]any), semanticQuestion051("other"))
						semanticQuestion051Dependency(semanticQuestion051Part(value, "question"), "other", "The other judgment bounds this one.")
					}
					if err := semanticQuestion051Admit(t, value); err != nil {
						t.Fatalf("invalid pre-mutation baseline: %v", err)
					}
					semanticQuestion051Part(value, required.part)[field] = blank
					if err := semanticQuestion051Admit(t, value); err == nil {
						t.Fatal("blank required text admitted")
					}
				})
			}
		}
	}
	for _, entry := range []struct {
		part  string
		field string
	}{
		{"question", "finding_refs"}, {"question", "support_refs"},
		{"outcome", "consequences"}, {"outcome", "conditions"},
		{"position", "ballot_refs"}, {"position", "qualifications"},
	} {
		t.Run("blank_entry/"+entry.part+"/"+entry.field, func(t *testing.T) {
			value := map[string]any{"questions": []any{semanticQuestion051("q1")}}
			semanticQuestion051Part(value, entry.part)[entry.field] = []any{" \n\t "}
			if err := semanticQuestion051Admit(t, value); err == nil {
				t.Fatal("blank supplied string entry admitted")
			}
		})
	}
	for _, alias := range []struct {
		name  string
		part  string
		field string
		value []any
		want  string
	}{
		{"unknown_support_alias", "question", "support_refs", []any{"not-supplied"}, "not-supplied"},
		{"unknown_ballot_alias", "position", "ballot_refs", []any{"not-supplied"}, "not-supplied"},
		{"foreign_role_ballot_alias", "position", "ballot_refs", []any{"architect-ballot"}, "systems_architect"},
	} {
		t.Run(alias.name, func(t *testing.T) {
			value := map[string]any{"questions": []any{semanticQuestion051("q1")}}
			semanticQuestion051Part(value, alias.part)[alias.field] = alias.value
			err := semanticQuestion051Admit(t, value)
			if err == nil || !strings.Contains(err.Error(), alias.want) {
				t.Fatalf("misattributed alias was not diagnosed: %v", err)
			}
		})
	}
	t.Run("unknown_role_without_ballot_operand", func(t *testing.T) {
		value := map[string]any{"questions": []any{semanticQuestion051("q1")}}
		position := semanticQuestion051Part(value, "position")
		position["role_ref"] = "navigator"
		position["ballot_refs"] = []any{}
		err := semanticQuestion051Admit(t, value)
		if err == nil || !strings.Contains(err.Error(), "navigator") {
			t.Fatalf("role without a supplied ballot operand admitted: %v", err)
		}
	})
	t.Run("known_role_with_empty_ballot_refs", func(t *testing.T) {
		value := map[string]any{"questions": []any{semanticQuestion051("q1")}}
		position := semanticQuestion051Part(value, "position")
		position["role_ref"] = "systems_architect"
		position["ballot_refs"] = []any{}
		decoded, err := DecodeSemanticQuestions(semanticQuestion051Wire(t, value), semanticQuestion051Schema(t), semanticQuestion051Supports(), semanticQuestion051Ballots())
		if err != nil {
			t.Fatal(err)
		}
		if err := ValidateAdmittedSemanticQuestions(decoded, []string{"finding"}); err != nil {
			t.Fatal(err)
		}
		if len(decoded.Questions[0].RolePositions[0].BallotRefs) != 0 {
			t.Fatal("empty ballot refs became a nonempty binding")
		}
	})
	for _, fault := range []struct {
		name  string
		build func(value map[string]any)
	}{
		{"unknown_finding", func(value map[string]any) {
			semanticQuestion051Part(value, "question")["finding_refs"] = []any{"foreign"}
		}},
		{"duplicate_question_identity", func(value map[string]any) {
			second := semanticQuestion051("q1")
			second["offered_outcomes"].([]any)[0].(map[string]any)["outcome_ref"] = "distinct-outcome"
			value["questions"] = []any{semanticQuestion051("q1"), second}
		}},
		{"duplicate_outcome_identity", func(value map[string]any) {
			second := semanticQuestion051("q2")
			second["offered_outcomes"].([]any)[0].(map[string]any)["outcome_ref"] = "outcome-q1"
			value["questions"] = []any{semanticQuestion051("q1"), second}
		}},
		{"outcome_identity_collides_with_question", func(value map[string]any) {
			semanticQuestion051Part(value, "outcome")["outcome_ref"] = "q1"
		}},
		{"unknown_dependency", func(value map[string]any) {
			semanticQuestion051Dependency(semanticQuestion051Part(value, "question"), "missing", "The missing judgment never bounds this one.")
		}},
		{"self_dependency", func(value map[string]any) {
			semanticQuestion051Dependency(semanticQuestion051Part(value, "question"), "q1", "The question depends on its own answer.")
		}},
	} {
		t.Run(fault.name, func(t *testing.T) {
			value := map[string]any{"questions": []any{semanticQuestion051("q1")}}
			if err := semanticQuestion051Admit(t, value); err != nil {
				t.Fatalf("invalid pre-mutation baseline: %v", err)
			}
			fault.build(value)
			decoded, err := DecodeSemanticQuestions(semanticQuestion051Wire(t, value), semanticQuestion051Schema(t), semanticQuestion051Supports(), semanticQuestion051Ballots())
			if err != nil {
				t.Fatalf("policy witness failed canonical formation: %v", err)
			}
			if err := ValidateAdmittedSemanticQuestions(decoded, []string{"finding"}); err == nil {
				t.Fatal("local-reference policy fault admitted")
			}
		})
	}
	t.Run("known_ref_cycles_are_not_refused", func(t *testing.T) {
		first := semanticQuestion051Dependency(semanticQuestion051("q1"), "q2", "The second judgment changes the first answer.")
		second := semanticQuestion051Dependency(semanticQuestion051("q2"), "q1", "The first judgment bounds the second answer.")
		if err := semanticQuestion051Admit(t, map[string]any{"questions": []any{first, second}}); err != nil {
			t.Fatalf("an invented acyclicity rule rejected known questions: %v", err)
		}
	})
	t.Run("invalid_json", func(t *testing.T) {
		if _, err := DecodeSemanticQuestions([]byte("{"), semanticQuestion051Schema(t), semanticQuestion051Supports(), semanticQuestion051Ballots()); err == nil {
			t.Fatal("malformed JSON admitted")
		}
	})
	t.Run("invalid_unicode", func(t *testing.T) {
		data := []byte(`{"questions":[{"question_ref":"q1","text":"\ud800 unpaired","premise":"p","asking_now_reason":"r","finding_refs":[],"support_refs":[],"offered_outcomes":[],"role_positions":[],"dependencies":[]}]}`)
		if _, err := DecodeSemanticQuestions(data, semanticQuestion051Schema(t), semanticQuestion051Supports(), semanticQuestion051Ballots()); err == nil {
			t.Fatal("unpaired Unicode surrogate admitted")
		}
	})
	t.Run("captured_schema_mutation_changes_fresh_admission", func(t *testing.T) {
		shape := semanticQuestion051Schema(t)
		loosened := bytes.Replace(shape, []byte(`"required": ["questions"],`), []byte(`"required": [],`), 1)
		if string(loosened) == string(shape) {
			t.Fatal("mutation did not change the captured schema")
		}
		if err := semanticQuestion051Admit(t, map[string]any{}); err == nil {
			t.Fatal("root without questions admitted against the canonical schema")
		}
		if _, err := DecodeSemanticQuestions(semanticQuestion051Wire(t, map[string]any{}), loosened, semanticQuestion051Supports(), semanticQuestion051Ballots()); err != nil {
			t.Fatalf("fresh admission must follow the captured schema: %v", err)
		}
	})
	t.Run("normalized_typed_json_reopens_without_readmission", func(t *testing.T) {
		wire := map[string]any{"questions": []any{semanticQuestion051("q1")}}
		supports, ballots := semanticQuestion051Supports(), semanticQuestion051Ballots()
		decoded, err := DecodeSemanticQuestions(semanticQuestion051Wire(t, wire), semanticQuestion051Schema(t), supports, ballots)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(supports, semanticQuestion051Supports()) || !reflect.DeepEqual(ballots, semanticQuestion051Ballots()) {
			t.Fatal("fresh binding mutated the supplied alias maps")
		}
		stored := semanticQuestion051Wire(t, decoded)
		if strings.Contains(string(stored), "generalist-ballot") || strings.Contains(string(stored), "finding-source") || !strings.Contains(string(stored), "content_ref") {
			t.Fatal("recorded value retained aliases instead of captured locations")
		}
		clear(supports)
		clear(ballots)
		var reopened SemanticQuestionsV1
		if err := json.Unmarshal(stored, &reopened); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(reopened, decoded) {
			t.Fatal("typed projection changed the admitted value")
		}
	})
	t.Run("exact_alias_binding_and_identity_separation", func(t *testing.T) {
		supports, ballots := semanticQuestion051Supports(), semanticQuestion051Ballots()
		value := map[string]any{"questions": []any{semanticQuestion051("q1")}}
		decoded, err := DecodeSemanticQuestions(semanticQuestion051Wire(t, value), semanticQuestion051Schema(t), supports, ballots)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(decoded.Questions[0].SupportRefs, []CounselSourceLocation{supports["source"], supports["finding-source"]}) {
			t.Fatal("support aliases did not become their exact captured locations")
		}
		if !reflect.DeepEqual(decoded.Questions[0].RolePositions[0].BallotRefs, []store.ContentRef{ballots["generalist-ballot"].ContentRef}) {
			t.Fatal("ballot alias did not become its exact captured content reference")
		}
		if !reflect.DeepEqual(decoded.Questions[0].FindingRefs, []string{"finding"}) {
			t.Fatal("finding refs were bound instead of kept as local identities")
		}
	})
	t.Run("exact_logical_text_preserved", func(t *testing.T) {
		value := map[string]any{"questions": []any{semanticQuestion051("q1")}}
		text := "  Qualified café question — multiline\n日本語 text.\t "
		question := semanticQuestion051Part(value, "question")
		question["text"] = text
		question["premise"] = text
		question["asking_now_reason"] = text
		outcome := semanticQuestion051Part(value, "outcome")
		outcome["stance"] = text
		outcome["consequences"] = []any{text}
		outcome["conditions"] = []any{text}
		outcome["uncertainty"] = text
		position := semanticQuestion051Part(value, "position")
		position["position"] = text
		position["qualifications"] = []any{text, "Do not infer implementation approval."}
		value["questions"] = append(value["questions"].([]any), semanticQuestion051("other"))
		semanticQuestion051Dependency(question, "other", text)
		decoded, err := DecodeSemanticQuestions(semanticQuestion051Wire(t, value), semanticQuestion051Schema(t), semanticQuestion051Supports(), semanticQuestion051Ballots())
		if err != nil {
			t.Fatal(err)
		}
		admitted := decoded.Questions[0]
		if admitted.Dependencies[0].Condition != text || admitted.Dependencies[0].QuestionRef != "other" {
			t.Fatal("dependency wording or identity changed")
		}
		if admitted.Text != text || admitted.Premise != text || admitted.AskingNowReason != text {
			t.Fatal("admission rewrote accepted question text")
		}
		if admitted.OfferedOutcomes[0].Stance != text || admitted.OfferedOutcomes[0].Uncertainty != text ||
			!reflect.DeepEqual(admitted.OfferedOutcomes[0].Consequences, []string{text}) ||
			!reflect.DeepEqual(admitted.OfferedOutcomes[0].Conditions, []string{text}) {
			t.Fatal("admission rewrote accepted outcome text, lists, conditions or uncertainty")
		}
		if admitted.RolePositions[0].Position != text ||
			!reflect.DeepEqual(admitted.RolePositions[0].Qualifications, []string{text, "Do not infer implementation approval."}) {
			t.Fatal("admission rewrote accepted position text or qualifications")
		}
	})
	t.Run("generation_representation_matches", func(t *testing.T) {
		shape := semanticQuestion051Schema(t)
		projection, err := productschema.Read("generation/semantic-framing-questions-v1.shared.schema.json")
		if err != nil {
			t.Fatal(err)
		}
		var canonical, generated map[string]any
		if err := json.Unmarshal(shape, &canonical); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(projection, &generated); err != nil {
			t.Fatal(err)
		}
		delete(canonical, "$id")
		delete(generated, "$id")
		if !reflect.DeepEqual(canonical, generated) {
			t.Fatal("generation shape diverged from canonical authority")
		}
		if _, err := DecodeSemanticQuestions(semanticQuestion051Wire(t, map[string]any{"questions": []any{semanticQuestion051("q1")}}), projection, semanticQuestion051Supports(), semanticQuestion051Ballots()); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("usefulness_is_not_adjudicated", func(t *testing.T) {
		value := map[string]any{"questions": []any{semanticQuestion051("q1")}}
		semanticQuestion051Part(value, "question")["text"] = "This question may be useless and concern nothing."
		semanticQuestion051Part(value, "question")["finding_refs"] = []any{}
		if err := semanticQuestion051Admit(t, value); err != nil {
			t.Fatalf("a runtime quality judge rejected admitted shape: %v", err)
		}
	})
}
