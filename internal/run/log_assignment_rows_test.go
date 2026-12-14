package run

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

func TestReduceAssignmentAndWaveRowsRequireExactRefsAndMonotoneLifecycle(t *testing.T) {
	ref := func(letter string, n int64) store.ContentRef {
		return store.ContentRef{BlobRef: "sha256:" + strings.Repeat(letter, 64), ByteLength: n}
	}
	root, artifact, decision, attempt, waveRef := ref("a", 1), ref("b", 2), ref("c", 3), ref("d", 4), ref("e", 5)
	row := AssignmentState{AssignmentRef: "assignment-000001", AssignmentArtifactRef: artifact, Status: "authorized", DecisionRef: &decision, AttemptRefs: []store.ContentRef{}}
	wave := AssignmentWaveState{WaveRef: "wave-1", ArtifactRef: waveRef, Status: "authorized"}
	assignmentFact := func(sequence, index int, a AssignmentState, refs ...store.ContentRef) store.RunLogEntryV2 {
		encoded, _ := json.Marshal(map[string]any{"assignment_index": index, "assignment": a})
		return reducedTestEntry(t, sequence, "assignment_recorded", string(encoded), refs...)
	}
	waveFact := func(sequence, index int, w AssignmentWaveState, refs ...store.ContentRef) store.RunLogEntryV2 {
		encoded, _ := json.Marshal(map[string]any{"wave_index": index, "wave": w})
		return reducedTestEntry(t, sequence, "wave_recorded", string(encoded), refs...)
	}
	entries := []store.RunLogEntryV2{
		reducedTestEntry(t, 1, "run_created", `{"run_id":"r","layout_generation":"chorus-review.layout.shared-state.v1"}`, root),
		reducedTestEntry(t, 2, "run_configured", `{"configuration_identity":"config"}`, root),
		assignmentFact(3, 0, row, artifact, decision),
		waveFact(4, 0, wave, waveRef),
	}
	initial, err := ReduceRunLog(entries)
	if err != nil || initial.AssignmentExecution.NextAssignmentNumber != 2 || len(initial.AssignmentExecution.Assignments) != 1 || len(initial.AssignmentExecution.Waves) != 1 {
		t.Fatalf("assignment birth missing: %+v err=%v", initial.AssignmentExecution, err)
	}
	updated := row
	updated.Status = "selected"
	updated.AttemptRefs = []store.ContentRef{attempt}
	selected := assignmentFact(5, 0, updated, artifact, decision, attempt)
	complete := wave
	complete.Status = "complete"
	settled := waveFact(6, 0, complete, waveRef)
	final, err := ReduceRunLog(append(entries, selected, settled))
	if err != nil || final.AssignmentExecution.Assignments[0].Status != "selected" || final.AssignmentExecution.Waves[0].Status != "complete" || final.AssignmentExecution.NextAssignmentNumber != 2 {
		t.Fatalf("row updates lost exact lifecycle: %+v err=%v", final.AssignmentExecution, err)
	}
	bad := assignmentFact(5, 0, updated, artifact, decision, root)
	if _, err := ReduceRunLog(append(entries, bad)); err == nil {
		t.Fatal("accepted assignment ref that disagrees with typed row")
	}
	bad = assignmentFact(5, 2, updated, artifact, decision, attempt)
	if _, err := ReduceRunLog(append(entries, bad)); err == nil {
		t.Fatal("accepted skipped assignment birth")
	}
	bad = assignmentFact(5, 0, row, artifact, decision)
	if _, err := ReduceRunLog(append(entries, bad)); err == nil {
		t.Fatal("accepted duplicate assignment row")
	}
	changedDecision := updated
	changedDecision.DecisionRef = &root
	if _, err := ReduceRunLog(append(entries, assignmentFact(5, 0, changedDecision, artifact, root, attempt))); err == nil {
		t.Fatal("accepted assignment update changing its original decision identity")
	}
	duplicatedWave := wave
	duplicatedWave.ArtifactRef = root
	if _, err := ReduceRunLog(append(entries, waveFact(5, 1, duplicatedWave, root))); err == nil {
		t.Fatal("accepted duplicate wave identity at a new index")
	}
	missingPrefix := updated
	missingPrefix.AttemptRefs = []store.ContentRef{}
	if _, err := ReduceRunLog(append(append([]store.RunLogEntryV2{}, entries...), selected, assignmentFact(6, 0, missingPrefix, artifact, decision))); err == nil {
		t.Fatal("accepted replacement of prior attempt-ref prefix")
	}
	if _, err := ReduceRunLog(append(append([]store.RunLogEntryV2{}, entries...), waveFact(5, 2, complete, waveRef))); err == nil {
		t.Fatal("accepted a wave completion that skips its lifecycle index")
	}
}
