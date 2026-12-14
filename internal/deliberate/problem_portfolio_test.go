package deliberate

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
	productschema "github.com/wikey/chorus-review/schemas"
)

// t051Problem returns one complete operator Problem covering the findings.
func t051Problem(ref string, findings ...string) ProblemV1 {
	return ProblemV1{
		ProblemRef:           ref,
		Purpose:              "Resolve the selected concern",
		Outcome:              "The concern is resolved",
		Boundaries:           "Stay within the selected findings",
		FindingRefs:          append([]string{}, findings...),
		Disposition:          "build",
		DispositionRationale: "Operator selected this work",
	}
}

func t051Ref(t *testing.T, value any) store.ContentRef {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(data)
	return store.ContentRef{BlobRef: fmt.Sprintf("sha256:%x", digest), ByteLength: int64(len(data))}
}

func t051ProblemRef(t *testing.T, ref store.ContentRef) *store.ContentRef {
	t.Helper()
	return &ref
}

func t051String(value string) *string { return &value }

func t051PortfolioResponse(t *testing.T, action string, input ProblemPortfolioMaterializationInput) ProblemPortfolioResponseV1 {
	t.Helper()
	return ProblemPortfolioResponseV1{
		ResponseSchema:                       "chorus-review.problem-portfolio-response.v1",
		FactsRef:                             t051Ref(t, "problem-portfolio-facts"),
		Action:                               action,
		ProblemPortfolioMaterializationInput: input,
	}
}

func t051DecodeProblemPortfolioSchema(t *testing.T) []byte {
	t.Helper()
	shape, err := productschema.Read("problem-portfolio-response-v1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	return shape
}

func t051DecodeProblemPortfolio(t *testing.T, response ProblemPortfolioResponseV1) (ProblemPortfolioResponseV1, error) {
	t.Helper()
	data, err := json.Marshal(response)
	if err != nil {
		t.Fatal(err)
	}
	return DecodeProblemPortfolio(data, t051DecodeProblemPortfolioSchema(t))
}

// t051AdmitProblemPortfolio walks the real first ingress: the external response
// is decoded once, then the materializer binds the submitted operation.
func t051AdmitProblemPortfolio(t *testing.T, action string, input ProblemPortfolioMaterializationInput, sources []ProblemPortfolioSource, findings []string) (ProblemPortfolioV1, error) {
	t.Helper()
	decoded, err := t051DecodeProblemPortfolio(t, t051PortfolioResponse(t, action, input))
	if err != nil {
		return ProblemPortfolioV1{}, err
	}
	return MaterializeProblemPortfolio(decoded.ProblemPortfolioMaterializationInput, sources, findings)
}

// t051AdmitProblemPortfolioWithCandidates walks the same real ingress with
// both partial candidate and complete admitted source inventories supplied.
func t051AdmitProblemPortfolioWithCandidates(t *testing.T, action string, input ProblemPortfolioMaterializationInput, candidates []ProblemCandidateSource, sources []ProblemPortfolioSource, findings []string) (ProblemPortfolioV1, error) {
	t.Helper()
	decoded, err := t051DecodeProblemPortfolio(t, t051PortfolioResponse(t, action, input))
	if err != nil {
		return ProblemPortfolioV1{}, err
	}
	return MaterializeProblemPortfolioWithCandidates(decoded.ProblemPortfolioMaterializationInput, candidates, sources, findings)
}

// t051CandidateProblem returns one partial candidate Problem with all
// required prose present except the disposition rationale old Counsel never
// supplies. Tests remove individual pointers to witness explicit absence.
func t051CandidateProblem(ref string, findings ...string) ProblemCandidate {
	return ProblemCandidate{
		ProblemRef:  ref,
		Purpose:     t051String("Legacy concern " + ref),
		Outcome:     t051String("Legacy objective " + ref),
		Boundaries:  t051String("Legacy scope " + ref),
		FindingRefs: append([]string{}, findings...),
		Disposition: "build",
	}
}

// Test051ProblemAuthoring covers the package portion of the new first-boundary
// Problem authoring operations through the real decode-and-materialize ingress:
// base refinement, complete authoring, region replacement, final order, stop
// decoding, nonempty membership and the retained complete finding partition.
// Native acceptance is owed separately.
func Test051ProblemAuthoring(t *testing.T) {
	findings := []string{"f1", "f2"}

	t.Run("admitted finding inventory and inherited disposition are projected", func(t *testing.T) {
		base := ProblemPortfolioV1{Strategy: "Captured strategy", ProblemCountRationale: "One Problem", Problems: []ProblemV1{t051Problem("p1", "f1")}}
		// These sentinel values make a repeated schema/inventory check observable.
		// A new external response still has to use the advertised disposition.
		base.Problems[0].Disposition = "captured-disposition-sentinel"
		ref := t051Ref(t, base)
		response, err := t051DecodeProblemPortfolio(t, t051PortfolioResponse(t, "authorize_base_refinement", ProblemPortfolioMaterializationInput{BaseRef: &ref}))
		if err != nil {
			t.Fatal(err)
		}
		result, err := MaterializeProblemPortfolio(response.ProblemPortfolioMaterializationInput, []ProblemPortfolioSource{{Ref: ref, Portfolio: base}}, []string{"f1", "f1"})
		if err != nil || !reflect.DeepEqual(result, base) {
			t.Fatalf("admitted inputs were rechecked or rewritten: %v, %#v", err, result)
		}
		_, err = t051DecodeProblemPortfolio(t, t051PortfolioResponse(t, "authorize_complete_portfolio", ProblemPortfolioMaterializationInput{Portfolio: &base}))
		if err == nil {
			t.Fatal("new external invalid disposition passed schema admission")
		}
	})

	t.Run("complete authoring retains full work", func(t *testing.T) {
		deferred := t051Problem("p2", "f2")
		deferred.Disposition = "defer"
		deferred.DispositionRationale = "Deferred by the operator"
		portfolio := ProblemPortfolioV1{Strategy: "Two independent boundaries", ProblemCountRationale: "One Problem per selected finding", Problems: []ProblemV1{t051Problem("p1", "f1"), deferred}}
		result, err := t051AdmitProblemPortfolio(t, "authorize_complete_portfolio", ProblemPortfolioMaterializationInput{Portfolio: &portfolio}, nil, findings)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(result, portfolio) {
			t.Fatal("complete authoring lost full work")
		}
		result.Problems[0].Purpose = "mutated after return"
		if portfolio.Problems[0].Purpose == "mutated after return" {
			t.Fatal("materialized portfolio shares nested memory with the submitted value")
		}
	})

	t.Run("complete work excludes patch operations", func(t *testing.T) {
		portfolio := ProblemPortfolioV1{Strategy: "One boundary", ProblemCountRationale: "Single Problem", Problems: []ProblemV1{t051Problem("p1", "f1", "f2")}}
		input := ProblemPortfolioMaterializationInput{Portfolio: &portfolio, FinalOrder: []string{"p1"}}
		if _, err := MaterializeProblemPortfolio(input, nil, findings); err == nil {
			t.Fatal("complete portfolio with final order was materialized")
		}
		if _, err := t051DecodeProblemPortfolio(t, t051PortfolioResponse(t, "authorize_complete_portfolio", input)); err == nil {
			t.Fatal("complete portfolio carrying patch operations was decoded")
		}
	})

	t.Run("base refinement applies field, problem and region changes in order", func(t *testing.T) {
		base := ProblemPortfolioV1{Strategy: "Base strategy", ProblemCountRationale: "Two Problems", Problems: []ProblemV1{t051Problem("p1", "f1"), t051Problem("p2", "f2")}}
		base.Problems[1].Disposition = "reject"
		base.Problems[1].DispositionRationale = "Rejected by the operator"
		baseRef := t051Ref(t, base)
		sources := []ProblemPortfolioSource{{Ref: baseRef, Portfolio: base}}
		replacement := t051Problem("p1-regional", "f1")
		replacement.Purpose = "Refined regional purpose"
		input := ProblemPortfolioMaterializationInput{
			BaseRef:        t051ProblemRef(t, baseRef),
			PortfolioPatch: &ProblemFieldPatch{Strategy: t051String("Refined strategy")},
			ProblemPatches: []ProblemPatch{{ProblemRef: "p2", Disposition: t051String("defer"), DispositionRationale: t051String("Deferred for now")}},
			Replacements:   []ProblemRegionReplacement{{BaseProblemRefs: []string{"p1"}, Problems: []ProblemReplacement{{Problem: &replacement}}}},
			FinalOrder:     []string{"p2", "p1-regional"},
		}
		result, err := t051AdmitProblemPortfolio(t, "authorize_base_refinement", input, sources, findings)
		if err != nil {
			t.Fatal(err)
		}
		if result.Strategy != "Refined strategy" || len(result.Problems) != 2 {
			t.Fatalf("refinement lost portfolio fields: %+v", result)
		}
		if result.Problems[0].ProblemRef != "p2" || result.Problems[0].Disposition != "defer" {
			t.Fatalf("final order or problem patch was not applied: %+v", result.Problems[0])
		}
		if result.Problems[1].ProblemRef != "p1-regional" || result.Problems[1].Purpose != "Refined regional purpose" {
			t.Fatalf("region replacement was not applied: %+v", result.Problems[1])
		}
		if base.Problems[0].Purpose == "Refined regional purpose" || base.Problems[1].Disposition == "defer" {
			t.Fatal("refinement mutated its admitted source")
		}
	})

	t.Run("region copies exact source problems", func(t *testing.T) {
		base := ProblemPortfolioV1{Strategy: "Base strategy", ProblemCountRationale: "One Problem", Problems: []ProblemV1{t051Problem("p1", "f1")}}
		baseRef := t051Ref(t, base)
		copied := ProblemPortfolioV1{Strategy: "Other strategy", ProblemCountRationale: "One Problem", Problems: []ProblemV1{t051Problem("c1", "f1")}}
		copied.Problems[0].Purpose = "Copied purpose"
		copiedRef := t051Ref(t, copied)
		sources := []ProblemPortfolioSource{{Ref: baseRef, Portfolio: base}, {Ref: copiedRef, Portfolio: copied}}
		input := ProblemPortfolioMaterializationInput{
			BaseRef:      t051ProblemRef(t, baseRef),
			Replacements: []ProblemRegionReplacement{{BaseProblemRefs: []string{"p1"}, Problems: []ProblemReplacement{{CopyFrom: &ProblemSourceRef{PortfolioRef: copiedRef, ProblemRef: "c1"}}}}},
		}
		result, err := t051AdmitProblemPortfolio(t, "authorize_base_refinement", input, sources, []string{"f1"})
		if err != nil {
			t.Fatal(err)
		}
		if len(result.Problems) != 1 || result.Problems[0].Purpose != "Copied purpose" || copied.Problems[0].Purpose != "Copied purpose" {
			t.Fatal("region copy did not clone its exact source")
		}
	})

	t.Run("regions conserve membership and identity changes", func(t *testing.T) {
		base := ProblemPortfolioV1{Strategy: "Base strategy", ProblemCountRationale: "Two Problems", Problems: []ProblemV1{t051Problem("p1", "f1"), t051Problem("p2", "f2")}}
		baseRef := t051Ref(t, base)
		sources := []ProblemPortfolioSource{{Ref: baseRef, Portfolio: base}}
		region := func(problem *ProblemV1) ProblemPortfolioMaterializationInput {
			return ProblemPortfolioMaterializationInput{BaseRef: t051ProblemRef(t, baseRef), Replacements: []ProblemRegionReplacement{{BaseProblemRefs: []string{"p1", "p2"}, Problems: []ProblemReplacement{{Problem: problem}}}}}
		}
		merged := t051Problem("p-merged", "f1", "f2")
		if _, err := t051AdmitProblemPortfolio(t, "authorize_base_refinement", region(&merged), sources, findings); err != nil {
			t.Fatalf("identity and membership change through a region refused: %v", err)
		}
		dropped := t051Problem("p-dropped", "f1")
		if _, err := t051AdmitProblemPortfolio(t, "authorize_base_refinement", region(&dropped), sources, findings); err == nil {
			t.Fatal("region that dropped a finding was admitted")
		}
		foreign := t051Problem("p-foreign", "f1", "f3")
		if _, err := t051AdmitProblemPortfolio(t, "authorize_base_refinement", region(&foreign), sources, findings); err == nil {
			t.Fatal("region importing a foreign finding was admitted")
		}
		overlap := ProblemPortfolioMaterializationInput{BaseRef: t051ProblemRef(t, baseRef), Replacements: []ProblemRegionReplacement{{BaseProblemRefs: []string{"p1"}, Problems: []ProblemReplacement{{Problem: &merged}}}}}
		if _, err := t051AdmitProblemPortfolio(t, "authorize_base_refinement", overlap, sources, findings); err == nil {
			t.Fatal("overlapping regions were admitted")
		}
	})

	t.Run("problem patches refuse unknown, repeated, membership and identity edits", func(t *testing.T) {
		base := ProblemPortfolioV1{Strategy: "Base strategy", ProblemCountRationale: "Two Problems", Problems: []ProblemV1{t051Problem("p1", "f1"), t051Problem("p2", "f2")}}
		baseRef := t051Ref(t, base)
		sources := []ProblemPortfolioSource{{Ref: baseRef, Portfolio: base}}
		if _, err := t051AdmitProblemPortfolio(t, "authorize_base_refinement", ProblemPortfolioMaterializationInput{BaseRef: t051ProblemRef(t, baseRef), ProblemPatches: []ProblemPatch{{ProblemRef: "p9", Purpose: t051String("Unknown")}}}, sources, findings); err == nil {
			t.Fatal("patch on an unknown Problem was admitted")
		}
		repeated := []ProblemPatch{{ProblemRef: "p1", Purpose: t051String("First")}, {ProblemRef: "p1", Purpose: t051String("Second")}}
		if _, err := t051AdmitProblemPortfolio(t, "authorize_base_refinement", ProblemPortfolioMaterializationInput{BaseRef: t051ProblemRef(t, baseRef), ProblemPatches: repeated}, sources, findings); err == nil {
			t.Fatal("repeated patch on one Problem was admitted")
		}
		if _, err := t051AdmitProblemPortfolio(t, "authorize_base_refinement", ProblemPortfolioMaterializationInput{BaseRef: t051ProblemRef(t, baseRef), ProblemPatches: []ProblemPatch{{ProblemRef: "p1"}}}, sources, findings); err == nil {
			t.Fatal("empty problem patch was admitted")
		}
		patchWithIdentity := `{"response_schema":"chorus-review.problem-portfolio-response.v1","facts_ref":{"blob_ref":"sha256:0000000000000000000000000000000000000000000000000000000000000000","byte_length":1},"action":"authorize_base_refinement","base_ref":{"blob_ref":"sha256:1111111111111111111111111111111111111111111111111111111111111111","byte_length":1},"problem_patches":[{"problem_ref":"p1","purpose":"Renamed","problem_ref2":"renamed"}]}`
		if _, err := DecodeProblemPortfolio([]byte(patchWithIdentity), t051DecodeProblemPortfolioSchema(t)); err == nil {
			t.Fatal("ordinary patch edited problem identity")
		}
		membershipPatch := `{"response_schema":"chorus-review.problem-portfolio-response.v1","facts_ref":{"blob_ref":"sha256:0000000000000000000000000000000000000000000000000000000000000000","byte_length":1},"action":"authorize_base_refinement","base_ref":{"blob_ref":"sha256:1111111111111111111111111111111111111111111111111111111111111111","byte_length":1},"problem_patches":[{"problem_ref":"p1","finding_refs":["f2"]}]}`
		if _, err := DecodeProblemPortfolio([]byte(membershipPatch), t051DecodeProblemPortfolioSchema(t)); err == nil {
			t.Fatal("ordinary patch carried membership")
		}
	})

	t.Run("final order covers each resulting problem once", func(t *testing.T) {
		base := ProblemPortfolioV1{Strategy: "Base strategy", ProblemCountRationale: "Two Problems", Problems: []ProblemV1{t051Problem("p1", "f1"), t051Problem("p2", "f2")}}
		baseRef := t051Ref(t, base)
		sources := []ProblemPortfolioSource{{Ref: baseRef, Portfolio: base}}
		if _, err := t051AdmitProblemPortfolio(t, "authorize_base_refinement", ProblemPortfolioMaterializationInput{BaseRef: t051ProblemRef(t, baseRef), FinalOrder: []string{"p1"}}, sources, findings); err == nil {
			t.Fatal("partial final order was admitted")
		}
		if _, err := t051AdmitProblemPortfolio(t, "authorize_base_refinement", ProblemPortfolioMaterializationInput{BaseRef: t051ProblemRef(t, baseRef), FinalOrder: []string{"p1", "p1"}}, sources, findings); err == nil {
			t.Fatal("repeated final order was admitted")
		}
		if _, err := t051AdmitProblemPortfolio(t, "authorize_base_refinement", ProblemPortfolioMaterializationInput{BaseRef: t051ProblemRef(t, baseRef), FinalOrder: []string{"p1", "p9"}}, sources, findings); err == nil {
			t.Fatal("unknown final order entry was admitted")
		}
	})

	t.Run("sources are projected without re-admission", func(t *testing.T) {
		base := ProblemPortfolioV1{Strategy: "Base strategy", ProblemCountRationale: "One Problem", Problems: []ProblemV1{t051Problem("p1", "f1")}}
		baseRef := t051Ref(t, base)
		conflicting := base
		conflicting.Strategy = "Later duplicate work"
		// Sources were already admitted: identical repeats are idempotent and
		// repeated refs are projected without fresh conflict adjudication.
		sources := []ProblemPortfolioSource{{Ref: baseRef, Portfolio: base}, {Ref: baseRef, Portfolio: base}, {Ref: baseRef, Portfolio: conflicting}}
		result, err := t051AdmitProblemPortfolio(t, "authorize_base_refinement", ProblemPortfolioMaterializationInput{BaseRef: t051ProblemRef(t, baseRef), ProblemPatches: []ProblemPatch{{ProblemRef: "p1", Purpose: t051String("Patched purpose")}}}, sources, []string{"f1"})
		if err != nil {
			t.Fatalf("already-admitted source inventory was re-adjudicated: %v", err)
		}
		if result.Problems[0].Purpose != "Patched purpose" {
			t.Fatal("refinement did not bind the projected source")
		}
		if _, err = t051AdmitProblemPortfolio(t, "authorize_base_refinement", ProblemPortfolioMaterializationInput{BaseRef: t051ProblemRef(t, t051Ref(t, "unadmitted-base")), ProblemPatches: []ProblemPatch{{ProblemRef: "p1", Purpose: t051String("Patched purpose")}}}, sources, []string{"f1"}); err == nil {
			t.Fatal("unbound base reference was admitted")
		}
	})

	t.Run("inherited admitted values are not re-admitted", func(t *testing.T) {
		// This base carries an admitted field the response schema would refuse
		// for newly submitted work; refinement consumes it verbatim.
		base := ProblemPortfolioV1{Strategy: "Base strategy", ProblemCountRationale: "Two Problems", Problems: []ProblemV1{t051Problem("p1", "f1"), t051Problem("p2", "f2")}}
		base.Problems[0].Instructions = t051String("")
		baseRef := t051Ref(t, base)
		sources := []ProblemPortfolioSource{{Ref: baseRef, Portfolio: base}}
		result, err := t051AdmitProblemPortfolio(t, "authorize_base_refinement", ProblemPortfolioMaterializationInput{BaseRef: t051ProblemRef(t, baseRef), ProblemPatches: []ProblemPatch{{ProblemRef: "p2", Purpose: t051String("Patched purpose")}}}, sources, findings)
		if err != nil {
			t.Fatalf("unchanged admitted Problem was re-admitted: %v", err)
		}
		if result.Problems[0].Instructions == nil || *result.Problems[0].Instructions != "" {
			t.Fatal("inherited admitted instructions were not preserved verbatim")
		}
	})

	t.Run("authored partition stays complete and nonempty", func(t *testing.T) {
		duplicate := ProblemPortfolioV1{Strategy: "Overlapping", ProblemCountRationale: "Two Problems", Problems: []ProblemV1{t051Problem("p1", "f1"), t051Problem("p2", "f1")}}
		if _, err := t051AdmitProblemPortfolio(t, "authorize_complete_portfolio", ProblemPortfolioMaterializationInput{Portfolio: &duplicate}, nil, findings); err == nil {
			t.Fatal("repeated finding membership was admitted")
		}
		foreign := ProblemPortfolioV1{Strategy: "Foreign", ProblemCountRationale: "One Problem", Problems: []ProblemV1{t051Problem("p1", "f1", "f9")}}
		if _, err := t051AdmitProblemPortfolio(t, "authorize_complete_portfolio", ProblemPortfolioMaterializationInput{Portfolio: &foreign}, nil, findings); err == nil {
			t.Fatal("foreign finding was admitted")
		}
		incomplete := ProblemPortfolioV1{Strategy: "Incomplete", ProblemCountRationale: "One Problem", Problems: []ProblemV1{t051Problem("p1", "f1")}}
		if _, err := t051AdmitProblemPortfolio(t, "authorize_complete_portfolio", ProblemPortfolioMaterializationInput{Portfolio: &incomplete}, nil, findings); err == nil {
			t.Fatal("incomplete finding partition was admitted")
		}
		empty := t051Problem("p1")
		if _, err := t051DecodeProblemPortfolio(t, t051PortfolioResponse(t, "authorize_complete_portfolio", ProblemPortfolioMaterializationInput{Portfolio: &ProblemPortfolioV1{Strategy: "Empty", ProblemCountRationale: "One Problem", Problems: []ProblemV1{empty}}})); err == nil {
			t.Fatal("empty-coverage work was decoded")
		}
		if _, err := t051AdmitProblemPortfolio(t, "authorize_complete_portfolio", ProblemPortfolioMaterializationInput{Portfolio: &ProblemPortfolioV1{Strategy: "Complete", ProblemCountRationale: "Two Problems", Problems: []ProblemV1{t051Problem("p1", "f1"), t051Problem("p2", "f2")}}}, nil, findings); err != nil {
			t.Fatalf("complete partition refused: %v", err)
		}
	})

	t.Run("problem text, optional instructions and disposition", func(t *testing.T) {
		blank := ProblemPortfolioV1{Strategy: "Blank", ProblemCountRationale: "One Problem", Problems: []ProblemV1{t051Problem("p1", "f1", "f2")}}
		blank.Problems[0].Purpose = "   "
		if _, err := t051AdmitProblemPortfolio(t, "authorize_complete_portfolio", ProblemPortfolioMaterializationInput{Portfolio: &blank}, nil, findings); err == nil {
			t.Fatal("blank problem purpose was admitted")
		}
		withInstructions := t051Problem("p1", "f1", "f2")
		withInstructions.Instructions = t051String("Additional binding direction")
		if _, err := t051AdmitProblemPortfolio(t, "authorize_complete_portfolio", ProblemPortfolioMaterializationInput{Portfolio: &ProblemPortfolioV1{Strategy: "Instructed", ProblemCountRationale: "One Problem", Problems: []ProblemV1{withInstructions}}}, nil, findings); err != nil {
			t.Fatalf("optional instructions refused: %v", err)
		}
		emptyInstructions := t051Problem("p1", "f1", "f2")
		emptyInstructions.Instructions = t051String("")
		if _, err := t051DecodeProblemPortfolio(t, t051PortfolioResponse(t, "authorize_complete_portfolio", ProblemPortfolioMaterializationInput{Portfolio: &ProblemPortfolioV1{Strategy: "Empty", ProblemCountRationale: "One Problem", Problems: []ProblemV1{emptyInstructions}}})); err == nil {
			t.Fatal("explicitly empty instructions were decoded")
		}
		invalidDisposition := t051Problem("p1", "f1", "f2")
		invalidDisposition.Disposition = "hold"
		if _, err := t051DecodeProblemPortfolio(t, t051PortfolioResponse(t, "authorize_complete_portfolio", ProblemPortfolioMaterializationInput{Portfolio: &ProblemPortfolioV1{Strategy: "Held", ProblemCountRationale: "One Problem", Problems: []ProblemV1{invalidDisposition}}})); err == nil {
			t.Fatal("unadvertised disposition was decoded")
		}
	})

	t.Run("stop decodes without work and materialization refuses no work", func(t *testing.T) {
		response, err := t051DecodeProblemPortfolio(t, t051PortfolioResponse(t, "stop", ProblemPortfolioMaterializationInput{}))
		if err != nil || response.Action != "stop" {
			t.Fatalf("stop response refused at ingress: %v", err)
		}
		if _, err = MaterializeProblemPortfolio(ProblemPortfolioMaterializationInput{}, nil, findings); err == nil {
			t.Fatal("workless materialization was admitted")
		}
	})

	t.Run("ingress refuses malformed, duplicated, misbound and unadvertised work", func(t *testing.T) {
		if _, err := DecodeProblemPortfolio([]byte("{"), t051DecodeProblemPortfolioSchema(t)); err == nil {
			t.Fatal("malformed JSON was decoded")
		}
		if _, err := DecodeProblemPortfolio([]byte(`{"response_schema":"chorus-review.problem-portfolio-response.v1","response_schema":"chorus-review.problem-portfolio-response.v1","facts_ref":{"blob_ref":"sha256:`+strings.Repeat("0", 64)+`","byte_length":1},"action":"stop"}`), t051DecodeProblemPortfolioSchema(t)); err == nil {
			t.Fatal("duplicate JSON key was decoded")
		}
		unknown := t051PortfolioResponse(t, "authorize_everything", ProblemPortfolioMaterializationInput{})
		if _, err := t051DecodeProblemPortfolio(t, unknown); err == nil {
			t.Fatal("unadvertised action was decoded")
		}
		stopWithWork := t051PortfolioResponse(t, "stop", ProblemPortfolioMaterializationInput{FinalOrder: []string{"p1"}})
		if _, err := t051DecodeProblemPortfolio(t, stopWithWork); err == nil {
			t.Fatal("stop carrying work was decoded")
		}
		refinementWithoutBase := t051PortfolioResponse(t, "authorize_base_refinement", ProblemPortfolioMaterializationInput{ProblemPatches: []ProblemPatch{{ProblemRef: "p1", Purpose: t051String("Orphan")}}})
		if _, err := t051DecodeProblemPortfolio(t, refinementWithoutBase); err == nil {
			t.Fatal("base refinement without a base was decoded")
		}
	})

	t.Run("first-turn candidate base completes required meaning", func(t *testing.T) {
		first := t051CandidateProblem("u1", "f1")
		second := t051CandidateProblem("u2", "f2")
		second.Purpose = nil // the old contribution carried blank concern text
		second.Disposition = "defer"
		candidate := ProblemPortfolioCandidate{Strategy: t051String("Legacy strategy"), ProblemCountRationale: t051String("Two legacy units"), Problems: []ProblemCandidate{first, second}}
		ref := t051Ref(t, candidate)
		candidates := []ProblemCandidateSource{{Ref: ref, Candidate: candidate}}
		before, err := json.Marshal(candidate)
		if err != nil {
			t.Fatal(err)
		}
		input := ProblemPortfolioMaterializationInput{
			BaseRef: t051ProblemRef(t, ref),
			ProblemPatches: []ProblemPatch{
				{ProblemRef: "u1", DispositionRationale: t051String("Operator keeps this work")},
				{ProblemRef: "u2", Purpose: t051String("Completed purpose"), DispositionRationale: t051String("Deferred by the operator")},
			},
			FinalOrder: []string{"u2", "u1"},
		}
		result, err := t051AdmitProblemPortfolioWithCandidates(t, "authorize_base_refinement", input, candidates, nil, findings)
		if err != nil {
			t.Fatal(err)
		}
		if len(result.Problems) != 2 || result.Problems[0].ProblemRef != "u2" || result.Problems[1].ProblemRef != "u1" {
			t.Fatalf("first-turn candidate base lost its order: %+v", result.Problems)
		}
		if result.Strategy != "Legacy strategy" || result.ProblemCountRationale != "Two legacy units" {
			t.Fatal("first-turn candidate base lost legacy portfolio explanation")
		}
		if result.Problems[0].Purpose != "Completed purpose" || result.Problems[1].Purpose != "Legacy concern u1" {
			t.Fatal("first-turn candidate base lost completed meaning")
		}
		if result.Problems[0].Disposition != "defer" || result.Problems[1].Disposition != "build" {
			t.Fatal("first-turn candidate base rewrote legacy dispositions")
		}
		if result.Problems[0].Instructions != nil || result.Problems[1].Instructions != nil {
			t.Fatal("first-turn candidate base invented instructions")
		}
		result.Problems[0].FindingRefs[0] = "mutated after return"
		if candidate.Problems[1].FindingRefs[0] == "mutated after return" {
			t.Fatal("materialized first-turn base shares memory with its candidate source")
		}
		after, err := json.Marshal(candidate)
		if err != nil {
			t.Fatal(err)
		}
		if string(before) != string(after) {
			t.Fatal("candidate source was mutated by materialization")
		}
		// The admitted-only entry cannot consume a partial candidate source.
		if _, err = MaterializeProblemPortfolio(input, nil, findings); err == nil {
			t.Fatal("admitted-only authoring consumed a candidate source")
		}
		// Surviving candidate Problems without their required rationale are refused.
		missingRationale := ProblemPortfolioMaterializationInput{BaseRef: t051ProblemRef(t, ref), ProblemPatches: []ProblemPatch{{ProblemRef: "u2", Purpose: t051String("Completed purpose")}}}
		if _, err = t051AdmitProblemPortfolioWithCandidates(t, "authorize_base_refinement", missingRationale, candidates, nil, findings); err == nil {
			t.Fatal("candidate base without required disposition rationale was admitted")
		}
		// Candidate prose that the source never supplied cannot survive unpatched.
		missingPurpose := ProblemPortfolioMaterializationInput{BaseRef: t051ProblemRef(t, ref), ProblemPatches: []ProblemPatch{{ProblemRef: "u1", DispositionRationale: t051String("Operator keeps this work")}, {ProblemRef: "u2", DispositionRationale: t051String("Deferred by the operator")}}}
		if _, err = t051AdmitProblemPortfolioWithCandidates(t, "authorize_base_refinement", missingPurpose, candidates, nil, findings); err == nil {
			t.Fatal("missing candidate required meaning was admitted")
		}
	})

	t.Run("candidate explanation is completed at first turn", func(t *testing.T) {
		candidate := ProblemPortfolioCandidate{ProblemCountRationale: t051String("One legacy unit"), Problems: []ProblemCandidate{t051CandidateProblem("u1", "f1")}}
		ref := t051Ref(t, candidate)
		candidates := []ProblemCandidateSource{{Ref: ref, Candidate: candidate}}
		patches := []ProblemPatch{{ProblemRef: "u1", DispositionRationale: t051String("Operator keeps this work")}}
		if _, err := t051AdmitProblemPortfolioWithCandidates(t, "authorize_base_refinement", ProblemPortfolioMaterializationInput{BaseRef: t051ProblemRef(t, ref), ProblemPatches: patches}, candidates, nil, []string{"f1"}); err == nil {
			t.Fatal("absent candidate strategy was admitted without completion")
		}
		result, err := t051AdmitProblemPortfolioWithCandidates(t, "authorize_base_refinement", ProblemPortfolioMaterializationInput{BaseRef: t051ProblemRef(t, ref), PortfolioPatch: &ProblemFieldPatch{Strategy: t051String("Completed strategy")}, ProblemPatches: patches}, candidates, nil, []string{"f1"})
		if err != nil {
			t.Fatal(err)
		}
		if result.Strategy != "Completed strategy" || result.ProblemCountRationale != "One legacy unit" {
			t.Fatal("candidate explanation completion lost supplied or legacy text")
		}
	})

	t.Run("removed and replaced incomplete candidate problems need no filler", func(t *testing.T) {
		candidate := ProblemPortfolioCandidate{Strategy: t051String("Legacy strategy"), ProblemCountRationale: t051String("Two legacy units"), Problems: []ProblemCandidate{t051CandidateProblem("u1", "f1"), t051CandidateProblem("u2", "f2")}}
		ref := t051Ref(t, candidate)
		candidates := []ProblemCandidateSource{{Ref: ref, Candidate: candidate}}
		// A complete replacement selects the original wording and supplies the
		// missing rationale in the same interaction.
		replacement := t051Problem("u2", "f2")
		replacement.Purpose = "Legacy concern u2"
		replacement.Outcome = "Legacy objective u2"
		replacement.Boundaries = "Legacy scope u2"
		replacement.Disposition = "defer"
		input := ProblemPortfolioMaterializationInput{
			BaseRef:        t051ProblemRef(t, ref),
			ProblemPatches: []ProblemPatch{{ProblemRef: "u1", DispositionRationale: t051String("Operator keeps this work")}},
			Replacements:   []ProblemRegionReplacement{{BaseProblemRefs: []string{"u2"}, Problems: []ProblemReplacement{{Problem: &replacement}}}},
		}
		result, err := t051AdmitProblemPortfolioWithCandidates(t, "authorize_base_refinement", input, candidates, nil, findings)
		if err != nil {
			t.Fatalf("replaced incomplete candidate Problem demanded filler: %v", err)
		}
		if len(result.Problems) != 2 || result.Problems[1].Purpose != "Legacy concern u2" || result.Problems[1].DispositionRationale != "Operator selected this work" {
			t.Fatalf("complete replacement lost its meaning: %+v", result.Problems)
		}
		// copy_from may still copy complete admitted Problems into a candidate base.
		admitted := ProblemPortfolioV1{Strategy: "Admitted strategy", ProblemCountRationale: "One Problem", Problems: []ProblemV1{t051Problem("c1", "f2")}}
		admittedRef := t051Ref(t, admitted)
		sources := []ProblemPortfolioSource{{Ref: admittedRef, Portfolio: admitted}}
		copyInput := ProblemPortfolioMaterializationInput{
			BaseRef:        t051ProblemRef(t, ref),
			ProblemPatches: []ProblemPatch{{ProblemRef: "u1", DispositionRationale: t051String("Operator keeps this work")}},
			Replacements:   []ProblemRegionReplacement{{BaseProblemRefs: []string{"u2"}, Problems: []ProblemReplacement{{CopyFrom: &ProblemSourceRef{PortfolioRef: admittedRef, ProblemRef: "c1"}}}}},
		}
		result, err = t051AdmitProblemPortfolioWithCandidates(t, "authorize_base_refinement", copyInput, candidates, sources, findings)
		if err != nil {
			t.Fatal(err)
		}
		if result.Problems[1].ProblemRef != "c1" || result.Problems[1].DispositionRationale != "Operator selected this work" {
			t.Fatalf("mixed candidate/admitted copy lost its complete admitted value: %+v", result.Problems)
		}
	})

	t.Run("copies never manufacture missing candidate meaning", func(t *testing.T) {
		candidate := ProblemPortfolioCandidate{Strategy: t051String("Legacy strategy"), ProblemCountRationale: t051String("One legacy unit"), Problems: []ProblemCandidate{t051CandidateProblem("u1", "f1")}}
		ref := t051Ref(t, candidate)
		candidates := []ProblemCandidateSource{{Ref: ref, Candidate: candidate}}
		base := ProblemPortfolioV1{Strategy: "Admitted strategy", ProblemCountRationale: "One Problem", Problems: []ProblemV1{t051Problem("p1", "f1")}}
		baseRef := t051Ref(t, base)
		sources := []ProblemPortfolioSource{{Ref: baseRef, Portfolio: base}}
		input := ProblemPortfolioMaterializationInput{
			BaseRef:      t051ProblemRef(t, baseRef),
			Replacements: []ProblemRegionReplacement{{BaseProblemRefs: []string{"p1"}, Problems: []ProblemReplacement{{CopyFrom: &ProblemSourceRef{PortfolioRef: ref, ProblemRef: "u1"}}}}},
		}
		// An incomplete legacy copy cannot become complete work by being copied.
		if _, err := t051AdmitProblemPortfolioWithCandidates(t, "authorize_base_refinement", input, candidates, sources, []string{"f1"}); err == nil {
			t.Fatal("incomplete legacy copy was admitted as complete work")
		}
		// A structurally complete candidate copy is carried verbatim.
		complete := t051CandidateProblem("u9", "f1")
		complete.DispositionRationale = t051String("Already stated by the source")
		completeRef := t051Ref(t, complete)
		completeCandidates := []ProblemCandidateSource{{Ref: completeRef, Candidate: ProblemPortfolioCandidate{Strategy: t051String("Legacy strategy"), ProblemCountRationale: t051String("One legacy unit"), Problems: []ProblemCandidate{complete}}}}
		completeInput := ProblemPortfolioMaterializationInput{
			BaseRef:      t051ProblemRef(t, baseRef),
			Replacements: []ProblemRegionReplacement{{BaseProblemRefs: []string{"p1"}, Problems: []ProblemReplacement{{CopyFrom: &ProblemSourceRef{PortfolioRef: completeRef, ProblemRef: "u9"}}}}},
		}
		result, err := t051AdmitProblemPortfolioWithCandidates(t, "authorize_base_refinement", completeInput, completeCandidates, sources, []string{"f1"})
		if err != nil {
			t.Fatal(err)
		}
		if result.Problems[0].ProblemRef != "u9" || result.Problems[0].DispositionRationale != "Already stated by the source" {
			t.Fatalf("complete candidate copy lost its verbatim value: %+v", result.Problems)
		}
	})

	t.Run("candidate completion follows replacement origin in either region order", func(t *testing.T) {
		base := ProblemPortfolioCandidate{Strategy: t051String("Base strategy"), ProblemCountRationale: t051String("Two Problems"), Problems: []ProblemCandidate{t051CandidateProblem("u1", "f1"), t051CandidateProblem("u2", "f2")}}
		baseRef := t051Ref(t, base)
		candidate := ProblemPortfolioCandidate{Problems: []ProblemCandidate{t051CandidateProblem("u1", "f2")}}
		copyRef := t051Ref(t, candidate)
		candidates := []ProblemCandidateSource{{Ref: baseRef, Candidate: base}, {Ref: copyRef, Candidate: candidate}}
		replacement := t051Problem("p3", "f1")
		regions := []ProblemRegionReplacement{
			{BaseProblemRefs: []string{"u2"}, Problems: []ProblemReplacement{{CopyFrom: &ProblemSourceRef{PortfolioRef: copyRef, ProblemRef: "u1"}}}},
			{BaseProblemRefs: []string{"u1"}, Problems: []ProblemReplacement{{Problem: &replacement}}},
		}
		for _, order := range [][]ProblemRegionReplacement{regions, {regions[1], regions[0]}} {
			input := ProblemPortfolioMaterializationInput{BaseRef: t051ProblemRef(t, baseRef), Replacements: order}
			if result, err := t051AdmitProblemPortfolioWithCandidates(t, "authorize_base_refinement", input, candidates, nil, []string{"f1", "f2"}); err == nil {
				t.Fatalf("region removal erased copied candidate completion: %+v", result)
			}
		}
		candidate.Problems[0].DispositionRationale = t051String("Explicitly complete the copied candidate.")
		candidates[1].Candidate = candidate
		for _, order := range [][]ProblemRegionReplacement{regions, {regions[1], regions[0]}} {
			input := ProblemPortfolioMaterializationInput{BaseRef: t051ProblemRef(t, baseRef), Replacements: order}
			result, err := t051AdmitProblemPortfolioWithCandidates(t, "authorize_base_refinement", input, candidates, nil, []string{"f1", "f2"})
			if err != nil || len(result.Problems) != 2 || result.Problems[0].ProblemRef != "p3" || result.Problems[1].ProblemRef != "u1" || result.Problems[1].DispositionRationale != *candidate.Problems[0].DispositionRationale {
				t.Fatalf("complete copied candidate lost its meaning/order: %+v %v", result, err)
			}
		}
	})

	t.Run("candidate and admitted source inventories stay distinct", func(t *testing.T) {
		candidate := ProblemPortfolioCandidate{Strategy: t051String("Legacy strategy"), ProblemCountRationale: t051String("One legacy unit"), Problems: []ProblemCandidate{t051CandidateProblem("u1", "f1")}}
		ref := t051Ref(t, candidate)
		admitted := ProblemPortfolioV1{Strategy: "Admitted strategy", ProblemCountRationale: "One Problem", Problems: []ProblemV1{t051Problem("p1", "f1")}}
		candidates := []ProblemCandidateSource{{Ref: ref, Candidate: candidate}}
		both := []ProblemPortfolioSource{{Ref: ref, Portfolio: admitted}}
		input := ProblemPortfolioMaterializationInput{BaseRef: t051ProblemRef(t, ref), ProblemPatches: []ProblemPatch{{ProblemRef: "u1", DispositionRationale: t051String("Operator keeps this work")}}}
		// One reference cannot be both a complete admitted source and a partial candidate.
		if _, err := t051AdmitProblemPortfolioWithCandidates(t, "authorize_base_refinement", input, candidates, both, []string{"f1"}); err == nil {
			t.Fatal("ambiguous base reference was admitted")
		}
		copyAmbiguous := ProblemPortfolioMaterializationInput{BaseRef: t051ProblemRef(t, ref), ProblemPatches: []ProblemPatch{{ProblemRef: "u1", DispositionRationale: t051String("Operator keeps this work")}}, Replacements: []ProblemRegionReplacement{{BaseProblemRefs: []string{"u1"}, Problems: []ProblemReplacement{{CopyFrom: &ProblemSourceRef{PortfolioRef: ref, ProblemRef: "u1"}}}}}}
		if _, err := t051AdmitProblemPortfolioWithCandidates(t, "authorize_base_refinement", copyAmbiguous, candidates, both, []string{"f1"}); err == nil {
			t.Fatal("ambiguous copy reference was admitted")
		}
		// Repeated identical candidate sources are idempotent, not re-adjudicated.
		repeated := []ProblemCandidateSource{{Ref: ref, Candidate: candidate}, {Ref: ref, Candidate: candidate}}
		if _, err := t051AdmitProblemPortfolioWithCandidates(t, "authorize_base_refinement", input, repeated, nil, []string{"f1"}); err != nil {
			t.Fatalf("repeated candidate source was re-adjudicated: %v", err)
		}
		// A reference unknown to both inventories is refused.
		if _, err := t051AdmitProblemPortfolioWithCandidates(t, "authorize_base_refinement", ProblemPortfolioMaterializationInput{BaseRef: t051ProblemRef(t, t051Ref(t, "unavailable"))}, repeated, nil, []string{"f1"}); err == nil {
			t.Fatal("unbound base reference was admitted across both inventories")
		}
	})

	t.Run("admitted sentinels are not re-admitted beside candidates", func(t *testing.T) {
		base := ProblemPortfolioV1{Strategy: "Admitted strategy", ProblemCountRationale: "Two Problems", Problems: []ProblemV1{t051Problem("p1", "f1"), t051Problem("p2", "f2")}}
		base.Problems[0].Disposition = "captured-disposition-sentinel"
		base.Problems[0].DispositionRationale = ""
		base.Problems[0].Instructions = t051String("")
		baseRef := t051Ref(t, base)
		sources := []ProblemPortfolioSource{{Ref: baseRef, Portfolio: base}}
		candidate := ProblemPortfolioCandidate{Strategy: t051String("Legacy strategy"), ProblemCountRationale: t051String("One legacy unit"), Problems: []ProblemCandidate{t051CandidateProblem("u1", "f1")}}
		candidates := []ProblemCandidateSource{{Ref: t051Ref(t, candidate), Candidate: candidate}}
		result, err := t051AdmitProblemPortfolioWithCandidates(t, "authorize_base_refinement", ProblemPortfolioMaterializationInput{BaseRef: t051ProblemRef(t, baseRef), ProblemPatches: []ProblemPatch{{ProblemRef: "p2", Purpose: t051String("Patched purpose")}}}, candidates, sources, findings)
		if err != nil {
			t.Fatalf("admitted values were re-admitted beside candidates: %v", err)
		}
		if result.Problems[0].Disposition != "captured-disposition-sentinel" || result.Problems[0].DispositionRationale != "" || result.Problems[0].Instructions == nil || *result.Problems[0].Instructions != "" {
			t.Fatal("admitted sentinel values were not preserved verbatim beside candidates")
		}
	})
}
