package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	runpkg "github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
)

var reportAnchors = []string{"identity-status", "inputs-configuration", "execution-summary", "findings", "grouping-selection", "framing", "plan-support", "options-choice", "implementation-disposition", "terminal", "unresolved", "evidence-index"}

func TestSingPublishesReportAtEveryBoundaryAndListenNeverRefreshesIt(t *testing.T) {
	root := t.TempDir()
	args := fixtureArgs(t, root, "review")
	var stdout, stderr bytes.Buffer
	if code := Run(context.Background(), append([]string{"sing"}, args...), &stdout, &stderr); code != 0 {
		t.Fatalf("sing code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	result := decodeResult(t, stdout.Bytes())
	if result["report"] != filepath.Join(result["run"].(string), "report.md") {
		t.Fatalf("report locator = %v", result["report"])
	}
	first := readReport(t, result["report"].(string))
	assertTwelveSections(t, first)
	info, err := os.Stat(result["report"].(string))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("report mode = %v, %v", info, err)
	}
	// S1 continuation cannot cross pending Review control and republishes the exact snapshot.
	stdout.Reset()
	if code := Run(context.Background(), []string{"sing", "--run", result["run"].(string)}, &stdout, &stderr); code != 0 {
		t.Fatalf("continue code=%d stderr=%q", code, stderr.String())
	}
	if again := readReport(t, result["report"].(string)); !bytes.Equal(first, again) {
		t.Fatal("pending continuation changed the report snapshot")
	}
	// listen is one-shot and read-only: it never creates or refreshes report.md.
	if err := os.Remove(result["report"].(string)); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	if code := Run(context.Background(), []string{"listen", result["run"].(string)}, &stdout, &stderr); code != 0 {
		t.Fatalf("listen code=%d stderr=%q", code, stderr.String())
	}
	if _, err := os.Stat(result["report"].(string)); !os.IsNotExist(err) {
		t.Fatalf("listen created report: %v", err)
	}
}

func TestReportPublishFailureKeepsCommittedStateAndEmitsExactVariant(t *testing.T) {
	root := t.TempDir()
	args := fixtureArgs(t, root, "malformed")
	var stdout, stderr bytes.Buffer
	if code := Run(context.Background(), append([]string{"sing"}, args...), &stdout, &stderr); code != 0 {
		t.Fatalf("sing code=%d stderr=%q", code, stderr.String())
	}
	initial := decodeResult(t, stdout.Bytes())
	runDir, reportPath := initial["run"].(string), initial["report"].(string)
	if initial["status"] != "awaiting_input" {
		t.Fatalf("initial = %v", initial)
	}
	// Make report replacement impossible without touching state/log publication.
	if err := os.Remove(reportPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(reportPath, 0o700); err != nil {
		t.Fatal(err)
	}
	stateBefore, _ := testProjectedStateBytes(runDir)
	stdout.Reset()
	stderr.Reset()
	code := Run(context.Background(), []string{"sing", "--run", runDir}, &stdout, &stderr)
	if code != 1 || !strings.Contains(stderr.String(), "report publication failed") {
		t.Fatalf("awaiting code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	validateCLIJSON(t, "../../schemas/command-result-v2.schema.json", stdout.Bytes())
	awaiting := decodeResult(t, stdout.Bytes())
	_, hasState := awaiting["state"]
	if awaiting["outcome"] != "failed" || awaiting["failure_code"] != "report_publish_failed" || awaiting["report"] != nil || awaiting["run"] != runDir || awaiting["status"] != "awaiting_input" || hasState || awaiting["log"] != filepath.Join(runDir, store.RunLogV2Name) || awaiting["pending_interaction"] != initial["pending_interaction"] {
		t.Fatalf("awaiting variant = %v", awaiting)
	}
	stateAfter, _ := testProjectedStateBytes(runDir)
	if !bytes.Equal(stateBefore, stateAfter) {
		t.Fatal("report failure changed committed state")
	}
	// Once replacement is possible again the same pending boundary publishes its current snapshot.
	if err := os.Remove(reportPath); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	if code := Run(context.Background(), []string{"sing", "--run", runDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("recovered code=%d stderr=%q", code, stderr.String())
	}
	if recovered := decodeResult(t, stdout.Bytes()); recovered["report"] != reportPath || recovered["status"] != "awaiting_input" {
		t.Fatalf("recovered = %v", recovered)
	}
	stateAfter, _ = testProjectedStateBytes(runDir)
	if !bytes.Equal(stateBefore, stateAfter) {
		t.Fatal("report recovery changed pending state")
	}
	assertTwelveSections(t, readReport(t, reportPath))
}

func TestInterruptedSingPublishesPartialReportWithoutResult(t *testing.T) {
	root := t.TempDir()
	args := fixtureArgs(t, root, "sleep")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var stdout, stderr bytes.Buffer
	if code := Run(ctx, append([]string{"sing"}, args...), &stdout, &stderr); code != 130 || stdout.Len() != 0 {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	runs, err := os.ReadDir(filepath.Join(root, "storage"))
	if err != nil || len(runs) != 1 {
		t.Fatalf("runs = %v, %v", runs, err)
	}
	report := readReport(t, filepath.Join(root, "storage", runs[0].Name(), "report.md"))
	assertTwelveSections(t, report)
	if !bytes.Contains(report, []byte("**Section state:** partial")) {
		t.Fatalf("interrupted report claims completeness:\n%s", report)
	}
}

func decodeResult(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var result map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(data), &result); err != nil {
		t.Fatalf("result %q: %v", data, err)
	}
	return result
}

func readReport(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func readState(t *testing.T, runDir string) runpkg.State {
	t.Helper()
	data, err := testProjectedStateBytes(runDir)
	if err != nil {
		t.Fatal(err)
	}
	state, err := runpkg.DecodeState(data)
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func assertTwelveSections(t *testing.T, report []byte) {
	t.Helper()
	if !bytes.HasPrefix(report, []byte("# Chorus Review Run Report\n")) || !bytes.HasSuffix(report, []byte("\n")) || bytes.Contains(report, []byte("\r")) {
		t.Fatalf("report framing:\n%s", report)
	}
	last := -1
	for _, anchor := range reportAnchors {
		pattern := regexp.MustCompile(`(?m)^<a id="` + regexp.QuoteMeta(anchor) + `"></a>$`)
		matches := pattern.FindAllIndex(report, -1)
		if len(matches) != 1 || matches[0][0] <= last {
			t.Fatalf("anchor %s occurrences=%d order broken", anchor, len(matches))
		}
		last = matches[0][0]
	}
	if got := bytes.Count(report, []byte("**Section state:** ")); got != 12 {
		t.Fatalf("section states = %d", got)
	}
}
