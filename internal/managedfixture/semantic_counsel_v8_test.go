package managedfixture

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	productschema "github.com/wikey/chorus-review/schemas"
)

const fixtureCounselBoth051 = "Require repeatability and a separately fixed correctness oracle for this correction."
const fixtureCounselRepeat051 = "For this correction, require repeatability only; keep correctness unproven."

// Synthetic captured role-local packet; the native run test separately covers
// execution. One request carries one role's own original ballot.
func fixtureSemanticCounselRequest051(t *testing.T, answer string, role string) (request.ExecutorRequestV8, request.CounselTaskInput) {
	t.Helper()
	req, finding := fixture051CounselSeedRequest(t)
	req.RoleID = role
	var task request.CounselTaskInput
	if err := json.Unmarshal(req.RequestSuffixParts[0].Content, &task); err != nil {
		t.Fatal(err)
	}
	ballotReq := req
	ballotReq.RequestSuffixParts = slices.Clone(req.RequestSuffixParts)
	bound, _ := json.Marshal(map[string]any{"finding_refs": []string{finding}})
	ballotReq.RequestSuffixParts[0] = request.PartV2{Kind: request.PartKindSourceContent, PartRef: "ballot-task:fixture", Content: bound}
	raw, err := fixtureBallot(ballotReq)
	if err != nil {
		t.Fatal(err)
	}
	var ballot deliberate.RawFindingBallotResponse
	if err = json.Unmarshal(raw, &ballot); err != nil {
		t.Fatal(err)
	}
	alias := "ballot:" + role
	task.OwnBallot = &request.SemanticQuestionsBallotInput{Alias: alias, RoleRef: role, BallotRef: capturedContentRef(raw), Response: ballot}
	task.SupportAliases[alias] = deliberate.CounselSourceLocation{ContentRef: capturedContentRef(raw)}
	task.QuestionContext = &request.CounselSemanticContext{Questions: []request.CounselSemanticQuestion{}, Answers: []deliberate.SemanticTextAnswer{}}
	if answer != "" {
		// The scripted question stays in sync with the finite responder
		// literal: the test derives it the same way the production capture
		// projected it, from the question script over the role's evidence.
		packet := request.SemanticQuestionsTaskInput{Findings: task.Findings, Ballots: []request.SemanticQuestionsBallotInput{*task.OwnBallot}, SupportAliases: task.SupportAliases}
		encoded, err := json.Marshal(packet)
		if err != nil {
			t.Fatal(err)
		}
		qreq := req
		qreq.RequestSuffixParts = slices.Clone(req.RequestSuffixParts)
		qreq.RequestSuffixParts[0] = request.PartV2{Kind: request.PartKindSourceContent, PartRef: "question-generation-task:fixture", Content: encoded}
		generated, err := fixtureSemanticQuestions(qreq)
		if err != nil {
			t.Fatal(err)
		}
		schema, err := productschema.Read("semantic-framing-questions-v1.schema.json")
		if err != nil {
			t.Fatal(err)
		}
		questions, err := deliberate.DecodeSemanticQuestions(generated, schema, packet.SupportAliases, packet.BallotBindings())
		if err != nil {
			t.Fatal(err)
		}
		q := questions.Questions[0]
		task.QuestionContext.Questions = []request.CounselSemanticQuestion{{QuestionRef: q.QuestionRef, Text: q.Text, Premise: q.Premise, AskingNowReason: q.AskingNowReason, FindingRefs: q.FindingRefs, SupportRefs: q.SupportRefs, OfferedOutcomes: q.OfferedOutcomes, Dependencies: q.Dependencies}}
		task.QuestionContext.Answers = []deliberate.SemanticTextAnswer{{QuestionRef: q.QuestionRef, Text: answer}}
		full, _ := json.Marshal(questions)
		answers, _ := json.Marshal(task.QuestionContext.Answers)
		task.SupportAliases["question:"+q.QuestionRef] = deliberate.CounselSourceLocation{ContentRef: capturedContentRef(full), Pointer: "/questions/0"}
		task.SupportAliases["answer:"+q.QuestionRef] = deliberate.CounselSourceLocation{ContentRef: capturedContentRef(answers), Pointer: "/0"}
	}
	req.RequestSuffixParts[0].Content, err = json.Marshal(task)
	if err != nil {
		t.Fatal(err)
	}
	return req, task
}

func Test051SemanticCounselFixtureAnswers(t *testing.T) {
	for _, variant := range []struct{ name, answer string }{{"both", fixtureCounselBoth051}, {"repeat", fixtureCounselRepeat051}} {
		t.Run(variant.name, func(t *testing.T) {
			req, task := fixtureSemanticCounselRequest051(t, variant.answer, "generalist")
			raw, e := RespondCapturedV8(req)
			if e != nil {
				t.Fatal(e)
			}
			checkFixtureShape(t, raw, "problem-counsel-v2.schema.json", "generation/problem-counsel-v2.shared.schema.json")
			schema, err := productschema.Read("problem-counsel-v2.schema.json")
			if err != nil {
				t.Fatal(err)
			}
			value, err := deliberate.DecodeProblemCounselV2(raw, schema, task.SupportAliases)
			if err != nil {
				t.Fatal(err)
			}
			if err = deliberate.ValidateAdmittedProblemCounselV2(value, []string{task.Findings[0].Finding.StableFindingRef}, task.PriorityLimits); err != nil {
				t.Fatal(err)
			}
			for _, advice := range value.Items[0].Advice {
				if !strings.Contains(advice.Rationale, variant.answer) {
					t.Fatal("recorded answer not used")
				}
				q := task.QuestionContext.Questions[0].QuestionRef
				for _, alias := range []string{"question:" + q, "answer:" + q, task.OwnBallot.Alias} {
					found := false
					for _, support := range advice.SupportRefs {
						found = found || support == task.SupportAliases[alias]
					}
					if !found {
						t.Fatalf("missing original question/answer/ballot support %s", alias)
					}
				}
			}
		})
	}
}

// Each role's packet must be role-local: the responder refuses peer ballots,
// foreign attribution and generated role positions, and keeps a disabled
// Questions stage distinct from a completed-empty one.
func Test051SemanticCounselFixtureCases(t *testing.T) {
	for name, answer := range map[string]string{"disabled": "", "empty": "", "both": fixtureCounselBoth051, "repeat": fixtureCounselRepeat051, "three roles": "", "role positions": fixtureCounselBoth051, "disabled changed ballot": "", "disabled missing ballots": "", "peer ballots": "", "missing finding alias": fixtureCounselBoth051, "foreign ballot": fixtureCounselBoth051, "missing answers": fixtureCounselBoth051, "changed question": fixtureCounselBoth051} {
		t.Run(name, func(t *testing.T) {
			mustFail := false
			rewireJSON := false
			req, task := fixtureSemanticCounselRequest051(t, answer, "generalist")
			switch name {
			case "disabled":
				task.QuestionContext = nil
			case "empty":
				if len(task.QuestionContext.Questions) != 0 || len(task.QuestionContext.Answers) != 0 {
					t.Fatal("answer text generated questions for the empty script")
				}
			case "three roles":
				for _, role := range []string{"systems_architect", "product_manager", "documentation_reviewer"} {
					roleReq, roleTask := fixtureSemanticCounselRequest051(t, "", role)
					ballots := 0
					for alias := range roleTask.SupportAliases {
						if strings.HasPrefix(alias, "ballot:") {
							ballots++
						}
					}
					if ballots != 1 {
						t.Fatalf("role-local task carries %d ballot aliases", ballots)
					}
					if _, err := RespondCapturedV8(roleReq); err != nil {
						t.Fatalf("role %s own-ballot packet rejected: %v", role, err)
					}
				}
				return
			case "role positions":
				mustFail, rewireJSON = true, true
			case "disabled changed ballot":
				mustFail = true
				task.OwnBallot.Response.Judgments[0].Rationale = "changed recorded rationale"
			case "disabled missing ballots":
				mustFail = true
				task.OwnBallot = nil
			case "peer ballots":
				mustFail, rewireJSON = true, true
			case "missing finding alias":
				mustFail = true
				delete(task.SupportAliases, "finding:"+task.Findings[0].Finding.StableFindingRef)
			case "foreign ballot":
				mustFail = true
				task.OwnBallot.RoleRef = "peer"
			case "missing answers":
				mustFail = true
				task.QuestionContext.Answers = nil
			case "changed question":
				mustFail = true
				task.QuestionContext.Questions[0].Text = "changed recorded question"
			}
			if rewireJSON {
				var raw map[string]any
				if err := json.Unmarshal(req.RequestSuffixParts[0].Content, &raw); err != nil {
					t.Fatal(err)
				}
				if name == "role positions" {
					raw["question_context"].(map[string]any)["questions"].([]any)[0].(map[string]any)["role_positions"] = []any{map[string]any{"position": "generated account"}}
				} else {
					raw["ballots"] = []any{map[string]any{"alias": "ballot:peer", "role_ref": "peer"}}
				}
				req.RequestSuffixParts[0].Content, _ = json.Marshal(raw)
			} else {
				wire, err := json.Marshal(task)
				if err != nil {
					t.Fatal(err)
				}
				req.RequestSuffixParts[0].Content = wire
			}
			raw, err := RespondCapturedV8(req)
			if mustFail {
				if err == nil || len(raw) != 0 {
					t.Fatalf("unsupported semantic fixture accepted: %s %v", raw, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			checkFixtureShape(t, raw, "problem-counsel-v2.schema.json", "generation/problem-counsel-v2.shared.schema.json")
			schema, err := productschema.Read("problem-counsel-v2.schema.json")
			if err != nil {
				t.Fatal(err)
			}
			value, err := deliberate.DecodeProblemCounselV2(raw, schema, task.SupportAliases)
			if err != nil {
				t.Fatal(err)
			}
			if err = deliberate.ValidateAdmittedProblemCounselV2(value, []string{task.Findings[0].Finding.StableFindingRef}, task.PriorityLimits); err != nil {
				t.Fatal(err)
			}
			item := value.Items[0]
			if item.Priority.Value != "medium" || item.Effort.Estimate != "unknown" || item.Disposition.Value != "build" {
				t.Fatal("answer changed independent ratings")
			}
			if item.ResolutionBasis != "answer_directed" && answer != "" {
				t.Fatal("recorded answer did not direct the scripted classification")
			}
			if item.ResolutionBasis != "options_candidate" && answer == "" {
				t.Fatal("no-question base lost its options-candidate classification")
			}
			if name == "repeat" {
				if len(item.Advice) != 2 || !strings.Contains(item.Note, "correctness unproven") {
					t.Fatalf("limited scope lost: %s", raw)
				}
			} else if len(item.Advice) != 3 {
				t.Fatalf("both/no-question advice changed: %s", raw)
			}
			if answer != "" {
				for _, advice := range item.Advice {
					if !strings.Contains(advice.Rationale, answer) {
						t.Fatal("recorded answer not used")
					}
					q := task.QuestionContext.Questions[0].QuestionRef
					for _, alias := range []string{"question:" + q, "answer:" + q, task.OwnBallot.Alias} {
						found := false
						for _, support := range advice.SupportRefs {
							found = found || support == task.SupportAliases[alias]
						}
						if !found {
							t.Fatalf("missing original question/answer/ballot support %s", alias)
						}
					}
				}
			}
		})
	}
}
