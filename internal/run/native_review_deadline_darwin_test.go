//go:build darwin && arm64 && cgo

package run

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/store"
)

func checkNativeReviewDeadline(t *testing.T, client string, control nativeReviewFixtureControl, result SingResult, err error) {
	t.Helper()
	if err != nil || result.Outcome != "succeeded" || result.Run == nil || result.Status == nil || *result.Status == "terminal" || result.PendingInteraction == nil || result.Report != nil {
		t.Fatalf("deadline did not stop at recovery without a report: outcome=%s has_run=%t pending=%t report=%t err=%v", result.Outcome, result.Run != nil, result.PendingInteraction != nil, result.Report != nil, err)
	}
	runDir := *result.Run
	reader, _, err := store.OpenReader(runDir)
	if err != nil {
		t.Fatal(err)
	}
	view, err := ReadReducedRunLogV2(reader, runDir)
	if err != nil || view.FirstUnreadable != nil {
		t.Fatalf("deadline log refused: %v %v", err, view.FirstUnreadable)
	}
	if len(view.State.Attempts) != 1 || view.State.Terminal != nil {
		t.Fatalf("deadline changed the attempt count or reached terminal: attempts=%d terminal=%t", len(view.State.Attempts), view.State.Terminal != nil)
	}
	for id, attempt := range view.State.Attempts {
		binding, bound := nativeScopeBinding(view.State.RunID, attempt)
		if !bound || binding.RecipeID != control.recipe.ID || attempt.Outcome == "accepted" || attempt.Response != nil || nativeOrdinaryCoverage(view.State.RunID, attempt) {
			t.Fatal("deadline lost its recipe binding or gained an accepted result")
		}
		if attempt.nativeScope == nil || !attempt.nativeScope.matches(binding) || attempt.nativeScope.Trigger != "execution_deadline" || !attempt.nativeScope.SupervisionJoined {
			t.Fatalf("missing joined deadline scope: admitted=%t", attempt.nativeScope != nil)
		}
		process, err := readJSON[inferenceProcessRecordV2](reader, attempt.nativeProcess)
		if err != nil || process.Schema != InferenceProcessArtifactV2 || process.Nonce != binding.AttemptNonce || process.Process == nil || !process.Process.Started || !process.Process.TimeLimitExceeded || process.Evidence.Outcome != inference.OutcomeTimeLimitExceeded {
			t.Fatalf("deadline process fact does not bind one observed start and timeout: %v", err)
		}
		logPath := filepath.Join(runDir, store.RunLogV2Name)
		logBytes := nativeFixtureRead(t, logPath, 8<<20)
		setting := control.recipe.Config[0].Path
		original := nativeFixtureRead(t, setting, 64<<10)
		if !bytes.Equal(original, control.settings[setting]) {
			t.Fatal("private fixture settings drifted before the readback control")
		}
		if err := os.WriteFile(setting, append(bytes.Clone(original), '\n'), 0600); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := os.WriteFile(setting, original, 0600); err != nil {
				t.Error(err)
			}
		})
		reopened, _, err := store.OpenReader(runDir)
		if err != nil {
			t.Fatal(err)
		}
		after, err := ReadReducedRunLogV2(reopened, runDir)
		if err != nil || after.FirstUnreadable != nil || len(after.State.Attempts) != 1 {
			t.Fatalf("changed settings affected original run readback: %v", err)
		}
		prior := after.State.Attempts[id]
		priorBinding, ok := nativeScopeBinding(after.State.RunID, prior)
		if !ok || priorBinding != binding || prior.nativeScope == nil || *prior.nativeScope != *attempt.nativeScope || prior.nativeProcess != attempt.nativeProcess || !bytes.Equal(logBytes, nativeFixtureRead(t, logPath, 8<<20)) {
			t.Fatal("changed settings rewrote or replaced original attempt evidence")
		}
		fmt.Printf("native_review_deadline=%s recipe=%s attempts=1 observed_start=true accepted_result=false recovery_pending=true scope=execution_deadline non_group=unknown original_readback=unchanged log_sha256=%s\n", client, binding.RecipeID, nativeReviewHex(logBytes))
	}
}
