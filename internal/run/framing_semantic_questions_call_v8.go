package run

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

type semanticQuestionCallV8 struct {
	call       stageCall
	envelope   request.ExecutorRequestV8
	wire       []byte
	requestRef store.ContentRef
}

// Call construction records operands. The native log/executor owns dispatch permission.
func prepareSemanticQuestionCallV8(reader *store.Store, state State, resolution ConfigurationResolutionV8, operands semanticQuestionOperandsV8, principal ballotRoleAuthorityV8, number int, capturedDecision *store.ContentRef) (semanticQuestionCallV8, error) {
	prepared, err := prepareSemanticQuestionCallBytesV8(reader, state, resolution, operands, principal, number, capturedDecision)
	if err != nil {
		return semanticQuestionCallV8{}, err
	}
	for _, blob := range prepared.Blobs {
		ref, err := reader.PutBlob(blob.Wire)
		if err != nil {
			return semanticQuestionCallV8{}, err
		}
		if ref != blob.Ref {
			return semanticQuestionCallV8{}, errors.New("prepared Questions call changed its address")
		}
	}
	return prepared.Work, nil
}

type preparedSemanticQuestionCallV8 struct {
	Work  semanticQuestionCallV8
	Blobs []wavePreparedBlob
}

func prepareSemanticQuestionCallBytesV8(reader *store.Store, state State, resolution ConfigurationResolutionV8, operands semanticQuestionOperandsV8, principal ballotRoleAuthorityV8, number int, capturedDecision *store.ContentRef) (preparedSemanticQuestionCallV8, error) {
	fail := func(err error) (preparedSemanticQuestionCallV8, error) { return preparedSemanticQuestionCallV8{}, err }
	blobs := []wavePreparedBlob{}
	if number < 1 {
		return fail(errors.New("Questions call lacks its new assignment identity"))
	}
	canonicalRef, canonical, err := capturedForwardSchema(reader, resolution, "semantic-framing-questions-v1")
	if err != nil {
		return fail(err)
	}
	projectionRef, projection, err := capturedForwardSchema(reader, resolution, "semantic-framing-questions-generation-v1")
	if err != nil {
		return fail(err)
	}
	binding := resolution.ReviewConstructionBinding
	focus, err := reader.ReadBlob(binding.FocusPromptRef)
	if err != nil {
		return fail(err)
	}
	authority, err := reader.ReadBlob(binding.ResponseAuthorityRef)
	if err != nil {
		return fail(err)
	}
	prompts := []catalog.CompiledPromptV3{}
	var stage catalog.CompiledPromptV3
	for _, prompt := range resolution.PromptBindings {
		if prompt.PromptKind != catalog.PromptKindFocus && prompt.PromptKind != catalog.PromptKindFramingQuestionGeneration {
			continue
		}
		if prompt.PromptKind == catalog.PromptKindFramingQuestionGeneration {
			prompt.Bytes, err = reader.ReadBlob(prompt.Content)
			if err != nil {
				return fail(err)
			}
			stage = prompt
		}
		prompts = append(prompts, prompt)
	}
	if stage.Content.BlobRef == "" {
		return fail(errors.New("Questions call lacks its captured task prompt"))
	}
	bundle, err := readJSON[BundleBindingV1](reader, resolution.BundleBindingRef)
	if err != nil {
		return fail(err)
	}
	generation := request.GenerationProjection{ProjectionRef: catalog.SemanticQuestionsProjectionRef, CanonicalSHA256: canonicalRef.BlobRef, GenerationSchemaSHA256: projectionRef.BlobRef, GenerationSchema: projection, Enforcement: catalog.EnforcementSubmissionTool}
	compatible := []string{}
	for _, target := range resolution.CapturedTargetRegistry {
		if slices.Contains(target.SupportedProjectionRefs, generation.ProjectionRef) {
			compatible = append(compatible, target.TargetRef)
		}
	}
	construction := []ArtifactRef{{ConfigurationResolutionArtifactV8, state.Configuration.Resolution.Content}, {catalog.PromptContentArtifactType, binding.FocusPromptRef}, {catalog.PromptContentArtifactType, stage.Content}, {deliberate.FramingInputSchemaV2, operands.selected.InputRef}, {framingInputFamilyV8.ResultType, operands.selected.OutcomeRef}, {rawBallotWaveV2Type, operands.waveRef}, {"chorus-review.semantic-framing-questions-v1.schema", canonicalRef}, {"chorus-review.semantic-framing-questions-generation-v1.schema", projectionRef}, {"chorus-review.response-authority.v1", binding.ResponseAuthorityRef}, {"chorus-review.source-presentation.v1", binding.SourcePresentationContractRef}}
	for _, ballot := range operands.task.Ballots {
		construction = append(construction, ArtifactRef{rawFindingBallotV2Type, ballot.BallotRef})
	}
	for _, ref := range operands.selected.Sources {
		construction = append(construction, ArtifactRef{"chorus-review.source-content.v1", ref})
	}
	taskRef := fmt.Sprintf("framing-question-generation-%06d", number)
	assignment := AssignmentV1{AssignmentSchema: AssignmentArtifactV1, AssignmentRef: fmt.Sprintf("assignment-%06d", number), ConfigurationResolutionRef: state.Configuration.Resolution.Content, StageRef: "framing", StepRef: "framing_questions", TaskRef: taskRef, MemberID: principal.Role.RoleID, RoleID: principal.Role.RoleID, RoleInstructionRef: principal.Resolved.RoleInstructionRef, CanonicalResponseContractRef: canonicalRef, GenerationProjectionRef: projectionRef, ProjectionRef: generation.ProjectionRef, ConstructionInputRefs: construction, TargetPolicySource: "approved_downstream_pin", AutomaticTargetAliases: []string{}, AutomaticTargetRefs: []string{}, ApprovedDownstreamPinRef: &principal.Pin, CompatibleRegistryTargetRefs: compatible, RequiredDownstreamProjectionRefs: []string{}, ReviewMemberCompatibleTargetRefs: []string{}, AttemptNumber: 1}
	var assignmentRef, decisionRef store.ContentRef
	if capturedDecision != nil {
		decision, err := readJSON[AssignmentDecisionV1](reader, *capturedDecision)
		if err != nil {
			return fail(err)
		}
		assignmentRef, decisionRef = decision.AssignmentRef, *capturedDecision
		assignment, err = readJSON[AssignmentV1](reader, assignmentRef)
		if err != nil {
			return fail(err)
		}
		taskRef, construction = assignment.TaskRef, assignment.ConstructionInputRefs
	} else {
		blob, e := prepareWaveJSON(assignment)
		if e != nil {
			return fail(e)
		}
		assignmentRef = blob.Ref
		blobs = append(blobs, blob)
		decision := AssignmentDecisionV1{DecisionSchema: AssignmentDecisionArtifactV1, DecisionRef: fmt.Sprintf("decision-%06d", number), AssignmentRef: assignmentRef, Source: "profile_policy", Action: "dispatch_profile_target", SelectedTargetRef: principal.Target.TargetRef, CommittedAt: time.Now().UTC().Format(time.RFC3339Nano)}
		blob, e = prepareWaveJSON(decision)
		if e != nil {
			return fail(e)
		}
		decisionRef = blob.Ref
		blobs = append(blobs, blob)
	}
	refs := []request.ArtifactRef{}
	for _, ref := range construction[1:] {
		refs = append(refs, request.ArtifactRef{ArtifactType: ref.ArtifactType, Content: ref.Content})
	}
	base := request.ReviewConstructionInputV3{ProfileID: resolution.EffectiveProfile.ProfileID, FocusID: resolution.EffectiveFocus.FocusID, Role: principal.Role, Target: principal.Target, AssignmentRef: assignmentRef, AssignmentDecisionRef: decisionRef, ConstructionInputRefs: refs, ResolvedTargetRef: principal.TargetRef, ConfigurationResolutionRef: state.Configuration.Resolution.Content, CanonicalResponseContractRef: canonicalRef, GenerationProjectionRef: projectionRef, ResponseAuthorityRef: binding.ResponseAuthorityRef, SourcePresentationContractRef: binding.SourcePresentationContractRef, FocusPrompt: focus, ReviewPrompt: stage.Bytes, CanonicalSchema: canonical, GenerationProjection: generation, ResponseAuthority: authority, Sources: operands.sources}
	envelope, wire, err := request.BuildSemanticQuestionsV8(request.SemanticQuestionsConstructionInputV8{ReviewConstructionInputV3: base, Prompts: prompts, FixtureExecutionBinding: resolution.FixtureExecutionBinding, EffectiveReviewInstructionRef: principal.Resolved.ReviewInstructionRef, TaskRef: taskRef, TaskInput: operands.task})
	if err != nil {
		return fail(err)
	}
	requestRef := framingRecoveryRecordRef(wire)
	blobs = append(blobs, wavePreparedBlob{Ref: requestRef, Wire: wire})
	raw, admitted, semantic := semanticQuestionResponseParsersV8(operands.task, canonical)
	parse := framingProviderParserV8(principal.Target.WiringKind, raw, admitted)
	call := stageCall{TaskRef: taskRef, StageRef: "framing", Role: principal.Role.RoleID, Target: principal.Target, ContractType: catalog.SemanticQuestionsArtifactType, ContextRef: catalog.ContextSemanticQuestions, Contract: canonical, AssignmentID: assignment.AssignmentRef, AssignmentRef: assignmentRef, DecisionRef: decisionRef, CompatibleTargetRefs: compatible, ResolvedTargetRef: principal.TargetRef, BundleBinding: bundle, Parse: parse, Semantic: semantic}
	return preparedSemanticQuestionCallV8{Work: semanticQuestionCallV8{call, envelope, wire, requestRef}, Blobs: blobs}, nil
}

func hydrateCapturedSemanticQuestionCallV8(reader *store.Store, row AssignmentState, envelope request.ExecutorRequestV8, bundleRef, waveRef store.ContentRef, recovery *stageRecoveryAuthority) (stageCall, error) {
	if row.DecisionRef == nil {
		return stageCall{}, errors.New("captured Questions call lacks its recorded decision")
	}
	owner, err := readJSON[AssignmentV1](reader, row.AssignmentArtifactRef)
	if err != nil {
		return stageCall{}, err
	}
	return hydrateSemanticQuestionCallFromOwnerV8(reader, row, owner, envelope, bundleRef, waveRef, recovery)
}

func hydrateSemanticQuestionCallFromOwnerV8(reader *store.Store, row AssignmentState, owner AssignmentV1, envelope request.ExecutorRequestV8, bundleRef, waveRef store.ContentRef, recovery *stageRecoveryAuthority) (stageCall, error) {
	if row.DecisionRef == nil {
		return stageCall{}, errors.New("captured Questions call lacks its recorded decision")
	}
	if owner.StepRef != "framing_questions" {
		return stageCall{}, errors.New("captured Questions call belongs to another recorded step")
	}
	if len(envelope.RequestSuffixParts) == 0 || envelope.ResponseContract.ModelCallBinding == nil {
		return stageCall{}, errors.New("captured Questions call lacks its task or execution context")
	}
	var task request.SemanticQuestionsTaskInput
	if err := json.Unmarshal(envelope.RequestSuffixParts[0].Content, &task); err != nil {
		return stageCall{}, err
	}
	bundle, err := readJSON[BundleBindingV1](reader, bundleRef)
	if err != nil {
		return stageCall{}, err
	}
	raw, admitted, semantic := semanticQuestionResponseParsersV8(task, envelope.ResponseContract.CanonicalSchema)
	parse := framingProviderParserV8(envelope.Target.WiringKind, raw, admitted)
	return stageCall{TaskRef: owner.TaskRef, StageRef: "framing", Role: owner.RoleID, Target: envelope.Target, ContractType: envelope.ResponseContract.ArtifactType, ContextRef: envelope.ResponseContract.ModelCallBinding.ContextRef, Contract: envelope.ResponseContract.CanonicalSchema, AssignmentID: owner.AssignmentRef, AssignmentRef: row.AssignmentArtifactRef, DecisionRef: *row.DecisionRef, WaveRef: waveRef, CompatibleTargetRefs: slices.Clone(owner.CompatibleRegistryTargetRefs), ResolvedTargetRef: envelope.ResolvedTargetRef, BundleBinding: bundle, Parse: parse, Semantic: semantic, Recovery: recovery}, nil
}
