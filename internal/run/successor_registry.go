package run

// SuccessorArtifactRegistration is the closed active generation inventory. Host
// command and result intentionally share one artifact identity but have distinct
// direction-specific schemas.
type SuccessorArtifactRegistration struct {
	Name         string
	ArtifactType string
	Schema       string
}

var SuccessorArtifacts = []SuccessorArtifactRegistration{
	{"TargetCatalogV4", "chorus-review.target-catalog.v4", "target-catalog-v4.schema.json"},
	{"ConfigurationResolutionV6", ConfigurationResolutionArtifactV6, "configuration-resolution-v6.schema.json"},
	{"StateV5", StateSchemaV5, "state-v5.schema.json"},
	{"ExecutorRequestV7", "chorus-review.executor-request.v7", "executor-request-v7.schema.json"},
	{"ClientLaunchProfileV2", "chorus-review.client-launch-profile.v2", "client-launch-profile-v2.schema.json"},
	{"ModelCallContextBindingV2", "chorus-review.model-call-context-binding.v2", "model-call-context-binding-v2.schema.json"},
	{"ModelCallAdmissionV1", ModelCallAdmissionArtifactV1, "model-call-admission-v1.schema.json"},
	{"CueResponseV2", "chorus-review.cue-response.v2", "cue-response-v2.schema.json"},
	{"InteractionBriefV2", InteractionBriefArtifactV2, "interaction-brief-v2.schema.json"},
	{"AssignmentRecoveryFactsV1", "chorus-review.assignment-recovery-facts.v1", "assignment-recovery-facts-v1.schema.json"},
	{"AssignmentRecoveryFactsV2", scopedAssignmentRecoveryFacts, "assignment-recovery-facts-v2.schema.json"},
	{"AssignmentRecoveryResponseV1", "chorus-review.assignment-recovery-response.v1", "assignment-recovery-response-v1.schema.json"},
	{"AssignmentRecoveryResponseV2", scopedAssignmentRecoveryResponse, "assignment-recovery-response-v2.schema.json"},
	{"OnwardOverlapFactsV1", nativeOnwardFactsSchema, "onward-overlap-facts-v1.schema.json"},
	{"OnwardOverlapFactsV2", nativeOnwardCatalogFactsSchema, "onward-overlap-facts-v2.schema.json"},
	{"OnwardOverlapResponseV1", nativeOnwardResponseSchema, "onward-overlap-response-v1.schema.json"},
	{"ReviewControlFactsV1", ReviewControlFactsArtifactV1, "review-control-facts-v2.schema.json"},
	{"ReviewControlResponseV1", ReviewControlResponseV1, "review-control-response-v1.schema.json"},
	{"ReviewControlFactsV3", ReviewControlFactsArtifactV3, "review-control-facts-v3.schema.json"},
	{"ReviewControlResponseV2", ReviewControlResponseV2, "review-control-response-v2.schema.json"},
	{"AssignmentV1", AssignmentArtifactV1, "assignment-v1.schema.json"},
	{"AssignmentWaveV1", AssignmentWaveArtifactV1, "assignment-wave-v1.schema.json"},
	{"ParallelCallPlanV1", ParallelCallPlanArtifactV1, "parallel-call-plan-v1.schema.json"},
	{"AssignmentDecisionV1", AssignmentDecisionArtifactV1, "assignment-decision-v1.schema.json"},
	{"OperatorStageResponseV1", "chorus-review.operator-stage-response.v1", "operator-stage-response-v1.schema.json"},
	{"ReviewCandidateV1", ReviewCandidateArtifactV1, "review-candidate-v1.schema.json"},
	{"ReviewRecordV2", "chorus-review.review-record.v2", "review-record-v2.schema.json"},
	{"ForkConstructionV2", ForkConstructionArtifactV2, "fork-construction-v2.schema.json"},
	{"ReviewAttemptV3", ReviewAttemptArtifactV3, "review-attempt-v3.schema.json"},
	{"InferenceProcessV2", InferenceProcessArtifactV2, "inference-process-v2.schema.json"},
	{"InferenceObservationV2", InferenceObservationArtifactV2, "inference-observation-v2.schema.json"},
	{"ArchiveManifestV3", "chorus-review.archive-manifest.v3", "archive-manifest-v3.schema.json"},
}
