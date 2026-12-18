package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"
	"golang.org/x/sys/unix"

	"github.com/wikey/chorus-review/internal/archive"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
)

// This executes the actual installed binary and the captured in-process target
// catalog. It is deliberately separate from responder shape tests and inherited
// predecessor Grouping/decision-frame exemplars.
func TestCompositionNativeManagedJourneys(t *testing.T) {
	testNativeManagedJourneys(t, []string{"aria-fixture", "contrasto-fixture", "ode-fixture"})
}

// testNativeManagedJourneys runs only genuine installed v8 stage families. The
// predecessor Grouping/decision-frame CLI exemplars are historical, not inputs.
func testNativeManagedJourneys(t *testing.T, profiles []string) {
	binary := activateInstalledTestBundle(t)
	bundleRoot := filepath.Dir(filepath.Dir(binary))
	bundleBefore := snapshotTree(t, bundleRoot)
	t.Cleanup(func() {
		if !equalTree(bundleBefore, snapshotTree(t, bundleRoot)) {
			t.Error("current native journeys mutated verified installed bundle bytes")
		}
	})
	for _, profile := range profiles {
		for _, focus := range []string{"design-review-fixture", "implementation-readiness-fixture"} {
			t.Run(profile+"/"+focus, func(t *testing.T) {
				root := t.TempDir()
				bundle := writeManagedFixtureReviewBundle(t, root)
				configPath := installUserConfig(t, root, directCatalogYAML("/forbidden/external-client", []string{"generalist-primary"}))
				observe := journeyOracle(t, "full__"+profile)
				command := func(argv ...string) map[string]any {
					t.Helper()
					var out, errors bytes.Buffer
					cmd := exec.CommandContext(context.Background(), binary, argv...)
					cmd.Stdout = &out
					cmd.Stderr = &errors
					if err := cmd.Run(); err != nil {
						t.Fatalf("physical binary %s %v: %v stdout=%s stderr=%s", binary, argv, err, out.String(), errors.String())
					}
					var result map[string]any
					if err := json.Unmarshal(out.Bytes(), &result); err != nil {
						t.Fatal(err)
					}
					observe(result)
					return result
				}
				initial := command("sing", "--profile", profile, "--focus", focus, "--review-bundle", bundle, "--catalog", "fixture")
				path, _ := initial["run"].(string)
				if initial["status"] != "awaiting_input" || path == "" {
					t.Fatalf("initial=%v", initial)
				}
				answer := func(name string, body map[string]any) map[string]any {
					t.Helper()
					state := readState(t, path)
					if state.PendingInteraction == nil {
						t.Fatalf("%s missing interaction", name)
					}
					encoded, e := json.Marshal(body)
					if e != nil {
						t.Fatal(e)
					}
					file := filepath.Join(root, fmt.Sprintf("%s.yaml", name))
					if e = os.WriteFile(file, []byte(fmt.Sprintf("cue_schema: chorus-review.cue-response.v2\ninteraction_ref: %s\nresponse: %s\n", state.PendingInteraction.InteractionRef, encoded)), 0600); e != nil {
						t.Fatal(e)
					}
					return command("cue", path, "--answer", file)
				}
				captured := captureNativeFixtureInputs(t, path)
				// The satisfied Review completes factually during sing and parks the
				// journey at its Framing input; no approval answer exists on the
				// completion basis.
				state := readState(t, path)
				if state.ReviewControl.CompletedReviewRef == nil || state.ReviewControl.ApprovedReviewRecordRef != nil {
					t.Fatalf("native journey lacks its factual Review completion: %+v", state.ReviewControl)
				}
				for _, input := range []string{filepath.Join(root, "input"), filepath.Dir(configPath), bundle} {
					if e := os.RemoveAll(input); e != nil {
						t.Fatal(e)
					}
				}
				for i := 0; i < 36; i++ {
					state = readState(t, path)
					if state.Run.Status == "terminal" {
						t.Logf("native terminal after %d traversals", i)
						if state.PendingInteraction != nil || state.Terminal == nil {
							t.Fatalf("terminal lacks closed native report: %+v", state.Run)
						}
						requests := 0
						for _, step := range state.Steps {
							if step.StepRef == "grouping" || step.StepRef == "decision_frame" || step.StepRef == "framing_proposal" || step.StepRef == "framing_unit_factor" {
								t.Fatalf("legacy native step %s", step.StepRef)
							}
							for _, ref := range step.Inputs {
								if ref.ArtifactType == request.ExecutorRequestSchemaV7 {
									t.Fatal("fresh journey carries v7 request")
								}
								if ref.ArtifactType == request.ExecutorRequestSchemaV8 {
									requests++
								}
							}
						}
						want := map[string]int{"aria-fixture": 5, "contrasto-fixture": 17, "ode-fixture": 25}[profile]
						if requests != want || managedFixtureProcessCount(state) != want {
							t.Fatalf("native requests/processes=%d/%d, want %d for %s", requests, managedFixtureProcessCount(state), want, profile)
						}
						t.Logf("native v8 requests=%d fixture processes=%d", requests, managedFixtureProcessCount(state))
						recovery051AssertCommonRequests(t, state, map[string]int{"aria-fixture": 1, "contrasto-fixture": 6, "ode-fixture": 8}[profile], map[string]int{"aria-fixture": 1, "contrasto-fixture": 3, "ode-fixture": 5}[profile])
						assertNativeSelectedOptionsLineage(t, path, state, profile)
						assertManagedFixtureAttempts(t, path)
						reader, _, e := store.OpenReader(path)
						if e != nil {
							t.Fatal(e)
						}
						assertNativeFixtureSnapshot(t, reader, state, captured)
						report := readReport(t, filepath.Join(path, "report.md"))
						assertTwelveSections(t, report)
						if !bytes.Contains(report, []byte("in_process_fixture")) || !bytes.Contains(report, []byte("provider_content")) {
							t.Fatal("current native report omitted actual fixture/provider evidence")
						}
						for _, ref := range captured.ReportRefs {
							if !bytes.Contains(report, []byte(ref.BlobRef)) {
								t.Fatalf("current native report omitted captured ref %s", ref.BlobRef)
							}
						}
						parentBefore := snapshotTree(t, path)
						archived := filepath.Join(root, "native.chorus")
						command("archive", path, "--output", archived)
						image, e := archive.Open(archived)
						if e != nil {
							t.Fatal(e)
						}
						if !reflect.DeepEqual(state, image.AdmittedRunState()) {
							t.Fatal("native archive state differs from logged live state")
						}
						assertNativeFixtureSnapshot(t, image, image.AdmittedRunState(), captured)
						observed := command("listen", "--format", "json", archived)
						if observed["status"] != "terminal" {
							t.Fatalf("archived native listen=%v", observed)
						}
						if !equalTree(parentBefore, snapshotTree(t, path)) {
							t.Fatal("current native archive/listen mutated the captured live run")
						}
						var freshOut, freshErr bytes.Buffer
						fresh := exec.CommandContext(context.Background(), binary, "sing", "--profile", profile, "--focus", focus, "--review-bundle", bundle, "--catalog", "fixture")
						fresh.Stdout, fresh.Stderr = &freshOut, &freshErr
						if err := fresh.Run(); err == nil || fresh.ProcessState == nil || fresh.ProcessState.ExitCode() != 1 {
							t.Fatalf("new initial run resurrected deleted inputs: err=%v stdout=%s stderr=%s", err, freshOut.String(), freshErr.String())
						}
						recordNativeJourneyMetrics051(t, path, state, profile, focus)
						return
					}
					if state.PendingInteraction == nil {
						command("sing", "--run", path)
						state = readState(t, path)
					}
					if state.PendingInteraction == nil {
						t.Logf("native traversal %d status=%s next=%v", i, state.Run.Status, state.NextStepRef)
						continue
					}
					reader, _, e := store.OpenReader(path)
					if e != nil {
						t.Fatal(e)
					}
					raw, e := reader.ReadBlob(state.PendingInteraction.Brief)
					if e != nil {
						t.Fatal(e)
					}
					var brief map[string]any
					if e = json.Unmarshal(raw, &brief); e != nil {
						t.Fatal(e)
					}
					field := func(parts ...string) any {
						var v any = brief
						for _, key := range parts {
							m, ok := v.(map[string]any)
							if !ok {
								t.Fatalf("%v %v absent: %s", state.NextStepRef, parts, raw)
							}
							v = m[key]
						}
						if v == nil {
							t.Fatalf("%v %v absent: %s", state.NextStepRef, parts, raw)
						}
						return v
					}
					family, _ := brief["family"].(string)
					var body map[string]any
					switch family {
					case "framing_input":
						body = map[string]any{"response_schema": "chorus-review.framing-input-response.v2", "action": "use_presented", "presented_input_ref": field("facts", "presented_input_ref")}
					case "framing_questions":
						body = recovery051QuestionAnswer(t, raw)
					case "framing_portfolio":
						problem := journey051AuthoredProblem(journey051SelectedFindings(t, reader, state))
						portfolio := deliberate.ProblemPortfolioV1{Strategy: journey051Strategy, ProblemCountRationale: journey051CountBasis, Problems: []deliberate.ProblemV1{problem}}
						body = map[string]any{"response_schema": "chorus-review.problem-portfolio-response.v1", "action": "authorize_complete_portfolio", "facts_ref": field("origin_root"), "portfolio": portfolio, "preparation": "manual"}
					case "options_input":
						problem := journey051AuthoredProblem(journey051SelectedFindings(t, reader, state))
						portfolio := deliberate.ProblemPortfolioV1{Strategy: journey051Strategy, ProblemCountRationale: journey051CountBasis, Problems: []deliberate.ProblemV1{problem}}
						submitted := deliberate.ProblemOptionsInputV1{Problem: problem, Guidance: journey051Guidance(problem.ProblemRef), Exclusions: journey051Exclusions(problem.ProblemRef)}
						body = map[string]any{"response_schema": "chorus-review.problem-options-input-response.v2", "action": "authorize_complete_options_input", "framing_output_ref": field("framing_output_ref"), "portfolio": portfolio, "inputs": []deliberate.ProblemOptionsInputV1{submitted}, "preparation": "manual"}
					case "option_choice":
						units, ok := field("units").([]any)
						if !ok || len(units) == 0 {
							t.Fatalf("choice units %s", raw)
						}
						selections := []any{}
						for _, entry := range units {
							unit := entry.(map[string]any)
							offers := unit["offers"].([]any)
							if len(offers) == 0 {
								t.Fatalf("choice offers %s", raw)
							}
							selections = append(selections, map[string]any{"unit_ref": unit["unit_ref"], "candidate_ref": offers[0].(map[string]any)["candidate_ref"]})
						}
						body = map[string]any{"response_schema": "chorus-review.option-choice-response.v3", "action": "select", "options_frame_ref": field("options_frame_ref"), "selections": selections}
					case "implementation_report":
						obligations := []any{}
						for _, rawOb := range field("obligations").([]any) {
							ob := rawOb.(map[string]any)
							row := map[string]any{"obligation_ref": ob["obligation_ref"], "kind": ob["kind"], "summary": "Work remains open in this fixture.", "evidence": map[string]any{"evidence_unavailable_reason": "Offline fixture has no implementation evidence."}}
							if ob["kind"] == "implementation" {
								row["outcome"] = "not_implemented"
							} else {
								row["performance"] = "not_performed"
							}
							obligations = append(obligations, row)
						}
						risks := []any{}
						for _, rawRisk := range field("risks").([]any) {
							risk := rawRisk.(map[string]any)
							risks = append(risks, map[string]any{"risk_ref": risk["risk_ref"], "exposure": "remaining", "summary": "Risk remains open.", "evidence": map[string]any{"evidence_unavailable_reason": "Offline fixture has no implementation evidence."}})
						}
						body = map[string]any{"response_schema": "chorus-review.implementation-report-response.v2", "action": "report", "implementation_brief_ref": field("implementation_brief_ref"), "terminal_disposition": "unresolved", "rationale": "Selected work has not been implemented or verified.", "accepted_risk_refs": []any{}, "report": map[string]any{"summary": "Selected work remains open.", "preparation": "manual", "obligations": obligations, "original_risks": risks, "new_risks": []any{}}}
					default:
						t.Fatalf("unexpected native interaction %s (%v): %s", family, state.NextStepRef, raw)
					}
					if body == nil {
						t.Fatalf("unsupported native interaction %s: %s", family, raw)
					}
					t.Logf("native step=%v family=%s", state.NextStepRef, family)
					answer(fmt.Sprintf("native-%02d", i), body)
				}
				t.Fatal("native journey exceeded 36 traversal steps")
			})
		}
	}
}

// The model-call count alone cannot show which accepted work was used. Check
// the selected Framing output and Options answer through actual request bytes
// and the single factual report consumer, not inferred state/cache paths.
func assertNativeSelectedOptionsLineage(t *testing.T, path string, state run.State, profile string) {
	t.Helper()
	step := func(name string) *run.StepState {
		for i := range state.Steps {
			if state.Steps[i].StepRef == name {
				return &state.Steps[i]
			}
		}
		t.Fatalf("native step %s missing", name)
		return nil
	}
	reader, _, err := store.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	input, gen, choice, report := step("options_input"), step("options_generate"), step("option_choice"), step("implementation_report")
	if input.Status != "completed" || len(input.Inputs) != 2 || input.Inputs[0].ArtifactType != "chorus-review.framing-output.v2" || input.Inputs[1].ArtifactType != "chorus-review.cue-response.v2" || len(input.Outputs) < 3 {
		t.Fatalf("native selected Framing/Options roots missing: %+v", input)
	}
	var frameRef store.ContentRef
	for _, out := range input.Outputs {
		if out.ArtifactType == "chorus-review.options-frame.v2" {
			frameRef = out.Content
		}
	}
	if frameRef.BlobRef == "" {
		t.Fatalf("native selected frame not published: %+v", input.Outputs)
	}
	raw, err := reader.ReadBlob(frameRef)
	if err != nil {
		t.Fatal(err)
	}
	var frame struct {
		FramingOutputRef store.ContentRef `json:"framing_output_ref"`
		Units            []struct {
			UnitRef    string           `json:"unit_ref"`
			ContentRef store.ContentRef `json:"content_ref"`
		} `json:"units"`
	}
	if json.Unmarshal(raw, &frame) != nil || frame.FramingOutputRef != input.Inputs[0].Content || len(frame.Units) != 1 || frame.Units[0].ContentRef.BlobRef == "" {
		t.Fatalf("native selected frame not rooted in admitted Framing: %s", raw)
	}
	selected := map[string]store.ContentRef{}
	selectedInputs := map[string]deliberate.ProblemOptionsInputV1{}
	for _, unit := range frame.Units {
		selected[unit.UnitRef] = unit.ContentRef
		var value deliberate.ProblemOptionsInputV1
		if err := json.Unmarshal(journey051Blob(t, reader, unit.ContentRef), &value); err != nil || value.Problem.ProblemRef != unit.UnitRef {
			t.Fatal("native frame lost its complete selected Problem input", err)
		}
		selectedInputs[unit.UnitRef] = value
	}
	checkTasks := func(family string, inputs []run.ArtifactRef, wantMembers int) {
		t.Helper()
		seen := map[string]int{}
		for _, artifact := range inputs {
			if artifact.ArtifactType != request.ExecutorRequestSchemaV8 {
				continue
			}
			wire, e := reader.ReadBlob(artifact.Content)
			if e != nil {
				t.Fatal(e)
			}
			envelope, e := request.DecodeExecutorRequestV8(wire)
			if e != nil {
				t.Fatal(e)
			}
			matched := false
			for _, part := range envelope.RequestSuffixParts {
				if len(part.PartRef) < 13 || part.PartRef[:13] != "options-task:" {
					continue
				}
				var task struct {
					UnitRef string                           `json:"unit_ref"`
					Content deliberate.ProblemOptionsInputV1 `json:"content"`
				}
				if json.Unmarshal(part.Content, &task) != nil || task.UnitRef == "" || task.UnitRef != task.Content.Problem.ProblemRef || selected[task.UnitRef].BlobRef == "" || !reflect.DeepEqual(task.Content, selectedInputs[task.UnitRef]) {
					t.Fatalf("native %s did not consume selected unit: %s", family, part.Content)
				}
				seen[task.UnitRef]++
				matched = true
			}
			if !matched {
				t.Fatalf("native %s lacks selected model task", family)
			}
			hasSource := false
			for _, source := range envelope.Sources {
				if source.SourceRef == frame.Units[0].ContentRef.BlobRef {
					hasSource = true
				}
			}
			if !hasSource {
				t.Fatalf("native %s request lacks exact selected unit content ref", family)
			}
		}
		if len(seen) != len(selected) || seen[frame.Units[0].UnitRef] != wantMembers {
			t.Fatalf("native %s matched selected unit %v, expected %d members", family, seen, wantMembers)
		}
	}
	wantMembers := map[string]int{"aria-fixture": 1, "contrasto-fixture": 2, "ode-fixture": 3}[profile]
	checkTasks("generation", gen.Inputs, wantMembers)
	if profile != "aria-fixture" {
		checkTasks("evaluation", step("options_evaluate").Inputs, wantMembers)
	}
	if len(choice.Inputs) < 3 || choice.Inputs[0].Content != frameRef || choice.Inputs[0].ArtifactType != "chorus-review.options-frame.v2" || choice.Inputs[2].ArtifactType != "chorus-review.options-generation-wave.v2" {
		t.Fatalf("native choice did not consume selected frame/generation wave: %+v", choice.Inputs)
	}
	evaluation := 0
	for _, artifact := range choice.Inputs {
		if artifact.ArtifactType == "chorus-review.options-evaluation-wave.v2" {
			evaluation++
		}
	}
	if profile == "aria-fixture" && (evaluation != 0 || hasNativeStep(state, "options_evaluate")) || profile != "aria-fixture" && (evaluation != 1 || !hasNativeStep(state, "options_evaluate")) {
		t.Fatalf("native evaluation mismatch for %s: %+v", profile, choice.Inputs)
	}
	var brief store.ContentRef
	for _, out := range choice.Outputs {
		if out.ArtifactType == "chorus-review.implementation-brief.v4" {
			brief = out.Content
		}
	}
	if brief.BlobRef == "" || report.Status != "completed" || len(report.Inputs) != 2 || report.Inputs[1].ArtifactType != "chorus-review.cue-response.v2" || report.Inputs[0].ArtifactType != "chorus-review.implementation-brief.v4" || report.Inputs[0].Content != brief {
		t.Fatalf("native factual report lacks exact selected choice brief: choice=%+v report=%+v", choice.Outputs, report.Inputs)
	}
	factual := false
	for _, out := range report.Outputs {
		factual = factual || out.ArtifactType == "chorus-review.implementation-report.v2"
	}
	if !factual {
		t.Fatalf("native report was not published: %+v", report.Outputs)
	}
	assertNativeChosenSolutionAndFactualReport(t, reader, state, frameRef, choice, report, brief)
}

func assertNativeChosenSolutionAndFactualReport(t *testing.T, reader *store.Store, state run.State, frameRef store.ContentRef, choice, report *run.StepState, briefRef store.ContentRef) {
	t.Helper()
	briefRaw, e := reader.ReadBlob(briefRef)
	if e != nil {
		t.Fatal(e)
	}
	var brief deliberate.ImplementationBriefV4Wire
	if json.Unmarshal(briefRaw, &brief) != nil || brief.Schema != deliberate.ImplementationBriefV4 || brief.OptionsFrameRef != frameRef || len(brief.Units) != 1 || len(brief.Obligations) < 2 {
		t.Fatalf("selected brief lacks one complete unit and root: %s", briefRaw)
	}
	if len(choice.Inputs) < 4 || brief.ChoiceAnswerRef == nil || brief.ChoicePresentationRef == nil || choice.Inputs[len(choice.Inputs)-1].ArtifactType != "chorus-review.cue-response.v2" || choice.Inputs[len(choice.Inputs)-1].Content != *brief.ChoiceAnswerRef {
		t.Fatalf("brief does not root accepted selected answer: %+v", choice.Inputs)
	}
	answerBytes, e := reader.ReadBlob(*brief.ChoiceAnswerRef)
	if e != nil {
		t.Fatal(e)
	}
	var answer struct {
		Response deliberate.OptionChoiceResponseV3Wire `json:"response"`
	}
	if json.Unmarshal(answerBytes, &answer) != nil || answer.Response.Action != "select" || answer.Response.OptionsFrameRef != frameRef || len(answer.Response.Selections) != 1 || answer.Response.Selections[0].CandidateRef == nil {
		t.Fatalf("selected answer is not an offered candidate: %s", answerBytes)
	}
	chosen := answer.Response.Selections[0]
	unit := brief.Units[0]
	if unit.UnitRef != chosen.UnitRef || unit.Origin.Kind != "generated" || unit.Origin.CandidateRef == nil || *unit.Origin.CandidateRef != *chosen.CandidateRef || unit.FrameContentRef.BlobRef == "" {
		t.Fatalf("selected brief unit differs from accepted choice: %+v / %+v", unit, chosen)
	}
	presentation, e := reader.ReadBlob(*brief.ChoicePresentationRef)
	if e != nil {
		t.Fatal(e)
	}
	var offered struct {
		OptionsFrameRef store.ContentRef `json:"options_frame_ref"`
		Units           []struct {
			UnitRef string `json:"unit_ref"`
			Offers  []struct {
				CandidateRef        string                      `json:"candidate_ref"`
				Solution            deliberate.OptionSolutionV3 `json:"solution"`
				GenerationResultRef store.ContentRef            `json:"generation_result_ref"`
				SelectedValueRef    store.ContentRef            `json:"selected_value_ref"`
			} `json:"offers"`
		} `json:"units"`
	}
	if json.Unmarshal(presentation, &offered) != nil || offered.OptionsFrameRef != frameRef || len(offered.Units) != 1 || offered.Units[0].UnitRef != unit.UnitRef {
		t.Fatalf("selected choice presentation differs from frame: %s", presentation)
	}
	matched := false
	for _, offer := range offered.Units[0].Offers {
		if offer.CandidateRef == *chosen.CandidateRef {
			matched = true
			if !reflect.DeepEqual(unit.Solution, offer.Solution) || unit.Origin.GenerationResultRef == nil || *unit.Origin.GenerationResultRef != offer.GenerationResultRef || unit.Origin.SelectedValueRef == nil || *unit.Origin.SelectedValueRef != offer.SelectedValueRef {
				t.Fatalf("selected solution/lineage differs from offered generated evidence: %+v / %+v", unit, offer)
			}
		}
	}
	if !matched {
		t.Fatalf("brief selected foreign candidate %s", *chosen.CandidateRef)
	}
	var result store.ContentRef
	for _, out := range report.Outputs {
		if out.ArtifactType == deliberate.ImplementationReportV2 {
			result = out.Content
		}
	}
	if result.BlobRef == "" {
		t.Fatal("factual report has no typed published result")
	}
	raw, e := reader.ReadBlob(result)
	if e != nil {
		t.Fatal(e)
	}
	var actual deliberate.ImplementationReportV2Wire
	if json.Unmarshal(raw, &actual) != nil || actual.Schema != deliberate.ImplementationReportV2 || actual.ImplementationBriefRef != briefRef || actual.TerminalDisposition != "unresolved" || len(actual.Report.Obligations) != len(brief.Obligations) || len(actual.Report.OriginalRisks) != len(brief.Risks) {
		t.Fatalf("factual report misstates selected brief: %s", raw)
	}
	for i, ob := range brief.Obligations {
		row := actual.Report.Obligations[i]
		if row.ObligationRef != ob.Ref || row.Kind != ob.Kind || row.Evidence.EvidenceUnavailableReason == nil || ob.Kind == "implementation" && row.Outcome != "not_implemented" || ob.Kind == "verification" && row.Performance != "not_performed" {
			t.Fatalf("factual obligation %d differs from selected brief: %+v / %+v", i, ob, row)
		}
	}
	for i, risk := range brief.Risks {
		row := actual.Report.OriginalRisks[i]
		if row.RiskRef != risk.Ref || row.Exposure != "remaining" || row.Evidence.EvidenceUnavailableReason == nil {
			t.Fatalf("factual risk %d differs from selected brief: %+v / %+v", i, risk, row)
		}
	}
	terminalRaw, e := reader.ReadBlob(state.Terminal.Content)
	if e != nil {
		t.Fatal(e)
	}
	var terminal struct {
		Disposition  string            `json:"disposition"`
		EvidenceRefs []run.ArtifactRef `json:"evidence_refs"`
	}
	if json.Unmarshal(terminalRaw, &terminal) != nil || terminal.Disposition != "unresolved" {
		t.Fatalf("native terminal falsely certifies implementation: %s", terminalRaw)
	}
	found := false
	for _, ref := range terminal.EvidenceRefs {
		found = found || ref.ArtifactType == deliberate.ImplementationReportV2 && ref.Content == result
	}
	if !found {
		t.Fatalf("native terminal lacks exact factual report: %s", terminalRaw)
	}
}

func hasNativeStep(state run.State, name string) bool {
	for _, step := range state.Steps {
		if step.StepRef == name {
			return true
		}
	}
	return false
}

// Disabled stages are real user configuration, not a fixture responder
// shortcut. Each path still uses the installed executable and captured seed.
func TestCompositionInstalledPartialStageJourneys(t *testing.T) {
	binary := activateInstalledTestBundle(t)
	for _, tc := range []struct {
		name, profile, stage string
		want                 int
		rationale            string
	}{
		{"review-only", "aria", "review", 1, "The selected Review completed and its factual result is the final enabled-stage result."},
		{"one-member-framing-only", "aria", "framing", 4, "Framing is complete. The selected Problem portfolio is the final result because Options is disabled."},
		{"chorus-framing-only", "contrasto", "framing", 13, "Framing is complete. The selected Problem portfolio is the final result because Options is disabled."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			bundle := writeManagedFixtureReviewBundle(t, root)
			configPath := installUserConfig(t, root, directCatalogYAML("/forbidden/external-client", []string{"generalist-primary"}))
			profilesPath := filepath.Join(filepath.Dir(configPath), "profiles.yaml")
			source, e := os.ReadFile(profilesPath)
			if e != nil {
				t.Fatal(e)
			}
			var catalog map[string]any
			if e = yaml.Unmarshal(source, &catalog); e != nil {
				t.Fatal(e)
			}
			entries, ok := catalog["profiles"].([]any)
			if !ok {
				t.Fatal("installed profile catalog lacks profiles")
			}
			found := false
			for _, raw := range entries {
				p, ok := raw.(map[string]any)
				if !ok {
					t.Fatal("profile is not YAML mapping")
				}
				if p["profile_id"] != tc.profile {
					continue
				}
				found = true
				prompts, ok := p["prompt_refs"].(map[string]any)
				if !ok {
					t.Fatal("profile prompt refs unavailable")
				}
				for _, key := range []string{"options_chorus", "posture"} {
					delete(p, key)
				}
				for _, key := range []string{"options_input_display", "option_generation", "option_evaluation", "option_choice_display", "implementation_disposition_display"} {
					delete(prompts, key)
				}
				if tc.stage == "review" {
					for _, key := range []string{"framing_strategy", "framing", "framing_chorus", "question_policy"} {
						delete(p, key)
					}
					for _, key := range []string{"framing_input_display", "framing_ballot", "framing_counsel", "framing_question_generation", "framing_questions_display", "remediation_portfolio_display"} {
						delete(prompts, key)
					}
				}
			}
			if !found {
				t.Fatalf("profile %s absent", tc.profile)
			}
			edited, e := yaml.Marshal(catalog)
			if e != nil {
				t.Fatal(e)
			}
			if e = os.WriteFile(profilesPath, edited, 0600); e != nil {
				t.Fatal(e)
			}
			observe := journeyOracle(t, "partial__"+tc.name)
			command := func(argv ...string) map[string]any {
				t.Helper()
				var out, errors bytes.Buffer
				cmd := exec.CommandContext(context.Background(), binary, argv...)
				cmd.Stdout = &out
				cmd.Stderr = &errors
				if err := cmd.Run(); err != nil {
					t.Fatalf("physical binary %s %v: %v stdout=%s stderr=%s", binary, argv, err, out.String(), errors.String())
				}
				var result map[string]any
				if json.Unmarshal(out.Bytes(), &result) != nil {
					t.Fatalf("invalid command result: %s", out.Bytes())
				}
				observe(result)
				return result
			}
			initial := command("sing", "--profile", tc.profile, "--focus", "design-review", "--review-bundle", bundle, "--catalog", "fixture")
			path, ok := initial["run"].(string)
			if !ok || path == "" {
				t.Fatalf("partial ingress has no run: %v", initial)
			}
			answer := func(name string, body map[string]any) {
				t.Helper()
				state := readState(t, path)
				if state.PendingInteraction == nil {
					t.Fatalf("partial %s lacks pending interaction", name)
				}
				wire, e := json.Marshal(body)
				if e != nil {
					t.Fatal(e)
				}
				file := filepath.Join(root, name+".yaml")
				if e = os.WriteFile(file, []byte(fmt.Sprintf("cue_schema: chorus-review.cue-response.v2\ninteraction_ref: %s\nresponse: %s\n", state.PendingInteraction.InteractionRef, wire)), 0600); e != nil {
					t.Fatal(e)
				}
				command("cue", path, "--answer", file)
			}
			for _, input := range []string{filepath.Join(root, "input"), filepath.Dir(configPath), bundle} {
				if e = os.RemoveAll(input); e != nil {
					t.Fatal(e)
				}
			}
			state := readState(t, path)
			if tc.stage == "review" {
				// The completion identity publishes the satisfied Review
				// composition automatically; the Review-only journey ends at
				// its ordinary terminal with zero operator approvals.
				state = readState(t, path)
				if state.Run.Status != "terminal" || state.Terminal == nil || state.PendingInteraction != nil {
					t.Fatalf("review-only initial sing did not complete: %+v", state.Run)
				}
			}
			for i := 0; i < 16; i++ {
				state = readState(t, path)
				if state.Run.Status == "terminal" {
					break
				}
				if state.PendingInteraction == nil {
					command("sing", "--run", path)
					continue
				}
				reader, _, e := store.OpenReader(path)
				if e != nil {
					t.Fatal(e)
				}
				raw, e := reader.ReadBlob(state.PendingInteraction.Brief)
				if e != nil {
					t.Fatal(e)
				}
				var brief map[string]any
				if json.Unmarshal(raw, &brief) != nil {
					t.Fatalf("partial interaction brief %s", raw)
				}
				facts := func(key string) any {
					m, ok := brief["facts"].(map[string]any)
					if !ok || m[key] == nil {
						t.Fatalf("partial brief lacks %s: %s", key, raw)
					}
					return m[key]
				}
				var body map[string]any
				switch brief["family"] {
				case "framing_input":
					body = map[string]any{"response_schema": "chorus-review.framing-input-response.v2", "action": "use_presented", "presented_input_ref": facts("presented_input_ref")}
				case "framing_questions":
					body = recovery051QuestionAnswer(t, raw)
				case "framing_portfolio":
					problem := journey051AuthoredProblem(journey051SelectedFindings(t, reader, state))
					portfolio := deliberate.ProblemPortfolioV1{Strategy: journey051Strategy, ProblemCountRationale: journey051CountBasis, Problems: []deliberate.ProblemV1{problem}}
					body = map[string]any{"response_schema": "chorus-review.problem-portfolio-response.v1", "action": "authorize_complete_portfolio", "facts_ref": brief["origin_root"], "portfolio": portfolio, "preparation": "manual"}
				default:
					t.Fatalf("disabled stage presented unexpected %v: %s", brief["family"], raw)
				}
				answer(fmt.Sprintf("partial-%d", i), body)
			}
			state = readState(t, path)
			if state.Run.Status != "terminal" || state.Terminal == nil || state.PendingInteraction != nil || managedFixtureProcessCount(state) != tc.want {
				t.Fatalf("partial %s terminal/process mismatch: status=%s terminal=%v count=%d want=%d", tc.name, state.Run.Status, state.Terminal, managedFixtureProcessCount(state), tc.want)
			}
			if hasNativeStep(state, "options_input") || hasNativeStep(state, "options_generate") || hasNativeStep(state, "option_choice") || hasNativeStep(state, "implementation_report") || tc.stage == "review" && hasNativeStep(state, "framing_input") {
				t.Fatal("partial-stage run invented later stage")
			}
			if tc.stage == "framing" && !hasNativeStep(state, "framing_input") {
				t.Fatal("Framing-only omitted selected Framing input")
			}
			reader, _, e := store.OpenReader(path)
			if e != nil {
				t.Fatal(e)
			}
			logged, e := run.ReadReducedRunLogV2(reader, path)
			if e != nil || logged.FirstUnreadable != nil {
				t.Fatalf("partial terminal log is not admitted: %v", e)
			}
			last := "review_completion"
			wantArtifact := "chorus-review.review-completion.v1"
			if tc.stage == "framing" {
				last = "framing_portfolio"
				wantArtifact = "chorus-review.framing-output.v2"
			}
			finished, ok := logged.State.Steps[last]
			if !ok || finished.Outcome != "completed" || finished.Status != "closed" {
				t.Fatalf("partial last stage %s did not finish completed: %+v", last, finished)
			}
			terminalBytes, e := reader.ReadBlob(state.Terminal.Content)
			if e != nil {
				t.Fatal(e)
			}
			var terminal struct {
				Disposition  string            `json:"disposition"`
				Rationale    string            `json:"rationale"`
				EvidenceRefs []run.ArtifactRef `json:"evidence_refs"`
			}
			if json.Unmarshal(terminalBytes, &terminal) != nil || terminal.Disposition != "completed" || terminal.Rationale != tc.rationale || len(terminal.EvidenceRefs) != 1 || terminal.EvidenceRefs[0].ArtifactType != wantArtifact {
				t.Fatalf("partial terminal is not typed completed last-stage output: %s", terminalBytes)
			}
			if _, e = reader.ReadBlob(terminal.EvidenceRefs[0].Content); e != nil {
				t.Fatal(e)
			}
			if tc.stage == "review" {
				// J12: the review-only endpoint binds the actual completion
				// record, not a summarized replacement or an approval.
				record, e := reader.ReadBlob(terminal.EvidenceRefs[0].Content)
				if e != nil {
					t.Fatal(e)
				}
				var completion run.ReviewCompletionRecordV1
				if json.Unmarshal(record, &completion) != nil || completion.CompletionSchema != run.ReviewCompletionArtifactV1 || completion.ProcessingOutcome != "completed" || state.ReviewControl.CompletedReviewRef == nil || terminal.EvidenceRefs[0].Content != *state.ReviewControl.CompletedReviewRef || state.ReviewControl.ApprovedReviewRecordRef != nil {
					t.Fatalf("review-only terminal evidence is not the actual completion record: %s", record)
				}
			}
			rooted := false
			for _, step := range state.Steps {
				for _, out := range step.Outputs {
					if out == terminal.EvidenceRefs[0] {
						rooted = true
					}
				}
			}
			if !rooted {
				t.Fatalf("partial completed output is absent from logged stage publications: %+v", terminal.EvidenceRefs[0])
			}
			assertManagedFixtureAttempts(t, path)
			archived := filepath.Join(root, "partial.chorus")
			command("archive", path, "--output", archived)
			image, e := archive.Open(archived)
			if e != nil {
				t.Fatal(e)
			}
			if !reflect.DeepEqual(state, image.AdmittedRunState()) {
				t.Fatal("partial archived state differs from logged live state")
			}
			if command("listen", "--format", "json", archived)["status"] != "terminal" {
				t.Fatal("partial archived Listen is not terminal")
			}
		})
	}
}

// Public failure transport for the full-graph contextual no-progress refusal
// (T004): an attached continuation over a residual pending-capture run exits 1
// with the existing sing_failed schema, names the actual owning step and
// attempt on stderr, keeps the run locators available, and appends no
// synthetic execution fact to the unchanged genuine progress.
func TestAttachedNoProgressFailure(t *testing.T) {
	j := startBoundaryJourney(t, "aria-fixture", "design-review-fixture", nil)
	j.approveReview()
	j.answerDefault("framing-input")
	j.answerDefault("framing-answers")
	j.answerDefault("portfolio")
	j.answerDefault("options-input")
	j.boundary("options", "option_choice", "option_choice")

	reader, _, err := store.OpenReader(j.path)
	if err != nil {
		t.Fatal(err)
	}
	logged, err := run.ReadReducedRunLogV2(reader, j.path)
	if err != nil || logged.FirstUnreadable != nil {
		t.Fatal(err)
	}
	cut := 0
	for i, entry := range logged.Entries {
		if entry.Kind == "attempt_finished" && entry.StepRef != nil && *entry.StepRef == "options_generate" && cut == 0 {
			cut = i + 1
			break
		}
	}
	if cut == 0 {
		t.Fatal("journey lacks its first finished options generation attempt")
	}
	raw, err := os.ReadFile(filepath.Join(j.path, store.RunLogV2Name))
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.SplitAfter(raw, []byte{'\n'})
	if err := os.WriteFile(filepath.Join(j.path, store.RunLogV2Name), bytes.Join(lines[:cut], nil), 0600); err != nil {
		t.Fatal(err)
	}
	reader, _, err = store.OpenReader(j.path)
	if err != nil {
		t.Fatal(err)
	}
	blocked, err := run.ReadReducedRunLogV2(reader, j.path)
	if err != nil || blocked.FirstUnreadable != nil {
		t.Fatalf("truncated journey log unreadable: %v %+v", err, blocked.FirstUnreadable)
	}
	marker := blocked.State.PendingAttemptArtifact
	if marker == "" {
		t.Fatal("truncated journey lacks its pending attempt artifact marker")
	}
	report := readReport(t, filepath.Join(j.path, "report.md"))
	processes := managedFixtureProcessCount(readState(t, j.path))

	var out, stderr bytes.Buffer
	cmd := exec.CommandContext(context.Background(), j.binary, "sing", "--run", j.path)
	cmd.Stdout = &out
	cmd.Stderr = &stderr
	exit := 0
	if err := cmd.Run(); err != nil {
		var stopped *exec.ExitError
		if !errors.As(err, &stopped) {
			t.Fatalf("attached no-progress continuation: %v stdout=%s stderr=%s", err, out.String(), stderr.String())
		}
		exit = stopped.ExitCode()
	}
	if exit != 1 {
		t.Fatalf("attached no-progress continuation exited %d: stdout=%s stderr=%s", exit, out.String(), stderr.String())
	}
	var result map[string]any
	if err := json.Unmarshal(out.Bytes(), &result); err != nil || result["schema_version"] != "chorus-review.command-result.v2" || result["command"] != "sing" || result["outcome"] != "failed" || result["failure_code"] != "sing_failed" {
		t.Fatalf("failure result lost its sing_failed schema: %s", out.String())
	}
	if runLocator, _ := result["run"].(string); runLocator == "" || runLocator != j.path {
		t.Fatalf("failure result lost its run locator: %v", result["run"])
	}
	if logLocator, _ := result["log"].(string); logLocator == "" {
		t.Fatal("failure result lost its log locator")
	}
	if !strings.Contains(stderr.String(), "sing:") || !strings.Contains(stderr.String(), "options_generate") || !strings.Contains(stderr.String(), marker) || !strings.Contains(stderr.String(), "recorded association") {
		t.Fatalf("stderr lost its owning step/attempt diagnosis: %s", stderr.String())
	}

	after, err := run.ReadReducedRunLogV2(reader, j.path)
	if err != nil || after.FirstUnreadable != nil {
		t.Fatalf("refusal damaged the journey log: %v %+v", err, after.FirstUnreadable)
	}
	if after.State.LastSequence != blocked.State.LastSequence || !reflect.DeepEqual(after.State.Steps, blocked.State.Steps) || after.State.PendingAttemptArtifact != marker {
		t.Fatal("in-process refusal recorded synthetic progress or cleared the blocked marker")
	}
	if len(after.Entries) != len(blocked.Entries) {
		t.Fatal("in-process refusal appended execution facts")
	}
	if !bytes.Equal(readReport(t, filepath.Join(j.path, "report.md")), report) {
		t.Fatal("refusal changed the published report")
	}
	if managedFixtureProcessCount(readState(t, j.path)) != processes {
		t.Fatal("refusal replayed a producer")
	}
}

// TestAttachedReentryBoundaries proves the three attached-path controller-death
// re-entry timings from the quickstart termination map with actual installed
// CLI processes and actual external fixture clients. Each cell kills a real
// cue continuation at a deterministic fixture-client boundary: T1 holds the
// Counsel client before its actual call start, T2 holds it inside the MCP
// exchange after the call-start marker, and T3 admits two Counsel members and
// holds the third before settlement. The cells record the PID/process
// identity, the native event and log prefix establishing each timing, the
// kill/join result, and the later argv/output/log/counters: a killed
// controller owes no response, and each later invocation reaches the retained
// cleanup-capacity refusal naming the exact captured attempt without blind
// retry, invented success or producer replay. No synthetic log cut produces
// the observed prefixes. The with-permission completion legs (authorized
// resume, uncertain retry and missing-effect finishing) stay with the
// existing synthetic cut controls in internal/run, which hold permission by
// construction; a hard-killed external dispatch can never gain it, because
// every physical-coverage source is controller-owned.
func TestAttachedReentryBoundaries(t *testing.T) {
	requireAttachedPIDTrace(t)
	helper := filepath.Join(t.TempDir(), "fakeclient")
	if output, err := (exec.Command("go", "build", "-o", helper, "../inference/testdata/fakeclient")).CombinedOutput(); err != nil {
		t.Fatalf("build offline fakeclient: %v\n%s", err, output)
	}

	// reentryJourney drives the installed binary with an external fakeclient
	// target catalog, so every producer is a real observable process.
	type reentryJourney struct {
		t       *testing.T
		binary  string
		root    string
		path    string
		command func(argv ...string) map[string]any
	}
	startJourney := func(profile string, aliases []string) *reentryJourney {
		t.Helper()
		binary := activateInstalledTestBundle(t)
		root := t.TempDir()
		bundle := writeManagedFixtureReviewBundle(t, root)
		catalog := "catalog_version: 4\nclients:\n  - client_ref: controlled\n    wiring_kind: mcp_stdio\n    client_executable_path: " + helper + "\n    client_declared_controls: {}\n    submission_wiring:\n      stdin_source: executor_request\n      argv: [\"{client_executable}\", \"{mcp_config}\"]\n      mcp_config:\n        mcpServers:\n          chorus:\n            command: \"{server_binary}\"\n            args: [\"mcp-submit\", \"{evidence_dir}\", \"{nonce}\", \"{schema_sha256}\", \"{lifetime_ms}\"]\n    limits: {timeout_ms: 20000, term_grace_ms: 200, max_stdout_bytes: 1048576, max_stderr_bytes: 1048576}\n    client_options: {}\naliases:\n"
		for _, alias := range aliases {
			catalog += "  - alias: " + alias + "\n    realization: {client_ref: controlled, model: fixture-v2, model_options: {temperature: 0, max_output_tokens: 4096}, supported_projection_refs: [review-response-v1-shared-v2, raw-finding-ballot-response-v2-shared, semantic-framing-questions-v1-shared, problem-counsel-v2-shared, framed-option-candidates-general-v2-shared, framed-option-evaluations-v2-shared], dispatch_options: {same_prefix_follower_offset_ms: 5}}\n"
		}
		installUserConfig(t, root, catalog)
		j := &reentryJourney{t: t, binary: binary, root: root}
		j.command = func(argv ...string) map[string]any {
			t.Helper()
			var out, errors bytes.Buffer
			cmd := exec.CommandContext(context.Background(), binary, argv...)
			cmd.Stdout, cmd.Stderr = &out, &errors
			if err := cmd.Run(); err != nil {
				t.Fatalf("physical binary %s %v: %v stdout=%s stderr=%s", binary, argv, err, out.String(), errors.String())
			}
			var result map[string]any
			if err := json.Unmarshal(out.Bytes(), &result); err != nil {
				t.Fatalf("invalid command result %s: %v", out.String(), err)
			}
			return result
		}
		initial := j.command("sing", "--profile", profile, "--focus", "design-review", "--review-bundle", bundle)
		path, ok := initial["run"].(string)
		if !ok || initial["status"] != "awaiting_input" || path == "" {
			t.Fatalf("reentry journey ingress %v", initial)
		}
		j.path = path
		return j
	}
	pendingBrief := func(j *reentryJourney) []byte {
		t.Helper()
		state := readState(t, j.path)
		if state.PendingInteraction == nil {
			t.Fatalf("journey lacks its pending interaction: %+v", state.Run)
		}
		reader, _, err := store.OpenReader(j.path)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := reader.ReadBlob(state.PendingInteraction.Brief)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	answer := func(j *reentryJourney, name string, body map[string]any) {
		t.Helper()
		state := readState(t, j.path)
		if state.PendingInteraction == nil {
			t.Fatalf("%s lacks its pending interaction", name)
		}
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(j.root, name+".yaml")
		if err := os.WriteFile(file, []byte(fmt.Sprintf("cue_schema: chorus-review.cue-response.v2\ninteraction_ref: %s\nresponse: %s\n", state.PendingInteraction.InteractionRef, encoded)), 0600); err != nil {
			t.Fatal(err)
		}
		j.command("cue", j.path, "--answer", file)
	}
	requireBoundary := func(j *reentryJourney, wantStage, wantStep, wantFamily string) run.State {
		t.Helper()
		state := readState(t, j.path)
		if state.Run.Status != "awaiting_input" || state.PendingInteraction == nil {
			t.Fatalf("boundary %s: run status=%s pending=%v", wantStep, state.Run.Status, state.PendingInteraction)
		}
		if state.NextStepRef == nil || *state.NextStepRef != wantStep {
			t.Fatalf("boundary %s: next step %v", wantStep, state.NextStepRef)
		}
		owner, ok := journeyStep(state, wantStep)
		if !ok || owner.StageRef != wantStage {
			t.Fatalf("boundary %s lacks its owning %s step: %+v", wantStep, wantStage, owner)
		}
		var brief struct {
			Family string `json:"family"`
			Label  struct {
				Type string `json:"type"`
			} `json:"label"`
		}
		if json.Unmarshal(pendingBrief(j), &brief) != nil {
			t.Fatalf("boundary %s brief unreadable", wantStep)
		}
		family := brief.Family
		if family == "" {
			family = brief.Label.Type
		}
		if family != wantFamily {
			t.Fatalf("boundary %s presented family %q, want %q", wantStep, family, wantFamily)
		}
		return state
	}
	// seedQuestions parks the external-client journey at its published
	// Questions boundary and returns the standing text-answer body for the
	// counsel-dispatching cue.
	seedQuestions := func(j *reentryJourney) map[string]any {
		t.Helper()
		// The completed Review basis parks the journey at the framing input
		// directly, so the seed answers that presentation.
		var brief struct {
			Facts struct {
				PresentedInputRef map[string]any `json:"presented_input_ref"`
			} `json:"facts"`
		}
		raw := pendingBrief(j)
		if json.Unmarshal(raw, &brief) != nil || brief.Facts.PresentedInputRef["blob_ref"] == nil {
			t.Fatalf("framing input brief lacks its presented input: %s", raw)
		}
		answer(j, "framing-input", map[string]any{"response_schema": "chorus-review.framing-input-response.v2", "action": "use_presented", "presented_input_ref": brief.Facts.PresentedInputRef})
		requireBoundary(j, "framing", "framing_questions", "framing_questions")
		return recovery051QuestionAnswer(t, pendingBrief(j))
	}

	// counselCounts reads the current admitted Counsel log prefix. A torn
	// trailing line during the concurrent kill target reads as not ready.
	counselCounts := func(path string) map[string]int {
		reader, _, err := store.OpenReader(path)
		if err != nil {
			return nil
		}
		logged, err := run.ReadReducedRunLogV2(reader, path)
		if err != nil || logged.FirstUnreadable != nil {
			return nil
		}
		observed := map[string]int{}
		for _, entry := range logged.Entries {
			if entry.StepRef == nil || *entry.StepRef != "framing_counsel" {
				continue
			}
			observed[entry.Kind]++
		}
		return observed
	}
	counselAttemptIDs := func(path string, kind string) []string {
		reader, _, err := store.OpenReader(path)
		if err != nil {
			t.Fatal(err)
		}
		logged, err := run.ReadReducedRunLogV2(reader, path)
		if err != nil || logged.FirstUnreadable != nil {
			t.Fatalf("attached cell log unreadable: %v %+v", err, logged.FirstUnreadable)
		}
		ids := []string{}
		for _, entry := range logged.Entries {
			if entry.StepRef == nil || *entry.StepRef != "framing_counsel" || entry.Kind != kind {
				continue
			}
			id, _ := entry.Facts["attempt_id"].(string)
			if id == "" {
				t.Fatalf("counsel %s lacks its attempt identity: %+v", kind, entry)
			}
			ids = append(ids, id)
		}
		return ids
	}

	type heldFixture struct {
		task, role string
		pid        int
	}
	heldFixtures := func(events string) []heldFixture {
		raw, err := os.ReadFile(events)
		if err != nil {
			return nil
		}
		held, seen := []heldFixture{}, map[heldFixture]bool{}
		for _, line := range strings.Split(string(raw), "\n") {
			fields := strings.Fields(line)
			if len(fields) != 4 || fields[0] != "start" || !strings.HasPrefix(fields[1], "framing-counsel-") {
				continue
			}
			pid, err := strconv.Atoi(fields[3])
			if err != nil {
				continue
			}
			item := heldFixture{fields[1], fields[2], pid}
			if !seen[item] {
				seen[item] = true
				held = append(held, item)
			}
		}
		return held
	}
	childrenOf := func(pid int) map[int]bool {
		tasks, err := os.ReadDir(fmt.Sprintf("/proc/%d/task", pid))
		if err != nil {
			return map[int]bool{}
		}
		children := map[int]bool{}
		for _, task := range tasks {
			raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/task/%s/children", pid, task.Name()))
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
			for _, field := range strings.Fields(string(raw)) {
				child, err := strconv.Atoi(field)
				if err != nil {
					t.Fatal(err)
				}
				children[child] = true
			}
		}
		return children
	}
	pidfdOpen := func(pid int) int {
		t.Helper()
		fd, err := openAttachedPIDTrace(pid)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = unix.Close(fd) })
		return fd
	}
	pidLive := func(fd int) bool {
		poll := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
		ready, err := unix.Poll(poll, 0)
		return err == nil && ready == 0
	}
	pidJoin := func(fd int, sig unix.Signal, what string) {
		if err := signalAttachedPIDTrace(fd, sig); err != nil {
			t.Fatalf("signal orphaned %s: %v", what, err)
		}
		poll := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			if ready, _ := unix.Poll(poll, 200); ready == 1 {
				return
			}
		}
		t.Fatalf("orphaned %s did not exit after %v", what, sig)
	}

	type deathController struct {
		command *exec.Cmd
		stdout  *bytes.Buffer
		stderr  *bytes.Buffer
		joined  bool
	}
	startCue := func(j *reentryJourney, name string, body map[string]any) *deathController {
		t.Helper()
		state := readState(t, j.path)
		if state.PendingInteraction == nil {
			t.Fatalf("%s lacks its pending interaction", name)
		}
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(j.root, name+".yaml")
		if err := os.WriteFile(file, []byte(fmt.Sprintf("cue_schema: chorus-review.cue-response.v2\ninteraction_ref: %s\nresponse: %s\n", state.PendingInteraction.InteractionRef, encoded)), 0600); err != nil {
			t.Fatal(err)
		}
		c := &deathController{stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}}
		c.command = exec.Command(j.binary, "cue", j.path, "--answer", file)
		c.command.Stdout, c.command.Stderr = c.stdout, c.stderr
		if err := c.command.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if !c.joined {
				_ = c.command.Process.Kill()
				_ = c.command.Wait()
				c.joined = true
			}
		})
		return c
	}
	killJoin := func(c *deathController) string {
		t.Helper()
		if err := c.command.Process.Kill(); err != nil {
			t.Fatal(err)
		}
		death := c.command.Wait()
		c.joined = true
		if death == nil || c.command.ProcessState == nil {
			t.Fatal("attached controller was not killed and reaped")
		}
		if ws, ok := c.command.ProcessState.Sys().(syscall.WaitStatus); !ok || !ws.Signaled() {
			t.Fatalf("attached controller died by itself instead of the kill: %v", death)
		}
		if c.stdout.Len() != 0 {
			t.Fatalf("killed attached controller owed no response but emitted: %s", c.stdout.String())
		}
		return death.Error()
	}
	waitUntil := func(timeout time.Duration, what string, ready func() bool, diag func() string) {
		t.Helper()
		deadline := time.Now().Add(timeout)
		for time.Now().Before(deadline) {
			if ready() {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("attached cell never reached: %s; diag: %s", what, diag())
	}
	// requireRefusal proves the later invocation reaches the retained
	// cleanup-capacity refusal for the exact captured attempt, with no blind
	// retry, invented success, new recovery presentation or producer replay,
	// and that a repeated invocation refuses identically.
	requireRefusal := func(j *reentryJourney, cut map[string]int, admittedIDs []string, attempt string) {
		t.Helper()
		for round := 1; round <= 2; round++ {
			var out, errors bytes.Buffer
			cmd := exec.Command(j.binary, "sing", "--run", j.path)
			cmd.Stdout, cmd.Stderr = &out, &errors
			if err := cmd.Run(); err == nil {
				t.Fatalf("later sing round %d succeeded over an unpermitted captured attempt: %s", round, out.String())
			}
			var result map[string]any
			if json.Unmarshal(out.Bytes(), &result) != nil || result["schema_version"] != "chorus-review.command-result.v2" || result["command"] != "sing" || result["outcome"] != "failed" || result["failure_code"] != "sing_failed" {
				t.Fatalf("later sing round %d lost its sing_failed result: %s", round, out.String())
			}
			if runLocator, _ := result["run"].(string); runLocator != j.path {
				t.Fatalf("later sing round %d lost its run locator: %v", round, result)
			}
			diagnostic := errors.String()
			if !strings.Contains(diagnostic, "cleanup-capacity-unestablished") || !strings.Contains(diagnostic, attempt) || !strings.Contains(diagnostic, `task="framing_counsel"`) {
				t.Fatalf("later sing round %d did not retain the named refusal: %s", round, diagnostic)
			}
			if current := counselCounts(j.path); !reflect.DeepEqual(current, cut) {
				t.Fatalf("later sing round %d retried or invented counsel progress: %v -> %v", round, cut, current)
			}
			for _, id := range counselAttemptIDs(j.path, "attempt_finished") {
				if !slices.Contains(admittedIDs, id) {
					t.Fatalf("later sing round %d replayed a pre-death admission: %s", round, id)
				}
			}
			state := readState(t, j.path)
			if state.PendingInteraction != nil {
				t.Fatalf("later sing round %d presented a recovery over unpermitted captured work: %+v", round, state.PendingInteraction)
			}
			if _, ok := journeyStepOutput(state, "framing_counsel", "chorus-review.counsel-wave.v1"); ok {
				t.Fatalf("later sing round %d published counsel without permission", round)
			}
		}
	}
	// diagCue explains an unfulfilled cut wait: the killed-target cue's own
	// stderr, the fixture hold events, the counsel log prefix and run state.
	diagCue := func(j *reentryJourney, c *deathController, events string) func() string {
		return func() string {
			state := readState(t, j.path)
			position := state.Run.Status
			if state.PendingInteraction != nil && state.NextStepRef != nil {
				position = *state.NextStepRef
			}
			raw, _ := os.ReadFile(events)
			return fmt.Sprintf("cue stderr=%s events=%q counts=%v state=%s", c.stderr.String(), string(raw), counselCounts(j.path), position)
		}
	}

	t.Run("authorized_before_start", func(t *testing.T) {
		j := startJourney("aria", []string{"generalist-primary"})
		answers := seedQuestions(j)
		private := t.TempDir()
		events, calls := filepath.Join(private, "events"), filepath.Join(private, "calls")
		t.Setenv("CHORUS_FIXTURE_PARALLEL_DIR", private)
		t.Setenv("CHORUS_FIXTURE_PARALLEL_TASK_PREFIX", "framing-counsel-")
		t.Setenv("CHORUS_FIXTURE_COUNT_FILE", calls)
		c := startCue(j, "framing-answers", answers)
		diag := diagCue(j, c, events)
		var held heldFixture
		waitUntil(60*time.Second, "authorized counsel client never reached its pre-call hold", func() bool {
			clients := heldFixtures(events)
			if len(clients) != 1 {
				return false
			}
			held = clients[0]
			counts := counselCounts(j.path)
			return counts["call_authorized"] == 1 && counts["attempt_started"] == 1 && counts["attempt_finished"] == 0
		}, diag)
		if raw, err := os.ReadFile(calls); !errors.Is(err, os.ErrNotExist) && (err != nil || len(raw) != 0) {
			t.Fatalf("authorized-but-never-started counsel client already began its call: %q %v", raw, err)
		}
		controllerFD, clientFD := pidfdOpen(c.command.Process.Pid), pidfdOpen(held.pid)
		if !pidLive(controllerFD) || !pidLive(clientFD) {
			t.Fatal("authorized cut lacked live controller and held client identity")
		}
		cut := counselCounts(j.path)
		started := counselAttemptIDs(j.path, "attempt_started")
		if len(started) != 1 {
			t.Fatalf("authorized cut retained %d counsel attempts: %v", len(started), started)
		}
		death := killJoin(c)
		t.Logf("T1 kill/join: %s (controller pid %d, held client pid %d)", death, c.command.Process.Pid, held.pid)
		pidJoin(clientFD, unix.SIGKILL, "held never-started counsel client")
		t.Setenv("CHORUS_FIXTURE_PARALLEL_DIR", "")
		t.Setenv("CHORUS_FIXTURE_COUNT_FILE", "")
		// The later invocation observes the captured never-started work and
		// refuses to launch it without physical permission, twice identically.
		requireRefusal(j, cut, nil, started[0])
	})

	t.Run("started_before_admission", func(t *testing.T) {
		j := startJourney("aria", []string{"generalist-primary"})
		answers := seedQuestions(j)
		private := t.TempDir()
		events, calls := filepath.Join(private, "events"), filepath.Join(private, "calls")
		t.Setenv("CHORUS_FIXTURE_PARALLEL_DIR", private)
		t.Setenv("CHORUS_FIXTURE_PARALLEL_TASK_PREFIX", "framing-counsel-")
		t.Setenv("CHORUS_FIXTURE_COUNT_FILE", calls)
		t.Setenv("CHORUS_FIXTURE_COOPERATIVE_HOLD", "1")
		c := startCue(j, "framing-answers", answers)
		diag := diagCue(j, c, events)
		var held heldFixture
		waitUntil(60*time.Second, "started counsel client never reached its in-exchange hold", func() bool {
			clients := heldFixtures(events)
			if len(clients) != 1 {
				return false
			}
			held = clients[0]
			if raw, err := os.ReadFile(calls); err != nil || len(raw) == 0 {
				return false
			}
			counts := counselCounts(j.path)
			return counts["call_authorized"] == 1 && counts["attempt_started"] == 1 && counts["attempt_finished"] == 0
		}, diag)
		if raw, err := os.ReadFile(calls); err != nil || strings.TrimSpace(string(raw)) != "call" {
			t.Fatalf("started cut lacks its actual call-start marker: %q %v", raw, err)
		}
		// The in-exchange hold runs after the managed MCP server child spawned;
		// its live presence is the native event that the actual call began.
		servers := childrenOf(held.pid)
		if len(servers) == 0 {
			t.Fatal("started cut lacked its live managed MCP server exchange child")
		}
		serverFDs := map[int]int{}
		for pid := range servers {
			serverFDs[pid] = pidfdOpen(pid)
		}
		controllerFD, clientFD := pidfdOpen(c.command.Process.Pid), pidfdOpen(held.pid)
		if !pidLive(controllerFD) || !pidLive(clientFD) {
			t.Fatal("started cut lacked live controller and client identity")
		}
		cut := counselCounts(j.path)
		started := counselAttemptIDs(j.path, "attempt_started")
		if len(started) != 1 {
			t.Fatalf("started cut retained %d counsel attempts: %v", len(started), started)
		}
		death := killJoin(c)
		t.Logf("T2 kill/join: %s (controller pid %d, started client pid %d)", death, c.command.Process.Pid, held.pid)
		pidJoin(clientFD, unix.SIGTERM, "held started counsel client")
		for pid, fd := range serverFDs {
			if pidLive(fd) {
				pidJoin(fd, unix.SIGKILL, fmt.Sprintf("orphaned managed MCP server %d", pid))
			}
		}
		t.Setenv("CHORUS_FIXTURE_PARALLEL_DIR", "")
		t.Setenv("CHORUS_FIXTURE_COUNT_FILE", "")
		t.Setenv("CHORUS_FIXTURE_COOPERATIVE_HOLD", "")
		// The later invocation reaches the retained refusal for the
		// started-uncertain work with no blind replacement or invented success.
		requireRefusal(j, cut, nil, started[0])
	})

	t.Run("admitted_before_publication", func(t *testing.T) {
		j := startJourney("contrasto", []string{"systems-architect-primary", "product-manager-primary", "documentation-writer-primary", "qa-contracts-primary", "runtime-reliability-primary", "radical-pragmatist-primary"})
		answers := seedQuestions(j)
		private := t.TempDir()
		events := filepath.Join(private, "events")
		t.Setenv("CHORUS_FIXTURE_PARALLEL_DIR", private)
		t.Setenv("CHORUS_FIXTURE_PARALLEL_TASK_PREFIX", "framing-counsel-")
		c := startCue(j, "framing-answers", answers)
		diag := diagCue(j, c, events)
		// Release real Counsel members one admission at a time; the third member
		// stays held, leaving the wave settled by nobody.
		waitUntil(120*time.Second, "three real counsel members never reached their holds", func() bool {
			return len(heldFixtures(events)) == 3
		}, diag)
		releaseHeld := func(index int) heldFixture {
			t.Helper()
			ordered := heldFixtures(events)
			if index >= len(ordered) {
				t.Fatalf("counsel member %d never held: %v", index, ordered)
			}
			candidate := ordered[index]
			if err := os.WriteFile(filepath.Join(private, "release-"+candidate.task+"-"+candidate.role), nil, 0600); err != nil {
				t.Fatal(err)
			}
			return candidate
		}
		admitUntil := func(finished int) {
			t.Helper()
			waitUntil(120*time.Second, fmt.Sprintf("counsel member admission %d", finished), func() bool {
				counts := counselCounts(j.path)
				return counts["attempt_finished"] == finished && counts["attempt_artifacts_recorded"] == finished
			}, diag)
		}
		releaseHeld(0)
		admitUntil(1)
		releaseHeld(1)
		admitUntil(2)
		// The third member is never released: its hold stays standing.
		ordered := heldFixtures(events)
		if len(ordered) != 3 {
			t.Fatalf("counsel wave retained %d members: %v", len(ordered), ordered)
		}
		held := ordered[2]
		waitUntil(30*time.Second, "two admitted counselors never settled the wave", func() bool {
			counts := counselCounts(j.path)
			return counts["attempt_started"] == 3 && counts["attempt_finished"] == 2 && counts["wave_settled"] == 0
		}, diag)
		state := readState(t, j.path)
		if hasNativeStep(state, "framing_portfolio") {
			t.Fatal("unsettled counsel wave already published its portfolio boundary")
		}
		if _, ok := journeyStepOutput(state, "framing_counsel", "chorus-review.counsel-wave.v1"); ok {
			t.Fatal("unsettled counsel wave already published its output")
		}
		controllerFD, clientFD := pidfdOpen(c.command.Process.Pid), pidfdOpen(held.pid)
		if !pidLive(controllerFD) || !pidLive(clientFD) {
			t.Fatal("admitted cut lacked live controller and held client identity")
		}
		cut := counselCounts(j.path)
		admitted := counselAttemptIDs(j.path, "attempt_finished")
		started := counselAttemptIDs(j.path, "attempt_started")
		if len(admitted) != 2 || len(started) != 3 {
			t.Fatalf("admitted cut retained %d admissions of %d started: %v %v", len(admitted), len(started), admitted, started)
		}
		var unsettled string
		for _, id := range started {
			if !slices.Contains(admitted, id) {
				unsettled = id
			}
		}
		if unsettled == "" {
			t.Fatal("admitted cut lacks its unsettled member")
		}
		death := killJoin(c)
		t.Logf("T3 kill/join: %s (controller pid %d, unsettled client pid %d)", death, c.command.Process.Pid, held.pid)
		pidJoin(clientFD, unix.SIGKILL, "held unsettled counsel member")
		t.Setenv("CHORUS_FIXTURE_PARALLEL_DIR", "")
		// The later invocation keeps both pre-death admissions byte for byte,
		// replays no producer, publishes nothing, and refuses identically.
		requireRefusal(j, cut, admitted, unsettled)
	})
}

// TestAttachedUninterruptedSafety proves the quickstart safety map's
// uninterrupted cells on real installed-binary journeys with external fixture
// clients. F1 pairs the unknown-cleanup refusal inside the accepted
// Framing→Counsel handoff (one authorized dispatch, zero unsafe successor
// dispatches, preserved admitted answer, no invented recovery) with its
// permitted positive launch. The unknown cleanup is the product's own live
// gate: a prefix-matched fixture client leaves fixture-owned bytes in its
// work directory after a successful submission, so the completing member's
// physical cleanup observation is Unknown (directory_cleanup_unestablished
// through CleanupWorkDirV2's unexpected-entry path) and the live capacity
// gate refuses the transition while the captured one-slot Counsel capacity
// leaves the later members' batches behind the refused transition. F2 uses
// the existing ordinary failed-member fixture outcome (a semantically
// invalid Counsel response) and proves the retained real recovery
// presentation and choices on the public journey. The C1
// overlap/cap/batch/quiescence and generation-before-evaluation barriers stay
// with the existing TestCompositionNativeBatchMatrix held controls in
// internal/run, which run real local clients; nothing here replaces them.
func TestAttachedUninterruptedSafety(t *testing.T) {
	testAttachedUninterruptedSafety(t, nil)
}

func testAttachedUninterruptedSafety(t *testing.T, checkOnward func(*testing.T, string, string)) {
	t.Helper()
	helper := filepath.Join(t.TempDir(), "fakeclient")
	if output, err := (exec.Command("go", "build", "-o", helper, "../inference/testdata/fakeclient")).CombinedOutput(); err != nil {
		t.Fatalf("build offline fakeclient: %v\n%s", err, output)
	}

	type safetyJourney struct {
		t          *testing.T
		binary     string
		root       string
		configRoot string
		path       string
		command    func(argv ...string) map[string]any
	}
	startJourney := func(profile string, aliases []string, mutateProfiles func(configRoot string)) *safetyJourney {
		t.Helper()
		binary := activateInstalledTestBundle(t)
		root := t.TempDir()
		bundle := writeManagedFixtureReviewBundle(t, root)
		catalog := "catalog_version: 4\nclients:\n  - client_ref: controlled\n    wiring_kind: mcp_stdio\n    client_executable_path: " + helper + "\n    client_declared_controls: {}\n    submission_wiring:\n      stdin_source: executor_request\n      argv: [\"{client_executable}\", \"{mcp_config}\"]\n      mcp_config:\n        mcpServers:\n          chorus:\n            command: \"{server_binary}\"\n            args: [\"mcp-submit\", \"{evidence_dir}\", \"{nonce}\", \"{schema_sha256}\", \"{lifetime_ms}\"]\n    limits: {timeout_ms: 20000, term_grace_ms: 200, max_stdout_bytes: 1048576, max_stderr_bytes: 1048576}\n    client_options: {}\naliases:\n"
		for _, alias := range aliases {
			catalog += "  - alias: " + alias + "\n    realization: {client_ref: controlled, model: fixture-v2, model_options: {temperature: 0, max_output_tokens: 4096}, supported_projection_refs: [review-response-v1-shared-v2, raw-finding-ballot-response-v2-shared, semantic-framing-questions-v1-shared, problem-counsel-v2-shared, framed-option-candidates-general-v2-shared, framed-option-evaluations-v2-shared], dispatch_options: {same_prefix_follower_offset_ms: 5}}\n"
		}
		configPath := installUserConfig(t, root, catalog)
		j := &safetyJourney{t: t, binary: binary, root: root, configRoot: filepath.Dir(configPath)}
		if mutateProfiles != nil {
			mutateProfiles(j.configRoot)
		}
		j.command = func(argv ...string) map[string]any {
			t.Helper()
			var out, errors bytes.Buffer
			cmd := exec.CommandContext(context.Background(), binary, argv...)
			cmd.Stdout, cmd.Stderr = &out, &errors
			if err := cmd.Run(); err != nil {
				t.Fatalf("physical binary %s %v: %v stdout=%s stderr=%s", binary, argv, err, out.String(), errors.String())
			}
			var result map[string]any
			if err := json.Unmarshal(out.Bytes(), &result); err != nil {
				t.Fatalf("invalid command result %s: %v", out.String(), err)
			}
			return result
		}
		initial := j.command("sing", "--profile", profile, "--focus", "design-review", "--review-bundle", bundle)
		path, ok := initial["run"].(string)
		if !ok || initial["status"] != "awaiting_input" || path == "" {
			t.Fatalf("safety journey ingress %v", initial)
		}
		j.path = path
		return j
	}
	pendingBrief := func(j *safetyJourney) []byte {
		t.Helper()
		state := readState(t, j.path)
		if state.PendingInteraction == nil {
			t.Fatalf("journey lacks its pending interaction: %+v", state.Run)
		}
		reader, _, err := store.OpenReader(j.path)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := reader.ReadBlob(state.PendingInteraction.Brief)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	answer := func(j *safetyJourney, name string, body map[string]any) {
		t.Helper()
		state := readState(t, j.path)
		if state.PendingInteraction == nil {
			t.Fatalf("%s lacks its pending interaction", name)
		}
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(j.root, name+".yaml")
		if err := os.WriteFile(file, []byte(fmt.Sprintf("cue_schema: chorus-review.cue-response.v2\ninteraction_ref: %s\nresponse: %s\n", state.PendingInteraction.InteractionRef, encoded)), 0600); err != nil {
			t.Fatal(err)
		}
		j.command("cue", j.path, "--answer", file)
	}
	// cueAnswer runs one answers cue that is allowed to fail, returning the
	// emitted result JSON and the diagnostic stderr.
	cueAnswer := func(j *safetyJourney, name string, body map[string]any) (map[string]any, string, error) {
		t.Helper()
		state := readState(t, j.path)
		if state.PendingInteraction == nil {
			t.Fatalf("%s lacks its pending interaction", name)
		}
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(j.root, name+".yaml")
		if err := os.WriteFile(file, []byte(fmt.Sprintf("cue_schema: chorus-review.cue-response.v2\ninteraction_ref: %s\nresponse: %s\n", state.PendingInteraction.InteractionRef, encoded)), 0600); err != nil {
			t.Fatal(err)
		}
		var out, errors bytes.Buffer
		cmd := exec.Command(j.binary, "cue", j.path, "--answer", file)
		cmd.Stdout, cmd.Stderr = &out, &errors
		runErr := cmd.Run()
		var result map[string]any
		if json.Unmarshal(out.Bytes(), &result) != nil && runErr == nil {
			t.Fatalf("failing cue lost its result JSON: %s", out.String())
		}
		return result, errors.String(), runErr
	}
	requireBoundary := func(j *safetyJourney, wantStage, wantStep, wantFamily string) run.State {
		t.Helper()
		state := readState(t, j.path)
		if state.Run.Status != "awaiting_input" || state.PendingInteraction == nil {
			t.Fatalf("boundary %s: run status=%s pending=%v", wantStep, state.Run.Status, state.PendingInteraction)
		}
		if state.NextStepRef == nil || *state.NextStepRef != wantStep {
			t.Fatalf("boundary %s: next step %v", wantStep, state.NextStepRef)
		}
		owner, ok := journeyStep(state, wantStep)
		if !ok || owner.StageRef != wantStage {
			t.Fatalf("boundary %s lacks its owning %s step: %+v", wantStep, wantStage, owner)
		}
		var brief struct {
			Family string `json:"family"`
			Label  struct {
				Type string `json:"type"`
			} `json:"label"`
		}
		if json.Unmarshal(pendingBrief(j), &brief) != nil {
			t.Fatalf("boundary %s brief unreadable", wantStep)
		}
		family := brief.Family
		if family == "" {
			family = brief.Label.Type
		}
		if family != wantFamily {
			t.Fatalf("boundary %s presented family %q, want %q", wantStep, family, wantFamily)
		}
		return state
	}
	seedQuestions := func(j *safetyJourney) map[string]any {
		t.Helper()
		// The completed Review basis parks the journey at the framing input
		// directly, so the seed answers that presentation.
		var brief struct {
			Facts struct {
				PresentedInputRef map[string]any `json:"presented_input_ref"`
			} `json:"facts"`
		}
		raw := pendingBrief(j)
		if json.Unmarshal(raw, &brief) != nil || brief.Facts.PresentedInputRef["blob_ref"] == nil {
			t.Fatalf("framing input brief lacks its presented input: %s", raw)
		}
		answer(j, "framing-input", map[string]any{"response_schema": "chorus-review.framing-input-response.v2", "action": "use_presented", "presented_input_ref": brief.Facts.PresentedInputRef})
		requireBoundary(j, "framing", "framing_questions", "framing_questions")
		return recovery051QuestionAnswer(t, pendingBrief(j))
	}
	counselCounts := func(path string) map[string]int {
		reader, _, err := store.OpenReader(path)
		if err != nil {
			return nil
		}
		logged, err := run.ReadReducedRunLogV2(reader, path)
		if err != nil || logged.FirstUnreadable != nil {
			return nil
		}
		observed := map[string]int{}
		for _, entry := range logged.Entries {
			if entry.StepRef == nil || *entry.StepRef != "framing_counsel" {
				continue
			}
			observed[entry.Kind]++
		}
		return observed
	}
	counselDiagnostics := func(path string) []string {
		reader, _, err := store.OpenReader(path)
		if err != nil {
			t.Fatal(err)
		}
		logged, err := run.ReadReducedRunLogV2(reader, path)
		if err != nil || logged.FirstUnreadable != nil {
			t.Fatalf("safety cell log unreadable: %v %+v", err, logged.FirstUnreadable)
		}
		out := []string{}
		for _, entry := range logged.Entries {
			if entry.StepRef == nil || *entry.StepRef != "framing_counsel" || entry.Kind != "attempt_finished" {
				continue
			}
			diagnostic, _ := entry.Facts["diagnostic"].(string)
			out = append(out, diagnostic)
		}
		return out
	}
	// rewriteFramingCapacity rewrites one seed profile's captured
	// framing.max_parallel_calls before run creation. It is a test-case
	// profile policy input, not a new product default.
	rewriteFramingCapacity := func(configRoot, profileID string, capacity int) {
		t.Helper()
		profiles := filepath.Join(configRoot, "profiles.yaml")
		raw, err := os.ReadFile(profiles)
		if err != nil {
			t.Fatal(err)
		}
		block := strings.Index(string(raw), "- profile_id: "+profileID)
		if block < 0 {
			t.Fatalf("seed profiles lack profile %s", profileID)
		}
		segment := string(raw[block:])
		framing := strings.Index(segment, "framing:")
		if framing < 0 {
			t.Fatalf("profile %s lacks its framing policy", profileID)
		}
		cap := strings.Index(segment[framing:], "max_parallel_calls: 0")
		if cap < 0 {
			t.Fatalf("profile %s lacks its captured framing capacity", profileID)
		}
		at := block + framing + cap
		rewritten := string(raw[:at]) + fmt.Sprintf("max_parallel_calls: %d", capacity) + string(raw[at+len("max_parallel_calls: 0"):])
		if err := os.WriteFile(profiles, []byte(rewritten), 0600); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("f1_unknown_cleanup_refuses_unsafe_dispatch", func(t *testing.T) {
		j := startJourney("contrasto", []string{"systems-architect-primary", "product-manager-primary", "documentation-writer-primary", "qa-contracts-primary", "runtime-reliability-primary", "radical-pragmatist-primary"}, func(configRoot string) {
			rewriteFramingCapacity(configRoot, "contrasto", 1)
		})
		answers := seedQuestions(j)
		private := t.TempDir()
		events, calls := filepath.Join(private, "events"), filepath.Join(private, "calls")
		if err := os.WriteFile(filepath.Join(private, "release-all"), nil, 0600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("CHORUS_FIXTURE_PARALLEL_DIR", private)
		t.Setenv("CHORUS_FIXTURE_PARALLEL_TASK_PREFIX", "framing-counsel-")
		t.Setenv("CHORUS_FIXTURE_COUNT_FILE", calls)
		// The fixture-owned leftover makes the completing member's physical
		// cleanup unestablishable; the product's live capacity gate then refuses
		// the transition and every later captured batch.
		t.Setenv("CHORUS_FIXTURE_DIRTY_TASK_PREFIX", "framing-counsel-")
		result, diagnostic, err := cueAnswer(j, "framing-answers", answers)
		if runtime.GOOS == "darwin" {
			if err != nil || result["status"] != "awaiting_input" || result["command"] != "cue" || !strings.Contains(diagnostic, "native uncertainty") {
				t.Fatalf("unknown native cleanup did not park at its own scope: %v %s %v", result, diagnostic, err)
			}
		} else {
			if err == nil {
				t.Fatalf("unknown cleanup let the accepted-answer handoff complete: %v", result)
			}
			if result["schema_version"] != "chorus-review.command-result.v2" || result["command"] != "cue" || result["outcome"] != "failed" || result["failure_code"] != "cue_failed" {
				t.Fatalf("unknown cleanup lost its cue_failed transport: %v", result)
			}
			if !strings.Contains(diagnostic, "cleanup-capacity-unestablished") || !strings.Contains(diagnostic, `task="framing-counsel-`) || !strings.Contains(diagnostic, `reason="directory_cleanup_unestablished"`) {
				t.Fatalf("unknown cleanup lost its named refusal: %s", diagnostic)
			}
		}
		if raw, err := os.ReadFile(calls); err != nil || strings.Count(strings.TrimSpace(string(raw)), "call") != 1 {
			t.Fatalf("unknown cleanup dispatched more than the one authorized member: %q %v", raw, err)
		}
		raw, _ := os.ReadFile(events)
		fields := strings.Fields(string(raw))
		if len(fields) != 8 || fields[0] != "start" || fields[4] != "finish" {
			t.Fatalf("unknown cleanup left a second physical client: %q", string(raw))
		}
		counts := counselCounts(j.path)
		if counts["call_authorized"] != 1 || counts["attempt_started"] != 1 || counts["attempt_finished"] != 1 || counts["wave_settled"] != 0 {
			t.Fatalf("unknown cleanup did not stop at the single authorized member: %v", counts)
		}
		state := readState(t, j.path)
		if runtime.GOOS == "darwin" {
			if state.PendingInteraction == nil {
				t.Fatal("bounded native handoff omitted the distinct onward choice")
			}
			reader, _, err := store.OpenReader(j.path)
			if err != nil {
				t.Fatal(err)
			}
			log, err := run.ReadReducedRunLogV2(reader, j.path)
			if err != nil || log.FirstUnreadable != nil {
				t.Fatalf("unreadable native boundary: %v %+v", err, log.FirstUnreadable)
			}
			pending := log.State.Interactions[state.PendingInteraction.InteractionRef]
			if !pending.Open || pending.Answer != nil || pending.Recovery != nil || pending.Onward == nil || pending.Onward.Scope.Step != "framing_counsel" || pending.Onward.Scope.Cap != 1 || len(pending.Onward.Scope.Members) != 2 {
				t.Fatal("native onward did not bind exactly the two unentered Counsel members")
			}
		} else {
			for _, diagnostic := range counselDiagnostics(j.path) {
				if !strings.Contains(diagnostic, "cleanup-capacity-unestablished") {
					t.Fatalf("completing member hid its unknown cleanup: %q", diagnostic)
				}
			}
			if state.PendingInteraction != nil {
				t.Fatalf("unknown cleanup invented a recovery presentation: %+v", state.PendingInteraction)
			}
		}
		if hasNativeStep(state, "framing_portfolio") {
			t.Fatal("refused counsel wave still published its portfolio boundary")
		}
	})

	t.Run("f1_permitted_launch", func(t *testing.T) {
		j := startJourney("aria", []string{"generalist-primary"}, nil)
		answers := seedQuestions(j)
		calls := filepath.Join(t.TempDir(), "calls")
		t.Setenv("CHORUS_FIXTURE_COUNT_FILE", calls)
		answer(j, "framing-answers", answers)
		if raw, err := os.ReadFile(calls); err != nil || strings.TrimSpace(string(raw)) != "call" {
			t.Fatalf("permitted counsel launch was not dispatched: %q %v", raw, err)
		}
		requireBoundary(j, "framing", "framing_portfolio", "framing_portfolio")
	})

	t.Run("f2_failed_member_retains_recovery", func(t *testing.T) {
		j := startJourney("contrasto", []string{"systems-architect-primary", "product-manager-primary", "documentation-writer-primary", "qa-contracts-primary", "runtime-reliability-primary", "radical-pragmatist-primary"}, nil)
		answers := seedQuestions(j)
		// The existing ordinary failed-member fixture outcome: one Counsel
		// member returns a semantically invalid response. The task number is
		// the second counsel member of this seed journey shape; the recovery
		// facts below prove which member actually failed.
		t.Setenv("CHORUS_FIXTURE_INVALID_TASKS", "framing-counsel-000012")
		answer(j, "framing-answers", answers)
		t.Setenv("CHORUS_FIXTURE_INVALID_TASKS", "")
		requireBoundary(j, "framing", "framing_counsel", "assignment_recovery")
		counts := counselCounts(j.path)
		if counts["attempt_started"] != 3 || counts["attempt_finished"] != 3 || counts["call_authorized"] != 3 || counts["wave_settled"] != 1 {
			t.Fatalf("failed member did not finish inside its retained wave: %v", counts)
		}
		invalid := 0
		for _, diagnostic := range counselDiagnostics(j.path) {
			if strings.Contains(diagnostic, "schema_invalid") {
				invalid++
			}
		}
		if invalid != 1 {
			t.Fatalf("failed member lost its actual invalid submission: %v", counselDiagnostics(j.path))
		}
		var brief struct {
			Facts struct {
				Unresolved []struct {
					AssignmentID  string `json:"assignment_id"`
					AssignmentRef struct {
						BlobRef    string `json:"blob_ref"`
						ByteLength int64  `json:"byte_length"`
					} `json:"assignment_ref"`
					Reason           string   `json:"reason"`
					AvailableActions []string `json:"available_actions"`
				} `json:"unresolved_assignment_facts"`
				AvailableActions []string `json:"available_actions"`
				StopAvailable    bool     `json:"stop_available"`
			} `json:"facts"`
		}
		if json.Unmarshal(pendingBrief(j), &brief) != nil || len(brief.Facts.Unresolved) != 1 {
			t.Fatalf("failed member lacked its retained recovery brief: %s", pendingBrief(j))
		}
		failed := brief.Facts.Unresolved[0]
		if failed.Reason != "missing" || !slices.Contains(failed.AvailableActions, "retry_same_target") || !slices.Contains(failed.AvailableActions, "operator_supply_response") {
			t.Fatalf("failed member lost its actual recovery choices: %+v", failed)
		}
		if !slices.Contains(brief.Facts.AvailableActions, "retry_same_target") || !brief.Facts.StopAvailable {
			t.Fatalf("recovery brief lost its operator-level choices: %+v", brief.Facts)
		}
		if failed.AssignmentRef.BlobRef == "" {
			t.Fatalf("failed member lacks its captured assignment identity: %+v", failed)
		}
		t.Logf("F2 failed member: %s (%s)", failed.AssignmentID, failed.Reason)
		reader, _, err := store.OpenReader(j.path)
		if err != nil {
			t.Fatal(err)
		}
		log, err := run.ReadReducedRunLogV2(reader, j.path)
		if err != nil || log.FirstUnreadable != nil || log.State.PendingInteraction == nil {
			t.Fatalf("unreadable Counsel recovery: %v %+v", err, log.FirstUnreadable)
		}
		schema := reviewFixtureRecoverySchema(t, log.State.Interactions[log.State.PendingInteraction.InteractionRef])
		var calls string
		if runtime.GOOS == "darwin" {
			calls = filepath.Join(t.TempDir(), "calls-after-recovery")
			t.Setenv("CHORUS_FIXTURE_COUNT_FILE", calls)
		}
		answer(j, "counsel-recovery", map[string]any{
			"response_schema": schema,
			"action":          "resolve_assignments",
			"assignment_actions": []map[string]any{{
				"assignment_ref": map[string]any{"blob_ref": failed.AssignmentRef.BlobRef, "byte_length": failed.AssignmentRef.ByteLength},
				"action":         "retry_same_target",
			}},
		})
		portfolio := requireBoundary(j, "framing", "framing_portfolio", "framing_portfolio")
		counts = counselCounts(j.path)
		if counts["attempt_finished"] != 4 || counts["wave_settled"] != 2 || counts["call_authorized"] != 4 {
			t.Fatalf("retry did not settle the wave with its retained peers: %v", counts)
		}
		if calls == "" {
			return
		}
		assertOnlyRetry := func() {
			t.Helper()
			if b, err := os.ReadFile(calls); err != nil || string(b) != "call\n" {
				t.Fatalf("non-launch handoff ran work beyond the accepted Counsel retry: %q %v", b, err)
			}
		}
		j.command("sing", "--run", j.path)
		if current := requireBoundary(j, "framing", "framing_portfolio", "framing_portfolio"); !reflect.DeepEqual(current.PendingInteraction, portfolio.PendingInteraction) {
			t.Fatal("reopened Framing Portfolio changed the pending authority")
		}
		assertOnlyRetry()
		boundary := boundaryJourney{t: t, binary: j.binary, root: j.root, path: j.path, command: j.command}
		boundary.answerDefault("recovered-portfolio")
		input := requireBoundary(j, "options", "options_input", "options_input")
		j.command("sing", "--run", j.path)
		if current := requireBoundary(j, "options", "options_input", "options_input"); !reflect.DeepEqual(current.PendingInteraction, input.PendingInteraction) {
			t.Fatal("reopened Options input changed the pending authority")
		}
		assertOnlyRetry()
		boundary.answerDefault("recovered-options-input")
		onward := requireBoundary(j, "options", "options_generate", "native_onward_overlap")
		var offered struct {
			Facts struct {
				Schema      string `json:"facts_schema"`
				Interaction string `json:"interaction_ref"`
				Revision    int    `json:"revision"`
				ScopeDigest string `json:"scope_digest"`
			} `json:"facts"`
		}
		if err := json.Unmarshal(pendingBrief(j), &offered); err != nil || offered.Facts.Schema != "chorus-review.onward-overlap-facts.v2" || offered.Facts.Interaction != onward.PendingInteraction.InteractionRef || offered.Facts.Revision != onward.Run.Revision || !strings.HasPrefix(offered.Facts.ScopeDigest, "sha256:") {
			t.Fatalf("fresh Options generation has no exact native onward offer: %+v %v", offered.Facts, err)
		}
		log, err = run.ReadReducedRunLogV2(reader, j.path)
		if err != nil || log.FirstUnreadable != nil {
			t.Fatalf("unreadable Options frontier: %v %+v", err, log.FirstUnreadable)
		}
		pending := log.State.Interactions[offered.Facts.Interaction]
		if !pending.Open || pending.Answer != nil || pending.Onward == nil || pending.Onward.Scope.Step != "options_generate" || len(pending.Onward.Scope.Members) != 2 {
			t.Fatal("Options frontier did not disclose exactly the prepared generation members")
		}
		for _, entry := range log.Entries {
			if entry.Kind == "attempt_started" && entry.StepRef != nil && *entry.StepRef == "options_generate" {
				t.Fatal("Options input authorized a generation start")
			}
		}
		assertOnlyRetry()
		logPath := filepath.Join(j.path, store.RunLogV2Name)
		beforeLog, err := os.ReadFile(logPath)
		if err != nil {
			t.Fatal(err)
		}
		assertProgressNativePendingPair(t, j.path, "Onward overlap", "native_onward_overlap")
		if checkOnward != nil {
			checkOnward(t, j.binary, j.path)
		}
		assertOnlyRetry()
		_, diagnostic, err := cueAnswer(j, "stale-onward", map[string]any{
			"response_schema": "chorus-review.onward-overlap-response.v1", "action": "proceed", "revision": offered.Facts.Revision - 1, "scope_digest": offered.Facts.ScopeDigest,
		})
		if err == nil || !strings.Contains(diagnostic, "interaction revision") {
			t.Fatalf("stale onward answer was not refused at its revision: %v %s", err, diagnostic)
		}
		if b, err := os.ReadFile(logPath); err != nil || !bytes.Equal(b, beforeLog) {
			t.Fatalf("stale onward answer modified the log: %v", err)
		}
		answer(j, "stop-at-onward", map[string]any{
			"response_schema": "chorus-review.onward-overlap-response.v1", "action": "stop", "revision": offered.Facts.Revision, "scope_digest": offered.Facts.ScopeDigest,
		})
		if stopped := readState(t, j.path); stopped.Run.Status != "failed" || stopped.PendingInteraction != nil {
			t.Fatalf("onward Stop did not close the exact pending boundary: %+v", stopped.Run)
		}
		assertOnlyRetry()
	})
}
