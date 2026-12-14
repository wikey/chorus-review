package inference

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/responsecontract"
)

func fixtureAttempt(t *testing.T) Attempt {
	t.Helper()
	attempt, err := PrepareAttempt(t.TempDir(), testSchema)
	if err != nil {
		t.Fatalf("prepare attempt: %v", err)
	}
	return attempt
}

func seamTarget() SeamTarget {
	return SeamTarget{
		TargetRef: "fixture-target", Provider: "", Model: "fixture-v1", API: "",
		ExecutorKind: "in_process_fixture", CanonicalSchemaSHA256: digestHex(testSchema),
		ProjectionRef: "review-response-v1-shared-v2", GenerationSchemaSHA256: digestHex(testSchema),
		GenerationEnforcement: "submission_tool",
	}
}

// Journey 1: accepted submission with byte-identical custody from record to
// canonical decoder input, evidence tiered.
func TestJourney1AcceptedByteIdenticalCustody(t *testing.T) {
	attempt := fixtureAttempt(t)
	args := []byte(`{"answer":"custody"}`)
	if err := WriteStartedMarker(attempt.EvidenceDir, attempt.Nonce, "2025-06-18", true); err != nil {
		t.Fatal(err)
	}
	admission, err := WriteSubmission(attempt.EvidenceDir, attempt.Nonce, attempt.GenerationSchemaSHA256, testSchema, args, WriterControlledFixture, 1)
	if err != nil || admission != AdmissionAccepted {
		t.Fatalf("fixture submission: %q %v", admission, err)
	}
	admitted, err := ReadRecord(attempt.EvidenceDir, attempt.Nonce, attempt.GenerationSchemaSHA256)
	if err != nil {
		t.Fatalf("admission: %v", err)
	}
	marker, revision := ReadStartedMarker(attempt.EvidenceDir, attempt.Nonce)
	outcome := ResolveOutcome(ResolutionInput{MarkerPresent: marker, RecordState: RecordValid, Admission: admitted.AdmissionResult})
	if outcome != OutcomeAccepted || revision != "2025-06-18" {
		t.Fatalf("outcome=%q revision=%q", outcome, revision)
	}
	evidence := AttemptEvidence{Identity: FixtureIdentity(), Marker: marker, Revision: revision, Outcome: outcome, HostDeclared: NewHostDeclared("fixture self-description", nil)}
	observation := Observation(seamTarget(), admitted, evidence)
	if observation.Availability != "provider_content" || string(observation.ProviderContent) != string(args) {
		t.Fatalf("seam custody broken: %+v", observation)
	}
	if _, err = responsecontract.Validate(testSchema, observation.ProviderContent); err != nil {
		t.Fatalf("canonical decoder input rejected: %v", err)
	}
}

// Journey 2: schema-invalid submission — exact rejected bytes, distinct
// outcome, no repair.
func TestJourney2SchemaInvalidSubmission(t *testing.T) {
	attempt := fixtureAttempt(t)
	_ = WriteStartedMarker(attempt.EvidenceDir, attempt.Nonce, "2025-06-18", true)
	args := []byte(`{"wrong":"shape"}`)
	admission, err := WriteSubmission(attempt.EvidenceDir, attempt.Nonce, attempt.GenerationSchemaSHA256, testSchema, args, WriterControlledFixture, 1)
	if err != nil || admission != AdmissionSchemaInvalid {
		t.Fatalf("admission=%q err=%v", admission, err)
	}
	admitted, err := ReadRecord(attempt.EvidenceDir, attempt.Nonce, attempt.GenerationSchemaSHA256)
	if err != nil {
		t.Fatal(err)
	}
	outcome := ResolveOutcome(ResolutionInput{MarkerPresent: true, RecordState: RecordValid, Admission: admitted.AdmissionResult})
	if outcome != OutcomeSchemaInvalid || string(admitted.Content) != string(args) {
		t.Fatalf("outcome=%q content=%q", outcome, admitted.Content)
	}
	observation := Observation(seamTarget(), admitted, AttemptEvidence{Outcome: outcome})
	if observation.Availability != "other_failure" || observation.ErrorCode != OutcomeSchemaInvalid || len(observation.ProviderContent) != 0 {
		t.Fatalf("failure seam mapping wrong: %+v", observation)
	}
}

// Journey 3: no_submission, time_limit_exceeded, and wiring_failure are
// mechanically distinct.
func TestJourney3NoSubmissionTimeLimitWiring(t *testing.T) {
	requireLinuxLauncherTest(t, "TestDarwinCatalogProcessOutcomePrecedence057")
	prose := fixtureAttempt(t)
	_ = WriteStartedMarker(prose.EvidenceDir, prose.Nonce, "2025-06-18", true)
	if outcome := ResolveOutcome(ResolutionInput{MarkerPresent: true, RecordState: RecordAbsent}); outcome != OutcomeNoSubmission {
		t.Fatalf("prose exit outcome=%q", outcome)
	}
	hang := fixtureAttempt(t)
	_ = WriteStartedMarker(hang.EvidenceDir, hang.Nonce, "2025-06-18", true)
	limits := Limits{TimeoutMS: 200, TermGraceMS: 50, MaxStdoutBytes: 4096, MaxStderrBytes: 4096}
	process := LaunchClient(context.Background(), []string{"/bin/sh", "-c", "sleep 30"}, []string{"LANG=C.UTF-8"}, hang.ClientWorkDir, limits)
	if !process.TimeLimitExceeded {
		t.Fatalf("hung client not limited: %+v", process)
	}
	if outcome := ResolveOutcome(ResolutionInput{MarkerPresent: true, RecordState: RecordAbsent, TimeLimitExceeded: true}); outcome != OutcomeTimeLimitExceeded {
		t.Fatalf("time limit outcome wrong")
	}
	if outcome := ResolveOutcome(ResolutionInput{MarkerPresent: false, RecordState: RecordAbsent}); outcome != OutcomeWiringFailure {
		t.Fatalf("wiring failure outcome wrong")
	}
}

// Journey 4: duplicate artifacts and incomplete records.
func TestJourney4DuplicateAndIncomplete(t *testing.T) {
	attempt := fixtureAttempt(t)
	_ = WriteStartedMarker(attempt.EvidenceDir, attempt.Nonce, "2025-06-18", true)
	first := []byte(`{"answer":"first"}`)
	second := []byte(`{"answer":"second"}`)
	if _, err := WriteSubmission(attempt.EvidenceDir, attempt.Nonce, attempt.GenerationSchemaSHA256, testSchema, first, WriterControlledFixture, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := WriteSubmission(attempt.EvidenceDir, attempt.Nonce, attempt.GenerationSchemaSHA256, testSchema, second, WriterControlledFixture, 2); !errors.Is(err, ErrDuplicateSubmission) {
		t.Fatalf("expected duplicate: %v", err)
	}
	admitted, err := ReadRecord(attempt.EvidenceDir, attempt.Nonce, attempt.GenerationSchemaSHA256)
	if err != nil {
		t.Fatal(err)
	}
	outcome := ResolveOutcome(ResolutionInput{MarkerPresent: true, RecordState: RecordValid, DuplicateCount: admitted.DuplicateCount, Admission: admitted.AdmissionResult})
	if outcome != OutcomeDuplicate || string(admitted.Content) != string(first) {
		t.Fatalf("duplicate outcome=%q first=%q", outcome, admitted.Content)
	}
	name := filepath.Join(attempt.EvidenceDir, "submission-record.json")
	raw, _ := os.ReadFile(name)
	_ = os.WriteFile(name, raw[:len(raw)-20], 0o600)
	if _, err = ReadRecord(attempt.EvidenceDir, attempt.Nonce, attempt.GenerationSchemaSHA256); !errors.Is(err, ErrIncompleteRecord) {
		t.Fatalf("expected incomplete: %v", err)
	}
	if outcome := ResolveOutcome(ResolutionInput{MarkerPresent: true, RecordState: RecordIncomplete}); outcome != OutcomeIncompleteRecord {
		t.Fatalf("incomplete outcome wrong")
	}
}

// Journey 5: the registered-path gate is the only identity gate; replaced
// executables launch with changed identity as evidence (covered with
// TestIdentityChangeIsEvidenceNotFailure); work-dir custody verifies cleanup.
func TestJourney5LaunchGateAndDirectoryCustody(t *testing.T) {
	requireLinuxLauncherTest(t, "TestDarwinCatalogPreparationFaults057 and TestDarwinCatalogMaximumStreamCapture057")
	attempt := fixtureAttempt(t)
	missing := LaunchProfile{ClientRef: "c", WiringKind: WiringMCPStdio, ClientExecutablePath: filepath.Join(t.TempDir(), "absent")}
	err := GateExecutablePath(missing)
	if !errors.Is(err, ErrLaunchRefused) {
		t.Fatalf("expected launch_refused: %v", err)
	}
	if outcome := ResolveOutcome(ResolutionInput{LaunchRefused: true}); outcome != OutcomeLaunchRefused {
		t.Fatal("launch_refused precedence wrong")
	}
	limits := Limits{TimeoutMS: 3000, TermGraceMS: 50, MaxStdoutBytes: 4096, MaxStderrBytes: 4096}
	process := LaunchClient(context.Background(), []string{"/bin/sh", "-c", "echo leftover > artifact.txt"}, []string{"LANG=C.UTF-8"}, attempt.ClientWorkDir, limits)
	if process.TimeLimitExceeded || process.ExitCode == nil || *process.ExitCode != 0 {
		t.Fatalf("client run failed: %+v", process)
	}
	clean, err := VerifyWorkDirCleanup(attempt.ClientWorkDir)
	if err != nil {
		t.Fatal(err)
	}
	if clean {
		t.Fatal("leftover artifact not detected by cleanup verification")
	}
	if _, err = os.Stat(attempt.ClientWorkDir); !os.IsNotExist(err) {
		t.Fatal("work dir not removed")
	}
	if _, err = os.Stat(attempt.EvidenceDir); err != nil {
		t.Fatal("evidence dir must be retained")
	}
}

func TestRedactionRuleset(t *testing.T) {
	declared := NewHostDeclared("client 1.2.3", []string{"Authorization: Bearer abcdefgh12345678", "ANTHROPIC_API_KEY=sk-ant-abcdefgh1234"})
	if declared.RedactionCount == 0 || declared.RedactionRuleset != "credential-redaction-v1" {
		t.Fatalf("redaction not applied: %+v", declared)
	}
	for _, diagnostic := range declared.Diagnostics {
		if strings.Contains(diagnostic, "abcdefgh") {
			t.Fatalf("credential survived redaction: %q", diagnostic)
		}
	}
}
