package run

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
	"go.yaml.in/yaml/v3"
)

// walkRetainedReviewSurface continues the run in-process under the legacy
// graph identity. The retained decision surface is a presentation-time
// recovery surface: the public Continue walks the captured completion
// identity, which re-completes a satisfied review factually, so journeys
// that must stay on the retained surface continue here.
func walkRetainedReviewSurface(t *testing.T, path string) {
	t.Helper()
	writer, reader, _, dir, err := openRunCustody(path)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	resolution, err := readJSON[ConfigurationResolutionV8](reader, readRunState(t, path).Configuration.Resolution.Content)
	if err != nil {
		t.Fatal(err)
	}
	graph, err := (Service{}).newStageGraph(resolution, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runStageEngine(waveRun{ctx: context.Background(), service: Service{}, writer: writer, reader: reader, runDir: dir, graph: &graph, effects: ordinaryWaveEffects{}, operatorEffects: ordinaryOperatorEffects{}, terminalEffects: ordinaryTerminalEffects{}}, OperationDescription{}); err != nil {
		t.Fatal(err)
	}
}

// presentRetainedReviewControl reproduces the retained review-control decision
// surface: a satisfied Review whose completion log was cut before its
// publications still presents the operator boundary when the legacy graph
// identity walks the run in-process. Slice 3 owns making this surface
// reachable for genuinely unresolved failures; this witness keeps the
// answer-admission contract exercised against an actual presentation.
func presentRetainedReviewControl(t *testing.T) (string, State, AdmittedRunLogV2, reviewControlBriefWire, currentReviewFixture) {
	t.Helper()
	path, _, fixture := reviewCompletionJourneyFixture(t)
	if _, err := executeReviewCompletionGraph(t, path); err != nil {
		t.Fatal(err)
	}
	cutReviewCompletionLog(t, path, "artifact_published", "review", "chorus-review.normalized-findings.v1")
	walkRetainedReviewSurface(t, path)
	state := readRunState(t, path)
	if state.PendingInteraction == nil {
		t.Fatalf("retained surface presented no review-control boundary: %+v", state)
	}
	admitted, err := ReadReducedRunLogV2(mustReader(t, path), path)
	if err != nil || admitted.FirstUnreadable != nil {
		t.Fatalf("admitted Review: %v", err)
	}
	brief, err := readJSON[reviewControlBriefWire](mustReader(t, path), state.PendingInteraction.Brief)
	if err != nil {
		t.Fatal(err)
	}
	if len(brief.Facts.RoleFacts) == 0 || brief.Facts.CurrentCandidateRef.BlobRef == "" {
		t.Fatalf("retained surface lacks admitted candidate facts: %+v", brief.Facts)
	}
	return path, state, admitted, brief, fixture
}

func TestReviewControlPrivateSchemaAndPreparedAdjustment(t *testing.T) {
	path, state, admitted, brief, _ := presentRetainedReviewControl(t)
	reader := mustReader(t, path)
	fact := brief.Facts.RoleFacts[0]
	makeCue := func(actions []reviewControlRoleAction) []byte {
		t.Helper()
		cue := reviewControlCueV2{CueSchema: "chorus-review.cue-response.v2", InteractionRef: state.PendingInteraction.InteractionRef, Response: reviewControlResponseWire{ResponseSchema: ReviewControlResponseV2, Action: "adjust_roles", RoleActions: actions}}
		wire, err := json.Marshal(cue)
		if err != nil {
			t.Fatal(err)
		}
		return wire
	}
	prepare := func(wire []byte) (preparedOperatorAnswer, error) {
		var header cueHeader
		if err := yaml.Unmarshal(wire, &header); err != nil {
			return preparedOperatorAnswer{}, err
		}
		return prepareReviewControlAnswerV8(reader, state, admitted.State, header, wire)
	}
	raw := makeCue([]reviewControlRoleAction{{RoleID: fact.RoleID, Action: "dispatch_target", TargetRef: fact.CompatibleTargetRefs[0]}})
	before := waveManagedSnapshot(t, path)
	answer, err := prepare(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, waveManagedSnapshot(t, path)) {
		t.Fatal("private adjustment changed managed state")
	}
	if answer.Action != "adjust_roles" || answer.RootInput {
		t.Fatal("adjustment roots wrong outer answer as Cue input")
	}
	var capture recoveryCommitCaptureV1
	if err := json.Unmarshal(answer.Canonical, &capture); err != nil {
		t.Fatal(err)
	}
	rawRef, outerRef := framingRecoveryRecordRef(raw), framingRecoveryRecordRef(answer.Canonical)
	if capture.Schema != recoveryCommitCaptureSchemaV1 || capture.AnswerRef != rawRef || rawRef == outerRef || len(capture.PreDispatch) < 4 {
		t.Fatal("one-ref admitted preparation lost raw answer or typed effects")
	}
	blobs := map[store.ContentRef][]byte{}
	for _, body := range answer.PrivateBlobs {
		blobs[framingRecoveryRecordRef(body)] = body
	}
	if !bytes.Equal(blobs[rawRef], raw) {
		t.Fatal("raw Cue identity changed")
	}
	requests, decisions, plans := 0, 0, 0
	for _, body := range answer.PrivateBlobs {
		var tag map[string]json.RawMessage
		if json.Unmarshal(body, &tag) != nil {
			continue
		}
		if _, ok := tag["decision_schema"]; ok {
			var decision AssignmentDecisionV1
			if err := json.Unmarshal(body, &decision); err != nil {
				t.Fatal(err)
			}
			if decision.AnswerRef == nil || *decision.AnswerRef != rawRef || decision.OperatorInputRef == nil || *decision.OperatorInputRef != rawRef {
				t.Fatal("prepared decision used outer answer and introduced capture cycle")
			}
			decisions++
		}
		if _, ok := tag["parallel_call_plan_schema"]; ok {
			plans++
		}
	}
	for _, effect := range capture.PreDispatch {
		if effect.Kind != "step_inputs_recorded" {
			continue
		}
		var inputs struct{ Inputs []ArtifactRef }
		if err := json.Unmarshal(effect.Facts, &inputs); err != nil {
			t.Fatal(err)
		}
		for _, input := range inputs.Inputs {
			if input.ArtifactType != request.ExecutorRequestSchemaV8 {
				continue
			}
			wire, exists := blobs[input.Content]
			if !exists {
				t.Fatal("actual captured request slot lacks private bytes")
			}
			envelope, err := request.DecodeExecutorRequestV8(wire)
			if err != nil || envelope.ConfigurationResolutionRef != state.Configuration.Resolution.Content {
				t.Fatalf("actual private captured request: %v", err)
			}
			var decision AssignmentDecisionV1
			if err := json.Unmarshal(blobs[envelope.AssignmentDecisionRef], &decision); err != nil {
				t.Fatal(err)
			}
			if decision.AnswerRef == nil || *decision.AnswerRef != rawRef || decision.AssignmentRef != envelope.AssignmentRef {
				t.Fatal("captured request lost raw-answer/decision/assignment joins")
			}
			requests++
		}
	}
	if decisions != 1 || plans != 1 || requests != 1 {
		t.Fatalf("private adjustment decisions=%d plans=%d requests=%d", decisions, plans, requests)
	}
	for _, actions := range [][]reviewControlRoleAction{
		{{RoleID: "foreign", Action: "dispatch_target", TargetRef: fact.CompatibleTargetRefs[0]}},
		{{RoleID: fact.RoleID, Action: "dispatch_target", TargetRef: fact.CompatibleTargetRefs[0]}, {RoleID: "foreign", Action: "dispatch_target", TargetRef: fact.CompatibleTargetRefs[0]}},
		{{RoleID: fact.RoleID, Action: "dispatch_target", TargetRef: fact.CompatibleTargetRefs[0], ResponsePath: "/unexpected"}},
	} {
		if _, err := prepare(makeCue(actions)); err == nil {
			t.Fatal("whole invalid adjustment accepted")
		}
		if !reflect.DeepEqual(before, waveManagedSnapshot(t, path)) {
			t.Fatal("invalid whole adjustment wrote managed state")
		}
	}
	schemaPath, err := reader.BlobPath(brief.ResponseSchema)
	if err != nil {
		t.Fatal(err)
	}
	schema, err := os.ReadFile(schemaPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(schemaPath, append(append([]byte(nil), schema...), '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.WriteFile(schemaPath, schema, 0600); err != nil {
			t.Error(err)
		}
	})
	corrupt := waveManagedSnapshot(t, path)
	if _, err := prepare(raw); err == nil || !bytes.Contains([]byte(err.Error()), []byte("operator response schema custody")) {
		t.Fatalf("changed selected schema not custody fault: %v", err)
	}
	if !reflect.DeepEqual(corrupt, waveManagedSnapshot(t, path)) {
		t.Fatal("schema custody fault wrote managed state")
	}
}

func TestReviewControlPreparedTailOneRefComponent(t *testing.T) {
	path, state, admitted, brief, fixture := presentRetainedReviewControl(t)
	reader := mustReader(t, path)
	fact := brief.Facts.RoleFacts[0]
	raw, err := json.Marshal(reviewControlCueV2{CueSchema: "chorus-review.cue-response.v2", InteractionRef: state.PendingInteraction.InteractionRef, Response: reviewControlResponseWire{ResponseSchema: ReviewControlResponseV2, Action: "adjust_roles", RoleActions: []reviewControlRoleAction{{RoleID: fact.RoleID, Action: "dispatch_target", TargetRef: fact.CompatibleTargetRefs[0]}}}})
	if err != nil {
		t.Fatal(err)
	}
	var header cueHeader
	if err := yaml.Unmarshal(raw, &header); err != nil {
		t.Fatal(err)
	}
	answer, err := prepareReviewControlAnswerV8(reader, state, admitted.State, header, raw)
	if err != nil {
		t.Fatal(err)
	}
	prepared, sources, err := restorePreparedV8(reader, state, *reviewStep(&state))
	if err != nil {
		t.Fatal(err)
	}
	writer, storeReader, _, runDir, err := openRunCustody(path)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	for _, wire := range answer.PrivateBlobs {
		if _, err := storeReader.PutBlob(wire); err != nil {
			t.Fatal(err)
		}
	}
	outer, err := storeReader.PutBlob(answer.Canonical)
	if err != nil {
		t.Fatal(err)
	}
	rawRef := framingRecoveryRecordRef(raw)
	at := time.Now().UTC()
	if err := appendAdmittedRunLogV2(writer, storeReader, runDir, at, "revision_recorded", nil, nil, []store.ContentRef{}, map[string]any{"revision": state.Run.Revision + 1}); err != nil {
		t.Fatal(err)
	}
	if err := emitAnsweredInteractionRunLogV2(writer, storeReader, runDir, at, "review", "review", state.PendingInteraction.InteractionRef, "adjust_roles", outer); err != nil {
		t.Fatal(err)
	}
	atCut, err := ReadReducedRunLogV2(storeReader, runDir)
	if err != nil {
		t.Fatal(err)
	}
	starts := len(atCut.State.Attempts)
	restore := map[string][]byte{}
	remove := func(ref store.ContentRef) {
		t.Helper()
		name, err := storeReader.BlobPath(ref)
		if err != nil {
			t.Fatal(err)
		}
		if _, exists := restore[name]; exists {
			return
		}
		body, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		restore[name] = body
		if err := os.Remove(name); err != nil {
			t.Fatal(err)
		}
	}
	resolution, err := readJSON[ConfigurationResolutionV8](storeReader, state.Configuration.Resolution.Content)
	if err != nil {
		t.Fatal(err)
	}
	remove(state.PendingInteraction.Brief)
	remove(brief.ResponseSchema)
	remove(resolution.ReviewConstructionBinding.PersonaPromptRef)
	t.Cleanup(func() {
		for name, body := range restore {
			if err := os.WriteFile(name, body, 0600); err != nil {
				t.Error(err)
			}
		}
	})
	for _, name := range fixture.InputPaths {
		if err := os.Remove(name); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	role := prepared.Roles[0]
	if _, _, err := prepareReviewCallBytesV8(reader, prepared, sources, state.Configuration.Resolution.Content, 0, 0, state.AssignmentExecution.NextAssignmentNumber, 2, role.Role, role.Targets[0], "", "", nil, nil, ""); err == nil {
		t.Fatal("matched fresh constructor did not require removed captured source")
	}
	missing, err := projectMissingReviewAdjustmentEffects(storeReader, runDir)
	if err != nil || len(missing) == 0 {
		t.Fatalf("normal accepted preparation missing=%d err=%v", len(missing), err)
	}
	for _, effect := range missing {
		if effect.Kind == "revision_recorded" {
			t.Fatal("already recorded pre-answer revision was rebuilt")
		}
	}
	if err := requireRestoredCleanup(writer, storeReader, runDir); err != nil {
		t.Fatal(err)
	}
	if err := appendMissingRecoveryCommitEffects(writer, storeReader, runDir, missing); err != nil {
		t.Fatal(err)
	}
	again, err := projectMissingReviewAdjustmentEffects(storeReader, runDir)
	if err != nil || len(again) != 0 {
		t.Fatalf("prepared tail repeated: missing=%d err=%v", len(again), err)
	}
	after, err := ReadReducedRunLogV2(storeReader, runDir)
	if err != nil || after.FirstUnreadable != nil {
		t.Fatalf("normal accepted prepared suffix: %v", err)
	}
	if len(after.State.Attempts) != starts || len(after.State.AssignmentExecution.Assignments) != len(state.AssignmentExecution.Assignments)+1 {
		t.Fatal("prepared-tail projection dispatched or lost actual assignment")
	}
	accepted := after.State.Interactions[state.PendingInteraction.InteractionRef]
	if accepted.Answer == nil || *accepted.Answer != outer || accepted.Capture != nil || accepted.Recovery != nil {
		t.Fatal("normal one-ref answer was reclassified as recovery")
	}
	inputs := after.State.Steps["review"].Inputs
	if inputs[len(reviewStep(&state).Inputs)].Content != rawRef {
		t.Fatal("normal prepared tail rooted outer capture instead of unchanged raw Cue")
	}
	for _, entry := range after.Entries {
		if entry.Kind == "interaction_answered" && entry.Facts["interaction_id"] == state.PendingInteraction.InteractionRef && (len(entry.Refs) != 1 || entry.Refs[0] != outer) {
			t.Fatal("normal answer wire refcount changed")
		}
	}
}
