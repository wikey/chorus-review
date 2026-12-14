package run

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/store"
)

func TestReopenedProducerEffect057(t *testing.T) {
	const runID = "57000000-0000-4000-8000-000000000006"
	for _, tc := range []string{"success", "stale_answer", "reference_substitution", "log_substitution"} {
		t.Run(tc, func(t *testing.T) {
			base := t.TempDir()
			s, _, err := store.OpenWriter(filepath.Join(base, "runs"))
			if err != nil {
				t.Fatal(err)
			}
			fresh, dir, err := createRunFixture(s, runID)
			if err != nil {
				t.Fatal(err)
			}
			defer fresh.Close()
			bound, err := s.BoundRun(dir)
			if err != nil {
				t.Fatal(err)
			}
			configuration, err := bound.PutBlob([]byte(`{"configuration_resolution_schema":"chorus-review.configuration-resolution.v8"}`))
			if err != nil {
				t.Fatal(err)
			}
			// This test consumes the reducer's recorded choice. This opaque
			// operand has no answer schema, so a second admission cannot pass.
			opaque := []byte("retained opaque answer input")
			answer, err := bound.PutBlob(opaque)
			if err != nil {
				t.Fatal(err)
			}
			stage := "review"
			entries := []store.RunLogEntryV2{
				reducedTestEntry(t, 1, "run_created", `{"run_id":"`+runID+`","layout_generation":"chorus-review.layout.run-local.v3"}`, configuration),
				reducedTestEntry(t, 2, "run_configured", `{"configuration_identity":"config"}`, configuration),
				reducedTestEntry(t, 3, "stage_started", `{"stage":"review","step":"review","initial_input_count":0}`),
				reducedTestEntry(t, 4, "interaction_requested", `{"interaction_id":"interaction-000001","revision":2,"presentation":"review-control"}`, configuration, configuration, configuration),
				reducedTestEntry(t, 5, "interaction_answered", `{"interaction_id":"interaction-000001","revision":2,"actions":["approve"]}`, answer),
			}
			for i := range entries {
				if i >= 2 {
					entries[i].StageRef, entries[i].StepRef = &stage, &stage
				}
				prefix := entries[:i+1]
				if _, err := fresh.AppendRunLogV2(entries[i], nil, func(store.RunLogEntryV2) error {
					_, err := ReduceRunLog(prefix)
					return err
				}); err != nil {
					t.Fatal(err)
				}
			}
			if err := fresh.Close(); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, store.RunLogV2Name)
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			readOnly, _, err := store.OpenReader(dir)
			if err != nil {
				t.Fatal(err)
			}
			prior, err := ReadReducedRunLogV2(readOnly, dir)
			if err != nil || prior.FirstUnreadable != nil || prior.State.PendingInteraction != nil {
				t.Fatalf("read-only projection lost complete answer: %+v, %v", prior, err)
			}
			w, reader, _, _, err := openRunCustody(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer w.Close()
			producer, err := runLogProducerFor(w, reader, dir)
			if err != nil || !reflect.DeepEqual(producer.state, prior.State) {
				t.Fatalf("locked opener did not use equivalent current typed state: %v", err)
			}
			marker := filepath.Join(base, "effect")
			effect := func() error {
				const interaction = "interaction-000001"
				if tc == "stale_answer" {
					return emitAnsweredInteractionRunLogV2(w, reader, dir, time.Unix(6, 0), stage, stage, interaction, "stop", answer)
				}
				current := producer.state.Interactions[interaction]
				if current.Open || current.Answer == nil || !reflect.DeepEqual(current.Actions, []any{"approve"}) {
					t.Fatalf("producer lacks exact current typed choice: %+v", current)
				}
				data, err := reader.ReadBlob(*current.Answer)
				if err != nil {
					return err
				}
				if tc == "reference_substitution" || tc == "log_substitution" {
					replace, source := path, before
					if tc == "reference_substitution" {
						replace, err = reader.BlobPath(*current.Answer)
						if err != nil {
							return err
						}
						source = data
					}
					foreign := replace + ".replacement"
					if err := os.WriteFile(foreign, source, 0600); err != nil {
						t.Fatal(err)
					}
					if err := os.Rename(foreign, replace); err != nil {
						t.Fatal(err)
					}
				}
				if err := ensureStageStartedRunLogV2(w, reader, dir, time.Unix(6, 0), "options", "options"); err != nil {
					return err
				}
				f, err := os.OpenFile(marker, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
				if err != nil {
					return err
				}
				_, writeErr := f.Write(data)
				return errors.Join(writeErr, f.Close())
			}
			outcome := effect()
			data, effectErr := os.ReadFile(marker)
			after, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if tc == "success" {
				if outcome != nil || effectErr != nil || !bytes.Equal(data, opaque) || !bytes.HasPrefix(after, before) || producer.state.LastSequence != 6 {
					t.Fatalf("effect did not follow the current producer's append: %v, %q/%v, seq=%d", outcome, data, effectErr, producer.state.LastSequence)
				}
			} else {
				if outcome == nil || !errors.Is(effectErr, os.ErrNotExist) || !bytes.Equal(before, after) || producer.state.LastSequence != 5 {
					t.Fatalf("refusal mutated the prefix or opened an effect: %v, %q/%v, seq=%d", outcome, data, effectErr, producer.state.LastSequence)
				}
				if tc == "stale_answer" && !strings.Contains(outcome.Error(), "closed by a different answer") {
					t.Fatalf("stale action not rejected by current typed state: %v", outcome)
				}
			}
		})
	}
}
