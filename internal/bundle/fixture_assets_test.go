package bundle

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/normalize"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

type fixtureVectorContract struct {
	stem, canonical, projection, context string
}

var fixtureVectorContracts = []fixtureVectorContract{
	{"review-nonempty", "review-response-v1.schema.json", "generation/review-response-v1.shared-v2.schema.json", catalog.ContextReview},
	{"review-no-findings", "review-response-v1.schema.json", "generation/review-response-v1.shared-v2.schema.json", catalog.ContextReview},
	{"grouping-nonempty", "v4-grouping-response-v1.schema.json", "generation/v4-grouping-response-v1.shared.schema.json", catalog.ContextGrouping},
	{"framing-ballot-nonempty", "v4-framing-ballot-response-v1.schema.json", "generation/v4-framing-ballot-response-v1.shared.schema.json", catalog.ContextFramingBallot},
	{"option-candidates-implicit-nonempty", "v4-option-candidates-response-v1.schema.json", "generation/v4-option-candidates-implicit-v1.shared.schema.json", catalog.ContextOptionCandidatesImplicit},
	{"option-candidates-framed-general-nonempty", "v4-option-candidates-response-v1.schema.json", "generation/v4-option-candidates-framed-general-v1.shared.schema.json", catalog.ContextOptionCandidatesGeneral},
	{"option-candidates-framed-assigned-nonempty", "v4-option-candidates-response-v1.schema.json", "generation/v4-option-candidates-framed-assigned-v1.shared.schema.json", catalog.ContextOptionCandidatesAssigned},
	{"option-candidates-implicit-zero", "v4-option-candidates-response-v1.schema.json", "generation/v4-option-candidates-implicit-v1.shared.schema.json", catalog.ContextOptionCandidatesImplicit},
	{"option-evaluations-nonempty", "v4-option-evaluations-response-v1.schema.json", "generation/v4-option-evaluations-response-v1.shared.schema.json", catalog.ContextOptionEvaluations},
}

func TestManagedFixtureTargetAndGoldenVectorClosure(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	targetBytes, err := os.ReadFile(filepath.Join(root, "packaging/assets/fixture-target-catalog.yaml"))
	if err != nil || bytes.Contains(targetBytes, []byte(ManagedFixtureBehaviorV1)) {
		t.Fatalf("fixture catalog read/identity: %v", err)
	}
	targets, err := catalog.DecodeTargetCatalogV4ForSource(targetBytes, catalog.TargetCatalogSourceVerifiedFixture)
	if err != nil || len(targets.Clients) != 1 || targets.Clients[0].WiringKind != "in_process_fixture" || targets.Clients[0].ClientExecutablePath != "" || len(targets.Aliases) != 9 {
		t.Fatalf("fixture target catalog=%#v err=%v", targets, err)
	}
	available := map[string]bool{}
	for _, alias := range targets.Aliases {
		available[alias.Alias] = true
		if alias.Realization.Provider != "" || alias.Realization.API != "" {
			t.Fatalf("fixture alias carries provider authority: %#v", alias)
		}
	}
	profilesBytes, err := os.ReadFile(filepath.Join(root, "packaging/assets/managed-fixture/profiles.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	profiles, err := catalog.DecodeProfileCatalogV4(profilesBytes, catalog.SemanticSourceManagedFixture)
	if err != nil {
		t.Fatal(err)
	}
	focusesBytes, err := os.ReadFile(filepath.Join(root, "packaging/assets/managed-fixture/focuses.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	focuses, err := catalog.DecodeFocusCatalogV2(focusesBytes, catalog.SemanticSourceManagedFixture)
	if err != nil {
		t.Fatal(err)
	}
	for _, profile := range profiles.Profiles {
		for _, role := range profile.ReviewChorus.Roles {
			for _, target := range role.OrderedTargetAliases {
				if !available[target] {
					t.Fatalf("profile %s names absent fixture target %s", profile.ProfileID, target)
				}
			}
		}
	}

	directory := filepath.Join(root, "packaging/assets/managed-fixture-behavior-v1")
	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}
	var gotNames, wantNames []string
	for _, entry := range entries {
		if entry.IsDir() {
			t.Fatalf("fixture vector directory contains subdirectory %s", entry.Name())
		}
		gotNames = append(gotNames, entry.Name())
	}
	for _, vector := range fixtureVectorContracts {
		wantNames = append(wantNames, vector.stem+".request.json", vector.stem+".expected-output.json")
	}
	slices.Sort(gotNames)
	slices.Sort(wantNames)
	if !reflect.DeepEqual(gotNames, wantNames) {
		t.Fatalf("fixture vector inventory=%v want=%v", gotNames, wantNames)
	}

	requestSchema, err := jsonschema.NewCompiler().Compile(filepath.Join(root, "schemas/executor-request-v7.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, vector := range fixtureVectorContracts {
		t.Run(vector.stem, func(t *testing.T) {
			requestBytes := readFixtureAsset(t, directory, vector.stem+".request.json")
			outputBytes := readFixtureAsset(t, directory, vector.stem+".expected-output.json")
			requestValue := decodeJSONValue(t, requestBytes)
			if err := requestSchema.Validate(requestValue); err != nil {
				t.Fatalf("request schema: %v", err)
			}
			if _, err := request.DecodeExecutorRequestV7(requestBytes); err != nil {
				t.Fatalf("request runtime admission: %v", err)
			}
			assertFixtureRequestCatalogClosure(t, vector.stem, requestBytes, targetBytes, targets, profiles, focuses)
			assertFixtureRequestBindingClosure(t, requestBytes)
			requestObject := requestValue.(map[string]any)
			binding := requestObject["response_contract"].(map[string]any)["model_call_binding"].(map[string]any)
			if binding["context_ref"] != vector.context {
				t.Fatalf("context=%v want=%s", binding["context_ref"], vector.context)
			}
			outputValue := decodeJSONValue(t, outputBytes)
			for _, name := range []string{vector.canonical, vector.projection} {
				schema, err := jsonschema.NewCompiler().Compile(filepath.Join(root, "schemas", filepath.FromSlash(name)))
				if err != nil {
					t.Fatalf("output schema %s: %v", name, err)
				}
				if err := schema.Validate(outputValue); err != nil {
					t.Fatalf("output schema %s: %v", name, err)
				}
			}
		})
	}
}

func assertFixtureRequestBindingClosure(t *testing.T, data []byte) {
	t.Helper()
	var envelope request.ExecutorRequestV6
	if err := json.Unmarshal(data, &envelope); err != nil {
		t.Fatal(err)
	}
	binding := envelope.ResponseContract.ModelCallBinding
	if binding == nil || binding.BindingSchema != "chorus-review.model-call-context-binding.v2" {
		t.Fatal("fixture request lacks model-call binding v2")
	}
	contract := envelope.ResponseContract
	predecessorBinding := *binding
	predecessorBinding.BindingSchema = catalog.ModelCallContextBindingSchemaV1
	contract.ModelCallBinding = &predecessorBinding
	if err := request.ValidateResponseContract(contract, envelope.Target); err != nil {
		t.Fatalf("request v7 additive response contract is not exact over v6: %v", err)
	}
	wireKind := map[string]string{
		"persona": "persona", "focus": "focus", "role-instruction": "role-instruction",
		"profile-review": "review", "stage-prompt": "review", "response-authority": "response-authority",
	}
	parts := append(append([]request.PartV2{}, envelope.ReusablePrefixParts...), envelope.RequestSuffixParts...)
	var semanticBytes []byte
	for _, semantic := range binding.SemanticPromptParts {
		count := 0
		for _, part := range parts {
			if part.Kind == wireKind[semantic.Kind] && part.SemanticIdentity == semantic.Identity {
				count++
				semanticBytes = append(semanticBytes, part.Content...)
				if semantic.SHA256 != fixtureDigest(part.Content) {
					t.Fatalf("semantic prompt part %q digest mismatch", semantic.Kind)
				}
			}
		}
		if count != 1 {
			t.Fatalf("semantic prompt part %q has %d wire matches", semantic.Kind, count)
		}
	}
	partsBytes, err := json.Marshal(binding.SemanticPromptParts)
	if err != nil {
		t.Fatal(err)
	}
	if binding.SemanticPromptRef != fixtureDigest(partsBytes) || binding.SemanticPromptSHA256 != fixtureDigest(semanticBytes) {
		t.Fatal("semantic prompt aggregate identity mismatch")
	}
	var renderedPrefix, rendered []byte
	for _, part := range envelope.ReusablePrefixParts {
		renderedPrefix = append(renderedPrefix, part.Content...)
		rendered = append(rendered, part.Content...)
	}
	for _, part := range envelope.RequestSuffixParts {
		rendered = append(rendered, part.Content...)
	}
	if !bytes.Equal(renderedPrefix, envelope.RenderedReusablePrefix) || !bytes.Equal(rendered, envelope.RenderedRequest) {
		t.Fatal("rendered request bytes do not match ordered request parts")
	}
}

func fixtureDigest(data []byte) string {
	digest := sha256.Sum256(data)
	return fmt.Sprintf("sha256:%x", digest)
}

func assertFixtureRequestCatalogClosure(t *testing.T, name string, data, targetCatalogBytes []byte, targets catalog.TargetCatalog, profiles catalog.ProfileCatalogV4, focuses catalog.FocusCatalogV2) {
	t.Helper()
	if len(targetCatalogBytes) == 0 {
		t.Fatal("current fixture target catalog is absent")
	}
	var envelope struct {
		ProfileID                    string                 `json:"profile_id"`
		FocusID                      string                 `json:"focus_id"`
		RoleID                       string                 `json:"role_id"`
		Target                       catalog.ResolvedTarget `json:"target"`
		ResolvedTargetRef            store.ContentRef       `json:"resolved_target_ref"`
		CanonicalResponseContractRef store.ContentRef       `json:"canonical_response_contract_ref"`
		GenerationProjectionRef      store.ContentRef       `json:"generation_projection_ref"`
		ResponseAuthorityRef         store.ContentRef       `json:"response_authority_ref"`
		FixtureExecutionBinding      struct {
			TargetCatalogRef store.ContentRef `json:"target_catalog_ref"`
		} `json:"fixture_execution_binding"`
		ResponseContract   request.ResponseContract `json:"response_contract"`
		ConstructionRefs   []request.ArtifactRef    `json:"construction_input_refs"`
		Sources            []request.Source         `json:"sources"`
		RequestSuffixParts []request.PartV2         `json:"request_suffix_parts"`
	}
	if err := json.Unmarshal(data, &envelope); err != nil {
		t.Fatal(err)
	}
	var profile *catalog.ProfileV3
	for i := range profiles.Profiles {
		if profiles.Profiles[i].ProfileID == envelope.ProfileID {
			profile = &profiles.Profiles[i]
			break
		}
	}
	if profile == nil {
		t.Fatalf("%s names unknown profile %q", name, envelope.ProfileID)
	}
	roleFound := false
	for _, role := range profile.ReviewChorus.Roles {
		roleFound = roleFound || role.RoleID == envelope.RoleID
	}
	if !roleFound {
		t.Fatalf("%s role %q is absent from profile %q", name, envelope.RoleID, envelope.ProfileID)
	}
	focusFound := false
	for _, focus := range focuses.Focuses {
		focusFound = focusFound || focus.FocusID == envelope.FocusID
	}
	if !focusFound {
		t.Fatalf("%s names unknown focus %q", name, envelope.FocusID)
	}
	var alias *catalog.AliasRealization
	for i := range targets.Aliases {
		if targets.Aliases[i].Alias == envelope.Target.TargetRef {
			alias = &targets.Aliases[i]
			break
		}
	}
	if alias == nil {
		t.Fatalf("%s names unknown target alias %q", name, envelope.Target.TargetRef)
	}
	var client *inference.LaunchProfile
	for i := range targets.Clients {
		if targets.Clients[i].ClientRef == alias.Realization.ClientRef {
			client = &targets.Clients[i]
			break
		}
	}
	if client == nil {
		t.Fatalf("%s target alias lacks client", name)
	}
	clientDigest, err := inference.ProfileDigest(*client)
	if err != nil {
		t.Fatal(err)
	}
	wantTarget := catalog.ResolvedTarget{TargetRef: alias.Alias, ClientRef: client.ClientRef, WiringKind: client.WiringKind, Client: *client, ClientProfileSHA256: clientDigest, Provider: alias.Realization.Provider, Model: alias.Realization.Model, API: alias.Realization.API, SupportedProjectionRefs: append([]string{}, alias.Realization.SupportedProjectionRefs...), ModelOptions: alias.Realization.ModelOptions, Dispatch: alias.Realization.DispatchOptions}
	// The vector is a captured predecessor request. Fresh fixture aliases may
	// advertise additional v8 projections, but every historical projection
	// and every non-projection target field must retain its captured value.
	oldRefs := envelope.Target.SupportedProjectionRefs
	if len(wantTarget.SupportedProjectionRefs) < len(oldRefs) || !slices.Equal(wantTarget.SupportedProjectionRefs[:len(oldRefs)], oldRefs) {
		t.Fatalf("%s historical projection prefix differs from alias %q", name, envelope.Target.TargetRef)
	}
	wantTarget.SupportedProjectionRefs = append([]string{}, oldRefs...)
	if !reflect.DeepEqual(envelope.Target, wantTarget) {
		t.Fatalf("%s historical target differs outside added v8 projections from alias %q", name, envelope.Target.TargetRef)
	}
	targetBytes, err := json.Marshal(envelope.Target)
	if err != nil {
		t.Fatal(err)
	}
	projection := envelope.ResponseContract.GenerationProjection
	if projection == nil || envelope.ResolvedTargetRef != fixtureContentRef(targetBytes) || envelope.CanonicalResponseContractRef != fixtureContentRef(envelope.ResponseContract.CanonicalSchema) || envelope.GenerationProjectionRef != fixtureContentRef(projection.GenerationSchema) || envelope.ResponseAuthorityRef != fixtureContentRef([]byte(request.AuthorityInstruction)) || envelope.FixtureExecutionBinding.TargetCatalogRef != (store.ContentRef{BlobRef: "sha256:378598d857dcde7cfe50661669103849b77714e5d3397a83da185efd76e71cb0", ByteLength: 5996}) {
		t.Fatalf("%s request-local refs do not match exact captured bytes", name)
	}
	if len(envelope.ConstructionRefs) != 1 || envelope.ConstructionRefs[0].ArtifactType != "chorus-review.fixture-vector-input.v1" {
		t.Fatalf("%s construction vector ref mismatch", name)
	}
	var marker []byte
	if envelope.ResponseContract.ModelCallBinding.ContextRef == catalog.ContextReview {
		if len(envelope.Sources) != 1 {
			t.Fatalf("%s Review marker source cardinality mismatch", name)
		}
		marker = envelope.Sources[0].Content
	} else {
		if len(envelope.Sources) != 0 {
			t.Fatalf("%s downstream vector carries Review sources", name)
		}
		for _, part := range envelope.RequestSuffixParts {
			if part.Kind == request.PartKindSourceContent && strings.HasPrefix(part.PartRef, "stage-input:") {
				if marker != nil {
					t.Fatalf("%s downstream vector has duplicate stage inputs", name)
				}
				marker = part.Content
			}
		}
	}
	if marker == nil || envelope.ConstructionRefs[0].Content != fixtureContentRef(marker) {
		t.Fatalf("%s construction marker ref mismatch", name)
	}
}

func fixtureContentRef(data []byte) store.ContentRef {
	digest := sha256.Sum256(data)
	return store.ContentRef{BlobRef: fmt.Sprintf("sha256:%x", digest), ByteLength: int64(len(data))}
}

func TestUserConfigurationSeedTemplateIsCompleteAndTargetIsUnconfigured(t *testing.T) {
	root, _ := filepath.Abs("../..")
	seedRoot := filepath.Join(root, "packaging/assets/user-config-seed")
	template := readFixtureAsset(t, seedRoot, "config-template.yaml")
	configuration, err := catalog.DecodeRootConfigurationV1(template)
	if err != nil || configuration.ProfilesCatalog != "profiles.yaml" || configuration.FocusesCatalog != "focuses.yaml" || configuration.PromptsCatalog != "prompts.yaml" || configuration.TargetCatalog != "target-catalog.yaml" || configuration.StorageRoot == "" {
		t.Fatalf("seed root configuration=%#v err=%v", configuration, err)
	}
	target := readFixtureAsset(t, seedRoot, "target-catalog.yaml")
	if _, err := catalog.DecodeTargetCatalogV4ForSource(target, catalog.TargetCatalogSourceVerifiedFixture); err == nil {
		t.Fatal("intentionally unconfigured ordinary target seed became executable")
	}
}

func TestManagedFixtureGoldenOutputsPassTypedSemanticAdmission(t *testing.T) {
	root, _ := filepath.Abs("../..")
	directory := filepath.Join(root, "packaging/assets/managed-fixture-behavior-v1")
	findings := normalize.Result{Findings: []normalize.Finding{{StableFindingRef: "finding-000001", CanonicalizedFields: map[string]any{"finding_type": "defect", "severity": "medium"}}}}
	groupingResponse, err := deliberate.Decode[deliberate.GroupingResponse](readFixtureAsset(t, directory, "grouping-nonempty.expected-output.json"))
	if err != nil {
		t.Fatal(err)
	}
	grouping, err := deliberate.Group(findings, groupingResponse)
	if err != nil || len(grouping.Units) != 1 {
		t.Fatalf("grouping=%#v err=%v", grouping, err)
	}
	ballot, err := deliberate.Decode[deliberate.BallotResponse](readFixtureAsset(t, directory, "framing-ballot-nonempty.expected-output.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := deliberate.ValidateBallot(ballot, "radical_pragmatist", grouping.Units, 1, 1); err != nil {
		t.Fatal(err)
	}

	dimensions := []deliberate.Dimension{
		{DimensionRef: "dimension-000001", GroupRef: "group-000001", Kind: "shared_frame", Statement: "Custody remains exact.", EvidenceRefs: []string{"F-000001"}},
		{DimensionRef: "dimension-000002", GroupRef: "group-000001", Kind: "role_exclusive", Statement: "Validation remains strict.", EvidenceRefs: []string{"F-000001"}},
		{DimensionRef: "dimension-000003", GroupRef: "group-000001", Kind: "contested_disposition", Statement: "Evidence remains complete.", EvidenceRefs: []string{"F-000001"}},
	}
	sources := map[string]bool{"plan": true}
	implicitPolicy, _, _, _ := catalog.SemanticPolicyForContext(catalog.ContextOptionCandidatesImplicit)
	generalPolicy, _, _, _ := catalog.SemanticPolicyForContext(catalog.ContextOptionCandidatesGeneral)
	assignedPolicy, _, _, _ := catalog.SemanticPolicyForContext(catalog.ContextOptionCandidatesAssigned)
	implicit := decodeCandidates(t, directory, "option-candidates-implicit-nonempty.expected-output.json")
	if values, err := deliberate.ValidateImplicitCandidates(implicit, "group-000001", "generalist", 0, map[string]bool{"F-000001": true}, sources, implicitPolicy); err != nil || len(values) != 4 {
		t.Fatalf("implicit values=%d err=%v", len(values), err)
	}
	zero := decodeCandidates(t, directory, "option-candidates-implicit-zero.expected-output.json")
	if values, err := deliberate.ValidateImplicitCandidates(zero, "group-000001", "generalist", 0, map[string]bool{"F-000001": true}, sources, implicitPolicy); err != nil || len(values) != 0 {
		t.Fatalf("zero values=%d err=%v", len(values), err)
	}
	general := decodeCandidates(t, directory, "option-candidates-framed-general-nonempty.expected-output.json")
	if values, err := deliberate.ValidateCandidates(general, "group-000001", "systems_architect", 0, dimensions, sources, generalPolicy); err != nil || len(values) != 1 {
		t.Fatalf("general values=%d err=%v", len(values), err)
	}
	assigned := decodeCandidates(t, directory, "option-candidates-framed-assigned-nonempty.expected-output.json")
	assignedValues, err := deliberate.ValidateAssignedCandidates(assigned, "group-000001", "systems_architect", 0, dimensions, "dimension-000001", sources, assignedPolicy)
	if err != nil || len(assignedValues) != 2 {
		t.Fatalf("assigned values=%d err=%v", len(assignedValues), err)
	}
	evaluations, err := deliberate.Decode[deliberate.EvaluationResponse](readFixtureAsset(t, directory, "option-evaluations-nonempty.expected-output.json"))
	if err != nil {
		t.Fatal(err)
	}
	assignedValues[0].CandidateRef = "candidate-000001"
	if _, err := deliberate.ValidateEvaluations(evaluations, assignedValues[:1]); err != nil {
		t.Fatal(err)
	}
}

func readFixtureAsset(t *testing.T, root, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func decodeJSONValue(t *testing.T, data []byte) any {
	t.Helper()
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var value any
	if err := decoder.Decode(&value); err != nil {
		t.Fatal(err)
	}
	return value
}

func decodeCandidates(t *testing.T, directory, name string) deliberate.CandidateResponse {
	t.Helper()
	value, err := deliberate.Decode[deliberate.CandidateResponse](readFixtureAsset(t, directory, name))
	if err != nil {
		t.Fatal(err)
	}
	return value
}
