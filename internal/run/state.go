package run

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/wikey/chorus-review/internal/buildinfo"
	"github.com/wikey/chorus-review/internal/bundle"
	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/store"
	"go.yaml.in/yaml/v3"
	"io"
	"path/filepath"
	"reflect"
	"regexp"
)

type ArtifactRef struct {
	ArtifactType string           `json:"artifact_type" yaml:"artifact_type"`
	Content      store.ContentRef `json:"content" yaml:"content"`
}
type State struct {
	StateSchema         string                   `json:"state_schema" yaml:"state_schema"`
	Run                 RunState                 `json:"run" yaml:"run"`
	Configuration       ConfigurationState       `json:"configuration" yaml:"configuration"`
	SourcePackage       SourcePackage            `json:"source_package" yaml:"source_package"`
	AssignmentExecution AssignmentExecutionState `json:"assignment_execution" yaml:"assignment_execution"`
	ReviewControl       ReviewControlState       `json:"review_control" yaml:"review_control"`
	Steps               []StepState              `json:"steps" yaml:"steps"`
	NextStepRef         *string                  `json:"next_step_ref" yaml:"next_step_ref"`
	PendingInteraction  *PendingInteraction      `json:"pending_interaction" yaml:"pending_interaction"`
	Terminal            *ArtifactRef             `json:"terminal" yaml:"terminal"`
}
type RunState struct {
	RunID                 string `json:"run_id" yaml:"run_id"`
	Revision              int    `json:"revision" yaml:"revision"`
	Status                string `json:"status" yaml:"status"`
	Origin                Origin `json:"origin" yaml:"origin"`
	NextInteractionNumber int    `json:"next_interaction_number" yaml:"next_interaction_number"`
}
type Origin struct {
	Kind                string       `json:"kind" yaml:"kind"`
	SourceKind          string       `json:"source_kind,omitempty" yaml:"source_kind,omitempty"`
	SourceRunID         string       `json:"source_run_id,omitempty" yaml:"source_run_id,omitempty"`
	SourceRevision      int          `json:"source_revision,omitempty" yaml:"source_revision,omitempty"`
	SourceStateDigest   string       `json:"source_state_digest,omitempty" yaml:"source_state_digest,omitempty"`
	SourceArchiveDigest string       `json:"source_archive_digest,omitempty" yaml:"source_archive_digest,omitempty"`
	ForkConstructionRef *ArtifactRef `json:"fork_construction_ref,omitempty" yaml:"fork_construction_ref,omitempty"`
}
type ConfigurationState struct {
	Catalogs      CatalogRefs `json:"catalogs" yaml:"catalogs"`
	BundleBinding ArtifactRef `json:"bundle_binding" yaml:"bundle_binding"`
	Resolution    ArtifactRef `json:"resolution" yaml:"resolution"`
}
type CatalogRefs struct {
	ReviewProfiles    store.ContentRef `json:"review_profiles" yaml:"review_profiles"`
	TargetCatalog     store.ContentRef `json:"target_catalog" yaml:"target_catalog"`
	Focuses           store.ContentRef `json:"focuses" yaml:"focuses"`
	Prompts           store.ContentRef `json:"prompts" yaml:"prompts"`
	RootConfiguration store.ContentRef `json:"root_configuration" yaml:"root_configuration"`
}
type SourcePackage struct {
	ReviewBundleContent store.ContentRef `json:"review_bundle_content" yaml:"review_bundle_content"`
	SourceBaseDir       string           `json:"source_base_dir" yaml:"source_base_dir"`
	SourceRecords       []SourceRecord   `json:"source_records" yaml:"source_records"`
}
type SourceRecord struct {
	SourceRef        string          `json:"source_ref" yaml:"source_ref"`
	RequestAlias     string          `json:"request_alias" yaml:"request_alias"`
	ArtifactRole     string          `json:"artifact_role" yaml:"artifact_role"`
	Selection        SourceSelection `json:"selection" yaml:"selection"`
	ComputedReadPath string          `json:"computed_read_path,omitempty" yaml:"computed_read_path,omitempty"`
	Materialization  Materialization `json:"materialization" yaml:"materialization"`
}
type SourceSelection struct {
	Kind             string `json:"kind" yaml:"kind"`
	ConfiguredPath   string `json:"configured_path,omitempty" yaml:"configured_path,omitempty"`
	PresentedBlobRef string `json:"presented_blob_ref,omitempty" yaml:"presented_blob_ref,omitempty"`
}
type Materialization struct {
	State       string            `json:"state" yaml:"state"`
	Content     *store.ContentRef `json:"content,omitempty" yaml:"content,omitempty"`
	Diagnostics []Diagnostic      `json:"diagnostics" yaml:"diagnostics"`
}
type AssignmentExecutionState struct {
	NextAssignmentNumber int                   `json:"next_assignment_number" yaml:"next_assignment_number"`
	Assignments          []AssignmentState     `json:"assignments" yaml:"assignments"`
	Waves                []AssignmentWaveState `json:"waves" yaml:"waves"`
}
type AssignmentState struct {
	AssignmentRef         string             `json:"assignment_ref" yaml:"assignment_ref"`
	AssignmentArtifactRef store.ContentRef   `json:"assignment_artifact_ref" yaml:"assignment_artifact_ref"`
	Status                string             `json:"status" yaml:"status"`
	DecisionRef           *store.ContentRef  `json:"decision_ref" yaml:"decision_ref"`
	AttemptRefs           []store.ContentRef `json:"attempt_refs" yaml:"attempt_refs"`
	OperatorResponseRef   *store.ContentRef  `json:"operator_response_ref" yaml:"operator_response_ref"`
	SelectedValueRef      *store.ContentRef  `json:"selected_value_ref" yaml:"selected_value_ref"`
	SelectedTargetRef     string             `json:"selected_target_ref" yaml:"selected_target_ref"`
	SupersededBy          *string            `json:"superseded_by" yaml:"superseded_by"`
}
type AssignmentWaveState struct {
	WaveRef     string           `json:"wave_ref" yaml:"wave_ref"`
	ArtifactRef store.ContentRef `json:"artifact_ref" yaml:"artifact_ref"`
	Status      string           `json:"status" yaml:"status"`
}
type ReviewControlState struct {
	CurrentCandidateRef     *store.ContentRef `json:"current_candidate_ref" yaml:"current_candidate_ref"`
	CandidateRevision       int               `json:"candidate_revision" yaml:"candidate_revision"`
	RosterFrozen            bool              `json:"roster_frozen" yaml:"roster_frozen"`
	ApprovedReviewRecordRef *store.ContentRef `json:"approved_review_record_ref" yaml:"approved_review_record_ref"`
	CompletedReviewRef      *store.ContentRef `json:"completed_review_ref" yaml:"completed_review_ref"`
}
type PendingInteraction struct {
	InteractionRef string           `json:"interaction_ref" yaml:"interaction_ref"`
	Brief          store.ContentRef `json:"brief" yaml:"brief"`
}
type Diagnostic struct {
	Code    string `json:"code" yaml:"code"`
	Message string `json:"message" yaml:"message"`
}
type StepState struct {
	StepRef     string        `json:"step_ref" yaml:"step_ref"`
	StageRef    string        `json:"stage_ref" yaml:"stage_ref"`
	Status      string        `json:"status" yaml:"status"`
	Inputs      []ArtifactRef `json:"inputs" yaml:"inputs"`
	Attempts    []ArtifactRef `json:"attempts" yaml:"attempts"`
	Outputs     []ArtifactRef `json:"outputs" yaml:"outputs"`
	Diagnostics []ArtifactRef `json:"diagnostics" yaml:"diagnostics"`
}

const SuccessorReviewConstructionID = "typed-review-request-components-v2"
const (
	StateSchemaV5                     = "chorus-review.state.v5"
	ConfigurationResolutionSchemaV6   = "chorus-review.configuration-resolution.v6"
	ConfigurationResolutionArtifactV6 = "chorus-review.configuration-resolution.v6"
	ConfigurationResolutionArtifactV8 = ConfigurationResolutionSchemaV8
	BundleBindingArtifactV1           = "chorus-review.bundle-binding.v1"
	GoalMappingDefinitionArtifactV1  = "chorus-review.goal-mapping-definition.v1"
	ForkConstructionArtifactV2        = "chorus-review.fork-construction.v2"
)

type StateV5 = State
type ConfigurationStateV5 = ConfigurationState
type CatalogRefsV5 = CatalogRefs
type BundleBindingV1 struct {
	BindingSchema      string                    `json:"binding_schema"`
	PhysicalRoot       string                    `json:"physical_root"`
	RootIdentity       bundle.NativeRootIdentity `json:"native_root_identity"`
	ManifestRef        store.ContentRef          `json:"manifest_ref"`
	ManifestSHA256     string                    `json:"manifest_sha256"`
	SourceLayoutSHA256 string                    `json:"source_layout_sha256"`
	Release            buildinfo.Identity        `json:"release"`
	SelectedMembers    []bundle.Member           `json:"selected_members"`
	ExternalTargets    []ExternalTargetBindingV1 `json:"external_targets"`
}
type ExternalTargetBindingV1 struct {
	TargetRef            string `json:"target_ref"`
	ClientRef            string `json:"client_ref"`
	WiringKind           string `json:"wiring_kind"`
	ClientExecutablePath string `json:"client_executable_path,omitempty"`
	ClientProfileSHA256  string `json:"client_profile_sha256"`
}

type CapturedTargetRegistryV1 struct {
	TargetCatalogRef    store.ContentRef        `json:"target_catalog_ref"`
	TargetCatalogSHA256 string                  `json:"target_catalog_sha256"`
	Clients             []CapturedClientV1      `json:"clients"`
	Targets             []ResolvedTargetV4      `json:"targets"`
	Aliases             []CapturedTargetAliasV1 `json:"aliases"`
}
type CapturedClientV1 struct {
	ClientRef           string           `json:"client_ref"`
	WiringKind          string           `json:"wiring_kind"`
	ClientProfileSHA256 string           `json:"client_profile_sha256"`
	ResolvedClientRef   store.ContentRef `json:"resolved_client_ref"`
}
type CapturedTargetAliasV1 struct {
	Alias     string `json:"alias"`
	TargetRef string `json:"target_ref"`
}

type ConfigurationResolutionV6 struct {
	ConfigurationResolutionSchema string                             `json:"configuration_resolution_schema"`
	BundleBindingRef              store.ContentRef                   `json:"bundle_binding_ref"`
	EffectiveProfile              EffectiveProfileV6                 `json:"effective_profile"`
	EffectiveFocus                EffectiveFocusV6                   `json:"effective_focus"`
	SelectedTargetCatalogRef      store.ContentRef                   `json:"selected_target_catalog_ref"`
	SelectedTargetCatalogSHA256   string                             `json:"selected_target_catalog_sha256"`
	CapturedTargetRegistryRef     store.ContentRef                   `json:"captured_target_registry_ref"`
	CapturedTargetRegistry        []ResolvedTargetV4                 `json:"resolved_targets"`
	ResolvedRoles                 []ResolvedRoleV4                   `json:"resolved_roles"`
	ReviewConstructionBinding     ReviewConstructionBindingV2        `json:"review_construction_binding"`
	DeliberationBinding           []ArtifactRef                      `json:"deliberation_binding"`
	ResponseContractRegistry      []ArtifactRef                      `json:"response_contract_registry"`
	RootConfigurationRef          store.ContentRef                   `json:"root_configuration_ref"`
	SemanticSourceClass           catalog.SemanticSourceClass        `json:"semantic_source_class"`
	Origins                       []catalog.ConfigurationOriginV1    `json:"origins"`
	PromptCatalogRef              store.ContentRef                   `json:"prompt_catalog_ref"`
	PromptBindings                []catalog.CompiledPrompt           `json:"prompt_bindings"`
	ReviewBundleRef               store.ContentRef                   `json:"review_bundle_ref"`
	TargetCatalogSource           catalog.TargetCatalogSource        `json:"target_catalog_source"`
	FixtureExecutionBinding       *catalog.FixtureExecutionBindingV1 `json:"fixture_execution_binding,omitempty"`
}
type EffectiveProfileV6 struct {
	ProfileID                  string                      `json:"profile_id"`
	ProfileVersion             int                         `json:"profile_version"`
	ProfileCatalogRef          store.ContentRef            `json:"profile_catalog_ref"`
	ResolvedProfileRef         store.ContentRef            `json:"resolved_profile_ref"`
	PersonaPromptRef           store.ContentRef            `json:"persona_prompt_ref"`
	ReviewPromptRef            store.ContentRef            `json:"review_prompt_ref"`
	AutomaticFallbackTolerance int                         `json:"automatic_fallback_tolerance"`
	SourceClass                catalog.SemanticSourceClass `json:"source_class"`
	OriginRef                  string                      `json:"origin_ref"`
}
type EffectiveFocusV6 struct {
	FocusID          string                      `json:"focus_id"`
	FocusVersion     int                         `json:"focus_version"`
	FocusCatalogRef  store.ContentRef            `json:"focus_catalog_ref"`
	ResolvedFocusRef store.ContentRef            `json:"resolved_focus_ref"`
	FocusPromptRef   store.ContentRef            `json:"focus_prompt_ref"`
	SourceClass      catalog.SemanticSourceClass `json:"source_class"`
	OriginRef        string                      `json:"origin_ref"`
}
type ResolvedRoleV4 struct {
	MemberID                         string           `json:"member_id"`
	RoleID                           string           `json:"role_id"`
	RoleInstructionRef               store.ContentRef `json:"role_instruction_ref"`
	OrderedTargetAliases             []string         `json:"ordered_target_aliases"`
	OrderedTargetRefs                []string         `json:"ordered_target_refs"`
	RequiredDownstreamProjectionRefs []string         `json:"required_downstream_projection_refs"`
	MemberCompatibleTargetRefs       []string         `json:"member_compatible_target_refs"`
}
type ResolvedTargetV4 struct {
	TargetRef               string           `json:"target_ref"`
	ClientRef               string           `json:"client_ref"`
	WiringKind              string           `json:"wiring_kind"`
	ClientProfileSHA256     string           `json:"client_profile_sha256"`
	ResolvedTargetRef       store.ContentRef `json:"resolved_target_ref"`
	ResolvedClientRef       store.ContentRef `json:"resolved_client_ref"`
	SupportedProjectionRefs []string         `json:"supported_projection_refs"`
}

type ReviewConstructionBindingV2 struct {
	ConstructionID                string            `json:"construction_id"`
	PersonaPromptRef              store.ContentRef  `json:"persona_prompt_ref"`
	FocusPromptRef                store.ContentRef  `json:"focus_prompt_ref"`
	ReviewPromptRef               store.ContentRef  `json:"review_prompt_ref"`
	CanonicalReviewSchemaRef      store.ContentRef  `json:"canonical_review_schema_ref"`
	GenerationProjectionRef       store.ContentRef  `json:"generation_projection_ref"`
	ResponseAuthorityRef          store.ContentRef  `json:"response_authority_ref"`
	SourcePresentationContractRef store.ContentRef  `json:"source_presentation_contract_ref"`
	PlanSupportRef                *store.ContentRef `json:"plan_support_ref,omitempty"`
	GoalContractRef               *store.ContentRef `json:"goal_contract_ref,omitempty"`
	ProjectGuidanceRef            *store.ContentRef `json:"project_guidance_ref,omitempty"`
}

func validateStateV5(state State) error {
	if state.StateSchema != StateSchemaV5 || state.Run.RunID == "" || state.Run.Revision < 1 || !validOrigin(state.Run.Origin) || state.Run.NextInteractionNumber < 1 {
		return errors.New("invalid successor state identity")
	}
	if state.Run.Status != "running" && state.Run.Status != "failed" && state.Run.Status != "awaiting_input" && state.Run.Status != "terminal" {
		return errors.New("invalid run status")
	}
	if state.Configuration.Resolution.ArtifactType != ConfigurationResolutionArtifactV6 && state.Configuration.Resolution.ArtifactType != ConfigurationResolutionArtifactV8 || !validContentRef(state.Configuration.Resolution.Content) || state.Configuration.BundleBinding.ArtifactType != BundleBindingArtifactV1 || !validContentRef(state.Configuration.BundleBinding.Content) || state.SourcePackage.SourceBaseDir == "" {
		return errors.New("incomplete successor configuration/source package")
	}
	if state.AssignmentExecution.NextAssignmentNumber < 1 || state.AssignmentExecution.Assignments == nil || state.AssignmentExecution.Waves == nil || state.ReviewControl.CandidateRevision < 0 {
		return errors.New("invalid successor assignment/review control state")
	}
	assignmentIDs := map[string]bool{}
	for _, assignment := range state.AssignmentExecution.Assignments {
		if assignment.AssignmentRef == "" || assignmentIDs[assignment.AssignmentRef] || !validContentRef(assignment.AssignmentArtifactRef) || !assignmentStatus[assignment.Status] || assignment.Status != "planned" && (assignment.DecisionRef == nil || !validContentRef(*assignment.DecisionRef)) {
			return errors.New("invalid successor assignment state")
		}
		if assignment.Status == "selected" && (assignment.SelectedValueRef == nil || assignment.SelectedTargetRef == "") || assignment.Status == "superseded" && assignment.SupersededBy == nil {
			return errors.New("incomplete successor assignment disposition")
		}
		assignmentIDs[assignment.AssignmentRef] = true
	}
	if state.ReviewControl.RosterFrozen && state.ReviewControl.ApprovedReviewRecordRef == nil {
		return errors.New("frozen Review control lacks approval record")
	}
	if err := validateStateV5Refs(state); err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, step := range state.Steps {
		if step.StepRef == "" || step.StageRef == "" || seen[step.StepRef] {
			return errors.New("invalid or duplicate step ref")
		}
		seen[step.StepRef] = true
	}
	if state.NextStepRef != nil && !seen[*state.NextStepRef] {
		return fmt.Errorf("next_step_ref %q does not name a step", *state.NextStepRef)
	}
	if state.Run.Status == "awaiting_input" {
		if state.PendingInteraction == nil || state.PendingInteraction.InteractionRef == "" || state.NextStepRef == nil || (state.ReviewControl.CurrentCandidateRef == nil && state.ReviewControl.CompletedReviewRef == nil && (state.NextStepRef == nil || *state.NextStepRef != "review")) {
			return errors.New("awaiting_input requires one pending interaction and continuation")
		}
	} else if state.PendingInteraction != nil {
		return errors.New("pending interaction requires awaiting_input status")
	}
	if state.Run.Status == "terminal" {
		if state.Terminal == nil || state.Terminal.ArtifactType != "chorus-review.terminal-response.v1" || !validContentRef(state.Terminal.Content) || state.NextStepRef != nil || state.PendingInteraction != nil {
			return errors.New("terminal status requires one terminal response and no pending work")
		}
	} else if state.Terminal != nil {
		return errors.New("terminal response requires terminal run status")
	}
	return nil
}

var assignmentStatus = map[string]bool{"planned": true, "authorized": true, "running": true, "selected": true, "unresolved": true, "omitted": true, "stopped": true, "superseded": true}

func validateStateV5Refs(state State) error {
	refs := []store.ContentRef{state.Configuration.Catalogs.RootConfiguration, state.Configuration.Catalogs.ReviewProfiles, state.Configuration.Catalogs.TargetCatalog, state.Configuration.Catalogs.Focuses, state.Configuration.Catalogs.Prompts, state.Configuration.BundleBinding.Content, state.Configuration.Resolution.Content, state.SourcePackage.ReviewBundleContent}
	sources := map[string]bool{}
	materializedSources := make([]store.ContentRef, 0, len(state.SourcePackage.SourceRecords))
	var materializedBytes int64
	if state.SourcePackage.SourceRecords == nil || len(state.SourcePackage.SourceRecords) > catalog.MaxPresentedSources {
		return errors.New("invalid successor source record count")
	}
	for _, source := range state.SourcePackage.SourceRecords {
		if source.SourceRef == "" || source.RequestAlias == "" || source.ArtifactRole == "" || sources[source.SourceRef] {
			return errors.New("invalid or duplicate successor source")
		}
		sources[source.SourceRef] = true
		diagnosticCode := "file_unavailable"
		switch source.Selection.Kind {
		case "file":
			if source.Selection.ConfiguredPath == "" || source.Selection.PresentedBlobRef != "" || !filepath.IsAbs(source.ComputedReadPath) || filepath.Clean(source.ComputedReadPath) != source.ComputedReadPath {
				return errors.New("invalid successor file source selection")
			}
		case "blob":
			diagnosticCode = "blob_unavailable"
			if source.Selection.PresentedBlobRef == "" || source.Selection.ConfiguredPath != "" || source.ComputedReadPath != "" {
				return errors.New("invalid successor blob source selection")
			}
		default:
			return errors.New("invalid successor source selection kind")
		}
		switch source.Materialization.State {
		case "materialized":
			if source.Materialization.Content == nil || len(source.Materialization.Diagnostics) != 0 || source.Materialization.Content.ByteLength > catalog.MaxPresentedSourceBytes || source.Selection.Kind == "blob" && source.Materialization.Content.BlobRef != source.Selection.PresentedBlobRef {
				return errors.New("invalid materialized successor source")
			}
			materializedBytes += source.Materialization.Content.ByteLength
			if materializedBytes > catalog.MaxPresentedTotalBytes {
				return errors.New("materialized successor source aggregate exceeds limit")
			}
			refs = append(refs, *source.Materialization.Content)
			materializedSources = append(materializedSources, *source.Materialization.Content)
		case "unavailable":
			if source.Materialization.Content != nil || len(source.Materialization.Diagnostics) != 1 || source.Materialization.Diagnostics[0].Code != diagnosticCode || source.Materialization.Diagnostics[0].Message == "" {
				return errors.New("invalid unavailable successor source")
			}
		default:
			return errors.New("invalid successor source materialization state")
		}
	}
	for _, assignment := range state.AssignmentExecution.Assignments {
		refs = append(refs, assignment.AssignmentArtifactRef)
		if assignment.DecisionRef != nil {
			refs = append(refs, *assignment.DecisionRef)
		}
		refs = append(refs, assignment.AttemptRefs...)
		for _, ref := range []*store.ContentRef{assignment.OperatorResponseRef, assignment.SelectedValueRef} {
			if ref != nil {
				refs = append(refs, *ref)
			}
		}
	}
	for _, wave := range state.AssignmentExecution.Waves {
		refs = append(refs, wave.ArtifactRef)
	}
	for _, ref := range []*store.ContentRef{state.ReviewControl.CurrentCandidateRef, state.ReviewControl.ApprovedReviewRecordRef, state.ReviewControl.CompletedReviewRef} {
		if ref != nil {
			refs = append(refs, *ref)
		}
	}
	materializedInputs := make([]store.ContentRef, 0, len(materializedSources))
	for _, step := range state.Steps {
		for _, artifact := range append(append(append(append([]ArtifactRef{}, step.Inputs...), step.Attempts...), step.Outputs...), step.Diagnostics...) {
			if artifact.ArtifactType == "" {
				return errors.New("empty successor artifact type")
			}
			if retiredExecutionArtifactTypes[artifact.ArtifactType] {
				return errors.New("predecessor execution artifact is not active in state v5")
			}
			refs = append(refs, artifact.Content)
		}
		for _, artifact := range step.Inputs {
			if artifact.ArtifactType == "chorus-review.source-content.v1" {
				if step.StageRef != "review" {
					return errors.New("source content input is outside the Review step")
				}
				materializedInputs = append(materializedInputs, artifact.Content)
			}
		}
	}
	if !reflect.DeepEqual(materializedInputs, materializedSources) {
		return errors.New("successor source records differ from Review source-content inputs")
	}
	if state.PendingInteraction != nil {
		refs = append(refs, state.PendingInteraction.Brief)
	}
	if state.Run.Origin.ForkConstructionRef != nil {
		refs = append(refs, state.Run.Origin.ForkConstructionRef.Content)
	}
	if state.Terminal != nil {
		refs = append(refs, state.Terminal.Content)
	}
	lengths := map[string]int64{}
	for _, ref := range refs {
		if !validContentRef(ref) {
			return errors.New("missing successor state content ref")
		}
		if prior, ok := lengths[ref.BlobRef]; ok && prior != ref.ByteLength {
			return errors.New("digest-inconsistent successor state content ref")
		}
		lengths[ref.BlobRef] = ref.ByteLength
	}
	return nil
}

var retiredExecutionArtifactTypes = map[string]bool{
	"chorus-review.configuration-resolution.v1": true,
	"chorus-review.configuration-resolution.v2": true,
	"chorus-review.configuration-resolution.v3": true,
	"chorus-review.configuration-resolution.v4": true,
	"chorus-review.configuration-resolution.v5": true,
	"chorus-review.executor-request.v1":         true,
	"chorus-review.executor-request.v2":         true,
	"chorus-review.executor-request.v3":         true,
	"chorus-review.executor-request.v4":         true,
	"chorus-review.executor-request.v5":         true,
	"chorus-review.executor-request.v6":         true,
	"chorus-review.fork-construction.v1":        true,
	"chorus-review.inference-attempt.v1":        true,
	"chorus-review.review-attempt.v1":           true,
	"chorus-review.review-attempt.v2":           true,
	"chorus-review.source-map.v2":               true,
}

func ValidateBundleBindingV1(value BundleBindingV1) error {
	if value.BindingSchema != BundleBindingArtifactV1 || !filepath.IsAbs(value.PhysicalRoot) || filepath.Clean(value.PhysicalRoot) != value.PhysicalRoot || !validContentRef(value.ManifestRef) || !plainDigestPattern.MatchString(value.ManifestSHA256) || value.ManifestRef.BlobRef != "sha256:"+value.ManifestSHA256 || !plainDigestPattern.MatchString(value.SourceLayoutSHA256) || value.Release.ValidateRelease() != nil || len(value.SelectedMembers) == 0 {
		return errors.New("invalid bundle binding")
	}
	prior := ""
	for _, member := range value.SelectedMembers {
		if bundle.CanonicalPath(member.Path) != nil || prior >= member.Path || !plainDigestPattern.MatchString(member.SHA256) || member.ByteLength < 0 {
			return errors.New("invalid bundle binding member")
		}
		prior = member.Path
	}
	prior = ""
	for _, target := range value.ExternalTargets {
		if target.TargetRef == "" || prior >= target.TargetRef || target.ClientRef == "" || target.WiringKind == "" || !digestPattern.MatchString(target.ClientProfileSHA256) || target.ClientExecutablePath != "" && !filepath.IsAbs(target.ClientExecutablePath) {
			return errors.New("invalid external target binding")
		}
		prior = target.TargetRef
	}
	return nil
}

func ValidateConfigurationResolutionV6(value ConfigurationResolutionV6) error {
	if value.ConfigurationResolutionSchema != ConfigurationResolutionSchemaV6 || value.EffectiveProfile.ProfileID == "" || value.EffectiveProfile.ProfileVersion < 1 || value.EffectiveFocus.FocusID == "" || value.EffectiveFocus.FocusVersion < 1 || value.ReviewConstructionBinding.ConstructionID != SuccessorReviewConstructionID || !validContentRef(value.BundleBindingRef) || !validContentRef(value.SelectedTargetCatalogRef) || !validContentRef(value.CapturedTargetRegistryRef) || value.CapturedTargetRegistryRef == value.SelectedTargetCatalogRef || !plainDigestPattern.MatchString(value.SelectedTargetCatalogSHA256) || value.SelectedTargetCatalogRef.BlobRef != "sha256:"+value.SelectedTargetCatalogSHA256 || value.EffectiveProfile.AutomaticFallbackTolerance < 0 || value.EffectiveProfile.AutomaticFallbackTolerance > 8 {
		return errors.New("invalid v6 configuration identity")
	}
	if err := validateConfigurationOriginsV6(value); err != nil {
		return err
	}
	refs := []store.ContentRef{value.BundleBindingRef, value.SelectedTargetCatalogRef, value.CapturedTargetRegistryRef, value.RootConfigurationRef, value.PromptCatalogRef, value.ReviewBundleRef, value.EffectiveProfile.ProfileCatalogRef, value.EffectiveProfile.ResolvedProfileRef, value.EffectiveProfile.PersonaPromptRef, value.EffectiveProfile.ReviewPromptRef, value.EffectiveFocus.FocusCatalogRef, value.EffectiveFocus.ResolvedFocusRef, value.EffectiveFocus.FocusPromptRef, value.ReviewConstructionBinding.PersonaPromptRef, value.ReviewConstructionBinding.FocusPromptRef, value.ReviewConstructionBinding.ReviewPromptRef, value.ReviewConstructionBinding.CanonicalReviewSchemaRef, value.ReviewConstructionBinding.GenerationProjectionRef, value.ReviewConstructionBinding.ResponseAuthorityRef, value.ReviewConstructionBinding.SourcePresentationContractRef}
	for _, ref := range []*store.ContentRef{value.ReviewConstructionBinding.PlanSupportRef, value.ReviewConstructionBinding.GoalContractRef, value.ReviewConstructionBinding.ProjectGuidanceRef} {
		if ref != nil {
			refs = append(refs, *ref)
		}
	}
	if value.ReviewConstructionBinding.PersonaPromptRef != value.EffectiveProfile.PersonaPromptRef || value.ReviewConstructionBinding.FocusPromptRef != value.EffectiveFocus.FocusPromptRef || value.ReviewConstructionBinding.ReviewPromptRef != value.EffectiveProfile.ReviewPromptRef || value.DeliberationBinding == nil || len(value.ResponseContractRegistry) == 0 {
		return errors.New("mixed or incomplete v6 semantic bindings")
	}
	for _, artifact := range append(append([]ArtifactRef{}, value.DeliberationBinding...), value.ResponseContractRegistry...) {
		if artifact.ArtifactType == "" || !validContentRef(artifact.Content) {
			return errors.New("invalid v6 binding artifact")
		}
		refs = append(refs, artifact.Content)
	}
	targets := map[string]bool{}
	clients := map[string]store.ContentRef{}
	for _, target := range value.CapturedTargetRegistry {
		if target.TargetRef == "" || target.ClientRef == "" || target.WiringKind == "" || targets[target.TargetRef] || !digestPattern.MatchString(target.ClientProfileSHA256) || !validContentRef(target.ResolvedTargetRef) || !validContentRef(target.ResolvedClientRef) || len(target.SupportedProjectionRefs) == 0 {
			return errors.New("invalid v6 captured target")
		}
		if prior, ok := clients[target.ClientRef]; ok && prior != target.ResolvedClientRef {
			return errors.New("inconsistent v6 captured client")
		}
		clients[target.ClientRef] = target.ResolvedClientRef
		targets[target.TargetRef] = true
		refs = append(refs, target.ResolvedTargetRef, target.ResolvedClientRef)
	}
	roles := map[string]bool{}
	for _, role := range value.ResolvedRoles {
		if role.MemberID == "" || role.RoleID == "" || roles[role.MemberID] || !validContentRef(role.RoleInstructionRef) || len(role.OrderedTargetAliases) == 0 || len(role.OrderedTargetAliases) != len(role.OrderedTargetRefs) || len(role.MemberCompatibleTargetRefs) == 0 {
			return errors.New("invalid v6 resolved role")
		}
		roles[role.MemberID] = true
		refs = append(refs, role.RoleInstructionRef)
		seenAliases := map[string]bool{}
		for i, alias := range role.OrderedTargetAliases {
			if alias == "" || seenAliases[alias] || !targets[role.OrderedTargetRefs[i]] {
				return errors.New("v6 alias target mismatch")
			}
			seenAliases[alias] = true
		}
		for _, target := range role.MemberCompatibleTargetRefs {
			if !targets[target] {
				return errors.New("v6 member-compatible target mismatch")
			}
		}
	}
	lengths := map[string]int64{}
	for _, ref := range refs {
		if !validContentRef(ref) {
			return errors.New("missing v6 content ref")
		}
		if prior, ok := lengths[ref.BlobRef]; ok && prior != ref.ByteLength {
			return errors.New("digest-inconsistent v6 content ref")
		}
		lengths[ref.BlobRef] = ref.ByteLength
	}
	return nil
}

func validateConfigurationOriginsV6(value ConfigurationResolutionV6) error {
	if value.SemanticSourceClass != catalog.SemanticSourceUser && value.SemanticSourceClass != catalog.SemanticSourceManagedFixture || value.TargetCatalogSource.Validate() != nil || len(value.Origins) != len(value.PromptBindings)+6 || len(value.PromptBindings) < 4 {
		return errors.New("invalid v6 configuration source closure")
	}
	wantPrefix := []catalog.ConfigurationInputKind{catalog.ConfigurationInputRoot, catalog.ConfigurationInputProfileCatalog, catalog.ConfigurationInputFocusCatalog, catalog.ConfigurationInputPromptCatalog, catalog.ConfigurationInputTargetCatalog}
	for index, origin := range value.Origins {
		wantID, _ := catalog.ConfigurationOriginID(index + 1)
		if origin.OriginID != wantID || origin.Validate() != nil {
			return errors.New("v6 configuration origins are not dense and valid")
		}
	}
	for index, kind := range wantPrefix {
		if value.Origins[index].InputKind != kind {
			return errors.New("v6 configuration origin order is invalid")
		}
	}
	semanticOrigin := catalog.OriginClassUser
	if value.SemanticSourceClass == catalog.SemanticSourceManagedFixture {
		semanticOrigin = catalog.OriginClassManagedFixture
	}
	targetOrigin := catalog.OriginClassUser
	if value.TargetCatalogSource == catalog.TargetCatalogSourceVerifiedFixture {
		targetOrigin = catalog.OriginClassVerifiedFixture
	}
	last := value.Origins[len(value.Origins)-1]
	if value.Origins[0].OriginClass != catalog.OriginClassUser || value.Origins[1].OriginClass != semanticOrigin || value.Origins[2].OriginClass != semanticOrigin || value.Origins[3].OriginClass != semanticOrigin || value.Origins[4].OriginClass != targetOrigin || last.InputKind != catalog.ConfigurationInputReviewBundle || last.OriginClass != catalog.OriginClassPresented {
		return errors.New("v6 configuration origin source class mismatch")
	}
	if value.RootConfigurationRef != value.Origins[0].ContentRef || value.EffectiveProfile.ProfileCatalogRef != value.Origins[1].ContentRef || value.EffectiveFocus.FocusCatalogRef != value.Origins[2].ContentRef || value.PromptCatalogRef != value.Origins[3].ContentRef || value.SelectedTargetCatalogRef != value.Origins[4].ContentRef || value.ReviewBundleRef != last.ContentRef || value.EffectiveProfile.SourceClass != value.SemanticSourceClass || value.EffectiveFocus.SourceClass != value.SemanticSourceClass || value.EffectiveProfile.OriginRef != value.Origins[1].OriginID || value.EffectiveFocus.OriginRef != value.Origins[2].OriginID {
		return errors.New("v6 configuration refs differ from origins")
	}
	seenKinds := map[catalog.PromptKind]bool{}
	promptRefs := map[catalog.PromptKind]store.ContentRef{}
	for index, prompt := range value.PromptBindings {
		origin := value.Origins[5+index]
		if prompt.PromptKind.Validate() != nil || seenKinds[prompt.PromptKind] || prompt.PromptID == "" || prompt.PromptVersion == "" || prompt.SourceClass != value.SemanticSourceClass || prompt.PromptCatalogRef != value.PromptCatalogRef || prompt.OriginRef != origin.OriginID || prompt.Content != origin.ContentRef || origin.InputKind != catalog.ConfigurationInputPrompt || origin.OriginClass != semanticOrigin {
			return errors.New("v6 prompt binding differs from captured origin")
		}
		seenKinds[prompt.PromptKind] = true
		promptRefs[prompt.PromptKind] = prompt.Content
	}
	if promptRefs[catalog.PromptKindPersona] != value.EffectiveProfile.PersonaPromptRef || promptRefs[catalog.PromptKindReview] != value.EffectiveProfile.ReviewPromptRef || promptRefs[catalog.PromptKindFocus] != value.EffectiveFocus.FocusPromptRef {
		return errors.New("v6 effective prompt refs differ from bindings")
	}
	fixture := value.FixtureExecutionBinding != nil
	if fixture != (value.TargetCatalogSource == catalog.TargetCatalogSourceVerifiedFixture) {
		return errors.New("v6 fixture binding presence mismatch")
	}
	if fixture && (value.FixtureExecutionBinding.Validate() != nil || value.FixtureExecutionBinding.TargetCatalogRef != value.SelectedTargetCatalogRef) {
		return errors.New("v6 fixture binding is invalid")
	}
	return nil
}

type CapturedBlobReader interface {
	ReadBlob(store.ContentRef) ([]byte, error)
}

func validateCapturedManifestV2(binding BundleBindingV1, resolution ConfigurationResolutionV6, data []byte) error {
	return validateCapturedManifestOrigins(binding, resolution.Origins, resolution.FixtureExecutionBinding, data)
}

func validateCapturedManifestV8(binding BundleBindingV1, resolution ConfigurationResolutionV8, data []byte) error {
	return validateCapturedManifestOrigins(binding, resolution.Origins, resolution.FixtureExecutionBinding, data)
}

func validateCapturedManifestOrigins(binding BundleBindingV1, origins []catalog.ConfigurationOriginV1, fixture *catalog.FixtureExecutionBindingV1, data []byte) error {
	manifest, err := bundle.DecodePinnedManifest(data, binding.ManifestSHA256)
	if err != nil || manifest.Release != binding.Release || manifest.SourceLayoutSHA256 != binding.SourceLayoutSHA256 || !reflect.DeepEqual(manifest.Members, binding.SelectedMembers) {
		return errors.New("captured manifest differs from BundleBindingV1")
	}
	members := make(map[string]store.ContentRef, len(manifest.Members))
	for _, member := range manifest.Members {
		members[member.Path] = store.ContentRef{BlobRef: "sha256:" + member.SHA256, ByteLength: member.ByteLength}
	}
	managed := make(map[string]bool, len(manifest.InstalledAssets.ManagedFixture.Members))
	for _, member := range manifest.InstalledAssets.ManagedFixture.Members {
		managed[member] = true
	}
	for _, origin := range origins {
		if origin.OriginClass != catalog.OriginClassManagedFixture && origin.OriginClass != catalog.OriginClassVerifiedFixture {
			continue
		}
		if !managed[origin.BundleMemberPath] || members[origin.BundleMemberPath] != origin.ContentRef {
			return errors.New("captured managed origin differs from manifest v2")
		}
	}
	if fixture != nil && fixture.BehaviorIdentity != manifest.InstalledAssets.ManagedFixture.BehaviorIdentity {
		return errors.New("fixture behavior identity differs from manifest v2")
	}
	return nil
}

// Hash the freshly generated target bytes used by fixture binding; this is
// not a second digest of a previously admitted run-local blob.
func contentRefForCapturedBytes(data []byte) store.ContentRef {
	sum := sha256.Sum256(data)
	return store.ContentRef{BlobRef: fmt.Sprintf("sha256:%x", sum), ByteLength: int64(len(data))}
}

func ValidateFixtureExecutionClosure(resolution ConfigurationResolutionV6, bundleBinding BundleBindingV1, target catalog.ResolvedTarget, carried *catalog.FixtureExecutionBindingV1) error {
	expected := resolution.FixtureExecutionBinding
	if (expected == nil) != (carried == nil) {
		return errors.New("fixture execution binding presence differs across configuration and request")
	}
	fixtureTarget := string(target.WiringKind) == "in_process_fixture"
	if expected == nil {
		if resolution.TargetCatalogSource != catalog.TargetCatalogSourceUser || fixtureTarget {
			return errors.New("ordinary target closure carries fixture authority")
		}
		return nil
	}
	if *expected != *carried || expected.Validate() != nil || expected.TargetCatalogRef != resolution.SelectedTargetCatalogRef || expected.ManifestRef != bundleBinding.ManifestRef || resolution.TargetCatalogSource != catalog.TargetCatalogSourceVerifiedFixture || !fixtureTarget {
		return errors.New("verified fixture execution binding closure mismatch")
	}
	targetBytes, err := json.Marshal(target)
	if err != nil {
		return errors.New("fixture target cannot be encoded")
	}
	wantTargetRef := contentRefForCapturedBytes(targetBytes)
	found := 0
	for _, captured := range resolution.CapturedTargetRegistry {
		if captured.TargetRef == target.TargetRef && captured.ClientRef == target.ClientRef && captured.WiringKind == string(target.WiringKind) && captured.ClientProfileSHA256 == target.ClientProfileSHA256 && captured.ResolvedTargetRef == wantTargetRef && reflect.DeepEqual(captured.SupportedProjectionRefs, target.SupportedProjectionRefs) {
			found++
		}
	}
	if found != 1 {
		return errors.New("fixture target differs from the exact captured registry entry")
	}
	return nil
}

// ValidateFixtureExecutionClosureV8 binds a v8 request target and carried
// fixture marker to the captured registry and verified bundle. It does not
// inspect a live catalog or use a semantic-cache authority check.
func ValidateFixtureExecutionClosureV8(resolution ConfigurationResolutionV8, bundleBinding BundleBindingV1, target catalog.ResolvedTarget, carried *catalog.FixtureExecutionBindingV1) error {
	expected := resolution.FixtureExecutionBinding
	if (expected == nil) != (carried == nil) {
		return errors.New("v8 fixture binding presence differs across configuration and request")
	}
	fixtureTarget := string(target.WiringKind) == "in_process_fixture"
	if expected == nil {
		if resolution.TargetCatalogSource != catalog.TargetCatalogSourceUser || fixtureTarget {
			return errors.New("ordinary v8 target carries fixture authority")
		}
		return nil
	}
	if *expected != *carried || expected.Validate() != nil || expected.TargetCatalogRef != resolution.SelectedTargetCatalogRef || expected.ManifestRef != bundleBinding.ManifestRef || resolution.TargetCatalogSource != catalog.TargetCatalogSourceVerifiedFixture || !fixtureTarget {
		return errors.New("v8 verified fixture closure mismatch")
	}
	targetBytes, err := json.Marshal(target)
	if err != nil {
		return errors.New("v8 fixture target cannot be encoded")
	}
	wantRef := contentRefForCapturedBytes(targetBytes)
	found := 0
	for _, captured := range resolution.CapturedTargetRegistry {
		if captured.TargetRef == target.TargetRef && captured.ClientRef == target.ClientRef && captured.WiringKind == string(target.WiringKind) && captured.ClientProfileSHA256 == target.ClientProfileSHA256 && captured.ResolvedTargetRef == wantRef && reflect.DeepEqual(captured.SupportedProjectionRefs, target.SupportedProjectionRefs) {
			found++
		}
	}
	if found != 1 {
		return errors.New("v8 fixture target differs from captured registry")
	}
	return nil
}

func validContentRef(ref store.ContentRef) bool {
	return digestPattern.MatchString(ref.BlobRef) && ref.ByteLength >= 0
}

func EncodeState(state State) ([]byte, error) {
	if err := validateState(state); err != nil {
		return nil, err
	}
	var encoded bytes.Buffer
	encoder := yaml.NewEncoder(&encoded)
	encoder.SetIndent(2)
	if err := encoder.Encode(state); err != nil {
		return nil, err
	}
	if err := encoder.Close(); err != nil {
		return nil, err
	}
	return encoded.Bytes(), nil
}
func DecodeState(data []byte) (State, error) {
	return DecodeStateReader(bytes.NewReader(data))
}

// DecodeStateReader admits one current state document without requiring its
// transport member to be buffered first.
func DecodeStateReader(reader io.Reader) (State, error) {
	decoder := yaml.NewDecoder(reader)
	decoder.KnownFields(true)
	var state State
	if err := decoder.Decode(&state); err != nil {
		if isPredecessorState(state) {
			return State{}, predecessorExecutionError
		}
		return State{}, err
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			return State{}, errors.New("multiple state documents")
		}
		return State{}, err
	}
	if isPredecessorState(state) {
		return State{}, predecessorExecutionError
	}
	if err := validateState(state); err != nil {
		return State{}, err
	}
	return state, nil
}

var predecessorExecutionError = errors.New("predecessor state v4/configuration resolution v5 cannot be executed; use the run's captured original bundle")

func isPredecessorState(state State) bool {
	return state.StateSchema == "chorus-review.state.v4" || state.Configuration.Resolution.ArtifactType == "chorus-review.configuration-resolution.v5"
}

func validateState(state State) error { return validateStateV5(state) }

// validOrigin accepts only the state-v5 root and exact-snapshot fork shapes.
func validOrigin(origin Origin) bool {
	switch origin.Kind {
	case "root":
		return origin.SourceKind == "" && origin.SourceRunID == "" && origin.SourceRevision == 0 && origin.SourceStateDigest == "" && origin.SourceArchiveDigest == "" && origin.ForkConstructionRef == nil
	case "fork":
		if origin.SourceKind != "live_run" && origin.SourceKind != "portable_archive" || !runIDPattern.MatchString(origin.SourceRunID) || origin.SourceRevision < 1 || !digestPattern.MatchString(origin.SourceStateDigest) || origin.ForkConstructionRef == nil || !RegisteredForkConstructionType(origin.ForkConstructionRef.ArtifactType) || !validContentRef(origin.ForkConstructionRef.Content) {
			return false
		}
		if origin.SourceKind == "portable_archive" {
			return digestPattern.MatchString(origin.SourceArchiveDigest)
		}
		return origin.SourceArchiveDigest == ""
	default:
		return false
	}
}

var (
	runIDPattern       = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	digestPattern      = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	plainDigestPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
)
