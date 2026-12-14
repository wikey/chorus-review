//go:build darwin && arm64 && cgo

package run

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/store"
)

const nativeStockFaultFile = "result-fixture-phase"

func readNativeStockFault(root string) string {
	path := filepath.Join(root, nativeStockFaultFile)
	before, err := os.Lstat(path)
	if err != nil || !before.Mode().IsRegular() || before.Mode().Perm() != 0600 || before.Size() > 16 {
		return ""
	}
	file, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(before, opened) {
		return ""
	}
	body, err := io.ReadAll(io.LimitReader(file, 17))
	if err != nil || int64(len(body)) != before.Size() {
		return ""
	}
	return string(body)
}

func nativeStockFaultWitness(root, name string) bool {
	st, err := os.Lstat(filepath.Join(root, name))
	return err == nil && st.IsDir() && st.Mode().Perm() == 0700
}

func testNativeStockResultFaults(t *testing.T, root, client string, definition installedNativeDefinition, invoke func() (SingResult, error)) {
	t.Helper()
	seen := map[string]bool{}
	for _, phase := range []string{"missing", "malformed", "retained-pipe", "owner-loss"} {
		if err := os.WriteFile(filepath.Join(root, nativeStockFaultFile), []byte(phase), 0600); err != nil {
			t.Fatal(err)
		}
		result, err := invoke()
		if phase == "retained-pipe" {
			if err != nil || !nativeStockFaultWitness(root, "fixture-retained-started") || !nativeStockFaultWitness(root, "fixture-retained-signaled") {
				t.Fatalf("retained-pipe helper was not joined through owner signaling: %v", err)
			}
			runDir := checkNativeStockFixtureResult(t, root, client, definition, result, phase)
			if seen[runDir] {
				t.Fatal("retained-pipe phase reused a prior run")
			}
			seen[runDir] = true
			fmt.Printf("native_review_stock_retained_pipe=%s helper_joined=true helper_signaled=true backstop=false\n", client)
			continue
		}
		// The real CLI publishes a nonterminal report snapshot at an
		// attached recovery boundary as well as on completion.
		if err != nil || result.Run == nil || filepath.Dir(*result.Run) != filepath.Join(root, "storage") || result.PendingInteraction == nil || result.Status == nil || *result.Status == "terminal" || result.Report == nil || *result.Report != filepath.Join(*result.Run, "report.md") {
			t.Fatalf("%s result did not stop at a private recovery boundary with its snapshot: run=%t pending=%t report=%t err=%v", phase, result.Run != nil, result.PendingInteraction != nil, result.Report != nil, err)
		}
		if seen[*result.Run] {
			t.Fatalf("%s fault reused the prior run", phase)
		}
		seen[*result.Run] = true
		reader, _, err := store.OpenReader(*result.Run)
		if err != nil {
			t.Fatal(err)
		}
		view, err := ReadReducedRunLogV2(reader, *result.Run)
		if err != nil || view.FirstUnreadable != nil || view.State.Terminal != nil || len(view.State.Attempts) != 1 {
			t.Fatalf("%s did not leave one nonterminal attempt: %v", phase, err)
		}
		for _, attempt := range view.State.Attempts {
			binding, bound := nativeScopeBinding(view.State.RunID, attempt)
			if !bound || binding.RecipeID != definition.recipe.ID || attempt.Outcome == "accepted" || attempt.Response != nil || nativeOrdinaryCoverage(view.State.RunID, attempt) {
				t.Fatalf("%s lost its actual recipe binding or advanced with no admitted result", phase)
			}
			if phase == "owner-loss" {
				if !nativeStockFaultWitness(root, "fixture-owner-loss-before-publish") || attempt.nativeScope != nil {
					t.Fatal("owner loss did not suppress the actual publication and confer zero scope")
				}
				fmt.Printf("native_review_stock_owner_loss=%s cut=after_anchor_join_before_publish scoped_attempts=1 receipt=false ordinary_coverage=false recovery_pending=true\n", client)
				continue
			}
			process, err := readJSON[inferenceProcessRecordV2](reader, attempt.nativeProcess)
			if err != nil || process.Schema != InferenceProcessArtifactV2 || process.Nonce != binding.AttemptNonce || process.Process == nil || !process.Process.Started || process.Process.TimeLimitExceeded {
				t.Fatalf("%s did not record the actual started process and bounded return: %v", phase, err)
			}
			switch process.Evidence.Outcome {
			case inference.OutcomeNoSubmission:
				if process.Evidence.Submission.RecordState != inference.RecordAbsent {
					t.Fatalf("%s missing result did not preserve its absence", phase)
				}
			case inference.OutcomeSchemaInvalid:
				if phase != "malformed" || process.Evidence.Submission.RecordState != inference.RecordValid || process.Evidence.Submission.AdmissionResult != inference.AdmissionSchemaInvalid {
					t.Fatal("schema failure did not belong to the injected malformed result")
				}
			default:
				t.Fatalf("%s did not reach its intended response boundary: %s", phase, process.Evidence.Outcome)
			}
			fmt.Printf("native_review_stock_result_fault=%s phase=%s outcome=%s scoped_attempts=1 observed_start=true accepted_result=false recovery_pending=true\n", client, phase, process.Evidence.Outcome)
		}
	}
}
