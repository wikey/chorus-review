package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/wikey/chorus-review/internal/report"
	runpkg "github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
)

const reportPublishFailedCode = "report_publish_failed"

// renderReport adapts one exact store snapshot to the read-only twelve-section
// renderer. It is the only place executable command flow meets the report
// package; internal/run never imports it.
func renderReport(input store.ReportInput) ([]byte, error) {
	admitted, err := runpkg.ReadReducedRunLogV2(input.Blobs, input.RunDir)
	if err != nil {
		return nil, runpkg.ClassifyMissingRunLogV2(input.Blobs, input.RunDir, err)
	}
	state := runpkg.StateFromReducedRunLogV2(admitted.State)
	logBytes, err := os.ReadFile(filepath.Join(input.RunDir, store.RunLogV2Name))
	if err != nil {
		return nil, err
	}
	log := make([]store.LogEntry, 0, len(admitted.Entries))
	outcomes := make(map[string]string, len(admitted.State.Steps))
	results := make(map[string]store.ContentRef, len(admitted.State.Steps))
	for name, step := range admitted.State.Steps {
		if step.Result != nil {
			results[name] = *step.Result
		}
		if step.Outcome != "" {
			outcomes[name] = step.Outcome
		}
	}
	for _, entry := range admitted.Entries {
		log = append(log, store.LogEntry{Sequence: entry.Sequence, Kind: entry.Kind, Refs: entry.Refs})
	}
	return report.Render(report.Snapshot{RunDir: input.RunDir, State: state, LogBytes: logBytes, Log: log, LogDamage: admitted.FirstUnreadable, LogIsV2: true, Identity: admitted.Identity, StepOutcomes: outcomes, StepResults: results, Blobs: input.Blobs})
}

// publishReport runs after sing or a valid cue reaches an attached return
// boundary and the runner has released its writer. Success attaches the
// absolute report locator. Failure after a normal state commit yields the
// exact report_publish_failed variant with observed locators/status retained;
// during an interrupt it is diagnostic only and the exit code stays 130.
func publishReport(result runpkg.SingResult, stderr io.Writer) runpkg.SingResult {
	if result.Run == nil {
		return result
	}
	path, err := store.PublishLogReport(*result.Run, renderReport)
	if err != nil {
		fmt.Fprintf(stderr, "%s: report publication failed: %v\n", result.Command, err)
		result.Report = nil
		if result.Interrupted {
			return result
		}
		result.Outcome = "failed"
		result.FailureCode = stringPointer(reportPublishFailedCode)
		if result.Status == nil || *result.Status != "awaiting_input" {
			result.PendingInteraction = nil
		}
		return result
	}
	result.Report = &path
	return result
}

func stringPointer(value string) *string { return &value }
