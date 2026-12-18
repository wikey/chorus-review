package run

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/store"
)

func TestProgressRecoveryZeroCall(t *testing.T) {
	t.Run("supply and stale cue", func(t *testing.T) { testProgressReviewRecovery(t, "supply") })
	t.Run("omission", func(t *testing.T) {
		root := t.TempDir()
		selection := contrastoSelection(t, root, buildFixture(t), nil, "")
		selection.Profile.FramingChorus, selection.Profile.OptionsChorus, selection.Deliberation = nil, nil, nil
		initial, err := (Service{}).Sing(t.Context(), newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection).Input)
		if err != nil || initial.Run == nil {
			t.Fatalf("Review: %+v %v", initial, err)
		}
		path := *initial.Run
		cutReviewCompletionLog(t, path, "artifact_published", "review", "chorus-review.normalized-findings.v1")
		walkRetainedReviewSurface(t, path)
		before := readRunState(t, path)
		if before.PendingInteraction == nil {
			t.Fatal("missing retained omission interaction")
		}
		attempts := len(roleAttempts(t, path))
		sink := newReviewProgressCapture()
		ctx := attachReviewProgressCapture(t.Context(), sink)
		response := map[string]any{"response_schema": ReviewControlResponseV2, "action": "adjust_roles", "role_actions": []any{map[string]any{"role_id": "product_manager", "action": "omit_role"}}}
		answer := writeStructuredCue(t, root, "progress-omit.yaml", before.PendingInteraction.InteractionRef, response)
		wire, err := os.ReadFile(answer)
		if err != nil {
			t.Fatal(err)
		}
		if accepted, err := (Service{}).cueAnswer(ctx, path, wire); err != nil || !accepted.continueAfterCue {
			t.Fatalf("omission not admitted: %+v %v", accepted, err)
		}
		walkRetainedReviewSurface(t, path)
		if _, err := (Service{}).cueAnswer(ctx, path, wire); err == nil {
			t.Fatal("stale omission was accepted")
		}
		middle := readRunState(t, path)
		candidate := readCandidate(t, mustReader(t, path), middle)
		if len(roleAttempts(t, path)) != attempts || candidate.Composition.OmittedCount != 1 || strings.Join(sink.snapshot(), "") != "Review role omitted · Product Manager\n" {
			t.Fatalf("omission produced calls, stale progress or incorrect output: %+v %q", candidate.Composition, sink.snapshot())
		}
	})
}

func TestProgressRemapAuthorizedBoundary(t *testing.T) {
	for _, name := range []string{"remap", "mixed"} {
		t.Run(name, func(t *testing.T) { testProgressReviewRecovery(t, name) })
	}
}

func testProgressReviewRecovery(t *testing.T, mode string) {
	t.Helper()
	requireLegacyAutomaticFallback(t) // these positive older-client paths do not supply native scope
	root := t.TempDir()
	helper := buildFixture(t)
	selected, _ := fixtureSelection(t, root, helper, "review")
	bad := fixtureTargetV3(t, "bad-review", "bad-review-client", helper, []string{"CHORUS_FIXTURE_MALFORM_TASK=review"}, 15000)
	good := fixtureTargetV3(t, "healthy-review", "healthy-review-client", helper, nil, 15000)
	base := selected.Roles[0].Role
	selected.Roles = nil
	selected.CapturedTargets = []catalog.ResolvedTarget{bad, good}
	selected.Profile.ReviewChorus = catalog.ReviewChorus{MinSuccessfulRoles: 3, MaxParallelCalls: 2}
	for i := 1; i <= 3; i++ {
		role := base
		role.RoleID = fmt.Sprintf("progress-role-%d", i)
		targets := []catalog.ResolvedTarget{bad, good}
		if i == 3 {
			targets = []catalog.ResolvedTarget{good}
		}
		role.OrderedTargetAliases = nil
		for _, target := range targets {
			role.OrderedTargetAliases = append(role.OrderedTargetAliases, target.TargetRef)
		}
		selected.Roles = append(selected.Roles, catalog.PreparedRole{Role: role, Targets: targets})
		selected.Profile.ReviewChorus.Roles = append(selected.Profile.ReviewChorus.Roles, role)
		selected.Profile.ReviewChorus.RequiredRoles = append(selected.Profile.ReviewChorus.RequiredRoles, role.RoleID)
	}
	initial, err := (Service{}).Sing(t.Context(), newCurrentReviewFixture(t, filepath.Join(root, "storage"), selected).Input)
	if err != nil || initial.Run == nil {
		t.Fatalf("Review: %+v %v", initial, err)
	}
	path := *initial.Run
	state := readRunState(t, path)
	if state.PendingInteraction == nil {
		t.Fatal("fixture did not reach recovery")
	}
	reader := mustReader(t, path)
	brief, err := readJSON[assignmentRecoveryBriefV1](reader, state.PendingInteraction.Brief)
	if err != nil || len(brief.Facts.Unresolved) != 2 || len(roleAttempts(t, path)) != 3 {
		t.Fatalf("fixture lacks two failures and one selected peer: %+v %v", brief.Facts, err)
	}
	id := state.PendingInteraction.InteractionRef
	var peer AssignmentState
	for _, row := range state.AssignmentExecution.Assignments {
		if row.Status == "selected" {
			peer = row
		}
	}
	var exact []byte
	if len(peer.AttemptRefs) == 1 {
		attempt, e := readJSON[reviewAttemptWire](reader, peer.AttemptRefs[0])
		if e != nil || attempt.ProviderContentRef == nil {
			t.Fatal("no admitted response to supply", e)
		}
		exact, err = reader.ReadBlob(*attempt.ProviderContentRef)
	}
	if err != nil || len(exact) == 0 {
		t.Fatal("could not read owned synthetic fixture response", err)
	}
	file := filepath.Join(root, "supply.json")
	if err := os.WriteFile(file, exact, 0600); err != nil {
		t.Fatal(err)
	}
	var actions []any
	for i, failure := range brief.Facts.Unresolved {
		action := map[string]any{"assignment_ref": failure.AssignmentRef, "action": "dispatch_target", "target_ref": good.TargetRef}
		switch {
		case mode == "supply":
			action = map[string]any{"assignment_ref": failure.AssignmentRef, "action": "operator_supply_response", "response_path": file, "response_sha256": fmt.Sprintf("%x", sha256.Sum256(exact)), "preparation": "manual"}
		case mode == "mixed" && i == 0:
			action = map[string]any{"assignment_ref": failure.AssignmentRef, "action": "retry_same_target"}
		}
		actions = append(actions, action)
	}
	sink := newReviewProgressCapture()
	ctx := attachReviewProgressCapture(t.Context(), sink)
	response := map[string]any{"response_schema": "chorus-review.assignment-recovery-response.v1", "action": "resolve_assignments", "assignment_actions": actions}
	briefBefore := questionAnswerLog051(t, path)
	if _, err := questionNativeCueContext051(t, ctx, path, "interaction-999999", response); err == nil || !bytes.Equal(briefBefore, questionAnswerLog051(t, path)) || len(sink.snapshot()) != 0 {
		t.Fatal("stale recovery produced a managed effect or progress", err)
	}
	if _, err := questionNativeCueContext051(t, ctx, path, id, response); err != nil {
		t.Fatalf("valid %s recovery: %v", mode, err)
	}
	frames := strings.Join(sink.snapshot(), "")
	final := readRunState(t, path)
	if mode == "supply" {
		if len(roleAttempts(t, path)) != 3 || len(final.AssignmentExecution.Waves) != len(state.AssignmentExecution.Waves) || strings.Contains(frames, "planned") || strings.Count(frames, " · supplied by you\n") != 2 || final.ReviewControl.CompletedReviewRef == nil {
			t.Fatalf("supplied response invented call work or lost completion: %q", frames)
		}
	} else {
		if len(roleAttempts(t, path)) != 5 || len(final.AssignmentExecution.Waves) != len(state.AssignmentExecution.Waves)+1 || !strings.Contains(frames, "2/2 settled") || strings.Contains(frames, "Configured fallback") {
			t.Fatalf("recovery did not retain one exact two-call cohort: %q", frames)
		}
		if mode == "remap" {
			if !strings.Contains(frames, "Review · Remap authorized · 2 calls planned\n") || final.ReviewControl.CompletedReviewRef == nil {
				t.Fatalf("explicit remaps were not shown or kept distinct: %q", frames)
			}
		} else if !strings.Contains(frames, "Review · 2 calls planned\n") || !strings.Contains(frames, "bad-review · Retry authorized\n") || !strings.Contains(frames, "healthy-review · Remap authorized\n") || final.PendingInteraction == nil {
			t.Fatalf("mixed recovery was mislabelled or lost unresolved retry: %q", frames)
		}
	}
	if _, err := (Service{}).Continue(ctx, path); err != nil || strings.Join(sink.snapshot(), "") != frames {
		t.Fatalf("pending or terminal re-entry replayed recovery facts: %v", err)
	}
}

func TestProgressNativeNonEntryAndRetry(t *testing.T) {
	t.Run("durable scoped gate", func(t *testing.T) {
		// Synthetic native lifecycle evidence: no provider or native terminal.
		// Both refusal and successful entry have the existing typed owner; no
		// progress is written inside this callback or its admission locks.
		testScopedRetryDurableGate057(t, func(t *testing.T, w *store.RunWriter, r *store.Store, dir string, at time.Time, start preparedNativeAttemptStart, attempt inference.Attempt, assessment inference.LaunchAssessment) (inference.NativeOwnerBinding, error) {
			return enterPreparedNativeAttempt(w, r, dir, at, start, attempt, assessment)
		})
	})
	t.Run("retry rendering and nonentry", func(t *testing.T) {
		requireLegacyAutomaticFallback(t)
		sink := newReviewProgressCapture()
		assertRecoveryContinuation(t, true, sink)
		frames := strings.Join(sink.snapshot(), "")
		if strings.Contains(frames, "Remap") || strings.Contains(frames, "4/6 settled") {
			t.Fatalf("retry or its unentered tail was misstated: %q", frames)
		}
	})
}

func TestProgressSavedOnlyOnActualContinuation(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("legacy scoped fixture interruption; native uncertainty has its own owner")
	}
	prior := reviewProgressAppendTestFault
	attempts := 0
	fault := errors.New("before publishing resumed Review tail")
	reviewProgressAppendTestFault = func(entry store.RunLogEntryV2) error {
		if entry.Kind == "attempt_started" && entry.StepRef != nil && *entry.StepRef == "review" {
			attempts++
			if attempts == 5 {
				return fault
			}
		}
		return nil
	}
	t.Cleanup(func() { reviewProgressAppendTestFault = prior })
	journey := beginHeldReviewFixture(t, 2, false, nil, nil, true)
	for i := 0; i < 4; i += 2 {
		waitReviewHeldStarts(t, journey, i+2)
		releaseReviewHeld(t, journey, journey.roles[i])
		releaseReviewHeld(t, journey, journey.roles[i+1])
	}
	if outcome := finishHeld(t, journey); outcome.err == nil || !strings.Contains(outcome.err.Error(), fault.Error()) {
		t.Fatalf("did not capture completed prefix and unstarted tail: %v", outcome.err)
	}
	reviewProgressAppendTestFault = prior
	if len(reviewHeldStarts(t, journey)) != 4 {
		t.Fatal("fixture did not retain exactly four earlier calls")
	}
	sink := newReviewProgressCapture()
	startHeldCommand(journey, func(ctx context.Context) (SingResult, error) {
		return (Service{}).Continue(attachReviewProgressCapture(ctx, sink), journey.run)
	})
	waitReviewHeldStarts(t, journey, 6)
	awaitReviewProgress(t, sink, "Using saved Review responses · 4 roles\n")
	for _, role := range journey.roles[4:] {
		releaseReviewHeld(t, journey, role)
	}
	if outcome := finishHeld(t, journey); outcome.err != nil || len(reviewHeldStarts(t, journey)) != 6 {
		t.Fatalf("saved progress changed actual continuation: %v", outcome.err)
	}
	frames := strings.Join(sink.snapshot(), "")
	if strings.Count(frames, "Using saved Review responses") != 1 || !strings.Contains(frames, "Review · Batch · 2 calls planned\n") || strings.Contains(frames, "Retry authorized") || !strings.Contains(frames, "2/2 settled") {
		t.Fatalf("saved reuse did not remain separate from newly admitted work:\n%s", frames)
	}
}
