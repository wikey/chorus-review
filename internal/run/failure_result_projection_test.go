package run

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

func TestFailedRunResultProjectsOnlyReadableAdmittedFacts(t *testing.T) {
	_, runDir, state := questionMCPUntil051(t, "aria", nil, "review")
	if state.PendingInteraction == nil {
		t.Fatal("fixture did not reach its persisted operator boundary")
	}

	result := failedRunResult("cue", "cue_failed", runDir)
	wantRun := filepath.Clean(runDir)
	wantLog := filepath.Join(wantRun, store.RunLogV2Name)
	wantPending, err := mustReader(t, runDir).BlobPath(state.PendingInteraction.Brief)
	if err != nil {
		t.Fatal(err)
	}
	if result.SchemaVersion != "chorus-review.command-result.v2" || result.Command != "cue" || result.Outcome != "failed" || result.FailureCode == nil || *result.FailureCode != "cue_failed" || result.Run == nil || *result.Run != wantRun || result.Log == nil || *result.Log != wantLog || result.Status == nil || *result.Status != state.Run.Status || result.PendingInteraction == nil || *result.PendingInteraction != wantPending || result.Report != nil {
		t.Fatalf("failed projection lost or invented admitted facts: %+v", result)
	}

	if err := os.WriteFile(filepath.Join(runDir, store.RunLogV2Name), []byte("not a run log\n"), 0600); err != nil {
		t.Fatal(err)
	}
	corrupt := failedRunResult("cue", "cue_failed", runDir)
	if corrupt.SchemaVersion != "chorus-review.command-result.v2" || corrupt.Command != "cue" || corrupt.Outcome != "failed" || corrupt.FailureCode == nil || *corrupt.FailureCode != "cue_failed" || corrupt.Run != nil || corrupt.Log != nil || corrupt.Status != nil || corrupt.PendingInteraction != nil || corrupt.Report != nil {
		t.Fatalf("corrupt run leaked asserted locators or interaction: %+v", corrupt)
	}
}
