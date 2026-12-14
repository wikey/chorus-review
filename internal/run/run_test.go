package run

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"
	productconfig "github.com/wikey/chorus-review/config"
	"github.com/wikey/chorus-review/internal/buildinfo"
	"github.com/wikey/chorus-review/internal/bundle"
	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/plansupport"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
	productschemas "github.com/wikey/chorus-review/schemas"
	"go.yaml.in/yaml/v3"
)

const testRunID = "55555555-5555-4555-8555-555555555555"

func TestMaterializePlanSupportKeepsAdmittedGuidanceBytes(t *testing.T) {
	storage, _, err := store.OpenWriter(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	exact := []byte("{ \"project_guidance_version\": 1 }\n")
	document := &plansupport.GuidanceDocument{ProjectGuidanceVersion: 1}
	wire, err := materializePlanSupport(storage, plansupport.Evaluation{ProjectGuidance: plansupport.Result{State: "present", Document: document, DocumentBytes: exact}})
	if err != nil || wire.ProjectGuidance.DocumentRef == nil {
		t.Fatalf("wire=%#v err=%v", wire, err)
	}
	stored, err := storage.ReadBlob(*wire.ProjectGuidance.DocumentRef)
	if err != nil || !bytes.Equal(stored, exact) {
		t.Fatalf("stored=%q err=%v", stored, err)
	}
}

func TestReviewRequestAuthorityAcceptsProjectGuidanceClosureVariants(t *testing.T) {
	helper := buildFixture(t)
	for _, tc := range []struct {
		name, adapter string
		content       []byte
		wantDerived   bool
		wantSources   int
	}{
		{name: "empty native", adapter: "cr-native", content: []byte("project_guidance_version: 1\nscope: fixture\nsources_consulted: []\narchitecture: []\nimplementation_patterns: []\ntest_runtime_constraints: []\nlimitations_and_unknowns: []\nunclassified_sections: []\n"), wantSources: 1},
		{name: "present speckit", adapter: "speckit", content: []byte("# Fixture Constitution\n\n## Architecture\nKeep captured boundaries.\n"), wantDerived: true, wantSources: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			prepared, _ := fixtureSelection(t, root, helper, "review")
			path := filepath.Join(prepared.SourceBaseDir, "guidance.md")
			if err := os.WriteFile(path, tc.content, 0o600); err != nil {
				t.Fatal(err)
			}
			prepared.Sources = append(prepared.Sources, catalog.MaterializedSource{SourceRef: "guidance", RequestAlias: "S2", ArtifactRole: "project-guidance-input", SelectionKind: "file", ConfiguredPath: "guidance.md", ReadPath: path, Content: tc.content})
			prepared.ProjectGuidance = &catalog.SupportBinding{Type: tc.adapter, SourceRef: "guidance"}
			result, err := (Service{}).Sing(context.Background(), newCurrentReviewFixture(t, filepath.Join(root, "storage"), prepared).Input)
			if err != nil {
				t.Fatal(err)
			}
			state := readRunState(t, *result.Run)
			storage := mustReader(t, *result.Run)
			resolution, err := readJSON[ConfigurationResolutionV8](storage, state.Configuration.Resolution.Content)
			if err != nil || ValidateConfigurationResolutionV8(resolution) != nil {
				t.Fatalf("captured first-emission resolution: %v", err)
			}
			if (resolution.ReviewConstructionBinding.ProjectGuidanceRef != nil) != tc.wantDerived {
				t.Fatalf("derived guidance ref=%#v", resolution.ReviewConstructionBinding.ProjectGuidanceRef)
			}
			var envelope request.ExecutorRequestV8
			for _, input := range state.Steps[0].Inputs {
				if input.ArtifactType == request.ExecutorRequestSchemaV8 {
					envelope, err = readJSON[request.ExecutorRequestV8](storage, input.Content)
					if err != nil {
						t.Fatal(err)
					}
					break
				}
			}
			if len(envelope.Sources) != tc.wantSources {
				t.Fatalf("request sources=%#v", envelope.Sources)
			}
		})
	}
}

func materializeTraceCaptureOrigins(t *testing.T, root string, input *SingInput, actualPaths ...[]string) {
	t.Helper()
	if os.Getenv("CHORUS_SC006_TRACE_ROOT") == "" {
		return
	}
	if input == nil {
		t.Fatal("trace capture requires its actual input")
	}
	if input.testPrepared == nil {
		if len(actualPaths) != 1 || len(actualPaths[0]) < 9 {
			t.Fatal("current trace fixture omitted actual capture-origin paths")
		}
		prefix := filepath.Join(root, "input") + string(filepath.Separator)
		bundleSeen := false
		for _, path := range actualPaths[0] {
			if !filepath.IsAbs(path) || !strings.HasPrefix(path, prefix) {
				t.Fatalf("current trace capture origin escaped controlled input root: %s", path)
			}
			bundleSeen = bundleSeen || path == input.Selection.ReviewBundlePath
		}
		if !bundleSeen {
			t.Fatal("current trace fixture omitted its actual review bundle")
		}
		return
	}
	for index := range input.testPrepared.CapturedInputs {
		captured := &input.testPrepared.CapturedInputs[index]
		path := captured.Origin.AbsolutePath
		if strings.HasPrefix(path, "/test/") {
			path = filepath.Join(root, "input", filepath.FromSlash(strings.TrimPrefix(path, "/test/")))
		}
		if path != filepath.Join(root, "input") && !strings.HasPrefix(path, filepath.Join(root, "input")+string(filepath.Separator)) {
			t.Fatalf("trace capture origin escaped controlled input root: %s", path)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, captured.Bytes, 0o600); err != nil {
			t.Fatal(err)
		}
		captured.Origin.AbsolutePath = path
	}
}

var (
	runTestManifestOnce  sync.Once
	runTestManifestBytes []byte
	runTestManifest      bundle.ManifestV2
	runTestManifestErr   error
)

func validRunTestManifest(t *testing.T) ([]byte, bundle.ManifestV2) {
	t.Helper()
	runTestManifestOnce.Do(func() {
		layoutBytes := productconfig.BundleLayoutV1()
		layout, err := bundle.DecodeLayout(layoutBytes)
		if err != nil {
			runTestManifestErr = err
			return
		}
		manifest := bundle.ManifestV2{
			Schema: bundle.ManifestSchemaV2, LayoutVersion: 1,
			Release:         buildinfo.Identity{Version: "v-test", Commit: strings.Repeat("c", 40), OperatingSystem: "linux", Architecture: "amd64"},
			InstalledAssets: bundle.InstalledAssetsV2{ManagedFixture: bundle.ManagedFixtureGroup{BehaviorIdentity: bundle.ManagedFixtureBehaviorV1}},
		}
		layoutSum := sha256.Sum256(layoutBytes)
		manifest.SourceLayoutSHA256 = fmt.Sprintf("%x", layoutSum)
		manifest.Members = append(manifest.Members, bundle.Member{Path: "bin/chorus-review", Kind: "binary", ByteLength: 1, Mode: "0755", SHA256: strings.Repeat("d", 64)})
		for _, item := range layout.Members {
			member := bundle.Member{Path: item.BundlePath, Kind: item.Kind, ByteLength: item.SourceByteLength, Mode: item.Mode, SHA256: item.SourceSHA256}
			manifest.Members = append(manifest.Members, member)
			switch {
			case strings.HasPrefix(item.BundlePath, "share/chorus-review/config/user-config-seed/") || strings.HasPrefix(item.BundlePath, "share/chorus-review/prompts/user-config-seed/"):
				manifest.InstalledAssets.UserConfigurationSeed.Members = append(manifest.InstalledAssets.UserConfigurationSeed.Members, item.BundlePath)
			case strings.HasPrefix(item.BundlePath, "share/chorus-review/config/managed-fixture/") || strings.HasPrefix(item.BundlePath, "share/chorus-review/prompts/managed-fixture/") || strings.HasPrefix(item.BundlePath, "share/chorus-review/fixtures/managed-fixture-behavior-v1/"):
				manifest.InstalledAssets.ManagedFixture.Members = append(manifest.InstalledAssets.ManagedFixture.Members, item.BundlePath)
			case strings.HasPrefix(item.BundlePath, "share/chorus-review/"):
				manifest.InstalledAssets.RunnerContracts.Members = append(manifest.InstalledAssets.RunnerContracts.Members, item.BundlePath)
			}
		}
		bundle.SortMembers(manifest.Members)
		sort.Strings(manifest.InstalledAssets.UserConfigurationSeed.Members)
		sort.Strings(manifest.InstalledAssets.ManagedFixture.Members)
		sort.Strings(manifest.InstalledAssets.RunnerContracts.Members)
		runTestManifestBytes, err = json.MarshalIndent(manifest, "", "  ")
		if err == nil {
			runTestManifestBytes = append(runTestManifestBytes, '\n')
			runTestManifest, err = bundle.DecodeManifest(runTestManifestBytes)
		}
		runTestManifestErr = err
	})
	if runTestManifestErr != nil {
		t.Fatal(runTestManifestErr)
	}
	return append([]byte{}, runTestManifestBytes...), runTestManifest
}

func mustLegacyYAML(t *testing.T, value any) []byte {
	t.Helper()
	data, err := yaml.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestMaterializeDeliberationInputsUsesExactProfilePromptVersion(t *testing.T) {
	storage, _, err := store.OpenWriter(filepath.Join(t.TempDir(), "storage"))
	if err != nil {
		t.Fatal(err)
	}
	prompt := []byte("nonstandard option generation prompt\n")
	assets := &catalog.DeliberationAssets{
		Manifest: []byte("manifest\n"),
		Prompts:  map[string][]byte{"option-generation@2.0.0": prompt},
		Policy:   []byte("policy\n"),
		Schemas:  map[string][]byte{},
	}
	for _, name := range []string{"v4-grouping-response-v1.schema.json", "v4-framing-ballot-response-v1.schema.json", "v4-decision-frame-response-v1.schema.json", "v4-framing-interaction-facts-v1.schema.json", "v4-option-choice-facts-v1.schema.json", "v4-option-candidates-response-v1.schema.json", "v4-option-evaluations-response-v1.schema.json", "v4-option-choice-response-v1.schema.json", "v4-framing-record-v1.schema.json", "v4-decision-frame-v1.schema.json", "v4-dimension-brief-v1.schema.json", "v4-options-policy-v1.schema.json", "v4-options-record-v1.schema.json", "v4-option-choice-v1.schema.json", "v4-inference-attempt-v2.schema.json", "implementation-brief-v1.schema.json", "disposition-matrix-response-v1.schema.json", "disposition-matrix-v1.schema.json", "terminal-response-v1.schema.json", "implementation-disposition-facts-v1.schema.json", "terminal-response-facts-v1.schema.json", "assignment-recovery-facts-v1.schema.json", "assignment-recovery-response-v1.schema.json", "operator-stage-response-v1.schema.json", "model-call-admission-v1.schema.json", "interaction-brief-v2.schema.json", "cue-response-v2.schema.json"} {
		assets.Schemas[name] = []byte("{}\n")
	}
	content, err := storage.PutBlob(prompt)
	if err != nil {
		t.Fatal(err)
	}
	compiled := catalog.CompiledPrompt{PromptKind: catalog.PromptKindOptionGeneration, PromptID: "option-generation", PromptVersion: "2.0.0", Content: content, Pair: catalog.EncodePromptPair(catalog.PromptRef{PromptID: "option-generation", PromptVersion: "2.0.0"}), Bytes: prompt}
	inputs, err := materializeDeliberationInputs(storage, assets, []catalog.CompiledPrompt{compiled})
	if err != nil {
		t.Fatal(err)
	}
	const wantType = catalog.PromptContentArtifactType
	for _, input := range inputs {
		if input.ArtifactType != wantType {
			continue
		}
		if input.Content.ByteLength != int64(len(prompt)) || input.Content.ByteLength == 0 {
			t.Fatalf("prompt content ref = %#v", input.Content)
		}
		got, err := storage.ReadBlob(input.Content)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, prompt) {
			t.Fatalf("prompt bytes = %q, want %q", got, prompt)
		}
		return
	}
	t.Fatalf("missing materialized input %s: %#v", wantType, inputs)
}

func TestMaterializeDeliberationInputsRejectsMissingPromptMaterial(t *testing.T) {
	storage, _, err := store.OpenWriter(filepath.Join(t.TempDir(), "storage"))
	if err != nil {
		t.Fatal(err)
	}
	validRef := catalog.PromptRef{PromptID: "custom", PromptVersion: "2.0.0"}
	validBytes := []byte("prompt\n")
	validContent, err := storage.PutBlob(validBytes)
	if err != nil {
		t.Fatal(err)
	}
	valid := catalog.CompiledPrompt{PromptKind: catalog.PromptKindOptionGeneration, PromptID: validRef.PromptID, PromptVersion: validRef.PromptVersion, Content: validContent, Pair: catalog.EncodePromptPair(validRef), Bytes: validBytes}
	for name, tc := range map[string]struct {
		assets  *catalog.DeliberationAssets
		prompts []catalog.CompiledPrompt
	}{
		"pair": {
			assets:  &catalog.DeliberationAssets{Prompts: map[string][]byte{}},
			prompts: []catalog.CompiledPrompt{{PromptKind: catalog.PromptKindOptionGeneration, PromptID: "custom", Content: validContent, Pair: "bad", Bytes: validBytes}},
		},
		"bytes": {
			assets:  &catalog.DeliberationAssets{Prompts: map[string][]byte{"custom@2.0.0": {}}},
			prompts: []catalog.CompiledPrompt{func() catalog.CompiledPrompt { value := valid; value.Bytes = nil; return value }()},
		},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := materializeDeliberationInputs(storage, tc.assets, tc.prompts); err == nil || !strings.Contains(err.Error(), "prompt") {
				t.Fatalf("err=%v, want explicit prompt materialization failure", err)
			}
		})
	}
}

func TestSingStartsV2RunLogWithoutStateCache(t *testing.T) {
	root := t.TempDir()
	selection, _ := fixtureSelection(t, root, buildFixture(t), "review")
	fixture := newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection)
	input := fixture.Input
	result, err := (Service{NewID: func() (string, error) { return testRunID, nil }}).Sing(context.Background(), input)
	if err != nil || result.Run == nil {
		t.Fatalf("sing result=%+v err=%v", result, err)
	}
	storage, _, err := store.OpenReader(*result.Run)
	if err != nil {
		t.Fatal(err)
	}
	admitted, err := ReadReducedRunLogV2(storage, *result.Run)
	if err != nil || admitted.FirstUnreadable != nil || len(admitted.Entries) < 3 || admitted.Entries[0].Kind != "run_created" || admitted.Entries[1].Kind != "run_configured" || admitted.State.RunID != testRunID || admitted.State.LayoutGeneration != RunLocalLayoutGeneration || len(admitted.State.Calls) != len(selection.Roles) {
		t.Fatalf("initial v2 log incomplete: %+v err=%v", admitted, err)
	}
	state := stateFromReducedRunLogV2(admitted.State)
	review := stepByRef(&state, "review")
	if review == nil || len(review.Attempts) == 0 {
		t.Fatalf("expected Review attempts in active state: %+v", review)
	}
	attempts := 0
	for _, artifact := range review.Attempts {
		if artifact.ArtifactType != ReviewAttemptArtifactV3 {
			continue
		}
		attempt, err := readJSON[reviewAttemptWire](storage, artifact.Content)
		if err != nil {
			t.Fatal(err)
		}
		projected := admitted.State.Attempts[attempt.AttemptRef]
		if projected.Status != "complete" || projected.Request == nil || *projected.Request != attempt.RequestRef {
			t.Fatalf("Review attempt %s not recorded as completed from its authorized request: %+v", attempt.AttemptRef, projected)
		}
		attempts++
	}
	if attempts == 0 {
		t.Fatal("no Review attempt evidence to compare")
	}
	for _, removed := range []string{"state.yaml", "log.jsonl"} {
		if _, err := os.Lstat(filepath.Join(*result.Run, removed)); !os.IsNotExist(err) {
			t.Fatalf("retired member %s remains: %v", removed, err)
		}
	}
}

func TestSingCreatesRunBeforeFirstContentPublication(t *testing.T) {
	root := t.TempDir()
	storageRoot := filepath.Join(root, "storage")
	selection, _ := fixtureSelection(t, root, buildFixture(t), "review")
	input := newCurrentReviewFixture(t, storageRoot, selection).Input
	idFailure := errors.New("ID unavailable")
	_, err := (Service{NewID: func() (string, error) { return "", idFailure }}).Sing(context.Background(), input)
	if !errors.Is(err, idFailure) {
		t.Fatalf("ID failure = %v", err)
	}
	entries, readErr := os.ReadDir(storageRoot)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if len(entries) != 0 {
		t.Fatalf("failed run ID left a draft or durable run: %v", entries)
	}
}

func TestSingPublishesSeparatedEvidenceAndListenSurvivesSourceDeletion(t *testing.T) {
	root := t.TempDir()
	helper := buildFixture(t)
	selection, source := fixtureSelection(t, root, helper, "review")
	service := Service{Now: func() time.Time { return time.Unix(10, 0).UTC() }, NewID: func() (string, error) { return testRunID, nil }}
	fixture := newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection)
	result, err := service.Sing(context.Background(), fixture.Input)
	if err != nil {
		t.Fatal(err)
	}
	if result.Run == nil || filepath.Base(*result.Run) != testRunID || result.Interrupted || result.Outcome != "succeeded" || result.Status == nil || *result.Status != "terminal" || result.PendingInteraction != nil {
		t.Fatalf("result = %#v", result)
	}
	runPath := *result.Run
	if result.Log == nil || *result.Log != filepath.Join(runPath, store.RunLogV2Name) {
		t.Fatalf("result locators = %#v", result)
	}
	if err := os.Remove(source); err != nil {
		t.Fatal(err)
	}

	stateBytes, err := testProjectedStateBytes(runPath)
	if err != nil {
		t.Fatal(err)
	}
	// YAML here is only a test view of the admitted log projection.
	state, err := DecodeState(stateBytes)
	if err != nil {
		t.Fatal(err)
	}
	if state.Run.Status != "terminal" || len(state.Steps) != 2 || state.Steps[0].Status != "running" || state.PendingInteraction != nil || state.ReviewControl.CompletedReviewRef == nil || stepByRef(&state, "review_completion") == nil || stepByRef(&state, "review_completion").Status != "completed" {
		t.Fatalf("state = %#v", state)
	}
	if len(state.Steps[0].Attempts) < 5 || len(state.Steps[0].Outputs) != 2 {
		t.Fatalf("evidence refs not separated: %#v", state.Steps[0])
	}
	if err := validateState(state); err != nil {
		t.Fatalf("current log projection is invalid: %v", err)
	}
	reader, _, err := store.OpenReader(runPath)
	if err != nil {
		t.Fatal(err)
	}
	artifacts := append(append(append([]ArtifactRef{}, state.Steps[0].Inputs...), state.Steps[0].Attempts...), state.Steps[0].Outputs...)
	schemas := map[string]string{
		"chorus-review.configuration-resolution.v8": "../../schemas/configuration-resolution-v8.schema.json",
		"chorus-review.assignment.v1":               "../../schemas/assignment-v1.schema.json",
		"chorus-review.assignment-decision.v1":      "../../schemas/assignment-decision-v1.schema.json",
		"chorus-review.assignment-wave.v1":          "../../schemas/assignment-wave-v1.schema.json",
		"chorus-review.executor-request.v8":         "../../schemas/executor-request-v8.schema.json",
		"chorus-review.review-candidate.v1":         "../../schemas/review-candidate-v1.schema.json",
		"chorus-review.review-control-facts.v2":     "../../schemas/review-control-facts-v2.schema.json",
		"chorus-review.review-control-facts.v3":     "../../schemas/review-control-facts-v3.schema.json",
		"chorus-review.interaction-brief.v2":        "../../schemas/interaction-brief-v2.schema.json",
		"chorus-review.provider-content.v1":         "../../schemas/review-response-v1.schema.json",
		"chorus-review.review-parse-fact.v1":        "../../schemas/review-parse-fact-v1.schema.json",
		"chorus-review.review-attempt.v2":           "../../schemas/review-attempt-v2.schema.json",
		"chorus-review.review-attempt.v3":           "../../schemas/review-attempt-v3.schema.json",
		InferenceProcessArtifactV2:                  "../../schemas/inference-process-v2.schema.json",
		InferenceObservationArtifactV2:              "../../schemas/inference-observation-v2.schema.json",
		ModelCallAdmissionArtifactV1:                "../../schemas/model-call-admission-v1.schema.json",
	}
	var projectedAttempt reviewAttemptWire
	var projectedObservation wrapperFact
	for _, ref := range artifacts {
		data, err := reader.ReadBlob(ref.Content)
		if err != nil {
			t.Fatalf("missing %s: %v", ref.ArtifactType, err)
		}
		if ref.ArtifactType == InferenceObservationArtifactV2 {
			if err := json.Unmarshal(data, &projectedObservation); err != nil {
				t.Fatal(err)
			}
		}
		path := schemas[ref.ArtifactType]
		if path == "" {
			continue
		}
		var candidate any
		if err := json.Unmarshal(data, &candidate); err != nil {
			t.Fatalf("%s JSON: %v", ref.ArtifactType, err)
		}
		validateSchema(t, path, candidate)
		if ref.ArtifactType == ReviewAttemptArtifactV3 {
			if err := json.Unmarshal(data, &projectedAttempt); err != nil {
				t.Fatal(err)
			}
		}
	}
	if projectedAttempt.AttemptSchema != ReviewAttemptArtifactV3 || projectedAttempt.ExecutorKind != inference.WiringMCPStdio || projectedAttempt.ProjectionRef != "review-response-v1-shared-v2" || projectedAttempt.GenerationSchemaSHA256 != "sha256:1884372e476792e26c613cad94af37165a849fcdad9fc7780cf72f8a16454f01" || projectedAttempt.GenerationEnforcement != catalog.EnforcementSubmissionTool || projectedAttempt.GenerationContractRef == nil || projectedAttempt.GenerationTransformation == nil || projectedAttempt.GenerationTransformation.Name != "none" || projectedAttempt.GenerationTransformation.Observability != "submission_record" || projectedAttempt.SchemaSHA256 != "sha256:"+catalog.ReviewSchemaDigest || projectedAttempt.ContextRef != catalog.ContextReview || projectedAttempt.SemanticPolicyRef != "review-postcanonical-none.v1" || projectedAttempt.SemanticPolicyContentRef == nil || projectedAttempt.AdmissionFactRef == nil {
		t.Fatalf("projected attempt = %#v", projectedAttempt)
	}
	requestBytes, err := reader.ReadBlob(projectedAttempt.RequestRef)
	if err != nil {
		t.Fatal(err)
	}
	requestValue, err := request.DecodeExecutorRequestV8(requestBytes)
	if err != nil || requestValue.RequestSchema != request.ExecutorRequestSchemaV8 || requestValue.SchemaVersion != 8 || requestValue.Target.Client.ClientDeclaredControls == nil || requestValue.Target.Client.Environment != nil || requestValue.Target.Client.HermeticControls != nil {
		t.Fatalf("current request=%#v err=%v", requestValue, err)
	}
	if projectedAttempt.SemanticCacheKeyRef != nil || projectedAttempt.CacheRecordRef != nil || projectedAttempt.CachePublication != "" {
		t.Fatalf("current attempt retained cache authority: %#v", projectedAttempt)
	}
	admission, err := readJSON[ModelCallAdmissionV1](reader, *projectedAttempt.AdmissionFactRef)
	if err != nil || admission.Outcome != "accepted" || admission.Authorship != "provider" || admission.RequestRef != projectedAttempt.RequestRef || admission.DesignatedContentRef == nil || admission.StructuredValueRef == nil {
		t.Fatalf("admission=%#v err=%v", admission, err)
	}
	generationBytes, err := reader.ReadBlob(*projectedAttempt.GenerationContractRef)
	if err != nil {
		t.Fatal(err)
	}
	mapping, _ := catalog.GenerationContractFor(catalog.ReviewArtifactType)
	if !bytes.Equal(generationBytes, mapping.ProjectionBytes) {
		t.Fatal("attempt generation contract ref does not preserve exact projection bytes")
	}
	if projectedObservation.WrapperSchema != InferenceObservationArtifactV2 || projectedObservation.OperationOutcome != "succeeded" || projectedObservation.Availability != "provider_content" || projectedObservation.ExecutorKind != inference.WiringMCPStdio || projectedObservation.CanonicalSchemaSHA256 != "sha256:"+catalog.ReviewSchemaDigest || projectedObservation.ProjectionRef != "review-response-v1-shared-v2" || projectedObservation.GenerationEnforcement != catalog.EnforcementSubmissionTool || projectedObservation.DesignatedContentProvenance != "submission_record_arguments" {
		t.Fatalf("projected observation = %#v", projectedObservation)
	}
	log, err := os.ReadFile(filepath.Join(runPath, store.RunLogV2Name))
	if err != nil || !bytes.HasSuffix(log, []byte("\n")) {
		t.Fatalf("run log is not complete: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(runPath, "log.jsonl")); !os.IsNotExist(err) {
		t.Fatalf("retired observational log remains: %v", err)
	}

	human, warnings, err := Listen(runPath, "human")
	if err != nil || len(warnings) != 0 || !strings.Contains(string(human), "status: terminal (complete)") || !strings.Contains(string(human), "parse: accepted") {
		t.Fatalf("human listen = %q warnings=%v err=%v", human, warnings, err)
	}
	machine, _, err := Listen(runPath, "json")
	if err != nil {
		t.Fatal(err)
	}
	var view ListenView
	if err := json.Unmarshal(machine, &view); err != nil || view.Run != testRunID || len(view.SlotSummary) != 2 || view.SlotSummary[1].StepRef != "review_completion" || view.SlotSummary[1].Status != "completed" || view.SlotSummary[0].ParseState != "accepted" || view.SlotSummary[0].AdmissionOutcome != "accepted" || view.SlotSummary[0].ContextRef != catalog.ContextReview || view.SlotSummary[0].FindingCount != 1 || view.Review == nil || len(view.Review.RoleSelections) != 1 || view.Review.RoleSelections[0].AdmissionOutcome != "accepted" || view.Review.RoleSelections[0].SemanticPolicyRef != "review-postcanonical-none.v1" {
		t.Fatalf("JSON listen = %q, %#v, %v", machine, view, err)
	}
	if view.Source != runPath || view.Log != filepath.Join(runPath, store.RunLogV2Name) || len(view.EvidenceLocations) < 10 {
		t.Fatalf("JSON listen locators/evidence = %#v", view)
	}
	assertListenJSONShape(t, machine)
	if strings.Join(view.SlotSummary[0].AttemptTypes, "\x00") != ReviewAttemptArtifactV3 {
		t.Fatalf("listen reported non-current attempt identities: %#v", view.SlotSummary[0].AttemptTypes)
	}
	for _, location := range view.EvidenceLocations {
		if !filepath.IsAbs(location.Path) {
			t.Fatalf("relative evidence path: %#v", location)
		}
	}
}

func TestTargetCatalogListenIdentityTracksCapturedGeneration(t *testing.T) {
	storage, _, err := store.OpenWriter(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for want, body := range map[string][]byte{"chorus-review.target-catalog.v3": []byte("catalog_version: 3\n"), "chorus-review.target-catalog.v4": []byte("catalog_version: 4\n")} {
		ref, err := storage.PutBlob(body)
		if err != nil {
			t.Fatal(err)
		}
		if got := targetCatalogArtifactType(storage, ref); got != want {
			t.Fatalf("captured catalog identity=%q want=%q", got, want)
		}
	}
}

func assertListenJSONShape(t *testing.T, encoded []byte) {
	t.Helper()
	var root map[string]any
	if err := json.Unmarshal(encoded, &root); err != nil {
		t.Fatal(err)
	}
	assertKeys := func(label string, object map[string]any, want []string) {
		t.Helper()
		got := make([]string, 0, len(object))
		for key := range object {
			got = append(got, key)
		}
		sort.Strings(got)
		sort.Strings(want)
		if strings.Join(got, "\x00") != strings.Join(want, "\x00") {
			t.Fatalf("%s keys=%v want=%v", label, got, want)
		}
	}
	assertKeys("listen", root, []string{"schema_version", "source_kind", "source", "run", "revision", "status", "log", "selected_profile", "selected_focus", "recent_progress", "slot_summary", "review_summary", "review", "deliberation_summary", "pending_interaction", "terminal_disposition", "evidence_locations", "completeness", "source_count"})
	for _, key := range []string{"schema_version", "source_kind", "source", "run", "status", "log", "selected_profile", "selected_focus", "completeness"} {
		if _, ok := root[key].(string); !ok {
			t.Fatalf("listen %s type=%T", key, root[key])
		}
	}
	for _, key := range []string{"revision", "source_count"} {
		if _, ok := root[key].(float64); !ok {
			t.Fatalf("listen %s type=%T", key, root[key])
		}
	}
	for _, key := range []string{"recent_progress", "slot_summary", "evidence_locations"} {
		if _, ok := root[key].([]any); !ok {
			t.Fatalf("listen %s type=%T", key, root[key])
		}
	}
	assertKeys("deliberation_summary", root["deliberation_summary"].(map[string]any), []string{"framing_status", "framing_outcome", "framing_output", "last_completed_output_type", "options_status", "options_outcome", "options_frame", "selected_unit_count", "decision_frame", "option_choice", "implementation_brief", "implementation_report", "option_groups", "visible_candidates"})
	assertKeys("review_summary", root["review_summary"].(map[string]any), []string{"role_count", "selected_count", "provider_selected_count", "operator_selected_count", "min_successful_roles", "composition_satisfied", "operator_authority_used", "clean_provider_roster", "roster_frozen", "frozen_roles", "pending_role_count", "normalized_finding_count", "failed_slot_count"})
	assertKeys("review", root["review"].(map[string]any), []string{"role_selections"})
	if root["pending_interaction"] != nil {
		t.Fatal("completed Review-only listen invented an interaction")
	}
	terminal, ok := root["terminal_disposition"].(map[string]any)
	if !ok {
		t.Fatal("completed Review-only listen lacks its terminal disposition")
	}
	assertKeys("terminal_disposition", terminal, []string{"artifact_type", "content"})
	assertKeys("terminal_disposition.content", terminal["content"].(map[string]any), []string{"blob_ref", "byte_length"})
	locations := root["evidence_locations"].([]any)
	if len(locations) == 0 {
		t.Fatal("listen evidence locations empty")
	}
	for _, raw := range locations {
		location := raw.(map[string]any)
		assertKeys("evidence_location", location, []string{"artifact_type", "content", "path"})
		assertKeys("evidence_location.content", location["content"].(map[string]any), []string{"blob_ref", "byte_length"})
	}
	var containsKey func(any, string) bool
	containsKey = func(value any, wanted string) bool {
		switch typed := value.(type) {
		case map[string]any:
			for key, child := range typed {
				if key == wanted || containsKey(child, wanted) {
					return true
				}
			}
		case []any:
			for _, child := range typed {
				if containsKey(child, wanted) {
					return true
				}
			}
		}
		return false
	}
	for _, forbidden := range []string{"diagnostics", "cost", "tokens", "quota", "usage", "response_id", "provider_error", "running_identity", "version_self_description"} {
		if containsKey(root, forbidden) {
			t.Fatalf("listen added retired diagnostic/telemetry key %q", forbidden)
		}
	}
}

func TestUnknownWiringKindCannotDispatchSuccessorRequest(t *testing.T) {
	root := t.TempDir()
	helper := buildFixture(t)
	selection, _ := fixtureSelection(t, root, helper, "review")
	target := selection.Roles[0].Targets[0]
	target.WiringKind = "http_polling"
	target.Client.WiringKind = "http_polling"
	selection.Roles[0].Targets[0] = target
	selection.Target = target
	storageRoot := filepath.Join(root, "storage")
	_, err := (Service{Now: time.Now, NewID: func() (string, error) { return testRunID, nil }}).Sing(context.Background(), newCurrentReviewFixture(t, storageRoot, selection).Input)
	var preparation *catalog.PreparationError
	if !errors.As(err, &preparation) || preparation.Class != catalog.PreparationTargetFailed || preparation.InputKind != catalog.ConfigurationInputTargetCatalog || preparation.Cause == nil || !strings.Contains(preparation.Cause.Error(), "unknown wiring_kind") {
		t.Fatalf("unknown actual wiring did not fail its current target admission: %v", err)
	}
	if entries, readErr := os.ReadDir(storageRoot); !os.IsNotExist(readErr) && (readErr != nil || len(entries) != 0) {
		t.Fatalf("unknown wiring retained run/request contents: %v %v", entries, readErr)
	}
}

func TestFailedLaunchedAndMalformedProviderContentRemainEvidence(t *testing.T) {
	for _, mode := range []string{"fail", "echo", "late-failure"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			selection, _ := fixtureSelection(t, root, buildFixture(t), mode, true)
			service := Service{Now: time.Now, NewID: newUUID}
			result, err := service.Sing(context.Background(), newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection).Input)
			if err != nil {
				t.Fatal(err)
			}
			stateBytes, _ := testProjectedStateBytes(*result.Run)
			state, err := DecodeState(stateBytes)
			if err != nil {
				t.Fatal(err)
			}
			if len(state.Steps[0].Attempts) < 1 {
				t.Fatal("launched attempt evidence is missing")
			}
			if mode != "late-failure" && (state.Steps[0].Status != "awaiting_input" || state.Run.Status != "awaiting_input" || state.PendingInteraction == nil) {
				t.Fatalf("failed evidence/state = %#v", state)
			}
			if mode == "late-failure" {
				if state.Terminal == nil || state.ReviewControl.CompletedReviewRef == nil || state.PendingInteraction != nil {
					t.Fatal("accepted sealed submission did not complete Review")
				}
				// A sealed submission record outranks the client process exit:
				// valid record + abnormal exit resolves to accepted.
				attempt := readSingleReviewAttempt(t, *result.Run)
				if attempt.Availability != "provider_content" || attempt.ProviderContentRef == nil || attempt.StructuredValueRef == nil {
					t.Fatalf("sealed submission lost to client exit: %#v", attempt)
				}
			}
		})
	}
}

func TestFutureReviewConstructionConsumesCapturedProjectionAndAuthorityRefs(t *testing.T) {
	root := t.TempDir()
	selection, _ := fixtureSelection(t, root, buildFixture(t), "review")
	result, err := (Service{}).Sing(context.Background(), newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection).Input)
	if err != nil {
		t.Fatal(err)
	}
	state := readRunState(t, *result.Run)
	reader, _, err := store.OpenReader(*result.Run)
	if err != nil {
		t.Fatal(err)
	}
	resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
	if err != nil {
		t.Fatal(err)
	}
	projection, err := reader.ReadBlob(resolution.ReviewConstructionBinding.GenerationProjectionRef)
	if err != nil {
		t.Fatal(err)
	}
	modifiedProjection := append(append([]byte{}, projection...), '\n')
	modifiedProjectionRef, err := reader.PutBlob(modifiedProjection)
	if err != nil {
		t.Fatal(err)
	}
	resolution.ReviewConstructionBinding.GenerationProjectionRef = modifiedProjectionRef
	modifiedResolutionRef, err := putJSON(reader, resolution)
	if err != nil {
		t.Fatal(err)
	}
	prepared, sources, err := restorePreparedV8(reader, state, *reviewStep(&state))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = prepareCallAttemptV8(reader, prepared, sources, modifiedResolutionRef, 0, 0, 2, 2, prepared.Roles[0].Role, prepared.Roles[0].Targets[0], "interaction-000001", "fresh", nil, nil, ""); err == nil || !strings.Contains(err.Error(), "identity mismatch") {
		t.Fatalf("captured projection drift error=%v", err)
	}
}

func TestUnavailableSelectedSourceIsRecordedAndDispatchDoesNotStart(t *testing.T) {
	root := t.TempDir()
	selection, source := fixtureSelection(t, root, buildFixture(t), "review")
	if err := os.Remove(source); err != nil {
		t.Fatal(err)
	}
	selection.Sources[0].Content = nil
	selection.Sources[0].UnavailableError = "file unavailable"
	service := Service{Now: time.Now, NewID: func() (string, error) { return testRunID, nil }}
	result, err := service.Sing(context.Background(), newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection).Input)
	if err != nil {
		t.Fatal(err)
	}
	stateBytes, _ := testProjectedStateBytes(*result.Run)
	state, err := DecodeState(stateBytes)
	if err != nil {
		t.Fatal(err)
	}
	if state.Run.Revision != 1 || state.Run.Status != "failed" || len(state.Steps[0].Attempts) != 0 || state.Steps[0].Status != "failed" {
		t.Fatalf("unavailable source state = %#v", state)
	}
	record := state.SourcePackage.SourceRecords[0]
	if record.Materialization.State != "unavailable" || len(record.Materialization.Diagnostics) != 1 || record.Materialization.Diagnostics[0].Code != "file_unavailable" {
		t.Fatalf("source diagnostic = %#v", record)
	}
	for _, input := range state.Steps[0].Inputs {
		if input.ArtifactType == request.ExecutorRequestSchemaV8 {
			t.Fatal("request created despite unavailable source")
		}
	}
	validateCurrentReviewControlArtifacts(t, *result.Run, state)
}

// One controlled mixed selection exercises all three exact maxima in a real Sing.
func TestSourceIntakeExactMaximaSing(t *testing.T) {
	root := t.TempDir()
	prepared, _ := fixtureSelection(t, root, buildFixture(t), "review")
	storage := filepath.Join(root, "storage")
	ingress, _, err := store.OpenWriter(storage)
	if err != nil {
		t.Fatal(err)
	}
	prepared.Sources = nil
	var expected [][]byte
	var observedPaths []string
	for i := range catalog.MaxPresentedSources {
		var data []byte
		if i < 4 {
			data = bytes.Repeat([]byte{byte('a' + i)}, catalog.MaxPresentedSourceBytes)
		}
		source := catalog.MaterializedSource{SourceRef: fmt.Sprintf("source-%02d", i), ArtifactRole: "plan", SelectionKind: "file"}
		if i == 1 || i == 3 {
			ref, err := ingress.PutBlob(data)
			if err != nil {
				t.Fatal(err)
			}
			if i == 1 {
				path, err := ingress.BlobPath(ref)
				if err != nil {
					t.Fatal(err)
				}
				observedPaths = append(observedPaths, path)
			}
			source.SelectionKind, source.PresentedBlobRef = "blob", ref.BlobRef
		} else {
			source.ConfiguredPath = fmt.Sprintf("exact-%02d.md", i)
			path := filepath.Join(prepared.SourceBaseDir, source.ConfiguredPath)
			if err := os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
			if i == 0 {
				observedPaths = append(observedPaths, path)
			}
		}
		prepared.Sources = append(prepared.Sources, source)
		expected = append(expected, data)
	}
	fixture := newCurrentReviewFixture(t, storage, prepared)
	if tracePaths := os.Getenv("CHORUS_SOURCE_INTAKE_TRACE_PATHS"); tracePaths != "" {
		if err := os.WriteFile(tracePaths, []byte(strings.Join(observedPaths, "\n")+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	result, err := (Service{}).Sing(context.Background(), fixture.Input)
	if err != nil || result.Run == nil {
		t.Fatalf("at-limit sing result=%#v err=%v", result, err)
	}
	state := readRunState(t, *result.Run)
	reader := mustReader(t, *result.Run)
	normalized, _, err := latestNormalized(reader, state)
	if err != nil || slices.Contains(normalized.Diagnostics, "source_limit") {
		t.Fatalf("at-limit normalization: diagnostics=%v err=%v", normalized.Diagnostics, err)
	}
	records := state.SourcePackage.SourceRecords
	if len(records) != len(expected) {
		t.Fatalf("record count=%d", len(records))
	}
	requestRef := inputRef(state.Steps[0], request.ExecutorRequestSchemaV8)
	wire, err := reader.ReadBlob(requestRef)
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := request.DecodeCapturedExecutorRequestV8(wire)
	if err != nil || len(envelope.Sources) != len(expected) {
		t.Fatalf("request sources=%d err=%v", len(envelope.Sources), err)
	}
	var requestRefs []store.ContentRef
	for _, operand := range envelope.ConstructionInputRefs {
		if operand.ArtifactType == "chorus-review.source-content.v1" {
			requestRefs = append(requestRefs, operand.Content)
		}
	}
	if len(requestRefs) != len(expected) {
		t.Fatalf("construction source refs=%d", len(requestRefs))
	}
	for i, record := range records {
		ref := record.Materialization.Content
		if record.SourceRef != prepared.Sources[i].SourceRef || ref == nil || *ref != requestRefs[i] {
			t.Fatalf("entry %d state and request identities diverged", i+1)
		}
		data, err := reader.ReadBlob(*ref)
		if err != nil || !bytes.Equal(data, expected[i]) || envelope.Sources[i].SourceRef != record.SourceRef || !bytes.Equal(envelope.Sources[i].Content, expected[i]) {
			t.Fatalf("entry %d exact state or request bytes differ: %v", i+1, err)
		}
	}
}

func TestFileBackedSourceOversizeRefusesBeforeEffects(t *testing.T) {
	root := t.TempDir()
	prepared, source := fixtureSelection(t, root, "/bin/true", "review")
	if err := os.WriteFile(source, bytes.Repeat([]byte{'x'}, catalog.MaxPresentedSourceBytes+1), 0600); err != nil {
		t.Fatal(err)
	}
	storage := filepath.Join(root, "storage")
	input := newCurrentReviewFixture(t, storage, prepared).Input
	allocated := false
	svc := Service{NewID: func() (string, error) { allocated = true; return testRunID, nil }}
	result, err := svc.Sing(context.Background(), input)
	if allocated || result.Run != nil || err == nil || !strings.Contains(err.Error(), "per_source_file") {
		t.Fatalf("file oversize: allocated=%v run=%v error=%v", allocated, result.Run, err)
	}
	if _, err = os.Stat(storage); !os.IsNotExist(err) {
		t.Fatalf("refusal touched storage: %v", err)
	}
}

func TestBlobBackedSourcesEnforceResolvedByteLimits(t *testing.T) {
	newBlobPrepared := func(t *testing.T, sizes ...int) (catalog.Prepared, string, []store.ContentRef) {
		t.Helper()
		root := t.TempDir()
		storageRoot := filepath.Join(root, "storage")
		storage, _, err := store.OpenWriter(storageRoot)
		if err != nil {
			t.Fatal(err)
		}
		prepared, _ := fixtureSelection(t, root, "/bin/true", "review")
		prepared.Sources = nil
		refs := make([]store.ContentRef, len(sizes))
		for index, size := range sizes {
			data := bytes.Repeat([]byte{byte('a' + index)}, size)
			refs[index], err = storage.PutBlob(data)
			if err != nil {
				t.Fatal(err)
			}
			prepared.Sources = append(prepared.Sources, catalog.MaterializedSource{SourceRef: fmt.Sprintf("source-%d", index), RequestAlias: fmt.Sprintf("S%d", index+1), ArtifactRole: "plan", SelectionKind: "blob", PresentedBlobRef: refs[index].BlobRef})
		}
		return prepared, storageRoot, refs
	}

	t.Run("inclusive single-source maximum", func(t *testing.T) {
		prepared, storageRoot, refs := newBlobPrepared(t, catalog.MaxPresentedSourceBytes)
		target := fixtureTargetV3(t, "fixture", "fixture-v1", buildFixture(t), []string{"CHORUS_FIXTURE_FAIL_BEFORE_INITIALIZE=1"}, 15000)
		prepared.Target, prepared.Roles[0].Targets[0] = target, target
		result, err := (Service{}).Sing(context.Background(), newCurrentReviewFixture(t, storageRoot, prepared).Input)
		if err != nil || result.Run == nil {
			t.Fatalf("maximum source result=%#v err=%v", result, err)
		}
		state := readRunState(t, *result.Run)
		record := state.SourcePackage.SourceRecords[0]
		if record.Materialization.State != "materialized" || record.Materialization.Content == nil || *record.Materialization.Content != refs[0] {
			t.Fatalf("maximum source record=%#v", record)
		}
	})

	t.Run("maximum plus one refuses before ID allocation or publication", func(t *testing.T) {
		prepared, storageRoot, _ := newBlobPrepared(t, catalog.MaxPresentedSourceBytes+1)
		allocated := false
		svc := Service{NewID: func() (string, error) { allocated = true; return testRunID, nil }}
		result, err := svc.Sing(context.Background(), newCurrentReviewFixture(t, storageRoot, prepared).Input)
		if allocated || err == nil || !strings.Contains(err.Error(), "per_source_blob") || result.Run != nil {
			t.Fatalf("oversized source: allocated=%v result=%#v err=%v", allocated, result, err)
		}
		if entries, err := os.ReadDir(storageRoot); err != nil || len(entries) != 0 {
			t.Fatalf("storage root changed: %v, %v", entries, err)
		}
	})

	t.Run("aggregate maximum plus one stops before run", func(t *testing.T) {
		prepared, storageRoot, _ := newBlobPrepared(t, catalog.MaxPresentedSourceBytes, catalog.MaxPresentedSourceBytes, catalog.MaxPresentedSourceBytes, catalog.MaxPresentedSourceBytes, 1)
		result, err := (Service{}).Sing(context.Background(), newCurrentReviewFixture(t, storageRoot, prepared).Input)
		if err == nil || !strings.Contains(err.Error(), "aggregate exceeds") || result.Run != nil {
			t.Fatalf("aggregate result=%#v err=%v", result, err)
		}
	})
}

func TestPreCancelledSingRetainsUnlaunchedAuthority(t *testing.T) {
	root := t.TempDir()
	selection, _ := fixtureSelection(t, root, buildFixture(t), "sleep")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	service := Service{Now: time.Now, NewID: func() (string, error) { return testRunID, nil }}
	result, err := service.Sing(ctx, newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection).Input)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Interrupted || result.Run == nil {
		t.Fatalf("interrupt result = %#v", result)
	}
	stateBytes, _ := testProjectedStateBytes(*result.Run)
	state, err := DecodeState(stateBytes)
	if err != nil || len(state.Steps[0].Attempts) != 0 || state.Run.Status != "running" || state.PendingInteraction != nil || state.Run.NextInteractionNumber != 1 || state.AssignmentExecution.Assignments[0].Status != "authorized" || len(state.AssignmentExecution.Assignments[0].AttemptRefs) != 0 {
		t.Fatalf("interrupt evidence = %#v, %v", state, err)
	}
}

func contrastoSelection(t *testing.T, root, helper string, modes map[string]string, counter string, finiteFailures ...bool) catalog.Prepared {
	t.Helper()
	input := filepath.Join(root, "input")
	_ = os.MkdirAll(input, 0700)
	specPath, planPath := filepath.Join(input, "spec.md"), filepath.Join(input, "plan.md")
	spec, plan := []byte("# Feature\n\n## User Scenarios & Testing\n\n### User Story 1 - Review a plan (Priority: P1)\n"), []byte("plan evidence\n")
	_ = os.WriteFile(specPath, spec, 0600)
	_ = os.WriteFile(planPath, plan, 0600)
	roles := []string{"systems_architect", "product_manager", "documentation_writer", "qa_contracts_engineer", "runtime_reliability_engineer", "radical_pragmatist"}
	makeTarget := func(ref string) catalog.ResolvedTarget {
		path := helper
		timeout := 20000
		if ref == "slow" {
			timeout = 30000
		}
		model := "fixture-v2"
		if ref == "unavailable2" {
			model = "fixture-v2-secondary"
		}
		environment := []string{}
		switch ref {
		case "stage-invalid":
			environment = []string{"CHORUS_FIXTURE_INVALID_TASK=framing-grouping"}
		case "ballot-invalid":
			environment = []string{"CHORUS_FIXTURE_INVALID_TASKS=framing-ballot-systems_architect,framing-ballot-radical_pragmatist"}
		case "ballot-three-invalid":
			environment = []string{"CHORUS_FIXTURE_INVALID_TASKS=framing-ballot-systems_architect,framing-ballot-product_manager,framing-ballot-radical_pragmatist"}
		case "generation-invalid":
			environment = []string{"CHORUS_FIXTURE_INVALID_TASKS=options-generate-001-systems_architect,options-generate-001-radical_pragmatist"}
		case "evaluation-invalid":
			environment = []string{"CHORUS_FIXTURE_INVALID_TASKS=options-evaluate-001-systems_architect,options-evaluate-001-radical_pragmatist"}
		case "malformed":
			environment = []string{"CHORUS_FIXTURE_MALFORM_TASK=review"}
		case "unavailable", "unavailable2", "empty", "content-empty":
			if len(finiteFailures) > 0 && finiteFailures[0] {
				environment = []string{"CHORUS_FIXTURE_FAIL_BEFORE_INITIALIZE=1"}
			} else {
				path = "/bin/false"
			}
		case "count":
			environment = []string{"CHORUS_FIXTURE_COUNT_FILE=" + counter}
		}
		return fixtureTargetV3(t, ref, model, path, environment, timeout)
	}
	targets := map[string]catalog.ResolvedTarget{}
	for _, ref := range []string{"ok", "stage-invalid", "ballot-invalid", "ballot-three-invalid", "generation-invalid", "evaluation-invalid", "malformed", "unavailable", "unavailable2", "empty", "content-empty", "count", "slow"} {
		targets[ref] = makeTarget(ref)
	}
	profile := catalog.Profile{ProfileID: "contrasto", Version: 3, PlanSupport: catalog.PlanSupportPolicy{GoalContract: "required", ProjectGuidance: "optional"}, ReviewChorus: catalog.ReviewChorus{RequiredRoles: []string{"systems_architect", "radical_pragmatist"}, MinSuccessfulRoles: 5, AutomaticFallbackTolerance: 1}, FramingChorus: &catalog.FramingChorus{GroupingRole: "systems_architect", Size: 3, RequiredRoles: []string{"systems_architect", "radical_pragmatist"}, MemberBallotLimits: catalog.BallotLimits{MaxMajorEffortSelections: 2, MaxBoundaryAmendments: 1}}, OptionsChorus: &catalog.OptionsChorus{Roles: []string{"systems_architect", "radical_pragmatist"}, GenerationContext: "framed_general", MaxCandidatesPerMember: 2}, OptionMode: "cross_scored"}
	profile.PromptRefs.Persona = catalog.PromptRef{PromptID: "persona-instruction", PromptVersion: "1.1.0"}
	profile.PromptRefs.Review = catalog.PromptRef{PromptID: "plan-review-contrasto", PromptVersion: "1.1.0"}
	profile.PromptRefs.Grouping = catalog.PromptRef{PromptID: "remediation-grouping", PromptVersion: "1.0.0"}
	profile.PromptRefs.FramingBallot = catalog.PromptRef{PromptID: "framing-ballot", PromptVersion: "1.1.0"}
	profile.PromptRefs.DecisionFrameDisplay = catalog.PromptRef{PromptID: "decision-frame-display", PromptVersion: "1.1.2"}
	profile.PromptRefs.OptionGeneration = catalog.PromptRef{PromptID: "option-generation", PromptVersion: "1.0.0"}
	profile.PromptRefs.OptionEvaluation = catalog.PromptRef{PromptID: "option-peer-evaluation", PromptVersion: "1.0.0"}
	profile.PromptRefs.OptionChoiceDisplay = catalog.PromptRef{PromptID: "option-choice-display", PromptVersion: "1.0.2"}
	profile.PromptRefs.ImplementationDispositionDisplay = catalog.PromptRef{PromptID: "implementation-disposition-display", PromptVersion: "1.0.2"}
	profile.PromptRefs.TerminalResponseDisplay = catalog.PromptRef{PromptID: "terminal-response-display", PromptVersion: "1.0.1"}
	preparedRoles := []catalog.PreparedRole{}
	for _, id := range roles {
		refs := []string{"ok"}
		mode := modes[id]
		switch {
		case counter != "":
			refs = []string{"count"}
		case mode == "fallback":
			refs = []string{"unavailable", "ok"}
		case mode == "malformed-fallback":
			refs = []string{"malformed", "ok"}
		case mode == "malformed-slow":
			refs = []string{"malformed", "slow"}
		case mode == "empty-fallback":
			refs = []string{"empty", "ok"}
		case mode == "content-empty-fallback":
			refs = []string{"content-empty", "ok"}
		case mode == "exhausted":
			refs = []string{"unavailable", "unavailable2"}
		case mode != "":
			refs = []string{mode}
		}
		role := catalog.Role{RoleID: id, Instruction: "Review as " + id + ".\n", OrderedTargetAliases: refs}
		profile.ReviewChorus.Roles = append(profile.ReviewChorus.Roles, role)
		resolved := []catalog.ResolvedTarget{}
		for _, ref := range refs {
			resolved = append(resolved, targets[ref])
		}
		preparedRoles = append(preparedRoles, catalog.PreparedRole{Role: role, Targets: resolved})
	}
	focus := catalog.Focus{FocusID: "implementation-readiness", Version: 1, ReviewPromptRef: catalog.PromptRef{PromptID: "focus-implementation-readiness", PromptVersion: "1.3.0"}, RequiredArtifactRoles: []string{"plan"}, OptionalArtifactRoles: []string{"spec"}}
	read := func(name string) []byte {
		data, err := os.ReadFile(productTestPath(t, name))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	prepared := catalog.Prepared{ProfileID: "contrasto", FocusID: "implementation-readiness", Profile: profile, Focus: focus, Roles: preparedRoles, InputBytes: catalog.InputBytes{Profiles: []byte("profiles"), TargetCatalog: []byte("targets"), Focuses: []byte("focuses")}, Contracts: catalog.ContractBytes{Review: read("schemas/review-response-v1.schema.json"), ResolutionFacts: read("schemas/review-control-facts-v2.schema.json"), ResolutionResponse: read("schemas/review-control-response-v1.schema.json"), ResolutionDisplay: read("prompts/review-control-display-v2.0.0.md"), CompletionFacts: read("schemas/review-control-facts-v3.schema.json"), CompletionResponse: read("schemas/review-control-response-v2.schema.json")}, PersonaPrompt: []byte("persona\n"), ReviewPrompt: []byte("review\n"), FocusPrompt: []byte("focus\n"), Deliberation: testDeliberationAssets(t, profile), Sources: []catalog.MaterializedSource{{SourceRef: "feature-spec", RequestAlias: "S1", ArtifactRole: "spec", SelectionKind: "file", ConfiguredPath: "spec.md", ReadPath: specPath, Content: spec}, {SourceRef: "plan", RequestAlias: "S2", ArtifactRole: "plan", SelectionKind: "file", ConfiguredPath: "plan.md", ReadPath: planPath, Content: plan}, {SourceRef: "constitution", RequestAlias: "S3", ArtifactRole: "constitution", SelectionKind: "file", ConfiguredPath: "missing.md", ReadPath: filepath.Join(input, "missing.md"), UnavailableError: "missing"}}, SourceBaseDir: input, GoalContract: &catalog.SupportBinding{Type: "speckit", SourceRef: "feature-spec"}, ProjectGuidance: &catalog.SupportBinding{Type: "speckit", SourceRef: "constitution"}}
	if len(preparedRoles) > 0 {
		prepared.Role, prepared.Target = preparedRoles[0].Role, preparedRoles[0].Targets[0]
	}
	return prepared
}
func testDeliberationAssets(t *testing.T, profile catalog.Profile) *catalog.DeliberationAssets {
	t.Helper()
	assets := &catalog.DeliberationAssets{Manifest: mustProductBytes(t, "config/deliberation-assets.yaml"), Policy: mustProductBytes(t, "config/options-policy.yaml"), Prompts: map[string][]byte{}, Schemas: map[string][]byte{}}
	for _, ref := range profile.EnabledPromptRefs() {
		assets.Prompts[ref.PromptID+"@"+ref.PromptVersion] = mustProductBytes(t, "prompts/"+ref.PromptID+"-v"+ref.PromptVersion+".md")
	}
	for _, name := range []string{"v4-grouping-response-v1.schema.json", "v4-framing-ballot-response-v1.schema.json", "v4-decision-frame-response-v1.schema.json", "v4-framing-interaction-facts-v1.schema.json", "v4-option-choice-facts-v1.schema.json", "v4-option-candidates-response-v1.schema.json", "v4-option-evaluations-response-v1.schema.json", "v4-option-choice-response-v1.schema.json", "v4-framing-record-v1.schema.json", "v4-decision-frame-v1.schema.json", "v4-dimension-brief-v1.schema.json", "v4-options-policy-v1.schema.json", "v4-options-record-v1.schema.json", "v4-option-choice-v1.schema.json", "v4-inference-attempt-v2.schema.json", "implementation-brief-v1.schema.json", "disposition-matrix-response-v1.schema.json", "disposition-matrix-v1.schema.json", "terminal-response-v1.schema.json", "implementation-disposition-facts-v1.schema.json", "terminal-response-facts-v1.schema.json", "assignment-recovery-facts-v1.schema.json", "assignment-recovery-response-v1.schema.json", "operator-stage-response-v1.schema.json", "model-call-admission-v1.schema.json", "interaction-brief-v2.schema.json", "cue-response-v2.schema.json"} {
		data, err := productschemas.Read(name)
		if err != nil {
			t.Fatal(err)
		}
		assets.Schemas[name] = data
	}
	return assets
}
func mustProductBytes(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(productTestPath(t, name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func readRunState(t *testing.T, runPath string) State {
	t.Helper()
	reader, _, err := store.OpenReader(runPath)
	if err != nil {
		t.Fatal(err)
	}
	// A test observer can race the writer between a partial append and its
	// terminating newline. Retry only that transient view; a persistent
	// damaged prefix or any other admission error still fails the test.
	deadline := time.Now().Add(2 * time.Second)
	for {
		admitted, err := ReadReducedRunLogV2(reader, runPath)
		if err == nil && admitted.FirstUnreadable == nil {
			return stateFromReducedRunLogV2(admitted.State)
		}
		if err != nil || admitted.FirstUnreadable == nil || admitted.FirstUnreadable.Reason != "unterminated final entry" || time.Now().After(deadline) {
			t.Fatalf("unreadable run: %v %+v", err, admitted.FirstUnreadable)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func fixtureSelection(t *testing.T, root, helper, mode string, finiteFailures ...bool) (catalog.Prepared, string) {
	t.Helper()
	input := filepath.Join(root, "input")
	_ = os.MkdirAll(input, 0700)
	source := filepath.Join(input, "plan.md")
	content := []byte("plan bytes")
	_ = os.WriteFile(source, content, 0600)
	path, env := helper, []string{}
	switch mode {
	case "fail":
		if len(finiteFailures) > 0 && finiteFailures[0] {
			env = []string{"CHORUS_FIXTURE_FAIL_BEFORE_INITIALIZE=1"}
		} else {
			path = "/bin/false"
		}
	case "echo":
		env = []string{"CHORUS_FIXTURE_MALFORM_TASK=review"}
	case "late-failure":
		env = []string{"CHORUS_FIXTURE_EXIT_AFTER_SUBMIT=1"}
	case "sleep":
		env = []string{"CHORUS_FIXTURE_DELAY_TASK=review"}
	}
	target := fixtureTargetV3(t, "fixture", "fixture-v1", path, env, 15000)
	role := catalog.Role{RoleID: "generalist", Instruction: "Review as a generalist.\n", OrderedTargetAliases: []string{"fixture"}}
	profile := catalog.Profile{ProfileID: "aria", Version: 3, PlanSupport: catalog.PlanSupportPolicy{GoalContract: "optional", ProjectGuidance: "optional"}, ReviewChorus: catalog.ReviewChorus{Roles: []catalog.Role{role}, RequiredRoles: []string{"generalist"}, MinSuccessfulRoles: 1}}
	profile.PromptRefs.Persona = catalog.PromptRef{PromptID: "persona-instruction", PromptVersion: "1.1.0"}
	profile.PromptRefs.Review = catalog.PromptRef{PromptID: "plan-review-aria", PromptVersion: "1.1.0"}
	focus := catalog.Focus{FocusID: "implementation-readiness", Version: 1, ReviewPromptRef: catalog.PromptRef{PromptID: "focus-implementation-readiness", PromptVersion: "1.3.0"}, RequiredArtifactRoles: []string{"plan"}}
	read := func(name string) []byte {
		data, err := os.ReadFile(productTestPath(t, name))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	prepared := catalog.Prepared{ProfileID: "aria", FocusID: "implementation-readiness", Profile: profile, Focus: focus, Roles: []catalog.PreparedRole{{Role: role, Targets: []catalog.ResolvedTarget{target}}}, Role: role, Target: target, InputBytes: catalog.InputBytes{Profiles: []byte("profiles"), TargetCatalog: []byte("targets"), Focuses: []byte("focuses")}, Contracts: catalog.ContractBytes{Review: read("schemas/review-response-v1.schema.json"), ResolutionFacts: read("schemas/review-control-facts-v2.schema.json"), ResolutionResponse: read("schemas/review-control-response-v1.schema.json"), ResolutionDisplay: read("prompts/review-control-display-v2.0.0.md"), CompletionFacts: read("schemas/review-control-facts-v3.schema.json"), CompletionResponse: read("schemas/review-control-response-v2.schema.json")}, PersonaPrompt: []byte("persona"), ReviewPrompt: []byte("review"), FocusPrompt: []byte("focus"), Sources: []catalog.MaterializedSource{{SourceRef: "plan", RequestAlias: "S1", ArtifactRole: "plan", SelectionKind: "file", ConfiguredPath: "plan.md", ReadPath: source, Content: content}}, SourceBaseDir: input}
	return prepared, source
}

func productTestPath(t *testing.T, name string) string {
	t.Helper()
	path, err := filepath.Abs(filepath.Join("../..", name))
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func validateSchema(t *testing.T, path string, value any) {
	t.Helper()
	schema, err := jsonschema.NewCompiler().Compile(path)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var candidate any
	if err := json.Unmarshal(data, &candidate); err != nil {
		t.Fatal(err)
	}
	if err := schema.Validate(candidate); err != nil {
		t.Fatalf("%s: %v\n%s", path, err, data)
	}
}

func buildFixture(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fixture")
	cmd := exec.Command("go", "build", "-o", path, "../inference/testdata/fakeclient")
	cmd.Dir = "."
	if output, err := buildRunTestExecutable(t, cmd, path); err != nil {
		t.Fatalf("build fixture client: %v\n%s", err, output)
	}
	return path
}

func fixtureProjectionRefs() []string {
	return []string{"review-response-v1-shared-v2", "grouping-response-v1-shared", "framing-ballot-response-v1-shared", "option-candidates-response-v1-shared", "option-candidates-implicit-shared.v1", "option-candidates-framed-general-shared.v1", "option-candidates-framed-assigned-shared.v1", "option-evaluations-response-v1-shared"}
}

// fixtureTargetV3 retains its historical helper name while realizing the
// current profile-v2 shape. Test-only behavior settings live in an explicit
// wrapper executable, never in durable profile environment configuration.
func fixtureTargetV3(t testing.TB, ref, model, clientPath string, env []string, timeoutMS int) catalog.ResolvedTarget {
	t.Helper()
	if len(env) > 0 {
		wrapper := filepath.Join(t.TempDir(), "fixture-client-wrapper")
		var script strings.Builder
		script.WriteString("#!/bin/sh\n")
		for _, entry := range env {
			name, value, ok := strings.Cut(entry, "=")
			if !ok {
				t.Fatalf("invalid fixture setting %q", entry)
			}
			script.WriteString("export " + name + "='" + strings.ReplaceAll(value, "'", "'\\''") + "'\n")
		}
		script.WriteString("exec '" + strings.ReplaceAll(clientPath, "'", "'\\''") + "' \"$@\"\n")
		if err := os.WriteFile(wrapper, []byte(script.String()), 0o700); err != nil {
			t.Fatal(err)
		}
		clientPath = wrapper
	}
	controls := map[string]any{"controlled_fixture_client": true}
	profile := inference.LaunchProfile{
		ClientRef:              "client-" + ref,
		WiringKind:             inference.WiringMCPStdio,
		ClientExecutablePath:   clientPath,
		ClientDeclaredControls: &controls,
		SubmissionWiring: map[string]any{
			"stdin_source": "executor_request",
			"argv":         []any{"{client_executable}", "{mcp_config}"},
			"mcp_config":   map[string]any{"mcpServers": map[string]any{"chorus": map[string]any{"command": "{server_binary}", "args": []any{"mcp-submit", "{evidence_dir}", "{nonce}", "{schema_sha256}", "{lifetime_ms}"}}}},
		},
		Limits:        inference.Limits{TimeoutMS: timeoutMS, TermGraceMS: 200, MaxStdoutBytes: 1 << 20, MaxStderrBytes: 1 << 20},
		ClientOptions: map[string]string{},
	}
	digest, err := inference.ProfileDigest(profile)
	if err != nil {
		t.Fatal(err)
	}
	max := 4096
	temperature := float64(0)
	return catalog.ResolvedTarget{TargetRef: ref, ClientRef: profile.ClientRef, WiringKind: profile.WiringKind, Client: profile, ClientProfileSHA256: digest, Model: model, SupportedProjectionRefs: fixtureProjectionRefs(), ModelOptions: catalog.ModelOptions{Temperature: &temperature, MaxOutputTokens: &max}, Dispatch: catalog.DispatchOptions{SamePrefixFollowerOffsetMS: 5}}
}
