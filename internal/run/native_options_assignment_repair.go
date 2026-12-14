package run

import (
	"errors"
	"fmt"
	"slices"

	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

func nativeOptionsRepairOperation(d OperationDescription) bool {
	binding, ok := d.Wave.(optionsRecordedBindingV8)
	expected, exists := sharedOptionsWaveDescriptionV8(d.StepRef)
	return ok && exists && binding.stepRef == expected.StepRef && d.Kind == StepKindWave && !d.SharedOwner && d.ID == expected.ID && d.StageRef == expected.StageRef
}

// Do not route a repair through the ordinary dispatch effect, even when a
// recorded grant exists. The only permitted effect here is a new offer.
func offerOptionsRepairOnward(run waveRun, p *runLogProducer, d OperationDescription, wave wavePosition, action waveAction) error {
	gate, err := newScopedRetryGate(p.state, d.StepRef, wave.WaveRef, wave.Plan)
	if err != nil {
		return err
	}
	if gate != nil || newNativeOnwardGate(p.state, d.StepRef, wave.WaveRef, wave.PlanRef) != nil {
		return errors.New("native Options assignment repair cannot consume a launch grant")
	}
	scope, err := nativeOnwardScopeForDispatch(run, p.state, d, wave, action)
	if err != nil {
		return err
	}
	if scope == nil {
		return errors.New("native Options assignment repair has no eligible onward offer")
	}
	if err := run.writer.SyncReopenedAuthority(); err != nil {
		return err
	}
	return awaitNativeOnwardOverlap(run, p, d, scope)
}

// Only an already associated, closed occurrence can finish its assignment
// publication here. The association does not prove cleanup or grant dispatch.
func repairNativeOptionsAssignment(run waveRun, log ReducedRunLog, d OperationDescription, wave wavePosition, ref store.ContentRef) error {
	const parentType = "chorus-review.inference-attempt.v2"
	fail := func(reason string) error { return fmt.Errorf("native Options assignment repair: %s", reason) }
	step := log.Steps[d.StepRef]
	if log.PendingAttemptArtifact != "" || log.PendingInteraction != nil || !step.Started || step.Status != "open" || step.Stage != d.StageRef || wave.Wave == nil || wave.Wave.WaveSchema != AssignmentWaveArtifactV1 || wave.WaveStatus != "authorized" || log.AssignmentWaves[ref] != wave.WaveRef || !slices.Contains(step.Inputs, ArtifactRef{AssignmentWaveArtifactV1, wave.WaveRef}) || !slices.Contains(wave.Wave.AssignmentRefs, ref) {
		return fail("assignment lacks the exact open owning wave")
	}
	index, err := assignmentIndexAtAttempt(log.AssignmentExecution.Assignments, ref)
	if err != nil {
		return err
	}
	row := log.AssignmentExecution.Assignments[index]
	if row.Status != "running" || row.DecisionRef == nil || len(row.AttemptRefs) != 0 || row.SelectedValueRef != nil || row.SelectedTargetRef != "" || row.SupersededBy != nil || row.OperatorResponseRef != nil {
		return fail("assignment is not the current unpublished row")
	}
	id := ""
	var attempt ReducedLogAttempt
	for candidate, a := range log.Attempts {
		if a.Assignment == ref {
			if id != "" {
				return fail("assignment has competing attempts")
			}
			id, attempt = candidate, a
		}
	}
	binding, bound := nativeScopeBinding(log.RunID, attempt)
	if !bound || attempt.Request == nil || attempt.Response == nil || attempt.start.Attempt != id || attempt.start.Step != d.StepRef || attempt.start.Target != attempt.Target || attempt.start.Assignment != ref || attempt.start.Request != *attempt.Request || attempt.start.Wave != wave.WaveRef || attempt.Step != d.StepRef || attempt.Wave != wave.WaveRef || attempt.Status != "complete" || attempt.ClosedSequence <= attempt.start.Sequence || attempt.nativeOptionsCapture == nil || attempt.Outcome != "accepted" && attempt.Outcome != "schema_invalid" {
		return fail("attempt lacks an exact native close and association")
	}
	if !slices.ContainsFunc(log.Calls, func(call ReducedLogCall) bool {
		return call.Step == d.StepRef && call.Wave == wave.WaveRef && call.Assignment == ref && call.Request == *attempt.Request && call.Target == attempt.Target
	}) {
		return fail("attempt lacks its recorded call authorization")
	}
	capture := *attempt.nativeOptionsCapture
	parent := capture[0]
	if rank, ok := log.AttemptRanks[parent.Content]; !ok || rank != index || parent.ArtifactType != parentType {
		return fail("attempt parent is not associated with the exact assignment index")
	}
	wire, err := readJSON[inferenceAttemptWire](run.reader, parent.Content)
	if err != nil {
		return err
	}
	owner, err := readJSON[AssignmentV1](run.reader, ref)
	if err != nil {
		return err
	}
	decision, err := readJSON[AssignmentDecisionV1](run.reader, *row.DecisionRef)
	if err != nil {
		return err
	}
	if owner.AssignmentSchema != AssignmentArtifactV1 || owner.AssignmentRef != row.AssignmentRef || owner.StageRef != d.StageRef || owner.StepRef != d.StepRef || validateAssignmentDecision(decision) != nil || decision.AssignmentRef != ref || decision.SelectedTargetRef != attempt.Target || decision.Action == "operator_supply_response" {
		return fail("assignment and decision differ from the admitted occurrence")
	}
	if wire.AttemptSchema != parentType || wire.AttemptRef != id || wire.StageRef != d.StageRef || wire.TaskRef != owner.TaskRef || wire.Role != owner.RoleID || wire.ExecutionSource != "fresh" || wire.TargetRef != attempt.Target || wire.RequestRef != *attempt.Request || wire.ResponseContractRef != owner.CanonicalResponseContractRef || wire.AssignmentRef != ref || wire.AssignmentDecisionRef != *row.DecisionRef || wire.AssignmentWaveRef != wave.WaveRef || !sameQuestionsRef(wire.ProviderContentRef, attempt.Response) || wire.ProcessObservationRef == nil || *wire.ProcessObservationRef != attempt.nativeProcess || wire.AdmissionFactRef == nil || wire.SemanticPolicyContentRef == nil {
		return fail("attempt parent differs from the admitted occurrence")
	}
	if !slices.Contains(capture, ArtifactRef{"chorus-review.stage-parse-fact.v1", wire.ParseFactRef}) || wire.StructuredValueRef != nil && !slices.Contains(capture, ArtifactRef{"chorus-review.stage-structured-value.v1", *wire.StructuredValueRef}) {
		return fail("attempt lacks its exact parse or structured artifact")
	}
	rawRequest, err := run.reader.ReadBlob(*attempt.Request)
	if err != nil {
		return err
	}
	envelope, err := request.DecodeCapturedExecutorRequestV8(rawRequest)
	if err != nil {
		return err
	}
	contract := envelope.ResponseContract.ModelCallBinding
	if envelope.AssignmentRef != ref || envelope.AssignmentDecisionRef != *row.DecisionRef || envelope.RoleID != owner.RoleID || envelope.Target.TargetRef != attempt.Target || envelope.CanonicalResponseContractRef != wire.ResponseContractRef || contract == nil || contract.ContextRef != wire.ContextRef || contract.BindingRef != wire.BindingRef || contract.SemanticPolicyRef != wire.SemanticPolicyRef {
		return fail("request differs from the captured attempt contract")
	}
	process, err := readJSON[inferenceProcessRecordV2](run.reader, *wire.ProcessObservationRef)
	if err != nil {
		return err
	}
	admission, err := readJSON[ModelCallAdmissionV1](run.reader, *wire.AdmissionFactRef)
	if err != nil {
		return fmt.Errorf("read native Options admission: %w", err)
	}
	parse, err := readJSON[struct {
		Parsed  *bool  `json:"parsed"`
		Outcome string `json:"outcome"`
	}](run.reader, wire.ParseFactRef)
	if err != nil {
		return err
	}
	outcome, _, err := attemptOutcomeV2(attemptResult{AdmissionOutcome: admission.Outcome, RunOutcome: process.Evidence.Outcome})
	if err != nil || outcome != attempt.Outcome || process.Schema != InferenceProcessArtifactV2 || process.Nonce != binding.AttemptNonce || validateModelCallAdmission(admission) != nil || admission.AttemptID != id || admission.RequestRef != *attempt.Request || admission.ContextRef != wire.ContextRef || admission.BindingRef != wire.BindingRef || admission.SemanticPolicyRef != wire.SemanticPolicyRef || admission.Authorship != "provider" || !sameQuestionsRef(admission.DesignatedContentRef, attempt.Response) || !sameQuestionsRef(admission.StructuredValueRef, wire.StructuredValueRef) || parse.Outcome != admission.Outcome || parse.Parsed == nil || *parse.Parsed != (admission.CanonicalStatus == "accepted") {
		return fail("process, admission and parse do not describe the same closed result")
	}
	for _, item := range capture[1:] {
		if _, err := run.reader.ReadBlob(item.Content); err != nil {
			return fmt.Errorf("read native Options capture %s: %w", item.ArtifactType, err)
		}
	}
	for _, operand := range []store.ContentRef{*attempt.Response, wire.ResponseContractRef, *wire.SemanticPolicyContentRef} {
		if _, err := run.reader.ReadBlob(operand); err != nil {
			return err
		}
	}
	row.Status = "unresolved"
	if outcome == "accepted" {
		row.Status, row.SelectedValueRef, row.SelectedTargetRef = "selected", wire.StructuredValueRef, wire.TargetRef
	}
	row.AttemptRefs = []store.ContentRef{parent.Content}
	if err := run.ctx.Err(); err != nil {
		return err
	}
	if err := run.writer.SyncReopenedAuthority(); err != nil {
		return err
	}
	return emitAssignmentRowRunLogV2(run.writer, run.reader, run.runDir, run.service.now()(), index, row)
}
