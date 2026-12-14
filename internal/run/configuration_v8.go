package run

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/responsecontract"
	productschema "github.com/wikey/chorus-review/schemas"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/store"
)

const ConfigurationResolutionSchemaV8 = "chorus-review.configuration-resolution.v8"

type EffectiveProfileV8 struct {
	ProfileID                  string                      `json:"profile_id"`
	ProfileCatalogRef          store.ContentRef            `json:"profile_catalog_ref"`
	ProfileCatalogSchemaRef    store.ContentRef            `json:"profile_catalog_schema_ref"`
	ResolvedProfileRef         store.ContentRef            `json:"resolved_profile_ref"`
	PersonaPromptRef           store.ContentRef            `json:"persona_prompt_ref"`
	ReviewPromptRef            store.ContentRef            `json:"review_prompt_ref"`
	ReviewMaxParallelCalls     int                         `json:"review_max_parallel_calls"`
	FramingMaxParallelCalls    *int                        `json:"framing_max_parallel_calls,omitempty"`
	OptionsMaxParallelCalls    *int                        `json:"options_max_parallel_calls,omitempty"`
	FramingStrategy            string                      `json:"framing_strategy,omitempty"`
	QuestionMaxImmediate       *int                        `json:"question_max_immediate,omitempty"`
	QuestionReviewRole         string                      `json:"question_review_role,omitempty"`
	CounselPriorityLimits      map[string]int              `json:"counsel_priority_limits,omitempty"`
	AutomaticFallbackTolerance int                         `json:"automatic_fallback_tolerance"`
	SourceClass                catalog.SemanticSourceClass `json:"source_class"`
	OriginRef                  string                      `json:"origin_ref"`
}

type EffectiveFocusV8 struct {
	FocusID               string                      `json:"focus_id"`
	FocusVersion          int                         `json:"focus_version"`
	FocusCatalogRef       store.ContentRef            `json:"focus_catalog_ref"`
	FocusCatalogSchemaRef store.ContentRef            `json:"focus_catalog_schema_ref"`
	ResolvedFocusRef      store.ContentRef            `json:"resolved_focus_ref"`
	FocusPromptRef        store.ContentRef            `json:"focus_prompt_ref"`
	SourceClass           catalog.SemanticSourceClass `json:"source_class"`
	OriginRef             string                      `json:"origin_ref"`
}

// ResolvedRoleV8 records the downstream role lens separately from the
// effective Review instruction. An omitted or explicitly empty override uses
// identical content refs, not an overwritten downstream instruction.
type ResolvedRoleV8 struct {
	MemberID                         string           `json:"member_id"`
	RoleID                           string           `json:"role_id"`
	RoleInstructionRef               store.ContentRef `json:"role_instruction_ref"`
	ReviewInstructionRef             store.ContentRef `json:"review_instruction_ref"`
	OrderedTargetAliases             []string         `json:"ordered_target_aliases"`
	OrderedTargetRefs                []string         `json:"ordered_target_refs"`
	RequiredDownstreamProjectionRefs []string         `json:"required_downstream_projection_refs"`
	MemberCompatibleTargetRefs       []string         `json:"member_compatible_target_refs"`
}

type ConfigurationResolutionV8 struct {
	ConfigurationResolutionSchema string                             `json:"configuration_resolution_schema"`
	BundleBindingRef              store.ContentRef                   `json:"bundle_binding_ref"`
	RootConfigurationRef          store.ContentRef                   `json:"root_configuration_ref"`
	SemanticSourceClass           catalog.SemanticSourceClass        `json:"semantic_source_class"`
	Origins                       []catalog.ConfigurationOriginV1    `json:"origins"`
	EffectiveProfile              EffectiveProfileV8                 `json:"effective_profile"`
	EffectiveFocus                EffectiveFocusV8                   `json:"effective_focus"`
	PromptCatalogRef              store.ContentRef                   `json:"prompt_catalog_ref"`
	PromptCatalogSchemaRef        store.ContentRef                   `json:"prompt_catalog_schema_ref"`
	PromptBindings                []catalog.CompiledPromptV3         `json:"prompt_bindings"`
	SelectedTargetCatalogRef      store.ContentRef                   `json:"selected_target_catalog_ref"`
	SelectedTargetCatalogSHA256   string                             `json:"selected_target_catalog_sha256"`
	CapturedTargetRegistryRef     store.ContentRef                   `json:"captured_target_registry_ref"`
	CapturedTargetRegistry        []ResolvedTargetV4                 `json:"resolved_targets"`
	ResolvedRoles                 []ResolvedRoleV8                   `json:"resolved_roles"`
	ReviewConstructionBinding     ReviewConstructionBindingV2        `json:"review_construction_binding"`
	ResponseContractRegistry      []ArtifactRef                      `json:"response_contract_registry"`
	DeliberationBinding           []ArtifactRef                      `json:"deliberation_binding"`
	ReviewBundleRef               store.ContentRef                   `json:"review_bundle_ref"`
	TargetCatalogSource           catalog.TargetCatalogSource        `json:"target_catalog_source"`
	FixtureExecutionBinding       *catalog.FixtureExecutionBindingV1 `json:"fixture_execution_binding,omitempty"`
}

func DecodeConfigurationResolutionV8(data []byte) (ConfigurationResolutionV8, error) {
	var value ConfigurationResolutionV8
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil {
		return ConfigurationResolutionV8{}, err
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return ConfigurationResolutionV8{}, errors.New("configuration resolution must contain one JSON value")
	}
	if err := ValidateConfigurationResolutionV8(value); err != nil {
		return ConfigurationResolutionV8{}, err
	}
	return value, nil
}

// ValidateConfigurationResolutionV8 checks only the already admitted typed
// envelope and its direct refs. It neither reopens user files nor reconstructs
// an execution generation, a cache key, or a durable State checkpoint.
func ValidateConfigurationResolutionV8(value ConfigurationResolutionV8) error {
	p, f := value.EffectiveProfile, value.EffectiveFocus
	if value.ConfigurationResolutionSchema != ConfigurationResolutionSchemaV8 || p.ProfileID == "" || f.FocusID == "" || f.FocusVersion != 1 || value.SemanticSourceClass != catalog.SemanticSourceUser && value.SemanticSourceClass != catalog.SemanticSourceManagedFixture || value.TargetCatalogSource.Validate() != nil || value.SelectedTargetCatalogSHA256 == "" || value.SelectedTargetCatalogRef.BlobRef != "sha256:"+value.SelectedTargetCatalogSHA256 {
		return errors.New("invalid v8 configuration identity")
	}
	if p.ReviewMaxParallelCalls < 0 || p.AutomaticFallbackTolerance < 0 || p.AutomaticFallbackTolerance > 8 || p.FramingMaxParallelCalls != nil && *p.FramingMaxParallelCalls < 0 || p.OptionsMaxParallelCalls != nil && *p.OptionsMaxParallelCalls < 0 || p.QuestionMaxImmediate != nil && *p.QuestionMaxImmediate < 0 {
		return errors.New("invalid captured stage policy")
	}
	if p.FramingMaxParallelCalls == nil && (p.OptionsMaxParallelCalls != nil || p.FramingStrategy != "" || p.QuestionMaxImmediate != nil) || p.FramingMaxParallelCalls != nil && p.FramingStrategy != "component_preserving_chorus" || p.FramingStrategy == "component_preserving_chorus" && p.QuestionMaxImmediate == nil {
		return errors.New("incoherent captured stage presence")
	}
	if len(value.Origins) != 6+len(value.PromptBindings) || len(value.PromptBindings) < 4 || value.ReviewConstructionBinding.ConstructionID != SuccessorReviewConstructionID || value.DeliberationBinding == nil || len(value.ResponseContractRegistry) == 0 || len(value.ResolvedRoles) == 0 || len(value.CapturedTargetRegistry) == 0 {
		return errors.New("incomplete v8 capture")
	}
	base := []catalog.ConfigurationInputKind{catalog.ConfigurationInputRoot, catalog.ConfigurationInputProfileCatalog, catalog.ConfigurationInputFocusCatalog, catalog.ConfigurationInputPromptCatalog, catalog.ConfigurationInputTargetCatalog}
	for i, origin := range value.Origins {
		id, _ := catalog.ConfigurationOriginID(i + 1)
		kind := catalog.ConfigurationInputPrompt
		if i < len(base) {
			kind = base[i]
		} else if i == len(value.Origins)-1 {
			kind = catalog.ConfigurationInputReviewBundle
		}
		class := catalog.OriginClassUser
		if i == len(value.Origins)-1 {
			class = catalog.OriginClassPresented
		} else if i == 4 && value.TargetCatalogSource == catalog.TargetCatalogSourceVerifiedFixture {
			class = catalog.OriginClassVerifiedFixture
		} else if i != 0 && i != 4 && value.SemanticSourceClass == catalog.SemanticSourceManagedFixture {
			class = catalog.OriginClassManagedFixture
		}
		if origin.OriginID != id || origin.InputKind != kind || origin.OriginClass != class || origin.Validate() != nil {
			return fmt.Errorf("v8 origin %d differs from captured order", i)
		}
	}
	refs := []store.ContentRef{value.BundleBindingRef, value.RootConfigurationRef, p.ProfileCatalogRef, p.ProfileCatalogSchemaRef, p.ResolvedProfileRef, p.PersonaPromptRef, p.ReviewPromptRef, f.FocusCatalogRef, f.FocusCatalogSchemaRef, f.ResolvedFocusRef, f.FocusPromptRef, value.PromptCatalogRef, value.PromptCatalogSchemaRef, value.SelectedTargetCatalogRef, value.CapturedTargetRegistryRef, value.ReviewBundleRef,
		value.ReviewConstructionBinding.PersonaPromptRef, value.ReviewConstructionBinding.FocusPromptRef, value.ReviewConstructionBinding.ReviewPromptRef,
		value.ReviewConstructionBinding.CanonicalReviewSchemaRef, value.ReviewConstructionBinding.GenerationProjectionRef, value.ReviewConstructionBinding.ResponseAuthorityRef, value.ReviewConstructionBinding.SourcePresentationContractRef}
	if value.RootConfigurationRef != value.Origins[0].ContentRef || p.ProfileCatalogRef != value.Origins[1].ContentRef || f.FocusCatalogRef != value.Origins[2].ContentRef || value.PromptCatalogRef != value.Origins[3].ContentRef || value.SelectedTargetCatalogRef != value.Origins[4].ContentRef || value.ReviewBundleRef != value.Origins[len(value.Origins)-1].ContentRef || p.OriginRef != value.Origins[1].OriginID || f.OriginRef != value.Origins[2].OriginID || p.SourceClass != value.SemanticSourceClass || f.SourceClass != value.SemanticSourceClass || value.ReviewConstructionBinding.PersonaPromptRef != p.PersonaPromptRef || value.ReviewConstructionBinding.ReviewPromptRef != p.ReviewPromptRef || value.ReviewConstructionBinding.FocusPromptRef != f.FocusPromptRef {
		return errors.New("v8 effective selection differs from captured origin or Review construction")
	}
	seen := map[catalog.PromptKind]bool{}
	for i, prompt := range value.PromptBindings {
		origin := value.Origins[5+i]
		if prompt.PromptKind.Validate() != nil || seen[prompt.PromptKind] || i > 0 && value.PromptBindings[i-1].PromptKind >= prompt.PromptKind || prompt.PromptID == "" || prompt.SourceClass != value.SemanticSourceClass || prompt.OriginRef != origin.OriginID || prompt.PromptCatalogRef != value.PromptCatalogRef || prompt.Content != origin.ContentRef {
			return fmt.Errorf("v8 prompt %d differs from captured origin", i)
		}
		seen[prompt.PromptKind] = true
		refs = append(refs, prompt.Content)
		if prompt.PromptKind == catalog.PromptKindPersona && prompt.Content != p.PersonaPromptRef || prompt.PromptKind == catalog.PromptKindReview && prompt.Content != p.ReviewPromptRef || prompt.PromptKind == catalog.PromptKindFocus && prompt.Content != f.FocusPromptRef {
			return errors.New("v8 effective Review prompt differs from selected binding")
		}
	}
	if !seen[catalog.PromptKindFocus] || !seen[catalog.PromptKindPersona] || !seen[catalog.PromptKindReview] || !seen[catalog.PromptKindReviewControlDisplay] || p.FramingMaxParallelCalls == nil && len(value.PromptBindings) != 4 {
		return errors.New("Review-only v8 capture lacks exactly its enabled prompt kinds")
	}
	if value.FixtureExecutionBinding != nil {
		if value.TargetCatalogSource != catalog.TargetCatalogSourceVerifiedFixture || value.FixtureExecutionBinding.Validate() != nil || value.FixtureExecutionBinding.TargetCatalogRef != value.SelectedTargetCatalogRef {
			return errors.New("invalid v8 fixture binding")
		}
	} else if value.TargetCatalogSource == catalog.TargetCatalogSourceVerifiedFixture {
		return errors.New("verified target requires fixture binding")
	}
	targets := map[string]bool{}
	for _, target := range value.CapturedTargetRegistry {
		if target.TargetRef == "" || target.ClientRef == "" || target.WiringKind == "" || targets[target.TargetRef] || !digestPattern.MatchString(target.ClientProfileSHA256) || len(target.SupportedProjectionRefs) == 0 {
			return errors.New("invalid v8 target")
		}
		targets[target.TargetRef] = true
		refs = append(refs, target.ResolvedTargetRef, target.ResolvedClientRef)
	}
	roles := map[string]bool{}
	for _, role := range value.ResolvedRoles {
		if role.MemberID == "" || role.RoleID == "" || roles[role.MemberID] || len(role.OrderedTargetAliases) == 0 || len(role.OrderedTargetAliases) != len(role.OrderedTargetRefs) || len(role.MemberCompatibleTargetRefs) == 0 {
			return errors.New("invalid v8 resolved role")
		}
		roles[role.MemberID] = true
		refs = append(refs, role.RoleInstructionRef, role.ReviewInstructionRef)
		for _, target := range append(append([]string{}, role.OrderedTargetRefs...), role.MemberCompatibleTargetRefs...) {
			if !targets[target] {
				return errors.New("v8 role names unknown target")
			}
		}
	}
	for _, artifact := range append(append([]ArtifactRef{}, value.ResponseContractRegistry...), value.DeliberationBinding...) {
		if artifact.ArtifactType == "" {
			return errors.New("v8 response binding lacks artifact type")
		}
		refs = append(refs, artifact.Content)
	}
	for _, optional := range []*store.ContentRef{value.ReviewConstructionBinding.PlanSupportRef, value.ReviewConstructionBinding.GoalContractRef, value.ReviewConstructionBinding.ProjectGuidanceRef} {
		if optional != nil {
			refs = append(refs, *optional)
		}
	}
	lengths := map[string]int64{}
	for _, ref := range refs {
		if !validContentRef(ref) {
			return errors.New("v8 configuration has missing content ref")
		}
		if prior, ok := lengths[ref.BlobRef]; ok && prior != ref.ByteLength {
			return errors.New("v8 configuration has digest-inconsistent content ref")
		}
		lengths[ref.BlobRef] = ref.ByteLength
	}
	if !strings.HasPrefix(value.SelectedTargetCatalogRef.BlobRef, "sha256:") {
		return errors.New("v8 target digest is invalid")
	}
	return nil
}

// materializeConfigurationResolutionV8 publishes only the selected admitted
// inputs and contracts. It does not reopen a catalog, consult a cache, or add
// an unselected prompt/role to the fresh-run execution plan.
func materializeConfigurationResolutionV8(storage *store.Store, p catalog.PreparedConfigurationV3, bundleBindingRef, reviewSchemaRef, factsSchemaRef, responseSchemaRef, supportRef store.ContentRef, support planSupportWire, deliberation []ArtifactRef) (store.ContentRef, error) {
	if err := catalog.ValidateConfigurationOriginsV3(p.CapturedInputs, p.Prompts, p.SemanticSourceClass, p.TargetCatalogSource); err != nil {
		return store.ContentRef{}, err
	}
	put := func(value any) (store.ContentRef, error) {
		encoded, err := json.Marshal(value)
		if err != nil {
			return store.ContentRef{}, err
		}
		return storage.PutBlob(encoded)
	}
	for _, input := range p.CapturedInputs {
		ref, err := storage.PutBlob(input.Bytes)
		if err != nil || ref != input.Origin.ContentRef {
			return store.ContentRef{}, fmt.Errorf("selected configuration capture differs at %s: %w", input.Origin.OriginID, err)
		}
	}
	for _, schema := range []struct {
		name string
		ref  store.ContentRef
	}{
		{"profile-catalog-v4.schema.json", p.ProfileCatalogSchemaRef},
		{"focus-catalog-v2.schema.json", p.FocusCatalogSchemaRef},
		{"prompt-catalog-v2.schema.json", p.PromptCatalogSchemaRef},
	} {
		data, err := productschema.Read(schema.name)
		if err != nil {
			return store.ContentRef{}, err
		}
		ref, err := storage.PutBlob(data)
		if err != nil || ref != schema.ref {
			return store.ContentRef{}, fmt.Errorf("selected schema %s differs from captured identity: %w", schema.name, err)
		}
	}
	profileRef, err := put(p.Profile)
	if err != nil {
		return store.ContentRef{}, err
	}
	focusRef, err := put(p.Focus)
	if err != nil {
		return store.ContentRef{}, err
	}
	projection, err := catalog.SuccessorReviewGenerationContract()
	if err != nil {
		return store.ContentRef{}, err
	}
	projectionRef, err := storage.PutBlob(projection.ProjectionBytes)
	if err != nil {
		return store.ContentRef{}, err
	}
	authorityRef, err := storage.PutBlob([]byte(request.AuthorityInstruction))
	if err != nil {
		return store.ContentRef{}, err
	}
	presentationRef, err := storage.PutBlob([]byte(request.SourcePresentationContractV1))
	if err != nil {
		return store.ContentRef{}, err
	}
	resolvedTargets := make([]ResolvedTargetV4, 0, len(p.CapturedTargets))
	capturedClients := []CapturedClientV1{}
	clientRefs := map[string]store.ContentRef{}
	for _, target := range p.CapturedTargets {
		targetRef, err := put(target)
		if err != nil {
			return store.ContentRef{}, err
		}
		clientRef := clientRefs[target.ClientRef]
		if clientRef.BlobRef == "" {
			clientRef, err = put(target.Client)
			if err != nil {
				return store.ContentRef{}, err
			}
			clientRefs[target.ClientRef] = clientRef
			capturedClients = append(capturedClients, CapturedClientV1{ClientRef: target.ClientRef, WiringKind: target.WiringKind, ClientProfileSHA256: target.ClientProfileSHA256, ResolvedClientRef: clientRef})
		}
		resolvedTargets = append(resolvedTargets, ResolvedTargetV4{TargetRef: target.TargetRef, ClientRef: target.ClientRef, WiringKind: target.WiringKind, ClientProfileSHA256: target.ClientProfileSHA256, ResolvedTargetRef: targetRef, ResolvedClientRef: clientRef, SupportedProjectionRefs: append([]string{}, target.SupportedProjectionRefs...)})
	}
	resolvedRoles := make([]ResolvedRoleV8, 0, len(p.Roles))
	for _, prepared := range p.Roles {
		role := prepared.Role
		lensRef, err := storage.PutBlob([]byte(role.Instruction))
		if err != nil {
			return store.ContentRef{}, err
		}
		reviewRef, err := storage.PutBlob([]byte(role.EffectiveReviewInstruction()))
		if err != nil {
			return store.ContentRef{}, err
		}
		targetRefs := make([]string, 0, len(prepared.Targets))
		for _, target := range prepared.Targets {
			targetRefs = append(targetRefs, target.TargetRef)
		}
		projections := catalog.RequiredMemberProjectionRefsV3(p.Profile, role.RoleID)
		resolvedRoles = append(resolvedRoles, ResolvedRoleV8{MemberID: role.RoleID, RoleID: role.RoleID, RoleInstructionRef: lensRef, ReviewInstructionRef: reviewRef, OrderedTargetAliases: append([]string{}, role.OrderedTargetAliases...), OrderedTargetRefs: targetRefs, RequiredDownstreamProjectionRefs: append([]string{}, projections[1:]...), MemberCompatibleTargetRefs: compatibleReviewTargets(resolvedTargets, projections[1:])})
	}
	aliases := make([]string, 0, len(p.TargetAliases))
	for alias := range p.TargetAliases {
		aliases = append(aliases, alias)
	}
	sort.Strings(aliases)
	registryAliases := make([]CapturedTargetAliasV1, 0, len(aliases))
	for _, alias := range aliases {
		registryAliases = append(registryAliases, CapturedTargetAliasV1{Alias: alias, TargetRef: p.TargetAliases[alias]})
	}
	targetCatalogSHA256 := strings.TrimPrefix(p.TargetCatalogRef.BlobRef, "sha256:")
	registryRef, err := put(CapturedTargetRegistryV1{TargetCatalogRef: p.TargetCatalogRef, TargetCatalogSHA256: targetCatalogSHA256, Clients: capturedClients, Targets: resolvedTargets, Aliases: registryAliases})
	if err != nil {
		return store.ContentRef{}, err
	}
	promptRefs := map[catalog.PromptKind]store.ContentRef{}
	for _, prompt := range p.Prompts {
		promptRefs[prompt.PromptKind] = prompt.Content
	}
	binding := ReviewConstructionBindingV2{ConstructionID: SuccessorReviewConstructionID, PersonaPromptRef: promptRefs[catalog.PromptKindPersona], FocusPromptRef: promptRefs[catalog.PromptKindFocus], ReviewPromptRef: promptRefs[catalog.PromptKindReview], CanonicalReviewSchemaRef: reviewSchemaRef, GenerationProjectionRef: projectionRef, ResponseAuthorityRef: authorityRef, SourcePresentationContractRef: presentationRef, PlanSupportRef: &supportRef, GoalContractRef: support.GoalContract.ContractRef, ProjectGuidanceRef: support.ProjectGuidance.DocumentRef}
	contracts := []ArtifactRef{{"chorus-review.review-response-schema.v1", reviewSchemaRef}, {"chorus-review.generation-projection.v1", projectionRef}, {"chorus-review.review-control-facts-schema.v1", factsSchemaRef}, {"chorus-review.review-control-response-schema.v1", responseSchemaRef}}
	for _, artifact := range deliberation {
		if strings.Contains(artifact.ArtifactType, "-response-v2.schema.json") {
			contracts = append(contracts, artifact)
		}
	}
	origins := make([]catalog.ConfigurationOriginV1, len(p.CapturedInputs))
	for i, input := range p.CapturedInputs {
		origins[i] = input.Origin
	}
	profile := EffectiveProfileV8{ProfileID: p.Profile.ProfileID, ProfileCatalogRef: origins[1].ContentRef, ProfileCatalogSchemaRef: p.ProfileCatalogSchemaRef, ResolvedProfileRef: profileRef, PersonaPromptRef: binding.PersonaPromptRef, ReviewPromptRef: binding.ReviewPromptRef, ReviewMaxParallelCalls: p.Profile.ReviewChorus.MaxParallelCalls, AutomaticFallbackTolerance: *p.Profile.ReviewChorus.AutomaticFallbackTolerance, SourceClass: p.SemanticSourceClass, OriginRef: origins[1].OriginID}
	if p.Profile.Framing != nil {
		cap := p.Profile.Framing.MaxParallelCalls
		profile.FramingMaxParallelCalls = &cap
		profile.FramingStrategy = p.Profile.FramingStrategy
		if p.Profile.QuestionPolicy != nil {
			q := p.Profile.QuestionPolicy.MaxImmediateQuestions
			profile.QuestionMaxImmediate = &q
		}
	}
	// Each Counsel response uses the same captured limits independently.
	if p.Profile.FramingChorus != nil {
		profile.QuestionReviewRole = p.Profile.FramingChorus.QuestionReviewRole
		limits := p.Profile.FramingChorus.CounselPriorityLimits
		profile.CounselPriorityLimits = make(map[string]int, len(limits))
		for key, value := range limits {
			profile.CounselPriorityLimits[key] = value
		}
	}
	if p.Profile.OptionsChorus != nil {
		cap := p.Profile.OptionsChorus.MaxParallelCalls
		profile.OptionsMaxParallelCalls = &cap
	}
	value := ConfigurationResolutionV8{
		ConfigurationResolutionSchema: ConfigurationResolutionSchemaV8, BundleBindingRef: bundleBindingRef, RootConfigurationRef: origins[0].ContentRef, SemanticSourceClass: p.SemanticSourceClass, Origins: origins,
		EffectiveProfile: profile, EffectiveFocus: EffectiveFocusV8{FocusID: p.Focus.FocusID, FocusVersion: p.Focus.Version, FocusCatalogRef: origins[2].ContentRef, FocusCatalogSchemaRef: p.FocusCatalogSchemaRef, ResolvedFocusRef: focusRef, FocusPromptRef: binding.FocusPromptRef, SourceClass: p.SemanticSourceClass, OriginRef: origins[2].OriginID},
		PromptCatalogRef: origins[3].ContentRef, PromptCatalogSchemaRef: p.PromptCatalogSchemaRef, PromptBindings: append([]catalog.CompiledPromptV3{}, p.Prompts...), SelectedTargetCatalogRef: p.TargetCatalogRef, SelectedTargetCatalogSHA256: targetCatalogSHA256, CapturedTargetRegistryRef: registryRef, CapturedTargetRegistry: resolvedTargets, ResolvedRoles: resolvedRoles, ReviewConstructionBinding: binding, ResponseContractRegistry: contracts, DeliberationBinding: append([]ArtifactRef{}, deliberation...), ReviewBundleRef: p.ReviewBundleRef, TargetCatalogSource: p.TargetCatalogSource, FixtureExecutionBinding: p.FixtureExecutionBinding,
	}
	if value.DeliberationBinding == nil {
		value.DeliberationBinding = []ArtifactRef{}
	}
	if err := ValidateConfigurationResolutionV8(value); err != nil {
		return store.ContentRef{}, err
	}
	schema, err := productschema.Read("configuration-resolution-v8.schema.json")
	if err != nil {
		return store.ContentRef{}, err
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return store.ContentRef{}, err
	}
	if _, err := responsecontract.Validate(schema, encoded); err != nil {
		return store.ContentRef{}, err
	}
	return storage.PutBlob(encoded)
}
