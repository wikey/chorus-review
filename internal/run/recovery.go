package run

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/wikey/chorus-review/internal/bundle"
	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/progress"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/review"
	"github.com/wikey/chorus-review/internal/store"
	"go.yaml.in/yaml/v3"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"syscall"
	"time"
)

type CueInput struct {
	RunPath, AnswerPath, StatePath string
}
type cueHeader struct {
	CueSchema      string    `yaml:"cue_schema"`
	InteractionRef string    `yaml:"interaction_ref"`
	Response       yaml.Node `yaml:"response"`
}

// Cue validates one complete answer against the current interaction before
// committing any managed state or authorized follow-up calls.
func (s Service) Cue(ctx context.Context, input CueInput) (SingResult, error) {
	if input.StatePath != "" {
		return SingResult{}, errors.New("cue state replacement is unsupported")
	}
	if input.AnswerPath == "" {
		return SingResult{}, errors.New("cue requires one typed answer file")
	}
	var result SingResult
	var err error
	data, e := os.ReadFile(input.AnswerPath)
	if e != nil {
		return SingResult{}, e
	}
	result, err = s.cueAnswer(ctx, input.RunPath, data)
	// The transitional native forward answer yields to Continue only after
	// releasing writer custody. Other native cue handlers already own their
	// existing immediate transitions; T004+ brings each new family here.
	if err == nil && result.continueAfterCue && result.Run != nil {
		result, err = s.Continue(ctx, *result.Run)
	}
	result.Command = "cue"
	if err != nil && result.FailureCode != nil {
		failureCode := "cue_failed"
		result.FailureCode = &failureCode
	}
	return result, err
}

var continuationBundleValidator = validateCapturedBundle

// Continue resumes solely from committed state and immutable refs, skipping every
// call whose owning transition is already complete.
func (s Service) Continue(ctx context.Context, runPath string) (SingResult, error) {
	return s.continueRun(ctx, runPath, false)
}

// ContinueNativeCLI permits directory recovery for fresh native prefixes whose
// original CLI context has no deadline. Direct callers use Continue because
// captured process records do not preserve a different caller's original bound.
func (s Service) ContinueNativeCLI(ctx context.Context, runPath string) (SingResult, error) {
	return s.continueRun(ctx, runPath, true)
}

func (s Service) continueRun(ctx context.Context, runPath string, nativeBuiltinSource bool) (result SingResult, err error) {
	var admittedRun string
	defer func() {
		if err != nil && admittedRun != "" {
			result = failedRunResult("sing", "sing_failed", admittedRun)
		}
	}()
	writer, reader, warnings, runDir, err := openRunCustody(runPath)
	if err != nil {
		return SingResult{}, err
	}
	defer writer.Close()
	admitted, err := ReadReducedRunLogV2(reader, runDir)
	if err != nil {
		return SingResult{}, err
	}
	if admitted.FirstUnreadable != nil {
		return SingResult{}, admitted.FirstUnreadable
	}
	state := stateFromReducedRunLogV2(admitted.State)
	if err = continuationBundleValidator(reader, state); err != nil {
		return SingResult{}, err
	}
	admittedRun = runDir
	producer, e := runLogProducerFor(writer, reader, runDir)
	if e != nil {
		return SingResult{}, e
	}
	if err = writer.SyncReopenedAuthority(); err != nil {
		return SingResult{}, err
	}
	if state.Run.Status == "terminal" || state.Run.Status == "failed" {
		view, err := projectNativeRecovery(producer.state)
		if err != nil {
			return SingResult{}, err
		}
		if view != nil {
			return resultForState("sing", reader, runDir, state, warnings, false, producer.state)
		}
	}
	reopened := waveRun{ctx: ctx, service: s, writer: writer, reader: reader, runDir: runDir, warnings: warnings, effects: ordinaryWaveEffects{}}
	if handled, result, err := s.resumeReopenedNativeQuestions(reopened, producer, state, admitted.State.CapturedGraphIdentity); handled {
		return result, err
	}
	if err = observeReopenedNativeScopes(ctx, writer, reader, runDir, s.now()()); err != nil {
		return SingResult{}, err
	}
	producer.observeAttemptResultCheckpoints(ctx, reader)
	if nativeBuiltinSource {
		producer.observeNativeBuiltinCleanup(ctx, reader)
	}
	// Public continuation refuses uncovered physical work before even logical
	// interruption/accepted-prefix repair. The raw opener remains a log repair
	// boundary; neither a repaired row nor non-entry data supplies coverage.
	if err = requireRestoredCleanup(writer, reader, runDir); err != nil {
		return s.resumeScopedRecoveryAfterOpen(reopened, state, admitted.State.CapturedGraphIdentity, err)
	}
	_, _, state, warnings, _, err = repairLockedRun(writer, reader, warnings, runDir)
	if err != nil {
		return SingResult{}, err
	}
	ctx, err = withRestoredCleanup(ctx, writer, reader, runDir)
	if err != nil {
		return SingResult{}, err
	}
	state, err = s.completeRecordedReviewResultTail(writer, reader, runDir, state)
	if err != nil {
		return SingResult{}, err
	}
	if state.Configuration.Resolution.ArtifactType == ConfigurationResolutionArtifactV8 && state.Run.Status != "failed" && state.Run.Status != "terminal" {
		resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
		if err != nil {
			return SingResult{}, err
		}
		return s.runBuiltinStageGraph(ctx, writer, reader, runDir, warnings, resolution, admitted.State.CapturedGraphIdentity, nil)
	}
	return resultForState("sing", reader, runDir, state, warnings, false)
}

func validateCapturedBundle(reader *store.Store, state State) error {
	if state.Run.Origin.ForkConstructionRef != nil {
		artifact := state.Run.Origin.ForkConstructionRef
		data, err := reader.ReadBlob(artifact.Content)
		if err != nil || ValidateForkConstructionArtifact(artifact.ArtifactType, data) != nil {
			return errors.New("invalid captured fork construction")
		}
		if artifact.ArtifactType == ForkConstructionArtifactV2 {
			var construction ForkConstructionV2
			if json.Unmarshal(data, &construction) != nil || ValidateForkConstructionAgainstState(construction, state) != nil {
				return errors.New("fork construction differs from captured state")
			}
		}
	}
	binding, err := readJSON[BundleBindingV1](reader, state.Configuration.BundleBinding.Content)
	if err != nil {
		return errors.New("bundle_custody_mismatch: invalid captured binding")
	}
	// Under the completion basis the review step stays running and the factual
	// completion reference marks the same post-handoff downstream route the
	// approval-era completed review step did.
	if review := reviewStep(&state); state.Configuration.Resolution.ArtifactType != ConfigurationResolutionArtifactV8 || review == nil || review.Status != "completed" && state.ReviewControl.CompletedReviewRef == nil || stepByRef(&state, "framing_input") == nil {
		if ValidateBundleBindingV1(binding) != nil {
			return errors.New("bundle_custody_mismatch: invalid captured binding")
		}
	}
	return validateBundleCustody(binding, "")
}
func validateBundleCustody(binding BundleBindingV1, adapterPath string) error {
	info, err := os.Lstat(binding.PhysicalRoot)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("bundle_relocated: original root unavailable")
	}
	native, ok := info.Sys().(*syscall.Stat_t)
	if !ok || uint64(native.Dev) != binding.RootIdentity.Device || native.Ino != binding.RootIdentity.Inode {
		return errors.New("bundle_relocated: original root identity changed")
	}
	session, err := bundle.OpenPinnedSession(binding.PhysicalRoot, binding.ManifestSHA256)
	if err != nil || session.ManifestSHA256 != binding.ManifestSHA256 || session.RootIdentity != binding.RootIdentity || session.SourceLayoutSHA256 != binding.SourceLayoutSHA256 || session.Manifest.Release != binding.Release || len(session.Manifest.Members) != len(binding.SelectedMembers) {
		return errors.New("bundle_custody_mismatch: manifest binding changed")
	}
	for i, member := range binding.SelectedMembers {
		if session.Manifest.Members[i] != member {
			return errors.New("bundle_custody_mismatch: member binding changed")
		}
	}
	paths := map[string]bool{}
	if adapterPath != "" {
		paths[adapterPath] = true
	}
	for path := range paths {
		member, ok := session.Member(path)
		if !ok || member.Kind != "adapter" {
			return errors.New("bundle_custody_mismatch: managed adapter missing")
		}
		if _, err = session.ReadMember(path); err != nil {
			return errors.New("bundle_custody_mismatch: managed adapter changed")
		}
	}
	return nil
}

func (s Service) cueAnswer(ctx context.Context, runPath string, answerBytes []byte) (result SingResult, err error) {
	var admittedRun string
	var supplied, omitted []string
	if display := AttachedProgress(ctx); display != nil {
		// Registered before the writer's Close, so stderr is outside the
		// admission owner and its custody. Repair paths never populate this.
		defer func() {
			if err != nil {
				return
			}
			for _, role := range supplied {
				display.Mark(progress.Milestone{Kind: progress.OperatorSupplied, Role: progressRoleLabel(role)})
			}
			for _, role := range omitted {
				display.Mark(progress.Milestone{Kind: progress.Omitted, Role: progressRoleLabel(role)})
			}
		}()
	}
	defer func() {
		if err != nil && admittedRun != "" {
			result = failedRunResult("cue", "cue_failed", admittedRun)
		}
	}()
	header, err := decodeStrict[cueHeader](answerBytes)
	if err != nil || header.CueSchema != "chorus-review.cue-response.v2" {
		return SingResult{}, errors.Join(errors.New("invalid cue envelope"), err)
	}
	writer, reader, warnings, runDir, err := openRunCustody(runPath)
	if err != nil {
		return SingResult{}, err
	}
	defer writer.Close()
	var identity struct {
		ResponseSchema string `yaml:"response_schema"`
	}
	if header.Response.Decode(&identity) == nil && identity.ResponseSchema == nativeOnwardResponseSchema {
		admittedRun = runDir
		return s.applyNativeOnwardCue(ctx, writer, reader, runDir, warnings, header, answerBytes)
	}
	prepared, err := s.prepareFreshOperatorCue(reader, runDir, header, answerBytes)
	if err != nil {
		return SingResult{}, err
	}
	var preparedRecovery *preparedFreshRecoveryCue
	if prepared == nil {
		preparedRecovery, err = s.prepareFreshRecoveryCue(reader, runDir, header, answerBytes, s.now()())
		if err != nil {
			var rejected *waveAnswerRejected
			if errors.As(err, &rejected) {
				admitted, readErr := ReadReducedRunLogV2(reader, runDir)
				if readErr != nil {
					return SingResult{}, readErr
				}
				if admitted.FirstUnreadable != nil {
					return SingResult{}, admitted.FirstUnreadable
				}
				if rejected.duplicate {
					if appendErr := recordDuplicateOperatorRefusal(writer, reader, runDir, admitted, header.InteractionRef, s.now()()); appendErr != nil {
						return SingResult{}, appendErr
					}
				}
				return resultForStageOutcome(reader, runDir, warnings, StageOutcome{State: stateFromReducedRunLogV2(admitted.State), FailureCode: "operator_response_rejected", FailureDiagnostic: rejected.diagnostic})
			}
			return SingResult{}, err
		}
	}
	if prepared == nil && preparedRecovery == nil {
		return SingResult{}, errors.New("cue has no current described operator or recovery owner")
	}
	admittedRun = runDir
	if err = writer.SyncReopenedAuthority(); err != nil {
		return SingResult{}, err
	}
	_, _, state, _, _, err := repairLockedRun(writer, reader, warnings, runDir)
	if err != nil {
		return SingResult{}, err
	}
	if preparedRecovery != nil {
		if _, err = withRestoredCleanup(ctx, writer, reader, runDir); err != nil {
			return SingResult{}, err
		}
		result, err := s.publishPreparedFreshRecoveryCue(writer, reader, runDir, warnings, *preparedRecovery)
		if err == nil {
			supplied = preparedRecovery.Prepared.progressSupplied
		}
		if err == nil && preparedRecovery.ResponseIdentity == scopedAssignmentRecoveryResponse && result.continueAfterCue && ctx.Err() != nil {
			// Admission is durable, but a cancelled cue must not enter any
			// native retry or cleanup observation. Continue can reopen it.
			result.Interrupted, result.continueAfterCue = true, false
		}
		return result, err
	}
	if prepared != nil {
		if _, err = withRestoredCleanup(ctx, writer, reader, runDir); err != nil {
			return SingResult{}, err
		}
		result, err := s.publishPreparedOperatorCue(writer, reader, runDir, warnings, state, *prepared)
		if err == nil {
			omitted = prepared.Answer.progressOmitted
		}
		return result, err
	}
	return SingResult{}, errors.New("cue has no current described operator or recovery owner")
}

func restoreReviewPlanCallsV8(reader *store.Store, state State, p catalog.PreparedConfigurationV3, plan ParallelCallPlanV1) ([]preparedCall, error) {
	return restoreReviewPlanCallsWithSelection(reader, state, plan, p.Profile.ReviewChorus.MaxParallelCalls, p.Roles, p.CapturedTargets, request.ExecutorRequestSchemaV8, request.DecodeExecutorRequestV8)
}

// The captured plan, request, assignment and target must all agree before a
// resumed call can run. Only the versioned decoder and typed role lens differ.
func restoreReviewPlanCallsWithSelection(reader *store.Store, state State, plan ParallelCallPlanV1, limit int, roles []catalog.PreparedRole, targets []catalog.ResolvedTarget, requestType string, decode func([]byte) (request.ExecutorRequestV3, error)) ([]preparedCall, error) {
	step := reviewStep(&state)
	if err := validateParallelPlanAuthorityWithLimit(reader, state, *step, limit, plan); err != nil {
		return nil, err
	}
	binding, err := readJSON[BundleBindingV1](reader, state.Configuration.BundleBinding.Content)
	if err != nil {
		return nil, err
	}
	entries := map[store.ContentRef]AssignmentState{}
	for _, entry := range state.AssignmentExecution.Assignments {
		entries[entry.AssignmentArtifactRef] = entry
	}
	type capturedRequest struct {
		env  request.ExecutorRequestV3
		data []byte
		ref  store.ContentRef
	}
	requests := map[store.ContentRef]capturedRequest{}
	for _, input := range step.Inputs {
		if input.ArtifactType != requestType {
			continue
		}
		data, err := reader.ReadBlob(input.Content)
		if err != nil {
			return nil, err
		}
		env, err := decode(data)
		if err != nil {
			return nil, err
		}
		if _, exists := requests[env.AssignmentRef]; exists {
			return nil, errors.New("duplicate captured Review request")
		}
		requests[env.AssignmentRef] = capturedRequest{env, data, input.Content}
	}
	out := []preparedCall{}
	groupNumber := 0
	wave, err := readJSON[AssignmentWaveV1](reader, plan.AssignmentWaveRef)
	if err != nil {
		return nil, err
	}
	for _, batch := range plan.Batches {
		counts := map[string]int{}
		groups := map[string]string{}
		leaders := map[string]string{}
		for _, planned := range batch.Calls {
			counts[planned.LeaderTaskRef]++
		}
		for _, planned := range batch.Calls {
			entry := entries[planned.AssignmentRef]
			assignment, err := readJSON[AssignmentV1](reader, planned.AssignmentRef)
			if err != nil {
				return nil, err
			}
			raw, ok := requests[planned.AssignmentRef]
			if !ok || entry.DecisionRef == nil || raw.env.AssignmentDecisionRef != *entry.DecisionRef {
				return nil, errors.New("captured Review request/decision is missing")
			}
			decision, err := readJSON[AssignmentDecisionV1](reader, *entry.DecisionRef)
			if err != nil {
				return nil, err
			}
			if raw.env.Target.TargetRef != decision.SelectedTargetRef {
				return nil, errors.New("captured Review target differs from decision")
			}
			role := -1
			for i, item := range roles {
				if item.Role.RoleID == assignment.RoleID {
					role = i
					break
				}
			}
			if role < 0 {
				return nil, errors.New("captured Review role is missing")
			}
			var target catalog.ResolvedTarget
			position, ok := -1, false
			for i, item := range targets {
				if item.TargetRef == decision.SelectedTargetRef {
					target, position, ok = item, i, true
					break
				}
			}
			if !ok || !reflect.DeepEqual(target, raw.env.Target) {
				return nil, errors.New("Review request target differs from captured registry")
			}
			if _, err = validateFixtureAttemptAuthority(reader, target, raw.env, binding); err != nil {
				return nil, err
			}
			if assignment.AutomaticTargetPosition != nil {
				position = *assignment.AutomaticTargetPosition
			}
			call := preparedCall{RoleIndex: role, TargetPosition: position, AttemptNumber: assignment.AttemptNumber, AssignmentID: assignment.AssignmentRef, RoutingSource: "profile_order", Role: roles[role].Role, Target: raw.env.Target, Envelope: raw.env, Canonical: raw.data, RequestRef: raw.ref, AssignmentRef: planned.AssignmentRef, AssignmentDecisionRef: *entry.DecisionRef, WaveRef: plan.AssignmentWaveRef, BundleBinding: binding}
			if plan.InteractionRef != nil {
				call.RecoveryInteractionRef = *plan.InteractionRef
				call.RoutingSource = "review_remap"
			}
			call.Call = DispatchCall{CallRef: fmt.Sprintf("call-%s-%04d", assignment.RoleID, assignment.AttemptNumber), Role: assignment.RoleID, TargetRef: decision.SelectedTargetRef}
			if counts[planned.LeaderTaskRef] > 1 {
				if planned.LeaderTaskRef == planned.TaskRef {
					groupNumber++
					groups[planned.TaskRef] = fmt.Sprintf("%s-group-%04d", wave.WaveRef, groupNumber)
					leaders[planned.TaskRef] = call.Call.CallRef
				}
				call.Call.GroupRef, call.Call.LeaderCallRef = groups[planned.LeaderTaskRef], leaders[planned.LeaderTaskRef]
			}
			out = append(out, call)
		}
	}
	return out, nil
}

// A planned Framing input with missing inputs may be repaired only from one
// closed Review approval and its exact review record and candidate roots.
func isTornReviewApprovalDownstreamV8(log ReducedRunLog, stepRef string, step ReducedLogStep) bool {
	if stepRef != "framing_input" || step.Stage != "framing" || step.Status != "pending" || step.ExpectedInputs != 2 || len(step.Inputs) >= 2 || len(step.Attempts) != 0 || len(step.Outputs) != 0 {
		return false
	}
	review := log.Steps["review"]
	if review.Stage != "review" || review.Status != "closed" || review.Outcome != "completed" || review.Result == nil || log.ReviewControl.CurrentCandidateRef == nil {
		return false
	}
	expected := []ArtifactRef{{ArtifactType: "chorus-review.review-record.v2", Content: *review.Result}, {ArtifactType: ReviewCandidateArtifactV1, Content: *log.ReviewControl.CurrentCandidateRef}}
	for i, input := range step.Inputs {
		if input != expected[i] {
			return false
		}
	}
	return true
}

// publishReviewAttempt is a controller-only commit of one closed attempt.
func publishReviewAttempt(writer *store.RunWriter, reader *store.Store, runDir string, state *State, roles []roleResult, result attemptResult, now func() time.Time) (attemptResult, error) {
	ref, err := putJSON(reader, result.Attempt)
	if err != nil {
		return result, err
	}
	result.Ref = ref
	roles[result.RoleIndex].Attempts = append(roles[result.RoleIndex].Attempts, result)
	if result.Attempt.Availability == "provider_content" && result.Attempt.ParseStatus == "parsed" {
		copy := result
		roles[result.RoleIndex].Selected, roles[result.RoleIndex].Operator = &copy, nil
	}
	step := reviewStep(state)
	step.Attempts = append(step.Attempts, ArtifactRef{ReviewAttemptArtifactV3, ref})
	step.Attempts = append(step.Attempts, result.Components...)
	if err := orderReviewAttempts(reader, *state, step); err != nil {
		return result, err
	}
	executionBefore := captureExecutionBeforeMutation(state.AssignmentExecution)
	for i := range state.AssignmentExecution.Assignments {
		entry := &state.AssignmentExecution.Assignments[i]
		if entry.AssignmentArtifactRef == result.Attempt.AssignmentRef {
			entry.AttemptRefs = append(entry.AttemptRefs, ref)
			entry.Status = "unresolved"
			if result.Attempt.ParseStatus == "parsed" {
				entry.Status, entry.SelectedValueRef, entry.SelectedTargetRef = "selected", result.Attempt.StructuredValueRef, result.Attempt.TargetRef
			}
		}
	}
	state.Run.Revision++
	refs := []store.ContentRef{ref}
	for _, part := range result.Components {
		refs = append(refs, part.Content)
	}
	if reviewAttemptPublicationFault != nil {
		if err := reviewAttemptPublicationFault(result.Attempt); err != nil {
			return result, err
		}
	}
	at := now()
	err = publish(writer, *state, at, store.Event{Kind: "attempt_finished", StageRef: &step.StageRef, StepRef: &step.StepRef, SubjectRef: &result.Attempt.AttemptRef, Outcome: &result.Attempt.Availability, Refs: refs, Facts: map[string]any{"revision": state.Run.Revision, "role": result.Attempt.Role, "recovery_interaction_ref": result.Attempt.RecoveryInteractionRef}})
	if err == nil {
		assignmentIndex, rankErr := assignmentIndexAtAttempt(state.AssignmentExecution.Assignments, result.Attempt.AssignmentRef)
		if rankErr != nil {
			return result, rankErr
		}
		err = emitReviewAttemptFinishedRunLogV2(writer, reader, runDir, at, result, assignmentIndex)
		if err == nil {
			err = emitExecutionMutationRunLogV2(writer, reader, runDir, at, executionBefore, state.AssignmentExecution)
		}
	}
	return result, err
}

// orderReviewAttempts preserves captured association order in every intermediate
// publication; auxiliary observations continue to retain event chronology.
func orderReviewAttempts(reader *store.Store, state State, step *StepState) error {
	ranks := map[store.ContentRef]int{}
	for i, entry := range state.AssignmentExecution.Assignments {
		ranks[entry.AssignmentArtifactRef] = i
	}
	parents, positions := []ArtifactRef{}, []int{}
	parentRanks := map[store.ContentRef]int{}
	for i, item := range step.Attempts {
		if item.ArtifactType != ReviewAttemptArtifactV3 {
			continue
		}
		attempt, err := readJSON[reviewAttemptWire](reader, item.Content)
		if err != nil {
			return err
		}
		rank, ok := ranks[attempt.AssignmentRef]
		if !ok {
			return errors.New("Review attempt lacks captured assignment position")
		}
		parents, positions = append(parents, item), append(positions, i)
		parentRanks[item.Content] = rank
	}
	sort.SliceStable(parents, func(i, j int) bool { return parentRanks[parents[i].Content] < parentRanks[parents[j].Content] })
	for i, position := range positions {
		step.Attempts[position] = parents[i]
	}
	return nil
}

const maxOperatorResponseBytes = 4_194_304

// readOperatorResponse bounds the candidate and verifies that the opened
// descriptor still identifies the regular file inspected before opening it.
func readOperatorResponse(path string) ([]byte, error) {
	if !filepath.IsAbs(path) {
		return nil, errors.New("response path is not absolute")
	}
	before, err := os.Stat(path)
	if err != nil {
		return nil, errors.New("response file is unavailable")
	}
	if !before.Mode().IsRegular() {
		return nil, errors.New("response path is not a regular file")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, errors.New("response file cannot be opened")
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(before, opened) {
		return nil, errors.New("response file changed during open")
	}
	data, err := io.ReadAll(io.LimitReader(file, maxOperatorResponseBytes+1))
	if err != nil {
		return nil, errors.New("response file cannot be read")
	}
	if len(data) > maxOperatorResponseBytes {
		return nil, errors.New("response exceeds 4194304 bytes")
	}
	return data, nil
}

// restorePreparedV8 reads the selected v3 configuration from admitted run-local
// content. It never constructs a predecessor Profile or reopens a live source.
func restorePreparedV8(reader *store.Store, state State, step StepState) (catalog.PreparedConfigurationV3, []catalog.MaterializedSource, error) {
	var p catalog.PreparedConfigurationV3
	data, err := reader.ReadBlob(state.Configuration.Resolution.Content)
	if err != nil {
		return p, nil, err
	}
	resolution, err := DecodeConfigurationResolutionV8(data)
	if err != nil || resolution.BundleBindingRef != state.Configuration.BundleBinding.Content {
		return p, nil, errors.New("invalid captured v8 configuration resolution")
	}
	p.Profile, err = readCapturedV8ProfilePolicy(reader, resolution.EffectiveProfile)
	if err != nil {
		return p, nil, err
	}
	p.Focus, err = readJSON[catalog.FocusV2](reader, resolution.EffectiveFocus.ResolvedFocusRef)
	if err != nil || p.Focus.FocusID != resolution.EffectiveFocus.FocusID {
		return p, nil, errors.New("captured v2 focus differs from resolution")
	}
	p.SemanticSourceClass, p.TargetCatalogSource, p.FixtureExecutionBinding = resolution.SemanticSourceClass, resolution.TargetCatalogSource, resolution.FixtureExecutionBinding
	p.TargetCatalogRef, p.ReviewBundleRef = resolution.SelectedTargetCatalogRef, resolution.ReviewBundleRef
	byTarget := map[string]catalog.ResolvedTarget{}
	for _, item := range resolution.CapturedTargetRegistry {
		target, e := readJSON[catalog.ResolvedTarget](reader, item.ResolvedTargetRef)
		if e != nil || target.TargetRef != item.TargetRef || target.WiringKind != item.WiringKind {
			return p, nil, errors.New("captured v8 target differs from registry")
		}
		p.CapturedTargets = append(p.CapturedTargets, target)
		byTarget[target.TargetRef] = target
	}
	p.Roles = make([]catalog.PreparedRole, 0, len(resolution.ResolvedRoles))
	for _, item := range resolution.ResolvedRoles {
		lens, e := reader.ReadBlob(item.RoleInstructionRef)
		if e != nil {
			return p, nil, e
		}
		review, e := reader.ReadBlob(item.ReviewInstructionRef)
		if e != nil {
			return p, nil, e
		}
		role := catalog.Role{RoleID: item.RoleID, Instruction: string(lens), OrderedTargetAliases: append([]string{}, item.OrderedTargetAliases...)}
		if !bytes.Equal(lens, review) {
			role.ReviewInstruction = string(review)
		}
		selected := catalog.PreparedRole{Role: role, Targets: []catalog.ResolvedTarget{}}
		for _, ref := range item.OrderedTargetRefs {
			target, ok := byTarget[ref]
			if !ok {
				return p, nil, errors.New("captured v8 role target is absent")
			}
			selected.Targets = append(selected.Targets, target)
		}
		p.Roles = append(p.Roles, selected)
	}
	p.Prompts = make([]catalog.CompiledPromptV3, 0, len(resolution.PromptBindings))
	for _, prompt := range resolution.PromptBindings {
		prompt.Bytes, err = reader.ReadBlob(prompt.Content)
		if err != nil {
			return p, nil, err
		}
		p.Prompts = append(p.Prompts, prompt)
	}
	for _, origin := range resolution.Origins {
		value, e := reader.ReadBlob(origin.ContentRef)
		if e != nil {
			return p, nil, e
		}
		if origin.InputKind == catalog.ConfigurationInputProfileCatalog {
			if err := validateCapturedProfileCatalogIdentityV4(value); err != nil {
				return p, nil, err
			}
		}
		p.CapturedInputs = append(p.CapturedInputs, catalog.CapturedConfigurationInput{Origin: origin, Bytes: value})
		if origin.InputKind == catalog.ConfigurationInputReviewBundle {
			p.ReviewBundle, e = catalog.DecodeReviewBundleV1(value)
			if e != nil {
				return p, nil, e
			}
		}
	}
	p.Contracts.Review, err = reader.ReadBlob(resolution.ReviewConstructionBinding.CanonicalReviewSchemaRef)
	if err != nil {
		return p, nil, err
	}
	sources := make([]catalog.MaterializedSource, 0, len(state.SourcePackage.SourceRecords))
	for _, record := range state.SourcePackage.SourceRecords {
		item := catalog.MaterializedSource{SourceRef: record.SourceRef, RequestAlias: record.RequestAlias, ArtifactRole: record.ArtifactRole, SelectionKind: record.Selection.Kind, ConfiguredPath: record.Selection.ConfiguredPath, PresentedBlobRef: record.Selection.PresentedBlobRef, ReadPath: record.ComputedReadPath}
		if record.Materialization.Content != nil {
			item.Content, err = reader.ReadBlob(*record.Materialization.Content)
			if err != nil {
				return p, nil, err
			}
		}
		sources = append(sources, item)
	}
	return p, sources, nil
}

// Older builds recorded parsed-empty attempts as unresolved. Reconstruct their
// recorded selection rather than silently consuming a pending operator choice.
// Nonempty attempts retain the predecessor reconstruction behavior.
func reviewAttemptWasSelected(attempt reviewAttemptWire, assignments []AssignmentState) bool {
	if attempt.ParseStatus != "parsed" {
		return false
	}
	if attempt.FindingCount > 0 {
		return true
	}
	for _, row := range assignments {
		if row.AssignmentArtifactRef == attempt.AssignmentRef {
			return row.Status == "selected" && row.SelectedValueRef != nil && attempt.StructuredValueRef != nil && *row.SelectedValueRef == *attempt.StructuredValueRef
		}
	}
	return false
}

func restoreRoleResultsV8(reader *store.Store, prepared catalog.PreparedConfigurationV3, step StepState, assignments []AssignmentState) ([]roleResult, error) {
	roles := make([]roleResult, len(prepared.Roles))
	for _, item := range step.Attempts {
		if item.ArtifactType != ReviewAttemptArtifactV3 {
			continue
		}
		wire, err := readJSON[reviewAttemptWire](reader, item.Content)
		if err != nil || wire.AttemptSchema != ReviewAttemptArtifactV3 {
			return nil, errors.New("invalid captured v8 Review attempt")
		}
		index := -1
		for i, role := range prepared.Roles {
			if role.Role.RoleID == wire.Role {
				index = i
				break
			}
		}
		if index < 0 {
			return nil, errors.New("v8 Review attempt role is outside roster")
		}
		result := attemptResult{RoleIndex: index, TargetPosition: wire.TargetPosition, Attempt: wire, Ref: item.Content, PreInferenceFailure: wire.PreInferenceFailure}
		if wire.StructuredValueRef != nil {
			value, e := readJSON[review.Response](reader, *wire.StructuredValueRef)
			if e != nil {
				return nil, e
			}
			result.Parsed = &value
		}
		roles[index].Attempts = append(roles[index].Attempts, result)
	}
	for i := range roles {
		for n := range roles[i].Attempts {
			attempt := roles[i].Attempts[n]
			if reviewAttemptWasSelected(attempt.Attempt, assignments) {
				copy := attempt
				roles[i].Selected = &copy
			}
		}
	}
	for _, item := range step.Outputs {
		if item.ArtifactType != "chorus-review.operator-stage-response.v1" {
			continue
		}
		selected, id, e := restoreReviewOperatorStageV8(reader, prepared, roles, item.Content)
		if e != nil {
			return nil, e
		}
		if selected == nil {
			continue
		}
		index := -1
		for i, role := range prepared.Roles {
			if role.Role.RoleID == id {
				index = i
				break
			}
		}
		if index < 0 {
			return nil, errors.New("captured v8 operator response role is outside roster")
		}
		roles[index].Selected, roles[index].Operator = nil, selected
	}
	for i := range roles {
		operator := roles[i].Operator
		if operator == nil {
			continue
		}
		var latest *attemptResult
		superseded := false
		for n := range roles[i].Attempts {
			attempt := roles[i].Attempts[n]
			if attempt.Attempt.RecoveryInteractionRef <= operator.InteractionRef {
				continue
			}
			superseded = true
			if reviewAttemptWasSelected(attempt.Attempt, assignments) {
				copy := attempt
				latest = &copy
			}
		}
		if superseded {
			roles[i].Operator, roles[i].Selected = nil, latest
		}
	}
	return roles, nil
}

func interactionContractRefs(reader *store.Store, state State, step StepState) (store.ContentRef, store.ContentRef, store.ContentRef, error) {
	var facts, response, display store.ContentRef
	for _, input := range step.Inputs {
		switch input.ArtifactType {
		case "chorus-review.review-control-facts-schema.v1":
			facts = input.Content
		case "chorus-review.review-control-response-schema.v1":
			response = input.Content
		}
	}
	var err error
	display, err = capturedPromptContentRef(reader, state, catalog.PromptKindReviewControlDisplay)
	if err != nil {
		return facts, response, display, err
	}
	if facts.BlobRef == "" || response.BlobRef == "" || display.BlobRef == "" {
		return facts, response, display, errors.New("interaction contracts are missing")
	}
	return facts, response, display, nil
}

func capturedPromptContentRef(reader *store.Store, state State, kind catalog.PromptKind) (store.ContentRef, error) {
	if state.Configuration.Resolution.ArtifactType == ConfigurationResolutionArtifactV8 {
		resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
		if err != nil {
			return store.ContentRef{}, err
		}
		for _, prompt := range resolution.PromptBindings {
			if prompt.PromptKind == kind {
				if prompt.Content.BlobRef == "" {
					return store.ContentRef{}, fmt.Errorf("captured v8 %s prompt reference is missing", kind)
				}
				return prompt.Content, nil
			}
		}
		return store.ContentRef{}, fmt.Errorf("captured v8 %s prompt is missing", kind)
	}
	resolution, err := readJSON[ConfigurationResolutionV6](reader, state.Configuration.Resolution.Content)
	if err != nil || ValidateConfigurationResolutionV6(resolution) != nil {
		return store.ContentRef{}, errors.New("captured interaction configuration is invalid")
	}
	for _, prompt := range resolution.PromptBindings {
		if prompt.PromptKind == kind {
			return prompt.Content, nil
		}
	}
	return store.ContentRef{}, fmt.Errorf("captured %s prompt is missing", kind)
}
func resultForState(command string, reader *store.Store, runDir string, state State, warnings []store.Warning, interrupted bool, admitted ...ReducedRunLog) (SingResult, error) {
	var pending *string
	if state.PendingInteraction != nil {
		path, err := reader.BlobPath(state.PendingInteraction.Brief)
		if err != nil {
			return SingResult{}, err
		}
		pending = &path
	}
	result := successfulResult(command, runDir, state.Run.Status, pending, interrupted, warnings)
	if len(admitted) != 0 {
		projection, err := projectNativeRecovery(admitted[0])
		if err != nil {
			return SingResult{}, err
		}
		result.NativeRecovery = projection
	}
	if !interrupted {
		result.AttachedBoundary = attachedBoundary(state, admitted)
	}
	return result, nil
}

// attachedBoundary uses only the result's existing admitted operands. A
// legacy or unavailable coordinate can justify a generic wait, not a guess.
func attachedBoundary(state State, admitted []ReducedRunLog) progress.Milestone {
	if state.Run.Status == "awaiting_input" && state.PendingInteraction != nil {
		m := progress.Milestone{Kind: progress.Waiting}
		if len(admitted) == 0 {
			return m
		}
		pending := state.PendingInteraction
		log := admitted[0]
		if log.RunID != state.Run.RunID || log.Status != state.Run.Status || log.PendingInteraction == nil || *log.PendingInteraction != *pending {
			return m
		}
		interaction := log.Interactions[pending.InteractionRef]
		if !interaction.Open || interaction.Requested == nil || interaction.Presented == nil || *interaction.Presented != pending.Brief {
			return m
		}
		switch {
		case interaction.Onward != nil:
			m.Decision = progress.OnwardOverlap
		case interaction.Recovery != nil:
			m.Decision = progress.AssignmentRecovery
		default:
			presentation, _ := interaction.Presentation.(string)
			if interaction.Requested.Step == "review" && presentation == "review-control" {
				m.Decision = progress.ReviewControl
				return m
			}
			if interaction.Requested.Step != presentation {
				return m
			}
			switch presentation {
			case "framing_input":
				m.Decision = progress.FramingInput
			case "framing_questions":
				m.Decision = progress.FramingQuestions
			case "framing_portfolio":
				m.Decision = progress.ProblemPortfolio
			case "options_input":
				m.Decision = progress.OptionsDecision
			case "option_choice":
				m.Decision = progress.OptionChoice
			case "implementation_report":
				m.Decision = progress.ImplementationReport
			}
		}
		return m
	}
	if state.Run.Status == "terminal" && state.Terminal != nil && len(admitted) != 0 {
		log := admitted[0]
		if log.RunID == state.Run.RunID && log.Status == state.Run.Status && log.Terminal != nil && *log.Terminal == *state.Terminal && log.TerminalDisposition == "completed" {
			for _, ref := range []string{"framing_portfolio", "options_input"} {
				if step := log.Steps[ref]; step.Status == "closed" && step.Outcome == "no_build" {
					return progress.Milestone{Kind: progress.NoBuild}
				}
			}
			return progress.Milestone{Kind: progress.RunComplete}
		}
	}
	return progress.Milestone{}
}

func openLockedRun(path string) (*store.RunWriter, *store.Store, State, []store.Warning, string, error) {
	writer, reader, warnings, runDir, err := openRunCustody(path)
	if err != nil {
		return nil, nil, State{}, warnings, runDir, err
	}
	return repairLockedRun(writer, reader, warnings, runDir)
}

func openRunCustody(path string) (*store.RunWriter, *store.Store, []store.Warning, string, error) {
	runDir, err := filepath.Abs(path)
	if err != nil {
		return nil, nil, nil, "", err
	}
	runDir = filepath.Clean(runDir)
	writer, err := store.OpenRunWriter(runDir)
	if err != nil {
		return nil, nil, nil, runDir, err
	}
	reader, warnings, err := store.OpenReader(runDir)
	if err != nil {
		_ = writer.Close()
		return nil, nil, warnings, runDir, err
	}
	if err := writer.ShareRunLayoutAdmission(reader); err != nil {
		_ = writer.Close()
		return nil, nil, warnings, runDir, err
	}
	if err := writer.BindReopenedAuthority(reader); err != nil {
		_ = writer.Close()
		return nil, nil, warnings, runDir, err
	}
	return writer, reader, warnings, runDir, nil
}

func repairLockedRun(writer *store.RunWriter, reader *store.Store, warnings []store.Warning, runDir string) (*store.RunWriter, *store.Store, State, []store.Warning, string, error) {
	var err error
	// Repair only an authentic captured root prefix before exposing executable
	// state. Neither this writer nor the reducer consults legacy state.yaml.
	if err := resumeIncompleteRootCaptureRunLogV2(writer, reader, runDir); err != nil {
		err = ClassifyMissingRunLogV2(reader, runDir, err)
		_ = writer.Close()
		return nil, nil, State{}, warnings, runDir, err
	}
	if err := writer.SyncReopenedAuthority(); err != nil {
		_ = writer.Close()
		return nil, nil, State{}, warnings, runDir, err
	}
	// An accepted answer can have missing prepared publications. Complete
	// those before choosing work. Existing publications and starts remain owned.
	if err = repairRecoveryCommitPrefix(writer, reader, runDir); err != nil {
		_ = writer.Close()
		return nil, nil, State{}, warnings, runDir, err
	}
	// Thin routing to each migrated owner; only its common accepted-effect
	// receiver may publish. No dispatch or successor is available to this opener.
	for _, description := range []OperationDescription{rawBallotOperationDescription(), counselOperationDescription(), semanticQuestionOperationDescription(), optionsGenerationOperationDescription(), optionsEvaluationOperationDescription()} {
		missing, effectErr := projectMissingRecoveryCommitEffects(reader, runDir, func(step string) bool { return step == description.StepRef })
		if effectErr == nil && len(missing) != 0 {
			_, effectErr = runStageEngine(waveRun{ctx: context.Background(), service: Service{}, writer: writer, reader: reader, runDir: runDir, warnings: warnings, effects: acceptedWaveEffectsOnly{next: ordinaryWaveEffects{}}}, description)
		}
		if effectErr != nil {
			_ = writer.Close()
			return nil, nil, State{}, warnings, runDir, effectErr
		}
	}
	if err = resumeUnstartedRecoveryDispatch(writer, reader, runDir); err != nil {
		_ = writer.Close()
		return nil, nil, State{}, warnings, runDir, err
	}
	admitted, err := ReadReducedRunLogV2(reader, runDir)
	if err == nil && admitted.FirstUnreadable != nil {
		err = admitted.FirstUnreadable
	}
	state := State{}
	if err == nil {
		state = stateFromReducedRunLogV2(admitted.State)
		err = validateState(state)
	}
	if err == nil {
		// Legacy runs and active Review retain their owned compatibility check.
		// Native downstream continuations use recorded plans and current starts.
		// Under the completion basis the review step stays running and the
		// factual completion (CompletedReviewRef) marks the same downstream
		// continuation the approval-era completed review step did.
		if review := reviewStep(&state); state.Configuration.Resolution.ArtifactType != ConfigurationResolutionArtifactV8 || review == nil || review.Status != "completed" && state.ReviewControl.CompletedReviewRef == nil {
			err = validateCapturedParallelism(reader, state, &admitted.State)
		}
	}
	if err == nil {
		err = completeSemanticQuestionAttemptCaptureV8(writer, reader, runDir, time.Now())
	}
	// Actual logged starts are closed as interruptions before continuation.
	if err == nil {
		err = RecordInterruptedRunLogV2(writer, reader, runDir, time.Now())
	}
	if err == nil {
		admitted, err = ReadReducedRunLogV2(reader, runDir)
		if err == nil && admitted.FirstUnreadable != nil {
			err = admitted.FirstUnreadable
		}
		if err == nil {
			state = stateFromReducedRunLogV2(admitted.State)
			err = validateState(state)
		}
	}
	if err != nil {
		_ = writer.Close()
	}
	return writer, reader, state, warnings, runDir, err
}

// ClassifyMissingRunLogV2 preserves the physical read fault. An unrelated
// state header cannot identify a missing run-generation declaration.
func ClassifyMissingRunLogV2(_ *store.Store, _ string, err error) error {
	return err
}

func decodeStrict[T any](data []byte) (T, error) {
	var value T
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(&value); err != nil {
		return value, err
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			return value, errors.New("multiple YAML documents")
		}
		return value, err
	}
	return value, nil
}
func readJSON[T any](storage *store.Store, ref store.ContentRef) (T, error) {
	var value T
	data, err := storage.ReadBlob(ref)
	if err == nil {
		err = json.Unmarshal(data, &value)
	}
	return value, err
}
func putJSON(storage *store.Store, value any) (store.ContentRef, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return store.ContentRef{}, err
	}
	return storage.PutBlob(data)
}
func (s Service) now() func() time.Time {
	if s.Now != nil {
		return s.Now
	}
	return time.Now
}
func reviewStep(state *State) *StepState {
	for i := range state.Steps {
		if state.Steps[i].StepRef == "review" {
			return &state.Steps[i]
		}
	}
	return nil
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
