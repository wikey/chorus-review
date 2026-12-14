package decision

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
)

type Status string
type Decision string

const (
	Pass           Status   = "pass"
	Fail           Status   = "fail"
	NotRun         Status   = "not_run"
	GoAccept       Decision = "go_accept"
	PythonFallback Decision = "python_fallback"
)

type CheckResult struct {
	ID       string   `json:"id"`
	Status   Status   `json:"status"`
	Evidence []string `json:"evidence"`
	Detail   string   `json:"detail"`
}
type StructuredOutput struct {
	Attempts        int `json:"attempts"`
	StrictSuccesses int `json:"strict_successes"`
}
type DocumentationRatio struct {
	PlanningTrackedTextLines int `json:"planning_tracked_text_lines"`
	RewriteTrackedTextLines  int `json:"rewrite_tracked_text_lines"`
}
type ProjectionRow struct {
	Baseline       int            `json:"baseline"`
	ProxyTargets   map[string]int `json:"proxy_targets"`
	Measured       map[string]int `json:"measured"`
	Ratio          float64        `json:"ratio"`
	ProjectedLines int            `json:"projected_lines"`
}
type FullProjection struct {
	Total      int                      `json:"total"`
	Components map[string]ProjectionRow `json:"components"`
}
type Economics struct {
	MaintenanceHorizonYears            int `json:"maintenance_horizon_years"`
	ExpectedSavingsEngineerDaysPerYear int `json:"expected_savings_engineer_days_per_year"`
}
type Evidence struct {
	SchemaVersion        int                `json:"schema_version"`
	Scope                string             `json:"scope"`
	ActiveEngineerHours  float64            `json:"active_engineer_hours"`
	ElapsedEngineerDays  float64            `json:"elapsed_engineer_days"`
	ActiveTimeBySlice    map[string]float64 `json:"active_time_by_slice"`
	MeasuredLOC          map[string]int     `json:"measured_loc"`
	AssetLOC             map[string]int     `json:"asset_loc"`
	DirectDependencies   []string           `json:"direct_dependencies"`
	StructuredOutput     StructuredOutput   `json:"structured_output"`
	Checks               []CheckResult      `json:"checks"`
	DocumentationRatio   DocumentationRatio `json:"documentation_ratio"`
	FullProjection       FullProjection     `json:"full_projection"`
	Environment          map[string]string  `json:"environment"`
	EconomicsInputSHA256 string             `json:"economics_input_sha256"`
	Economics            Economics          `json:"economics"`
}
type Fallback struct {
	Constraints []string `json:"constraints"`
}
type Report struct {
	Evidence
	Decision         Decision `json:"decision"`
	RejectionReasons []string `json:"rejection_reasons"`
	PythonFallback   Fallback `json:"python_fallback"`
}

var checkIDs = []string{"strict_yaml", "polymorphic_schema", "canonical_envelope", "executor_failure_matrix", "live_claude_journey", "structured_output_matrix", "normalization_vectors", "atomic_failure_matrix", "cache_byte_equality", "cli_transcripts", "listen_read_only", "fork_source_unchanged", "go_test", "go_race", "go_vet", "linux_amd64_cgo0", "linux_arm64_cgo0", "carbon_state_cli_smoke", "spike_loc", "slice_loc", "dependency_ceiling", "active_time", "full_projection", "component_projection", "documentation_ratio", "spike_scope", "no_production_hybrid", "refusal_rule_scan", "economics"}
var componentIDs = []string{"config_and_catalogs", "executor_and_process_protocol", "blob_cache_spine_log_store", "runner_and_review_fanout", "normalization_grounding_anchoring_atomizer", "framing_ballot_and_deterministic_diff", "steelman_generation_and_cross_evaluation", "goal_contract_and_adapters", "operator_loop", "cli_plumbing", "progress_report_presentation", "terminal_and_disposition_matrix", "evaluation_gate_specific_code"}
var baselines = []int{360, 520, 660, 610, 700, 380, 820, 300, 680, 260, 520, 200, 480}
var fallback = []string{"CPython 3.13 or 3.14; standard library first; one process/file-native application", "No LangGraph, Pydantic, Click/Typer, ORM, provider SDK, DI/plugin framework, or runtime Go/TypeScript sidecar", "Only PyYAML and jsonschema direct dependencies; no JSON salvage; any later repair-library proposal requires separate evidence-backed planning", "Frozen dataclasses, TypedDict, Literal, and strict mypy or Pyright", "Direct argv subprocess groups with bounded TERM/KILL and exact observations", "Same-directory write, file sync, rename, and directory sync; numbered events; exact-byte cache; one OS writer lock", "The 6,800 source, 850 component, refusal, keep-list, corpus, and usage gates remain"}

func RequiredCheckIDs() []string { return append([]string(nil), checkIDs...) }
func DecodeEvidence(b []byte) (Evidence, error) {
	var in Evidence
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&in); err != nil {
		return in, err
	}
	if err := d.Decode(&struct{}{}); err != io.EOF {
		return in, fmt.Errorf("trailing data")
	}
	return in, nil
}
func Evaluate(in Evidence) (Report, error) {
	r := Report{Evidence: in, Decision: GoAccept, RejectionReasons: []string{}, PythonFallback: Fallback{Constraints: append([]string(nil), fallback...)}}
	if in.SchemaVersion != 1 || in.Scope != "go-composition-decision-spike" {
		return r, fmt.Errorf("unsupported decision evidence")
	}
	add := func(s string) { r.RejectionReasons = append(r.RejectionReasons, s) }
	supplied := map[string]CheckResult{}
	for _, c := range in.Checks {
		if _, ok := supplied[c.ID]; ok {
			return r, fmt.Errorf("duplicate check %s", c.ID)
		}
		supplied[c.ID] = c
	}
	r.Checks = nil
	for _, id := range checkIDs {
		c, ok := supplied[id]
		if !ok {
			c = CheckResult{ID: id, Status: NotRun, Evidence: []string{}, Detail: "missing"}
		}
		if c.Status != Pass && c.Status != Fail && c.Status != NotRun {
			return r, fmt.Errorf("invalid check %s/%s", id, c.Status)
		}
		if c.Status != Pass {
			add("check " + id + ": " + string(c.Status))
		} else if len(c.Evidence) == 0 {
			add("check " + id + ": missing evidence")
		}
		r.Checks = append(r.Checks, c)
		delete(supplied, id)
	}
	if len(supplied) != 0 {
		return r, fmt.Errorf("unknown required check")
	}
	limits := []struct {
		name     string
		got, max int
	}{{"executor LoC", in.MeasuredLOC["executor"], 225}, {"store LoC", in.MeasuredLOC["store"], 270}, {"normalization LoC", in.MeasuredLOC["normalization"], 300}, {"composition LoC", in.MeasuredLOC["composition"], 405}, {"total LoC", in.MeasuredLOC["total"], 1200}, {"direct dependencies", len(in.DirectDependencies), 3}, {"projection total", in.FullProjection.Total, 6800}}
	for _, x := range limits {
		if x.got <= 0 || x.got > x.max {
			add(fmt.Sprintf("%s %d outside 1..%d", x.name, x.got, x.max))
		}
	}
	locSum := in.MeasuredLOC["executor"] + in.MeasuredLOC["store"] + in.MeasuredLOC["normalization"] + in.MeasuredLOC["composition"]
	if locSum != in.MeasuredLOC["total"] {
		add("total LoC does not equal slice sum")
	}
	sliceDays := 0.0
	for _, days := range in.ActiveTimeBySlice {
		sliceDays += days
	}
	if in.ActiveEngineerHours <= 0 || in.ActiveEngineerHours > 48 || in.ElapsedEngineerDays <= 0 || in.ElapsedEngineerDays > 6 || len(in.ActiveTimeBySlice) == 0 || math.Abs(in.ElapsedEngineerDays-in.ActiveEngineerHours/8) > .000001 || math.Abs(sliceDays-in.ElapsedEngineerDays) > .000001 {
		add("active work evidence is missing, inconsistent, or exceeds six engineer days")
	}
	if in.StructuredOutput.Attempts != 20 || in.StructuredOutput.StrictSuccesses < 19 || in.StructuredOutput.StrictSuccesses > 20 {
		add("structured output requires 20 attempts and 19-20 strict successes")
	}
	if in.DocumentationRatio.PlanningTrackedTextLines <= 0 || in.DocumentationRatio.RewriteTrackedTextLines <= 0 || in.DocumentationRatio.PlanningTrackedTextLines > in.DocumentationRatio.RewriteTrackedTextLines {
		add("documentation ratio is missing or planning exceeds rewrite")
	}
	if len(in.FullProjection.Components) != len(componentIDs) {
		add("projection does not contain 13 fixed components")
	}
	sum := 0
	for i, id := range componentIDs {
		row, ok := in.FullProjection.Components[id]
		if ok {
			sum += row.ProjectedLines
		}
		if !ok || row.Baseline != baselines[i] || row.ProjectedLines < row.Baseline || row.ProjectedLines > 850 || row.Ratio < 1 {
			add("component " + id + " is missing or outside its frozen bounds")
		}
	}
	if sum != in.FullProjection.Total {
		add("projection total does not equal component sum")
	}
	if len(in.AssetLOC) == 0 || len(in.Environment) == 0 {
		add("asset or environment evidence is missing")
	}
	if in.EconomicsInputSHA256 != "sha256:dea724865b797b9e86511b5a773a2728f0105ff87977d0d86f9b1adb52757a0d" || in.Economics.MaintenanceHorizonYears < 2 || in.Economics.ExpectedSavingsEngineerDaysPerYear < 5 {
		add("economics digest or values fail the fixed minimum")
	}
	if len(r.RejectionReasons) != 0 {
		r.Decision = PythonFallback
	}
	return r, nil
}
func RenderJSON(r Report) ([]byte, error) {
	b, err := json.MarshalIndent(r, "", "  ")
	return append(b, '\n'), err
}
func RenderMarkdown(r Report) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Go Language Decision\n\nDecision: %s\n\n## Checks\n", r.Decision)
	for _, c := range r.Checks {
		fmt.Fprintf(&b, "- %s: %s\n", c.ID, c.Status)
	}
	b.WriteString("\n## Rejection Reasons\n")
	if len(r.RejectionReasons) == 0 {
		b.WriteString("- none\n")
	} else {
		for _, s := range r.RejectionReasons {
			fmt.Fprintf(&b, "- %s\n", s)
		}
	}
	b.WriteString("\n## Fixed Python Fallback\n")
	for _, s := range fallback {
		fmt.Fprintf(&b, "- %s\n", s)
	}
	return b.String()
}
func WriteReports(input, jsonOut, markdownOut string) (Report, error) {
	b, err := os.ReadFile(input)
	if err != nil {
		return Report{}, err
	}
	in, err := DecodeEvidence(b)
	if err != nil {
		return Report{}, err
	}
	r, err := Evaluate(in)
	if err != nil {
		return r, err
	}
	j, err := RenderJSON(r)
	if err != nil {
		return r, err
	}
	for _, p := range []string{jsonOut, markdownOut} {
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			return r, err
		}
	}
	if err := os.WriteFile(jsonOut, j, 0644); err != nil {
		return r, err
	}
	return r, os.WriteFile(markdownOut, []byte(RenderMarkdown(r)), 0644)
}
