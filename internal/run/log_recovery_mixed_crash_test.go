package run

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/store"
)

type mixedRecoveryFixture struct {
	run, responsePath, interaction string
	step, target                   string
	reader                         *store.Store
	state                          State
	brief                          assignmentRecoveryBriefV1
	exact                          []byte
}

func setupMixedRecoveryFixture(t *testing.T) mixedRecoveryFixture {
	return setupMixedRecoveryFixtureWithModes(t, map[string]string{"systems_architect": "ballot-invalid", "radical_pragmatist": "ballot-invalid"})
}

// Historical mode names select first/third or all three members of the current
// pinned raw-ballot roster. No Grouping profile/configuration is translated.
func setupMixedRecoveryFixtureWithModes(t *testing.T, modes map[string]string) mixedRecoveryFixture {
	t.Helper()
	indices := map[string]int{"systems_architect": 4, "product_manager": 5, "radical_pragmatist": 6}
	if len(modes) < 1 || len(modes) > 3 {
		t.Fatal("native recovery fixture requires one to three failed current members")
	}
	tasks := []string{}
	for role, mode := range modes {
		number, ok := indices[role]
		if !ok || mode != "ballot-invalid" && mode != "ballot-three-invalid" {
			t.Fatal("unsupported historical mixed-case selector", role, mode)
		}
		tasks = append(tasks, fmt.Sprintf("framing-ballot-%06d", number))
	}
	t.Setenv("CHORUS_FIXTURE_INVALID_TASKS", strings.Join(tasks, ","))
	var fixture mixedRecoveryFixture
	observe := func(t *testing.T, root, _, path string, state State, _ semanticQuestionBriefV1) {
		reader := mustReader(t, path)
		if state.PendingInteraction == nil || stepByRef(&state, "framing_ballots") == nil || state.Configuration.Resolution.ArtifactType != ConfigurationResolutionArtifactV8 {
			t.Fatal("native mixed fixture did not reach current raw-ballot recovery")
		}
		brief, err := readJSON[assignmentRecoveryBriefV1](reader, state.PendingInteraction.Brief)
		if err != nil || len(brief.Facts.Unresolved) != len(modes) {
			t.Fatalf("native mixed failed-member set differs: %v %+v", err, brief.Facts.Unresolved)
		}
		selected, err := readSelectedBallotInputV8(reader, state)
		if err != nil || len(selected.Input.Findings) == 0 {
			t.Fatal("native mixed fixture lacks actual selected findings", err)
		}
		response := deliberate.RawFindingBallotResponse{Judgments: []deliberate.RawFindingJudgment{}}
		for _, finding := range selected.Input.Findings {
			response.Judgments = append(response.Judgments, deliberate.RawFindingJudgment{FindingRef: finding.Finding.StableFindingRef, Disposition: "build", MajorEffort: false, Rationale: "The recorded bounded correction is ready to build.", Amendments: []deliberate.FindingBoundaryAmendment{}})
		}
		exact, err := json.Marshal(response)
		if err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(root, "accepted-raw-ballot.json")
		if err := os.WriteFile(file, exact, 0600); err != nil {
			t.Fatal(err)
		}
		log, err := ReadReducedRunLogV2(reader, path)
		if err != nil || log.FirstUnreadable != nil {
			t.Fatal("native mixed log", err)
		}
		failures := log.State.Interactions[state.PendingInteraction.InteractionRef].Recovery.Failures
		remap := ""
		selectedFailure := failures[min(1, len(failures)-1)]
		for _, target := range selectedFailure.CompatibleTargets {
			if target != selectedFailure.Target {
				remap = target
				break
			}
		}
		if remap == "" && brief.Facts.FactsSchema != scopedAssignmentRecoveryFacts {
			t.Fatal("mixed fixture lacks an actual distinct captured compatible target")
		}
		fixture = mixedRecoveryFixture{run: path, responsePath: file, interaction: state.PendingInteraction.InteractionRef, reader: reader, state: state, brief: brief, exact: exact, step: "framing_ballots", target: remap}
	}
	exerciseCompositionLegacyCutoverWithAction(t, 4, false, false, "capture_pending_mixed", observe)
	if fixture.run == "" {
		t.Fatal("native mixed pending observer did not run")
	}
	return fixture
}

func mixedRecoveryAnswer(f mixedRecoveryFixture, second string) map[string]any {
	sum := sha256.Sum256(f.exact)
	schema := "chorus-review.assignment-recovery-response.v1"
	other := map[string]any{"assignment_ref": f.brief.Facts.Unresolved[1].AssignmentRef, "action": second, "target_ref": f.target}
	if f.brief.Facts.FactsSchema == scopedAssignmentRecoveryFacts {
		schema = scopedAssignmentRecoveryResponse
		if second == "retry_same_target" {
			delete(other, "target_ref")
		}
	}
	return map[string]any{"response_schema": schema, "action": "resolve_assignments", "assignment_actions": []any{
		map[string]any{"assignment_ref": f.brief.Facts.Unresolved[0].AssignmentRef, "action": "operator_supply_response", "response_path": f.responsePath, "response_sha256": hex.EncodeToString(sum[:]), "preparation": "manual"},
		other,
	}}
}

func fixtureMixedRecoveryAcceptedAnswer(f mixedRecoveryFixture) map[string]any {
	action := "dispatch_target"
	if f.brief.Facts.FactsSchema == scopedAssignmentRecoveryFacts {
		action = "retry_same_target"
	}
	return mixedRecoveryAnswer(f, action)
}

func TestMixedValidityRecoveryRefusesFirstMiddleAndLastBeforeAnyEffect(t *testing.T) {
	for _, invalid := range []int{0, 1, 2} {
		t.Run(fmt.Sprintf("invalid-index-%d", invalid), func(t *testing.T) {
			f := setupMixedRecoveryFixtureWithModes(t, map[string]string{"systems_architect": "ballot-three-invalid", "product_manager": "ballot-three-invalid", "radical_pragmatist": "ballot-three-invalid"})
			if len(f.brief.Facts.Unresolved) != 3 {
				t.Fatalf("need three failed assignments in one recovery: %+v", f.brief.Facts.Unresolved)
			}
			before, err := testProjectedStateBytes(f.run)
			if err != nil {
				t.Fatal(err)
			}
			admitted, err := ReadReducedRunLogV2(f.reader, f.run)
			if err != nil {
				t.Fatal(err)
			}
			checksum := sha256.Sum256(f.exact)
			actions := []any{}
			for i, row := range f.brief.Facts.Unresolved {
				digest := hex.EncodeToString(checksum[:])
				if i == invalid {
					digest = strings.Repeat("0", 64)
				}
				actions = append(actions, map[string]any{"assignment_ref": row.AssignmentRef, "action": "operator_supply_response", "response_path": f.responsePath, "response_sha256": digest, "preparation": "manual"})
			}
			answer := map[string]any{"response_schema": "chorus-review.assignment-recovery-response.v1", "action": "resolve_assignments", "assignment_actions": actions}
			if _, err = submitReviewCue(t, f.run, f.interaction, answer); err == nil {
				t.Fatal("mixed-validity whole answer accepted")
			}
			after, err := testProjectedStateBytes(f.run)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatalf("mixed-validity answer changed state: %v", err)
			}
			replayed, err := ReadReducedRunLogV2(f.reader, f.run)
			if err != nil || len(replayed.Entries) != len(admitted.Entries) {
				t.Fatalf("mixed-validity answer changed log: %v", err)
			}
			if _, err = f.reader.ReadBlob(store.ContentRef{BlobRef: "sha256:" + hex.EncodeToString(checksum[:]), ByteLength: int64(len(f.exact))}); err == nil {
				t.Fatal("rejected whole answer retained valid peer bytes")
			}
		})
	}
}

func TestPureMixedRecoveryRefusesLastActionBeforeAnyEffect(t *testing.T) {
	f := setupMixedRecoveryFixture(t)
	before, err := testProjectedStateBytes(f.run)
	if err != nil {
		t.Fatal(err)
	}
	admitted, err := ReadReducedRunLogV2(f.reader, f.run)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = submitReviewCue(t, f.run, f.interaction, mixedRecoveryAnswer(f, "invented_action")); err == nil {
		t.Fatal("accepted a mixed answer with a late invalid action")
	}
	after, err := testProjectedStateBytes(f.run)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("late invalid action changed stored state: %v", err)
	}
	replayed, err := ReadReducedRunLogV2(f.reader, f.run)
	if err != nil || len(replayed.Entries) != len(admitted.Entries) {
		t.Fatalf("late invalid action changed log: %v", err)
	}
	sum := sha256.Sum256(f.exact)
	if _, err = f.reader.ReadBlob(store.ContentRef{BlobRef: "sha256:" + hex.EncodeToString(sum[:]), ByteLength: int64(len(f.exact))}); err == nil {
		t.Fatal("late invalid action retained the valid peer's response bytes")
	}
}

func assertAcceptedCaptureMatchesLog(t *testing.T, reader *store.Store, admitted AdmittedRunLogV2, id string) {
	t.Helper()
	interaction := admitted.State.Interactions[id]
	if interaction.Capture == nil || interaction.Answer == nil {
		t.Fatal("accepted mixed answer lacks required predispatch capture")
	}
	capture, err := readJSON[recoveryCommitCaptureV1](reader, *interaction.Capture)
	if err != nil || capture.validateIdentity(admitted.State.RunID, id, *interaction.Answer) != nil {
		t.Fatalf("invalid captured predispatch effect: %v", err)
	}
	answerAt := -1
	for i, e := range admitted.Entries {
		if e.Kind == "interaction_answered" && e.Facts["interaction_id"] == id {
			answerAt = i
			break
		}
	}
	if answerAt < 0 || answerAt+len(capture.PreDispatch) >= len(admitted.Entries) {
		t.Fatal("captured effect outlasts actual predispatch prefix")
	}
	for i, want := range capture.PreDispatch {
		got := admitted.Entries[answerAt+1+i]
		facts, marshalErr := json.Marshal(got.Facts)
		var normalized any
		decoder := json.NewDecoder(bytes.NewReader(want.Facts))
		decoder.UseNumber()
		decodeErr := decoder.Decode(&normalized)
		if marshalErr != nil || decodeErr != nil || got.Kind != want.Kind || !reflect.DeepEqual(got.Refs, want.Refs) || !reflect.DeepEqual(got.StepRef, want.StepRef) || !reflect.DeepEqual(got.StageRef, want.StageRef) || !reflect.DeepEqual(got.Facts, normalized) {
			t.Fatalf("captured effect %d is not the original emitted fact: got-kind=%s want-kind=%s got-facts=%s want-facts=%s err=%v decode=%v", i, got.Kind, want.Kind, facts, want.Facts, marshalErr, decodeErr)
		}
	}
}

func TestAcceptedMixedRecoveryResumesAfterPartialPostAnswerLine(t *testing.T) {
	for _, kind := range []string{"interaction_answered", "revision_recorded", "step_inputs_recorded", "assignment_recorded", "wave_recorded", "artifact_published", "call_authorized"} {
		t.Run(kind, func(t *testing.T) { runAcceptedMixedRecoveryCrash(t, kind) })
	}
}

func runAcceptedMixedRecoveryCrash(t *testing.T, afterKind string) {
	t.Helper()
	f := setupMixedRecoveryFixture(t)
	result, err := submitReviewCue(t, f.run, f.interaction, fixtureMixedRecoveryAcceptedAnswer(f))
	if err != nil || result.Run == nil {
		t.Fatalf("mixed acceptance: %+v %v", result, err)
	}
	captureStoredReplayBoundary(t, f.run, "Service.Cue", "recovery/mixed-accepted")
	uninterrupted, err := ReadReducedRunLogV2(f.reader, f.run)
	if err != nil || uninterrupted.FirstUnreadable != nil {
		t.Fatalf("mixed log: %v %+v", err, uninterrupted.FirstUnreadable)
	}
	assertAcceptedCaptureMatchesLog(t, f.reader, uninterrupted, f.interaction)
	line, err := os.ReadFile(filepath.Join(f.run, store.RunLogV2Name))
	if err != nil {
		t.Fatal(err)
	}
	answer, cut := 0, 0
	for i, e := range uninterrupted.Entries {
		if e.Kind == "interaction_answered" && e.Facts["interaction_id"] == f.interaction {
			answer = i + 1
			if afterKind == "interaction_answered" {
				cut = answer
				break
			}
			continue
		}
		if answer > 0 && e.Kind == afterKind {
			cut = i + 1
			break
		}
	}
	if cut == 0 {
		t.Fatalf("mixed answer did not reach requested post-answer %s line", afterKind)
	}
	for i := answer; i < cut; i++ {
		t.Logf("mixed post-answer fact %d=%s", i+1, uninterrupted.Entries[i].Kind)
	}
	if err = os.WriteFile(filepath.Join(f.run, store.RunLogV2Name), bytes.Join(bytes.SplitAfter(line, []byte{'\n'})[:cut], nil), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Lstat(filepath.Join(f.run, "state.yaml")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err = os.Remove(f.responsePath); err != nil {
		t.Fatal(err)
	}
	partial, e := ReadReducedRunLogV2(f.reader, f.run)
	if e != nil || partial.FirstUnreadable != nil {
		t.Fatalf("partial prefix unreadable: %v %+v", e, partial.FirstUnreadable)
	}
	for _, failed := range partial.State.Interactions[f.interaction].Recovery.Failures {
		t.Logf("partial failed assignment index=%d state=%+v", failed.AssignmentIndex, partial.State.AssignmentExecution.Assignments[failed.AssignmentIndex])
	}
	t.Logf("partial input=%d output=%d assignments=%d next-assignment=%d last-input=%+v answer=%+v", len(partial.State.Steps[f.step].Inputs), len(partial.State.Steps[f.step].Outputs), len(partial.State.AssignmentExecution.Assignments), partial.State.AssignmentExecution.NextAssignmentNumber, partial.State.Steps[f.step].Inputs[len(partial.State.Steps[f.step].Inputs)-1], partial.State.Interactions[f.interaction].Answer)
	_, err = (Service{}).Continue(context.Background(), f.run)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			t.Fatalf("partial accepted answer reopened operator file: %v", err)
		}
		t.Fatalf("partial accepted answer did not complete exact missing work: %v", err)
	}
	captureStoredReplayBoundary(t, f.run, "Service.Continue", "recovery/mixed-partial-reopened")
	recovered, err := ReadReducedRunLogV2(f.reader, f.run)
	if err != nil || recovered.FirstUnreadable != nil || len(recovered.State.Attempts) != len(uninterrupted.State.Attempts) {
		t.Fatalf("partial mixed acceptance did not restore exact original call count: %v %+v attempts=%d want=%d", err, recovered.FirstUnreadable, len(recovered.State.Attempts), len(uninterrupted.State.Attempts))
	}
	if len(recovered.State.Calls) != len(uninterrupted.State.Calls) {
		t.Fatalf("reopen repeated a captured authorization: calls=%d want=%d", len(recovered.State.Calls), len(uninterrupted.State.Calls))
	}
	for id, want := range uninterrupted.State.Attempts {
		got, ok := recovered.State.Attempts[id]
		if !ok || got.Target != want.Target || got.Outcome != want.Outcome || got.Status != want.Status {
			t.Fatalf("partial mixed answer lost or replaced attempt %s: got=%+v want=%+v", id, got, want)
		}
	}
	before := stepByRefStateFromLog(t, uninterrupted.State, f.step)
	after := stepByRefStateFromLog(t, recovered.State, f.step)
	beforeOperators := allArtifacts[OperatorStageResponseV1](f.reader, *before, "chorus-review.operator-stage-response.v1")
	afterOperators := allArtifacts[OperatorStageResponseV1](f.reader, *after, "chorus-review.operator-stage-response.v1")
	if len(beforeOperators) != 1 || len(afterOperators) != 1 || afterOperators[0].ExactResponseRef != beforeOperators[0].ExactResponseRef || afterOperators[0].StageSummary.State != "selected" {
		t.Fatalf("partial mixed answer lost selected authored ballot: before=%+v after=%+v", beforeOperators, afterOperators)
	}
}
