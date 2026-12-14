package run

import (
	"errors"
	"fmt"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

func semanticQuestionPrincipalFromOwnerV8(reader *store.Store, resolution ConfigurationResolutionV8, owner AssignmentV1, decision AssignmentDecisionV1) (ballotRoleAuthorityV8, error) {
	result := ballotRoleAuthorityV8{Role: catalog.Role{RoleID: owner.RoleID}}
	if owner.StepRef != "framing_questions" || owner.PredecessorAssignmentRef != nil || owner.ApprovedDownstreamPinRef == nil || !originalWaveDecision(owner, decision) {
		return result, errors.New("Questions initial principal lacks its original captured decision")
	}
	result.Pin = *owner.ApprovedDownstreamPinRef
	for _, role := range resolution.ResolvedRoles {
		if role.RoleID == owner.RoleID {
			result.Resolved = role
			break
		}
	}
	for _, target := range resolution.CapturedTargetRegistry {
		if target.TargetRef == decision.SelectedTargetRef {
			result.TargetRef = target.ResolvedTargetRef
			var err error
			result.Target, err = readJSON[catalog.ResolvedTarget](reader, target.ResolvedTargetRef)
			if err != nil {
				return result, err
			}
			break
		}
	}
	if result.Resolved.RoleID == "" || result.TargetRef.BlobRef == "" {
		return result, errors.New("Questions initial request lacks its recorded role or target operands")
	}
	return result, nil
}

func capturedSemanticQuestionPrincipalV8(reader *store.Store, state State, resolution ConfigurationResolutionV8) (ballotRoleAuthorityV8, bool, error) {
	var result ballotRoleAuthorityV8
	found := false
	for _, row := range state.AssignmentExecution.Assignments {
		if (row.Status != "authorized" && row.Status != "running") || len(row.AttemptRefs) != 0 {
			continue
		}
		owner, err := readJSON[AssignmentV1](reader, row.AssignmentArtifactRef)
		if err != nil {
			return result, found, err
		}
		if owner.StepRef != "framing_questions" || owner.PredecessorAssignmentRef != nil {
			continue
		}
		if found || row.DecisionRef == nil {
			return result, found, errors.New("Questions initial plan lacks its unique current decision")
		}
		decision, err := readJSON[AssignmentDecisionV1](reader, *row.DecisionRef)
		if err != nil {
			return result, found, err
		}
		if decision.AssignmentRef != row.AssignmentArtifactRef {
			return result, found, errors.New("Questions initial decision belongs to another assignment")
		}
		result, err = semanticQuestionPrincipalFromOwnerV8(reader, resolution, owner, decision)
		if err != nil {
			return result, found, err
		}
		found = true
	}
	return result, found, nil
}

func (binding semanticQuestionRecordedBindingV8) prepareCapturedInitialWave(reader *store.Store, state State, log ReducedRunLog, position wavePosition) (preparedCapturedWaveInputs, error) {
	var result preparedCapturedWaveInputs
	owner := log.Steps["framing_questions"]
	if position.Owner == nil || position.Wave == nil || len(position.Members) != 1 || len(position.Wave.AssignmentRefs) != 1 || owner.ExpectedInputs < 1 || owner.ExpectedInputs > len(position.Owner.Inputs) {
		return result, errors.New("Questions captured plan lacks its actual original input boundary")
	}
	member := position.Members[0]
	if member.Row.DecisionRef == nil || member.Row.AssignmentArtifactRef != position.Wave.AssignmentRefs[0] {
		return result, errors.New("Questions captured plan lacks its original member decision")
	}
	var work waveCallV8
	var err error
	if member.Request.BlobRef != "" {
		work, err = binding.hydrateWaveMember(reader, state, position, member)
	} else {
		resolution, e := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
		if e != nil {
			return result, e
		}
		decision, e := readJSON[AssignmentDecisionV1](reader, *member.Row.DecisionRef)
		if e != nil {
			return result, e
		}
		principal, e := semanticQuestionPrincipalFromOwnerV8(reader, resolution, member.Owner, decision)
		if e != nil {
			return result, e
		}
		operands, e := readSemanticQuestionOperandsV8(reader, state)
		if e != nil {
			return result, e
		}
		var number int
		if _, e := fmt.Sscanf(member.Owner.AssignmentRef, "assignment-%06d", &number); e != nil || number < 1 || fmt.Sprintf("assignment-%06d", number) != member.Owner.AssignmentRef {
			return result, errors.New("Questions captured plan lacks its original assignment number")
		}
		prepared, e := prepareSemanticQuestionCallBytesV8(reader, state, resolution, operands, principal, number, member.Row.DecisionRef)
		if e != nil {
			return result, e
		}
		work = waveCallV8{call: prepared.Work.call, envelope: prepared.Work.envelope, wire: prepared.Work.wire, requestRef: prepared.Work.requestRef}
		result.Blobs = append(result.Blobs, prepared.Blobs...)
		_, err = hydrateSemanticQuestionCallFromOwnerV8(reader, member.Row, member.Owner, work.envelope, state.Configuration.BundleBinding.Content, position.WaveRef, nil)
	}
	if err != nil {
		return result, err
	}
	planRef := position.PlanRef
	if position.Plan == nil {
		resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
		if err != nil {
			return result, err
		}
		if resolution.EffectiveProfile.FramingMaxParallelCalls == nil {
			return result, errors.New("Questions initial plan lacks captured capacity")
		}
		plan, err := buildParallelCallPlan(parallelPlanInput{StageRef: "framing", CallFamilyRef: position.Wave.WaveRef, Mode: position.Wave.Mode, ConfiguredMaxParallelCalls: *resolution.EffectiveProfile.FramingMaxParallelCalls, AssignmentWaveRef: position.WaveRef}, []parallelCallInput{{TaskRef: work.call.TaskRef, AssignmentRef: member.Row.AssignmentArtifactRef, PrefixKey: "semantic-questions"}})
		if err != nil {
			return result, err
		}
		blob, err := prepareWaveJSON(plan)
		if err != nil {
			return result, err
		}
		planRef = blob.Ref
		result.Blobs = append(result.Blobs, blob)
	}
	if work.call.AssignmentRef != member.Row.AssignmentArtifactRef || work.call.DecisionRef != *member.Row.DecisionRef || work.call.TaskRef != member.Owner.TaskRef {
		return result, errors.New("Questions captured request differs from its actual member")
	}
	result.BaseInputCount = owner.ExpectedInputs
	result.Inputs = []ArtifactRef{{AssignmentArtifactV1, member.Row.AssignmentArtifactRef}, {AssignmentDecisionArtifactV1, *member.Row.DecisionRef}, {request.ExecutorRequestSchemaV8, work.requestRef}, {AssignmentWaveArtifactV1, position.WaveRef}, {ParallelCallPlanArtifactV1, planRef}}
	return result, nil
}
