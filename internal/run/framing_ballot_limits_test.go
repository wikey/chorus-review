package run

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
	productschema "github.com/wikey/chorus-review/schemas"
)

func assertCapturedRawBallotLimits(t *testing.T, reader *store.Store, state State) {
	t.Helper()
	step := stepByRef(&state, "framing_ballots")
	if step == nil {
		t.Fatal("no captured ballot step")
	}
	resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
	if err != nil {
		t.Fatal(err)
	}
	profile, err := reader.ReadBlob(resolution.EffectiveProfile.ResolvedProfileRef)
	if err != nil {
		t.Fatal(err)
	}
	var captured struct {
		FramingChorus struct {
			Limits catalog.BallotLimits `json:"member_ballot_limits"`
		} `json:"framing_chorus"`
	}
	if err = json.Unmarshal(profile, &captured); err != nil {
		t.Fatal(err)
	}
	requests := 0
	for _, artifact := range step.Inputs {
		if artifact.ArtifactType != request.ExecutorRequestSchemaV8 {
			continue
		}
		envelope, err := readJSON[request.ExecutorRequestV8](reader, artifact.Content)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, part := range envelope.RequestSuffixParts {
			if !strings.HasPrefix(part.PartRef, "ballot-task:") {
				continue
			}
			var task struct {
				Limits *catalog.BallotLimits `json:"member_ballot_limits"`
				Scope  string                `json:"ballot_limit_scope"`
			}
			if err = json.Unmarshal(part.Content, &task); err != nil {
				t.Fatal(err)
			}
			if task.Limits == nil || *task.Limits != captured.FramingChorus.Limits || task.Scope != "whole_ballot" {
				t.Fatalf("ballot task omits or changes captured limits: task=%s captured=%+v", part.Content, captured.FramingChorus.Limits)
			}
			found = true
		}
		if !found {
			t.Fatal("captured request has no ballot task")
		}
		requests++
	}
	if requests < 3 {
		t.Fatalf("captured ballot requests=%d, want at least three", requests)
	}
}

func TestRawBallotNativeCapturedLimitValues(t *testing.T) {
	for _, maximum := range []int{0, 2, 7} {
		t.Run(strconv.Itoa(maximum), func(t *testing.T) {
			t.Setenv("CHORUS_TEST_BALLOT_EFFORT_LIMIT", strconv.Itoa(maximum))
			exerciseCompositionLegacyCutover(t, 4, false)
		})
	}
}

func TestRawBallotNativeAtLimitAdmission(t *testing.T) {
	t.Setenv("CHORUS_FIXTURE_BALLOT_COUNTS_TASK", "framing-ballot-000004")
	t.Setenv("CHORUS_FIXTURE_BALLOT_EFFORT_COUNT", "1")
	t.Setenv("CHORUS_FIXTURE_BALLOT_AMENDMENT_COUNT", "1")
	exerciseCompositionLegacyCutover(t, 4, false)
}

func TestRawBallotNativeAggregateEvidenceAndCapturedRetry(t *testing.T) {
	t.Setenv("CHORUS_FIXTURE_BALLOT_COUNTS_TASK", "framing-ballot-000004")
	t.Setenv("CHORUS_FIXTURE_BALLOT_EFFORT_COUNT", "2")
	t.Setenv("CHORUS_FIXTURE_BALLOT_AMENDMENT_COUNT", "2")
	t.Setenv("CHORUS_TEST_EDIT_LIVE_BALLOT_LIMITS", "1")
	exerciseCompositionLegacyCutoverWithAction(t, 4, false, false, "limit_evidence")
}

func TestRawBallotCapturedLimitsSurviveInitialAndRetryResume(t *testing.T) {
	for _, mode := range []string{"cut_ballots_initial_plan", "retry_cut_authorized", "multi_cut_authorized"} {
		t.Run(mode, func(t *testing.T) {
			if strings.HasPrefix(mode, "retry") {
				t.Setenv("CHORUS_FIXTURE_INVALID_TASK", "framing-ballot-000004")
				t.Setenv("CHORUS_TEST_EDIT_LIVE_BALLOT_LIMITS", "1")
			}
			if strings.HasPrefix(mode, "multi") {
				t.Setenv("CHORUS_FIXTURE_MALFORM_PREFIX", "framing-ballot-")
				t.Setenv("CHORUS_TEST_EDIT_LIVE_BALLOT_LIMITS", "1")
			}
			exerciseCompositionLegacyCutoverWithAction(t, 4, false, false, mode)
		})
	}
}

func assertRawBallotLimitEvidence(t *testing.T, path string, state State) {
	t.Helper()
	reader := mustReader(t, path)
	step := stepByRef(&state, "framing_ballots")
	found := false
	for _, artifact := range step.Attempts {
		if artifact.ArtifactType != "chorus-review.inference-attempt.v2" {
			continue
		}
		attempt, err := readJSON[inferenceAttemptWire](reader, artifact.Content)
		if err != nil {
			t.Fatal(err)
		}
		if attempt.TaskRef != "framing-ballot-000004" {
			continue
		}
		admission, err := readJSON[ModelCallAdmissionV1](reader, *attempt.AdmissionFactRef)
		if err != nil || admission.GenerationStatus != "accepted" || admission.CanonicalStatus != "rejected" || admission.SemanticStatus != "not_evaluated" || admission.StructuredValueRef != nil {
			t.Fatalf("over-limit ballot admitted or mistaken for generation failure: %+v %v", admission, err)
		}
		fact, err := readJSON[struct {
			Parsed bool                            `json:"parsed"`
			Error  string                          `json:"error"`
			Limits *deliberate.RawBallotLimitError `json:"limit_violation"`
		}](reader, attempt.ParseFactRef)
		want := deliberate.RawBallotLimitError{MajorEffortSelections: 2, MaxMajorEffortSelections: 1, BoundaryAmendments: 2, MaxBoundaryAmendments: 1}
		if err != nil || fact.Parsed || fact.Limits == nil || *fact.Limits != want || fact.Error != want.Error() {
			t.Fatalf("lost committed aggregate-limit diagnostic: %+v %v", fact, err)
		}
		brief, err := readJSON[struct {
			EvidenceRefs []ArtifactRef `json:"evidence_refs"`
		}](reader, state.PendingInteraction.Brief)
		if err != nil {
			t.Fatal(err)
		}
		linked := false
		for _, evidence := range brief.EvidenceRefs {
			linked = linked || evidence.ArtifactType == "chorus-review.stage-parse-fact.v1" && evidence.Content == attempt.ParseFactRef
		}
		if !linked {
			t.Fatal("recovery brief does not expose the exact rejection diagnostic")
		}
		report, err := os.ReadFile(filepath.Join(path, "report.md"))
		if err != nil || !strings.Contains(string(report), want.Error()) {
			t.Fatalf("report hides the actionable aggregate-limit reason: %v", err)
		}
		found = true
	}
	if !found {
		t.Fatal("no refused ballot attempt evidence")
	}
}

func TestRawBallotAdmissionPreservesTypedLimitReason(t *testing.T) {
	storage, _, err := store.OpenWriter(filepath.Join(t.TempDir(), "storage"))
	if err != nil {
		t.Fatal(err)
	}
	requestRef, _ := storage.PutBlob([]byte("captured request"))
	contract := admissionContract()
	contract.ModelCallBinding.ContextRef = catalog.ContextFramingRawBallot
	contract.GenerationProjection.GenerationSchema, err = productschema.Read("generation/raw-finding-ballot-response-v2.shared.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	inventory := []string{"F-001", "F-002"}
	ballot := deliberate.RawFindingBallotResponse{Judgments: []deliberate.RawFindingJudgment{}}
	for _, ref := range inventory {
		ballot.Judgments = append(ballot.Judgments, deliberate.RawFindingJudgment{FindingRef: ref, Disposition: "build", MajorEffort: true, Rationale: "Independent selection.", Amendments: []deliberate.FindingBoundaryAmendment{}})
	}
	content, _ := json.Marshal(ballot)
	observation, contentRef := generationFixtureObservation(t, storage, contract, content)
	parse := func(raw []byte) (any, error) { return deliberate.DecodeRawFindingBallot(raw, inventory, 1, 1) }
	semanticCalls := 0
	result, err := admitModelCall(storage, "attempt", requestRef, contract, observation, contentRef, parse, func(any) error { semanticCalls++; return nil })
	var limit *deliberate.RawBallotLimitError
	if err != nil || result.Fact.GenerationStatus != "accepted" || result.Fact.Outcome != "canonical_invalid" || !errors.As(result.CanonicalError, &limit) || limit.MajorEffortSelections != 2 || limit.MaxMajorEffortSelections != 1 || semanticCalls != 0 || result.Value != nil {
		t.Fatalf("typed rejection lost or accepted: fact=%+v limit=%+v err=%v", result.Fact, limit, err)
	}
	ballot.Judgments[0].FindingRef = "F-unknown"
	content, _ = json.Marshal(ballot)
	observation, contentRef = generationFixtureObservation(t, storage, contract, content)
	result, err = admitModelCall(storage, "structural", requestRef, contract, observation, contentRef, parse, nil)
	limit = nil
	if err != nil || result.Fact.Outcome != "canonical_invalid" || result.CanonicalError == nil || errors.As(result.CanonicalError, &limit) {
		t.Fatalf("coverage error was relabeled as an aggregate-limit error: %+v %v", result, err)
	}
	content = []byte(`{"judgments":"invalid"}`)
	observation, contentRef = generationFixtureObservation(t, storage, contract, content)
	result, err = admitModelCall(storage, "shape", requestRef, contract, observation, contentRef, parse, nil)
	if err != nil || observation.ErrorCode != "schema_invalid_submission" || result.Fact.Outcome != "absent" || result.CanonicalError != nil {
		t.Fatalf("schema error was relabeled as a quota rejection: %+v %v", result, err)
	}
}
