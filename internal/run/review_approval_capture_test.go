package run

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

// Provenance and decoded wire identities are recorded beside the fixture.
const (
	legacyApprovalCapturePath  = "testdata/legacy-review-approval/pending.json.gz"
	legacyApprovalCaptureSize  = 140198
	legacyApprovalCaptureSHA   = "9590b7f120a520d73ac3d8cd45c26e1ce35a7f0a163dcad1f947b3bc7d50a9e1"
	legacyApprovalLogSHA       = "4d3a81c0e50aaff9790fc02a7f871235307132e35b17123847cf880560ce6b93"
	legacyApprovalBriefSHA     = "3e1d7f6a652cd7d4d0ebeeb46f892204fafb9d12eb73227ee71a5d594906bf82"
	legacyApprovalCandidateSHA = "5aced64bd8484fc9a0e6e4a086e087b29f6998bd3ddb2905b40d66f8b7f53047"
	legacyApprovalSchemaSHA    = "91272fc54f41e04b05327bb64ca51ddefc0b0d9dcc14bd19f2112a463873dd25"
)

type legacyReviewApprovalCapture struct {
	Log   []byte            `json:"log"`
	Blobs map[string][]byte `json:"blobs"`
}

func loadLegacyReviewApprovalCapture(path string) (legacyReviewApprovalCapture, error) {
	var capture legacyReviewApprovalCapture
	file, err := os.Open(path)
	if err != nil {
		return capture, fmt.Errorf("captured approval fixture unavailable: %w", err)
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, legacyApprovalCaptureSize+1))
	if err != nil {
		return capture, err
	}
	if len(raw) != legacyApprovalCaptureSize || fmt.Sprintf("%x", sha256.Sum256(raw)) != legacyApprovalCaptureSHA {
		return capture, fmt.Errorf("captured approval fixture does not match its pinned size and digest")
	}
	packed, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return capture, err
	}
	defer packed.Close()
	if err := json.NewDecoder(io.LimitReader(packed, 1<<20)).Decode(&capture); err != nil {
		return capture, err
	}
	if len(capture.Blobs) != 75 || fmt.Sprintf("%x", sha256.Sum256(capture.Log)) != legacyApprovalLogSHA {
		return capture, fmt.Errorf("captured approval log or blob inventory does not match the pinned capture")
	}
	for key, body := range capture.Blobs {
		if fmt.Sprintf("%x", sha256.Sum256(body)) != key {
			return capture, fmt.Errorf("captured approval blob does not match its content address")
		}
	}
	return capture, nil
}

func materializeLegacyReviewApprovalRun(t *testing.T, capture legacyReviewApprovalCapture) string {
	t.Helper()
	wire, err := store.DecodeRunLogV2Bytes(capture.Log)
	if err != nil || wire.FirstUnreadable != nil || len(wire.Entries) != 39 || wire.Entries[0].Kind != "run_created" {
		t.Fatalf("expected the complete 39-entry captured prefix: %v, damage=%v", err, wire.FirstUnreadable)
	}
	id, _ := wire.Entries[0].Facts["run_id"].(string)
	if !filepath.IsLocal(id) || filepath.Base(id) != id || id == "." {
		t.Fatalf("invalid captured run id %q", id)
	}
	storage, _, err := store.OpenWriter(filepath.Join(t.TempDir(), "storage"))
	if err != nil {
		t.Fatal(err)
	}
	writer, path, err := createRunFixture(storage, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, store.RunLogV2Name), capture.Log, 0600); err != nil {
		t.Fatal(err)
	}
	reader := mustReader(t, path)
	for digest, body := range capture.Blobs {
		ref, err := reader.PutBlob(body)
		if err != nil || ref.BlobRef != "sha256:"+digest || ref.ByteLength != int64(len(body)) {
			t.Fatalf("capture blob %s did not retain its identity: %v, error=%v", digest, ref, err)
		}
	}
	return path
}

type capturedApprovalReplayWaveEffects struct{}

func (capturedApprovalReplayWaveEffects) applyWaveAction(_ *waveRun, op OperationDescription, _ wavePosition, action waveAction) (bool, error) {
	return false, fmt.Errorf("captured approval attempted wave action %d on %s", action.Kind, op.StepRef)
}

// Replay current admission and publication against the older producer's
// exact pending record. This component test neither opens the old physical
// bundle nor allows dispatch. The separate native witness exercises custody.
func TestReviewApprovalCapturedPendingReplay(t *testing.T) {
	capture, err := loadLegacyReviewApprovalCapture(legacyApprovalCapturePath)
	if err != nil {
		t.Fatal(err)
	}
	path := materializeLegacyReviewApprovalRun(t, capture)
	writer, reader, warnings, dir, err := openRunCustody(path)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	read := func() AdmittedRunLogV2 {
		t.Helper()
		admitted, err := ReadReducedRunLogV2(reader, dir)
		if err != nil || admitted.FirstUnreadable != nil {
			t.Fatalf("captured Review log: %v, damage=%v", err, admitted.FirstUnreadable)
		}
		return admitted
	}
	initial := read()
	state := stateFromReducedRunLogV2(initial.State)
	pending := state.PendingInteraction
	candidate := state.ReviewControl.CurrentCandidateRef
	if initial.State.CapturedGraphIdentity != "" || initial.State.Status != "awaiting_input" || pending == nil || pending.Brief.BlobRef != "sha256:"+legacyApprovalBriefSHA || candidate == nil || candidate.BlobRef != "sha256:"+legacyApprovalCandidateSHA || state.ReviewControl.CompletedReviewRef != nil || state.ReviewControl.ApprovedReviewRecordRef != nil || len(initial.State.Attempts) != 3 {
		t.Fatal("capture is not the exact legacy pending approval after three Review attempts")
	}
	schema, err := capturedReviewControlResponseSchema(t, path, state)
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(schema)) != legacyApprovalSchemaSHA {
		t.Fatalf("captured approval contract differs: %v", err)
	}
	if generation, err := reviewControlResponseSchemaType(schema); err != nil || generation != ReviewControlResponseV1 {
		t.Fatalf("capture did not retain the v1 approval contract: %q %v", generation, err)
	}
	resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
	if err != nil {
		t.Fatal(err)
	}
	graph, err := (Service{}).newStageGraph(resolution, initial.State.CapturedGraphIdentity)
	if err != nil {
		t.Fatal(err)
	}
	replay := waveRun{ctx: context.Background(), service: Service{}, writer: writer, reader: reader, runDir: dir, warnings: warnings, effects: capturedApprovalReplayWaveEffects{}, operatorEffects: ordinaryOperatorEffects{}, terminalEffects: ordinaryTerminalEffects{}, graph: &graph}
	stable := waveManagedSnapshot(t, dir)
	outcome, err := runStageEngine(replay, OperationDescription{})
	if err != nil || outcome.Kind != StageAwaitingOperator || !reflect.DeepEqual(stable, waveManagedSnapshot(t, dir)) {
		t.Fatalf("re-entering the capture did not leave it at the same pending decision: %v", err)
	}

	answerPath := writeStructuredCue(t, t.TempDir(), "captured-approval.yaml", pending.InteractionRef, map[string]any{"response_schema": ReviewControlResponseV1, "action": "approve_review", "candidate_ref": *candidate})
	answer, err := os.ReadFile(answerPath)
	if err != nil {
		t.Fatal(err)
	}
	header, err := decodeStrict[cueHeader](answer)
	if err != nil {
		t.Fatal(err)
	}
	cue, err := (Service{}).locateFreshOperatorCue(reader, initial, header)
	if err != nil || cue == nil {
		t.Fatalf("captured approval could not be located: %v", err)
	}
	binding, ok := cue.Description.Operator.(operatorAnswerBinding)
	if !ok {
		t.Fatal("captured approval has no decision binding")
	}
	cue.Answer, err = binding.prepareOperatorAnswer(reader, state, initial.State, header, answer)
	if err != nil || cue.Answer.Action != "approve_review" || !bytes.Equal(cue.Answer.Canonical, answer) || !reflect.DeepEqual(stable, waveManagedSnapshot(t, dir)) {
		t.Fatalf("capture did not admit the exact approval without writes: %v", err)
	}
	if _, err := (Service{}).publishPreparedOperatorCue(writer, reader, dir, warnings, state, *cue); err != nil {
		t.Fatal(err)
	}
	outcome, err = runStageEngine(replay, OperationDescription{})
	if err != nil || outcome.Kind != StageTerminal {
		t.Fatalf("approval did not finish the captured run: %v", err)
	}

	after := read()
	final := stateFromReducedRunLogV2(after.State)
	approval := final.ReviewControl.ApprovedReviewRecordRef
	if final.Terminal == nil || final.PendingInteraction != nil || approval == nil || final.ReviewControl.CompletedReviewRef != nil {
		t.Fatal("continued capture did not publish approval instead of factual completion")
	}
	record, _, err := readCurrentApprovedReviewV8(reader, after.State, *approval)
	answerRef := framingRecoveryRecordRef(answer)
	if err != nil || record.Outcome != "approved" || record.FinalCandidateRef != *candidate || record.ApprovalAnswerRef == nil || *record.ApprovalAnswerRef != answerRef {
		t.Fatalf("approved record lost the captured candidate or admitted answer: %v", err)
	}
	if !reflect.DeepEqual(state.AssignmentExecution, final.AssignmentExecution) || !reflect.DeepEqual(reviewStep(&state).Attempts, reviewStep(&final).Attempts) {
		t.Fatal("approval changed settled assignment or attempt identity")
	}
	for _, entry := range after.Entries[len(initial.Entries):] {
		switch entry.Kind {
		case "attempt_started", "call_authorized", "interaction_requested":
			t.Fatalf("approval replayed captured work: %s at sequence %d", entry.Kind, entry.Sequence)
		}
	}
	wire, err := os.ReadFile(filepath.Join(dir, store.RunLogV2Name))
	if err != nil || !bytes.HasPrefix(wire, capture.Log) {
		t.Fatalf("approval changed the original log prefix: %v", err)
	}
	updated, err := capturedReviewControlResponseSchema(t, path, final)
	if err != nil || !bytes.Equal(schema, updated) {
		t.Fatalf("approval changed the captured contract bytes: %v", err)
	}
	stable = waveManagedSnapshot(t, dir)
	outcome, err = runStageEngine(replay, OperationDescription{})
	if err != nil || outcome.Kind != StageTerminal || !reflect.DeepEqual(stable, waveManagedSnapshot(t, dir)) {
		t.Fatalf("repeat continuation changed the settled captured run: %v", err)
	}
}

func TestReviewApprovalCapturedFixtureIntegrityRefusal(t *testing.T) {
	corrupt := filepath.Join(t.TempDir(), "capture.json.gz")
	if _, err := loadLegacyReviewApprovalCapture(corrupt); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("absent corpus was not refused: %v", err)
	}
	raw, err := os.ReadFile(legacyApprovalCapturePath)
	if err != nil {
		t.Fatal(err)
	}
	raw[len(raw)-1] ^= 0xff
	if err := os.WriteFile(corrupt, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadLegacyReviewApprovalCapture(corrupt); err == nil {
		t.Fatal("changed corpus was accepted")
	}
}
