package run

import (
	"errors"
	"fmt"
	"time"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

type optionsGenerationCallV8 struct {
	call       stageCall
	envelope   request.ExecutorRequestV8
	wire       []byte
	requestRef store.ContentRef
	unitRef    string
	input      request.OptionsGenerationInputV8
}

// Prepare only the already-selected unit/member. All durable content made here
// is inert until its assignment, decision, request and attempt are logged.
func prepareOptionsGenerationCallV8(reader *store.Store, state State, resolution ConfigurationResolutionV8, p catalog.PreparedConfigurationV3, selected selectedOptionsFrameV8, principal ballotRoleAuthorityV8, unitIndex, memberIndex, memberCount, number int, at time.Time) (optionsGenerationCallV8, error) {
	fail := func(err error) (optionsGenerationCallV8, error) { return optionsGenerationCallV8{}, err }
	if number < 1 {
		return fail(errors.New("Options assignment lacks one selected call identity"))
	}
	if principal.Pin.BlobRef == "" {
		return fail(errors.New("Options assignment lacks its recorded pin"))
	}
	task := fmt.Sprintf("options-generate-%06d", number)
	construction, semantic, err := optionsGenerationInputsV8(reader, state, resolution, p, selected, principal, unitIndex, memberIndex, memberCount, task)
	if err != nil {
		return fail(err)
	}
	context, err := catalog.FramedOptionsContextFor(p.Profile.OptionsChorus.GenerationContext, false)
	if err != nil {
		return fail(err)
	}
	generation, err := catalog.GenerationContractForContext(catalog.FramedOptionCandidatesArtifactTypeV2, context)
	if err != nil {
		return fail(err)
	}
	compatible := []string{}
	for _, target := range resolution.CapturedTargetRegistry {
		for _, projection := range target.SupportedProjectionRefs {
			if projection == generation.ProjectionRef {
				compatible = append(compatible, target.TargetRef)
				break
			}
		}
	}
	assembly := []ArtifactRef{{ConfigurationResolutionArtifactV8, state.Configuration.Resolution.Content}}
	for _, ref := range construction.ConstructionInputRefs {
		assembly = append(assembly, ArtifactRef{ref.ArtifactType, ref.Content})
	}
	assignment := AssignmentV1{AssignmentSchema: AssignmentArtifactV1, AssignmentRef: fmt.Sprintf("assignment-%06d", number), ConfigurationResolutionRef: state.Configuration.Resolution.Content, StageRef: "options", StepRef: "options_generate", TaskRef: task, MemberID: principal.Role.RoleID, RoleID: principal.Role.RoleID, RoleInstructionRef: principal.Resolved.RoleInstructionRef, CanonicalResponseContractRef: construction.CanonicalResponseContractRef, GenerationProjectionRef: construction.GenerationProjectionRef, ProjectionRef: generation.ProjectionRef, ConstructionInputRefs: assembly, TargetPolicySource: "approved_downstream_pin", AutomaticTargetAliases: []string{}, AutomaticTargetRefs: []string{}, ApprovedDownstreamPinRef: &principal.Pin, CompatibleRegistryTargetRefs: compatible, RequiredDownstreamProjectionRefs: []string{}, ReviewMemberCompatibleTargetRefs: []string{}, FallbackToleranceLimit: 0, FallbackUnitsConsumed: 0, FallbackUnitsRemaining: 0, AttemptNumber: 1}
	assignmentRef, err := putJSON(reader, assignment)
	if err != nil {
		return fail(err)
	}
	decision := AssignmentDecisionV1{DecisionSchema: AssignmentDecisionArtifactV1, DecisionRef: fmt.Sprintf("decision-%06d", number), AssignmentRef: assignmentRef, Source: "profile_policy", Action: "dispatch_profile_target", SelectedTargetRef: principal.Target.TargetRef, CommittedAt: at.UTC().Format(time.RFC3339Nano)}
	decisionRef, err := putJSON(reader, decision)
	if err != nil {
		return fail(err)
	}
	construction.AssignmentRef, construction.AssignmentDecisionRef = assignmentRef, decisionRef
	envelope, wire, err := request.BuildFramedOptionsGenerationV8(construction, semantic)
	if err != nil {
		return fail(err)
	}
	requestRef, err := reader.PutBlob(wire)
	if err != nil {
		return fail(err)
	}
	bundle, err := readJSON[BundleBindingV1](reader, resolution.BundleBindingRef)
	if err != nil {
		return fail(err)
	}
	parse, admit := optionsGenerationParsersV8(construction.CanonicalSchema, context, semantic)
	call := stageCall{TaskRef: task, StageRef: "options", Role: principal.Role.RoleID, Target: principal.Target, ContractType: catalog.FramedOptionCandidatesArtifactTypeV2, ContextRef: context, Contract: construction.CanonicalSchema, AssignmentID: assignment.AssignmentRef, AssignmentRef: assignmentRef, DecisionRef: decisionRef, CompatibleTargetRefs: compatible, ResolvedTargetRef: principal.TargetRef, BundleBinding: bundle, Parse: parse, Semantic: admit}
	return optionsGenerationCallV8{call: call, envelope: envelope, wire: wire, requestRef: requestRef, unitRef: semantic.UnitRef, input: semantic}, nil
}
