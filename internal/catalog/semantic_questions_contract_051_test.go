package catalog

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	productschema "github.com/wikey/chorus-review/schemas"
)

func Test051SemanticQuestionContractBindings(t *testing.T) {
	// Literal identities let this test exercise an absent registry entry.
	const artifact = "chorus-review.semantic-framing-questions.v1"
	const context = "framing_question_generation.v1"
	const projection = "semantic-framing-questions-v1-shared"
	canonical, err := productschema.Read("semantic-framing-questions-v1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	generated, err := productschema.Read("generation/semantic-framing-questions-v1.shared.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	wantPolicy := SemanticPolicy{
		PolicySchema: SemanticPolicySchemaV1,
		PolicyRef:    "semantic-framing-questions-policy.v1",
		ContextRef:   context,
		ValidatorRef: "semantic-framing-questions-semantic-validator.v1",
		RuleClasses:  []string{"known_finding_refs", "unique_local_refs", "known_nonself_question_dependencies"},
	}
	policyBytes, err := json.Marshal(wantPolicy)
	if err != nil {
		t.Fatal(err)
	}
	t.Run("generation_pair", func(t *testing.T) {
		got, err := GenerationContractFor(artifact)
		if err != nil {
			t.Fatal(err)
		}
		if got.ArtifactType != artifact || got.CanonicalSchema != "semantic-framing-questions-v1.schema.json" || got.CanonicalSHA256 != digestBytes(canonical) || got.ProjectionRef != projection || got.ProjectionSchema != "generation/semantic-framing-questions-v1.shared.schema.json" || got.ProjectionSHA256 != digestBytes(generated) || !bytes.Equal(got.ProjectionBytes, generated) {
			t.Fatalf("generation binding = %+v", got)
		}
		if err := ValidateGenerationContract(got, canonical); err != nil {
			t.Fatal(err)
		}
		got.ProjectionBytes[0] ^= 1
		again, err := GenerationContractFor(artifact)
		if err != nil || !bytes.Equal(again.ProjectionBytes, generated) {
			t.Fatal("projection bytes were shared", err)
		}
	})
	t.Run("family_context", func(t *testing.T) {
		got, err := ModelCallContextFor(Profile{}, artifact)
		if err != nil || got != context {
			t.Fatalf("context = %q, %v", got, err)
		}
		pair, err := GenerationContractForContext(artifact, context)
		if err != nil || pair.ProjectionRef != projection {
			t.Fatalf("pair = %+v, %v", pair, err)
		}
		for _, foreign := range []string{ContextReview, "framing_unit_factor.v1", ContextProblemCounsel, "framing_question_generation.v2"} {
			if _, err := GenerationContractForContext(artifact, foreign); err == nil {
				t.Fatalf("accepted foreign context %q", foreign)
			}
		}
		if _, err := GenerationContractForContext("chorus-review.unit-factor-payload.v1", context); err == nil {
			t.Fatal("compiler artifact acquired the Questions context")
		}
	})
	t.Run("policy", func(t *testing.T) {
		got, data, digest, err := SemanticPolicyForContext(context)
		if err != nil || !reflect.DeepEqual(got, wantPolicy) || !bytes.Equal(data, policyBytes) || digest != "sha256:"+digestBytes(policyBytes) {
			t.Fatalf("policy = %+v, %s, %s, %v", got, data, digest, err)
		}
	})
	t.Run("binding", func(t *testing.T) {
		got, err := ModelCallContractForArtifact(context, artifact)
		if err != nil {
			t.Fatal(err)
		}
		if got.BindingRef != "semantic-framing-questions-binding.v1" || got.ContextRef != context || got.ArtifactType != artifact || got.CanonicalDecoderRef != "semantic-framing-questions-canonical-decoder.v1" || got.ProjectionRef != projection || got.SemanticValidatorRef != wantPolicy.ValidatorRef || got.SemanticPolicyRef != wantPolicy.PolicyRef || got.SemanticPolicySHA256 != "sha256:"+digestBytes(policyBytes) || !bytes.Equal(got.SemanticPolicyBytes, policyBytes) || !reflect.DeepEqual(got.AdmissiblePromptKinds, []string{"focus", "stage-prompt", "response-authority"}) {
			t.Fatalf("binding = %+v", got)
		}
		plain, err := ModelCallContractFor(context)
		if err != nil || !reflect.DeepEqual(plain, got) {
			t.Fatal("context and artifact binding differ", err)
		}
		if _, err := ModelCallContractForArtifact(context, "chorus-review.unit-factor-payload.v1"); err == nil {
			t.Fatal("Questions binding accepted compiler artifact")
		}
	})
	t.Run("persona_neutral_instructions", func(t *testing.T) {
		content := []byte("selected instruction")
		for kind, identity := range map[string]string{"focus": "selected-focus", "stage-prompt": "framing-question-generation-v1", "response-authority": "submit-chorus-result-authority.v1"} {
			if !PromptComponentAdmittedV3(context, kind, identity, content) {
				t.Errorf("refused %s", kind)
			}
			if PromptComponentAdmittedV3(context, kind, identity, nil) || PromptComponentAdmittedV3(context, kind, "", content) {
				t.Errorf("accepted empty %s operand", kind)
			}
		}
		for kind, identity := range map[string]string{
			"persona": "persona-instruction-v1", "profile-review": "review-instruction",
			"role-instruction": "role-instruction:generalist@sha256:" + digestBytes(content),
			"unknown":          "unknown",
		} {
			if PromptComponentAdmittedV3(context, kind, identity, content) {
				t.Errorf("accepted donor or unknown instruction %s", kind)
			}
		}
		if PromptComponentAdmittedV3(context, "response-authority", "unknown", content) {
			t.Fatal("accepted unknown submission authority")
		}
	})
	t.Run("target_projection", func(t *testing.T) {
		if !knownProjectionRef(projection) || knownProjectionRef(projection+"-unknown") || knownProjectionRef(artifact) {
			t.Fatal("Questions target projection recognition differs")
		}
	})
	t.Run("submission_enforcement", func(t *testing.T) {
		for _, target := range []ResolvedTarget{{WiringKind: "in_process_fixture"}, {WiringKind: "mcp_stdio", Model: "offline-test"}, {WiringKind: "pi_extension", Model: "offline-test"}} {
			got, err := GenerationEnforcementFor(target, artifact)
			if err != nil || got != EnforcementSubmissionTool {
				t.Errorf("enforcement for %s = %s, %v", target.WiringKind, got, err)
			}
		}
		if _, err := GenerationEnforcementFor(ResolvedTarget{WiringKind: "unknown"}, artifact); err == nil {
			t.Fatal("accepted unknown executor")
		}
	})
	t.Run("active_inventory", func(t *testing.T) {
		entries, err := ActiveResponseSchemaInventory()
		if err != nil {
			t.Fatal(err)
		}
		found := 0
		for _, entry := range entries {
			if entry.ContextRef != context {
				continue
			}
			found++
			if entry.ArtifactType != artifact || entry.ProjectionRef != projection || !bytes.Equal(entry.CanonicalBytes, canonical) || !bytes.Equal(entry.ProjectionBytes, generated) || len(entry.ProjectionObligations) == 0 {
				t.Fatalf("inventory = %+v", entry)
			}
		}
		if found != 1 || !slices.Contains(ActiveModelCallContexts(), context) {
			t.Fatalf("Questions inventory entries = %d", found)
		}
	})
}
