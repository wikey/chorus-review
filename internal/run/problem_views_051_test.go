package run

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/store"
)

// This is a presentation projection probe over a physical offline prefix, not
// a configuration-selection journey or evidence of an agent rendering a layout.
func assert051ProblemViews(t *testing.T, path, counter, step string) {
	t.Helper()
	reader := mustReader(t, path)
	full, err := ReadReducedRunLogV2(reader, path)
	if err != nil || full.FirstUnreadable != nil {
		t.Fatal(err)
	}
	position := -1
	var originalBrief store.ContentRef
	for i, entry := range full.Entries {
		if entry.Kind == "interaction_requested" && entry.StepRef != nil && *entry.StepRef == step {
			position, originalBrief = i, entry.Refs[0]
			break
		}
	}
	if position < 0 {
		t.Fatal("view fixture lacks actual presentation", step)
	}
	original, err := readJSON[map[string]json.RawMessage](reader, originalBrief)
	if err != nil {
		t.Fatal(err)
	}
	delete(original, "display_prompt")
	logPath := filepath.Join(path, store.RunLogV2Name)
	logBytes, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	prefix := bytes.Join(bytes.SplitAfter(logBytes, []byte{'\n'})[:position], nil)
	calls, err := os.ReadFile(counter)
	if err != nil {
		t.Fatal(err)
	}
	for _, view := range []struct{ name, prompt string }{
		{"role_first", "Present each original role contribution first, followed by the proposed Problems and available authoring operations.\n"},
		{"problem_first", "Present the proposed Problems first, followed by the original role-attributed contributions and available authoring operations.\n"},
	} {
		t.Run(view.name, func(t *testing.T) {
			if err := os.WriteFile(logPath, prefix, 0600); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := os.WriteFile(logPath, logBytes, 0600); err != nil {
					t.Fatal(err)
				}
			})
			writer, currentReader, state, warnings, runDir, err := openLockedRun(path)
			if err != nil {
				t.Fatal(err)
			}
			defer writer.Close()
			resolution, err := readJSON[ConfigurationResolutionV8](currentReader, state.Configuration.Resolution.Content)
			if err != nil {
				t.Fatal(err)
			}
			promptRef, err := currentReader.PutBlob([]byte(view.prompt))
			if err != nil {
				t.Fatal(err)
			}
			kind := catalog.PromptKindRemediationPortfolioDisplay
			if step == "options_input" {
				kind = catalog.PromptKindOptionsInputDisplay
			}
			found := false
			for i := range resolution.PromptBindings {
				if resolution.PromptBindings[i].PromptKind == kind {
					resolution.PromptBindings[i].Content = promptRef
					found = true
				}
			}
			if !found {
				t.Fatal("view fixture lacks selected display binding")
			}
			if step == "framing_portfolio" {
				_, err = runStageComponent051(t, Service{}, context.Background(), writer, currentReader, runDir, warnings, state, resolution, problemPortfolioOperationDescription())
			} else {
				_, err = runStageComponent051(t, Service{}, context.Background(), writer, currentReader, runDir, warnings, state, resolution, optionsInputOperationDescription())
			}
			if err != nil {
				t.Fatal(err)
			}
			after, err := ReadReducedRunLogV2(currentReader, path)
			if err != nil || after.FirstUnreadable != nil || after.State.PendingInteraction == nil || len(after.Entries) != position+1 || after.Entries[position].Kind != "interaction_requested" {
				t.Fatal("display projection selected work or lost its operator boundary", err)
			}
			brief, err := readJSON[map[string]json.RawMessage](currentReader, after.State.PendingInteraction.Brief)
			if err != nil {
				t.Fatal(err)
			}
			var display, response store.ContentRef
			if json.Unmarshal(brief["display_prompt"], &display) != nil || display != promptRef || json.Unmarshal(brief["response_schema"], &response) != nil || response.BlobRef == "" {
				t.Fatal("independent display selection lost its captured input contract")
			}
			if _, err := currentReader.ReadBlob(response); err != nil {
				t.Fatal("captured response contract unavailable", err)
			}
			delete(brief, "display_prompt")
			if !reflect.DeepEqual(brief, original) {
				t.Fatal("view changed original contributions, facts, actions or response contract")
			}
			afterCalls, err := os.ReadFile(counter)
			if err != nil || !bytes.Equal(calls, afterCalls) {
				t.Fatal("changing a display launched inference", err)
			}
			afterBytes, err := os.ReadFile(logPath)
			if err != nil || !bytes.HasPrefix(afterBytes, prefix) {
				t.Fatal("display projection changed an earlier recorded effect", err)
			}
		})
	}
}
