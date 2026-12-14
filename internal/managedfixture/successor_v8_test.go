package managedfixture

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/review"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/normalize"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/responsecontract"
	"github.com/wikey/chorus-review/internal/store"
	productschema "github.com/wikey/chorus-review/schemas"
)

// The fixture domain consists of these captured bytes, not a path, loose quote
// or any other review bundle that happens to request an in-process target.
func fixtureSeedRequest() request.ExecutorRequestV7 {
	return request.ExecutorRequestV7{
		Sources: []request.Source{
			{SourceRef: "spec", Content: []byte(fixtureSeedSpec)},
			{SourceRef: "plan", Content: []byte(fixtureSeedPlan)},
			{SourceRef: "constitution", Content: []byte(fixtureSeedConstitution)},
		},
		SourceAliases: []request.SourceAlias{
			{SourceRef: "spec", Alias: "S1"}, {SourceRef: "plan", Alias: "S2"}, {SourceRef: "constitution", Alias: "S3"},
		},
	}
}

func fixtureSelectedRequest(t *testing.T, prefix string) (request.ExecutorRequestV7, string) {
	t.Helper()
	response, err := fixtureReviewResponse(fixtureSeedRequest())
	if err != nil {
		t.Fatal(err)
	}
	normalized := normalize.Run([]normalize.Slot{{Role: "reviewer", Response: &response}}, []normalize.Source{{SourceRef: "plan", Content: []byte(fixtureSeedPlan)}}, []normalize.Alias{{Alias: "S2", SourceRef: "plan"}})
	if len(normalized.Findings) != 1 {
		t.Fatalf("normalization=%#v", normalized)
	}
	ref := normalized.Findings[0].StableFindingRef
	selected := map[string]any{"findings": []any{map[string]any{"finding": normalized.Findings[0], "source_refs": []store.ContentRef{fixturePlanRef()}}}}
	selectedBytes, _ := json.Marshal(selected)
	taskBytes, _ := json.Marshal(map[string]any{"finding_refs": []string{ref}})
	return request.ExecutorRequestV7{RequestSuffixParts: []request.PartV2{
		{Kind: request.PartKindSourceContent, PartRef: prefix + "000001", Content: taskBytes},
		{Kind: request.PartKindSourceContent, PartRef: "source:selected-framing-input", Content: selectedBytes},
		{Kind: request.PartKindSourceContent, PartRef: "source:plan", Content: []byte(fixtureSeedPlan)},
		{Kind: request.PartKindSourceContent, PartRef: "source:spec", Content: []byte(fixtureSeedSpec)},
		{Kind: request.PartKindSourceContent, PartRef: "source:constitution", Content: []byte(fixtureSeedConstitution)},
	}}, ref
}

func TestV8SelectedBallotGroundedInCapturedFinding(t *testing.T) {
	for _, tc := range []struct {
		name, prefix string
		run          func(request.ExecutorRequestV7) ([]byte, error)
	}{
		{"ballot", "ballot-task:", fixtureBallot},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, ref := fixtureSelectedRequest(t, tc.prefix)
			raw, err := tc.run(req)
			if err != nil {
				t.Fatal(err)
			}
			checkFixtureShape(t, raw, "raw-finding-ballot-response-v2.schema.json", "generation/raw-finding-ballot-response-v2.shared.schema.json")
			got, err := deliberate.DecodeRawFindingBallot(raw, []string{ref}, 1, 2)
			if err != nil || len(got.Judgments) != 1 {
				t.Fatalf("ballot=%s err=%v", raw, err)
			}
			for _, bad := range []struct {
				name   string
				change func(*request.ExecutorRequestV7)
			}{
				{"drifted suggested action", func(r *request.ExecutorRequestV7) {
					r.RequestSuffixParts[1].Content = []byte(strings.ReplaceAll(string(r.RequestSuffixParts[1].Content), "Add a deterministic check of the captured review evidence to the fixture correction plan.", "Defer all verification work."))
				}},
				{"drifted selected finding", func(r *request.ExecutorRequestV7) {
					r.RequestSuffixParts[1].Content = []byte(strings.ReplaceAll(string(r.RequestSuffixParts[1].Content), fixtureGapConcern, "An unrelated issue"))
				}},
				{"forged normalized identity", func(r *request.ExecutorRequestV7) {
					forged := "finding-v1-" + strings.Repeat("0", 64)
					for _, index := range []int{0, 1} {
						r.RequestSuffixParts[index].Content = []byte(strings.ReplaceAll(string(r.RequestSuffixParts[index].Content), ref, forged))
					}
				}},
				{"alternate selected attachment", func(r *request.ExecutorRequestV7) {
					r.RequestSuffixParts = append(r.RequestSuffixParts, request.PartV2{Kind: request.PartKindSourceContent, PartRef: "source:framing-attachment-001", Content: []byte("base64:VmVyaWZpY2F0aW9uIGlzIGFscmVhZHkgY29tcGxldGUu")})
					r.Sources = append(r.Sources, request.Source{SourceRef: "attachment:sha256:fixture-attachment", ArtifactRole: "operator-attachment-base64", Content: []byte("base64:VmVyaWZpY2F0aW9uIGlzIGFscmVhZHkgY29tcGxldGUu")})
				}},
				{"drifted original plan", func(r *request.ExecutorRequestV7) { r.RequestSuffixParts[2].Content = []byte("Different plan") }},
				{"missing selected body", func(r *request.ExecutorRequestV7) { r.RequestSuffixParts = r.RequestSuffixParts[:1] }},
			} {
				t.Run(bad.name, func(t *testing.T) {
					r := req
					r.RequestSuffixParts = append([]request.PartV2(nil), req.RequestSuffixParts...)
					bad.change(&r)
					if output, err := tc.run(r); err == nil || len(output) != 0 {
						t.Fatalf("foreign content accepted: %s err=%v", output, err)
					}
				})
			}
		})
	}
}

func TestV8CounselUsesActualSelectedFindingAndNoQuestionHandoff(t *testing.T) {
	schema, err := productschema.Read("problem-counsel-v2.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	req, input := fixtureSemanticCounselRequest051(t, "", "generalist")
	ref := input.Findings[0].Finding.StableFindingRef
	output, err := fixtureCounsel(req)
	if err != nil {
		t.Fatal(err)
	}
	checkFixtureShape(t, output, "problem-counsel-v2.schema.json", "generation/problem-counsel-v2.shared.schema.json")
	counsel, err := deliberate.DecodeProblemCounselV2(output, schema, input.SupportAliases)
	if err != nil {
		t.Fatal(err)
	}
	if err = deliberate.ValidateAdmittedProblemCounselV2(counsel, []string{ref}, input.PriorityLimits); err != nil {
		t.Fatal(err)
	}
	if len(counsel.Items) != 1 || counsel.Items[0].Disposition.Value != "build" || counsel.Items[0].ResolutionBasis != "options_candidate" || len(counsel.Items[0].Advice) == 0 {
		t.Fatalf("ungrounded counsel: %s", output)
	}
	var task map[string]any
	if err = json.Unmarshal(req.RequestSuffixParts[0].Content, &task); err != nil {
		t.Fatal(err)
	}
	task["findings"].([]any)[0].(map[string]any)["finding"].(map[string]any)["canonicalized_fields"].(map[string]any)["concern"] = "Another concern"
	req.RequestSuffixParts[0].Content, _ = json.Marshal(task)
	if result, e := fixtureCounsel(req); e == nil || len(result) > 0 {
		t.Fatalf("forged counsel finding accepted: %s err=%v", result, e)
	}
}

func fixtureOptionsRequest(t *testing.T, evaluation bool) request.ExecutorRequestV7 {
	t.Helper()
	guidance := options051Guidance(options051RepeatRef)
	guidance[1].(map[string]any)["guidance_ref"] = "guidance-000001"
	task := options051Task(guidance)
	if evaluation {
		task["criteria"] = request.OptionsEvaluationCriteriaV8()
	}
	return options051Value(task, nil, options051SeedSources()...)
}

func checkFixtureShape(t *testing.T, raw []byte, names ...string) {
	t.Helper()
	for _, name := range names {
		shape, err := productschema.Read(name)
		if err != nil {
			t.Fatal(err)
		}
		var out map[string]any
		if err := responsecontract.Decode(shape, raw, &out); err != nil {
			t.Fatalf("schema %s: %v output %s", name, err, raw)
		}
	}
}

// The fixture consumes the recorded task and original sources. A separate
// submitted-input copy does not recertify the task's admitted meaning.
func TestV8SingleSelectedFrameAndMetadataKeepFullMeaning(t *testing.T) {
	value := fixtureOptionsRequest(t, false)
	produced, err := fixtureGeneration(value, catalog.ContextOptionCandidatesFramedGeneralV2)
	if err != nil {
		t.Fatalf("submitted Problem refused: %v", err)
	}
	checkFixtureShape(t, produced, "framed-option-candidates-v2.schema.json", "generation/framed-option-candidates-general-v2.shared.schema.json")
	for _, candidate := range decode051Candidates(t, produced) {
		assert051CompatibleMethod(t, candidate)
	}
	drift := value
	drift.Sources = append([]request.Source(nil), value.Sources...)
	drift.Sources[0].Content = []byte(`{"recorded_metadata":"synthetic irrelevant copy"}`)
	if output, e := fixtureGeneration(drift, catalog.ContextOptionCandidatesFramedGeneralV2); e != nil || !bytes.Equal(output, produced) {
		t.Fatalf("input-copy metadata changed the recorded task's result: %s err=%v", output, e)
	}
}

func TestV8OptionsUsesRecordedFindingIdentity(t *testing.T) {
	req := fixtureOptionsRequest(t, false)
	baseline, err := fixtureGeneration(req, catalog.ContextOptionCandidatesFramedGeneralV2)
	if err != nil {
		t.Fatal(err)
	}
	var task map[string]any
	if err := json.Unmarshal(req.RequestSuffixParts[0].Content, &task); err != nil {
		t.Fatal(err)
	}
	problem := task["content"].(map[string]any)["problem"].(map[string]any)
	problem["finding_refs"] = []any{"recorded-finding-identity"}
	req.RequestSuffixParts[0].Content, _ = json.Marshal(task)
	if output, e := fixtureGeneration(req, catalog.ContextOptionCandidatesFramedGeneralV2); e != nil || !bytes.Equal(output, baseline) {
		t.Fatalf("recorded finding identity was readmitted: %s err=%v", output, e)
	}
}

func TestV8OptionsDistinctMethodsAndContentBasedPeerEvaluations(t *testing.T) {
	general := fixtureOptionsRequest(t, false)
	raw, err := fixtureGeneration(general, catalog.ContextOptionCandidatesFramedGeneralV2)
	if err != nil {
		t.Fatal(err)
	}
	checkFixtureShape(t, raw, "framed-option-candidates-v2.schema.json", "generation/framed-option-candidates-general-v2.shared.schema.json")
	var result struct {
		Candidates []map[string]any `json:"candidates"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Candidates) != 2 || result.Candidates[0]["approach"] == result.Candidates[1]["approach"] {
		t.Fatalf("not distinct: %s", raw)
	}
	for _, candidate := range result.Candidates {
		emphasis := candidate["emphasis"].(map[string]any)
		if emphasis["problem_ref"] != nil || emphasis["guidance_ref"] != nil {
			t.Fatalf("general candidate claims a directed emphasis: %s", raw)
		}
	}
	assigned := fixtureOptionsRequest(t, false)
	var task map[string]any
	if err := json.Unmarshal(assigned.RequestSuffixParts[0].Content, &task); err != nil {
		t.Fatal(err)
	}
	unit, _ := task["unit_ref"].(string)
	task["assigned_tilt"] = map[string]any{"problem_ref": unit, "guidance_ref": "guidance-000001"}
	assigned.RequestSuffixParts[0].Content, _ = json.Marshal(task)
	raw, err = fixtureGeneration(assigned, catalog.ContextOptionCandidatesFramedAssignedV2)
	if err != nil {
		t.Fatal(err)
	}
	checkFixtureShape(t, raw, "framed-option-candidates-v2.schema.json", "generation/framed-option-candidates-assigned-v2.shared.schema.json")
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Candidates) != 2 || result.Candidates[0]["approach"] == result.Candidates[1]["approach"] {
		t.Fatalf("assigned pair not distinct: %s", raw)
	}
	directed := result.Candidates[0]["emphasis"].(map[string]any)
	free := result.Candidates[1]["emphasis"].(map[string]any)
	if directed["problem_ref"] != unit || directed["guidance_ref"] != "guidance-000001" {
		t.Fatalf("directed candidate lost its exact recorded pair: %s", raw)
	}
	if free["problem_ref"] != nil || free["guidance_ref"] != nil {
		t.Fatalf("free candidate carries an emphasis pair: %s", raw)
	}
	unselected := fixtureOptionsRequest(t, false)
	var unselectedTask map[string]any
	if err := json.Unmarshal(unselected.RequestSuffixParts[0].Content, &unselectedTask); err != nil {
		t.Fatal(err)
	}
	unselectedTask["assigned_tilt"] = map[string]any{"problem_ref": unit, "guidance_ref": "guidance-unselected"}
	unselected.RequestSuffixParts[0].Content, _ = json.Marshal(unselectedTask)
	if output, e := fixtureGeneration(unselected, catalog.ContextOptionCandidatesFramedAssignedV2); e == nil || len(output) > 0 {
		t.Fatalf("unselected exploration guidance accepted: %s err=%v", output, e)
	}
	eval := fixtureOptionsRequest(t, true)
	if err := json.Unmarshal(eval.RequestSuffixParts[0].Content, &task); err != nil {
		t.Fatal(err)
	}
	task["peer_candidates"] = []any{map[string]any{"candidate_ref": "peer-a", "unit_ref": task["unit_ref"], "content": result.Candidates[0]}, map[string]any{"candidate_ref": "peer-b", "unit_ref": task["unit_ref"], "content": result.Candidates[1]}}
	eval.RequestSuffixParts[0].Content, _ = json.Marshal(task)
	score, err := fixtureEvaluation(eval)
	if err != nil {
		t.Fatal(err)
	}
	checkFixtureShape(t, score, "framed-option-evaluations-v2.schema.json", "generation/framed-option-evaluations-v2.shared.schema.json")
	var evaluated struct {
		Evaluations []struct {
			Classifications map[string]string `json:"classifications"`
		} `json:"evaluations"`
	}
	if err := json.Unmarshal(score, &evaluated); err != nil {
		t.Fatal(err)
	}
	if len(evaluated.Evaluations) != 2 || evaluated.Evaluations[0].Classifications["materially_distinct_from_peer_options"] != "yes" {
		t.Fatalf("unsupported peer evaluation: %s", score)
	}
	task["peer_candidates"].([]any)[1].(map[string]any)["content"] = result.Candidates[0]
	eval.RequestSuffixParts[0].Content, _ = json.Marshal(task)
	score, err = fixtureEvaluation(eval)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(score, &evaluated); err != nil || evaluated.Evaluations[0].Classifications["materially_distinct_from_peer_options"] != "no" {
		t.Fatalf("duplicate approach not rejected: %s err=%v", score, err)
	}
	eval = fixtureOptionsRequest(t, true)
	if err := json.Unmarshal(eval.RequestSuffixParts[0].Content, &task); err != nil {
		t.Fatal(err)
	}
	tampered := result.Candidates[0]
	tampered["residual_risks"] = []string{"No risk under any circumstances"}
	task["peer_candidates"] = []any{map[string]any{"candidate_ref": "peer-a", "unit_ref": task["unit_ref"], "content": tampered}}
	eval.RequestSuffixParts[0].Content, _ = json.Marshal(task)
	if output, e := fixtureEvaluation(eval); e == nil || len(output) > 0 {
		t.Fatalf("ungrounded peer risk accepted: %s err=%v", output, e)
	}
	eval = fixtureOptionsRequest(t, true)
	if err := json.Unmarshal(eval.RequestSuffixParts[0].Content, &task); err != nil {
		t.Fatal(err)
	}
	ungrounded := result.Candidates[0]
	ungrounded["emphasis"] = map[string]any{"problem_ref": unit, "guidance_ref": "guidance-unselected"}
	task["peer_candidates"] = []any{map[string]any{"candidate_ref": "peer-a", "unit_ref": task["unit_ref"], "content": ungrounded}}
	eval.RequestSuffixParts[0].Content, _ = json.Marshal(task)
	if output, e := fixtureEvaluation(eval); e == nil || len(output) > 0 {
		t.Fatalf("peer emphasis outside selected guidance accepted: %s err=%v", output, e)
	}
	halved := result.Candidates[0]
	halved["emphasis"] = map[string]any{"problem_ref": unit}
	task["peer_candidates"] = []any{map[string]any{"candidate_ref": "peer-a", "unit_ref": task["unit_ref"], "content": halved}}
	eval.RequestSuffixParts[0].Content, _ = json.Marshal(task)
	if output, e := fixtureEvaluation(eval); e == nil || len(output) > 0 {
		t.Fatalf("half emphasis pair accepted: %s err=%v", output, e)
	}
}
func TestV8SeedReviewIsSupportedByExactBytesAndDriftRefuses(t *testing.T) {
	value := fixtureSeedRequest()
	got, err := fixtureReviewResponse(value)
	if err != nil || len(got.Findings) != 1 {
		t.Fatalf("seed review=%#v err=%v", got, err)
	}
	wire, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	fact, parsed := review.Decode(wire)
	if parsed == nil || !fact.Parsed {
		t.Fatalf("Review schema rejected curated finding: %#v", fact)
	}
	finding := got.Findings[0]
	if finding.Concern != fixtureGapConcern || len(finding.Evidence) != 1 || finding.Evidence[0].SourceRef != "S2" || finding.Evidence[0].Quote != "Implement the bounded fixture correction." {
		t.Fatalf("unsupported review finding %#v", finding)
	}
	for _, tc := range []struct {
		name   string
		mutate func(*request.ExecutorRequestV7)
	}{
		{"drifted plan", func(v *request.ExecutorRequestV7) {
			v.Sources[1].Content = []byte(strings.ReplaceAll(fixtureSeedPlan, "bounded", "unbounded"))
		}},
		{"missing source", func(v *request.ExecutorRequestV7) { v.Sources = v.Sources[1:] }},
		{"foreign alias", func(v *request.ExecutorRequestV7) { v.SourceAliases[1].Alias = "foreign" }},
		{"duplicate alias", func(v *request.ExecutorRequestV7) { v.SourceAliases[2].Alias = "plan" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := fixtureSeedRequest()
			tc.mutate(&v)
			response, err := fixtureReviewResponse(v)
			if err == nil || len(response.Findings) > 0 {
				t.Fatalf("unverified seed returned %#v err=%v", response, err)
			}
		})
	}
}
