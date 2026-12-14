package run

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

// nativeScopedObservation has no source path or PID. After ingress the
// admitted fact is sufficient for readback; raw owner receipts are not read
// again or used as a second source of truth.
type nativeScopedObservation struct {
	Binding           inference.NativeOwnerBinding `json:"binding"`
	NonGroup          string                       `json:"non_group"`
	LiveMembers       int                          `json:"live_members"`
	Trigger           string                       `json:"trigger"`
	SampleNS          int64                        `json:"sample_ns"`
	SupervisionJoined bool                         `json:"supervision_joined"`
}

func (r nativeScopedObservation) matches(binding inference.NativeOwnerBinding) bool {
	if r.Binding != binding || !binding.Valid() || r.NonGroup != "unknown" || r.LiveMembers != 0 || r.SampleNS <= 0 {
		return false
	}
	switch r.Trigger {
	case "selected_exit", "execution_deadline", "controller_eof":
		return true
	}
	return false
}

func nativeScopeBinding(runID string, attempt ReducedLogAttempt) (inference.NativeOwnerBinding, bool) {
	if attempt.start == nil || attempt.native == nil || attempt.start.Sequence != attempt.native.sequence {
		return inference.NativeOwnerBinding{}, false
	}
	return (nativeAttemptLaunchBinding{runID: runID, nonce: attempt.native.nonce, dispatch: *attempt.start, assessment: attempt.native.assessment, catalog: attempt.native.catalog}).ownerBinding()
}

// This joins only admitted facts. It is an ordinary-advancement predicate,
// never the established cleanup predicate used by automatic fallback.
func nativeOrdinaryCoverage(runID string, attempt ReducedLogAttempt) bool {
	if attempt.native == nil || attempt.native.catalog && !attempt.native.catalogSubmissionBound {
		return false
	}
	binding, ok := nativeScopeBinding(runID, attempt)
	return ok && attempt.nativeScope != nil && attempt.nativeScope.matches(binding) && attempt.nativeScope.SupervisionJoined &&
		attempt.Status == "complete" && attempt.Outcome == "accepted" && attempt.Response != nil && attempt.nativeProcess.BlobRef != ""
}

func reduceNativeAttemptScope(state *ReducedRunLog, e store.RunLogEntryV2) error {
	if err := refCount(e, 0, 0); err != nil {
		return err
	}
	if len(e.Facts) != 2 {
		return errors.New("invalid native scope entry fields")
	}
	id, err := factString(e, "attempt_id", false)
	if err != nil {
		return err
	}
	attempt, ok := state.Attempts[id]
	if state.Status == "terminal" || !ok || attempt.nativeScope != nil || e.StepRef == nil || *e.StepRef != attempt.Step || e.StageRef == nil || *e.StageRef != state.Steps[attempt.Step].Stage {
		return errors.New("native scope lacks one current exact attempt without prior scope")
	}
	expected, ok := nativeScopeBinding(state.RunID, attempt)
	if !ok || e.Sequence <= expected.EntrySequence {
		return errors.New("native scope lacks preceding scoped entry")
	}
	value, err := fact(e, "scope")
	if err != nil {
		return err
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	var required map[string]json.RawMessage
	if err = json.Unmarshal(raw, &required); err != nil || len(required) != 6 {
		return errors.New("invalid native scope fact fields")
	}
	for _, key := range []string{"binding", "non_group", "live_members", "trigger", "sample_ns", "supervision_joined"} {
		if len(required[key]) == 0 || string(required[key]) == "null" {
			return errors.New("missing native scope fact field")
		}
	}
	var scope nativeScopedObservation
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&scope); err != nil || !scope.matches(expected) {
		return errors.New("native scope facts do not bind the exact admitted entry")
	}
	attempt.nativeScope = &scope
	state.Attempts[id] = attempt
	return nil
}

type nativeScopeAppendError struct{ error }

func (e nativeScopeAppendError) Unwrap() error { return e.error }

// Reopened scope entry is adoption of a new fact under the current writer.
// An already admitted fact needs no raw receipt, recipe probe or signal. It
// still depends on readable captured result objects before another effect.
func observeReopenedNativeScopes(ctx context.Context, writer *store.RunWriter, reader *store.Store, runDir string, at time.Time) error {
	producer, err := runLogProducerFor(writer, reader, runDir)
	if err != nil {
		return err
	}
	for _, pending := range producer.restoredCleanup {
		if !pending.native {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		attempt := producer.state.Attempts[pending.attempt]
		if nativeOrdinaryCoverage(producer.state.RunID, attempt) {
			for _, ref := range []store.ContentRef{*attempt.Response, attempt.nativeProcess} {
				if _, err := reader.ReadBlob(ref); err != nil {
					return fmt.Errorf("read captured native result authority: %w", err)
				}
			}
			if err := writer.SyncReopenedAuthority(); err != nil {
				return err
			}
			continue
		}
		if attempt.nativeScope != nil || producer.state.PendingAttemptArtifact != "" || producer.state.Status == "terminal" {
			continue
		}
		if _, ok := nativeScopeBinding(producer.state.RunID, attempt); !ok {
			continue
		}
		envelope, err := readJSON[request.ExecutorRequestV8](reader, pending.request)
		if err != nil || envelope.RequestSchema != request.ExecutorRequestSchemaV8 || envelope.Target.TargetRef != pending.target || envelope.Target.Client.ClientRef == "" || envelope.Target.Client.ClientRef != envelope.Target.ClientRef {
			continue
		}
		if err := writer.SyncReopenedAuthority(); err != nil {
			return err
		}
		_, err = admitPreparedNativeScope(writer, reader, runDir, at, pending.attempt, envelope.Target.Client.ClientRef)
		var appendErr nativeScopeAppendError
		if errors.As(err, &appendErr) {
			return err
		}
		// Missing or mismatched readback is an uncovered entry. It does not
		// justify interpreting the attempt as a non-start or losing its result.
	}
	return nil
}

type nativeReceiptAdopter func(string, inference.NativeOwnerBinding, string) (inference.NativeOwnerReceipt, error)

// admitPreparedNativeScope runs on the ordered writer path after the exact
// start. It consumes a bound receipt once and keeps the legacy cleanup
// predicate untouched. Only the admitted typed outcome returns to callers.
func admitPreparedNativeScope(writer *store.RunWriter, reader *store.Store, runDir string, at time.Time, attemptID, clientRef string) (nativeScopedObservation, error) {
	return admitNativeScopeWith(writer, reader, runDir, at, attemptID, clientRef, nil, inference.AdoptNativeOwnerReceipt)
}

func admitLiveNativeScope(writer *store.RunWriter, reader *store.Store, runDir string, at time.Time, live *nativeDispatchPreparation) (nativeScopedObservation, error) {
	if live == nil || !live.binding.Valid() {
		return nativeScopedObservation{}, errors.New("native supervision lacks its exact live dispatch")
	}
	return admitNativeScopeWith(writer, reader, runDir, at, live.attempt, live.client, live, inference.AdoptNativeOwnerReceipt)
}

func admitPreparedNativeScopeWith(writer *store.RunWriter, reader *store.Store, runDir string, at time.Time, attemptID, clientRef string, adopt nativeReceiptAdopter) (nativeScopedObservation, error) {
	return admitNativeScopeWith(writer, reader, runDir, at, attemptID, clientRef, nil, adopt)
}

func admitNativeScopeWith(writer *store.RunWriter, reader *store.Store, runDir string, at time.Time, attemptID, clientRef string, live *nativeDispatchPreparation, adopt nativeReceiptAdopter) (nativeScopedObservation, error) {
	var none nativeScopedObservation
	producer, err := runLogProducerFor(writer, reader, runDir)
	if err != nil {
		return none, err
	}
	attempt, ok := producer.state.Attempts[attemptID]
	if !ok {
		return none, errors.New("no admitted native attempt for receipt")
	}
	binding, ok := nativeScopeBinding(producer.state.RunID, attempt)
	if !ok || (live != nil && live.binding != binding) {
		return none, errors.New("missing exact owner receipt coordinates")
	}
	if attempt.nativeScope != nil {
		return *attempt.nativeScope, nil
	}
	if adopt == nil || clientRef == "" {
		return none, errors.New("missing exact owner receipt coordinates")
	}
	evidence := filepath.Join(reader.AttemptRoot(), "attempt-"+binding.AttemptNonce, "evidence")
	receipt, err := adopt(evidence, binding, clientRef)
	if err != nil {
		return none, err
	}
	if receipt.Binding == nil || receipt.AttemptID != binding.AttemptNonce || receipt.ClientRef != clientRef {
		return none, errors.New("native receipt lacks expected attempt and client")
	}
	scope := nativeScopedObservation{Binding: *receipt.Binding, NonGroup: receipt.NonGroup, LiveMembers: receipt.LiveMembers, Trigger: receipt.Trigger, SampleNS: receipt.SampleNS, SupervisionJoined: live != nil && live.supervisionJoined}
	if !scope.matches(binding) {
		return none, errors.New("native receipt does not establish the live scope")
	}
	stage := producer.state.Steps[attempt.Step].Stage
	if err := appendAdmittedRunLogV2(writer, reader, runDir, at, "attempt_scope_observed", &stage, &attempt.Step, []store.ContentRef{}, map[string]any{"attempt_id": attemptID, "scope": scope}); err != nil {
		return none, nativeScopeAppendError{err}
	}
	return *producer.state.Attempts[attemptID].nativeScope, nil
}
