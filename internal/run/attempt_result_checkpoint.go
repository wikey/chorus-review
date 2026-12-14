package run

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/store"
)

const attemptResultCheckpointSchema = "chorus-review.attempt-result-checkpoint.v1"

type attemptResultBinding struct {
	StartSHA256 string           `json:"start_sha256"`
	Sequence    int              `json:"start_sequence"`
	Attempt     string           `json:"attempt_id"`
	Step        string           `json:"step"`
	Target      string           `json:"target"`
	Request     store.ContentRef `json:"request"`
	Assignment  store.ContentRef `json:"assignment"`
	Wave        store.ContentRef `json:"wave"`
}

type attemptResultCheckpoint struct {
	Schema   string               `json:"result_schema"`
	Dispatch attemptResultBinding `json:"dispatch"`
	Nonce    string               `json:"attempt_nonce"`
	Process  store.ContentRef     `json:"process"`
}

const invocationNotEnteredResultSchema = "chorus-review.invocation-not-entered-result.v1"

// This ordinary dispatch outcome is produced only at returns before invocation.
// No runner preparation, nonce directory or client resource exists on that path.
type invocationNotEnteredResult struct {
	Schema   string               `json:"result_schema"`
	Dispatch attemptResultBinding `json:"dispatch"`
}

func attemptResultBindingAtStart(entry store.RunLogEntryV2) (attemptResultBinding, bool) {
	if entry.Kind != "attempt_started" || entry.Sequence < 1 || len(entry.Refs) != 3 {
		return attemptResultBinding{}, false
	}
	attempt, _ := factString(entry, "attempt_id", false)
	step, _ := factString(entry, "step", false)
	target, _ := factString(entry, "target", false)
	if attempt == "" || step == "" || target == "" {
		return attemptResultBinding{}, false
	}
	encoded, err := json.Marshal(entry)
	if err != nil {
		return attemptResultBinding{}, false
	}
	digest := sha256.Sum256(encoded)
	return attemptResultBinding{hex.EncodeToString(digest[:]), entry.Sequence, attempt, step, target, entry.Refs[0], entry.Refs[1], entry.Refs[2]}, true
}

// Workers capture only the exact still-running dispatch. The short lock also
// protects this read from the controller advancing its writer-local projection.
func (producer *runLogProducer) attemptResultBinding(base string, ref store.ContentRef, target string) (attemptResultBinding, bool) {
	return producer.selectAttemptResultBinding(func(binding attemptResultBinding) bool {
		return binding.Request == ref && binding.Target == target && (binding.Attempt == base || strings.HasPrefix(binding.Attempt, base+":dispatch-"))
	})
}

func (producer *runLogProducer) selectAttemptResultBinding(matches func(attemptResultBinding) bool) (attemptResultBinding, bool) {
	producer.resultMu.Lock()
	defer producer.resultMu.Unlock()
	var found attemptResultBinding
	for id, binding := range producer.resultBindings {
		attempt := producer.state.Attempts[id]
		if id != binding.Attempt || attempt.Status != "running" || attempt.Request == nil || *attempt.Request != binding.Request || attempt.Step != binding.Step || attempt.Target != binding.Target || attempt.Assignment != binding.Assignment || attempt.Wave != binding.Wave || !matches(binding) {
			continue
		}
		if found.Sequence != 0 {
			return attemptResultBinding{}, false
		}
		found = binding
	}
	return found, found.Sequence != 0
}

func attemptResultCheckpointPath(reader *store.Store, binding attemptResultBinding) (string, bool) {
	digest, err := hex.DecodeString(binding.StartSHA256)
	if reader == nil || err != nil || len(digest) != sha256.Size || strings.ToLower(binding.StartSHA256) != binding.StartSHA256 || binding.Sequence < 1 || binding.Attempt == "" || binding.Step == "" || binding.Target == "" || binding.Request.BlobRef == "" || binding.Assignment.BlobRef == "" || binding.Wave.BlobRef == "" {
		return "", false
	}
	return filepath.Join(reader.AttemptRoot(), "completed-results", binding.StartSHA256+".json"), true
}

// This is an ordinary process-result checkpoint, not a stored observation or
// ownership lifecycle. Its publisher must first establish every live runner
// obligation. The exact admitted start fixes its address, so reopen neither
// scans unreferenced blobs nor treats semantic acceptance as physical proof.
func publishAttemptResultCheckpoint(ctx context.Context, reader *store.Store, base string, target catalog.ResolvedTarget, canonical []byte, result inference.AttemptResultV2, process store.ContentRef) error {
	if !result.Cleanup.Established() || !result.Evidence.Cleanup.Clean || result.Attempt.Nonce == "" || result.Cleanup.AttemptID != result.Attempt.Nonce || result.Cleanup.ClientRef != target.Client.ClientRef {
		return nil
	}
	captured, ok := ctx.Value(restoredCleanupContextKey{}).(restoredCleanupContext)
	if !ok || captured.producer == nil {
		return nil
	}
	digest := sha256.Sum256(canonical)
	ref := store.ContentRef{BlobRef: "sha256:" + hex.EncodeToString(digest[:]), ByteLength: int64(len(canonical))}
	binding, ok := captured.producer.attemptResultBinding(base, ref, target.TargetRef)
	if !ok {
		return nil
	}
	checkpoint := attemptResultCheckpoint{attemptResultCheckpointSchema, binding, result.Attempt.Nonce, process}
	return writeAttemptResultCheckpoint(reader, checkpoint)
}

// These publishers belong at source-local returns that never entered the
// invocation function, not at consumers of a returned Skipped/Launched flag.
func publishInvocationNotEntered(ctx context.Context, base string, ref store.ContentRef, target string) error {
	if native, ok := ctx.Value(nativeDispatchPreparationKey{}).(*nativeDispatchPreparation); ok && native != nil && !native.binding.Valid() {
		// Deferred native preparation did not create a dispatch identity.
		return nil
	}
	captured, ok := ctx.Value(restoredCleanupContextKey{}).(restoredCleanupContext)
	if !ok || captured.producer == nil {
		return nil
	}
	binding, ok := captured.producer.attemptResultBinding(base, ref, target)
	if !ok {
		return errors.New("invocation-not-entered result has no unique current dispatch")
	}
	return writeAttemptResultValue(captured.reader, binding, invocationNotEnteredResult{invocationNotEnteredResultSchema, binding})
}

func publishPlannedInvocationNotEntered(ctx context.Context, call ParallelPlannedCallV1, wave store.ContentRef) error {
	captured, ok := ctx.Value(restoredCleanupContextKey{}).(restoredCleanupContext)
	if !ok || captured.producer == nil {
		return nil
	}
	binding, ok := captured.producer.selectAttemptResultBinding(func(binding attemptResultBinding) bool {
		return binding.Assignment == call.AssignmentRef && binding.Wave == wave
	})
	if !ok {
		return errors.New("invocation-not-entered result has no unique planned dispatch")
	}
	return writeAttemptResultValue(captured.reader, binding, invocationNotEnteredResult{invocationNotEnteredResultSchema, binding})
}

func writeAttemptResultCheckpoint(reader *store.Store, checkpoint attemptResultCheckpoint) error {
	return writeAttemptResultValue(reader, checkpoint.Dispatch, checkpoint)
}

func writeAttemptResultValue(reader *store.Store, binding attemptResultBinding, value any) error {
	path, ok := attemptResultCheckpointPath(reader, binding)
	if !ok {
		return errors.New("attempt result checkpoint has no exact dispatch")
	}
	dir := filepath.Dir(path)
	if !restoredCleanupDirectorySafe(dir) {
		return errors.New("attempt result checkpoint directory is unsafe")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return err
	}
	encoded = append(encoded, '\n')
	if len(encoded) > store.MaxRunLogEntryBytes {
		return errors.New("attempt result checkpoint exceeds the run entry bound")
	}
	file, err := os.CreateTemp(dir, ".result-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(encoded)
	if writeErr == nil {
		writeErr = file.Chmod(0400)
	}
	if writeErr == nil {
		writeErr = file.Sync()
	}
	closeErr := file.Close()
	if err = errors.Join(writeErr, closeErr); err != nil {
		return err
	}
	// Linking a synced private file publishes it atomically without replacing
	// an earlier dispatch result, even if a writer repeats this operation.
	if err = os.Link(file.Name(), path); err != nil {
		return err
	}
	parent, err := os.Open(dir)
	if err != nil {
		return err
	}
	err = parent.Sync()
	return errors.Join(err, parent.Close())
}

func readAttemptResultCheckpoint(reader *store.Store, binding attemptResultBinding) (attemptResultCheckpoint, bool) {
	checkpoint, notEntered, ok := readAttemptCompletionResult(reader, binding)
	return checkpoint, ok && !notEntered
}

func readAttemptCompletionResult(reader *store.Store, binding attemptResultBinding) (attemptResultCheckpoint, bool, bool) {
	path, ok := attemptResultCheckpointPath(reader, binding)
	if !ok || !restoredCleanupDirectorySafe(filepath.Dir(path)) {
		return attemptResultCheckpoint{}, false, false
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > store.MaxRunLogEntryBytes {
		return attemptResultCheckpoint{}, false, false
	}
	file, err := os.Open(path)
	if err != nil {
		return attemptResultCheckpoint{}, false, false
	}
	encoded, readErr := io.ReadAll(io.LimitReader(file, store.MaxRunLogEntryBytes+1))
	closeErr := file.Close()
	if readErr != nil || closeErr != nil || len(encoded) > store.MaxRunLogEntryBytes {
		return attemptResultCheckpoint{}, false, false
	}
	var kind struct {
		Schema string `json:"result_schema"`
	}
	if json.Unmarshal(encoded, &kind) != nil {
		return attemptResultCheckpoint{}, false, false
	}
	// Canonical values reject mixed forms, duplicate/unknown keys, trailing
	// values and partial writes while preserving existing process-v1 bytes.
	if kind.Schema == invocationNotEnteredResultSchema {
		var result invocationNotEnteredResult
		if json.Unmarshal(encoded, &result) != nil || result.Dispatch != binding {
			return attemptResultCheckpoint{}, false, false
		}
		canonical, err := json.Marshal(result)
		return attemptResultCheckpoint{}, true, err == nil && bytes.Equal(encoded, append(canonical, '\n'))
	}
	var checkpoint attemptResultCheckpoint
	if json.Unmarshal(encoded, &checkpoint) != nil || checkpoint.Schema != attemptResultCheckpointSchema || checkpoint.Dispatch != binding {
		return attemptResultCheckpoint{}, false, false
	}
	canonical, err := json.Marshal(checkpoint)
	if err != nil || !bytes.Equal(encoded, append(canonical, '\n')) {
		return attemptResultCheckpoint{}, false, false
	}
	return checkpoint, false, true
}

func attemptResultReobservationAllowed(ctx context.Context) bool {
	deadline, bounded := ctx.Deadline()
	return ctx.Err() == nil && (!bounded || time.Now().Before(deadline))
}

// The checkpoint proves the earlier source-owned joins within their original
// bound. This writer still performs its own actual directory cleanup. Coverage
// is private to this writer and is lost again if it dies before closure.
func (producer *runLogProducer) observeAttemptResultCheckpoints(ctx context.Context, reader *store.Store) {
	for _, obligation := range producer.restoredCleanup {
		if obligation.native || producer.restoredPhysicalCoverage[obligation.sequence] || !attemptResultReobservationAllowed(ctx) {
			continue
		}
		binding := attemptResultBinding{obligation.startSHA256, obligation.sequence, obligation.attempt, obligation.step, obligation.target, obligation.request, obligation.assignment, obligation.wave}
		checkpoint, notEntered, ok := readAttemptCompletionResult(reader, binding)
		if !ok {
			continue
		}
		if notEntered {
			if attemptResultReobservationAllowed(ctx) {
				if producer.restoredPhysicalCoverage == nil {
					producer.restoredPhysicalCoverage = map[int]bool{}
				}
				producer.restoredPhysicalCoverage[binding.Sequence] = true
			}
			continue
		}
		// Publication bound this record to the exact admitted start. A result
		// publication repair need not rehydrate its deleted semantic request.
		process, err := readJSON[inferenceProcessRecordV2](reader, checkpoint.Process)
		if err != nil || process.Schema != InferenceProcessArtifactV2 || process.Nonce != checkpoint.Nonce || !process.Evidence.Cleanup.Clean {
			continue
		}
		nonce, err := hex.DecodeString(checkpoint.Nonce)
		if err != nil || len(nonce) != 16 || strings.ToLower(checkpoint.Nonce) != checkpoint.Nonce {
			continue
		}
		work := filepath.Join(reader.AttemptRoot(), "attempt-"+checkpoint.Nonce, "client-work")
		if !restoredCleanupDirectorySafe(work) || !attemptResultReobservationAllowed(ctx) {
			continue
		}
		if cleanup := inference.CleanupWorkDirV2(work, nil); !cleanup.Clean || !attemptResultReobservationAllowed(ctx) {
			continue
		}
		if producer.restoredPhysicalCoverage == nil {
			producer.restoredPhysicalCoverage = map[int]bool{}
		}
		producer.restoredPhysicalCoverage[binding.Sequence] = true
	}
}
