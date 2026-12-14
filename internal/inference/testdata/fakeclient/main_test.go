package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/responsecontract"
	"github.com/wikey/chorus-review/internal/store"
	productschema "github.com/wikey/chorus-review/schemas"
)

// Controlled lifecycle content tests representation and coverage, not useful advice.
func TestCounselFixtureCanonicalResponse(t *testing.T) {
	schema, err := productschema.Read("problem-counsel-v2.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, role                 string
		findings, problems, advice int
		large                      bool
	}{
		{"ordinary", "systems_architect", 2, 2, 2, false},
		{"large_architect", "systems_architect", 40, 13, 42, true},
		{"large_product", "product_manager", 40, 7, 21, true},
		{"large_documentation", "documentation_writer", 40, 8, 20, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			large := ""
			if tc.large {
				large = "1"
			}
			t.Setenv("CHORUS_FIXTURE_PRODUCTION_SHAPE", large)
			task := "framing-counsel-000004"
			t.Setenv("CHORUS_FIXTURE_INVALID_TASK", "")
			t.Setenv("CHORUS_FIXTURE_INVALID_TASKS", "")
			findings := []any{}
			refs := []string{}
			aliases := map[string]deliberate.CounselSourceLocation{}
			location := deliberate.CounselSourceLocation{ContentRef: store.ContentRef{BlobRef: "sha256:" + strings.Repeat("a", 64), ByteLength: 1}, Pointer: "/recorded"}
			aliases["answer:question-001"] = location
			for i := 0; i < tc.findings; i++ {
				ref := fmt.Sprintf("finding-%03d", i+1)
				refs = append(refs, ref)
				findings = append(findings, map[string]any{"finding": map[string]any{"stable_finding_ref": ref, "canonicalized_fields": map[string]string{"concern": fmt.Sprintf("Controlled concern %d", i+1)}}})
				aliases["finding:"+ref] = location
			}
			input, e := json.Marshal(map[string]any{"findings": findings, "question_context": map[string]any{"questions": []any{map[string]any{"question_ref": "question-001", "text": "Which evidence should Counsel consider?"}}, "answers": []any{map[string]any{"question_ref": "question-001", "text": "Require independently fixed expected evidence."}}}, "priority_limits": map[string]int{"high": 2, "medium": 4, "low": 100}, "support_aliases": aliases})
			if e != nil {
				t.Fatal(e)
			}
			raw := stageResponse(task, tc.role, input)
			value, e := deliberate.DecodeProblemCounselV2(raw, schema, aliases)
			if e != nil {
				t.Fatalf("fixture is not canonically admissible: %s: %v", raw, e)
			}
			if e = deliberate.ValidateAdmittedProblemCounselV2(value, refs, map[string]int{"high": 2, "medium": 4, "low": 100}); e != nil {
				t.Fatal(e)
			}
			if len(value.Items) != tc.problems {
				t.Fatalf("Problems=%d want %d", len(value.Items), tc.problems)
			}
			count := 0
			for _, problem := range value.Items {
				count += len(problem.Advice)
				if problem.Priority.Value != "low" || problem.Effort.Estimate != "unknown" || len(problem.Advice) == 0 || len(problem.SupportRefs) == 0 {
					t.Fatalf("controlled assessment or sources lost: %+v", problem)
				}
			}
			if count != tc.advice {
				t.Fatalf("advice=%d want %d", count, tc.advice)
			}
			if len(value.Perspective.SupportRefs) != 0 {
				t.Fatal("invented perspective evidence")
			}
			t.Setenv("CHORUS_FIXTURE_INVALID_TASK", task)
			invalid := stageResponse(task, tc.role, input)
			if _, e = deliberate.DecodeProblemCounselV2(invalid, schema, aliases); e == nil {
				t.Fatal("invalid-task control accepted")
			}
		})
	}
}

func Test051MCPOptionsFixture(t *testing.T) {
	schema, err := productschema.Read("framed-option-candidates-v2.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, assigned := range []bool{false, true} {
		t.Run(fmt.Sprintf("assigned-%t", assigned), func(t *testing.T) {
			task := "options-generate-000011"
			t.Setenv("CHORUS_FIXTURE_INVALID_TASK", "")
			t.Setenv("CHORUS_FIXTURE_INVALID_TASKS", "")
			t.Setenv("CHORUS_FIXTURE_SEMANTIC_BAD_TASK", "")
			input := map[string]any{"content": map[string]any{"problem": map[string]string{"problem_ref": "selected-problem-1"}}, "source_locations": []any{map[string]string{"alias": "selected-problem"}}, "maximum_candidates": 2}
			if assigned {
				input["assigned_tilt"] = map[string]string{"problem_ref": "selected-problem-1", "guidance_ref": "exploration-1"}
			}
			body, err := json.Marshal(input)
			if err != nil {
				t.Fatal(err)
			}
			raw := stageResponse(task, "systems_architect", body)
			var value struct {
				Candidates []struct {
					SourceRefs []string           `json:"source_refs"`
					Emphasis   map[string]*string `json:"emphasis"`
				} `json:"candidates"`
			}
			var canonical json.RawMessage
			if err = responsecontract.Decode(schema, raw, &canonical); err != nil {
				t.Fatalf("native Options fixture is not canonical: %s %v", raw, err)
			}
			if err = json.Unmarshal(canonical, &value); err != nil {
				t.Fatal(err)
			}
			if len(value.Candidates) != 2 {
				t.Fatal("fixture changed candidate count")
			}
			for i, candidate := range value.Candidates {
				if len(candidate.SourceRefs) != 1 || candidate.SourceRefs[0] != "selected-problem" {
					t.Fatal("fixture lost the supplied source alias")
				}
				p, g := candidate.Emphasis["problem_ref"], candidate.Emphasis["guidance_ref"]
				if assigned && i == 0 {
					if p == nil || g == nil || *p != "selected-problem-1" || *g != "exploration-1" {
						t.Fatal("fixture lost the assigned Problem/exploration pair")
					}
				} else if p != nil || g != nil {
					t.Fatal("fixture invented an assigned pair")
				}
			}
			t.Setenv("CHORUS_FIXTURE_INVALID_TASK", task)
			if err = responsecontract.Decode(schema, stageResponse(task, "systems_architect", body), &canonical); err == nil {
				t.Fatal("invalid-task control became canonical")
			}
		})
	}
}

func Test051MCPQuestionsFixture(t *testing.T) {
	t.Setenv("CHORUS_FIXTURE_THREE_QUESTIONS_TASK", "")
	t.Setenv("CHORUS_FIXTURE_INVALID_TASK", "")
	t.Setenv("CHORUS_FIXTURE_INVALID_TASKS", "")
	t.Setenv("CHORUS_FIXTURE_EMPTY_TASK", "")
	t.Setenv("CHORUS_FIXTURE_SEMANTIC_BAD_TASK", "")
	schema, err := productschema.Read("semantic-framing-questions-v1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	ref := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("a", 64), ByteLength: 1}
	input, _ := json.Marshal(map[string]any{"findings": []any{map[string]any{"finding": map[string]any{"stable_finding_ref": "f1", "canonicalized_fields": map[string]any{"concern": "Controlled concern."}}}}, "ballots": []any{map[string]any{"alias": "ballot:generalist", "role_ref": "generalist", "ballot_ref": ref, "response": map[string]any{"judgments": []any{map[string]any{"finding_ref": "f1", "disposition": "defer", "major_effort": false, "rationale": "Controlled reasoning.", "amendments": []any{}}}}}}, "support_aliases": map[string]any{"finding:f1": map[string]any{"content_ref": ref}}})
	raw := stageResponse("framing-question-generation-000003", "generalist", input)
	value, err := deliberate.DecodeSemanticQuestions(raw, schema, map[string]deliberate.CounselSourceLocation{"finding:f1": {ContentRef: ref}}, map[string]deliberate.SemanticQuestionBallotBinding{"ballot:generalist": {RoleRef: "generalist", ContentRef: ref}})
	if err != nil {
		t.Fatalf("dedicated MCP Questions task has no admissible response: %s %v", raw, err)
	}
	if err = deliberate.ValidateAdmittedSemanticQuestions(value, []string{"f1"}); err != nil {
		t.Fatal(err)
	}
	if len(value.Questions) != 1 || len(value.Questions[0].RolePositions) != 1 {
		t.Fatalf("question/ballot attribution lost: %+v", value)
	}
	for _, tc := range []struct {
		name, env string
		valid     bool
		count     int
	}{
		{"empty", "CHORUS_FIXTURE_EMPTY_TASK", true, 0},
		{"three_questions", "CHORUS_FIXTURE_THREE_QUESTIONS_TASK", true, 3},
		{"invalid_shape", "CHORUS_FIXTURE_INVALID_TASK", false, 0},
		{"unknown_support", "CHORUS_FIXTURE_SEMANTIC_BAD_TASK", false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(tc.env, "framing-question-generation-000003")
			raw := stageResponse("framing-question-generation-000003", "generalist", input)
			value, err := deliberate.DecodeSemanticQuestions(raw, schema, map[string]deliberate.CounselSourceLocation{"finding:f1": {ContentRef: ref}}, map[string]deliberate.SemanticQuestionBallotBinding{"ballot:generalist": {RoleRef: "generalist", ContentRef: ref}})
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v: %s %v", tc.valid, raw, err)
			}
			if tc.valid {
				if len(value.Questions) != tc.count {
					t.Fatal(value)
				}
				if tc.count == 3 {
					for i, ref := range []string{"controlled-question-c", "controlled-question-a", "controlled-question-b"} {
						if value.Questions[i].QuestionRef != ref || len(value.Questions[i].RolePositions) != 1 {
							t.Fatal("synthetic generated order or attribution lost", value)
						}
					}
				}
				if err = deliberate.ValidateAdmittedSemanticQuestions(value, []string{"f1"}); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
	t.Run("three_roles", func(t *testing.T) {
		var packet map[string]any
		if err := json.Unmarshal(input, &packet); err != nil {
			t.Fatal(err)
		}
		ballots := []any{}
		bindings := map[string]deliberate.SemanticQuestionBallotBinding{}
		for _, role := range []string{"systems_architect", "product_manager", "documentation_writer"} {
			ballots = append(ballots, map[string]any{"alias": "ballot:" + role, "role_ref": role, "ballot_ref": ref, "response": map[string]any{"judgments": []any{}}})
			bindings["ballot:"+role] = deliberate.SemanticQuestionBallotBinding{RoleRef: role, ContentRef: ref}
		}
		packet["ballots"] = ballots
		body, _ := json.Marshal(packet)
		raw := stageResponse("framing-question-generation-000003", "systems_architect", body)
		value, err := deliberate.DecodeSemanticQuestions(raw, schema, map[string]deliberate.CounselSourceLocation{"finding:f1": {ContentRef: ref}}, bindings)
		if err != nil || len(value.Questions) != 1 || len(value.Questions[0].RolePositions) != 3 {
			t.Fatalf("role attribution: %+v %v", value, err)
		}
	})
	t.Run("counsel_answers", func(t *testing.T) {
		var packet map[string]any
		if err := json.Unmarshal(input, &packet); err != nil {
			t.Fatal(err)
		}
		packet["question_context"] = map[string]any{"questions": []any{}, "answers": []any{map[string]any{"question_ref": "controlled-question-001", "text": "A qualified operator answer."}}}
		body, _ := json.Marshal(packet)
		raw := stageResponse("framing-counsel-000004", "generalist", body)
		contract, err := productschema.Read("problem-counsel-v2.schema.json")
		if err != nil {
			t.Fatal(err)
		}
		answer := deliberate.CounselSourceLocation{ContentRef: ref, Pointer: "/answers/0"}
		value, err := deliberate.DecodeProblemCounselV2(raw, contract, map[string]deliberate.CounselSourceLocation{"finding:f1": {ContentRef: ref}, "answer:controlled-question-001": answer})
		if err != nil {
			t.Fatalf("Counsel answer alias: %s %v", raw, err)
		}
		if err = deliberate.ValidateAdmittedProblemCounselV2(value, []string{"f1"}, map[string]int{"high": 2, "medium": 4, "low": 100}); err != nil {
			t.Fatal(err)
		}
		if len(value.Items) != 1 || len(value.Items[0].Advice[0].SupportRefs) != 2 || value.Items[0].Advice[0].SupportRefs[0] != answer {
			t.Fatalf("lost semantic answer support: %+v", value)
		}
	})
}
