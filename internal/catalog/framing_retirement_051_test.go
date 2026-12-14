package catalog

import (
	"encoding/json"
	"strings"
	"testing"
)

func Test051RetiredPromptKindsRefused(t *testing.T) {
	for _, kind := range []PromptKind{PromptKindFramingBallot, PromptKindFramingCounsel, PromptKindFramingQuestionGeneration, PromptKindRemediationPortfolioDisplay, PromptKindOptionsInputDisplay} {
		if err := kind.Validate(); err != nil {
			t.Fatalf("native prompt kind refused: %v", err)
		}
	}
	for _, kind := range []PromptKind{"framing_single_proposal", "framing_unit_factor"} {
		t.Run(string(kind), func(t *testing.T) {
			if err := kind.Validate(); err == nil || !strings.Contains(err.Error(), "unknown prompt kind") {
				t.Fatalf("retired prompt kind did not reach refusal: %v", err)
			}
		})
	}
}

func nativeFramingProfile051() string {
	return strings.Replace(reviewOnlyProfileV3, "    prompt_refs:\n", `    framing_strategy: component_preserving_chorus
    framing: {max_parallel_calls: 0}
    framing_chorus:
      question_review_role: reviewer
      size: 1
      required_roles: [reviewer]
      member_ballot_limits: {max_major_effort_selections: 1, max_boundary_amendments: 1}
      counsel_priority_limits: {high: 2, medium: 4, low: 100}
    question_policy: {max_immediate_questions: 4}
    prompt_refs:
      framing_input_display: {prompt_id: framing-input}
      framing_ballot: {prompt_id: ballot}
      framing_counsel: {prompt_id: counsel}
      framing_question_generation: {prompt_id: question-generation}
      framing_questions_display: {prompt_id: questions-display}
      remediation_portfolio_display: {prompt_id: portfolio}
`, 1)
}

func Test051RetiredProfileSchemaFieldsRefused(t *testing.T) {
	profile, err := DecodeProfileCatalogV4([]byte(nativeFramingProfile051()), SemanticSourceUser)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := validateCapturedCatalogShape("profile-catalog-v4.schema.json", profile); err != nil {
		t.Fatalf("native profile schema seed: %v", err)
	}
	data, err := json.Marshal(profile)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"proposal_prompt", "compiler_prompt", "compiler_role", "single_strategy"} {
		t.Run(name, func(t *testing.T) {
			var value map[string]any
			if err := json.Unmarshal(data, &value); err != nil {
				t.Fatal(err)
			}
			p := value["profiles"].([]any)[0].(map[string]any)
			refs := p["prompt_refs"].(map[string]any)
			switch name {
			case "proposal_prompt":
				refs["framing_single_proposal"] = map[string]any{"prompt_id": "proposal"}
			case "compiler_prompt":
				refs["framing_unit_factor"] = map[string]any{"prompt_id": "compiler"}
			case "compiler_role":
				p["framing_chorus"].(map[string]any)["compiler_review_role"] = "reviewer"
			case "single_strategy":
				p["framing_strategy"] = "single_proposer"
				delete(p, "framing_chorus")
				delete(p, "question_policy")
				for _, key := range []string{"framing_ballot", "framing_counsel", "framing_question_generation", "remediation_portfolio_display"} {
					delete(refs, key)
				}
				refs["framing_single_proposal"] = map[string]any{"prompt_id": "proposal"}
			}
			if _, err := validateCapturedCatalogShape("profile-catalog-v4.schema.json", value); err == nil {
				t.Fatal("profile schema admitted retired configuration")
			}
		})
	}
}

func Test051RetiredFramingConfigurationRefused(t *testing.T) {
	base := nativeFramingProfile051()
	if _, err := DecodeProfileCatalogV4([]byte(base), SemanticSourceUser); err != nil {
		t.Fatalf("ordinary native profile refused: %v", err)
	}
	for _, cell := range []struct {
		name, old, replacement, diagnostic string
	}{
		{"single_strategy", "framing_strategy: component_preserving_chorus", "framing_strategy: single_proposer", "has no enabled new-run consumer"},
		{"proposal_prompt", "    prompt_refs:\n", "    prompt_refs:\n      framing_single_proposal: {prompt_id: proposal}\n", "prompt_refs.framing_single_proposal has no enabled new-run consumer"},
		{"compiler_prompt", "    prompt_refs:\n", "    prompt_refs:\n      framing_unit_factor: {prompt_id: compiler}\n", "prompt_refs.framing_unit_factor has no enabled new-run consumer"},
		{"compiler_role", "    framing_chorus:\n", "    framing_chorus:\n      compiler_review_role: reviewer\n", "compiler_review_role"},
	} {
		t.Run(cell.name, func(t *testing.T) {
			if strings.Count(base, cell.old) != 1 {
				t.Fatal("refusal mutation does not have one native preimage")
			}
			input := strings.Replace(base, cell.old, cell.replacement, 1)
			if _, err := DecodeProfileCatalogV4([]byte(input), SemanticSourceUser); err == nil || !strings.Contains(err.Error(), cell.diagnostic) {
				t.Fatalf("retired configuration did not reach its refusal: %v", err)
			}
		})
	}
}
