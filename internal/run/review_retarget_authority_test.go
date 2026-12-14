package run

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/store"
)

// Commit the actual privately prepared answer, but do not run its wave. Every
// original is already closed and the replacement has genuinely never started.
func commitReviewRetargetBeforeDispatch(t *testing.T, f reviewRetargetFixture) OperationDescription {
	t.Helper()
	id := f.state.PendingInteraction.InteractionRef
	answer := writeStructuredCue(t, f.root, "r2-prepared.json", id, map[string]any{"response_schema": "chorus-review.assignment-recovery-response.v1", "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": f.failure.Assignment, "action": "dispatch_target", "target_ref": f.alternate}}})
	wire, err := os.ReadFile(answer)
	if err != nil {
		t.Fatal(err)
	}
	header, err := decodeStrict[cueHeader](wire)
	if err != nil {
		t.Fatal(err)
	}
	writer, reader, _, dir, err := openRunCustody(f.path)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	prepared, err := (Service{}).prepareFreshRecoveryCue(reader, dir, header, wire, time.Now().UTC())
	if err != nil || prepared == nil {
		t.Fatal("cannot prepare actual retarget", err)
	}
	run := waveRun{ctx: context.Background(), service: Service{}, writer: writer, reader: reader, runDir: dir, effects: acceptedWaveEffectsOnly{next: ordinaryWaveEffects{}}}
	if err := commitPreparedWaveRecovery(&run, prepared.Description, prepared.Prepared); err != nil {
		t.Fatal("cannot commit actual pre-dispatch retarget", err)
	}
	if _, _, _, _, _, err := repairLockedRun(writer, reader, nil, dir); err != nil {
		t.Fatal("cannot publish the actual accepted pre-dispatch capture", err)
	}
	return prepared.Description
}

func TestReviewRetargetRejectsCounterfactualRecoveryAuthority(t *testing.T) {
	f := newReviewRetargetFixture(t)
	description := commitReviewRetargetBeforeDispatch(t, f)
	admitted, err := ReadReducedRunLogV2(f.reader, f.path)
	if err != nil || admitted.FirstUnreadable != nil {
		t.Fatal(err)
	}
	state := stateFromReducedRunLogV2(admitted.State)
	position, err := description.Wave.locateWave(f.reader, state, admitted.State)
	if err != nil || len(position.Members) != 1 {
		t.Fatal("want one recorded unstarted replacement", err)
	}
	member := position.Members[0]
	work, err := (reviewCallsRecordedBindingV8{}).hydrateWaveMember(f.reader, state, position, member)
	if err != nil {
		t.Fatal(err)
	}
	decision, err := readJSON[AssignmentDecisionV1](f.reader, *member.Row.DecisionRef)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := resolveCapturedWaveRecovery(f.reader, admitted.State, description, position, member, work, decision); err != nil {
		t.Fatal("genuine actual recovery authority was refused", err)
	}
	before := waveManagedSnapshot(t, f.path)
	for _, fault := range []string{"action-downgrade", "different-eligible-target", "role", "member", "instruction", "canonical-contract", "generation-contract", "projection", "downstream", "configuration"} {
		t.Run(fault, func(t *testing.T) {
			m, w, d := member, work, decision
			switch fault {
			case "action-downgrade":
				d.Action = "retry_same_target"
				w.call.Target.TargetRef = f.failure.Target
			case "different-eligible-target":
				w.call.Target.TargetRef = f.peers["systems_architect"].SelectedTargetRef
			case "role":
				m.Owner.RoleID = "qa_contracts_engineer"
			case "member":
				m.Owner.MemberID = "qa_contracts_engineer"
			case "instruction":
				m.Owner.RoleInstructionRef = *f.peers["systems_architect"].SelectedValueRef
			case "canonical-contract":
				m.Owner.CanonicalResponseContractRef = *f.peers["systems_architect"].SelectedValueRef
			case "generation-contract":
				m.Owner.GenerationProjectionRef = *f.peers["systems_architect"].SelectedValueRef
			case "projection":
				m.Owner.ProjectionRef = "foreign-projection"
			case "downstream":
				m.Owner.RequiredDownstreamProjectionRefs = append(append([]string{}, m.Owner.RequiredDownstreamProjectionRefs...), "foreign-projection")
			case "configuration":
				m.Owner.ConfigurationResolutionRef = *f.peers["systems_architect"].SelectedValueRef
			}
			if _, err := resolveCapturedWaveRecovery(f.reader, admitted.State, description, position, m, w, d); err == nil {
				t.Fatal("counterfactual current recovery publication gained execution authority")
			}
		})
	}
	if !reflect.DeepEqual(before, waveManagedSnapshot(t, f.path)) || len(roleAttempts(t, f.path)) != 6 {
		t.Fatal("authority inspection changed native state or started the replacement")
	}
}

func TestReviewRetargetAcceptedPrefixReentry(t *testing.T) {
	for _, cut := range []string{"before-answer", "after-answer", "partial-publication", "complete-pre-dispatch"} {
		t.Run(cut, func(t *testing.T) {
			f := newReviewRetargetFixture(t)
			commitReviewRetargetBeforeDispatch(t, f)
			admitted, err := ReadReducedRunLogV2(f.reader, f.path)
			if err != nil || admitted.FirstUnreadable != nil || len(roleAttempts(t, f.path)) != 6 {
				t.Fatal("pre-dispatch capture already started a replacement", err)
			}
			logPath := filepath.Join(f.path, store.RunLogV2Name)
			wire, err := os.ReadFile(logPath)
			if err != nil {
				t.Fatal(err)
			}
			answer := -1
			for i, entry := range admitted.Entries {
				if entry.Kind == "interaction_answered" {
					answer = i
				}
			}
			if answer < 0 {
				t.Fatal("actual accepted answer is missing")
			}
			count := len(admitted.Entries)
			switch cut {
			case "before-answer":
				count = answer
			case "after-answer":
				count = answer + 1
			case "partial-publication":
				count = min(answer+3, count)
			}
			if err := os.WriteFile(logPath, bytes.Join(bytes.SplitAfter(wire, []byte{'\n'})[:count], nil), 0600); err != nil {
				t.Fatal(err)
			}
			result, err := (Service{}).Continue(context.Background(), f.path)
			if err != nil || result.Run == nil {
				t.Fatal("captured retarget prefix failed to resume", err)
			}
			if cut != "before-answer" {
				current := readRunState(t, f.path)
				if current.Terminal == nil || current.ReviewControl.CompletedReviewRef == nil || current.PendingInteraction != nil {
					t.Fatal("admitted retarget did not complete Review factually")
				}
			}
			want := 7
			if cut == "before-answer" {
				want = 6
				current := readRunState(t, f.path)
				if current.PendingInteraction == nil || current.PendingInteraction.InteractionRef != f.state.PendingInteraction.InteractionRef {
					t.Fatal("unadmitted answer bytes became operator authority")
				}
			}
			if len(roleAttempts(t, f.path)) != want {
				t.Fatal("retarget prefix lost or duplicated native attempts")
			}
			for repeat := 0; repeat < 2; repeat++ {
				if _, err := (Service{}).Continue(context.Background(), f.path); err != nil || len(roleAttempts(t, f.path)) != want {
					t.Fatal("retarget reopen repeated completed peer or replacement", err)
				}
			}
			for _, row := range readRunState(t, f.path).AssignmentExecution.Assignments {
				owner, err := readJSON[AssignmentV1](f.reader, row.AssignmentArtifactRef)
				if err != nil {
					t.Fatal(err)
				}
				if peer, exists := f.peers[owner.RoleID]; exists && !reflect.DeepEqual(peer, row) {
					t.Fatal("retarget re-entry changed a selected original peer")
				}
			}
		})
	}
}
