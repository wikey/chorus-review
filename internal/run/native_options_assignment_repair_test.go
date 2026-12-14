package run

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

// The installed fixture produced the attempt before this exact prefix rewind.
// Reopen may attach it and offer a choice, but may not enter another client.
func assertNativeOptionsAssignmentRepair(t *testing.T, installed, path, step, outcome string, launches func() int, foreign store.ContentRef) bool {
	t.Helper()
	reader := mustReader(t, path)
	read := func() AdmittedRunLogV2 {
		t.Helper()
		log, err := ReadReducedRunLogV2(reader, path)
		if err != nil || log.FirstUnreadable != nil {
			t.Fatalf("unreadable repair cut: %v %+v", err, log.FirstUnreadable)
		}
		return log
	}
	before := read()
	association := before.Entries[len(before.Entries)-1]
	id, _ := association.Facts["attempt_id"].(string)
	a := before.State.Attempts[id]
	if a.native == nil {
		return false
	}
	if association.Kind != "attempt_artifacts_recorded" || a.Step != step || a.Outcome != outcome || a.nativeScope != nil || len(association.Refs) == 0 {
		t.Fatal("cut does not contain the expected closed, associated attempt")
	}
	parent := association.Refs[0]
	rank, ok := before.State.AttemptRanks[parent]
	if !ok || before.State.AssignmentExecution.Assignments[rank].Status != "running" {
		t.Fatal("cut lost the unpublished assignment")
	}
	wire, err := readJSON[inferenceAttemptWire](reader, parent)
	if err != nil || wire.AdmissionFactRef == nil || wire.StructuredValueRef == nil {
		t.Fatal("cut lacks the exact retained admission and value", err)
	}
	logPath := filepath.Join(path, store.RunLogV2Name)
	logBytes := func() []byte {
		t.Helper()
		raw, err := os.ReadFile(logPath)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	baseline, starts := logBytes(), launches()
	resume := func() ([]byte, error) { return parallelFixtureCLI(t.Context(), installed, "sing", "--run", path) }
	if foreign.BlobRef != "" {
		assertRefusal := func(reason string) {
			t.Helper()
			if out, err := resume(); err == nil || !bytes.Contains(out, []byte(reason)) {
				t.Fatalf("missing or conflicting evidence did not produce the expected refusal: %s %v", out, err)
			}
			log := read()
			if launches() != starts || log.State.PendingInteraction != nil || !reflect.DeepEqual(log.State.AssignmentExecution, before.State.AssignmentExecution) {
				t.Fatal("refusal changed assignment or dispatch authority")
			}
			for _, entry := range log.Entries[len(before.Entries):] {
				if entry.Kind != "attempt_scope_observed" || entry.Facts["attempt_id"] != id || log.State.Attempts[id].nativeScope == nil || log.State.Attempts[id].nativeScope.SupervisionJoined {
					t.Fatal("refusal appended more than a bound unjoined observation")
				}
			}
		}
		reset := func(raw []byte) {
			t.Helper()
			if err := os.WriteFile(logPath, raw, 0600); err != nil {
				t.Fatal(err)
			}
		}
		for _, operand := range []struct {
			ref    store.ContentRef
			reason string
		}{
			{*wire.AdmissionFactRef, "read native Options admission"},
			{*wire.StructuredValueRef, "read native Options capture chorus-review.stage-structured-value.v1"},
		} {
			file, err := reader.BlobPath(operand.ref)
			if err != nil {
				t.Fatal(err)
			}
			restore := withholdTestFiles(t, file)
			assertRefusal(operand.reason)
			restore()
			reset(baseline)
		}
		// Substitute a genuine other member's parent in the association only.
		association.Refs[0] = foreign
		association.Facts["artifacts"].([]any)[0].(map[string]any)["content"] = foreign
		bad, err := json.Marshal(association)
		if err != nil {
			t.Fatal(err)
		}
		line := bytes.LastIndexByte(baseline[:len(baseline)-1], '\n') + 1
		reset(append(append(append([]byte(nil), baseline[:line]...), bad...), '\n'))
		assertRefusal("attempt parent differs from the admitted occurrence")
		reset(baseline)
	}
	if out, err := resume(); err != nil {
		t.Fatalf("exact Options repair refused: %s %v", out, err)
	}
	after := read()
	want := before.State.AssignmentExecution
	want.Assignments = slices.Clone(want.Assignments)
	row := &want.Assignments[rank]
	row.Status, row.AttemptRefs = "unresolved", []store.ContentRef{parent}
	if outcome == "accepted" {
		row.Status, row.SelectedValueRef, row.SelectedTargetRef = "selected", wire.StructuredValueRef, wire.TargetRef
	}
	current := after.State.PendingInteraction
	repaired := after.State.Attempts[id]
	if !reflect.DeepEqual(want, after.State.AssignmentExecution) || !bytes.HasPrefix(logBytes(), baseline) || launches() != starts || current == nil || repaired.nativeScope == nil || repaired.nativeScope.SupervisionJoined || repaired.ClosedSequence != a.ClosedSequence || repaired.Outcome != a.Outcome || repaired.nativeProcess != a.nativeProcess {
		t.Fatal("repair changed peers, cleanup credit or dispatch instead of publishing exactly the missing row and choice")
	}
	interaction := after.State.Interactions[current.InteractionRef]
	if interaction.Onward == nil || interaction.Onward.Scope.Step != step || interaction.Onward.Scope.Wave != a.Wave {
		t.Fatal("repair did not offer separate consent for the owning wave")
	}
	wantWave, err := readJSON[AssignmentWaveV1](reader, a.Wave)
	if err != nil || len(interaction.Onward.Scope.Members) != len(wantWave.AssignmentRefs)-1 || interaction.Onward.Scope.Cap != 1 {
		t.Fatal("repair changed the peer set or its captured cap", err)
	}
	for _, member := range interaction.Onward.Scope.Members {
		if member.Assignment == a.Assignment || !containsRef(wantWave.AssignmentRefs, member.Assignment) {
			t.Fatal("onward choice includes the repaired row or a foreign member")
		}
		// These are dispatch-ready peers, not placeholders awaiting request prep.
		if !slices.Contains(before.State.Steps[step].Inputs, ArtifactRef{request.ExecutorRequestSchemaV8, member.Request}) {
			t.Fatal("offered peer lacks its request in the original prefix")
		}
		if _, err := reader.ReadBlob(member.Request); err != nil {
			t.Fatal(err)
		}
	}
	updates := 0
	for _, entry := range after.Entries[len(before.Entries):] {
		switch entry.Kind {
		case "assignment_recorded":
			updates++
		case "attempt_scope_observed", "interaction_requested", "interaction_presented":
		default:
			t.Fatalf("repair took unexpected effect %q", entry.Kind)
		}
	}
	stable := logBytes()
	if out, err := resume(); err != nil || updates != 1 || !bytes.Equal(logBytes(), stable) || launches() != starts {
		t.Fatalf("reopen did not keep the single assignment publication and choice stable: %s %v", out, err)
	}
	if outcome == "schema_invalid" {
		digest, err := prepareWaveJSON(&interaction.Onward.Scope)
		if err != nil {
			t.Fatal(err)
		}
		answer := writeStructuredCue(t, t.TempDir(), "stop.yaml", current.InteractionRef, nativeOnwardResponse{nativeOnwardResponseSchema, "stop", interaction.Revision, digest.Ref.BlobRef})
		out, err := parallelFixtureCLI(t.Context(), installed, "cue", path, "--answer", answer)
		stopped := read().State
		if err != nil || launches() != starts || stopped.PendingInteraction != nil || stopped.Status != "failed" || !reflect.DeepEqual(want, stopped.AssignmentExecution) {
			t.Fatalf("Stop took another assignment or client effect: %s %v", out, err)
		}
	}
	return true
}
