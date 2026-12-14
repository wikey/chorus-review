package run

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

// prepareCallAttemptV8 is the common captured Review constructor for the
// selected initial role and its authorized fallback/recovery descendants. It
// reads one v8 resolution and exact run-local bytes; it never resolves a live
// prompt, a v2 prompt pair, or a semantic-cache entry.
func prepareCallAttemptV8(storage *store.Store, p catalog.PreparedConfigurationV3, sources []catalog.MaterializedSource, resolutionRef store.ContentRef, roleIndex, targetPos, assignmentNumber, attemptNumber int, role catalog.Role, target catalog.ResolvedTarget, interactionRef, freshnessRef string, predecessorArtifact *store.ContentRef, callAuthority *reviewCallAuthority, advanceTrigger string) (preparedCall, error) {
	call, blobs, err := prepareReviewCallBytesV8(storage, p, sources, resolutionRef, roleIndex, targetPos, assignmentNumber, attemptNumber, role, target, interactionRef, freshnessRef, predecessorArtifact, callAuthority, advanceTrigger)
	if err != nil {
		return preparedCall{}, err
	}
	for _, blob := range blobs {
		ref, err := storage.PutBlob(blob.Wire)
		if err != nil {
			return preparedCall{}, err
		}
		if ref != blob.Ref {
			return preparedCall{}, errors.New("prepared Review call changed before publication")
		}
	}
	return call, nil
}

// prepareReviewCallBytesV8 prepares all captured construction privately. The
// caller's ordinary effect owner publishes these bytes after its current joins.
func prepareReviewCallBytesV8(storage *store.Store, p catalog.PreparedConfigurationV3, sources []catalog.MaterializedSource, resolutionRef store.ContentRef, roleIndex, targetPos, assignmentNumber, attemptNumber int, role catalog.Role, target catalog.ResolvedTarget, interactionRef, freshnessRef string, predecessorArtifact *store.ContentRef, callAuthority *reviewCallAuthority, advanceTrigger string) (preparedCall, []wavePreparedBlob, error) {
	blobs := []wavePreparedBlob{}
	prepareBlob := func(wire []byte) (store.ContentRef, error) {
		ref := framingRecoveryRecordRef(wire)
		blobs = append(blobs, wavePreparedBlob{Ref: ref, Wire: append([]byte(nil), wire...)})
		return ref, nil
	}
	prepareJSON := func(value any) (store.ContentRef, error) {
		wire, err := json.Marshal(value)
		if err != nil {
			return store.ContentRef{}, err
		}
		return prepareBlob(wire)
	}
	content, err := storage.ReadBlob(resolutionRef)
	if err != nil {
		return preparedCall{}, nil, err
	}
	resolution, err := DecodeConfigurationResolutionV8(content)
	if err != nil {
		return preparedCall{}, nil, err
	}
	binding := resolution.ReviewConstructionBinding
	bundleBinding, err := readJSON[BundleBindingV1](storage, resolution.BundleBindingRef)
	if err != nil || ValidateBundleBindingV1(bundleBinding) != nil {
		return preparedCall{}, nil, errors.New("invalid captured v8 bundle binding")
	}
	if err = ValidateFixtureExecutionClosureV8(resolution, bundleBinding, target, p.FixtureExecutionBinding); err != nil {
		return preparedCall{}, nil, err
	}
	read := func(ref store.ContentRef) ([]byte, error) { return storage.ReadBlob(ref) }
	persona, err := read(binding.PersonaPromptRef)
	if err != nil {
		return preparedCall{}, nil, err
	}
	focus, err := read(binding.FocusPromptRef)
	if err != nil {
		return preparedCall{}, nil, err
	}
	reviewPrompt, err := read(binding.ReviewPromptRef)
	if err != nil {
		return preparedCall{}, nil, err
	}
	canonical, err := read(binding.CanonicalReviewSchemaRef)
	if err != nil {
		return preparedCall{}, nil, err
	}
	projection, err := read(binding.GenerationProjectionRef)
	if err != nil {
		return preparedCall{}, nil, err
	}
	authority, err := read(binding.ResponseAuthorityRef)
	if err != nil {
		return preparedCall{}, nil, err
	}
	presentation, err := read(binding.SourcePresentationContractRef)
	if err != nil {
		return preparedCall{}, nil, err
	}
	var support, goal []byte
	if binding.PlanSupportRef != nil {
		support, err = read(*binding.PlanSupportRef)
		if err != nil {
			return preparedCall{}, nil, err
		}
	}
	if binding.GoalContractRef != nil {
		goal, err = read(*binding.GoalContractRef)
		if err != nil {
			return preparedCall{}, nil, err
		}
	}
	var capturedRole ResolvedRoleV8
	found := false
	for _, item := range resolution.ResolvedRoles {
		if item.RoleID == role.RoleID {
			capturedRole, found = item, true
			break
		}
	}
	if !found {
		return preparedCall{}, nil, errors.New("Review role outside captured v8 construction")
	}
	lens, err := read(capturedRole.RoleInstructionRef)
	if err != nil {
		return preparedCall{}, nil, err
	}
	effective, err := read(capturedRole.ReviewInstructionRef)
	if err != nil {
		return preparedCall{}, nil, err
	}
	if string(lens) != role.Instruction || string(effective) != role.EffectiveReviewInstruction() || roleIndex < 0 || roleIndex >= len(p.Roles) || p.Roles[roleIndex].Role.RoleID != role.RoleID {
		return preparedCall{}, nil, errors.New("Review role differs from captured downstream/Review instructions")
	}
	captured := catalog.Role{RoleID: role.RoleID, Instruction: string(lens), OrderedTargetAliases: append([]string{}, capturedRole.OrderedTargetAliases...)}
	if !bytes.Equal(lens, effective) {
		captured.ReviewInstruction = string(effective)
	}
	var targetRef store.ContentRef
	for _, item := range resolution.CapturedTargetRegistry {
		if item.TargetRef == target.TargetRef {
			targetRef = item.ResolvedTargetRef
			break
		}
	}
	storedTarget, err := read(targetRef)
	if err != nil {
		return preparedCall{}, nil, errors.New("target outside captured v8 registry")
	}
	targetBytes, err := json.Marshal(target)
	if err != nil || !bytes.Equal(storedTarget, targetBytes) {
		return preparedCall{}, nil, errors.New("target differs from captured v8 construction")
	}
	enforcement, err := catalog.GenerationEnforcementFor(target, catalog.ReviewArtifactType)
	if err != nil {
		return preparedCall{}, nil, err
	}
	generation := request.GenerationProjection{ProjectionRef: catalog.SuccessorReviewProjectionRef, CanonicalSHA256: binding.CanonicalReviewSchemaRef.BlobRef, GenerationSchemaSHA256: binding.GenerationProjectionRef.BlobRef, GenerationSchema: projection, Enforcement: enforcement}
	presented := make([]request.PresentedSourceV2, 0, len(sources)+1)
	for _, source := range sources {
		if p.ReviewBundle.ProjectGuidance != nil && p.ReviewBundle.ProjectGuidance.Type == "cr-native" && p.ReviewBundle.ProjectGuidance.SourceRef == source.SourceRef {
			continue
		}
		presented = append(presented, request.PresentedSourceV2{DurableSourceRef: source.SourceRef, Alias: source.RequestAlias, ArtifactRole: source.ArtifactRole, Content: source.Content})
	}
	if p.ReviewBundle.ProjectGuidance != nil && p.ReviewBundle.ProjectGuidance.Type == "cr-native" && binding.ProjectGuidanceRef != nil {
		guidance, readErr := read(*binding.ProjectGuidanceRef)
		if readErr != nil {
			return preparedCall{}, nil, readErr
		}
		presented = append(presented, request.PresentedSourceV2{DurableSourceRef: "project-guidance", Alias: "project-guidance", ArtifactRole: "project-guidance", Content: guidance})
	}
	construction := []ArtifactRef{{ConfigurationResolutionArtifactV8, resolutionRef}, {"chorus-review.role-instruction.v1", capturedRole.RoleInstructionRef}, {"chorus-review.review-instruction.v1", capturedRole.ReviewInstructionRef}, {catalog.PromptContentArtifactType, binding.PersonaPromptRef}, {catalog.PromptContentArtifactType, binding.FocusPromptRef}, {catalog.PromptContentArtifactType, binding.ReviewPromptRef}, {"chorus-review.review-response-schema.v1", binding.CanonicalReviewSchemaRef}, {"chorus-review.generation-projection.v1", binding.GenerationProjectionRef}, {"chorus-review.response-authority.v1", binding.ResponseAuthorityRef}, {"chorus-review.source-presentation.v1", binding.SourcePresentationContractRef}}
	if binding.PlanSupportRef != nil {
		construction = append(construction, ArtifactRef{"chorus-review.plan-support.v1", *binding.PlanSupportRef})
	}
	if binding.GoalContractRef != nil {
		construction = append(construction, ArtifactRef{"chorus-review.goal-contract.v1", *binding.GoalContractRef})
	}
	if binding.ProjectGuidanceRef != nil && p.ReviewBundle.ProjectGuidance != nil && p.ReviewBundle.ProjectGuidance.Type == "cr-native" {
		construction = append(construction, ArtifactRef{"chorus-review.project-guidance.v1", *binding.ProjectGuidanceRef})
	}
	for _, source := range sources {
		if source.Content == nil || p.ReviewBundle.ProjectGuidance != nil && p.ReviewBundle.ProjectGuidance.Type == "cr-native" && p.ReviewBundle.ProjectGuidance.SourceRef == source.SourceRef {
			continue
		}
		ref, putErr := prepareBlob(source.Content)
		if putErr != nil {
			return preparedCall{}, nil, putErr
		}
		construction = append(construction, ArtifactRef{"chorus-review.source-content.v1", ref})
	}
	eligible := append([]string{}, capturedRole.OrderedTargetRefs...)
	compatible := compatibleReviewTargets(resolution.CapturedTargetRegistry, capturedRole.RequiredDownstreamProjectionRefs)
	var predecessor *string
	if predecessorArtifact != nil {
		prior, readErr := readJSON[AssignmentV1](storage, *predecessorArtifact)
		if readErr != nil || validateAssignment(prior) != nil {
			return preparedCall{}, nil, errors.New("invalid predecessor assignment")
		}
		predecessor = &prior.AssignmentRef
	}
	consumed := targetPos
	if consumed > resolution.EffectiveProfile.AutomaticFallbackTolerance {
		consumed = resolution.EffectiveProfile.AutomaticFallbackTolerance
	}
	position, fallbackLimit := targetPos, resolution.EffectiveProfile.AutomaticFallbackTolerance
	assignmentID := fmt.Sprintf("assignment-%06d", assignmentNumber)
	assignment := AssignmentV1{AssignmentSchema: AssignmentArtifactV1, AssignmentRef: assignmentID, ConfigurationResolutionRef: resolutionRef, StageRef: "review", StepRef: "review", TaskRef: fmt.Sprintf("review-%s-%04d", role.RoleID, attemptNumber), MemberID: role.RoleID, RoleID: role.RoleID, RoleInstructionRef: capturedRole.ReviewInstructionRef, CanonicalResponseContractRef: binding.CanonicalReviewSchemaRef, GenerationProjectionRef: binding.GenerationProjectionRef, ProjectionRef: catalog.SuccessorReviewProjectionRef, ConstructionInputRefs: construction, TargetPolicySource: "profile_order", AutomaticTargetAliases: append([]string{}, capturedRole.OrderedTargetAliases...), AutomaticTargetRefs: eligible, CompatibleRegistryTargetRefs: compatible, RequiredDownstreamProjectionRefs: append([]string{}, capturedRole.RequiredDownstreamProjectionRefs...), ReviewMemberCompatibleTargetRefs: append([]string{}, compatible...), AutomaticTargetPosition: &position, FallbackChainRef: stringPtr("fallback-chain-" + role.RoleID), FallbackToleranceLimit: fallbackLimit, FallbackUnitsConsumed: consumed, FallbackUnitsRemaining: fallbackLimit - consumed, AttemptNumber: attemptNumber, PredecessorAssignmentRef: predecessor}
	if advanceTrigger != "" {
		from, to := targetPos-1, targetPos
		assignment.AdvanceCause, assignment.AdvanceTrigger = "automatic", advanceTrigger
		assignment.AdvanceFromPosition, assignment.AdvanceToPosition = &from, &to
	}
	if callAuthority != nil {
		assignment.TargetPolicySource, assignment.AutomaticTargetAliases, assignment.AutomaticTargetRefs, assignment.ApprovedDownstreamPinRef, assignment.AutomaticTargetPosition, assignment.FallbackChainRef, assignment.FallbackToleranceLimit, assignment.FallbackUnitsConsumed, assignment.FallbackUnitsRemaining = "recovery_pin", []string{}, []string{}, &callAuthority.AnswerRef, nil, nil, 0, 0, 0
	}
	if err := validateAssignment(assignment); err != nil {
		return preparedCall{}, nil, err
	}
	assignmentRef, err := prepareJSON(assignment)
	if err != nil {
		return preparedCall{}, nil, err
	}
	action := "dispatch_profile_target"
	if targetPos > 0 {
		action = "automatic_fallback"
	}
	decision := AssignmentDecisionV1{DecisionSchema: AssignmentDecisionArtifactV1, DecisionRef: fmt.Sprintf("decision-%06d", assignmentNumber), AssignmentRef: assignmentRef, Source: "profile_policy", Action: action, SelectedTargetRef: target.TargetRef, PredecessorAssignmentRef: predecessorArtifact, CommittedAt: time.Now().UTC().Format(time.RFC3339Nano)}
	if callAuthority != nil {
		action := callAuthority.Action
		if action == "" {
			action = "dispatch_target"
		}
		decision.Source, decision.Action, decision.AnswerRef, decision.OperatorInputRef = "operator_cue", action, &callAuthority.AnswerRef, &callAuthority.OperatorInputRef
	}
	if err := validateAssignmentDecision(decision); err != nil {
		return preparedCall{}, nil, err
	}
	decisionRef, err := prepareJSON(decision)
	if err != nil {
		return preparedCall{}, nil, err
	}
	requestInputs := make([]request.ArtifactRef, 0, len(construction)-1)
	for _, item := range construction[1:] {
		requestInputs = append(requestInputs, request.ArtifactRef{ArtifactType: item.ArtifactType, Content: item.Content})
	}
	var fresh *request.FreshInvocation
	if freshnessRef != "" {
		fresh = &request.FreshInvocation{FreshnessRef: freshnessRef, CacheRead: false}
	}
	prompts := make([]catalog.CompiledPromptV3, len(resolution.PromptBindings))
	for i, prompt := range resolution.PromptBindings {
		data, readErr := read(prompt.Content)
		if readErr != nil {
			return preparedCall{}, nil, readErr
		}
		prompt.Bytes = data
		prompts[i] = prompt
	}
	base := request.ReviewConstructionInputV3{ProfileID: resolution.EffectiveProfile.ProfileID, FocusID: resolution.EffectiveFocus.FocusID, Role: captured, Target: target, AssignmentRef: assignmentRef, AssignmentDecisionRef: decisionRef, ConstructionInputRefs: requestInputs, ResolvedTargetRef: targetRef, ConfigurationResolutionRef: resolutionRef, CanonicalResponseContractRef: binding.CanonicalReviewSchemaRef, GenerationProjectionRef: binding.GenerationProjectionRef, ResponseAuthorityRef: binding.ResponseAuthorityRef, SourcePresentationContractRef: binding.SourcePresentationContractRef, PersonaPrompt: persona, FocusPrompt: focus, ReviewPrompt: reviewPrompt, PlanSupport: support, GoalContract: goal, CanonicalSchema: canonical, GenerationProjection: generation, ResponseAuthority: authority, SourcePresentationContract: presentation, Sources: presented, FreshInvocation: fresh}
	env, canonicalRequest, err := request.BuildForRoleV8(request.ReviewConstructionInputV8{ReviewConstructionInputV3: base, Prompts: prompts, TargetCatalogSource: resolution.TargetCatalogSource, FixtureExecutionBinding: resolution.FixtureExecutionBinding, EffectiveReviewInstructionRef: capturedRole.ReviewInstructionRef})
	if err != nil {
		return preparedCall{}, nil, err
	}
	requestRef, err := prepareBlob(canonicalRequest)
	if err != nil {
		return preparedCall{}, nil, err
	}
	routingSource := "profile_order"
	if callAuthority != nil {
		routingSource = "review_remap"
	}
	return preparedCall{RoleIndex: roleIndex, TargetPosition: targetPos, AttemptNumber: attemptNumber, AssignmentID: assignmentID, CompatibleTargetRefs: compatible, RecoveryInteractionRef: interactionRef, RoutingSource: routingSource, Role: role, Target: target, Envelope: env, Canonical: canonicalRequest, RequestRef: requestRef, AssignmentRef: assignmentRef, AssignmentDecisionRef: decisionRef, BundleBinding: bundleBinding}, blobs, nil
}
