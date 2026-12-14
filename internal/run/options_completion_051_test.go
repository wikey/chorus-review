package run

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// Spec 051 T002/H: generation/evaluation wave completion is a pure projection
// of recorded selected results. The reduced-log fixtures below are synthetic
// admitted markers, not managed model journeys: they isolate the completion
// from first-boundary reproof (Review/profile/role reconstruction, candidate
// counts, peer/rubric equality, guarded request decode). The captured request
// schema/body markers are projected from the stored envelope bytes, never
// re-admitted here. Genuine native journey evidence remains owed later.

func Test051OptionsCompletionProjection(t *testing.T) {
	fixed := time.Unix(100, 0)
	svc := Service{Now: func() time.Time { return fixed }}
	optionsRequestWithParts := func(t *testing.T, reader *store.Store, parts []request.PartV2) store.ContentRef {
		t.Helper()
		// Deliberate synthetic admitted markers: the response contract carries
		// no model-call binding and a stale context would never pass the guarded
		// decoder. Completion must project the task suffix without re-admitting
		// the envelope's schema/body identity.
		envelope := request.ExecutorRequestV8{SchemaVersion: 8, RequestSchema: request.ExecutorRequestSchemaV8, RequestSuffixParts: parts}
		wire, err := json.Marshal(envelope)
		if err != nil {
			t.Fatal(err)
		}
		ref, err := reader.PutBlob(wire)
		if err != nil {
			t.Fatal(err)
		}
		return ref
	}
	optionsTaskRequestV8 := func(t *testing.T, reader *store.Store, taskRef string, task any) store.ContentRef {
		t.Helper()
		taskBytes, err := json.Marshal(task)
		if err != nil {
			t.Fatal(err)
		}
		return optionsRequestWithParts(t, reader, []request.PartV2{
			{Kind: request.PartKindRoleInstruction, PartRef: "options-role-instruction", Content: []byte("captured role instruction")},
			{Kind: request.PartKindSourceContent, PartRef: "options-task:" + taskRef, Content: append(taskBytes, '\n')},
			{Kind: request.PartKindResponseAuthority, PartRef: "response-authority", Content: []byte("submit-chorus-result-authority.v1")},
		})
	}
	type completionSlot struct {
		unit, role string
		orig       store.ContentRef
		ownerRef   store.ContentRef
		value      store.ContentRef
		request    store.ContentRef
		attempt    store.ContentRef
		admission  store.ContentRef
		operator   *store.ContentRef
	}
	// buildCompletionSlot records one synthetic admitted original slot and its
	// selected successor through the real assignment-row log wire, with blobs
	// published before append and refs [] rather than nil.
	buildCompletionSlot := func(t *testing.T, writer *store.RunWriter, reader *store.Store, runDir string, base int, unit, role string, requestRef store.ContentRef, withInput, operator bool) completionSlot {
		t.Helper()
		orig := mustBlob(t, reader, "original assignment slot "+unit)
		_, workRef := choiceWork(t, reader, unit, "g-1")
		value := mustBlob(t, reader, "selected value "+unit)
		admission := mustBlob(t, reader, "admission fact "+unit)
		attemptRef, err := putJSON(reader, inferenceAttemptWire{RequestRef: requestRef, AdmissionFactRef: &admission})
		if err != nil {
			t.Fatal(err)
		}
		ownerID := fmt.Sprintf("assignment-%06d", base+2)
		inputs := []ArtifactRef{{AssignmentWaveArtifactV1, mustBlob(t, reader, "recorded construction marker")}}
		if withInput {
			inputs = append(inputs, ArtifactRef{problemOptionsInputArtifactV1, workRef})
		}
		owner := AssignmentV1{AssignmentSchema: AssignmentArtifactV1, AssignmentRef: ownerID, RoleID: role, ConstructionInputRefs: inputs, AttemptNumber: 2}
		ownerRef, err := putJSON(reader, owner)
		if err != nil {
			t.Fatal(err)
		}
		ownerRow := AssignmentState{AssignmentRef: ownerID, AssignmentArtifactRef: ownerRef, Status: "selected", SelectedValueRef: &value, AttemptRefs: []store.ContentRef{attemptRef}}
		slot := completionSlot{unit: unit, role: role, orig: orig, ownerRef: ownerRef, value: value, request: requestRef, attempt: attemptRef, admission: admission}
		if operator {
			answer := mustBlob(t, reader, "operator recovery answer "+unit)
			operatorRef, e := putJSON(reader, OperatorStageResponseV1{SourceAttemptRefs: []store.ContentRef{attemptRef}, AdmissionFactRef: &admission, AnswerRef: answer, AssignmentRef: orig})
			if e != nil {
				t.Fatal(e)
			}
			ownerRow.OperatorResponseRef = &operatorRef
			slot.operator = &operatorRef
		}
		origRow := AssignmentState{AssignmentRef: fmt.Sprintf("assignment-%06d", base+1), AssignmentArtifactRef: orig, Status: "superseded", SupersededBy: stringPtr(ownerID), AttemptRefs: []store.ContentRef{}}
		if e := emitAssignmentRowRunLogV2(writer, reader, runDir, fixed, base, origRow); e != nil {
			t.Fatal(e)
		}
		if e := emitAssignmentRowRunLogV2(writer, reader, runDir, fixed, base+1, ownerRow); e != nil {
			t.Fatal(e)
		}
		return slot
	}
	assignmentWave := func(t *testing.T, reader *store.Store, waveRef string, slots []completionSlot, extra ...store.ContentRef) (AssignmentWaveV1, store.ContentRef) {
		t.Helper()
		refs := make([]store.ContentRef, 0, len(slots)+len(extra))
		for _, slot := range slots {
			refs = append(refs, slot.orig)
		}
		refs = append(refs, extra...)
		wave := AssignmentWaveV1{WaveSchema: AssignmentWaveArtifactV1, WaveRef: waveRef, AssignmentRefs: refs, Mode: "profile_policy", PlannedStartOffsets: []plannedStartOffsetV1{}}
		ref, err := putJSON(reader, wave)
		if err != nil {
			t.Fatal(err)
		}
		return wave, ref
	}
	generationRoots := func(frame, outcome, answer, wave store.ContentRef) []ArtifactRef {
		return []ArtifactRef{{optionsFrameV2, frame}, {problemOptionsOutcomeV1, outcome}, {"chorus-review.cue-response.v2", answer}, {AssignmentWaveArtifactV1, wave}}
	}
	completeGeneration := func(t *testing.T, writer *store.RunWriter, reader *store.Store, runDir string, frame, outcome store.ContentRef) (SingResult, error) {
		t.Helper()
		description := optionsGenerationOperationDescription()
		result, err := runStageEngine(waveRun{ctx: context.Background(), service: svc, writer: writer, reader: reader, runDir: runDir, effects: ordinaryWaveEffects{}}, description)
		if err != nil {
			return SingResult{}, err
		}
		return resultForStageOutcome(reader, runDir, nil, result)
	}
	completeEvaluation := func(t *testing.T, writer *store.RunWriter, reader *store.Store, runDir string, frame, outcome store.ContentRef) (SingResult, error) {
		t.Helper()
		description := optionsEvaluationOperationDescription()
		result, err := runStageEngine(waveRun{ctx: context.Background(), service: svc, writer: writer, reader: reader, runDir: runDir, effects: ordinaryWaveEffects{}}, description)
		if err != nil {
			return SingResult{}, err
		}
		return resultForStageOutcome(reader, runDir, nil, result)
	}
	startGeneration := func(t *testing.T, writer *store.RunWriter, reader *store.Store, runDir string, roots ...ArtifactRef) {
		t.Helper()
		if err := ensureStageStartedRunLogV2(writer, reader, runDir, fixed, "options", "options_generate", roots...); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("generation first publication projects the recorded selection", func(t *testing.T) {
		writer, reader, runDir := choiceRunFixture(t)
		frameRef, outcomeRef, answerRef := mustBlob(t, reader, "selected frame"), mustBlob(t, reader, "options input outcome"), mustBlob(t, reader, "accepted answer")
		firstWork, firstWorkRef := choiceWork(t, reader, "problem-v1-1", "g-1")
		firstTask := request.OptionsGenerationInputV8{UnitRef: "problem-v1-1", Content: firstWork, SourceLocations: []request.OptionsSourceLocationV8{}, MaximumCandidates: 3}
		first := buildCompletionSlot(t, writer, reader, runDir, 0, "problem-v1-1", "member-1", optionsTaskRequestV8(t, reader, "options-generate-000001", firstTask), true, false)
		secondWork, _ := choiceWork(t, reader, "problem-v1-2", "g-1")
		secondTask := request.OptionsGenerationInputV8{UnitRef: "problem-v1-2", Content: secondWork, SourceLocations: []request.OptionsSourceLocationV8{}, MaximumCandidates: 3}
		second := buildCompletionSlot(t, writer, reader, runDir, 2, "problem-v1-2", "member-2", optionsTaskRequestV8(t, reader, "options-generate-000002", secondTask), true, true)
		_, waveRef := assignmentWave(t, reader, "options_generate-wave-000001", []completionSlot{first, second})
		startGeneration(t, writer, reader, runDir, generationRoots(frameRef, outcomeRef, answerRef, waveRef)...)
		result, err := completeGeneration(t, writer, reader, runDir, frameRef, outcomeRef)
		if err != nil {
			t.Fatalf("first publication failed without old context: %v", err)
		}
		if result.Outcome != "succeeded" {
			t.Fatalf("first publication did not succeed: %+v", result)
		}
		producer, err := runLogProducerFor(writer, reader, runDir)
		if err != nil {
			t.Fatal(err)
		}
		step := producer.state.Steps["options_generate"]
		if step.Status != "closed" || step.Outcome != "completed" || len(step.Outputs) != 3 {
			t.Fatalf("generation did not publish its results and wave: %+v", step)
		}
		firstResult, err := readJSON[optionsGenerationResultWireV2](reader, step.Outputs[0].Content)
		if err != nil {
			t.Fatal(err)
		}
		if firstResult.Schema != optionsGenerationResultV2 || firstResult.UnitRef != "problem-v1-1" || firstResult.MemberRef != "member-1" || firstResult.FrameContentRef != firstWorkRef || firstResult.AssignmentRef != first.ownerRef || firstResult.RequestRef != first.request || firstResult.AttemptRef != first.attempt || firstResult.AdmissionRef != first.admission || firstResult.SelectedValueRef != first.value || firstResult.Authorship != "provider" || firstResult.OperatorResponseRef != nil {
			t.Fatalf("provider result was not projected from the recorded selection: %+v", firstResult)
		}
		secondResult, err := readJSON[optionsGenerationResultWireV2](reader, step.Outputs[1].Content)
		if err != nil {
			t.Fatal(err)
		}
		if secondResult.UnitRef != "problem-v1-2" || secondResult.MemberRef != "member-2" || secondResult.Authorship != "operator" || secondResult.OperatorResponseRef == nil || *secondResult.OperatorResponseRef != *second.operator || secondResult.AttemptRef != second.attempt || secondResult.AdmissionRef != second.admission {
			t.Fatalf("operator supply attribution was not projected: %+v", secondResult)
		}
		wave, err := readJSON[optionsGenerationWaveWireV2](reader, step.Outputs[2].Content)
		if err != nil {
			t.Fatal(err)
		}
		if wave.Schema != optionsGenerationWaveV2 || wave.OptionsFrameRef != frameRef || wave.OptionsInputOutcomeRef != outcomeRef || wave.AssignmentWaveRef != waveRef || !slices.Equal(wave.ResultRefs, []store.ContentRef{step.Outputs[0].Content, step.Outputs[1].Content}) || !slices.Equal(wave.UnitRefs, []string{"problem-v1-1", "problem-v1-2"}) || wave.Status != "completed" {
			t.Fatalf("published generation wave differs from the recorded selection: %+v", wave)
		}
		if step.Result == nil || *step.Result != step.Outputs[2].Content {
			t.Fatalf("stage closure did not cite the published wave: %+v", step)
		}
	})

	t.Run("generation repeated completion appends nothing", func(t *testing.T) {
		writer, reader, runDir := choiceRunFixture(t)
		frameRef, outcomeRef, answerRef := mustBlob(t, reader, "selected frame"), mustBlob(t, reader, "options input outcome"), mustBlob(t, reader, "accepted answer")
		work, _ := choiceWork(t, reader, "problem-v1-1", "g-1")
		task := request.OptionsGenerationInputV8{UnitRef: "problem-v1-1", Content: work, SourceLocations: []request.OptionsSourceLocationV8{}, MaximumCandidates: 3}
		slot := buildCompletionSlot(t, writer, reader, runDir, 0, "problem-v1-1", "member-1", optionsTaskRequestV8(t, reader, "options-generate-000001", task), true, false)
		_, waveRef := assignmentWave(t, reader, "options_generate-wave-000001", []completionSlot{slot})
		startGeneration(t, writer, reader, runDir, generationRoots(frameRef, outcomeRef, answerRef, waveRef)...)
		if _, err := completeGeneration(t, writer, reader, runDir, frameRef, outcomeRef); err != nil {
			t.Fatal(err)
		}
		producer, err := runLogProducerFor(writer, reader, runDir)
		if err != nil {
			t.Fatal(err)
		}
		sequence, outputs := producer.state.LastSequence, producer.state.Steps["options_generate"].Outputs
		if _, err = completeGeneration(t, writer, reader, runDir, frameRef, outcomeRef); err != nil {
			t.Fatalf("repeated completion failed: %v", err)
		}
		producer, err = runLogProducerFor(writer, reader, runDir)
		if err != nil {
			t.Fatal(err)
		}
		if producer.state.LastSequence != sequence || !slices.Equal(producer.state.Steps["options_generate"].Outputs, outputs) {
			t.Fatalf("repeated completion appended another effect: %d %+v", producer.state.LastSequence, producer.state.Steps["options_generate"].Outputs)
		}
	})

	t.Run("generation retains published results and completes only missing slots", func(t *testing.T) {
		writer, reader, runDir := choiceRunFixture(t)
		frameRef, outcomeRef, answerRef := mustBlob(t, reader, "selected frame"), mustBlob(t, reader, "options input outcome"), mustBlob(t, reader, "accepted answer")
		// The first slot is already published and deliberately has no recorded
		// assignment rows: a rebuild would fail, retention must not.
		publishedResult, err := putJSON(reader, optionsGenerationResultWireV2{Schema: optionsGenerationResultV2, UnitRef: "problem-v1-1", MemberRef: "member-1", Authorship: "operator"})
		if err != nil {
			t.Fatal(err)
		}
		work, _ := choiceWork(t, reader, "problem-v1-2", "g-1")
		task := request.OptionsGenerationInputV8{UnitRef: "problem-v1-2", Content: work, SourceLocations: []request.OptionsSourceLocationV8{}, MaximumCandidates: 3}
		slot := buildCompletionSlot(t, writer, reader, runDir, 0, "problem-v1-2", "member-2", optionsTaskRequestV8(t, reader, "options-generate-000002", task), true, false)
		absent := mustBlob(t, reader, "assignment slot with no recorded rows")
		_, waveRef := assignmentWave(t, reader, "options_generate-wave-000001", []completionSlot{{orig: absent}, slot})
		startGeneration(t, writer, reader, runDir, generationRoots(frameRef, outcomeRef, answerRef, waveRef)...)
		if err = emitAddedStepOutputsRunLogV2(writer, reader, runDir, fixed, "options", "options_generate", 0, []ArtifactRef{{optionsGenerationResultV2, publishedResult}}); err != nil {
			t.Fatal(err)
		}
		if _, err = completeGeneration(t, writer, reader, runDir, frameRef, outcomeRef); err != nil {
			t.Fatalf("partial publication was rebuilt instead of completed: %v", err)
		}
		producer, err := runLogProducerFor(writer, reader, runDir)
		if err != nil {
			t.Fatal(err)
		}
		step := producer.state.Steps["options_generate"]
		if step.Status != "closed" || len(step.Outputs) != 3 || step.Outputs[0].Content != publishedResult || step.Outputs[0].ArtifactType != optionsGenerationResultV2 {
			t.Fatalf("published result was recomputed or dropped: %+v", step)
		}
		if step.Outputs[1].ArtifactType != optionsGenerationResultV2 || step.Outputs[2].ArtifactType != optionsGenerationWaveV2 {
			t.Fatalf("missing outputs were not appended in order: %+v", step)
		}
		wave, err := readJSON[optionsGenerationWaveWireV2](reader, step.Outputs[2].Content)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(wave.ResultRefs, []store.ContentRef{publishedResult, step.Outputs[1].Content}) || !slices.Equal(wave.UnitRefs, []string{"problem-v1-1", "problem-v1-2"}) {
			t.Fatalf("aggregate wave did not retain the published slot: %+v", wave)
		}
	})

	t.Run("generation closes an existing published wave without old context or rows", func(t *testing.T) {
		writer, reader, runDir := choiceRunFixture(t)
		frameRef, outcomeRef := mustBlob(t, reader, "selected frame"), mustBlob(t, reader, "options input outcome")
		// The published wave bytes are deliberately not a readable wave: the
		// completion must close the stage from the published ref alone and
		// leave rows, schemas and the recorded recovery output untouched.
		publishedWave := mustBlob(t, reader, "published generation wave bytes")
		trailing := mustBlob(t, reader, "recorded recovery output")
		startGeneration(t, writer, reader, runDir, ArtifactRef{optionsFrameV2, frameRef}, ArtifactRef{problemOptionsOutcomeV1, outcomeRef})
		if err := emitAddedStepOutputsRunLogV2(writer, reader, runDir, fixed, "options", "options_generate", 0, []ArtifactRef{{optionsGenerationWaveV2, publishedWave}, {"chorus-review.operator-stage-response.v1", trailing}}); err != nil {
			t.Fatal(err)
		}
		producer, err := runLogProducerFor(writer, reader, runDir)
		if err != nil {
			t.Fatal(err)
		}
		sequence := producer.state.LastSequence
		if _, err = completeGeneration(t, writer, reader, runDir, frameRef, outcomeRef); err != nil {
			t.Fatalf("existing published wave was rebuilt instead of closed: %v", err)
		}
		producer, err = runLogProducerFor(writer, reader, runDir)
		if err != nil {
			t.Fatal(err)
		}
		step := producer.state.Steps["options_generate"]
		if step.Status != "closed" || step.Outcome != "completed" || producer.state.LastSequence != sequence+1 || !slices.Equal(step.Outputs, []ArtifactRef{{optionsGenerationWaveV2, publishedWave}, {"chorus-review.operator-stage-response.v1", trailing}}) {
			t.Fatalf("stage closure reopened the published wave: %+v", step)
		}
		if step.Result == nil || *step.Result != publishedWave {
			t.Fatalf("stage closure did not cite the actual published wave: %+v", step)
		}
		if _, err = completeGeneration(t, writer, reader, runDir, frameRef, outcomeRef); err != nil {
			t.Fatalf("repeated closure failed: %v", err)
		}
		producer, err = runLogProducerFor(writer, reader, runDir)
		if err != nil {
			t.Fatal(err)
		}
		if producer.state.LastSequence != sequence+1 {
			t.Fatalf("repeated closure appended another effect: %d", producer.state.LastSequence)
		}
	})

	t.Run("evaluation first publication projects captured peers and the published generation wave", func(t *testing.T) {
		writer, reader, runDir := choiceRunFixture(t)
		frameRef, outcomeRef, answerRef := mustBlob(t, reader, "selected frame"), mustBlob(t, reader, "options input outcome"), mustBlob(t, reader, "accepted answer")
		// The published generation wave is deliberately not the generation
		// step's last output; the evaluation aggregate must link the actual
		// published wave, independent of output position.
		generationWaveRef, err := putJSON(reader, optionsGenerationWaveWireV2{Schema: optionsGenerationWaveV2, OptionsFrameRef: frameRef, OptionsInputOutcomeRef: outcomeRef, AssignmentWaveRef: mustBlob(t, reader, "recorded generation assignments"), UnitRefs: []string{}, ResultRefs: []store.ContentRef{}, Status: "completed"})
		if err != nil {
			t.Fatal(err)
		}
		if err = ensureStageStartedRunLogV2(writer, reader, runDir, fixed, "options", "options_generate", ArtifactRef{optionsFrameV2, frameRef}, ArtifactRef{problemOptionsOutcomeV1, outcomeRef}); err != nil {
			t.Fatal(err)
		}
		trailing := mustBlob(t, reader, "recorded recovery output")
		if err = emitAddedStepOutputsRunLogV2(writer, reader, runDir, fixed, "options", "options_generate", 0, []ArtifactRef{{optionsGenerationWaveV2, generationWaveRef}, {"chorus-review.operator-stage-response.v1", trailing}}); err != nil {
			t.Fatal(err)
		}
		if err = appendAdmittedRunLogV2(writer, reader, runDir, fixed, "stage_finished", stringPtr("options"), stringPtr("options_generate"), []store.ContentRef{generationWaveRef}, map[string]string{"stage": "options", "step": "options_generate", "outcome": "completed"}); err != nil {
			t.Fatal(err)
		}
		evalWork, evalWorkRef := choiceWork(t, reader, "problem-v1-1", "g-1")
		peers := []request.OptionsEvaluationPeerV8{
			{CandidateRef: "unit-1-member-1-candidate-1", UnitRef: "problem-v1-1", Content: json.RawMessage(`{"candidate":1}`)},
			{CandidateRef: "unit-1-member-2-candidate-1", UnitRef: "problem-v1-1", Content: json.RawMessage(`{"candidate":2}`)},
		}
		evalTask := request.OptionsEvaluationInputV8{UnitRef: "problem-v1-1", Content: evalWork, SourceLocations: []request.OptionsSourceLocationV8{}, PeerCandidates: peers, Criteria: request.OptionsEvaluationCriteriaV8()}
		// The selected value bytes are deliberately not an admitted
		// evaluations response body: the completion copies the recorded ref
		// without re-reading or revalidating the payload.
		slot := buildCompletionSlot(t, writer, reader, runDir, 0, "problem-v1-1", "member-1", optionsTaskRequestV8(t, reader, "options-evaluate-000001", evalTask), true, true)
		_, waveRef := assignmentWave(t, reader, "options_evaluate-wave-000001", []completionSlot{slot})
		if err = ensureStageStartedRunLogV2(writer, reader, runDir, fixed, "options", "options_evaluate", ArtifactRef{optionsFrameV2, frameRef}, ArtifactRef{problemOptionsOutcomeV1, outcomeRef}, ArtifactRef{"chorus-review.cue-response.v2", answerRef}, ArtifactRef{optionsGenerationWaveV2, generationWaveRef}, ArtifactRef{AssignmentWaveArtifactV1, waveRef}); err != nil {
			t.Fatal(err)
		}
		result, err := completeEvaluation(t, writer, reader, runDir, frameRef, outcomeRef)
		if err != nil {
			t.Fatalf("evaluation publication failed without rebuilt peers: %v", err)
		}
		if result.Outcome != "succeeded" {
			t.Fatalf("evaluation publication did not succeed: %+v", result)
		}
		producer, err := runLogProducerFor(writer, reader, runDir)
		if err != nil {
			t.Fatal(err)
		}
		step := producer.state.Steps["options_evaluate"]
		if step.Status != "closed" || step.Outcome != "completed" || len(step.Outputs) != 2 {
			t.Fatalf("evaluation did not publish its result and wave: %+v", step)
		}
		published, err := readJSON[optionsEvaluationResultWireV2](reader, step.Outputs[0].Content)
		if err != nil {
			t.Fatal(err)
		}
		if published.Schema != optionsEvaluationResultV2 || published.UnitRef != "problem-v1-1" || published.MemberRef != "member-1" || published.FrameContentRef != evalWorkRef || !slices.Equal(published.PeerCandidateRefs, []string{"unit-1-member-1-candidate-1", "unit-1-member-2-candidate-1"}) || published.AssignmentRef != slot.ownerRef || published.RequestRef != slot.request || published.AttemptRef != slot.attempt || published.AdmissionRef != slot.admission || published.SelectedValueRef != slot.value || published.Authorship != "operator" || published.OperatorResponseRef == nil || *published.OperatorResponseRef != *slot.operator {
			t.Fatalf("evaluation result did not project the captured peers and attribution: %+v", published)
		}
		wave, err := readJSON[optionsEvaluationWaveWireV2](reader, step.Outputs[1].Content)
		if err != nil {
			t.Fatal(err)
		}
		if wave.Schema != optionsEvaluationWaveV2 || wave.OptionsFrameRef != frameRef || wave.OptionsInputOutcomeRef != outcomeRef || wave.GenerationWaveRef != generationWaveRef || wave.AssignmentWaveRef != waveRef || !slices.Equal(wave.ResultRefs, []store.ContentRef{step.Outputs[0].Content}) || !slices.Equal(wave.UnitRefs, []string{"problem-v1-1"}) || wave.Status != "completed" {
			t.Fatalf("evaluation wave lost its published generation root or captured peers: %+v", wave)
		}
		sequence := producer.state.LastSequence
		if _, err = completeEvaluation(t, writer, reader, runDir, frameRef, outcomeRef); err != nil {
			t.Fatalf("repeated evaluation completion failed: %v", err)
		}
		producer, err = runLogProducerFor(writer, reader, runDir)
		if err != nil {
			t.Fatal(err)
		}
		if producer.state.LastSequence != sequence {
			t.Fatalf("repeated evaluation completion appended another effect: %d", producer.state.LastSequence)
		}
	})

	for _, publishedWave := range []bool{true, false} {
		t.Run(fmt.Sprintf("evaluation publication cut wave=%t", publishedWave), func(t *testing.T) {
			writer, reader, runDir := choiceRunFixture(t)
			frame, outcome := mustBlob(t, reader, "frame"), mustBlob(t, reader, "outcome")
			roots := []ArtifactRef{{optionsFrameV2, frame}, {problemOptionsOutcomeV1, outcome}}
			kind := optionsEvaluationWaveV2
			published := mustBlob(t, reader, "synthetic published wave")
			if !publishedWave {
				generation := mustBlob(t, reader, "published generation")
				startGeneration(t, writer, reader, runDir)
				if err := emitAddedStepOutputsRunLogV2(writer, reader, runDir, fixed, "options", "options_generate", 0, []ArtifactRef{{optionsGenerationWaveV2, generation}}); err != nil {
					t.Fatal(err)
				}
				if err := appendAdmittedRunLogV2(writer, reader, runDir, fixed, "stage_finished", stringPtr("options"), stringPtr("options_generate"), []store.ContentRef{generation}, map[string]string{"stage": "options", "step": "options_generate", "outcome": "completed"}); err != nil {
					t.Fatal(err)
				}
				work, _ := choiceWork(t, reader, "problem-current", "g-1")
				task := request.OptionsEvaluationInputV8{UnitRef: "problem-current", Content: work, PeerCandidates: []request.OptionsEvaluationPeerV8{{CandidateRef: "captured-peer", UnitRef: "problem-current"}}}
				slot := buildCompletionSlot(t, writer, reader, runDir, 0, "problem-current", "member-current", optionsTaskRequestV8(t, reader, "evaluation", task), true, false)
				_, wave := assignmentWave(t, reader, "original-evaluation-wave", []completionSlot{{orig: mustBlob(t, reader, "unavailable prior slot")}, slot})
				roots = append(roots, ArtifactRef{AssignmentWaveArtifactV1, wave})
				var err error
				published, err = putJSON(reader, optionsEvaluationResultWireV2{Schema: "synthetic-admitted-marker", UnitRef: "problem-prior"})
				if err != nil {
					t.Fatal(err)
				}
				kind = optionsEvaluationResultV2
			}
			if err := ensureStageStartedRunLogV2(writer, reader, runDir, fixed, "options", "options_evaluate", roots...); err != nil {
				t.Fatal(err)
			}
			if err := emitAddedStepOutputsRunLogV2(writer, reader, runDir, fixed, "options", "options_evaluate", 0, []ArtifactRef{{kind, published}}); err != nil {
				t.Fatal(err)
			}
			if _, err := completeEvaluation(t, writer, reader, runDir, frame, outcome); err != nil {
				t.Fatal(err)
			}
			producer, err := runLogProducerFor(writer, reader, runDir)
			if err != nil {
				t.Fatal(err)
			}
			step := producer.state.Steps["options_evaluate"]
			if step.Status != "closed" || step.Outputs[0].Content != published {
				t.Fatalf("published evaluation changed: %+v", step)
			}
			if publishedWave {
				if len(step.Outputs) != 1 || step.Result == nil || *step.Result != published {
					t.Fatalf("published wave was rebuilt: %+v", step)
				}
			} else {
				wave, err := readJSON[optionsEvaluationWaveWireV2](reader, *step.Result)
				if err != nil || !slices.Equal(wave.UnitRefs, []string{"problem-prior", "problem-current"}) || wave.ResultRefs[0] != published {
					t.Fatalf("partial evaluation was rebuilt: %+v %v", wave, err)
				}
			}
			sequence := producer.state.LastSequence
			if _, err := completeEvaluation(t, writer, reader, runDir, frame, outcome); err != nil {
				t.Fatal(err)
			}
			producer, err = runLogProducerFor(writer, reader, runDir)
			if err != nil || producer.state.LastSequence != sequence {
				t.Fatalf("repeated evaluation changed the log: %v", err)
			}
		})
	}

	t.Run("missing recorded data fails honestly", func(t *testing.T) {
		newCase := func(t *testing.T) (*store.RunWriter, *store.Store, string, store.ContentRef, store.ContentRef, store.ContentRef) {
			t.Helper()
			writer, reader, runDir := choiceRunFixture(t)
			return writer, reader, runDir, mustBlob(t, reader, "selected frame"), mustBlob(t, reader, "options input outcome"), mustBlob(t, reader, "accepted answer")
		}
		singleSlotFixture := func(t *testing.T, requestRef store.ContentRef, withInput bool) (*store.RunWriter, *store.Store, string, store.ContentRef, store.ContentRef, completionSlot) {
			t.Helper()
			writer, reader, runDir, frameRef, outcomeRef, answerRef := newCase(t)
			work, _ := choiceWork(t, reader, "problem-v1-1", "g-1")
			task := request.OptionsGenerationInputV8{UnitRef: "problem-v1-1", Content: work, SourceLocations: []request.OptionsSourceLocationV8{}, MaximumCandidates: 3}
			if requestRef.BlobRef == "" {
				requestRef = optionsTaskRequestV8(t, reader, "options-generate-000001", task)
			}
			slot := buildCompletionSlot(t, writer, reader, runDir, 0, "problem-v1-1", "member-1", requestRef, withInput, false)
			_, waveRef := assignmentWave(t, reader, "options_generate-wave-000001", []completionSlot{slot})
			startGeneration(t, writer, reader, runDir, generationRoots(frameRef, outcomeRef, answerRef, waveRef)...)
			return writer, reader, runDir, frameRef, outcomeRef, slot
		}
		t.Run("generation without a recorded assignment wave", func(t *testing.T) {
			writer, reader, runDir, frameRef, outcomeRef, answerRef := newCase(t)
			startGeneration(t, writer, reader, runDir, ArtifactRef{optionsFrameV2, frameRef}, ArtifactRef{problemOptionsOutcomeV1, outcomeRef}, ArtifactRef{"chorus-review.cue-response.v2", answerRef})
			state := readRunState(t, runDir)
			_, _, leafError := collectOptionsGenerationResultV8(reader, state, ReducedRunLog{}, selectedOptionsFrameV8{FrameRef: frameRef, OutcomeRef: outcomeRef})
			if leafError == nil || !strings.Contains(leafError.Error(), "recorded assignment wave") {
				t.Fatal("typed result accepted absent wave", leafError)
			}
			before := waveManagedSnapshot(t, runDir)
			_, err := completeGeneration(t, writer, reader, runDir, frameRef, outcomeRef)
			if err == nil || !reflect.DeepEqual(before, waveManagedSnapshot(t, runDir)) {
				t.Fatalf("common owner accepted or changed missing-wave operands: %v", err)
			}
		})
		t.Run("generation wave without recorded assignments", func(t *testing.T) {
			writer, reader, runDir, frameRef, outcomeRef, answerRef := newCase(t)
			_, waveRef := assignmentWave(t, reader, "options_generate-wave-000001", nil)
			startGeneration(t, writer, reader, runDir, generationRoots(frameRef, outcomeRef, answerRef, waveRef)...)
			state := readRunState(t, runDir)
			_, _, leafError := collectOptionsGenerationResultV8(reader, state, ReducedRunLog{}, selectedOptionsFrameV8{FrameRef: frameRef, OutcomeRef: outcomeRef})
			if leafError == nil || !strings.Contains(leafError.Error(), "recorded assignments") {
				t.Fatal("typed result accepted empty membership", leafError)
			}
			before := waveManagedSnapshot(t, runDir)
			_, err := completeGeneration(t, writer, reader, runDir, frameRef, outcomeRef)
			if err == nil || !reflect.DeepEqual(before, waveManagedSnapshot(t, runDir)) {
				t.Fatalf("common owner accepted or changed empty-wave operands: %v", err)
			}
		})
		t.Run("selected owner without its recorded Problem input", func(t *testing.T) {
			writer, reader, runDir, frameRef, outcomeRef, _ := singleSlotFixture(t, store.ContentRef{}, false)
			_, err := completeGeneration(t, writer, reader, runDir, frameRef, outcomeRef)
			if err == nil || !strings.Contains(err.Error(), "recorded Problem input") {
				t.Fatalf("owner without its Problem input was silently accepted: %v", err)
			}
		})
		t.Run("unreadable captured request", func(t *testing.T) {
			writer, reader, runDir, frameRef, outcomeRef, slot := singleSlotFixture(t, store.ContentRef{}, true)
			// Storage loss occurs after the recorded rows were appended.
			path, err := reader.BlobPath(slot.request)
			if err != nil {
				t.Fatal(err)
			}
			if err = os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if _, err = completeGeneration(t, writer, reader, runDir, frameRef, outcomeRef); err == nil {
				t.Fatal("unreadable captured request was silently accepted")
			}
		})
		t.Run("undecodable captured request", func(t *testing.T) {
			writer, reader, runDir, frameRef, outcomeRef, answerRef := newCase(t)
			badRequest := mustBlob(t, reader, "not a stored request envelope")
			slot := buildCompletionSlot(t, writer, reader, runDir, 0, "problem-v1-1", "member-1", badRequest, true, false)
			_, waveRef := assignmentWave(t, reader, "options_generate-wave-000001", []completionSlot{slot})
			startGeneration(t, writer, reader, runDir, generationRoots(frameRef, outcomeRef, answerRef, waveRef)...)
			if _, err := completeGeneration(t, writer, reader, runDir, frameRef, outcomeRef); err == nil {
				t.Fatal("undecodable captured request was silently accepted")
			}
		})
		t.Run("captured request without its task suffix", func(t *testing.T) {
			writer, reader, runDir, frameRef, outcomeRef, answerRef := newCase(t)
			parts := []request.PartV2{{Kind: request.PartKindRoleInstruction, PartRef: "options-role-instruction", Content: []byte("captured role instruction")}}
			requestRef := optionsRequestWithParts(t, reader, parts)
			slot := buildCompletionSlot(t, writer, reader, runDir, 0, "problem-v1-1", "member-1", requestRef, true, false)
			_, waveRef := assignmentWave(t, reader, "options_generate-wave-000001", []completionSlot{slot})
			startGeneration(t, writer, reader, runDir, generationRoots(frameRef, outcomeRef, answerRef, waveRef)...)
			_, err := completeGeneration(t, writer, reader, runDir, frameRef, outcomeRef)
			if err == nil || !strings.Contains(err.Error(), "task suffix") {
				t.Fatalf("request without its task suffix was silently accepted: %v", err)
			}
		})
		t.Run("captured task suffix is not the selected task", func(t *testing.T) {
			writer, reader, runDir, frameRef, outcomeRef, answerRef := newCase(t)
			parts := []request.PartV2{{Kind: request.PartKindRoleInstruction, PartRef: "options-role-instruction", Content: []byte("captured role instruction")}, {Kind: request.PartKindSourceContent, PartRef: "options-task:options-generate-000001", Content: []byte("not the selected Options task")}}
			requestRef := optionsRequestWithParts(t, reader, parts)
			slot := buildCompletionSlot(t, writer, reader, runDir, 0, "problem-v1-1", "member-1", requestRef, true, false)
			_, waveRef := assignmentWave(t, reader, "options_generate-wave-000001", []completionSlot{slot})
			startGeneration(t, writer, reader, runDir, generationRoots(frameRef, outcomeRef, answerRef, waveRef)...)
			_, err := completeGeneration(t, writer, reader, runDir, frameRef, outcomeRef)
			if err == nil || !strings.Contains(err.Error(), "selected task") {
				t.Fatalf("undecodable task suffix was silently accepted: %v", err)
			}
		})
		t.Run("evaluation without a published generation wave", func(t *testing.T) {
			writer, reader, runDir, frameRef, outcomeRef, answerRef := newCase(t)
			evalWork, _ := choiceWork(t, reader, "problem-v1-1", "g-1")
			peers := []request.OptionsEvaluationPeerV8{{CandidateRef: "unit-1-member-1-candidate-1", UnitRef: "problem-v1-1", Content: json.RawMessage(`{}`)}}
			evalTask := request.OptionsEvaluationInputV8{UnitRef: "problem-v1-1", Content: evalWork, SourceLocations: []request.OptionsSourceLocationV8{}, PeerCandidates: peers, Criteria: request.OptionsEvaluationCriteriaV8()}
			slot := buildCompletionSlot(t, writer, reader, runDir, 0, "problem-v1-1", "member-1", optionsTaskRequestV8(t, reader, "options-evaluate-000001", evalTask), true, false)
			_, waveRef := assignmentWave(t, reader, "options_evaluate-wave-000001", []completionSlot{slot})
			if err := ensureStageStartedRunLogV2(writer, reader, runDir, fixed, "options", "options_evaluate", ArtifactRef{optionsFrameV2, frameRef}, ArtifactRef{problemOptionsOutcomeV1, outcomeRef}, ArtifactRef{"chorus-review.cue-response.v2", answerRef}, ArtifactRef{AssignmentWaveArtifactV1, waveRef}); err != nil {
				t.Fatal(err)
			}
			_, err := completeEvaluation(t, writer, reader, runDir, frameRef, outcomeRef)
			if err == nil || !strings.Contains(err.Error(), "published generation wave") {
				t.Fatalf("evaluation without its generation parent was silently accepted: %v", err)
			}
		})
	})
}
