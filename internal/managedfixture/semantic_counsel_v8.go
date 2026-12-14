package managedfixture

import (
	"encoding/json"
	"fmt"
	"reflect"

	"github.com/wikey/chorus-review/internal/request"
)

// The finite scripted Counsel answers. The responder never classifies
// arbitrary operator prose: an unlisted answer refuses simulation.
const (
	fixtureCounselBothAnswerText   = "Require repeatability and a separately fixed correctness oracle for this correction."
	fixtureCounselRepeatAnswerText = "For this correction, require repeatability only; keep correctness unproven."
)

func fixtureCounselAdmissibleAnswer(text string) bool {
	switch text {
	case fixtureCounselBothAnswerText,
		fixtureCounselRepeatAnswerText,
		"Require repeatability only for this correction.",
		"Use recorded deterministic seeds and compare with independently authored expected outputs.",
		"  Prefer repeatability for this boundary, provided a separate oracle checks correctness.\n\u03a9  ",
		"The premise is incomplete: repeatable output can still be wrong. Keep that distinction explicit.",
		"This remains unresolved until the data owner identifies an independent reference; carry the uncertainty forward.",
		"  Require repeatability and a separately fixed correctness oracle for this correction.\nKeep uncertainty explicit.  ",
		"  Correct the first premise rather than force a choice.\n\u03a9 ",
		"Keep this unresolved until an independent oracle is named.",
		"  The first premise is too broad.\nPreserve this correction. ",
		"  Require a separate correctness oracle; repeatability alone is insufficient.\nUnresolved until that oracle is named.  ",
		" \tKeep controlled-question-c bounded; leave the wider claim unresolved.\n",
		" \tKeep controlled-question-a bounded; leave the wider claim unresolved.\n",
		" \tKeep controlled-question-b bounded; leave the wider claim unresolved.\n":
		return true
	}
	return false
}

// This responder supports the finite scripted role-local Counsel contexts: the
// no-question script (a disabled Questions stage), the empty-context script (a
// completed Questions stage that presented no questions), the single scripted
// verification-scope question with its finite literal answers, and the
// copied-second-question script. Each role's task carries only its own
// original ballot. The responder does not regenerate questions from ballots
// and does not classify arbitrary operator prose.
func fixtureSemanticCounsel(value request.ExecutorRequestV7, task map[string]any) ([]byte, error) {
	fail := func() ([]byte, error) { return nil, fmt.Errorf("unsupported fixture Counsel semantic context") }
	if _, old := task["f1"]; old {
		return fail()
	}
	if _, peers := task["ballots"]; peers {
		return nil, fmt.Errorf("fixture Counsel task carries peer ballots")
	}
	encoded, err := json.Marshal(task)
	if err != nil {
		return nil, err
	}
	var input request.CounselTaskInput
	if err := json.Unmarshal(encoded, &input); err != nil {
		return nil, err
	}
	if input.OwnBallot == nil || input.OwnBallot.RoleRef == "" || input.OwnBallot.RoleRef != value.RoleID || input.OwnBallot.Alias != "ballot:"+value.RoleID {
		return fail()
	}
	// The own ballot must be this role's actual recorded fixture ballot.
	packet := request.SemanticQuestionsTaskInput{Findings: input.Findings, Ballots: []request.SemanticQuestionsBallotInput{*input.OwnBallot}, SupportAliases: input.SupportAliases}
	finding, planAlias, err := fixtureOriginalBallotContext(value, packet)
	if err != nil {
		return nil, err
	}
	base, err := fixtureCounselBase(value, task)
	if err != nil {
		return nil, err
	}
	if _, present := task["question_context"]; !present {
		// No-question script: a disabled Questions stage.
		return base, nil
	}
	context, ok := task["question_context"].(map[string]any)
	if !ok {
		return fail()
	}
	questions, ok := context["questions"].([]any)
	if !ok {
		return fail()
	}
	answers, ok := context["answers"].([]any)
	if !ok {
		return fail()
	}
	if len(questions) == 0 {
		// Empty-context script: a completed Questions stage that presented
		// no questions.
		if len(answers) != 0 {
			return fail()
		}
		return base, nil
	}
	aliases, ok := task["support_aliases"].(map[string]any)
	if !ok {
		return fail()
	}
	first, ok := fixtureScriptedCounselQuestion(finding, planAlias, aliases)
	if !ok {
		return fail()
	}
	if len(questions) == 1 && len(answers) == 1 {
		// Single-question script: the generated verification-scope question
		// with one finite literal answer.
		if !reflect.DeepEqual(questions[0], first) {
			return fail()
		}
		answer, ok := answers[0].(map[string]any)
		if !ok || answer["question_ref"] != first["question_ref"] {
			return fail()
		}
		text, ok := answer["text"].(string)
		if !ok {
			return fail()
		}
		if !fixtureCounselAdmissibleAnswer(text) {
			return nil, fmt.Errorf("unsupported fixture Counsel semantic answer")
		}
		return fixtureScriptedCounselResult(base, []map[string]any{answer}, input, text, text == fixtureCounselRepeatAnswerText)
	}
	if len(questions) == 2 && len(answers) == 2 {
		// Copied-second-question script: the supplied-order and
		// presented-projection witnesses copy one recorded row whose ref and
		// text are fixed; the second row is answered from the finite supplied
		// set and the generated first question from the answer script.
		const suppliedSecond = "recorded-second-question"
		const suppliedSecondText = "Which scope qualification should apply?"
		suppliedSecondAnswers := map[string]bool{
			"Unresolved pending a separate oracle.":               true,
			"Unresolved until an independent expectation exists.": true,
		}
		q1, ok := questions[1].(map[string]any)
		if !ok || !reflect.DeepEqual(questions[0], first) {
			return fail()
		}
		// The second row is the first recorded question copied with its ref,
		// text and offered outcomes changed and no other field, so an injected
		// field (a generated role position included) is refused by the full
		// comparison.
		secondRaw, err := json.Marshal(first)
		if err != nil {
			return fail()
		}
		var second map[string]any
		if err := json.Unmarshal(secondRaw, &second); err != nil {
			return fail()
		}
		second["question_ref"] = suppliedSecond
		second["text"] = suppliedSecondText
		second["offered_outcomes"] = []any{}
		if !reflect.DeepEqual(q1, second) {
			return fail()
		}
		a0, ok := answers[0].(map[string]any)
		if !ok {
			return fail()
		}
		a1, ok := answers[1].(map[string]any)
		if !ok {
			return fail()
		}
		secondAnswer, _ := a0["text"].(string)
		text, _ := a1["text"].(string)
		if !suppliedSecondAnswers[secondAnswer] || !fixtureCounselAdmissibleAnswer(text) {
			return fail()
		}
		if !reflect.DeepEqual(a0, map[string]any{"question_ref": suppliedSecond, "text": secondAnswer}) || !reflect.DeepEqual(a1, map[string]any{"question_ref": first["question_ref"], "text": text}) {
			return fail()
		}
		return fixtureScriptedCounselResult(base, []map[string]any{a0, a1}, input, text, false)
	}
	return fail()
}

// fixtureScriptedCounselQuestion returns the finite scripted first question
// with its support aliases resolved to the task's recorded locations. It is
// the same literal the question script generates, with role positions absent
// by construction of the captured projection.
func fixtureScriptedCounselQuestion(finding, planAlias string, aliases map[string]any) (map[string]any, bool) {
	findingLocation, okFinding := aliases["finding:"+finding]
	planLocation, okPlan := aliases[planAlias]
	if !okFinding || !okPlan {
		return nil, false
	}
	return map[string]any{
		"question_ref": "fixture-verification-scope", "text": "Is repeatability the intended verification scope, or should the check also compare the finding and source quote with an independently fixed expectation?",
		"premise":           "The fixture's deterministic-evidence goal may require repeatability alone or repeatability plus reference correctness.",
		"asking_now_reason": "The plan names a correction but no verification method; the intended evidence standard changes the work needed to close that gap.",
		"finding_refs":      []any{finding}, "support_refs": []any{findingLocation, planLocation},
		"offered_outcomes": []any{
			map[string]any{"outcome_ref": "fixture-repeatability", "stance": "Check repeatability of identical captured inputs.", "consequences": []any{"Compare repeated normalized findings and their evidence."}, "conditions": []any{"Reference correctness is checked separately."}, "uncertainty": "Repeated runs may reproduce the same error."},
			map[string]any{"outcome_ref": "fixture-reference-correctness", "stance": "Also compare the finding and source quote with an independently fixed expectation.", "consequences": []any{"Author and maintain a separate expected result alongside repeat-run checks."}, "conditions": []any{"Fix the expectation independently of the candidate's output."}, "uncertainty": "The captured plan does not establish the cost of maintaining that expectation."},
		}, "dependencies": []any{},
	}, true
}

// fixtureScriptedCounselResult renders the finite Counsel response for one
// admitted scripted context: the base assessment with the recorded answers
// appended to the advice rationale and support inventory, the answer-directed
// resolution basis, and the repeat variant's bounded outcome note. The own
// ballot alias locates the role's original recorded ballot, never a peer's.
func fixtureScriptedCounselResult(base []byte, scripted []map[string]any, input request.CounselTaskInput, text string, repeat bool) ([]byte, error) {
	var result map[string]any
	if err := json.Unmarshal(base, &result); err != nil {
		return nil, err
	}
	item := result["items"].([]any)[0].(map[string]any)
	// An admitted answer to the scripted verification-scope question settles
	// the remaining work's direction, so the scripted classification is
	// answer-directed; the no-question base stays options-candidate.
	item["resolution_basis"] = "answer_directed"
	if repeat {
		item["note"] = "The bounded fixture correction records repeatability evidence while explicitly leaving correctness unproven."
		item["advice"] = []any{
			map[string]any{"item_ref": "fixture-repeat-advice", "text": "Explore reviewing identical captured inputs twice and comparing the observed findings and evidence.", "rationale": "The original ballot identifies the missing repeatability check; the operator limits this correction to repeatability.", "qualifications": []any{"Matching runs can share the same mistake; report repeatability rather than correctness."}, "support_refs": []any{"finding:" + input.Findings[0].Finding.StableFindingRef}},
			map[string]any{"item_ref": "fixture-unproved-advice", "text": "Record repeatability observations and explicitly leave correctness unproven for this correction.", "rationale": "A limited verification claim preserves the distinction between stable output and independently correct output.", "qualifications": []any{"This limited check does not establish an independent correctness expectation."}, "support_refs": []any{"finding:" + input.Findings[0].Finding.StableFindingRef}},
		}
	}
	extra := []any{}
	for _, answer := range scripted {
		ref, _ := answer["question_ref"].(string)
		extra = append(extra, "question:"+ref, "answer:"+ref)
	}
	extra = append(extra, input.OwnBallot.Alias)
	for _, entry := range item["advice"].([]any) {
		advice := entry.(map[string]any)
		advice["rationale"] = advice["rationale"].(string) + " The recorded operator answer is: " + text
		advice["support_refs"] = append(advice["support_refs"].([]any), extra...)
	}
	return json.Marshal(result)
}
