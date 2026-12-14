package run

import (
	"errors"
	"fmt"
	"slices"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/store"
)

type nativeQuestionsRepairScope struct {
	wave   store.ContentRef
	result store.ContentRef // selected structured value, empty for recovery
}

type nativeQuestionsRepair struct {
	nativeQuestionsRepairScope
	id, outcome, diagnostic string
	close                   bool
	index                   int
	response                *store.ContentRef
	artifacts               []ArtifactRef
}

// Read the complete retained occurrence before recording any observation,
// close or association. No result is reconstructed from an unrooted start.
func prepareReopenedNativeQuestions(run waveRun, log ReducedRunLog) (*nativeQuestionsRepair, error) {
	const stage, step = "framing", "framing_questions"
	id := log.PendingAttemptArtifact
	if id == "" {
		for candidate, a := range log.Attempts {
			if a.Step != step || a.Status != "running" || !nativeRetryEligible(a) {
				continue
			}
			index, err := assignmentIndexAtAttempt(log.AssignmentExecution.Assignments, a.Assignment)
			if err != nil {
				return nil, err
			}
			if len(log.AssignmentExecution.Assignments[index].AttemptRefs) == 0 {
				continue
			}
			if id != "" {
				return nil, errors.New("multiple rooted native Questions attempts lack a close")
			}
			id = candidate
		}
	}
	a := log.Attempts[id]
	if id == "" || a.Step != step || !nativeRetryEligible(a) {
		return nil, nil
	}
	closing := log.PendingAttemptArtifact == ""
	if !closing && a.Outcome != "schema_invalid" && a.Outcome != "interrupted" && a.Outcome != "accepted" {
		return nil, nil
	}
	if err := run.ctx.Err(); err != nil {
		return nil, err
	}
	owner := log.Steps[step]
	if log.Status != "running" || log.PendingInteraction != nil || owner.Stage != stage || owner.Status != "open" || !owner.Started || a.nativeProcess.BlobRef != "" {
		return nil, errors.New("native Questions association lacks its current frontier")
	}
	if closing && (a.ClosedSequence != 0 || a.Outcome != "" || a.Response != nil) || !closing && (a.Status != "complete" || a.ClosedSequence != log.LastSequence) {
		return nil, errors.New("native Questions association differs from its recorded close boundary")
	}
	binding, ok := nativeScopeBinding(log.RunID, a)
	if !ok || a.Request == nil || a.start.Attempt != id || a.start.Step != step || a.start.Target != a.Target || a.start.Request != *a.Request || a.start.Assignment != a.Assignment || a.start.Wave != a.Wave || a.start.Sequence >= log.LastSequence || log.AssignmentWaves[a.Assignment] != a.Wave {
		return nil, errors.New("native Questions association lacks its exact attempt, request and wave")
	}
	wave, err := readJSON[AssignmentWaveV1](run.reader, a.Wave)
	if err != nil {
		return nil, fmt.Errorf("read native Questions wave: %w", err)
	}
	boundWave := slices.ContainsFunc(log.AssignmentExecution.Waves, func(row AssignmentWaveState) bool {
		return row.ArtifactRef == a.Wave && row.WaveRef == wave.WaveRef && row.Status == "authorized"
	})
	if wave.WaveSchema != AssignmentWaveArtifactV1 || wave.WaveRef == "" || len(wave.AssignmentRefs) != 1 || wave.AssignmentRefs[0] != a.Assignment || !boundWave || !slices.Contains(owner.Inputs, ArtifactRef{AssignmentWaveArtifactV1, a.Wave}) {
		return nil, errors.New("native Questions association lacks its exact active singleton wave")
	}
	i, err := assignmentIndexAtAttempt(log.AssignmentExecution.Assignments, a.Assignment)
	if err != nil {
		return nil, err
	}
	row := log.AssignmentExecution.Assignments[i]
	if row.DecisionRef == nil || row.SupersededBy != nil || row.OperatorResponseRef != nil || len(row.AttemptRefs) != 1 {
		return nil, errors.New("native Questions association lacks its assignment root")
	}
	assignment, err := readJSON[AssignmentV1](run.reader, a.Assignment)
	if err != nil {
		return nil, fmt.Errorf("read native Questions assignment: %w", err)
	}
	ref := row.AttemptRefs[0]
	if _, exists := log.AttemptRanks[ref]; exists {
		return nil, errors.New("rooted native Questions attempt was already associated")
	}
	wire, err := readJSON[inferenceAttemptWire](run.reader, ref)
	if err != nil {
		return nil, fmt.Errorf("read rooted native Questions attempt: %w", err)
	}
	if assignment.AssignmentSchema != AssignmentArtifactV1 || assignment.AssignmentRef != row.AssignmentRef || assignment.StageRef != stage || assignment.StepRef != step || assignment.TaskRef != wire.TaskRef || assignment.RoleID != wire.Role {
		return nil, errors.New("rooted native Questions attempt differs from its assignment owner")
	}
	if wire.AttemptSchema != "chorus-review.inference-attempt.v2" || wire.AttemptRef != id || wire.StageRef != stage || wire.ExecutionSource != "fresh" || wire.TargetRef != a.Target || wire.RequestRef != *a.Request || wire.ResponseContractRef != assignment.CanonicalResponseContractRef || wire.AssignmentRef != a.Assignment || wire.AssignmentDecisionRef != *row.DecisionRef || wire.AssignmentWaveRef != a.Wave {
		return nil, errors.New("rooted native Questions attempt differs from the admitted coordinates")
	}
	if wire.ProcessObservationRef == nil || !closing && !sameQuestionsRef(wire.ProviderContentRef, a.Response) {
		return nil, errors.New("rooted native Questions result differs from the recorded close")
	}
	process, err := readJSON[inferenceProcessRecordV2](run.reader, *wire.ProcessObservationRef)
	if err != nil {
		return nil, fmt.Errorf("read rooted native Questions process: %w", err)
	}
	if process.Schema != InferenceProcessArtifactV2 || process.Nonce != binding.AttemptNonce {
		return nil, errors.New("rooted native Questions process differs from the admitted attempt")
	}
	parse, err := readJSON[struct {
		Interrupted *bool  `json:"interrupted"`
		Outcome     string `json:"outcome"`
	}](run.reader, wire.ParseFactRef)
	if err != nil {
		return nil, fmt.Errorf("read rooted native Questions parse fact: %w", err)
	}
	if parse.Interrupted == nil || !closing && *parse.Interrupted != (a.Outcome == "interrupted") {
		return nil, errors.New("rooted native Questions parse fact differs from the recorded close")
	}
	if closing && *parse.Interrupted {
		// Leave the existing rooted cancellation path in place.
		return nil, nil
	}
	outcome, diagnostic := "interrupted", ""
	if !*parse.Interrupted {
		if wire.AdmissionFactRef == nil {
			return nil, errors.New("rooted native Questions attempt lacks its admission fact")
		}
		admission, err := readJSON[ModelCallAdmissionV1](run.reader, *wire.AdmissionFactRef)
		if err != nil {
			return nil, fmt.Errorf("read rooted native Questions admission fact: %w", err)
		}
		if err := validateModelCallAdmission(admission); err != nil {
			return nil, err
		}
		if admission.AttemptID != id || admission.RequestRef != *a.Request || admission.ContextRef != catalog.ContextSemanticQuestions || admission.ContextRef != wire.ContextRef || admission.BindingRef != wire.BindingRef || admission.SemanticPolicyRef != wire.SemanticPolicyRef || admission.Authorship != "provider" || admission.Outcome != parse.Outcome || !sameQuestionsRef(admission.DesignatedContentRef, wire.ProviderContentRef) || !sameQuestionsRef(admission.StructuredValueRef, wire.StructuredValueRef) {
			return nil, errors.New("rooted native Questions admission differs from the captured result")
		}
		outcome, diagnostic, err = attemptOutcomeV2(attemptResult{AdmissionOutcome: admission.Outcome, RunOutcome: process.Evidence.Outcome})
		if err != nil {
			return nil, err
		}
	}
	if closing && outcome != "accepted" && outcome != "schema_invalid" {
		return nil, nil
	}
	if !closing && outcome != a.Outcome {
		return nil, errors.New("rooted native Questions admission differs from the recorded outcome")
	}
	var result store.ContentRef
	if outcome == "accepted" {
		if row.Status != "selected" || row.SelectedTargetRef != a.Target || row.SelectedValueRef == nil || !sameQuestionsRef(row.SelectedValueRef, wire.StructuredValueRef) || wire.ProviderContentRef == nil {
			return nil, errors.New("accepted native Questions repair differs from the admitted selection")
		}
		result = *row.SelectedValueRef
	} else if row.Status != "unresolved" || row.SelectedValueRef != nil {
		return nil, errors.New("failed native Questions repair differs from the unresolved row")
	}
	artifacts := semanticQuestionAttemptArtifacts(ref, wire)
	for _, item := range artifacts {
		if _, err := run.reader.ReadBlob(item.Content); err != nil {
			return nil, fmt.Errorf("verify rooted native Questions association bytes: %w", err)
		}
	}
	if wire.ProviderContentRef != nil {
		if _, err := run.reader.ReadBlob(*wire.ProviderContentRef); err != nil {
			return nil, fmt.Errorf("read rooted native Questions response: %w", err)
		}
	}
	return &nativeQuestionsRepair{nativeQuestionsRepairScope{a.Wave, result}, id, outcome, diagnostic, closing, i, wire.ProviderContentRef, artifacts}, nil
}

func (scope nativeQuestionsRepairScope) permits(wave wavePosition, action waveActionKind) bool {
	switch action {
	case waveSettle:
		if wave.Settlement != nil {
			return wave.Settlement.WaveRef == scope.wave
		}
		return wave.WaveRef == scope.wave
	case wavePresentRecovery:
		return scope.result.BlobRef == "" && wave.WaveRef == scope.wave
	case wavePublishResult:
		return scope.result.BlobRef != "" && wave.WaveRef == scope.wave
	case wavePublishReaderOutput, waveFinishOwner:
		return scope.result.BlobRef != "" && wave.PublishedResult == scope.result
	}
	return false
}

func (s Service) resumeReopenedNativeQuestions(run waveRun, p *runLogProducer, state State, graphIdentity string) (bool, SingResult, error) {
	if state.Configuration.Resolution.ArtifactType != ConfigurationResolutionArtifactV8 || p.restoredCleanupErrorFor(run.reader, true) != nil {
		return false, SingResult{}, nil
	}
	original := p.restoredCleanupError(run.reader)
	if !errors.Is(original, errCleanupCapacityUnestablished) {
		return false, SingResult{}, nil
	}
	repair, err := prepareReopenedNativeQuestions(run, p.state)
	if err != nil || repair == nil {
		return err != nil, SingResult{}, err
	}
	if _, _, err := nativeRetryRiskSnapshot(p.state); err != nil {
		return true, SingResult{}, err
	}
	resolution, err := readJSON[ConfigurationResolutionV8](run.reader, state.Configuration.Resolution.Content)
	if err != nil {
		return true, SingResult{}, err
	}
	graph, err := s.newStageGraph(resolution, graphIdentity)
	if err != nil {
		return true, SingResult{}, err
	}
	if err := repair.publish(run); err != nil {
		return true, SingResult{}, err
	}
	run.graph = &graph
	result, err := resumeScopedRecovery(run, original, repair.nativeQuestionsRepairScope)
	return true, result, err
}

func sameQuestionsRef(left, right *store.ContentRef) bool {
	return left == nil && right == nil || left != nil && right != nil && *left == *right
}

func (r nativeQuestionsRepair) publish(run waveRun) error {
	if err := run.ctx.Err(); err != nil {
		return err
	}
	if err := run.writer.SyncReopenedAuthority(); err != nil {
		return err
	}
	const stage, step = "framing", "framing_questions"
	at := run.service.now()()
	if r.close {
		refs := []store.ContentRef{}
		if r.response != nil {
			refs = append(refs, *r.response)
		}
		facts := map[string]string{"step": step, "attempt_id": r.id, "outcome": r.outcome, "diagnostic": r.diagnostic, "artifact_capture": "required"}
		if err := appendAdmittedRunLogV2(run.writer, run.reader, run.runDir, at, "attempt_finished", stringPtr(stage), stringPtr(step), refs, facts); err != nil {
			return err
		}
	}
	return emitAttemptArtifactsRunLogV2(run.writer, run.reader, run.runDir, at, stage, step, r.id, r.index, r.artifacts)
}
