package run

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/progress"
	"github.com/wikey/chorus-review/internal/store"
)

// The approval era ordered this witness through an operator re-dispatch; on
// the completion basis the profile-policy explicit-one plan orders the same
// serialized Review wave and the satisfied composition completes factually.
func TestReviewExplicitOnePolicyIsCompletionOrdered(t *testing.T) {
	root := t.TempDir()
	helper := buildFixture(t)
	guardDir := filepath.Join(root, "review-order-guard")
	guard := fixtureTargetV3(t, "ordered", "fixture-v2", helper, []string{
		"CHORUS_FIXTURE_CONCURRENCY_DIR=" + guardDir,
		"CHORUS_FIXTURE_CONCURRENCY_DELAY_MS=100",
	}, 20000)
	selection := contrastoSelection(t, root, helper, nil, "")
	selection.CapturedTargets = append(selection.CapturedTargets, guard)
	for i := range selection.Roles {
		selection.Roles[i].Targets = []catalog.ResolvedTarget{guard}
		selection.Roles[i].Role.OrderedTargetAliases = []string{guard.TargetRef}
		selection.Profile.ReviewChorus.Roles[i] = selection.Roles[i].Role
	}
	selection.Profile.ReviewChorus.MaxParallelCalls = 1
	selection.Profile.FramingChorus, selection.Profile.OptionsChorus, selection.Deliberation = nil, nil, nil
	sink := newReviewProgressCapture()
	ctx := attachReviewProgressCapture(context.Background(), sink)
	initial, err := (Service{}).Sing(ctx, newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection).Input)
	if err != nil {
		t.Fatal(err)
	}
	state := readRunState(t, *initial.Run)
	if state.PendingInteraction != nil || state.Terminal == nil || state.ReviewControl.CompletedReviewRef == nil || state.ReviewControl.ApprovedReviewRecordRef != nil {
		t.Fatalf("ordered Review lacked its factual completion: pending=%v terminal=%v", state.PendingInteraction != nil, state.Terminal != nil)
	}
	roles := reviewRoleOrder(selection)
	expected := make([]string, 0, 2*len(roles))
	for _, role := range roles {
		expected = append(expected, "start review "+role, "finish review "+role)
	}
	assertFixtureCompletionOrder(t, guardDir, expected)
	assertReviewProgressOrder(t, sink.snapshot(), roles, roles, "ordered")
}

func TestDownstreamExplicitOneIsCompletionOrdered(t *testing.T) {
	// Same six-member/explicit-one contract through current Raw Ballot ingress.
	sink := newReviewProgressCapture()
	assertHeldFramingFamily(t, 6, 1, "", sink)
}

func TestDownstreamCancellationStopsTailAndContinuationReusesCapturedSeries(t *testing.T) {
	sink := newReviewProgressCapture()
	journey := beginHeldFramingObserved(t, 6, 1, "", func(ctx context.Context) context.Context {
		return attachReviewProgressCapture(ctx, sink)
	}, true)
	waitHeldStarts(t, journey, 1)
	journey.cancel()
	outcome := finishHeld(t, journey)
	if outcome.err != nil || !outcome.result.Interrupted || len(heldStarts(t, journey.dir)) != 1 {
		t.Fatalf("one-member cancellation crossed its tail: %+v %v", outcome.result, outcome.err)
	}
	captured := readRunState(t, journey.run)
	step := stepByRef(&captured, "framing_ballots")
	if step == nil || len(captured.AssignmentExecution.Assignments) != 12 {
		t.Fatal("current Review/Raw family lost its twelve captured rows")
	}
	attempts := attemptsByTask(mustReader(t, journey.run), *step)
	frames := strings.Join(sink.snapshot(), "")
	if attempt, associated := attempts[journey.tasks[0]]; associated && attempt.AssignmentRef.BlobRef != "" {
		if !strings.Contains(frames, "1/6 settled · "+expectedReviewTestLabel(journey.roles[0])+" — interrupted\n") || strings.Contains(frames, "2/6 settled") {
			t.Fatalf("interrupted association or unentered tail misstated: %q", frames)
		}
	} else if strings.Contains(frames, " settled · ") {
		t.Fatalf("unassociated interruption counted as a settlement: %q", frames)
	}
	inputs, _ := json.Marshal(step.Inputs)
	startHeldCommand(journey, func(ctx context.Context) (SingResult, error) { return (Service{}).Continue(ctx, journey.run) })
	for index := 1; index < len(journey.tasks); index++ {
		starts := waitHeldStarts(t, journey, index+1)
		if starts[index].task != journey.tasks[index] {
			t.Fatal("continuation replayed or reordered original member")
		}
		releaseHeld(t, journey, journey.tasks[index])
		waitHeldAttempt(t, journey, journey.tasks[index])
	}
	outcome = finishHeld(t, journey)
	if outcome.err != nil || outcome.result.Status == nil || *outcome.result.Status != "awaiting_input" {
		t.Fatal("original tail did not reach one recovery boundary", outcome.err)
	}
	final := readRunState(t, journey.run)
	after, _ := json.Marshal(stepByRef(&final, "framing_ballots").Inputs)
	if !bytes.Equal(inputs, after) || len(final.AssignmentExecution.Assignments) != len(captured.AssignmentExecution.Assignments) || final.AssignmentExecution.NextAssignmentNumber != captured.AssignmentExecution.NextAssignmentNumber || len(heldStarts(t, journey.dir)) != 6 {
		t.Fatal("continuation replaced authority or replayed original call")
	}
	for index, row := range captured.AssignmentExecution.Assignments {
		if final.AssignmentExecution.Assignments[index].AssignmentArtifactRef != row.AssignmentArtifactRef {
			t.Fatal("continuation replaced original identity")
		}
	}
	brief, err := readJSON[assignmentRecoveryBriefV1](mustReader(t, journey.run), final.PendingInteraction.Brief)
	if err != nil || len(brief.Facts.Unresolved) != 1 {
		t.Fatal("continuation lost the single original uncertain member", err)
	}
	log, err := ReadReducedRunLogV2(mustReader(t, journey.run), journey.run)
	if err != nil {
		t.Fatal(err)
	}
	settled := 0
	for _, entry := range log.Entries {
		if entry.Kind == "wave_settled" && entry.StepRef != nil && *entry.StepRef == "framing_ballots" {
			settled++
		}
	}
	if settled != 1 {
		t.Fatal("original wave was not settled exactly once")
	}
}

type heldFixtureEvent struct {
	kind, task, role string
	pid              int
}
type heldFramingOutcome struct {
	result SingResult
	err    error
}
type heldFramingJourney struct {
	dir, run string
	binary   string
	roles    []string
	tasks    []string
	cancel   context.CancelFunc
	done     chan heldFramingOutcome
	consumed bool
}

// The current barrier is selected whole-family v8 generation and logged
// interrupted recovery; old v1 decision-frame groups remain historical.
func TestOptionsGlobalGenerationRecoveryBarrier(t *testing.T) {
	t.Run("selected-generation-barrier", testCompositionChorusCrossScoredGenerationBarrier)
	t.Run("interrupted-recovery-wave", testCompositionChorusInterruptedRecoveryWaveCombinesFailedPeer)
}

func TestOptionsGenerationCancellationKeepsOriginalGlobalFamily(t *testing.T) {
	t.Run("chorus-unstarted-drain", testCompositionChorusInterruptedRecoveryWaveDrainsOnlyUnstarted)
	t.Run("single-unstarted-drain", testCompositionSingleOptionsInterruptedDrainsOnlyUnstarted)
}

func TestOptionsEvaluationCancellationReusesCandidatesAndOriginalTail(t *testing.T) {
	t.Run("selected-evaluation-drain", testCompositionChorusEvaluationInterruptedDrainsOnlyUnstarted)
	t.Run("selected-evaluation-operator-recovery", testCompositionChorusEvaluationStartedRecoveryCallRequiresOperator)
}

// The current family has no generation at accepted no-build boundaries;
// generated-only work performs generation and deliberately no evaluation.
// Empty provider candidates are a separate response-contract failure.
func TestCurrentOptionsNoBuildAndGeneratedOnlyBoundaries(t *testing.T) {
	t.Run("chorus-late-no-build", testCompositionChorusOptionsLateNoBuildFromCompleteSelection)
	t.Run("single-late-no-build", testCompositionSingleOptionsLateNoBuildHasDistinctTerminal)
	t.Run("single-generated-only", testCompositionSingleOptionsAcceptReachesRealGeneration)
}

func TestReviewAdditionalCapacities(t *testing.T) {
	for _, limit := range []int{1, 9, 32} {
		t.Run(fmt.Sprintf("limit-%d", limit), func(t *testing.T) { assertHeldReviewFamily(t, limit) })
	}
}
func TestFramingAdditionalCapacities(t *testing.T) {
	t.Run("6-at-9", func(t *testing.T) { assertHeldFramingFamily(t, 6, 9, "") })
	t.Run("32-at-32", func(t *testing.T) { assertHeldFramingFamily(t, 32, 32, "") })
}

func beginHeldFraming(t *testing.T, count, limit int, malformRole string, cooperative ...bool) *heldFramingJourney {
	t.Helper()
	return beginHeldFramingObserved(t, count, limit, malformRole, nil, cooperative...)
}

func beginHeldFramingObserved(t *testing.T, count, limit int, malformRole string, wrap func(context.Context) context.Context, cooperative ...bool) *heldFramingJourney {
	t.Helper()
	return beginHeldFramingWithLifetime(t, count, limit, malformRole, wrap, 60000, cooperative...)
}

func beginHeldFramingWithLifetime(t *testing.T, count, limit int, malformRole string, wrap func(context.Context) context.Context, clientLifetimeMS int, cooperative ...bool) *heldFramingJourney {
	t.Helper()
	root := t.TempDir()
	helper := buildFixture(t)
	dir := filepath.Join(root, "held-clients")
	selection := contrastoSelection(t, root, helper, nil, "")
	for len(selection.Roles) < count {
		extra := selection.Roles[0]
		extra.Role.RoleID = fmt.Sprintf("fixture_role_%03d", len(selection.Roles)+1)
		extra.Role.Instruction = "Review as " + extra.Role.RoleID + ".\n"
		selection.Roles = append(selection.Roles, extra)
		selection.Profile.ReviewChorus.Roles = append(selection.Profile.ReviewChorus.Roles, extra.Role)
	}
	if len(selection.Roles) != count {
		t.Fatalf("fixture roster=%d want %d", len(selection.Roles), count)
	}
	roles := reviewRoleOrder(selection)
	tasks := []string{}
	malformed := []string{}
	for index, role := range roles {
		task := fmt.Sprintf("framing-ballot-%06d", count+index+1)
		tasks = append(tasks, task)
		if malformRole == "all" || malformRole == role {
			malformed = append(malformed, task)
		}
	}
	env := []string{"CHORUS_FIXTURE_PARALLEL_DIR=" + dir, "CHORUS_FIXTURE_PARALLEL_TASK_PREFIX=framing-ballot-"}
	if len(cooperative) > 0 && cooperative[0] {
		env = append(env, "CHORUS_FIXTURE_COOPERATIVE_HOLD=1")
	}
	if len(malformed) != 0 {
		env = append(env, "CHORUS_FIXTURE_MALFORM_TASKS="+strings.Join(malformed, ","))
	}
	guard := fixtureTargetV3(t, "held-primary", "fixture-v2", helper, env, clientLifetimeMS)
	guard.SupportedProjectionRefs = append(guard.SupportedProjectionRefs, "raw-finding-ballot-response-v2-shared", "problem-counsel-v2-shared", "semantic-framing-questions-v1-shared")
	for index := range selection.Roles {
		selection.Roles[index].Targets = []catalog.ResolvedTarget{guard}
		selection.Roles[index].Role.OrderedTargetAliases = []string{"held-primary"}
	}
	selection.CapturedTargets, selection.Target = nil, guard
	selection.Profile.ReviewChorus.MinSuccessfulRoles = count
	fixture := newCurrentBallotFixture(t, filepath.Join(root, "storage"), selection, count, limit)
	initial, err := (Service{}).Sing(context.Background(), fixture.Input)
	if err != nil || initial.Run == nil {
		for cause := err; cause != nil; cause = errors.Unwrap(cause) {
			t.Logf("held capture cause %T: %v", cause, cause)
		}
		t.Fatal("genuine current held Review capture", err)
	}
	// The satisfied Review completes factually during Sing and parks the run
	// at its Framing input; no approval answer exists on the completion
	// basis.
	state := readRunState(t, *initial.Run)
	if state.PendingInteraction == nil || state.ReviewControl.CompletedReviewRef == nil || state.ReviewControl.ApprovedReviewRecordRef != nil {
		t.Fatal("held native Review lacks its factual completion")
	}
	if state.AssignmentExecution.NextAssignmentNumber != count+1 || stepByRef(&state, "framing_input") == nil {
		t.Fatalf("held fixture did not reach native selected-input boundary: next=%d pending=%+v", state.AssignmentExecution.NextAssignmentNumber, state.PendingInteraction)
	}
	brief, err := readJSON[framingInputBriefV1](mustReader(t, *initial.Run), state.PendingInteraction.Brief)
	if err != nil || brief.Facts.PresentedInputRef.BlobRef == "" {
		t.Fatal("native held selected input", err)
	}
	answer := writeStructuredCue(t, root, "select-held-current-input.yaml", state.PendingInteraction.InteractionRef, map[string]any{"response_schema": framingInputResponseV2, "action": "use_presented", "presented_input_ref": brief.Facts.PresentedInputRef})
	ctx, cancel := context.WithCancel(context.Background())
	journey := &heldFramingJourney{dir: dir, run: *initial.Run, roles: roles, tasks: tasks, cancel: cancel, done: make(chan heldFramingOutcome, 1)}
	go func() {
		if wrap != nil {
			ctx = wrap(ctx)
		}
		result, err := (Service{}).Cue(ctx, CueInput{RunPath: journey.run, AnswerPath: answer})
		if err == nil && !result.Interrupted && ctx.Err() == nil && result.Status != nil && *result.Status == "running" {
			result, err = (Service{}).Continue(ctx, journey.run)
		}
		journey.done <- heldFramingOutcome{result, err}
	}()
	t.Cleanup(func() {
		journey.cancel()
		if !journey.consumed {
			select {
			case <-journey.done:
				journey.consumed = true
			case <-time.After(15 * time.Second):
				t.Error("held current fixture did not drain after cancellation")
			}
		}
	})
	return journey
}

func heldEvents(t *testing.T, dir string) []heldFixtureEvent {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "events"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	events := []heldFixtureEvent{}
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		parts := strings.Fields(line)
		if len(parts) == 0 {
			continue
		}
		if len(parts) != 4 {
			t.Fatalf("malformed held event: %q", line)
		}
		pid, err := strconv.Atoi(parts[3])
		if err != nil {
			t.Fatal(err)
		}
		events = append(events, heldFixtureEvent{parts[0], parts[1], parts[2], pid})
	}
	return events
}
func heldStarts(t *testing.T, dir string) []heldFixtureEvent {
	t.Helper()
	starts := []heldFixtureEvent{}
	for _, event := range heldEvents(t, dir) {
		if event.kind == "start" {
			starts = append(starts, event)
		}
	}
	return starts
}
func waitHeldStarts(t *testing.T, journey *heldFramingJourney, count int) []heldFixtureEvent {
	t.Helper()
	return waitHeldStartsBefore(t, journey, count, time.Now().Add(15*time.Second))
}

func waitHeldStartsBefore(t *testing.T, journey *heldFramingJourney, count int, deadline time.Time) []heldFixtureEvent {
	t.Helper()
	for {
		starts := heldStarts(t, journey.dir)
		if len(starts) >= count {
			return starts
		}
		if time.Now().After(deadline) {
			select {
			case outcome := <-journey.done:
				journey.consumed = true
				status := ""
				if outcome.result.Status != nil {
					status = *outcome.result.Status
				}
				stateSummary := "unavailable"
				if journey.run != "" {
					if data, readErr := testProjectedStateBytes(journey.run); readErr == nil {
						if state, decodeErr := DecodeState(data); decodeErr == nil {
							step := stepByRef(&state, "framing")
							stateSummary = fmt.Sprintf("run=%s next=%v framing=%#v", state.Run.Status, state.NextStepRef, step)
						}
					}
				}
				t.Fatalf("held family returned after %d starts, want %d: status=%s interrupted=%v state=%s err=%v", len(starts), count, status, outcome.result.Interrupted, stateSummary, outcome.err)
			default:
			}
			stateSummary := "unavailable"
			if data, readErr := testProjectedStateBytes(journey.run); readErr == nil {
				if state, decodeErr := DecodeState(data); decodeErr == nil {
					step := stepByRef(&state, "options")
					if step != nil {
						stateSummary = fmt.Sprintf("run=%s next=%v options=%s inputs=%d attempts=%d assignments=%d", state.Run.Status, state.NextStepRef, step.Status, len(step.Inputs), len(step.Attempts), len(state.AssignmentExecution.Assignments))
					}
				}
			}
			t.Fatalf("held family reached %d starts, want %d; %s: %#v", len(starts), count, stateSummary, starts)
		}
		time.Sleep(2 * time.Millisecond)
	}
}
func releaseHeld(t *testing.T, journey *heldFramingJourney, task string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(journey.dir, "release-"+task), nil, 0600); err != nil {
		t.Fatal(err)
	}
}
func waitHeldAttempt(t *testing.T, journey *heldFramingJourney, task string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	logPath := filepath.Join(journey.run, store.RunLogV2Name)
	lastSize := int64(-1)
	for {
		// Length is a polling hint only. Avoid replaying the same prefix
		// repeatedly while the writer is still publishing the next result.
		info, err := os.Stat(logPath)
		if err != nil {
			t.Fatal(err)
		}
		if info.Size() != lastSize {
			lastSize = info.Size()
			state := readRunState(t, journey.run)
			step := stepByRef(&state, "framing_ballots")
			if step != nil {
				if _, ok := attemptsByTask(mustReader(t, journey.run), *step)[task]; ok {
					return
				}
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("closed attempt %s was not published while peers remained held", task)
		}
		time.Sleep(2 * time.Millisecond)
	}
}
func finishHeld(t *testing.T, journey *heldFramingJourney) heldFramingOutcome {
	t.Helper()
	return finishHeldBefore(t, journey, time.Now().Add(10*time.Second))
}

func finishHeldBefore(t *testing.T, journey *heldFramingJourney, deadline time.Time) heldFramingOutcome {
	t.Helper()
	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()
	select {
	case outcome := <-journey.done:
		journey.consumed = true
		if outcome.err == nil && !outcome.result.Interrupted && journey.run != "" {
			assertCapturedParallelAuthority(t, journey.run)
		}
		return outcome
	case <-timer.C:
		t.Fatal("held family did not return after releases")
	}
	return heldFramingOutcome{}
}

func TestDownstreamHeldParallelFamilies(t *testing.T) {
	for _, limit := range []int{0, 1, 3, 4} {
		t.Run(fmt.Sprintf("6-at-%d", limit), func(t *testing.T) { assertHeldFramingFamily(t, 6, limit, "") })
	}
}
func TestParallelCallsUnlimited32Held(t *testing.T) { assertHeldFramingFamily(t, 32, 0, "") }
func TestDownstreamOrdinaryFailurePreservesPeersAndLaterBatches(t *testing.T) {
	assertHeldFramingFamily(t, 6, 3, "systems_architect")
}

// heldFramingSettlement wakes the audited fixture after rendering an admitted
// ballot. It does not block production or substitute for the exact task's log
// assertion. The fixture releases calls one at a time, so one slot suffices.
type heldFramingSettlement chan string

func (s heldFramingSettlement) TryFrame(line string) bool {
	if strings.HasSuffix(line, " — ballot accepted\n") {
		select {
		case s <- line:
		default:
			return false
		}
	}
	return true
}
func (s heldFramingSettlement) Close() { close(s) }

func assertHeldFramingFamily(t *testing.T, count, limit int, malformRole string, captures ...*reviewProgressCapture) {
	t.Helper()
	var wrap func(context.Context) context.Context
	if len(captures) != 0 {
		wrap = func(ctx context.Context) context.Context { return attachReviewProgressCapture(ctx, captures[0]) }
	}
	var checkpoints heldFramingSettlement
	clientLifetimeMS := 60000
	if os.Getenv("CHORUS_OFFLINE_HELD_CHECKPOINT") == "1" {
		if os.Getenv("CHORUS_SC006_OUTER_TRACE") != "1" || wrap != nil || malformRole != "" {
			t.Fatal("causal held-capacity witness requires the audited valid fixture")
		}
		t.Log("held fixture: audited causal checkpoints")
		checkpoints = make(heldFramingSettlement, 1)
		wrap = func(ctx context.Context) context.Context { return WithAttachedProgress(ctx, progress.New(checkpoints)) }
		clientLifetimeMS = 240000
	} else {
		t.Log("held fixture: original publication deadline")
	}
	journey := beginHeldFramingWithLifetime(t, count, limit, malformRole, wrap, clientLifetimeMS)
	var causalDeadline time.Time
	if checkpoints != nil {
		causalDeadline = time.Now().Add(3 * time.Minute)
	}
	settled := 0
	settle := func(i int) {
		t.Helper()
		task := journey.tasks[i]
		releaseHeld(t, journey, task)
		if checkpoints == nil {
			waitHeldAttempt(t, journey, task)
			return
		}
		settled++
		role := strings.ReplaceAll(expectedReviewTestLabel(journey.roles[i]), "_", "＿")
		want := fmt.Sprintf("%d/%d settled · %s — ballot accepted\n", settled, count, role)
		timer := time.NewTimer(time.Until(causalDeadline))
		defer timer.Stop()
		select {
		case got := <-checkpoints:
			if got != want {
				t.Fatalf("unexpected admitted ballot checkpoint for %s: got %q, want %q", task, got, want)
			}
		case <-timer.C:
			t.Fatalf("missing audited ballot checkpoint for %s", task)
		}
		state := readRunState(t, journey.run)
		step := stepByRef(&state, "framing_ballots")
		if step == nil {
			t.Fatalf("checkpoint for %s preceded ballot admission", task)
		}
		if _, ok := attemptsByTask(mustReader(t, journey.run), *step)[task]; !ok {
			t.Fatalf("checkpoint for %s has no admitted attempt", task)
		}
	}
	batchSize := limit
	if batchSize == 0 || batchSize > count {
		batchSize = count
	}
	for start := 0; start < count; start += batchSize {
		end := min(start+batchSize, count)
		startDeadline := time.Now().Add(15 * time.Second)
		if checkpoints != nil {
			startDeadline = causalDeadline
		}
		starts := waitHeldStartsBefore(t, journey, end, startDeadline)
		if len(starts) != end {
			t.Fatalf("later batch launched early: %d starts want %d", len(starts), end)
		}
		leader := journey.tasks[start]
		leaderPID := 0
		for _, event := range starts[start:end] {
			if err := syscall.Kill(event.pid, 0); err != nil {
				t.Fatalf("client %s was not active while held: %v", event.task, err)
			}
			if event.task == leader {
				leaderPID = event.pid
			}
		}
		// Close followers in reverse order, retaining the first member as a held
		// peer. Require publication before another release and prohibit refill.
		for i := end - 1; i > start; i-- {
			settle(i)
			if checkpoints != nil {
				_, markerErr := os.Stat(filepath.Join(journey.dir, "release-"+leader))
				if !errors.Is(markerErr, os.ErrNotExist) || leaderPID == 0 || syscall.Kill(leaderPID, 0) != nil {
					t.Fatalf("audited follower checkpoint did not retain live unreleased peer %s", leader)
				}
				for _, event := range heldEvents(t, journey.dir) {
					if event.task == leader && event.kind == "finish" {
						t.Fatalf("held peer %s had already finished at the follower checkpoint", leader)
					}
				}
			}
			if len(heldStarts(t, journey.dir)) != end {
				t.Fatal("later batch refilled a released slot")
			}
		}
		if end < count && end-start > 1 {
			time.Sleep(30 * time.Millisecond)
			if len(heldStarts(t, journey.dir)) != end {
				t.Fatal("next batch escaped the quiescence barrier")
			}
		}
		settle(start)
		if len(captures) != 0 && batchSize == 1 {
			awaitReviewProgress(t, captures[0], fmt.Sprintf("%d/%d settled · %s — ballot accepted\n", start+1, count, expectedReviewTestLabel(journey.roles[start])))
		}
	}
	returnDeadline := time.Now().Add(10 * time.Second)
	if checkpoints != nil {
		returnDeadline = causalDeadline
	}
	outcome := finishHeldBefore(t, journey, returnDeadline)
	if outcome.err != nil || outcome.result.Status == nil || *outcome.result.Status != "awaiting_input" {
		t.Fatalf("held outcome=%#v err=%v", outcome.result, outcome.err)
	}
	active, maxActive := 0, 0
	events := heldEvents(t, journey.dir)
	for _, event := range events {
		switch event.kind {
		case "start":
			active++
			maxActive = max(maxActive, active)
		case "finish":
			active--
		}
		if active < 0 {
			t.Fatal("invalid fixture activity trace")
		}
	}
	if active != 0 || maxActive != batchSize || len(events) != 2*count {
		t.Fatalf("active=%d peak=%d events=%d want peak %d", active, maxActive, len(events), batchSize)
	}
	for _, event := range heldStarts(t, journey.dir) {
		if err := syscall.Kill(event.pid, 0); err == nil {
			t.Fatalf("client %d remains active after controller return", event.pid)
		}
	}
	state := readRunState(t, journey.run)
	reader := mustReader(t, journey.run)
	step := stepByRef(&state, "framing_ballots")
	observed := []string{}
	for _, ref := range step.Attempts {
		if ref.ArtifactType == "chorus-review.inference-attempt.v2" {
			attempt, err := readJSON[inferenceAttemptWire](reader, ref.Content)
			if err != nil {
				t.Fatal(err)
			}
			if strings.HasPrefix(attempt.TaskRef, "framing-ballot-") {
				observed = append(observed, attempt.TaskRef)
			}
		}
	}
	if len(observed) != count {
		t.Fatalf("persisted calls=%v", observed)
	}
	for i, task := range observed {
		if task != journey.tasks[i] {
			t.Fatalf("completion order changed attempt association: %v", observed)
		}
	}
	if state.PendingInteraction == nil {
		t.Fatal("closed current Ballot wave lacks its domain boundary")
	}
	if malformRole != "" {
		brief, err := readJSON[assignmentRecoveryBriefV1](reader, state.PendingInteraction.Brief)
		if err != nil || brief.Label.Type != "assignment_recovery" || len(brief.Facts.Unresolved) != 1 {
			t.Fatal("ordinary failure lost its native recovery", err)
		}
	} else {
		brief, err := readJSON[semanticQuestionBriefV1](reader, state.PendingInteraction.Brief)
		if err != nil || brief.Family != "framing_questions" || brief.Facts.QuestionnaireRef.BlobRef == "" {
			t.Fatal("closed Ballots lost their actual Questions successor", err)
		}
	}
}

func TestDownstreamFatalControllerDrainsAndKeepsWritableResults(t *testing.T) {
	prior := parallelControllerFault
	parallelControllerFault = func(call ParallelPlannedCallV1) error {
		if call.TaskRef == "framing-ballot-000007" {
			return errors.New("injected controller failure")
		}
		return nil
	}
	t.Cleanup(func() { parallelControllerFault = prior })
	journey := beginHeldFraming(t, 6, 3, "")
	starts := waitHeldStarts(t, journey, 3)
	releaseHeld(t, journey, journey.tasks[0])
	outcome := finishHeld(t, journey)
	if outcome.err == nil || !strings.Contains(outcome.err.Error(), "injected controller failure") {
		t.Fatalf("fatal outcome=%v", outcome.err)
	}
	if len(heldStarts(t, journey.dir)) != 3 {
		t.Fatal("fatal controller failure started a later batch")
	}
	state := readRunState(t, journey.run)
	reader := mustReader(t, journey.run)
	attempts := attemptsByTask(reader, *stepByRef(&state, "framing_ballots"))
	for _, event := range starts {
		if err := syscall.Kill(event.pid, 0); err == nil {
			t.Fatalf("client %d remains active after fatal return", event.pid)
		}
		attempt, ok := attempts[event.task]
		if !ok || attempt.ProcessObservationRef == nil {
			t.Fatalf("writable closed result %s was lost", event.task)
		}
		process, err := readJSON[inferenceProcessRecordV2](reader, *attempt.ProcessObservationRef)
		if err != nil || process.Process == nil || !process.Process.Started || !process.Evidence.Cleanup.DirectoryAbsent || !process.Evidence.Cleanup.RemovalSucceeded {
			t.Fatalf("client cleanup evidence=%#v err=%v", process, err)
		}
	}
	for _, entry := range state.AssignmentExecution.Assignments {
		if entry.Status == "running" {
			t.Fatal("writable fatal path retained an unrecorded started call")
		}
	}
}

func TestDownstreamFatalPublicationDrainsAndRefusesHiddenReplay(t *testing.T) {
	for _, evidence := range []string{"bound-result", "missing-result", "uncooperative-bound-result"} {
		t.Run(evidence, func(t *testing.T) {
			prior := parallelPublicationFault
			parallelPublicationFault = func(task string) error {
				if task == "framing-ballot-000007" {
					return errors.New("injected publication failure")
				}
				return nil
			}
			t.Cleanup(func() { parallelPublicationFault = prior })
			journey := beginHeldFraming(t, 6, 3, "", evidence != "uncooperative-bound-result")
			starts := waitHeldStarts(t, journey, 3)
			stateBefore, err := testProjectedStateBytes(journey.run)
			if err != nil {
				t.Fatal(err)
			}
			logBefore, err := os.ReadFile(filepath.Join(journey.run, store.RunLogV2Name))
			if err != nil {
				t.Fatal(err)
			}
			releaseHeld(t, journey, journey.tasks[0])
			outcome := finishHeld(t, journey)
			if outcome.err == nil || !strings.Contains(outcome.err.Error(), "injected publication failure") {
				t.Fatalf("fatal outcome=%v", outcome.err)
			}
			if len(heldStarts(t, journey.dir)) != 3 {
				t.Fatal("publication failure started a later batch")
			}
			for _, event := range starts {
				if err := syscall.Kill(event.pid, 0); err == nil {
					t.Fatalf("client %d remains active after storage-fatal return", event.pid)
				}
			}
			stateAfter, err := testProjectedStateBytes(journey.run)
			if err != nil {
				t.Fatal(err)
			}
			logAfter, err := os.ReadFile(filepath.Join(journey.run, store.RunLogV2Name))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(stateBefore, stateAfter) || !bytes.Equal(logBefore, logAfter) {
				t.Fatal("fatal publication replaced last safely committed state/log")
			}
			state := readRunState(t, journey.run)
			uncertain := 0
			for _, row := range state.AssignmentExecution.Assignments {
				if row.Status == "running" && len(row.AttemptRefs) == 0 {
					uncertain++
				}
			}
			if uncertain != 3 {
				t.Fatalf("uncertain in-flight assignments=%d want3", uncertain)
			}
			reader := mustReader(t, journey.run)
			admitted, err := ReadReducedRunLogV2(reader, journey.run)
			if err != nil || admitted.FirstUnreadable != nil {
				t.Fatal("actual fault log", err)
			}
			original := map[string]bool{}
			for _, entry := range admitted.Entries {
				if entry.Kind != "attempt_started" || entry.StepRef == nil || *entry.StepRef != "framing_ballots" {
					continue
				}
				binding, ok := attemptResultBindingAtStart(entry)
				path, applicable := attemptResultCheckpointPath(reader, binding)
				if !ok || !applicable {
					t.Fatal("actual start lacks result binding")
				}
				if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
					t.Fatalf("naturally bound result missing before fault: attempt=%s err=%v", binding.Attempt, err)
				}
				if evidence == "missing-result" && len(original) == 0 {
					if err := os.Remove(path); err != nil {
						t.Fatal(err)
					}
					if _, err := os.Lstat(path); !os.IsNotExist(err) {
						t.Fatal("required missing result was not actually absent", err)
					}
				}
				original[binding.Attempt] = true
			}
			if len(original) != 3 {
				t.Fatal("fault did not retain all three actual start obligations")
			}
			before := waveManagedSnapshot(t, journey.run)
			if evidence != "missing-result" {
				if err := os.WriteFile(filepath.Join(journey.dir, "release-all"), nil, 0600); err != nil {
					t.Fatal(err)
				}
			}
			_, continueErr := (Service{}).Continue(context.Background(), journey.run)
			reopened, err := ReadReducedRunLogV2(reader, journey.run)
			if err != nil || reopened.FirstUnreadable != nil {
				t.Fatal("fault reopen", err)
			}
			if evidence == "missing-result" {
				if !errors.Is(continueErr, errCleanupCapacityUnestablished) {
					t.Fatalf("missing physical result admitted Wave work: %v", continueErr)
				}
				// Public physical refusal precedes even logical interruption repair.
				if len(reopened.Entries) != len(admitted.Entries) || !reflect.DeepEqual(before, waveManagedSnapshot(t, journey.run)) || len(heldStarts(t, journey.dir)) != 3 {
					t.Fatal("unknown occupancy changed evidence or started another client")
				}
				return
			}
			if continueErr != nil {
				t.Fatal("exact native results did not permit original governed drain", continueErr)
			}
			counts := map[string]int{}
			for _, event := range heldStarts(t, journey.dir) {
				counts[event.task]++
				if err := syscall.Kill(event.pid, 0); err == nil {
					t.Fatal("drain returned with a live client")
				}
			}
			if len(counts) != 6 {
				t.Fatalf("original governed drain calls=%v", counts)
			}
			for _, task := range journey.tasks {
				if counts[task] != 1 {
					t.Fatalf("original task replayed/missed: %s count=%d", task, counts[task])
				}
			}
			final := stateFromReducedRunLogV2(reopened.State)
			if final.PendingInteraction == nil {
				t.Fatal("governed drain lost complete recovery boundary")
			}
			brief, err := readJSON[assignmentRecoveryBriefV1](reader, final.PendingInteraction.Brief)
			if err != nil || len(brief.Facts.Unresolved) != 3 {
				t.Fatal("governed drain lost uncertain originals", err)
			}
			waves, settlements := 0, 0
			for _, row := range final.AssignmentExecution.Waves {
				if reopened.State.Waves[row.WaveRef].Step == "framing_ballots" {
					waves++
				}
			}
			for _, entry := range reopened.Entries {
				if entry.Kind == "wave_settled" && entry.StepRef != nil && *entry.StepRef == "framing_ballots" {
					settlements++
				}
			}
			if waves != 1 || settlements != 1 {
				t.Fatalf("publication-fault drain replaced/resettled original wave: waves=%d settled=%d", waves, settlements)
			}
		})
	}
}

func TestDownstreamRecoveryContinuationKeepsOriginalBatchesAndCapturedLimit(t *testing.T) {
	for _, reversed := range []bool{false, true} {
		t.Run(fmt.Sprintf("reversed-%v", reversed), func(t *testing.T) { assertRecoveryContinuation(t, reversed) })
	}
}

func assertRecoveryContinuation(t *testing.T, reversed bool, observed ...*reviewProgressCapture) {
	journey := beginHeldFraming(t, 6, 3, "all", true)
	waitHeldStarts(t, journey, 3)
	if err := os.WriteFile(filepath.Join(journey.dir, "release-all"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	initial := finishHeld(t, journey)
	if initial.err != nil {
		t.Fatal(initial.err)
	}
	if err := os.Remove(filepath.Join(journey.dir, "release-all")); err != nil {
		t.Fatal(err)
	}
	state := readRunState(t, journey.run)
	reader := mustReader(t, journey.run)
	brief, err := readJSON[assignmentRecoveryBriefV1](reader, state.PendingInteraction.Brief)
	if err != nil || len(brief.Facts.Unresolved) != 6 {
		t.Fatalf("initial recovery=%#v err=%v", brief.Facts, err)
	}
	tasks := []string{}
	actions := []any{}
	for _, fact := range brief.Facts.Unresolved {
		if _, err := readJSON[AssignmentV1](reader, fact.AssignmentRef); err != nil {
			t.Fatal(err)
		}
		tasks = append(tasks, fmt.Sprintf("framing-ballot-%06d", state.AssignmentExecution.NextAssignmentNumber+len(tasks)))
		actions = append(actions, map[string]any{"assignment_ref": fact.AssignmentRef, "action": "retry_same_target"})
	}
	// Recovery uses advertised order, even when the complete answer's entries
	// arrive in another order; individual operator choices remain unchanged.
	if reversed {
		for i, j := 0, len(actions)-1; i < j; i, j = i+1, j-1 {
			actions[i], actions[j] = actions[j], actions[i]
		}
	}
	answer, err := json.Marshal(map[string]any{"cue_schema": "chorus-review.cue-response.v2", "interaction_ref": state.PendingInteraction.InteractionRef, "response": map[string]any{"response_schema": "chorus-review.assignment-recovery-response.v1", "action": "resolve_assignments", "assignment_actions": actions}})
	if err != nil {
		t.Fatal(err)
	}
	answerPath := filepath.Join(t.TempDir(), "current-recovery.json")
	if err := os.WriteFile(answerPath, answer, 0600); err != nil {
		t.Fatal(err)
	}
	startHeldCommand(journey, func(ctx context.Context) (SingResult, error) {
		if len(observed) != 0 {
			ctx = attachReviewProgressCapture(ctx, observed[0])
		}
		return (Service{}).Cue(ctx, CueInput{RunPath: journey.run, AnswerPath: answerPath})
	})
	starts := waitHeldStarts(t, journey, 9)
	if len(observed) != 0 {
		awaitReviewProgress(t, observed[0], "Framing · Raw ballots · Retry authorized · 6 calls planned\n")
	}
	wanted := map[string]bool{tasks[0]: true, tasks[1]: true, tasks[2]: true}
	for _, event := range starts[6:] {
		if !wanted[event.task] {
			t.Fatalf("recovery lost advertised batch membership: %s", event.task)
		}
	}
	journey.cancel()
	interrupted := finishHeld(t, journey)
	if interrupted.err != nil || !interrupted.result.Interrupted {
		t.Fatalf("recovery cancellation=%#v err=%v", interrupted.result, interrupted.err)
	}
	captured := readRunState(t, journey.run)
	plansBefore := 0
	for _, input := range stepByRef(&captured, "framing_ballots").Inputs {
		if input.ArtifactType == ParallelCallPlanArtifactV1 {
			plansBefore++
		}
	}
	assignmentsBefore := len(captured.AssignmentExecution.Assignments)
	for _, task := range tasks[3:] {
		releaseHeld(t, journey, task)
	}
	startHeldCommand(journey, func(ctx context.Context) (SingResult, error) { return (Service{}).Continue(ctx, journey.run) })
	waitHeldStarts(t, journey, 12)
	resumed := finishHeld(t, journey)
	if resumed.err != nil || resumed.result.Status == nil || *resumed.result.Status != "awaiting_input" {
		t.Fatalf("resumed recovery=%#v err=%v", resumed.result, resumed.err)
	}
	final := readRunState(t, journey.run)
	plansAfter := 0
	for _, input := range stepByRef(&final, "framing_ballots").Inputs {
		if input.ArtifactType == ParallelCallPlanArtifactV1 {
			plansAfter++
		}
	}
	if plansAfter != plansBefore || len(final.AssignmentExecution.Assignments) != assignmentsBefore {
		t.Fatal("recovery continuation created replacement plans or assignments")
	}
	counts := map[string]int{}
	for _, event := range heldStarts(t, journey.dir) {
		counts[event.task]++
	}
	for _, task := range tasks {
		if counts[task] != 1 {
			t.Fatalf("recovery task %s launched %d times", task, counts[task])
		}
	}
	pending, err := readJSON[assignmentRecoveryBriefV1](reader, final.PendingInteraction.Brief)
	if err != nil || len(pending.Facts.Unresolved) != 3 {
		t.Fatalf("interrupted attempts lost their recovery barrier: %#v %v", pending.Facts, err)
	}
}

func startHeldCommand(journey *heldFramingJourney, invoke func(context.Context) (SingResult, error)) {
	ctx, cancel := context.WithCancel(context.Background())
	journey.cancel, journey.done, journey.consumed = cancel, make(chan heldFramingOutcome, 1), false
	go func() { result, err := invoke(ctx); journey.done <- heldFramingOutcome{result, err} }()
}

func TestReviewHeldParallelFamilies(t *testing.T) {
	for _, limit := range []int{0, 3, 4} {
		t.Run(fmt.Sprintf("at-%d", limit), func(t *testing.T) { assertHeldReviewFamily(t, limit) })
	}
}

func TestReviewPublicationFailureDrainsAndRefusesReplay(t *testing.T) {
	t.Run("publication-failure", func(t *testing.T) {
		role := "systems_architect"
		prior := reviewAttemptPublicationFault
		reviewAttemptPublicationFault = func(attempt reviewAttemptWire) error {
			if attempt.Role == role && strings.HasPrefix(attempt.TargetRef, "held-") {
				return errors.New("injected Review publication failure")
			}
			return nil
		}
		t.Cleanup(func() { reviewAttemptPublicationFault = prior })
		journey := beginHeldReview(t, 3)
		starts := waitReviewHeldStarts(t, journey, 3)
		beforeDrain := captureStoredReplayBoundary(t, journey.run, "Review publication-failure drain", "before-failed-publication")
		if _, err := os.Lstat(filepath.Join(journey.run, "state.yaml")); !os.IsNotExist(err) {
			t.Fatalf("obsolete state cache exists: %v", err)
		}
		releaseReviewHeld(t, journey, role)
		outcome := finishHeld(t, journey)
		if outcome.err == nil || !strings.Contains(outcome.err.Error(), "injected Review publication failure") || strings.Contains(outcome.err.Error(), "state.yaml") {
			t.Fatalf("publication outcome used stored state: %v", outcome.err)
		}
		if _, err := os.Stat(filepath.Join(journey.run, "state.yaml")); !os.IsNotExist(err) {
			t.Fatalf("failure drain used the removed state cache: %v", err)
		}
		storage, _, err := store.OpenReader(journey.run)
		if err != nil {
			t.Fatal(err)
		}
		afterDrain, err := ReadReducedRunLogV2(storage, journey.run)
		if err != nil || afterDrain.FirstUnreadable != nil || len(afterDrain.Entries) < len(beforeDrain.Entries) {
			t.Fatalf("failure drain damaged log prefix: %v %+v", err, afterDrain.FirstUnreadable)
		}
		for _, event := range starts {
			if err := syscall.Kill(event.pid, 0); err == nil {
				t.Fatal("storage-fatal Review returned with active client")
			}
		}
		if len(reviewHeldStarts(t, journey)) != 3 {
			t.Fatal("storage-fatal Review launched a later batch")
		}
		beforeRecovery := readRunState(t, journey.run)
		for _, role := range journey.roles {
			dir := filepath.Join(journey.dir, role)
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			releaseReviewHeld(t, journey, role)
		}
		if _, err := (Service{}).Continue(context.Background(), journey.run); err != nil {
			t.Fatalf("physically closed publication-failure Review did not enter shared recovery: %v", err)
		}
		afterRecovery := readRunState(t, journey.run)
		if afterRecovery.PendingInteraction == nil {
			t.Fatal("closed publication-failure Review omitted its recovery interaction")
		}
		brief, err := readJSON[assignmentRecoveryBriefV1](mustReader(t, journey.run), afterRecovery.PendingInteraction.Brief)
		if err != nil || len(brief.Facts.Unresolved) == 0 {
			t.Fatalf("closed publication-failure Review lost exact unresolved assignments: %#v %v", brief.Facts, err)
		}
		for _, original := range beforeRecovery.AssignmentExecution.Assignments {
			if original.Status != "selected" {
				continue
			}
			found := false
			for _, current := range afterRecovery.AssignmentExecution.Assignments {
				if current.AssignmentRef == original.AssignmentRef {
					oldBytes, _ := json.Marshal(original)
					newBytes, _ := json.Marshal(current)
					found = bytes.Equal(oldBytes, newBytes)
				}
			}
			if !found {
				t.Fatal("publication-failure recovery replaced a prior selected peer")
			}
		}
		counts := map[string]int{}
		for _, event := range reviewHeldStarts(t, journey) {
			counts[event.role]++
		}
		for _, role := range journey.roles {
			if counts[role] != 1 {
				t.Fatalf("closed publication-failure recovery replayed or omitted original role %s: %v", role, counts)
			}
		}
	})
}

func TestReviewOffsetCancellationResumesOriginalSelectionHoles(t *testing.T) {
	root := t.TempDir()
	helper := buildFixture(t)
	dir := filepath.Join(root, "offset-held")
	guard := fixtureTargetV3(t, "offset-held", "offset-client", helper, []string{"CHORUS_FIXTURE_PARALLEL_DIR=" + dir, "CHORUS_FIXTURE_COOPERATIVE_HOLD=1"}, 60000)
	guard.Dispatch.SamePrefixFollowerOffsetMS = 500
	selection := contrastoSelection(t, root, helper, nil, "")
	selection.Profile.ReviewChorus.MaxParallelCalls = 3
	selection.CapturedTargets = []catalog.ResolvedTarget{guard}
	selection.Profile.FramingChorus, selection.Profile.OptionsChorus, selection.Deliberation = nil, nil, nil
	for i := range selection.Roles {
		selection.Roles[i].Targets = []catalog.ResolvedTarget{guard}
		selection.Roles[i].Role.OrderedTargetAliases = []string{guard.TargetRef}
	}
	input := newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection).Input
	journey := &heldFramingJourney{dir: dir}
	sink := newReviewProgressCapture()
	startHeldCommand(journey, func(ctx context.Context) (SingResult, error) {
		return (Service{}).Sing(attachReviewProgressCapture(ctx, sink), input)
	})
	t.Cleanup(func() {
		journey.cancel()
		if !journey.consumed {
			select {
			case <-journey.done:
			case <-time.After(15 * time.Second):
				t.Error("offset fixture failed to drain")
			}
		}
	})
	waitHeldStarts(t, journey, 1)
	journey.cancel()
	first := finishHeld(t, journey)
	if first.err != nil {
		t.Fatal(first.err)
	}
	journey.run = *first.result.Run
	if len(heldStarts(t, dir)) != 1 {
		t.Fatal("offset cancellation launched a waiting follower")
	}
	before := readRunState(t, journey.run)
	var settlements []string
	frames := sink.snapshot()
	for _, line := range frames {
		if strings.Contains(line, " settled · ") {
			settlements = append(settlements, line)
		}
	}
	var want []string
	for _, item := range reviewStep(&before).Attempts {
		if item.ArtifactType != ReviewAttemptArtifactV3 {
			continue
		}
		attempt, err := readJSON[reviewAttemptWire](mustReader(t, journey.run), item.Content)
		if err != nil || attempt.Role != selection.Roles[0].Role.RoleID || attempt.ParseStatus == "parsed" || len(want) != 0 {
			t.Fatalf("unexpected captured result after cancellation: role=%q err=%v", attempt.Role, err)
		}
		want = []string{"1/6 settled · Systems Architect — no response admitted\n"}
	}
	wantOpening := []string{"Implementation Readiness · Contrasto\n", "\n", "Review · 6 calls planned\n"}
	if len(frames) < len(wantOpening) || !slices.Equal(frames[:len(wantOpening)], wantOpening) || !slices.Equal(settlements, want) {
		t.Fatalf("cancelled wave must show the fresh heading, authorized plan, and only admitted settlements: got %q, want opening %q and settlements %q", frames, wantOpening, want)
	}
	interruptedPair := captureStoredReplayBoundary(t, journey.run, "Service.Continue", "review-interrupted/before-continuation")
	inputs, _ := json.Marshal(reviewStep(&before).Inputs)
	if err := os.WriteFile(filepath.Join(dir, "release-all"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	startHeldCommand(journey, func(ctx context.Context) (SingResult, error) { return (Service{}).Continue(ctx, journey.run) })
	outcome := finishHeld(t, journey)
	if outcome.err != nil {
		actual, readErr := ReadReducedRunLogV2(mustReader(t, journey.run), journey.run)
		if readErr != nil {
			t.Fatal(readErr)
		}
		for _, entry := range actual.Entries {
			if binding, ok := attemptResultBindingAtStart(entry); ok {
				_, notEntered, valid := readAttemptCompletionResult(mustReader(t, journey.run), binding)
				t.Logf("OFFSET_ACTUAL_START id=%s assignment=%s wave=%s sequence=%d source_result_valid=%t invocation_not_entered=%t outcome=%s", binding.Attempt, binding.Assignment.BlobRef, binding.Wave.BlobRef, binding.Sequence, valid, notEntered, actual.State.Attempts[binding.Attempt].Outcome)
			}
		}
		for _, row := range actual.State.AssignmentExecution.Assignments {
			t.Logf("OFFSET_ACTUAL_ROW id=%s status=%s attempt_refs=%d", row.AssignmentRef, row.Status, len(row.AttemptRefs))
		}
		t.Fatal(outcome.err)
	}
	if len(heldStarts(t, dir)) != 6 {
		t.Fatal("offset continuation lost or replayed an original member")
	}
	resumedPair := captureStoredReplayBoundary(t, journey.run, "Service.Continue", "review-interrupted/after-continuation")
	if len(resumedPair.Entries) <= len(interruptedPair.Entries) || len(interruptedPair.State.Steps) == 0 || len(resumedPair.State.Steps) == 0 {
		t.Fatalf("Review interruption fixture has no distinct admitted continuation: %d → %d", len(interruptedPair.Entries), len(resumedPair.Entries))
	}
	final := readRunState(t, journey.run)
	after, _ := json.Marshal(reviewStep(&final).Inputs)
	if !bytes.Equal(inputs, after) {
		t.Fatal("offset continuation replaced captured scheduling")
	}
	reader := mustReader(t, journey.run)
	admitted, err := ReadReducedRunLogV2(reader, journey.run)
	if err != nil || admitted.FirstUnreadable != nil {
		t.Fatalf("resumed Review v2 log damaged: %v %+v", err, admitted.FirstUnreadable)
	}
	retried, interrupted := 0, 0
	for id, attempt := range admitted.State.Attempts {
		if strings.Contains(id, ":dispatch-000002") {
			retried++
		}
		if attempt.Outcome == "interrupted" {
			interrupted++
		}
	}
	if retried == 0 || interrupted == 0 {
		t.Fatalf("a nonlaunched original dispatch was not preserved alongside its fresh retry: retried=%d interrupted=%d", retried, interrupted)
	}
	for _, input := range reviewStep(&final).Inputs {
		if input.ArtifactType != ParallelCallPlanArtifactV1 {
			continue
		}
		data, _ := reader.ReadBlob(input.Content)
		plan, err := DecodeParallelCallPlan(data)
		if err != nil {
			t.Fatal(err)
		}
		for _, batch := range plan.Batches {
			if batch.Calls[0].FollowerOffsetMS != 0 || batch.Calls[1].FollowerOffsetMS != 500 || batch.Calls[1].LeaderTaskRef != batch.Calls[0].TaskRef {
				t.Fatalf("batch-local prefix policy=%#v", batch)
			}
		}
	}
}

func TestReviewHeldContinuationKeepsOriginalMembership(t *testing.T) {
	t.Run("cooperative", func(t *testing.T) {
		journey := beginHeldReview(t, 3, true)
		waitReviewHeldStarts(t, journey, 3)
		journey.cancel()
		interrupted := finishHeld(t, journey)
		if interrupted.err != nil || !interrupted.result.Interrupted {
			t.Fatalf("Review cancellation=%#v err=%v", interrupted.result, interrupted.err)
		}
		captured := readRunState(t, journey.run)
		inputsBefore, _ := json.Marshal(reviewStep(&captured).Inputs)
		startHeldCommand(journey, func(ctx context.Context) (SingResult, error) { return (Service{}).Continue(ctx, journey.run) })
		waitReviewHeldStarts(t, journey, 6)
		for _, role := range journey.roles[3:] {
			releaseReviewHeld(t, journey, role)
		}
		resumed := finishHeld(t, journey)
		if resumed.err != nil {
			t.Fatal(resumed.err)
		}
		final := readRunState(t, journey.run)
		inputsAfter, _ := json.Marshal(reviewStep(&final).Inputs)
		if !bytes.Equal(inputsBefore, inputsAfter) || len(final.AssignmentExecution.Assignments) != len(captured.AssignmentExecution.Assignments) || len(final.AssignmentExecution.Waves) != len(captured.AssignmentExecution.Waves) {
			t.Fatal("Review continuation replaced captured requests/plans/assignments")
		}
		for _, role := range journey.roles {
			events := heldStarts(t, filepath.Join(journey.dir, role))
			if len(events) != 1 {
				t.Fatalf("Review role %s invoked %d times", role, len(events))
			}
			if err := syscall.Kill(events[0].pid, 0); err == nil {
				t.Fatal("Review continuation returned with active client")
			}
		}
		admitted, err := ReadReducedRunLogV2(mustReader(t, journey.run), journey.run)
		if err != nil || final.PendingInteraction == nil || admitted.State.Interactions[final.PendingInteraction.InteractionRef].Recovery == nil || final.ReviewControl.CompletedReviewRef != nil {
			t.Fatalf("uncovered Review roles did not reach computed recovery: %v %+v", err, final.PendingInteraction)
		}
		if len(admitted.State.Interactions[final.PendingInteraction.InteractionRef].Recovery.Failures) != 3 {
			t.Fatal("failed Review peers were omitted from recovery")
		}
	})
}

func beginHeldReview(t *testing.T, limit int, cooperative ...bool) *heldFramingJourney {
	return beginHeldReviewFallback(t, limit, false, cooperative...)
}

// beginHeldReviewFallback starts a policy-dispatched held Review wave. The
// approval era's operator-directed control variant has no fresh-run
// presentation on the satisfied compositions this host builds: the retained
// decision surface's reachability belongs to the S3 recovery slice.
func beginHeldReviewFallback(t *testing.T, limit int, fallback bool, cooperative ...bool) *heldFramingJourney {
	t.Helper()
	return beginHeldReviewFixture(t, limit, fallback, nil, nil, cooperative...)
}

func beginHeldReviewFixture(t *testing.T, limit int, fallback bool, prepare func(*catalog.Prepared), wrap func(context.Context) context.Context, cooperative ...bool) *heldFramingJourney {
	t.Helper()
	return beginHeldReviewOnPort(t, limit, fallback, prepare, func(ctx context.Context, input SingInput) (SingResult, error) {
		if wrap != nil {
			ctx = wrap(ctx)
		}
		return (Service{}).Sing(ctx, input)
	}, cooperative...)
}

func beginHeldReviewOnPort(t *testing.T, limit int, fallback bool, prepare func(*catalog.Prepared), invoke func(context.Context, SingInput) (SingResult, error), cooperative ...bool) *heldFramingJourney {
	t.Helper()
	root := os.Getenv("CHORUS_SC006_TRACE_ROOT")
	if root == "" {
		root = t.TempDir()
	} else if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	helper := buildFixture(t)
	selection := contrastoSelection(t, root, helper, nil, "")
	// This journey owns Review and stops at its candidate gate. It does not
	// translate the predecessor fixture's downstream execution policy.
	selection.Profile.FramingChorus = nil
	selection.Profile.OptionsChorus = nil
	selection.Profile.OptionMode = ""
	selection.Deliberation = nil
	selection.Profile.ReviewChorus.MaxParallelCalls = limit
	if len(selection.CapturedTargets) == 0 {
		seen := map[string]bool{}
		for _, role := range selection.Roles {
			for _, target := range role.Targets {
				if !seen[target.TargetRef] {
					selection.CapturedTargets = append(selection.CapturedTargets, target)
					seen[target.TargetRef] = true
				}
			}
		}
	}
	if prepare != nil {
		prepare(&selection)
	}
	dir := filepath.Join(root, "review-held")
	for i, role := range selection.Roles {
		environment := []string{"CHORUS_FIXTURE_PARALLEL_DIR=" + filepath.Join(dir, role.Role.RoleID)}
		if len(cooperative) == 1 && cooperative[0] {
			environment = append(environment, "CHORUS_FIXTURE_COOPERATIVE_HOLD=1")
		}
		target := fixtureTargetV3(t, "held-"+role.Role.RoleID, "held-client-"+role.Role.RoleID, helper, environment, 60000)
		selection.CapturedTargets = append(selection.CapturedTargets, target)
		selection.Roles[i].Targets = []catalog.ResolvedTarget{target}
		selection.Roles[i].Role.OrderedTargetAliases = []string{target.TargetRef}
		if fallback && i == 0 {
			broken := fixtureTargetV3(t, "held-primary-unavailable", "held-primary-client", filepath.Join(t.TempDir(), "missing-client"), nil, 15000)
			selection.CapturedTargets = append(selection.CapturedTargets, broken)
			selection.Roles[i].Targets = []catalog.ResolvedTarget{broken, target}
			selection.Roles[i].Role.OrderedTargetAliases = []string{broken.TargetRef, target.TargetRef}
			selection.Profile.ReviewChorus.AutomaticFallbackTolerance = 1
		}
		selection.Profile.ReviewChorus.Roles[i] = selection.Roles[i].Role
	}
	fixture := newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection)
	input := fixture.Input
	materializeTraceCaptureOrigins(t, root, &input, fixture.InputPaths)
	journey := &heldFramingJourney{dir: dir, binary: input.ExecutablePath, roles: reviewRoleOrder(selection)}
	startHeldCommand(journey, func(ctx context.Context) (SingResult, error) { return invoke(ctx, input) })
	t.Cleanup(func() {
		journey.cancel()
		if !journey.consumed {
			select {
			case <-journey.done:
				journey.consumed = true
			case <-time.After(15 * time.Second):
				t.Error("held Review failed to drain")
			}
		}
	})
	deadline := time.Now().Add(5 * time.Second)
	for journey.run == "" {
		matches, err := filepath.Glob(filepath.Join(root, "storage", "*", store.RunLogV2Name))
		if err != nil {
			t.Fatal(err)
		}
		if len(matches) == 1 {
			journey.run = filepath.Dir(matches[0])
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("initial held Review did not publish its run log")
		}
		time.Sleep(2 * time.Millisecond)
	}
	return journey
}

func reviewHeldStarts(t *testing.T, journey *heldFramingJourney) []heldFixtureEvent {
	t.Helper()
	events := []heldFixtureEvent{}
	for _, role := range journey.roles {
		events = append(events, heldStarts(t, filepath.Join(journey.dir, role))...)
	}
	return events
}
func waitReviewHeldStarts(t *testing.T, journey *heldFramingJourney, count int) []heldFixtureEvent {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		events := reviewHeldStarts(t, journey)
		if len(events) >= count {
			return events
		}
		if time.Now().After(deadline) {
			t.Fatalf("Review reached %d held starts, want %d", len(events), count)
		}
		time.Sleep(2 * time.Millisecond)
	}
}
func releaseReviewHeld(t *testing.T, journey *heldFramingJourney, role string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(journey.dir, role, "release-review"), nil, 0600); err != nil {
		t.Fatal(err)
	}
}
func waitReviewHeldAttempt(t *testing.T, journey *heldFramingJourney, role string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		state := readRunState(t, journey.run)
		for _, item := range reviewStep(&state).Attempts {
			if item.ArtifactType != ReviewAttemptArtifactV3 {
				continue
			}
			attempt, err := readJSON[reviewAttemptWire](mustReader(t, journey.run), item.Content)
			if err != nil {
				t.Fatal(err)
			}
			if attempt.Role == role && attempt.RecoveryInteractionRef == "" {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("Review attempt for %s was not published with peers held", role)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// assertHeldReviewFamily holds a policy-dispatched Review wave at its
// captured parallel boundary and asserts the completing run's capacity
// behavior on the completion basis. The operator-directed review-control
// re-dispatch cells of the approval era are unreachable on a satisfied
// composition under the completion identity; their retained-surface
// reachability belongs to the S3 recovery slice.
func assertHeldReviewFamily(t *testing.T, limit int) {
	t.Helper()
	journey := beginHeldReview(t, limit)
	size := limit
	if size == 0 {
		size = len(journey.roles)
	}
	for start := 0; start < len(journey.roles); start += size {
		end := min(start+size, len(journey.roles))
		events := waitReviewHeldStarts(t, journey, end)
		time.Sleep(30 * time.Millisecond)
		if count := len(reviewHeldStarts(t, journey)); count != end {
			t.Fatalf("Review crossed fixed boundary: starts=%d want %d", count, end)
		}
		for i, event := range events[start:end] {
			if event.role != journey.roles[start+i] {
				t.Fatalf("Review launched another original batch: %#v", events)
			}
			if err := syscall.Kill(event.pid, 0); err != nil {
				t.Fatalf("held Review client exited: %v", err)
			}
		}
		for i := end - 1; i > start; i-- {
			releaseReviewHeld(t, journey, journey.roles[i])
			waitReviewHeldAttempt(t, journey, journey.roles[i])
			if len(reviewHeldStarts(t, journey)) != end {
				t.Fatal("Review refilled a released slot")
			}
		}
		releaseReviewHeld(t, journey, journey.roles[start])
		waitReviewHeldAttempt(t, journey, journey.roles[start])
	}
	outcome := finishHeld(t, journey)
	if outcome.err != nil || outcome.result.Status == nil || *outcome.result.Status != "terminal" {
		t.Fatalf("Review outcome=%#v err=%v", outcome.result, outcome.err)
	}
	state := readRunState(t, journey.run)
	if state.PendingInteraction != nil || state.Terminal == nil || state.ReviewControl.CompletedReviewRef == nil || state.ReviewControl.ApprovedReviewRecordRef != nil {
		t.Fatalf("held Review lacked its factual completion: pending=%v terminal=%v control=%+v", state.PendingInteraction != nil, state.Terminal != nil, state.ReviewControl)
	}
	for _, event := range reviewHeldStarts(t, journey) {
		if err := syscall.Kill(event.pid, 0); err == nil {
			t.Fatalf("Review client %d remains active", event.pid)
		}
	}
	reader := mustReader(t, journey.run)
	found := false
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
		if plan.Mode == "profile_policy" {
			found = true
			if plan.ConfiguredMaxParallelCalls != limit || len(plan.Batches) != (len(journey.roles)+size-1)/size {
				t.Fatalf("Review plan=%#v", plan)
			}
		}
	}
	if !found {
		t.Fatal("Review dispatch lacks its captured parallel plan")
	}
	observed := []string{}
	for _, input := range reviewStep(&state).Attempts {
		if input.ArtifactType != ReviewAttemptArtifactV3 {
			continue
		}
		attempt, err := readJSON[reviewAttemptWire](reader, input.Content)
		if err != nil {
			t.Fatal(err)
		}
		if attempt.RecoveryInteractionRef == "" {
			observed = append(observed, attempt.Role)
		}
	}
	if strings.Join(observed, ",") != strings.Join(journey.roles, ",") {
		t.Fatalf("Review association order=%v want %v", observed, journey.roles)
	}
	roleOrder := []string{}
	if state.Configuration.Resolution.ArtifactType == ConfigurationResolutionArtifactV8 {
		resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
		if err != nil {
			t.Fatal(err)
		}
		for _, role := range resolution.ResolvedRoles {
			roleOrder = append(roleOrder, role.RoleID)
		}
	} else {
		resolution, err := readJSON[ConfigurationResolutionV6](reader, state.Configuration.Resolution.Content)
		if err != nil {
			t.Fatal(err)
		}
		profile, err := readParallelProfile(reader, state, resolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, role := range profile.ReviewChorus.Roles {
			roleOrder = append(roleOrder, role.RoleID)
		}
	}
	record, err := readJSON[ReviewCompletionRecordV1](reader, *state.ReviewControl.CompletedReviewRef)
	if err != nil {
		t.Fatal(err)
	}
	candidate, err := readJSON[reviewCandidateWire](reader, record.FinalCandidateRef)
	if err != nil {
		t.Fatal(err)
	}
	if len(candidate.RoleBranches) != len(roleOrder) {
		t.Fatal("candidate changed the captured roster size")
	}
	for i, branch := range candidate.RoleBranches {
		if branch.RoleID != roleOrder[i] {
			t.Fatal("completion or action order changed candidate roster meaning")
		}
	}
}

func reviewRoleOrder(selection catalog.Prepared) []string {
	roles := make([]string, 0, len(selection.Profile.ReviewChorus.Roles))
	for _, role := range selection.Profile.ReviewChorus.Roles {
		roles = append(roles, role.RoleID)
	}
	return roles
}

func assertFixtureCompletionOrder(t *testing.T, dir string, expected []string) {
	t.Helper()
	if data, err := os.ReadFile(filepath.Join(dir, "overlap")); err == nil {
		t.Fatalf("overlapping Chorus client invocations:\n%s", data)
	} else if !os.IsNotExist(err) {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "events"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != len(expected) {
		t.Fatalf("event count=%d want=%d\n%s", len(lines), len(expected), data)
	}
	for i := range expected {
		if lines[i] != expected[i] {
			t.Fatalf("event %d=%q want %q\n%s", i, lines[i], expected[i], data)
		}
	}
	if len(expected) == 0 || len(expected)%2 != 0 {
		t.Fatalf("fixture requires complete start/finish pairs; events=%d", len(expected))
	}
}
