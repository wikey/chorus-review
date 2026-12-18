package run

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/store"
)

const RunLocalLayoutGeneration = "chorus-review.layout.run-local.v3"

// runLogProducer is a writer-local projection of admitted entries, never a
// second durable source of truth. A new writer replays its prefix exactly once.
type runLogProducer struct {
	state                    ReducedRunLog
	restoredCleanup          []restoredCleanupObligation
	restoredPhysicalCoverage map[int]bool
	resultMu                 sync.Mutex
	resultBindings           map[string]attemptResultBinding
}

func cloneReducedLog(state ReducedRunLog) ReducedRunLog {
	copy := state
	copy.ConfigurationRefs = append([]store.ContentRef{}, state.ConfigurationRefs...)
	copy.SourcePackage.SourceRecords = append([]SourceRecord{}, state.SourcePackage.SourceRecords...)
	copy.AssignmentExecution.Assignments = append([]AssignmentState{}, state.AssignmentExecution.Assignments...)
	for index := range copy.AssignmentExecution.Assignments {
		copy.AssignmentExecution.Assignments[index].AttemptRefs = append([]store.ContentRef{}, state.AssignmentExecution.Assignments[index].AttemptRefs...)
	}
	copy.AssignmentExecution.Waves = append([]AssignmentWaveState{}, state.AssignmentExecution.Waves...)
	copy.SourceFragment = append([]byte{}, state.SourceFragment...)
	if state.PendingInteraction != nil {
		pending := *state.PendingInteraction
		copy.PendingInteraction = &pending
	}
	copy.StepOrder = append([]string{}, state.StepOrder...)
	copy.Calls = append([]ReducedLogCall{}, state.Calls...)
	copy.Steps = make(map[string]ReducedLogStep, len(state.Steps))
	for key, value := range state.Steps {
		value.Inputs = append([]ArtifactRef{}, value.Inputs...)
		value.Outputs = append([]ArtifactRef{}, value.Outputs...)
		value.Attempts = append([]ArtifactRef{}, value.Attempts...)
		copy.Steps[key] = value
	}
	copy.Attempts = make(map[string]ReducedLogAttempt, len(state.Attempts))
	for key, value := range state.Attempts {
		copy.Attempts[key] = value
	}
	copy.AssignmentWaves = make(map[store.ContentRef]store.ContentRef, len(state.AssignmentWaves))
	for key, value := range state.AssignmentWaves {
		copy.AssignmentWaves[key] = value
	}
	copy.AttemptRanks = make(map[store.ContentRef]int, len(state.AttemptRanks))
	for key, value := range state.AttemptRanks {
		copy.AttemptRanks[key] = value
	}
	copy.Waves = make(map[string]ReducedLogWave, len(state.Waves))
	for key, value := range state.Waves {
		copy.Waves[key] = value
	}
	copy.Interactions = make(map[string]ReducedLogInteraction, len(state.Interactions))
	for key, value := range state.Interactions {
		copy.Interactions[key] = value
	}
	copy.Artifacts = make(map[string][]ArtifactRef, len(state.Artifacts))
	for key, value := range state.Artifacts {
		copy.Artifacts[key] = append([]ArtifactRef{}, value...)
	}
	return copy
}

func (producer *runLogProducer) append(writer *store.RunWriter, entry store.RunLogEntryV2) error {
	if err := producer.checkAppendCleanup(entry); err != nil {
		return err
	}
	return producer.appendChecked(writer, entry)
}

func (producer *runLogProducer) checkAppendCleanup(entry store.RunLogEntryV2) error {
	_, closesWave := cleanupClosureWave(entry)
	if entry.Kind == "attempt_started" || entry.Kind == "wave_settled" || entry.Kind == "interaction_requested" || closesWave {
		presentation := entry.Facts["presentation"]
		if entry.Kind == "interaction_requested" && entry.StepRef != nil && entry.StageRef != nil && presentation == *entry.StepRef && nativeRecoveredOperatorCoordinate(*entry.StageRef, *entry.StepRef) != 0 {
			return producer.requireNativeNonLaunchBoundary(nil)
		}
		scopedPresentation := entry.Kind == "interaction_requested" && (presentation == nativeOnwardPresentation || presentation == "recovery" && entry.Facts["recovery_schema"] == scopedRecoveryInteractionSchema)
		return producer.restoredCleanupErrorFor(nil, scopedPresentation)
	}
	return nil
}

// Set only by serial fault-injection tests of Review publication.
var reviewProgressAppendTestFault func(store.RunLogEntryV2) error

func (producer *runLogProducer) appendChecked(writer *store.RunWriter, entry store.RunLogEntryV2) error {
	if reviewProgressAppendTestFault != nil {
		if err := reviewProgressAppendTestFault(entry); err != nil {
			return err
		}
	}
	var admitted ReducedRunLog
	_, err := writer.AppendRunLogV2(entry, nil, func(candidate store.RunLogEntryV2) error {
		admitted = cloneReducedLog(producer.state)
		return admitted.applyEntry(candidate)
	})
	if err != nil {
		return err
	}
	producer.resultMu.Lock()
	producer.state = admitted // advance only after the entry is durable
	if binding, ok := attemptResultBindingAtStart(entry); ok {
		if producer.resultBindings == nil {
			producer.resultBindings = map[string]attemptResultBinding{}
		}
		producer.resultBindings[binding.Attempt] = binding
	}
	producer.resultMu.Unlock()
	return nil
}

func isTornOptionsInputStartV8(log ReducedRunLog, stepRef string, step ReducedLogStep) bool {
	if stepRef != "options_input" || step.Stage != "options" || step.ExpectedInputs != 1 || len(step.Inputs) != 0 || len(step.Attempts) != 0 || len(step.Outputs) != 0 {
		return false
	}
	upstream := log.Steps["framing_portfolio"]
	if upstream.Status != "closed" || upstream.Outcome != "completed" {
		return false
	}
	for _, output := range upstream.Outputs {
		if output.ArtifactType == framingOutputV2 {
			return true
		}
	}
	return false
}

// A choice interrupted before its initial inputs can reopen after the source
// waves complete. Three roots use generation only, and four include evaluation.
func isTornOptionChoiceStartV8(log ReducedRunLog, stepRef string, step ReducedLogStep) bool {
	if stepRef != "option_choice" || step.Stage != "options" || step.ExpectedInputs < 3 || step.ExpectedInputs > 4 || len(step.Inputs) >= step.ExpectedInputs || len(step.Attempts) != 0 || len(step.Outputs) != 0 {
		return false
	}
	generation := log.Steps["options_generate"]
	if generation.Stage != "options" || generation.Status != "closed" || generation.Outcome != "completed" || generation.Result == nil {
		return false
	}
	if step.ExpectedInputs == 4 {
		evaluation := log.Steps["options_evaluate"]
		if evaluation.Stage != "options" || evaluation.Status != "closed" || evaluation.Outcome != "completed" || evaluation.Result == nil {
			return false
		}
	}
	return true
}

func runLogProducerFor(writer *store.RunWriter, reader *store.Store, runDir string) (*runLogProducer, error) {
	if session := writer.RunLogV2Session(); session != nil {
		producer, ok := session.(*runLogProducer)
		if !ok {
			return nil, fmt.Errorf("writer has an incompatible run log session")
		}
		return producer, nil
	}
	admitted, err := ReadReducedRunLogV2(reader, runDir)
	if err != nil {
		return nil, err
	}
	if admitted.FirstUnreadable != nil {
		return nil, admitted.FirstUnreadable
	}
	if admitted.State.SourceFragmentActive || len(admitted.State.SourcePackage.SourceRecords) != admitted.State.ExpectedSources {
		return nil, errors.New("incomplete root source capture at reopened v2 prefix")
	}
	for stepRef, step := range admitted.State.Steps {
		if len(step.Inputs) < step.ExpectedInputs {
			// Permit native torn starts only after their predecessors complete.
			// The owning transition repairs the input suffix before any new call.
			questions := admitted.State.Steps["framing_questions"]
			ballots := admitted.State.Steps["framing_ballots"]
			counsel := admitted.State.Steps["framing_counsel"]
			f1Inputs := stepRef == "framing_questions" && step.Stage == "framing" && step.ExpectedInputs >= 5 && ballots.Stage == "framing" && ballots.Status == "closed" && ballots.Outcome == "completed" && ballots.Result != nil && len(step.Attempts) == 0 && len(step.Outputs) == 0
			counselInputs := stepRef == "framing_counsel" && step.Stage == "framing" && step.ExpectedInputs >= 1 && step.ExpectedInputs <= 2 && questions.Stage == "framing" && questions.Status == "closed" && questions.Outcome == "completed" && questions.Result != nil && len(step.Attempts) == 0 && len(step.Outputs) == 0
			if !counselInputs {
				disabledInputs, err := isTornDisabledCounselStartV8(reader, admitted.State, stepRef, step)
				if err != nil {
					return nil, err
				}
				counselInputs = disabledInputs
			}
			portfolioInputs := stepRef == "framing_portfolio" && step.Stage == "framing" && step.ExpectedInputs >= 4 && counsel.Stage == "framing" && counsel.Status == "closed" && counsel.Outcome == "completed" && counsel.Result != nil && len(step.Attempts) == 0 && len(step.Outputs) == 0
			reportInput, err := missingImplementationReportInputV8(admitted.State, stepRef, step)
			if err != nil {
				return nil, err
			}
			if !f1Inputs && !counselInputs && !portfolioInputs && !isTornOptionsInputStartV8(admitted.State, stepRef, step) && !isTornOptionsCallStartV8(admitted.State, stepRef, step) && !isTornOptionChoiceStartV8(admitted.State, stepRef, step) && reportInput.Content.BlobRef == "" && !isTornReviewApprovalDownstreamV8(admitted.State, stepRef, step) {
				return nil, fmt.Errorf("incomplete initial inputs for step %s at reopened v2 prefix", step.Stage)
			}
		}
	}
	producer := &runLogProducer{state: admitted.State, restoredCleanup: restoredCleanupAtAdmission(admitted.Entries)}
	if err := writer.BindRunLogV2Session(producer, admitted.State.LastSequence+1); err != nil {
		return nil, err
	}
	return producer, nil
}

// appendAdmittedRunLogV2 admits only the new entry against the one in-memory
// projection already bound to the run writer. It never reopens an old prefix.
func appendAdmittedRunLogV2(writer *store.RunWriter, reader *store.Store, runDir string, at time.Time, kind string, stage, step *string, refs []store.ContentRef, facts any) error {
	producer, err := runLogProducerFor(writer, reader, runDir)
	if err != nil {
		return err
	}
	encoded, err := json.Marshal(facts)
	if err != nil {
		return err
	}
	entry, err := store.NewRunLogEntryV2(producer.state.LastSequence+1, at, kind, step, stage, refs, encoded, "")
	if err != nil {
		return err
	}
	return producer.append(writer, entry)
}

// forEachStepInputBatch retains input order without serializing an accepted
// 64-role/64-source root into one oversized stage entry.
func forEachStepInputBatch(inputs []ArtifactRef, first int, emit func(int, []ArtifactRef, []store.ContentRef) error) error {
	for offset := 0; offset < len(inputs); offset += 32 {
		end := offset + 32
		if end > len(inputs) {
			end = len(inputs)
		}
		batch := append([]ArtifactRef{}, inputs[offset:end]...)
		refs := make([]store.ContentRef, 0, len(batch))
		for _, input := range batch {
			refs = append(refs, input.Content)
		}
		if err := emit(first+offset, batch, refs); err != nil {
			return err
		}
	}
	return nil
}

// emitAddedStepOutputsRunLogV2 admits only the typed artifacts appended by
// this publication, preserving its original per-step output order.
func emitAddedStepOutputsRunLogV2(writer *store.RunWriter, reader *store.Store, runDir string, at time.Time, stage, step string, first int, added []ArtifactRef) error {
	producer, err := runLogProducerFor(writer, reader, runDir)
	if err != nil {
		return err
	}
	prior, exists := producer.state.Steps[step]
	if !exists || prior.Stage != stage || prior.Status == "omitted" || len(prior.Outputs) != first {
		return fmt.Errorf("step %s cannot admit outputs beginning at %d", step, first)
	}
	for index, output := range added {
		if err := appendAdmittedRunLogV2(writer, reader, runDir, at, "artifact_published", &stage, &step, []store.ContentRef{output.Content}, map[string]any{"step": step, "output_index": first + index, "artifact_type": output.ArtifactType}); err != nil {
			return err
		}
	}
	return nil
}

// emitAddedStepInputsRunLogV2 admits exactly the artifacts just appended by
// the producing transition. A newly created stage records them on its later
// stage-start entry instead; no comparison with stored state decides the delta.
func emitAddedStepInputsRunLogV2(writer *store.RunWriter, reader *store.Store, runDir string, at time.Time, stage, step string, first int, added []ArtifactRef) error {
	producer, err := runLogProducerFor(writer, reader, runDir)
	if err != nil {
		return err
	}
	prior, exists := producer.state.Steps[step]
	if !exists {
		return nil // this stage's first stage_started carries its initial inputs
	}
	// The atomic recovery acceptance owns its cue-response input. The
	// subsequent state publication can emit the *remaining* new inputs, but
	// never write this recorded answer a second time.
	if first+1 == len(prior.Inputs) && len(added) > 0 && added[0] == prior.Inputs[first] && added[0].ArtifactType == "chorus-review.cue-response.v2" {
		first++
		added = added[1:]
	}
	closedF1 := producer.state.Steps["framing_questions"]
	f1HandoffRepair := step == "framing_counsel" && stage == "framing" && prior.ExpectedInputs >= 1 && prior.ExpectedInputs <= 2 && len(prior.Inputs) < prior.ExpectedInputs && closedF1.Stage == "framing" && closedF1.Status == "closed" && closedF1.Outcome == "completed" && closedF1.Result != nil && first+len(added) == prior.ExpectedInputs
	ballots := producer.state.Steps["framing_ballots"]
	disabledHandoffRepair := false
	if stage == "framing" && step == "framing_counsel" && first == 0 && len(added) == 1 && added[0].ArtifactType == rawBallotWaveV2Type && ballots.Result != nil && added[0].Content == *ballots.Result {
		disabledHandoffRepair, err = isTornDisabledCounselStartV8(reader, producer.state, step, prior)
		if err != nil {
			return err
		}
	}
	f1StartRepair := step == "framing_questions" && stage == "framing" && prior.ExpectedInputs >= 5 && len(prior.Inputs) < prior.ExpectedInputs && ballots.Stage == "framing" && ballots.Status == "closed" && ballots.Outcome == "completed" && ballots.Result != nil && first+len(added) == prior.ExpectedInputs
	counsel := producer.state.Steps["framing_counsel"]
	portfolioStartRepair := step == "framing_portfolio" && stage == "framing" && prior.ExpectedInputs >= 4 && len(prior.Inputs) < prior.ExpectedInputs && counsel.Stage == "framing" && counsel.Status == "closed" && counsel.Outcome == "completed" && counsel.Result != nil && first+len(added) == prior.ExpectedInputs
	choiceStartRepair := step == "option_choice" && stage == "options" && isTornOptionChoiceStartV8(producer.state, step, prior) && first+len(added) == prior.ExpectedInputs
	reportInput, err := missingImplementationReportInputV8(producer.state, step, prior)
	if err != nil {
		return err
	}
	reportStartRepair := reportInput.Content.BlobRef != "" && first == 0 && len(added) == 1 && added[0] == reportInput
	if prior.Stage != stage || prior.Status != "pending" && prior.Status != "open" && prior.Status != "awaiting_input" || len(prior.Inputs) != first || len(prior.Inputs) < prior.ExpectedInputs && !disabledHandoffRepair && !f1HandoffRepair && !f1StartRepair && !portfolioStartRepair && !choiceStartRepair && !isTornOptionsCallStartV8(producer.state, step, prior) && !(isTornOptionsInputStartV8(producer.state, step, prior) && first == 0 && len(added) == 1 && added[0].ArtifactType == framingOutputV2) && !isTornReviewApprovalDownstreamV8(producer.state, step, prior) && !reportStartRepair {
		return fmt.Errorf("step %s cannot admit inputs beginning at %d", step, first)
	}
	return forEachStepInputBatch(added, first, func(index int, batch []ArtifactRef, refs []store.ContentRef) error {
		return appendAdmittedRunLogV2(writer, reader, runDir, at, "step_inputs_recorded", &stage, &step, refs, map[string]any{"step": step, "first_index": index, "inputs": batch})
	})
}

func emitPlannedStepRunLogV2(writer *store.RunWriter, reader *store.Store, runDir string, at time.Time, planned StepState) error {
	if planned.Status != "pending" {
		return fmt.Errorf("step %s is not pending at planning", planned.StepRef)
	}
	stage, step := planned.StageRef, planned.StepRef
	if err := appendAdmittedRunLogV2(writer, reader, runDir, at, "step_planned", &stage, &step, []store.ContentRef{}, map[string]any{"stage": stage, "step": step, "planned_input_count": len(planned.Inputs)}); err != nil {
		return err
	}
	return forEachStepInputBatch(planned.Inputs, 0, func(first int, batch []ArtifactRef, refs []store.ContentRef) error {
		return appendAdmittedRunLogV2(writer, reader, runDir, at, "step_inputs_recorded", &stage, &step, refs, map[string]any{"step": step, "first_index": first, "inputs": batch})
	})
}

func ensureStageStartedRunLogV2(writer *store.RunWriter, reader *store.Store, runDir string, at time.Time, stage, step string, inputs ...ArtifactRef) error {
	producer, err := runLogProducerFor(writer, reader, runDir)
	if err != nil {
		return err
	}
	if prior, exists := producer.state.Steps[step]; exists {
		if prior.Stage != stage || len(prior.Inputs) < prior.ExpectedInputs {
			return fmt.Errorf("stage %s step %s has conflicting or incomplete planned inputs", stage, step)
		}
		if prior.Status == "open" || prior.Status == "awaiting_input" {
			return nil
		}
		if prior.Status != "pending" || len(inputs) != len(prior.Inputs) {
			return fmt.Errorf("stage %s step %s was previously %s or has unrecorded inputs", stage, step, prior.Status)
		}
		return appendAdmittedRunLogV2(writer, reader, runDir, at, "stage_started", &stage, &step, []store.ContentRef{}, map[string]any{"stage": stage, "step": step, "initial_input_count": len(inputs)})
	}
	ordered := append([]ArtifactRef{}, inputs...)
	if err := appendAdmittedRunLogV2(writer, reader, runDir, at, "stage_started", &stage, &step, []store.ContentRef{}, map[string]any{"stage": stage, "step": step, "initial_input_count": len(ordered)}); err != nil {
		return err
	}
	return forEachStepInputBatch(ordered, 0, func(first int, batch []ArtifactRef, refs []store.ContentRef) error {
		return appendAdmittedRunLogV2(writer, reader, runDir, at, "step_inputs_recorded", &stage, &step, refs, map[string]any{"step": step, "first_index": first, "inputs": batch})
	})
}

// emitAnsweredInteractionRunLogV2 uses the request's revision rather than the
// run's later state-file revision. The action is captured in the entry facts.
func emitAnsweredInteractionRunLogV2(writer *store.RunWriter, reader *store.Store, runDir string, at time.Time, stage, step, interactionID, action string, answer store.ContentRef, supplies ...AcceptedRecoverySupply) error {
	producer, err := runLogProducerFor(writer, reader, runDir)
	if err != nil {
		return err
	}
	interaction, exists := producer.state.Interactions[interactionID]
	if !exists {
		return fmt.Errorf("v2 interaction %s is absent", interactionID)
	}
	if !interaction.Open {
		// Resuming an already accepted whole answer may have to complete its
		// missing execution effects. Its *identical* acceptance is not
		// appended a second time.
		if interaction.Recovery != nil && interaction.Answer != nil && *interaction.Answer == answer && len(interaction.Actions) == 1 && interaction.Actions[0] == action {
			return nil
		}
		return fmt.Errorf("v2 interaction %s is closed by a different answer", interactionID)
	}
	facts := map[string]any{"interaction_id": interactionID, "revision": interaction.Revision, "actions": []string{action}}
	refs := []store.ContentRef{answer}
	if interaction.Recovery != nil {
		owningStep, ok := producer.state.Steps[step]
		if !ok || owningStep.Stage != stage {
			return fmt.Errorf("v2 recovery %s has no owning step", interactionID)
		}
		facts["answer_input_index"] = len(owningStep.Inputs)
		indexes := make([]int, 0, len(supplies))
		for _, supplied := range supplies {
			indexes = append(indexes, supplied.AssignmentIndex)
			refs = append(refs, supplied.AdmissionFactRef)
		}
		facts["supply_failure_indexes"] = indexes
	} else if len(supplies) != 0 {
		return errors.New("non-recovery answer carries supplied response facts")
	}
	return appendAdmittedRunLogV2(writer, reader, runDir, at, "interaction_answered", &stage, &step, refs, facts)
}

// emitSettledWaveRunLogV2 captures the separate quiescence commit without
// inventing an artifact or finishing its still-open stage.
func emitSettledWaveRunLogV2(writer *store.RunWriter, reader *store.Store, runDir string, at time.Time, stage, step, waveRef string) error {
	return appendAdmittedRunLogV2(writer, reader, runDir, at, "wave_settled", &stage, &step, []store.ContentRef{}, map[string]string{"step": step, "wave_ref": waveRef})
}

// attemptOutcomeV2 preserves the exact process/admission result in the
// required diagnostic when the closed v2 attempt category is coarser.
func attemptOutcomeV2(result attemptResult) (string, string, error) {
	if result.Err != nil {
		return "", "", fmt.Errorf("unpublished Review attempt has no terminal log outcome: %w", result.Err)
	}
	switch result.AdmissionOutcome {
	case "accepted":
		return "accepted", "", nil
	case "projection_invalid", "canonical_invalid", "semantic_invalid":
		return "schema_invalid", result.AdmissionOutcome, nil
	case "absent":
		// Use the process evidence for a call with no admitted content.
	default:
		return "", "", fmt.Errorf("unrecognized Review admission outcome %q", result.AdmissionOutcome)
	}
	switch result.RunOutcome {
	case inference.OutcomeLaunchRefused:
		return "refused", result.RunOutcome, nil
	case inference.OutcomeTimeLimitExceeded:
		return "timeout", result.RunOutcome, nil
	case inference.OutcomeWiringFailure:
		return "transport_failed", result.RunOutcome, nil
	case inference.OutcomeSchemaInvalid:
		return "schema_invalid", result.RunOutcome, nil
	case inference.OutcomeNoSubmission, inference.OutcomeDuplicate, inference.OutcomeIncompleteRecord, inference.OutcomeProcessFailure:
		return "process_failed", result.RunOutcome, nil
	default:
		return "", "", fmt.Errorf("unrecognized Review process outcome %q", result.RunOutcome)
	}
}

// emitStartedAttemptRunLogV2 gives a newly authorized dispatch its own log
// identity even when an unlaunched legacy call retries with the same artifact
// attempt_ref. No prior interruption or attempt evidence is overwritten.
func emitStartedAttemptRunLogV2(writer *store.RunWriter, reader *store.Store, runDir string, at time.Time, stage, step, base, target string, request, assignment, wave store.ContentRef) error {
	producer, err := runLogProducerFor(writer, reader, runDir)
	if err != nil {
		return err
	}
	id := base
	for n := 2; ; n++ {
		if _, exists := producer.state.Attempts[id]; !exists {
			break
		}
		id = fmt.Sprintf("%s:dispatch-%06d", base, n)
	}
	return appendAdmittedRunLogV2(writer, reader, runDir, at, "attempt_started", &stage, &step, []store.ContentRef{request, assignment, wave}, map[string]string{"step": step, "attempt_id": id, "target": target})
}

func runningAttemptLogID(writer *store.RunWriter, reader *store.Store, runDir, step, base string) (string, error) {
	producer, err := runLogProducerFor(writer, reader, runDir)
	if err != nil {
		return "", err
	}
	id := ""
	for candidate, attempt := range producer.state.Attempts {
		if attempt.Step == step && attempt.Status == "running" && (candidate == base || strings.HasPrefix(candidate, base+":dispatch-")) {
			if id != "" {
				return "", fmt.Errorf("multiple running log attempts for %s", base)
			}
			id = candidate
		}
	}
	if id == "" {
		return "", fmt.Errorf("no running log attempt for %s", base)
	}
	return id, nil
}

func assignmentIndexAtAttempt(assignments []AssignmentState, assignmentRef store.ContentRef) (int, error) {
	for index, assignment := range assignments {
		if assignment.AssignmentArtifactRef == assignmentRef {
			return index, nil
		}
	}
	return 0, errors.New("attempt has no captured assignment index")
}

func emitAttemptArtifactsRunLogV2(writer *store.RunWriter, reader *store.Store, runDir string, at time.Time, stage, step, attemptID string, assignmentIndex int, artifacts []ArtifactRef) error {
	if assignmentIndex < 0 || len(artifacts) < 1 || len(artifacts) > 32 {
		return errors.New("attempt artifact capture is not bounded")
	}
	refs := make([]store.ContentRef, 0, len(artifacts))
	for _, item := range artifacts {
		refs = append(refs, item.Content)
	}
	return appendAdmittedRunLogV2(writer, reader, runDir, at, "attempt_artifacts_recorded", &stage, &step, refs, map[string]any{"step": step, "attempt_id": attemptID, "assignment_index": assignmentIndex, "artifacts": artifacts})
}

func emitReviewProcessInterruptedRunLogV2(writer *store.RunWriter, reader *store.Store, runDir string, at time.Time, step, attemptID string, materialized ...bool) error {
	id, err := runningAttemptLogID(writer, reader, runDir, step, attemptID)
	if err != nil {
		return err
	}
	capture := "none"
	if len(materialized) > 1 {
		return errors.New("interruption has multiple artifact capture classifications")
	}
	if len(materialized) == 1 && materialized[0] {
		capture = "required"
	}
	return appendAdmittedRunLogV2(writer, reader, runDir, at, "process_interrupted", nil, &step, []store.ContentRef{}, map[string]string{"step": step, "attempt_id": id, "artifact_capture": capture})
}

func emitReviewAttemptFinishedRunLogV2(writer *store.RunWriter, reader *store.Store, runDir string, at time.Time, result attemptResult, assignmentIndex int) error {
	outcome, diagnostic, err := attemptOutcomeV2(result)
	if err != nil {
		return err
	}
	diagnostic = cleanupResultDiagnostic(diagnostic, result.Cleanup)
	step := "review"
	id, err := runningAttemptLogID(writer, reader, runDir, step, result.Attempt.AttemptRef)
	if err != nil {
		return err
	}
	refs := []store.ContentRef{}
	if result.Attempt.ProviderContentRef != nil {
		refs = append(refs, *result.Attempt.ProviderContentRef)
	}
	if err := appendAdmittedRunLogV2(writer, reader, runDir, at, "attempt_finished", &step, &step, refs, map[string]any{"step": step, "attempt_id": id, "outcome": outcome, "diagnostic": diagnostic, "artifact_capture": "required"}); err != nil {
		return err
	}
	artifacts := append([]ArtifactRef{{ReviewAttemptArtifactV3, result.Ref}}, result.Components...)
	return emitAttemptArtifactsRunLogV2(writer, reader, runDir, at, step, step, id, assignmentIndex, artifacts)
}

// captureExecutionBeforeMutation is only a local, pre-mutation value copy.
// The producer below compares that copy to this transition's newly published
// rows; it never reads state.yaml or compares it with a log-derived view.
func captureExecutionBeforeMutation(value AssignmentExecutionState) AssignmentExecutionState {
	copy := value
	copy.Assignments = append([]AssignmentState{}, value.Assignments...)
	for index := range copy.Assignments {
		copy.Assignments[index].AttemptRefs = append([]store.ContentRef{}, value.Assignments[index].AttemptRefs...)
	}
	copy.Waves = append([]AssignmentWaveState{}, value.Waves...)
	return copy
}

func emitExecutionMutationRunLogV2(writer *store.RunWriter, reader *store.Store, runDir string, at time.Time, before, after AssignmentExecutionState) error {
	if len(after.Assignments) < len(before.Assignments) || len(after.Waves) < len(before.Waves) || after.NextAssignmentNumber != len(after.Assignments)+1 {
		return errors.New("assignment mutation skips or removes an execution row")
	}
	for index, row := range after.Assignments {
		if index >= len(before.Assignments) || !reflect.DeepEqual(before.Assignments[index], row) {
			if err := emitAssignmentRowRunLogV2(writer, reader, runDir, at, index, row); err != nil {
				return err
			}
		}
	}
	for index, wave := range after.Waves {
		if index >= len(before.Waves) || !reflect.DeepEqual(before.Waves[index], wave) {
			if err := emitWaveRowRunLogV2(writer, reader, runDir, at, index, wave); err != nil {
				return err
			}
		}
	}
	return nil
}

func emitAssignmentRowRunLogV2(writer *store.RunWriter, reader *store.Store, runDir string, at time.Time, index int, row AssignmentState) error {
	if index < 0 || row.AssignmentArtifactRef.BlobRef == "" {
		return errors.New("assignment fact lacks a valid row index or artifact")
	}
	return appendAdmittedRunLogV2(writer, reader, runDir, at, "assignment_recorded", nil, nil, assignmentRowRefs(row), map[string]any{"assignment_index": index, "assignment": row})
}

func emitWaveRowRunLogV2(writer *store.RunWriter, reader *store.Store, runDir string, at time.Time, index int, wave AssignmentWaveState) error {
	if index < 0 || wave.ArtifactRef.BlobRef == "" {
		return errors.New("wave fact lacks a valid row index or artifact")
	}
	return appendAdmittedRunLogV2(writer, reader, runDir, at, "wave_recorded", nil, nil, []store.ContentRef{wave.ArtifactRef}, map[string]any{"wave_index": index, "wave": wave})
}

// emitCreatedRunLogV2 begins the additive run log after the legacy state/log
// publication. The caller holds the same RunWriter across earlier content
// publication and these entries. Further transition producers extend this log
// before S2 can be accepted as a complete dual-written run.
func emitCreatedRunLogV2(writer *store.RunWriter, state State, at time.Time, refs []store.ContentRef, calls []preparedCall, prepared catalog.Prepared) error {
	return emitCreatedRunLogWithRoles(writer, state, at, refs, calls, prepared.Roles)
}

func emitCreatedRunLogV3(writer *store.RunWriter, state State, at time.Time, refs []store.ContentRef, calls []preparedCall, roles []catalog.PreparedRole) error {
	return emitCreatedRunLogWithRoles(writer, state, at, refs, calls, roles)
}

func emitCreatedRunLogWithRoles(writer *store.RunWriter, state State, at time.Time, refs []store.ContentRef, calls []preparedCall, roles []catalog.PreparedRole) error {
	producer := &runLogProducer{state: newReducedRunLog()}
	if err := writer.BindRunLogV2Session(producer, 1); err != nil {
		return err
	}
	appendEntry := func(kind string, facts any, references []store.ContentRef, stepRef, stageRef *string) error {
		encoded, err := json.Marshal(facts)
		if err != nil {
			return err
		}
		layout := ""
		if producer.state.LastSequence == 0 {
			layout = RunLocalLayoutGeneration
		}
		entry, err := store.NewRunLogEntryV2(producer.state.LastSequence+1, at, kind, stepRef, stageRef, references, encoded, layout)
		if err != nil {
			return err
		}
		return producer.append(writer, entry)
	}
	capture, err := rootConstructionFromRoles(state, calls, roles)
	if err != nil {
		return err
	}
	return forEachRootFact(capture, refs, appendEntry)
}
