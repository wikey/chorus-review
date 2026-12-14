package catalog

import (
	"reflect"
	"strings"
	"testing"
)

func Test051RetiredModelCallFamiliesRefused(t *testing.T) {
	entries, err := ActiveResponseSchemaInventory()
	if err != nil {
		t.Fatal(err)
	}
	for _, family := range []struct{ context, artifact, projection string }{
		{"framing_single_proposal.v1", "chorus-review.single-framing-proposal-response.v1", "single-framing-proposal-response-v1-shared"},
		{"framing_counsel.v1", "chorus-review.role-portfolio-payload.v1", "role-portfolio-payload-v1-shared"},
		{"framing_unit_factor.v1", "chorus-review.unit-factor-payload.v1", "unit-factor-payload-v1-shared"},
		{"framing_unit_factor.v1", "chorus-review.unit-factor-payload.v2", "unit-factor-payload-v2-shared"},
	} {
		t.Run(family.artifact, func(t *testing.T) {
			if _, err := GenerationContractFor(family.artifact); err == nil {
				t.Error("retired artifact has a generation contract")
			}
			if _, err := GenerationContractForContext(family.artifact, family.context); err == nil {
				t.Error("retired family has a context-selected generation contract")
			}
			if _, err := ModelCallContractFor(family.context); err == nil {
				t.Error("retired context has a model-call binding")
			}
			if _, err := ModelCallContractForArtifact(family.context, family.artifact); err == nil {
				t.Error("retired family has an artifact-selected model-call binding")
			}
			if _, err := ModelCallContextFor(Profile{FramingChorus: &FramingChorus{Size: 1}}, family.artifact); err == nil {
				t.Error("retired artifact selects a profile context")
			}
			if _, _, _, err := SemanticPolicyForContext(family.context); err == nil {
				t.Error("retired context has a semantic policy")
			}
			if _, err := GenerationEnforcementFor(ResolvedTarget{WiringKind: "in_process_fixture"}, family.artifact); err == nil {
				t.Error("retired artifact selects generation enforcement")
			}
			if knownProjectionRef(family.projection) {
				t.Error("retired projection is recognized by target admission")
			}
			for _, entry := range entries {
				if entry.ContextRef == family.context || entry.ArtifactType == family.artifact || entry.ProjectionRef == family.projection {
					t.Errorf("retired family remains in the active schema inventory: %s", entry.ArtifactType)
				}
			}
			content := []byte("instruction")
			for kind, identity := range map[string]string{
				"persona": "persona", "focus": "focus", "profile-review": "review", "stage-prompt": "task",
				"role-instruction":   "role-instruction:generalist@sha256:" + digestBytes(content),
				"response-authority": "submit-chorus-result-authority.v1",
			} {
				if PromptComponentAdmittedV3(family.context, kind, identity, content) {
					t.Errorf("retired context admits %s", kind)
				}
			}
		})
	}
}

func Test051ModelCallArtifactLookupPreservesNativeBindings(t *testing.T) {
	for _, context := range []string{ContextReview, ContextFramingRawBallot, ContextProblemCounsel, ContextSemanticQuestions, ContextOptionCandidatesFramedGeneralV2, ContextOptionCandidatesFramedAssignedV2, ContextOptionEvaluationsV2} {
		t.Run(context, func(t *testing.T) {
			want, err := ModelCallContractFor(context)
			if err != nil {
				t.Fatal(err)
			}
			got, err := ModelCallContractForArtifact(context, want.ArtifactType)
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("artifact lookup changed the native binding: %+v %v", got, err)
			}
			if _, err := ModelCallContractForArtifact(context, "foreign-artifact"); err == nil || err.Error() != "model-call artifact differs from context" {
				t.Fatalf("artifact mismatch lost its refusal: %v", err)
			}
		})
	}
	if _, err := ModelCallContractForArtifact("unknown-context", ReviewArtifactType); err == nil || !strings.Contains(err.Error(), "unknown model-call context") {
		t.Fatalf("unknown context lost its refusal: %v", err)
	}
}
