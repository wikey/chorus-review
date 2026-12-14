package run

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

type restoredCleanupObligation struct {
	attempt, step, target string
	sequence              int
	native                bool
	startSHA256           string
	request, assignment   store.ContentRef
	wave                  store.ContentRef
	resultProcess         store.ContentRef
	resultDiagnostic      string
}

// restoredCleanupAtAdmission retains every uncovered dispatch in entry order.
// Current producers disclose unknown cleanup in attempt diagnostics and guard
// wave closure with this snapshot and their live cleanup gate. Only those
// source-dominated closures cover exact earlier dispatches. Later repairs
// cannot discharge this writer's snapshot.
func restoredCleanupAtAdmission(entries []store.RunLogEntryV2) []restoredCleanupObligation {
	var pending []restoredCleanupObligation
	steps := map[store.ContentRef]string{}
	ambiguous := map[store.ContentRef]bool{}
	closed := map[string]struct {
		step       string
		sequence   int
		diagnostic string
		complete   bool
	}{}
	for _, entry := range entries {
		switch entry.Kind {
		case "call_authorized":
			step, _ := factString(entry, "step", false)
			if len(entry.Refs) == 3 {
				wave := entry.Refs[2]
				if prior := steps[wave]; prior != "" && prior != step {
					ambiguous[wave] = true
				}
				steps[wave] = step
			}
		case "attempt_started":
			id, _ := factString(entry, "attempt_id", false)
			step, _ := factString(entry, "step", false)
			target, _ := factString(entry, "target", false)
			_, native := entry.Facts["native_entry"]
			obligation := restoredCleanupObligation{attempt: id, step: step, target: target, sequence: entry.Sequence, native: native}
			if binding, ok := attemptResultBindingAtStart(entry); ok {
				obligation.startSHA256 = binding.StartSHA256
			}
			if len(entry.Refs) == 3 {
				obligation.request, obligation.assignment, obligation.wave = entry.Refs[0], entry.Refs[1], entry.Refs[2]
			}
			pending = append(pending, obligation)
		case "attempt_finished":
			id, _ := factString(entry, "attempt_id", false)
			step, _ := factString(entry, "step", false)
			diagnostic, err := factString(entry, "diagnostic", true)
			if err == nil {
				closed[id] = struct {
					step       string
					sequence   int
					diagnostic string
					complete   bool
				}{step, entry.Sequence, diagnostic, !strings.Contains(diagnostic, errCleanupCapacityUnestablished.Error())}
			}
		case "attempt_artifacts_recorded":
			id, _ := factString(entry, "attempt_id", false)
			step, _ := factString(entry, "step", false)
			closure := closed[id]
			if step == "" || closure.step != step || closure.sequence+1 != entry.Sequence {
				continue
			}
			if !closure.complete {
				encoded, _ := json.Marshal(entry.Facts["artifacts"])
				var artifacts []ArtifactRef
				if json.Unmarshal(encoded, &artifacts) != nil {
					continue
				}
				var process store.ContentRef
				count := 0
				for _, artifact := range artifacts {
					if artifact.ArtifactType == InferenceProcessArtifactV2 {
						for _, bound := range entry.Refs {
							if bound == artifact.Content {
								process = artifact.Content
								count++
							}
						}
					}
				}
				if count == 1 {
					for index := range pending {
						if pending[index].attempt == id && pending[index].step == step && pending[index].sequence < closure.sequence {
							pending[index].resultProcess = process
							pending[index].resultDiagnostic = closure.diagnostic
						}
					}
				}
				continue
			}
			retained := pending[:0]
			for _, obligation := range pending {
				if obligation.native || obligation.attempt != id || obligation.step != step || obligation.sequence >= entry.Sequence {
					retained = append(retained, obligation)
				}
			}
			pending = retained
		case "wave_recorded":
			wave, ok := cleanupClosureWave(entry)
			if !ok || ambiguous[wave] {
				continue
			}
			retained := pending[:0]
			for _, obligation := range pending {
				if obligation.native || obligation.wave != wave || obligation.step == "" || obligation.step != steps[wave] || obligation.sequence >= entry.Sequence {
					retained = append(retained, obligation)
				}
			}
			pending = retained
		}
	}
	return pending
}

// Result publication preserves semantic acceptance even when cleanup is unknown.
// Every attempt-finished producer records that uncertainty in its diagnostic.
// A current-source closure and its bound artifacts can cover one dispatch only
// when that producer has established the actual cleanup conjunction.
func cleanupResultDiagnostic(diagnostic string, observation inference.CleanupObservation) string {
	if observation.Established() {
		return diagnostic
	}
	if diagnostic != "" {
		diagnostic += "\n"
	}
	reason := observation.Reason
	if reason == "" {
		reason = "cleanup_observation_missing_or_invalid"
	}
	return diagnostic + errCleanupCapacityUnestablished.Error() + ": " + reason
}

func cleanupClosureWave(entry store.RunLogEntryV2) (store.ContentRef, bool) {
	if entry.Kind != "wave_recorded" || len(entry.Refs) != 1 {
		return store.ContentRef{}, false
	}
	encoded, err := json.Marshal(entry.Facts["wave"])
	if err != nil {
		return store.ContentRef{}, false
	}
	var row AssignmentWaveState
	if json.Unmarshal(encoded, &row) != nil || row.Status != "complete" || row.WaveRef == "" || row.ArtifactRef.BlobRef == "" || row.ArtifactRef != entry.Refs[0] {
		return store.ContentRef{}, false
	}
	return row.ArtifactRef, true
}

func (producer *runLogProducer) restoredCleanupError(reader *store.Store) error {
	return producer.restoredCleanupErrorFor(reader, false)
}

func (producer *runLogProducer) restoredCleanupErrorFor(reader *store.Store, nativeRiskChecked bool) error {
	var obligation restoredCleanupObligation
	found := false
	for _, pending := range producer.restoredCleanup {
		if pending.native {
			if nativeRiskChecked {
				continue
			}
			producer.resultMu.Lock()
			attempt := producer.state.Attempts[pending.attempt]
			covered := attempt.start != nil && attempt.start.Sequence == pending.sequence && nativeOrdinaryCoverage(producer.state.RunID, attempt)
			producer.resultMu.Unlock()
			if covered {
				continue
			}
		} else if producer.restoredPhysicalCoverage[pending.sequence] {
			continue
		}
		obligation, found = pending, true
		break
	}
	if !found {
		return nil
	}
	client := "unavailable (bound by recorded request)"
	if reader != nil {
		if envelope, err := readJSON[request.ExecutorRequestV8](reader, obligation.request); err == nil && envelope.Target.Client.ClientRef != "" {
			client = envelope.Target.Client.ClientRef
		}
	}
	return fmt.Errorf("%w: task=%q wave=%q attempt=%q client=%q target=%q request=%q start_sequence=%d reason=%q", errCleanupCapacityUnestablished, obligation.step, obligation.wave.BlobRef, obligation.attempt, client, obligation.target, obligation.request.BlobRef, obligation.sequence, "restored_cleanup_observation_unavailable")
}

// Only typed non-launch consumers may use this boundary. It never proves
// physical cleanup or waives a legacy obligation. The original attempt facts
// remain in the log when a semantic terminal result is recorded.
func (producer *runLogProducer) requireNativeNonLaunchBoundary(reader *store.Store) error {
	risks, _, err := nativeRetryRiskSnapshot(producer.state)
	if err != nil {
		return err
	}
	if len(risks) == 0 {
		return producer.restoredCleanupError(reader)
	}
	if producer.state.PendingAttemptArtifact != "" {
		return fmt.Errorf("%w: native result association is incomplete", errCleanupCapacityUnestablished)
	}
	for _, attempt := range producer.state.Attempts {
		if attempt.Status != "complete" || attempt.ClosedSequence <= 0 {
			return fmt.Errorf("%w: attempt is not semantically closed", errCleanupCapacityUnestablished)
		}
	}
	return producer.restoredCleanupErrorFor(reader, true)
}

func requireRestoredCleanup(writer *store.RunWriter, reader *store.Store, runDir string) error {
	producer, err := runLogProducerFor(writer, reader, runDir)
	if err != nil {
		return err
	}
	return producer.restoredCleanupError(reader)
}

type restoredCleanupContextKey struct{}
type restoredCleanupContext struct {
	producer *runLogProducer
	reader   *store.Store
}

func withRestoredCleanup(ctx context.Context, writer *store.RunWriter, reader *store.Store, runDir string) (context.Context, error) {
	producer, err := runLogProducerFor(writer, reader, runDir)
	if err != nil {
		return ctx, err
	}
	return context.WithValue(ctx, restoredCleanupContextKey{}, restoredCleanupContext{producer, reader}), nil
}

func requireRetryRestoredCleanup(producer *runLogProducer, reader *store.Store, gate *scopedRetryGate) error {
	if gate == nil {
		return producer.restoredCleanupError(reader)
	}
	if _, err := gate.checkRisk(producer.state); err != nil {
		return fmt.Errorf("%w: %w", errCleanupCapacityUnestablished, err)
	}
	return producer.restoredCleanupErrorFor(reader, true)
}

func requireOnwardRestoredCleanup(producer *runLogProducer, reader *store.Store, gate *nativeOnwardGate) error {
	if _, err := gate.checkRisk(producer.state); err != nil {
		return fmt.Errorf("%w: %w", errCleanupCapacityUnestablished, err)
	}
	return producer.restoredCleanupErrorFor(reader, true)
}

func restoredCleanupContextError(ctx context.Context) error {
	if restored, ok := ctx.Value(restoredCleanupContextKey{}).(restoredCleanupContext); ok {
		if onward, ok := ctx.Value(nativeOnwardGateKey{}).(*nativeOnwardGate); ok {
			return requireOnwardRestoredCleanup(restored.producer, restored.reader, onward)
		}
		gate, _ := ctx.Value(scopedRetryGateKey{}).(*scopedRetryGate)
		return requireRetryRestoredCleanup(restored.producer, restored.reader, gate)
	}
	return nil
}
