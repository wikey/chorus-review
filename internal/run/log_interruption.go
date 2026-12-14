package run

import (
	"encoding/json"
	"errors"
	"sort"
	"time"

	"github.com/wikey/chorus-review/internal/store"
)

// RecordInterruptedRunLogV2 is called by the next opener while it owns the run
// writer lock. It resolves each recorded dispatch lacking a terminal attempt;
// neither provider inference nor operator choice is replayed.
func RecordInterruptedRunLogV2(writer *store.RunWriter, storage *store.Store, runDir string, at time.Time) error {
	if writer == nil || storage == nil {
		return errors.New("interruption recording requires writer and store")
	}
	producer, err := runLogProducerFor(writer, storage, runDir)
	if err != nil {
		return err
	}
	ids := make([]string, 0)
	for id, attempt := range producer.state.Attempts {
		if attempt.Status == "running" {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	for _, id := range ids {
		attempt := producer.state.Attempts[id]
		facts, err := json.Marshal(map[string]any{"step": attempt.Step, "attempt_id": id, "artifact_capture": "none"})
		if err != nil {
			return err
		}
		step := attempt.Step
		entry, err := store.NewRunLogEntryV2(producer.state.LastSequence+1, at, "process_interrupted", &step, nil, []store.ContentRef{}, facts, "")
		if err != nil {
			return err
		}
		if err := producer.append(writer, entry); err != nil {
			return err
		}
	}
	return nil
}
