package deliberate

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
	productschema "github.com/wikey/chorus-review/schemas"
)

func chosenInputFixture() ProblemOptionsInputResponseV2 {
	problem := func(ref string) ProblemV1 {
		return ProblemV1{ProblemRef: ref, Purpose: "Resolve " + ref, Outcome: "Finish " + ref, Boundaries: "Preserve retained work", FindingRefs: []string{"finding-" + ref}, Disposition: "build", DispositionRationale: "Operator selected this work"}
	}
	a, b, c := problem("a"), problem("b"), problem("c")
	solution := OptionSolutionV3{Title: "Chosen solution", Approach: "Complete the change", ImplementationCommitments: []string{"Implement"}, VerificationExpectations: []string{"Verify"}, Tradeoffs: []string{}, ResidualRisks: []string{}, SourceRefs: []string{"selected-problem", "source-1"}}
	return ProblemOptionsInputResponseV2{
		ProblemOptionsInputResponseV1: ProblemOptionsInputResponseV1{
			ResponseSchema:                       ProblemOptionsInputResponseV2Schema,
			FramingOutputRef:                     store.ContentRef{BlobRef: "sha256:" + strings.Repeat("a", 64), ByteLength: 1},
			Action:                               "authorize_complete_options_input",
			ProblemPortfolioMaterializationInput: ProblemPortfolioMaterializationInput{Portfolio: &ProblemPortfolioV1{Strategy: "Independent changes", ProblemCountRationale: "One Problem per finding", Problems: []ProblemV1{a, b, c}}},
			Inputs:                               []ProblemOptionsInputV1{{Problem: b, Guidance: []ProblemGuidanceSelection{}}},
		},
		ChosenAnswers: []ChosenProblemAnswerV2{{Problem: c, Solution: solution}, {Problem: a, Solution: solution}},
	}
}

func TestChosenOptionsInputPartition(t *testing.T) {
	admit := func(input ProblemOptionsInputResponseV2) (ProblemPortfolioV1, []ProblemOptionsInputV1, []ChosenProblemAnswerV2, error) {
		return MaterializeProblemOptionsPartition(input, nil, nil, []string{"finding-a", "finding-b", "finding-c"}, nil, map[string]bool{"source-1": true, "selected-problem": true})
	}
	response := chosenInputFixture()
	portfolio, open, chosen, err := admit(response)
	if err != nil || len(portfolio.Problems) != 3 || len(open) != 1 || open[0].Problem.ProblemRef != "b" || len(chosen) != 2 || chosen[0].Problem.ProblemRef != "a" || chosen[1].Problem.ProblemRef != "c" {
		t.Fatalf("not a portfolio-relative partition: portfolio=%+v open=%+v chosen=%+v err=%v", portfolio, open, chosen, err)
	}
	response.ChosenAnswers[1].Solution.SourceRefs[0] = "changed"
	if !slices.Equal(chosen[0].Solution.SourceRefs, []string{"selected-problem", "source-1"}) {
		t.Fatal("normalized solution aliases the submitted value")
	}
	for name, mutate := range map[string]func(*ProblemOptionsInputResponseV2){
		"gap":       func(r *ProblemOptionsInputResponseV2) { r.ChosenAnswers = r.ChosenAnswers[:1] },
		"overlap":   func(r *ProblemOptionsInputResponseV2) { r.ChosenAnswers[0].Problem = r.Inputs[0].Problem },
		"duplicate": func(r *ProblemOptionsInputResponseV2) { r.ChosenAnswers[0].Problem = r.ChosenAnswers[1].Problem },
		"unknown":   func(r *ProblemOptionsInputResponseV2) { r.ChosenAnswers[0].Problem.ProblemRef = "foreign" },
		"stale":     func(r *ProblemOptionsInputResponseV2) { r.ChosenAnswers[0].Problem.Outcome = "Earlier outcome" },
		"non-build": func(r *ProblemOptionsInputResponseV2) {
			r.Portfolio.Problems[2].Disposition = "defer"
			r.ChosenAnswers[0].Problem = r.Portfolio.Problems[2]
		},
		"foreign source": func(r *ProblemOptionsInputResponseV2) { r.ChosenAnswers[0].Solution.SourceRefs = []string{"foreign"} },
		"incomplete":     func(r *ProblemOptionsInputResponseV2) { r.ChosenAnswers[0].Solution.VerificationExpectations = nil },
	} {
		t.Run(name, func(t *testing.T) {
			input := chosenInputFixture()
			mutate(&input)
			if _, open, chosen, err := admit(input); err == nil || open != nil || chosen != nil {
				t.Fatalf("invalid submission materialized: open=%+v chosen=%+v err=%v", open, chosen, err)
			}
		})
	}
	all := chosenInputFixture()
	all.ChosenAnswers = append(all.ChosenAnswers, ChosenProblemAnswerV2{Problem: all.Inputs[0].Problem, Solution: all.ChosenAnswers[0].Solution})
	all.Inputs = []ProblemOptionsInputV1{}
	if _, open, chosen, err := admit(all); err != nil || open == nil || len(open) != 0 || len(chosen) != 3 || chosen[1].Problem.ProblemRef != "b" {
		t.Fatalf("all-bound partition: open=%+v chosen=%+v err=%v", open, chosen, err)
	}
}

func TestChosenOptionsInputCapturedSchema(t *testing.T) {
	v2, err := productschema.Read("problem-options-input-response-v2.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	v1, err := productschema.Read("problem-options-input-response-v1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	response := chosenInputFixture()
	wire, err := json.Marshal(response)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeProblemOptionsInputV2(wire, v2); err != nil {
		t.Fatal(err)
	}
	var mapping map[string]any
	if err := json.Unmarshal(wire, &mapping); err != nil {
		t.Fatal(err)
	}
	check := func(body map[string]any, want bool) {
		t.Helper()
		wire, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := DecodeProblemOptionsInputV2(wire, v2); (err == nil) != want {
			t.Fatalf("want accepted=%v, err=%v: %s", want, err, wire)
		}
	}
	mapping["response_schema"] = ProblemOptionsInputResponseV1Schema
	oldWire, err := json.Marshal(mapping)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeProblemOptionsInput(oldWire, v1); err == nil {
		t.Fatal("v1 accepted chosen_answers")
	}
	mapping["response_schema"] = ProblemOptionsInputResponseV2Schema
	mapping["chosen_answers"] = []any{}
	check(mapping, true)
	delete(mapping, "chosen_answers")
	check(mapping, true)
	delete(mapping, "inputs")
	check(mapping, false)
	stop := map[string]any{"response_schema": ProblemOptionsInputResponseV2Schema, "action": "stop", "framing_output_ref": response.FramingOutputRef}
	check(stop, true)
	stop["chosen_answers"] = []any{}
	check(stop, false)
	stop["chosen_answers"] = response.ChosenAnswers
	check(stop, false)
}
