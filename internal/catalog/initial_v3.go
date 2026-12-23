package catalog

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/responsecontract"
	"github.com/wikey/chorus-review/internal/store"
	productschema "github.com/wikey/chorus-review/schemas"
)

// PreparedConfigurationV3 holds admitted ID-only selections. It is not a
// checkpoint and is not itself runtime authority; the run root must record the
// captured inputs and their typed resolution before dispatch.
type PreparedConfigurationV3 struct {
	RootConfigurationPath   string
	ReviewBundlePath        string
	RootConfiguration       RootConfigurationV1
	StorageRoot             string
	SemanticSourceClass     SemanticSourceClass
	TargetCatalogSource     TargetCatalogSource
	Profile                 ProfileV3
	Focus                   FocusV2
	Roles                   []PreparedRole
	CapturedTargets         []ResolvedTarget
	TargetAliases           map[string]string
	TargetFacts             map[string]ClientFacts
	TargetCatalog           TargetCatalog
	TargetCatalogRef        store.ContentRef
	ReviewBundle            ReviewBundleV1
	ReviewBundleRef         store.ContentRef
	CapturedInputs          []CapturedConfigurationInput
	Prompts                 []CompiledPromptV3
	ProfileCatalogSchemaRef store.ContentRef
	FocusCatalogSchemaRef   store.ContentRef
	PromptCatalogSchemaRef  store.ContentRef
	FixtureExecutionBinding *FixtureExecutionBindingV1
	GoalAdapter             *CompiledGoalMappingV1
	Contracts               ContractBytes
	Session                 *InstalledSession
	ledger                  *captureLedger
}

// MaterializeSources uses the first-boundary ledger so a Review source is
// admitted exactly once. The run root stores the resulting bytes in run-local
// content; restarting a run never calls this method or reopens a live source.
func (p *PreparedConfigurationV3) MaterializeSources() ([]MaterializedSource, error) {
	if p == nil || p.ledger == nil {
		return nil, errors.New("prepared v3 configuration capture ledger is unavailable")
	}
	inputs := store.OpenPreRunInputs(p.StorageRoot)
	return materializeReviewBundle(p.ReviewBundle, p.ledger, inputs.ResolveBlobBounded)
}

func PrepareInitialV3(selection InitialSelection, openSession func() (*InstalledSession, error)) (PreparedConfigurationV3, error) {
	return prepareInitialV3WithDependencies(selection, openSession, preparationDependencies{userConfigDir: os.UserConfigDir, openFile: defaultCaptureOpen})
}

func prepareInitialV3WithDependencies(selection InitialSelection, openSession func() (*InstalledSession, error), deps preparationDependencies) (PreparedConfigurationV3, error) {
	var out PreparedConfigurationV3
	semanticSource, targetSource, err := initialSourceClasses(selection)
	if err != nil {
		return out, err
	}
	if !cleanAbsolutePath(selection.ReviewBundlePath) {
		return out, &PreparationError{Class: PreparationPathRejected, InputKind: ConfigurationInputReviewBundle, OriginClass: OriginClassPresented, AbsolutePath: selection.ReviewBundlePath, Cause: ErrConfigurationPathRejected}
	}
	ledger := newCaptureLedger(deps.openFile)
	bundleBytes, bundleRef, err := ledger.capture(selection.ReviewBundlePath, "", captureReviewBundle)
	if err != nil {
		return out, preparationCaptureError(ConfigurationInputReviewBundle, OriginClassPresented, "", selection.ReviewBundlePath, "", err)
	}
	bundle, err := DecodeReviewBundleV1(bundleBytes)
	if err != nil {
		return out, preparationDecodeError(ConfigurationInputReviewBundle, OriginClassPresented, "", selection.ReviewBundlePath, "", err)
	}
	rootDir, rootPath, err := discoverUserConfiguration(deps.userConfigDir)
	if err != nil {
		return out, &PreparationError{Class: PreparationDiscoveryFailed, InputKind: ConfigurationInputRoot, OriginClass: OriginClassUser, Cause: err}
	}
	rootBytes, rootRef, err := ledger.capture(rootPath, "", captureRootConfiguration)
	if err != nil {
		return out, preparationCaptureError(ConfigurationInputRoot, OriginClassUser, "", rootPath, "", err)
	}
	root, err := DecodeRootConfigurationV1(rootBytes)
	if err != nil {
		return out, preparationDecodeError(ConfigurationInputRoot, OriginClassUser, "", rootPath, "", err)
	}
	// The single selected-goal-adapter resolution: exactly one local
	// definition capture happens here, and only when the Review Bundle names
	// a registered identity that is not the built-in one.
	goalAdapter, err := resolveGoalAdapter(ledger, rootDir, root, bundle.GoalContract)
	if err != nil {
		return out, err
	}
	if openSession == nil {
		return out, &PreparationError{Class: PreparationSelectionFailed, Reference: "verified_bundle", SafeDetail: "verified bundle session opener is unavailable"}
	}
	session, err := openSession()
	if err != nil || session == nil || session.ReadMember == nil {
		return out, &PreparationError{Class: PreparationSelectionFailed, Reference: "verified_bundle", SafeDetail: "verified bundle session is unavailable", Cause: err}
	}

	profileInput, err := captureSemanticCatalog(ledger, session, rootDir, root, semanticSource, ConfigurationInputProfileCatalog)
	if err != nil {
		return out, err
	}
	profiles, err := DecodeProfileCatalogV4(profileInput.bytes, semanticSource)
	if err != nil {
		return out, preparationDecodeError(ConfigurationInputProfileCatalog, profileInput.class, "", profileInput.absolutePath, profileInput.memberPath, err)
	}
	profile, err := selectUnique(profiles.Profiles, selection.ProfileID, "profile", func(p ProfileV3) string { return p.ProfileID })
	if err != nil {
		return out, &PreparationError{Class: PreparationSelectionFailed, InputKind: ConfigurationInputProfileCatalog, OriginClass: profileInput.class, Reference: selection.ProfileID, SafeDetail: "selected profile was not found", Cause: err}
	}
	profileSchemaRef, err := validateCapturedCatalogShape("profile-catalog-v4.schema.json", profiles)
	if err != nil {
		return out, preparationDecodeError(ConfigurationInputProfileCatalog, profileInput.class, "", profileInput.absolutePath, profileInput.memberPath, err)
	}

	focusInput, err := captureSemanticCatalog(ledger, session, rootDir, root, semanticSource, ConfigurationInputFocusCatalog)
	if err != nil {
		return out, err
	}
	focuses, err := DecodeFocusCatalogV2(focusInput.bytes, semanticSource)
	if err != nil {
		return out, preparationDecodeError(ConfigurationInputFocusCatalog, focusInput.class, "", focusInput.absolutePath, focusInput.memberPath, err)
	}
	focus, err := selectUnique(focuses.Focuses, selection.FocusID, "focus", func(f FocusV2) string { return f.FocusID })
	if err != nil {
		return out, &PreparationError{Class: PreparationSelectionFailed, InputKind: ConfigurationInputFocusCatalog, OriginClass: focusInput.class, Reference: selection.FocusID, SafeDetail: "selected focus was not found", Cause: err}
	}
	focusSchemaRef, err := validateCapturedCatalogShape("focus-catalog-v2.schema.json", focuses)
	if err != nil {
		return out, preparationDecodeError(ConfigurationInputFocusCatalog, focusInput.class, "", focusInput.absolutePath, focusInput.memberPath, err)
	}

	promptInput, err := captureSemanticCatalog(ledger, session, rootDir, root, semanticSource, ConfigurationInputPromptCatalog)
	if err != nil {
		return out, err
	}
	catalog, err := DecodePromptCatalogV2(promptInput.bytes, semanticSource)
	if err != nil {
		return out, preparationDecodeError(ConfigurationInputPromptCatalog, promptInput.class, "", promptInput.absolutePath, promptInput.memberPath, err)
	}
	promptSchemaRef, err := validateCapturedCatalogShape("prompt-catalog-v2.schema.json", catalog)
	if err != nil {
		return out, preparationDecodeError(ConfigurationInputPromptCatalog, promptInput.class, "", promptInput.absolutePath, promptInput.memberPath, err)
	}
	if err := ValidateReportDisplayReferences(profile, focuses, catalog); err != nil {
		return out, &PreparationError{Class: PreparationPromptFailed, InputKind: ConfigurationInputPrompt, Reference: string(PromptKindImplementationDispositionDisplay), SafeDetail: err.Error(), Cause: err}
	}
	if err = requireConfiguredRoles(focus.RequiredArtifactRoles, bundle.Sources); err != nil {
		return out, &PreparationError{Class: PreparationSelectionFailed, InputKind: ConfigurationInputReviewBundle, OriginClass: OriginClassPresented, AbsolutePath: selection.ReviewBundlePath, SafeDetail: "required artifact role is not selected", Cause: err}
	}
	if *profile.PlanSupport.GoalContract == "required" && bundle.GoalContract == nil || *profile.PlanSupport.ProjectGuidance == "required" && bundle.ProjectGuidance == nil {
		return out, &PreparationError{Class: PreparationSelectionFailed, InputKind: ConfigurationInputReviewBundle, OriginClass: OriginClassPresented, SafeDetail: "selected profile requires missing plan support"}
	}
	targetInput, err := captureSelectedTargetCatalog(ledger, session, rootDir, root, targetSource)
	if err != nil {
		return out, err
	}
	targetCatalog, err := DecodeTargetCatalogV4ForSource(targetInput.bytes, targetSource)
	if err != nil {
		detail := "target catalog is malformed or incompatible"
		var limitErr *catalogClientLimitsError
		if errors.As(err, &limitErr) && len(limitErr.limits) > 0 {
			detail = limitErr.Error()
		}
		return out, &PreparationError{Class: PreparationTargetFailed, InputKind: ConfigurationInputTargetCatalog, OriginClass: targetInput.class, AbsolutePath: targetInput.absolutePath, BundleMemberPath: targetInput.memberPath, SafeDetail: detail, Cause: err}
	}
	roles, targets, aliases, facts, err := resolvePreparedTargetSetV3(profile, targetCatalog)
	if err != nil {
		return out, &PreparationError{Class: PreparationProjectionFailed, InputKind: ConfigurationInputTargetCatalog, OriginClass: targetInput.class, AbsolutePath: targetInput.absolutePath, BundleMemberPath: targetInput.memberPath, SafeDetail: err.Error(), Cause: err}
	}
	prompts, promptInputs, err := compileSelectedPromptsV3(ledger, session, rootDir, semanticSource, promptInput.ref, catalog, profile, focus)
	if err != nil {
		return out, err
	}
	control := CompiledPromptV3{}
	for _, prompt := range prompts {
		if prompt.PromptKind == PromptKindReviewControlDisplay {
			control = prompt
			break
		}
	}
	if len(control.Bytes) == 0 {
		return out, &PreparationError{Class: PreparationPromptFailed, InputKind: ConfigurationInputPrompt, SafeDetail: "Review Control display is unavailable"}
	}
	contracts, err := loadInitialContracts(session, control.Bytes)
	if err != nil {
		return out, &PreparationError{Class: PreparationSelectionFailed, Reference: "runner_contracts", SafeDetail: "verified runner contract is unavailable", Cause: err}
	}

	inputs := []preparationRawInput{{kind: ConfigurationInputRoot, class: OriginClassUser, absolutePath: rootPath, bytes: rootBytes, ref: rootRef}, profileInput, focusInput, promptInput, targetInput}
	inputs = append(inputs, promptInputs...)
	inputs = append(inputs, preparationRawInput{kind: ConfigurationInputReviewBundle, class: OriginClassPresented, absolutePath: selection.ReviewBundlePath, bytes: bundleBytes, ref: bundleRef})
	captured := make([]CapturedConfigurationInput, len(inputs))
	for i, item := range inputs {
		id, idErr := ConfigurationOriginID(i + 1)
		if idErr != nil {
			return out, idErr
		}
		captured[i] = CapturedConfigurationInput{Origin: ConfigurationOriginV1{OriginID: id, InputKind: item.kind, OriginClass: item.class, AbsolutePath: item.absolutePath, BundleMemberPath: item.memberPath, ContentRef: item.ref}, Bytes: append([]byte{}, item.bytes...)}
	}
	for i := range prompts {
		prompts[i].OriginRef = captured[5+i].Origin.OriginID
	}
	if err := ValidateConfigurationOriginsV3(captured, prompts, semanticSource, targetSource); err != nil {
		return out, err
	}
	var fixture *FixtureExecutionBindingV1
	if targetSource == TargetCatalogSourceVerifiedFixture {
		f, fErr := session.fixtureExecutionBinding(targetInput.ref)
		if fErr != nil {
			return out, &PreparationError{Class: PreparationTargetFailed, InputKind: ConfigurationInputTargetCatalog, OriginClass: OriginClassVerifiedFixture, BundleMemberPath: targetInput.memberPath, SafeDetail: "verified fixture binding is incomplete", Cause: fErr}
		}
		fixture = f
	}
	return PreparedConfigurationV3{RootConfigurationPath: rootPath, ReviewBundlePath: selection.ReviewBundlePath, RootConfiguration: root, StorageRoot: root.StorageRoot, SemanticSourceClass: semanticSource, TargetCatalogSource: targetSource,
		Profile: profile, Focus: focus, Roles: roles, CapturedTargets: targets, TargetAliases: aliases, TargetFacts: facts, TargetCatalog: targetCatalog, TargetCatalogRef: targetInput.ref,
		ReviewBundle: bundle, ReviewBundleRef: bundleRef, CapturedInputs: captured, Prompts: prompts, ProfileCatalogSchemaRef: profileSchemaRef, FocusCatalogSchemaRef: focusSchemaRef, PromptCatalogSchemaRef: promptSchemaRef,
		FixtureExecutionBinding: fixture, GoalAdapter: goalAdapter, Contracts: contracts, Session: session, ledger: ledger}, nil
}

func validateCapturedCatalogShape(name string, typed any) (store.ContentRef, error) {
	shape, err := productschema.Read(name)
	if err != nil {
		return store.ContentRef{}, err
	}
	content, err := json.Marshal(typed)
	if err != nil {
		return store.ContentRef{}, err
	}
	if _, err := responsecontract.Validate(shape, content); err != nil {
		return store.ContentRef{}, err
	}
	return contentRefForBytes(shape), nil
}

// Only the selected role's actual stage families can demand target projections;
// the old Grouping and implicit-Options projection are never added here.
func RequiredMemberProjectionRefsV3(profile ProfileV3, role string) []string {
	refs := []string{SuccessorReviewProjectionRef}
	if profile.Framing != nil {
		if profile.FramingStrategy == "component_preserving_chorus" {
			refs = append(refs, "raw-finding-ballot-response-v2-shared")
			// A permitted Framing roster can include optional Review members;
			// every selectable member needs the counsel projection up front.
			refs = append(refs, ProblemCounselProjectionRef)
			// The question role also needs the question response projection.
			if profile.FramingChorus != nil && profile.FramingChorus.QuestionReviewRole == role && (profile.QuestionPolicy == nil || profile.QuestionPolicy.MaxImmediateQuestions > 0) {
				refs = append(refs, SemanticQuestionsProjectionRef)
			}
		}
	}
	if profile.OptionsChorus != nil {
		member := len(profile.OptionsChorus.Roles) == 0 || contains(profile.OptionsChorus.Roles, role)
		if member {
			if profile.OptionsChorus.GenerationContext == "framed_general" {
				refs = append(refs, "framed-option-candidates-general-v2-shared")
			} else {
				refs = append(refs, "framed-option-candidates-assigned-v2-shared")
			}
			if profile.Posture.OptionMode == "cross_scored" {
				refs = append(refs, "framed-option-evaluations-v2-shared")
			}
		}
	}
	return refs
}

func resolvePreparedTargetSetV3(profile ProfileV3, targetCatalog TargetCatalog) ([]PreparedRole, []ResolvedTarget, map[string]string, map[string]ClientFacts, error) {
	clients, err := inference.ValidateProfilesV2(targetCatalog.Clients)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	resolvedByAlias := map[string]ResolvedTarget{}
	targets := make([]ResolvedTarget, 0, len(targetCatalog.Aliases))
	aliases := map[string]string{}
	facts := map[string]ClientFacts{}
	for _, alias := range targetCatalog.Aliases {
		target, clientFacts, resolveErr := resolveAlias(clients, alias)
		if resolveErr != nil {
			return nil, nil, nil, nil, resolveErr
		}
		resolvedByAlias[alias.Alias], aliases[alias.Alias], facts[alias.Alias] = target, alias.Alias, clientFacts
		targets = append(targets, target)
	}
	roles := make([]PreparedRole, 0, len(profile.ReviewChorus.Roles))
	for _, role := range profile.ReviewChorus.Roles {
		selected := make([]ResolvedTarget, 0, len(role.OrderedTargetAliases))
		for _, name := range role.OrderedTargetAliases {
			target, ok := resolvedByAlias[name]
			if !ok {
				return nil, nil, nil, nil, fmt.Errorf("target alias %q not found", name)
			}
			for _, projection := range RequiredMemberProjectionRefsV3(profile, role.RoleID) {
				if !contains(target.SupportedProjectionRefs, projection) {
					return nil, nil, nil, nil, fmt.Errorf("target alias %q lacks member projection %q", name, projection)
				}
			}
			selected = append(selected, target)
		}
		roles = append(roles, PreparedRole{Role: role, Targets: selected})
	}
	return roles, targets, aliases, facts, nil
}

// ValidateConfigurationOriginsV3 checks exact captured order, classes and
// bytes; readers additionally decode the captured profile/focus/prompt catalogs
// instead of trusting these envelopes to assert a selected value.
func ValidateConfigurationOriginsV3(inputs []CapturedConfigurationInput, prompts []CompiledPromptV3, semantic SemanticSourceClass, target TargetCatalogSource) error {
	if !semantic.valid() {
		return errors.New("invalid semantic source")
	}
	if err := target.Validate(); err != nil {
		return err
	}
	if len(inputs) != 6+len(prompts) {
		return errors.New("configuration capture count does not match enabled prompts")
	}
	fixed := []ConfigurationInputKind{ConfigurationInputRoot, ConfigurationInputProfileCatalog, ConfigurationInputFocusCatalog, ConfigurationInputPromptCatalog, ConfigurationInputTargetCatalog}
	for i, item := range inputs {
		id, _ := ConfigurationOriginID(i + 1)
		if item.Origin.OriginID != id || item.Origin.Validate() != nil || item.Origin.ContentRef != contentRefForBytes(item.Bytes) {
			return fmt.Errorf("invalid configuration origin at position %d", i)
		}
		want := ConfigurationInputPrompt
		if i < len(fixed) {
			want = fixed[i]
		} else if i == len(inputs)-1 {
			want = ConfigurationInputReviewBundle
		}
		if item.Origin.InputKind != want {
			return fmt.Errorf("configuration origin %d has wrong kind", i)
		}
		wantClass := OriginClassUser
		if i == len(inputs)-1 {
			wantClass = OriginClassPresented
		} else if i == 4 && target == TargetCatalogSourceVerifiedFixture {
			wantClass = OriginClassVerifiedFixture
		} else if i != 0 && i != 4 && semantic == SemanticSourceManagedFixture {
			wantClass = OriginClassManagedFixture
		}
		if item.Origin.OriginClass != wantClass {
			return fmt.Errorf("configuration origin %d has wrong source class", i)
		}
	}
	for i, prompt := range prompts {
		input := inputs[5+i]
		if i > 0 && prompts[i-1].PromptKind >= prompt.PromptKind || prompt.PromptKind.Validate() != nil || prompt.PromptID == "" || prompt.SourceClass != semantic || prompt.OriginRef != input.Origin.OriginID || prompt.Content != input.Origin.ContentRef || !bytes.Equal(prompt.Bytes, input.Bytes) || prompt.PromptCatalogRef != inputs[3].Origin.ContentRef {
			return fmt.Errorf("selected prompt binding %d is detached from captured origin", i)
		}
	}
	return nil
}
