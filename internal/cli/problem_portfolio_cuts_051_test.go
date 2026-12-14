package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
)

// These deliberately cut one completed managed-fixture journey. They exercise
// live continuation, not natural crashes; process evidence is the captured log.
func journey051PortfolioCuts(t *testing.T, path string) {
	t.Helper()
	reader, _, err := store.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	full, err := run.ReadReducedRunLogV2(reader, path)
	if err != nil || full.FirstUnreadable != nil {
		t.Fatal(err)
	}
	var answer, presentation, optionsBrief store.ContentRef
	for _, interaction := range full.State.Interactions {
		if interaction.Presentation == "framing_portfolio" && interaction.Answer != nil && interaction.Presented != nil {
			answer, presentation = *interaction.Answer, *interaction.Presented
		}
		if interaction.Presentation == "options_input" && interaction.Presented != nil {
			optionsBrief = *interaction.Presented
		}
	}
	if answer.BlobRef == "" || optionsBrief.BlobRef == "" {
		t.Fatal("handoff witness lacks actual accepted portfolio and Options presentation")
	}
	var brief struct {
		ResponseSchema store.ContentRef `json:"response_schema"`
	}
	if json.Unmarshal(journey051Blob(t, reader, presentation), &brief) != nil || brief.ResponseSchema.BlobRef == "" {
		t.Fatal("handoff witness lacks actual portfolio response contract")
	}
	logPath := filepath.Join(path, store.RunLogV2Name)
	original, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, cut := range []struct{ name, step, kind, artifact string }{
		{"answered", "framing_portfolio", "interaction_answered", ""},
		{"portfolio", "framing_portfolio", "artifact_published", "chorus-review.problem-portfolio.v1"},
		{"output", "framing_portfolio", "artifact_published", "chorus-review.framing-output.v2"},
		{"closed", "framing_portfolio", "stage_finished", ""},
		{"Options_started", "options_input", "stage_started", ""},
		{"Options_inputs", "options_input", "step_inputs_recorded", ""},
		{"Options_presented", "options_input", "interaction_requested", ""},
	} {
		position := -1
		for i, entry := range full.Entries {
			if entry.StepRef != nil && *entry.StepRef == cut.step && entry.Kind == cut.kind && (cut.artifact == "" || entry.Facts["artifact_type"] == cut.artifact) {
				position = i + 1
				break
			}
		}
		if position < 0 {
			t.Fatal("actual journey lacks handoff cut", cut.name)
		}
		faults := []string{"ordinary", "old_presentation_absent"}
		if cut.name == "answered" {
			faults = append(faults, "needed_answer_absent")
		}
		for _, fault := range faults {
			t.Run(cut.name+"/"+fault, func(t *testing.T) {
				prefix := bytes.Join(bytes.SplitAfter(original, []byte{'\n'})[:position], nil)
				if err := os.WriteFile(logPath, prefix, 0600); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					if err := os.WriteFile(logPath, original, 0600); err != nil {
						t.Fatal(err)
					}
				})
				calls := managedFixtureProcessCount(readState(t, path))
				remove := []store.ContentRef{}
				if fault == "old_presentation_absent" {
					remove = []store.ContentRef{presentation, brief.ResponseSchema}
				} else if fault == "needed_answer_absent" {
					remove = []store.ContentRef{answer}
				}
				for _, ref := range remove {
					if slices.Contains(full.Entries[0].Refs, ref) {
						t.Fatal("handoff probe would remove first-log root")
					}
					data := journey051Blob(t, reader, ref)
					file, err := reader.BlobPath(ref)
					if err != nil {
						t.Fatal(err)
					}
					if err := os.Remove(file); err != nil {
						t.Fatal(err)
					}
					t.Cleanup(func() {
						got, err := reader.PutBlob(data)
						if err != nil || got != ref {
							t.Fatal("handoff operand restoration changed exact bytes", err)
						}
					})
				}
				_, continueErr := (run.Service{}).Continue(context.Background(), path)
				afterBytes, err := os.ReadFile(logPath)
				if err != nil || !bytes.HasPrefix(afterBytes, prefix) {
					t.Fatal("handoff replay replaced previously recorded effects", err)
				}
				after, err := run.ReadReducedRunLogV2(reader, path)
				if err != nil || after.FirstUnreadable != nil {
					t.Fatal("handoff replay produced unreadable log", err)
				}
				if managedFixtureProcessCount(readState(t, path)) != calls {
					t.Fatal("handoff repeated captured managed processes")
				}
				for _, entry := range after.Entries[position:] {
					if entry.Kind == "call_authorized" || entry.Kind == "attempt_started" || entry.Kind == "interaction_answered" {
						t.Fatal("handoff redispatched or invented another operator answer", entry.Kind)
					}
				}
				if fault == "needed_answer_absent" {
					if continueErr == nil || !bytes.Equal(prefix, afterBytes) {
						t.Fatal("missing normalized answer was concealed or mutated the log", continueErr)
					}
					return
				}
				if continueErr != nil {
					t.Fatal("accepted portfolio did not reach its Options input", continueErr)
				}
				portfolio := after.State.Steps["framing_portfolio"]
				options := after.State.Steps["options_input"]
				if portfolio.Status != "closed" || !reflect.DeepEqual(portfolio.Outputs, full.State.Steps["framing_portfolio"].Outputs) || !reflect.DeepEqual(options.Inputs, full.State.Steps["options_input"].Inputs[:1]) || after.State.PendingInteraction == nil || after.State.PendingInteraction.Brief != optionsBrief {
					t.Fatal("handoff lost accepted work, original-source presentation or operator boundary")
				}
				for _, forbidden := range []string{"framing_unit_factor", "options_generate", "options_evaluate", "option_choice"} {
					if _, ok := after.State.Steps[forbidden]; ok {
						t.Fatal("handoff crossed unaccepted Options input", forbidden)
					}
				}
				if _, err := (run.Service{}).Continue(context.Background(), path); err != nil {
					t.Fatal(err)
				}
				reopened, err := os.ReadFile(logPath)
				if err != nil || !bytes.Equal(afterBytes, reopened) {
					t.Fatal("pending Options input duplicated effects on reopen", err)
				}
			})
		}
	}
}
