package deliberate

import (
	"encoding/json"
	"reflect"
	"testing"

	productschema "github.com/wikey/chorus-review/schemas"
)

// t051OptionsResponse assembles one operator Options-input response for the
// retained interaction, with the submitted ordered complete inputs.
func t051OptionsResponse(t *testing.T, action string, input ProblemPortfolioMaterializationInput, inputs []ProblemOptionsInputV1) ProblemOptionsInputResponseV1 {
	t.Helper()
	return ProblemOptionsInputResponseV1{
		ResponseSchema:                       "chorus-review.problem-options-input-response.v1",
		FramingOutputRef:                     t051Ref(t, "framing-output"),
		Action:                               action,
		ProblemPortfolioMaterializationInput: input,
		Inputs:                               inputs,
	}
}

func t051DecodeProblemOptionsInputSchema(t *testing.T) []byte {
	t.Helper()
	shape, err := productschema.Read("problem-options-input-response-v1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	return shape
}

func t051DecodeProblemOptionsInput(t *testing.T, response ProblemOptionsInputResponseV1) (ProblemOptionsInputResponseV1, []byte, error) {
	t.Helper()
	data, err := json.Marshal(response)
	if err != nil {
		t.Fatal(err)
	}
	value, err := DecodeProblemOptionsInput(data, t051DecodeProblemOptionsInputSchema(t))
	return value, data, err
}

func t051Guidance(ref, problem, text, use string, counsel ...CounselItemRef) ProblemGuidanceSelection {
	return ProblemGuidanceSelection{GuidanceRef: ref, ProblemRef: problem, Text: text, Qualifications: []string{}, Use: use, CounselRefs: counsel}
}

// t051AdmitProblemOptions walks the real first ingress: decode once, then bind
// the submitted operation, work and guidance selections. Partial candidate
// sources are supplied separately before the admitted source inventory.
func t051AdmitProblemOptions(t *testing.T, response ProblemOptionsInputResponseV1, candidates []ProblemCandidateSource, sources []ProblemPortfolioSource, findings []string, presented []CounselItemRef) (ProblemPortfolioV1, []ProblemOptionsInputV1, error) {
	t.Helper()
	decoded, _, err := t051DecodeProblemOptionsInput(t, response)
	if err != nil {
		return ProblemPortfolioV1{}, nil, err
	}
	return MaterializeProblemOptionsInputs(decoded, candidates, sources, findings, presented)
}

// Test051GuidanceSelection covers the package portion of explicit guidance and
// exclusion admission at the Options-input first ingress: presented Counsel-pair
// resolution without finding overlap, combined and multi-use selections, general
// operator exploration, explicit empty selection, scoped exclusions versus
// nonselection, the retained build-work binding, single-ingress publication of
// the final portfolio with its inputs, and wire roundtrips that preserve
// supplied empty arrays. Native acceptance and allocation are owed separately.
func Test051GuidanceSelection(t *testing.T) {
	findings := []string{"f1", "f2", "f3"}
	deferred := t051Problem("p3", "f3")
	deferred.Disposition = "defer"
	deferred.DispositionRationale = "Deferred by the operator"
	base := ProblemPortfolioV1{Strategy: "Two builds and one deferral", ProblemCountRationale: "Independent boundaries", Problems: []ProblemV1{t051Problem("p1", "f1"), t051Problem("p2", "f2"), deferred}}
	baseRef := t051Ref(t, base)
	sources := []ProblemPortfolioSource{{Ref: baseRef, Portfolio: base}}
	contributionA := t051Ref(t, "counsel-contribution-a")
	contributionB := t051Ref(t, "counsel-contribution-b")
	presented := []CounselItemRef{
		{ContributionRef: contributionA, ItemRef: "advice-1"},
		{ContributionRef: contributionA, ItemRef: "advice-2"},
		{ContributionRef: contributionB, ItemRef: "perspective"},
	}
	completeInput := ProblemPortfolioMaterializationInput{Portfolio: &base}
	buildInputs := func() []ProblemOptionsInputV1 {
		return []ProblemOptionsInputV1{
			{Problem: base.Problems[0], Guidance: []ProblemGuidanceSelection{}},
			{Problem: base.Problems[1], Guidance: []ProblemGuidanceSelection{}},
		}
	}

	t.Run("selections bind to presented counsel pairs without finding overlap", func(t *testing.T) {
		inputs := []ProblemOptionsInputV1{
			{Problem: base.Problems[0], Guidance: []ProblemGuidanceSelection{
				t051Guidance("g1", "p1", "Explore the retry budget interplay", "exploration", CounselItemRef{ContributionRef: contributionA, ItemRef: "advice-1"}),
				t051Guidance("g2", "p1", "Respect the retained timeout boundary", "restriction", CounselItemRef{ContributionRef: contributionA, ItemRef: "advice-2"}),
			}},
			{Problem: base.Problems[1], Guidance: []ProblemGuidanceSelection{
				// This Problem shares no finding with the cited contribution item;
				// binding is by the presented pair, not finding overlap.
				t051Guidance("g1", "p2", "Explore generally across the data path", "exploration", CounselItemRef{ContributionRef: contributionB, ItemRef: "perspective"}),
			}},
		}
		response := t051OptionsResponse(t, "authorize_complete_options_input", completeInput, inputs)
		portfolio, result, err := t051AdmitProblemOptions(t, response, nil, sources, findings, presented)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(result, inputs) {
			t.Fatal("materialized inputs differ from the submitted selections")
		}
		if !reflect.DeepEqual(portfolio, base) {
			t.Fatal("materialized portfolio differs from the submitted work")
		}
		result[0].Guidance[0].Text = "mutated after return"
		if inputs[0].Guidance[0].Text == "mutated after return" {
			t.Fatal("materialized inputs share nested memory with the response")
		}
	})

	t.Run("combined, multi-use and operator-authored selections", func(t *testing.T) {
		inputs := []ProblemOptionsInputV1{
			{Problem: base.Problems[0], Guidance: []ProblemGuidanceSelection{
				t051Guidance("combined", "p1", "Qualified combined formulation of two views", "exploration",
					CounselItemRef{ContributionRef: contributionA, ItemRef: "advice-1"},
					CounselItemRef{ContributionRef: contributionB, ItemRef: "perspective"}),
			}},
			{Problem: base.Problems[1], Guidance: []ProblemGuidanceSelection{
				// The same source is selected again for another Problem and use.
				t051Guidance("again", "p2", "Respect the same boundary in the data path", "restriction", CounselItemRef{ContributionRef: contributionA, ItemRef: "advice-1"}),
				t051Guidance("general", "p2", "Explore the overall shape of the fix", "exploration"),
			}},
		}
		response := t051OptionsResponse(t, "authorize_complete_options_input", completeInput, inputs)
		if _, _, err := t051AdmitProblemOptions(t, response, nil, sources, findings, presented); err != nil {
			t.Fatalf("combined, repeated and operator-authored guidance refused: %v", err)
		}
	})

	t.Run("explicit empty guidance selects nothing and nonselection needs no record", func(t *testing.T) {
		inputs := []ProblemOptionsInputV1{
			{Problem: base.Problems[0], Guidance: []ProblemGuidanceSelection{}},
			{Problem: base.Problems[1], Guidance: []ProblemGuidanceSelection{}, Exclusions: []ProblemExclusion{
				{ExclusionRef: "x1", ProblemRef: "p2", ExcludedMeaning: "Ruled out: rewriting the storage layer"},
			}},
		}
		response := t051OptionsResponse(t, "authorize_complete_options_input", completeInput, inputs)
		_, result, err := t051AdmitProblemOptions(t, response, nil, sources, findings, presented)
		if err != nil {
			t.Fatalf("empty explicit guidance refused: %v", err)
		}
		if len(result[0].Guidance) != 0 || len(result[1].Exclusions) != 1 {
			t.Fatal("explicit empty selection or scoped exclusion was lost")
		}
		// The presented advice-2 item was never selected and needs no exclusion.
		if result[1].Problem.ProblemRef != "p2" {
			t.Fatal("scoped exclusion moved to another Problem")
		}
	})

	t.Run("one ingress publishes the final portfolio including non-build work", func(t *testing.T) {
		refined := base
		refined.Problems = append([]ProblemV1{}, base.Problems...)
		refined.Problems[2].DispositionRationale = "Deferred for a later wave"
		input := ProblemPortfolioMaterializationInput{BaseRef: &baseRef, ProblemPatches: []ProblemPatch{{ProblemRef: "p3", DispositionRationale: t051String("Deferred for a later wave")}}}
		response := t051OptionsResponse(t, "authorize_selected_refinement", input, buildInputs())
		portfolio, result, err := t051AdmitProblemOptions(t, response, nil, sources, findings, presented)
		if err != nil {
			t.Fatalf("explicit refinement at Options ingress refused: %v", err)
		}
		if len(result[0].Guidance) != 0 || result[0].Problem.Purpose != "Resolve the selected concern" {
			t.Fatal("explicit refinement lost a submitted input")
		}
		if len(portfolio.Problems) != 3 || portfolio.Problems[2].Disposition != "defer" || portfolio.Problems[2].DispositionRationale != "Deferred for a later wave" {
			t.Fatal("published portfolio lost the changed non-build Problem")
		}
		if base.Problems[2].DispositionRationale == "Deferred for a later wave" {
			t.Fatal("refinement mutated its admitted source")
		}
	})

	t.Run("inputs bind exactly to the resulting build problems in order", func(t *testing.T) {
		missing := []ProblemOptionsInputV1{{Problem: base.Problems[0], Guidance: []ProblemGuidanceSelection{}}}
		if _, _, err := t051AdmitProblemOptions(t, t051OptionsResponse(t, "authorize_complete_options_input", completeInput, missing), nil, sources, findings, presented); err == nil {
			t.Fatal("incomplete build coverage was admitted")
		}
		extra := []ProblemOptionsInputV1{{Problem: base.Problems[0], Guidance: []ProblemGuidanceSelection{}}, {Problem: base.Problems[1], Guidance: []ProblemGuidanceSelection{}}, {Problem: deferred, Guidance: []ProblemGuidanceSelection{}}}
		if _, _, err := t051AdmitProblemOptions(t, t051OptionsResponse(t, "authorize_complete_options_input", completeInput, extra), nil, sources, findings, presented); err == nil {
			t.Fatal("input for a non-build Problem was admitted")
		}
		repeated := []ProblemOptionsInputV1{{Problem: base.Problems[0], Guidance: []ProblemGuidanceSelection{}}, {Problem: base.Problems[0], Guidance: []ProblemGuidanceSelection{}}}
		if _, _, err := t051AdmitProblemOptions(t, t051OptionsResponse(t, "authorize_complete_options_input", completeInput, repeated), nil, sources, findings, presented); err == nil {
			t.Fatal("repeated build input was admitted")
		}
		swapped := []ProblemOptionsInputV1{{Problem: base.Problems[1], Guidance: []ProblemGuidanceSelection{}}, {Problem: base.Problems[0], Guidance: []ProblemGuidanceSelection{}}}
		if _, _, err := t051AdmitProblemOptions(t, t051OptionsResponse(t, "authorize_complete_options_input", completeInput, swapped), nil, sources, findings, presented); err == nil {
			t.Fatal("inputs out of portfolio order were admitted")
		}
		diverged := base.Problems[0]
		diverged.Purpose = "Submitted work differs from admitted work"
		divergedInputs := []ProblemOptionsInputV1{{Problem: diverged, Guidance: []ProblemGuidanceSelection{}}, {Problem: base.Problems[1], Guidance: []ProblemGuidanceSelection{}}}
		if _, _, err := t051AdmitProblemOptions(t, t051OptionsResponse(t, "authorize_complete_options_input", completeInput, divergedInputs), nil, sources, findings, presented); err == nil {
			t.Fatal("input Problem diverging from the admitted work was admitted")
		}
	})

	t.Run("guidance and exclusions refuse unbound references and blank meaning", func(t *testing.T) {
		response := func(guidance []ProblemGuidanceSelection, exclusions []ProblemExclusion) ProblemOptionsInputResponseV1 {
			return t051OptionsResponse(t, "authorize_complete_options_input", completeInput, []ProblemOptionsInputV1{{Problem: base.Problems[0], Guidance: guidance, Exclusions: exclusions}, {Problem: base.Problems[1], Guidance: []ProblemGuidanceSelection{}}})
		}
		cases := []struct {
			name       string
			guidance   []ProblemGuidanceSelection
			exclusions []ProblemExclusion
		}{
			{"foreign problem", []ProblemGuidanceSelection{t051Guidance("g1", "p9", "Applies elsewhere", "exploration")}, nil},
			{"other submitted problem", []ProblemGuidanceSelection{t051Guidance("g1", "p2", "Applies to another Problem", "exploration")}, nil},
			{"unknown counsel pair", []ProblemGuidanceSelection{t051Guidance("g1", "p1", "Cites nothing presented", "exploration", CounselItemRef{ContributionRef: contributionA, ItemRef: "advice-9"})}, nil},
			{"unknown counsel contribution", []ProblemGuidanceSelection{t051Guidance("g1", "p1", "Cites a foreign contribution", "exploration", CounselItemRef{ContributionRef: t051Ref(t, "counsel-contribution-c"), ItemRef: "advice-1"})}, nil},
			{"repeated counsel pair", []ProblemGuidanceSelection{t051Guidance("g1", "p1", "Cites one item twice", "exploration", CounselItemRef{ContributionRef: contributionA, ItemRef: "advice-1"}, CounselItemRef{ContributionRef: contributionA, ItemRef: "advice-1"})}, nil},
			{"repeated guidance identity", []ProblemGuidanceSelection{t051Guidance("g1", "p1", "First", "exploration"), t051Guidance("g1", "p1", "Second", "restriction")}, nil},
			{"blank guidance text", []ProblemGuidanceSelection{t051Guidance("g1", "p1", "   ", "exploration")}, nil},
			{"blank exclusion meaning", []ProblemGuidanceSelection{}, []ProblemExclusion{{ExclusionRef: "x1", ProblemRef: "p1", ExcludedMeaning: "   "}}},
			{"foreign exclusion problem", []ProblemGuidanceSelection{}, []ProblemExclusion{{ExclusionRef: "x1", ProblemRef: "p9", ExcludedMeaning: "Ruled out"}}},
			{"unknown exclusion counsel pair", []ProblemGuidanceSelection{}, []ProblemExclusion{{ExclusionRef: "x1", ProblemRef: "p1", ExcludedMeaning: "Ruled out", CounselRefs: []CounselItemRef{{ContributionRef: contributionB, ItemRef: "perspective-2"}}}}},
			{"repeated exclusion identity", []ProblemGuidanceSelection{}, []ProblemExclusion{{ExclusionRef: "x1", ProblemRef: "p1", ExcludedMeaning: "First"}, {ExclusionRef: "x1", ProblemRef: "p1", ExcludedMeaning: "Second"}}},
		}
		for _, item := range cases {
			if _, _, err := t051AdmitProblemOptions(t, response(item.guidance, item.exclusions), nil, sources, findings, presented); err == nil {
				t.Fatalf("%s was admitted", item.name)
			}
		}
	})

	t.Run("exclusion provenance is supplied by the operator", func(t *testing.T) {
		addressing := []ProblemOptionsInputV1{
			{Problem: base.Problems[0], Guidance: []ProblemGuidanceSelection{}, Exclusions: []ProblemExclusion{
				{ExclusionRef: "x1", ProblemRef: "p1", ExcludedMeaning: "Ruled out: the advice's proposed rewrite", CounselRefs: []CounselItemRef{{ContributionRef: contributionA, ItemRef: "advice-2"}}},
			}},
			{Problem: base.Problems[1], Guidance: []ProblemGuidanceSelection{}},
		}
		response := t051OptionsResponse(t, "authorize_complete_options_input", completeInput, addressing)
		if _, _, err := t051AdmitProblemOptions(t, response, nil, sources, findings, presented); err != nil {
			t.Fatalf("scoped exclusion addressing Counsel advice refused: %v", err)
		}
	})

	t.Run("presented counsel pairs are already admitted and idempotent", func(t *testing.T) {
		inputs := []ProblemOptionsInputV1{{Problem: base.Problems[0], Guidance: []ProblemGuidanceSelection{t051Guidance("g1", "p1", "Bound selection", "exploration", CounselItemRef{ContributionRef: contributionA, ItemRef: "advice-1"})}}, {Problem: base.Problems[1], Guidance: []ProblemGuidanceSelection{}}}
		response := t051OptionsResponse(t, "authorize_complete_options_input", completeInput, inputs)
		duplicated := append(append([]CounselItemRef{}, presented...), presented[0], presented[0])
		if _, _, err := t051AdmitProblemOptions(t, response, nil, sources, findings, duplicated); err != nil {
			t.Fatalf("already-admitted presented pairs were re-adjudicated: %v", err)
		}
		if _, _, err := t051AdmitProblemOptions(t, response, nil, sources, findings, nil); err == nil {
			t.Fatal("selection bound without a presented counsel inventory")
		}
	})

	t.Run("no build work retains the empty submitted inputs", func(t *testing.T) {
		noBuild := ProblemPortfolioV1{Strategy: "Nothing to build", ProblemCountRationale: "All deferred", Problems: []ProblemV1{deferred}}
		response := t051OptionsResponse(t, "authorize_complete_options_input", ProblemPortfolioMaterializationInput{Portfolio: &noBuild}, []ProblemOptionsInputV1{})
		portfolio, result, err := t051AdmitProblemOptions(t, response, nil, sources, []string{"f3"}, presented)
		if err != nil {
			t.Fatalf("no-build outcome was refused on the wire: %v", err)
		}
		if len(result) != 0 {
			t.Fatalf("no-build outcome manufactured an Options input: %d", len(result))
		}
		if len(portfolio.Problems) != 1 || portfolio.Problems[0].Disposition != "defer" {
			t.Fatal("no-build outcome lost the published non-build portfolio")
		}
	})

	t.Run("wire roundtrip preserves supplied empty arrays and nil omission", func(t *testing.T) {
		noBuild := ProblemPortfolioV1{Strategy: "Nothing to build", ProblemCountRationale: "All deferred", Problems: []ProblemV1{deferred}}
		noBuildResponse := t051OptionsResponse(t, "authorize_complete_options_input", ProblemPortfolioMaterializationInput{Portfolio: &noBuild}, []ProblemOptionsInputV1{})
		_, wire, err := t051DecodeProblemOptionsInput(t, noBuildResponse)
		if err != nil {
			t.Fatalf("supplied empty inputs were lost on the wire: %v", err)
		}
		if !json.Valid(wire) || !containsJSONKey(wire, "inputs", []any{}) {
			t.Fatalf("no-build wire omitted the supplied empty inputs array: %s", wire)
		}
		if _, wire, err = t051DecodeProblemOptionsInput(t, t051OptionsResponse(t, "stop", ProblemPortfolioMaterializationInput{}, nil)); err != nil {
			t.Fatalf("stop response refused at ingress: %v", err)
		} else if containsJSONKey(wire, "inputs", nil) {
			t.Fatalf("stop wire carried an inputs array: %s", wire)
		}
		suppliedEmpty := []ProblemOptionsInputV1{
			{Problem: base.Problems[0], Guidance: []ProblemGuidanceSelection{}, Exclusions: []ProblemExclusion{}},
			{Problem: base.Problems[1], Guidance: []ProblemGuidanceSelection{t051Guidance("g1", "p2", "Explicitly no provenance", "exploration", []CounselItemRef{}...)}, Exclusions: []ProblemExclusion{}},
		}
		_, emptyWire, err := t051DecodeProblemOptionsInput(t, t051OptionsResponse(t, "authorize_complete_options_input", completeInput, suppliedEmpty))
		if err != nil {
			t.Fatalf("supplied empty exclusions or provenance refused on the wire: %v", err)
		}
		decoded, err := DecodeProblemOptionsInput(emptyWire, t051DecodeProblemOptionsInputSchema(t))
		if err != nil {
			t.Fatalf("roundtrip decode refused supplied empty arrays: %v", err)
		}
		if decoded.Inputs[0].Exclusions == nil || len(decoded.Inputs[0].Exclusions) != 0 {
			t.Fatal("supplied empty exclusions were not preserved through the wire")
		}
		if decoded.Inputs[1].Guidance[0].CounselRefs == nil || len(decoded.Inputs[1].Guidance[0].CounselRefs) != 0 {
			t.Fatal("supplied empty provenance was not preserved through the wire")
		}
	})

	t.Run("clone preserves nil versus empty collections", func(t *testing.T) {
		nilValue := ProblemOptionsInputV1{Problem: base.Problems[0], Guidance: nil, Exclusions: nil}
		nilValueCloned := CloneProblemOptionsInput(nilValue)
		if nilValueCloned.Guidance != nil || nilValueCloned.Exclusions != nil {
			t.Fatal("clone did not preserve nil collections")
		}
		empty := ProblemOptionsInputV1{Problem: base.Problems[0], Guidance: []ProblemGuidanceSelection{}, Exclusions: []ProblemExclusion{}}
		emptyCloned := CloneProblemOptionsInput(empty)
		if emptyCloned.Guidance == nil || emptyCloned.Exclusions == nil {
			t.Fatal("clone did not preserve supplied empty collections")
		}
		withCounsel := ProblemOptionsInputV1{Problem: base.Problems[0], Guidance: []ProblemGuidanceSelection{t051Guidance("g1", "p1", "Selection", "exploration", CounselItemRef{ContributionRef: contributionA, ItemRef: "advice-1"})}, Exclusions: []ProblemExclusion{{ExclusionRef: "x1", ProblemRef: "p1", ExcludedMeaning: "Ruled out", CounselRefs: []CounselItemRef{}}}}
		cloned := CloneProblemOptionsInput(withCounsel)
		if cloned.Guidance[0].CounselRefs == nil || len(cloned.Guidance[0].CounselRefs) != 1 {
			t.Fatal("clone lost supplied provenance")
		}
		if cloned.Exclusions[0].CounselRefs == nil || len(cloned.Exclusions[0].CounselRefs) != 0 {
			t.Fatal("clone did not preserve supplied empty provenance")
		}
	})

	t.Run("stop decodes without work and materialization refuses it", func(t *testing.T) {
		response, _, err := t051DecodeProblemOptionsInput(t, t051OptionsResponse(t, "stop", ProblemPortfolioMaterializationInput{}, nil))
		if err != nil || response.Action != "stop" {
			t.Fatalf("stop response refused at ingress: %v", err)
		}
		if _, _, err = MaterializeProblemOptionsInputs(response, nil, sources, findings, presented); err == nil {
			t.Fatal("stop action was materialized")
		}
	})

	t.Run("work actions require submitted inputs and complete work excludes patches", func(t *testing.T) {
		if _, _, err := t051DecodeProblemOptionsInput(t, t051OptionsResponse(t, "authorize_complete_options_input", completeInput, nil)); err == nil {
			t.Fatal("work action without submitted inputs was decoded")
		}
		patched := ProblemPortfolioMaterializationInput{Portfolio: &base, FinalOrder: []string{"p1", "p2", "p3"}}
		inputs := buildInputs()
		if _, _, err := t051DecodeProblemOptionsInput(t, t051OptionsResponse(t, "authorize_complete_options_input", patched, inputs)); err == nil {
			t.Fatal("complete work carrying patch operations was decoded")
		}
		refinement := ProblemPortfolioMaterializationInput{BaseRef: &baseRef}
		if _, _, err := t051DecodeProblemOptionsInput(t, t051OptionsResponse(t, "authorize_selected_refinement", refinement, inputs)); err != nil {
			t.Fatalf("selected refinement without changes refused at ingress: %v", err)
		}
		if _, _, err := MaterializeProblemOptionsInputs(t051OptionsResponse(t, "authorize_complete_options_input", completeInput, nil), nil, sources, findings, presented); err == nil {
			t.Fatal("missing submitted inputs were materialized")
		}
	})

	t.Run("invalid use and unadvertised actions are refused at ingress", func(t *testing.T) {
		wildcard := t051Guidance("g1", "p1", "Wildcard use", "wildcard")
		inputs := []ProblemOptionsInputV1{{Problem: base.Problems[0], Guidance: []ProblemGuidanceSelection{wildcard}}, {Problem: base.Problems[1], Guidance: []ProblemGuidanceSelection{}}}
		if _, _, err := t051DecodeProblemOptionsInput(t, t051OptionsResponse(t, "authorize_complete_options_input", completeInput, inputs)); err == nil {
			t.Fatal("unadvertised guidance use was decoded")
		}
		if _, _, err := t051DecodeProblemOptionsInput(t, t051OptionsResponse(t, "authorize_compiled_refinement", completeInput, inputs)); err == nil {
			t.Fatal("obsolete compiled action was decoded")
		}
		if _, err := DecodeProblemOptionsInput([]byte("not-json"), t051DecodeProblemOptionsInputSchema(t)); err == nil {
			t.Fatal("malformed JSON was decoded")
		}
	})
}

// containsJSONKey reports whether the marshaled wire carries key with the exact
// supplied array value, so empty-array preservation is observed on real bytes.
func containsJSONKey(wire []byte, key string, value any) bool {
	var object map[string]json.RawMessage
	if err := json.Unmarshal(wire, &object); err != nil {
		return false
	}
	raw, exists := object[key]
	if !exists {
		return false
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return false
	}
	return string(raw) == string(encoded)
}

// Test051OptionsCandidateCompletion covers the candidate-aware Options-input
// ingress: one candidate inventory is supplied separately before the admitted
// sources, and the single shared operation call completes newly selected
// candidate-derived meaning once. A candidate base is proposed work, not
// admitted work: missing required prose refuses until the operator completes
// it through the same submitted operation, region copies never manufacture
// missing meaning, and a no-build candidate still publishes its portfolio
// with the retained empty submitted inputs.
func Test051OptionsCandidateCompletion(t *testing.T) {
	findings := []string{"f1"}
	candidate := ProblemPortfolioCandidate{
		Strategy:              t051String("Legacy counsel strategy"),
		ProblemCountRationale: t051String("One legacy unit"),
		Problems:              []ProblemCandidate{t051CandidateProblem("c1", "f1")},
	}
	candidateRef := t051Ref(t, candidate)
	candidates := []ProblemCandidateSource{{Ref: candidateRef, Candidate: candidate}}
	completed := ProblemV1{
		ProblemRef: "c1", Purpose: "Legacy concern c1", Outcome: "Legacy objective c1", Boundaries: "Legacy scope c1",
		FindingRefs: []string{"f1"}, Disposition: "build", DispositionRationale: "Operator completed this work",
	}
	completedInput := func() []ProblemOptionsInputV1 {
		return []ProblemOptionsInputV1{{Problem: completed, Guidance: []ProblemGuidanceSelection{}}}
	}

	t.Run("candidate base without completed meaning refuses", func(t *testing.T) {
		input := ProblemPortfolioMaterializationInput{BaseRef: t051ProblemRef(t, candidateRef)}
		if _, _, err := t051AdmitProblemOptions(t, t051OptionsResponse(t, "authorize_selected_refinement", input, []ProblemOptionsInputV1{}), candidates, nil, findings, nil); err == nil {
			t.Fatal("incomplete candidate base was materialized")
		}
	})

	t.Run("candidate base completes through the submitted patch", func(t *testing.T) {
		input := ProblemPortfolioMaterializationInput{BaseRef: t051ProblemRef(t, candidateRef), ProblemPatches: []ProblemPatch{{ProblemRef: "c1", DispositionRationale: t051String("Operator completed this work")}}}
		portfolio, result, err := t051AdmitProblemOptions(t, t051OptionsResponse(t, "authorize_selected_refinement", input, completedInput()), candidates, nil, findings, nil)
		if err != nil {
			t.Fatalf("completed candidate base refused: %v", err)
		}
		if len(result) != 1 || !reflect.DeepEqual(result[0].Problem, completed) {
			t.Fatalf("completed candidate work was not bound to its submitted input: %+v", result)
		}
		if len(portfolio.Problems) != 1 || !reflect.DeepEqual(portfolio.Problems[0], completed) {
			t.Fatal("completed candidate portfolio was not published")
		}
	})

	t.Run("candidate base lacking portfolio explanation refuses until completed", func(t *testing.T) {
		bare := ProblemPortfolioCandidate{Strategy: nil, ProblemCountRationale: nil, Problems: []ProblemCandidate{t051CandidateProblem("c1", "f1")}}
		bareRef := t051Ref(t, bare)
		bareCandidates := []ProblemCandidateSource{{Ref: bareRef, Candidate: bare}}
		base := ProblemPortfolioMaterializationInput{BaseRef: t051ProblemRef(t, bareRef), ProblemPatches: []ProblemPatch{{ProblemRef: "c1", DispositionRationale: t051String("Operator completed this work")}}}
		if _, _, err := t051AdmitProblemOptions(t, t051OptionsResponse(t, "authorize_selected_refinement", base, completedInput()), bareCandidates, nil, findings, nil); err == nil {
			t.Fatal("candidate base without its portfolio explanation was materialized")
		}
		explained := base
		explained.PortfolioPatch = &ProblemFieldPatch{Strategy: t051String("Operator strategy"), ProblemCountRationale: t051String("Operator count rationale")}
		if _, _, err := t051AdmitProblemOptions(t, t051OptionsResponse(t, "authorize_selected_refinement", explained, completedInput()), bareCandidates, nil, findings, nil); err != nil {
			t.Fatalf("completed candidate explanation refused: %v", err)
		}
	})

	t.Run("region copy of an incomplete candidate refuses and complete replacement succeeds", func(t *testing.T) {
		admitted := ProblemPortfolioV1{Strategy: "Admitted strategy", ProblemCountRationale: "One Problem", Problems: []ProblemV1{t051Problem("p1", "f1")}}
		admittedRef := t051Ref(t, admitted)
		sources := []ProblemPortfolioSource{{Ref: admittedRef, Portfolio: admitted}}
		copyRegion := ProblemPortfolioMaterializationInput{
			BaseRef:      t051ProblemRef(t, admittedRef),
			Replacements: []ProblemRegionReplacement{{BaseProblemRefs: []string{"p1"}, Problems: []ProblemReplacement{{CopyFrom: &ProblemSourceRef{PortfolioRef: candidateRef, ProblemRef: "c1"}}}}},
		}
		if _, _, err := t051AdmitProblemOptions(t, t051OptionsResponse(t, "authorize_selected_refinement", copyRegion, []ProblemOptionsInputV1{}), candidates, sources, findings, nil); err == nil {
			t.Fatal("incomplete candidate copy manufactured missing meaning")
		}
		completeRegion := ProblemPortfolioMaterializationInput{
			BaseRef:      t051ProblemRef(t, admittedRef),
			Replacements: []ProblemRegionReplacement{{BaseProblemRefs: []string{"p1"}, Problems: []ProblemReplacement{{Problem: &completed}}}},
		}
		portfolio, result, err := t051AdmitProblemOptions(t, t051OptionsResponse(t, "authorize_selected_refinement", completeRegion, completedInput()), candidates, sources, findings, nil)
		if err != nil {
			t.Fatalf("complete region replacement of candidate-derived work refused: %v", err)
		}
		if len(portfolio.Problems) != 1 || portfolio.Problems[0].ProblemRef != "c1" || len(result) != 1 {
			t.Fatal("complete region replacement was not published with its submitted input")
		}
	})

	t.Run("no-build candidate retains the empty submitted inputs", func(t *testing.T) {
		deferred := ProblemCandidate{ProblemRef: "c1", Purpose: t051String("Legacy concern c1"), Outcome: t051String("Legacy objective c1"), Boundaries: t051String("Legacy scope c1"), FindingRefs: []string{"f1"}, Disposition: "defer"}
		noBuild := ProblemPortfolioCandidate{Strategy: t051String("Legacy counsel strategy"), ProblemCountRationale: t051String("One deferred legacy unit"), Problems: []ProblemCandidate{deferred}}
		noBuildRef := t051Ref(t, noBuild)
		noBuildCandidates := []ProblemCandidateSource{{Ref: noBuildRef, Candidate: noBuild}}
		input := ProblemPortfolioMaterializationInput{BaseRef: t051ProblemRef(t, noBuildRef), ProblemPatches: []ProblemPatch{{ProblemRef: "c1", DispositionRationale: t051String("Deferred by the operator")}}}
		portfolio, result, err := t051AdmitProblemOptions(t, t051OptionsResponse(t, "authorize_selected_refinement", input, []ProblemOptionsInputV1{}), noBuildCandidates, nil, findings, nil)
		if err != nil {
			t.Fatalf("no-build candidate outcome refused: %v", err)
		}
		if len(result) != 0 {
			t.Fatalf("no-build candidate outcome manufactured an Options input: %d", len(result))
		}
		if len(portfolio.Problems) != 1 || portfolio.Problems[0].Disposition != "defer" {
			t.Fatal("no-build candidate outcome lost the published non-build portfolio")
		}
	})
}
