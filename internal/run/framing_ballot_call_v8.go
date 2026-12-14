package run

import (
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

// prepareBallotCallV8 is a captured-only constructor; it does not authorize a
// call. The caller first publishes its assignment, decision, wave, plan and
// request as admitted log facts, then records call_authorized/attempt_started.
func prepareBallotCallV8(reader *store.Store, state State, p catalog.PreparedConfigurationV3, sources []catalog.MaterializedSource, resolution ConfigurationResolutionV8, selected selectedRawBallotV8, principal ballotRoleAuthorityV8, number int, recovery ...stageRetryV8) (stageCall, request.ExecutorRequestV8, []byte, store.ContentRef, error) {
	return prepareBallotCallWithDecisionV8(reader, state, p, sources, resolution, selected, principal, number, nil, recovery...)
}

func prepareBallotCallWithDecisionV8(reader *store.Store, state State, p catalog.PreparedConfigurationV3, sources []catalog.MaterializedSource, resolution ConfigurationResolutionV8, selected selectedRawBallotV8, principal ballotRoleAuthorityV8, number int, capturedDecision *store.ContentRef, recovery ...stageRetryV8) (stageCall, request.ExecutorRequestV8, []byte, store.ContentRef, error) {
	fail := func(err error) (stageCall, request.ExecutorRequestV8, []byte, store.ContentRef, error) {
		return stageCall{}, request.ExecutorRequestV8{}, nil, store.ContentRef{}, err
	}
	if number < 1 || principal.Pin.BlobRef == "" || p.Profile.FramingChorus == nil {
		return fail(errors.New("ballot lacks its recorded call identity, pin or policy"))
	}
	if capturedDecision != nil && len(recovery) != 0 {
		return fail(errors.New("ballot captured initial decision cannot be recovery"))
	}
	canonicalRef, canonical, err := capturedForwardSchema(reader, resolution, "raw-finding-ballot-response-v2")
	if err != nil {
		return fail(err)
	}
	projectionRef, projection, err := capturedForwardSchema(reader, resolution, "raw-finding-ballot-generation-v2")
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
	var ballot catalog.CompiledPromptV3
	for _, prompt := range resolution.PromptBindings {
		if prompt.PromptKind != catalog.PromptKindFocus && prompt.PromptKind != catalog.PromptKindFramingBallot {
			continue
		}
		if prompt.PromptKind == catalog.PromptKindFramingBallot {
			prompt.Bytes, err = reader.ReadBlob(prompt.Content)
			if err != nil {
				return fail(err)
			}
		}
		prompts = append(prompts, prompt)
		if prompt.PromptKind == catalog.PromptKindFramingBallot {
			ballot = prompt
		}
	}
	if ballot.Content.BlobRef == "" {
		return fail(errors.New("ballot lacks captured focus and stage prompts"))
	}
	bundle, err := readJSON[BundleBindingV1](reader, resolution.BundleBindingRef)
	if err != nil {
		return fail(err)
	}
	generation := request.GenerationProjection{ProjectionRef: catalog.RawFindingBallotProjectionRef, CanonicalSHA256: canonicalRef.BlobRef, GenerationSchemaSHA256: projectionRef.BlobRef, GenerationSchema: projection, Enforcement: catalog.EnforcementSubmissionTool}
	compatible := []string{}
	for _, target := range resolution.CapturedTargetRegistry {
		for _, projection := range target.SupportedProjectionRefs {
			if projection == generation.ProjectionRef {
				compatible = append(compatible, target.TargetRef)
				break
			}
		}
	}
	allowed := map[store.ContentRef]bool{}
	for _, ref := range selected.Sources {
		allowed[ref] = true
	}
	shown := map[store.ContentRef]bool{}
	presented := []request.PresentedSourceV2{}
	for _, source := range sources {
		var ref store.ContentRef
		for _, captured := range state.SourcePackage.SourceRecords {
			if captured.SourceRef == source.SourceRef && captured.Materialization.Content != nil {
				ref = *captured.Materialization.Content
				break
			}
		}
		if !allowed[ref] {
			continue
		}
		value, e := reader.ReadBlob(ref)
		if e != nil {
			return fail(e)
		}
		presented = append(presented, request.PresentedSourceV2{DurableSourceRef: source.SourceRef, Alias: source.RequestAlias, ArtifactRole: source.ArtifactRole, Content: value})
		shown[ref] = true
	}
	choice := stepByRef(&state, "framing_input")
	if choice == nil {
		return fail(errors.New("ballot lacks admitted framing choice"))
	}
	for index, ref := range selected.Sources {
		if shown[ref] {
			continue
		}
		rooted := false
		for _, item := range choice.Inputs {
			rooted = rooted || item.ArtifactType == "chorus-review.framing-attachment.v1" && item.Content == ref
		}
		if !rooted {
			return fail(errors.New("ballot selected source lacks recorded presentation metadata"))
		}
		value, e := reader.ReadBlob(ref)
		if e != nil {
			return fail(e)
		}
		presented = append(presented, request.PresentedSourceV2{DurableSourceRef: "attachment:" + ref.BlobRef, Alias: fmt.Sprintf("framing-attachment-%03d", index+1), ArtifactRole: "operator-attachment-base64", Content: []byte("base64:" + base64.StdEncoding.EncodeToString(value))})
		shown[ref] = true
	}
	selectionBytes, err := reader.ReadBlob(selected.InputRef)
	if err != nil {
		return fail(err)
	}
	presented = append(presented, request.PresentedSourceV2{DurableSourceRef: "selected-framing-input", Alias: "selected-framing-input", ArtifactRole: "framing-input", Content: selectionBytes})
	construction := []ArtifactRef{{ConfigurationResolutionArtifactV8, state.Configuration.Resolution.Content}, {"chorus-review.role-instruction.v1", principal.Resolved.RoleInstructionRef}, {"chorus-review.review-instruction.v1", principal.Resolved.ReviewInstructionRef}, {catalog.PromptContentArtifactType, binding.FocusPromptRef}, {catalog.PromptContentArtifactType, ballot.Content}, {deliberate.FramingInputSchemaV2, selected.InputRef}, {framingInputFamilyV8.ResultType, selected.OutcomeRef}, {"chorus-review.raw-finding-ballot-response-v2.schema", canonicalRef}, {"chorus-review.raw-finding-ballot-generation-v2.schema", projectionRef}, {"chorus-review.response-authority.v1", binding.ResponseAuthorityRef}, {"chorus-review.source-presentation.v1", binding.SourcePresentationContractRef}}
	for _, ref := range selected.Sources {
		kind := "chorus-review.source-content.v1"
		for _, item := range choice.Inputs {
			if item.ArtifactType == "chorus-review.framing-attachment.v1" && item.Content == ref {
				kind = item.ArtifactType
				break
			}
		}
		construction = append(construction, ArtifactRef{kind, ref})
	}
	task := fmt.Sprintf("framing-ballot-%06d", number)
	assignment := AssignmentV1{AssignmentSchema: AssignmentArtifactV1, AssignmentRef: fmt.Sprintf("assignment-%06d", number), ConfigurationResolutionRef: state.Configuration.Resolution.Content, StageRef: "framing", StepRef: "framing_ballots", TaskRef: task, MemberID: principal.Role.RoleID, RoleID: principal.Role.RoleID, RoleInstructionRef: principal.Resolved.RoleInstructionRef, CanonicalResponseContractRef: canonicalRef, GenerationProjectionRef: projectionRef, ProjectionRef: generation.ProjectionRef, ConstructionInputRefs: construction, TargetPolicySource: "approved_downstream_pin", AutomaticTargetAliases: []string{}, AutomaticTargetRefs: []string{}, ApprovedDownstreamPinRef: &principal.Pin, CompatibleRegistryTargetRefs: compatible, RequiredDownstreamProjectionRefs: []string{}, ReviewMemberCompatibleTargetRefs: []string{}, FallbackToleranceLimit: 0, FallbackUnitsConsumed: 0, FallbackUnitsRemaining: 0, AttemptNumber: 1}
	var assignmentRef, decisionRef store.ContentRef
	if capturedDecision != nil {
		decision, e := readJSON[AssignmentDecisionV1](reader, *capturedDecision)
		if e != nil {
			return fail(e)
		}
		assignmentRef, decisionRef = decision.AssignmentRef, *capturedDecision
		assignment, err = readJSON[AssignmentV1](reader, assignmentRef)
		if err != nil {
			return fail(err)
		}
		task, construction = assignment.TaskRef, assignment.ConstructionInputRefs
	} else {
		if len(recovery) == 1 {
			r := recovery[0]
			priorID := r.Prior.AssignmentRef
			assignment.TargetPolicySource, assignment.ApprovedDownstreamPinRef, assignment.PredecessorAssignmentRef, assignment.AttemptNumber = "recovery_pin", &r.AnswerRef, &priorID, r.Prior.AttemptNumber+1
		}
		assignmentRef, err = putJSON(reader, assignment)
		if err != nil {
			return fail(err)
		}
		decision := AssignmentDecisionV1{DecisionSchema: AssignmentDecisionArtifactV1, DecisionRef: fmt.Sprintf("decision-%06d", number), AssignmentRef: assignmentRef, Source: "profile_policy", Action: "dispatch_profile_target", SelectedTargetRef: principal.Target.TargetRef, CommittedAt: time.Now().UTC().Format(time.RFC3339Nano)}
		if len(recovery) == 1 {
			r := recovery[0]
			decision.Source, decision.Action, decision.PredecessorAssignmentRef, decision.AnswerRef, decision.OperatorInputRef = "operator_cue", r.Action, &r.PriorRef, &r.AnswerRef, &r.AnswerRef
		}
		decisionRef, err = putJSON(reader, decision)
		if err != nil {
			return fail(err)
		}
	}
	inputs := []request.ArtifactRef{}
	for _, ref := range construction[1:] {
		inputs = append(inputs, request.ArtifactRef{ArtifactType: ref.ArtifactType, Content: ref.Content})
	}
	base := request.ReviewConstructionInputV3{ProfileID: resolution.EffectiveProfile.ProfileID, FocusID: resolution.EffectiveFocus.FocusID, Role: principal.Role, Target: principal.Target, AssignmentRef: assignmentRef, AssignmentDecisionRef: decisionRef, ConstructionInputRefs: inputs, ResolvedTargetRef: principal.TargetRef, ConfigurationResolutionRef: state.Configuration.Resolution.Content, CanonicalResponseContractRef: canonicalRef, GenerationProjectionRef: projectionRef, ResponseAuthorityRef: binding.ResponseAuthorityRef, SourcePresentationContractRef: binding.SourcePresentationContractRef, FocusPrompt: focus, ReviewPrompt: ballot.Bytes, CanonicalSchema: canonical, GenerationProjection: generation, ResponseAuthority: authority, Sources: presented}
	if len(recovery) == 1 {
		base.FreshInvocation = &request.FreshInvocation{FreshnessRef: recovery[0].InteractionRef + ":" + assignment.AssignmentRef, CacheRead: false}
	}
	inventory := []string{}
	for _, finding := range selected.Input.Findings {
		inventory = append(inventory, finding.Finding.StableFindingRef)
	}
	taskInput := struct {
		InputRef    store.ContentRef `json:"selected_input_ref"`
		OutcomeRef  store.ContentRef `json:"selection_outcome_ref"`
		FindingRefs []string         `json:"finding_refs"`
	}{selected.InputRef, selected.OutcomeRef, inventory}
	limits := p.Profile.FramingChorus.MemberBallotLimits
	envelope, wire, err := request.BuildFramingBallotV8(request.FramingBallotConstructionInputV8{ReviewConstructionInputV3: base, Prompts: prompts, TargetCatalogSource: resolution.TargetCatalogSource, FixtureExecutionBinding: resolution.FixtureExecutionBinding, EffectiveReviewInstructionRef: principal.Resolved.ReviewInstructionRef, BallotRoleInstructionRef: principal.Resolved.RoleInstructionRef, TaskRef: task, TaskInput: taskInput, BallotLimits: limits})
	if err != nil {
		return fail(err)
	}
	requestRef, err := reader.PutBlob(wire)
	if err != nil {
		return fail(err)
	}
	raw, admitted := ballotResponseParsersV8(inventory, limits)
	parse := framingProviderParserV8(principal.Target.WiringKind, raw, admitted)
	semantic := func(value any) error {
		if _, ok := value.(deliberate.RawFindingBallotResponse); !ok {
			return errors.New("ballot has invalid typed result")
		}
		return nil
	}
	call := stageCall{TaskRef: task, StageRef: "framing", Role: principal.Role.RoleID, Target: principal.Target, ContractType: catalog.RawFindingBallotArtifactType, ContextRef: catalog.ContextFramingRawBallot, Contract: canonical, AssignmentID: assignment.AssignmentRef, AssignmentRef: assignmentRef, DecisionRef: decisionRef, CompatibleTargetRefs: compatible, ResolvedTargetRef: principal.TargetRef, BundleBinding: bundle, Parse: parse, Semantic: semantic}
	if len(recovery) == 1 {
		r := recovery[0]
		call.Recovery = &stageRecoveryAuthority{InteractionRef: r.InteractionRef, Action: r.Action, AnswerRef: r.AnswerRef, OperatorInputRef: r.AnswerRef, PredecessorAssignmentRef: r.PriorRef, PredecessorAssignmentID: r.Prior.AssignmentRef}
	}
	return call, envelope, wire, requestRef, nil
}
