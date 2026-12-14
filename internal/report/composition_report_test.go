package report

import (
	"github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
	"strings"
	"testing"
)

func TestMissingV8FramingPortfolioMarksSectionSixUnavailable(t *testing.T) {
	f := newFixture()
	missing := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("0", 64), ByteLength: 32}
	output := f.blobs.put(map[string]any{"output_schema": "chorus-review.framing-output.v2", "framing_input_ref": f.frame, "selection_ref": f.selection, "configuration_ref": f.state.Configuration.Resolution.Content, "framing_strategy": "component_preserving_chorus", "portfolio_ref": missing})
	f.state.Steps = []run.StepState{{StepRef: "framing_portfolio", StageRef: "framing", Status: "completed", Outputs: []run.ArtifactRef{{ArtifactType: "chorus-review.framing-output.v2", Content: output}}}}
	snapshot := Snapshot{State: f.state, Blobs: f.blobs}
	r := renderer{snapshot: snapshot, evidence: collectEvidence(snapshot)}
	if !r.evidence.isAvailable(output) {
		t.Fatal("the published Framing output wrapper must remain readable")
	}
	if state := r.sectionState(6); state != unavailable {
		t.Fatalf("missing required v8 portfolio labelled %s, want unavailable", state)
	}
	if r.evidence.items[blobKey(missing.BlobRef)] == nil {
		t.Fatal("reader did not index missing exact portfolio")
	}
}

func TestCorruptV8SelectedOptionsContentMarksSectionEightUnavailable(t *testing.T) {
	f := newFixture()
	frame := f.blobs.put(map[string]any{"options_frame_schema": "chorus-review.options-frame.v2", "units": []any{}})
	f.state.Steps = append(f.state.Steps, run.StepState{StepRef: "options_input", StageRef: "options", Status: "completed", Outputs: []run.ArtifactRef{{ArtifactType: "chorus-review.options-frame.v2", Content: frame}}})
	raw := f.blobs[frame.BlobRef]
	corrupt := append([]byte{}, raw...)
	corrupt[len(corrupt)-2] = 'x'
	f.blobs[frame.BlobRef] = corrupt
	snapshot := f.snapshot(f.state, false)
	index := collectEvidence(snapshot)
	r := renderer{snapshot: snapshot, evidence: index}
	if index.isAvailable(frame) || r.sectionState(8) != unavailable {
		t.Fatal("digest-mismatched but readable Options frame was presented as available")
	}
}
func TestMissingV8SelectedOptionsUnitMarksSectionEightUnavailable(t *testing.T) {
	f := newFixture()
	missing := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("f", 64), ByteLength: 51}
	frame := f.blobs.put(map[string]any{"options_frame_schema": "chorus-review.options-frame.v2", "framing_output_ref": f.frame, "units": []any{map[string]any{"unit_ref": "unit-001", "content_ref": missing, "source_ref": f.normalized, "origin": "operator_authored", "changes": []any{}}}})
	f.state.Steps = append(f.state.Steps, run.StepState{StepRef: "options_input", StageRef: "options", Status: "completed", Outputs: []run.ArtifactRef{{ArtifactType: "chorus-review.options-frame.v2", Content: frame}}})
	snapshot := f.snapshot(f.state, false)
	index := collectEvidence(snapshot)
	r := renderer{snapshot: snapshot, evidence: index}
	if !index.isAvailable(frame) || index.items[blobKey(missing.BlobRef)] == nil || r.sectionState(8) != unavailable {
		t.Fatalf("readable Options frame concealed missing selected unit: frame=%t missing=%t state=%s", index.isAvailable(frame), index.items[blobKey(missing.BlobRef)] != nil, r.sectionState(8))
	}
}

// A readable already-admitted artifact remains evidence even if a later
// domain validator would reject its content. Missing bytes are different:
// those are explicitly marked unavailable by the tests above.
func TestV8ReportPreservesExplicitEvidenceGaps(t *testing.T) {
	f := newFixture()
	f.state.Configuration.Resolution.ArtifactType = run.ConfigurationResolutionArtifactV8
	gap := map[string]any{"evidence_unavailable_reason": "record unavailable at observation"}
	brief := f.blobs.put(map[string]any{"implementation_brief_ref": "brief-1", "units": []any{}})
	report := f.blobs.put(map[string]any{"terminal_disposition": "completed_with_risk", "report": map[string]any{"obligations": []any{map[string]any{"obligation_ref": "ob-1", "outcome": "unperformed", "summary": "not checked", "evidence": gap}}, "original_risks": []any{map[string]any{"risk_ref": "risk-1", "exposure": "unknown", "evidence": gap}}, "new_risks": []any{map[string]any{"new_risk_ref": "risk-new", "exposure": "unknown", "evidence": gap}}}})
	f.state.Steps = append(f.state.Steps, run.StepState{StepRef: "option_choice", StageRef: "options", Status: "completed", Outputs: []run.ArtifactRef{{ArtifactType: "chorus-review.implementation-brief.v3", Content: brief}}}, run.StepState{StepRef: "implementation_report", StageRef: "options", Status: "completed", Outputs: []run.ArtifactRef{{ArtifactType: "chorus-review.implementation-report.v2", Content: report}}})
	result, e := renderProjection(f.snapshot(f.state, false))
	if e != nil {
		t.Fatal(e)
	}
	for _, needle := range []string{"Obligation", "Original risk", "New risk", "evidence unavailable", "Factual report", "record unavailable at observation"} {
		if !strings.Contains(string(result), needle) {
			t.Fatalf("factual evidence gap omitted %s", needle)
		}
	}
	if strings.Contains(string(result), "No unresolved or unavailable fact is recorded.") {
		t.Fatal("explicit report gap was erased from unresolved facts")
	}
}
func TestV8ReportPrefixDoesNotClaimCompletedFramingOutput(t *testing.T) {
	f := newFixture()
	f.state.Configuration.Resolution.ArtifactType = run.ConfigurationResolutionArtifactV8
	output := f.blobs.put(map[string]any{"output_schema": "chorus-review.framing-output.v2", "framing_strategy": "component_preserving_chorus"})
	f.state.Steps = append(f.state.Steps, run.StepState{StepRef: "framing_portfolio", StageRef: "framing", Status: "pending", Outputs: []run.ArtifactRef{{ArtifactType: "chorus-review.framing-output.v2", Content: output}}})
	result, e := renderProjection(f.snapshot(f.state, false))
	if e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(string(result), "stage completion pending") || strings.Contains(string(result), "Completed selected Framing output") {
		t.Fatal("published output prefix was incorrectly reported complete")
	}
}
func TestV8ReportObservesSemanticallyInvalidAdmittedValue(t *testing.T) {
	f := newFixture()
	f.state.Configuration.Resolution.ArtifactType = run.ConfigurationResolutionArtifactV8
	output := f.blobs.put(map[string]any{"output_schema": "chorus-review.framing-output.v2", "framing_input_ref": f.frame, "selection_ref": f.selection, "configuration_ref": f.state.Configuration.Resolution.Content, "framing_strategy": "invalid-selected-strategy", "portfolio_ref": f.frame})
	f.state.Steps = append(f.state.Steps, run.StepState{StepRef: "framing_portfolio", StageRef: "framing", Status: "completed", Outputs: []run.ArtifactRef{{ArtifactType: "chorus-review.framing-output.v2", Content: output}}})
	result, e := renderProjection(f.snapshot(f.state, false))
	if e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(string(result), "invalid-selected-strategy") || strings.Contains(string(result), "unavailable evidence") {
		t.Fatalf("reader discarded already-admitted readable bytes because of later semantic expectations")
	}
}

func TestV8ReportNamesSelectedStagesAndNoBuildPrecisely(t *testing.T) {
	f := newFixture()
	f.state.Configuration.Resolution.ArtifactType = run.ConfigurationResolutionArtifactV8
	input := f.blobs.put(map[string]any{"framing_input_schema": "chorus-review.framing-input.v2", "review_context_ref": f.normalized, "findings": []any{}, "review_bundle_ref": f.frame})
	output := f.blobs.put(map[string]any{"output_schema": "chorus-review.framing-output.v2", "framing_input_ref": input, "selection_ref": f.selection, "configuration_ref": f.state.Configuration.Resolution.Content, "framing_strategy": "component_preserving_chorus", "portfolio_ref": f.frame})
	frame := f.blobs.put(map[string]any{"options_frame_schema": "chorus-review.options-frame.v2", "framing_output_ref": output, "units": []any{}})
	f.state.Steps = append(f.state.Steps, run.StepState{StepRef: "framing_input", StageRef: "framing", Status: "completed", Outputs: []run.ArtifactRef{{ArtifactType: "chorus-review.framing-input.v2", Content: input}}}, run.StepState{StepRef: "framing_portfolio", StageRef: "framing", Status: "completed", Outputs: []run.ArtifactRef{{ArtifactType: "chorus-review.framing-output.v2", Content: output}}}, run.StepState{StepRef: "options_input", StageRef: "options", Status: "completed", Outputs: []run.ArtifactRef{{ArtifactType: "chorus-review.options-frame.v2", Content: frame}}})
	current := f.snapshot(f.state, false)
	current.StepOutcomes = map[string]string{"framing_portfolio": "completed", "options_input": "no_build"}
	outputReport, e := renderProjection(current)
	if e != nil {
		t.Fatal(e)
	}
	text := string(outputReport)
	for _, want := range []string{"Selected Framing input:", "Completed selected Framing output:", "Selected Options frame:", "authorized no build", "## 5.", "## 6.", "## 8."} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing v8 report fact %q", want)
		}
	}
	if strings.Contains(text, "Review context unrecorded") || strings.Contains(text, "selection unrecorded") || strings.Contains(text, "Framing input unrecorded") {
		t.Fatal("valid captured content reference was rendered as unrecorded")
	}
	if strings.Contains(text, "No grouping or member selection has run.") || strings.Contains(text, "No options or operator choice exists.") {
		t.Fatal("fresh v8 report fell back to native-era no-run labels")
	}
}
