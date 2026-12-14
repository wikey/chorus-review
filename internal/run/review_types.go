package run

import (
	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/plansupport"
	"github.com/wikey/chorus-review/internal/review"
	"github.com/wikey/chorus-review/internal/store"
	"time"
)

const (
	ReviewAttemptArtifactV2 = "chorus-review.review-attempt.v2"
	ReviewAttemptArtifactV3 = "chorus-review.review-attempt.v3"

	// ReviewCompletionArtifactV1 is the reference-only factual completion
	// record. It carries exactly its schema, the final candidate
	// reference, and the processing-outcome attribution; consumers derive
	// roster, per-role outcomes, authorship, and findings from the admitted
	// candidate it references. It has no operator-answer field.
	ReviewCompletionArtifactV1 = "chorus-review.review-completion.v1"

	// reviewCompletionStepRef is the publication step whose first
	// committed output is the completion record.
	reviewCompletionStepRef = "review_completion"

	// The captured graph identity selects the run's flow; a root without it
	// retains the earlier graph.
	RunReviewCompletionGraphIdentityV1 = "chorus-review.graph.review-completion.v1"
	RunChosenAnswersGraphIdentityV1    = "chorus-review.graph.chosen-answers.v1"
	freshRunGraphIdentity              = RunChosenAnswersGraphIdentityV1
)

type ReviewCompletionRecordV1 struct {
	CompletionSchema  string           `json:"completion_schema"`
	FinalCandidateRef store.ContentRef `json:"final_candidate_ref"`
	ProcessingOutcome string           `json:"processing_outcome"`
}

// reviewCompletionProcessingOutcome is the only admitted processing-outcome
// attribution: the result is a processing-completed fact, never an operator
// approval.
const reviewCompletionProcessingOutcome = "completed"

func newReviewCompletionRecordV1(finalCandidateRef store.ContentRef) ReviewCompletionRecordV1 {
	return ReviewCompletionRecordV1{CompletionSchema: ReviewCompletionArtifactV1, FinalCandidateRef: finalCandidateRef, ProcessingOutcome: reviewCompletionProcessingOutcome}
}

type planSupportResultWire struct {
	Requirement string                   `json:"requirement"`
	State       string                   `json:"state"`
	Selection   *plansupport.Selection   `json:"selection,omitempty"`
	Diagnostics []plansupport.Diagnostic `json:"diagnostics"`
	ContractRef *store.ContentRef        `json:"contract_ref,omitempty"`
	DocumentRef *store.ContentRef        `json:"document_ref,omitempty"`
}
type planSupportWire struct {
	PlanSupportSchema string                `json:"plan_support_schema"`
	GoalContract      planSupportResultWire `json:"goal_contract"`
	ProjectGuidance   planSupportResultWire `json:"project_guidance"`
}
type wrapperFact struct {
	SchemaVersion               int               `json:"schema_version"`
	WrapperSchemaVersion        int               `json:"wrapper_schema_version,omitempty"`
	WrapperSchema               string            `json:"wrapper_schema,omitempty"`
	ExecutorKind                string            `json:"executor_kind,omitempty"`
	Parsed                      bool              `json:"parsed"`
	Error                       string            `json:"error,omitempty"`
	Availability                string            `json:"availability,omitempty"`
	OperationOutcome            string            `json:"operation_outcome,omitempty"`
	Provider                    string            `json:"provider,omitempty"`
	Model                       string            `json:"model,omitempty"`
	API                         string            `json:"api,omitempty"`
	SchemaSHA256                string            `json:"schema_sha256,omitempty"`
	CanonicalSchemaSHA256       string            `json:"canonical_schema_sha256,omitempty"`
	ProjectionRef               string            `json:"projection_ref,omitempty"`
	GenerationSchemaSHA256      string            `json:"generation_schema_sha256,omitempty"`
	GenerationEnforcement       string            `json:"generation_enforcement,omitempty"`
	GenerationTransformation    string            `json:"generation_transformation,omitempty"`
	GenerationObservability     string            `json:"generation_enforcement_observability,omitempty"`
	DesignatedContentProvenance string            `json:"designated_content_provenance,omitempty"`
	ToolName                    string            `json:"tool_name,omitempty"`
	ToolChoiceMode              string            `json:"tool_choice_mode,omitempty"`
	StrictRequested             string            `json:"strict_requested,omitempty"`
	StrictApplied               *bool             `json:"strict_applied,omitempty"`
	CallCount                   int               `json:"call_count,omitempty"`
	StopReason                  string            `json:"stop_reason,omitempty"`
	ResponseID                  string            `json:"response_id,omitempty"`
	ResponseStatus              *int              `json:"response_status,omitempty"`
	ErrorCode                   string            `json:"error_code,omitempty"`
	ProviderErrorClass          string            `json:"provider_error_class,omitempty"`
	ProviderErrorMessage        string            `json:"provider_error_message,omitempty"`
	PreInferenceFailure         string            `json:"pre_inference_failure,omitempty"`
	EventStream                 *store.ContentRef `json:"event_stream,omitempty"`
	ProviderContent             *store.ContentRef `json:"provider_content,omitempty"`
}
type DispatchCall struct {
	CallRef, Role, TargetRef string
	PlannedStart             time.Time
	GroupRef, LeaderCallRef  string
}
type dispatchCallWire struct {
	CallRef      string `json:"call_ref"`
	Role         string `json:"role"`
	TargetRef    string `json:"target_ref"`
	PlannedStart string `json:"planned_start"`
}
type dispatchGroupWire struct {
	GroupRef                  string   `json:"group_ref"`
	LeaderCallRef             string   `json:"leader_call_ref"`
	FollowerCallRefs          []string `json:"follower_call_refs"`
	EffectiveFollowerOffsetMS int      `json:"effective_follower_offset_ms"`
}
type dispatchWaveWire struct {
	WaveSchema       string              `json:"wave_schema"`
	WaveRef          string              `json:"wave_ref"`
	OrderedCalls     []dispatchCallWire  `json:"ordered_calls"`
	SamePrefixGroups []dispatchGroupWire `json:"same_prefix_groups"`
}
type generationTransformationWire struct {
	Name          string `json:"name"`
	Observability string `json:"observability"`
}

type reviewAttemptWire struct {
	AttemptSchema              string                        `json:"attempt_schema"`
	AttemptRef                 string                        `json:"attempt_ref"`
	Role                       string                        `json:"role"`
	TargetRef                  string                        `json:"target_ref"`
	TargetPosition             int                           `json:"target_position"`
	RecoveryInteractionRef     string                        `json:"recovery_interaction_ref,omitempty"`
	ResolvedTarget             catalog.ResolvedTarget        `json:"resolved_target"`
	AssignmentRef              store.ContentRef              `json:"assignment_ref"`
	AssignmentDecisionRef      store.ContentRef              `json:"assignment_decision_ref"`
	RequestRef                 store.ContentRef              `json:"request_ref"`
	ResponseContractRef        store.ContentRef              `json:"response_contract_ref"`
	AssignmentWaveRef          store.ContentRef              `json:"assignment_wave_ref"`
	SamePrefixGroupRef         string                        `json:"same_prefix_group_ref,omitempty"`
	LeaderCallRef              string                        `json:"leader_call_ref,omitempty"`
	PlannedStart               string                        `json:"planned_start"`
	ActualStart                string                        `json:"actual_start"`
	ObservedOffsetFromLeaderMS *int64                        `json:"observed_offset_from_leader_ms,omitempty"`
	ExecutionSource            string                        `json:"execution_source"`
	RoutingSource              string                        `json:"routing_source"`
	SemanticCacheKeyRef        *store.ContentRef             `json:"semantic_cache_key_ref,omitempty"`
	CacheRecordRef             *store.ContentRef             `json:"cache_record_ref,omitempty"`
	CachePublication           string                        `json:"cache_publication,omitempty"`
	ProcessObservationRef      *store.ContentRef             `json:"process_observation_ref,omitempty"`
	WrapperObservationRef      *store.ContentRef             `json:"wrapper_observation_ref,omitempty"`
	ProviderContentRef         *store.ContentRef             `json:"provider_content_ref,omitempty"`
	StructuredValueRef         *store.ContentRef             `json:"structured_value_ref,omitempty"`
	BindingRef                 string                        `json:"binding_ref,omitempty"`
	ContextRef                 string                        `json:"context_ref,omitempty"`
	SemanticPromptRef          string                        `json:"semantic_prompt_ref,omitempty"`
	CanonicalDecoderRef        string                        `json:"canonical_decoder_ref,omitempty"`
	SemanticValidatorRef       string                        `json:"semantic_validator_ref,omitempty"`
	SemanticPolicyRef          string                        `json:"semantic_policy_ref,omitempty"`
	SemanticPolicyContentRef   *store.ContentRef             `json:"semantic_policy_content_ref,omitempty"`
	AdmissionFactRef           *store.ContentRef             `json:"admission_fact_ref,omitempty"`
	ExecutorKind               string                        `json:"executor_kind,omitempty"`
	ProjectionRef              string                        `json:"projection_ref,omitempty"`
	GenerationSchemaSHA256     string                        `json:"generation_schema_sha256,omitempty"`
	GenerationContractRef      *store.ContentRef             `json:"generation_contract_ref,omitempty"`
	GenerationEnforcement      string                        `json:"generation_enforcement,omitempty"`
	GenerationTransformation   *generationTransformationWire `json:"generation_transformation,omitempty"`
	ExecutorGenerationSHA256   string                        `json:"executor_generation_schema_sha256,omitempty"`
	ExecutorGenerationRef      *store.ContentRef             `json:"executor_generation_contract_ref,omitempty"`
	StrictApplied              *bool                         `json:"strict_applied,omitempty"`
	SchemaSHA256               string                        `json:"schema_sha256,omitempty"`
	ToolChoiceMode             string                        `json:"tool_choice_mode,omitempty"`
	PreInferenceFailure        string                        `json:"pre_inference_failure,omitempty"`
	Availability               string                        `json:"availability"`
	ParseStatus                string                        `json:"parse_status"`
	ParseFactRef               store.ContentRef              `json:"parse_fact_ref"`
	FindingCount               int                           `json:"finding_count"`
}
type attemptResult struct {
	Cleanup                      inference.CleanupObservation        `json:"-"`
	CleanupDone                  <-chan inference.CleanupObservation `json:"-"`
	RoleIndex, TargetPosition    int
	Err                          error
	Attempt                      reviewAttemptWire
	Ref                          store.ContentRef
	Parsed                       *review.Response
	Components                   []ArtifactRef
	PreInferenceFailure          string
	RunOutcome, AdmissionOutcome string // admitted process and model-call outcomes for the v2 log producer
}
type operatorResult struct {
	Role                string
	InteractionRef      string
	Ref                 store.ContentRef
	SourceAttemptRefs   []store.ContentRef
	Preparation         string
	DownstreamTargetRef string
	ExactResponseRef    store.ContentRef
	ResponseContractRef store.ContentRef
	StructuredValueRef  store.ContentRef
	ParseFactRef        store.ContentRef
	FindingCount        int
	Parsed              *review.Response
}
type roleResult struct {
	Attempts []attemptResult
	Selected *attemptResult
	Operator *operatorResult
}
type roleResolutionWire struct {
	Role                        string             `json:"role"`
	RequiredByEnabledStages     []string           `json:"required_by_enabled_stages"`
	AttemptRefs                 []store.ContentRef `json:"attempt_refs"`
	SelectionSource             string             `json:"selection_source,omitempty"`
	SelectedAttemptRef          *store.ContentRef  `json:"selected_attempt_ref,omitempty"`
	SelectedTargetRef           string             `json:"selected_target_ref,omitempty"`
	SelectedOperatorResponseRef *store.ContentRef  `json:"selected_operator_response_ref,omitempty"`
	DownstreamTargetRef         string             `json:"downstream_target_ref,omitempty"`
	SelectedResult              string             `json:"selected_result"`
	State                       string             `json:"state"`
}
type frozenPinWire struct {
	Role                string            `json:"role"`
	SelectionSource     string            `json:"selection_source,omitempty"`
	TargetRef           string            `json:"target_ref,omitempty"`
	AttemptRef          *store.ContentRef `json:"attempt_ref,omitempty"`
	DownstreamTargetRef string            `json:"downstream_target_ref,omitempty"`
	OperatorResponseRef *store.ContentRef `json:"operator_response_ref,omitempty"`
}
type reviewRecordWire struct {
	ReviewRecordSchema    string               `json:"review_record_schema"`
	ProfileRef            string               `json:"profile_ref"`
	FocusRef              string               `json:"focus_ref"`
	RoleResolutions       []roleResolutionWire `json:"role_resolutions"`
	RequiredRoles         []string             `json:"required_roles"`
	MinSuccessfulRoles    int                  `json:"min_successful_roles"`
	SelectedCount         int                  `json:"selected_count"`
	ProviderSelectedCount *int                 `json:"provider_selected_count,omitempty"`
	OperatorSelectedCount *int                 `json:"operator_selected_count,omitempty"`
	CompositionSatisfied  bool                 `json:"composition_satisfied"`
	OperatorAuthorityUsed *bool                `json:"operator_authority_used,omitempty"`
	CleanProviderRoster   *bool                `json:"clean_provider_roster,omitempty"`
	RosterFrozen          bool                 `json:"roster_frozen"`
	FrozenRoster          []frozenPinWire      `json:"frozen_roster"`
	NormalizedFindingsRef store.ContentRef     `json:"normalized_findings_ref"`
}
type interactionChoice struct {
	ChoiceRef     string        `json:"choice_ref"`
	Label         string        `json:"label"`
	ResponseValue any           `json:"response_value"`
	EvidenceRefs  []ArtifactRef `json:"evidence_refs"`
}
type reviewCandidateRoleBranch struct {
	RoleID                           string             `json:"role_id"`
	Source                           string             `json:"source"`
	SelectedValueRef                 *store.ContentRef  `json:"selected_value_ref"`
	SelectedTargetRef                string             `json:"selected_target_ref"`
	Attempts                         []store.ContentRef `json:"attempts"`
	RequiredDownstreamProjectionRefs []string           `json:"required_downstream_projection_refs"`
}
type reviewCandidateComposition struct {
	RequiredRoles      []string `json:"required_roles"`
	MinSuccessfulRoles int      `json:"min_successful_roles"`
	SelectedCount      int      `json:"selected_count"`
	UnresolvedCount    int      `json:"unresolved_count"`
	OmittedCount       int      `json:"omitted_count"`
	Coherent           bool     `json:"coherent"`
	ApprovalReady      bool     `json:"approval_ready"`
}
type reviewCandidateWire struct {
	ReviewCandidateSchema      string                      `json:"review_candidate_schema"`
	CandidateRef               string                      `json:"candidate_ref"`
	CandidateRevision          int                         `json:"candidate_revision"`
	PredecessorCandidateRef    *store.ContentRef           `json:"predecessor_candidate_ref"`
	Cause                      string                      `json:"cause"`
	ConfigurationResolutionRef store.ContentRef            `json:"configuration_resolution_ref"`
	RoleBranches               []reviewCandidateRoleBranch `json:"role_branches"`
	Composition                reviewCandidateComposition  `json:"composition"`
	NormalizedPreviewRef       *store.ContentRef           `json:"normalized_preview_ref"`
	ProviderSelectedCount      int                         `json:"provider_selected_count"`
	OperatorSelectedCount      int                         `json:"operator_selected_count"`
	CleanProviderSelection     bool                        `json:"clean_provider_selection"`
}
type reviewControlRoleFact struct {
	RoleID                           string             `json:"role_id"`
	Required                         bool               `json:"required"`
	AutomaticTargetAliases           []string           `json:"automatic_target_aliases"`
	AutomaticTargetRefs              []string           `json:"automatic_target_refs"`
	AssignmentRefs                   []store.ContentRef `json:"assignment_refs"`
	AttemptRefs                      []store.ContentRef `json:"attempt_refs"`
	Source                           string             `json:"source"`
	SelectedValueRef                 *store.ContentRef  `json:"selected_value_ref"`
	SelectedTargetRef                string             `json:"selected_target_ref"`
	CompatibleTargetRefs             []string           `json:"compatible_target_refs"`
	RequiredDownstreamProjectionRefs []string           `json:"required_downstream_projection_refs"`
	AvailableActions                 []string           `json:"available_actions"`
}
type targetSummaryV2 struct {
	TargetRef               string           `json:"target_ref"`
	ClientRef               string           `json:"client_ref"`
	WiringKind              string           `json:"wiring_kind"`
	Provider                string           `json:"provider"`
	Model                   string           `json:"model"`
	API                     string           `json:"api"`
	ReasoningEffort         *string          `json:"reasoning_effort,omitempty"`
	SupportedProjectionRefs []string         `json:"supported_projection_refs"`
	ResolvedTargetRef       store.ContentRef `json:"resolved_target_ref"`
	ResolvedTargetSHA256    string           `json:"resolved_target_sha256"`
}
type reviewControlFactsWire struct {
	FactsSchema                string                     `json:"facts_schema"`
	InteractionRef             string                     `json:"interaction_ref"`
	CurrentCandidateRef        store.ContentRef           `json:"current_candidate_ref"`
	CandidateRevision          int                        `json:"candidate_revision"`
	ConfigurationResolutionRef store.ContentRef           `json:"configuration_resolution_ref"`
	Composition                reviewCandidateComposition `json:"composition"`
	TargetSummaries            []targetSummaryV2          `json:"target_summaries"`
	RoleFacts                  []reviewControlRoleFact    `json:"role_facts"`
	AvailableActions           []string                   `json:"available_actions"`
	ApprovalAvailable          *bool                      `json:"approval_available,omitempty"`
}
type reviewControlBriefWire struct {
	InteractionSchema string `json:"interaction_schema"`
	Label             struct {
		Type   string `json:"type"`
		Number int    `json:"number"`
	} `json:"label"`
	Target struct {
		InteractionRef string `json:"interaction_ref"`
	} `json:"target"`
	StageRef       string                 `json:"stage_ref"`
	FactsSchema    store.ContentRef       `json:"facts_schema"`
	Facts          reviewControlFactsWire `json:"facts"`
	Choices        []interactionChoice    `json:"choices"`
	ResponseSchema store.ContentRef       `json:"response_schema"`
	EvidenceRefs   []ArtifactRef          `json:"evidence_refs"`
	DisplayPrompt  store.ContentRef       `json:"display_prompt"`
}
