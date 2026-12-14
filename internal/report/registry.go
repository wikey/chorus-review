package report

import (
	"encoding/json"
	"strconv"

	"github.com/wikey/chorus-review/internal/store"
)

// refKind classifies a declared reference path.
type refKind int

const (
	refContent                        refKind = iota // value is {blob_ref, byte_length}
	refTyped                                         // value is {artifact_type, content: {blob_ref, byte_length}}
	refString                                        // value is a "sha256:…" string
	refAdmission                                     // value is a model-call admission content ref
	refExecutorRequestV7                             // value is an executor-request-v7 content ref
	refSemanticCacheKeyV7                            // value is a semantic-cache-key-v7 content ref
	refProviderCacheV3                               // value is a provider-cache-v3 content ref
	refExecutorRequestV8                             // value is an executor-request-v8 content ref (same captured wire as v7)
	refCueResponseV2                                 // value is a native accepted cue answer content ref
	refOptionsFrameV2                                // value is an options-frame.v2 content ref
	refFramingOutputV2                               // value is a framing-output.v2 content ref
	refProblemOptionsInputV1                         // value is a problem-options-input.v1 content ref
	refProblemCounselV2                              // value is recorded typed Problem Counsel
	refProblemPresentationRefs                       // value is a whole native Problem presentation brief
	refNativeCueAnswerRefs                           // value is a whole native accepted cue answer
	refImplementationBrief                           // report links a brief without a type field
	refSemanticQuestionsV1                           // value is the recorded questionnaire address
	refSemanticQuestionPresentationV1                // value is the recorded presentation address
	refRawBallotWaveV2                               // value is the complete original ballot wave address
	refRawFindingBallotV2                            // value is one original role ballot address
)

// refDecl declares one reference path within an artifact type. Path segments
// use "[]" to indicate "for each element of the preceding array".
type refDecl struct {
	path []string
	kind refKind
}

// typeRegistry maps exact artifact type → declared reference paths. Sources:
// schemas/*.json (contentRef and typedArtifactRef $defs) and retained Go wire
// types whose string fields carry blob refs without a schema pattern constraint.
// Unknown types are opaque leaves (no entry).
var typeRegistry = map[string][]refDecl{
	"chorus-review.configuration-resolution.v6": {
		{[]string{"bundle_binding_ref"}, refContent},
		{[]string{"selected_target_catalog_ref"}, refContent},
		{[]string{"captured_target_registry_ref"}, refContent},
		{[]string{"effective_profile", "profile_catalog_ref"}, refContent},
		{[]string{"effective_profile", "resolved_profile_ref"}, refContent},
		{[]string{"effective_profile", "persona_prompt_ref"}, refContent},
		{[]string{"effective_profile", "review_prompt_ref"}, refContent},
		{[]string{"effective_focus", "focus_catalog_ref"}, refContent},
		{[]string{"effective_focus", "resolved_focus_ref"}, refContent},
		{[]string{"effective_focus", "focus_prompt_ref"}, refContent},
		{[]string{"resolved_roles", "[]", "role_instruction_ref"}, refContent},
		{[]string{"resolved_targets", "[]", "resolved_target_ref"}, refContent},
		{[]string{"resolved_targets", "[]", "resolved_client_ref"}, refContent},
		{[]string{"review_construction_binding", "persona_prompt_ref"}, refContent},
		{[]string{"review_construction_binding", "focus_prompt_ref"}, refContent},
		{[]string{"review_construction_binding", "review_prompt_ref"}, refContent},
		{[]string{"review_construction_binding", "canonical_review_schema_ref"}, refContent},
		{[]string{"review_construction_binding", "generation_projection_ref"}, refContent},
		{[]string{"review_construction_binding", "response_authority_ref"}, refContent},
		{[]string{"review_construction_binding", "source_presentation_contract_ref"}, refContent},
		{[]string{"review_construction_binding", "plan_support_ref"}, refContent},
		{[]string{"review_construction_binding", "goal_contract_ref"}, refContent},
		{[]string{"review_construction_binding", "project_guidance_ref"}, refContent},
		{[]string{"deliberation_binding", "[]"}, refTyped},
		{[]string{"response_contract_registry", "[]"}, refTyped},
		{[]string{"root_configuration_ref"}, refContent},
		{[]string{"origins", "[]", "content_ref"}, refContent},
		{[]string{"prompt_catalog_ref"}, refContent},
		{[]string{"prompt_bindings", "[]", "prompt_catalog_ref"}, refContent},
		{[]string{"prompt_bindings", "[]", "content"}, refContent},
		{[]string{"review_bundle_ref"}, refContent},
		{[]string{"fixture_execution_binding", "manifest_ref"}, refContent},
		{[]string{"fixture_execution_binding", "target_catalog_ref"}, refContent},
	},
	"chorus-review.disposition-matrix.v1": {
		{[]string{"implementation_brief"}, refContent},
		{[]string{"submission"}, refContent},
	},
	"chorus-review.implementation-disposition-facts.v1": {
		{[]string{"implementation_brief"}, refContent},
	},
	"chorus-review.interaction-brief.v2": {
		{[]string{"display_prompt"}, refContent},
		{[]string{"facts_schema"}, refContent},
		{[]string{"response_schema"}, refContent},
		{[]string{"evidence_refs", "[]"}, refTyped},
		{[]string{"choices", "[]", "evidence_refs", "[]"}, refTyped},
	},
	"chorus-review.plan-support.v1": {
		{[]string{"goal_contract", "contract_ref"}, refContent},
		{[]string{"goal_contract", "document_ref"}, refContent},
		{[]string{"goal_contract", "diagnostics", "[]", "evidence_ref"}, refContent},
		{[]string{"project_guidance", "contract_ref"}, refContent},
		{[]string{"project_guidance", "document_ref"}, refContent},
		{[]string{"project_guidance", "diagnostics", "[]", "evidence_ref"}, refContent},
	},
	"chorus-review.review-attempt.v2": {
		{[]string{"assignment_ref"}, refContent},
		{[]string{"assignment_decision_ref"}, refContent},
		{[]string{"assignment_wave_ref"}, refContent},
		{[]string{"parse_fact_ref"}, refContent},
		{[]string{"process_observation_ref"}, refContent},
		{[]string{"provider_content_ref"}, refContent},
		{[]string{"generation_contract_ref"}, refContent},
		{[]string{"executor_generation_contract_ref"}, refContent},
		{[]string{"request_ref"}, refContent},
		{[]string{"semantic_cache_key_ref"}, refContent},
		{[]string{"cache_record_ref"}, refContent},
		{[]string{"response_contract_ref"}, refContent},
		{[]string{"structured_value_ref"}, refContent},
		{[]string{"semantic_policy_content_ref"}, refContent},
		{[]string{"admission_fact_ref"}, refAdmission},
		{[]string{"wrapper_observation_ref"}, refContent},
	},
	"chorus-review.review-attempt.v3": {
		{[]string{"assignment_ref"}, refContent},
		{[]string{"assignment_decision_ref"}, refContent},
		{[]string{"assignment_wave_ref"}, refContent},
		{[]string{"parse_fact_ref"}, refContent},
		{[]string{"process_observation_ref"}, refContent},
		{[]string{"provider_content_ref"}, refContent},
		{[]string{"generation_contract_ref"}, refContent},
		{[]string{"executor_generation_contract_ref"}, refContent},
		{[]string{"request_ref"}, refExecutorRequestV7},
		{[]string{"semantic_cache_key_ref"}, refSemanticCacheKeyV7},
		{[]string{"cache_record_ref"}, refProviderCacheV3},
		{[]string{"response_contract_ref"}, refContent},
		{[]string{"structured_value_ref"}, refContent},
		{[]string{"semantic_policy_content_ref"}, refContent},
		{[]string{"admission_fact_ref"}, refAdmission},
		{[]string{"wrapper_observation_ref"}, refContent},
	},
	"chorus-review.executor-request.v7": {
		{[]string{"assignment_ref"}, refContent},
		{[]string{"assignment_decision_ref"}, refContent},
		{[]string{"configuration_resolution_ref"}, refContent},
		{[]string{"resolved_target_ref"}, refContent},
		{[]string{"canonical_response_contract_ref"}, refContent},
		{[]string{"generation_projection_ref"}, refContent},
		{[]string{"response_authority_ref"}, refContent},
		{[]string{"construction_input_refs", "[]"}, refTyped},
		{[]string{"fixture_execution_binding", "manifest_ref"}, refContent},
		{[]string{"fixture_execution_binding", "target_catalog_ref"}, refContent},
	},
	"chorus-review.model-call-admission.v1": {
		{[]string{"request_ref"}, refContent},
		{[]string{"designated_content_ref"}, refContent},
		{[]string{"structured_value_ref"}, refContent},
	},
	"chorus-review.semantic-policy.v1": {},
	"chorus-review.review-completion.v1": {
		{[]string{"final_candidate_ref"}, refContent},
	},
	"chorus-review.review-record.v2": {
		{[]string{"configuration_resolution_ref"}, refContent},
		{[]string{"final_candidate_ref"}, refContent},
		{[]string{"approval_answer_ref"}, refContent},
		{[]string{"stop_answer_ref"}, refContent},
		{[]string{"frozen_roster", "[]", "selected_value_ref"}, refContent},
	},
	"chorus-review.assignment-recovery-facts.v1": {
		{[]string{"unresolved_assignment_facts", "[]", "assignment_ref"}, refContent},
		{[]string{"unresolved_assignment_facts", "[]", "source_attempt_refs", "[]"}, refContent},
	},
	"chorus-review.assignment-recovery-response.v1": {
		{[]string{"assignment_actions", "[]", "assignment_ref"}, refContent},
	},
	"chorus-review.terminal-response.v1": {
		{[]string{"evidence_refs", "[]"}, refTyped},
	},
	"chorus-review.terminal-response-facts.v1": {
		{[]string{"implementation_brief"}, refContent},
		{[]string{"matrix"}, refContent},
		{[]string{"submission"}, refContent},
		{[]string{"evidence_refs", "[]"}, refTyped},
	},
	"chorus-review.inference-attempt.v2": {
		{[]string{"assignment_ref"}, refContent},
		{[]string{"cache_record_ref"}, refProviderCacheV3},
		{[]string{"cache_producing_evidence", "[]"}, refTyped},
		{[]string{"assignment_decision_ref"}, refContent},
		{[]string{"assignment_wave_ref"}, refContent},
		{[]string{"parse_fact_ref"}, refContent},
		{[]string{"process_observation_ref"}, refContent},
		{[]string{"provider_content_ref"}, refContent},
		{[]string{"generation_contract_ref"}, refContent},
		{[]string{"executor_generation_contract_ref"}, refContent},
		{[]string{"request_ref"}, refExecutorRequestV7},
		{[]string{"response_contract_ref"}, refContent},
		{[]string{"structured_value_ref"}, refContent},
		{[]string{"semantic_policy_content_ref"}, refContent},
		{[]string{"admission_fact_ref"}, refAdmission},
		{[]string{"wrapper_observation_ref"}, refContent},
	},
	"chorus-review.operator-stage-response.v1": {
		{[]string{"answer_ref"}, refContent}, {[]string{"assignment_ref"}, refContent}, {[]string{"exact_response_ref"}, refContent}, {[]string{"parse_fact_ref"}, refContent}, {[]string{"canonical_response_contract_ref"}, refContent}, {[]string{"structured_value_ref"}, refContent}, {[]string{"admission_fact_ref"}, refAdmission}, {[]string{"source_attempt_refs", "[]"}, refContent},
	},
	"chorus-review.fork-construction.v2": {
		{[]string{"inherited_configuration_resolution_ref"}, refContent},
		{[]string{"inherited_review_bundle_ref"}, refContent},
		{[]string{"inherited_source_content_refs", "[]"}, refContent},
		{[]string{"inherited_bundle_binding_ref"}, refContent},
	},
	"chorus-review.bundle-binding.v1": {{[]string{"manifest_ref"}, refContent}},
	// Go wire-type string blob refs (no sha256 pattern in JSON schema).
	"chorus-review.framing-record.v1": {
		{[]string{"grouping_ref"}, refString},
		{[]string{"selection_ref"}, refString},
		{[]string{"ballot_refs", "[]"}, refString},
	},
	"chorus-review.decision-frame.v1": {
		{[]string{"answer_ref"}, refString},
		{[]string{"framing_record_ref"}, refString},
	},
	"chorus-review.implementation-brief.v1": {
		{[]string{"decision_frame_ref"}, refString},
		{[]string{"context_refs", "[]"}, refString},
	},
	// Fresh v8 roots are traversed from their exact typed step artifacts;
	// nested required evidence cannot become invisible merely because its
	// parent wrapper is readable. Optional refs are followed when present.
	"chorus-review.framing-input.v2": {
		{[]string{"review_context_ref"}, refContent}, {[]string{"review_bundle_ref"}, refContent},
		{[]string{"findings", "[]", "evidence_refs", "[]"}, refContent},
		{[]string{"findings", "[]", "source_refs", "[]"}, refContent},
	},
	"chorus-review.framing-output.v2": {
		{[]string{"framing_input_ref"}, refContent},
		{[]string{"selection_ref"}, refContent},
		{[]string{"configuration_ref"}, refContent},
		{[]string{"portfolio_ref"}, refContent},
	},
	"chorus-review.options-frame.v2": {
		{[]string{"portfolio_ref"}, refContent}, {[]string{"framing_output_ref"}, refFramingOutputV2},
		{[]string{"framing_input_ref"}, refContent}, {[]string{"selection_ref"}, refContent},
		{[]string{"configuration_ref"}, refContent}, {[]string{"accepted_response_ref"}, refContent},
		{[]string{"accepted_answer_ref"}, refCueResponseV2},
		{[]string{"units", "[]", "content_ref"}, refProblemOptionsInputV1}, {[]string{"units", "[]", "source_ref"}, refContent},
	},
	"chorus-review.options-generation-wave.v2": {
		{[]string{"options_frame_ref"}, refContent}, {[]string{"options_input_outcome_ref"}, refContent},
		{[]string{"assignment_wave_ref"}, refContent}, {[]string{"result_refs", "[]"}, refContent},
	},
	"chorus-review.options-generation-result.v2": {
		{[]string{"frame_content_ref"}, refContent}, {[]string{"assignment_ref"}, refContent},
		{[]string{"request_ref"}, refContent}, {[]string{"attempt_ref"}, refContent},
		{[]string{"admission_ref"}, refContent}, {[]string{"selected_value_ref"}, refContent},
		{[]string{"operator_response_ref"}, refContent},
	},
	"chorus-review.options-evaluation-wave.v2": {
		{[]string{"options_frame_ref"}, refContent}, {[]string{"options_input_outcome_ref"}, refContent},
		{[]string{"generation_wave_ref"}, refContent}, {[]string{"assignment_wave_ref"}, refContent},
		{[]string{"result_refs", "[]"}, refContent},
	},
	"chorus-review.options-evaluation-result.v2": {
		{[]string{"frame_content_ref"}, refContent}, {[]string{"peer_candidate_refs", "[]"}, refContent},
		{[]string{"assignment_ref"}, refContent}, {[]string{"request_ref"}, refContent},
		{[]string{"attempt_ref"}, refContent}, {[]string{"admission_ref"}, refContent},
		{[]string{"selected_value_ref"}, refContent}, {[]string{"operator_response_ref"}, refContent},
	},
	"chorus-review.option-choice-outcome.v3": {
		{[]string{"answer_ref"}, refContent}, {[]string{"result_refs", "[]"}, refTyped},
	},
	"chorus-review.implementation-brief.v3": {
		{[]string{"options_frame_ref"}, refOptionsFrameV2}, {[]string{"options_input_outcome_ref"}, refContent},
		{[]string{"choice_presentation_ref"}, refContent}, {[]string{"choice_answer_ref"}, refContent},
		{[]string{"units", "[]", "frame_content_ref"}, refProblemOptionsInputV1},
		{[]string{"units", "[]", "work_frame", "guidance", "[]", "counsel_refs", "[]", "contribution_ref"}, refContent},
		{[]string{"units", "[]", "work_frame", "exclusions", "[]", "counsel_refs", "[]", "contribution_ref"}, refContent},
	},
	"chorus-review.option-choice-outcome.v4": {
		{[]string{"answer_ref"}, refCueResponseV2}, {[]string{"result_refs", "[]"}, refTyped},
	},
	"chorus-review.implementation-brief.v4": {
		{[]string{"options_frame_ref"}, refOptionsFrameV2}, {[]string{"options_input_outcome_ref"}, refContent},
		{[]string{"choice_presentation_ref"}, refContent}, {[]string{"choice_answer_ref"}, refCueResponseV2},
		{[]string{"units", "[]", "frame_content_ref"}, refProblemOptionsInputV1},
		{[]string{"units", "[]", "origin", "options_input_answer_ref"}, refCueResponseV2},
		{[]string{"units", "[]", "origin", "choice_answer_ref"}, refCueResponseV2},
		{[]string{"units", "[]", "origin", "generation_result_ref"}, refContent},
		{[]string{"units", "[]", "origin", "selected_value_ref"}, refContent},
		{[]string{"units", "[]", "origin", "assignment_ref"}, refContent},
		{[]string{"units", "[]", "origin", "operator_response_ref"}, refContent},
		{[]string{"units", "[]", "origin", "evaluation_result_refs", "[]"}, refContent},
		{[]string{"units", "[]", "work_frame", "guidance", "[]", "counsel_refs", "[]", "contribution_ref"}, refContent},
		{[]string{"units", "[]", "work_frame", "exclusions", "[]", "counsel_refs", "[]", "contribution_ref"}, refContent},
	},
	// The factual report preserves explicit failed, partial and absent proof;
	// citations remain readable or section-attributed unavailable evidence.
	"chorus-review.implementation-report.v2": {
		{[]string{"implementation_brief_ref"}, refImplementationBrief},
		{[]string{"presentation_ref"}, refContent},
		{[]string{"answer_ref"}, refContent},
		{[]string{"report", "obligations", "[]", "evidence", "evidence_refs", "[]"}, refTyped},
		{[]string{"report", "original_risks", "[]", "evidence", "evidence_refs", "[]"}, refTyped},
		{[]string{"report", "original_risks", "[]", "acceptance_decision_evidence", "[]"}, refTyped},
		{[]string{"report", "new_risks", "[]", "evidence", "evidence_refs", "[]"}, refTyped},
		{[]string{"report", "new_risks", "[]", "acceptance_decision_evidence", "[]"}, refTyped},
	},
	// Native Problem provenance graph (Spec051). The typed portfolio, inputs,
	// presentations and outcomes are declared parents with explicit child
	// targets; the accepted cue answer and the presentations use whole-object
	// projections that read their recorded origin/response/contribution
	// discriminators. Nothing guesses or validates a payload schema: original
	// payloads that are intentionally bare stay opaque raw sources, and the
	// v8 executor request shares the captured v7 wire.
	"chorus-review.problem-portfolio.v1": {},
	"chorus-review.problem-options-input.v1": {
		{[]string{"guidance", "[]", "counsel_refs", "[]", "contribution_ref"}, refContent},
		{[]string{"exclusions", "[]", "counsel_refs", "[]", "contribution_ref"}, refContent},
	},
	"chorus-review.problem-portfolio-brief.v1": {
		{[]string{"display_prompt"}, refContent},
		{[]string{"response_schema"}, refContent},
		{[]string{}, refProblemPresentationRefs},
	},
	"chorus-review.problem-options-input-brief.v1": {
		{[]string{"framing_output_ref"}, refFramingOutputV2},
		{[]string{"presented_work_ref"}, refContent},
		{[]string{"display_prompt"}, refContent},
		{[]string{"response_schema"}, refContent},
		{[]string{}, refProblemPresentationRefs},
	},
	"chorus-review.problem-options-input-outcome.v1": {
		{[]string{"answer_ref"}, refCueResponseV2}, {[]string{"result_refs", "[]"}, refTyped},
	},
	"chorus-review.problem-portfolio-outcome.v1": {
		{[]string{"facts_ref"}, refContent},
		{[]string{"response_ref"}, refCueResponseV2},
		{[]string{"result_refs", "[]"}, refContent},
	},
	"chorus-review.cue-response.v2": {
		{[]string{}, refNativeCueAnswerRefs},
	},
	"chorus-review.problem-counsel.v2": {
		{[]string{"perspective", "support_refs", "[]", "content_ref"}, refContent},
		{[]string{"items", "[]", "support_refs", "[]", "content_ref"}, refContent},
		{[]string{"items", "[]", "advice", "[]", "support_refs", "[]", "content_ref"}, refContent},
	},
	"chorus-review.semantic-framing-questions.v1": {
		{[]string{"questions", "[]", "support_refs", "[]", "content_ref"}, refContent},
		{[]string{"questions", "[]", "role_positions", "[]", "ballot_refs", "[]"}, refRawFindingBallotV2},
	},
	"chorus-review.semantic-question-presentation.v1": {
		{[]string{"questionnaire_ref"}, refSemanticQuestionsV1},
		{[]string{"ballot_wave_ref"}, refRawBallotWaveV2},
	},
	"chorus-review.semantic-answer-packet.v1": {
		{[]string{"questionnaire_ref"}, refSemanticQuestionsV1},
	},
	"chorus-review.semantic-question-outcome.v1": {
		{[]string{"presentation_ref"}, refSemanticQuestionPresentationV1},
		{[]string{"answer_ref"}, refCueResponseV2},
		{[]string{"result_refs", "[]"}, refTyped},
	},
	"chorus-review.framing-questions-brief.v1": {
		{[]string{"display_prompt"}, refContent},
		{[]string{"response_schema"}, refContent},
		{[]string{"facts", "questionnaire_ref"}, refSemanticQuestionsV1},
		{[]string{"facts", "ballot_wave_ref"}, refRawBallotWaveV2},
	},
	"chorus-review.raw-ballot-wave.v2": {
		{[]string{"selected_input_ref"}, refContent},
		{[]string{"selection_ref"}, refContent},
		{[]string{"approved_roster_ref"}, refContent},
		{[]string{"assignment_wave_ref"}, refContent},
		{[]string{"ballot_refs", "[]"}, refRawFindingBallotV2},
		{[]string{"response_refs", "[]"}, refContent},
		{[]string{"assignment_refs", "[]"}, refContent},
		{[]string{"attempt_refs", "[]"}, refContent},
		{[]string{"admission_refs", "[]"}, refAdmission},
	},
	"chorus-review.raw-finding-ballot.v2": {
		{[]string{"selected_input_ref"}, refContent},
		{[]string{"selection_ref"}, refContent},
		{[]string{"approved_roster_ref"}, refContent},
		{[]string{"assignment_ref"}, refContent},
		{[]string{"request_ref"}, refExecutorRequestV8},
		{[]string{"attempt_ref"}, refContent},
		{[]string{"admission_ref"}, refAdmission},
		{[]string{"response_ref"}, refContent},
	},
	"chorus-review.counsel-wave.v1": {
		{[]string{"questions_facts_ref"}, refContent},
		{[]string{"answer_packet_ref"}, refContent},
		{[]string{"approved_roster_ref"}, refContent},
		{[]string{"assignment_wave_ref"}, refContent},
		{[]string{"roles", "[]", "assignment_ref"}, refContent},
		{[]string{"roles", "[]", "request_ref"}, refExecutorRequestV8},
		{[]string{"roles", "[]", "attempt_ref"}, refContent},
		{[]string{"roles", "[]", "admission_ref"}, refAdmission},
		{[]string{"roles", "[]", "response_ref"}, refProblemCounselV2},
	},
	"chorus-review.executor-request.v8": {
		{[]string{"assignment_ref"}, refContent},
		{[]string{"assignment_decision_ref"}, refContent},
		{[]string{"configuration_resolution_ref"}, refContent},
		{[]string{"resolved_target_ref"}, refContent},
		{[]string{"canonical_response_contract_ref"}, refContent},
		{[]string{"generation_projection_ref"}, refContent},
		{[]string{"response_authority_ref"}, refContent},
		{[]string{"construction_input_refs", "[]"}, refTyped},
		{[]string{"fixture_execution_binding", "manifest_ref"}, refContent},
		{[]string{"fixture_execution_binding", "target_catalog_ref"}, refContent},
	},
	"chorus-review.option-choice.v1": {
		{[]string{"answer_ref"}, refString},
	},
	"chorus-review.inference-observation.v1": {
		{[]string{"event_stream"}, refContent},
		{[]string{"provider_content"}, refContent},
	},
	"chorus-review.inference-process.v2": {},
	"chorus-review.inference-observation.v2": {
		{[]string{"provider_content"}, refContent},
	},
	// Registered opaque leaves (traversed for semantic refs, no content refs).
	"chorus-review.assignment.v1": {
		{[]string{"configuration_resolution_ref"}, refContent},
		{[]string{"construction_input_refs", "[]"}, refTyped},
		{[]string{"role_instruction_ref"}, refContent},
		{[]string{"canonical_response_contract_ref"}, refContent},
		{[]string{"generation_projection_ref"}, refContent},
	},
	"chorus-review.parallel-call-plan.v1": {
		{[]string{"assignment_wave_ref"}, refContent},
		{[]string{"batches", "[]", "calls", "[]", "assignment_ref"}, refContent},
	},
	"chorus-review.assignment-wave.v1":     {{[]string{"assignment_refs", "[]"}, refContent}},
	"chorus-review.assignment-decision.v1": {{[]string{"assignment_ref"}, refContent}, {[]string{"predecessor_assignment_ref"}, refContent}, {[]string{"answer_ref"}, refContent}, {[]string{"operator_input_ref"}, refContent}},
	"chorus-review.review-candidate.v1": {
		{[]string{"configuration_resolution_ref"}, refContent},
		{[]string{"predecessor_candidate_ref"}, refContent},
		{[]string{"normalized_preview_ref"}, refContent},
		{[]string{"role_branches", "[]", "attempts", "[]"}, refContent},
		{[]string{"role_branches", "[]", "selected_value_ref"}, refContent},
	},
	"chorus-review.review-control-facts.v2":       {{[]string{"current_candidate_ref"}, refContent}},
	"chorus-review.review-control-facts.v3":       {{[]string{"current_candidate_ref"}, refContent}},
	"chorus-review.review-control-response.v1":    {{[]string{"candidate_ref"}, refContent}},
	"chorus-review.normalized-findings.v1":        {},
	"chorus-review.operator-response-content.v1":  {},
	"chorus-review.review-parse-fact.v1":          {},
	"chorus-review.review-structured-value.v1":    {},
	"chorus-review.grouping.v1":                   {},
	"chorus-review.framing-selection.v1":          {},
	"chorus-review.framing-ballot.v1":             {},
	"chorus-review.dimension-brief.v1":            {},
	"chorus-review.options-record.v1":             {},
	"chorus-review.target-catalog.v4":             {},
	"chorus-review.client-launch-profile.v2":      {},
	"chorus-review.model-call-context-binding.v2": {},
}

// semanticRefRegistry maps exact artifact type → schema-declared fields that
// carry durable semantic refs (non-blob identifiers like stable_finding_ref).
// Paths use "[]" for array iteration, same convention as refDecl.path.
var semanticRefRegistry = map[string][]refDecl{
	"chorus-review.normalized-findings.v1": {
		{[]string{"findings", "[]", "stable_finding_ref"}, refSemantic},
	},
	"chorus-review.implementation-brief.v1": {
		{[]string{"implementation_brief_ref"}, refSemantic},
		{[]string{"elements", "[]", "element_ref"}, refSemantic},
	},
	"chorus-review.disposition-matrix.v1": {
		{[]string{"implementation_brief_ref"}, refSemantic},
		{[]string{"elements", "[]", "element_ref"}, refSemantic},
	},
	"chorus-review.interaction-brief.v2": {
		{[]string{"target", "interaction_ref"}, refSemantic},
	},
	"chorus-review.options-record.v1": {
		{[]string{"group_ref"}, refSemantic},
		{[]string{"candidates", "[]", "candidate", "candidate_ref"}, refSemantic},
	},
	"chorus-review.option-choice.v1": {
		{[]string{"option_choice_ref"}, refSemantic},
		{[]string{"group_ref"}, refSemantic},
	},
	"chorus-review.review-attempt.v2": {
		{[]string{"attempt_ref"}, refSemantic},
	},
	"chorus-review.review-attempt.v3": {
		{[]string{"attempt_ref"}, refSemantic},
	},
	"chorus-review.inference-attempt.v2": {
		{[]string{"attempt_ref"}, refSemantic},
	},
	"chorus-review.framing-record.v1": {
		// grouping_ref and selection_ref are blob refs, not semantic.
	},
	"chorus-review.decision-frame.v1": {
		{[]string{"frame_groups", "[]", "group_ref"}, refSemantic},
	},
	"chorus-review.framing-selection.v1": {
		// No durable semantic ref fields.
	},
	"chorus-review.grouping.v1": {
		{[]string{"units", "[]", "unit_ref"}, refSemantic},
	},
	"chorus-review.semantic-framing-questions.v1": {
		{[]string{"questions", "[]", "question_ref"}, refSemantic},
		{[]string{"questions", "[]", "finding_refs", "[]"}, refSemantic},
		{[]string{"questions", "[]", "offered_outcomes", "[]", "outcome_ref"}, refSemantic},
		{[]string{"questions", "[]", "dependencies", "[]", "question_ref"}, refSemantic},
	},
	"chorus-review.semantic-question-presentation.v1": {
		{[]string{"presented_question_refs", "[]"}, refSemantic},
	},
	"chorus-review.semantic-answer-packet.v1": {
		{[]string{"presented_question_refs", "[]"}, refSemantic},
		{[]string{"answers", "[]", "question_ref"}, refSemantic},
	},
	"chorus-review.framing-questions-brief.v1": {
		{[]string{"facts", "presented_question_refs", "[]"}, refSemantic},
	},
	// Native Problem semantic identities (Spec051). The typed portfolio and
	// input values and their Brief/cue-embedded copies carry the same durable
	// operator identities; counsel_refs item_ref is the presented item
	// identity of the operator's provenance pair. Text answers carry their
	// recorded question identities alongside these Problem projections.
	"chorus-review.problem-portfolio.v1": {
		{[]string{"problems", "[]", "problem_ref"}, refSemantic},
		{[]string{"problems", "[]", "finding_refs", "[]"}, refSemantic},
	},
	"chorus-review.problem-options-input.v1": {
		{[]string{"problem", "problem_ref"}, refSemantic},
		{[]string{"problem", "finding_refs", "[]"}, refSemantic},
		{[]string{"guidance", "[]", "guidance_ref"}, refSemantic},
		{[]string{"guidance", "[]", "problem_ref"}, refSemantic},
		{[]string{"guidance", "[]", "counsel_refs", "[]", "item_ref"}, refSemantic},
		{[]string{"exclusions", "[]", "exclusion_ref"}, refSemantic},
		{[]string{"exclusions", "[]", "problem_ref"}, refSemantic},
		{[]string{"exclusions", "[]", "counsel_refs", "[]", "item_ref"}, refSemantic},
	},
	"chorus-review.implementation-brief.v3": {
		{[]string{"units", "[]", "unit_ref"}, refSemantic},
		{[]string{"units", "[]", "work_frame", "problem", "problem_ref"}, refSemantic},
		{[]string{"units", "[]", "work_frame", "problem", "finding_refs", "[]"}, refSemantic},
		{[]string{"units", "[]", "work_frame", "guidance", "[]", "guidance_ref"}, refSemantic},
		{[]string{"units", "[]", "work_frame", "guidance", "[]", "problem_ref"}, refSemantic},
		{[]string{"units", "[]", "work_frame", "guidance", "[]", "counsel_refs", "[]", "item_ref"}, refSemantic},
		{[]string{"units", "[]", "work_frame", "exclusions", "[]", "exclusion_ref"}, refSemantic},
		{[]string{"units", "[]", "work_frame", "exclusions", "[]", "problem_ref"}, refSemantic},
		{[]string{"units", "[]", "work_frame", "exclusions", "[]", "counsel_refs", "[]", "item_ref"}, refSemantic},
	},
	"chorus-review.cue-response.v2": {
		{[]string{"inputs", "[]", "problem", "problem_ref"}, refSemantic},
		{[]string{"inputs", "[]", "problem", "finding_refs", "[]"}, refSemantic},
		{[]string{"inputs", "[]", "guidance", "[]", "guidance_ref"}, refSemantic},
		{[]string{"inputs", "[]", "guidance", "[]", "problem_ref"}, refSemantic},
		{[]string{"inputs", "[]", "guidance", "[]", "counsel_refs", "[]", "item_ref"}, refSemantic},
		{[]string{"inputs", "[]", "exclusions", "[]", "exclusion_ref"}, refSemantic},
		{[]string{"inputs", "[]", "exclusions", "[]", "problem_ref"}, refSemantic},
		{[]string{"inputs", "[]", "exclusions", "[]", "counsel_refs", "[]", "item_ref"}, refSemantic},
		{[]string{"chosen_answers", "[]", "problem", "problem_ref"}, refSemantic},
		{[]string{"chosen_answers", "[]", "problem", "finding_refs", "[]"}, refSemantic},
		{[]string{"problem_portfolio", "problems", "[]", "problem_ref"}, refSemantic},
		{[]string{"problem_portfolio", "problems", "[]", "finding_refs", "[]"}, refSemantic},
		{[]string{"response", "answers", "[]", "question_ref"}, refSemantic},
	},
}

const refSemantic refKind = 99 // sentinel for semantic-ref extraction

// registeredArtifactType reports whether the type has a registry entry and
// should be traversed for nested content refs.
func registeredArtifactType(kind string) bool {
	_, ok := typeRegistry[kind]
	return ok
}

// declaredRefsForType extracts nested references from object using the
// type-keyed registry.  Returns refs in first-observed order.
func declaredRefsForType(artifactType string, object map[string]any, resolver BlobReader) []nestedRef {
	decls, ok := typeRegistry[artifactType]
	if !ok {
		return nil
	}
	var out []nestedRef
	seen := map[string]bool{}
	add := func(kind string, ref store.ContentRef) {
		identity := kind + "\x00" + ref.BlobRef + "\x00" + strconv.FormatInt(ref.ByteLength, 10)
		if ref.BlobRef == "" || seen[identity] {
			return
		}
		seen[identity] = true
		out = append(out, nestedRef{kind, ref})
	}
	for _, decl := range decls {
		for _, nr := range navigatePath(object, decl.path, decl.kind, resolver) {
			add(nr.kind, nr.ref)
		}
	}
	return out
}

func navigatePath(value any, path []string, kind refKind, resolver BlobReader) []nestedRef {
	if len(path) == 0 {
		return extractRefFromValue(value, kind, resolver)
	}
	segment := path[0]
	rest := path[1:]
	if segment == "[]" {
		var out []nestedRef
		for _, elem := range array(value) {
			out = append(out, navigatePath(elem, rest, kind, resolver)...)
		}
		return out
	}
	obj := objectMap(value)
	if obj == nil {
		return nil
	}
	return navigatePath(obj[segment], rest, kind, resolver)
}

func extractRefFromValue(value any, kind refKind, resolver BlobReader) []nestedRef {
	switch kind {
	case refContent:
		if ref, ok := parseContentRef(value); ok {
			return []nestedRef{{"chorus-review.referenced-evidence.v1", ref}}
		}
	case refAdmission:
		if ref, ok := parseContentRef(value); ok {
			return []nestedRef{{"chorus-review.model-call-admission.v1", ref}}
		}
	case refTyped:
		typed, ok := value.(map[string]any)
		if !ok {
			return nil
		}
		atype := stringValue(typed["artifact_type"])
		if ref, ok := parseContentRef(typed["content"]); ok && atype != "" {
			return []nestedRef{{atype, ref}}
		}
	case refString:
		if ref, ok := resolveStringRef(value, resolver); ok {
			return []nestedRef{{"chorus-review.referenced-evidence.v1", ref}}
		}
	case refExecutorRequestV7, refSemanticCacheKeyV7, refProviderCacheV3:
		ref, ok := parseContentRef(value)
		if !ok {
			return nil
		}
		artifactType := map[refKind]string{
			refExecutorRequestV7:  "chorus-review.executor-request.v7",
			refSemanticCacheKeyV7: "chorus-review.semantic-cache-key.v7",
			refProviderCacheV3:    "chorus-review.provider-cache.v3",
		}[kind]
		return []nestedRef{{artifactType, ref}}
	case refExecutorRequestV8, refCueResponseV2, refOptionsFrameV2, refFramingOutputV2, refProblemOptionsInputV1, refProblemCounselV2, refSemanticQuestionsV1, refSemanticQuestionPresentationV1, refRawBallotWaveV2, refRawFindingBallotV2:
		ref, ok := parseContentRef(value)
		if !ok {
			return nil
		}
		artifactType := map[refKind]string{
			refExecutorRequestV8:              "chorus-review.executor-request.v8",
			refCueResponseV2:                  "chorus-review.cue-response.v2",
			refOptionsFrameV2:                 "chorus-review.options-frame.v2",
			refFramingOutputV2:                "chorus-review.framing-output.v2",
			refProblemOptionsInputV1:          "chorus-review.problem-options-input.v1",
			refProblemCounselV2:               "chorus-review.problem-counsel.v2",
			refSemanticQuestionsV1:            "chorus-review.semantic-framing-questions.v1",
			refSemanticQuestionPresentationV1: "chorus-review.semantic-question-presentation.v1",
			refRawBallotWaveV2:                "chorus-review.raw-ballot-wave.v2",
			refRawFindingBallotV2:             "chorus-review.raw-finding-ballot.v2",
		}[kind]
		return []nestedRef{{artifactType, ref}}
	case refImplementationBrief:
		if ref, ok := parseContentRef(value); ok {
			kind := "chorus-review.referenced-evidence.v1"
			if resolver != nil {
				var header struct {
					Schema string `json:"implementation_brief_schema"`
				}
				if data, err := resolver.ReadBlob(ref); err == nil && json.Unmarshal(data, &header) == nil {
					switch header.Schema {
					case "chorus-review.implementation-brief.v3", "chorus-review.implementation-brief.v4":
						kind = header.Schema
					}
				}
			}
			return []nestedRef{{kind, ref}}
		}
	case refProblemPresentationRefs:
		return problemPresentationRefs(value)
	case refNativeCueAnswerRefs:
		return nativeCueAnswerRefs(value)
	case refSemantic:
		s := stringValue(value)
		if s != "" {
			return []nestedRef{{s, store.ContentRef{}}}
		}
	}
	return nil
}

// problemOriginRootType identifies the recorded Counsel wave.
// Unknown origin discriminators stay opaque.
func problemOriginRootType(origin string) (string, bool) {
	switch origin {
	case "counsel_wave":
		return "chorus-review.counsel-wave.v1", true
	}
	return "", false
}

// problemContributionType identifies the recorded Counsel admission,
// not its bare payload. Unknown contribution kinds stay opaque.
func problemContributionType(kind string) (string, bool) {
	switch kind {
	case "counsel":
		return "chorus-review.model-call-admission.v1", true
	}
	return "", false
}

// problemContributionLinks projects one presented original contribution's
// recorded evidence identity and the original payload locations that keep
// the actual original bytes reachable. Counsel's recorded kind identifies its
// typed payload and support locations. Other payloads remain opaque. This
// traversal neither discovers nor validates a response schema.
func problemContributionLinks(contribution map[string]any) []nestedRef {
	var out []nestedRef
	link := func(kind string, value any) {
		if ref, ok := parseContentRef(value); ok {
			out = append(out, nestedRef{kind, ref})
		}
	}
	if ref, ok := parseContentRef(contribution["contribution_ref"]); ok {
		if kind, known := problemContributionType(stringValue(contribution["kind"])); known {
			out = append(out, nestedRef{kind, ref})
		} else {
			out = append(out, nestedRef{"chorus-review.referenced-evidence.v1", ref})
		}
	}
	payloadKind := "chorus-review.referenced-evidence.v1"
	if stringValue(contribution["kind"]) == "counsel" {
		payloadKind = "chorus-review.problem-counsel.v2"
	}
	link(payloadKind, contribution["payload_ref"])
	for _, location := range []string{"strategy_origin", "count_rationale_origin"} {
		link("chorus-review.referenced-evidence.v1", objectMap(contribution[location])["payload_ref"])
	}
	for _, field := range []string{"problem_origins", "items"} {
		for _, raw := range array(contribution[field]) {
			link("chorus-review.referenced-evidence.v1", objectMap(objectMap(raw)["location"])["payload_ref"])
		}
	}
	// Bundle view locations keep each proposed bundle's rationale,
	// boundaries and identity reachable from the recorded presentation; the
	// members stay attributable to their own item entries above.
	for _, raw := range array(contribution["bundles"]) {
		bundle := objectMap(raw)
		for _, location := range []string{"rationale", "boundaries", "location"} {
			link("chorus-review.referenced-evidence.v1", objectMap(bundle[location])["payload_ref"])
		}
	}
	return out
}

// problemPresentationRefs projects one whole native Problem presentation
// brief: the recorded origin root (typed by the recorded origin) and every
// presented original contribution. Unknown discriminators keep the bytes as
// opaque evidence instead of losing them or guessing a schema.
func problemPresentationRefs(value any) []nestedRef {
	object := objectMap(value)
	if object == nil {
		return nil
	}
	var out []nestedRef
	if ref, ok := parseContentRef(object["origin_root"]); ok {
		if kind, known := problemOriginRootType(stringValue(object["origin"])); known {
			out = append(out, nestedRef{kind, ref})
		} else {
			out = append(out, nestedRef{"chorus-review.referenced-evidence.v1", ref})
		}
	}
	for _, raw := range array(object["contributions"]) {
		contribution := objectMap(raw)
		if contribution == nil {
			continue
		}
		out = append(out, problemContributionLinks(contribution)...)
	}
	return out
}

// nativeCueAnswerRefs follows the roots recorded by a Problem answer. Its
// response discriminator identifies the presentation type. Other cue families
// keep their existing reference declarations.
func nativeCueAnswerRefs(value any) []nestedRef {
	object := objectMap(value)
	var presentationKind string
	switch stringValue(objectMap(object["response"])["response_schema"]) {
	case "chorus-review.framing-text-answers.v1":
		return extractRefFromValue(objectMap(object["response"])["questionnaire_ref"], refSemanticQuestionsV1, nil)
	case "chorus-review.problem-portfolio-response.v1":
		presentationKind = "chorus-review.problem-portfolio-brief.v1"
	case "chorus-review.problem-options-input-response.v1", "chorus-review.problem-options-input-response.v2":
		presentationKind = "chorus-review.problem-options-input-brief.v1"
	default:
		return nil
	}
	var out []nestedRef
	if ref, ok := parseContentRef(object["origin_root"]); ok {
		if kind, known := problemOriginRootType(stringValue(object["origin"])); known {
			out = append(out, nestedRef{kind, ref})
		} else {
			out = append(out, nestedRef{"chorus-review.referenced-evidence.v1", ref})
		}
	}
	if ref, ok := parseContentRef(object["presentation_ref"]); ok {
		out = append(out, nestedRef{presentationKind, ref})
	}
	for _, raw := range array(object["inputs"]) {
		input := objectMap(raw)
		if input == nil {
			continue
		}
		for _, group := range []string{"guidance", "exclusions"} {
			for _, entryRaw := range array(input[group]) {
				for _, pairRaw := range array(objectMap(entryRaw)["counsel_refs"]) {
					if ref, ok := parseContentRef(objectMap(pairRaw)["contribution_ref"]); ok {
						out = append(out, nestedRef{"chorus-review.referenced-evidence.v1", ref})
					}
				}
			}
		}
	}
	return out
}

// semanticRefsForType extracts durable semantic ref strings from object using
// the semantic-ref registry.
func semanticRefsForType(artifactType string, object map[string]any) []string {
	if artifactType == "chorus-review.cue-response.v2" {
		switch stringValue(objectMap(object["response"])["response_schema"]) {
		case "chorus-review.problem-portfolio-response.v1", "chorus-review.problem-options-input-response.v1", "chorus-review.problem-options-input-response.v2", "chorus-review.framing-text-answers.v1":
		default:
			return nil
		}
	}
	// The v4 brief retains the v3 work-frame identities; origins are
	// separate from the Problem and Counsel identities indexed here.
	if artifactType == "chorus-review.implementation-brief.v4" {
		artifactType = "chorus-review.implementation-brief.v3"
	}
	decls, ok := semanticRefRegistry[artifactType]
	if !ok {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, decl := range decls {
		for _, nr := range navigatePath(object, decl.path, refSemantic, nil) {
			if nr.kind != "" && !seen[nr.kind] {
				seen[nr.kind] = true
				out = append(out, nr.kind)
			}
		}
	}
	return out
}

// ensure strings import is used (for future path parsing if needed)
