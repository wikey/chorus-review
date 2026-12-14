package run

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/responsecontract"
	"github.com/wikey/chorus-review/internal/store"
	productschema "github.com/wikey/chorus-review/schemas"
)

func TestMaterializeConfigurationResolutionV8CapturedBytes(t *testing.T) {
	profiles, err := catalog.DecodeProfileCatalogV4([]byte(`catalog_version: 4
profiles:
  - profile_id: edited
    plan_support: {goal_contract: optional, project_guidance: optional}
    review_chorus:
      roles:
        - {role_id: reviewer, instruction: Downstream lens., review_instruction: Different Review lens., ordered_inference_targets: [primary]}
      required_roles: [reviewer]
      min_successful_roles: 1
      automatic_fallback_tolerance: 0
      max_parallel_calls: 0
    prompt_refs:
      persona: {prompt_id: persona-edited}
      review: {prompt_id: review-edited}
      review_control_display: {prompt_id: control-edited}
`), catalog.SemanticSourceUser)
	if err != nil {
		t.Fatal(err)
	}
	focuses, err := catalog.DecodeFocusCatalogV2([]byte(`catalog_version: 2
focuses:
  - focus_id: edited
    version: 1
    review_prompt_ref: {prompt_id: focus-edited}
    required_artifact_roles: [plan]
    optional_artifact_roles: []
`), catalog.SemanticSourceUser)
	if err != nil {
		t.Fatal(err)
	}
	storage, _, err := store.OpenWriter(filepath.Join(t.TempDir(), "run"))
	if err != nil {
		t.Fatal(err)
	}
	put := func(data []byte) store.ContentRef {
		t.Helper()
		ref, err := storage.PutBlob(data)
		if err != nil {
			t.Fatal(err)
		}
		return ref
	}
	sourcePath := filepath.Join(t.TempDir(), "removed-catalog.yaml")
	if err := os.WriteFile(sourcePath, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	inputs := make([]catalog.CapturedConfigurationInput, 10)
	kinds := []catalog.ConfigurationInputKind{catalog.ConfigurationInputRoot, catalog.ConfigurationInputProfileCatalog, catalog.ConfigurationInputFocusCatalog, catalog.ConfigurationInputPromptCatalog, catalog.ConfigurationInputTargetCatalog, catalog.ConfigurationInputPrompt, catalog.ConfigurationInputPrompt, catalog.ConfigurationInputPrompt, catalog.ConfigurationInputPrompt, catalog.ConfigurationInputReviewBundle}
	for i, kind := range kinds {
		data := []byte("selected-source-" + string(rune('a'+i)))
		id, _ := catalog.ConfigurationOriginID(i + 1)
		class := catalog.OriginClassUser
		if i == 9 {
			class = catalog.OriginClassPresented
		}
		inputs[i] = catalog.CapturedConfigurationInput{Origin: catalog.ConfigurationOriginV1{OriginID: id, InputKind: kind, OriginClass: class, AbsolutePath: sourcePath, ContentRef: contentRefForCapturedBytes(data)}, Bytes: data}
	}
	prompts := make([]catalog.CompiledPromptV3, 0, 4)
	for i, cell := range []struct {
		kind catalog.PromptKind
		id   string
	}{
		{catalog.PromptKindFocus, "focus-edited"}, {catalog.PromptKindPersona, "persona-edited"}, {catalog.PromptKindReview, "review-edited"}, {catalog.PromptKindReviewControlDisplay, "control-edited"},
	} {
		prompts = append(prompts, catalog.CompiledPromptV3{PromptKind: cell.kind, PromptID: cell.id, SourceClass: catalog.SemanticSourceUser, PromptCatalogRef: inputs[3].Origin.ContentRef, OriginRef: inputs[5+i].Origin.OriginID, Content: inputs[5+i].Origin.ContentRef, Bytes: inputs[5+i].Bytes})
	}
	profileShape, err := productschema.Read("profile-catalog-v4.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	focusShape, err := productschema.Read("focus-catalog-v2.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	promptShape, err := productschema.Read("prompt-catalog-v2.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	target := catalog.ResolvedTarget{TargetRef: "target", ClientRef: "client", WiringKind: "mcp_stdio", ClientProfileSHA256: put([]byte("client-profile")).BlobRef, SupportedProjectionRefs: []string{catalog.SuccessorReviewProjectionRef}}
	p := catalog.PreparedConfigurationV3{Profile: profiles.Profiles[0], Focus: focuses.Focuses[0], SemanticSourceClass: catalog.SemanticSourceUser, TargetCatalogSource: catalog.TargetCatalogSourceUser, CapturedInputs: inputs, Prompts: prompts, TargetCatalogRef: inputs[4].Origin.ContentRef, ReviewBundleRef: inputs[9].Origin.ContentRef,
		ProfileCatalogSchemaRef: put(profileShape), FocusCatalogSchemaRef: put(focusShape), PromptCatalogSchemaRef: put(promptShape), CapturedTargets: []catalog.ResolvedTarget{target}, TargetAliases: map[string]string{"primary": "target"}, Roles: []catalog.PreparedRole{{Role: profiles.Profiles[0].ReviewChorus.Roles[0], Targets: []catalog.ResolvedTarget{target}}}}
	if err := os.Remove(sourcePath); err != nil {
		t.Fatal(err)
	}
	ref, err := materializeConfigurationResolutionV8(storage, p, put([]byte("bundle-binding")), put([]byte("review-schema")), put([]byte("review-control-facts")), put([]byte("review-control-response")), put([]byte("support")), planSupportWire{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	content, err := storage.ReadBlob(ref)
	if err != nil {
		t.Fatal(err)
	}
	value, err := DecodeConfigurationResolutionV8(content)
	if err != nil {
		t.Fatal(err)
	}
	if value.EffectiveProfile.ProfileID != "edited" || value.EffectiveProfile.ProfileCatalogSchemaRef != p.ProfileCatalogSchemaRef || len(value.PromptBindings) != 4 || len(value.Origins) != 10 {
		t.Fatalf("materialized v8 lost captured selection: %+v", value)
	}
	if value.ResolvedRoles[0].RoleInstructionRef == value.ResolvedRoles[0].ReviewInstructionRef {
		t.Fatal("Review override replaced or collapsed downstream lens")
	}
	for _, item := range inputs {
		b, err := storage.ReadBlob(item.Origin.ContentRef)
		if err != nil || string(b) != string(item.Bytes) {
			t.Fatalf("captured-only source %s: %s %v", item.Origin.OriginID, b, err)
		}
	}
}

func TestConfigurationResolutionV8CapturedReviewOnly(t *testing.T) {
	ref := func(label string) store.ContentRef { return contentRefForCapturedBytes([]byte(label)) }
	origins := make([]catalog.ConfigurationOriginV1, 10)
	kinds := []catalog.ConfigurationInputKind{
		catalog.ConfigurationInputRoot, catalog.ConfigurationInputProfileCatalog, catalog.ConfigurationInputFocusCatalog, catalog.ConfigurationInputPromptCatalog,
		catalog.ConfigurationInputTargetCatalog, catalog.ConfigurationInputPrompt, catalog.ConfigurationInputPrompt,
		catalog.ConfigurationInputPrompt, catalog.ConfigurationInputPrompt, catalog.ConfigurationInputReviewBundle,
	}
	for i, kind := range kinds {
		id, _ := catalog.ConfigurationOriginID(i + 1)
		class := catalog.OriginClassUser
		if i == 9 {
			class = catalog.OriginClassPresented
		}
		origins[i] = catalog.ConfigurationOriginV1{OriginID: id, InputKind: kind, OriginClass: class, AbsolutePath: "/configuration/" + id, ContentRef: ref("origin-" + id)}
	}
	prompts := []catalog.CompiledPromptV3{}
	for i, cell := range []struct {
		kind catalog.PromptKind
		id   string
	}{
		{catalog.PromptKindFocus, "focus-custom"}, {catalog.PromptKindPersona, "persona-custom"},
		{catalog.PromptKindReview, "review-custom"}, {catalog.PromptKindReviewControlDisplay, "control-custom"},
	} {
		prompts = append(prompts, catalog.CompiledPromptV3{PromptKind: cell.kind, PromptID: cell.id, SourceClass: catalog.SemanticSourceUser, PromptCatalogRef: origins[3].ContentRef, OriginRef: origins[5+i].OriginID, Content: origins[5+i].ContentRef})
	}
	value := ConfigurationResolutionV8{
		ConfigurationResolutionSchema: ConfigurationResolutionSchemaV8,
		BundleBindingRef:              ref("bundle"), RootConfigurationRef: origins[0].ContentRef,
		SemanticSourceClass: catalog.SemanticSourceUser, Origins: origins,
		EffectiveProfile: EffectiveProfileV8{
			ProfileID: "custom", ProfileCatalogRef: origins[1].ContentRef, ProfileCatalogSchemaRef: ref("profile-catalog-v4.schema.json"),
			ResolvedProfileRef: ref("profile"), SourceClass: catalog.SemanticSourceUser, OriginRef: origins[1].OriginID,
			ReviewMaxParallelCalls: 0, AutomaticFallbackTolerance: 0,
			PersonaPromptRef: prompts[1].Content, ReviewPromptRef: prompts[2].Content,
		},
		EffectiveFocus: EffectiveFocusV8{
			FocusID: "custom", FocusVersion: 1, FocusCatalogRef: origins[2].ContentRef, FocusCatalogSchemaRef: ref("focus-catalog-v2.schema.json"),
			ResolvedFocusRef: ref("focus"), FocusPromptRef: prompts[0].Content, SourceClass: catalog.SemanticSourceUser, OriginRef: origins[2].OriginID,
		},
		PromptCatalogRef: origins[3].ContentRef, PromptCatalogSchemaRef: ref("prompt-catalog-v2.schema.json"), PromptBindings: prompts,
		SelectedTargetCatalogRef: origins[4].ContentRef, SelectedTargetCatalogSHA256: strings.TrimPrefix(origins[4].ContentRef.BlobRef, "sha256:"),
		CapturedTargetRegistryRef: ref("registry"), CapturedTargetRegistry: []ResolvedTargetV4{{
			TargetRef: "reviewer-primary", ClientRef: "client", WiringKind: "mcp_stdio", ClientProfileSHA256: ref("client-profile").BlobRef,
			ResolvedTargetRef: ref("target"), ResolvedClientRef: ref("client"), SupportedProjectionRefs: []string{catalog.SuccessorReviewProjectionRef},
		}},
		ResolvedRoles: []ResolvedRoleV8{{MemberID: "member-001", RoleID: "reviewer", RoleInstructionRef: ref("instruction"), ReviewInstructionRef: ref("review-instruction"),
			OrderedTargetAliases: []string{"reviewer-primary"}, OrderedTargetRefs: []string{"reviewer-primary"},
			RequiredDownstreamProjectionRefs: []string{catalog.SuccessorReviewProjectionRef}, MemberCompatibleTargetRefs: []string{"reviewer-primary"},
		}},
		ReviewConstructionBinding: ReviewConstructionBindingV2{ConstructionID: SuccessorReviewConstructionID, PersonaPromptRef: prompts[1].Content, FocusPromptRef: prompts[0].Content, ReviewPromptRef: prompts[2].Content,
			CanonicalReviewSchemaRef: ref("review-schema"), GenerationProjectionRef: ref("review-projection"), ResponseAuthorityRef: ref("authority"), SourcePresentationContractRef: ref("presentation")},
		ResponseContractRegistry: []ArtifactRef{{ArtifactType: "chorus-review.review-response.v1", Content: ref("review-schema")}},
		DeliberationBinding:      []ArtifactRef{}, ReviewBundleRef: origins[9].ContentRef, TargetCatalogSource: catalog.TargetCatalogSourceUser,
	}
	if err := ValidateConfigurationResolutionV8(value); err != nil {
		t.Fatalf("valid Review-only v8 capture refused: %v", err)
	}
	schema, err := productschema.Read("configuration-resolution-v8.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := responsecontract.Validate(schema, canonical); err != nil {
		t.Fatalf("v8 capture fails schema: %v", err)
	}
	if got, err := DecodeConfigurationResolutionV8(canonical); err != nil || len(got.PromptBindings) != 4 {
		t.Fatalf("typed v8 reader: %+v %v", got, err)
	}
	for name, mutate := range map[string]func(*ConfigurationResolutionV8){
		"profile schema ref":          func(v *ConfigurationResolutionV8) { v.EffectiveProfile.ProfileCatalogSchemaRef = store.ContentRef{} },
		"unselected Options capacity": func(v *ConfigurationResolutionV8) { cap := 9; v.EffectiveProfile.OptionsMaxParallelCalls = &cap },
		"reordered prompt": func(v *ConfigurationResolutionV8) {
			v.PromptBindings = append([]catalog.CompiledPromptV3{}, v.PromptBindings...)
			v.PromptBindings[0], v.PromptBindings[1] = v.PromptBindings[1], v.PromptBindings[0]
		},
		"detached target": func(v *ConfigurationResolutionV8) { v.CapturedTargetRegistryRef = store.ContentRef{} },
	} {
		t.Run(name, func(t *testing.T) {
			changed := value
			mutate(&changed)
			if ValidateConfigurationResolutionV8(changed) == nil {
				t.Fatal("invalid captured resolution accepted")
			}
		})
	}
	legacyPair := strings.Replace(string(canonical), `"prompt_id":"review-custom"`, `"prompt_id":"review-custom","prompt_version":"1"`, 1)
	if _, err := DecodeConfigurationResolutionV8([]byte(legacyPair)); err == nil {
		t.Fatal("obsolete prompt pair admitted into v8")
	}
}
