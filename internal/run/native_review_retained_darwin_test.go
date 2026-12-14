//go:build darwin && arm64 && cgo

package run

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/store"
)

func runNativeReviewCanceledAck(ctx context.Context, cmd *exec.Cmd, root string) error {
	if err := cmd.Start(); err != nil {
		return err
	}
	joined := make(chan error, 1)
	go func() { joined <- cmd.Wait() }()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	latch := filepath.Join(root, nativeReviewAckLatch)
	for {
		select {
		case err := <-joined:
			return fmt.Errorf("controller returned before the pre-acknowledgment fault: %v", err)
		case <-ctx.Done():
			<-joined
			return ctx.Err()
		case <-ticker.C:
			st, err := os.Lstat(latch)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil || !st.IsDir() || st.Mode().Perm() != 0700 {
				<-joined
				return fmt.Errorf("invalid private acknowledgment latch: %v", err)
			}
			// By now the server has admitted the exact sealed result and is
			// withholding its reply. Signal only our direct test controller.
			end := time.Now().Add(time.Duration(nativeReviewExecutionMS+nativeReviewGraceMS) * time.Millisecond)
			err = cmd.Process.Signal(os.Interrupt)
			waitErr := <-joined
			// Retain the outer isolation policy through the existing operation
			// bound even when the proof fails. This conveys no custody credit.
			time.Sleep(time.Until(end))
			return errors.Join(err, waitErr)
		}
	}
}

func checkNativeReviewRetainedResult(t *testing.T, ctx context.Context, client string, control nativeReviewFixtureControl, result SingResult, err error) {
	t.Helper()
	if err != nil || !errors.Is(ctx.Err(), context.Canceled) || result.Run == nil || result.Report != nil {
		t.Fatalf("cancellation did not stop the admitted Review before report: run=%t cancelled=%t report=%t err=%v", result.Run != nil, ctx.Err() != nil, result.Report != nil, err)
	}
	runDir := *result.Run
	reader, _, err := store.OpenReader(runDir)
	if err != nil {
		t.Fatal(err)
	}
	view, err := ReadReducedRunLogV2(reader, runDir)
	if err != nil || view.FirstUnreadable != nil {
		t.Fatalf("interrupted run did not reopen: %v %v", err, view.FirstUnreadable)
	}
	if len(view.State.Attempts) != 1 || view.State.Terminal != nil {
		t.Fatalf("interruption reached another attempt or terminal: attempts=%d terminal=%t", len(view.State.Attempts), view.State.Terminal != nil)
	}
	for _, attempt := range view.State.Attempts {
		binding, bound := nativeScopeBinding(view.State.RunID, attempt)
		if !bound || binding.RecipeID != control.recipe.ID || attempt.Outcome != "accepted" || attempt.Response == nil {
			t.Fatalf("cancel before acknowledgment lost the admitted result: bound=%t attempt_outcome=%s response=%t", bound, attempt.Outcome, attempt.Response != nil)
		}
		process, err := readJSON[inferenceProcessRecordV2](reader, attempt.nativeProcess)
		if err != nil || process.Schema != InferenceProcessArtifactV2 || process.Nonce != binding.AttemptNonce || process.Process == nil || !process.Process.Started || process.Evidence.Outcome != inference.OutcomeAccepted {
			t.Fatalf("retained result has no exact started process fact: %v", err)
		}
		original, err := reader.ReadBlob(*attempt.Response)
		if err != nil || string(bytes.TrimSpace(original)) != nativeReviewFixtureBody {
			t.Fatal("original accepted response did not survive byte-exact readback")
		}
		fmt.Printf("native_review_cancel_before_ack=%s recipe=%s attempts=1 observed_start=true cancelled=true accepted_result_retained=true replay=false response_sha256=%s\n", client, binding.RecipeID, nativeReviewHex(original))
	}
}
