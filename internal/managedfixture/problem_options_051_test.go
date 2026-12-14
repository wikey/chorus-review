package managedfixture

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/request"
)

// Independently fixed method literals exercise the finite fixture simulation.
// They cover input influence and evidence obligations, not native dispatch or
// provider qualification.

const (
	options051Unit         = "fixture-review-evidence-harness"
	options051Finding      = "finding-v1-old-compatible-harness"
	options051Purpose      = "The presented fixture plan commits to a bounded correction and records no check that verifies the deterministic review evidence requested by the presented spec, so that evidence must be proven before closure."
	options051Outcome      = "The bounded fixture correction is closed by a verification harness that fixes the expected concern, plan quote and source association independently before execution, compares the actual captured fixture review against those fixed expectations, changes only isolated copies, and reports honest closure with residual risk."
	options051Boundaries   = "Work stays inside the bounded fixture correction described by the presented plan; the spec's deterministic-evidence requirement and the constitution's deterministic-evidence principle remain binding, and the presented fixture sources are never rewritten by this work."
	options051Instructions = "Implement the verification harness for the captured fixture review's deterministic evidence: fix the expected concern, plan quote and source association before any run, compare the actual result against them, and never claim closure from a repeat run alone."
	options051Rationale    = "The plan verification gap is the only selected work, and a finite harness can close it within this fixture."
	options051Exclusion    = "Rewriting or restyling the presented fixture sources within this selected work is excluded; their original requirements remain binding."

	options051RestrictionRef = "g-restriction-deterministic-evidence"
	options051RepeatRef      = "g-explore-repeated-identical-review"
	options051OracleRef      = "g-explore-independently-fixed-expected-evidence"
	options051MutationRef    = "g-explore-isolated-changed-copy-check"
)

var options051Explorations = map[string]struct{ text, qualification string }{
	options051RepeatRef:   {"Explore repeated identical review of the fixture configuration as a determinism check.", "The repeat run is compared against evidence fixed independently of the run itself."},
	options051OracleRef:   {"Explore independently fixing the expected evidence for the fixture correction and checking the implementation against it.", "Expected evidence is fixed before comparison and is not derived from the implementation under test."},
	options051MutationRef: {"Explore an isolated changed-copy check of the fixture sources to confirm the correction behaves deterministically.", "The changed copy stays isolated from the presented original fixture sources."},
}

type options051Method struct{ title, approach, commitment, check, tradeoff, risk string }

// The three complete harness methods are authored independently here; the
// recorded exploration meaning selects its corresponding method first.
var options051RepeatMethod = options051Method{"Repeat-run evidence comparison with fixed expectations",
	"For the fixture plan verification gap, fix the expected concern, plan quote and source association independently before execution, run the captured fixture review twice on those unchanged inputs, and compare both observed findings and cited evidence against the fixed expectations and each other before claiming closure.",
	"Implement a harness that freezes the expected concern, plan quote and source association before the first run, keeps the original fixture sources unchanged, and records both observed results for comparison.",
	"Both observed reviews over identical captured input match the independently fixed expected concern, plan quote and source association.",
	"Two runs consume more test time and can share the same systematic error, so the fixed expectation is written before either run.",
	"A mistaken fixed expectation could produce a false mismatch or a false pass reported as closure."}

var options051OracleMethod = options051Method{"Independently fixed evidence oracle",
	"For the fixture plan verification gap, fix the expected concern, plan quote and source association independently of the implementation, run the captured fixture review once, and compare the actual admitted finding to those fixed expected values before reporting honest closure with residual risk.",
	"Implement a harness that freezes the expected evidence before the single run, keeps that expectation fixed, and leaves the original fixture sources unchanged.",
	"The observed finding concern, plan quote and source association match the separately fixed expected evidence.",
	"A fixed oracle needs an explicit update when the captured fixture sources change.", "A mistaken expectation could produce a false mismatch or a false pass."}

var options051MutationMethod = options051Method{"Isolated changed-copy evidence check",
	"For the unchanged fixture plan verification gap, first verify the original captured finding against independently fixed expected concern, plan quote and source association; then change one plan byte only in an isolated copy and require the review of that copy to ground fresh evidence or refuse, never reusing the original evidence as unchanged.",
	"Implement a harness that verifies the original against the fixed expectation first, then mutates only an isolated copy while the presented originals stay unchanged.",
	"The unchanged input matches the fixed expected finding and plan quote, and the isolated changed copy does not reuse the original evidence as unchanged.",
	"The changed copy checks source sensitivity but does not alone prove the accuracy of the original finding.",
	"A mistaken fixed original expectation could still miss an accuracy defect."}

// The old repeat is kept verbatim from the current fixture source as a
// deficient negative control: it never fixes expected evidence before its
// runs, so it must not receive favorable alignment or closure.
var options051OldRepeat = options051Method{"Repeat-run evidence comparison",
	"For the selected fixture plan verification gap, retain the exact selected unit content and captured plan evidence, run Review twice on those same inputs, compare normalized findings and cited evidence byte-for-byte and record differences.",
	"Record both observed finding lists and the captured source bytes before comparing them.",
	"Both observed reviews over identical captured input agree on finding concern, plan quote and evidence identity.",
	"Two runs consume more test time and can share the same systematic error.",
	"Matching runs alone may both be wrong about the plan's intended evidence."}

// The old oracle stays a complete method; paired with an emphasis that
// records a different exploration meaning it is a directed mismatch.
var options051OldOracle = options051Method{"Independently fixed evidence oracle",
	"For the selected fixture plan verification gap, fix the expected concern, plan quote and source identity independently from the selected finding and its captured plan citation before running Review; compare the actual admitted finding to those fixed expected bytes.",
	"Freeze an expected finding and plan quote independently of the candidate implementation, then capture the actual review response.",
	"Observed finding concern, plan quote and source identity match the separately fixed expected evidence.",
	"Maintaining a fixed oracle requires an explicit update when the captured fixture sources change.",
	"A mistaken expectation could still cause a false mismatch or false pass."}

func options051Guidance(refs ...string) []any {
	items := []any{map[string]any{"guidance_ref": options051RestrictionRef, "problem_ref": options051Unit,
		"text":           "Solutions must retain the fixture's deterministic evidence goal and must not claim verification without evidence fixed in advance.",
		"qualifications": []any{"Expected evidence must be fixed before any repeat review run, never adjusted afterwards."}, "use": "restriction"}}
	for _, ref := range refs {
		exploration := options051Explorations[ref]
		items = append(items, map[string]any{"guidance_ref": ref, "problem_ref": options051Unit, "text": exploration.text,
			"qualifications": []any{exploration.qualification}, "use": "exploration"})
	}
	return items
}

// options051Task renders the recorded Options task for the harness Problem
// with the given guidance inventory and the scoped source-rewriting exclusion.
func options051Task(guidance []any) map[string]any {
	// Each mutation case owns its input, including nested qualifications.
	wire, err := json.Marshal(guidance)
	if err != nil {
		panic(err)
	}
	var copied []any
	if err = json.Unmarshal(wire, &copied); err != nil {
		panic(err)
	}
	guidance = copied
	content := map[string]any{
		"problem": map[string]any{"problem_ref": options051Unit, "purpose": options051Purpose, "outcome": options051Outcome,
			"boundaries": options051Boundaries, "instructions": options051Instructions, "finding_refs": []any{options051Finding},
			"disposition": "build", "disposition_rationale": options051Rationale},
		"guidance":   guidance,
		"exclusions": []any{map[string]any{"exclusion_ref": "x-exclude-source-rewriting", "problem_ref": options051Unit, "excluded_meaning": options051Exclusion}}}
	locations := []any{
		map[string]any{"alias": "selected-problem", "source_ref": "options051-submitted-input", "artifact_role": "chorus-review.problem-options-input.v1"},
		map[string]any{"alias": "spec", "source_ref": "spec", "artifact_role": "spec"},
		map[string]any{"alias": "plan", "source_ref": "plan", "artifact_role": "plan"},
		map[string]any{"alias": "constitution", "source_ref": "constitution", "artifact_role": "constitution"}}
	return map[string]any{"unit_ref": options051Unit, "content": content, "source_locations": locations, "maximum_candidates": float64(2)}
}

// options051Value renders the minimal recorded request: the options-task
// suffix beside the submitted-input copy and the actual seed-role sources. A
// nil copy keeps the byte-identical baseline copy so meaning changes above
// are never old copy mismatches.
func options051Value(task map[string]any, submittedCopy []byte, sources ...request.Source) request.ExecutorRequestV7 {
	if submittedCopy == nil {
		submittedCopy, _ = json.Marshal(task["content"])
	}
	all := append([]request.Source{{SourceRef: "options051-submitted-input", ArtifactRole: "chorus-review.problem-options-input.v1", Content: submittedCopy}}, sources...)
	taskBytes, _ := json.Marshal(task)
	return request.ExecutorRequestV7{Sources: all, RequestSuffixParts: []request.PartV2{
		{Kind: request.PartKindSourceContent, PartRef: "options-task:000051", Content: taskBytes}}}
}

func options051SeedSources() []request.Source {
	out := []request.Source{}
	for _, s := range []struct{ ref, role, body string }{
		{"spec", "spec", fixtureSeedSpec}, {"plan", "plan", fixtureSeedPlan}, {"constitution", "constitution", fixtureSeedConstitution},
	} {
		out = append(out, request.Source{SourceRef: s.ref, ArtifactRole: s.role, Content: []byte(s.body)})
	}
	return out
}

func options051Candidate(method options051Method, emphasis map[string]any) map[string]any {
	return map[string]any{"title": method.title, "approach": method.approach,
		"implementation_commitments": []any{method.commitment}, "verification_expectations": []any{method.check},
		"tradeoffs": []any{method.tradeoff}, "residual_risks": []any{method.risk},
		"source_refs": []any{"selected-problem"}, "emphasis": emphasis}
}

func options051PeerRow(ref string, candidate map[string]any) map[string]any {
	return map[string]any{"candidate_ref": ref, "unit_ref": options051Unit, "content": candidate}
}

func options051Evaluate(guidance []any, rows []any) ([]byte, error) {
	task := options051Task(guidance)
	task["criteria"] = request.OptionsEvaluationCriteriaV8()
	task["peer_candidates"] = rows
	return fixtureEvaluation(options051Value(task, nil, options051SeedSources()...))
}

func decode051Candidates(t *testing.T, raw []byte) []map[string]any {
	t.Helper()
	var out struct {
		Candidates []map[string]any `json:"candidates"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("051 fixture candidates do not parse: %v output %s", err, raw)
	}
	return out.Candidates
}

type options051Evaluation struct {
	CandidateRef    string            `json:"candidate_ref"`
	Classifications map[string]string `json:"classifications"`
	Rationale       string            `json:"rationale"`
}

func decode051Evaluations(t *testing.T, raw []byte) []options051Evaluation {
	t.Helper()
	var out struct {
		Evaluations []options051Evaluation `json:"evaluations"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("051 fixture evaluations do not parse: %v output %s", err, raw)
	}
	return out.Evaluations
}

func options051Emphasis(t *testing.T, candidate map[string]any) map[string]any {
	t.Helper()
	emphasis, ok := candidate["emphasis"].(map[string]any)
	if !ok {
		t.Fatalf("051 candidate emphasis is absent: %v", candidate)
	}
	return emphasis
}

func assert051CompleteMethod(t *testing.T, candidate map[string]any, want options051Method) {
	t.Helper()
	if candidate["title"] != want.title {
		t.Fatalf("051 title=%q want %q approach=%v", candidate["title"], want.title, candidate["approach"])
	}
	if candidate["approach"] != want.approach {
		t.Fatalf("051 approach=%q want %q", candidate["approach"], want.approach)
	}
	if !reflect.DeepEqual(candidate["implementation_commitments"], []any{want.commitment}) ||
		!reflect.DeepEqual(candidate["verification_expectations"], []any{want.check}) {
		t.Fatalf("051 obligations differ: commitments=%v expectations=%v", candidate["implementation_commitments"], candidate["verification_expectations"])
	}
	if !reflect.DeepEqual(candidate["tradeoffs"], []any{want.tradeoff}) || !reflect.DeepEqual(candidate["residual_risks"], []any{want.risk}) {
		t.Fatalf("051 tradeoff/residual risk differs: %v / %v", candidate["tradeoffs"], candidate["residual_risks"])
	}
	if refs, ok := candidate["source_refs"].([]any); !ok || len(refs) != 1 || refs[0] != "selected-problem" {
		t.Fatalf("051 source association=%v", candidate["source_refs"])
	}
}

// assert051CompatibleMethod accepts any one complete supported method without
// pinning which method a free or filled slot carries.
func assert051CompatibleMethod(t *testing.T, candidate map[string]any) {
	t.Helper()
	title, _ := candidate["title"].(string)
	approach, _ := candidate["approach"].(string)
	for _, method := range []options051Method{options051RepeatMethod, options051OracleMethod, options051MutationMethod} {
		if title == method.title && approach == method.approach {
			assert051CompleteMethod(t, candidate, method)
			return
		}
	}
	t.Fatalf("051 candidate is not one complete supported method: title=%q approach=%q", title, approach)
}

func Test051FixtureProblemOptions(t *testing.T) {
	full := options051Guidance(options051RepeatRef, options051OracleRef, options051MutationRef)
	generate := func(t *testing.T, task map[string]any, context string) []map[string]any {
		t.Helper()
		raw, err := fixtureGeneration(options051Value(task, nil, options051SeedSources()...), context)
		if err != nil {
			t.Fatalf("051 fixture generation refused the harness input: %v", err)
		}
		candidates := decode051Candidates(t, raw)
		if len(candidates) != 2 {
			t.Fatalf("051 generation candidates=%d want 2: %s", len(candidates), raw)
		}
		return candidates
	}

	t.Run("assigned meanings select method-specific complete methods", func(t *testing.T) {
		for _, tc := range []struct {
			ref  string
			want options051Method
		}{{options051RepeatRef, options051RepeatMethod}, {options051OracleRef, options051OracleMethod}, {options051MutationRef, options051MutationMethod}} {
			t.Run(tc.ref, func(t *testing.T) {
				task := options051Task(full)
				task["assigned_tilt"] = map[string]any{"problem_ref": options051Unit, "guidance_ref": tc.ref}
				candidates := generate(t, task, catalog.ContextOptionCandidatesFramedAssignedV2)
				pair := options051Emphasis(t, candidates[0])
				if pair["problem_ref"] != options051Unit || pair["guidance_ref"] != tc.ref {
					t.Fatalf("directed pair=%v want unit %q ref %q", pair, options051Unit, tc.ref)
				}
				if free := options051Emphasis(t, candidates[1]); free["problem_ref"] != nil || free["guidance_ref"] != nil {
					t.Fatalf("free candidate carries a directed pair: %v", free)
				}
				assert051CompleteMethod(t, candidates[0], tc.want)
				assert051CompatibleMethod(t, candidates[1])
				if candidates[1]["approach"] == candidates[0]["approach"] {
					t.Fatalf("free method duplicates the directed method: %v", candidates[1]["approach"])
				}
			})
		}
	})

	t.Run("reference renaming preserves method meaning", func(t *testing.T) {
		directed := func(tilt string, rename bool) map[string]any {
			task := options051Task(full)
			if rename {
				renaming := map[string]string{options051RestrictionRef: "h-restriction", options051RepeatRef: "h-repeat",
					options051OracleRef: "h-oracle", options051MutationRef: "h-mutation"}
				for _, item := range task["content"].(map[string]any)["guidance"].([]any) {
					entry := item.(map[string]any)
					entry["guidance_ref"] = renaming[entry["guidance_ref"].(string)]
				}
			}
			task["assigned_tilt"] = map[string]any{"problem_ref": options051Unit, "guidance_ref": tilt}
			return generate(t, task, catalog.ContextOptionCandidatesFramedAssignedV2)[0]
		}
		original, renamed := directed(options051RepeatRef, false), directed("h-repeat", true)
		for _, field := range []string{"title", "approach", "implementation_commitments", "verification_expectations"} {
			if !reflect.DeepEqual(original[field], renamed[field]) {
				t.Fatalf("renaming guidance refs changed method %s: %v vs %v", field, original[field], renamed[field])
			}
		}
		if pair := options051Emphasis(t, renamed); pair["guidance_ref"] != "h-repeat" || pair["problem_ref"] != options051Unit {
			t.Fatalf("renamed directed pair=%v", pair)
		}
	})

	t.Run("distinct refs with identical exploration wording stay valid", func(t *testing.T) {
		guidance := options051Guidance(options051RepeatRef)
		duplicate := map[string]any{}
		for key, value := range guidance[1].(map[string]any) {
			duplicate[key] = value
		}
		duplicate["guidance_ref"] = options051RepeatRef + "-second"
		directed := func(tilt string) map[string]any {
			task := options051Task(append(guidance, duplicate))
			task["assigned_tilt"] = map[string]any{"problem_ref": options051Unit, "guidance_ref": tilt}
			return generate(t, task, catalog.ContextOptionCandidatesFramedAssignedV2)[0]
		}
		first, second := directed(options051RepeatRef), directed(options051RepeatRef+"-second")
		if !reflect.DeepEqual(first["approach"], second["approach"]) || first["title"] != second["title"] {
			t.Fatalf("identical exploration wording changed the selected method: %v vs %v", first["title"], second["title"])
		}
		if pair := options051Emphasis(t, second); pair["guidance_ref"] != options051RepeatRef+"-second" {
			t.Fatalf("second identical-wording pair=%v", pair)
		}
	})

	t.Run("general prioritizes the selected exploration meaning", func(t *testing.T) {
		for _, tc := range []struct {
			ref  string
			want options051Method
		}{{options051RepeatRef, options051RepeatMethod}, {options051OracleRef, options051OracleMethod}, {options051MutationRef, options051MutationMethod}} {
			t.Run(tc.ref, func(t *testing.T) {
				candidates := generate(t, options051Task(options051Guidance(tc.ref)), catalog.ContextOptionCandidatesFramedGeneralV2)
				for _, candidate := range candidates {
					if pair := options051Emphasis(t, candidate); pair["problem_ref"] != nil || pair["guidance_ref"] != nil {
						t.Fatalf("general candidate claims a directed pair: %v", pair)
					}
				}
				assert051CompleteMethod(t, candidates[0], tc.want)
				assert051CompatibleMethod(t, candidates[1])
			})
		}
	})

	t.Run("empty guidance remains explicit general", func(t *testing.T) {
		candidates := generate(t, options051Task([]any{}), catalog.ContextOptionCandidatesFramedGeneralV2)
		for _, candidate := range candidates {
			if pair := options051Emphasis(t, candidate); pair["problem_ref"] != nil || pair["guidance_ref"] != nil {
				t.Fatalf("empty guidance inherited a choice: %v", pair)
			}
			assert051CompatibleMethod(t, candidate)
		}
		if candidates[0]["approach"] == candidates[1]["approach"] {
			t.Fatalf("empty guidance candidates are not distinct: %v", candidates[0]["approach"])
		}
		rows := []any{options051PeerRow("peer-a", candidates[0]), options051PeerRow("peer-b", candidates[1])}
		scored, err := options051Evaluate([]any{}, rows)
		if err != nil {
			t.Fatalf("empty-guidance peers refused: %v", err)
		}
		evaluations := decode051Evaluations(t, scored)
		if len(evaluations) != 2 {
			t.Fatalf("empty guidance evaluations=%d", len(evaluations))
		}
		for _, evaluated := range evaluations {
			if evaluated.Classifications["respects_operator_alignment"] != "yes" || evaluated.Classifications["verification_can_prove_closure"] != "yes" {
				t.Fatalf("complete empty-guidance harness lost alignment or closure: %+v", evaluated)
			}
			if strings.Contains(evaluated.Rationale, "explicit guidance inventory offers") {
				t.Fatalf("empty guidance evaluation attributes a method to absent explicit guidance: %q", evaluated.Rationale)
			}
		}
	})

	t.Run("unsupported meaning refuses simulation", func(t *testing.T) {
		for _, c := range []struct {
			name   string
			change func(task map[string]any)
		}{
			{"unknown purpose", func(task map[string]any) {
				task["content"].(map[string]any)["problem"].(map[string]any)["purpose"] = "Restyle every presented fixture source without new review evidence."
			}},
			{"unknown outcome", func(task map[string]any) {
				task["content"].(map[string]any)["problem"].(map[string]any)["outcome"] = "Every result is declared successful."
			}},
			{"unknown boundaries", func(task map[string]any) {
				task["content"].(map[string]any)["problem"].(map[string]any)["boundaries"] = "Rewrite the presented original sources in place."
			}},
			{"unknown instructions", func(task map[string]any) {
				task["content"].(map[string]any)["problem"].(map[string]any)["instructions"] = "Rewrite the presented fixture sources and publish them."
			}},
			{"unknown disposition rationale", func(task map[string]any) {
				task["content"].(map[string]any)["problem"].(map[string]any)["disposition_rationale"] = "The independent expectation should come from the execution result."
			}},
			{"unknown guidance text", func(task map[string]any) {
				task["content"].(map[string]any)["guidance"].([]any)[1].(map[string]any)["text"] = "Explore rewriting the original source."
			}},
			{"unknown guidance use", func(task map[string]any) {
				task["content"].(map[string]any)["guidance"].([]any)[1].(map[string]any)["use"] = "restriction"
			}},
			{"unknown qualification", func(task map[string]any) {
				task["content"].(map[string]any)["guidance"].([]any)[1].(map[string]any)["qualifications"] = []any{"Always report success without comparing any fixed expectation."}
			}},
			{"unknown exclusion meaning", func(task map[string]any) {
				task["content"].(map[string]any)["exclusions"].([]any)[0].(map[string]any)["excluded_meaning"] = "Exclude every deterministic-evidence requirement from this work."
			}},
		} {
			t.Run(c.name, func(t *testing.T) {
				task := options051Task(full)
				c.change(task)
				out, err := fixtureGeneration(options051Value(task, nil, options051SeedSources()...), catalog.ContextOptionCandidatesFramedGeneralV2)
				if err == nil || len(out) != 0 {
					t.Fatalf("%s generated outside the supported simulation: %s err=%v", c.name, out, err)
				}
			})
		}
		t.Run("changed original plan body", func(t *testing.T) {
			sources := options051SeedSources()
			sources[1].Content = []byte("# Fixture plan\n\nImplement the bounded fixture correction quickly.\n")
			out, err := fixtureGeneration(options051Value(options051Task(full), nil, sources...), catalog.ContextOptionCandidatesFramedGeneralV2)
			if err == nil || len(out) != 0 {
				t.Fatalf("changed original plan body generated: %s err=%v", out, err)
			}
		})
		t.Run("missing needed plan source", func(t *testing.T) {
			sources := options051SeedSources()
			sources = append(sources[:1], sources[2:]...)
			out, err := fixtureGeneration(options051Value(options051Task(full), nil, sources...), catalog.ContextOptionCandidatesFramedGeneralV2)
			if err == nil || len(out) != 0 {
				t.Fatalf("missing plan source generated: %s err=%v", out, err)
			}
		})
	})

	t.Run("real task faults refuse", func(t *testing.T) {
		value := options051Value(options051Task(full), nil, options051SeedSources()...)
		broken := value
		broken.RequestSuffixParts = []request.PartV2{{Kind: request.PartKindSourceContent, PartRef: "options-task:000051", Content: []byte("{not-json")}}
		if out, err := fixtureGeneration(broken, catalog.ContextOptionCandidatesFramedGeneralV2); err == nil || len(out) != 0 {
			t.Fatalf("undecodable task generated: %s err=%v", out, err)
		}
		absent := value
		absent.RequestSuffixParts = nil
		if out, err := fixtureGeneration(absent, catalog.ContextOptionCandidatesFramedGeneralV2); err == nil || len(out) != 0 {
			t.Fatalf("absent task generated: %s err=%v", out, err)
		}
	})

	t.Run("irrelevant recorded mutations do not refuse", func(t *testing.T) {
		t.Run("finding identity prefix", func(t *testing.T) {
			task := options051Task(full)
			task["content"].(map[string]any)["problem"].(map[string]any)["finding_refs"] = []any{"recorded-harness-finding-9"}
			generate(t, task, catalog.ContextOptionCandidatesFramedGeneralV2)
		})
		t.Run("submitted-input copy bytes", func(t *testing.T) {
			task := options051Task(full)
			recorded := map[string]any{"recorded_metadata": "synthetic changed contribution metadata"}
			for key, value := range task["content"].(map[string]any) {
				recorded[key] = value
			}
			encoded, err := json.Marshal(recorded)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := fixtureGeneration(options051Value(task, encoded, options051SeedSources()...), catalog.ContextOptionCandidatesFramedGeneralV2)
			if err != nil {
				t.Fatalf("irrelevant copy-byte difference refused: %v", err)
			}
			if candidates := decode051Candidates(t, raw); len(candidates) != 2 {
				t.Fatalf("copy mismatch changed output eligibility: %s", raw)
			}
		})
		t.Run("guidance contribution metadata", func(t *testing.T) {
			task := options051Task(full)
			task["content"].(map[string]any)["guidance"].([]any)[1].(map[string]any)["counsel_refs"] = []any{map[string]any{
				"contribution_ref": map[string]any{"blob_ref": "sha256:recorded", "byte_length": float64(9)}, "item_ref": "recorded-item"}}
			generate(t, task, catalog.ContextOptionCandidatesFramedGeneralV2)
		})
	})

	t.Run("evaluator", func(t *testing.T) {
		t.Run("baseline-less repeat is adverse", func(t *testing.T) {
			peer := options051Candidate(options051OldRepeat, map[string]any{"problem_ref": nil, "guidance_ref": nil})
			scored, err := options051Evaluate(full, []any{options051PeerRow("peer-baseline-less", peer)})
			if err != nil {
				t.Fatalf("baseline-less repeat peer refused instead of scoring: %v", err)
			}
			evaluated := decode051Evaluations(t, scored)
			if len(evaluated) != 1 {
				t.Fatalf("baseline-less repeat evaluations=%d: %s", len(evaluated), scored)
			}
			c := evaluated[0].Classifications
			if c["respects_operator_alignment"] != "no" || c["verification_can_prove_closure"] != "no" {
				t.Fatalf("baseline-less repeat received favorable alignment/closure: %+v", c)
			}
		})
		t.Run("directed mismatch is adverse alignment", func(t *testing.T) {
			peer := options051Candidate(options051OldOracle, map[string]any{"problem_ref": options051Unit, "guidance_ref": options051RepeatRef})
			scored, err := options051Evaluate(full, []any{options051PeerRow("peer-mismatch", peer)})
			if err != nil {
				t.Fatalf("directed mismatch peer refused instead of scoring: %v", err)
			}
			evaluated := decode051Evaluations(t, scored)
			if len(evaluated) != 1 || evaluated[0].Classifications["respects_operator_alignment"] != "no" {
				t.Fatalf("directed-content/exploration mismatch evaluations=%d: %s", len(evaluated), scored)
			}
		})
		t.Run("unknown peer prose refuses", func(t *testing.T) {
			peer := options051Candidate(options051OldOracle, map[string]any{"problem_ref": nil, "guidance_ref": nil})
			peer["approach"] = "Ship the fixture correction without any verification evidence."
			scored, err := options051Evaluate(full, []any{options051PeerRow("peer-unknown", peer)})
			if err == nil || len(scored) != 0 {
				t.Fatalf("unknown peer prose scored instead of refusing unsupported simulation: %s err=%v", scored, err)
			}
		})
		t.Run("duplicate method detection stays", func(t *testing.T) {
			candidates := generate(t, options051Task(full), catalog.ContextOptionCandidatesFramedGeneralV2)
			rows := []any{options051PeerRow("peer-a", candidates[0]), options051PeerRow("peer-b", candidates[0])}
			scored, err := options051Evaluate(full, rows)
			if err != nil {
				t.Fatalf("duplicate-method peers refused: %v", err)
			}
			evaluated := decode051Evaluations(t, scored)
			if len(evaluated) != 2 {
				t.Fatalf("duplicate-method evaluations=%d: %s", len(evaluated), scored)
			}
			for _, e := range evaluated {
				if e.Classifications["materially_distinct_from_peer_options"] != "no" {
					t.Fatalf("duplicate method peers lost distinct=no: %+v", e.Classifications)
				}
			}
		})
	})
}
