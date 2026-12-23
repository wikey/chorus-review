package catalog

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/responsecontract"
	productschema "github.com/wikey/chorus-review/schemas"
	"go.yaml.in/yaml/v3"
)

// Independent, ID-only v3/v2 input examples. These are not generated from
// catalog constructors or packaged asset snapshots.
const reviewOnlyProfileV3 = `catalog_version: 4
profiles:
  - profile_id: custom
    plan_support: {goal_contract: optional, project_guidance: optional}
    review_chorus:
      roles:
        - {role_id: reviewer, instruction: Review the sources., ordered_inference_targets: [reviewer-primary]}
      required_roles: [reviewer]
      min_successful_roles: 1
      automatic_fallback_tolerance: 0
      max_parallel_calls: 0
    prompt_refs:
      persona: {prompt_id: persona-custom}
      review: {prompt_id: review-custom}
      review_control_display: {prompt_id: control-custom}
`

const reviewOnlyFocusV2 = `catalog_version: 2
focuses:
  - focus_id: custom
    version: 1
    review_prompt_ref: {prompt_id: focus-custom}
    required_artifact_roles: [plan]
    optional_artifact_roles: [spec]
`

const reviewOnlyPromptsV2 = `prompt_catalog_version: 2
prompts:
  - {prompt_id: persona-custom, file: prompts/persona.md}
  - {prompt_id: review-custom, file: prompts/review.md}
  - {prompt_id: control-custom, file: prompts/control.md}
  - {prompt_id: focus-custom, file: prompts/focus.md}
  - {prompt_id: unused-custom, file: prompts/unused.md}
`

func TestReviewOnlyIDOnlyCatalogAdmission(t *testing.T) {
	profiles, err := DecodeProfileCatalogV4([]byte(reviewOnlyProfileV3), SemanticSourceUser)
	if err != nil || len(profiles.Profiles) != 1 {
		t.Fatalf("review-only profile admission: %+v %v", profiles, err)
	}
	profile := profiles.Profiles[0]
	if profile.ProfileID != "custom" || profile.ReviewChorus.MaxParallelCalls != 0 || profile.Framing != nil || profile.OptionsChorus != nil || profile.PromptRefs.Review.PromptID != "review-custom" {
		t.Fatalf("review-only profile changed shape: %+v", profile)
	}
	encoded, err := json.Marshal(profile)
	if err != nil || strings.Contains(string(encoded), `"version"`) || strings.Contains(string(encoded), `"framing"`) || strings.Contains(string(encoded), `"options_chorus"`) || strings.Contains(string(encoded), `"posture"`) || strings.Contains(string(encoded), `"framing_ballot"`) || strings.Contains(string(encoded), `"option_generation"`) {
		t.Fatalf("ID-only Review profile gained an invented revision or optional stage: %s %v", encoded, err)
	}
	schema, err := productschema.Read("profile-catalog-v4.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	catalogJSON, err := json.Marshal(profiles)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := responsecontract.Validate(schema, catalogJSON); err != nil {
		t.Fatalf("ID-only Review profile fails the complete schema: %v", err)
	}
	for name, mutated := range map[string]string{
		"obsolete revision":    strings.Replace(string(catalogJSON), `"profile_id":"custom"`, `"profile_id":"custom","version":7`, 1),
		"missing Review":       strings.Replace(string(catalogJSON), `"review_chorus":`, `"obsolete_review_chorus":`, 1),
		"null Framing":         strings.Replace(string(catalogJSON), `"profile_id":"custom"`, `"profile_id":"custom","framing":null`, 1),
		"orphan ballot prompt": strings.Replace(string(catalogJSON), `"prompt_refs":{`, `"prompt_refs":{"framing_ballot":{"prompt_id":"orphan"},`, 1),
	} {
		t.Run("schema "+name, func(t *testing.T) {
			if _, err := responsecontract.Validate(schema, []byte(mutated)); err == nil {
				t.Fatal("schema admitted invalid profile")
			}
		})
	}
	focuses, err := DecodeFocusCatalogV2([]byte(reviewOnlyFocusV2), SemanticSourceUser)
	if err != nil || len(focuses.Focuses) != 1 || focuses.Focuses[0].ReviewPromptRef.PromptID != "focus-custom" {
		t.Fatalf("ID-only focus admission: %+v %v", focuses, err)
	}
	prompts, err := DecodePromptCatalogV2([]byte(reviewOnlyPromptsV2), SemanticSourceUser)
	if err != nil || len(prompts.Prompts) != 5 || prompts.Prompts[4].PromptID != "unused-custom" {
		t.Fatalf("ID-only prompt catalog admission: %+v %v", prompts, err)
	}
	bindings, err := EnabledPromptBindingsV3(profile, focuses.Focuses[0])
	if err != nil {
		t.Fatal(err)
	}
	var kinds []PromptKind
	for _, binding := range bindings {
		kinds = append(kinds, binding.Kind)
	}
	if !slices.Equal(kinds, []PromptKind{PromptKindFocus, PromptKindPersona, PromptKindReview, PromptKindReviewControlDisplay}) {
		t.Fatalf("Review-only enabled origins include a disabled stage or omit a Review consumer: %v", kinds)
	}
	for name, catalog := range map[string]any{"focus-catalog-v2.schema.json": focuses, "prompt-catalog-v2.schema.json": prompts} {
		shape, err := productschema.Read(name)
		if err != nil {
			t.Fatal(err)
		}
		serialized, err := json.Marshal(catalog)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := responsecontract.Validate(shape, serialized); err != nil {
			t.Fatalf("%s refuses its typed ID-only catalog: %v", name, err)
		}
	}
}

func TestFocusCatalogV2SchemaDecoderParity(t *testing.T) {
	valid := strings.Replace(reviewOnlyFocusV2, "optional_artifact_roles: [spec]", "optional_artifact_roles: []", 1)
	if _, err := DecodeFocusCatalogV2([]byte(valid), SemanticSourceUser); err != nil {
		t.Fatalf("valid explicit empty optional roles refused: %v", err)
	}
	for name, mutated := range map[string]string{
		"missing required": strings.Replace(reviewOnlyFocusV2, "    required_artifact_roles: [plan]\n", "", 1),
		"null required":    strings.Replace(reviewOnlyFocusV2, "required_artifact_roles: [plan]", "required_artifact_roles: null", 1),
		"missing optional": strings.Replace(reviewOnlyFocusV2, "    optional_artifact_roles: [spec]\n", "", 1),
		"null optional":    strings.Replace(reviewOnlyFocusV2, "optional_artifact_roles: [spec]", "optional_artifact_roles: null", 1),
		"duplicate role":   strings.Replace(reviewOnlyFocusV2, "optional_artifact_roles: [spec]", "optional_artifact_roles: [plan]", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := DecodeFocusCatalogV2([]byte(mutated), SemanticSourceUser); err == nil {
				t.Fatalf("focus decoder admitted schema-incomplete role fields: %s", mutated)
			}
		})
	}
}

func TestEnabledV3TargetProjectionsExcludeGroupingAndImplicitOptions(t *testing.T) {
	profiles, err := DecodeProfileCatalogV4([]byte(strings.Replace(nativeFramingProfile051(), "reviewer-primary", "generalist-primary", 1)), SemanticSourceUser)
	if err != nil {
		t.Fatal(err)
	}
	profile := profiles.Profiles[0]
	want := []string{SuccessorReviewProjectionRef, RawFindingBallotProjectionRef, ProblemCounselProjectionRef, SemanticQuestionsProjectionRef}
	if actual := RequiredMemberProjectionRefsV3(profile, "reviewer"); !slices.Equal(actual, want) {
		t.Fatalf("Framing-only target projection includes inactive Grouping or omits a native family: %v", actual)
	}
	chorus := profile
	chorus.FramingChorus = &framingChorusV3{QuestionReviewRole: "reviewer", Size: 2, RequiredRoles: []string{"reviewer"}}
	chorus.ReviewChorus.Roles = append(append([]Role{}, profile.ReviewChorus.Roles...), Role{RoleID: "optional"})
	if actual := RequiredMemberProjectionRefsV3(chorus, "optional"); !slices.Equal(actual, []string{SuccessorReviewProjectionRef, "raw-finding-ballot-response-v2-shared", "problem-counsel-v2-shared"}) {
		t.Fatalf("optional eligible counsel role lacks captured projection or regained Grouping: %v", actual)
	}
	bytes := strings.Replace(string(controlledCatalogV4("/client")), "review-response-v1-shared-v2,", "review-response-v1-shared-v2, raw-finding-ballot-response-v2-shared, problem-counsel-v2-shared, semantic-framing-questions-v1-shared,", 1)
	catalog, err := DecodeTargetCatalogV4ForSource([]byte(bytes), TargetCatalogSourceUser)
	if err != nil {
		t.Fatalf("selected new family projection rejected by target catalog: %v", err)
	}
	if _, _, _, _, err := resolvePreparedTargetSetV3(profile, catalog); err != nil {
		t.Fatalf("compatible selected target refused: %v", err)
	}
	unsupported := strings.Replace(bytes, "semantic-framing-questions-v1-shared,", "", 1)
	missing, err := DecodeTargetCatalogV4ForSource([]byte(unsupported), TargetCatalogSourceUser)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, _, err := resolvePreparedTargetSetV3(profile, missing); err == nil || !strings.Contains(err.Error(), SemanticQuestionsProjectionRef) {
		t.Fatalf("incompatible initial/fallback target was not rejected: %v", err)
	}
}

func TestPrepareInitialV3CapturesOnlyEnabledOriginsBeforeDraft(t *testing.T) {
	configHome := t.TempDir()
	root := filepath.Join(configHome, "chorus-review")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	storage := filepath.Join(t.TempDir(), "must-remain-absent")
	bundle := filepath.Join(t.TempDir(), "review-bundle.yaml")
	writePreparationFile(t, bundle, []byte("review_bundle_version: 1\nsource_base_dir: /presented\nsources:\n  - {source_ref: plan, artifact_role: plan, blob_ref: sha256:presented}\n"))
	writePreparationFile(t, filepath.Join(root, "config.yaml"), []byte("configuration_version: 1\nprofiles_catalog: profiles.yaml\nfocuses_catalog: focuses.yaml\nprompts_catalog: prompts.yaml\ntarget_catalog: target-catalog.yaml\nstorage_root: "+storage+"\n"))
	profile := strings.Replace(reviewOnlyProfileV3, "reviewer-primary", "generalist-primary", 1)
	writePreparationFile(t, filepath.Join(root, "profiles.yaml"), []byte(profile))
	writePreparationFile(t, filepath.Join(root, "focuses.yaml"), []byte(reviewOnlyFocusV2))
	writePreparationFile(t, filepath.Join(root, "prompts.yaml"), []byte(reviewOnlyPromptsV2))
	writePreparationFile(t, filepath.Join(root, "target-catalog.yaml"), controlledCatalogV4("/credential-looking/SECRET-client"))
	for _, name := range []string{"persona", "review", "control", "focus"} {
		file := filepath.Join(root, "prompts", name+".md")
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		writePreparationFile(t, file, []byte("selected:"+name))
	}
	opens := map[string]int{}
	selection := InitialSelection{ProfileID: "custom", FocusID: "custom", ReviewBundlePath: bundle}
	deps := preparationDependencies{userConfigDir: func() (string, error) { return configHome, nil }, openFile: func(name string) (captureFile, error) { opens[name]++; return defaultCaptureOpen(name) }}
	prepared, err := prepareInitialV3WithDependencies(selection, func() (*InstalledSession, error) { return preparationSession(t, nil), nil }, deps)
	if err != nil {
		t.Fatal(err)
	}
	if prepared.Profile.ProfileID != "custom" || prepared.Profile.Framing != nil || prepared.Profile.OptionsChorus != nil || len(prepared.Prompts) != 4 || len(prepared.CapturedInputs) != 10 || prepared.ProfileCatalogSchemaRef != contentRefForBytes(mustProfileCatalogV3Schema(t)) {
		t.Fatalf("v3 initial capture is incomplete: %+v", prepared)
	}
	for i, prompt := range prepared.Prompts {
		if prompt.PromptKind != []PromptKind{PromptKindFocus, PromptKindPersona, PromptKindReview, PromptKindReviewControlDisplay}[i] || prompt.OriginRef != prepared.CapturedInputs[5+i].Origin.OriginID || prompt.Content != prepared.CapturedInputs[5+i].Origin.ContentRef || prompt.PromptID == "unused-custom" {
			t.Fatalf("enabled origin %d detached: %+v", i, prompt)
		}
	}
	if opens[filepath.Join(root, "prompts", "unused.md")] != 0 || !slices.Equal(prepared.Prompts[2].Bytes, []byte("selected:review")) {
		t.Fatalf("unselected or edited prompt leaked into capture: %v", opens)
	}
	for index, filename := range map[int]string{1: "profiles.yaml", 2: "focuses.yaml", 3: "prompts.yaml"} {
		original, readErr := os.ReadFile(filepath.Join(root, filename))
		captured := prepared.CapturedInputs[index]
		if readErr != nil || !slices.Equal(captured.Bytes, original) || captured.Origin.ContentRef != contentRefForBytes(original) {
			t.Fatalf("catalog %s did not retain its original ingress bytes/ref: %v", filename, readErr)
		}
	}
	if _, err := os.Stat(storage); !os.IsNotExist(err) {
		t.Fatalf("preparation created storage: %v", err)
	}
	writePreparationFile(t, filepath.Join(root, "profiles.yaml"), []byte(strings.Replace(profile, "      max_parallel_calls: 0\n", "", 1)))
	if _, err := prepareInitialV3WithDependencies(selection, func() (*InstalledSession, error) { return preparationSession(t, nil), nil }, deps); err == nil {
		t.Fatal("invalid policy admitted at first boundary")
	}
	if _, err := os.Stat(storage); !os.IsNotExist(err) {
		t.Fatalf("invalid preparation created draft: %v", err)
	}
	writePreparationFile(t, filepath.Join(root, "profiles.yaml"), []byte(profile))
	for name, mutated := range map[string]string{
		"duplicate raw ID":    strings.Replace(reviewOnlyPromptsV2, "unused-custom", "review-custom", 1),
		"empty raw ID":        strings.Replace(reviewOnlyPromptsV2, "prompt_id: review-custom", `prompt_id: ""`, 1),
		"non-UTF8 raw ID":     strings.Replace(reviewOnlyPromptsV2, "review-custom", string([]byte{0xff}), 1),
		"prompt revision":     strings.Replace(reviewOnlyPromptsV2, "file: prompts/review.md", "prompt_version: 1, file: prompts/review.md", 1),
		"arbitrary extra key": strings.Replace(reviewOnlyPromptsV2, "file: prompts/review.md", "file: prompts/review.md, unrelated: value", 1),
		"escape path":         strings.Replace(reviewOnlyPromptsV2, "prompts/review.md", "../review.md", 1),
		"unclean path":        strings.Replace(reviewOnlyPromptsV2, "prompts/review.md", "prompts/../review.md", 1),
		"absent selected ID":  strings.Replace(reviewOnlyPromptsV2, "prompt_id: focus-custom", "prompt_id: other-custom", 1),
	} {
		t.Run(name, func(t *testing.T) {
			writePreparationFile(t, filepath.Join(root, "prompts.yaml"), []byte(mutated))
			if _, err := prepareInitialV3WithDependencies(selection, func() (*InstalledSession, error) { return preparationSession(t, nil), nil }, deps); err == nil {
				t.Fatal("bad prompt catalog admitted before run")
			}
			if _, err := os.Stat(storage); !os.IsNotExist(err) {
				t.Fatalf("refusal created draft: %v", err)
			}
		})
	}
	writePreparationFile(t, filepath.Join(root, "prompts.yaml"), []byte(reviewOnlyPromptsV2))
	reviewPath := filepath.Join(root, "prompts", "review.md")
	if err := os.Remove(reviewPath); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "external-review.md")
	writePreparationFile(t, outside, []byte("outside selected review prompt"))
	if err := os.Symlink(outside, reviewPath); err != nil {
		t.Fatal(err)
	}
	if _, err := prepareInitialV3WithDependencies(selection, func() (*InstalledSession, error) { return preparationSession(t, nil), nil }, deps); err == nil {
		t.Fatal("out-of-root selected prompt symlink admitted")
	}
	if _, err := os.Stat(storage); !os.IsNotExist(err) {
		t.Fatalf("selected symlink refusal created draft: %v", err)
	}
	if err := os.Remove(reviewPath); err != nil {
		t.Fatal(err)
	}
	bundleBytes, err := os.ReadFile(bundle)
	if err != nil {
		t.Fatal(err)
	}
	sharedOutside := filepath.Join(t.TempDir(), "shared-review-bundle.yaml")
	writePreparationFile(t, sharedOutside, bundleBytes)
	if err := os.Symlink(sharedOutside, reviewPath); err != nil {
		t.Fatal(err)
	}
	colliding := selection
	colliding.ReviewBundlePath = reviewPath // memoized as a bundle before selected prompt capture
	if _, err := prepareInitialV3WithDependencies(colliding, func() (*InstalledSession, error) { return preparationSession(t, nil), nil }, deps); err == nil {
		t.Fatal("out-of-root selected prompt admitted through earlier Review-bundle ledger key")
	}
	if retained, err := os.ReadFile(sharedOutside); err != nil || !slices.Equal(retained, bundleBytes) {
		t.Fatalf("refusal changed original bundle bytes: %v", err)
	}
	if _, err := os.Stat(storage); !os.IsNotExist(err) {
		t.Fatalf("colliding prompt refusal created draft: %v", err)
	}
	if err := os.Remove(reviewPath); err != nil {
		t.Fatal(err)
	}
	writePreparationFile(t, filepath.Join(root, "prompts", "review-inside.md"), []byte("selected:review"))
	if err := os.Symlink("review-inside.md", reviewPath); err != nil {
		t.Fatal(err)
	}
	inside, err := prepareInitialV3WithDependencies(selection, func() (*InstalledSession, error) { return preparationSession(t, nil), nil }, deps)
	if err != nil || !slices.Equal(inside.Prompts[2].Bytes, []byte("selected:review")) {
		t.Fatalf("in-root selected prompt link refused or changed: %v", err)
	}
	if err := os.Remove(reviewPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(reviewPath, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := prepareInitialV3WithDependencies(selection, func() (*InstalledSession, error) { return preparationSession(t, nil), nil }, deps); err == nil || !strings.Contains(err.Error(), string(PreparationNonRegular)) {
		t.Fatalf("selected directory lost nonregular refusal classification: %v", err)
	}
	if err := os.Remove(reviewPath); err != nil {
		t.Fatal(err)
	}
	writePreparationFile(t, reviewPath, []byte("selected:review"))
	target := string(controlledCatalogV4("/credential-looking/SECRET-client"))
	missingReview := strings.Replace(target, "review-response-v1-shared-v2, ", "", 1)
	if missingReview == target {
		t.Fatal("target fixture has no expected projection to remove")
	}
	writePreparationFile(t, filepath.Join(root, "target-catalog.yaml"), []byte(missingReview))
	if _, err := prepareInitialV3WithDependencies(selection, func() (*InstalledSession, error) { return preparationSession(t, nil), nil }, deps); err == nil || !strings.Contains(err.Error(), "target_resolution_failed") && !strings.Contains(err.Error(), "target_projection_failed") {
		t.Fatalf("incompatible target projection admitted or misclassified: %v", err)
	}
	if _, err := os.Stat(storage); !os.IsNotExist(err) {
		t.Fatalf("target refusal created draft: %v", err)
	}
	fallbackProfile := strings.Replace(profile, "ordered_inference_targets: [generalist-primary]", "ordered_inference_targets: [generalist-primary, fallback-secondary]", 1)
	fallbackProfile = strings.Replace(fallbackProfile, "automatic_fallback_tolerance: 0", "automatic_fallback_tolerance: 1", 1)
	if fallbackProfile == profile {
		t.Fatal("fallback profile fixture did not change")
	}
	writePreparationFile(t, filepath.Join(root, "profiles.yaml"), []byte(fallbackProfile))
	fallbackCatalog := target + `  - alias: fallback-secondary
    realization: {client_ref: controlled, model: fallback, supported_projection_refs: [grouping-response-v1-shared], dispatch_options: {same_prefix_follower_offset_ms: 0}}
`
	writePreparationFile(t, filepath.Join(root, "target-catalog.yaml"), []byte(fallbackCatalog))
	if _, err := prepareInitialV3WithDependencies(selection, func() (*InstalledSession, error) { return preparationSession(t, nil), nil }, deps); err == nil || !strings.Contains(err.Error(), "target_projection_failed") {
		t.Fatalf("compatible first target concealed incompatible fallback: %v", err)
	}
	if _, err := os.Stat(storage); !os.IsNotExist(err) {
		t.Fatalf("fallback refusal created draft: %v", err)
	}
}

func mustProfileCatalogV3Schema(t *testing.T) []byte {
	t.Helper()
	shape, err := productschema.Read("profile-catalog-v4.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	return shape
}

func TestIDOnlySelectedPromptCaptureAndInactiveOrigin(t *testing.T) {
	profiles, err := DecodeProfileCatalogV4([]byte(reviewOnlyProfileV3), SemanticSourceUser)
	if err != nil {
		t.Fatal(err)
	}
	focuses, err := DecodeFocusCatalogV2([]byte(reviewOnlyFocusV2), SemanticSourceUser)
	if err != nil {
		t.Fatal(err)
	}
	prompts, err := DecodePromptCatalogV2([]byte(reviewOnlyPromptsV2), SemanticSourceUser)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	for _, entry := range prompts.Prompts[:4] {
		name := filepath.Join(root, entry.File)
		if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte("selected:"+entry.PromptID), 0600); err != nil {
			t.Fatal(err)
		}
	}
	// The fifth valid catalog entry has no file on disk; a disabled/unselected
	// entry must neither be opened nor receive a selected prompt origin.
	ledger := newCaptureLedger(defaultCaptureOpen)
	selected, captured, err := compileSelectedPromptsV3(ledger, nil, root, SemanticSourceUser, contentRefForBytes([]byte(reviewOnlyPromptsV2)), prompts, profiles.Profiles[0], focuses.Focuses[0])
	if err != nil || len(selected) != 4 || len(captured) != 4 || len(ledger.entries) != 4 {
		t.Fatalf("captured enabled kinds only: %#v %#v %v", selected, captured, err)
	}
	for i, prompt := range selected {
		if prompt.PromptID == "unused-custom" || string(prompt.Bytes) != "selected:"+prompt.PromptID || prompt.PromptKind != []PromptKind{PromptKindFocus, PromptKindPersona, PromptKindReview, PromptKindReviewControlDisplay}[i] {
			t.Fatalf("lost exact kind/ID/content at %d: %+v", i, prompt)
		}
		if prompt.Content != contentRefForBytes(prompt.Bytes) || prompt.Content != captured[i].ref {
			t.Fatalf("capture ref differs for %s", prompt.PromptID)
		}
	}
	name := filepath.Join(root, "prompts", "review.md")
	if err := os.Remove(name); err != nil {
		t.Fatal(err)
	}
	replayed, _, err := compileSelectedPromptsV3(ledger, nil, root, SemanticSourceUser, contentRefForBytes([]byte(reviewOnlyPromptsV2)), prompts, profiles.Profiles[0], focuses.Focuses[0])
	if err != nil || !slices.Equal(replayed[2].Bytes, selected[2].Bytes) {
		t.Fatalf("captured prompt changed after source removal: %v", err)
	}
}

// Full-stage capture is only an initial-origin obligation here: the actual
// Framing/Options model consumers are independently exercised in later slices.
func TestCaptureAllEnabledPromptV3KindsAndConditionalExclusions(t *testing.T) {
	base, err := DecodeProfileCatalogV4([]byte(reviewOnlyProfileV3), SemanticSourceUser)
	if err != nil {
		t.Fatal(err)
	}
	allKinds := []PromptKind{
		PromptKindFocus, PromptKindPersona, PromptKindReview, PromptKindReviewControlDisplay,
		PromptKindFramingInputDisplay, PromptKindFramingBallot,
		PromptKindFramingCounsel, PromptKindFramingQuestionGeneration, PromptKindFramingQuestionsDisplay,
		PromptKindRemediationPortfolioDisplay, PromptKindOptionsInputDisplay,
		PromptKindOptionGeneration, PromptKindOptionEvaluation, PromptKindOptionChoiceDisplay,
		PromptKindImplementationDispositionDisplay,
	}
	catalog := PromptCatalogV2{PromptCatalogVersion: 2}
	for _, kind := range allKinds {
		if kind == PromptKindFocus || kind == PromptKindPersona || kind == PromptKindReview || kind == PromptKindReviewControlDisplay {
			continue
		}
		catalog.Prompts = append(catalog.Prompts, promptEntryV2{PromptID: string(kind) + "-custom", File: "prompts/" + string(kind) + ".md"})
	}
	first, err := DecodePromptCatalogV2([]byte(reviewOnlyPromptsV2), SemanticSourceUser)
	if err != nil {
		t.Fatal(err)
	}
	catalog.Prompts = append(first.Prompts, catalog.Prompts...)
	catalog.Prompts = append(catalog.Prompts, promptEntryV2{PromptID: "extra-inert", File: "prompts/extra-inert.md"})
	promptBytes, err := yaml.Marshal(catalog)
	if err != nil {
		t.Fatal(err)
	}
	for _, variant := range []struct {
		name, strategy, mode string
		questions            int
		want                 []PromptKind
	}{
		{"chorus cross-scored", "component_preserving_chorus", "cross_scored", 4, []PromptKind{PromptKindFocus, PromptKindPersona, PromptKindReview, PromptKindReviewControlDisplay, PromptKindFramingInputDisplay, PromptKindFramingBallot, PromptKindFramingCounsel, PromptKindFramingQuestionGeneration, PromptKindFramingQuestionsDisplay, PromptKindRemediationPortfolioDisplay, PromptKindOptionsInputDisplay, PromptKindOptionGeneration, PromptKindOptionEvaluation, PromptKindOptionChoiceDisplay, PromptKindImplementationDispositionDisplay}},
		{"chorus zero questions disabled", "component_preserving_chorus", "generated_only", 0, []PromptKind{PromptKindFocus, PromptKindPersona, PromptKindReview, PromptKindReviewControlDisplay, PromptKindFramingInputDisplay, PromptKindFramingBallot, PromptKindFramingCounsel, PromptKindRemediationPortfolioDisplay, PromptKindOptionsInputDisplay, PromptKindOptionGeneration, PromptKindOptionChoiceDisplay, PromptKindImplementationDispositionDisplay}},
	} {
		t.Run(variant.name, func(t *testing.T) {
			profile := base.Profiles[0]
			profile.ReviewChorus.Roles[0].OrderedTargetAliases = []string{"generalist-primary"}
			profile.FramingStrategy = variant.strategy
			profile.Framing = &framingPolicyV3{MaxParallelCalls: 0}
			profile.OptionsChorus = &optionsChorusV3{Roles: []string{"reviewer"}, GenerationContext: "framed_general", MaxCandidatesPerMember: 2, MaxParallelCalls: 9}
			profile.Posture = &postureV3{OptionMode: variant.mode}
			ref := func(kind PromptKind) *promptIDV2 { return &promptIDV2{PromptID: string(kind) + "-custom"} }
			profile.PromptRefs.FramingInputDisplay = ref(PromptKindFramingInputDisplay)
			profile.PromptRefs.OptionsInputDisplay = ref(PromptKindOptionsInputDisplay)
			profile.PromptRefs.OptionGeneration = ref(PromptKindOptionGeneration)
			profile.PromptRefs.OptionChoiceDisplay = ref(PromptKindOptionChoiceDisplay)
			profile.PromptRefs.ImplementationDispositionDisplay = &reportDisplayPromptV3{PromptID: ref(PromptKindImplementationDispositionDisplay).PromptID}
			if variant.mode == "cross_scored" {
				profile.OptionsChorus.Roles = []string{"reviewer", "compiler"}
				profile.ReviewChorus.RequiredRoles = []string{"reviewer", "compiler"}
				profile.PromptRefs.OptionEvaluation = ref(PromptKindOptionEvaluation)
			}
			second := profile.ReviewChorus.Roles[0]
			second.RoleID = "compiler"
			profile.ReviewChorus.Roles = append(append([]Role{}, profile.ReviewChorus.Roles...), second)
			profile.ReviewChorus.MinSuccessfulRoles = 2
			profile.FramingChorus = &framingChorusV3{QuestionReviewRole: "reviewer", Size: 2, RequiredRoles: []string{"reviewer"}, MemberBallotLimits: BallotLimits{MaxMajorEffortSelections: 1, MaxBoundaryAmendments: 1}, CounselPriorityLimits: map[string]int{"high": 2, "medium": 4, "low": 100}}
			profile.QuestionPolicy = &questionPolicyV3{MaxImmediateQuestions: variant.questions}
			profile.PromptRefs.FramingBallot = ref(PromptKindFramingBallot)
			profile.PromptRefs.FramingCounsel = ref(PromptKindFramingCounsel)
			profile.PromptRefs.RemediationPortfolioDisplay = ref(PromptKindRemediationPortfolioDisplay)
			if variant.questions > 0 {
				profile.PromptRefs.FramingQuestionGeneration = ref(PromptKindFramingQuestionGeneration)
				profile.PromptRefs.FramingQuestionsDisplay = ref(PromptKindFramingQuestionsDisplay)
			}
			profilesBytes, e := yaml.Marshal(profileCatalogV4{CatalogVersion: 4, Profiles: []ProfileV3{profile}})
			if e != nil {
				t.Fatal(e)
			}
			if _, e := DecodeProfileCatalogV4(profilesBytes, SemanticSourceUser); e != nil {
				t.Fatalf("synthetic complete profile is invalid: %v", e)
			}
			configHome := t.TempDir()
			root := filepath.Join(configHome, "chorus-review")
			if e := os.Mkdir(root, 0700); e != nil {
				t.Fatal(e)
			}
			storage := filepath.Join(t.TempDir(), "uncreated")
			bundle := filepath.Join(t.TempDir(), "bundle.yaml")
			writePreparationFile(t, bundle, []byte("review_bundle_version: 1\nsource_base_dir: /presented\nsources:\n  - {source_ref: plan, artifact_role: plan, blob_ref: sha256:presented}\n"))
			writePreparationFile(t, filepath.Join(root, "config.yaml"), []byte("configuration_version: 1\nprofiles_catalog: profiles.yaml\nfocuses_catalog: focuses.yaml\nprompts_catalog: prompts.yaml\ntarget_catalog: target-catalog.yaml\nstorage_root: "+storage+"\n"))
			writePreparationFile(t, filepath.Join(root, "profiles.yaml"), profilesBytes)
			writePreparationFile(t, filepath.Join(root, "focuses.yaml"), []byte(reviewOnlyFocusV2))
			writePreparationFile(t, filepath.Join(root, "prompts.yaml"), promptBytes)
			targets := strings.Replace(string(controlledCatalogV4("/credential-looking/SECRET-client")), "review-response-v1-shared-v2,", "review-response-v1-shared-v2, raw-finding-ballot-response-v2-shared, semantic-framing-questions-v1-shared, problem-counsel-v2-shared, framed-option-candidates-general-v2-shared, framed-option-evaluations-v2-shared,", 1)
			if variant.questions == 0 {
				targets = strings.ReplaceAll(targets, "semantic-framing-questions-v1-shared, ", "")
			}
			writePreparationFile(t, filepath.Join(root, "target-catalog.yaml"), []byte(targets))
			entries := map[string]promptEntryV2{}
			for _, entry := range catalog.Prompts {
				entries[entry.PromptID] = entry
			}
			byKind := map[PromptKind]string{PromptKindFocus: "focus-custom", PromptKindPersona: "persona-custom", PromptKindReview: "review-custom", PromptKindReviewControlDisplay: "control-custom"}
			for _, kind := range allKinds {
				if _, ok := byKind[kind]; !ok {
					byKind[kind] = string(kind) + "-custom"
				}
			}
			if e := os.MkdirAll(filepath.Join(root, "prompts"), 0700); e != nil {
				t.Fatal(e)
			}
			for _, kind := range variant.want {
				entry := entries[byKind[kind]]
				writePreparationFile(t, filepath.Join(root, entry.File), []byte("selected:"+entry.PromptID))
			}
			opens := map[string]int{}
			deps := preparationDependencies{userConfigDir: func() (string, error) { return configHome, nil }, openFile: func(name string) (captureFile, error) { opens[name]++; return defaultCaptureOpen(name) }}
			prepared, e := prepareInitialV3WithDependencies(InitialSelection{ProfileID: "custom", FocusID: "custom", ReviewBundlePath: bundle}, func() (*InstalledSession, error) { return preparationSession(t, nil), nil }, deps)
			if e != nil {
				t.Fatalf("valid full-stage %s capture refused: %v", variant.name, e)
			}
			want := append([]PromptKind{}, variant.want...)
			slices.Sort(want)
			if len(prepared.Prompts) != len(want) || len(prepared.CapturedInputs) != len(want)+6 {
				t.Fatalf("enabled selection size differs: prompts=%d inputs=%d want=%d", len(prepared.Prompts), len(prepared.CapturedInputs), len(want))
			}
			for i, kind := range want {
				selected, raw := prepared.Prompts[i], prepared.CapturedInputs[i+5]
				if selected.PromptKind != kind || selected.PromptID != byKind[kind] || string(selected.Bytes) != "selected:"+byKind[kind] || selected.Content != raw.Origin.ContentRef || selected.OriginRef != raw.Origin.OriginID || !slices.Equal(selected.Bytes, raw.Bytes) {
					t.Fatalf("selected kind %s lost exact ID/bytes/origin/ref: %+v %+v", kind, selected, raw.Origin)
				}
			}
			for _, kind := range allKinds {
				if slices.Contains(want, kind) {
					continue
				}
				if opens[filepath.Join(root, entries[byKind[kind]].File)] != 0 {
					t.Fatalf("disabled kind %s was opened", kind)
				}
			}
			if opens[filepath.Join(root, "prompts/extra-inert.md")] != 0 {
				t.Fatal("unselected prompt entered initial capture")
			}
			if _, e := os.Stat(storage); !os.IsNotExist(e) {
				t.Fatalf("capture created a draft/run: %v", e)
			}
		})
	}
}

func TestReviewOptionalRoleConfigurationV4(t *testing.T) {
	oneOptional := strings.Replace(reviewOnlyProfileV3, "required_roles: [reviewer]", "required_roles: []", 1)
	multi := strings.Replace(reviewOnlyProfileV3,
		"        - {role_id: reviewer, instruction: Review the sources., ordered_inference_targets: [reviewer-primary]}",
		"        - {role_id: reviewer, instruction: Review the sources., ordered_inference_targets: [reviewer-primary]}\n        - {role_id: observer, instruction: Review independently., ordered_inference_targets: [reviewer-primary]}", 1)
	for name, input := range map[string]string{
		"one role required":                          reviewOnlyProfileV3,
		"one role optional, min one":                 oneOptional,
		"multi-role first required, second optional": multi,
		"review-only optional first":                 strings.Replace(multi, "required_roles: [reviewer]", "required_roles: [observer]", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := DecodeProfileCatalogV4([]byte(input), SemanticSourceUser); err != nil {
				t.Fatalf("valid Review roster refused: %v", err)
			}
		})
	}
	zeroMinimum := strings.Replace(oneOptional, "min_successful_roles: 1", "min_successful_roles: 0", 1)
	if _, err := DecodeProfileCatalogV4([]byte(zeroMinimum), SemanticSourceUser); err == nil {
		t.Fatal("zero-result Review minimum admitted")
	}
}

func TestConfiguredFramingStageMatrixV3(t *testing.T) {
	chorus := strings.Replace(reviewOnlyProfileV3,
		"        - {role_id: reviewer, instruction: Review the sources., ordered_inference_targets: [reviewer-primary]}",
		"        - {role_id: reviewer, instruction: Review the sources., ordered_inference_targets: [reviewer-primary]}\n        - {role_id: compiler, instruction: Compile., ordered_inference_targets: [reviewer-primary]}", 1)
	chorus = strings.Replace(chorus, "required_roles: [reviewer]\n      min_successful_roles: 1", "required_roles: [reviewer, compiler]\n      min_successful_roles: 2", 1)
	chorus = strings.Replace(chorus, "    prompt_refs:\n", `    framing_strategy: component_preserving_chorus
    framing: {max_parallel_calls: 0}
    framing_chorus:
      question_review_role: compiler
      size: 2
      required_roles: [reviewer, compiler]
      member_ballot_limits: {max_major_effort_selections: 1, max_boundary_amendments: 1}
      counsel_priority_limits: {high: 2, medium: 4, low: 100}
    question_policy: {max_immediate_questions: 4}
    prompt_refs:
      framing_input_display: {prompt_id: framing-input}
      framing_question_generation: {prompt_id: question-generation}
      framing_ballot: {prompt_id: ballot}
      framing_counsel: {prompt_id: counsel}
      framing_questions_display: {prompt_id: questions}
      remediation_portfolio_display: {prompt_id: portfolio}
`, 1)
	chorusWithSizedOptions := strings.Replace(chorus, "    prompt_refs:\n", `    options_chorus:
      size: 2
      generation_context: framed_general
      max_candidates_per_member: 2
      max_parallel_calls: 9
    posture: {option_mode: generated_only}
    prompt_refs:
      options_input_display: {prompt_id: options-input}
      option_generation: {prompt_id: generation}
      option_choice_display: {prompt_id: choice}
      implementation_disposition_display: {prompt_id: report}
`, 1)
	schema, err := productschema.Read("profile-catalog-v4.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{"chorus": chorus, "chorus sized Options": chorusWithSizedOptions} {
		t.Run(name, func(t *testing.T) {
			value, err := DecodeProfileCatalogV4([]byte(data), SemanticSourceUser)
			if err != nil {
				t.Fatalf("valid %s stage refused: %v", name, err)
			}
			serialized, err := json.Marshal(value)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := responsecontract.Validate(schema, serialized); err != nil {
				t.Fatalf("stage fails schema: %v", err)
			}
		})
	}
	for name, data := range map[string]string{
		"unsupported strategy":        strings.Replace(chorus, "framing_strategy: component_preserving_chorus", "framing_strategy: single_proposer", 1),
		"chorus without question cap": strings.Replace(chorus, "    question_policy: {max_immediate_questions: 4}\n", "", 1),
		"chorus-local capacity":       strings.Replace(chorus, "      question_review_role: compiler\n", "      question_review_role: compiler\n      max_parallel_calls: 0\n", 1),
		"framing null capacity":       strings.Replace(chorus, "framing: {max_parallel_calls: 0}", "framing: {max_parallel_calls: null}", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := DecodeProfileCatalogV4([]byte(data), SemanticSourceUser); err == nil {
				t.Fatal("invalid optional stage admitted")
			}
		})
	}
}

func TestOptionsNeedsActualFramingAndCompleteSelectedBindingsV3(t *testing.T) {
	framed := strings.Replace(nativeFramingProfile051(), "    prompt_refs:\n", `    options_chorus:
      roles: [reviewer]
      generation_context: framed_general
      max_candidates_per_member: 2
      max_parallel_calls: 9
    posture: {option_mode: generated_only}
    prompt_refs:
      options_input_display: {prompt_id: options-input}
      option_generation: {prompt_id: generation}
      option_choice_display: {prompt_id: choice}
      implementation_disposition_display: {prompt_id: report}
`, 1)
	value, err := DecodeProfileCatalogV4([]byte(framed), SemanticSourceUser)
	if err != nil || value.Profiles[0].OptionsChorus == nil {
		t.Fatalf("valid framed Options refused: %+v %v", value, err)
	}
	schema, err := productschema.Read("profile-catalog-v4.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := responsecontract.Validate(schema, canonical); err != nil {
		t.Fatalf("Options fails complete schema: %v", err)
	}
	for name, input := range map[string]string{
		"empty roster":                 strings.Replace(framed, "      roles: [reviewer]\n      generation_context", "      roles: []\n      generation_context", 1),
		"unknown role":                 strings.Replace(framed, "      roles: [reviewer]\n      generation_context", "      roles: [absent]\n      generation_context", 1),
		"incompatible candidate limit": strings.Replace(framed, "max_candidates_per_member: 2", "max_candidates_per_member: 4", 1),
		"missing posture":              strings.Replace(framed, "    posture: {option_mode: generated_only}\n", "", 1),
		"null optional size":           strings.Replace(framed, "      roles: [reviewer]\n      generation_context", "      roles: [reviewer]\n      size: null\n      generation_context", 1),
		"both roles and size":          strings.Replace(framed, "      roles: [reviewer]\n      generation_context", "      roles: [reviewer]\n      size: 1\n      generation_context", 1),
		"missing Options input":        strings.Replace(framed, "      options_input_display: {prompt_id: options-input}\n", "", 1),
		"missing Options capacity":     strings.Replace(framed, "      max_parallel_calls: 9\n", "", 1),
		"implicit context":             strings.Replace(framed, "generation_context: framed_general", "generation_context: implicit", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := DecodeProfileCatalogV4([]byte(input), SemanticSourceUser); err == nil {
				t.Fatal("invalid Options configuration admitted")
			}
		})
	}
}

func TestProfileV3AdversarialSourcePresence(t *testing.T) {
	chorus := strings.Replace(reviewOnlyProfileV3,
		"        - {role_id: reviewer, instruction: Review the sources., ordered_inference_targets: [reviewer-primary]}",
		"        - {role_id: reviewer, instruction: Review the sources., ordered_inference_targets: [reviewer-primary]}\n        - {role_id: compiler, instruction: Compile., ordered_inference_targets: [reviewer-primary]}", 1)
	chorus = strings.Replace(chorus, "min_successful_roles: 1", "min_successful_roles: 2", 1)
	chorus = strings.Replace(chorus, "    prompt_refs:\n", `    framing_strategy: component_preserving_chorus
    framing: {max_parallel_calls: 0}
    framing_chorus:
      question_review_role: reviewer
      size: 2
      required_roles: [reviewer]
      member_ballot_limits: {max_major_effort_selections: 0, max_boundary_amendments: 1}
      counsel_priority_limits: {high: 2, medium: 4, low: 100}
    question_policy: {max_immediate_questions: 0}
    prompt_refs:
      framing_input_display: {prompt_id: framing-input}
      framing_ballot: {prompt_id: ballot}
      framing_counsel: {prompt_id: counsel}
      remediation_portfolio_display: {prompt_id: portfolio}
`, 1)
	validChorus := strings.Replace(chorus, "required_roles: [reviewer]\n      min_successful_roles", "required_roles: [reviewer, compiler]\n      min_successful_roles", 1)
	for name, data := range map[string]string{
		"null Review override":          strings.Replace(reviewOnlyProfileV3, "instruction: Review the sources.,", "instruction: Review the sources., review_instruction: null,", 1),
		"empty disabled strategy":       strings.Replace(reviewOnlyProfileV3, "    prompt_refs:\n", "    framing_strategy: \"\"\n    prompt_refs:\n", 1),
		"null disabled prompt":          strings.Replace(reviewOnlyProfileV3, "      review_control_display: {prompt_id: control-custom}", "      review_control_display: {prompt_id: control-custom}\n      framing_input_display: null", 1),
		"null inactive legacy grouping": strings.Replace(reviewOnlyProfileV3, "      review_control_display: {prompt_id: control-custom}", "      review_control_display: {prompt_id: control-custom}\n      grouping: null", 1),
		"null ballot limit":             strings.Replace(validChorus, "max_major_effort_selections: 0", "max_major_effort_selections: null", 1),
		"missing ballot limit":          strings.Replace(validChorus, "max_major_effort_selections: 0, ", "", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := DecodeProfileCatalogV4([]byte(data), SemanticSourceUser); err == nil {
				t.Fatal("source-presence counterexample admitted")
			}
		})
	}
	if _, err := DecodeProfileCatalogV4([]byte(chorus), SemanticSourceUser); err != nil {
		t.Fatalf("selectable optional Review member refused for Framing chorus: %v", err)
	}
	emptyOverride := strings.Replace(reviewOnlyProfileV3, "instruction: Review the sources.,", "instruction: Review the sources., review_instruction: \"\",", 1)
	if _, err := DecodeProfileCatalogV4([]byte(emptyOverride), SemanticSourceUser); err != nil {
		t.Fatalf("explicit empty Review override must retain the role-instruction fallback: %v", err)
	}
}

func TestReviewOnlyPresentBlocksAndObsoleteFieldsRefuse(t *testing.T) {
	for name, edit := range map[string]func(string) string{
		"missing review capacity":    func(s string) string { return strings.Replace(s, "      max_parallel_calls: 0\n", "", 1) },
		"null framing":               func(s string) string { return s + "    framing: null\n" },
		"empty framing":              func(s string) string { return s + "    framing: {}\n" },
		"orphan Options":             func(s string) string { return s + "    options_chorus: {max_parallel_calls: 0}\n" },
		"retired terminal binding":   func(s string) string { return s + "      terminal_response_display: {prompt_id: terminal-custom}\n" },
		"empty options":              func(s string) string { return s + "    options_chorus: {}\n" },
		"inapplicable chorus policy": func(s string) string { return s + "    framing_chorus: {max_parallel_calls: 0}\n" },
		"obsolete profile version": func(s string) string {
			return strings.Replace(s, "    plan_support:", "    version: 7\n    plan_support:", 1)
		},
		"obsolete prompt pair": func(s string) string {
			return strings.Replace(s, "{prompt_id: persona-custom}", "{prompt_id: persona-custom, prompt_version: 1}", 1)
		},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := DecodeProfileCatalogV4([]byte(edit(reviewOnlyProfileV3)), SemanticSourceUser); err == nil {
				t.Fatal("invalid present block or obsolete field admitted")
			}
		})
	}
	for name, input := range map[string]string{
		"focus obsolete pair": strings.Replace(reviewOnlyFocusV2, "{prompt_id: focus-custom}", "{prompt_id: focus-custom, prompt_version: 1}", 1),
		"focus unknown field": reviewOnlyFocusV2 + "unknown: true\n",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := DecodeFocusCatalogV2([]byte(input), SemanticSourceUser); err == nil {
				t.Fatal("invalid focus admitted")
			}
		})
	}
	for name, input := range map[string]string{
		"duplicate raw ID":        strings.Replace(reviewOnlyPromptsV2, "unused-custom", "review-custom", 1),
		"obsolete prompt version": strings.Replace(reviewOnlyPromptsV2, "file: prompts/review.md", "prompt_version: 1, file: prompts/review.md", 1),
		"escaping path":           strings.Replace(reviewOnlyPromptsV2, "prompts/unused.md", "../unused.md", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := DecodePromptCatalogV2([]byte(input), SemanticSourceUser); err == nil {
				t.Fatal("invalid prompt catalog admitted")
			}
		})
	}
}
