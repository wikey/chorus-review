package catalog

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"testing"

	productschema "github.com/wikey/chorus-review/schemas"
)

// The simplified Problem Counsel family is pinned by its literal closed-registry
// identities so this witness compiles before the registry maps name it, and the
// exact digests are derived from the frozen schema pair and the canonical policy
// bytes rather than hand-copied values.
const (
	problemCounselArtifact   = "chorus-review.problem-counsel.v2"
	problemCounselContext    = "framing_problem_counsel.v2"
	problemCounselProjection = "problem-counsel-v2-shared"
	problemCounselBinding    = "problem-counsel-binding.v2"
	problemCounselDecoder    = "problem-counsel-canonical-decoder.v2"
	problemCounselValidator  = "problem-counsel-semantic-validator.v2"
	problemCounselPolicy     = "problem-counsel-policy.v2"
)

func problemCounselSchemaPair(t *testing.T) (canonical, projection []byte) {
	t.Helper()
	canonical, err := productschema.Read("problem-counsel-v2.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	projection, err = productschema.Read("generation/problem-counsel-v2.shared.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	return canonical, projection
}

func problemCounselExpectedPolicy() SemanticPolicy {
	return SemanticPolicy{PolicySchema: SemanticPolicySchemaV1, PolicyRef: problemCounselPolicy, ContextRef: problemCounselContext, ValidatorRef: problemCounselValidator, RuleClasses: []string{"complete_finding_partition", "known_finding_refs", "unique_local_refs", "nonempty_item_finding_coverage", "per_role_priority_value_limits", "bundle_members_bound", "distinct_bundle_members", "bundle_member_minimum"}}
}

func Test051CounselContractBindings(t *testing.T) {
	canonical, projection := problemCounselSchemaPair(t)
	expectedPolicy, err := json.Marshal(problemCounselExpectedPolicy())
	if err != nil {
		t.Fatal(err)
	}

	t.Run("generation contract", func(t *testing.T) {
		contract, err := GenerationContractFor(problemCounselArtifact)
		if err != nil {
			t.Fatalf("problem counsel artifact lacks a closed generation binding (canonical digest %s, projection digest %s): %v", digestBytes(canonical), digestBytes(projection), err)
		}
		if contract.ArtifactType != problemCounselArtifact || contract.CanonicalSchema != "problem-counsel-v2.schema.json" || contract.CanonicalSHA256 != digestBytes(canonical) || contract.ProjectionRef != problemCounselProjection || contract.ProjectionSchema != "generation/problem-counsel-v2.shared.schema.json" || contract.ProjectionSHA256 != digestBytes(projection) || !bytes.Equal(contract.ProjectionBytes, projection) {
			t.Fatalf("problem counsel generation contract=%#v", contract)
		}
		if err := ValidateGenerationContract(contract, canonical); err != nil {
			t.Fatalf("frozen canonical bytes do not match the closed binding: %v", err)
		}
		if _, err := GenerationContractFor("chorus-review.problem-counsel.v3"); err == nil {
			t.Fatal("unknown problem counsel artifact acquired a generation projection")
		}
	})

	t.Run("context selection", func(t *testing.T) {
		profile := Profile{ProfileID: "counsel-profile", FramingChorus: &FramingChorus{GroupingRole: "generalist", Size: 1, RequiredRoles: []string{"generalist"}}}
		context, err := ModelCallContextFor(profile, problemCounselArtifact)
		if err != nil || context != problemCounselContext {
			t.Fatalf("configured-chorus problem counsel context=%q err=%v", context, err)
		}
		if context, err := ModelCallContextFor(Profile{ProfileID: "review-only"}, problemCounselArtifact); err == nil || context != "" {
			t.Fatalf("problem counsel context without configured chorus=%q err=%v", context, err)
		}
		pair, err := GenerationContractForContext(problemCounselArtifact, problemCounselContext)
		if err != nil || pair.ProjectionRef != problemCounselProjection || !bytes.Equal(pair.ProjectionBytes, projection) {
			t.Fatalf("problem counsel context generation pair=%#v err=%v", pair, err)
		}
		if _, err := GenerationContractForContext(problemCounselArtifact, "framing_counsel.v1"); err == nil {
			t.Fatal("problem counsel projection resolved under the old counsel context")
		}
		if _, err := GenerationContractForContext("chorus-review.role-portfolio-payload.v1", problemCounselContext); err == nil {
			t.Fatal("old counsel projection resolved under the problem counsel context")
		}
	})

	t.Run("policy identity", func(t *testing.T) {
		policy, data, digest, err := SemanticPolicyForContext(problemCounselContext)
		if err != nil {
			t.Fatalf("problem counsel context lacks a closed policy identity (canonical digest sha256:%s): %v", digestBytes(expectedPolicy), err)
		}
		if !bytes.Equal(data, expectedPolicy) || digest != "sha256:"+digestBytes(data) || !reflect.DeepEqual(policy, problemCounselExpectedPolicy()) {
			t.Fatalf("problem counsel policy=%#v data=%s digest=%q", policy, data, digest)
		}
		if _, _, _, err := SemanticPolicyForContext("framing_problem_counsel.v3"); err == nil {
			t.Fatal("unknown problem counsel context acquired a policy")
		}
	})

	t.Run("model call binding", func(t *testing.T) {
		binding, err := ModelCallContractFor(problemCounselContext)
		if err != nil {
			t.Fatalf("problem counsel context lacks a closed model-call binding: %v", err)
		}
		if binding.BindingRef != problemCounselBinding || binding.ContextRef != problemCounselContext || binding.ArtifactType != problemCounselArtifact || binding.CanonicalDecoderRef != problemCounselDecoder || binding.ProjectionRef != problemCounselProjection || binding.SemanticValidatorRef != problemCounselValidator || binding.SemanticPolicyRef != problemCounselPolicy || binding.SemanticPolicySHA256 != "sha256:"+digestBytes(expectedPolicy) || !bytes.Equal(binding.SemanticPolicyBytes, expectedPolicy) {
			t.Fatalf("problem counsel binding=%#v", binding)
		}
		if !reflect.DeepEqual(binding.AdmissiblePromptKinds, []string{"persona", "focus", "role-instruction", "stage-prompt", "response-authority"}) {
			t.Fatalf("problem counsel admissible prompt kinds=%#v", binding.AdmissiblePromptKinds)
		}
		resolved, err := ModelCallContractForArtifact(problemCounselContext, problemCounselArtifact)
		if err != nil || !reflect.DeepEqual(resolved, binding) {
			t.Fatalf("problem counsel artifact family resolution=%#v err=%v", resolved, err)
		}
		if _, err := ModelCallContractForArtifact(problemCounselContext, "chorus-review.role-portfolio-payload.v1"); err == nil {
			t.Fatal("foreign artifact resolved under the problem counsel context")
		}
		if _, err := ModelCallContractForArtifact("framing_counsel.v1", problemCounselArtifact); err == nil {
			t.Fatal("problem counsel artifact resolved under the old counsel context")
		}
		if _, err := ModelCallContractFor("framing_problem_counsel.v3"); err == nil {
			t.Fatal("unknown problem counsel context acquired a binding")
		}
	})

	t.Run("own-role prompt kinds", func(t *testing.T) {
		content := []byte("counsel prompt component")
		sum := sha256.Sum256(content)
		roleIdentity := "role-instruction:generalist@sha256:" + hex.EncodeToString(sum[:])
		if !PromptComponentAdmittedV3(problemCounselContext, "persona", "persona-instruction@1.1.0", content) ||
			!PromptComponentAdmittedV3(problemCounselContext, "focus", "focus-implementation-readiness@1.3.0", content) ||
			!PromptComponentAdmittedV3(problemCounselContext, "role-instruction", roleIdentity, content) ||
			!PromptComponentAdmittedV3(problemCounselContext, "stage-prompt", "framing-problem-counsel-v1", content) ||
			!PromptComponentAdmittedV3(problemCounselContext, "response-authority", "submit-chorus-result-authority.v1", content) {
			t.Fatal("own-role problem counsel prompt kinds are not admissible")
		}
		if PromptComponentAdmittedV3(problemCounselContext, "profile-review", "plan-review-aria@1.1.0", content) ||
			PromptComponentAdmittedV3(problemCounselContext, "persona", "persona-instruction@1.1.0", nil) ||
			PromptComponentAdmittedV3(problemCounselContext, "role-instruction", roleIdentity, append(append([]byte{}, content...), ' ')) ||
			PromptComponentAdmittedV3(problemCounselContext, "response-authority", "submit-chorus-result-authority.v2", content) ||
			PromptComponentAdmittedV3(ContextReview, "stage-prompt", "framing-problem-counsel-v1", content) {
			t.Fatal("foreign or mutated problem counsel prompt kinds were admitted")
		}
	})

	t.Run("known projection", func(t *testing.T) {
		if !knownProjectionRef(problemCounselProjection) {
			t.Fatal("problem counsel projection is unknown to the closed target catalog")
		}
		if knownProjectionRef("problem-counsel-v2-shared-v3") || knownProjectionRef(problemCounselArtifact) {
			t.Fatal("foreign projection identities were recognized")
		}
		if knownProjectionRef("role-portfolio-payload-v1-shared") {
			t.Fatal("retired counsel projection retains closed recognition")
		}
	})

	t.Run("generation enforcement", func(t *testing.T) {
		fixture := ResolvedTarget{WiringKind: "in_process_fixture", Model: "fixture"}
		mcp := ResolvedTarget{WiringKind: "mcp_stdio", Provider: "openai-codex", API: "openai-codex-responses", Model: "gpt-6.1-sol"}
		for _, target := range []ResolvedTarget{fixture, mcp} {
			if got, err := GenerationEnforcementFor(target, problemCounselArtifact); err != nil || got != EnforcementSubmissionTool {
				t.Fatalf("%s problem counsel enforcement=%q err=%v", target.WiringKind, got, err)
			}
		}
		if _, err := GenerationEnforcementFor(mcp, "chorus-review.problem-counsel.v3"); err == nil {
			t.Fatal("unknown problem counsel artifact selected generation enforcement")
		}
	})

	t.Run("active schema inventory", func(t *testing.T) {
		inventory, err := ActiveResponseSchemaInventory()
		if err != nil {
			t.Fatalf("closed active schema inventory is not resolvable: %v", err)
		}
		for _, entry := range inventory {
			if entry.ContextRef != problemCounselContext {
				continue
			}
			if entry.ArtifactType != problemCounselArtifact || entry.CanonicalSchema != "problem-counsel-v2.schema.json" || entry.ProjectionRef != problemCounselProjection || entry.ProjectionSchema != "generation/problem-counsel-v2.shared.schema.json" || !bytes.Equal(entry.CanonicalBytes, canonical) || !bytes.Equal(entry.ProjectionBytes, projection) {
				t.Fatalf("problem counsel active schema inventory entry=%#v", entry)
			}
			return
		}
		t.Fatal("problem counsel context has no closed active schema inventory entry")
	})
}
