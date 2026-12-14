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

type counselCallV8 = waveCallV8

func prepareCounselCallV8(reader *store.Store, state State, resolution ConfigurationResolutionV8, p catalog.PreparedConfigurationV3, sources []catalog.MaterializedSource, selected selectedRawBallotV8, taskInput request.CounselTaskInput, principal ballotRoleAuthorityV8, number int) (counselCallV8, error) {
	return prepareCounselCallWithDecisionV8(reader, state, resolution, p, sources, selected, taskInput, principal, number, nil)
}

func prepareCounselCallWithDecisionV8(reader *store.Store, state State, resolution ConfigurationResolutionV8, p catalog.PreparedConfigurationV3, sources []catalog.MaterializedSource, selected selectedRawBallotV8, taskInput request.CounselTaskInput, principal ballotRoleAuthorityV8, number int, capturedDecision *store.ContentRef) (counselCallV8, error) {
	fail := func(e error) (counselCallV8, error) { return counselCallV8{}, e }
	if number < 1 || principal.Pin.BlobRef == "" {
		return fail(errors.New("counsel lacks its recorded call identity or pin"))
	}
	canonicalRef, canonical, e := capturedForwardSchema(reader, resolution, "problem-counsel-v2")
	if e != nil {
		return fail(e)
	}
	projectionRef, projection, e := capturedForwardSchema(reader, resolution, "problem-counsel-generation-v2")
	if e != nil {
		return fail(e)
	}
	binding := resolution.ReviewConstructionBinding
	focus, e := reader.ReadBlob(binding.FocusPromptRef)
	if e != nil {
		return fail(e)
	}
	authority, e := reader.ReadBlob(binding.ResponseAuthorityRef)
	if e != nil {
		return fail(e)
	}
	var persona, counsel catalog.CompiledPromptV3
	var focusPrompt catalog.CompiledPromptV3
	prompts := []catalog.CompiledPromptV3{}
	for _, item := range resolution.PromptBindings {
		if item.PromptKind != catalog.PromptKindPersona && item.PromptKind != catalog.PromptKindFocus && item.PromptKind != catalog.PromptKindFramingCounsel {
			continue
		}
		if item.PromptKind != catalog.PromptKindFocus {
			item.Bytes, e = reader.ReadBlob(item.Content)
			if e != nil {
				return fail(e)
			}
		}
		prompts = append(prompts, item)
		switch item.PromptKind {
		case catalog.PromptKindPersona:
			persona = item
		case catalog.PromptKindFocus:
			focusPrompt = item
		case catalog.PromptKindFramingCounsel:
			counsel = item
		}
	}
	if persona.Content.BlobRef == "" || focusPrompt.Content.BlobRef == "" || counsel.Content.BlobRef == "" {
		return fail(errors.New("counsel lacks its recorded prompts"))
	}
	bundle, e := readJSON[BundleBindingV1](reader, resolution.BundleBindingRef)
	if e != nil {
		return fail(e)
	}
	projectionValue := request.GenerationProjection{ProjectionRef: catalog.ProblemCounselProjectionRef, CanonicalSHA256: canonicalRef.BlobRef, GenerationSchemaSHA256: projectionRef.BlobRef, GenerationSchema: projection, Enforcement: catalog.EnforcementSubmissionTool}
	compatible := []string{}
	for _, target := range resolution.CapturedTargetRegistry {
		for _, supported := range target.SupportedProjectionRefs {
			if supported == projectionValue.ProjectionRef {
				compatible = append(compatible, target.TargetRef)
				break
			}
		}
	}
	allowed := map[store.ContentRef]bool{}
	for _, ref := range selected.Sources {
		allowed[ref] = true
	}
	aliases := make(map[string]deliberate.CounselSourceLocation, len(taskInput.SupportAliases)+len(selected.Sources)+1)
	for alias, location := range taskInput.SupportAliases {
		aliases[alias] = location
	}
	taskInput.SupportAliases = aliases
	shown := map[store.ContentRef]bool{}
	presented := []request.PresentedSourceV2{}
	for _, source := range sources {
		for _, record := range state.SourcePackage.SourceRecords {
			if record.SourceRef != source.SourceRef || record.Materialization.Content == nil {
				continue
			}
			ref := *record.Materialization.Content
			if !allowed[ref] {
				continue
			}
			value, err := reader.ReadBlob(ref)
			if err != nil {
				return fail(err)
			}
			taskInput.SupportAliases["source:"+source.RequestAlias] = deliberate.CounselSourceLocation{ContentRef: ref}
			shown[ref] = true
			presented = append(presented, request.PresentedSourceV2{DurableSourceRef: source.SourceRef, Alias: source.RequestAlias, ArtifactRole: source.ArtifactRole, Content: value})
		}
	}
	choice := stepByRef(&state, "framing_input")
	if choice == nil {
		return fail(errors.New("counsel lacks admitted Framing input choice"))
	}
	for index, ref := range selected.Sources {
		if shown[ref] {
			continue
		}
		rooted := false
		for _, input := range choice.Inputs {
			rooted = rooted || input.ArtifactType == "chorus-review.framing-attachment.v1" && input.Content == ref
		}
		if !rooted {
			return fail(errors.New("counsel selected source lacks recorded presentation metadata"))
		}
		raw, err := reader.ReadBlob(ref)
		if err != nil {
			return fail(err)
		}
		alias := fmt.Sprintf("framing-attachment-%03d", index+1)
		taskInput.SupportAliases["source:"+alias] = deliberate.CounselSourceLocation{ContentRef: ref}
		presented = append(presented, request.PresentedSourceV2{DurableSourceRef: "attachment:" + ref.BlobRef, Alias: alias, ArtifactRole: "operator-attachment-base64", Content: []byte("base64:" + base64.StdEncoding.EncodeToString(raw))})
		shown[ref] = true
	}
	selectedWire, e := reader.ReadBlob(selected.InputRef)
	if e != nil {
		return fail(e)
	}
	presented = append(presented, request.PresentedSourceV2{DurableSourceRef: "selected-framing-input", Alias: "selected-framing-input", ArtifactRole: "framing-input", Content: selectedWire})
	taskInput.SupportAliases["selected-framing-input"] = deliberate.CounselSourceLocation{ContentRef: selected.InputRef}
	task := fmt.Sprintf("framing-counsel-%06d", number)
	construction := []ArtifactRef{{ConfigurationResolutionArtifactV8, state.Configuration.Resolution.Content}, {"chorus-review.role-instruction.v1", principal.Resolved.RoleInstructionRef}, {"chorus-review.review-instruction.v1", principal.Resolved.ReviewInstructionRef}, {catalog.PromptContentArtifactType, persona.Content}, {catalog.PromptContentArtifactType, focusPrompt.Content}, {catalog.PromptContentArtifactType, counsel.Content}, {deliberate.FramingInputSchemaV2, selected.InputRef}, {framingInputFamilyV8.ResultType, selected.OutcomeRef}, stepByRef(&state, "framing_counsel").Inputs[0], {"chorus-review.problem-counsel-v2.schema", canonicalRef}, {"chorus-review.problem-counsel-generation-v2.schema", projectionRef}, {"chorus-review.response-authority.v1", binding.ResponseAuthorityRef}, {"chorus-review.source-presentation.v1", binding.SourcePresentationContractRef}}
	if len(stepByRef(&state, "framing_counsel").Inputs) == 2 {
		construction = append(construction, stepByRef(&state, "framing_counsel").Inputs[1])
	}
	for _, ref := range selected.Sources {
		kind := "chorus-review.source-content.v1"
		for _, input := range choice.Inputs {
			if input.ArtifactType == "chorus-review.framing-attachment.v1" && input.Content == ref {
				kind = input.ArtifactType
			}
		}
		construction = append(construction, ArtifactRef{kind, ref})
	}
	assignment := AssignmentV1{AssignmentSchema: AssignmentArtifactV1, AssignmentRef: fmt.Sprintf("assignment-%06d", number), ConfigurationResolutionRef: state.Configuration.Resolution.Content, StageRef: "framing", StepRef: "framing_counsel", TaskRef: task, MemberID: principal.Role.RoleID, RoleID: principal.Role.RoleID, RoleInstructionRef: principal.Resolved.RoleInstructionRef, CanonicalResponseContractRef: canonicalRef, GenerationProjectionRef: projectionRef, ProjectionRef: projectionValue.ProjectionRef, ConstructionInputRefs: construction, TargetPolicySource: "approved_downstream_pin", AutomaticTargetAliases: []string{}, AutomaticTargetRefs: []string{}, ApprovedDownstreamPinRef: &principal.Pin, CompatibleRegistryTargetRefs: compatible, RequiredDownstreamProjectionRefs: []string{}, ReviewMemberCompatibleTargetRefs: []string{}, FallbackToleranceLimit: 0, FallbackUnitsConsumed: 0, FallbackUnitsRemaining: 0, AttemptNumber: 1}
	var assignmentRef, decisionRef store.ContentRef
	if capturedDecision != nil {
		decision, err := readJSON[AssignmentDecisionV1](reader, *capturedDecision)
		if err != nil {
			return fail(err)
		}
		assignmentRef, decisionRef = decision.AssignmentRef, *capturedDecision
		assignment, e = readJSON[AssignmentV1](reader, assignmentRef)
		if e != nil {
			return fail(e)
		}
		task, construction = assignment.TaskRef, assignment.ConstructionInputRefs
	} else {
		assignmentRef, e = putJSON(reader, assignment)
		if e != nil {
			return fail(e)
		}
		decision := AssignmentDecisionV1{DecisionSchema: AssignmentDecisionArtifactV1, DecisionRef: fmt.Sprintf("decision-%06d", number), AssignmentRef: assignmentRef, Source: "profile_policy", Action: "dispatch_profile_target", SelectedTargetRef: principal.Target.TargetRef, CommittedAt: time.Now().UTC().Format(time.RFC3339Nano)}
		decisionRef, e = putJSON(reader, decision)
		if e != nil {
			return fail(e)
		}
	}
	refs := []request.ArtifactRef{}
	for _, ref := range construction[1:] {
		refs = append(refs, request.ArtifactRef{ArtifactType: ref.ArtifactType, Content: ref.Content})
	}
	base := request.ReviewConstructionInputV3{ProfileID: resolution.EffectiveProfile.ProfileID, FocusID: resolution.EffectiveFocus.FocusID, Role: principal.Role, Target: principal.Target, AssignmentRef: assignmentRef, AssignmentDecisionRef: decisionRef, ConstructionInputRefs: refs, ResolvedTargetRef: principal.TargetRef, ConfigurationResolutionRef: state.Configuration.Resolution.Content, CanonicalResponseContractRef: canonicalRef, GenerationProjectionRef: projectionRef, ResponseAuthorityRef: binding.ResponseAuthorityRef, SourcePresentationContractRef: binding.SourcePresentationContractRef, PersonaPrompt: persona.Bytes, FocusPrompt: focus, ReviewPrompt: counsel.Bytes, CanonicalSchema: canonical, GenerationProjection: projectionValue, ResponseAuthority: authority, Sources: presented}
	envelope, wire, e := request.BuildFramingCounselV8(request.FramingCounselConstructionInputV8{ReviewConstructionInputV3: base, Prompts: prompts, TargetCatalogSource: resolution.TargetCatalogSource, FixtureExecutionBinding: resolution.FixtureExecutionBinding, EffectiveReviewInstructionRef: principal.Resolved.ReviewInstructionRef, CounselRoleInstructionRef: principal.Resolved.RoleInstructionRef, TaskRef: task, TaskInput: taskInput})
	if e != nil {
		return fail(e)
	}
	requestRef, e := reader.PutBlob(wire)
	if e != nil {
		return fail(e)
	}
	raw, admitted, semantic := counselResponseParsersV8(taskInput, canonical)
	parse := framingProviderParserV8(principal.Target.WiringKind, raw, admitted)
	call := stageCall{TaskRef: task, StageRef: "framing", Role: principal.Role.RoleID, Target: principal.Target, ContractType: catalog.ProblemCounselArtifactType, ContextRef: catalog.ContextProblemCounsel, Contract: canonical, AssignmentID: assignment.AssignmentRef, AssignmentRef: assignmentRef, DecisionRef: decisionRef, CompatibleTargetRefs: compatible, ResolvedTargetRef: principal.TargetRef, BundleBinding: bundle, Parse: parse, Semantic: semantic}
	return counselCallV8{call: call, envelope: envelope, wire: wire, requestRef: requestRef}, nil
}
