package run

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

// Batch membership is running before individual calls are authorized. Cut
// immediately before the first authorization: every member is proven unstarted.
func cutOptionsBeforeFirstCallAuthorized(t *testing.T, path, step string) {
	t.Helper()
	full, e := ReadReducedRunLogV2(mustReader(t, path), path)
	if e != nil || full.FirstUnreadable != nil {
		t.Fatalf("Options prestart cut cannot replay: %v", e)
	}
	cut := 0
	for i, entry := range full.Entries {
		if entry.Kind == "call_authorized" && entry.StepRef != nil && *entry.StepRef == step {
			cut = i
			break
		}
	}
	if cut == 0 {
		t.Fatal("Options prestart cut lacks call authorization")
	}
	wire, e := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
	if e != nil {
		t.Fatal(e)
	}
	lines := bytes.SplitAfter(wire, []byte{'\n'})
	if cut > len(lines) {
		t.Fatal("Options prestart cut exceeds log")
	}
	if e = os.WriteFile(filepath.Join(path, store.RunLogV2Name), bytes.Join(lines[:cut], nil), 0600); e != nil {
		t.Fatal(e)
	}
	state := readRunState(t, path)
	running := 0
	for _, row := range state.AssignmentExecution.Assignments {
		owner, e := readJSON[AssignmentV1](mustReader(t, path), row.AssignmentArtifactRef)
		if e != nil {
			t.Fatal(e)
		}
		if owner.StepRef == step && row.Status == "running" {
			running++
		}
	}
	if running == 0 {
		t.Fatal("Options prestart cut missed running batch mutation")
	}
}

// Cut just before the named step's first recorded entry so a replay
// re-dispatches that stage's wave.
func cutOptionsBeforeStep(t *testing.T, path, step string) {
	t.Helper()
	full, e := ReadReducedRunLogV2(mustReader(t, path), path)
	if e != nil || full.FirstUnreadable != nil {
		t.Fatalf("Options %s before-step cut lacks complete source log: %v", step, e)
	}
	cut := 0
	for i, entry := range full.Entries {
		if entry.StepRef != nil && *entry.StepRef == step {
			cut = i
			break
		}
	}
	if cut == 0 {
		t.Fatalf("Options %s before-step cut lacks stage boundary", step)
	}
	wire, e := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
	if e != nil {
		t.Fatal(e)
	}
	lines := bytes.SplitAfter(wire, []byte{'\n'})
	if cut > len(lines) {
		t.Fatal("Options before-step cut exceeds physical log")
	}
	if e = os.WriteFile(filepath.Join(path, store.RunLogV2Name), bytes.Join(lines[:cut], nil), 0600); e != nil {
		t.Fatal(e)
	}
}

// Cut after the first selected attempt start, retaining the original plan
// and two as-yet unstarted selected peers at capacity one.
func cutOptionsAfterFirstStarted(t *testing.T, path, step string) {
	t.Helper()
	full, e := ReadReducedRunLogV2(mustReader(t, path), path)
	if e != nil || full.FirstUnreadable != nil {
		t.Fatalf("Options started cut lacks complete source log: %v", e)
	}
	cut := 0
	for i, entry := range full.Entries {
		if entry.Kind == "attempt_started" && entry.StepRef != nil && *entry.StepRef == step {
			cut = i + 1
			break
		}
	}
	if cut == 0 {
		t.Fatal("Options started cut lacks attempt boundary")
	}
	wire, e := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
	if e != nil {
		t.Fatal(e)
	}
	lines := bytes.SplitAfter(wire, []byte{'\n'})
	if cut > len(lines) {
		t.Fatal("Options started cut exceeds physical log")
	}
	if e = os.WriteFile(filepath.Join(path, store.RunLogV2Name), bytes.Join(lines[:cut], nil), 0600); e != nil {
		t.Fatal(e)
	}
}

// A closed accepted attempt's typed artifacts can precede its assignment
// update. The logged attempt and captured value, not the provider, repair it.
func cutOptionsAfterFirstAttemptArtifacts(t *testing.T, path, step string) {
	t.Helper()
	full, e := ReadReducedRunLogV2(mustReader(t, path), path)
	if e != nil || full.FirstUnreadable != nil {
		t.Fatalf("Options artifact cut unreadable: %v", e)
	}
	cut := 0
	for i, entry := range full.Entries {
		if entry.Kind == "attempt_artifacts_recorded" && entry.StepRef != nil && *entry.StepRef == step {
			cut = i + 1
			break
		}
	}
	if cut == 0 {
		t.Fatal("Options artifact cut lacks captured attempt")
	}
	wire, e := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
	if e != nil {
		t.Fatal(e)
	}
	lines := bytes.SplitAfter(wire, []byte{'\n'})
	if cut > len(lines) {
		t.Fatal("Options artifact cut exceeds log")
	}
	if e = os.WriteFile(filepath.Join(path, store.RunLogV2Name), bytes.Join(lines[:cut], nil), 0600); e != nil {
		t.Fatal(e)
	}
}

// Keep one failed selected member while later original-plan peers remain
// authorized. They must finish before a replacement decision is offered.
func cutOptionsAfterFirstFailedAssignment(t *testing.T, path, step string) {
	t.Helper()
	full, e := ReadReducedRunLogV2(mustReader(t, path), path)
	if e != nil || full.FirstUnreadable != nil {
		t.Fatalf("Options failed cut unreadable: %v", e)
	}
	cut := 0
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
		if owner.StepRef == step && facts.Assignment.Status == "unresolved" {
			cut = i + 1
			break
		}
	}
	if cut == 0 {
		t.Fatal("Options failed cut lacks unresolved assignment")
	}
	wire, e := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
	if e != nil {
		t.Fatal(e)
	}
	lines := bytes.SplitAfter(wire, []byte{'\n'})
	if cut > len(lines) {
		t.Fatal("Options failed cut exceeds log")
	}
	if e = os.WriteFile(filepath.Join(path, store.RunLogV2Name), bytes.Join(lines[:cut], nil), 0600); e != nil {
		t.Fatal(e)
	}
}

// Cut after the first recovery-wave call is started; no selected result from
// that call may be reused, while its peers retain the logged operator answer.
func cutOptionsAfterRecoveryFirstStarted(t *testing.T, path, step string) {
	t.Helper()
	full, e := ReadReducedRunLogV2(mustReader(t, path), path)
	if e != nil || full.FirstUnreadable != nil {
		t.Fatalf("Options recovery started cut cannot replay: %v", e)
	}
	cut := 0
	for i, entry := range full.Entries {
		if entry.Kind != "attempt_started" || entry.StepRef == nil || *entry.StepRef != step || len(entry.Refs) == 0 {
			continue
		}
		for _, ref := range entry.Refs {
			wave, e := readJSON[AssignmentWaveV1](mustReader(t, path), ref)
			if e == nil && wave.Mode == "recovery" {
				cut = i + 1
				break
			}
		}
		if cut > 0 {
			break
		}
	}
	if cut == 0 {
		t.Fatal("Options recovery did not start a real call")
	}
	wire, e := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
	if e != nil {
		t.Fatal(e)
	}
	lines := bytes.SplitAfter(wire, []byte{'\n'})
	if cut > len(lines) {
		t.Fatal("Options recovery started cut exceeds log")
	}
	if e = os.WriteFile(filepath.Join(path, store.RunLogV2Name), bytes.Join(lines[:cut], nil), 0600); e != nil {
		t.Fatal(e)
	}
}

// Model an interruption immediately after the accepted recovery-commit entry,
// before its captured answer effects and any retry dispatch are appended.
func cutOptionsRecoveryAfterAnswer(t *testing.T, path, step string) {
	t.Helper()
	full, e := ReadReducedRunLogV2(mustReader(t, path), path)
	if e != nil || full.FirstUnreadable != nil {
		t.Fatalf("Options recovery cut lacks complete log: %v", e)
	}
	cut := 0
	for i, entry := range full.Entries {
		if entry.Kind == "interaction_answered" && entry.StepRef != nil && *entry.StepRef == step {
			cut = i + 1
		}
	}
	if cut == 0 {
		t.Fatal("Options recovery cut lacks accepted answer")
	}
	wire, e := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
	if e != nil {
		t.Fatal(e)
	}
	lines := bytes.SplitAfter(wire, []byte{'\n'})
	if cut > len(lines) {
		t.Fatal("Options recovery cut exceeds physical log")
	}
	if e = os.WriteFile(filepath.Join(path, store.RunLogV2Name), bytes.Join(lines[:cut], nil), 0600); e != nil {
		t.Fatal(e)
	}
	replay, e := ReadReducedRunLogV2(mustReader(t, path), path)
	if e != nil || replay.FirstUnreadable != nil {
		t.Fatalf("Options recovery cut cannot replay: %v", e)
	}
	if replay.State.PendingInteraction != nil {
		t.Fatal("accepted recovery cut presented the same question twice")
	}
}
