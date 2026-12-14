package catalog

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"testing"
)

type parityBehaviorManifest struct {
	ManifestSchema string `json:"manifest_schema"`
	LiveActivity   struct {
		HostProcesses   int `json:"host_processes"`
		ProviderCalls   int `json:"provider_calls"`
		CredentialReads int `json:"credential_reads"`
		NetworkRequests int `json:"network_requests"`
	} `json:"live_activity"`
	Contexts         []parityContextOwner `json:"contexts"`
	StructuralOwners []struct {
		Context  string   `json:"context"`
		Path     string   `json:"path"`
		Keywords []string `json:"keywords"`
		Owner    string   `json:"owner"`
	} `json:"structural_owners"`
}

type parityContextOwner struct {
	ContextRef             string                  `json:"context_ref"`
	BindingRef             string                  `json:"binding_ref"`
	PromptSelector         string                  `json:"prompt_selector"`
	CanonicalSchemaRef     string                  `json:"canonical_schema_ref"`
	CanonicalSHA256        string                  `json:"canonical_sha256"`
	CanonicalDecoderRef    string                  `json:"canonical_decoder_ref"`
	ProjectionRef          string                  `json:"projection_ref"`
	GenerationSchemaSHA256 string                  `json:"generation_schema_sha256"`
	SemanticValidatorRef   string                  `json:"semantic_validator_ref"`
	SemanticPolicyRef      string                  `json:"semantic_policy_ref"`
	SemanticPolicySHA256   string                  `json:"semantic_policy_sha256"`
	Fixtures               []parityBehaviorFixture `json:"fixtures"`
}

type parityBehaviorFixture struct {
	ID      string `json:"id"`
	Outcome string `json:"outcome"`
}

func readParityManifest(t *testing.T) parityBehaviorManifest {
	t.Helper()
	data, err := os.ReadFile("../../testdata/response-contract-parity/behavior-manifest-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != "6afc977a043604b610d5a102c29cef55c441b248f3d60e424f7576693579e8dd" {
		t.Fatal("behavior manifest changed without advancing its golden identity")
	}
	var manifest parityBehaviorManifest
	if err = json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	return manifest
}

func expectedPromptSelector(context string) string {
	switch context {
	case ContextReview:
		return "review-composition"
	case ContextGrouping:
		return "profile.grouping"
	case ContextFramingBallot:
		return "profile.framing_ballot"
	case ContextOptionCandidatesImplicit, ContextOptionCandidatesGeneral:
		return "profile.option_generation"
	case ContextOptionCandidatesAssigned:
		return "profile.option_generation_assigned"
	case ContextOptionEvaluations:
		return "profile.option_evaluation"
	}
	return ""
}

func validateParityOwner(row parityContextOwner) error {
	binding, err := ModelCallContractFor(row.ContextRef)
	if err != nil {
		return err
	}
	generation, err := GenerationContractForContext(binding.ArtifactType, row.ContextRef)
	if err != nil {
		return err
	}
	_, _, policyDigest, err := SemanticPolicyForContext(row.ContextRef)
	if err != nil {
		return err
	}
	if row.BindingRef != binding.BindingRef {
		return errors.New("binding_ref")
	}
	if row.PromptSelector != expectedPromptSelector(row.ContextRef) {
		return errors.New("prompt_selector")
	}
	if row.CanonicalSchemaRef != binding.ArtifactType {
		return errors.New("canonical_schema_ref")
	}
	if row.CanonicalSHA256 != "sha256:"+generation.CanonicalSHA256 {
		return errors.New("canonical_sha256")
	}
	if row.CanonicalDecoderRef != binding.CanonicalDecoderRef {
		return errors.New("canonical_decoder_ref")
	}
	if row.ProjectionRef != binding.ProjectionRef {
		return errors.New("projection_ref")
	}
	if row.GenerationSchemaSHA256 != "sha256:"+generation.ProjectionSHA256 {
		return errors.New("generation_schema_sha256")
	}
	if row.SemanticValidatorRef != binding.SemanticValidatorRef {
		return errors.New("semantic_validator_ref")
	}
	if row.SemanticPolicyRef != binding.SemanticPolicyRef {
		return errors.New("semantic_policy_ref")
	}
	if row.SemanticPolicySHA256 != policyDigest {
		return errors.New("semantic_policy_sha256")
	}
	return nil
}

func TestBehaviorManifestPinsEveryContextOwnerAndFixtureIdentity(t *testing.T) {
	manifest := readParityManifest(t)
	if manifest.ManifestSchema != "chorus-review.response-contract-behavior-manifest.v1" || manifest.LiveActivity.HostProcesses != 0 || manifest.LiveActivity.ProviderCalls != 0 || manifest.LiveActivity.CredentialReads != 0 || manifest.LiveActivity.NetworkRequests != 0 || len(manifest.Contexts) != 7 {
		t.Fatalf("manifest identity/live boundary=%#v", manifest)
	}
	fixtureDigests := map[string]string{
		ContextReview: "8f200824e36e0a2ca6dae3ec76af78996ec860f7fb8cde659773bfe34c5eb493", ContextGrouping: "3dd73cb52b7c02414903044082699cc24c6901b2012d274efab24ed0fbcb4288",
		ContextFramingBallot: "0543d5ea9fe75decd0b2dae3910cf02c2a91bce06d4e472aaa10f37851b82d97", ContextOptionCandidatesImplicit: "7cc5d3aad81b3855a649dae78c8024b6b5d35c74e36291598b40d7183af5492e",
		ContextOptionCandidatesGeneral: "2fcdb0720c1a3abce19fc42deaacdefc509a2b9698704e939723698725068026", ContextOptionCandidatesAssigned: "2ab893fc04633289bcdf087a671ccf8594b33cb4129a407123a37f82d6605968",
		ContextOptionEvaluations: "310ad9738b91e7df05d973a0f9b2e6497a778314d7709dd822c4ec38dcf62297",
	}
	seen := map[string]bool{}
	for _, row := range manifest.Contexts {
		if err := validateParityOwner(row); err != nil {
			t.Fatalf("%s: %v", row.ContextRef, err)
		}
		for _, fixture := range row.Fixtures {
			if fixture.ID == "" || (fixture.Outcome != "accepted" && fixture.Outcome != "rejected") {
				t.Fatalf("%s invalid fixture=%#v", row.ContextRef, fixture)
			}
		}
		data, _ := json.Marshal(row.Fixtures)
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != fixtureDigests[row.ContextRef] {
			t.Fatalf("%s behavior fixtures changed under stale decoder/validator identity", row.ContextRef)
		}
		seen[row.ContextRef] = true
	}
	for _, context := range []string{ContextReview, ContextGrouping, ContextFramingBallot, ContextOptionCandidatesImplicit, ContextOptionCandidatesGeneral, ContextOptionCandidatesAssigned, ContextOptionEvaluations} {
		if !seen[context] {
			t.Fatalf("missing context owner %s", context)
		}
	}
}

func TestWeakerProjectionLedgerClosed(t *testing.T) {
	data, err := os.ReadFile("../../testdata/response-contract-parity/behavior-manifest-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Weaker []struct{ ID, Keyword string } `json:"weaker_projection_exceptions"`
	}
	if err = json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	if len(manifest.Weaker) != 26 {
		t.Fatalf("weaker exceptions=%d, want 26", len(manifest.Weaker))
	}
	for _, exception := range manifest.Weaker {
		if exception.Keyword == "required" {
			t.Fatalf("required relaxation in closed ledger: %s", exception.ID)
		}
	}
	if _, err = ActiveResponseSchemaInventory(); err != nil {
		t.Fatalf("active required-path inclusion: %v", err)
	}
}

func TestStructurallyExpressibleLimitsHaveEnumeratedOwners(t *testing.T) {
	manifest := readParityManifest(t)
	if len(manifest.StructuralOwners) != 6 {
		t.Fatalf("structural owner rows=%d", len(manifest.StructuralOwners))
	}
	for _, context := range []string{ContextOptionCandidatesImplicit, ContextOptionCandidatesGeneral, ContextOptionCandidatesAssigned} {
		contract, err := GenerationContractForContext(OptionCandidatesArtifactType, context)
		if err != nil {
			t.Fatal(err)
		}
		var schema map[string]any
		if err = json.Unmarshal(contract.ProjectionBytes, &schema); err != nil {
			t.Fatal(err)
		}
		candidates := schema["properties"].(map[string]any)["candidates"].(map[string]any)
		policy, _, _, _ := SemanticPolicyForContext(context)
		if int(candidates["minItems"].(float64)) != *policy.MinimumCandidates || int(candidates["maxItems"].(float64)) != *policy.MaximumCandidates {
			t.Fatalf("%s projection/policy cardinality mismatch", context)
		}
	}
	canonical, _ := os.ReadFile("../../schemas/v4-framing-ballot-response-v1.schema.json")
	var schema map[string]any
	_ = json.Unmarshal(canonical, &schema)
	properties := schema["properties"].(map[string]any)
	framing, _ := GenerationContractForContext(FramingBallotArtifactType, ContextFramingBallot)
	var projected map[string]any
	_ = json.Unmarshal(framing.ProjectionBytes, &projected)
	projectedProperties := projected["properties"].(map[string]any)
	if int(properties["positions"].(map[string]any)["maxItems"].(float64)) != 1000 || int(projectedProperties["positions"].(map[string]any)["maxItems"].(float64)) != 1000 || int(properties["boundary_amendments"].(map[string]any)["maxItems"].(float64)) != MaxBoundaryAmendmentsCeiling || int(projectedProperties["boundary_amendments"].(map[string]any)["maxItems"].(float64)) != MaxBoundaryAmendmentsCeiling {
		t.Fatal("Framing Ballot projection/canonical cardinality owner drift")
	}
	profilesData, err := os.ReadFile("../../packaging/assets/user-config-seed/profiles.yaml")
	if err != nil {
		t.Fatal(err)
	}
	profiles, err := DecodeProfileCatalogV4(profilesData, SemanticSourceUser)
	if err != nil {
		t.Fatal(err)
	}
	for _, profile := range profiles.Profiles {
		if profile.FramingChorus != nil {
			if profile.FramingChorus.MemberBallotLimits.MaxBoundaryAmendments != MaxBoundaryAmendmentsCeiling || profile.FramingChorus.MemberBallotLimits.MaxMajorEffortSelections != 2 {
				t.Fatalf("%s ballot limits=%#v", profile.ProfileID, profile.FramingChorus.MemberBallotLimits)
			}
			changed, framing := profile, *profile.FramingChorus
			changed.FramingChorus = &framing
			changed.FramingChorus.MemberBallotLimits.MaxBoundaryAmendments = 0
			if validateProfileV3(changed, SemanticSourceUser) == nil {
				t.Fatalf("%s mismatched projection/profile limit admitted", profile.ProfileID)
			}
		}
	}
}
