package run

import (
	"errors"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
	productschema "github.com/wikey/chorus-review/schemas"
	"time"
)

// Temporary description lookup for migrated Framing callers. It selects no
// successor and carries no persisted route or execution capability.
func sharedFramingWaveDescriptionV8(step string) (OperationDescription, bool) {
	switch step {
	case "framing_ballots":
		return rawBallotOperationDescription(), true
	case "framing_counsel":
		return counselOperationDescription(), true
	case "framing_questions":
		return semanticQuestionOperationDescription(), true
	default:
		return OperationDescription{}, false
	}
}

func sharedWaveDescriptionV8(step string) (OperationDescription, bool) {
	if description, found := sharedFramingWaveDescriptionV8(step); found {
		return description, true
	}
	return sharedOptionsWaveDescriptionV8(step)
}

// Framing bindings share recorded coordinates and private record construction,
// not an action/effect loop. runStageEngine remains the sole lifecycle.
func locateFramingWaveV8(reader *store.Store, state State, log ReducedRunLog, stepRef, resultType string, requestInputs ...func([]ArtifactRef, []waveMemberPosition) []ArtifactRef) (wavePosition, error) {
	step := stepByRef(&state, stepRef)
	if step == nil {
		return wavePosition{}, errors.New("raw ballots lack admitted Framing step")
	}
	position := wavePosition{Owner: step}
	if state.PendingInteraction != nil {
		position.PendingID = state.PendingInteraction.InteractionRef
		pending, exists := log.Interactions[position.PendingID]
		if !exists {
			return wavePosition{}, errors.New("ballot pending position lacks its recorded interaction")
		}
		position.Pending = &pending
	}
	if ref, published := publishedStepOutput(step, resultType); published {
		position.PublishedResult = ref
		return position, nil
	}
	rows := map[store.ContentRef]AssignmentState{}
	for _, row := range state.AssignmentExecution.Assignments {
		if _, duplicate := rows[row.AssignmentArtifactRef]; duplicate {
			return wavePosition{}, errors.New("ballot binding found duplicate recorded member rows")
		}
		rows[row.AssignmentArtifactRef] = row
	}
	originals, authorized := 0, 0
	for _, input := range step.Inputs {
		if input.ArtifactType != AssignmentWaveArtifactV1 {
			continue
		}
		wave, err := readJSON[AssignmentWaveV1](reader, input.Content)
		if err != nil {
			// This is the existing exploratory wave scan, not a designated read.
			continue
		}
		original := false
		if len(wave.AssignmentRefs) != 0 {
			first, err := readJSON[AssignmentV1](reader, wave.AssignmentRefs[0])
			original = err == nil && first.TargetPolicySource == "approved_downstream_pin" && first.PredecessorAssignmentRef == nil
		}
		if original {
			originals++
			if originals > 1 {
				return wavePosition{}, errors.New("initial ballot has duplicate profile-policy wave")
			}
		}
		status := framingWaveStatusV8(state, input.Content)
		if status != "authorized" && status != "complete" {
			continue
		}
		if status == "authorized" {
			authorized++
			if authorized > 1 {
				return wavePosition{}, errors.New("ballot binding has multiple current authorized waves")
			}
		}
		if position.Wave == nil || status == "authorized" || position.WaveStatus != "authorized" {
			copy := wave
			position.Wave, position.WaveRef, position.WaveStatus = &copy, input.Content, status
		}
	}
	if stepRef == "framing_ballots" && position.WaveStatus == "complete" {
		var ref store.ContentRef
		if pending := position.Pending; pending != nil && pending.Open && pending.Recovery != nil && pending.Recovery.RecoverySchema == scopedRecoveryInteractionSchema && pending.Recovery.RefreshOf == "" && pending.Requested != nil && pending.Requested.Stage == step.StageRef && pending.Requested.Step == stepRef {
			// Cue must use the admitted pending wave, not a more recent
			// completed retry wave from the same owner.
			ref = pending.Recovery.Wave
		} else {
			var err error
			ref, err = newestSettledScopedResidual(log, step, position.WaveRef)
			if err != nil {
				return wavePosition{}, err
			}
		}
		if ref.BlobRef != "" && ref != position.WaveRef {
			wave, err := readSettledScopedRecoveryWave(reader, log, step, ref, rows)
			if err != nil {
				return wavePosition{}, err
			}
			position.Wave, position.WaveRef = &wave, ref
		}
	}
	if position.Wave == nil {
		for _, row := range state.AssignmentExecution.Assignments {
			if row.Status != "authorized" && row.Status != "running" {
				continue
			}
			owner, err := readJSON[AssignmentV1](reader, row.AssignmentArtifactRef)
			if err != nil {
				return wavePosition{}, err
			}
			if owner.StepRef == stepRef {
				position.Members = append(position.Members, waveMemberPosition{Owner: owner, Row: row})
			}
		}
		// The original wave row precedes the step-input suffix. It is an
		// admitted coordinate, unlike an unreferenced blob found on disk.
		for _, row := range state.AssignmentExecution.Waves {
			candidate, err := readJSON[AssignmentWaveV1](reader, row.ArtifactRef)
			if err != nil || len(candidate.AssignmentRefs) == 0 || len(candidate.AssignmentRefs) != len(position.Members) {
				continue
			}
			matches := true
			for index, ref := range candidate.AssignmentRefs {
				matches = matches && position.Members[index].Row.AssignmentArtifactRef == ref
			}
			if !matches {
				continue
			}
			if position.Wave != nil {
				return wavePosition{}, errors.New("partial ballot preparation has duplicate original waves")
			}
			position.Wave, position.WaveRef, position.WaveStatus = &candidate, row.ArtifactRef, row.Status
		}
		if position.Wave == nil {
			return position, nil
		}
		position.Members = nil
	}
	for index, input := range step.Inputs {
		if input.ArtifactType != AssignmentWaveArtifactV1 || input.Content != position.WaveRef || index+1 >= len(step.Inputs) {
			continue
		}
		designated := step.Inputs[index+1]
		if designated.ArtifactType != ParallelCallPlanArtifactV1 {
			continue
		}
		// This published wave→plan coordinate is a required read, not a
		// missing-construction opportunity or an exploratory candidate.
		plan, err := readJSON[ParallelCallPlanV1](reader, designated.Content)
		if err != nil {
			return wavePosition{}, err
		}
		if plan.AssignmentWaveRef != position.WaveRef {
			return wavePosition{}, errors.New("current captured plan differs from its published wave coordinate")
		}
		position.Plan, position.PlanRef = &plan, designated.Content
	}
	if position.Plan == nil {
		for _, input := range step.Inputs {
			if input.ArtifactType != ParallelCallPlanArtifactV1 {
				continue
			}
			plan, err := readJSON[ParallelCallPlanV1](reader, input.Content)
			if err == nil && plan.AssignmentWaveRef == position.WaveRef {
				copy := plan
				position.Plan, position.PlanRef = &copy, input.Content
			}
		}
	}
	needsRequests := false
	for _, ref := range position.Wave.AssignmentRefs {
		row, exists := rows[ref]
		if !exists {
			return wavePosition{}, errors.New("ballot wave lost its recorded member row")
		}
		owner, err := readJSON[AssignmentV1](reader, ref)
		if err != nil {
			return wavePosition{}, err
		}
		if owner.StepRef != stepRef {
			return wavePosition{}, errors.New("ballot wave member belongs to another owner")
		}
		member := waveMemberPosition{Owner: owner, Row: row}
		for _, attempt := range log.Attempts {
			if attempt.Assignment == ref {
				member.Attempts = append(member.Attempts, attempt)
			}
		}
		for _, call := range log.Calls {
			if call.Assignment != ref {
				continue
			}
			if member.Call != nil {
				return wavePosition{}, errors.New("duplicate captured ballot call")
			}
			copy := call
			member.Call = &copy
		}
		needsRequests = needsRequests || (row.Status == "authorized" || row.Status == "running") && len(member.Attempts) == 0
		position.Members = append(position.Members, member)
	}
	if needsRequests {
		requests := map[store.ContentRef]store.ContentRef{}
		inputs := step.Inputs
		if len(requestInputs) == 1 && requestInputs[0] != nil {
			inputs = requestInputs[0](inputs, position.Members)
		}
		for _, input := range inputs {
			if input.ArtifactType != request.ExecutorRequestSchemaV8 {
				continue
			}
			wire, err := reader.ReadBlob(input.Content)
			if err != nil {
				return wavePosition{}, err
			}
			envelope, err := request.DecodeCapturedExecutorRequestV8(wire)
			if err != nil {
				return wavePosition{}, err
			}
			if _, duplicate := requests[envelope.AssignmentRef]; duplicate {
				return wavePosition{}, errors.New("captured framing call has duplicate recorded request")
			}
			requests[envelope.AssignmentRef] = input.Content
		}
		for i := range position.Members {
			position.Members[i].Request = requests[position.Members[i].Row.AssignmentArtifactRef]
		}
	}
	return position, nil
}

func prepareFramingWaveRetryRecordsV8(reader *store.Store, state State, failure assignmentRecoveryFailure, action assignmentRecoveryActionV1, interaction string, answer store.ContentRef, number int, at time.Time, stepRef string) (preparedFramingRecoveryRecordsV8, error) {
	step := stepByRef(&state, stepRef)
	if step == nil {
		return preparedFramingRecoveryRecordsV8{}, errors.New("ballot retry lost its current owner")
	}
	return prepareFramingWaveRetryFromInputsV8(reader, state, failure, action, interaction, answer, number, at, step.Inputs)
}

func prepareFramingWaveRetryFromInputsV8(reader *store.Store, state State, failure assignmentRecoveryFailure, action assignmentRecoveryActionV1, interaction string, answer store.ContentRef, number int, at time.Time, inputs []ArtifactRef) (preparedFramingRecoveryRecordsV8, error) {
	envelope, _, _, err := readCapturedFramingRequestV8(reader, failure.AssignmentContent, inputs)
	if err != nil {
		return preparedFramingRecoveryRecordsV8{}, err
	}
	var decisionRef *store.ContentRef
	for _, row := range state.AssignmentExecution.Assignments {
		if row.AssignmentArtifactRef == failure.AssignmentContent {
			decisionRef = row.DecisionRef
		}
	}
	if decisionRef == nil || envelope.AssignmentDecisionRef != *decisionRef || envelope.Target.TargetRef != failure.CurrentTarget {
		return preparedFramingRecoveryRecordsV8{}, errors.New("ballot retry differs from its current captured decision, role or target")
	}
	chosen := failure.CurrentTarget
	resolution := ConfigurationResolutionV8{}
	if action.Action == "dispatch_target" {
		chosen = action.TargetRef
		resolution, err = readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
		if err != nil {
			return preparedFramingRecoveryRecordsV8{}, err
		}
	}
	target, targetRef, err := framingRecoveryTargetV8(reader, resolution, envelope, chosen, action.Action)
	if err != nil {
		return preparedFramingRecoveryRecordsV8{}, err
	}
	retry := stageRetryV8{InteractionRef: interaction, Action: action.Action, AnswerRef: answer, PriorRef: failure.AssignmentContent, Prior: failure.Assignment, Target: target, TargetRef: targetRef}
	prepared, err := prepareFramingRecoveryRecordsV8(envelope, retry, number, at)
	if err != nil {
		return preparedFramingRecoveryRecordsV8{}, err
	}
	return prepared, nil
}

func framingRecoveryWaveSchemasV8() (wavePresentationSchemas, error) {
	facts, err := productschema.Read("assignment-recovery-facts-v1.schema.json")
	if err != nil {
		return wavePresentationSchemas{}, err
	}
	response, err := productschema.Read("assignment-recovery-response-v1.schema.json")
	if err != nil {
		return wavePresentationSchemas{}, err
	}
	f := wavePreparedBlob{Ref: framingRecoveryRecordRef(facts), Wire: facts}
	r := wavePreparedBlob{Ref: framingRecoveryRecordRef(response), Wire: response}
	return wavePresentationSchemas{Facts: f.Ref, Response: r.Ref, Prepared: []wavePreparedBlob{f, r}}, nil
}

func framingWaveRetryMemberV8(prepared preparedFramingRecoveryRecordsV8, prefix string) preparedWaveRetryMember {
	return preparedWaveRetryMember{Owner: prepared.Assignment, Decision: prepared.Decision, OwnerRef: prepared.AssignmentRef, DecisionRef: prepared.DecisionRef, RequestRef: prepared.RequestRef, PrefixKey: prefix + prepared.Assignment.RoleID, Blobs: []wavePreparedBlob{{prepared.AssignmentRef, prepared.AssignmentWire}, {prepared.DecisionRef, prepared.DecisionWire}, {prepared.RequestRef, prepared.RequestWire}}}
}
