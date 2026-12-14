package run

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

// These synthetic results exercise association and storage, not physical joins.
// The real finite-client and native death witnesses own physical evidence.
type attemptResultCheckpointTest struct {
	reader     *store.Store
	producer   *runLogProducer
	ctx        context.Context
	binding    attemptResultBinding
	checkpoint attemptResultCheckpoint
	canonical  []byte
	target     catalog.ResolvedTarget
	result     inference.AttemptResultV2
	pending    []restoredCleanupObligation
	work       string
}

func newAttemptResultCheckpointTest(t *testing.T, attemptIDs ...string) attemptResultCheckpointTest {
	t.Helper()
	attemptID := "attempt-one"
	if len(attemptIDs) > 0 {
		attemptID = attemptIDs[0]
	}
	reader, _, err := store.OpenWriter(filepath.Join(t.TempDir(), "storage"))
	if err != nil {
		t.Fatal(err)
	}
	client := filepath.Join(t.TempDir(), "unlaunched-client")
	if err := os.WriteFile(client, []byte("#!/bin/sh\nexit 99\n"), 0400); err != nil {
		t.Fatal(err)
	}
	controls := map[string]any{}
	profile := inference.LaunchProfile{ClientRef: "client", WiringKind: inference.WiringMCPStdio, ClientExecutablePath: client, ClientDeclaredControls: &controls, Limits: inference.Limits{TimeoutMS: 1000, TermGraceMS: 20, MaxStdoutBytes: 4096, MaxStderrBytes: 4096}}
	profileSHA, err := inference.ProfileDigest(profile)
	if err != nil {
		t.Fatal(err)
	}
	target := catalog.ResolvedTarget{TargetRef: "target", ClientRef: "client", WiringKind: inference.WiringMCPStdio, ClientProfileSHA256: profileSHA, Client: profile}
	schema, err := reader.PutBlob([]byte("{}"))
	if err != nil {
		t.Fatal(err)
	}
	envelope := request.ExecutorRequestV8{RequestSchema: request.ExecutorRequestSchemaV8, Target: target, ResponseContract: request.ResponseContract{SHA256: schema.BlobRef, GenerationProjection: &request.GenerationProjection{GenerationSchema: []byte("{}"), GenerationSchemaSHA256: schema.BlobRef}}}
	canonical, _ := json.Marshal(envelope)
	requestRef, err := reader.PutBlob(canonical)
	if err != nil {
		t.Fatal(err)
	}
	assignment, err := reader.PutBlob([]byte("assignment"))
	if err != nil {
		t.Fatal(err)
	}
	wave, err := reader.PutBlob([]byte("wave"))
	if err != nil {
		t.Fatal(err)
	}
	entry := store.RunLogEntryV2{LogSchema: store.RunLogSchemaV2, Sequence: 7, ObservedAt: "2026-10-21T00:00:00.000000Z", Kind: "attempt_started", Refs: []store.ContentRef{requestRef, assignment, wave}, Facts: map[string]any{"step": "review", "attempt_id": attemptID, "target": "target"}}
	binding, ok := attemptResultBindingAtStart(entry)
	if !ok {
		t.Fatal("synthetic start has no binding")
	}
	producer := &runLogProducer{state: ReducedRunLog{Attempts: map[string]ReducedLogAttempt{binding.Attempt: {Step: binding.Step, Target: binding.Target, Status: "running", Request: &requestRef, Assignment: assignment, Wave: wave}}}, resultBindings: map[string]attemptResultBinding{binding.Attempt: binding}}
	nonce := strings.Repeat("a", 32)
	profileEvidence, err := inference.EvidenceForV2(profile, profileSHA)
	if err != nil {
		t.Fatal(err)
	}
	evidence := inference.AttemptEvidenceV2{Profile: profileEvidence, Cleanup: inference.CleanupResult{Clean: true}}
	process, err := putJSON(reader, inferenceProcessRecordV2{Schema: InferenceProcessArtifactV2, Nonce: nonce, Evidence: evidence, Process: &inference.ProcessResultV2{Started: true}})
	if err != nil {
		t.Fatal(err)
	}
	result := inference.AttemptResultV2{Attempt: inference.Attempt{Nonce: nonce}, Evidence: evidence, Cleanup: inference.CleanupObservation{State: inference.CleanupComplete, AttemptID: nonce, ClientRef: "client", Reason: "synthetic_test_only"}}
	work := filepath.Join(reader.AttemptRoot(), "attempt-"+nonce, "client-work")
	if err := os.MkdirAll(work, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "retained"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	ctx := context.WithValue(context.Background(), restoredCleanupContextKey{}, restoredCleanupContext{producer, reader})
	return attemptResultCheckpointTest{reader, producer, ctx, binding, attemptResultCheckpoint{attemptResultCheckpointSchema, binding, nonce, process}, canonical, target, result, restoredCleanupAtAdmission([]store.RunLogEntryV2{entry}), work}
}

func TestAttemptResultCheckpointPublication(t *testing.T) {
	for _, state := range []inference.CleanupState{inference.CleanupUnknown, inference.CleanupActive, inference.CleanupComplete} {
		t.Run(map[inference.CleanupState]string{inference.CleanupUnknown: "unknown", inference.CleanupActive: "active", inference.CleanupComplete: "complete"}[state], func(t *testing.T) {
			f := newAttemptResultCheckpointTest(t)
			f.result.Cleanup.State = state
			if err := publishAttemptResultCheckpoint(f.ctx, f.reader, f.binding.Attempt, f.target, f.canonical, f.result, f.checkpoint.Process); err != nil {
				t.Fatal(err)
			}
			_, exists := readAttemptResultCheckpoint(f.reader, f.binding)
			if exists != (state == inference.CleanupComplete) {
				t.Fatal("unknown or active semantic result manufactured a completion checkpoint")
			}
		})
	}
	for _, field := range []string{"attempt", "client", "request", "target", "closed", "ambiguous"} {
		t.Run(field, func(t *testing.T) {
			f := newAttemptResultCheckpointTest(t)
			switch field {
			case "attempt":
				f.result.Cleanup.AttemptID = "foreign"
			case "client":
				f.result.Cleanup.ClientRef = "foreign"
			case "request":
				f.canonical = []byte("foreign")
			case "target":
				f.target.TargetRef = "foreign"
			case "closed":
				a := f.producer.state.Attempts[f.binding.Attempt]
				a.Status = "closed"
				f.producer.state.Attempts[f.binding.Attempt] = a
			case "ambiguous":
				b := f.binding
				b.Attempt += ":dispatch-000002"
				b.Sequence++
				f.producer.resultBindings[b.Attempt] = b
				f.producer.state.Attempts[b.Attempt] = f.producer.state.Attempts[f.binding.Attempt]
			}
			if err := publishAttemptResultCheckpoint(f.ctx, f.reader, f.binding.Attempt, f.target, f.canonical, f.result, f.checkpoint.Process); err != nil {
				t.Fatal(err)
			}
			if _, ok := readAttemptResultCheckpoint(f.reader, f.binding); ok {
				t.Fatal("foreign/ambiguous dispatch acquired a checkpoint")
			}
		})
	}
}

func TestAttemptResultCheckpointReobservation(t *testing.T) {
	f := newAttemptResultCheckpointTest(t)
	// A fully joined result has no client-created contents left. Keep an
	// empty directory here to exercise a new removal, then repeat absence.
	if err := os.Remove(filepath.Join(f.work, "retained")); err != nil {
		t.Fatal(err)
	}
	if err := writeAttemptResultCheckpoint(f.reader, f.checkpoint); err != nil {
		t.Fatal(err)
	}
	if err := writeAttemptResultCheckpoint(f.reader, f.checkpoint); !errors.Is(err, os.ErrExist) {
		t.Fatalf("immutable checkpoint replaced: %v", err)
	}
	for iteration := 0; iteration < 2; iteration++ {
		producer := &runLogProducer{restoredCleanup: append([]restoredCleanupObligation{}, f.pending...)}
		if producer.restoredCleanupError(nil) == nil {
			t.Fatal("fresh writer inherited coverage")
		}
		producer.observeAttemptResultCheckpoints(context.Background(), f.reader)
		if producer.restoredCleanupError(nil) != nil || !reflect.DeepEqual(producer.restoredCleanup, f.pending) {
			checkpoint, found := readAttemptResultCheckpoint(f.reader, f.binding)
			envelope, requestErr := readJSON[request.ExecutorRequestV8](f.reader, f.binding.Request)
			process, processErr := readJSON[inferenceProcessRecordV2](f.reader, f.checkpoint.Process)
			t.Fatalf("exact reobservation failed: coverage=%v unchanged=%v checkpoint=%v/%+v request=%v target=%+v process=%v/%+v", producer.restoredPhysicalCoverage, reflect.DeepEqual(producer.restoredCleanup, f.pending), found, checkpoint, requestErr, envelope.Target, processErr, process)
		}
		if _, err := os.Stat(f.work); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("reobservation did not perform actual cleanup")
		}
	}
	if _, err := f.reader.ReadBlob(f.checkpoint.Process); err != nil {
		t.Fatal("physical cleanup removed ordinary process evidence")
	}
}

// This execution observes the runner refusing the actual non-executable file.
// It proves no client launched and preparation cleanup ran, not client joins.
func TestAttemptResultCheckpointUnlaunched(t *testing.T) {
	f := newAttemptResultCheckpointTest(t)
	var envelope request.ExecutorRequestV8
	if err := json.Unmarshal(f.canonical, &envelope); err != nil {
		t.Fatal(err)
	}
	result, ref, err := dispatchInferenceAttemptV2(f.ctx, f.reader, f.target, envelope, f.canonical, BundleBindingV1{}, f.binding.Attempt)
	if err != nil || result.Process != nil || result.Evidence.Marker || result.Outcome != inference.OutcomeLaunchRefused || !result.Cleanup.Established() || result.Cleanup.Reason != "client_not_launched" || !result.Evidence.Cleanup.Clean {
		t.Fatalf("actual unlaunched boundary was not established: %+v %v", result, err)
	}
	checkpoint, ok := readAttemptResultCheckpoint(f.reader, f.binding)
	if !ok || checkpoint.Process != ref || checkpoint.Nonce != result.Attempt.Nonce {
		t.Fatal("known no-launch result lost exact checkpoint association")
	}
	requestPath, err := f.reader.BlobPath(f.binding.Request)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(requestPath); err != nil {
		t.Fatal(err)
	}
	producer := &runLogProducer{restoredCleanup: f.pending}
	producer.observeAttemptResultCheckpoints(context.Background(), f.reader)
	if producer.restoredCleanupError(nil) != nil {
		t.Fatal("known zero launched work remained occupied after actual reobservation")
	}
	if _, err := os.Stat(filepath.Join(f.work, "retained")); err != nil {
		t.Fatal("no-launch checkpoint touched a foreign nonce directory")
	}
}

func TestAttemptResultCheckpointRejectsInvalid(t *testing.T) {
	for _, edit := range []string{"digest", "sequence", "attempt", "step", "target", "request", "assignment", "wave", "nonce", "process", "torn", "duplicate", "unknown-key", "trailing", "oversize", "symlink"} {
		t.Run(edit, func(t *testing.T) {
			f := newAttemptResultCheckpointTest(t)
			c := f.checkpoint
			switch edit {
			case "digest":
				c.Dispatch.StartSHA256 = strings.Repeat("b", 64)
			case "sequence":
				c.Dispatch.Sequence++
			case "attempt":
				c.Dispatch.Attempt = "foreign"
			case "step":
				c.Dispatch.Step = "foreign"
			case "target":
				c.Dispatch.Target = "foreign"
			case "request":
				c.Dispatch.Request = c.Dispatch.Assignment
			case "assignment":
				c.Dispatch.Assignment = c.Dispatch.Request
			case "wave":
				c.Dispatch.Wave = c.Dispatch.Request
			case "nonce":
				c.Nonce = strings.Repeat("b", 32)
			case "process":
				c.Process = c.Dispatch.Request
			}
			encoded, _ := json.Marshal(c)
			encoded = append(encoded, '\n')
			switch edit {
			case "torn":
				encoded = encoded[:len(encoded)/2]
			case "duplicate":
				encoded = append([]byte(`{"result_schema":"foreign",`), encoded[1:]...)
			case "unknown-key":
				encoded = append([]byte(`{"foreign":true,`), encoded[1:]...)
			case "trailing":
				encoded = append(encoded, []byte("{}")...)
			case "oversize":
				encoded = []byte(strings.Repeat(" ", store.MaxRunLogEntryBytes+1))
			}
			path, _ := attemptResultCheckpointPath(f.reader, f.binding)
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if edit == "symlink" {
				other := filepath.Join(t.TempDir(), "result")
				if err := os.WriteFile(other, encoded, 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(other, path); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(path, encoded, 0600); err != nil {
				t.Fatal(err)
			}
			producer := &runLogProducer{restoredCleanup: f.pending}
			producer.observeAttemptResultCheckpoints(context.Background(), f.reader)
			if producer.restoredCleanupError(nil) == nil {
				t.Fatal("invalid checkpoint released a physical obligation")
			}
			if _, err := os.Stat(filepath.Join(f.work, "retained")); err != nil {
				t.Fatal("invalid checkpoint permitted cleanup")
			}
		})
	}
}

func TestAttemptResultCheckpointCallerBound(t *testing.T) {
	for _, expired := range []bool{false, true} {
		f := newAttemptResultCheckpointTest(t)
		if err := writeAttemptResultCheckpoint(f.reader, f.checkpoint); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		if expired {
			cancel()
			ctx, cancel = context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
		} else {
			cancel()
		}
		producer := &runLogProducer{restoredCleanup: f.pending}
		producer.observeAttemptResultCheckpoints(ctx, f.reader)
		cancel()
		if producer.restoredCleanupError(nil) == nil {
			t.Fatal("cancelled/expired caller acquired new physical coverage")
		}
		if _, err := os.Stat(filepath.Join(f.work, "retained")); err != nil {
			t.Fatal("cancelled/expired caller performed directory cleanup")
		}
	}
}
