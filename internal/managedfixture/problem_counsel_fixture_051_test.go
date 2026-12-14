package managedfixture

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	productschema "github.com/wikey/chorus-review/schemas"
)

// These are synthetic captured requests, not initial preparation or MCP journeys.
func fixture051CounselSeedRequest(t *testing.T) (request.ExecutorRequestV8, string) {
	t.Helper()
	req, ref := fixtureSelectedRequest(t, "counsel-task:")
	var selected map[string]any
	if err := json.Unmarshal(req.RequestSuffixParts[1].Content, &selected); err != nil {
		t.Fatal(err)
	}
	aliases := map[string]deliberate.CounselSourceLocation{
		"finding:" + ref: {ContentRef: capturedContentRef(req.RequestSuffixParts[1].Content), Pointer: "/findings/0"},
		"source:S2":      {ContentRef: fixturePlanRef()},
	}
	task := map[string]any{"findings": selected["findings"], "priority_limits": map[string]int{"high": 2, "medium": 4, "low": 100}, "support_aliases": aliases}
	var err error
	req.RequestSuffixParts[0].Content, err = json.Marshal(task)
	if err != nil {
		t.Fatal(err)
	}
	req.SourceAliases = []request.SourceAlias{{SourceRef: "spec", Alias: "S1"}, {SourceRef: "plan", Alias: "S2"}, {SourceRef: "constitution", Alias: "S3"}}
	req.RequestSchema = request.ExecutorRequestSchemaV8
	req.ResponseContract.ModelCallBinding = &request.ModelCallContextBinding{ContextRef: catalog.ContextProblemCounsel}
	return req, ref
}

func Test051CounselFixture(t *testing.T) {
	schema, err := productschema.Read("problem-counsel-v2.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, variant := range []struct{ name, answer string }{{"no_questions", ""}, {"disabled", ""}, {"both", fixtureCounselBoth051}, {"repeat", fixtureCounselRepeat051}} {
		t.Run(variant.name, func(t *testing.T) {
			req, task := fixtureSemanticCounselRequest051(t, variant.answer, "generalist")
			if variant.name == "disabled" {
				task.QuestionContext = nil
				wire, err := json.Marshal(task)
				if err != nil {
					t.Fatal(err)
				}
				req.RequestSuffixParts[0].Content = wire
			}
			ref, aliases := task.Findings[0].Finding.StableFindingRef, task.SupportAliases
			raw, e := RespondCapturedV8(req)
			if e != nil {
				t.Fatal(e)
			}
			if variant.answer == "" && strings.Contains(string(raw), "The recorded operator answer is:") {
				t.Fatal("Questions-free Counsel invented a recorded operator answer")
			}
			checkFixtureShape(t, raw, "problem-counsel-v2.schema.json", "generation/problem-counsel-v2.shared.schema.json")
			got, e := deliberate.DecodeProblemCounselV2(raw, schema, aliases)
			if e != nil {
				t.Fatal(e)
			}
			if e = deliberate.ValidateAdmittedProblemCounselV2(got, []string{ref}, map[string]int{"high": 2, "medium": 4, "low": 100}); e != nil {
				t.Fatal(e)
			}
			if len(got.Items) != 1 {
				t.Fatalf("Items=%d", len(got.Items))
			}
			p := got.Items[0]
			expectedBasis := "options_candidate"
			if variant.answer != "" {
				expectedBasis = "answer_directed"
			}
			if p.ResolutionBasis != expectedBasis || p.Disposition.Value != "build" || p.Priority.Value != "medium" || p.Effort.Estimate != "unknown" || len(p.Advice) == 0 {
				t.Fatalf("fixture meaning changed: %s", raw)
			}
			if got.Perspective.ItemRef == "" || len(got.Perspective.SupportRefs) == 0 || p.Priority.Rationale == p.Disposition.Rationale || p.Effort.Basis == "" || p.Effort.Uncertainty == "" {
				t.Fatalf("collapsed assessments: %s", raw)
			}
			if !reflect.DeepEqual(p.FindingRefs, []string{ref}) || len(p.SupportRefs) == 0 || p.SupportRefs[0] != aliases["finding:"+ref] {
				t.Fatal("finding coverage and source location lost")
			}
			if variant.answer != "" {
				answerAlias := "answer:" + task.QuestionContext.Questions[0].QuestionRef
				for _, a := range p.Advice {
					if !strings.Contains(a.Rationale, variant.answer) {
						t.Fatal("actual semantic answer lost")
					}
					found := false
					for _, s := range a.SupportRefs {
						found = found || s == aliases[answerAlias]
					}
					if !found {
						t.Fatal("actual answer support lost")
					}
				}
			}
			for _, a := range p.Advice {
				if a.Text == "" || a.Rationale == "" || len(a.Qualifications) == 0 {
					t.Fatal("empty disposition advice")
				}
			}
		})
	}
	t.Run("recorded_plan_alias", func(t *testing.T) {
		req, input := fixtureSemanticCounselRequest051(t, "", "generalist")
		ref, aliases := input.Findings[0].Finding.StableFindingRef, input.SupportAliases
		req.SourceAliases[1].Alias = "recorded-plan-alias"
		aliases["source:recorded-plan-alias"] = aliases["source:S2"]
		delete(aliases, "source:S2")
		var task map[string]any
		if e := json.Unmarshal(req.RequestSuffixParts[0].Content, &task); e != nil {
			t.Fatal(e)
		}
		task["support_aliases"] = aliases
		req.RequestSuffixParts[0].Content, _ = json.Marshal(task)
		raw, e := RespondCapturedV8(req)
		if e != nil {
			t.Fatal(e)
		}
		got, e := deliberate.DecodeProblemCounselV2(raw, schema, aliases)
		if e != nil {
			t.Fatal(e)
		}
		if e = deliberate.ValidateAdmittedProblemCounselV2(got, []string{ref}, map[string]int{"high": 2, "medium": 4, "low": 100}); e != nil {
			t.Fatal(e)
		}
		if len(got.Perspective.SupportRefs) != 2 || got.Perspective.SupportRefs[1].ContentRef != fixturePlanRef() {
			t.Fatal("recorded source alias lost")
		}
	})
	for _, name := range []string{"drifted_plan", "drifted_selected", "drifted_task", "attachment", "unsupported_question", "unsupported_answer", "null_context", "medium_unavailable", "old_context"} {
		t.Run(name, func(t *testing.T) {
			req, _ := fixtureSemanticCounselRequest051(t, fixtureCounselBoth051, "generalist")
			var task map[string]any
			if e := json.Unmarshal(req.RequestSuffixParts[0].Content, &task); e != nil {
				t.Fatal(e)
			}
			switch name {
			case "drifted_plan":
				req.RequestSuffixParts[2].Content = []byte("Foreign plan")
			case "drifted_selected":
				req.RequestSuffixParts[1].Content = []byte(strings.ReplaceAll(string(req.RequestSuffixParts[1].Content), fixtureGapConcern, "Foreign concern"))
			case "drifted_task":
				task["findings"].([]any)[0].(map[string]any)["finding"].(map[string]any)["canonicalized_fields"].(map[string]any)["concern"] = "Foreign concern"
			case "attachment":
				req.RequestSuffixParts = append(req.RequestSuffixParts, request.PartV2{Kind: request.PartKindSourceContent, PartRef: "source:framing-attachment-001", Content: []byte("base64:Zm9yZWlnbg==")})
			case "unsupported_question":
				task["question_context"].(map[string]any)["questions"].([]any)[0].(map[string]any)["premise"] = "The verification harness already exists."
			case "unsupported_answer":
				task["question_context"].(map[string]any)["answers"].([]any)[0].(map[string]any)["text"] = "A different unresolved qualification."
			case "null_context":
				task["question_context"] = nil
			case "medium_unavailable":
				task["priority_limits"].(map[string]any)["medium"] = float64(0)
			case "old_context":
				req.ResponseContract.ModelCallBinding.ContextRef = "framing_counsel.v1"
			}
			req.RequestSuffixParts[0].Content, _ = json.Marshal(task)
			raw, e := RespondCapturedV8(req)
			if e == nil || len(raw) != 0 {
				t.Fatalf("unsupported finite meaning accepted: %s error=%v", raw, e)
			}
		})
	}
}
