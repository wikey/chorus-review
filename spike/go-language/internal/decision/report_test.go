package decision

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func passingEvidence(t *testing.T) Evidence {
	t.Helper()
	b, err := os.ReadFile("../../testdata/decision/early-rejection-template.json")
	if err != nil {
		t.Fatal(err)
	}
	var in Evidence
	if err := json.Unmarshal(b, &in); err != nil {
		t.Fatal(err)
	}
	for i := range in.Checks {
		in.Checks[i].Status = Pass
		in.Checks[i].Evidence = []string{"evidence/checks/" + in.Checks[i].ID}
	}
	in.ActiveEngineerHours = 40
	in.ElapsedEngineerDays = 5
	in.ActiveTimeBySlice = map[string]float64{"foundation": .4, "executor": .9, "store": 1, "normalization": 1.1, "composition": 1.1, "verification": .5}
	in.MeasuredLOC = map[string]int{"executor": 225, "store": 270, "normalization": 300, "composition": 405, "total": 1200}
	in.StructuredOutput.Attempts = 20
	in.StructuredOutput.StrictSuccesses = 19
	in.DocumentationRatio.PlanningTrackedTextLines = 3913
	in.DocumentationRatio.RewriteTrackedTextLines = 4276
	in.Environment = map[string]string{"go": "go1.26.2"}
	in.AssetLOC = map[string]int{"fixtures": 1}
	return in
}

func TestAllPassChoosesGoAndRenderersAgree(t *testing.T) {
	report, err := Evaluate(passingEvidence(t))
	if err != nil {
		t.Fatal(err)
	}
	if report.Decision != GoAccept || len(report.RejectionReasons) != 0 {
		t.Fatalf("unexpected report: %#v", report)
	}
	jsonBytes, err := RenderJSON(report)
	if err != nil {
		t.Fatal(err)
	}
	markdown := RenderMarkdown(report)
	if !strings.Contains(string(jsonBytes), `"decision": "go_accept"`) || !strings.Contains(markdown, "Decision: go_accept") {
		t.Fatalf("renderers disagree:\n%s\n%s", jsonBytes, markdown)
	}
	if !strings.Contains(markdown, "CPython 3.13 or 3.14") {
		t.Fatal("fixed Python fallback constraints missing")
	}
	for _, reason := range report.RejectionReasons {
		if !strings.Contains(string(jsonBytes), reason) || !strings.Contains(markdown, reason) {
			t.Fatalf("reason %q missing from a renderer", reason)
		}
	}
}

func TestEveryCheckFailsClosed(t *testing.T) {
	for _, status := range []Status{Fail, NotRun} {
		base := passingEvidence(t)
		for i := range base.Checks {
			in := passingEvidence(t)
			in.Checks[i].Status = status
			report, err := Evaluate(in)
			if err != nil {
				t.Fatalf("%s/%s: %v", in.Checks[i].ID, status, err)
			}
			if report.Decision != PythonFallback || len(report.RejectionReasons) == 0 {
				t.Fatalf("%s/%s did not fail closed", in.Checks[i].ID, status)
			}
		}
	}
}

func TestHardThresholdsFailClosed(t *testing.T) {
	tests := map[string]func(*Evidence){
		"executor_loc":      func(e *Evidence) { e.MeasuredLOC["executor"] = 226; e.MeasuredLOC["total"]++ },
		"store_loc":         func(e *Evidence) { e.MeasuredLOC["store"] = 271; e.MeasuredLOC["total"]++ },
		"normalization_loc": func(e *Evidence) { e.MeasuredLOC["normalization"] = 301; e.MeasuredLOC["total"]++ },
		"composition_loc":   func(e *Evidence) { e.MeasuredLOC["composition"] = 406; e.MeasuredLOC["total"]++ },
		"total_loc":         func(e *Evidence) { e.MeasuredLOC["total"] = 1201 },
		"dependencies":      func(e *Evidence) { e.DirectDependencies = append(e.DirectDependencies, "fourth") },
		"active_time":       func(e *Evidence) { e.ActiveEngineerHours = 48.01; e.ElapsedEngineerDays = 6.001 },
		"live_attempts":     func(e *Evidence) { e.StructuredOutput.Attempts = 19 },
		"strict_successes":  func(e *Evidence) { e.StructuredOutput.StrictSuccesses = 18 },
		"documentation":     func(e *Evidence) { e.DocumentationRatio.PlanningTrackedTextLines = 4277 },
		"full_projection":   func(e *Evidence) { e.FullProjection.Total = 6801 },
		"component": func(e *Evidence) {
			row := e.FullProjection.Components["executor_and_process_protocol"]
			row.ProjectedLines = 851
			e.FullProjection.Components["executor_and_process_protocol"] = row
		},
		"maintenance": func(e *Evidence) { e.Economics.MaintenanceHorizonYears = 1 },
		"savings":     func(e *Evidence) { e.Economics.ExpectedSavingsEngineerDaysPerYear = 4 },
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			in := passingEvidence(t)
			mutate(&in)
			report, err := Evaluate(in)
			if err != nil {
				t.Fatal(err)
			}
			if report.Decision != PythonFallback || len(report.RejectionReasons) == 0 {
				t.Fatalf("threshold did not reject: %#v", report)
			}
		})
	}
}

func TestInventoryAndInputAreClosed(t *testing.T) {
	in := passingEvidence(t)
	in.Checks = append(in.Checks, CheckResult{ID: "invented", Status: Pass})
	if _, err := Evaluate(in); err == nil {
		t.Fatal("unknown check accepted")
	}

	b, err := os.ReadFile("../../testdata/decision/early-rejection-template.json")
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	raw["decision"] = "go_accept"
	b, _ = json.Marshal(raw)
	if _, err := DecodeEvidence(b); err == nil {
		t.Fatal("preselected verdict accepted")
	}

	got := RequiredCheckIDs()
	if len(got) != 29 || !reflect.DeepEqual(got, RequiredCheckIDs()) {
		t.Fatalf("unstable inventory: %v", got)
	}
}

func TestMissingEvidenceFailsClosed(t *testing.T) {
	tests := map[string]func(*Evidence){
		"check":          func(e *Evidence) { e.Checks[0].Evidence = nil },
		"required_check": func(e *Evidence) { e.Checks = e.Checks[1:] },
		"loc":            func(e *Evidence) { delete(e.MeasuredLOC, "executor") },
		"asset":          func(e *Evidence) { e.AssetLOC = nil },
		"environment":    func(e *Evidence) { e.Environment = nil },
		"projection_row": func(e *Evidence) { delete(e.FullProjection.Components, "config_and_catalogs") },
		"projection_sum": func(e *Evidence) { e.FullProjection.Total-- },
		"economics_hash": func(e *Evidence) { e.EconomicsInputSHA256 = "sha256:changed" },
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			in := passingEvidence(t)
			mutate(&in)
			r, err := Evaluate(in)
			if err != nil {
				t.Fatal(err)
			}
			if r.Decision != PythonFallback {
				t.Fatalf("missing evidence selected %s", r.Decision)
			}
		})
	}
}

func TestRejectedComponentsStillParticipateInProjectionSum(t *testing.T) {
	in := passingEvidence(t)
	for id, projected := range map[string]int{
		"operator_loop":                 898,
		"cli_plumbing":                  344,
		"evaluation_gate_specific_code": 1728,
	} {
		row := in.FullProjection.Components[id]
		row.ProjectedLines = projected
		row.Ratio = float64(projected) / float64(row.Baseline)
		in.FullProjection.Components[id] = row
	}
	in.FullProjection.Total = 8040
	report, err := Evaluate(in)
	if err != nil {
		t.Fatal(err)
	}
	if report.Decision != PythonFallback {
		t.Fatal("failed projection selected Go")
	}
	for _, reason := range report.RejectionReasons {
		if strings.Contains(reason, "does not equal component sum") {
			t.Fatalf("truthful failed rows were excluded from sum: %q", reason)
		}
	}
}

func TestWriteReportsUsesExactRequestedPaths(t *testing.T) {
	in := passingEvidence(t)
	in.Checks[0].Status = Fail
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	inPath := filepath.Join(dir, "input.json")
	jsonPath := filepath.Join(dir, "nested", "decision.json")
	markdownPath := filepath.Join(dir, "nested", "decision.md")
	if err := os.WriteFile(inPath, b, 0600); err != nil {
		t.Fatal(err)
	}
	report, err := WriteReports(inPath, jsonPath, markdownPath)
	if err != nil {
		t.Fatal(err)
	}
	if report.Decision != PythonFallback {
		t.Fatal("failed check did not select Python")
	}
	for _, path := range []string{jsonPath, markdownPath} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("requested output missing: %s: %v", path, err)
		}
	}
}
