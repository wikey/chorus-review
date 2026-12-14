package run

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/wikey/chorus-review/internal/bundle"
	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/store"
	productschemas "github.com/wikey/chorus-review/schemas"
	"go.yaml.in/yaml/v3"
)

func successorRef(seed string) store.ContentRef {
	return store.ContentRef{BlobRef: "sha256:" + strings.Repeat(seed, 64), ByteLength: 1}
}

func validConfigurationResolutionV6() ConfigurationResolutionV6 {
	root, profileCatalog, focusCatalog, promptCatalog, targetCatalog := successorRef("0"), successorRef("1"), successorRef("2"), successorRef("3"), successorRef("4")
	persona, reviewPrompt, focus, control, reviewBundle := successorRef("5"), successorRef("6"), successorRef("7"), successorRef("8"), successorRef("9")
	origin := func(ordinal int, kind catalog.ConfigurationInputKind, ref store.ContentRef, path string) catalog.ConfigurationOriginV1 {
		id, _ := catalog.ConfigurationOriginID(ordinal)
		return catalog.ConfigurationOriginV1{OriginID: id, InputKind: kind, OriginClass: catalog.OriginClassUser, AbsolutePath: path, ContentRef: ref}
	}
	origins := []catalog.ConfigurationOriginV1{
		origin(1, catalog.ConfigurationInputRoot, root, "/config/config.yaml"),
		origin(2, catalog.ConfigurationInputProfileCatalog, profileCatalog, "/config/profiles.yaml"),
		origin(3, catalog.ConfigurationInputFocusCatalog, focusCatalog, "/config/focuses.yaml"),
		origin(4, catalog.ConfigurationInputPromptCatalog, promptCatalog, "/config/prompts.yaml"),
		origin(5, catalog.ConfigurationInputTargetCatalog, targetCatalog, "/config/targets.yaml"),
		origin(6, catalog.ConfigurationInputPrompt, persona, "/config/prompts/persona.md"),
		origin(7, catalog.ConfigurationInputPrompt, reviewPrompt, "/config/prompts/review.md"),
		origin(8, catalog.ConfigurationInputPrompt, focus, "/config/prompts/focus.md"),
		origin(9, catalog.ConfigurationInputPrompt, control, "/config/prompts/control.md"),
		{OriginID: "configuration-origin-000010", InputKind: catalog.ConfigurationInputReviewBundle, OriginClass: catalog.OriginClassPresented, AbsolutePath: "/work/review-bundle.yaml", ContentRef: reviewBundle},
	}
	prompt := func(kind catalog.PromptKind, id, originID string, content store.ContentRef) catalog.CompiledPrompt {
		return catalog.CompiledPrompt{PromptKind: kind, PromptID: id, PromptVersion: "1", SourceClass: catalog.SemanticSourceUser, PromptCatalogRef: promptCatalog, OriginRef: originID, Content: content}
	}
	prompts := []catalog.CompiledPrompt{
		prompt(catalog.PromptKindPersona, "persona", origins[5].OriginID, persona),
		prompt(catalog.PromptKindReview, "review", origins[6].OriginID, reviewPrompt),
		prompt(catalog.PromptKindFocus, "focus", origins[7].OriginID, focus),
		prompt(catalog.PromptKindReviewControlDisplay, "control", origins[8].OriginID, control),
	}
	hostRef := successorRef("a")
	return ConfigurationResolutionV6{
		ConfigurationResolutionSchema: ConfigurationResolutionSchemaV6,
		BundleBindingRef:              successorRef("b"),
		EffectiveProfile:              EffectiveProfileV6{ProfileID: "aria", ProfileVersion: 2, ProfileCatalogRef: profileCatalog, ResolvedProfileRef: successorRef("c"), PersonaPromptRef: persona, ReviewPromptRef: reviewPrompt, AutomaticFallbackTolerance: 1, SourceClass: catalog.SemanticSourceUser, OriginRef: origins[1].OriginID},
		EffectiveFocus:                EffectiveFocusV6{FocusID: "implementation-readiness", FocusVersion: 1, FocusCatalogRef: focusCatalog, ResolvedFocusRef: successorRef("d"), FocusPromptRef: focus, SourceClass: catalog.SemanticSourceUser, OriginRef: origins[2].OriginID},
		SelectedTargetCatalogRef:      targetCatalog, SelectedTargetCatalogSHA256: strings.Repeat("4", 64), CapturedTargetRegistryRef: successorRef("e"),
		ResolvedRoles:             []ResolvedRoleV4{{MemberID: "generalist", RoleID: "generalist", RoleInstructionRef: successorRef("f"), OrderedTargetAliases: []string{"fixture"}, OrderedTargetRefs: []string{"fixture"}, RequiredDownstreamProjectionRefs: []string{}, MemberCompatibleTargetRefs: []string{"fixture"}}},
		CapturedTargetRegistry:    []ResolvedTargetV4{{TargetRef: "fixture", ClientRef: "controlled", WiringKind: "mcp_stdio", ClientProfileSHA256: "sha256:" + strings.Repeat("0", 64), ResolvedTargetRef: successorRef("7"), ResolvedClientRef: hostRef, SupportedProjectionRefs: []string{"review-response-v1-shared-v2"}}},
		ReviewConstructionBinding: ReviewConstructionBindingV2{ConstructionID: SuccessorReviewConstructionID, PersonaPromptRef: persona, FocusPromptRef: focus, ReviewPromptRef: reviewPrompt, CanonicalReviewSchemaRef: successorRef("8"), GenerationProjectionRef: successorRef("9"), ResponseAuthorityRef: successorRef("a"), SourcePresentationContractRef: successorRef("b"), PlanSupportRef: contentRefPointer(successorRef("c")), GoalContractRef: contentRefPointer(successorRef("d"))},
		DeliberationBinding:       []ArtifactRef{}, ResponseContractRegistry: []ArtifactRef{{ArtifactType: "schema", Content: successorRef("8")}},
		RootConfigurationRef: root, SemanticSourceClass: catalog.SemanticSourceUser, Origins: origins, PromptCatalogRef: promptCatalog, PromptBindings: prompts, ReviewBundleRef: reviewBundle, TargetCatalogSource: catalog.TargetCatalogSourceUser,
	}
}

func validStateV5() State {
	step := "review"
	return State{StateSchema: StateSchemaV5, Run: RunState{RunID: "123e4567-e89b-42d3-a456-426614174000", Revision: 1, Status: "running", Origin: Origin{Kind: "root"}, NextInteractionNumber: 1}, Configuration: ConfigurationState{Catalogs: CatalogRefs{RootConfiguration: successorRef("0"), ReviewProfiles: successorRef("1"), Focuses: successorRef("2"), Prompts: successorRef("3"), TargetCatalog: successorRef("4")}, BundleBinding: ArtifactRef{ArtifactType: BundleBindingArtifactV1, Content: successorRef("b")}, Resolution: ArtifactRef{ArtifactType: ConfigurationResolutionArtifactV6, Content: successorRef("c")}}, SourcePackage: SourcePackage{ReviewBundleContent: successorRef("9"), SourceBaseDir: "/fixture", SourceRecords: []SourceRecord{}}, AssignmentExecution: AssignmentExecutionState{NextAssignmentNumber: 1, Assignments: []AssignmentState{}, Waves: []AssignmentWaveState{}}, ReviewControl: ReviewControlState{}, Steps: []StepState{{StepRef: step, StageRef: "review", Status: "running", Inputs: []ArtifactRef{}, Attempts: []ArtifactRef{}, Outputs: []ArtifactRef{}, Diagnostics: []ArtifactRef{}}}, NextStepRef: &step}
}

func TestStateV5StrictCodecAndIdentity(t *testing.T) {
	state := validStateV5()
	encoded, err := EncodeState(state)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeState(encoded)
	if err != nil || decoded.StateSchema != StateSchemaV5 || decoded.Configuration.Resolution.ArtifactType != ConfigurationResolutionArtifactV6 {
		t.Fatalf("decoded=%#v err=%v", decoded, err)
	}
	for name, mutate := range map[string]func([]byte) []byte{
		"unknown field":      func(b []byte) []byte { return append(b, []byte("unknown: true\n")...) },
		"multiple documents": func(b []byte) []byte { return append(b, []byte("---\n{}\n")...) },
		"v1 schema": func(b []byte) []byte {
			return bytes.Replace(b, []byte(StateSchemaV5), []byte("chorus-review.state.v4"), 1)
		},
		"mixed resolution": func(b []byte) []byte {
			return bytes.Replace(b, []byte(ConfigurationResolutionArtifactV6), []byte("chorus-review.configuration-resolution.v5"), 1)
		},
		"missing catalog ref": func(b []byte) []byte {
			return bytes.Replace(b, []byte("sha256:"+strings.Repeat("1", 64)), []byte("missing"), 1)
		},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := DecodeState(mutate(encoded)); err == nil {
				t.Fatal("invalid successor state accepted")
			}
		})
	}
}

func TestPredecessorStateFixtureRejectsWithoutChangingBytes(t *testing.T) {
	path := "../../testdata/predecessor-top-level/state-v3.yaml"
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeState(before); err == nil {
		t.Fatal("predecessor state accepted")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("predecessor fixture changed: %v", err)
	}
}

func TestActiveStateRejectsPreCutoverSchema(t *testing.T) {
	encoded, err := EncodeState(validStateV5())
	if err != nil {
		t.Fatal(err)
	}
	old := bytes.Replace(encoded, []byte(StateSchemaV5), []byte("chorus-review.state.v4"), 1)
	if _, err := DecodeState(old); err == nil {
		t.Fatal("active codec accepted pre-cutover state")
	}
}

func TestStateV5RejectsPredecessorExecutionArtifacts(t *testing.T) {
	for _, artifactType := range []string{"chorus-review.configuration-resolution.v5", "chorus-review.executor-request.v6", "chorus-review.fork-construction.v1", ReviewAttemptArtifactV2, "chorus-review.source-map.v2"} {
		t.Run(artifactType, func(t *testing.T) {
			state := validStateV5()
			state.Steps[0].Inputs = append(state.Steps[0].Inputs, ArtifactRef{ArtifactType: artifactType, Content: successorRef("f")})
			if _, err := EncodeState(state); err == nil {
				t.Fatal("state v5 accepted a predecessor execution artifact")
			}
		})
	}
}

func TestStateV5RejectsInvalidSourceMaterializationClosure(t *testing.T) {
	valid := func() State {
		state := validStateV5()
		content := successorRef("e")
		state.SourcePackage.SourceRecords = []SourceRecord{{SourceRef: "plan", RequestAlias: "S1", ArtifactRole: "plan", Selection: SourceSelection{Kind: "file", ConfiguredPath: "plan.md"}, ComputedReadPath: "/fixture/plan.md", Materialization: Materialization{State: "materialized", Content: &content, Diagnostics: []Diagnostic{}}}}
		state.Steps[0].Inputs = append(state.Steps[0].Inputs, ArtifactRef{ArtifactType: "chorus-review.source-content.v1", Content: content})
		return state
	}
	if _, err := EncodeState(valid()); err != nil {
		t.Fatalf("valid source closure: %v", err)
	}
	for name, mutate := range map[string]func(*State){
		"unknown materialization":      func(state *State) { state.SourcePackage.SourceRecords[0].Materialization.State = "other" },
		"materialized without content": func(state *State) { state.SourcePackage.SourceRecords[0].Materialization.Content = nil },
		"materialized with diagnostic": func(state *State) {
			state.SourcePackage.SourceRecords[0].Materialization.Diagnostics = []Diagnostic{{Code: "file_unavailable", Message: "changed"}}
		},
		"unavailable with content": func(state *State) {
			state.SourcePackage.SourceRecords[0].Materialization.State = "unavailable"
			state.SourcePackage.SourceRecords[0].Materialization.Diagnostics = []Diagnostic{{Code: "file_unavailable", Message: "changed"}}
		},
		"unavailable without diagnostic": func(state *State) {
			state.SourcePackage.SourceRecords[0].Materialization.State = "unavailable"
			state.SourcePackage.SourceRecords[0].Materialization.Content = nil
		},
		"selection incompatible diagnostic": func(state *State) {
			state.SourcePackage.SourceRecords[0].Materialization.State = "unavailable"
			state.SourcePackage.SourceRecords[0].Materialization.Content = nil
			state.SourcePackage.SourceRecords[0].Materialization.Diagnostics = []Diagnostic{{Code: "blob_unavailable", Message: "changed"}}
		},
		"source content input substitution": func(state *State) { state.Steps[0].Inputs[len(state.Steps[0].Inputs)-1].Content = successorRef("d") },
		"oversized materialized source": func(state *State) {
			ref := *state.SourcePackage.SourceRecords[0].Materialization.Content
			ref.ByteLength = catalog.MaxPresentedSourceBytes + 1
			state.SourcePackage.SourceRecords[0].Materialization.Content = &ref
			state.Steps[0].Inputs[len(state.Steps[0].Inputs)-1].Content = ref
		},
	} {
		t.Run(name, func(t *testing.T) {
			state := valid()
			mutate(&state)
			if _, err := EncodeState(state); err == nil {
				t.Fatal("invalid source materialization closure accepted")
			}
		})
	}
}

func TestCapturedManifestV2BindsManagedOriginsAndFixtureBehavior(t *testing.T) {
	data, manifest := validRunTestManifest(t)
	manifestRef := contentRefForCapturedBytes(data)
	binding := BundleBindingV1{ManifestRef: manifestRef, ManifestSHA256: strings.TrimPrefix(manifestRef.BlobRef, "sha256:"), SourceLayoutSHA256: manifest.SourceLayoutSHA256, Release: manifest.Release, SelectedMembers: append([]bundle.Member{}, manifest.Members...)}
	managedPath := manifest.InstalledAssets.ManagedFixture.Members[0]
	var managedRef store.ContentRef
	for _, member := range manifest.Members {
		if member.Path == managedPath {
			managedRef = store.ContentRef{BlobRef: "sha256:" + member.SHA256, ByteLength: member.ByteLength}
			break
		}
	}
	resolution := ConfigurationResolutionV6{
		Origins:                 []catalog.ConfigurationOriginV1{{OriginClass: catalog.OriginClassManagedFixture, BundleMemberPath: managedPath, ContentRef: managedRef}},
		FixtureExecutionBinding: &catalog.FixtureExecutionBindingV1{BehaviorIdentity: manifest.InstalledAssets.ManagedFixture.BehaviorIdentity},
	}
	if err := validateCapturedManifestV2(binding, resolution, data); err != nil {
		t.Fatal(err)
	}
	resolution.Origins[0].ContentRef = successorRef("f")
	if err := validateCapturedManifestV2(binding, resolution, data); err == nil {
		t.Fatal("managed origin outside its manifest member identity was accepted")
	}
	resolution.Origins[0].ContentRef = managedRef
	resolution.FixtureExecutionBinding.BehaviorIdentity = "changed"
	if err := validateCapturedManifestV2(binding, resolution, data); err == nil {
		t.Fatal("fixture behavior outside its manifest identity was accepted")
	}
}

func TestFixtureExecutionClosureRequiresExactCapturedTarget(t *testing.T) {
	temperature, maxTokens := 0.0, 4096
	target := catalog.ResolvedTarget{
		TargetRef:               "managed-fixture-primary",
		ClientRef:               "managed-fixture",
		WiringKind:              "in_process_fixture",
		ClientProfileSHA256:     "sha256:" + strings.Repeat("1", 64),
		Model:                   "managed-fixture-v1",
		API:                     "in_process_fixture",
		SupportedProjectionRefs: []string{"review-response-v1-shared-v2"},
		ModelOptions:            catalog.ModelOptions{Temperature: &temperature, MaxOutputTokens: &maxTokens},
		Dispatch:                catalog.DispatchOptions{SamePrefixFollowerOffsetMS: 5},
	}
	targetBytes, err := json.Marshal(target)
	if err != nil {
		t.Fatal(err)
	}
	targetCatalog, manifest := successorRef("2"), successorRef("3")
	binding := catalog.FixtureExecutionBindingV1{TargetCatalogSource: catalog.TargetCatalogSourceVerifiedFixture, TargetCatalogRef: targetCatalog, ManifestRef: manifest, BehaviorIdentity: catalog.ManagedFixtureBehaviorIdentityV1}
	resolution := ConfigurationResolutionV6{
		SelectedTargetCatalogRef: targetCatalog,
		TargetCatalogSource:      catalog.TargetCatalogSourceVerifiedFixture,
		FixtureExecutionBinding:  &binding,
		CapturedTargetRegistry: []ResolvedTargetV4{{
			TargetRef: target.TargetRef, ClientRef: target.ClientRef, WiringKind: target.WiringKind, ClientProfileSHA256: target.ClientProfileSHA256,
			ResolvedTargetRef: contentRefForCapturedBytes(targetBytes), SupportedProjectionRefs: append([]string{}, target.SupportedProjectionRefs...),
		}},
	}
	bundleBinding := BundleBindingV1{ManifestRef: manifest}
	if err := ValidateFixtureExecutionClosure(resolution, bundleBinding, target, &binding); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		mutate func(*catalog.ResolvedTarget)
	}{
		{name: "model", mutate: func(value *catalog.ResolvedTarget) { value.Model = "changed" }},
		{name: "api", mutate: func(value *catalog.ResolvedTarget) { value.API = "changed" }},
		{name: "model options", mutate: func(value *catalog.ResolvedTarget) { value.ModelOptions.MaxOutputTokens = nil }},
		{name: "dispatch", mutate: func(value *catalog.ResolvedTarget) { value.Dispatch.SamePrefixFollowerOffsetMS++ }},
		{name: "projections", mutate: func(value *catalog.ResolvedTarget) {
			value.SupportedProjectionRefs = append(value.SupportedProjectionRefs, "future")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changed := target
			changed.SupportedProjectionRefs = append([]string{}, target.SupportedProjectionRefs...)
			tc.mutate(&changed)
			if err := ValidateFixtureExecutionClosure(resolution, bundleBinding, changed, &binding); err == nil {
				t.Fatal("changed target retained fixture execution authority")
			}
		})
	}
}

func TestSuccessorStateAndConfigurationSchemas(t *testing.T) {
	for _, name := range []string{"state-v5.schema.json", "configuration-resolution-v6.schema.json"} {
		if _, err := jsonschema.NewCompiler().Compile("../../schemas/" + name); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	stateBytes, err := EncodeState(validStateV5())
	if err != nil {
		t.Fatal(err)
	}
	var stateValue any
	if err := json.Unmarshal(mustJSONFromYAML(t, stateBytes), &stateValue); err != nil {
		t.Fatal(err)
	}
	schema, err := jsonschema.NewCompiler().Compile("../../schemas/state-v5.schema.json")
	if err != nil || schema.Validate(stateValue) != nil {
		t.Fatalf("state schema err=%v", err)
	}
	validSource := func() SourceRecord {
		return SourceRecord{SourceRef: "plan", RequestAlias: "S1", ArtifactRole: "plan", Selection: SourceSelection{Kind: "file", ConfiguredPath: "plan.md"}, ComputedReadPath: "/fixture/plan.md", Materialization: Materialization{State: "materialized", Content: contentRefPointer(successorRef("e")), Diagnostics: []Diagnostic{}}}
	}
	for name, mutate := range map[string]func(*SourceRecord){
		"unknown state": func(value *SourceRecord) {
			value.Materialization = Materialization{State: "other", Diagnostics: []Diagnostic{}}
		},
		"materialized without content": func(value *SourceRecord) {
			value.Materialization = Materialization{State: "materialized", Diagnostics: []Diagnostic{}}
		},
		"unavailable with content": func(value *SourceRecord) {
			value.Materialization = Materialization{State: "unavailable", Content: contentRefPointer(successorRef("e")), Diagnostics: []Diagnostic{{Code: "file_unavailable", Message: "unavailable"}}}
		},
		"file without read path": func(value *SourceRecord) { value.ComputedReadPath = "" },
		"file with blob diagnostic": func(value *SourceRecord) {
			value.Materialization = Materialization{State: "unavailable", Diagnostics: []Diagnostic{{Code: "blob_unavailable", Message: "unavailable"}}}
		},
		"blob with read path": func(value *SourceRecord) {
			value.Selection = SourceSelection{Kind: "blob", PresentedBlobRef: successorRef("e").BlobRef}
		},
		"blob with file diagnostic": func(value *SourceRecord) {
			value.Selection = SourceSelection{Kind: "blob", PresentedBlobRef: successorRef("e").BlobRef}
			value.ComputedReadPath = ""
			value.Materialization = Materialization{State: "unavailable", Diagnostics: []Diagnostic{{Code: "file_unavailable", Message: "unavailable"}}}
		},
		"oversized materialized content": func(value *SourceRecord) {
			value.Materialization.Content.ByteLength = catalog.MaxPresentedSourceBytes + 1
		},
	} {
		t.Run("state source "+name, func(t *testing.T) {
			candidate := validStateV5()
			source := validSource()
			mutate(&source)
			candidate.SourcePackage.SourceRecords = []SourceRecord{source}
			data, marshalErr := json.Marshal(candidate)
			if marshalErr != nil {
				t.Fatal(marshalErr)
			}
			var value any
			if unmarshalErr := json.Unmarshal(data, &value); unmarshalErr != nil {
				t.Fatal(unmarshalErr)
			}
			if validateErr := schema.Validate(value); validateErr == nil {
				t.Fatal("published state schema accepted invalid source materialization")
			}
		})
	}
	resolution := validConfigurationResolutionV6()
	if err := ValidateConfigurationResolutionV6(resolution); err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(resolution)
	var value any
	_ = json.Unmarshal(data, &value)
	schema, err = jsonschema.NewCompiler().Compile("../../schemas/configuration-resolution-v6.schema.json")
	if err != nil || schema.Validate(value) != nil {
		t.Fatalf("resolution schema err=%v", err)
	}
	if _, err := os.Stat("../../schemas/state-v1.schema.json"); !os.IsNotExist(err) {
		t.Fatal("predecessor state schema remains active")
	}
}

func mustJSONFromYAML(t *testing.T, data []byte) []byte {
	t.Helper()
	var value any
	if err := yaml.Unmarshal(data, &value); err != nil {
		t.Fatal(err)
	}
	out, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestActiveV5SchemasEmbeddedAndPredecessorsRemainFixturesOnly(t *testing.T) {
	for _, name := range []string{"state-v5.schema.json", "configuration-resolution-v6.schema.json"} {
		if data, err := productschemas.Read(name); err != nil || len(data) == 0 {
			t.Fatalf("embedded %s: %v", name, err)
		}
	}
	for _, name := range []string{"state-v3.schema.json", "configuration-resolution-v3.schema.json"} {
		if _, err := os.Stat("../../schemas/" + name); !os.IsNotExist(err) {
			t.Fatalf("predecessor schema remains active: %s", name)
		}
	}
	for _, name := range []string{"state-v3.yaml", "configuration-resolution-v3.json", "executor-request-v2.json"} {
		if _, err := os.Stat("../../testdata/predecessor-top-level/" + name); err != nil {
			t.Fatalf("predecessor rejection fixture missing: %s", name)
		}
	}
}

func contentRefPointer(value store.ContentRef) *store.ContentRef { return &value }
