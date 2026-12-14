package catalog

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"go.yaml.in/yaml/v3"
)

const questionProfile051YAML = `catalog_version: 4
profiles:
- profile_id: question-test
  plan_support: {goal_contract: optional, project_guidance: optional}
  review_chorus:
    max_parallel_calls: 0
    roles:
    - role_id: generalist
      instruction: Review the proposed work.
      ordered_inference_targets: [generalist-primary]
    - role_id: peer
      instruction: Review independently.
      ordered_inference_targets: [peer-primary]
    required_roles: [generalist, peer]
    min_successful_roles: 2
    automatic_fallback_tolerance: 0
  framing_strategy: component_preserving_chorus
  framing: {max_parallel_calls: 0}
  framing_chorus:
    size: 1
    required_roles: [generalist]
    question_review_role: generalist
    member_ballot_limits: {max_major_effort_selections: 2, max_boundary_amendments: 1}
    counsel_priority_limits: {high: 2, medium: 4, low: 100}
  question_policy: {max_immediate_questions: 100}
  options_chorus:
    max_parallel_calls: 9
    roles: [generalist]
    generation_context: framed_general
    max_candidates_per_member: 2
  posture: {option_mode: generated_only}
  prompt_refs:
    persona: {prompt_id: persona}
    review: {prompt_id: review}
    review_control_display: {prompt_id: review-control}
    framing_input_display: {prompt_id: framing-input}
    framing_ballot: {prompt_id: ballot}
    framing_question_generation: {prompt_id: framing-question-generation-v1}
    framing_questions_display: {prompt_id: questions-display}
    framing_counsel: {prompt_id: framing-problem-counsel-v1}
    remediation_portfolio_display: {prompt_id: problem-portfolio}
    options_input_display: {prompt_id: options-input}
    option_generation: {prompt_id: options-generation}
    option_choice_display: {prompt_id: option-choice}
    implementation_disposition_display: {prompt_id: implementation-report}
`

func questionProfile051Raw(t *testing.T, mutate func(map[string]any)) []byte {
	t.Helper()
	var raw map[string]any
	if err := yaml.Unmarshal([]byte(questionProfile051YAML), &raw); err != nil {
		t.Fatal(err)
	}
	if mutate != nil {
		mutate(raw["profiles"].([]any)[0].(map[string]any))
	}
	data, err := yaml.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func questionProfile051Admit(t *testing.T, raw []byte, source SemanticSourceClass) ProfileV3 {
	t.Helper()
	value, err := DecodeProfileCatalogV4(raw, source)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := validateCapturedCatalogShape("profile-catalog-v4.schema.json", value); err != nil {
		t.Fatal(err)
	}
	return value.Profiles[0]
}

func Test051SemanticQuestionProfileSelection(t *testing.T) {
	t.Run("common_single_member", func(t *testing.T) {
		p := questionProfile051Admit(t, questionProfile051Raw(t, func(p map[string]any) {
			review := p["review_chorus"].(map[string]any)
			review["roles"] = review["roles"].([]any)[:1]
			review["required_roles"] = []string{"generalist"}
			review["min_successful_roles"] = 1
		}), SemanticSourceUser)
		if p.FramingChorus.Size != 1 || p.Posture.OptionMode != "generated_only" || p.OptionsChorus.GenerationContext != "framed_general" {
			t.Fatal("common single-member profile changed Options posture")
		}
		data, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		var projected map[string]any
		if err := json.Unmarshal(data, &projected); err != nil {
			t.Fatal(err)
		}
		if projected["framing_chorus"].(map[string]any)["question_review_role"] != "generalist" {
			t.Fatal("question role absent from typed profile")
		}
	})
	t.Run("managed_source", func(t *testing.T) {
		questionProfile051Admit(t, questionProfile051Raw(t, func(p map[string]any) {
			p["profile_id"] = "question-test-fixture"
			for _, value := range p["prompt_refs"].(map[string]any) {
				ref := value.(map[string]any)
				ref["prompt_id"] = ref["prompt_id"].(string) + "-fixture"
			}
		}), SemanticSourceManagedFixture)
	})
	t.Run("framing_only", func(t *testing.T) {
		questionProfile051Admit(t, questionProfile051Raw(t, func(p map[string]any) {
			delete(p, "options_chorus")
			delete(p, "posture")
			refs := p["prompt_refs"].(map[string]any)
			for _, key := range []string{"options_input_display", "option_generation", "option_choice_display", "implementation_disposition_display"} {
				delete(refs, key)
			}
		}), SemanticSourceUser)
	})
	t.Run("zero_cap_omits_generation_display_and_target_projection", func(t *testing.T) {
		raw := questionProfile051Raw(t, func(p map[string]any) {
			p["question_policy"].(map[string]any)["max_immediate_questions"] = 0
			delete(p["prompt_refs"].(map[string]any), "framing_questions_display")
			delete(p["prompt_refs"].(map[string]any), "framing_question_generation")
		})
		p := questionProfile051Admit(t, raw, SemanticSourceUser)
		bindings, err := EnabledPromptBindingsV3(p, FocusV2{ReviewPromptRef: promptIDV2{PromptID: "focus"}})
		if err != nil {
			t.Fatal(err)
		}
		for _, binding := range bindings {
			if binding.Kind == PromptKindFramingQuestionsDisplay || binding.Kind == PromptKindFramingQuestionGeneration {
				t.Fatal("disabled Questions consumer selected", binding)
			}
		}
		if slices.Contains(RequiredMemberProjectionRefsV3(p, "generalist"), SemanticQuestionsProjectionRef) {
			t.Fatal("disabled Questions demanded its target projection")
		}
		for _, kind := range []string{"framing_questions_display", "framing_question_generation"} {
			for _, value := range []any{nil, map[string]any{"prompt_id": "unused"}} {
				data := questionProfile051Raw(t, func(p map[string]any) {
					p["question_policy"].(map[string]any)["max_immediate_questions"] = 0
					refs := p["prompt_refs"].(map[string]any)
					delete(refs, "framing_questions_display")
					delete(refs, "framing_question_generation")
					refs[kind] = value
				})
				if _, err := DecodeProfileCatalogV4(data, SemanticSourceUser); err == nil {
					t.Fatal("inactive field accepted", kind, value)
				}
			}
		}
		missing := p
		missing.QuestionPolicy = nil
		if _, err := EnabledPromptBindingsV3(missing, FocusV2{ReviewPromptRef: promptIDV2{PromptID: "focus"}}); err == nil {
			t.Fatal("nil policy was treated as disabled")
		}
	})

	t.Run("selected_role_complete_compatibility", func(t *testing.T) {
		p := questionProfile051Admit(t, questionProfile051Raw(t, nil), SemanticSourceUser)
		want := []string{SuccessorReviewProjectionRef, RawFindingBallotProjectionRef, ProblemCounselProjectionRef, SemanticQuestionsProjectionRef, FramedOptionCandidatesGeneralProjectionRefV2}
		if got := RequiredMemberProjectionRefsV3(p, "generalist"); !reflect.DeepEqual(got, want) {
			t.Fatalf("generalist projections = %v", got)
		}
		peer := RequiredMemberProjectionRefsV3(p, "peer")
		if !reflect.DeepEqual(peer, []string{SuccessorReviewProjectionRef, RawFindingBallotProjectionRef, ProblemCounselProjectionRef}) {
			t.Fatalf("peer projections = %v", peer)
		}
		for _, role := range []string{"generalist", "peer"} {
			if slices.Contains(RequiredMemberProjectionRefsV3(p, role), "unit-factor-payload-v1-shared") {
				t.Fatal("compiler projection required")
			}
		}
	})
	for name, mutate := range map[string]func(map[string]any){
		"missing_role": func(p map[string]any) { delete(p["framing_chorus"].(map[string]any), "question_review_role") },
		"blank_role":   func(p map[string]any) { p["framing_chorus"].(map[string]any)["question_review_role"] = " " },
		"null_role":    func(p map[string]any) { p["framing_chorus"].(map[string]any)["question_review_role"] = nil },
		"unknown_role": func(p map[string]any) { p["framing_chorus"].(map[string]any)["question_review_role"] = "unknown" },
		"target_alias": func(p map[string]any) {
			p["framing_chorus"].(map[string]any)["question_review_role"] = "generalist-primary"
		},
		"not_framing_required": func(p map[string]any) { p["framing_chorus"].(map[string]any)["question_review_role"] = "peer" },
		"not_review_required":  func(p map[string]any) { p["review_chorus"].(map[string]any)["required_roles"] = []string{"peer"} },
		"missing_prompt":       func(p map[string]any) { delete(p["prompt_refs"].(map[string]any), "framing_question_generation") },
		"null_prompt":          func(p map[string]any) { p["prompt_refs"].(map[string]any)["framing_question_generation"] = nil },
		"empty_prompt": func(p map[string]any) {
			p["prompt_refs"].(map[string]any)["framing_question_generation"] = map[string]any{}
		},
		"zero_size": func(p map[string]any) { p["framing_chorus"].(map[string]any)["size"] = 0 },
		"retired_compiler_role": func(p map[string]any) {
			p["framing_chorus"].(map[string]any)["compiler_review_role"] = "generalist"
		},
	} {
		t.Run("fresh_refusal/"+name, func(t *testing.T) {
			questionProfile051Admit(t, questionProfile051Raw(t, nil), SemanticSourceUser)
			if _, err := DecodeProfileCatalogV4(questionProfile051Raw(t, mutate), SemanticSourceUser); err == nil {
				t.Fatal("invalid fresh profile admitted")
			}
		})
	}
}
