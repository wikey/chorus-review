package run

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/progress"
	"github.com/wikey/chorus-review/internal/store"
)

type reviewProgressCapture struct {
	mu     sync.Mutex
	frames []string
	seen   chan string
	gate   func(string)
}

func newReviewProgressCapture() *reviewProgressCapture {
	return &reviewProgressCapture{seen: make(chan string, 64)}
}
func (s *reviewProgressCapture) TryFrame(frame string) bool {
	s.mu.Lock()
	s.frames = append(s.frames, frame)
	s.mu.Unlock()
	s.seen <- frame
	if s.gate != nil {
		s.gate(frame)
	}
	return true
}
func (s *reviewProgressCapture) Close() {}
func (s *reviewProgressCapture) snapshot() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.frames)
}
func attachReviewProgressCapture(ctx context.Context, sink *reviewProgressCapture) context.Context {
	return WithAttachedProgress(ctx, progress.New(sink))
}

func awaitReviewProgress(t *testing.T, sink *reviewProgressCapture, want string) {
	t.Helper()
	timer := time.NewTimer(8 * time.Second)
	defer timer.Stop()
	for {
		select {
		case frame := <-sink.seen:
			if frame == want {
				return
			}
		case <-timer.C:
			t.Fatalf("missing progress %q; frames: %q", want, sink.snapshot())
		}
	}
}

func expectedReviewTestLabel(id string) string {
	names := map[string]string{
		"systems_architect": "Systems Architect", "product_manager": "Product Manager",
		"documentation_writer": "Documentation Writer", "qa_contracts_engineer": "QA Contracts Engineer",
		"runtime_reliability_engineer": "Runtime Reliability Engineer", "radical_pragmatist": "Radical Pragmatist",
	}
	if label, ok := names[id]; ok {
		return label
	}
	return id
}

func assertReviewProgressOrder(t *testing.T, frames, roster, settled []string, commonTarget string) {
	t.Helper()
	if len(frames) < 3 || frames[0] != "Implementation Readiness · Contrasto\n" || frames[1] != "\n" || frames[2] != fmt.Sprintf("Review · %d calls planned\n", len(roster)) {
		t.Fatalf("missing fresh orientation or authorized Review heading: %q", frames)
	}
	k := 3
	for _, role := range roster[:min(len(roster), 12)] {
		target := commonTarget
		if target == "" {
			target = "held-" + strings.ReplaceAll(role, "_", "＿")
		}
		want := "  " + expectedReviewTestLabel(role) + " — " + target + "\n"
		if k >= len(frames) || frames[k] != want {
			t.Fatalf("roster frame %d should name %s: %q", k, role, frames)
		}
		k++
	}
	if len(roster) == 13 {
		if k >= len(frames) || frames[k] != "  +1 roster entry not shown\n" {
			t.Fatalf("missing truthful roster abbreviation: %q", frames)
		}
		k++
	}
	if k >= len(frames) || frames[k] != "\n" {
		t.Fatalf("first Review plan did not keep its settlement separator: %q", frames)
	}
	k++
	if len(frames)-k != len(settled)+2 || frames[len(frames)-2] != "\n" || frames[len(frames)-1] != fmt.Sprintf("Review complete · responses accepted for %d of %d roles\n", len(settled), len(roster)) {
		t.Fatalf("settlement count or durable close: %q want %v", frames, settled)
	}
	for i, role := range settled {
		want := fmt.Sprintf("%d/%d settled · %s — response accepted\n", i+1, len(roster), expectedReviewTestLabel(role))
		if frames[k+i] != want {
			t.Fatalf("settlement %d: got %q want %q", i+1, frames[k+i], want)
		}
	}
}

func TestProgressSettlementOrderAndAdmission(t *testing.T) {
	for _, cell := range []struct {
		name          string
		observe, peer bool
		over          bool
	}{
		{"peer-first", true, true, false}, {"leader-first", true, false, false},
		{"over-bound", true, true, true}, {"over-bound-no-session", false, true, true},
	} {
		t.Run(cell.name, func(t *testing.T) {
			var sink *reviewProgressCapture
			var wrap func(context.Context) context.Context
			gate := make(chan struct{})
			var release sync.Once
			releasePlan := func() { release.Do(func() { close(gate) }) }
			defer releasePlan()
			if cell.observe {
				sink = newReviewProgressCapture()
				sink.gate = func(frame string) {
					if strings.HasPrefix(frame, "Review · ") {
						select {
						case <-gate:
						case <-time.After(10 * time.Second):
						}
					}
				}
				wrap = func(ctx context.Context) context.Context { return attachReviewProgressCapture(ctx, sink) }
			}
			prepare := func(selection *catalog.Prepared) {
				if cell.over {
					for i := len(selection.Roles); i < 13; i++ {
						role := selection.Roles[1]
						role.Role.RoleID = fmt.Sprintf("extra-%02d", i+1)
						selection.Roles = append(selection.Roles, role)
						selection.Profile.ReviewChorus.Roles = append(selection.Profile.ReviewChorus.Roles, role.Role)
					}
				}
			}
			journey := beginHeldReviewFixture(t, 2, false, prepare, wrap)
			if sink != nil {
				awaitReviewProgress(t, sink, fmt.Sprintf("Review · %d calls planned\n", len(journey.roles)))
				if starts := reviewHeldStarts(t, journey); len(starts) != 0 {
					t.Fatalf("client entered before plan offer returned: %v", starts)
				}
				state := readRunState(t, journey.run)
				if len(state.AssignmentExecution.Waves) == 0 {
					t.Fatal("plan was offered without a durable wave")
				}
				releasePlan()
			}
			var settled []string
			for start := 0; start < len(journey.roles); start += 2 {
				end := min(start+2, len(journey.roles))
				starts := waitReviewHeldStarts(t, journey, end)
				if len(starts) != end {
					t.Fatalf("early next-batch entry: got %d starts, want %d", len(starts), end)
				}
				order := slices.Clone(journey.roles[start:end])
				if cell.peer {
					slices.Reverse(order)
				}
				for i, role := range order {
					releaseReviewHeld(t, journey, role)
					settled = append(settled, role)
					if sink != nil {
						awaitReviewProgress(t, sink, fmt.Sprintf("%d/%d settled · %s — response accepted\n", len(settled), len(journey.roles), expectedReviewTestLabel(role)))
					}
					waitReviewHeldAttempt(t, journey, role)
					if i+1 < len(order) && len(reviewHeldStarts(t, journey)) != end {
						t.Fatal("released peer refilled the held batch")
					}
				}
			}
			assertTerminalReviewSemantics(t, journey)
			if sink != nil {
				assertReviewProgressOrder(t, sink.snapshot(), journey.roles, settled, "")
			}
		})
	}
}

// progressCLILines adapts an exec copy goroutine, not the product writer.
// Tests receive only full lines even when a pipe read splits a frame.
// The finite fixture emits fewer lines than the capture channel capacity.
type progressCLILines struct {
	sink *reviewProgressCapture
	tail string
}

func (w *progressCLILines) Write(p []byte) (int, error) {
	w.tail += string(p)
	for {
		line, tail, ok := strings.Cut(w.tail, "\n")
		if !ok {
			return len(p), nil
		}
		w.tail = tail
		w.sink.TryFrame(line + "\n")
	}
}

func TestPackagedLinuxHeldReviewProgress062(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("a packaged Linux anonymous-pipe witness")
	}
	sink := newReviewProgressCapture()
	stderr := &progressCLILines{sink: sink}
	var stdout bytes.Buffer
	journey := beginHeldReviewOnPort(t, 2, false, nil, func(ctx context.Context, input SingInput) (SingResult, error) {
		sel := input.Selection
		cmd := exec.CommandContext(ctx, input.ExecutablePath, "sing", "--profile", sel.ProfileID, "--focus", sel.FocusID, "--review-bundle", sel.ReviewBundlePath)
		cmd.Stdout, cmd.Stderr = &stdout, stderr
		var result SingResult
		if err := cmd.Run(); err != nil {
			return result, err
		}
		err := json.Unmarshal(stdout.Bytes(), &result)
		return result, err
	})
	var settled []string
	for start := 0; start < len(journey.roles); start += 2 {
		end := min(start+2, len(journey.roles))
		if starts := waitReviewHeldStarts(t, journey, end); len(starts) != end {
			t.Fatalf("batch refilled before the held peer finished: %v", starts)
		}
		for i := end - 1; i >= start; i-- {
			role := journey.roles[i]
			releaseReviewHeld(t, journey, role)
			settled = append(settled, role)
			awaitReviewProgress(t, sink, fmt.Sprintf("%d/%d settled · %s — response accepted\n", len(settled), len(journey.roles), expectedReviewTestLabel(role)))
			if i > start && len(reviewHeldStarts(t, journey)) != end {
				t.Fatal("observing the peer before releasing the leader changed the launch barrier")
			}
		}
	}
	assertTerminalReviewSemantics(t, journey)
	assertPackagedTerminalProgress062(t, stdout.String(), "sing", journey.run)
	frames := sink.snapshot()
	if len(frames) == 0 || frames[len(frames)-1] != "Run complete\n" || stderr.tail != "" {
		t.Fatalf("unexpected final stream: %q tail=%q", frames, stderr.tail)
	}
	assertReviewProgressOrder(t, frames[:len(frames)-1], journey.roles, settled, "")
}

func assertTerminalReviewSemantics(t *testing.T, journey *heldFramingJourney) {
	t.Helper()
	outcome := finishHeld(t, journey)
	if outcome.err != nil || outcome.result.Status == nil || *outcome.result.Status != "terminal" || outcome.result.PendingInteraction != nil || outcome.result.Outcome != "succeeded" {
		t.Fatalf("ordinary Review result changed: %+v %v", outcome.result, outcome.err)
	}
	starts := reviewHeldStarts(t, journey)
	if len(starts) != len(journey.roles) {
		t.Fatalf("launched %d roles, want %d", len(starts), len(journey.roles))
	}
	state := readRunState(t, journey.run)
	if state.ReviewControl.CompletedReviewRef == nil || state.ReviewControl.ApprovedReviewRecordRef != nil {
		t.Fatal("did not reach factual, unapproved Review completion")
	}
	reader := mustReader(t, journey.run)
	record, err := readJSON[ReviewCompletionRecordV1](reader, *state.ReviewControl.CompletedReviewRef)
	if err != nil {
		t.Fatal(err)
	}
	candidate, err := readJSON[reviewCandidateWire](reader, record.FinalCandidateRef)
	if err != nil {
		t.Fatal(err)
	}
	var ordered []string
	for _, branch := range candidate.RoleBranches {
		ordered = append(ordered, branch.RoleID)
	}
	if !slices.Equal(ordered, journey.roles) {
		t.Fatalf("semantic role order %v, want %v", ordered, journey.roles)
	}
	for i, event := range starts {
		if event.role != ordered[i] {
			t.Fatalf("missing or duplicate launched role: %q want %q", event.role, ordered[i])
		}
	}
}

func TestProgressReviewDurableOutcome(t *testing.T) {
	for _, cell := range []struct {
		name, mode, line string
		scopeFault       bool
	}{
		{"malformed", "echo", "no response admitted", false},
		{"after-native-association", "review", "response accepted", true},
	} {
		t.Run(cell.name, func(t *testing.T) {
			if cell.scopeFault && (runtime.GOOS != "darwin" || runtime.GOARCH != "arm64") {
				t.Skip("physical arm64 Darwin native attempt receipt required")
			}
			fault := errors.New("synthetic post-association native scope refusal")
			faultHits := 0
			if cell.scopeFault {
				previous := reviewProgressAppendTestFault
				reviewProgressAppendTestFault = func(entry store.RunLogEntryV2) error {
					if entry.Kind == "attempt_scope_observed" && entry.StepRef != nil && *entry.StepRef == "review" {
						faultHits++
						return fault
					}
					return nil
				}
				t.Cleanup(func() { reviewProgressAppendTestFault = previous })
			}
			root := t.TempDir()
			selected, _ := fixtureSelection(t, root, buildFixture(t), cell.mode)
			fixture := newCurrentReviewFixture(t, filepath.Join(root, "storage"), selected)
			sink := newReviewProgressCapture()
			result, err := (Service{}).Sing(attachReviewProgressCapture(t.Context(), sink), fixture.Input)
			if result.Run == nil || err != nil {
				t.Fatalf("Review failed to return its recorded boundary: %+v %v", result, err)
			}
			// The release can finish this satisfied one-role Review via its
			// non-launch recovery path despite the internal scope failure.
			// Prove the refusal was exercised and did not become a scope fact.
			if cell.scopeFault && (faultHits != 1 || result.NativeRecovery == nil || result.Status == nil || *result.Status != "terminal") {
				t.Fatalf("late scope refusal did not reach terminal non-launch recovery: hits=%d result=%+v", faultHits, result)
			}
			want := "Implementation Readiness · Aria\n\nReview · 1 call planned\n  Generalist — fixture\n\n1/1 settled · Generalist — " + cell.line + "\n"
			if cell.scopeFault {
				want += "\nReview complete · responses accepted for 1 of 1 role\n"
			}
			if got := strings.Join(sink.snapshot(), ""); got != want {
				t.Fatalf("got %q want %q", got, want)
			}
			log, err := ReadReducedRunLogV2(mustReader(t, *result.Run), *result.Run)
			if err != nil || log.FirstUnreadable != nil || len(log.State.Attempts) != 1 {
				t.Fatalf("wrong durable attempt history after progress: %v", err)
			}
			attempt := log.State.Attempts["attempt-generalist-0001"]
			outcome := "schema_invalid"
			if cell.scopeFault {
				outcome = "accepted"
				if attempt.nativeScope != nil {
					t.Fatal("refused scope append supplied native closure")
				}
			}
			if attempt.Outcome != outcome || attempt.ClosedSequence == 0 {
				t.Fatalf("wrong admitted outcome: %s", attempt.Outcome)
			}
		})
	}
}

func TestProgressReviewFailedAdmissionIsNotDisplayed(t *testing.T) {
	for _, at := range []string{"attempt_started", "attempt_artifacts_recorded"} {
		t.Run(at, func(t *testing.T) {
			failure := errors.New("synthetic Review append refusal")
			var faultSeen atomic.Bool
			previous := reviewProgressAppendTestFault
			reviewProgressAppendTestFault = func(entry store.RunLogEntryV2) error {
				if entry.Kind == at && entry.StepRef != nil && *entry.StepRef == "review" {
					faultSeen.Store(true)
					return failure
				}
				return nil
			}
			t.Cleanup(func() { reviewProgressAppendTestFault = previous })
			sink := newReviewProgressCapture()
			journey := beginHeldReviewFixture(t, 2, false, nil, func(ctx context.Context) context.Context { return attachReviewProgressCapture(ctx, sink) })
			wantStarts := 0
			if at == "attempt_artifacts_recorded" {
				wantStarts = 2
				waitReviewHeldStarts(t, journey, wantStarts)
				releaseReviewHeld(t, journey, journey.roles[1])
			}
			outcome := finishHeld(t, journey)
			// The scoped path can return the durable association guard instead
			// of the injected leaf error; require the actual fault either way.
			native := runtime.GOOS == "darwin" && runtime.GOARCH == "arm64"
			nativeGuard := native && at == "attempt_artifacts_recorded" && outcome.err != nil && strings.Contains(outcome.err.Error(), "holds captured artifacts without its recorded association")
			if !faultSeen.Load() || (!errors.Is(outcome.err, failure) && !nativeGuard && (outcome.err == nil || !strings.Contains(outcome.err.Error(), failure.Error()))) {
				t.Fatalf("did not retain original append failure or its native guard: %v", outcome.err)
			}
			if got := len(reviewHeldStarts(t, journey)); got != wantStarts {
				t.Fatalf("append failure allowed extra starts: %d want %d", got, wantStarts)
			}
			frames := strings.Join(sink.snapshot(), "")
			if strings.Contains(frames, " settled · ") || strings.Contains(frames, "Review complete") {
				t.Fatalf("display claimed unadmitted settlement or closure: %q", frames)
			}
			if at == "attempt_started" {
				const orient = "Implementation Readiness · Contrasto\n"
				if !native && frames != orient {
					t.Fatalf("legacy publication cut displayed an unadmitted plan: %q", frames)
				}
				if native && (!strings.HasPrefix(frames, orient+"\nReview · 6 calls planned\n") || len(readRunState(t, journey.run).AssignmentExecution.Waves) != 1) {
					t.Fatalf("scoped entry refusal did not retain just its prior admitted plan: %q", frames)
				}
			}
			if at == "attempt_artifacts_recorded" {
				log, err := ReadReducedRunLogV2(mustReader(t, journey.run), journey.run)
				if err != nil || log.FirstUnreadable != nil {
					t.Fatalf("cannot inspect admitted prefix: %v", err)
				}
				if !slices.ContainsFunc(log.Entries, func(entry store.RunLogEntryV2) bool {
					return entry.Kind == "attempt_finished" && entry.StepRef != nil && *entry.StepRef == "review"
				}) {
					t.Fatal("fixture must reach result close before refusing association")
				}
			}
		})
	}
}
