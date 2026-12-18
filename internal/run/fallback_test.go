package run

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/store"
)

// fallbackSelection builds a single-role aria selection with a two-target
// chain. The first target's shape is selected by kind; the second is the
// healthy fixture client.
func fallbackSelection(t *testing.T, root, helper, firstKind string, tolerance int) catalog.Prepared {
	t.Helper()
	prepared, _ := fixtureSelection(t, root, helper, "review")
	var first catalog.ResolvedTarget
	switch firstKind {
	case "launch-refused":
		first = fixtureTargetV3(t, "primary", "fixture-v1", filepath.Join(t.TempDir(), "missing-client"), nil, 15000)
	case "wiring":
		first = fixtureTargetV3(t, "primary", "fixture-v1", "/bin/false", nil, 15000)
	case "no-submission":
		first = fixtureTargetV3(t, "primary", "fixture-v1", helper, []string{"CHORUS_FIXTURE_SKIP_SUBMIT=1"}, 15000)
	case "timeout-no-marker":
		first = fixtureTargetV3(t, "primary", "fixture-v1", helper, []string{"CHORUS_FIXTURE_WAIT_TERM_BEFORE_INITIALIZE=1"}, 1500)
	case "duplicate":
		first = fixtureTargetV3(t, "primary", "fixture-v1", helper, []string{"CHORUS_FIXTURE_SUBMIT_TWICE=1"}, 15000)
	case "schema-invalid":
		first = fixtureTargetV3(t, "primary", "fixture-v1", helper, []string{"CHORUS_FIXTURE_MALFORM_TASK=review"}, 15000)
	default:
		t.Fatalf("unknown first kind %q", firstKind)
	}
	second := fixtureTargetV3(t, "secondary", "fixture-v1", helper, nil, 15000)
	role := prepared.Roles[0].Role
	role.OrderedTargetAliases = []string{"primary", "secondary"}
	prepared.Roles[0] = catalog.PreparedRole{Role: role, Targets: []catalog.ResolvedTarget{first, second}}
	prepared.Profile.ReviewChorus.Roles = []catalog.Role{role}
	prepared.Profile.ReviewChorus.AutomaticFallbackTolerance = tolerance
	prepared.Role, prepared.Target = role, first
	return prepared
}

func roleAttempts(t *testing.T, runPath string) []reviewAttemptWire {
	t.Helper()
	state := readRunState(t, runPath)
	reader, _, err := store.OpenReader(runPath)
	if err != nil {
		t.Fatal(err)
	}
	out := []reviewAttemptWire{}
	for _, ref := range state.Steps[0].Attempts {
		if ref.ArtifactType != ReviewAttemptArtifactV3 {
			continue
		}
		data, _ := reader.ReadBlob(ref.Content)
		var value reviewAttemptWire
		if err := json.Unmarshal(data, &value); err != nil {
			t.Fatal(err)
		}
		out = append(out, value)
	}
	return out
}

// The positive automatic-successor journeys below require the legacy
// established-cleanup launch authority. The Darwin refusal has its own
// physical witness in TestDarwinAutomaticFallbackRefusesAfterPrimaryPreflight057.
func requireLegacyAutomaticFallback(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "darwin" {
		t.Skip("requires automatic launch of a captured successor, which Darwin scoped execution does not authorize")
	}
}

// Journey 1 (SC-001): a refused registered path advances to the next captured
// target with zero interactions before the ordinary candidate gate, and the
// chain accounting records exactly one consumed unit.
func TestFallbackContinuationCapturesUncommittedSuccessorInOriginalSlot(t *testing.T) {
	requireLegacyAutomaticFallback(t)
	ready := make(chan struct{})
	prior := transitionFault
	transitionFault = func(phase string) error {
		if phase == "successor-persist" {
			<-ready
			return errors.New("interrupted before successor capture")
		}
		return nil
	}
	t.Cleanup(func() { transitionFault = prior })
	journey := beginHeldReviewFallback(t, 3, true, true)
	released := false
	t.Cleanup(func() {
		if !released {
			close(ready)
		}
	})
	waitReviewHeldStarts(t, journey, 2)
	close(ready)
	released = true
	first := finishHeld(t, journey)
	if first.err == nil {
		t.Fatal("missing injected capture interruption")
	}
	transitionFault = prior
	before := readRunState(t, journey.run)
	inputRoot := before.SourcePackage.SourceBaseDir
	expectedInput := filepath.Join(filepath.Dir(filepath.Dir(journey.run)), "input")
	if inputRoot != expectedInput {
		t.Fatalf("captured fixture input root escaped its owned directory: %s want %s", inputRoot, expectedInput)
	}
	if _, err := os.Stat(inputRoot); err != nil {
		t.Fatalf("captured fixture inputs were absent before deletion: %v", err)
	}
	if err := os.RemoveAll(inputRoot); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(inputRoot); !os.IsNotExist(err) {
		t.Fatalf("captured fixture inputs survived deletion: %v", err)
	}
	if marker := os.Getenv("CHORUS_SC006_TRACE_MARKER"); marker != "" {
		if err := os.WriteFile(marker, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	startHeldCommand(journey, func(ctx context.Context) (SingResult, error) { return (Service{}).Continue(ctx, journey.run) })
	starts := waitReviewHeldStarts(t, journey, 3)
	if len(starts) != 3 || starts[0].role != journey.roles[0] {
		t.Fatalf("continuation left the original fallback slot: %#v", starts)
	}
	time.Sleep(30 * time.Millisecond)
	if len(reviewHeldStarts(t, journey)) != 3 {
		t.Fatal("later batch escaped resumed fallback")
	}
	releaseReviewHeld(t, journey, journey.roles[0])
	waitReviewHeldStarts(t, journey, 6)
	for _, role := range journey.roles[3:] {
		releaseReviewHeld(t, journey, role)
	}
	outcome := finishHeld(t, journey)
	if outcome.err != nil {
		t.Fatal(outcome.err)
	}
	final := readRunState(t, journey.run)
	if len(final.AssignmentExecution.Assignments) != len(before.AssignmentExecution.Assignments)+1 || len(final.AssignmentExecution.Waves) != len(before.AssignmentExecution.Waves)+1 {
		t.Fatal("continuation duplicated fallback authority")
	}
}

func TestFallbackContinuationReusesCapturedUnlaunchedSuccessor(t *testing.T) {
	requireLegacyAutomaticFallback(t)
	cancelAt := make(chan context.CancelFunc, 1)
	prior := transitionFault
	transitionFault = func(phase string) error {
		if phase == "fallback-published" {
			cancel := <-cancelAt
			cancel()
		}
		return nil
	}
	t.Cleanup(func() { transitionFault = prior })
	journey := beginHeldReviewFallback(t, 3, true, true)
	cancelAt <- journey.cancel
	first := finishHeld(t, journey)
	if first.err != nil || !first.result.Interrupted {
		t.Fatalf("capture cancellation=%#v %v", first.result, first.err)
	}
	transitionFault = prior
	before := readRunState(t, journey.run)
	if len(before.AssignmentExecution.Assignments) != 7 || before.AssignmentExecution.Assignments[6].Status != "authorized" {
		t.Fatal("unlaunched successor was not retained")
	}
	inputs, _ := json.Marshal(reviewStep(&before).Inputs)
	already := len(reviewHeldStarts(t, journey))
	beforeStarts := map[string]int{}
	for _, role := range journey.roles {
		beforeStarts[role] = len(heldStarts(t, filepath.Join(journey.dir, role)))
	}
	startHeldCommand(journey, func(ctx context.Context) (SingResult, error) { return (Service{}).Continue(ctx, journey.run) })
	starts := waitReviewHeldStarts(t, journey, already+1)
	if starts[0].role != journey.roles[0] {
		t.Fatal("captured fallback did not resume in original slot")
	}
	releaseReviewHeld(t, journey, journey.roles[0])
	// Cancellation can precede peer invocation; release any original first-batch
	// peers too, while retaining their original membership and request identity.
	for _, role := range journey.roles[1:] {
		if err := os.MkdirAll(filepath.Join(journey.dir, role), 0700); err != nil {
			t.Fatal(err)
		}
		releaseReviewHeld(t, journey, role)
	}
	outcome := finishHeld(t, journey)
	if outcome.err != nil {
		t.Fatal(outcome.err)
	}
	final := readRunState(t, journey.run)
	after, _ := json.Marshal(reviewStep(&final).Inputs)
	if !bytes.Equal(inputs, after) || len(final.AssignmentExecution.Assignments) != 7 || len(final.AssignmentExecution.Waves) != len(before.AssignmentExecution.Waves) {
		t.Fatal("captured fallback authority was replaced")
	}
	if len(roleAttempts(t, journey.run)) != 7 {
		t.Fatal("captured successor continuation added or omitted an admitted attempt")
	}
	for _, role := range journey.roles {
		count := len(heldStarts(t, filepath.Join(journey.dir, role)))
		// Cancellation may close a genuine no-start peer. Its original attempt
		// remains unresolved, rather than starting it later to satisfy a count.
		if count > 1 || beforeStarts[role] != 0 && count != beforeStarts[role] {
			t.Fatalf("fallback continuation replayed %s: before=%d after=%d", role, beforeStarts[role], count)
		}
	}
}

func TestFallbackControllerFatalPreservesHeldPeers(t *testing.T) {
	requireLegacyAutomaticFallback(t)
	proceed := make(chan struct{})
	prior := transitionFault
	transitionFault = func(phase string) error {
		if phase == "successor-persist" {
			<-proceed
			return errors.New("injected fallback controller fault")
		}
		return nil
	}
	t.Cleanup(func() { transitionFault = prior })
	journey := beginHeldReviewFallback(t, 3, true)
	// Unblock the injected controller on any failed wait before journey cleanup.
	released := false
	t.Cleanup(func() {
		if !released {
			close(proceed)
		}
	})
	starts := waitReviewHeldStarts(t, journey, 2)
	close(proceed)
	released = true
	outcome := finishHeld(t, journey)
	if outcome.err == nil || !strings.Contains(outcome.err.Error(), "injected fallback controller fault") {
		t.Fatalf("fatal outcome=%v", outcome.err)
	}
	if len(reviewHeldStarts(t, journey)) != 2 {
		t.Fatal("fatal controller launched fallback or later batch")
	}
	state := readRunState(t, journey.run)
	reader := mustReader(t, journey.run)
	for _, event := range starts {
		if err := syscall.Kill(event.pid, 0); err == nil {
			t.Fatal("fatal fallback path returned with active peer")
		}
		found := false
		for _, input := range reviewStep(&state).Attempts {
			if input.ArtifactType != ReviewAttemptArtifactV3 {
				continue
			}
			attempt, err := readJSON[reviewAttemptWire](reader, input.Content)
			if err != nil {
				t.Fatal(err)
			}
			if attempt.Role == event.role {
				found = true
			}
		}
		if !found {
			t.Fatalf("fatal controller discarded writable closed peer %s", event.role)
		}
	}
}

func TestFallbackHeldReleasedSlotAndNextBatchBarrier(t *testing.T) {
	requireLegacyAutomaticFallback(t)
	for _, limit := range []int{3, 4} {
		t.Run(fmt.Sprintf("limit-%d", limit), func(t *testing.T) {
			journey := beginHeldReviewFallback(t, limit, true)
			starts := waitReviewHeldStarts(t, journey, limit)
			if len(starts) != limit {
				t.Fatalf("fallback exceeded Review capacity: %d", len(starts))
			}
			state := readRunState(t, journey.run)
			reader := mustReader(t, journey.run)
			fallbacks := 0
			for _, input := range reviewStep(&state).Inputs {
				if input.ArtifactType != ParallelCallPlanArtifactV1 {
					continue
				}
				data, err := reader.ReadBlob(input.Content)
				if err != nil {
					t.Fatal(err)
				}
				plan, err := DecodeParallelCallPlan(data)
				if err != nil {
					t.Fatal(err)
				}
				if plan.Mode == "automatic_fallback" {
					fallbacks++
					if plan.ConfiguredMaxParallelCalls != limit || len(plan.Batches) != 1 || len(plan.Batches[0].Calls) != 1 || plan.Batches[0].Calls[0].FollowerOffsetMS != 0 {
						t.Fatalf("fallback plan=%#v", plan)
					}
				}
			}
			if fallbacks != 1 {
				t.Fatal("held successor lacks exactly one captured fallback plan")
			}
			for _, role := range journey.roles[1:limit] {
				releaseReviewHeld(t, journey, role)
				waitReviewHeldAttempt(t, journey, role)
			}
			time.Sleep(30 * time.Millisecond)
			if len(reviewHeldStarts(t, journey)) != limit {
				t.Fatal("later roster batch escaped the held fallback chain")
			}
			if err := syscall.Kill(starts[0].pid, 0); err != nil {
				t.Fatal("fallback did not remain active after peers closed")
			}
			releaseReviewHeld(t, journey, journey.roles[0])
			waitReviewHeldStarts(t, journey, len(journey.roles))
			for _, role := range journey.roles[limit:] {
				releaseReviewHeld(t, journey, role)
			}
			outcome := finishHeld(t, journey)
			if outcome.err != nil {
				t.Fatal(outcome.err)
			}
			for _, event := range reviewHeldStarts(t, journey) {
				if err := syscall.Kill(event.pid, 0); err == nil {
					t.Fatal("fallback cohort returned with active client")
				}
			}
			final := readRunState(t, journey.run)
			// The fallback cohort satisfies the Review, so it completes
			// factually: no candidate remains parked for approval.
			if final.ReviewControl.CompletedReviewRef == nil || final.ReviewControl.ApprovedReviewRecordRef != nil {
				t.Fatalf("fallback cohort lost its factual completion: %+v", final.ReviewControl)
			}
			record, err := readJSON[ReviewCompletionRecordV1](reader, *final.ReviewControl.CompletedReviewRef)
			if err != nil || record.ProcessingOutcome != "completed" {
				t.Fatalf("fallback completion record lost its outcome: %#v %v", record, err)
			}
			candidate, err := readJSON[reviewCandidateWire](reader, record.FinalCandidateRef)
			if err != nil || !candidate.Composition.ApprovalReady {
				t.Fatalf("fallback changed selected roster: %#v %v", candidate.Composition, err)
			}
		})
	}
}

func TestFallbackJourneyLaunchRefusedAdvances(t *testing.T) {
	requireLegacyAutomaticFallback(t)
	root := t.TempDir()
	selection := fallbackSelection(t, root, buildFixture(t), "launch-refused", 1)
	sink := newReviewProgressCapture()
	result, err := (Service{}).Sing(attachReviewProgressCapture(t.Context(), sink), newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection).Input)
	if err != nil {
		t.Fatal(err)
	}
	frames := strings.Join(sink.snapshot(), "")
	if !strings.Contains(frames, "Review · Configured fallback · 1 call planned\n") || strings.Count(frames, "Review complete · ") != 1 || !strings.HasSuffix(frames, "Review complete · responses accepted for 1 of 1 role\n") {
		t.Fatalf("successful fallback did not newly close Review in the same invocation: %q", frames)
	}
	state := readRunState(t, *result.Run)
	attempts := roleAttempts(t, *result.Run)
	if len(attempts) != 2 || attempts[0].TargetPosition != 0 || attempts[1].TargetPosition != 1 || attempts[1].Availability != "provider_content" {
		t.Fatalf("attempts=%#v", attempts)
	}
	if state.ReviewControl.CompletedReviewRef == nil || state.ReviewControl.ApprovedReviewRecordRef != nil || state.Terminal == nil {
		t.Fatalf("launch-refused fallback did not complete factually: %#v", state.ReviewControl)
	}
	reader, _, _ := store.OpenReader(*result.Run)
	record, err := readJSON[ReviewCompletionRecordV1](reader, *state.ReviewControl.CompletedReviewRef)
	if err != nil || record.ProcessingOutcome != "completed" {
		t.Fatalf("fallback completion record lost its outcome: %#v %v", record, err)
	}
	candidate, err := readJSON[reviewCandidateWire](reader, record.FinalCandidateRef)
	if err != nil || candidate.Composition.SelectedCount != 1 || candidate.Composition.UnresolvedCount != 0 {
		t.Fatalf("candidate=%#v %v", candidate, err)
	}
	superseded, authorized := 0, 0
	for _, assignment := range state.AssignmentExecution.Assignments {
		switch assignment.Status {
		case "superseded":
			superseded++
		default:
			authorized++
		}
	}
	if superseded != 1 || len(state.AssignmentExecution.Assignments) != 2 {
		t.Fatalf("assignment chain=%#v", state.AssignmentExecution.Assignments)
	}
}

// Journey 4: exhaustion (chain and tolerance spent) lands in triage with the
// full chain recorded and no unmatched successor.
func TestFallbackJourneyExhaustionDefersToTriage(t *testing.T) {
	requireLegacyAutomaticFallback(t)
	root := t.TempDir()
	selection := fallbackSelection(t, root, buildFixture(t), "launch-refused", 1)
	// Second target also refuses: nonexistent path.
	selection.Roles[0].Targets[1] = fixtureTargetV3(t, "secondary", "fixture-v1", filepath.Join(t.TempDir(), "also-missing"), nil, 15000)
	result, err := (Service{}).Sing(context.Background(), newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection).Input)
	if err != nil {
		t.Fatal(err)
	}
	state := readRunState(t, *result.Run)
	attempts := roleAttempts(t, *result.Run)
	if len(attempts) != 2 {
		t.Fatalf("attempts=%d", len(attempts))
	}
	if state.PendingInteraction == nil {
		t.Fatal("exhausted chain did not pause for triage")
	}
	reader, _, _ := store.OpenReader(*result.Run)
	admitted, e := ReadReducedRunLogV2(reader, *result.Run)
	if e != nil || admitted.FirstUnreadable != nil || state.ReviewControl.CurrentCandidateRef != nil {
		t.Fatalf("exhausted Review call opened a candidate instead of recovery: %v %+v", e, admitted.FirstUnreadable)
	}
	recovery := admitted.State.Interactions[state.PendingInteraction.InteractionRef].Recovery
	if recovery == nil || len(recovery.Failures) != 1 {
		t.Fatalf("exhausted chain did not present the failed call: %+v", recovery)
	}
}

// Journey 5 (run-level subset of SC-003): non-trigger outcomes produce one
// attempt and defer to triage even with tolerance and a healthy successor.
func TestFallbackJourneyNonTriggerOutcomesDeferToTriage(t *testing.T) {
	helper := buildFixture(t)
	for _, tc := range []struct{ kind, outcome string }{
		{"no-submission", inference.OutcomeNoSubmission},
		{"timeout-no-marker", inference.OutcomeTimeLimitExceeded},
		{"duplicate", inference.OutcomeDuplicate},
		{"schema-invalid", inference.OutcomeSchemaInvalid},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			root := t.TempDir()
			selection := fallbackSelection(t, root, helper, tc.kind, 1)
			result, err := (Service{}).Sing(context.Background(), newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection).Input)
			if err != nil {
				t.Fatal(err)
			}
			attempts := roleAttempts(t, *result.Run)
			if len(attempts) != 1 {
				t.Fatalf("%s advanced: attempts=%d", tc.kind, len(attempts))
			}
			attempt := attempts[0]
			if attempt.PreInferenceFailure != "" || attempt.ProcessObservationRef == nil || attempt.WrapperObservationRef == nil {
				t.Fatalf("%s trigger/evidence=%#v", tc.kind, attempt)
			}
			reader, _, openErr := store.OpenReader(*result.Run)
			if openErr != nil {
				t.Fatal(openErr)
			}
			process, readErr := readJSON[inferenceProcessRecordV2](reader, *attempt.ProcessObservationRef)
			if readErr != nil || process.Schema != InferenceProcessArtifactV2 || process.Evidence.Outcome != tc.outcome {
				t.Fatalf("%s process=%#v err=%v", tc.kind, process, readErr)
			}
			validateSchema(t, productTestPath(t, "schemas/inference-process-v2.schema.json"), process)
			observation, readErr := readJSON[wrapperFact](reader, *attempt.WrapperObservationRef)
			if readErr != nil || observation.WrapperSchema != InferenceObservationArtifactV2 || observation.ErrorCode != tc.outcome || observation.PreInferenceFailure != "" {
				t.Fatalf("%s observation=%#v err=%v", tc.kind, observation, readErr)
			}
			validateSchema(t, productTestPath(t, "schemas/inference-observation-v2.schema.json"), observation)
			if tc.kind == "timeout-no-marker" && (process.Process == nil || !process.Process.TimeLimitExceeded || process.Process.ElapsedMS < 0 || process.Evidence.Marker) {
				t.Fatalf("timeout precedence/process evidence=%#v", process)
			}
			state := readRunState(t, *result.Run)
			if state.PendingInteraction == nil {
				t.Fatalf("%s did not pause for triage", tc.kind)
			}
		})
	}
}

// Journey 10 (SC-010): the default tolerance is 0 — without opt-in, a trigger
// outcome still defers to triage.
func TestFallbackJourneyDefaultZeroIsOptIn(t *testing.T) {
	root := t.TempDir()
	if runtime.GOOS == "darwin" {
		t.Setenv("CHORUS_FIXTURE_COUNT_FILE", filepath.Join(root, "calls"))
	}
	selection := fallbackSelection(t, root, buildFixture(t), "launch-refused", 0)
	result, err := (Service{}).Sing(context.Background(), newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection).Input)
	if runtime.GOOS == "darwin" {
		if result.Run == nil || !errors.Is(err, errCleanupCapacityUnestablished) || !strings.Contains(err.Error(), "native_scoped_advancement_unestablished") {
			t.Fatal("native default-zero did not refuse the missing primary before entry", err)
		}
		reader := mustReader(t, *result.Run)
		log, err := ReadReducedRunLogV2(reader, *result.Run)
		if err != nil || log.FirstUnreadable != nil || len(log.State.Calls) != 1 || len(log.State.Attempts) != 0 || len(log.State.AssignmentExecution.Assignments) != 1 || log.State.Calls[0].Target != "primary" {
			t.Fatal("native default-zero admitted a start or a successor", err, log.FirstUnreadable)
		}
		state := stateFromReducedRunLogV2(log.State)
		resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
		if err != nil || resolution.EffectiveProfile.AutomaticFallbackTolerance != 0 {
			t.Fatal("native refusal did not exercise the captured zero budget", err)
		}
		if _, err := os.Lstat(filepath.Join(root, "calls")); !os.IsNotExist(err) {
			t.Fatal("native preflight launched a client", err)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	attempts := roleAttempts(t, *result.Run)
	if len(attempts) != 1 {
		t.Fatalf("default-0 advanced: attempts=%d", len(attempts))
	}
	if readRunState(t, *result.Run).PendingInteraction == nil {
		t.Fatal("default-0 trigger outcome did not pause for triage")
	}
}

// Journey 8 (SC-008): the successor dispatches while a peer is still
// executing, and the peer's records are untouched.
func TestFallbackJourneyImmediateWhilePeerRuns(t *testing.T) {
	requireLegacyAutomaticFallback(t)
	root := t.TempDir()
	helper := buildFixture(t)
	selection := fallbackSelection(t, root, helper, "launch-refused", 1)
	slowRole := catalog.Role{RoleID: "steady", Instruction: "Review steadily.\n", OrderedTargetAliases: []string{"steady-target"}}
	slowTarget := fixtureTargetV3(t, "steady-target", "fixture-v1", helper, []string{"CHORUS_FIXTURE_DELAY_TASK=review"}, 30000)
	selection.Roles = append(selection.Roles, catalog.PreparedRole{Role: slowRole, Targets: []catalog.ResolvedTarget{slowTarget}})
	selection.Profile.ReviewChorus.Roles = append(selection.Profile.ReviewChorus.Roles, slowRole)
	selection.Profile.ReviewChorus.RequiredRoles = append(selection.Profile.ReviewChorus.RequiredRoles, "steady")
	selection.Profile.ReviewChorus.MinSuccessfulRoles = 2
	result, err := (Service{}).Sing(context.Background(), newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection).Input)
	if err != nil {
		t.Fatal(err)
	}
	var successorStart, slowStart time.Time
	slowAttempts := 0
	var slow, predecessor, successor reviewAttemptWire
	for _, attempt := range roleAttempts(t, *result.Run) {
		started, parseErr := time.Parse(time.RFC3339Nano, attempt.ActualStart)
		if parseErr != nil {
			t.Fatal(parseErr)
		}
		switch {
		case attempt.Role == "steady":
			slowAttempts++
			slowStart = started
			slow = attempt
		case attempt.TargetPosition == 1:
			successorStart = started
			successor = attempt
		default:
			predecessor = attempt
		}
	}
	if slowAttempts != 1 || successorStart.IsZero() {
		t.Fatalf("attempt shape wrong: slow=%d successor=%v", slowAttempts, successorStart)
	}
	// The fixture delay is 10s; an implementation that waits for the wave to
	// join before re-dispatching would start the successor after the slow
	// peer finished. Immediate dispatch starts it while the peer sleeps.
	if successorStart.Sub(slowStart) > 5*time.Second {
		t.Fatalf("successor did not dispatch while the peer was running: slow=%v successor=%v", slowStart, successorStart)
	}
	// Isolation, not just timing (SC-008): the peer completed normally at its
	// own chain position with no trigger evidence, from the original wave.
	if slow.AttemptSchema != ReviewAttemptArtifactV3 || slow.Availability != "provider_content" || slow.TargetRef != "steady-target" || slow.TargetPosition != 0 || slow.PreInferenceFailure != "" {
		t.Fatalf("peer records disturbed by the advance: %#v", slow)
	}
	if slow.AssignmentWaveRef != predecessor.AssignmentWaveRef {
		t.Fatalf("peer left the original wave: %v vs %v", slow.AssignmentWaveRef, predecessor.AssignmentWaveRef)
	}
	reader, _, err := store.OpenReader(*result.Run)
	if err != nil {
		t.Fatal(err)
	}
	peerAssignment, err := readJSON[AssignmentV1](reader, slow.AssignmentRef)
	if err != nil || peerAssignment.RoleID != "steady" || peerAssignment.AutomaticTargetPosition == nil || *peerAssignment.AutomaticTargetPosition != 0 || peerAssignment.PredecessorAssignmentRef != nil || peerAssignment.AdvanceCause != "" || peerAssignment.AdvanceTrigger != "" {
		t.Fatalf("peer assignment metadata changed: %#v err=%v", peerAssignment, err)
	}
	peerWave, err := readJSON[AssignmentWaveV1](reader, slow.AssignmentWaveRef)
	if err != nil {
		t.Fatal(err)
	}
	peerOffsetFound := false
	for _, offset := range peerWave.PlannedStartOffsets {
		if offset.AssignmentRef == slow.AssignmentRef {
			peerOffsetFound = true
			if offset.OffsetMS != 0 {
				t.Fatalf("peer offset changed: %#v", offset)
			}
		}
	}
	if !peerOffsetFound || slow.ProcessObservationRef == nil || slow.WrapperObservationRef == nil {
		t.Fatalf("peer successor evidence incomplete: wave=%#v attempt=%#v", peerWave, slow)
	}
	process, err := readJSON[inferenceProcessRecordV2](reader, *slow.ProcessObservationRef)
	if err != nil || process.Schema != InferenceProcessArtifactV2 {
		t.Fatalf("peer process identity=%#v err=%v", process, err)
	}
	validateSchema(t, productTestPath(t, "schemas/inference-process-v2.schema.json"), process)
	observation, err := readJSON[wrapperFact](reader, *slow.WrapperObservationRef)
	if err != nil || observation.WrapperSchema != InferenceObservationArtifactV2 || observation.PreInferenceFailure != "" {
		t.Fatalf("peer observation identity=%#v err=%v", observation, err)
	}
	validateSchema(t, productTestPath(t, "schemas/inference-observation-v2.schema.json"), observation)
	// Successor custody is fresh and distinct: its own assignment, wave, and
	// evidence identities, none shared with the predecessor or the peer.
	if successor.AssignmentRef == predecessor.AssignmentRef || successor.AssignmentRef == slow.AssignmentRef {
		t.Fatalf("successor reuses an assignment: %#v", successor.AssignmentRef)
	}
	if successor.AssignmentWaveRef == predecessor.AssignmentWaveRef {
		t.Fatal("successor did not receive its own fallback wave")
	}
	if successor.AttemptRef == predecessor.AttemptRef || successor.ProcessObservationRef == nil || predecessor.ProcessObservationRef == nil || *successor.ProcessObservationRef == *predecessor.ProcessObservationRef {
		t.Fatalf("successor evidence custody not distinct: %#v vs %#v", successor.ProcessObservationRef, predecessor.ProcessObservationRef)
	}
}

// Journey 7 (SC-007): both projection lines derive from typed fields alone,
// and the failed attempt's wire evidence names the trigger.
func TestFallbackJourneyProjectionDerivation(t *testing.T) {
	requireLegacyAutomaticFallback(t)
	root := t.TempDir()
	selection := fallbackSelection(t, root, buildFixture(t), "launch-refused", 1)
	result, err := (Service{}).Sing(context.Background(), newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection).Input)
	if err != nil {
		t.Fatal(err)
	}
	attempts := roleAttempts(t, *result.Run)
	failure, ok := projectAdvanceFailure(attempts[0])
	if !ok || failure.Trigger != "launch_refused" || failure.ChainPosition != 0 || failure.Role != attempts[0].Role {
		t.Fatalf("failure line=%#v", failure)
	}
	if failure.AttemptRef == "" || failure.AttemptRef != attempts[0].AttemptRef {
		t.Fatalf("failure line does not name its source attempt evidence: %#v", failure)
	}
	if attempts[1].PreInferenceFailure != "" {
		t.Fatalf("successor carries a trigger: %#v", attempts[1])
	}
	state := readRunState(t, *result.Run)
	reader, _, _ := store.OpenReader(*result.Run)
	if attempts[0].WrapperObservationRef == nil {
		t.Fatal("failed initial attempt lacks observation v2")
	}
	failureObservation, err := readJSON[wrapperFact](reader, *attempts[0].WrapperObservationRef)
	if err != nil || failureObservation.WrapperSchema != InferenceObservationArtifactV2 || failureObservation.ErrorCode != inference.OutcomeLaunchRefused || failureObservation.PreInferenceFailure != inference.OutcomeLaunchRefused {
		t.Fatalf("initial trigger observation=%#v err=%v", failureObservation, err)
	}
	validateSchema(t, productTestPath(t, "schemas/inference-observation-v2.schema.json"), failureObservation)
	if attempts[1].WrapperObservationRef == nil {
		t.Fatal("successor lacks observation v2")
	}
	successorObservation, err := readJSON[wrapperFact](reader, *attempts[1].WrapperObservationRef)
	if err != nil || successorObservation.PreInferenceFailure != "" {
		t.Fatalf("successor observation carries trigger: %#v err=%v", successorObservation, err)
	}
	dispatchLines := []AdvanceDispatchLine{}
	for _, ref := range state.Steps[0].Inputs {
		if ref.ArtifactType != AssignmentArtifactV1 {
			continue
		}
		data, _ := reader.ReadBlob(ref.Content)
		var assignment AssignmentV1
		if err := json.Unmarshal(data, &assignment); err != nil {
			t.Fatal(err)
		}
		if err := validateAssignment(assignment); err != nil {
			t.Fatalf("assignment invalid: %v", err)
		}
		if line, advanced := ProjectAdvanceDispatch(assignment); advanced {
			if assignment.AdvanceCause != "automatic" || assignment.AdvanceTrigger != inference.OutcomeLaunchRefused || assignment.AdvanceFromPosition == nil || *assignment.AdvanceFromPosition != 0 || assignment.AdvanceToPosition == nil || *assignment.AdvanceToPosition != 1 || assignment.PredecessorAssignmentRef == nil {
				t.Fatalf("advance ownership is incomplete: %#v", assignment)
			}
			dispatchLines = append(dispatchLines, line)
		}
	}
	if len(dispatchLines) != 1 {
		t.Fatalf("dispatch lines=%d", len(dispatchLines))
	}
	line := dispatchLines[0]
	if line.Trigger != "launch_refused" || line.FromPosition != 0 || line.ToPosition != 1 || line.TargetRef != "secondary" || line.UnitsConsumed != 1 || line.UnitsRemaining != 0 || line.PredecessorAssignmentRef == "" {
		t.Fatalf("dispatch line=%#v", line)
	}
}

// Journey 9 (SC-009): two distinct trigger failures accumulate units 1 then 2
// with adjacent predecessor references and exactly two projection pairs; the
// exhaustion journey emits no unmatched dispatch line.
func TestFallbackJourneyCumulativeAccounting(t *testing.T) {
	requireLegacyAutomaticFallback(t)
	root := t.TempDir()
	helper := buildFixture(t)
	selection := fallbackSelection(t, root, helper, "launch-refused", 2)
	wiring := fixtureTargetV3(t, "secondary", "fixture-v1", helper, []string{"CHORUS_FIXTURE_FAIL_BEFORE_INITIALIZE=1"}, 15000)
	healthy := fixtureTargetV3(t, "tertiary", "fixture-v1", helper, nil, 15000)
	role := selection.Roles[0].Role
	role.OrderedTargetAliases = []string{"primary", "secondary", "tertiary"}
	selection.Roles[0] = catalog.PreparedRole{Role: role, Targets: []catalog.ResolvedTarget{selection.Roles[0].Targets[0], wiring, healthy}}
	selection.Profile.ReviewChorus.Roles = []catalog.Role{role}
	result, err := (Service{}).Sing(context.Background(), newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection).Input)
	if err != nil {
		t.Fatal(err)
	}
	attempts := roleAttempts(t, *result.Run)
	if len(attempts) != 3 || attempts[0].PreInferenceFailure != "launch_refused" || attempts[1].PreInferenceFailure != "wiring_failure" || attempts[2].Availability != "provider_content" {
		t.Fatalf("attempts=%#v", attempts)
	}
	state := readRunState(t, *result.Run)
	reader, _, _ := store.OpenReader(*result.Run)
	for i, want := range []string{inference.OutcomeLaunchRefused, inference.OutcomeWiringFailure} {
		if attempts[i].WrapperObservationRef == nil {
			t.Fatalf("trigger attempt %d lacks observation", i)
		}
		observation, readErr := readJSON[wrapperFact](reader, *attempts[i].WrapperObservationRef)
		if readErr != nil || observation.ErrorCode != want || observation.PreInferenceFailure != want {
			t.Fatalf("trigger attempt %d observation=%#v err=%v", i, observation, readErr)
		}
	}
	byNumber := map[int]AssignmentV1{}
	dispatchCount := 0
	for _, ref := range state.Steps[0].Inputs {
		if ref.ArtifactType != AssignmentArtifactV1 {
			continue
		}
		data, _ := reader.ReadBlob(ref.Content)
		var assignment AssignmentV1
		if err := json.Unmarshal(data, &assignment); err != nil {
			t.Fatal(err)
		}
		byNumber[assignment.AttemptNumber] = assignment
		if _, advanced := ProjectAdvanceDispatch(assignment); advanced {
			dispatchCount++
		}
	}
	if dispatchCount != 2 {
		t.Fatalf("dispatch projections=%d", dispatchCount)
	}
	second, third := byNumber[2], byNumber[3]
	if second.FallbackUnitsConsumed != 1 || second.FallbackUnitsRemaining != 1 || third.FallbackUnitsConsumed != 2 || third.FallbackUnitsRemaining != 0 {
		t.Fatalf("cumulative accounting second=%#v third=%#v", second, third)
	}
	if second.PredecessorAssignmentRef == nil || third.PredecessorAssignmentRef == nil || *third.PredecessorAssignmentRef != second.AssignmentRef {
		t.Fatalf("predecessor chain broken: %#v %#v", second.PredecessorAssignmentRef, third.PredecessorAssignmentRef)
	}
	if second.AdvanceTrigger != "launch_refused" || third.AdvanceTrigger != "wiring_failure" {
		t.Fatalf("triggers second=%q third=%q", second.AdvanceTrigger, third.AdvanceTrigger)
	}
}

// piShimTarget realizes a catalog-v3 target whose client is the real Node
// forwarder shim under the fake Pi harness, wired through the same rendered
// working-directory MCP configuration production uses. brokenTransport
// renders a nonexistent server command so the handshake fails pre-marker.
func stageCallerPiShim(t *testing.T, source string) {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(filepath.Dir(filepath.Dir(executable)), "share", "chorus-review", "executors", "pi-shim", "extension.mjs")
	raw, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0755); err != nil {
		t.Fatal(err)
	}
	staged, err := os.CreateTemp(filepath.Dir(destination), ".owned-shim-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(staged.Name())
	n, writeErr := staged.Write(raw)
	closeErr := staged.Close()
	if err := errors.Join(writeErr, closeErr); err != nil || n != len(raw) {
		t.Fatalf("stage private caller shim: bytes=%d/%d error=%v", n, len(raw), err)
	}
	// Publish only a fully closed private fixture file, never overwrite an
	// existing caller asset or touch an installed product/runtime.
	if err := os.Link(staged.Name(), destination); err != nil && !os.IsExist(err) {
		t.Fatal(err)
	}
	observed, err := os.ReadFile(destination)
	if err != nil || !bytes.Equal(observed, raw) {
		t.Fatalf("private caller shim differs from exact source: %v", err)
	}
}

func piShimTarget(t *testing.T, ref string, brokenTransport bool) catalog.ResolvedTarget {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node unavailable; the Pi fallback journey runs where the Node gate runs")
	}
	_, file, _, _ := runtime.Caller(0)
	shim := filepath.Join(filepath.Dir(file), "..", "..", "executors", "pi-shim", "extension.mjs")
	harness := filepath.Join(filepath.Dir(file), "..", "inference", "testdata", "fake-pi-harness.mjs")
	stageCallerPiShim(t, shim)
	command := any("{server_binary}")
	if brokenTransport {
		command = "/nonexistent/chorus-submission-server"
	}
	controls := map[string]any{"controlled_pi_harness": true}
	profile := inference.LaunchProfile{
		ClientRef:              "client-" + ref,
		WiringKind:             inference.WiringPiExtension,
		ClientExecutablePath:   node,
		ClientDeclaredControls: &controls,
		SubmissionWiring: map[string]any{
			"argv":       []any{"{client_executable}", harness, "{forwarder_shim}", "--finite-load-only"},
			"mcp_config": map[string]any{"mcpServers": map[string]any{"chorus": map[string]any{"command": command, "args": []any{"mcp-submit", "{evidence_dir}", "{nonce}", "{schema_sha256}", "{lifetime_ms}"}}}},
		},
		Limits:        inference.Limits{TimeoutMS: 15000, TermGraceMS: 200, MaxStdoutBytes: 1 << 20, MaxStderrBytes: 1 << 20},
		ClientOptions: map[string]string{},
	}
	digest, err := inference.ProfileDigest(profile)
	if err != nil {
		t.Fatal(err)
	}
	max := 4096
	temperature := float64(0)
	return catalog.ResolvedTarget{TargetRef: ref, ClientRef: profile.ClientRef, WiringKind: profile.WiringKind, Client: profile, ClientProfileSHA256: digest, Model: "fixture-v1", SupportedProjectionRefs: fixtureProjectionRefs(), ModelOptions: catalog.ModelOptions{Temperature: &temperature, MaxOutputTokens: &max}, Dispatch: catalog.DispatchOptions{SamePrefixFollowerOffsetMS: 5}}
}

func piShimManagedPreinitFailureTarget(t *testing.T, ref string) catalog.ResolvedTarget {
	t.Helper()
	target := piShimTarget(t, ref, false)
	argv := target.Client.SubmissionWiring["argv"].([]any)
	argv[len(argv)-1] = "--finite-handshake-failure"
	digest, err := inference.ProfileDigest(target.Client)
	if err != nil {
		t.Fatal(err)
	}
	target.ClientProfileSHA256 = digest
	return target
}

// SC-002 end-to-end (IFR-001 F8): the unchanged Pi shim encounters a real
// managed-server transport failure before initialization, then fallback
// advances through Service.Sing to the configured successor.
func TestFallbackJourneyPiHandshakeFailureAdvances(t *testing.T) {
	root := t.TempDir()
	helper := buildFixture(t)
	selection := fallbackSelection(t, root, helper, "launch-refused", 1)
	selection.Roles[0].Targets[0] = piShimManagedPreinitFailureTarget(t, "primary")
	selection.Target = selection.Roles[0].Targets[0]
	result, err := (Service{}).Sing(context.Background(), newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection).Input)
	if err != nil {
		t.Fatal(err)
	}
	attempts := roleAttempts(t, *result.Run)
	if len(attempts) != 2 {
		t.Fatalf("attempts=%d", len(attempts))
	}
	if attempts[0].PreInferenceFailure != "wiring_failure" || attempts[0].TargetPosition != 0 || attempts[0].ResolvedTarget.WiringKind != "pi_extension" {
		t.Fatalf("pi predecessor=%#v", attempts[0])
	}
	if attempts[1].TargetPosition != 1 || attempts[1].Availability != "provider_content" {
		t.Fatalf("successor=%#v", attempts[1])
	}
	// SC-006 (IFR-001 F9): the persisted process evidence carries the
	// controller-clock elapsed_ms wire field for the launched pi client.
	if attempts[0].ProcessObservationRef == nil {
		t.Fatal("pi predecessor lacks process evidence")
	}
	reader, _, _ := store.OpenReader(*result.Run)
	data, err := reader.ReadBlob(*attempts[0].ProcessObservationRef)
	if err != nil {
		t.Fatal(err)
	}
	var record struct {
		Process *struct {
			ElapsedMS *int64 `json:"elapsed_ms"`
		} `json:"process"`
	}
	if err := json.Unmarshal(data, &record); err != nil {
		t.Fatal(err)
	}
	if record.Process == nil || record.Process.ElapsedMS == nil || *record.Process.ElapsedMS < 0 {
		t.Fatal("persisted process evidence lacks controller-clock elapsed_ms")
	}
}

// A healthy pi_extension load (marker committed, no tool call) classifies
// no_submission and defers to triage: the Pi wiring itself never converts a
// non-trigger outcome into an advance.
func TestFallbackJourneyPiLoadOnlyNoSubmissionDefersToTriage(t *testing.T) {
	root := t.TempDir()
	helper := buildFixture(t)
	selection := fallbackSelection(t, root, helper, "launch-refused", 1)
	selection.Roles[0].Targets[0] = piShimTarget(t, "primary", false)
	selection.Target = selection.Roles[0].Targets[0]
	result, err := (Service{}).Sing(context.Background(), newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection).Input)
	if err != nil {
		t.Fatal(err)
	}
	attempts := roleAttempts(t, *result.Run)
	if len(attempts) != 1 || attempts[0].PreInferenceFailure != "" {
		t.Fatalf("pi no_submission advanced: %#v", attempts)
	}
	if readRunState(t, *result.Run).PendingInteraction == nil {
		t.Fatal("pi no_submission did not pause for triage")
	}
}

// Data-model §5 fault ordering (IFR-001 F7): a persistence failure at either
// transition point — successor materialization or fallback-event
// publication — fails the run closed before dispatch and spends no call.
func TestFallbackTransitionFaultSpendsNoCall(t *testing.T) {
	requireLegacyAutomaticFallback(t)
	helper := buildFixture(t)
	for _, point := range []string{"successor-persist", "fallback-publish"} {
		t.Run(point, func(t *testing.T) {
			root := t.TempDir()
			sentinel := filepath.Join(t.TempDir(), "successor-launched")
			selection := fallbackSelection(t, root, helper, "launch-refused", 1)
			selection.Roles[0].Targets[1] = fixtureTargetV3(t, "secondary", "fixture-v1", helper, []string{"CHORUS_FIXTURE_COUNT_FILE=" + sentinel}, 15000)
			previous := transitionFault
			transitionFault = func(p string) error {
				if p == point {
					return errors.New("injected transition fault at " + p)
				}
				return nil
			}
			defer func() { transitionFault = previous }()
			_, err := (Service{}).Sing(context.Background(), newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection).Input)
			if err == nil || !strings.Contains(err.Error(), "injected transition fault") {
				t.Fatalf("transition fault not surfaced: %v", err)
			}
			if _, statErr := os.Stat(sentinel); !os.IsNotExist(statErr) {
				t.Fatalf("successor launched despite %s fault", point)
			}
		})
	}
}

// SC-003 action matrix (IFR-001 F6): the advance/triage action for every
// outcome in the authoritative catalog. A future outcome fails this test
// until it receives an explicit action expectation, and the production
// trigger predicate must match the matrix exactly.
func TestFallbackActionMatrixIsExhaustive(t *testing.T) {
	action := map[string]string{
		inference.OutcomeAccepted:          "none",
		inference.OutcomeSchemaInvalid:     "triage",
		inference.OutcomeNoSubmission:      "triage",
		inference.OutcomeDuplicate:         "triage",
		inference.OutcomeIncompleteRecord:  "triage",
		inference.OutcomeWiringFailure:     "advance",
		inference.OutcomeTimeLimitExceeded: "triage",
		inference.OutcomeLaunchRefused:     "advance",
		inference.OutcomeProcessFailure:    "triage",
	}
	for _, outcome := range inference.NormativeOutcomes {
		expected, listed := action[outcome]
		if !listed {
			t.Fatalf("outcome %q has no action expectation; extend the matrix and its journeys before shipping it", outcome)
		}
		if got := isFallbackTrigger(outcome); got != (expected == "advance") {
			t.Fatalf("outcome %q: trigger predicate=%v, matrix expects %q", outcome, got, expected)
		}
	}
	if len(action) != len(inference.NormativeOutcomes) {
		t.Fatalf("action matrix lists %d outcomes; catalog has %d", len(action), len(inference.NormativeOutcomes))
	}
}

// SC-004 deterministic bound (IFR-001 F6): across chain lengths and
// tolerances, walking the advance rule from position zero consumes exactly
// min(chain length, tolerance+1) attempts.
func TestFallbackBoundMatrix(t *testing.T) {
	for chain := 1; chain <= 4; chain++ {
		for tolerance := 0; tolerance <= 3; tolerance++ {
			attempts := 1
			position := 0
			for {
				next, progress := nextUnavailableTarget(true, position, chain, tolerance)
				if !progress {
					break
				}
				attempts++
				position = next
			}
			if want := min(chain, tolerance+1); attempts != want {
				t.Fatalf("chain=%d tolerance=%d attempts=%d want %d", chain, tolerance, attempts, want)
			}
		}
	}
}

// IFR-001 F4: the reviewer's proposed bypass — an advance to position 1 with
// zero consumed units — is rejected by the composed validator invariants
// (advance fields force the profile_order branch, which binds consumed units
// to the automatic target position, which the advance clause binds to the
// advanced-to position).
func TestValidateAssignmentRejectsAdvanceWithoutConsumedUnit(t *testing.T) {
	base := minimalValidAdvanceAssignment()
	if err := validateAssignment(base); err != nil {
		t.Fatalf("baseline advance assignment invalid: %v", err)
	}
	bypass := base
	bypass.FallbackUnitsConsumed = 0
	bypass.FallbackUnitsRemaining = bypass.FallbackToleranceLimit
	if err := validateAssignment(bypass); err == nil {
		t.Fatal("advance with zero consumed units was accepted")
	}
	wrongStage := base
	wrongStage.StageRef = "deliberation"
	wrongStage.RequiredDownstreamProjectionRefs = []string{}
	wrongStage.ReviewMemberCompatibleTargetRefs = []string{}
	if err := validateAssignment(wrongStage); err == nil {
		t.Fatal("advance outside the Review stage was accepted")
	}
	orphanFields := base
	orphanFields.AdvanceCause = ""
	if err := validateAssignment(orphanFields); err == nil {
		t.Fatal("advance fields without an automatic cause were accepted")
	}
}

// IFR-001 F1: deliberation evidence is structurally unable to carry the
// trigger field — the seam observation never stamps it (inference-side
// regression), the wrapper-fact copy preserves emptiness, and the
// deliberation source contains neither the field nor any fallback machinery.
func TestDeliberationEvidenceCarriesNoTriggerField(t *testing.T) {
	wrapped := inference.ObservationV2(inference.SeamTarget{TargetRef: "downstream", Model: "fixture-v1", ExecutorKind: "mcp_stdio"}, inference.AdmittedSubmission{}, inference.AttemptEvidenceV2{Outcome: inference.OutcomeWiringFailure})
	fact := materializeWrapperFactV2(wrapped)
	if fact.WrapperSchema != InferenceObservationArtifactV2 || fact.PreInferenceFailure != "" {
		t.Fatalf("wrapper fact built from the v2 seam carries trigger evidence: %#v", fact)
	}
	source, err := os.ReadFile("deliberation.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{"PreInferenceFailure", "nextUnavailableTarget", "transitionFault", "isFallbackTrigger"} {
		if strings.Contains(string(source), token) {
			t.Fatalf("deliberation source contains fallback machinery %q", token)
		}
	}
}

// minimalValidAdvanceAssignment fabricates the smallest advance successor
// the value validator accepts: profile_order, Review stage, position 1,
// one consumed unit of a tolerance-1 chain of two targets.
func minimalValidAdvanceAssignment() AssignmentV1 {
	ref := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("ab", 32), ByteLength: 1}
	position, from, to := 1, 0, 1
	chain := "fallback-chain-000001"
	predecessor := "assignment-000001"
	return AssignmentV1{
		AssignmentSchema:                 AssignmentArtifactV1,
		AssignmentRef:                    "assignment-000002",
		ConfigurationResolutionRef:       ref,
		StageRef:                         "review",
		StepRef:                          "step-review",
		TaskRef:                          "task-review",
		MemberID:                         "member-1",
		RoleID:                           "role-1",
		RoleInstructionRef:               ref,
		CanonicalResponseContractRef:     ref,
		GenerationProjectionRef:          ref,
		ProjectionRef:                    "review-response-v1-shared-v2",
		ConstructionInputRefs:            []ArtifactRef{{ArtifactType: "chorus-review.assignment-input.v1", Content: ref}},
		TargetPolicySource:               "profile_order",
		AutomaticTargetAliases:           []string{"primary", "secondary"},
		AutomaticTargetRefs:              []string{"primary", "secondary"},
		CompatibleRegistryTargetRefs:     []string{"secondary"},
		RequiredDownstreamProjectionRefs: []string{"grouping-response-v1-shared"},
		ReviewMemberCompatibleTargetRefs: []string{"secondary"},
		AutomaticTargetPosition:          &position,
		FallbackChainRef:                 &chain,
		FallbackToleranceLimit:           1,
		FallbackUnitsConsumed:            1,
		FallbackUnitsRemaining:           0,
		AttemptNumber:                    2,
		PredecessorAssignmentRef:         &predecessor,
		AdvanceCause:                     "automatic",
		AdvanceTrigger:                   "launch_refused",
		AdvanceFromPosition:              &from,
		AdvanceToPosition:                &to,
	}
}
