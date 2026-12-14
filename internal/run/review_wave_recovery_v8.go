package run

import (
	"errors"
	"fmt"
	"time"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/review"
	"github.com/wikey/chorus-review/internal/store"
)

func (reviewCallsRecordedBindingV8) prepareWaveSupply(reader *store.Store, state State, failure assignmentRecoveryFailure, action assignmentRecoveryActionV1) (preparedStageSupply, error) {
	prepared, err := readCapturedReviewExecutionV8(reader, state)
	if err != nil {
		return preparedStageSupply{}, err
	}
	return prepareStageSupplyV8(reader, state, prepared, failure, action)
}

func (reviewCallsRecordedBindingV8) recoveryWaveCapacity(reader *store.Store, state State, position wavePosition) (int, error) {
	resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
	if err != nil {
		return 0, err
	}
	limit := resolution.EffectiveProfile.ReviewMaxParallelCalls
	if position.Plan == nil || position.Plan.AssignmentWaveRef != position.WaveRef || position.Plan.ConfiguredMaxParallelCalls != limit {
		return 0, errors.New("Review recovery capacity differs from its actual captured originating plan")
	}
	return limit, nil
}

// This recipe returns private records only. Common preparation owns the actual
// unresolved set, supersessions, publication addresses, capture and commit.
func (reviewCallsRecordedBindingV8) prepareWaveRecoveryRecipe(reader *store.Store, state State, admitted []waveRecoveryValidatedMember, interaction string, answer store.ContentRef, capacity int, at time.Time) (preparedWaveRecoveryRecipe, error) {
	recipe := preparedWaveRecoveryRecipe{}
	ordered := make([]waveRecoveryValidatedMember, 0, len(admitted))
	for _, member := range admitted {
		if member.Supply != nil {
			ordered = append(ordered, member)
		}
	}
	for _, member := range admitted {
		if member.Supply == nil {
			ordered = append(ordered, member)
		}
	}
	var prepared catalog.PreparedConfigurationV3
	var sources []catalog.MaterializedSource
	constructionReady := false
	calls := []preparedCall{}
	owners := map[store.ContentRef]AssignmentV1{}
	for i, original := range ordered {
		number := state.AssignmentExecution.NextAssignmentNumber + i
		if original.Supply != nil {
			member, err := prepareReviewRecoverySupplyMember(original, interaction, answer, number, at)
			if err != nil {
				return recipe, err
			}
			recipe.Members = append(recipe.Members, member)
			owners[member.Row.AssignmentArtifactRef] = member.Owner
			continue
		}
		if !constructionReady {
			var err error
			prepared, sources, err = restorePreparedV8(reader, state, *reviewStep(&state))
			if err != nil {
				return recipe, err
			}
			constructionReady = true
		}
		index := -1
		for j, role := range prepared.Roles {
			if role.Role.RoleID == original.Failure.Assignment.RoleID {
				index = j
				break
			}
		}
		if index < 0 {
			return recipe, errors.New("Review recovery retry is outside its captured roster")
		}
		chosen := original.Failure.CurrentTarget
		if original.Action.Action == "dispatch_target" {
			chosen = original.Action.TargetRef
		}
		position := -1
		for j, target := range prepared.CapturedTargets {
			if target.TargetRef == chosen {
				position = j
				break
			}
		}
		if position < 0 {
			return recipe, errors.New("Review recovery retry target is outside its captured registry")
		}
		call, blobs, err := prepareReviewCallBytesV8(reader, prepared, sources, state.Configuration.Resolution.Content, index, position, number, original.Failure.Assignment.AttemptNumber+1, prepared.Roles[index].Role, prepared.CapturedTargets[position], interaction, state.Run.RunID+":"+interaction, &original.Failure.AssignmentContent, &reviewCallAuthority{AnswerRef: answer, OperatorInputRef: answer, Action: original.Action.Action}, "")
		if err != nil {
			return recipe, err
		}
		owner, err := privateWaveJSON[AssignmentV1](blobs, call.AssignmentRef)
		if err != nil {
			return recipe, err
		}
		decision, err := privateWaveJSON[AssignmentDecisionV1](blobs, call.AssignmentDecisionRef)
		if err != nil {
			return recipe, err
		}
		decisionRef := call.AssignmentDecisionRef
		row := AssignmentState{AssignmentRef: call.AssignmentID, AssignmentArtifactRef: call.AssignmentRef, Status: "authorized", DecisionRef: &decisionRef, AttemptRefs: []store.ContentRef{}}
		recipe.Members = append(recipe.Members, preparedWaveRecoveryMember{Original: original.Failure.AssignmentContent, Owner: owner, Decision: decision, Row: row, Inputs: []ArtifactRef{{AssignmentArtifactV1, call.AssignmentRef}, {AssignmentDecisionArtifactV1, decisionRef}, {request.ExecutorRequestSchemaV8, call.RequestRef}}, Blobs: blobs})
		owners[call.AssignmentRef] = owner
		calls = append(calls, call)
	}
	if len(calls) != 0 {
		family, err := prepareReviewFamilyBytes(capacity, "review-recovery-"+interaction, calls, nil, "review_control", &interaction, at, func(ref store.ContentRef) (AssignmentV1, error) {
			owner, exists := owners[ref]
			if !exists {
				return owner, errors.New("Review private recovery family lacks its prepared member")
			}
			return owner, nil
		})
		if err != nil {
			return recipe, err
		}
		wave, err := privateWaveJSON[AssignmentWaveV1](family.Blobs, family.WaveRef)
		if err != nil {
			return recipe, err
		}
		recipe.Family = &preparedWaveRecoveryFamily{Wave: wave, WaveRef: family.WaveRef, Plan: *family.Plan, PlanRef: family.PlanRef, Blobs: family.Blobs}
	}
	return recipe, nil
}

func prepareReviewRecoverySupplyMember(original waveRecoveryValidatedMember, interaction string, answer store.ContentRef, number int, at time.Time) (preparedWaveRecoveryMember, error) {
	member := preparedWaveRecoveryMember{Original: original.Failure.AssignmentContent}
	if original.Supply == nil {
		return member, errors.New("Review private supply lacks its original admission")
	}
	supply := original.Supply.Admitted
	parsed, ok := supply.Parsed.(review.Response)
	if !ok || supply.Admission.Fact.StructuredValueRef == nil {
		return member, errors.New("Review private supply lacks its accepted selected findings")
	}
	assignment := original.Failure.Assignment
	assignment.AssignmentRef = fmt.Sprintf("assignment-%06d", number)
	assignment.TargetPolicySource = "recovery_pin"
	assignment.AutomaticTargetAliases, assignment.AutomaticTargetRefs = []string{}, []string{}
	assignment.ApprovedDownstreamPinRef = &answer
	assignment.AutomaticTargetPosition, assignment.FallbackChainRef = nil, nil
	assignment.FallbackToleranceLimit, assignment.FallbackUnitsConsumed, assignment.FallbackUnitsRemaining = 0, 0, 0
	assignment.AttemptNumber++
	prior := original.Failure.Assignment.AssignmentRef
	assignment.PredecessorAssignmentRef = &prior
	if err := validateAssignment(assignment); err != nil {
		return member, err
	}
	owner, err := prepareWaveJSON(assignment)
	if err != nil {
		return member, err
	}
	decision := AssignmentDecisionV1{DecisionSchema: AssignmentDecisionArtifactV1, DecisionRef: fmt.Sprintf("decision-%06d", number), AssignmentRef: owner.Ref, Source: "operator_cue", Action: "operator_supply_response", PredecessorAssignmentRef: &original.Failure.AssignmentContent, AnswerRef: &answer, OperatorInputRef: &answer, CommittedAt: at.UTC().Format(time.RFC3339Nano)}
	if err := validateAssignmentDecision(decision); err != nil {
		return member, err
	}
	decisionBlob, err := prepareWaveJSON(decision)
	if err != nil {
		return member, err
	}
	admission, err := prepareWaveJSON(supply.Admission.Fact)
	if err != nil {
		return member, err
	}
	exact := wavePreparedBlob{Ref: framingRecoveryRecordRef(supply.Exact), Wire: supply.Exact}
	structured := wavePreparedBlob{Ref: framingRecoveryRecordRef(supply.Structured), Wire: supply.Structured}
	parse := wavePreparedBlob{Ref: framingRecoveryRecordRef(supply.ParseFact), Wire: supply.ParseFact}
	policy := wavePreparedBlob{Ref: framingRecoveryRecordRef(original.Supply.Policy), Wire: original.Supply.Policy}
	value := *supply.Admission.Fact.StructuredValueRef
	if value != structured.Ref {
		return member, errors.New("Review private supply structured bytes differ from their original admission")
	}
	wire := OperatorStageResponseV1{OperatorResponseSchema: "chorus-review.operator-stage-response.v1", AssignmentRef: owner.Ref, InteractionRef: interaction, Preparation: original.Action.Preparation, AnswerRef: answer, SourceAttemptRefs: append([]store.ContentRef{}, original.Failure.AttemptRefs...), ExactResponseRef: exact.Ref, CanonicalResponseContractRef: original.Failure.Assignment.CanonicalResponseContractRef, StructuredValueRef: &value, ParseFactRef: parse.Ref, AdmissionFactRef: &admission.Ref, SelectedTargetRef: original.Failure.CurrentTarget, StageSummary: operatorStageSummaryV1{"selected", len(parsed.Findings)}}
	output, err := prepareWaveJSON(wire)
	if err != nil {
		return member, err
	}
	member.Owner, member.Decision = assignment, decision
	member.Row = AssignmentState{AssignmentRef: assignment.AssignmentRef, AssignmentArtifactRef: owner.Ref, Status: "selected", DecisionRef: &decisionBlob.Ref, AttemptRefs: []store.ContentRef{}, OperatorResponseRef: &output.Ref, SelectedValueRef: &value, SelectedTargetRef: original.Failure.CurrentTarget}
	member.Inputs = []ArtifactRef{{AssignmentArtifactV1, owner.Ref}, {AssignmentDecisionArtifactV1, decisionBlob.Ref}}
	member.Outputs = []ArtifactRef{{"chorus-review.operator-stage-response.v1", output.Ref}}
	member.AdmissionFactRef = &admission.Ref
	member.Blobs = []wavePreparedBlob{policy, exact, structured, owner, decisionBlob, parse, admission, output}
	return member, nil
}
