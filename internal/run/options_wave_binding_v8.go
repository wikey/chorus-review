package run

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/progress"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
	"time"
)

// Settlement coordinates do not hydrate old requests or revisit completed bodies.
func locateOptionsSettlementV8(reader *store.Store, state State, log ReducedRunLog, step StepState) (*waveSettlementPosition, error) {
	rows := map[store.ContentRef]AssignmentState{}
	for _, row := range state.AssignmentExecution.Assignments {
		rows[row.AssignmentArtifactRef] = row
	}
	waves := map[store.ContentRef]AssignmentWaveState{}
	for _, row := range state.AssignmentExecution.Waves {
		waves[row.ArtifactRef] = row
	}
	for _, input := range step.Inputs {
		if input.ArtifactType != AssignmentWaveArtifactV1 {
			continue
		}
		recorded, exists := waves[input.Content]
		if !exists {
			return nil, errors.New("Options settlement lacks its recorded wave")
		}
		if recorded.Status == "complete" {
			continue
		}
		wave, err := readJSON[AssignmentWaveV1](reader, input.Content)
		if err != nil {
			return nil, err
		}
		if wave.AssignmentRefs == nil {
			return nil, errors.New("Options settlement lacks recorded wave membership")
		}
		ready := true
		for _, ref := range wave.AssignmentRefs {
			row, exists := rows[ref]
			if !exists {
				return nil, errors.New("Options settlement lacks its recorded member")
			}
			if row.Status == "planned" {
				ready = false
				continue
			}
			if row.Status != "authorized" && row.Status != "running" {
				continue
			}
			if !waveInterruptedMemberClosed(log, ref, input.Content) {
				ready = false
			}
		}
		if ready {
			return &waveSettlementPosition{WaveRef: input.Content, Wave: wave}, nil
		}
	}
	return nil, nil
}

// Captured initial preparation uses recorded slots, never a reconstructed roster.
func prepareOptionsCapturedInitialV8(reader *store.Store, state State, log ReducedRunLog, stepRef string) (preparedCapturedWaveInputs, error) {
	fail := func(err error) (preparedCapturedWaveInputs, error) { return preparedCapturedWaveInputs{}, err }
	rootCount := 3
	if stepRef == "options_evaluate" {
		rootCount = 4
	} else if stepRef != "options_generate" {
		return fail(errors.New("Options initial preparation lacks native owning step"))
	}
	step := stepByRef(&state, stepRef)
	if step == nil || len(step.Inputs) < rootCount || len(step.Attempts) != 0 || state.PendingInteraction != nil {
		return fail(errors.New("Options initial preparation lacks original input boundary"))
	}
	rows := map[store.ContentRef]AssignmentState{}
	owners := map[store.ContentRef]AssignmentV1{}
	for _, row := range state.AssignmentExecution.Assignments {
		owner, err := readJSON[AssignmentV1](reader, row.AssignmentArtifactRef)
		if err != nil {
			return fail(err)
		}
		if owner.StepRef == stepRef {
			rows[row.AssignmentArtifactRef], owners[row.AssignmentArtifactRef] = row, owner
		}
	}
	var wave AssignmentWaveV1
	var waveRef store.ContentRef
	for _, recorded := range state.AssignmentExecution.Waves {
		value, err := readJSON[AssignmentWaveV1](reader, recorded.ArtifactRef)
		if err != nil {
			return fail(err)
		}
		if len(value.AssignmentRefs) != 0 {
			if _, found := rows[value.AssignmentRefs[0]]; found {
				wave, waveRef = value, recorded.ArtifactRef
				break
			}
		}
	}
	if waveRef.BlobRef == "" {
		return fail(errors.New("partial Options initial plan lacks complete logged wave"))
	}
	for _, ref := range wave.AssignmentRefs {
		row, exists := rows[ref]
		if !exists || (row.Status != "authorized" && row.Status != "running") || row.DecisionRef == nil || len(row.AttemptRefs) != 0 || row.SelectedValueRef != nil || row.OperatorResponseRef != nil || row.SupersededBy != nil {
			return fail(errors.New("Options original member was started or is no longer authorized"))
		}
		for _, attempt := range log.Attempts {
			if attempt.Assignment == ref {
				return fail(errors.New("Options original member has a started attempt"))
			}
		}
		decision, err := readJSON[AssignmentDecisionV1](reader, *row.DecisionRef)
		if err != nil {
			return fail(err)
		}
		if decision.AssignmentRef != ref || !originalWaveDecision(owners[ref], decision) {
			return fail(errors.New("Options initial preparation lost original recorded decision"))
		}
	}
	prepared := preparedCapturedWaveInputs{BaseInputCount: rootCount}
	planCalls := []parallelCallInput{}
	var ordinals, counts []int
	for index, ref := range wave.AssignmentRefs {
		row, owner := rows[ref], owners[ref]
		var envelope request.ExecutorRequestV8
		var wire []byte
		var requestRef store.ContentRef
		slot := rootCount + index*3 + 2
		if slot < len(step.Inputs) {
			requestRef = step.Inputs[slot].Content
			var err error
			wire, err = reader.ReadBlob(requestRef)
			if err != nil {
				return fail(err)
			}
			envelope, err = request.DecodeCapturedExecutorRequestV8(wire)
			if err != nil {
				return fail(err)
			}
		} else {
			if ordinals == nil {
				ordinals, counts = make([]int, len(wave.AssignmentRefs)), make([]int, len(wave.AssignmentRefs))
				inputRefs := make([]store.ContentRef, len(wave.AssignmentRefs))
				totals := map[store.ContentRef]int{}
				for i, ref := range wave.AssignmentRefs {
					input, err := optionsOwnerInputRefV8(owners[ref], problemOptionsInputArtifactV1)
					if err != nil {
						return fail(err)
					}
					inputRefs[i], ordinals[i] = input, totals[input]
					totals[input]++
				}
				for i, input := range inputRefs {
					counts[i] = totals[input]
				}
			}
			var err error
			envelope, wire, err = constructUnpublishedOptionsRequestV8(reader, row, owner, ordinals[index], counts[index])
			if err != nil {
				return fail(err)
			}
			requestRef = framingRecoveryRecordRef(wire)
			prepared.Blobs = append(prepared.Blobs, wavePreparedBlob{Ref: requestRef, Wire: wire})
		}
		call, err := hydrateOptionsCallFromOwnerV8(reader, row, owner, envelope, state.Configuration.BundleBinding.Content)
		if err != nil {
			return fail(err)
		}
		var task struct {
			UnitRef string `json:"unit_ref"`
		}
		if err := json.Unmarshal(envelope.RequestSuffixParts[1].Content, &task); err != nil {
			return fail(err)
		}
		if task.UnitRef == "" {
			return fail(errors.New("Options captured task lacks its Problem reference"))
		}
		prepared.Inputs = append(prepared.Inputs, ArtifactRef{AssignmentArtifactV1, ref}, ArtifactRef{AssignmentDecisionArtifactV1, *row.DecisionRef}, ArtifactRef{request.ExecutorRequestSchemaV8, requestRef})
		planCalls = append(planCalls, parallelCallInput{TaskRef: call.TaskRef, AssignmentRef: ref, PrefixKey: "options:" + task.UnitRef})
	}
	var planRef store.ContentRef
	for _, input := range step.Inputs {
		if input.ArtifactType == ParallelCallPlanArtifactV1 {
			planRef = input.Content
			break
		}
	}
	if planRef.BlobRef != "" {
		if _, err := readJSON[ParallelCallPlanV1](reader, planRef); err != nil {
			return fail(err)
		}
	} else {
		resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
		if err != nil {
			return fail(err)
		}
		if resolution.EffectiveProfile.OptionsMaxParallelCalls == nil {
			return fail(errors.New("Options torn plan lacks captured capacity"))
		}
		plan, err := buildParallelCallPlan(parallelPlanInput{StageRef: "options", CallFamilyRef: wave.WaveRef, Mode: "profile_policy", ConfiguredMaxParallelCalls: *resolution.EffectiveProfile.OptionsMaxParallelCalls, AssignmentWaveRef: waveRef}, planCalls)
		if err != nil || plan == nil {
			return fail(errors.New("Options original captured wave lacks its missing plan"))
		}
		blob, err := prepareWaveJSON(plan)
		if err != nil {
			return fail(err)
		}
		planRef = blob.Ref
		prepared.Blobs = append(prepared.Blobs, blob)
	}
	prepared.Inputs = append(prepared.Inputs, ArtifactRef{AssignmentWaveArtifactV1, waveRef}, ArtifactRef{ParallelCallPlanArtifactV1, planRef})
	return prepared, nil
}

// ---------------------------------------------------------------------------
// Typed Options wave binding. Both Options call steps share the recorded
// wave lifecycle; these adapters only project recorded coordinates and
// construct new members through the existing typed leaves. No parallel
// lifecycle, scheduler, cursor or callback driver lives here.
// ---------------------------------------------------------------------------

type optionsRecordedBindingV8 struct{ stepRef string }

func (b optionsRecordedBindingV8) progressFamily() progress.Family {
	switch b.stepRef {
	case "options_generate":
		return progress.OptionsGeneration
	case "options_evaluate":
		return progress.OptionsEvaluation
	default:
		return 0
	}
}

func optionsGenerationOperationDescription() OperationDescription {
	return OperationDescription{ID: "options-generate", StageRef: "options", StepRef: "options_generate", Kind: StepKindWave, Wave: optionsRecordedBindingV8{stepRef: "options_generate"}}
}

func optionsEvaluationOperationDescription() OperationDescription {
	return OperationDescription{ID: "options-evaluate", StageRef: "options", StepRef: "options_evaluate", Kind: StepKindWave, Wave: optionsRecordedBindingV8{stepRef: "options_evaluate"}}
}

// Temporary description lookup for migrated Options callers. It selects no
// successor and carries no persisted route or execution capability.
func sharedOptionsWaveDescriptionV8(step string) (OperationDescription, bool) {
	switch step {
	case "options_generate":
		return optionsGenerationOperationDescription(), true
	case "options_evaluate":
		return optionsEvaluationOperationDescription(), true
	default:
		return OperationDescription{}, false
	}
}

func optionsWaveResultTypesV8(stepRef string) (aggregate, part string, err error) {
	switch stepRef {
	case "options_generate":
		return optionsGenerationWaveV2, optionsGenerationResultV2, nil
	case "options_evaluate":
		return optionsEvaluationWaveV2, optionsEvaluationResultV2, nil
	default:
		return "", "", errors.New("Options wave lacks its native owning step")
	}
}

func (b optionsRecordedBindingV8) locateWave(reader *store.Store, state State, log ReducedRunLog) (wavePosition, error) {
	return locateOptionsWaveV8(reader, state, log, b.stepRef)
}

// Fixed Options lookup policy, deliberately distinct from the Framing
// locator. The original publication slot stays with the completion
// collectors (first wave input, originalOptionsCompletionWaveV8); this
// locator owns the current executable wave, the independent settlement
// obligation and already published original-slot evidence. The first
// matching captured request wins; later duplicate or damaged request
// candidates never become new refusals.
func (b optionsRecordedBindingV8) initialWave(reader *store.Store, state State) (waveInitialRecipe, error) {
	return prepareOptionsInitialWaveV8(reader, state, b.stepRef)
}

// Fresh construction only. A prior owning row without its recorded wave is a
// missing-recorded-wave refusal, never a fresh roster. The unit-major,
// member-minor order, allocated pairs and captured capacity all come from
// the recorded selected frame, approved roster and current resolution.
func prepareOptionsInitialWaveV8(reader *store.Store, state State, stepRef string) (waveInitialRecipe, error) {
	fail := func(err error) (waveInitialRecipe, error) { return waveInitialRecipe{}, err }
	rootCount := 3
	if stepRef == "options_evaluate" {
		rootCount = 4
	} else if stepRef != "options_generate" {
		return fail(errors.New("Options initial preparation lacks native owning step"))
	}
	step := stepByRef(&state, stepRef)
	if step == nil || len(step.Inputs) < rootCount || len(step.Attempts) != 0 {
		return fail(errors.New("Options fresh construction lacks its complete selected input roots"))
	}
	for _, row := range state.AssignmentExecution.Assignments {
		owner, err := readJSON[AssignmentV1](reader, row.AssignmentArtifactRef)
		if err != nil {
			return fail(err)
		}
		if owner.StepRef == stepRef {
			return fail(errors.New("Options fresh construction found a prior owning row without its recorded wave"))
		}
	}
	resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
	if err != nil {
		return fail(err)
	}
	if resolution.EffectiveProfile.OptionsMaxParallelCalls == nil {
		return fail(errors.New("Options fresh construction lacks captured parallel capacity"))
	}
	selected, err := readOptionsFrameV8(reader, step.Inputs[0].Content, step.Inputs[1].Content)
	if err != nil {
		return fail(err)
	}
	review := reviewStep(&state)
	if review == nil {
		return fail(errors.New("Options fresh construction lacks approved Review"))
	}
	prepared, _, err := restorePreparedV8(reader, state, *review)
	if err != nil {
		return fail(err)
	}
	if prepared.Profile.OptionsChorus == nil {
		return fail(errors.New("Options fresh construction lacks a captured Options crew"))
	}
	if stepRef == "options_evaluate" && (prepared.Profile.Posture == nil || prepared.Profile.Posture.OptionMode != "cross_scored") {
		return fail(errors.New("Options evaluator lacks its captured cross-scored posture"))
	}
	contextRef, err := catalog.FramedOptionsContextFor(prepared.Profile.OptionsChorus.GenerationContext, false)
	if err != nil {
		return fail(err)
	}
	mapping, err := catalog.GenerationContractForContext(catalog.FramedOptionCandidatesArtifactTypeV2, contextRef)
	if err != nil {
		return fail(err)
	}
	roles, err := readOptionsRoleAuthoritiesV8(reader, state, prepared, resolution, mapping.ProjectionRef)
	if err != nil {
		return fail(err)
	}
	recipe := waveInitialRecipe{Capacity: *resolution.EffectiveProfile.OptionsMaxParallelCalls, Mode: "profile_policy", BaseInputCount: rootCount, RequireCompleteRecordedRoster: true}
	recipe.optionsProgress = func() optionsWaveProgress {
		projection := optionsWaveProgress{ordinals: make(map[string]int, len(selected.Work.Problems)), open: len(selected.Contents), members: len(roles)}
		for i, problem := range selected.Work.Problems {
			projection.ordinals[problem.ProblemRef] = i + 1
		}
		return projection
	}
	for unitIndex := range selected.Contents {
		unitRef := selected.Contents[unitIndex].Problem.ProblemRef
		for memberIndex := range roles {
			unitIndex, memberIndex, principal := unitIndex, memberIndex, roles[memberIndex]
			recipe.Members = append(recipe.Members, waveInitialMember{
				Role:      principal.Role.RoleID,
				Key:       fmt.Sprintf("unit-%d-%s", unitIndex, principal.Role.RoleID),
				PrefixKey: "options:" + unitRef,
				Build: func(number int, decision *store.ContentRef) (waveCallV8, error) {
					return prepareOptionsFreshWaveMemberV8(reader, state, resolution, prepared, selected, roles, principal, unitIndex, memberIndex, len(roles), number, decision, stepRef)
				},
			})
		}
	}
	if len(recipe.Members) == 0 {
		return fail(errors.New("Options fresh construction has no build call"))
	}
	return recipe, nil
}

func prepareOptionsFreshWaveMemberV8(reader *store.Store, state State, resolution ConfigurationResolutionV8, p catalog.PreparedConfigurationV3, selected selectedOptionsFrameV8, roles []ballotRoleAuthorityV8, principal ballotRoleAuthorityV8, unitIndex, memberIndex, memberCount, number int, decision *store.ContentRef, stepRef string) (waveCallV8, error) {
	fail := func(err error) (waveCallV8, error) { return waveCallV8{}, err }
	if decision != nil {
		return fail(errors.New("Options fresh construction cannot replace a recorded decision"))
	}
	switch stepRef {
	case "options_generate":
		work, err := prepareOptionsGenerationCallV8(reader, state, resolution, p, selected, principal, unitIndex, memberIndex, memberCount, number, time.Now())
		if err != nil {
			return fail(err)
		}
		return waveCallV8{call: work.call, envelope: work.envelope, wire: work.wire, requestRef: work.requestRef}, nil
	case "options_evaluate":
		// The completed published generation barrier and same-unit peer set
		// are retained by the existing captured peer reader.
		peers, err := optionsEvaluationPeersV8(reader, state, resolution, selected, roles, unitIndex, memberIndex)
		if err != nil {
			return fail(err)
		}
		work, err := prepareOptionsEvaluationCallV8(reader, state, resolution, p, selected, principal, unitIndex, memberIndex, memberCount, number, time.Now(), peers)
		if err != nil {
			return fail(err)
		}
		return waveCallV8{call: work.call, envelope: work.envelope, wire: work.wire, requestRef: work.requestRef}, nil
	default:
		return fail(errors.New("Options fresh construction lacks native owning step"))
	}
}

// The pure captured recipe owns positional request slots, the first published
// plan ref and genuinely missing-request construction; this adapter only
// passes the actual reduced log. (Requires the minimal captured-initial log
// plumbing returned separately below.)
func (b optionsRecordedBindingV8) prepareCapturedInitialWave(reader *store.Store, state State, log ReducedRunLog, position wavePosition) (preparedCapturedWaveInputs, error) {
	return prepareOptionsCapturedInitialV8(reader, state, log, b.stepRef)
}

// Captured hydration reads the first matching recorded request and the
// recorded owner; it never constructs requests or re-reads builder sources.
func (b optionsRecordedBindingV8) hydrateWaveMember(reader *store.Store, state State, position wavePosition, member waveMemberPosition) (waveCallV8, error) {
	envelope, wire, requestRef, err := readCapturedOptionsRequestV8(reader, member.Row.AssignmentArtifactRef, position.Owner.Inputs)
	if err != nil {
		return waveCallV8{}, err
	}
	call, err := hydrateOptionsCallFromOwnerV8(reader, member.Row, member.Owner, envelope, state.Configuration.BundleBinding.Content)
	if err != nil {
		return waveCallV8{}, err
	}
	call.WaveRef = position.WaveRef
	return waveCallV8{call: call, envelope: envelope, wire: wire, requestRef: requestRef}, nil
}

// Retry targets come from the actual current resolution's captured target
// registry and the current pending failure; records are prepared through
// the pure leaf and validated by unpublished hydration without PutBlob.
func (b optionsRecordedBindingV8) prepareWaveRetry(reader *store.Store, state State, failure assignmentRecoveryFailure, action assignmentRecoveryActionV1, interaction string, answer store.ContentRef, number int, at time.Time) (preparedWaveRetryMember, error) {
	fail := func(err error) (preparedWaveRetryMember, error) { return preparedWaveRetryMember{}, err }
	step := stepByRef(&state, b.stepRef)
	if step == nil {
		return fail(errors.New("Options retry lost its current owner"))
	}
	envelope, _, _, err := readCapturedOptionsRequestV8(reader, failure.AssignmentContent, step.Inputs)
	if err != nil {
		return fail(err)
	}
	var decisionRef *store.ContentRef
	for _, row := range state.AssignmentExecution.Assignments {
		if row.AssignmentArtifactRef == failure.AssignmentContent {
			decisionRef = row.DecisionRef
		}
	}
	if decisionRef == nil || envelope.AssignmentDecisionRef != *decisionRef || envelope.Target.TargetRef != failure.CurrentTarget {
		return fail(errors.New("Options retry differs from its current captured decision or target"))
	}
	chosen := failure.CurrentTarget
	if action.Action == "dispatch_target" {
		chosen = action.TargetRef
	}
	if !containsString(failure.Assignment.CompatibleRegistryTargetRefs, chosen) {
		return fail(errors.New("Options retry target was not advertised"))
	}
	resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
	if err != nil {
		return fail(err)
	}
	var targetRef store.ContentRef
	for _, target := range resolution.CapturedTargetRegistry {
		if target.TargetRef == chosen {
			targetRef = target.ResolvedTargetRef
			break
		}
	}
	if targetRef.BlobRef == "" {
		return fail(errors.New("Options retry target is not captured"))
	}
	target, err := readJSON[catalog.ResolvedTarget](reader, targetRef)
	if err != nil {
		return fail(err)
	}
	retry := stageRetryV8{InteractionRef: interaction, Action: action.Action, AnswerRef: answer, PriorRef: failure.AssignmentContent, Prior: failure.Assignment, Target: target, TargetRef: targetRef}
	prepared, unit, err := prepareOptionsRecoveryRecordsV8(envelope, retry, number, at)
	if err != nil {
		return fail(err)
	}
	// Unpublished hydration validates the records without committing them.
	if _, err := hydratePreparedOptionsRecoveryV8(reader, state.Configuration.BundleBinding.Content, prepared); err != nil {
		return fail(err)
	}
	return preparedWaveRetryMember{
		Owner: prepared.Assignment, Decision: prepared.Decision,
		OwnerRef: prepared.AssignmentRef, DecisionRef: prepared.DecisionRef, RequestRef: prepared.RequestRef,
		PrefixKey: "options:" + unit,
		Blobs:     []wavePreparedBlob{{prepared.AssignmentRef, prepared.AssignmentWire}, {prepared.DecisionRef, prepared.DecisionWire}, {prepared.RequestRef, prepared.RequestWire}},
	}, nil
}

func (b optionsRecordedBindingV8) prepareWaveSupply(reader *store.Store, state State, failure assignmentRecoveryFailure, action assignmentRecoveryActionV1) (preparedStageSupply, error) {
	return prepareOptionsSupplyV8(reader, failure, action)
}

// This constructs a genuinely new presentation. Pending/accepted interactions
// consume the refs admitted by that presentation, never this description again.
func (b optionsRecordedBindingV8) recoveryWaveSchemas(_ *store.Store, _ State) (wavePresentationSchemas, error) {
	return framingRecoveryWaveSchemasV8()
}

// Admitted result derivation reuses the factored collectors: published
// slots win with no rebuild, missing original slots are projected through
// their recorded selected successors. The old complete drivers are not called.
func (b optionsRecordedBindingV8) deriveWaveResult(reader *store.Store, state State) (ArtifactRef, []ArtifactRef, error) {
	fail := func(err error) (ArtifactRef, []ArtifactRef, error) { return ArtifactRef{}, nil, err }
	step := stepByRef(&state, b.stepRef)
	if step == nil || len(step.Inputs) < 3 {
		return fail(errors.New("Options result derivation lacks its selected frame roots"))
	}
	// Thin projection only: the collectors never reopen the frame body.
	// Their reduced-log argument is unused by the selected-evidence leaf, so
	// the admitted rows carry their own evidence.
	selected := selectedOptionsFrameV8{FrameRef: step.Inputs[0].Content, OutcomeRef: step.Inputs[1].Content, AcceptedAnswerRef: step.Inputs[2].Content}
	switch b.stepRef {
	case "options_generate":
		return collectOptionsGenerationResultV8(reader, state, ReducedRunLog{}, selected)
	case "options_evaluate":
		return collectOptionsEvaluationResultV8(reader, state, ReducedRunLog{}, selected)
	default:
		return fail(errors.New("Options result derivation lacks native owning step"))
	}
}

func (b optionsRecordedBindingV8) waveResultPartTypes() []string {
	switch b.stepRef {
	case "options_generate":
		return []string{optionsGenerationResultV2}
	case "options_evaluate":
		return []string{optionsEvaluationResultV2}
	default:
		return nil
	}
}

// Original result slots and the current executable wave have distinct coordinates.
func locateOptionsWaveV8(reader *store.Store, state State, log ReducedRunLog, stepRef string) (wavePosition, error) {
	fail := func(err error) (wavePosition, error) { return wavePosition{}, err }
	aggregate, part, err := optionsWaveResultTypesV8(stepRef)
	if err != nil {
		return fail(err)
	}
	step := stepByRef(&state, stepRef)
	if step == nil {
		return fail(errors.New("Options wave lacks its admitted owning step"))
	}
	position := wavePosition{Owner: step}
	if recorded := log.Steps[stepRef]; recorded.Status == "closed" && recorded.Outcome != "completed" {
		position.ObservedOutcome = StageTerminal
		return position, nil
	}
	if state.PendingInteraction != nil {
		position.PendingID = state.PendingInteraction.InteractionRef
		pending, exists := log.Interactions[position.PendingID]
		if !exists {
			return fail(errors.New("Options pending position lacks its recorded interaction"))
		}
		position.Pending = &pending
	}
	if ref, published := publishedStepOutput(step, aggregate); published {
		position.PublishedResult = ref
		return position, nil
	}
	if position.Pending != nil && position.Pending.Open {
		if position.Pending.Recovery == nil {
			position.ObservedOutcome = StageAwaitingOperator
			return position, nil
		}
		if position.Pending.Recovery != nil {
			ref := position.Pending.Recovery.Wave
			wave, err := readJSON[AssignmentWaveV1](reader, ref)
			if err != nil {
				return fail(err)
			}
			position.Wave, position.WaveRef, position.WaveStatus = &wave, ref, framingWaveStatusV8(state, ref)
		}
		return position, nil
	}
	rows := map[store.ContentRef]AssignmentState{}
	byID := map[string]store.ContentRef{}
	for _, row := range state.AssignmentExecution.Assignments {
		if _, exists := rows[row.AssignmentArtifactRef]; exists {
			return fail(errors.New("Options binding has duplicate actual member rows"))
		}
		rows[row.AssignmentArtifactRef], byID[row.AssignmentRef] = row, row.AssignmentArtifactRef
	}
	waveRows := map[store.ContentRef]AssignmentWaveState{}
	for _, row := range state.AssignmentExecution.Waves {
		waveRows[row.ArtifactRef] = row
	}
	waveInputs := []store.ContentRef{}
	for _, input := range step.Inputs {
		if input.ArtifactType == AssignmentWaveArtifactV1 {
			waveInputs = append(waveInputs, input.Content)
		}
	}
	var current AssignmentWaveV1
	var currentRef store.ContentRef
	if len(waveInputs) != 0 {
		original, err := readJSON[AssignmentWaveV1](reader, waveInputs[0])
		if err != nil {
			return fail(err)
		}
		if len(original.AssignmentRefs) == 0 {
			return fail(errors.New("Options original wave lacks recorded slots"))
		}
		published := 0
		for _, output := range step.Outputs {
			if output.ArtifactType == part {
				published++
			}
		}
		if published > len(original.AssignmentRefs) {
			return fail(errors.New("Options result has excess published slots"))
		}
		ready := true
		for _, originalRef := range original.AssignmentRefs[published:] {
			ref := originalRef
			seen := map[store.ContentRef]bool{}
			for {
				if seen[ref] {
					return fail(errors.New("Options selected successor cycle"))
				}
				seen[ref] = true
				row, exists := rows[ref]
				if !exists {
					ready = false
					break
				}
				if row.Status == "selected" && row.SupersededBy != nil {
					return fail(errors.New("Options selected row has a contradictory current descendant"))
				}
				if row.Status == "selected" && row.SelectedValueRef != nil {
					break
				}
				if row.Status != "superseded" || row.SupersededBy == nil {
					ready = false
					break
				}
				ref, exists = byID[*row.SupersededBy]
				if !exists {
					return fail(errors.New("Options predecessor names absent successor"))
				}
			}
		}
		if ready {
			position.SelectedResultReady = true
			unfinished := false
			for _, ref := range waveInputs {
				if row, exists := waveRows[ref]; exists && row.Status != "complete" {
					unfinished = true
				}
			}
			if unfinished {
				position.Settlement, err = locateOptionsSettlementV8(reader, state, log, *step)
				if err != nil {
					return fail(err)
				}
			}
			return position, nil
		}
		current, currentRef = original, waveInputs[0]
		// Later original copies never replace the first original slot coordinate.
		// Recovery membership is recognized from its actual predecessor owner, not Mode.
		for _, ref := range waveInputs[1:] {
			recorded, exists := waveRows[ref]
			if !exists {
				return fail(errors.New("Options wave lacks its recorded row"))
			}
			if recorded.Status != "authorized" {
				continue
			}
			wave, err := readJSON[AssignmentWaveV1](reader, ref)
			if err != nil {
				return fail(err)
			}
			if len(wave.AssignmentRefs) == 0 {
				return fail(errors.New("Options current recovery lacks members"))
			}
			owner, err := readJSON[AssignmentV1](reader, wave.AssignmentRefs[0])
			if err != nil {
				return fail(err)
			}
			if owner.StepRef == stepRef && owner.PredecessorAssignmentRef != nil && owner.TargetPolicySource == "recovery_pin" {
				current, currentRef = wave, ref
			}
		}
		if waveRows[currentRef].Status == "complete" {
			// The last current failed recovery supplies the next unresolved set.
			for i := len(waveInputs) - 1; i > 0; i-- {
				ref := waveInputs[i]
				if waveRows[ref].Status != "complete" {
					continue
				}
				wave, err := readJSON[AssignmentWaveV1](reader, ref)
				if err != nil {
					return fail(err)
				}
				if len(wave.AssignmentRefs) == 0 {
					return fail(errors.New("Options settled recovery lacks members"))
				}
				owner, err := readJSON[AssignmentV1](reader, wave.AssignmentRefs[0])
				if err != nil {
					return fail(err)
				}
				if owner.StepRef == stepRef && owner.PredecessorAssignmentRef != nil && owner.TargetPolicySource == "recovery_pin" {
					current, currentRef = wave, ref
					break
				}
			}
			residual, err := newestSettledScopedResidual(log, step, currentRef)
			if err != nil {
				return fail(err)
			}
			if residual.BlobRef != "" && residual != currentRef {
				current, err = readSettledScopedRecoveryWave(reader, log, step, residual, rows)
				if err != nil {
					return fail(err)
				}
				currentRef = residual
			}
		}
	} else {
		for _, row := range state.AssignmentExecution.Assignments {
			if row.Status != "authorized" && row.Status != "running" {
				continue
			}
			owner, err := readJSON[AssignmentV1](reader, row.AssignmentArtifactRef)
			if err != nil {
				return fail(err)
			}
			if owner.StepRef == stepRef {
				position.Members = append(position.Members, waveMemberPosition{Owner: owner, Row: row})
			}
		}
		// First matching actually recorded original wave wins, even before its input suffix.
		for _, row := range state.AssignmentExecution.Waves {
			wave, err := readJSON[AssignmentWaveV1](reader, row.ArtifactRef)
			if err != nil {
				return fail(err)
			}
			if len(wave.AssignmentRefs) == 0 {
				continue
			}
			if _, exists := rows[wave.AssignmentRefs[0]]; !exists {
				continue
			}
			firstOwner, err := readJSON[AssignmentV1](reader, wave.AssignmentRefs[0])
			if err != nil {
				return fail(err)
			}
			if firstOwner.StepRef == stepRef {
				current, currentRef = wave, row.ArtifactRef
				break
			}
		}
		if currentRef.BlobRef == "" {
			return position, nil
		}
		position.Members = nil
	}
	position.Wave, position.WaveRef, position.WaveStatus = &current, currentRef, waveRows[currentRef].Status
	for _, input := range step.Inputs {
		if input.ArtifactType != ParallelCallPlanArtifactV1 {
			continue
		}
		plan, err := readJSON[ParallelCallPlanV1](reader, input.Content)
		if err != nil {
			return fail(err)
		}
		if plan.AssignmentWaveRef == currentRef {
			value := plan
			position.Plan, position.PlanRef = &value, input.Content
		}
	}
	for _, ref := range current.AssignmentRefs {
		row, exists := rows[ref]
		if !exists {
			return fail(errors.New("Options executable wave lost its actual member row"))
		}
		owner, err := readJSON[AssignmentV1](reader, ref)
		if err != nil {
			return fail(err)
		}
		if owner.StepRef != stepRef {
			return fail(errors.New("Options executable member belongs to another owner"))
		}
		member := waveMemberPosition{Owner: owner, Row: row}
		for index, recorded := range state.AssignmentExecution.Assignments {
			if recorded.AssignmentArtifactRef != ref {
				continue
			}
			for _, item := range step.Attempts {
				if rank, found := log.AttemptRanks[item.Content]; found && rank == index && item.ArtifactType == "chorus-review.inference-attempt.v2" {
					member.CapturedAttempt = true
				}
			}
		}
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
				return fail(errors.New("Options member has duplicate captured calls"))
			}
			value := call
			member.Call = &value
		}
		if (row.Status == "authorized" || row.Status == "running") && len(member.Attempts) == 0 {
			for _, input := range step.Inputs {
				if input.ArtifactType != request.ExecutorRequestSchemaV8 {
					continue
				}
				wire, err := reader.ReadBlob(input.Content)
				if err != nil {
					return fail(err)
				}
				envelope, err := request.DecodeCapturedExecutorRequestV8(wire)
				if err != nil {
					return fail(err)
				}
				if envelope.AssignmentRef == ref {
					member.Request = input.Content
					break
				}
			}
		}
		position.Members = append(position.Members, member)
	}
	position.Settlement, err = locateOptionsSettlementV8(reader, state, log, *step)
	if err != nil {
		return fail(err)
	}
	return position, nil
}

func (b optionsRecordedBindingV8) recoveryWaveCapacity(reader *store.Store, state State, _ wavePosition) (int, error) {
	resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
	if err != nil {
		return 0, err
	}
	if resolution.EffectiveProfile.OptionsMaxParallelCalls == nil {
		return 0, errors.New("Options recovery lacks captured capacity")
	}
	return *resolution.EffectiveProfile.OptionsMaxParallelCalls, nil
}
