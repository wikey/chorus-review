package catalog

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path"
	"reflect"
	"slices"
	"strings"
	"testing"

	productschema "github.com/wikey/chorus-review/schemas"
)

// Test055CounselCapturedAssets witnesses the captured assets a v2 Counsel
// request is assembled from: the context binding's v2 policy with its bundle
// rule classes and role-local prompt kinds, the generation contract's pinned
// schema digests derived from the embedded schema pair, and the packaged
// prompt file the catalog maps to the Counsel prompt — byte-identical across
// every packaged source, so a captured request's prompt bytes cannot depend
// on which source a run installed. After capture the bytes are addressed, so
// changing or removing original configuration and prompt files cannot alter
// actual request bytes.
func Test055CounselCapturedAssets(t *testing.T) {
	t.Run("model_call_contract", func(t *testing.T) {
		contract, err := ModelCallContractFor(ContextProblemCounsel)
		if err != nil {
			t.Fatal(err)
		}
		if contract.ContextRef != ContextProblemCounsel || contract.ArtifactType != ProblemCounselArtifactType || contract.BindingRef != "problem-counsel-binding.v2" || contract.CanonicalDecoderRef != "problem-counsel-canonical-decoder.v2" || contract.SemanticValidatorRef != "problem-counsel-semantic-validator.v2" || contract.SemanticPolicyRef != "problem-counsel-policy.v2" {
			t.Fatalf("v2 Counsel contract identities changed: %+v", contract)
		}
		var policy SemanticPolicy
		if err := json.Unmarshal(contract.SemanticPolicyBytes, &policy); err != nil {
			t.Fatal(err)
		}
		for _, rule := range []string{"bundle_members_bound", "distinct_bundle_members", "bundle_member_minimum", "per_role_priority_value_limits"} {
			if !slices.Contains(policy.RuleClasses, rule) {
				t.Fatalf("contract lost the decision-space rule class %s: %v", rule, policy.RuleClasses)
			}
		}
		// The Counsel task is role-local: its prompt assembly admits this
		// role's recorded instruction beside the stage prompt, and never a
		// generated role position.
		instruction := []byte("captured role-local instruction")
		sum := sha256.Sum256(instruction)
		identity := "role-instruction:reviewer@sha256:" + hex.EncodeToString(sum[:])
		if !PromptComponentAdmittedV3(ContextProblemCounsel, "role-instruction", identity, instruction) {
			t.Fatal("role-local instruction is not admitted to Counsel prompt composition")
		}
		if PromptComponentAdmittedV3(ContextProblemCounsel, "role-instruction", identity, []byte("changed instruction")) {
			t.Fatal("an instruction whose content no longer matches its captured digest is admitted")
		}
		if PromptComponentAdmittedV3(ContextProblemCounsel, "profile-review", "plan-review-aria@1.1.0", instruction) {
			t.Fatal("review-stage prompt kinds are admitted to Counsel prompt composition")
		}
	})

	t.Run("generation_contract_bytes", func(t *testing.T) {
		canonical, err := productschema.Read("problem-counsel-v2.schema.json")
		if err != nil {
			t.Fatal(err)
		}
		projection, err := productschema.Read("generation/problem-counsel-v2.shared.schema.json")
		if err != nil {
			t.Fatal(err)
		}
		contract, err := GenerationContractFor(ProblemCounselArtifactType)
		if err != nil {
			t.Fatal(err)
		}
		// The pinned digests are derived from the embedded bytes a captured
		// request actually carries, so no live-file edit can shift them.
		if contract.CanonicalSHA256 != digestBytes(canonical) || contract.ProjectionSHA256 != digestBytes(projection) || !bytes.Equal(contract.ProjectionBytes, projection) {
			t.Fatalf("captured Counsel schema pins diverged from embedded bytes: %#v", contract)
		}
		if contract.ArtifactType != ProblemCounselArtifactType || contract.ProjectionRef != ProblemCounselProjectionRef {
			t.Fatalf("generation contract identity changed: %#v", contract)
		}
	})

	t.Run("packaged_prompt_bytes", func(t *testing.T) {
		read := func(path string) []byte {
			t.Helper()
			data, err := os.ReadFile(productPath(t, path))
			if err != nil {
				t.Fatal(err)
			}
			return data
		}
		roots := []struct {
			name, root string
			class      SemanticSourceClass
			suffix     string
		}{
			{"canonical", "config/review-semantics-source", SemanticSourceUser, ""},
			{"seed", "packaging/assets/user-config-seed", SemanticSourceUser, ""},
			{"managed", "packaging/assets/managed-fixture", SemanticSourceManagedFixture, "-fixture"},
		}
		var canonical []byte
		for _, source := range roots {
			t.Run(source.name, func(t *testing.T) {
				catalogBytes := read(source.root + "/prompts.yaml")
				catalogRows, err := DecodePromptCatalogV2(catalogBytes, source.class)
				if err != nil {
					t.Fatal(err)
				}
				found := ""
				wantFile := "prompts/framing-problem-counsel-v1.md"
				if source.suffix != "" {
					wantFile = "prompts/managed-fixture/framing-problem-counsel-v1.md"
				}
				for _, prompt := range catalogRows.Prompts {
					if prompt.PromptID == "framing-problem-counsel-v1"+source.suffix {
						found = prompt.File
					}
				}
				if found != wantFile {
					t.Fatalf("Counsel prompt catalog row changed: %q", found)
				}
				// The managed fixture's catalog rows carry the fixture prefix, but
				// the packaged file lives in the shared prompts directory.
				file := found
				if strings.HasPrefix(file, "prompts/managed-fixture/") {
					file = "prompts/" + path.Base(file)
				}
				prompt := read(source.root + "/" + file)
				// The revised decision-space prompt content is the packaged
				// asset; the three sources ship byte-identical copies so any
				// installed source captures the same prompt digest.
				if !strings.Contains(string(prompt), "resolution basis") || !strings.Contains(string(prompt), "bundle of at least two") {
					t.Fatal("packaged Counsel prompt lost the decision-space semantics")
				}
				if canonical == nil {
					canonical = prompt
				}
				if !bytes.Equal(prompt, canonical) {
					t.Fatalf("packaged Counsel prompt bytes differ across sources: %d vs %d", len(prompt), len(canonical))
				}
				// The profiles select exactly this prompt for Counsel.
				profiles, err := DecodeProfileCatalogV4(read(source.root+"/profiles.yaml"), source.class)
				if err != nil {
					t.Fatal(err)
				}
				for _, profile := range profiles.Profiles {
					if profile.FramingChorus == nil || profile.PromptRefs.FramingCounsel == nil || profile.PromptRefs.FramingCounsel.PromptID != "framing-problem-counsel-v1"+source.suffix {
						t.Fatalf("profile %s does not select the packaged Counsel prompt", profile.ProfileID)
					}
					if !reflect.DeepEqual(profile.FramingChorus.CounselPriorityLimits, map[string]int{"high": 2, "medium": 4, "low": 100}) {
						t.Fatalf("profile %s lost its captured priority ceilings: %+v", profile.ProfileID, profile.FramingChorus.CounselPriorityLimits)
					}
				}
			})
		}
	})
}
