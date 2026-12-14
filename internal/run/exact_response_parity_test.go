package run

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/responsecontract"
	"github.com/wikey/chorus-review/internal/store"
)

// The fake client emits the duplicate member body as raw tools/call arguments
// only for the named assignment, so neither the map decode nor an MCP re-marshal
// can erase the duplicate or change the body under test. The operator file is
// written from that same emission.
func TestExactResponseSeamPair(t *testing.T) {
	mode := os.Getenv("CHORUS_EXACT_RESPONSE_MODE")
	t.Run("provider_writer_and_recovery", func(t *testing.T) {
		runExactResponseSeam(t, mode)
	})
}

func runExactResponseSeam(t *testing.T, mode string) {
	probeRoot := t.TempDir()
	exactPath := filepath.Join(probeRoot, "exact-arguments.json")
	launchPath := filepath.Join(probeRoot, "launches")
	t.Setenv("CHORUS_FIXTURE_COUNT_FILE", launchPath)
	t.Setenv("CHORUS_FIXTURE_DUPLICATE_NAME_TASK", "framing-ballot-000004")
	t.Setenv("CHORUS_FIXTURE_DUPLICATE_NAME_BYTES", exactPath)
	exerciseCompositionLegacyCutoverWithAction(t, 4, false, false, "capture_pending_mixed", func(t *testing.T, root, installed, path string, state State, _ semanticQuestionBriefV1) {
		reader := mustReader(t, path)
		before, err := ReadReducedRunLogV2(reader, path)
		if err != nil || before.FirstUnreadable != nil || state.PendingInteraction == nil {
			t.Fatalf("actual Ballot recovery not pending: %v", err)
		}
		id := state.PendingInteraction.InteractionRef
		interaction := before.State.Interactions[id]
		if interaction.Recovery == nil || len(interaction.Recovery.Failures) != 1 {
			t.Fatal("expected one actual duplicate-member failure")
		}
		failure := interaction.Recovery.Failures[0]
		row := before.State.AssignmentExecution.Assignments[failure.AssignmentIndex]
		attempt, err := readJSON[inferenceAttemptWire](reader, row.AttemptRefs[len(row.AttemptRefs)-1])
		if err != nil || attempt.ProcessObservationRef == nil {
			t.Fatalf("missing attempt evidence: %v", err)
		}
		process, err := readJSON[inferenceProcessRecordV2](reader, *attempt.ProcessObservationRef)
		if err != nil {
			t.Fatal(err)
		}
		exact, err := os.ReadFile(exactPath)
		if err != nil || !bytes.Contains(exact, []byte(`"rationale":"first fixture value","rationale":`)) {
			t.Fatalf("exact duplicate bytes did not come from the fixture: %v", err)
		}
		digest := sha256.Sum256(exact)
		digestHex := hex.EncodeToString(digest[:])
		projection := capturedGeneration(t, reader, attempt)
		sealed := sealedExactRecords(t, path, process.Nonce, projection.GenerationSchemaSHA256, exact)
		if len(sealed) != 1 {
			t.Fatalf("expected exactly one self-verified MCP record for the emitted bytes; got %d", len(sealed))
		}
		if process.Evidence.Submission.SubmissionSHA256 != "sha256:"+digestHex {
			t.Fatalf("sealed digest differs from the emitted body: %s", process.Evidence.Submission.SubmissionSHA256)
		}
		if mode == "baseline" {
			assertExactResponseBaseline(t, reader, attempt, process, projection, failure, exact)
		} else {
			assertExactResponseCandidate(t, reader, attempt, process, failure)
		}
		assertExactOperatorSeam(t, root, installed, reader, path, before, id, interaction, failure, exact, digestHex, mode)
	})
}

func capturedGeneration(t *testing.T, reader *store.Store, attempt inferenceAttemptWire) *request.GenerationProjection {
	t.Helper()
	wire, err := reader.ReadBlob(attempt.RequestRef)
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := request.DecodeCapturedExecutorRequestV8(wire)
	if err != nil || envelope.ResponseContract.GenerationProjection == nil {
		t.Fatalf("captured generation contract unavailable: %v", err)
	}
	return envelope.ResponseContract.GenerationProjection
}

func sealedExactRecords(t *testing.T, path, nonce, schemaDigest string, exact []byte) []inference.AdmittedSubmission {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(path, "attempts", "*", "evidence", "submission-record.json"))
	if err != nil {
		t.Fatal(err)
	}
	matched := []inference.AdmittedSubmission{}
	for _, file := range files {
		record, err := inference.ReadRecord(filepath.Dir(file), nonce, schemaDigest)
		if err == nil && record.Record.Writer == inference.WriterMCPStdioServer && bytes.Equal(record.Content, exact) && record.SelfVerified {
			matched = append(matched, record)
		}
	}
	return matched
}

// The pre-change product accepted the generation-valid duplicate body and
// refused it only at canonical Framing admission, which projected malformed.
func assertExactResponseBaseline(t *testing.T, reader *store.Store, attempt inferenceAttemptWire, process inferenceProcessRecordV2, projection *request.GenerationProjection, failure ComputedRecoveryFailure, exact []byte) {
	t.Helper()
	if _, err := responsecontract.Validate(projection.GenerationSchema, exact); err != nil {
		t.Fatalf("baseline fixture must be generation-valid: %v", err)
	}
	if process.Evidence.Outcome != inference.OutcomeAccepted || process.Evidence.Submission.AdmissionResult != inference.AdmissionAccepted || attempt.ProviderContentRef == nil {
		t.Fatalf("baseline writer did not accept the shape: %+v", process.Evidence.Submission)
	}
	if attempt.AdmissionFactRef == nil {
		t.Fatal("baseline canonical rejection has no admission fact")
	}
	fact, err := readJSON[ModelCallAdmissionV1](reader, *attempt.AdmissionFactRef)
	if err != nil || fact.Outcome != "canonical_invalid" || fact.StructuredValueRef != nil {
		t.Fatalf("canonical duplicate rejection not observed: %+v %v", fact, err)
	}
	if failure.Reason != "malformed" {
		t.Fatalf("baseline recovery reason changed: %s", failure.Reason)
	}
}

// The candidate seals the same exact bytes as an invalid submission at the
// writer. The coarse class is unchanged and no cause is persisted, so the
// approved label change is missing; everything else stays baseline.
func assertExactResponseCandidate(t *testing.T, reader *store.Store, attempt inferenceAttemptWire, process inferenceProcessRecordV2, failure ComputedRecoveryFailure) {
	t.Helper()
	if process.Evidence.Outcome != inference.OutcomeSchemaInvalid || process.Evidence.Submission.AdmissionResult != inference.AdmissionSchemaInvalid {
		t.Fatalf("writer did not seal a duplicate refusal as invalid: %+v", process.Evidence)
	}
	if attempt.ProviderContentRef != nil || attempt.WrapperObservationRef == nil {
		t.Fatal("duplicate refusal exposed accepted provider content")
	}
	if attempt.AdmissionFactRef == nil {
		t.Fatal("duplicate refusal lost its ordinary model-call admission fact")
	}
	fact, err := readJSON[ModelCallAdmissionV1](reader, *attempt.AdmissionFactRef)
	if err != nil || fact.Outcome != "absent" || fact.DesignatedContentRef != nil || fact.StructuredValueRef != nil || fact.CanonicalStatus != "not_evaluated" {
		t.Fatalf("duplicate refusal admitted a value: %+v %v", fact, err)
	}
	if failure.Reason != "missing" || failure.Target == "" || !containsString(failure.Actions, "retry") || !containsString(failure.Actions, "supply") || !containsString(failure.Actions, "stop") {
		t.Fatalf("candidate recovery differs beyond the approved label: %+v", failure)
	}
}

func assertExactOperatorSeam(t *testing.T, root, installed string, reader *store.Store, path string, before AdmittedRunLogV2, id string, interaction ReducedLogInteraction, failure ComputedRecoveryFailure, exact []byte, digestHex, mode string) {
	t.Helper()
	launches, err := os.ReadFile(filepath.Join(root, "..", "launches"))
	if err != nil {
		launches = nil
	}
	operatorPath := filepath.Join(root, "operator-exact-ballot.json")
	if err := os.WriteFile(operatorPath, exact, 0600); err != nil {
		t.Fatal(err)
	}
	answer := writeStructuredCue(t, root, "exact-ballot-cue.yaml", id, map[string]any{
		"response_schema": fixtureRecoveryResponseSchema(t, interaction), "action": "resolve_assignments",
		"assignment_actions": []any{map[string]any{"assignment_ref": failure.Assignment, "action": "operator_supply_response", "response_path": operatorPath, "response_sha256": digestHex, "preparation": "manual"}},
	})
	out, refuseErr := parallelFixtureCLI(t.Context(), installed, "cue", path, "--answer", answer)
	if refuseErr == nil {
		t.Fatalf("duplicate operator supply was accepted: %s", out)
	}
	after, err := ReadReducedRunLogV2(reader, path)
	if err != nil || after.FirstUnreadable != nil {
		t.Fatalf("refused supply damaged the log: %v output=%s", err, out)
	}
	t.Logf("refusal output: %s", out)
	if !reflect.DeepEqual(after.State.PendingInteraction, before.State.PendingInteraction) || len(after.State.Attempts) != len(before.State.Attempts) {
		t.Fatal("duplicate refusal changed pending authority or launched an attempt")
	}
	if mode == "baseline" {
		if !reflect.DeepEqual(after.Entries, before.Entries) || !strings.Contains(string(out), "operator_response_rejected") {
			t.Fatalf("baseline refusal was not a silent no-op: %s", out)
		}
		if got, readErr := os.ReadFile(filepath.Join(root, "..", "launches")); readErr == nil && !bytes.Equal(launches, got) {
			t.Fatal("baseline refusal launched another client")
		}
		return
	}
	assertDuplicateRefusalFact(t, after, before, id, interaction.Revision)
	if strings.Count(string(out), duplicateOperatorResponse) != 1 || strings.Contains(string(out), "rationale") {
		t.Fatalf("candidate refusal diagnostic is not the fixed non-echoing reason: %s", out)
	}
	if got, readErr := os.ReadFile(filepath.Join(root, "..", "launches")); readErr == nil && !bytes.Equal(launches, got) {
		t.Fatal("candidate refusal launched another client")
	}
	if got, readErr := os.ReadFile(operatorPath); readErr != nil || !bytes.Equal(got, exact) {
		t.Fatal("refusal consumed or rewrote the operator's rejected file")
	}
	corrected, err := correctedBallotSupply(t, reader, path, id, failure)
	if err != nil {
		t.Fatal(err)
	}
	if out, err = parallelFixtureCLI(t.Context(), installed, "cue", path, "--answer", corrected); err != nil {
		t.Fatalf("corrected supply did not commit against the same cue: %s %v", out, err)
	}
	accepted, err := ReadReducedRunLogV2(reader, path)
	if err != nil || accepted.FirstUnreadable != nil {
		t.Fatal(err)
	}
	if accepted.State.Interactions[id].Answer == nil || accepted.State.Interactions[id].Open || accepted.State.Interactions[id].RejectionReason != "operator_response_rejected" {
		t.Fatalf("accepted corrected supply did not answer the same interaction: %+v", accepted.State.Interactions[id])
	}
	answered := false
	for _, entry := range accepted.Entries[len(after.Entries):] {
		answered = answered || entry.Kind == "interaction_answered" && fmt.Sprint(entry.Facts["interaction_id"]) == id
	}
	if !answered {
		t.Fatal("corrected supply recorded no accepted answer for the refused interaction")
	}
	selected := 0
	for _, row := range accepted.State.AssignmentExecution.Assignments {
		if row.Status == "selected" && row.SelectedValueRef != nil {
			if owner, err := readJSON[AssignmentV1](reader, row.AssignmentArtifactRef); err == nil && owner.StepRef == "framing_ballots" {
				selected++
			}
		}
	}
	if selected == 0 {
		t.Fatal("corrected supply selected no accepted ballot value")
	}
}

func assertDuplicateRefusalFact(t *testing.T, after, before AdmittedRunLogV2, id string, revision int64) {
	t.Helper()
	if len(after.Entries) != len(before.Entries)+1 {
		t.Fatalf("duplicate refusal appended %d entries", len(after.Entries)-len(before.Entries))
	}
	entry := after.Entries[len(after.Entries)-1]
	if entry.Kind != "interaction_rejected" || len(entry.Refs) != 0 || entry.StageRef == nil || entry.StepRef == nil {
		t.Fatalf("refusal is not one ref-free interaction_rejected fact: %+v", entry)
	}
	if len(entry.Facts) != 3 || entry.Facts["interaction_id"] != id || entry.Facts["reason"] != "operator_response_rejected" || fmt.Sprint(entry.Facts["revision"]) != fmt.Sprint(revision) {
		t.Fatalf("refusal facts carry more than the fixed cause: %+v", entry.Facts)
	}
	if after.State.RunRevision != before.State.RunRevision {
		t.Fatal("refusal advanced the pending cue revision")
	}
	if after.State.Interactions[id].RejectionReason != "operator_response_rejected" {
		t.Fatal("refusal was not reduced onto the pending interaction")
	}
}

// correctedBallotSupply finds an authentic accepted raw ballot from the same
// stage and returns a cue that supplies it for the failed member.
func correctedBallotSupply(t *testing.T, reader *store.Store, path, id string, failure ComputedRecoveryFailure) (string, error) {
	t.Helper()
	state := readRunState(t, path)
	var response []byte
	for _, row := range state.AssignmentExecution.Assignments {
		if row.Status != "selected" || row.SelectedValueRef == nil {
			continue
		}
		owner, err := readJSON[AssignmentV1](reader, row.AssignmentArtifactRef)
		if err == nil && owner.StepRef == "framing_ballots" {
			response, err = reader.ReadBlob(*row.SelectedValueRef)
			if err != nil {
				return "", err
			}
			break
		}
	}
	if len(response) == 0 {
		return "", os.ErrNotExist
	}
	root := filepath.Dir(path)
	suppliedPath := filepath.Join(root, "corrected-ballot.json")
	if err := os.WriteFile(suppliedPath, response, 0600); err != nil {
		return "", err
	}
	digest := sha256.Sum256(response)
	admitted, err := ReadReducedRunLogV2(reader, path)
	if err != nil {
		return "", err
	}
	return writeStructuredCue(t, root, "corrected-ballot-cue.yaml", id, map[string]any{
		"response_schema": fixtureRecoveryResponseSchema(t, admitted.State.Interactions[id]), "action": "resolve_assignments",
		"assignment_actions": []any{map[string]any{"assignment_ref": failure.Assignment, "action": "operator_supply_response", "response_path": suppliedPath, "response_sha256": hex.EncodeToString(digest[:]), "preparation": "manual"}},
	}), nil
}
