package run

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"time"

	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/progress"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

type waveCallV8 struct {
	Review        *preparedCall
	nativeRecipe  *inference.NativeRecipe
	nativeCatalog bool
	call          stageCall
	envelope      request.ExecutorRequestV8
	wire          []byte
	requestRef    store.ContentRef
	progressMode  progress.Mode
}

func (c waveCallV8) nativePrepared() bool { return c.nativeCatalog || c.nativeRecipe != nil }

type attachedProgressKey struct{}

type attachedProgressState struct {
	session *progress.Session
	// This value is populated and consumed only by the invocation controller.
	// No worker reads or publishes the Options roster.
	optionsWave store.ContentRef
	optionsPlan optionsWaveProgress
}

type optionsWaveProgress struct {
	ordinals      map[string]int
	open, members int
}

// WithAttachedProgress supplies the already acquired, invocation-owned renderer.
// This attachment conveys no run or dispatch authority. Its caller owns Close.
func WithAttachedProgress(ctx context.Context, session *progress.Session) context.Context {
	if session == nil {
		return context.WithValue(ctx, attachedProgressKey{}, (*attachedProgressState)(nil))
	}
	return context.WithValue(ctx, attachedProgressKey{}, &attachedProgressState{session: session})
}

func attachedProgressData(ctx context.Context) *attachedProgressState {
	value, _ := ctx.Value(attachedProgressKey{}).(*attachedProgressState)
	return value
}

// AttachedProgress returns the session already owned by the invocation, if any.
func AttachedProgress(ctx context.Context) *progress.Session {
	if data := attachedProgressData(ctx); data != nil {
		return data.session
	}
	return nil
}

type waveProgressBinding interface {
	progressFamily() progress.Family
}

type wavePresentationSchemas struct {
	Facts, Response store.ContentRef
	Prepared        []wavePreparedBlob
}

type waveRecoveryFailureBinding interface {
	waveRecoveryFailures(*store.Store, State) ([]assignmentRecoveryFailure, error)
}

type wavePresentationBinding interface {
	recoveryWaveSchemas(*store.Store, State) (wavePresentationSchemas, error)
}

type waveCallBinding interface {
	hydrateWaveMember(*store.Store, State, wavePosition, waveMemberPosition) (waveCallV8, error)
}

type waveValueBinding interface {
	waveCallBinding
	deriveWaveResult(*store.Store, State) (ArtifactRef, []ArtifactRef, error)
	waveResultPartTypes() []string
}

type waveReaderOutputBinding interface {
	prepareWaveReaderOutput(*store.Store, State, ReducedRunLog, wavePosition, string) (ArtifactRef, []wavePreparedBlob, error)
}

type waveInitialMember struct {
	Role, Key, PrefixKey string
	Build                func(int, *store.ContentRef) (waveCallV8, error)
}

type waveInitialRecipe struct {
	Capacity                      int
	Mode                          string
	BaseInputCount                int
	RequireCompleteRecordedRoster bool
	Members                       []waveInitialMember
	// Build display coordinates only from typed Options selection and only
	// when a renderer is attached. Never read a captured artifact for this.
	optionsProgress func() optionsWaveProgress
}

type preparedCapturedWaveInputs struct {
	BaseInputCount int
	Inputs         []ArtifactRef
	Blobs          []wavePreparedBlob
}

type waveCapturedInitialBinding interface {
	prepareCapturedInitialWave(*store.Store, State, ReducedRunLog, wavePosition) (preparedCapturedWaveInputs, error)
}

type waveInitialBinding interface {
	initialWave(*store.Store, State) (waveInitialRecipe, error)
}

type ordinaryWaveEffects struct{}

func (ordinaryWaveEffects) applyWaveAction(run *waveRun, description OperationDescription, position wavePosition, action waveAction) (bool, error) {
	producer, err := runLogProducerFor(run.writer, run.reader, run.runDir)
	if err != nil {
		return false, err
	}
	state := stateFromReducedRunLogV2(producer.state)
	state.AssignmentExecution = captureExecutionBeforeMutation(state.AssignmentExecution)
	step := stepByRef(&state, description.StepRef)
	if step == nil && action.Kind != wavePublishCompletion {
		return false, errors.New("wave effect lost its current owner")
	}
	if step == nil {
		// Only the completion publication effect may proceed without a
		// located owner: it owns its step's whole lifecycle and starts the
		// step itself, so an unresolved composition leaves no started step
		// behind and no other Wave action accepts an absent owner.
		step = nil
	}
	switch action.Kind {
	case waveCompleteAcceptedEffects:
		missing, err := missingPreparedWaveEffects(run.reader, run.runDir, description, producer.state)
		if err != nil {
			return false, err
		}
		if len(missing) == 0 {
			return false, nil
		}
		return true, appendMissingRecoveryCommitEffects(run.writer, run.reader, run.runDir, missing)
	case wavePrepareContinuation:
		if err := requireRestoredCleanup(run.writer, run.reader, run.runDir); err != nil {
			return false, err
		}
		for _, root := range position.Members {
			if !containsRef(action.Members, root.Row.AssignmentArtifactRef) {
				continue
			}
			current, member, err := currentWaveMember(position, root)
			if err != nil {
				return false, err
			}
			if _, err := publishWaveContinuation(run, description, current, member, nil, &state); err != nil {
				return false, err
			}
		}
		return true, nil
	case wavePrepareInitial:
		return true, prepareInitialWave(run, description, &state, position)
	case wavePrepareRecoveryAnswer:
		return true, commitWaveRecoveryAnswer(run, description, position, state)
	case waveCompletePreparation:
		return true, completeInitialWavePreparation(run, description, position, &state)
	case waveDispatchCaptured:
		return true, dispatchCapturedWave(run, description, position, action, &state)
	case waveRepairAttempt:
		_, _, err := run.service.repairCapturedStageAttemptV8(run.writer, run.reader, run.runDir, run.warnings, state, description.StepRef, "Wave")
		return true, err
	case waveSettle:
		ref := position.WaveRef
		if position.Settlement != nil {
			ref = position.Settlement.WaveRef
			rooted := false
			for _, input := range step.Inputs {
				if input.ArtifactType == AssignmentWaveArtifactV1 && input.Content == ref {
					rooted = true
					break
				}
			}
			if !rooted {
				return false, errors.New("wave settlement lacks its owning input coordinate")
			}
		} else if position.Wave == nil || position.WaveStatus != "authorized" {
			return false, errors.New("wave settlement lacks its current recorded wave")
		}
		wave, err := readJSON[AssignmentWaveV1](run.reader, ref)
		if err != nil {
			return false, err
		}
		if wave.AssignmentRefs == nil {
			return false, errors.New("wave settlement lacks recorded membership")
		}
		logical, err := nativeLogicalWaveSettlementReady(producer.state, description.StepRef, ref, wave)
		if err != nil {
			return false, err
		}
		if err := producer.restoredCleanupErrorFor(run.reader, logical); err != nil {
			return false, err
		}
		before := captureExecutionBeforeMutation(state.AssignmentExecution)
		waveIndex := -1
		for i, row := range state.AssignmentExecution.Waves {
			if row.ArtifactRef == ref {
				waveIndex = i
				break
			}
		}
		if waveIndex < 0 || state.AssignmentExecution.Waves[waveIndex].Status != "authorized" {
			return false, errors.New("wave settlement lost its current authorization")
		}
		changedRows := false
		for _, member := range wave.AssignmentRefs {
			index := -1
			for i, row := range state.AssignmentExecution.Assignments {
				if row.AssignmentArtifactRef == member {
					index = i
					break
				}
			}
			if index < 0 {
				return false, errors.New("wave settlement lacks its recorded member")
			}
			row := &state.AssignmentExecution.Assignments[index]
			remaining, err := waveNonEntryCoordinates(run.reader, producer.state, description, ref, member)
			if err != nil {
				return false, err
			}
			if len(remaining) != 0 {
				return false, errors.New("wave settlement retains original invocation-not-entered work")
			}
			if row.Status == "authorized" || row.Status == "running" {
				if !waveInterruptedMemberClosed(producer.state, member, ref) {
					return false, errors.New("wave settlement retains an active or unclosed member")
				}
				row.Status, changedRows = "unresolved", true
			} else if row.Status == "planned" {
				return false, errors.New("wave settlement retains a planned member")
			}
		}
		if changedRows {
			if err := emitExecutionMutationRunLogV2(run.writer, run.reader, run.runDir, run.service.now()(), before, state.AssignmentExecution); err != nil {
				return false, err
			}
			before = captureExecutionBeforeMutation(state.AssignmentExecution)
		}
		if logical {
			return true, producer.appendNativeLogicalWaveSettlement(run.writer, run.reader, run.service.now()(), description.StageRef, description.StepRef, ref, wave, waveIndex)
		}
		state.AssignmentExecution.Waves[waveIndex].Status = "complete"
		if recorded := producer.state.Waves[wave.WaveRef]; recorded.Status != "complete" {
			state.Run.Revision++
			if err := publish(run.writer, state, run.service.now()(), store.Event{Kind: "artifact_published", StageRef: &description.StageRef, StepRef: &description.StepRef, Outcome: stringPtr("quiescent"), Facts: map[string]any{"revision": state.Run.Revision}}); err != nil {
				return false, err
			}
			if err := emitSettledWaveRunLogV2(run.writer, run.reader, run.runDir, run.service.now()(), description.StageRef, description.StepRef, wave.WaveRef); err != nil {
				return false, err
			}
		}
		return true, emitExecutionMutationRunLogV2(run.writer, run.reader, run.runDir, run.service.now()(), before, state.AssignmentExecution)
	case wavePresentRecovery:
		return true, presentCompleteWaveRecovery(run, description, position, action, &state)
	case wavePublishResult:
		if err := producer.requireNativeNonLaunchBoundary(run.reader); err != nil {
			return false, err
		}
		binding, ok := description.Wave.(waveValueBinding)
		if !ok {
			return false, errors.New("wave lacks its typed admitted-result derivation")
		}
		result, parts, err := binding.deriveWaveResult(run.reader, state)
		if err != nil {
			return false, err
		}
		published := 0
		for _, output := range step.Outputs {
			if containsString(binding.waveResultPartTypes(), output.ArtifactType) {
				published++
			}
		}
		if published > len(parts) {
			return false, errors.New("wave has excess selected result publications")
		}
		missing := append(append([]ArtifactRef(nil), parts[published:]...), result)
		return true, emitAddedStepOutputsRunLogV2(run.writer, run.reader, run.runDir, run.service.now()(), description.StageRef, description.StepRef, len(step.Outputs), missing)
	case wavePublishReaderOutput:
		if err := producer.requireNativeNonLaunchBoundary(run.reader); err != nil {
			return false, err
		}
		binding, supported := description.Wave.(waveReaderOutputBinding)
		if !supported {
			return false, errors.New("wave lacks its required reader publication builder")
		}
		output, blobs, err := binding.prepareWaveReaderOutput(run.reader, state, producer.state, position, action.OutputType)
		if err != nil {
			return false, err
		}
		if output.ArtifactType != action.OutputType || output.Content.BlobRef == "" {
			return false, errors.New("wave reader output differs from its current publication slot")
		}
		for _, blob := range blobs {
			ref, err := run.reader.PutBlob(blob.Wire)
			if err != nil {
				return false, err
			}
			if ref != blob.Ref {
				return false, errors.New("wave reader bytes differ from their prepared reference")
			}
		}
		return true, emitAddedStepOutputsRunLogV2(run.writer, run.reader, run.runDir, run.service.now()(), description.StageRef, description.StepRef, len(step.Outputs), []ArtifactRef{output})
	case waveFinishOwner:
		if err := producer.requireNativeNonLaunchBoundary(run.reader); err != nil {
			return false, err
		}
		if position.PublishedResult.BlobRef == "" || step.Status != "running" || state.PendingInteraction != nil {
			return false, errors.New("wave finish lacks its selected result and open owner")
		}
		result := position.PublishedResult
		if position.OwnerResult.BlobRef != "" {
			result = position.OwnerResult
		}
		return true, appendAdmittedRunLogV2(run.writer, run.reader, run.runDir, run.service.now()(), "stage_finished", &description.StageRef, &description.StepRef, []store.ContentRef{result}, map[string]string{"stage": description.StageRef, "step": description.StepRef, "outcome": "completed"})
	case waveRouteToDecision:
		// Routing is replaced by the retained decision surface's own action
		// before application; a routed action reaching effects lost its owner.
		return false, errors.New("Review completion routing lacks its decision surface")
	case wavePublishCompletion:
		if err := producer.requireNativeNonLaunchBoundary(run.reader); err != nil {
			return false, err
		}
		if position.Completion == nil {
			return false, errors.New("Review completion publication lacks its located admitted derivation")
		}
		at := run.service.now()()
		// The admitted candidate material the record references publishes to
		// the settled Review step exactly as the retained presentation
		// publishes it, so consumers read one admitted source of per-role
		// truth. Prepared bytes are content-addressed; a restart re-derives
		// the same references and skips what already committed.
		review := state.Steps
		var reviewOutputs []ArtifactRef
		for i := range review {
			if review[i].StepRef == "review" {
				reviewOutputs = review[i].Outputs
			}
		}
		for _, blob := range []wavePreparedBlob{position.Completion.Normalized, position.Completion.Candidate} {
			ref, err := run.reader.PutBlob(blob.Wire)
			if err != nil {
				return false, err
			}
			if ref != blob.Ref {
				return false, errors.New("Review completion bytes differ from their located references")
			}
		}
		pending := []ArtifactRef{}
		publishedTypes := map[store.ContentRef]bool{}
		publishedTypesByKind := map[string]bool{}
		for _, output := range reviewOutputs {
			publishedTypes[output.Content] = true
			publishedTypesByKind[output.ArtifactType] = true
		}
		// The clean completion publishes the normalized findings and the
		// candidate at the next output indexes; after an adjustment cycle the
		// presented candidate from the last decision surface stays admitted
		// alongside them.
		if !publishedTypesByKind["chorus-review.normalized-findings.v1"] {
			pending = append(pending, ArtifactRef{ArtifactType: "chorus-review.normalized-findings.v1", Content: position.Completion.Normalized.Ref})
		}
		if !publishedTypes[position.Completion.Candidate.Ref] {
			pending = append(pending, ArtifactRef{ArtifactType: ReviewCandidateArtifactV1, Content: position.Completion.Candidate.Ref})
		}
		if len(pending) != 0 {
			if err := emitAddedStepOutputsRunLogV2(run.writer, run.reader, run.runDir, at, "review", "review", len(reviewOutputs), pending); err != nil {
				return false, err
			}
		}
		current := producer.state
		if _, exists := current.Steps[description.StepRef]; !exists {
			// The publication effect owns its step's whole lifecycle so an
			// unresolved composition leaves no started step behind. The start
			// commits first; a cut before the record's publication restarts on
			// a started step and republishes idempotently.
			if err := ensureStageStartedRunLogV2(run.writer, run.reader, run.runDir, at, description.StageRef, description.StepRef); err != nil {
				return false, err
			}
			started, err := runLogProducerFor(run.writer, run.reader, run.runDir)
			if err != nil {
				return false, err
			}
			current = started.state
		}
		owner, exists := current.Steps[description.StepRef]
		if !exists || owner.Stage != description.StageRef || !owner.Started {
			return false, errors.New("Review completion publication lacks its started step")
		}
		record := store.ContentRef{}
		published := false
		for _, output := range owner.Outputs {
			if output.ArtifactType == ReviewCompletionArtifactV1 {
				if published {
					return false, errors.New("Review completion step has excess published records")
				}
				record, published = output.Content, true
			}
		}
		if !published {
			// The committing event derives from the reduced state, so a
			// restart before the commit recomputes the same content-addressed
			// record bytes.
			wire, err := json.Marshal(position.Completion.Record)
			if err != nil {
				return false, err
			}
			record, err = run.reader.PutBlob(wire)
			if err != nil {
				return false, err
			}
			if err := emitAddedStepOutputsRunLogV2(run.writer, run.reader, run.runDir, at, description.StageRef, description.StepRef, len(owner.Outputs), []ArtifactRef{{ArtifactType: ReviewCompletionArtifactV1, Content: record}}); err != nil {
				return false, err
			}
		}
		if owner.Status == "closed" {
			if owner.Outcome != "completed" || owner.Result == nil || *owner.Result != record {
				return false, errors.New("closed Review completion differs from its published record")
			}
			return true, nil
		}
		// After the committing event the restart finishes successors only:
		// the close records the step's result and outcome, then the walk
		// continues to the next-input or terminal seam.
		err := appendAdmittedRunLogV2(run.writer, run.reader, run.runDir, at, "stage_finished", stringPtr(description.StageRef), stringPtr(description.StepRef), []store.ContentRef{record}, map[string]string{"stage": description.StageRef, "step": description.StepRef, "outcome": "completed"})
		if err == nil {
			AttachedProgress(run.ctx).Mark(position.Completion.Progress)
		}
		return true, err
	default:
		return false, errors.New("wave effect lacks its described typed construction")
	}
}

func validateCapturedWaveMember(reader *store.Store, log ReducedRunLog, description OperationDescription, position wavePosition, member waveMemberPosition, work *waveCallV8) error {
	row, owner := member.Row, member.Owner
	actualRows := 0
	for _, actual := range log.AssignmentExecution.Assignments {
		if actual.AssignmentArtifactRef == row.AssignmentArtifactRef {
			actualRows++
			if !reflect.DeepEqual(actual, row) {
				return errors.New("captured Wave differs from its actual current row")
			}
		}
	}
	if actualRows != 1 {
		return errors.New("captured Wave lacks one actual current member row")
	}
	actualOwner, err := readJSON[AssignmentV1](reader, row.AssignmentArtifactRef)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(owner, actualOwner) {
		return errors.New("copied Wave owner differs from actual assignment bytes")
	}
	nonEntry, err := recheckWaveNonEntryCoordinates(reader, log, description, position, member)
	if err != nil {
		return err
	}
	if owner.AssignmentRef != row.AssignmentRef || owner.ConfigurationResolutionRef != log.Configuration.Resolution.Content || position.Wave == nil || row.DecisionRef == nil || work.call.AssignmentRef != row.AssignmentArtifactRef || work.envelope.AssignmentRef != row.AssignmentArtifactRef || work.envelope.AssignmentDecisionRef != *row.DecisionRef || work.call.DecisionRef != *row.DecisionRef || work.call.TaskRef != owner.TaskRef || work.call.Role != owner.RoleID || owner.StageRef != description.StageRef || owner.StepRef != description.StepRef || work.call.WaveRef != position.WaveRef {
		return errors.New("captured wave call differs from its current member operands")
	}
	decision, err := readJSON[AssignmentDecisionV1](reader, *row.DecisionRef)
	if err != nil {
		return err
	}
	if decision.AssignmentRef != row.AssignmentArtifactRef || decision.SelectedTargetRef != work.call.Target.TargetRef {
		return errors.New("captured wave decision differs from its assignment or target")
	}
	actualStarts := false
	for _, attempt := range log.Attempts {
		actualStarts = actualStarts || attempt.Assignment == row.AssignmentArtifactRef
	}
	if (!nonEntry && (len(member.Attempts) != 0 || actualStarts || row.Status != "authorized" && row.Status != "running")) || len(row.AttemptRefs) != 0 || row.SelectedValueRef != nil || row.OperatorResponseRef != nil || row.SupersededBy != nil {
		return errors.New("captured wave member already has an admitted start or result")
	}
	if member.Call != nil && (member.Call.Request != work.requestRef || member.Call.Wave != position.WaveRef || member.Call.Role != work.call.Role || member.Call.Target != work.call.Target.TargetRef || member.Call.Step != description.StepRef) {
		return errors.New("captured wave call contradicts logged authorization")
	}
	if row.Status == "running" && member.Call == nil && !capturedWavePlanMember(position, member) {
		return errors.New("running captured wave member lacks call authorization")
	}
	if nonEntry {
		actualStep, exists := log.Steps[description.StepRef]
		if !exists || actualStep.Stage != description.StageRef || actualStep.Status != "open" || log.PendingInteraction != nil || position.Plan == nil || position.PlanRef.BlobRef == "" {
			return errors.New("non-entry dispatch lacks its actual running owner and plan")
		}
		actualPlan, err := readJSON[ParallelCallPlanV1](reader, position.PlanRef)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(actualPlan, *position.Plan) {
			return errors.New("non-entry dispatch copied a different captured plan")
		}
		required := map[ArtifactRef]bool{{AssignmentArtifactV1, row.AssignmentArtifactRef}: false, {AssignmentDecisionArtifactV1, *row.DecisionRef}: false, {request.ExecutorRequestSchemaV8, work.requestRef}: false, {AssignmentWaveArtifactV1, position.WaveRef}: false, {ParallelCallPlanArtifactV1, position.PlanRef}: false}
		for _, input := range actualStep.Inputs {
			if _, needed := required[input]; needed {
				required[input] = true
			}
		}
		for _, joined := range required {
			if !joined {
				return errors.New("non-entry dispatch lost an actual publication operand")
			}
		}
	}
	recovery, err := resolveCapturedWaveRecovery(reader, log, description, position, member, *work, decision)
	if err != nil {
		return err
	}
	work.call.Recovery = recovery
	// Only already-validated, producer-held authority can classify a new
	// dispatch. The route label and a plan's mode are not authorization.
	if recovery != nil {
		switch {
		case recovery.Action == "retry_same_target":
			work.progressMode = progress.Retry
		case recovery.Action == "dispatch_target" && recovery.TargetChanged:
			work.progressMode = progress.Remap
		}
	} else if work.Review != nil && decision.Source == "profile_policy" && decision.Action == "automatic_fallback" {
		if advance, ok := ProjectAdvanceDispatch(owner); ok && advance.Cause == "automatic" && advance.TargetRef == decision.SelectedTargetRef {
			work.progressMode = progress.Fallback
		}
	}
	return nil
}

func dispatchCapturedWave(run *waveRun, description OperationDescription, position wavePosition, action waveAction, state *State) error {
	producer, err := runLogProducerFor(run.writer, run.reader, run.runDir)
	if err != nil {
		return err
	}
	retry, err := newScopedRetryGate(producer.state, description.StepRef, position.WaveRef, position.Plan)
	if err != nil {
		return err
	}
	onward := newNativeOnwardGate(producer.state, description.StepRef, position.WaveRef, position.PlanRef)
	if onward != nil {
		if retry != nil || len(position.Continuations) != 0 || position.Plan == nil || position.Plan.Mode != "profile_policy" || position.Plan.InteractionRef != nil {
			return errors.New("onward authority cannot select a retry or continuation")
		}
		if err := requireOnwardRestoredCleanup(producer, run.reader, onward); err != nil {
			return err
		}
	} else if err := requireRetryRestoredCleanup(producer, run.reader, retry); err != nil {
		return err
	}
	if retry == nil && onward == nil {
		risks, _, err := nativeRetryRiskSnapshot(producer.state)
		if err != nil {
			return err
		}
		if len(risks) != 0 {
			return fmt.Errorf("%w: retained native uncertainty requires a separate onward choice", errCleanupCapacityUnestablished)
		}
	}
	if retry != nil && len(position.Continuations) != 0 {
		return errors.New("scoped retry cannot consume an automatic continuation")
	}
	if position.Plan == nil || position.Plan.AssignmentWaveRef != position.WaveRef || position.WaveStatus != "authorized" {
		return errors.New("captured dispatch lacks its original authorized wave plan")
	}
	ctx, err := withRestoredCleanup(run.ctx, run.writer, run.reader, run.runDir)
	if err != nil {
		return err
	}
	binding, ok := description.Wave.(waveCallBinding)
	if !ok {
		return errors.New("wave lacks its typed captured-call hydration")
	}
	if retry != nil {
		ctx = context.WithValue(ctx, scopedRetryGateKey{}, retry)
		accepted := producer.state.Interactions[retry.interaction].ScopedRetry
		chosen := make([]store.ContentRef, 0, len(action.Members))
		for _, ref := range action.Members {
			for _, member := range accepted.Members {
				if member.Replacement == ref {
					chosen = append(chosen, ref)
					break
				}
			}
		}
		if len(chosen) == 0 {
			return fmt.Errorf("%w: no current selected retry is pending", errCleanupCapacityUnestablished)
		}
		action.Members = chosen
	}
	if onward != nil {
		ctx = context.WithValue(ctx, nativeOnwardGateKey{}, onward)
		current, err := nativeOnwardScopeForDispatch(*run, producer.state, description, position, action)
		if err != nil {
			return err
		}
		offered := producer.state.Interactions[onward.interaction].Onward.Scope
		if current == nil || !onwardScopeContainsRemaining(offered, *current) {
			return fmt.Errorf("%w: current onward effects differ from the accepted scope", errCleanupCapacityUnestablished)
		}
	}
	work := map[store.ContentRef]waveCallV8{}
	selectNativeDispatch := func(call *waveCallV8) {
		call.nativeCatalog, call.nativeRecipe = run.service.selectNativeDispatch(call.call.Target, call.call.BundleBinding)
	}
	for _, member := range position.Members {
		if !containsRef(action.Members, member.Row.AssignmentArtifactRef) {
			continue
		}
		current, leaf, err := currentWaveMember(position, member)
		if err != nil {
			return err
		}
		member = leaf
		call, err := binding.hydrateWaveMember(run.reader, *state, current, member)
		if err != nil {
			return err
		}
		if err := validateCapturedWaveMember(run.reader, producer.state, description, current, member, &call); err != nil {
			return err
		}
		selectNativeDispatch(&call)
		if retry != nil && (!call.nativePrepared() || call.call.WaveRef != retry.wave) {
			return errors.New("scoped retry has no current native preparation on its exact wave")
		}
		if onward != nil && (!call.nativePrepared() || call.call.WaveRef != onward.wave) {
			return errors.New("onward dispatch has no current native preparation on its exact wave")
		}
		work[member.Row.AssignmentArtifactRef] = call
	}
	if len(work) != len(action.Members) {
		return errors.New("captured dispatch lost an original member position")
	}
	selection := captureExecutionBeforeMutation(state.AssignmentExecution)
	for i := range selection.Assignments {
		row := &selection.Assignments[i]
		if containsRef(action.Members, row.AssignmentArtifactRef) {
			row.Status = "authorized"
			row.AttemptRefs = nil
		} else if (row.Status == "running" || row.Status == "authorized") && len(row.AttemptRefs) == 0 {
			row.Status = "unresolved"
		}
	}
	batches, err := selectParallelBatches(*position.Plan, selection.Assignments)
	if err != nil {
		return err
	}
	step := stepByRef(state, description.StepRef)
	// The beforeBatch/publishClosed owner is the parallel controller, not the
	// worker goroutines. Carry only the coordinate for its current root batch.
	// A descendant uses its own publication and is not part of this count.
	var family progress.Family
	if description.StageRef == "review" {
		family = progress.Review
	} else if source, ok := binding.(waveProgressBinding); ok {
		family = source.progressFamily()
	}
	display := AttachedProgress(ctx)
	if family == 0 {
		display = nil
	}
	var options optionsWaveProgress
	var rootMode progress.Mode
	var saved int
	if display != nil {
		if data := attachedProgressData(ctx); data.optionsWave == position.WaveRef {
			options = data.optionsPlan
		}
		rootMode = commonWaveProgressMode(work)
		if family == progress.Review && position.Plan.Mode == "profile_policy" {
			for _, member := range position.Members {
				if member.Row.Status == "selected" && member.Row.SelectedValueRef != nil && len(member.Row.AttemptRefs) > 0 && member.Row.SupersededBy == nil && !containsRef(action.Members, member.Row.AssignmentArtifactRef) {
					saved++
				}
			}
		}
	}
	var observed waveProgressCohort
	var descendants map[store.ContentRef]waveProgressCohort
	var whole *progress.PlannedWave
	if display != nil {
		if len(position.Continuations) == 0 {
			whole = fullWaveProgressPlan(family, rootMode, options, position, batches, work)
		}
		if _, supports := description.Wave.(waveContinuationBinding); supports && onward == nil {
			descendants = make(map[store.ContentRef]waveProgressCohort)
		}
	}
	var writerMu sync.Mutex
	beforeBatch := func(batch ParallelCallBatchV1) error {
		if whole == nil {
			observed = waveProgressCohort{}
		}
		filtered := batch
		filtered.Calls = nil
		for _, call := range batch.Calls {
			if _, original := work[call.AssignmentRef]; original {
				filtered.Calls = append(filtered.Calls, call)
			}
		}
		if len(filtered.Calls) == 0 {
			return nil
		}
		writerMu.Lock()
		batchRun := *run
		batchRun.ctx = ctx
		err := publishCapturedWaveBatch(&batchRun, description, position, state, work, filtered, retry)
		var frame *progress.PlannedWave
		if err == nil && display != nil {
			if whole != nil {
				if observed.id == "" {
					frame = whole
				}
			} else {
				frame = batchWaveProgressPlan(family, rootMode, position.WaveRef, filtered, work)
			}
			if frame != nil {
				observed = waveProgressCohort{id: frame.Cohort, calls: frame.Calls}
			}
		}
		writerMu.Unlock()
		if frame != nil {
			if saved != 0 {
				display.Mark(progress.Milestone{Kind: progress.Saved, Total: saved})
				saved = 0
			}
			display.Plan(*frame)
		}
		return err
	}
	var reviewStarts sync.Map
	var workMu sync.RWMutex
	execute := func(child context.Context, planned ParallelPlannedCallV1) indexedParallelResult[stageResult] {
		workMu.RLock()
		call := work[planned.AssignmentRef]
		workMu.RUnlock()
		var native *nativeDispatchPreparation
		if call.nativePrepared() {
			entry := preparedNativeAttemptStart{stage: description.StageRef, step: description.StepRef, attempt: waveCallAttemptID(call), target: call.call.Target.TargetRef, request: call.requestRef, assignment: call.call.AssignmentRef, wave: call.call.WaveRef, retry: retry, onward: onward, catalog: call.nativeCatalog}
			native = &nativeDispatchPreparation{attempt: entry.attempt, target: entry.target, client: call.call.Target.Client.ClientRef, request: entry.request, catalog: call.nativeCatalog}
			if call.nativeRecipe != nil {
				native.recipe = *call.nativeRecipe
			}
			native.enter = func(attempt inference.Attempt, assessment inference.LaunchAssessment) (binding inference.NativeOwnerBinding, err error) {
				err = inference.GuardNativeEntry(child, func() error {
					writerMu.Lock()
					defer writerMu.Unlock()
					binding, err = enterPreparedNativeAttempt(run.writer, run.reader, run.runDir, run.service.now()(), entry, attempt, assessment)
					return err
				})
				return binding, err
			}
			child = context.WithValue(child, nativeDispatchPreparationKey{}, native)
		}
		if call.Review != nil {
			captured := *call.Review
			captured.Call.PlannedStart = capturedParallelPlannedStart(child)
			actual := time.Now().UTC()
			reviewStarts.Store(captured.Call.CallRef, actual)
			result := executeAttempt(child, run.reader, call.call.Contract, captured, actual, &reviewStarts)
			value := stageResult{Review: &result, Err: result.Err, Cleanup: result.Cleanup, CleanupDone: result.CleanupDone}
			return indexedParallelResult[stageResult]{Call: planned, Value: value, Err: result.Err, Cleanup: result.Cleanup, CleanupDone: result.CleanupDone, native: native, Skipped: native != nil && !native.binding.Valid()}
		}
		result := executeStage(child, run.reader, call.call, call.envelope, call.wire, call.requestRef)
		return indexedParallelResult[stageResult]{Call: planned, Launched: result.ClientStarted, Skipped: result.Skipped || (native != nil && !native.binding.Valid()), Value: result, Err: result.Err, Cleanup: result.Cleanup, CleanupDone: result.CleanupDone, native: native}
	}
	// The controller consumes the single value immediately after publication
	// and any native capacity scope check. Workers never access this value.
	var observation progress.SettledAttempt
	publishClosed := func(result indexedParallelResult[stageResult]) (publishErr error) {
		writerMu.Lock()
		defer writerMu.Unlock()
		if live := result.native; live != nil && live.binding.Valid() {
			if retry != nil {
				defer delete(retry.supervised, live.attempt)
			}
			if onward != nil {
				defer delete(onward.supervised, live.attempt)
			}
			defer func() {
				if publishErr != nil {
					return
				}
				_, err := admitLiveNativeScope(run.writer, run.reader, run.runDir, run.service.now()(), live)
				if err != nil {
					var appendErr nativeScopeAppendError
					if errors.As(err, &appendErr) {
						publishErr = err
					}
					return
				}
				live.ordinaryCovered = nativeOrdinaryCoverage(producer.state.RunID, producer.state.Attempts[live.attempt])
			}()
		}
		if result.Skipped || result.Value.Err != nil {
			return nil
		}
		if result.Value.Review != nil {
			prepared, err := readCapturedReviewExecutionV8(run.reader, *state)
			if err != nil {
				return err
			}
			roles, err := restoreRoleResultsV8(run.reader, prepared, *step, state.AssignmentExecution.Assignments)
			if err != nil {
				return err
			}
			published, err := publishReviewAttempt(run.writer, run.reader, run.runDir, state, roles, *result.Value.Review, run.service.now())
			if err == nil {
				*result.Value.Review = published
				if display != nil && published.Attempt.AssignmentRef == result.Call.AssignmentRef {
					wave := published.Attempt.AssignmentWaveRef
					if wave == position.WaveRef {
						observation = observed.reviewSettled(published)
					} else if p, ok := descendants[wave]; ok {
						observation = p.reviewSettled(published)
						delete(descendants, wave)
					}
				}
			}
			return err
		}
		_, err := run.service.publishStageAttempt(run.writer, run.reader, run.runDir, state, step, result.Value)
		a := result.Value.Attempt
		if err == nil && display != nil && a.AssignmentWaveRef == position.WaveRef && a.AssignmentRef == result.Call.AssignmentRef {
			workMu.RLock()
			unit := work[a.AssignmentRef].call.progressProblem
			workMu.RUnlock()
			observation = observed.stageSettled(result.Value, unit, options.ordinals[unit])
		}
		return err
	}
	continuation := parallelContinuationEffects[stageResult]{PlanRef: position.PlanRef, NativeDeferred: func(planned ParallelPlannedCallV1) bool {
		workMu.RLock()
		defer workMu.RUnlock()
		return work[planned.AssignmentRef].nativePrepared()
	}}
	if display != nil {
		continuation.AfterPublish = func() {
			if observation.Cohort != "" {
				fact := observation
				observation = progress.SettledAttempt{}
				display.Settle(fact)
			}
		}
	}
	if _, supports := description.Wave.(waveContinuationBinding); supports && onward == nil {
		for _, slot := range position.Continuations {
			if !containsRef(action.Members, slot.RootAssignment) {
				continue
			}
			continuation.Captured = append(continuation.Captured, parallelCapturedContinuation{ParentAssignment: slot.ParentAssignment, RootAssignment: slot.RootAssignment, PlanRef: slot.Position.PlanRef, Plan: *slot.Position.Plan})
		}
		continuation.Before = func(plan ParallelCallPlanV1, batch ParallelCallBatchV1) error {
			writerMu.Lock()
			var frame *progress.PlannedWave
			defer func() {
				writerMu.Unlock()
				if frame != nil {
					display.Plan(*frame)
				}
			}()
			producer, err := runLogProducerFor(run.writer, run.reader, run.runDir)
			if err != nil {
				return err
			}
			current, err := readCurrentContinuationPosition(run.reader, *state, producer.state, description, plan)
			if err != nil {
				return err
			}
			member := current.Members[0]
			call, err := binding.hydrateWaveMember(run.reader, *state, current, member)
			if err != nil {
				return err
			}
			if err := validateCapturedWaveMember(run.reader, producer.state, description, current, member, &call); err != nil {
				return err
			}
			selectNativeDispatch(&call)
			workMu.Lock()
			work[member.Row.AssignmentArtifactRef] = call
			workMu.Unlock()
			if err := publishCapturedWaveBatch(run, description, current, state, work, batch); err != nil {
				return parallelContinuationPublicationError{Err: err}
			}
			if descendants != nil && call.progressMode == progress.Fallback && len(batch.Calls) == 1 && batch.Calls[0].AssignmentRef == member.Row.AssignmentArtifactRef {
				frame = batchWaveProgressPlan(family, call.progressMode, current.WaveRef, batch, work)
				if frame != nil {
					frame.Batch = false // the admitted fallback is the entire one-call cohort
					descendants[current.WaveRef] = waveProgressCohort{id: frame.Cohort, calls: frame.Calls}
				}
			}
			return nil
		}
		continuation.Closed = func(closed parallelClosedMember[stageResult]) (*parallelCapturedContinuation, error) {
			writerMu.Lock()
			defer writerMu.Unlock()
			if !closed.Result.Cleanup.Established() {
				return nil, errors.New("Wave continuation lacks physically closed member")
			}
			producer, err := runLogProducerFor(run.writer, run.reader, run.runDir)
			if err != nil {
				return nil, err
			}
			current, err := readCurrentContinuationPosition(run.reader, *state, producer.state, description, closed.Plan)
			if err != nil {
				return nil, err
			}
			for _, member := range current.Members {
				if member.Row.AssignmentArtifactRef != closed.Result.Call.AssignmentRef {
					continue
				}
				next, err := publishWaveContinuation(run, description, current, member, &closed.Result.Value, state)
				if err != nil || next == nil {
					return nil, err
				}
				next.RootAssignment = closed.RootAssignment
				return next, nil
			}
			return nil, errors.New("closed Wave continuation lost its actual member")
		}
	}
	_, err = executeParallelBatches(ctx, *position.Plan, batches, beforeBatch, execute, publishClosed, continuation)
	return err
}

type waveProgressCohort struct {
	id    string
	calls int
}

func (p waveProgressCohort) reviewSettled(result attemptResult) progress.SettledAttempt {
	outcome := progress.NotAdmitted
	if result.AdmissionOutcome == "accepted" {
		outcome = progress.Accepted
	}
	a := result.Attempt
	return progress.SettledAttempt{Cohort: p.id, Assignment: a.AssignmentRef.BlobRef, Attempt: a.AttemptRef, Denominator: p.calls, Role: progressRoleLabel(a.Role), Outcome: outcome}
}

func (p waveProgressCohort) stageSettled(result stageResult, problem string, ordinal int) progress.SettledAttempt {
	outcome := progress.NotAdmitted
	if result.Interrupted {
		outcome = progress.Interrupted
	} else if result.Admission.Outcome == "accepted" && result.Attempt.StructuredValueRef != nil {
		outcome = progress.Accepted
	}
	a := result.Attempt
	return progress.SettledAttempt{Cohort: p.id, Assignment: a.AssignmentRef.BlobRef, Attempt: a.AttemptRef, Problem: problem, ProblemOrdinal: ordinal, Denominator: p.calls, Role: progressRoleLabel(a.Role), Outcome: outcome}
}

// The captured catalog carries role IDs rather than separate display labels.
// Use fixed spellings for the built-ins and the admitted ID for custom roles.
func progressRoleLabel(id string) string {
	switch id {
	case "systems_architect":
		return "Systems Architect"
	case "product_manager":
		return "Product Manager"
	case "documentation_writer":
		return "Documentation Writer"
	case "qa_contracts_engineer":
		return "QA Contracts Engineer"
	case "runtime_reliability_engineer":
		return "Runtime Reliability Engineer"
	case "radical_pragmatist":
		return "Radical Pragmatist"
	case "security_researcher":
		return "Security Researcher"
	case "engineering_manager":
		return "Engineering Manager"
	case "generalist":
		return "Generalist"
	}
	return id
}

func commonWaveProgressMode(work map[store.ContentRef]waveCallV8) progress.Mode {
	var mode progress.Mode
	seen := false
	for _, call := range work {
		if seen && mode != call.progressMode {
			return progress.Ordinary // roster retains the actual per-member modes
		}
		mode, seen = call.progressMode, true
	}
	return mode
}

func fullWaveProgressPlan(family progress.Family, mode progress.Mode, options optionsWaveProgress, position wavePosition, selected []ParallelCallBatchV1, work map[store.ContentRef]waveCallV8) *progress.PlannedWave {
	if len(selected) != len(position.Plan.Batches) {
		return nil
	}
	plan := progress.PlannedWave{Cohort: position.WaveRef.BlobRef, Family: family, Mode: mode}
	for idx, batch := range selected {
		original := position.Plan.Batches[idx]
		// selectParallelBatches can only remove calls; equal positions and sizes
		// establish the whole authorized root plan without scanning the suffix.
		if batch.BatchIndex != original.BatchIndex || len(batch.Calls) != len(original.Calls) {
			return nil
		}
		for i := range min(len(batch.Calls), max(0, progress.MaxRoster-plan.Calls)) {
			call, ok := work[batch.Calls[i].AssignmentRef]
			if !ok {
				return nil
			}
			plan.Roster[plan.Calls+i] = call.progressMember()
		}
		plan.Calls += len(batch.Calls)
	}
	if plan.Calls == 0 || plan.Calls != len(work) {
		return nil
	}
	plan.RosterSize = plan.Calls
	if options.open > 0 && options.members > 0 && plan.Calls/options.open == options.members && plan.Calls%options.open == 0 {
		plan.OpenProblems, plan.Members = options.open, options.members
		// The freshly selected unit-major plan repeats the same captured
		// crew for each open Problem. Show the crew once, not once per unit.
		plan.RosterSize = options.members
	}
	return &plan
}

func batchWaveProgressPlan(family progress.Family, mode progress.Mode, wave store.ContentRef, batch ParallelCallBatchV1, work map[store.ContentRef]waveCallV8) *progress.PlannedWave {
	plan := progress.PlannedWave{Cohort: fmt.Sprintf("%s/batch/%d", wave.BlobRef, batch.BatchIndex), Family: family, Mode: mode, Batch: true, Calls: len(batch.Calls), RosterSize: len(batch.Calls)}
	for i := range min(len(batch.Calls), progress.MaxRoster) {
		call, ok := work[batch.Calls[i].AssignmentRef]
		if !ok {
			return nil
		}
		plan.Roster[i] = call.progressMember()
	}
	return &plan
}

func (call waveCallV8) progressMember() progress.Member {
	if review := call.Review; review != nil {
		return progress.Member{Role: progressRoleLabel(review.Role.RoleID), Target: review.Target.TargetRef, Mode: call.progressMode}
	}
	return progress.Member{Role: progressRoleLabel(call.call.Role), Target: call.call.Target.TargetRef, Mode: call.progressMode}
}

func waveCallAttemptID(call waveCallV8) string {
	if call.Review != nil {
		return fmt.Sprintf("attempt-%s-%04d", call.Review.Role.RoleID, call.Review.AttemptNumber)
	}
	return "attempt-" + call.call.TaskRef
}

func publishCapturedWaveBatch(run *waveRun, description OperationDescription, position wavePosition, state *State, work map[store.ContentRef]waveCallV8, batch ParallelCallBatchV1, retries ...*scopedRetryGate) error {
	producer, err := runLogProducerFor(run.writer, run.reader, run.runDir)
	if err != nil {
		return err
	}
	if framingWaveStatusV8(*state, position.WaveRef) != "authorized" {
		return errors.New("wave batch lacks its current authorized wave")
	}
	var retry *scopedRetryGate
	if len(retries) > 0 {
		retry = retries[0]
	}
	if retry != nil && retry.wave != position.WaveRef {
		return errors.New("retry batch has a different admitted wave")
	}
	var onward *nativeOnwardGate
	if run.ctx != nil {
		onward, _ = run.ctx.Value(nativeOnwardGateKey{}).(*nativeOnwardGate)
	}
	if onward != nil {
		if retry != nil || onward.wave != position.WaveRef || onward.plan != position.PlanRef {
			return errors.New("onward batch differs from its admitted plan")
		}
		if err := requireOnwardRestoredCleanup(producer, run.reader, onward); err != nil {
			return err
		}
	} else if err := requireRetryRestoredCleanup(producer, run.reader, retry); err != nil {
		return err
	}
	before := captureExecutionBeforeMutation(state.AssignmentExecution)
	for _, planned := range batch.Calls {
		call, exists := work[planned.AssignmentRef]
		if !exists || call.call.TaskRef != planned.TaskRef {
			return errors.New("wave planned call lacks its captured request")
		}
		var selected *waveMemberPosition
		for _, member := range position.Members {
			if member.Row.AssignmentArtifactRef == planned.AssignmentRef {
				if selected != nil {
					return errors.New("wave batch repeats a selected member")
				}
				copy := member
				selected = &copy
			}
		}
		if selected == nil {
			return errors.New("wave batch lost its selected current member")
		}
		if err := validateCapturedWaveMember(run.reader, producer.state, description, position, *selected, &call); err != nil {
			return err
		}
		nonEntry, err := recheckWaveNonEntryCoordinates(run.reader, producer.state, description, position, *selected)
		if err != nil {
			return err
		}
		found := false
		for i := range state.AssignmentExecution.Assignments {
			row := &state.AssignmentExecution.Assignments[i]
			if row.AssignmentArtifactRef != planned.AssignmentRef {
				continue
			}
			if len(row.AttemptRefs) != 0 || !nonEntry && row.Status != "authorized" && row.Status != "running" {
				return errors.New("wave assignment already started or closed")
			}
			row.Status, found = "running", true
		}
		if !found {
			return errors.New("wave assignment was not admitted")
		}
	}
	state.Run.Revision++
	at := run.service.now()()
	if err := publish(run.writer, *state, at, store.Event{Kind: "stage_started", StageRef: &description.StageRef, StepRef: &description.StepRef, SubjectRef: &batch.BatchRef, Outcome: stringPtr("batch_dispatch"), Refs: []store.ContentRef{position.WaveRef}, Facts: map[string]any{"revision": state.Run.Revision}}); err != nil {
		return err
	}
	if err := emitExecutionMutationRunLogV2(run.writer, run.reader, run.runDir, at, before, state.AssignmentExecution); err != nil {
		return err
	}
	for _, planned := range batch.Calls {
		call := work[planned.AssignmentRef]
		already := false
		for _, logged := range producer.state.Calls {
			if logged.Assignment == planned.AssignmentRef {
				already = true
			}
		}
		if !already {
			if err := appendAdmittedRunLogV2(run.writer, run.reader, run.runDir, at, "call_authorized", &description.StageRef, &description.StepRef, []store.ContentRef{call.requestRef, call.call.AssignmentRef, position.WaveRef}, map[string]any{"step": description.StepRef, "role": call.call.Role, "target": call.call.Target.TargetRef, "compatible_targets": call.call.CompatibleTargetRefs}); err != nil {
				return err
			}
		}
		if call.nativePrepared() {
			continue
		}
		if err := emitStartedAttemptRunLogV2(run.writer, run.reader, run.runDir, at, description.StageRef, description.StepRef, waveCallAttemptID(call), call.call.Target.TargetRef, call.requestRef, call.call.AssignmentRef, position.WaveRef); err != nil {
			return err
		}
	}
	return nil
}

func presentCompleteWaveRecovery(run *waveRun, description OperationDescription, position wavePosition, action waveAction, state *State) error {
	producer, err := runLogProducerFor(run.writer, run.reader, run.runDir)
	if err != nil {
		return err
	}
	_, digest, err := nativeRetryRiskForWave(producer.state, description.StepRef, position.WaveRef)
	if err != nil {
		return err
	}
	if err := producer.restoredCleanupErrorFor(run.reader, digest != "" && position.WaveStatus == "complete"); err != nil {
		return err
	}
	binding, ok := description.Wave.(wavePresentationBinding)
	if !ok {
		return errors.New("wave lacks its captured recovery presentation coordinates")
	}
	schemas, err := binding.recoveryWaveSchemas(run.reader, *state)
	if err != nil {
		return err
	}
	for _, blob := range schemas.Prepared {
		ref, err := run.reader.PutBlob(blob.Wire)
		if err != nil {
			return err
		}
		if ref != blob.Ref {
			return errors.New("prepared recovery presentation schema changed")
		}
	}
	if position.WaveStatus != "complete" || position.Wave == nil {
		return errors.New("recovery presentation lacks its settled actual wave")
	}
	before := captureExecutionBeforeMutation(state.AssignmentExecution)
	failures := []assignmentRecoveryFailure{}
	typedFailures := false
	if binding, ok := description.Wave.(waveRecoveryFailureBinding); ok {
		typedFailures = true
		failures, err = binding.waveRecoveryFailures(run.reader, *state)
		if err != nil {
			return err
		}
		for _, failure := range failures {
			currentMember := false
			for _, root := range position.Members {
				if !containsRef(action.Members, root.Row.AssignmentArtifactRef) {
					continue
				}
				current, member, err := currentWaveMember(position, root)
				if err != nil {
					return err
				}
				currentMember = currentMember || member.Row.AssignmentArtifactRef == failure.AssignmentContent && current.WaveRef == failure.WaveRef
			}
			if !currentMember {
				return errors.New("typed Wave recovery failure is outside its actual unresolved current members")
			}
			joined := false
			for _, row := range state.AssignmentExecution.Assignments {
				if row.AssignmentArtifactRef == failure.AssignmentContent && row.Status == "unresolved" && row.SupersededBy == nil && row.SelectedValueRef == nil && failure.Assignment.StageRef == description.StageRef && failure.Assignment.StepRef == description.StepRef {
					joined = true
				}
			}
			if !joined || framingWaveStatusV8(*state, failure.WaveRef) != "complete" {
				return errors.New("typed Wave recovery failure lacks its current unresolved row and settled family")
			}
		}
	} else {
		for _, member := range position.Members {
			if !containsRef(action.Members, member.Row.AssignmentArtifactRef) {
				continue
			}
			reason, target := "interrupted", ""
			latest, interrupted := -1, false
			for _, recorded := range member.Attempts {
				if recorded.ClosedSequence > latest && recorded.Target != "" {
					target, latest = recorded.Target, recorded.ClosedSequence
					interrupted = recorded.Status == "complete" && recorded.ClosedSequence > 0 && recorded.Outcome == "interrupted"
				}
			}
			if len(member.Row.AttemptRefs) != 0 && !interrupted {
				attempt, err := readJSON[inferenceAttemptWire](run.reader, member.Row.AttemptRefs[len(member.Row.AttemptRefs)-1])
				if err != nil {
					return err
				}
				reason = reasonForStageResult(stageResult{Attempt: attempt}, false)
			}
			if target == "" {
				return errors.New("unresolved wave member lacks its captured attempted target")
			}
			failure, err := assignmentFailure(run.reader, state, stageResult{Attempt: inferenceAttemptWire{AssignmentRef: member.Row.AssignmentArtifactRef, AssignmentWaveRef: position.WaveRef, TargetRef: target}}, reason)
			if err != nil {
				return err
			}
			failures = append(failures, failure)
		}
	}
	if !typedFailures && len(failures) != len(action.Members) || len(failures) == 0 {
		return fmt.Errorf("wave recovery has %d of %d unresolved members", len(failures), len(action.Members))
	}
	if err := emitExecutionMutationRunLogV2(run.writer, run.reader, run.runDir, run.service.now()(), before, state.AssignmentExecution); err != nil {
		return err
	}
	_, err = run.service.awaitAssignmentRecovery("sing", run.writer, run.reader, run.runDir, run.warnings, *state, failures, schemas)
	return err
}

func prepareInitialWave(run *waveRun, description OperationDescription, state *State, position wavePosition) error {
	step := stepByRef(state, description.StepRef)
	if step == nil || step.Status != "running" || state.PendingInteraction != nil || len(step.Attempts) != 0 {
		return errors.New("initial wave lacks its fresh selected-input authority")
	}
	binding, ok := description.Wave.(waveInitialBinding)
	if !ok {
		return errors.New("wave lacks its typed initial construction")
	}
	recipe, err := binding.initialWave(run.reader, *state)
	if err != nil {
		return err
	}
	if len(recipe.Members) == 0 || recipe.Capacity < 0 || recipe.Mode == "" || recipe.BaseInputCount != len(step.Inputs) || state.AssignmentExecution.NextAssignmentNumber < 1 {
		return errors.New("initial wave lacks its captured roster or capacity")
	}
	if recipe.RequireCompleteRecordedRoster && len(position.Members) != 0 && len(position.Members) != len(recipe.Members) {
		return errors.New("initial wave has incomplete captured roster; new decisions refused")
	}
	if position.WaveRef.BlobRef != "" || len(position.Members) > len(recipe.Members) {
		return errors.New("initial wave contradicts its recorded preparation prefix")
	}
	firstNumber := state.AssignmentExecution.NextAssignmentNumber - len(position.Members)
	if firstNumber < 1 {
		return errors.New("initial wave lacks its original assignment-number boundary")
	}
	for index, member := range position.Members {
		if member.Row.Status != "authorized" || member.Row.DecisionRef == nil || len(member.Row.AttemptRefs) != 0 || len(member.Attempts) != 0 || member.Call != nil || member.Row.SelectedValueRef != nil || member.Row.OperatorResponseRef != nil || member.Row.SupersededBy != nil || member.Owner.TargetPolicySource == "recovery_pin" || member.Owner.PredecessorAssignmentRef != nil || member.Owner.StageRef != description.StageRef || member.Owner.StepRef != description.StepRef || member.Owner.RoleID != recipe.Members[index].Role || member.Owner.AssignmentRef != fmt.Sprintf("assignment-%06d", firstNumber+index) {
			return errors.New("initial wave prefix is not a contiguous unstarted captured roster")
		}
		decision, err := readJSON[AssignmentDecisionV1](run.reader, *member.Row.DecisionRef)
		if err != nil {
			return err
		}
		if decision.AssignmentRef != member.Row.AssignmentArtifactRef || decision.Source != "profile_policy" || decision.Action != "dispatch_profile_target" || decision.AnswerRef != nil || decision.PredecessorAssignmentRef != nil {
			return errors.New("initial wave prefix lost its original recorded decision")
		}
	}
	before := captureExecutionBeforeMutation(state.AssignmentExecution)
	wave := AssignmentWaveV1{WaveSchema: AssignmentWaveArtifactV1, WaveRef: fmt.Sprintf("%s-wave-%06d", description.StepRef, len(before.Waves)+1), AssignmentRefs: []store.ContentRef{}, Mode: recipe.Mode, PlannedStartOffsets: []plannedStartOffsetV1{}}
	calls := make([]waveCallV8, 0, len(recipe.Members))
	seenKeys := map[string]bool{}
	for i, member := range recipe.Members {
		if member.Role == "" || member.Key == "" || member.PrefixKey == "" || member.Build == nil || seenKeys[member.Key] {
			return errors.New("initial wave lacks distinct captured member coordinates")
		}
		seenKeys[member.Key] = true
		var existing *store.ContentRef
		if i < len(position.Members) {
			existing = position.Members[i].Row.DecisionRef
		}
		call, err := member.Build(firstNumber+i, existing)
		if err != nil {
			return err
		}
		if call.call.Role != member.Role || call.call.AssignmentRef.BlobRef == "" || call.call.DecisionRef.BlobRef == "" || call.call.AssignmentID == "" || call.requestRef.BlobRef == "" {
			return errors.New("initial typed request differs from its captured member")
		}
		if i < len(position.Members) && (call.call.AssignmentRef != position.Members[i].Row.AssignmentArtifactRef || call.call.DecisionRef != *position.Members[i].Row.DecisionRef) {
			return errors.New("initial construction replaced a recorded assignment or decision")
		}
		calls = append(calls, call)
		wave.AssignmentRefs = append(wave.AssignmentRefs, call.call.AssignmentRef)
		wave.PlannedStartOffsets = append(wave.PlannedStartOffsets, plannedStartOffsetV1{AssignmentRef: call.call.AssignmentRef, OffsetMS: 0})
	}
	waveRef, err := putJSON(run.reader, wave)
	if err != nil {
		return err
	}
	planned := make([]parallelCallInput, 0, len(calls))
	for i, work := range calls {
		call := work.call
		if i >= len(position.Members) {
			decision := call.DecisionRef
			state.AssignmentExecution.Assignments = append(state.AssignmentExecution.Assignments, AssignmentState{AssignmentRef: call.AssignmentID, AssignmentArtifactRef: call.AssignmentRef, Status: "authorized", DecisionRef: &decision, AttemptRefs: []store.ContentRef{}})
			state.AssignmentExecution.NextAssignmentNumber++
		}
		step.Inputs = append(step.Inputs, ArtifactRef{AssignmentArtifactV1, call.AssignmentRef}, ArtifactRef{AssignmentDecisionArtifactV1, call.DecisionRef}, ArtifactRef{request.ExecutorRequestSchemaV8, work.requestRef})
		planned = append(planned, parallelCallInput{TaskRef: call.TaskRef, AssignmentRef: call.AssignmentRef, PrefixKey: recipe.Members[i].PrefixKey})
	}
	state.AssignmentExecution.Waves = append(state.AssignmentExecution.Waves, AssignmentWaveState{WaveRef: wave.WaveRef, ArtifactRef: waveRef, Status: "authorized"})
	step.Inputs = append(step.Inputs, ArtifactRef{AssignmentWaveArtifactV1, waveRef})
	plan, err := buildParallelCallPlan(parallelPlanInput{StageRef: description.StageRef, CallFamilyRef: wave.WaveRef, Mode: wave.Mode, ConfiguredMaxParallelCalls: recipe.Capacity, AssignmentWaveRef: waveRef}, planned)
	if err != nil || plan == nil {
		return fmt.Errorf("initial wave plan: %w", err)
	}
	planRef, err := putJSON(run.reader, plan)
	if err != nil {
		return err
	}
	step.Inputs = append(step.Inputs, ArtifactRef{ParallelCallPlanArtifactV1, planRef})
	state.Run.Revision++
	at := run.service.now()()
	if err := publish(run.writer, *state, at, store.Event{Kind: "stage_started", StageRef: &description.StageRef, StepRef: &description.StepRef, Outcome: stringPtr("wave_plan"), Refs: []store.ContentRef{planRef, waveRef}, Facts: map[string]any{"revision": state.Run.Revision}}); err != nil {
		return err
	}
	if err := emitExecutionMutationRunLogV2(run.writer, run.reader, run.runDir, at, before, state.AssignmentExecution); err != nil {
		return err
	}
	if err := emitAddedStepInputsRunLogV2(run.writer, run.reader, run.runDir, at, description.StageRef, description.StepRef, recipe.BaseInputCount, step.Inputs[recipe.BaseInputCount:]); err != nil {
		return err
	}
	if display := attachedProgressData(run.ctx); display != nil && recipe.optionsProgress != nil {
		display.optionsWave, display.optionsPlan = waveRef, recipe.optionsProgress()
	}
	return nil
}

// Shared-owner presentation retains the Wave module's settlement checks. The
// Operator publishes the requested boundary first, then these existing rows.
func prepareSharedPresentationWaves(reader *store.Store, state State, description OperationDescription) (AssignmentExecutionState, error) {
	after := captureExecutionBeforeMutation(state.AssignmentExecution)
	step := stepByRef(&state, description.StepRef)
	if step == nil {
		return after, errors.New("shared presentation lacks its actual owner")
	}
	rows := map[store.ContentRef]AssignmentState{}
	for _, row := range state.AssignmentExecution.Assignments {
		rows[row.AssignmentArtifactRef] = row
	}
	for _, input := range step.Inputs {
		if input.ArtifactType != AssignmentWaveArtifactV1 {
			continue
		}
		index := -1
		for i, row := range after.Waves {
			if row.ArtifactRef == input.Content {
				if index != -1 {
					return after, errors.New("shared presentation has duplicate current Wave rows")
				}
				index = i
			}
		}
		if index < 0 {
			return after, errors.New("shared presentation Wave lacks its recorded row")
		}
		if after.Waves[index].Status == "complete" {
			continue
		}
		if after.Waves[index].Status != "authorized" {
			return after, errors.New("shared presentation Wave lacks its current disposition")
		}
		wave, err := readJSON[AssignmentWaveV1](reader, input.Content)
		if err != nil {
			return after, err
		}
		if wave.AssignmentRefs == nil {
			return after, errors.New("shared presentation Wave lacks its captured members")
		}
		for _, ref := range wave.AssignmentRefs {
			row, exists := rows[ref]
			if !exists || row.Status != "selected" && row.Status != "unresolved" && row.Status != "superseded" && row.Status != "stopped" {
				return after, errors.New("shared presentation retains unfinished admitted model work")
			}
			if len(row.AttemptRefs) == 0 && row.OperatorResponseRef == nil {
				return after, errors.New("shared presentation lacks its admitted terminal result source")
			}
			owner, err := readJSON[AssignmentV1](reader, ref)
			if err != nil {
				return after, err
			}
			if owner.StageRef != description.StageRef || owner.StepRef != description.StepRef || owner.AssignmentRef != row.AssignmentRef {
				return after, errors.New("shared presentation Wave member belongs to another owner")
			}
			if row.Status == "selected" && row.SelectedValueRef == nil {
				return after, errors.New("shared presentation selected member lacks its admitted value")
			}
		}
		after.Waves[index].Status = "complete"
	}
	return after, nil
}

func containsRef(refs []store.ContentRef, ref store.ContentRef) bool {
	for _, candidate := range refs {
		if candidate == ref {
			return true
		}
	}
	return false
}
