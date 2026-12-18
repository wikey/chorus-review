//go:build darwin && arm64 && cgo

package run

import (
	"bytes"
	"context"
	"errors"
	"os"
	"testing"
	"time"
)

func TestDarwinCancelledLeaderRequiresCurrentOnwardAuthority057(t *testing.T) {
	testDarwinCancelledLeaderOnward057(t, false)
}

func TestDarwinOnwardEffectRechecksLostRequestAfterSelection057(t *testing.T) {
	testDarwinCancelledLeaderOnward057(t, true)
}

func testDarwinCancelledLeaderOnward057(t *testing.T, afterSelection bool) {
	t.Helper()
	root, journey, first := cancelHeldReviewWithWaitingFollowers(t)
	if first.result.Run == nil || !errors.Is(first.err, errCleanupCapacityUnestablished) || len(heldStarts(t, journey.dir)) != 1 {
		t.Fatal("fixture did not cancel one admitted native client before the waiting followers entered", first.err)
	}
	path := *first.result.Run
	reader := mustReader(t, path)
	read := func() AdmittedRunLogV2 {
		t.Helper()
		log, err := ReadReducedRunLogV2(reader, path)
		if err != nil || log.FirstUnreadable != nil || len(log.State.Attempts) != 1 {
			t.Fatal("cancelled native prefix lost or replayed its exact entry", err, log.FirstUnreadable)
		}
		return log
	}
	prefix := read()
	if prefix.State.PendingInteraction != nil || len(prefix.State.Calls) < 2 {
		t.Fatal("native fixture did not preserve waiting calls without a grant")
	}
	var entered ReducedLogAttempt
	for _, attempt := range prefix.State.Attempts {
		entered = attempt
	}
	if entered.start == nil || entered.native == nil || entered.Status != "complete" || nativeOrdinaryCoverage(prefix.State.RunID, entered) {
		t.Fatal("cancelled leader gained reusable non-entry or cleanup authority")
	}
	deadline, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	capture := newReviewProgressCapture()
	ctx := attachReviewProgressCapture(deadline, capture)
	defer AttachedProgress(ctx).Close()
	assertNoUnadmittedProgress := func() {
		t.Helper()
		if got := capture.snapshot(); len(got) != 0 {
			t.Fatalf("unlaunched onward work produced progress: %q", got)
		}
	}
	opened, err := (Service{}).Continue(ctx, path)
	if err != nil || opened.PendingInteraction == nil || len(heldStarts(t, journey.dir)) != 1 {
		t.Fatal("fresh Continue did not reach a non-launch disclosure", err)
	}
	log := read()
	if log.State.PendingInteraction == nil {
		t.Fatal("fresh Continue has no admitted interaction")
	}
	id := log.State.PendingInteraction.InteractionRef
	offer := log.State.Interactions[id]
	if offer.Onward == nil || !offer.Open || offer.Answer != nil {
		t.Fatal("waiting work gained an ordinary grant without separate consent")
	}
	scope := offer.Onward.Scope
	if scope.Step != "review" || scope.Wave != entered.Wave || scope.Cap != 3 || len(scope.Members) != len(prefix.State.Calls)-1 {
		t.Fatal("disclosed work was not the exact original remainder")
	}
	i := 0
	for _, call := range prefix.State.Calls {
		if call.Assignment == entered.Assignment {
			continue
		}
		member := scope.Members[i]
		if member.Assignment != call.Assignment || member.Request != call.Request || member.Target != call.Target {
			t.Fatal("disclosed work reordered or changed the captured remainder")
		}
		i++
	}
	_, risk, err := nativeRetryRiskSnapshot(log.State)
	if err != nil || scope.RiskDigest != risk || risk == "" {
		t.Fatal("onward offer did not retain the cancelled attempt's risk", err)
	}
	before := questionAnswerLog051(t, path)
	if _, err := (Service{}).Continue(ctx, path); err != nil || !bytes.Equal(before, questionAnswerLog051(t, path)) || len(heldStarts(t, journey.dir)) != 1 {
		t.Fatal("unanswered onward scope did not reopen inertly", err)
	}
	assertNoUnadmittedProgress()
	digest, err := prepareWaveJSON(&scope)
	if err != nil {
		t.Fatal(err)
	}
	requestPath, err := reader.BlobPath(scope.Members[0].Request)
	if err != nil {
		t.Fatal(err)
	}
	answer := writeStructuredCue(t, root, "lost-onward-request.yaml", id, nativeOnwardResponse{nativeOnwardResponseSchema, "proceed", offer.Revision, digest.Ref.BlobRef})
	if afterSelection {
		wire, err := os.ReadFile(answer)
		if err != nil {
			t.Fatal(err)
		}
		// Use the private answer-only cut of public Cue, then the actual
		// locked dispatch effect. No accepted fact is hand-assembled.
		service := Service{}
		result, err := service.cueAnswer(ctx, path, wire)
		if err != nil || !result.continueAfterCue || len(heldStarts(t, journey.dir)) != 1 {
			t.Fatal("could not capture exact onward consent before dispatch", result, err)
		}
		accepted := read()
		interaction := accepted.State.Interactions[id]
		if accepted.State.PendingInteraction != nil || interaction.Answer == nil || interaction.Open || interaction.AnsweredSequence <= offer.Requested.Sequence {
			t.Fatal("onward consent was not durably captured")
		}
		writer, lockedReader, warnings, dir, err := openRunCustody(path)
		if err != nil {
			t.Fatal(err)
		}
		defer writer.Close()
		p, err := runLogProducerFor(writer, lockedReader, dir)
		if err != nil {
			t.Fatal(err)
		}
		owner := reviewCallsOperationDescription()
		run := waveRun{ctx: ctx, service: service, writer: writer, reader: lockedReader, runDir: dir, warnings: warnings}
		position, observed, err := locateStagePosition(run, owner, p.state)
		if err != nil || observed != 0 || position.Wave == nil || newNativeOnwardGate(p.state, scope.Step, scope.Wave, scope.Plan) == nil {
			t.Fatal("accepted onward choice did not reach its real effect selection", err)
		}
		action, err := selectWaveAction(owner, *position.Wave, nil)
		if err != nil || action.Kind != waveDispatchCaptured {
			t.Fatal("matching accepted onward choice did not select captured dispatch", err)
		}
		selected, err := nativeOnwardScopeForDispatch(run, p.state, owner, *position.Wave, action)
		if err != nil || selected == nil || !onwardScopeContainsRemaining(scope, *selected) {
			t.Fatal("selected effect differed before the fault", err)
		}
		before := questionAnswerLog051(t, path)
		restore := withholdTestFiles(t, requestPath)
		if _, err := (ordinaryWaveEffects{}).applyWaveAction(&run, owner, *position.Wave, action); !errors.Is(err, os.ErrNotExist) || !bytes.Equal(before, questionAnswerLog051(t, path)) || len(heldStarts(t, journey.dir)) != 1 {
			t.Fatal("locked onward effect did not refuse the now-missing captured request", err)
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := service.Continue(ctx, path); !errors.Is(err, os.ErrNotExist) || !bytes.Equal(before, questionAnswerLog051(t, path)) || len(heldStarts(t, journey.dir)) != 1 {
			t.Fatal("reopened onward grant replayed, added a start, or concealed missing evidence", err)
		}
		assertNoUnadmittedProgress()
		restore()
		return
	}
	restore := withholdTestFiles(t, requestPath)
	if result, err := (Service{}).Cue(ctx, CueInput{RunPath: path, AnswerPath: answer}); err == nil && result.FailureCode == nil {
		t.Fatal("proceed accepted after losing a captured request")
	}
	if !bytes.Equal(before, questionAnswerLog051(t, path)) || len(heldStarts(t, journey.dir)) != 1 {
		t.Fatal("missing captured request caused durable acceptance or an extra start")
	}
	restore()
	stop := writeStructuredCue(t, root, "stop-onward.yaml", id, nativeOnwardResponse{nativeOnwardResponseSchema, "stop", offer.Revision, digest.Ref.BlobRef})
	if result, err := (Service{}).Cue(ctx, CueInput{RunPath: path, AnswerPath: stop}); err != nil || result.FailureCode != nil || result.PendingInteraction != nil || len(heldStarts(t, journey.dir)) != 1 {
		t.Fatal("Stop across native uncertainty created an effect", result, err)
	}
	assertNoUnadmittedProgress()
}
