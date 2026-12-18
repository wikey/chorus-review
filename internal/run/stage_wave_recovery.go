package run

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

type wavePreparedBlob struct {
	Ref  store.ContentRef
	Wire []byte
}

func prepareWaveJSON(value any) (wavePreparedBlob, error) {
	wire, err := json.Marshal(value)
	return wavePreparedBlob{Ref: framingRecoveryRecordRef(wire), Wire: wire}, err
}

type preparedWaveRetryMember struct {
	Owner       AssignmentV1
	Decision    AssignmentDecisionV1
	OwnerRef    store.ContentRef
	DecisionRef store.ContentRef
	RequestRef  store.ContentRef
	PrefixKey   string
	Blobs       []wavePreparedBlob
}

type waveRecoveryBinding interface {
	prepareWaveRetry(*store.Store, State, assignmentRecoveryFailure, assignmentRecoveryActionV1, string, store.ContentRef, int, time.Time) (preparedWaveRetryMember, error)
	prepareWaveSupply(*store.Store, State, assignmentRecoveryFailure, assignmentRecoveryActionV1) (preparedStageSupply, error)
}

type waveRecoveryCapacityBinding interface {
	recoveryWaveCapacity(*store.Store, State, wavePosition) (int, error)
}

type waveAnswerRejected struct {
	diagnostic string
	duplicate  bool
}

func (rejection *waveAnswerRejected) Error() string { return "operator_response_rejected" }

type preparedWaveRecovery struct {
	Stop      bool
	State     State
	Before    AssignmentExecutionState
	Answer    stageRecoveryAnswerTransition
	Capture   wavePreparedBlob
	Blobs     []wavePreparedBlob
	Timestamp time.Time
	// Display facts for the fresh Cue only; accepted-effect repair does not replay them.
	progressSupplied []string
}

type waveSupplyBinding interface {
	prepareWaveSupply(*store.Store, State, assignmentRecoveryFailure, assignmentRecoveryActionV1) (preparedStageSupply, error)
}

// These are private construction data, not execution or publication authority.
type waveRecoveryValidatedMember struct {
	Failure         assignmentRecoveryFailure
	Action          assignmentRecoveryActionV1
	AssignmentIndex int
	Supply          *preparedStageSupplyCommit
}

type preparedWaveRecoveryMember struct {
	Original         store.ContentRef
	Owner            AssignmentV1
	Decision         AssignmentDecisionV1
	Row              AssignmentState
	Inputs, Outputs  []ArtifactRef
	AdmissionFactRef *store.ContentRef
	Blobs            []wavePreparedBlob
}

type preparedWaveRecoveryFamily struct {
	Wave             AssignmentWaveV1
	WaveRef, PlanRef store.ContentRef
	Plan             ParallelCallPlanV1
	Blobs            []wavePreparedBlob
}

type preparedWaveRecoveryRecipe struct {
	Members []preparedWaveRecoveryMember
	Family  *preparedWaveRecoveryFamily
}

type waveRecoveryRecipeBinding interface {
	prepareWaveRecoveryRecipe(*store.Store, State, []waveRecoveryValidatedMember, string, store.ContentRef, int, time.Time) (preparedWaveRecoveryRecipe, error)
}

func prepareWaveRecoveryAnswer(reader *store.Store, description OperationDescription, state State, position wavePosition, cue waveCueInput, at time.Time) (preparedWaveRecovery, error) {
	fail := func(message string) (preparedWaveRecovery, error) { return preparedWaveRecovery{}, errors.New(message) }
	pending := position.Pending
	if pending == nil || !pending.Open || pending.Answer != nil || pending.Recovery == nil || pending.Recovery.InteractionID != cue.InteractionID || pending.Revision != int64(state.Run.Revision) || pending.Recovery.Revision != int64(state.Run.Revision) || state.PendingInteraction == nil || state.PendingInteraction.InteractionRef != cue.InteractionID || pending.Presented == nil || *pending.Presented != state.PendingInteraction.Brief || position.PendingID != cue.InteractionID || recoveryResponseContract(pending.Recovery) == "" || cue.Response.ResponseSchema != recoveryResponseContract(pending.Recovery) {
		return fail("wave recovery answer lacks its exact pending revision and owner")
	}
	if len(pending.Recovery.Failures) == 0 || position.WaveRef != pending.Recovery.Wave || position.Wave == nil || position.WaveStatus != "complete" || state.AssignmentExecution.NextAssignmentNumber < 1 {
		return fail("wave recovery answer has no recorded unresolved members")
	}
	if cue.Response.Action == "stop" {
		if len(cue.Response.AssignmentActions) != 0 {
			return fail("stop cannot contain assignment actions")
		}
		return preparedWaveRecovery{Stop: true, Timestamp: at, Answer: stageRecoveryAnswerTransition{InteractionRef: cue.InteractionID, AnswerRef: framingRecoveryRecordRef(cue.Answer)}, Blobs: []wavePreparedBlob{{Ref: framingRecoveryRecordRef(cue.Answer), Wire: cue.Answer}}}, nil
	}
	failures := pending.Recovery.Failures
	if pending.Recovery.RecoverySchema == scopedRecoveryInteractionSchema {
		selected, err := selectScopedRetrySubset(failures, cue.Response)
		if err != nil {
			return preparedWaveRecovery{}, err
		}
		failures = make([]ComputedRecoveryFailure, 0, len(selected))
		for _, item := range selected {
			failures = append(failures, item.member)
		}
	} else if cue.Response.Action != "resolve_assignments" || len(cue.Response.AssignmentActions) != len(failures) {
		return fail("wave recovery must resolve every recorded unresolved member")
	}
	actions := map[store.ContentRef]assignmentRecoveryActionV1{}
	for _, action := range cue.Response.AssignmentActions {
		if _, duplicate := actions[action.AssignmentRef]; duplicate {
			return fail("wave recovery repeats an assignment action")
		}
		actions[action.AssignmentRef] = action
	}
	// Validate the entire actual recorded set and prepare all supply admissions
	// before a domain recipe allocates any of its private records.
	validated := []waveRecoveryValidatedMember{}
	seen := map[store.ContentRef]bool{}
	retries := 0
	for _, failure := range failures {
		action, exists := actions[failure.Assignment]
		if !exists || seen[failure.Assignment] || failure.Step != description.StepRef || failure.AssignmentIndex < 0 || failure.AssignmentIndex >= len(state.AssignmentExecution.Assignments) {
			return fail("wave recovery differs from its complete recorded assignment set")
		}
		seen[failure.Assignment] = true
		row := state.AssignmentExecution.Assignments[failure.AssignmentIndex]
		if row.AssignmentArtifactRef != failure.Assignment || row.Status != "unresolved" || row.DecisionRef == nil || row.SupersededBy != nil {
			return fail("wave recovery lacks its exact unresolved current row")
		}
		owner, err := readJSON[AssignmentV1](reader, failure.Assignment)
		if err != nil {
			return preparedWaveRecovery{}, err
		}
		if owner.StageRef != description.StageRef || owner.StepRef != description.StepRef || owner.AssignmentRef != row.AssignmentRef || owner.RoleID != failure.Role {
			return fail("wave recovery predecessor belongs to another operation")
		}
		member := waveRecoveryValidatedMember{Failure: assignmentRecoveryFailure{Assignment: owner, AssignmentContent: failure.Assignment, Reason: failure.Reason, AttemptRefs: append([]store.ContentRef(nil), row.AttemptRefs...), WaveRef: pending.Recovery.Wave, CurrentTarget: failure.Target}, Action: action, AssignmentIndex: failure.AssignmentIndex}
		switch action.Action {
		case "retry_same_target", "dispatch_target":
			if !containsString(failure.Actions, "retry") || !containsString(failure.CompatibleTargets, failure.Target) || action.ResponsePath != "" || action.ResponseSHA256 != "" || action.Preparation != "" {
				return fail("wave retry contains unadvertised supply fields or action")
			}
			if action.Action == "retry_same_target" && action.TargetRef != "" {
				return fail("wave retry cannot carry a target selection")
			}
			if description.StepRef == "review" && description.StageRef == "review" {
				chosen := failure.Target
				if action.Action == "dispatch_target" {
					chosen = action.TargetRef
				}
				if pending.Recovery.RecoverySchema == scopedRecoveryInteractionSchema {
					if err := validateCapturedReviewChoice(reader, state, owner, action.Action, failure.Target, chosen); err != nil {
						return preparedWaveRecovery{}, err
					}
				} else if err := validateReviewRecoveryChoice(reader, state, owner, failure.Assignment, *pending.Presented, cue.InteractionID, action.Action, failure.Target, chosen); err != nil {
					return preparedWaveRecovery{}, err
				}
			} else if action.Action == "dispatch_target" && (action.TargetRef == "" || action.TargetRef == failure.Target || !containsString(failure.CompatibleTargets, action.TargetRef)) {
				return fail("wave recovery target is outside its captured member menu")
			}
			retries++
		case "operator_supply_response":
			if !containsString(failure.Actions, "supply") || len(row.AttemptRefs) == 0 || action.TargetRef != "" || !validPreparation(action.Preparation) {
				return fail("wave member was not eligible for operator supply")
			}
			binding, ok := description.Wave.(waveSupplyBinding)
			if !ok {
				return fail("wave lacks its typed private supply preparation")
			}
			value, err := binding.prepareWaveSupply(reader, state, member.Failure, action)
			if err != nil {
				return preparedWaveRecovery{}, err
			}
			if value.Rejected {
				return preparedWaveRecovery{}, &waveAnswerRejected{diagnostic: value.RejectionReason, duplicate: value.DuplicateMember}
			}
			admission, err := prepareStageSupplyAdmission(cue.InteractionID, preparedRecoverySupply{Failure: member.Failure, Action: action, Value: value})
			if err != nil {
				return preparedWaveRecovery{}, err
			}
			member.Supply = &admission
		default:
			return fail("wave recovery contains an unadvertised member action")
		}
		validated = append(validated, member)
	}
	capacity := 0
	if retries != 0 {
		if binding, ok := description.Wave.(waveRecoveryCapacityBinding); ok {
			var err error
			capacity, err = binding.recoveryWaveCapacity(reader, state, position)
			if err != nil {
				return preparedWaveRecovery{}, err
			}
		} else {
			if position.Plan == nil || position.Plan.AssignmentWaveRef != pending.Recovery.Wave {
				return fail("wave recovery lacks its original captured capacity plan")
			}
			capacity = position.Plan.ConfiguredMaxParallelCalls
		}
	}
	answerRef := framingRecoveryRecordRef(cue.Answer)
	var recipe preparedWaveRecoveryRecipe
	var err error
	if binding, ok := description.Wave.(waveRecoveryRecipeBinding); ok {
		recipe, err = binding.prepareWaveRecoveryRecipe(reader, state, validated, cue.InteractionID, answerRef, capacity, at)
	} else {
		recipe, err = prepareDefaultWaveRecoveryRecipe(reader, description, state, validated, cue.InteractionID, answerRef, capacity, at)
	}
	if err != nil {
		return preparedWaveRecovery{}, err
	}
	if len(recipe.Members) != len(validated) {
		return fail("private recovery recipe does not cover the complete admitted set")
	}
	byOriginal := map[store.ContentRef]waveRecoveryValidatedMember{}
	for _, member := range validated {
		byOriginal[member.Failure.AssignmentContent] = member
	}
	next := state
	next.Steps = append([]StepState(nil), state.Steps...)
	next.AssignmentExecution = captureExecutionBeforeMutation(state.AssignmentExecution)
	step := stepByRef(&next, description.StepRef)
	if step == nil || step.Status != "awaiting_input" {
		return fail("wave recovery owner is not pending")
	}
	before := captureExecutionBeforeMutation(next.AssignmentExecution)
	firstInput, firstOutput := len(step.Inputs), len(step.Outputs)
	prepared := preparedWaveRecovery{Timestamp: at, Before: before, Blobs: []wavePreparedBlob{{Ref: answerRef, Wire: cue.Answer}}}
	prepared.Answer = stageRecoveryAnswerTransition{InteractionRef: cue.InteractionID, AnswerRef: answerRef, FirstInput: firstInput, Inputs: []ArtifactRef{{ArtifactType: "chorus-review.cue-response.v2", Content: answerRef}}}
	if pending.Recovery.RecoverySchema == scopedRecoveryInteractionSchema {
		prepared.Answer.ScopedRetry = &acceptedScopedRetry{Members: []scopedRetryMember{}}
	}
	step.Inputs = append(append([]ArtifactRef(nil), step.Inputs...), prepared.Answer.Inputs...)
	step.Outputs = append([]ArtifactRef(nil), step.Outputs...)
	retryRefs := []store.ContentRef{}
	used := map[store.ContentRef]bool{}
	for i, member := range recipe.Members {
		original, exists := byOriginal[member.Original]
		if !exists || used[member.Original] {
			return fail("private recovery recipe repeats or changes its admitted predecessor")
		}
		used[member.Original] = true
		number := before.NextAssignmentNumber + i
		expectedID := fmt.Sprintf("assignment-%06d", number)
		row, owner, decision := member.Row, member.Owner, member.Decision
		if row.AssignmentRef != expectedID || owner.AssignmentRef != expectedID || owner.ConfigurationResolutionRef != original.Failure.Assignment.ConfigurationResolutionRef || owner.StageRef != description.StageRef || owner.StepRef != description.StepRef || owner.RoleID != original.Failure.Assignment.RoleID || owner.PredecessorAssignmentRef == nil || *owner.PredecessorAssignmentRef != original.Failure.Assignment.AssignmentRef || owner.TargetPolicySource != "recovery_pin" || row.DecisionRef == nil || len(row.AttemptRefs) != 0 || row.SupersededBy != nil {
			return fail("private recovery member differs from its actual predecessor or contiguous allocation")
		}
		ownerBlob, err := prepareWaveJSON(owner)
		if err != nil {
			return preparedWaveRecovery{}, err
		}
		decisionBlob, err := prepareWaveJSON(decision)
		if err != nil {
			return preparedWaveRecovery{}, err
		}
		if ownerBlob.Ref != row.AssignmentArtifactRef || decisionBlob.Ref != *row.DecisionRef || decision.AssignmentRef != row.AssignmentArtifactRef || decision.Source != "operator_cue" || decision.Action != original.Action.Action || decision.PredecessorAssignmentRef == nil || *decision.PredecessorAssignmentRef != member.Original || decision.AnswerRef == nil || *decision.AnswerRef != answerRef || decision.OperatorInputRef == nil || *decision.OperatorInputRef != answerRef {
			return fail("private recovery member lacks its admitted decision and raw answer joins")
		}
		expectedInputs := []ArtifactRef{{AssignmentArtifactV1, row.AssignmentArtifactRef}, {AssignmentDecisionArtifactV1, *row.DecisionRef}}
		if original.Supply == nil {
			chosen := original.Failure.CurrentTarget
			if original.Action.Action == "dispatch_target" {
				chosen = original.Action.TargetRef
			}
			if row.Status != "authorized" || row.SelectedValueRef != nil || row.OperatorResponseRef != nil || len(member.Outputs) != 0 || member.AdmissionFactRef != nil || len(member.Inputs) != 3 || member.Inputs[2].ArtifactType != request.ExecutorRequestSchemaV8 || member.Inputs[2].Content.BlobRef == "" || decision.SelectedTargetRef != chosen {
				return fail("private retry differs from its captured action or request")
			}
			expectedInputs = append(expectedInputs, member.Inputs[2])
			retryRefs = append(retryRefs, row.AssignmentArtifactRef)
			if scoped := prepared.Answer.ScopedRetry; scoped != nil {
				scoped.Members = append(scoped.Members, scopedRetryMember{AssignmentIndex: original.AssignmentIndex, Replacement: row.AssignmentArtifactRef})
			}
		} else {
			value := original.Supply.Admitted.Admission.Fact.StructuredValueRef
			if row.Status != "selected" || row.OperatorResponseRef == nil || row.SelectedValueRef == nil || value == nil || *row.SelectedValueRef != *value || row.SelectedTargetRef != original.Failure.CurrentTarget || len(member.Outputs) != 1 || member.Outputs[0].ArtifactType != "chorus-review.operator-stage-response.v1" || member.Outputs[0].Content != *row.OperatorResponseRef || member.AdmissionFactRef == nil {
				return fail("private supply differs from its originally admitted structured selection")
			}
			prepared.Answer.Supplies = append(prepared.Answer.Supplies, AcceptedRecoverySupply{AssignmentIndex: original.AssignmentIndex, AdmissionFactRef: *member.AdmissionFactRef})
			if description.StageRef == "review" && description.StepRef == "review" {
				prepared.progressSupplied = append(prepared.progressSupplied, owner.RoleID)
			}
		}
		if len(expectedInputs) != len(member.Inputs) {
			return fail("private recovery input addresses differ from their prepared member")
		}
		for j, input := range expectedInputs {
			if input != member.Inputs[j] {
				return fail("private recovery input order differs from its prepared member")
			}
		}
		prior := &next.AssignmentExecution.Assignments[original.AssignmentIndex]
		id := row.AssignmentRef
		prior.Status, prior.SupersededBy = "superseded", &id
		next.AssignmentExecution.Assignments = append(next.AssignmentExecution.Assignments, row)
		next.AssignmentExecution.NextAssignmentNumber++
		step.Inputs = append(step.Inputs, member.Inputs...)
		step.Outputs = append(step.Outputs, member.Outputs...)
		prepared.Blobs = append(prepared.Blobs, member.Blobs...)
	}
	if (recipe.Family == nil) != (len(retryRefs) == 0) {
		return fail("private recovery inference family contradicts its calls-only members")
	}
	if family := recipe.Family; family != nil {
		if family.Plan.AssignmentWaveRef != family.WaveRef || family.Plan.StageRef != description.StageRef || family.Plan.ConfiguredMaxParallelCalls != capacity || family.Plan.InteractionRef == nil || *family.Plan.InteractionRef != cue.InteractionID || family.Wave.InteractionRef == nil || *family.Wave.InteractionRef != cue.InteractionID || len(family.Wave.AssignmentRefs) != len(retryRefs) {
			return fail("private recovery family differs from its captured capacity or interaction")
		}
		for i, ref := range retryRefs {
			if family.Wave.AssignmentRefs[i] != ref {
				return fail("private recovery family changed its recorded retry order")
			}
		}
		waveBlob, err := prepareWaveJSON(family.Wave)
		if err != nil {
			return preparedWaveRecovery{}, err
		}
		planBlob, err := prepareWaveJSON(family.Plan)
		if err != nil {
			return preparedWaveRecovery{}, err
		}
		if waveBlob.Ref != family.WaveRef || planBlob.Ref != family.PlanRef {
			return fail("private recovery family bytes differ from their prepared references")
		}
		if scoped := prepared.Answer.ScopedRetry; scoped != nil {
			scoped.Wave = family.WaveRef
		}
		prepared.Blobs = append(prepared.Blobs, family.Blobs...)
		next.AssignmentExecution.Waves = append(next.AssignmentExecution.Waves, AssignmentWaveState{WaveRef: family.Wave.WaveRef, ArtifactRef: family.WaveRef, Status: "authorized"})
		step.Inputs = append(step.Inputs, ArtifactRef{AssignmentWaveArtifactV1, family.WaveRef}, ArtifactRef{ParallelCallPlanArtifactV1, family.PlanRef})
	}
	for _, blob := range prepared.Blobs {
		if framingRecoveryRecordRef(blob.Wire) != blob.Ref {
			return fail("private recovery bytes differ from their prepared reference")
		}
	}
	step.Status, next.Run.Status, next.PendingInteraction = "running", "running", nil
	next.NextStepRef = &step.StepRef
	next.Run.Revision++
	if err := validateState(next); err != nil {
		return preparedWaveRecovery{}, err
	}
	capture, err := recoveryCapturePreparedWave(next, *step, before, prepared.Answer, firstInput+1, &stageOutputTransition{First: firstOutput, Outputs: append([]ArtifactRef(nil), step.Outputs[firstOutput:]...)})
	if err != nil {
		return preparedWaveRecovery{}, err
	}
	prepared.Capture, err = prepareWaveJSON(capture)
	if err != nil {
		return preparedWaveRecovery{}, err
	}
	prepared.Blobs = append(prepared.Blobs, prepared.Capture)
	prepared.State = next
	return prepared, nil
}

func privateWaveJSON[T any](blobs []wavePreparedBlob, ref store.ContentRef) (T, error) {
	var value T
	for _, blob := range blobs {
		if blob.Ref == ref {
			err := json.Unmarshal(blob.Wire, &value)
			return value, err
		}
	}
	return value, errors.New("private recovery record is missing its prepared bytes")
}

func prepareDefaultWaveRecoveryRecipe(reader *store.Store, description OperationDescription, state State, members []waveRecoveryValidatedMember, interaction string, answer store.ContentRef, capacity int, at time.Time) (preparedWaveRecoveryRecipe, error) {
	recipe := preparedWaveRecoveryRecipe{}
	wave := AssignmentWaveV1{WaveSchema: AssignmentWaveArtifactV1, WaveRef: fmt.Sprintf("%s-wave-%06d", description.StepRef, len(state.AssignmentExecution.Waves)+1), AssignmentRefs: []store.ContentRef{}, Mode: "recovery", PlannedStartOffsets: []plannedStartOffsetV1{}, InteractionRef: &interaction}
	calls := []parallelCallInput{}
	for i, original := range members {
		number := state.AssignmentExecution.NextAssignmentNumber + i
		member := preparedWaveRecoveryMember{Original: original.Failure.AssignmentContent}
		if original.Supply == nil {
			binding, ok := description.Wave.(waveRecoveryBinding)
			if !ok {
				return recipe, errors.New("wave lacks its typed private retry preparation")
			}
			retry, err := binding.prepareWaveRetry(reader, state, original.Failure, original.Action, interaction, answer, number, at)
			if err != nil {
				return recipe, err
			}
			decision := retry.DecisionRef
			member.Owner, member.Decision = retry.Owner, retry.Decision
			member.Row = AssignmentState{AssignmentRef: retry.Owner.AssignmentRef, AssignmentArtifactRef: retry.OwnerRef, Status: "authorized", DecisionRef: &decision, AttemptRefs: []store.ContentRef{}}
			member.Inputs = []ArtifactRef{{AssignmentArtifactV1, retry.OwnerRef}, {AssignmentDecisionArtifactV1, decision}, {request.ExecutorRequestSchemaV8, retry.RequestRef}}
			member.Blobs = retry.Blobs
			wave.AssignmentRefs = append(wave.AssignmentRefs, retry.OwnerRef)
			wave.PlannedStartOffsets = append(wave.PlannedStartOffsets, plannedStartOffsetV1{AssignmentRef: retry.OwnerRef, OffsetMS: 0})
			calls = append(calls, parallelCallInput{TaskRef: retry.Owner.TaskRef, AssignmentRef: retry.OwnerRef, PrefixKey: retry.PrefixKey})
		} else {
			row, inputs, output, blobs, fact, err := prepareWaveOperatorMember(original.Failure, original.Action, *original.Supply, interaction, answer, number, at)
			if err != nil {
				return recipe, err
			}
			member.Row, member.Inputs, member.Outputs, member.Blobs, member.AdmissionFactRef = row, inputs, []ArtifactRef{output}, blobs, &fact
			member.Owner, err = privateWaveJSON[AssignmentV1](blobs, row.AssignmentArtifactRef)
			if err != nil {
				return recipe, err
			}
			member.Decision, err = privateWaveJSON[AssignmentDecisionV1](blobs, *row.DecisionRef)
			if err != nil {
				return recipe, err
			}
		}
		recipe.Members = append(recipe.Members, member)
	}
	if len(calls) != 0 {
		waveBlob, err := prepareWaveJSON(wave)
		if err != nil {
			return recipe, err
		}
		plan, err := buildParallelCallPlan(parallelPlanInput{StageRef: description.StageRef, CallFamilyRef: wave.WaveRef, Mode: wave.Mode, InteractionRef: &interaction, ConfiguredMaxParallelCalls: capacity, AssignmentWaveRef: waveBlob.Ref}, calls)
		if err != nil || plan == nil {
			return recipe, fmt.Errorf("prepared recovery wave plan: %w", err)
		}
		planBlob, err := prepareWaveJSON(plan)
		if err != nil {
			return recipe, err
		}
		recipe.Family = &preparedWaveRecoveryFamily{Wave: wave, WaveRef: waveBlob.Ref, Plan: *plan, PlanRef: planBlob.Ref, Blobs: []wavePreparedBlob{waveBlob, planBlob}}
	}
	return recipe, nil
}

func prepareWaveOperatorMember(original assignmentRecoveryFailure, action assignmentRecoveryActionV1, supply preparedStageSupplyCommit, interaction string, answerRef store.ContentRef, number int, at time.Time) (AssignmentState, []ArtifactRef, ArtifactRef, []wavePreparedBlob, store.ContentRef, error) {
	fail := func(err error) (AssignmentState, []ArtifactRef, ArtifactRef, []wavePreparedBlob, store.ContentRef, error) {
		return AssignmentState{}, nil, ArtifactRef{}, nil, store.ContentRef{}, err
	}
	assignment := original.Assignment
	assignment.AssignmentRef = fmt.Sprintf("assignment-%06d", number)
	assignment.TargetPolicySource = "recovery_pin"
	assignment.AutomaticTargetAliases, assignment.AutomaticTargetRefs = []string{}, []string{}
	pin := assignment.ApprovedDownstreamPinRef
	if pin == nil {
		pin = &original.AssignmentContent
	}
	assignment.ApprovedDownstreamPinRef = pin
	assignment.AutomaticTargetPosition, assignment.FallbackChainRef = nil, nil
	assignment.FallbackToleranceLimit, assignment.FallbackUnitsConsumed, assignment.FallbackUnitsRemaining = 0, 0, 0
	assignment.AttemptNumber++
	priorID := original.Assignment.AssignmentRef
	assignment.PredecessorAssignmentRef = &priorID
	assignment.TaskRef = original.Assignment.TaskRef + "-recovery-" + interaction
	if err := validateAssignment(assignment); err != nil {
		return fail(err)
	}
	owner, err := prepareWaveJSON(assignment)
	if err != nil {
		return fail(err)
	}
	decision := AssignmentDecisionV1{DecisionSchema: AssignmentDecisionArtifactV1, DecisionRef: fmt.Sprintf("decision-%06d", number), AssignmentRef: owner.Ref, Source: "operator_cue", Action: "operator_supply_response", PredecessorAssignmentRef: &original.AssignmentContent, AnswerRef: &answerRef, OperatorInputRef: &answerRef, CommittedAt: at.UTC().Format(time.RFC3339Nano)}
	if err := validateAssignmentDecision(decision); err != nil {
		return fail(err)
	}
	decisionBlob, err := prepareWaveJSON(decision)
	if err != nil {
		return fail(err)
	}
	fact, err := prepareWaveJSON(supply.Admitted.Admission.Fact)
	if err != nil {
		return fail(err)
	}
	exact := wavePreparedBlob{Ref: framingRecoveryRecordRef(supply.Admitted.Exact), Wire: supply.Admitted.Exact}
	structured := wavePreparedBlob{Ref: framingRecoveryRecordRef(supply.Admitted.Structured), Wire: supply.Admitted.Structured}
	policy := wavePreparedBlob{Ref: framingRecoveryRecordRef(supply.Policy), Wire: supply.Policy}
	parse := wavePreparedBlob{Ref: framingRecoveryRecordRef(supply.Admitted.ParseFact), Wire: supply.Admitted.ParseFact}
	value := structured.Ref
	operator := OperatorStageResponseV1{OperatorResponseSchema: "chorus-review.operator-stage-response.v1", AssignmentRef: owner.Ref, InteractionRef: interaction, Preparation: action.Preparation, AnswerRef: answerRef, SourceAttemptRefs: append([]store.ContentRef(nil), original.AttemptRefs...), ExactResponseRef: exact.Ref, CanonicalResponseContractRef: original.Assignment.CanonicalResponseContractRef, StructuredValueRef: &value, ParseFactRef: parse.Ref, AdmissionFactRef: &fact.Ref, StageSummary: operatorStageSummaryV1{"selected", stageItemCount(supply.Admitted.Parsed)}}
	output, err := prepareWaveJSON(operator)
	if err != nil {
		return fail(err)
	}
	selected := output.Ref
	row := AssignmentState{AssignmentRef: assignment.AssignmentRef, AssignmentArtifactRef: owner.Ref, Status: "selected", DecisionRef: &decisionBlob.Ref, AttemptRefs: []store.ContentRef{}, OperatorResponseRef: &selected, SelectedValueRef: &value, SelectedTargetRef: original.CurrentTarget}
	return row, []ArtifactRef{{AssignmentArtifactV1, owner.Ref}, {AssignmentDecisionArtifactV1, decisionBlob.Ref}}, ArtifactRef{"chorus-review.operator-stage-response.v1", output.Ref}, []wavePreparedBlob{policy, exact, structured, owner, decisionBlob, parse, fact, output}, fact.Ref, nil
}

func commitWaveRecoveryAnswer(run *waveRun, description OperationDescription, position wavePosition, state State) error {
	if run.cue == nil {
		return errors.New("wave recovery effect lacks its fresh answer input")
	}
	prepared, err := prepareWaveRecoveryAnswer(run.reader, description, state, position, *run.cue, run.service.now()())
	if err != nil {
		return err
	}
	return commitPreparedWaveRecovery(run, description, prepared)
}

func commitPreparedWaveRecovery(run *waveRun, description OperationDescription, prepared preparedWaveRecovery) error {
	written := map[store.ContentRef]bool{}
	for _, blob := range prepared.Blobs {
		if written[blob.Ref] {
			continue
		}
		ref, err := run.reader.PutBlob(blob.Wire)
		if err != nil {
			return err
		}
		if ref != blob.Ref {
			return errors.New("prepared wave recovery record changed before commit")
		}
		written[ref] = true
	}
	if prepared.Stop {
		return emitAnsweredInteractionRunLogV2(run.writer, run.reader, run.runDir, prepared.Timestamp, description.StageRef, description.StepRef, prepared.Answer.InteractionRef, "stop", prepared.Answer.AnswerRef)
	}
	if err := emitAcceptedRecoveryCommitRunLogV2(run.writer, run.reader, run.runDir, prepared.Timestamp, description.StageRef, description.StepRef, prepared.Answer, prepared.Capture.Ref); err != nil {
		return err
	}
	return nil
}
