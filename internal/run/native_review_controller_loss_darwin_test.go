//go:build darwin && arm64 && cgo

package run

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/store"
)

func runNativeReviewControllerLoss(ctx context.Context, cmd *exec.Cmd, root, client string, ready <-chan time.Time) error {
	if err := cmd.Start(); err != nil {
		return err
	}
	joined := make(chan error, 1)
	go func() { joined <- cmd.Wait() }()
	var requestAt time.Time
	select {
	case err := <-joined:
		return fmt.Errorf("owned controller exited before fault injection: %v", err)
	case <-ctx.Done():
		<-joined
		return ctx.Err()
	case requestAt = <-ready:
	}
	// This is an upper bound on the original operation's end because the
	// ready time is observed after entry, release and request admission.
	// Keep the outer endpoint policy in place through this bound even on a
	// failed readback. It is neither extra grace nor a survivor claim.
	operationEnd := requestAt.Add(time.Duration(nativeReviewExecutionMS+nativeReviewGraceMS) * time.Millisecond)
	defer func() { time.Sleep(time.Until(operationEnd)) }()
	if !time.Now().Before(requestAt.Add(time.Second)) || ctx.Err() != nil {
		<-joined
		return errors.New("fault injection did not reach the admitted request in time")
	}
	// The directly owned exec handle is the only signal authority. No PID
	// from an observation, receipt, run log or process inventory is used.
	killErr := cmd.Process.Kill()
	waitErr := <-joined
	var exit *exec.ExitError
	if killErr != nil || !errors.As(waitErr, &exit) || exit.ProcessState.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
		return fmt.Errorf("exact test controller was not killed and joined: kill=%v wait=%v", killErr, waitErr)
	}
	return checkNativeReviewControllerReceipt(ctx, root, client)
}

func checkNativeReviewControllerReceipt(ctx context.Context, root, client string) error {
	clientRef := map[string]string{"pi": "spec057-fixture-pi-1.4.0", "claude": "spec057-fixture-claude-2.1.316"}[client]
	storage := filepath.Join(root, "storage")
	runs, err := os.ReadDir(storage)
	if err != nil || len(runs) != 1 || !runs[0].IsDir() {
		return fmt.Errorf("expected exactly one private run after loss: runs=%d err=%v", len(runs), err)
	}
	runDir := filepath.Join(storage, runs[0].Name())
	writer, err := store.OpenRunWriter(runDir)
	if err != nil {
		return err
	}
	defer writer.Close()
	reader, _, err := store.OpenReader(runDir)
	if err != nil {
		return err
	}
	if err := writer.BindReopenedAuthority(reader); err != nil {
		return err
	}
	view, err := ReadReducedRunLogV2(reader, runDir)
	if err != nil || view.FirstUnreadable != nil || len(view.State.Attempts) != 1 || view.State.Terminal != nil {
		return errors.New("lost controller left no single complete-prefix open attempt")
	}
	for id, attempt := range view.State.Attempts {
		binding, ok := nativeScopeBinding(view.State.RunID, attempt)
		if !ok || binding.RecipeID != clientRef || attempt.nativeScope != nil || attempt.Response != nil || attempt.ClosedSequence != 0 {
			return errors.New("original entry does not name one scoped, unfinished attempt")
		}
		evidence := filepath.Join(reader.AttemptRoot(), "attempt-"+binding.AttemptNonce, "evidence")
		scopeCtx, stop := context.WithTimeout(ctx, 3*time.Second)
		defer stop()
		for {
			_, err := os.Lstat(filepath.Join(evidence, "darwin-owner-observation.json"))
			if err == nil {
				break
			}
			if !errors.Is(err, os.ErrNotExist) {
				return err
			}
			select {
			case <-scopeCtx.Done():
				return errors.New("surviving owner did not publish a bounded observation")
			case <-time.After(10 * time.Millisecond):
			}
		}
		for _, crossed := range crossedNativeReviewBindings(binding) {
			if !crossed.binding.Valid() || crossed.binding == binding {
				return fmt.Errorf("inert crossed binding control is not distinct and valid: %s", crossed.name)
			}
			if _, err := inference.AdoptNativeOwnerReceipt(evidence, crossed.binding, clientRef); err == nil || err.Error() != "native owner receipt differs from admitted attempt entry" {
				return fmt.Errorf("crossed binding did not reach and refuse exact comparison: %s: %v", crossed.name, err)
			}
		}
		if err := writer.SyncReopenedAuthority(); err != nil {
			return err
		}
		fact, err := admitPreparedNativeScope(writer, reader, runDir, time.Now().UTC(), id, clientRef)
		if err != nil || !fact.matches(binding) || fact.Trigger != "controller_eof" || fact.SupervisionJoined {
			return fmt.Errorf("fresh locked writer did not admit the exact original controller-loss observation without live supervision: %v", err)
		}
		if err := writer.Close(); err != nil {
			return err
		}
		projection, _, err := store.OpenReader(runDir)
		if err != nil {
			return err
		}
		after, err := ReadReducedRunLogV2(projection, runDir)
		if err != nil || after.FirstUnreadable != nil || len(after.State.Attempts) != 1 || after.State.LastSequence != view.State.LastSequence+1 || after.State.Terminal != nil {
			return errors.New("fresh readback contains effects other than the one scoped observation")
		}
		admitted := after.State.Attempts[id]
		if admitted.nativeScope == nil || *admitted.nativeScope != fact || nativeOrdinaryCoverage(after.State.RunID, admitted) || admitted.Response != nil {
			return errors.New("fresh readback granted coverage or changed the original scoped observation")
		}
		fmt.Printf("native_review_controller_loss=%s recipe=%s attempts=1 controller_joined=true scope=controller_eof crossed_bindings_refused=8 fresh_live_supervision=false ordinary_coverage=false non_group=unknown\n", client, binding.RecipeID)
	}
	return nil
}

type crossedNativeReviewBinding struct {
	name    string
	binding inference.NativeOwnerBinding
}

func crossedNativeReviewBindings(binding inference.NativeOwnerBinding) []crossedNativeReviewBinding {
	flip := func(hex string) string {
		last := byte('0')
		if hex[len(hex)-1] == last {
			last = '1'
		}
		return hex[:len(hex)-1] + string(last)
	}
	out := make([]crossedNativeReviewBinding, 0, 8)
	for _, tc := range []struct {
		name   string
		mutate func(*inference.NativeOwnerBinding)
	}{
		{"run", func(b *inference.NativeOwnerBinding) { b.RunID += "-crossed" }},
		{"assignment", func(b *inference.NativeOwnerBinding) { b.AssignmentRef = flip(b.AssignmentRef) }},
		{"assignment-length", func(b *inference.NativeOwnerBinding) { b.AssignmentLength++ }},
		{"attempt", func(b *inference.NativeOwnerBinding) { b.AttemptID += "-crossed" }},
		{"nonce", func(b *inference.NativeOwnerBinding) { b.AttemptNonce = flip(b.AttemptNonce) }},
		{"entry-sequence", func(b *inference.NativeOwnerBinding) { b.EntrySequence++ }},
		{"entry-digest", func(b *inference.NativeOwnerBinding) { b.EntrySHA256 = flip(b.EntrySHA256) }},
		{"recipe", func(b *inference.NativeOwnerBinding) { b.RecipeID += "-crossed" }},
	} {
		cross := binding
		tc.mutate(&cross)
		out = append(out, crossedNativeReviewBinding{tc.name, cross})
	}
	return out
}
