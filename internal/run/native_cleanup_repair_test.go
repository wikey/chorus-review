package run

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/review"
)

// This is an isolated native-fixture journey, not evidence about a live route
// or the frozen blocked review. The actual external fake clients cross the
// production Service/RunAttemptV2 boundary; no retry answer is submitted.
func TestNativeCleanupRepairReviewFailureOpensSharedRecoveryWithoutReplay(t *testing.T) {
	root := t.TempDir()
	helper := buildFixture(t)
	selection := contrastoSelection(t, root, helper, nil, "")
	selection.Profile.FramingChorus, selection.Profile.OptionsChorus, selection.Deliberation = nil, nil, nil
	selection.Profile.ReviewChorus.MinSuccessfulRoles = 5
	selection.Profile.ReviewChorus.AutomaticFallbackTolerance = 0

	selectedTargets := map[string]string{}
	for i := range selection.Roles {
		role := &selection.Roles[i]
		ref := fmt.Sprintf("native-review-%s", role.Role.RoleID)
		environment := []string{}
		if role.Role.RoleID == "documentation_writer" {
			// The real selected fixture process starts, fails before MCP submit,
			// and returns its ordinary non-zero client status.
			environment = []string{"CHORUS_FIXTURE_FAIL_BEFORE_INITIALIZE=1"}
		}
		target := fixtureTargetV3(t, ref, "fixture-v2", helper, environment, 20000)
		selection.CapturedTargets = append(selection.CapturedTargets, target)
		role.Targets = []catalog.ResolvedTarget{target}
		role.Role.OrderedTargetAliases = []string{target.TargetRef}
		selectedTargets[role.Role.RoleID] = target.TargetRef
		for j := range selection.Profile.ReviewChorus.Roles {
			if selection.Profile.ReviewChorus.Roles[j].RoleID == role.Role.RoleID {
				selection.Profile.ReviewChorus.Roles[j].OrderedTargetAliases = []string{target.TargetRef}
			}
		}
	}
	selection.Profile.ReviewChorus.RequiredRoles = []string{"systems_architect", "radical_pragmatist"}

	result, err := (Service{}).Sing(context.Background(), newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection).Input)
	if err != nil || result.Run == nil {
		t.Fatalf("native Review failure journey: result=%+v err=%v", result, err)
	}
	path := *result.Run
	reader := mustReader(t, path)
	admitted, err := ReadReducedRunLogV2(reader, path)
	if err != nil || admitted.FirstUnreadable != nil {
		t.Fatalf("native Review log: %v unreadable=%+v", err, admitted.FirstUnreadable)
	}
	state := stateFromReducedRunLogV2(admitted.State)
	if state.PendingInteraction == nil {
		t.Fatal("failed native Review role did not open the genuine shared recovery interaction")
	}
	interaction := admitted.State.Interactions[state.PendingInteraction.InteractionRef]
	if interaction.Recovery == nil || len(interaction.Recovery.Failures) != 1 {
		t.Fatalf("native Review recovery failures=%+v, want exactly the failed role", interaction.Recovery)
	}
	failure := interaction.Recovery.Failures[0]
	if failure.Step != "review" || failure.Role != "documentation_writer" || failure.Target != selectedTargets[failure.Role] {
		t.Fatalf("recovery did not retain the failed original assignment/target: %+v", failure)
	}

	rows := map[string]AssignmentState{}
	for _, row := range state.AssignmentExecution.Assignments {
		owner, readErr := readJSON[AssignmentV1](reader, row.AssignmentArtifactRef)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if owner.StepRef == "review" {
			rows[owner.RoleID] = row
		}
	}
	if len(rows) != 6 {
		t.Fatalf("original Review assignments=%d, want all six: %+v", len(rows), rows)
	}
	for _, role := range []string{"systems_architect", "product_manager", "documentation_writer", "qa_contracts_engineer", "runtime_reliability_engineer", "radical_pragmatist"} {
		row, ok := rows[role]
		if !ok || len(row.AttemptRefs) != 1 {
			t.Fatalf("%s did not retain exactly one original attempt: %+v", role, row)
		}
		attempt, readErr := readJSON[reviewAttemptWire](reader, row.AttemptRefs[0])
		if readErr != nil || attempt.TargetRef != selectedTargets[role] || attempt.ProcessObservationRef == nil {
			t.Fatalf("%s lost exact selected target or native process evidence: %+v err=%v", role, attempt, readErr)
		}
		process, readErr := readJSON[inferenceProcessRecordV2](reader, *attempt.ProcessObservationRef)
		if readErr != nil || process.Process == nil || !process.Process.Started || !process.Evidence.Cleanup.Clean {
			t.Fatalf("%s lacks actual selected-client status or source-owned cleanup proof: %+v err=%v", role, process, readErr)
		}
		if role == "documentation_writer" {
			if row.Status == "selected" || process.Process.ExitCode == nil || *process.Process.ExitCode == 0 || process.Evidence.Marker || process.Evidence.Submission.AdmissionResult == "accepted" {
				t.Fatalf("failed role lacks ordinary non-submit client failure: row=%+v process=%+v", row, process)
			}
			continue
		}
		if row.Status != "selected" || row.SelectedValueRef == nil || row.SelectedTargetRef != selectedTargets[role] || process.Process.ExitCode == nil || *process.Process.ExitCode != 0 || !process.Evidence.Marker || process.Evidence.Submission.AdmissionResult != "accepted" {
			t.Fatalf("accepted peer %s lost canonical result or exact target: row=%+v process=%+v", role, row, process)
		}
		content, readErr := reader.ReadBlob(*row.SelectedValueRef)
		if readErr != nil {
			t.Fatal(readErr)
		}
		parsed, value := review.Decode(content)
		if !parsed.Parsed || value == nil || len(value.Findings) == 0 {
			t.Fatalf("accepted peer %s did not retain its canonical Review artifact", role)
		}
	}
	if len(roleAttempts(t, path)) != 6 {
		t.Fatalf("native attempts were replayed before an operator answer: %d, want exactly six", len(roleAttempts(t, path)))
	}
	for _, entry := range admitted.Entries {
		if entry.Kind == "interaction_answered" {
			t.Fatalf("pre-answer native journey contains an operator answer: %+v", entry)
		}
	}
	facts, err := json.Marshal(map[string]any{"scope": "isolated native Review failure/recovery fixture; no operator answer or live-route qualification", "pending": state.PendingInteraction, "recovery": interaction.Recovery, "original_assignments": rows, "selected_targets": selectedTargets, "native_attempt_count": len(roleAttempts(t, path))})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("NATIVE_CLEANUP_REPAIR_REVIEW %s", facts)
}
