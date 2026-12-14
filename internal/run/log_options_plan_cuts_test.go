package run

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

// A process fixture runs in a throwaway run. Keep only the logged authority up
// through the complete assignment wave and let native sing repair the suffix.
func cutOptionsLogAtWave(t *testing.T, path, stepRef string) {
	t.Helper()
	full, e := ReadReducedRunLogV2(mustReader(t, path), path)
	if e != nil || full.FirstUnreadable != nil {
		t.Fatalf("Options plan cut lacks readable log: %v", e)
	}
	cut := 0
	for i, entry := range full.Entries {
		if entry.Kind != "wave_recorded" || len(entry.Refs) != 1 {
			continue
		}
		wave, e := readJSON[AssignmentWaveV1](mustReader(t, path), entry.Refs[0])
		if e != nil {
			t.Fatal(e)
		}
		if strings.HasPrefix(wave.WaveRef, stepRef+"-wave-") {
			cut = i + 1
			break
		}
	}
	if cut == 0 {
		t.Fatalf("Options plan cut lacks complete logged %s wave", stepRef)
	}
	wire, e := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
	if e != nil {
		t.Fatal(e)
	}
	lines := bytes.SplitAfter(wire, []byte{'\n'})
	if cut > len(lines) {
		t.Fatalf("Options log cut exceeds physical lines: %d/%d", cut, len(lines))
	}
	if e = os.WriteFile(filepath.Join(path, store.RunLogV2Name), bytes.Join(lines[:cut], nil), 0600); e != nil {
		t.Fatal(e)
	}
	truncated, e := ReadReducedRunLogV2(mustReader(t, path), path)
	if e != nil || truncated.FirstUnreadable != nil {
		t.Fatalf("Options wave cut did not preserve a readable prefix: %v", e)
	}
	for _, row := range truncated.State.AssignmentExecution.Assignments {
		owner, err := readJSON[AssignmentV1](mustReader(t, path), row.AssignmentArtifactRef)
		if err != nil {
			t.Fatal(err)
		}
		if owner.StepRef == stepRef && row.Status != "authorized" {
			t.Fatalf("Options wave cut contains pre-existing %s row %s at index %d, not a predispatch cut", row.Status, row.AssignmentRef, cut)
		}
	}
}

// Cut after every selected assignment was logged but before wave settlement.
func cutOptionsLogBeforeWaveSettlement(t *testing.T, path, stepRef string) {
	t.Helper()
	full, e := ReadReducedRunLogV2(mustReader(t, path), path)
	if e != nil || full.FirstUnreadable != nil {
		t.Fatalf("Options settlement cut has unreadable log: %v", e)
	}
	last := 0
	for i, entry := range full.Entries {
		if entry.Kind != "assignment_recorded" {
			continue
		}
		var facts struct {
			Assignment AssignmentState `json:"assignment"`
		}
		wire, e := json.Marshal(entry.Facts)
		if e != nil {
			t.Fatal(e)
		}
		if e = json.Unmarshal(wire, &facts); e != nil {
			t.Fatal(e)
		}
		owner, err := readJSON[AssignmentV1](mustReader(t, path), facts.Assignment.AssignmentArtifactRef)
		if err != nil {
			t.Fatal(err)
		}
		if owner.StepRef == stepRef && facts.Assignment.Status == "selected" {
			last = i + 1
		}
	}
	if last == 0 {
		t.Fatalf("Options %s has no selected assignment before settlement", stepRef)
	}
	wire, e := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
	if e != nil {
		t.Fatal(e)
	}
	lines := bytes.SplitAfter(wire, []byte{'\n'})
	if last > len(lines) {
		t.Fatal("Options settlement cut exceeds physical log")
	}
	if e = os.WriteFile(filepath.Join(path, store.RunLogV2Name), bytes.Join(lines[:last], nil), 0600); e != nil {
		t.Fatal(e)
	}
	result, e := ReadReducedRunLogV2(mustReader(t, path), path)
	if e != nil || result.FirstUnreadable != nil {
		t.Fatalf("Options settlement prefix is invalid: %v", e)
	}
	state := stateFromReducedRunLogV2(result.State)
	step := stepByRef(&state, stepRef)
	if step == nil || len(step.Attempts) == 0 {
		t.Fatal("Options settlement cut lacks actual admitted attempts")
	}
}

func cutOptionsLogAfterAcceptedAnswer(t *testing.T, path string) {
	t.Helper()
	full, e := ReadReducedRunLogV2(mustReader(t, path), path)
	if e != nil || full.FirstUnreadable != nil {
		t.Fatalf("Options answer cut has unreadable log: %v", e)
	}
	cut := 0
	for i, entry := range full.Entries {
		if entry.Kind == "interaction_answered" && entry.StepRef != nil && *entry.StepRef == "options_input" {
			cut = i + 1
			break
		}
	}
	if cut == 0 {
		t.Fatal("Options answer cut lacks accepted operator response")
	}
	wire, e := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
	if e != nil {
		t.Fatal(e)
	}
	lines := bytes.SplitAfter(wire, []byte{'\n'})
	if cut > len(lines) {
		t.Fatal("Options answer cut exceeds physical log")
	}
	if e = os.WriteFile(filepath.Join(path, store.RunLogV2Name), bytes.Join(lines[:cut], nil), 0600); e != nil {
		t.Fatal(e)
	}
	retained, e := ReadReducedRunLogV2(mustReader(t, path), path)
	if e != nil || retained.FirstUnreadable != nil {
		t.Fatalf("Options answer prefix cannot replay: %v", e)
	}
	if _, started := retained.State.Steps["options_generate"]; started {
		t.Fatal("Options answer cut retained generation")
	}
}
