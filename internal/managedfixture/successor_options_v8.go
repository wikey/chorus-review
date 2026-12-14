package managedfixture

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/request"
)

type fixtureOptionInput struct {
	task        map[string]any
	exploration map[string]int
	priority    []int
	alias       string
}

// This finite simulation supports a verification harness over the fixture
// seed. Matching these meanings determines which response it can produce,
// not whether operator work is valid. Recorded identities are projected.
func fixtureOptionsInput(value request.ExecutorRequestV7) (fixtureOptionInput, error) {
	input := fixtureOptionInput{exploration: map[string]int{}}
	for _, part := range value.RequestSuffixParts {
		if strings.HasPrefix(part.PartRef, "options-task:") {
			if err := json.Unmarshal(part.Content, &input.task); err != nil {
				return input, err
			}
			break
		}
	}
	if input.task == nil {
		return input, errors.New("fixture Options lacks its recorded task")
	}
	content, _ := input.task["content"].(map[string]any)
	problem, _ := content["problem"].(map[string]any)
	seedProblem := true
	for field, expected := range map[string]string{
		"disposition_rationale": "The plan verification gap is the only selected work, and a finite harness can close it within this fixture.",
		"purpose":               "The presented fixture plan commits to a bounded correction and records no check that verifies the deterministic review evidence requested by the presented spec, so that evidence must be proven before closure.",
		"outcome":               "The bounded fixture correction is closed by a verification harness that fixes the expected concern, plan quote and source association independently before execution, compares the actual captured fixture review against those fixed expectations, changes only isolated copies, and reports honest closure with residual risk.",
		"boundaries":            "Work stays inside the bounded fixture correction described by the presented plan; the spec's deterministic-evidence requirement and the constitution's deterministic-evidence principle remain binding, and the presented fixture sources are never rewritten by this work.",
		"instructions":          "Implement the verification harness for the captured fixture review's deterministic evidence: fix the expected concern, plan quote and source association before any run, compare the actual result against them, and never claim closure from a repeat run alone.",
	} {
		if problem[field] != expected {
			seedProblem = false
			break
		}
	}
	guidance, ok := content["guidance"].([]any)
	if !ok {
		return input, errors.New("fixture Options lacks its recorded guidance")
	}
	if seedProblem {
		for _, raw := range guidance {
			item, _ := raw.(map[string]any)
			method, use, qualification := -1, "exploration", ""
			switch item["text"] {
			case "Solutions must retain the fixture's deterministic evidence goal and must not claim verification without evidence fixed in advance.":
				use, qualification = "restriction", "Expected evidence must be fixed before any repeat review run, never adjusted afterwards."
			case "Explore repeated identical review of the fixture configuration as a determinism check.":
				method, qualification = 0, "The repeat run is compared against evidence fixed independently of the run itself."
			case "Explore independently fixing the expected evidence for the fixture correction and checking the implementation against it.":
				method, qualification = 1, "Expected evidence is fixed before comparison and is not derived from the implementation under test."
			case "Explore an isolated changed-copy check of the fixture sources to confirm the correction behaves deterministically.":
				method, qualification = 2, "The changed copy stays isolated from the presented original fixture sources."
			default:
				return input, errors.New("unsupported fixture simulation: guidance meaning")
			}
			if item["use"] != use || !reflect.DeepEqual(item["qualifications"], []any{qualification}) {
				return input, errors.New("unsupported fixture simulation: guidance use or qualifications")
			}
			if method >= 0 {
				ref, _ := item["guidance_ref"].(string)
				input.exploration[ref] = method
				input.priority = append(input.priority, method)
			}
		}
		if raw, present := content["exclusions"]; present {
			exclusions, ok := raw.([]any)
			if !ok {
				return input, errors.New("fixture Options cannot read its exclusions")
			}
			for _, raw := range exclusions {
				item, _ := raw.(map[string]any)
				if item["excluded_meaning"] != "Rewriting or restyling the presented fixture sources within this selected work is excluded; their original requirements remain binding." {
					return input, errors.New("unsupported fixture simulation: exclusion meaning")
				}
			}
		}
	} else if err := fixtureSelectedWorkOptions(content, guidance, &input); err != nil {
		return input, err
	}

	// Source locations retain their original namespace. Join only the bodies
	// needed by this recipe and the citation alias for its submitted input.
	byRef := map[string][]byte{}
	for _, source := range value.Sources {
		byRef[source.SourceRef] = source.Content
	}
	locations, _ := input.task["source_locations"].([]any)
	bodies := map[string][]byte{}
	for _, raw := range locations {
		location, _ := raw.(map[string]any)
		role, _ := location["artifact_role"].(string)
		if role == "chorus-review.problem-options-input.v1" {
			input.alias, _ = location["alias"].(string)
		}
		if role == "spec" || role == "plan" || role == "constitution" {
			ref, _ := location["source_ref"].(string)
			body, found := byRef[ref]
			if !found {
				return input, fmt.Errorf("fixture Options lacks its recorded %s source", role)
			}
			bodies[role] = body
		}
	}
	for role, expected := range map[string]string{"spec": fixtureSeedSpec, "plan": fixtureSeedPlan, "constitution": fixtureSeedConstitution} {
		body, found := bodies[role]
		if !found {
			return input, fmt.Errorf("fixture Options lacks its recorded %s location", role)
		}
		if !bytes.Equal(body, []byte(expected)) {
			return input, fmt.Errorf("unsupported fixture simulation: %s source meaning", role)
		}
	}
	if input.alias == "" {
		return input, errors.New("fixture Options lacks its recorded input citation")
	}
	return input, nil
}

type fixtureMethod struct{ id, title, approach, commitment, check, tradeoff, risk string }

func fixtureMethods() []fixtureMethod {
	return []fixtureMethod{
		{"repeat", "Repeat-run evidence comparison with fixed expectations",
			"For the fixture plan verification gap, fix the expected concern, plan quote and source association independently before execution, run the captured fixture review twice on those unchanged inputs, and compare both observed findings and cited evidence against the fixed expectations and each other before claiming closure.",
			"Implement a harness that freezes the expected concern, plan quote and source association before the first run, keeps the original fixture sources unchanged, and records both observed results for comparison.",
			"Both observed reviews over identical captured input match the independently fixed expected concern, plan quote and source association.",
			"Two runs consume more test time and can share the same systematic error, so the fixed expectation is written before either run.",
			"A mistaken fixed expectation could produce a false mismatch or a false pass reported as closure."},
		{"oracle", "Independently fixed evidence oracle",
			"For the fixture plan verification gap, fix the expected concern, plan quote and source association independently of the implementation, run the captured fixture review once, and compare the actual admitted finding to those fixed expected values before reporting honest closure with residual risk.",
			"Implement a harness that freezes the expected evidence before the single run, keeps that expectation fixed, and leaves the original fixture sources unchanged.",
			"The observed finding concern, plan quote and source association match the separately fixed expected evidence.",
			"A fixed oracle needs an explicit update when the captured fixture sources change.", "A mistaken expectation could produce a false mismatch or a false pass."},
		{"mutation", "Isolated changed-copy evidence check",
			"For the unchanged fixture plan verification gap, first verify the original captured finding against independently fixed expected concern, plan quote and source association; then change one plan byte only in an isolated copy and require the review of that copy to ground fresh evidence or refuse, never reusing the original evidence as unchanged.",
			"Implement a harness that verifies the original against the fixed expectation first, then mutates only an isolated copy while the presented originals stay unchanged.",
			"The unchanged input matches the fixed expected finding and plan quote, and the isolated changed copy does not reuse the original evidence as unchanged.",
			"The changed copy checks source sensitivity but does not alone prove the accuracy of the original finding.",
			"A mistaken fixed original expectation could still miss an accuracy defect."},
	}
}

// Recorded references identify the selection. Its text determines the method.
// Repeated exploration meanings are valid and do not change Choice A's owner.
func fixtureGeneration(value request.ExecutorRequestV7, context string) ([]byte, error) {
	input, err := fixtureOptionsInput(value)
	if err != nil {
		return nil, err
	}
	max, _ := input.task["maximum_candidates"].(float64)
	if max < 1 {
		return nil, errors.New("fixture Options lacks usable output capacity")
	}
	methods := fixtureMethods()
	order := []int{}
	var pair map[string]any
	if context == catalog.ContextOptionCandidatesFramedAssignedV2 {
		pair, _ = input.task["assigned_tilt"].(map[string]any)
		ref, _ := pair["guidance_ref"].(string)
		method, found := input.exploration[ref]
		if !found {
			return nil, errors.New("fixture Options lacks its recorded exploration meaning")
		}
		if max < 2 {
			return nil, errors.New("fixture assigned simulation needs capacity for two alternatives")
		}
		order = append(order, method)
	} else if context == catalog.ContextOptionCandidatesFramedGeneralV2 {
		for _, method := range input.priority {
			if !slices.Contains(order, method) {
				order = append(order, method)
			}
		}
	} else {
		return nil, errors.New("unsupported fixture Options generation context")
	}
	for method := range methods {
		if !slices.Contains(order, method) {
			order = append(order, method)
		}
	}
	count := 2
	if max < 2 {
		count = 1
	}
	result := []any{}
	for index, number := range order[:count] {
		method := methods[number]
		emphasis := map[string]any{"problem_ref": nil, "guidance_ref": nil}
		if pair != nil && index == 0 {
			emphasis = map[string]any{"problem_ref": pair["problem_ref"], "guidance_ref": pair["guidance_ref"]}
		}
		result = append(result, map[string]any{
			"title": method.title, "approach": method.approach,
			"implementation_commitments": []string{method.commitment}, "verification_expectations": []string{method.check},
			"tradeoffs": []string{method.tradeoff}, "residual_risks": []string{method.risk},
			"source_refs": []string{input.alias}, "emphasis": emphasis,
		})
	}
	return json.Marshal(map[string]any{"candidates": result})
}

// Peer interpretation is limited to these method texts. Source/reference
// binding and authorship belong to response admission, not this simulation.
func fixturePeerMethod(candidate map[string]any, method fixtureMethod) bool {
	if candidate["title"] != method.title || candidate["approach"] != method.approach {
		return false
	}
	for _, field := range []struct{ name, expected string }{
		{"implementation_commitments", method.commitment}, {"verification_expectations", method.check}, {"tradeoffs", method.tradeoff}, {"residual_risks", method.risk},
	} {
		if !reflect.DeepEqual(candidate[field.name], []any{field.expected}) {
			return false
		}
	}
	return true
}

// These two evaluation controls distinguish missing independent evidence from
// a complete oracle aimed at a different selected exploration. Neither is a
// generation default or a general-purpose prose classifier.
func fixtureEvaluationControls() []fixtureMethod {
	return []fixtureMethod{
		{"repeat-no-baseline", "Repeat-run evidence comparison", "For the selected fixture plan verification gap, retain the exact selected unit content and captured plan evidence, run Review twice on those same inputs, compare normalized findings and cited evidence byte-for-byte and record differences.", "Record both observed finding lists and the captured source bytes before comparing them.", "Both observed reviews over identical captured input agree on finding concern, plan quote and evidence identity.", "Two runs consume more test time and can share the same systematic error.", "Matching runs alone may both be wrong about the plan's intended evidence."},
		{"oracle", "Independently fixed evidence oracle", "For the selected fixture plan verification gap, fix the expected concern, plan quote and source identity independently from the selected finding and its captured plan citation before running Review; compare the actual admitted finding to those fixed expected bytes.", "Freeze an expected finding and plan quote independently of the candidate implementation, then capture the actual review response.", "Observed finding concern, plan quote and source identity match the separately fixed expected evidence.", "Maintaining a fixed oracle requires an explicit update when the captured fixture sources change.", "A mistaken expectation could still cause a false mismatch or false pass."},
	}
}

func fixtureEvaluation(value request.ExecutorRequestV7) ([]byte, error) {
	input, err := fixtureOptionsInput(value)
	if err != nil {
		return nil, err
	}
	peers, ok := input.task["peer_candidates"].([]any)
	if !ok {
		return nil, errors.New("fixture Options lacks its recorded peers")
	}
	type peer struct {
		ref                 string
		method              fixtureMethod
		baseline, alignment bool
		advice              string
	}
	selected := []peer{}
	methods := fixtureMethods()
	known := append(methods, fixtureEvaluationControls()...)
	for _, raw := range peers {
		row, _ := raw.(map[string]any)
		ref, _ := row["candidate_ref"].(string)
		if ref == "" {
			return nil, errors.New("fixture Options lacks a recorded peer identity")
		}
		candidate, _ := row["content"].(map[string]any)
		index := slices.IndexFunc(known, func(method fixtureMethod) bool { return fixturePeerMethod(candidate, method) })
		if index < 0 {
			return nil, fmt.Errorf("unsupported fixture simulation: peer %q meaning", ref)
		}
		method := known[index]
		baseline := method.id != "repeat-no-baseline"
		alignment := baseline
		advice := "The method is assessed against the Problem and captured source requirements, not attributed to an inherited guidance selection."
		emphasis, _ := candidate["emphasis"].(map[string]any)
		if rawRef := emphasis["guidance_ref"]; rawRef != nil {
			guidanceRef, _ := rawRef.(string)
			wanted, found := input.exploration[guidanceRef]
			if !found {
				return nil, errors.New("fixture evaluation lacks the recorded exploration meaning")
			}
			alignment = alignment && method.id == methods[wanted].id
			advice = fmt.Sprintf("Recorded exploration %q calls for %s; this peer's directed method alignment=%t.", guidanceRef, methods[wanted].title, alignment)
		}
		selected = append(selected, peer{ref, method, baseline, alignment, advice})
	}
	yesNo := func(value bool) string {
		if value {
			return "yes"
		}
		return "no"
	}
	evaluated := []any{}
	for i, p := range selected {
		duplicate := false
		for j, other := range selected {
			if i != j && p.method.id == other.method.id {
				duplicate = true
			}
		}
		evaluated = append(evaluated, map[string]any{"candidate_ref": p.ref, "classifications": map[string]string{
			"not_supported_by_selected_unit_content":   yesNo(!p.baseline),
			"addresses_selected_unit_concern_and_work": yesNo(p.baseline),
			"plan_specific_implementation_path":        "yes",
			"respects_operator_alignment":              yesNo(p.alignment),
			"verification_can_prove_closure":           yesNo(p.baseline),
			"residual_risk_is_post_resolution":         yesNo(p.baseline),
			"materially_distinct_from_peer_options":    yesNo(!duplicate),
		}, "rationale": fmt.Sprintf("Finite fixture assessment of peer %s's %s method: independent expected evidence precedes execution=%t. Its commitment is %q and check is %q. %s The stated risk is %q; it remains after closure work only when the independent baseline is present. Same method as another peer=%t.", p.ref, p.method.title, p.baseline, p.method.commitment, p.method.check, p.advice, p.method.risk, duplicate)})
	}
	return json.Marshal(map[string]any{"evaluations": evaluated})
}

// fixtureSelectedWorkOptions admits exactly the answer-informed selected-work
// problem scripted by the selected-work witness, paired per its two literal
// Counsel answers. One-invocation boundary semantics now dispatch the Options
// generation with that problem in the same invocation.
func fixtureSelectedWorkOptions(content map[string]any, guidance []any, input *fixtureOptionInput) error {
	problem, _ := content["problem"].(map[string]any)
	const baseOutcome = "The bounded fixture correction has independently fixed expected evidence and an honest comparison of the observed result against it."
	const repeatOutcome = "The bounded fixture correction records repeatability evidence while explicitly leaving correctness unproven."
	const baseInstructions = "Implement an isolated check that repeats the captured review and compares each result against independently fixed expected concerns, plan quotes and source associations. Fix expectations before execution and report mismatches."
	const repeatInstructions = "Implement an isolated repeatability check over identical captured inputs. Record both results and compare their findings and evidence. Report correctness as unproven, retaining the independent verification obligation for subsequent work."
	repeatOnly := problem["outcome"] == repeatOutcome
	if problem["problem_ref"] != "selected-verification" || problem["purpose"] != fixtureGapConcern ||
		problem["boundaries"] != "Address verification of the captured fixture plan's bounded correction, preserve the presented sources and retain their binding requirements." ||
		problem["disposition_rationale"] != "Select the bounded verification work informed by this answer, retaining the limits on the resulting claim." {
		return errors.New("unsupported fixture simulation: Problem selected work shape")
	}
	if repeatOnly && problem["instructions"] != repeatInstructions || !repeatOnly && problem["outcome"] != baseOutcome || !repeatOnly && problem["instructions"] != baseInstructions {
		return errors.New("unsupported fixture simulation: Problem instructions")
	}
	if len(guidance) != 2 {
		return errors.New("unsupported fixture simulation: guidance meaning")
	}
	first, _ := guidance[0].(map[string]any)
	restriction, _ := guidance[1].(map[string]any)
	method, qualification := -1, ""
	switch first["text"] {
	case "Explore fixing the expected concern, plan quote and source association independently, then compare the actual captured review against that expectation.":
		method, qualification = 1, "Fix the expectation before execution and report mismatches rather than adjusting it to the observed result."
	case "Explore reviewing identical captured inputs twice and comparing the observed findings and evidence.":
		method, qualification = 0, "Matching runs can share the same mistake; report repeatability rather than correctness."
	default:
		return errors.New("unsupported fixture simulation: guidance meaning")
	}
	if first["use"] != "exploration" || !reflect.DeepEqual(first["qualifications"], []any{qualification}) {
		return errors.New("unsupported fixture simulation: guidance use or qualifications")
	}
	if restriction["text"] != "Report only the verification actually established by this selected check." || restriction["use"] != "restriction" ||
		!reflect.DeepEqual(restriction["qualifications"], []any{"An independently binding source requirement remains applicable when its verification is deferred."}) {
		return errors.New("unsupported fixture simulation: guidance use or qualifications")
	}
	if repeatOnly && method != 0 || !repeatOnly && method != 1 {
		return errors.New("unsupported fixture simulation: guidance meaning")
	}
	exclusions, ok := content["exclusions"].([]any)
	if !ok || len(exclusions) != 1 && !(repeatOnly && len(exclusions) == 2) {
		return errors.New("unsupported fixture simulation: exclusion meaning")
	}
	for i, raw := range exclusions {
		item, _ := raw.(map[string]any)
		want := "Changing the reviewed implementation is outside this selected verification check."
		if i == 1 {
			want = "An independent correctness oracle is outside this selected repeatability check. Correctness remains unproven and its verification obligation is retained, not waived."
		}
		if item["excluded_meaning"] != want {
			return errors.New("unsupported fixture simulation: exclusion meaning")
		}
	}
	ref, _ := first["guidance_ref"].(string)
	input.exploration[ref] = method
	input.priority = append(input.priority, method)
	return nil
}
