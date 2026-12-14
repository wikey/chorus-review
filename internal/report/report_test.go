package report

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/plansupport"
	"github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
)

type fakeBlobs map[string][]byte

func (f fakeBlobs) put(value any) store.ContentRef {
	data, ok := value.([]byte)
	if !ok {
		data, _ = json.Marshal(value)
	}
	sum := sha256.Sum256(data)
	ref := store.ContentRef{BlobRef: "sha256:" + hex.EncodeToString(sum[:]), ByteLength: int64(len(data))}
	f[ref.BlobRef] = data
	return ref
}
func (f fakeBlobs) ReadBlob(ref store.ContentRef) ([]byte, error) {
	data, ok := f[ref.BlobRef]
	if !ok || int64(len(data)) != ref.ByteLength {
		return nil, fmt.Errorf("unavailable")
	}
	return append([]byte{}, data...), nil
}
func (f fakeBlobs) ResolveBlob(ref string) ([]byte, store.ContentRef, error) {
	data, ok := f[ref]
	if !ok {
		return nil, store.ContentRef{}, fmt.Errorf("unavailable")
	}
	return append([]byte{}, data...), store.ContentRef{BlobRef: ref, ByteLength: int64(len(data))}, nil
}

func TestReportResolvesRunLocalStringRefWithoutRehashing(t *testing.T) {
	storage, _, err := store.OpenWriter(filepath.Join(t.TempDir(), "storage"))
	if err != nil {
		t.Fatal(err)
	}
	ref, err := storage.PutBlob([]byte("before"))
	if err != nil {
		t.Fatal(err)
	}
	path, err := storage.BlobPath(ref)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("after!"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, ok := resolveStringRef(ref.BlobRef, storage); !ok || got != ref {
		t.Fatalf("trusted run-local nested ref was rehashed: got=%+v ok=%t", got, ok)
	}
}

type fixture struct {
	blobs                                            fakeBlobs
	state                                            run.State
	normalized, grouping, selection, ballot          store.ContentRef
	framingRecord, frame, options, choice, brief     store.ContentRef
	matrix, terminal, reviewWait, frameWait, optWait store.ContentRef
}

func newFixture() fixture {
	f := fixture{blobs: fakeBlobs{}}
	catalog := f.blobs.put([]byte("catalog\n"))
	manifest := f.blobs.put([]byte("{}"))
	bundleBinding := f.blobs.put(map[string]any{"manifest_ref": map[string]any{"blob_ref": manifest.BlobRef, "byte_length": manifest.ByteLength}})
	resolution := f.blobs.put(map[string]any{"schema_version": 1})
	sourceMap := f.blobs.put([]byte("source_map_version: 2\n"))
	source := f.blobs.put([]byte("plan\n"))
	planSupport := f.blobs.put(map[string]any{
		"plan_support_schema": "chorus-review.plan-support.v1",
		"goal_contract":       map[string]any{"requirement": "required", "state": "present", "diagnostics": []any{}},
		"project_guidance":    map[string]any{"requirement": "optional", "state": "unrequested", "diagnostics": []any{}},
	})
	f.normalized = f.blobs.put(map[string]any{
		"normalized_schema": "chorus-review.normalized-findings.v1",
		"findings": []any{map[string]any{
			"stable_finding_ref": "finding-v1-" + strings.Repeat("a", 64), "lane": "defect",
			"canonicalized_fields": map[string]any{"severity": "high", "title": "Atomic publication", "concern": "State may precede blobs."},
			"source_positions":     []any{map[string]any{"role": "systems_architect", "finding_index": 0}}, "duplicate_positions": []any{},
			"grounding": []any{map[string]any{"evidence_index": 0, "status": "verbatim", "selected_source_ref": "plan", "line_start": 1, "line_end": 1, "diagnostics": []any{}}},
		}}, "failed_slots": []any{}, "diagnostics": []any{},
	})
	f.grouping = f.blobs.put(map[string]any{"grouping_schema": "chorus-review.grouping.v1", "units": []any{map[string]any{"unit_ref": "unit-000001"}}})
	f.selection = f.blobs.put(map[string]any{
		"selection_schema": "chorus-review.framing-selection.v1", "eligible": []any{"systems_architect", "radical_pragmatist", "qa_contracts_engineer"}, "excluded": []any{},
		"selected": []any{"systems_architect", "qa_contracts_engineer", "radical_pragmatist"},
		"steps":    []any{map[string]any{"selected_before": []any{}, "chosen": "systems_architect", "reason": "required", "nearest": map[string]any{}, "aggregate": map[string]any{}}}, "shortfall": false,
	})
	f.ballot = f.blobs.put(map[string]any{"role": "systems_architect", "positions": []any{}, "boundary_amendments": []any{}})
	f.framingRecord = f.blobs.put(map[string]any{"framing_record_schema": "chorus-review.framing-record.v1", "grouping_ref": f.grouping.BlobRef, "selection_ref": f.selection.BlobRef, "ballot_refs": []any{f.ballot.BlobRef}, "consensus": map[string]any{}, "contested": map[string]any{"unit-000001": []any{"build", "defer"}}})
	f.frame = f.blobs.put(map[string]any{"decision_frame_schema": "chorus-review.decision-frame.v1", "answer_ref": source.BlobRef, "framing_record_ref": f.framingRecord.BlobRef, "objective": "Implement safely.", "frame_groups": []any{map[string]any{"group_ref": "frame-group-000001", "disposition": "build"}}, "constraints": []any{}, "boundary_decisions": []any{}})
	f.options = f.blobs.put(map[string]any{"options_record_schema": "chorus-review.options-record.v1", "group_ref": "frame-group-000001", "candidates": []any{map[string]any{"candidate": map[string]any{"candidate_ref": "candidate-000001"}}}, "visible_candidate_refs": []any{"candidate-000001"}, "member_failures": []any{}})
	f.choice = f.blobs.put(map[string]any{"option_choice_schema": "chorus-review.option-choice.v1", "option_choice_ref": "option-choice-000001", "answer_ref": source.BlobRef, "group_ref": "frame-group-000001", "origin": "listed", "selected_candidate_refs": []any{"candidate-000001"}, "operator_authored_alternative": nil, "rationale": "Best fit."})
	f.brief = f.blobs.put(map[string]any{"implementation_brief_schema": "chorus-review.implementation-brief.v1", "implementation_brief_ref": "implementation-brief-000001", "decision_frame_ref": f.frame.BlobRef, "objective": "Implement safely.", "option_choice_refs": []any{"option-choice-000001"}, "elements": []any{map[string]any{"element_ref": "element-000001"}}, "context_refs": []any{source.BlobRef}})
	f.matrix = f.blobs.put(map[string]any{
		"disposition_matrix_schema": "chorus-review.disposition-matrix.v1", "implementation_brief_ref": "implementation-brief-000001", "implementation_brief": f.brief, "submission": source,
		"elements":              []any{map[string]any{"element_ref": "element-000001", "disposition": "partially_implemented", "citations": []any{}, "remaining_risks": []any{map[string]any{"risk_ref": "risk-000001", "statement": "Directory sync remains.", "citations": []any{}}}, "introduced_risks": []any{}}},
		"revised_artifact_refs": []any{}, "diff_refs": []any{}, "coverage": map[string]any{"expected_count": 1, "received_count": 1, "missing_element_refs": []any{}, "duplicate_element_refs": []any{}, "unknown_element_refs": []any{}, "complete": true},
	})
	f.terminal = f.blobs.put([]byte("terminal_response_schema: chorus-review.terminal-response.v1\ndisposition: completed_with_risk\nrationale: Directory sync remains.\naccepted_risk_refs: [risk-000001]\nevidence_refs: []\n"))
	f.reviewWait = f.interaction("review_resolution")
	f.frameWait = f.interaction("decision_frame")
	f.optWait = f.interaction("option_choice")
	f.state = run.State{
		StateSchema: run.StateSchemaV5, Run: run.RunState{RunID: "22222222-2222-4222-8222-222222222222", Revision: 4, Status: "running", Origin: run.Origin{Kind: "root"}, NextInteractionNumber: 2},
		Configuration: run.ConfigurationState{Catalogs: run.CatalogRefs{ReviewProfiles: catalog, TargetCatalog: catalog, Focuses: catalog, Prompts: catalog, RootConfiguration: catalog}, BundleBinding: run.ArtifactRef{ArtifactType: run.BundleBindingArtifactV1, Content: bundleBinding}, Resolution: run.ArtifactRef{ArtifactType: run.ConfigurationResolutionArtifactV6, Content: resolution}},
		SourcePackage: run.SourcePackage{ReviewBundleContent: sourceMap, SourceBaseDir: "/workspace", SourceRecords: []run.SourceRecord{{SourceRef: "plan", ArtifactRole: "plan", Selection: run.SourceSelection{Kind: "file", ConfiguredPath: "plan.md"}, ComputedReadPath: "/workspace/plan.md", Materialization: run.Materialization{State: "materialized", Content: &source, Diagnostics: []run.Diagnostic{}}}}},
		Steps:         []run.StepState{{StepRef: "review", StageRef: "review", Status: "completed", Inputs: []run.ArtifactRef{{ArtifactType: "chorus-review.plan-support.v1", Content: planSupport}}, Attempts: []run.ArtifactRef{}, Outputs: []run.ArtifactRef{{ArtifactType: "chorus-review.normalized-findings.v1", Content: f.normalized}}, Diagnostics: []run.ArtifactRef{}}},
	}
	return f
}

func (f fixture) interaction(label string) store.ContentRef {
	return f.blobs.put(map[string]any{"interaction_schema": "chorus-review.interaction-brief.v2", "label": map[string]any{"type": label, "number": 1}, "target": map[string]any{"interaction_ref": "interaction-000001"}, "stage_ref": "review", "facts": map[string]any{}})
}
func (f fixture) snapshot(state run.State, interrupted bool) Snapshot {
	kind := "state_replaced"
	if interrupted {
		kind = "process_interrupted"
	}
	log := []store.LogEntry{{LogSchema: "chorus-review.log-entry.v1", Sequence: 1, ObservedAt: "2026-08-18T00:00:00.000001Z", Kind: kind, Refs: []store.ContentRef{}, Facts: json.RawMessage(`{}`)}}
	line, _ := json.Marshal(log[0])
	return Snapshot{RunDir: "/storage/runs/22222222-2222-4222-8222-222222222222", State: state, StateBytes: []byte("state\n"), LogBytes: append(line, '\n'), Log: log, Blobs: f.blobs}
}
func TestSectionStateMatrix(t *testing.T) {
	f := newFixture()
	fresh := func() run.State { return cloneState(f.state) }
	framingComplete := run.StepState{StepRef: "framing", StageRef: "framing", Status: "completed", Inputs: []run.ArtifactRef{}, Attempts: []run.ArtifactRef{}, Outputs: []run.ArtifactRef{{ArtifactType: "chorus-review.grouping.v1", Content: f.grouping}, {ArtifactType: "chorus-review.framing-selection.v1", Content: f.selection}, {ArtifactType: "chorus-review.framing-ballot.v1", Content: f.ballot}, {ArtifactType: "chorus-review.framing-record.v1", Content: f.framingRecord}, {ArtifactType: "chorus-review.decision-frame.v1", Content: f.frame}}, Diagnostics: []run.ArtifactRef{}}
	optionsComplete := run.StepState{StepRef: "options", StageRef: "options", Status: "completed", Inputs: []run.ArtifactRef{}, Attempts: []run.ArtifactRef{}, Outputs: []run.ArtifactRef{{ArtifactType: "chorus-review.options-record.v1", Content: f.options}, {ArtifactType: "chorus-review.option-choice.v1", Content: f.choice}, {ArtifactType: "chorus-review.implementation-brief.v1", Content: f.brief}}, Diagnostics: []run.ArtifactRef{}}

	cases := []struct {
		name, want  string
		state       run.State
		interrupted bool
	}{
		{"post-review", "complete,complete,partial,complete,not_run,not_run,complete,not_run,not_run,not_run,complete,partial", fresh(), false},
		{"review-wait", "complete,complete,partial,partial,not_run,not_run,complete,not_run,not_run,not_run,complete,partial", func() run.State {
			s := fresh()
			s.Run.Status = "awaiting_input"
			s.Steps[0].Status = "awaiting_input"
			s.PendingInteraction = &run.PendingInteraction{InteractionRef: "interaction-000001", Brief: f.reviewWait}
			return s
		}(), false},
		{"frame-wait", "complete,complete,partial,complete,complete,partial,complete,not_run,not_run,not_run,complete,partial", func() run.State {
			s := fresh()
			s.Run.Status = "awaiting_input"
			fr := framingComplete
			fr.Status = "awaiting_input"
			fr.Outputs = fr.Outputs[:4]
			s.Steps = append(s.Steps, fr)
			s.PendingInteraction = &run.PendingInteraction{InteractionRef: "interaction-000001", Brief: f.frameWait}
			return s
		}(), false},
		{"option-wait", "complete,complete,partial,complete,complete,complete,complete,partial,not_run,not_run,complete,partial", func() run.State {
			s := fresh()
			s.Run.Status = "awaiting_input"
			op := optionsComplete
			op.Status = "awaiting_input"
			op.Outputs = op.Outputs[:1]
			s.Steps = append(s.Steps, framingComplete, op)
			s.PendingInteraction = &run.PendingInteraction{InteractionRef: "interaction-000001", Brief: f.optWait}
			return s
		}(), false},
		{"options-interrupt", "complete,complete,partial,complete,complete,complete,complete,partial,not_run,not_run,complete,partial", func() run.State {
			s := fresh()
			op := optionsComplete
			op.Status = "running"
			op.Outputs = op.Outputs[:1]
			s.Steps = append(s.Steps, framingComplete, op)
			return s
		}(), true},
		{"failed-ballot", "complete,complete,complete,complete,complete,partial,complete,not_run,not_run,not_run,complete,complete", func() run.State {
			s := fresh()
			s.Run.Status = "failed"
			fr := framingComplete
			fr.Status = "failed"
			fr.Outputs = fr.Outputs[:3]
			s.Steps = append(s.Steps, fr)
			return s
		}(), false},
		{"brief", "complete,complete,partial,complete,complete,complete,complete,complete,partial,not_run,complete,partial", func() run.State { s := fresh(); s.Steps = append(s.Steps, framingComplete, optionsComplete); return s }(), false},
		{"terminal", "complete,complete,complete,complete,complete,complete,complete,complete,complete,complete,complete,complete", func() run.State {
			s := fresh()
			s.Run.Status = "terminal"
			s.Steps = append(s.Steps, framingComplete, optionsComplete, run.StepState{StepRef: "implementation-disposition", StageRef: "evidence", Status: "completed", Inputs: []run.ArtifactRef{}, Attempts: []run.ArtifactRef{}, Outputs: []run.ArtifactRef{{ArtifactType: "chorus-review.disposition-matrix.v1", Content: f.matrix}}, Diagnostics: []run.ArtifactRef{}})
			s.Terminal = &run.ArtifactRef{ArtifactType: "chorus-review.terminal-response.v1", Content: f.terminal}
			return s
		}(), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data, err := renderProjection(f.snapshot(tc.state, tc.interrupted))
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Join(sectionStates(string(data)), ","); got != tc.want {
				t.Fatalf("states=%s\nwant=%s\n%s", got, tc.want, data)
			}
		})
	}
}

func TestOmittedAndIncompleteDispositionStates(t *testing.T) {
	f := newFixture()
	omitted := cloneState(f.state)
	omitted.Steps = append(omitted.Steps, run.StepState{StepRef: "framing", StageRef: "framing", Status: "omitted", Inputs: []run.ArtifactRef{}, Attempts: []run.ArtifactRef{}, Outputs: []run.ArtifactRef{}, Diagnostics: []run.ArtifactRef{}})
	data, err := renderProjection(f.snapshot(omitted, false))
	if err != nil || sectionStates(string(data))[4] != notApplicable || sectionStates(string(data))[5] != notApplicable {
		t.Fatalf("omitted state: %v\n%s", err, data)
	}
	incomplete := cloneState(f.state)
	matrix := f.blobs.put(map[string]any{"disposition_matrix_schema": "chorus-review.disposition-matrix.v1", "implementation_brief_ref": "implementation-brief-000001", "implementation_brief": f.brief, "submission": f.brief, "elements": []any{}, "coverage": map[string]any{"expected_count": 1, "received_count": 0, "missing_element_refs": []any{"element-000001"}, "duplicate_element_refs": []any{}, "unknown_element_refs": []any{}, "complete": false}})
	incomplete.Steps = append(incomplete.Steps, run.StepState{StepRef: "options", StageRef: "options", Status: "completed", Inputs: []run.ArtifactRef{}, Attempts: []run.ArtifactRef{}, Outputs: []run.ArtifactRef{{ArtifactType: "chorus-review.implementation-brief.v1", Content: f.brief}}, Diagnostics: []run.ArtifactRef{}}, run.StepState{StepRef: "implementation-disposition", StageRef: "evidence", Status: "awaiting_input", Inputs: []run.ArtifactRef{}, Attempts: []run.ArtifactRef{}, Outputs: []run.ArtifactRef{{ArtifactType: "chorus-review.disposition-matrix.v1", Content: matrix}}, Diagnostics: []run.ArtifactRef{}})
	incomplete.Run.Status = "awaiting_input"
	incomplete.PendingInteraction = &run.PendingInteraction{InteractionRef: "interaction-000001", Brief: f.interaction("terminal")}
	data, err = renderProjection(f.snapshot(incomplete, false))
	states := sectionStates(string(data))
	if err != nil || states[8] != partial || states[9] != partial || !strings.Contains(string(data), "element-000001") {
		t.Fatalf("incomplete disposition: %v %v\n%s", err, states, data)
	}
}

func TestReportAnchorsOrdinalsLinksAndDeterminism(t *testing.T) {
	f := newFixture()
	first, err := renderProjection(f.snapshot(f.state, false))
	if err != nil {
		t.Fatal(err)
	}
	second, err := renderProjection(f.snapshot(f.state, false))
	if err != nil || !bytes.Equal(first, second) {
		t.Fatalf("nondeterministic: %v", err)
	}
	last := -1
	for _, section := range sections {
		needle := `<a id="` + section.anchor + `"></a>`
		if strings.Count(string(first), needle) != 1 || strings.Index(string(first), needle) <= last {
			t.Fatalf("anchor %s missing, repeated, or unordered", section.anchor)
		}
		last = strings.Index(string(first), needle)
	}
	if !strings.Contains(string(first), `<a id="evidence-e-000001"></a>`) || strings.Contains(string(first), "](/storage/") {
		t.Fatalf("ordinal or relative-link failure\n%s", first)
	}
	for _, line := range strings.Split(string(first), "\n") {
		if strings.Contains(line, "- Open: [blob]") && !strings.Contains(line, "(blobs/sha256/") {
			t.Fatalf("nonrelative blob link: %s", line)
		}
	}
}

func TestUnavailableAndHostileEvidenceStayIsolated(t *testing.T) {
	f := newFixture()
	state := f.state
	missing := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("f", 64), ByteLength: 12}
	state.Steps[0].Outputs[0].Content = missing
	hashLike := "sha256:" + strings.Repeat("e", 64)
	state.Steps[0].Diagnostics = append(state.Steps[0].Diagnostics, run.ArtifactRef{ArtifactType: "evil\n## injected<a id=\"owned\"></a>", Content: f.blobs.put([]byte(hashLike))})
	data, err := renderProjection(f.snapshot(state, false))
	if err != nil {
		t.Fatal(err)
	}
	states := sectionStates(string(data))
	if states[3] != unavailable || states[11] != unavailable {
		t.Fatalf("unavailable not isolated: %v", states)
	}
	if strings.Contains(string(data), "\n## injected") || strings.Contains(string(data), `id="owned"`) || strings.Contains(string(data), "sha256/ee/"+strings.Repeat("e", 62)) {
		t.Fatalf("hostile or opaque evidence injected structure/ref\n%s", data)
	}
}

func cloneState(state run.State) run.State {
	data, _ := json.Marshal(state)
	var out run.State
	_ = json.Unmarshal(data, &out)
	return out
}

func sectionStates(report string) []string {
	out := []string{}
	for _, line := range strings.Split(report, "\n") {
		if strings.HasPrefix(line, "**Section state:** ") {
			out = append(out, strings.TrimPrefix(line, "**Section state:** "))
		}
	}
	return out
}

func TestRegistryFollowsOnlyDeclaredTypedReferences(t *testing.T) {
	f := newFixture()
	state := f.state
	unrelated := f.blobs.put([]byte("unrelated shared blob\n"))
	declared := f.blobs.put([]byte("declared evidence\n"))
	// A registered artifact carrying a typed-reference *shape* under an
	// undeclared key must not pull an unrelated blob into the evidence index,
	// while the type-registry-declared evidence_refs list is still followed.
	// Use interaction-brief.v1 which declares evidence_refs as a typed-ref list.
	tampered := f.blobs.put(map[string]any{
		"interaction_schema": "chorus-review.interaction-brief.v2",
		"label":              map[string]any{"type": "review_resolution", "number": 1},
		"target":             map[string]any{"interaction_ref": "interaction-000001"},
		"stage_ref":          "review",
		"facts":              map[string]any{},
		"attacker_field":     map[string]any{"artifact_type": "chorus-review.attacker.v1", "content": map[string]any{"blob_ref": unrelated.BlobRef, "byte_length": unrelated.ByteLength}},
		"nested":             map[string]any{"deeper": []any{map[string]any{"artifact_type": "chorus-review.attacker.v1", "content": map[string]any{"blob_ref": unrelated.BlobRef, "byte_length": unrelated.ByteLength}}}},
		"evidence_refs":      []any{map[string]any{"artifact_type": "chorus-review.declared.v1", "content": map[string]any{"blob_ref": declared.BlobRef, "byte_length": declared.ByteLength}}},
	})
	state.Steps[0].Outputs[0] = run.ArtifactRef{ArtifactType: "chorus-review.interaction-brief.v2", Content: tampered}
	data, err := renderProjection(f.snapshot(state, false))
	if err != nil {
		t.Fatal(err)
	}
	unrelatedDigest := strings.TrimPrefix(unrelated.BlobRef, "sha256:")
	declaredDigest := strings.TrimPrefix(declared.BlobRef, "sha256:")
	if strings.Contains(string(data), "sha256/"+unrelatedDigest[:2]+"/"+unrelatedDigest[2:]) || strings.Contains(string(data), "attacker") {
		t.Fatalf("undeclared typed reference was followed\n%s", data)
	}
	if !strings.Contains(string(data), "sha256/"+declaredDigest[:2]+"/"+declaredDigest[2:]) || !strings.Contains(string(data), "chorus-review.declared.v1") {
		t.Fatalf("declared evidence_refs entry missing\n%s", data)
	}
	if !strings.HasSuffix(string(data), "\n") || strings.HasSuffix(string(data), "\n\n") {
		t.Fatalf("report must end with exactly one final newline: %q", data[len(data)-4:])
	}
}

func TestFreezeEvidenceNavigationSet(t *testing.T) {
	// Freeze: refs reachable ONLY through declared nested paths (never as
	// direct step outputs) must be indexed. Each entry names the artifact type
	// and path that carries it, so an emptied or misdeclared registry entry
	// fails here rather than silently shrinking navigation.
	f := newFixture()
	state := cloneState(f.state)
	nested := map[string]store.ContentRef{
		"plan-support.goal_contract.document_ref":               f.blobs.put([]byte("goal contract document\n")),
		"plan-support.goal_contract.diagnostics[].evidence_ref": f.blobs.put([]byte("goal diagnostic\n")),
		"review-record.frozen_roster[].attempt_ref":             f.blobs.put([]byte("pinned attempt\n")),
		"review-record.role_resolutions[].attempt_refs[]":       f.blobs.put([]byte("resolution attempt\n")),
		"review-attempt.request_ref":                            f.blobs.put([]byte("request\n")),
		"review-attempt.parse_fact_ref":                         f.blobs.put([]byte("parse fact\n")),
		"review-attempt.semantic_policy_content_ref":            f.blobs.put([]byte("policy\n")),
		"admission.designated_content_ref":                      f.blobs.put([]byte("provider content\n")),
		"admission.structured_value_ref":                        f.blobs.put([]byte("structured value\n")),
		"framing-record.ballot_refs[]":                          f.blobs.put([]byte("ballot\n")),
		"decision-frame.answer_ref":                             f.blobs.put([]byte("frame answer\n")),
		"interaction-brief.evidence_refs[]":                     f.blobs.put([]byte("brief evidence\n")),
		"terminal-response.evidence_refs[]":                     f.blobs.put([]byte("terminal evidence\n")),
	}
	cref := func(ref store.ContentRef) map[string]any {
		return map[string]any{"blob_ref": ref.BlobRef, "byte_length": ref.ByteLength}
	}
	planSupport := f.blobs.put(map[string]any{
		"plan_support_schema": "chorus-review.plan-support.v1",
		"goal_contract":       map[string]any{"requirement": "required", "state": "present", "document_ref": cref(nested["plan-support.goal_contract.document_ref"]), "diagnostics": []any{map[string]any{"code": "note", "evidence_ref": cref(nested["plan-support.goal_contract.diagnostics[].evidence_ref"])}}},
		"project_guidance":    map[string]any{"requirement": "optional", "state": "unrequested", "diagnostics": []any{}},
	})
	reviewRecord := f.blobs.put(map[string]any{
		"review_record_schema": "chorus-review.review-record.v2",
		"role_resolutions":     []any{map[string]any{"role": "systems_architect", "state": "selected", "selected_result": "nonempty", "attempt_refs": []any{cref(nested["review-record.role_resolutions[].attempt_refs[]"])}, "selected_attempt_ref": cref(nested["review-record.role_resolutions[].attempt_refs[]"])}},
		"required_roles":       []any{"systems_architect"}, "min_successful_roles": 1, "selected_count": 1, "composition_satisfied": true, "roster_frozen": true,
		"frozen_roster":           []any{map[string]any{"role": "systems_architect", "target_ref": "plan", "attempt_ref": cref(nested["review-record.frozen_roster[].attempt_ref"])}},
		"normalized_findings_ref": cref(f.normalized),
	})
	admission := f.blobs.put(map[string]any{"admission_schema": "chorus-review.model-call-admission.v1", "attempt_id": "attempt-000001", "request_ref": cref(nested["review-attempt.request_ref"]), "designated_content_ref": cref(nested["admission.designated_content_ref"]), "binding_ref": "review-binding.v1", "context_ref": "review.v1", "semantic_policy_ref": "review-postcanonical-none.v1", "authorship": "provider", "generation_status": "accepted", "canonical_status": "accepted", "semantic_status": "not_applicable", "outcome": "accepted", "generation_code": nil, "canonical_code": nil, "semantic_code": nil, "structured_value_ref": cref(nested["admission.structured_value_ref"])})
	nested["review-attempt.admission_fact_ref"] = admission
	operatorAdmission := f.blobs.put(map[string]any{"admission_schema": "chorus-review.model-call-admission.v1", "attempt_id": "operator-000001", "request_ref": cref(nested["review-attempt.request_ref"]), "designated_content_ref": cref(nested["admission.designated_content_ref"]), "binding_ref": "review-binding.v1", "context_ref": "review.v1", "semantic_policy_ref": "review-postcanonical-none.v1", "authorship": "operator", "generation_status": "not_observed", "canonical_status": "accepted", "semantic_status": "not_applicable", "outcome": "accepted", "generation_code": nil, "canonical_code": nil, "semantic_code": nil, "structured_value_ref": cref(nested["admission.structured_value_ref"])})
	nested["operator-response.admission_fact_ref"] = operatorAdmission
	operatorResponse := f.blobs.put(map[string]any{"operator_response_schema": "chorus-review.operator-stage-response.v1", "assignment_ref": cref(nested["review-record.role_resolutions[].attempt_refs[]"]), "interaction_ref": "interaction-000001", "preparation": "manual", "answer_ref": cref(nested["review-attempt.parse_fact_ref"]), "source_attempt_refs": []any{}, "exact_response_ref": cref(nested["admission.designated_content_ref"]), "canonical_response_contract_ref": cref(nested["review-attempt.request_ref"]), "structured_value_ref": cref(nested["admission.structured_value_ref"]), "parse_fact_ref": cref(nested["review-attempt.parse_fact_ref"]), "admission_fact_ref": cref(operatorAdmission), "stage_summary": map[string]any{"state": "selected", "item_count": 1}})
	attempt := f.blobs.put(map[string]any{
		"attempt_schema": "chorus-review.review-attempt.v2", "attempt_ref": "attempt-000001", "role": "systems_architect", "target_ref": "plan",
		"execution_source": "fresh", "availability": "provider_content", "parse_status": "parsed", "finding_count": 1,
		"request_ref": cref(nested["review-attempt.request_ref"]), "parse_fact_ref": cref(nested["review-attempt.parse_fact_ref"]), "semantic_policy_content_ref": cref(nested["review-attempt.semantic_policy_content_ref"]), "admission_fact_ref": cref(admission),
	})
	framingRecord := f.blobs.put(map[string]any{"framing_record_schema": "chorus-review.framing-record.v1", "grouping_ref": f.grouping.BlobRef, "selection_ref": f.selection.BlobRef, "ballot_refs": []any{nested["framing-record.ballot_refs[]"].BlobRef}, "consensus": map[string]any{}, "contested": map[string]any{}})
	frame := f.blobs.put(map[string]any{"decision_frame_schema": "chorus-review.decision-frame.v1", "answer_ref": nested["decision-frame.answer_ref"].BlobRef, "framing_record_ref": framingRecord.BlobRef, "objective": "Implement safely.", "frame_groups": []any{}, "constraints": []any{}, "boundary_decisions": []any{}})
	brief := f.blobs.put(map[string]any{"brief_schema": "chorus-review.interaction-brief.v2", "interaction_ref": "interaction-000009", "evidence_refs": []any{map[string]any{"artifact_type": "chorus-review.declared.v1", "content": cref(nested["interaction-brief.evidence_refs[]"])}}, "choices": []any{}})
	terminal := f.blobs.put(map[string]any{"terminal_response_schema": "chorus-review.terminal-response.v1", "disposition": "completed", "rationale": "done", "accepted_risk_refs": []any{}, "evidence_refs": []any{map[string]any{"artifact_type": "chorus-review.declared.v1", "content": cref(nested["terminal-response.evidence_refs[]"])}}})
	state.Steps[0].Inputs = []run.ArtifactRef{{ArtifactType: "chorus-review.plan-support.v1", Content: planSupport}}
	state.Steps[0].Attempts = []run.ArtifactRef{{ArtifactType: "chorus-review.review-attempt.v2", Content: attempt}}
	state.Steps[0].Outputs = append(state.Steps[0].Outputs, run.ArtifactRef{ArtifactType: "chorus-review.review-record.v2", Content: reviewRecord}, run.ArtifactRef{ArtifactType: "chorus-review.operator-stage-response.v1", Content: operatorResponse})
	state.Steps = append(state.Steps, run.StepState{StepRef: "framing", StageRef: "framing", Status: "completed", Inputs: []run.ArtifactRef{}, Attempts: []run.ArtifactRef{}, Outputs: []run.ArtifactRef{{ArtifactType: "chorus-review.framing-record.v1", Content: framingRecord}, {ArtifactType: "chorus-review.decision-frame.v1", Content: frame}, {ArtifactType: "chorus-review.interaction-brief.v2", Content: brief}}, Diagnostics: []run.ArtifactRef{}})
	state.Run.Status = "terminal"
	state.Terminal = &run.ArtifactRef{ArtifactType: "chorus-review.terminal-response.v1", Content: terminal}
	data, err := renderProjection(f.snapshot(state, false))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "context `\"review.v1\"`; policy `\"review-postcanonical-none.v1\"`; admission `\"accepted\"") || !strings.Contains(string(data), "Operator admission: context `\"review.v1\"`; policy `\"review-postcanonical-none.v1\"`; outcome `\"accepted\"`; generation `\"not_observed\"") {
		t.Fatalf("layered admission missing from report\n%s", data)
	}
	for path, ref := range nested {
		digest := strings.TrimPrefix(ref.BlobRef, "sha256:")
		if !strings.Contains(string(data), "sha256/"+digest[:2]+"/"+digest[2:]) {
			t.Fatalf("nested declared ref %s is no longer indexed\n%s", path, data)
		}
	}
	// And the registry really is what carries them: an unregistered type with
	// the same nested shape contributes nothing.
	orphan := f.blobs.put([]byte("orphan\n"))
	state.Steps[0].Outputs = append(state.Steps[0].Outputs, run.ArtifactRef{ArtifactType: "chorus-review.unregistered.v1", Content: f.blobs.put(map[string]any{"request_ref": cref(orphan), "evidence_refs": []any{map[string]any{"artifact_type": "chorus-review.declared.v1", "content": cref(orphan)}}})})
	data, err = renderProjection(f.snapshot(state, false))
	if err != nil {
		t.Fatal(err)
	}
	if digest := strings.TrimPrefix(orphan.BlobRef, "sha256:"); strings.Contains(string(data), "sha256/"+digest[:2]+"/"+digest[2:]) {
		t.Fatalf("unregistered artifact type contributed a nested ref\n%s", data)
	}
}

func TestContinuationStepRendersLatestStage(t *testing.T) {
	// A stage may have a completed step followed by a continuation step; the
	// section body and state must follow the latest step for that stage.
	f := newFixture()
	state := cloneState(f.state)
	continuation := run.StepState{StepRef: "review-continuation", StageRef: "review", Status: "running", Inputs: []run.ArtifactRef{}, Attempts: []run.ArtifactRef{}, Outputs: []run.ArtifactRef{}, Diagnostics: []run.ArtifactRef{}}
	state.Steps = append(state.Steps, continuation)
	data, err := renderProjection(f.snapshot(state, false))
	if err != nil {
		t.Fatal(err)
	}
	states := sectionStates(string(data))
	if states[3] != partial {
		t.Fatalf("running continuation should leave §4 partial, got %v", states)
	}
	if !strings.Contains(string(data), "review-continuation") {
		t.Fatalf("continuation step missing from §3\n%s", data)
	}
}

func TestMalformedKnownArtifact(t *testing.T) {
	f := newFixture()
	state := cloneState(f.state)
	// Replace normalized-findings with malformed bytes.
	malformed := f.blobs.put([]byte("{not valid json or yaml[["))
	state.Steps[0].Outputs[0].Content = malformed
	data, err := renderProjection(f.snapshot(state, false))
	if err != nil {
		t.Fatal(err)
	}
	states := sectionStates(string(data))
	if states[3] != unavailable || states[11] != unavailable {
		t.Fatalf("malformed known artifact should mark §4 and §12 unavailable: %v", states)
	}
}

func TestUnavailableSelectedSource(t *testing.T) {
	f := newFixture()
	state := cloneState(f.state)
	state.SourcePackage.SourceRecords[0].Materialization.State = "unavailable"
	state.SourcePackage.SourceRecords[0].Materialization.Content = nil
	data, err := renderProjection(f.snapshot(state, false))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "Source `\"plan\"` is unavailable") {
		t.Fatalf("unavailable source not listed in §11\n%s", data)
	}
}

func TestParsedEmptyReview(t *testing.T) {
	f := newFixture()
	state := cloneState(f.state)
	empty := f.blobs.put(map[string]any{
		"normalized_schema": "chorus-review.normalized-findings.v1",
		"findings":          []any{}, "failed_slots": []any{}, "diagnostics": []any{},
	})
	state.Steps[0].Outputs[0].Content = empty
	data, err := renderProjection(f.snapshot(state, false))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "No usable findings were recorded") {
		t.Fatalf("parsed-empty review should say no usable findings\n%s", data)
	}
}

func TestZeroBuildGroups(t *testing.T) {
	f := newFixture()
	state := cloneState(f.state)
	emptyGrouping := f.blobs.put(map[string]any{"grouping_schema": "chorus-review.grouping.v1", "units": []any{}})
	framing := run.StepState{StepRef: "framing", StageRef: "framing", Status: "completed", Inputs: []run.ArtifactRef{}, Attempts: []run.ArtifactRef{}, Outputs: []run.ArtifactRef{{ArtifactType: "chorus-review.grouping.v1", Content: emptyGrouping}, {ArtifactType: "chorus-review.framing-selection.v1", Content: f.selection}, {ArtifactType: "chorus-review.framing-ballot.v1", Content: f.ballot}, {ArtifactType: "chorus-review.framing-record.v1", Content: f.framingRecord}, {ArtifactType: "chorus-review.decision-frame.v1", Content: f.frame}}, Diagnostics: []run.ArtifactRef{}}
	state.Steps = append(state.Steps, framing)
	data, err := renderProjection(f.snapshot(state, false))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "`\""+strconv.Itoa(0)+"\"` units") {
		t.Fatalf("zero build groups should show 0 units\n%s", data)
	}
}

func TestMemberFailure(t *testing.T) {
	f := newFixture()
	state := cloneState(f.state)
	framingComplete := run.StepState{StepRef: "framing", StageRef: "framing", Status: "completed", Inputs: []run.ArtifactRef{}, Attempts: []run.ArtifactRef{}, Outputs: []run.ArtifactRef{{ArtifactType: "chorus-review.grouping.v1", Content: f.grouping}, {ArtifactType: "chorus-review.framing-selection.v1", Content: f.selection}, {ArtifactType: "chorus-review.framing-ballot.v1", Content: f.ballot}, {ArtifactType: "chorus-review.framing-record.v1", Content: f.framingRecord}, {ArtifactType: "chorus-review.decision-frame.v1", Content: f.frame}}, Diagnostics: []run.ArtifactRef{}}
	failedOptions := f.blobs.put(map[string]any{"options_record_schema": "chorus-review.options-record.v1", "group_ref": "frame-group-000001", "candidates": []any{}, "visible_candidate_refs": []any{}, "member_failures": []any{map[string]any{"role": "systems_architect", "code": "provider_unavailable", "message": "provider down"}}})
	options := run.StepState{StepRef: "options", StageRef: "options", Status: "failed", Inputs: []run.ArtifactRef{}, Attempts: []run.ArtifactRef{}, Outputs: []run.ArtifactRef{{ArtifactType: "chorus-review.options-record.v1", Content: failedOptions}}, Diagnostics: []run.ArtifactRef{}}
	state.Steps = append(state.Steps, framingComplete, options)
	state.Run.Status = "failed"
	data, err := renderProjection(f.snapshot(state, false))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "member failures `\""+strconv.Itoa(1)+"\"") {
		t.Fatalf("member failure count not shown\n%s", data)
	}
	states := sectionStates(string(data))
	if states[7] != "partial" {
		t.Fatalf("options section should be partial with member failures: %v", states)
	}
}

func TestCompletedWithRiskVisible(t *testing.T) {
	f := newFixture()
	state := cloneState(f.state)
	framingComplete := run.StepState{StepRef: "framing", StageRef: "framing", Status: "completed", Inputs: []run.ArtifactRef{}, Attempts: []run.ArtifactRef{}, Outputs: []run.ArtifactRef{{ArtifactType: "chorus-review.grouping.v1", Content: f.grouping}, {ArtifactType: "chorus-review.framing-selection.v1", Content: f.selection}, {ArtifactType: "chorus-review.framing-ballot.v1", Content: f.ballot}, {ArtifactType: "chorus-review.framing-record.v1", Content: f.framingRecord}, {ArtifactType: "chorus-review.decision-frame.v1", Content: f.frame}}, Diagnostics: []run.ArtifactRef{}}
	optionsComplete := run.StepState{StepRef: "options", StageRef: "options", Status: "completed", Inputs: []run.ArtifactRef{}, Attempts: []run.ArtifactRef{}, Outputs: []run.ArtifactRef{{ArtifactType: "chorus-review.options-record.v1", Content: f.options}, {ArtifactType: "chorus-review.option-choice.v1", Content: f.choice}, {ArtifactType: "chorus-review.implementation-brief.v1", Content: f.brief}}, Diagnostics: []run.ArtifactRef{}}
	state.Steps = append(state.Steps, framingComplete, optionsComplete, run.StepState{StepRef: "implementation-disposition", StageRef: "evidence", Status: "completed", Inputs: []run.ArtifactRef{}, Attempts: []run.ArtifactRef{}, Outputs: []run.ArtifactRef{{ArtifactType: "chorus-review.disposition-matrix.v1", Content: f.matrix}}, Diagnostics: []run.ArtifactRef{}})
	state.Run.Status = "terminal"
	state.Terminal = &run.ArtifactRef{ArtifactType: "chorus-review.terminal-response.v1", Content: f.terminal}
	data, err := renderProjection(f.snapshot(state, false))
	if err != nil {
		t.Fatal(err)
	}
	report := string(data)
	// Risk text must appear in §9 (disposition) and §11 (unresolved).
	if !strings.Contains(report, "risk-000001") {
		t.Fatalf("risk ref missing from report\n%s", report)
	}
	if !strings.Contains(report, "Directory sync remains") {
		t.Fatalf("risk statement missing from report\n%s", report)
	}
	// §10 should show accepted risk ref.
	if !strings.Contains(report, "Accepted risks:") || !strings.Contains(report, "risk-000001") {
		t.Fatalf("accepted risk not shown in terminal section\n%s", report)
	}
}

func TestEveryEvidenceLinkResolves(t *testing.T) {
	f := newFixture()
	data, err := renderProjection(f.snapshot(f.state, false))
	if err != nil {
		t.Fatal(err)
	}
	report := string(data)
	// Extract every ](#evidence-e-NNNNNN) link target and verify it resolves.
	linkPattern := "](#evidence-e-"
	for _, idx := range allIndices(report, linkPattern) {
		rest := report[idx+len(linkPattern):]
		end := strings.Index(rest, ")")
		if end < 0 {
			t.Fatalf("malformed link at %d", idx)
		}
		anchorID := rest[:end] // e.g. 000001
		needle := "<a id=\"evidence-e-" + anchorID + "\"></a>"
		if !strings.Contains(report, needle) {
			t.Fatalf("evidence link #evidence-e-%s does not resolve to an emitted anchor", anchorID)
		}
	}
}

func allIndices(s, substr string) []int {
	var out []int
	start := 0
	for {
		idx := strings.Index(s[start:], substr)
		if idx < 0 {
			break
		}
		out = append(out, start+idx)
		start = start + idx + len(substr)
	}
	return out
}

func TestFixtureFidelityNoTerminalStep(t *testing.T) {
	f := newFixture()
	// The fixture's terminal case must use implementation-disposition/evidence,
	// not a terminal-named step.
	framingComplete := run.StepState{StepRef: "framing", StageRef: "framing", Status: "completed", Inputs: []run.ArtifactRef{}, Attempts: []run.ArtifactRef{}, Outputs: []run.ArtifactRef{{ArtifactType: "chorus-review.grouping.v1", Content: f.grouping}, {ArtifactType: "chorus-review.framing-selection.v1", Content: f.selection}, {ArtifactType: "chorus-review.framing-ballot.v1", Content: f.ballot}, {ArtifactType: "chorus-review.framing-record.v1", Content: f.framingRecord}, {ArtifactType: "chorus-review.decision-frame.v1", Content: f.frame}}, Diagnostics: []run.ArtifactRef{}}
	optionsComplete := run.StepState{StepRef: "options", StageRef: "options", Status: "completed", Inputs: []run.ArtifactRef{}, Attempts: []run.ArtifactRef{}, Outputs: []run.ArtifactRef{{ArtifactType: "chorus-review.options-record.v1", Content: f.options}, {ArtifactType: "chorus-review.option-choice.v1", Content: f.choice}, {ArtifactType: "chorus-review.implementation-brief.v1", Content: f.brief}}, Diagnostics: []run.ArtifactRef{}}
	state := cloneState(f.state)
	state.Steps = append(state.Steps, framingComplete, optionsComplete, run.StepState{StepRef: "implementation-disposition", StageRef: "evidence", Status: "completed", Inputs: []run.ArtifactRef{}, Attempts: []run.ArtifactRef{}, Outputs: []run.ArtifactRef{{ArtifactType: "chorus-review.disposition-matrix.v1", Content: f.matrix}}, Diagnostics: []run.ArtifactRef{}})
	state.Run.Status = "terminal"
	state.Terminal = &run.ArtifactRef{ArtifactType: "chorus-review.terminal-response.v1", Content: f.terminal}
	data, err := renderProjection(f.snapshot(state, false))
	if err != nil {
		t.Fatal(err)
	}
	report := string(data)
	if strings.Contains(report, "`\"terminal\"` / `\"terminal\"") {
		t.Fatalf("fixture must not use terminal-named step\n%s", report)
	}
	if !strings.Contains(report, "`\"implementation-disposition\"` / `\"evidence\"") {
		t.Fatalf("fixture should use implementation-disposition/evidence step\n%s", report)
	}
}

func TestSection3Depth(t *testing.T) {
	f := newFixture()
	// Build a review-record with roster, resolutions, and pins.
	reviewRecord := f.blobs.put(map[string]any{
		"review_record_schema": "chorus-review.review-record.v2",
		"profile_ref":          "contrasto", "focus_ref": "implementation-readiness",
		"role_resolutions": []any{map[string]any{
			"role": "systems_architect", "required_by_enabled_stages": []string{"review"},
			"attempt_refs": []any{}, "selected_attempt_ref": map[string]any{"blob_ref": f.normalized.BlobRef, "byte_length": f.normalized.ByteLength},
			"selected_target_ref": "plan", "selected_result": "nonempty", "state": "selected",
		}},
		"required_roles":       []any{"systems_architect", "radical_pragmatist"},
		"min_successful_roles": 2, "selected_count": 1, "composition_satisfied": true,
		"roster_frozen":           true,
		"frozen_roster":           []any{map[string]any{"role": "systems_architect", "target_ref": "plan", "attempt_ref": map[string]any{"blob_ref": f.normalized.BlobRef, "byte_length": f.normalized.ByteLength}}},
		"normalized_findings_ref": map[string]any{"blob_ref": f.normalized.BlobRef, "byte_length": f.normalized.ByteLength},
	})
	attempt := f.blobs.put(map[string]any{
		"attempt_schema": "chorus-review.review-attempt.v2", "attempt_ref": "attempt-000001",
		"role": "systems_architect", "target_ref": "plan", "execution_source": "cache", "cache_publication": "existing",
		"availability": "provider_content", "parse_status": "parsed", "finding_count": 1,
		"recovery_interaction_ref": "interaction-000002",
		"planned_start":            "2026-08-18T00:00:00.000000Z", "actual_start": "2026-08-18T00:00:00.000001Z",
	})
	component := f.blobs.put(map[string]any{"process_observation_schema": "chorus-review.process-observation.v1", "exit_code": 0})
	state := cloneState(f.state)
	state.Steps[0].Attempts = []run.ArtifactRef{{ArtifactType: "chorus-review.review-attempt.v2", Content: attempt}, {ArtifactType: "chorus-review.process-observation.v1", Content: component}}
	state.Steps[0].Outputs = append(state.Steps[0].Outputs, run.ArtifactRef{ArtifactType: "chorus-review.review-record.v2", Content: reviewRecord})
	data, err := renderProjection(f.snapshot(state, false))
	if err != nil {
		t.Fatal(err)
	}
	report := string(data)
	// Roster facts.
	if !strings.Contains(report, "Roster:") || !strings.Contains(report, "composition") || !strings.Contains(report, "frozen") {
		t.Fatalf("roster/composition not in §3\n%s", report)
	}
	// Role resolution.
	if !strings.Contains(report, "Role `\"systems_architect\"") || !strings.Contains(report, "state `\"selected\"") {
		t.Fatalf("role resolution not in §3\n%s", report)
	}
	// Pin.
	if !strings.Contains(report, "Pin") || !strings.Contains(report, "target `\"plan\"") {
		t.Fatalf("pin not in §3\n%s", report)
	}
	// Per-attempt facts: source/cache, availability, parse, recovery, timing, evidence link.
	for _, want := range []string{"source `\"cache\"", "cache `\"existing\"", "availability `\"provider_content\"", "parse `\"parsed\"", "recovery `\"interaction-000002\"", "planned `\"2026-08-18T00:00:00.000000Z\"", "started `\"2026-08-18T00:00:00.000001Z\"", "findings `\"1\"", "evidence [attempt E-"} {
		if !strings.Contains(report, want) {
			t.Fatalf("per-attempt fact %q not in §3\n%s", want, report)
		}
	}
	// Component artifacts are not attempts.
	if strings.Count(report, "  - Attempt ") != 1 || strings.Contains(report, "Attempt `\"chorus-review.process-observation.v1\"") {
		t.Fatalf("component artifact rendered as an attempt\n%s", report)
	}
	// The step attempt count is the attempt-record count, not the slot length.
	if !strings.Contains(report, "`\"review\"` / `\"review\"`: `\"completed\"`; `\"1\"` attempts") {
		t.Fatalf("attempt count is not the attempt-record count\n%s", report)
	}
}

func TestSection3ReviewAttemptV3Rendered(t *testing.T) {
	f := newFixture()
	attempt := f.blobs.put(map[string]any{
		"attempt_schema": run.ReviewAttemptArtifactV3, "attempt_ref": "attempt-000001",
		"role": "systems_architect", "target_ref": "primary", "execution_source": "fresh", "routing_source": "profile_order",
		"availability": "provider_content", "parse_status": "parsed", "finding_count": 1,
	})
	state := cloneState(f.state)
	state.Steps[0].Attempts = []run.ArtifactRef{{ArtifactType: run.ReviewAttemptArtifactV3, Content: attempt}}

	data, err := renderProjection(f.snapshot(state, false))
	if err != nil {
		t.Fatal(err)
	}
	report := string(data)
	if !strings.Contains(report, "Attempt `\"chorus-review.review-attempt.v3\"`: role `\"systems_architect\"`; target `\"primary\"`; source `\"fresh/profile_order\"`") {
		t.Fatalf("review attempt v3 is not rendered in section 3\n%s", report)
	}
	if !strings.Contains(report, "`\"review\"` / `\"review\"`: `\"completed\"`; `\"1\"` attempts") || strings.Contains(report, "Attempt records: `\"none\"`") {
		t.Fatalf("review attempt v3 is not counted as an attempt record\n%s", report)
	}
}

// SC-007: the §3 auto-advance sub-line renders exactly the shared typed
// projection's new-dispatch line — report and human packets cannot drift.
func TestSection3AutoAdvanceRendersFromSharedProjection(t *testing.T) {
	f := newFixture()
	from, to := 0, 1
	predecessor := "assignment-000001"
	assignment := f.blobs.put(map[string]any{
		"assignment_schema": "chorus-review.assignment.v1", "assignment_ref": "assignment-000002",
		"role_id": "systems_architect", "member_id": "systems_architect",
		"target_policy_source":  "profile_order",
		"automatic_target_refs": []any{"primary", "secondary"}, "automatic_target_aliases": []any{"primary", "secondary"},
		"automatic_target_position": to, "fallback_chain_ref": "chain-1",
		"fallback_tolerance_limit": 1, "fallback_units_consumed": 1, "fallback_units_remaining": 0,
		"attempt_number": 2, "predecessor_assignment_ref": predecessor,
		"advance_cause": "automatic", "advance_trigger": "launch_refused",
		"advance_from_position": from, "advance_to_position": to,
	})
	attempt := f.blobs.put(map[string]any{
		"attempt_schema": "chorus-review.review-attempt.v2", "attempt_ref": "attempt-000002",
		"role": "systems_architect", "target_ref": "secondary", "target_position": 1,
		"execution_source": "fresh", "availability": "provider_content", "parse_status": "parsed", "finding_count": 1,
		"planned_start": "2026-08-31T00:00:00.000000Z", "actual_start": "2026-08-31T00:00:00.000001Z",
		"assignment_ref": map[string]any{"blob_ref": assignment.BlobRef, "byte_length": assignment.ByteLength},
	})
	state := cloneState(f.state)
	state.Steps[0].Attempts = []run.ArtifactRef{{ArtifactType: "chorus-review.review-attempt.v2", Content: attempt}}
	data, err := renderProjection(f.snapshot(state, false))
	if err != nil {
		t.Fatal(err)
	}
	report := string(data)
	expected := run.FormatAdvanceDispatch(run.AdvanceDispatchLine{
		Role: "systems_architect", TargetRef: "secondary", Cause: "automatic", Trigger: "launch_refused",
		FromPosition: 0, ToPosition: 1, UnitsConsumed: 1, UnitsRemaining: 0, PredecessorAssignmentRef: "assignment-000001",
	})
	if !strings.Contains(report, "    - "+expected+"; evidence [assignment E-") {
		t.Fatalf("auto-advance sub-line missing or drifted from the projection\nwant fragment: %s\n%s", expected, report)
	}
}

// SC-006: every rendered claim sourced from client self-report carries the
// host-declared label, and the report makes zero assured-accounting claims.
func TestSection3HostDeclaredLabelingAndNoAssuredAccounting(t *testing.T) {
	f := newFixture()
	observation := f.blobs.put(map[string]any{
		"wrapper_schema": "chorus-review.inference-observation.v1", "schema_version": 1,
		"parsed": true, "availability": "provider_content", "operation_outcome": "succeeded",
		"executor_kind": "mcp_stdio", "terminal_unavailable": false,
	})
	process := f.blobs.put(map[string]any{
		"process_schema": "chorus-review.inference-process.v1", "attempt_nonce": "nonce",
		"evidence": map[string]any{"host_declared": map[string]any{
			"version_self_description": "pi 9.9.9 (client self-report)",
			"redaction_count":          2, "redaction_ruleset": "credential-redaction-v1",
		}},
	})
	attempt := f.blobs.put(map[string]any{
		"attempt_schema": "chorus-review.review-attempt.v2", "attempt_ref": "attempt-000001",
		"role": "systems_architect", "target_ref": "plan", "execution_source": "fresh",
		"availability": "provider_content", "parse_status": "parsed", "finding_count": 1,
		"planned_start": "2026-08-18T00:00:00.000000Z", "actual_start": "2026-08-18T00:00:00.000001Z",
		"wrapper_observation_ref": map[string]any{"blob_ref": observation.BlobRef, "byte_length": observation.ByteLength},
		"process_observation_ref": map[string]any{"blob_ref": process.BlobRef, "byte_length": process.ByteLength},
	})
	state := cloneState(f.state)
	state.Steps[0].Attempts = []run.ArtifactRef{{ArtifactType: "chorus-review.review-attempt.v2", Content: attempt}}
	data, err := renderProjection(f.snapshot(state, false))
	if err != nil {
		t.Fatal(err)
	}
	report := string(data)
	if !strings.Contains(report, "Host-declared (unverified client self-report): version `\"pi 9.9.9 (client self-report)\"`") || !strings.Contains(report, "redactions `\"2\"` under `\"credential-redaction-v1\"`") {
		t.Fatalf("host-declared label missing from §3\n%s", report)
	}
	if !strings.Contains(report, "Submission: wiring `\"mcp_stdio\"`") {
		t.Fatalf("submission observation missing from §3\n%s", report)
	}
	lowered := strings.ToLower(report)
	for _, forbidden := range []string{"usage", "cost", "input_tokens", "output_tokens", "spend"} {
		if strings.Contains(lowered, forbidden) {
			t.Fatalf("assured-accounting claim %q rendered\n%s", forbidden, report)
		}
	}
}

func TestSection3DeliberationAttemptRecordsRendered(t *testing.T) {
	f := newFixture()
	inference := f.blobs.put(map[string]any{
		"attempt_schema": "chorus-review.inference-attempt.v2", "attempt_ref": "attempt-framing-grouping-001",
		"task_ref": "framing-grouping-001", "stage_ref": "framing", "role": "systems_architect", "target_ref": "plan",
		"execution_source": "fresh", "availability": "provider_content", "parse_status": "parsed",
	})
	component := f.blobs.put(map[string]any{"process_observation_schema": "chorus-review.process-observation.v1", "exit_code": 0})
	state := cloneState(f.state)
	framing := run.StepState{StepRef: "framing", StageRef: "framing", Status: "completed", Inputs: []run.ArtifactRef{}, Attempts: []run.ArtifactRef{{ArtifactType: "chorus-review.inference-attempt.v2", Content: inference}, {ArtifactType: "chorus-review.process-observation.v1", Content: component}}, Outputs: []run.ArtifactRef{}, Diagnostics: []run.ArtifactRef{}}
	state.Steps = append(state.Steps, framing)
	data, err := renderProjection(f.snapshot(state, false))
	if err != nil {
		t.Fatal(err)
	}
	report := string(data)
	// The deliberation attempt record renders as a row; no false "none".
	if !strings.Contains(report, "Attempt `\"chorus-review.inference-attempt.v2\"`: role `\"systems_architect\"`; target `\"plan\"`") {
		t.Fatalf("inference attempt record not rendered in §3\n%s", report)
	}
	if strings.Contains(report, "Attempt records: `\"none\"`") {
		t.Fatalf("§3 claims no attempt records for a step that has one\n%s", report)
	}
	if !strings.Contains(report, "`\"framing\"` / `\"framing\"`: `\"completed\"`; `\"1\"` attempts") {
		t.Fatalf("framing attempt count is not the attempt-record count\n%s", report)
	}
}

func TestSection3InterruptedCallNoted(t *testing.T) {
	f := newFixture()
	component := f.blobs.put(map[string]any{"process_observation_schema": "chorus-review.process-observation.v1", "exit_code": -1})
	fact := f.blobs.put(map[string]any{"interruption_fact_schema": "chorus-review.stage-interruption-fact.v1", "task_ref": "framing-grouping-001"})
	state := cloneState(f.state)
	framing := run.StepState{StepRef: "framing", StageRef: "framing", Status: "running", Inputs: []run.ArtifactRef{}, Attempts: []run.ArtifactRef{{ArtifactType: "chorus-review.process-observation.v1", Content: component}}, Outputs: []run.ArtifactRef{}, Diagnostics: []run.ArtifactRef{{ArtifactType: "chorus-review.stage-interruption-fact.v1", Content: fact}}}
	state.Steps = append(state.Steps, framing)
	data, err := renderProjection(f.snapshot(state, false))
	if err != nil {
		t.Fatal(err)
	}
	report := string(data)
	if !strings.Contains(report, "`\"framing\"` / `\"framing\"`: `\"running\"`; `\"0\"` attempts, `\"0\"` outputs, `\"1\"` diagnostics (`\"1\"` interrupted call(s) without an attempt record)") {
		t.Fatalf("interrupted call not noted beside the attempts figure\n%s", report)
	}
}

func TestSection11UniqueRisksWithDuplicateLabel(t *testing.T) {
	f := newFixture()
	dup := map[string]any{"risk_ref": "risk-000002", "statement": "Shared risk.", "citations": []any{}}
	matrix := f.blobs.put(map[string]any{
		"disposition_matrix_schema": "chorus-review.disposition-matrix.v1", "implementation_brief_ref": "implementation-brief-000001", "implementation_brief": f.brief, "submission": f.brief,
		"elements": []any{
			map[string]any{"element_ref": "element-000001", "disposition": "partially_implemented", "citations": []any{}, "remaining_risks": []any{map[string]any{"risk_ref": "risk-000001", "statement": "Directory sync remains.", "citations": []any{}}, dup}, "introduced_risks": []any{}},
			map[string]any{"element_ref": "element-000002", "disposition": "partially_implemented", "citations": []any{}, "remaining_risks": []any{dup}, "introduced_risks": []any{}},
		},
		"revised_artifact_refs": []any{}, "diff_refs": []any{}, "coverage": map[string]any{"expected_count": 2, "received_count": 2, "missing_element_refs": []any{}, "duplicate_element_refs": []any{}, "unknown_element_refs": []any{}, "complete": true},
	})
	state := cloneState(f.state)
	state.Steps = append(state.Steps, run.StepState{StepRef: "implementation-disposition", StageRef: "evidence", Status: "completed", Inputs: []run.ArtifactRef{}, Attempts: []run.ArtifactRef{}, Outputs: []run.ArtifactRef{{ArtifactType: "chorus-review.disposition-matrix.v1", Content: matrix}}, Diagnostics: []run.ArtifactRef{}})
	data, err := renderProjection(f.snapshot(state, false))
	if err != nil {
		t.Fatal(err)
	}
	report := string(data)
	if strings.Count(report, "- Risk `\"risk-000002\"`:") != 1 {
		t.Fatalf("duplicate risk not deduplicated in §11\n%s", report)
	}
	if !strings.Contains(report, "listed `\"2\"` times on `\"2\"` elements; duplicate risk refs are ineligible for acceptance") {
		t.Fatalf("duplicate risk not labeled ineligible\n%s", report)
	}
	if strings.Count(report, "- Risk `\"risk-000001\"`:") != 1 {
		t.Fatalf("unique risk row wrong\n%s", report)
	}
}

func TestEvidenceIndexSemanticRefs(t *testing.T) {
	f := newFixture()
	data, err := renderProjection(f.snapshot(f.state, false))
	if err != nil {
		t.Fatal(err)
	}
	report := string(data)
	// The normalized-findings artifact has stable_finding_ref.
	if !strings.Contains(report, "Semantic refs:") {
		t.Fatalf("semantic refs not in evidence index\n%s", report)
	}
	findingRef := "finding-v1-" + strings.Repeat("a", 64)
	if !strings.Contains(report, findingRef) {
		t.Fatalf("stable_finding_ref not in semantic refs\n%s", report)
	}
}

func TestSection7UnavailableOnlyWhenUnreadable(t *testing.T) {
	f := newFixture()
	state := cloneState(f.state)
	// Remove plan-support artifact entirely — §7 should be complete, not unavailable.
	state.Steps[0].Inputs = []run.ArtifactRef{}
	data, err := renderProjection(f.snapshot(state, false))
	if err != nil {
		t.Fatal(err)
	}
	states := sectionStates(string(data))
	if states[6] != complete {
		t.Fatalf("§7 should be complete when no plan-support artifact exists: %v\n%s", states, data)
	}
	// Now make plan-support unreadable — §7 should be unavailable.
	state2 := cloneState(f.state)
	missing := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("0", 64), ByteLength: 99}
	state2.Steps[0].Inputs[0].Content = missing
	data2, err := renderProjection(f.snapshot(state2, false))
	if err != nil {
		t.Fatal(err)
	}
	states2 := sectionStates(string(data2))
	if states2[6] != unavailable {
		t.Fatalf("§7 should be unavailable when plan-support is unreadable: %v\n%s", states2, data2)
	}
}

func TestLinkUsesLabel(t *testing.T) {
	f := newFixture()
	data, err := renderProjection(f.snapshot(f.state, false))
	if err != nil {
		t.Fatal(err)
	}
	report := string(data)
	// Links carry their label and keep the ordinal visible so first-inline-use
	// numbering and identity reuse remain observable in prose.
	labelled := regexp.MustCompile(`\[review profiles E-(\d{6})\]\(#evidence-e-(\d{6})\)`)
	m := labelled.FindStringSubmatch(report)
	if m == nil || m[1] != m[2] {
		t.Fatalf("link should read [label E-NNNNNN](#evidence-e-NNNNNN)\n%s", report)
	}
	if !regexp.MustCompile(`\[captured bytes E-\d{6}\]\(#evidence-e-\d{6}\)`).MatchString(report) {
		t.Fatalf("link should use label 'captured bytes' with ordinal\n%s", report)
	}
}

func TestStateCarriedUntypedAssignmentAttemptRemainsEvidence(t *testing.T) {
	f := newFixture()
	attempt := f.blobs.put(map[string]any{
		"attempt_schema":       run.ReviewAttemptArtifactV3,
		"provider_content_ref": f.blobs.put([]byte("captured provider response\n")),
	})
	assignment := f.blobs.put(map[string]any{"assignment_schema": run.AssignmentArtifactV1})
	state := cloneState(f.state)
	state.AssignmentExecution.Assignments = []run.AssignmentState{{
		AssignmentRef:         "assignment-review-000001",
		AssignmentArtifactRef: assignment,
		Status:                "unresolved",
		AttemptRefs:           []store.ContentRef{attempt},
	}}
	index := collectEvidence(f.snapshot(state, false))
	item := index.items[blobKey(attempt.BlobRef)]
	if item == nil || !item.available {
		t.Fatalf("state-carried attempt closure omitted %s", attempt.BlobRef)
	}
}

func TestStageEvidenceMarksSection9(t *testing.T) {
	f := newFixture()
	state := cloneState(f.state)
	framingComplete := run.StepState{StepRef: "framing", StageRef: "framing", Status: "completed", Inputs: []run.ArtifactRef{}, Attempts: []run.ArtifactRef{}, Outputs: []run.ArtifactRef{{ArtifactType: "chorus-review.grouping.v1", Content: f.grouping}, {ArtifactType: "chorus-review.framing-selection.v1", Content: f.selection}, {ArtifactType: "chorus-review.framing-ballot.v1", Content: f.ballot}, {ArtifactType: "chorus-review.framing-record.v1", Content: f.framingRecord}, {ArtifactType: "chorus-review.decision-frame.v1", Content: f.frame}}, Diagnostics: []run.ArtifactRef{}}
	optionsComplete := run.StepState{StepRef: "options", StageRef: "options", Status: "completed", Inputs: []run.ArtifactRef{}, Attempts: []run.ArtifactRef{}, Outputs: []run.ArtifactRef{{ArtifactType: "chorus-review.options-record.v1", Content: f.options}, {ArtifactType: "chorus-review.option-choice.v1", Content: f.choice}, {ArtifactType: "chorus-review.implementation-brief.v1", Content: f.brief}}, Diagnostics: []run.ArtifactRef{}}
	// An evidence-stage step with an unavailable attempt diagnostic.
	badDiag := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("b", 64), ByteLength: 10}
	evidenceStep := run.StepState{StepRef: "implementation-disposition", StageRef: "evidence", Status: "running", Inputs: []run.ArtifactRef{}, Attempts: []run.ArtifactRef{}, Outputs: []run.ArtifactRef{}, Diagnostics: []run.ArtifactRef{{ArtifactType: "chorus-review.review-attempt.v2", Content: badDiag}}}
	state.Steps = append(state.Steps, framingComplete, optionsComplete, evidenceStep)
	data, err := renderProjection(f.snapshot(state, false))
	if err != nil {
		t.Fatal(err)
	}
	states := sectionStates(string(data))
	// §9 should be unavailable (evidence-stage diagnostic is unavailable).
	if states[8] != unavailable {
		t.Fatalf("§9 should be unavailable when evidence-stage diagnostic is unreadable: %v\n%s", states, data)
	}
}

// Test054MappingEvidenceInspection owns mapped-lane evidence inspection
// (T009) over a synthetic captured-evidence projection. NEW valid mapping and
// source refs imply a different result, but inspection retains the supplied
// contract/record and recognizes the definition as section-7 evidence. A
// missing definition stays an evidence failure, not repair permission. The
// staged-binary journey separately inspects one actual existing-format archive.
func Test054MappingEvidenceInspection(t *testing.T) {
	f := newFixture()
	contract := f.blobs.put([]byte(`{"contract_schema":"chorus-review.goal-contract.v1","goals":[{"ref":"GOAL-1","statement":"Ship once","source_anchors":[{"source_ref":"plan","line_start":3,"line_end":3}]}],"requirements":[],"success_criteria":[],"non_goals":[],"presented_context":[]}`))
	planSupport := f.blobs.put(map[string]any{
		"plan_support_schema": "chorus-review.plan-support.v1",
		"goal_contract": map[string]any{"requirement": "required", "state": "present",
			"selection":   map[string]any{"type": "inspect-map", "source_ref": "plan", "adapter_version": 1},
			"diagnostics": []any{}, "contract_ref": map[string]any{"blob_ref": contract.BlobRef, "byte_length": contract.ByteLength}},
		"project_guidance": map[string]any{"requirement": "optional", "state": "unrequested", "diagnostics": []any{}},
	})
	definitionBytes := []byte("goal_mapping_version: 1\nadapter_id: inspect-map\ngoals:\n  select: field\n  match: '^\\*\\*Outcome:\\*\\*[ \\t]*(?P<statement>.*)$'\n")
	mapping, err := catalog.DecodeGoalMappingV1(definitionBytes)
	if err != nil {
		t.Fatal(err)
	}
	sourceBytes := []byte("\n\n**Outcome:** This captured source implies a different goal\n")
	reinterpreted := plansupport.EvaluatePolicies("required", "optional", &catalog.SupportBinding{Type: mapping.AdapterID, SourceRef: "plan"}, nil,
		[]catalog.MaterializedSource{{SourceRef: "plan", Content: sourceBytes}}, &mapping).GoalContract
	if reinterpreted.State != "present" || bytes.Equal(reinterpreted.ContractBytes, f.blobs[contract.BlobRef]) {
		t.Fatal("synthetic mapping/source must be valid and contradict the supplied contract")
	}
	definition := f.blobs.put(definitionBytes)
	source := f.blobs.put(sourceBytes)
	state := cloneState(f.state)
	state.SourcePackage.SourceRecords[0].Materialization.Content = &source
	state.Steps[0].Inputs = []run.ArtifactRef{{ArtifactType: "chorus-review.plan-support.v1", Content: planSupport}, {ArtifactType: run.GoalMappingDefinitionArtifactV1, Content: definition}, {ArtifactType: "chorus-review.source-content.v1", Content: source}}
	rendered, err := renderProjection(f.snapshot(state, false))
	if err != nil {
		t.Fatal(err)
	}
	index := collectEvidence(f.snapshot(state, false))
	for _, ref := range []store.ContentRef{contract, planSupport, definition, source} {
		item := index.items[blobKey(ref.BlobRef)]
		if item == nil || !item.available || item.ref != ref || !bytes.Equal(item.data, f.blobs[ref.BlobRef]) {
			t.Fatalf("inspection changed or reconciled supplied evidence %s", ref.BlobRef)
		}
	}
	text := string(rendered)
	for _, want := range []string{
		"Plan-support record:",
		"- `\"goal_contract\"`: requirement `\"required\"`; state `\"present\"`; diagnostics `\"0\"`",
		"- Goal mapping definition: [evidence E-",
		"chorus-review.goal-mapping-definition.v1",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("report missing %q:\n%s", want, text)
		}
	}
	// The definition is recognized beside plan-support: the plan-support
	// section stays available and groups the definition evidence with it
	// rather than the generic bucket.
	if strings.Contains(text, "## 7. Plan support\n\n**Section state:** unavailable") {
		t.Fatal("definition evidence is not recognized in the plan-support section")
	}

	// A newly missing definition blob is an evidence failure, not repair
	// permission: the definition keeps its evidence entry as unavailable
	// and the plan-support section reports its loss.
	brokenBlobs := fakeBlobs{}
	for key, value := range f.blobs {
		if key != definition.BlobRef {
			brokenBlobs[key] = value
		}
	}
	broken := f
	broken.blobs = brokenBlobs
	brokenRendered, err := renderProjection(broken.snapshot(state, false))
	if err != nil {
		t.Fatal(err)
	}
	brokenText := string(brokenRendered)
	if !strings.Contains(brokenText, "chorus-review.goal-mapping-definition.v1") {
		t.Fatal("missing definition lost its evidence entry")
	}
	if !strings.Contains(brokenText, "## 7. Plan support\n\n**Section state:** unavailable") {
		t.Fatal("missing definition does not mark the plan-support section unavailable")
	}
}
