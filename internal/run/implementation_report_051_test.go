package run

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/buildinfo"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/responsecontract"
	"github.com/wikey/chorus-review/internal/store"
)

// Spec 051 T002 contribution G: the existing implementation-report consumer
// keeps its external cue contract while the accepted answer is normalized
// once at ingress and completion consumes the recorded value.

// start051ReportJourney drives offline MCP through Review, ballots, semantic
// Questions and Counsel into operator-authored work. A deliberately failed
// Options call receives a whole manual supply before choice and the report.
// Later log cuts are replay controls, not naturally interrupted CLI executions.
func start051ReportJourney(t *testing.T) (string, string) {
	t.Helper()
	return start051ReportJourneyWithFocusAndDisplays(t, "controlled-v2", "Captured distinct Options prompt for impl-display-v3.\n", "")
}

func start051ReportJourneyWithFocusAndDisplays(t *testing.T, focus, display, designDisplay string) (string, string) {
	t.Helper()
	root := t.TempDir()
	source := productTestPath(t, ".")
	head := exec.Command("git", "rev-parse", "HEAD")
	head.Dir = source
	raw, err := head.Output()
	if err != nil {
		t.Fatal(err)
	}
	release := buildinfo.Identity{Version: "v0.0.0-spec051-report-completion", Commit: strings.TrimSpace(string(raw)), OperatingSystem: runtime.GOOS, Architecture: runtime.GOARCH}
	binary := filepath.Join(root, "candidate")
	build := exec.Command("go", "build", "-p=1", "-buildvcs=false", "-trimpath", "-ldflags", fmt.Sprintf("-X github.com/wikey/chorus-review/internal/buildinfo.version=%s -X github.com/wikey/chorus-review/internal/buildinfo.commit=%s", release.Version, release.Commit), "-o", binary, "./cmd/chorus-review")
	build.Dir = source
	if output, err := buildRunTestExecutable(t, build, binary); err != nil {
		t.Fatalf("build candidate: %v %s", err, output)
	}
	fixture := buildFixture(t)
	installed := stageParallelProcessBundle(t, root, source, binary, release)
	bundle, profiles, catalogFile, dir := parallelV3ProcessInputs(t, root, fixture, 1)
	focusFile := filepath.Join(filepath.Dir(profiles), "focuses.yaml")
	focusBytes, err := os.ReadFile(focusFile)
	if err != nil {
		t.Fatal(err)
	}
	if designDisplay != "" {
		entry := focusBytes[bytes.Index(focusBytes, []byte("  - focus_id:")):]
		focusBytes = append(focusBytes, bytes.ReplaceAll(entry, []byte("controlled-v2"), []byte("design-review"))...)
		focusBytes = append(focusBytes, bytes.ReplaceAll(entry, []byte("controlled-v2"), []byte("implementation-readiness"))...)
	}
	if err := os.WriteFile(focusFile, focusBytes, 0600); err != nil {
		t.Fatal(err)
	}
	profile, err := os.ReadFile(profiles)
	if err != nil {
		t.Fatal(err)
	}
	profile = bytes.Replace(profile, []byte("    prompt_refs:\n"), []byte(`    framing_strategy: component_preserving_chorus
    framing: {max_parallel_calls: 0}
    framing_chorus:
      question_review_role: systems_architect
      size: 3
      required_roles: [systems_architect, product_manager, documentation_writer]
      member_ballot_limits: {max_major_effort_selections: 1, max_boundary_amendments: 1}
      counsel_priority_limits: {high: 2, medium: 4, low: 100}
    question_policy: {max_immediate_questions: 4}
    prompt_refs:
      framing_input_display: {prompt_id: framing-display-v3}
      framing_ballot: {prompt_id: ballot-v3}
      framing_question_generation: {prompt_id: question-generation-v1}
      framing_counsel: {prompt_id: counsel-v3}
      framing_questions_display: {prompt_id: questions-v3}
      remediation_portfolio_display: {prompt_id: portfolio-v3}
`), 1)
	profile = bytes.Replace(profile, []byte("    prompt_refs:\n"), []byte("    options_chorus:\n      roles: [systems_architect]\n      generation_context: framed_general\n      max_candidates_per_member: 2\n      max_parallel_calls: 0\n    posture: {option_mode: generated_only}\n    prompt_refs:\n      options_input_display: {prompt_id: options-input-v3}\n      option_generation: {prompt_id: option-gen-v3}\n      option_choice_display: {prompt_id: option-choice-v3}\n      implementation_disposition_display: {prompt_id: impl-display-v3}\n"), 1)
	if designDisplay != "" {
		profile = bytes.Replace(profile, []byte("      implementation_disposition_display: {prompt_id: impl-display-v3}\n"), []byte(`      implementation_disposition_display:
        prompt_id: impl-display-v3
        by_focus:
          design-review: {prompt_id: design-display}
`), 1)
	}
	if err := os.WriteFile(profiles, profile, 0600); err != nil {
		t.Fatal(err)
	}
	promptCatalog := filepath.Join(filepath.Dir(profiles), "prompts.yaml")
	prompts, err := os.ReadFile(promptCatalog)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"framing-display-v3", "ballot-v3", "question-generation-v1", "counsel-v3", "questions-v3", "portfolio-v3", "options-input-v3", "option-gen-v3", "option-choice-v3", "impl-display-v3"} {
		prompts = append(prompts, []byte("  - {prompt_id: "+id+", file: prompts/"+id+".md}\n")...)
	}
	if designDisplay != "" {
		prompts = append(prompts, []byte("  - {prompt_id: design-display, file: prompts/design-display.md}\n")...)
	}
	if err := os.WriteFile(promptCatalog, prompts, 0600); err != nil {
		t.Fatal(err)
	}
	optionGenPrompt, err := os.ReadFile(filepath.Join(source, "internal/run/testdata/options-generation-general-v3.md"))
	if err != nil {
		t.Fatal(err)
	}
	promptTexts := map[string]string{
		"framing-display-v3": "Captured input choice display.\n",
		"ballot-v3":          "Captured ballot-v3.\n",
		"questions-v3":       "Captured semantic Questions display.\n",
		"portfolio-v3":       "Captured Problem portfolio display.\n",
		"options-input-v3":   "Captured distinct Options prompt for options-input-v3.\n",
		"option-gen-v3":      string(optionGenPrompt),
		"option-choice-v3":   "Captured distinct Options prompt for option-choice-v3.\n",
		"impl-display-v3":    display,
	}
	if designDisplay != "" {
		promptTexts["design-display"] = designDisplay
	}
	for id, name := range map[string]string{"question-generation-v1": "framing-question-generation-v1.md", "counsel-v3": "framing-problem-counsel-v1.md"} {
		content, err := os.ReadFile(filepath.Join(source, "config/review-semantics-source/prompts", name))
		if err != nil {
			t.Fatal(err)
		}
		promptTexts[id] = string(content)
	}
	for name, content := range promptTexts {
		if err := os.WriteFile(filepath.Join(filepath.Dir(profiles), "prompts", name+".md"), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	targets, err := os.ReadFile(catalogFile)
	if err != nil {
		t.Fatal(err)
	}
	targets = bytes.ReplaceAll(targets, []byte("[review-response-v1-shared-v2, grouping-"), []byte("[review-response-v1-shared-v2, raw-finding-ballot-response-v2-shared, semantic-framing-questions-v1-shared, problem-counsel-v2-shared, framed-option-candidates-general-v2-shared, grouping-"))
	if err := os.WriteFile(catalogFile, targets, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "release-all"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	data, err := parallelFixtureCLI(context.Background(), installed, "sing", "--profile", "controlled-v3", "--focus", focus, "--review-bundle", bundle)
	var initial SingResult
	if err != nil || json.Unmarshal(data, &initial) != nil || initial.Run == nil {
		t.Fatalf("genuine v3 Review refused: %s %v", data, err)
	}
	path := *initial.Run
	if designDisplay != "" {
		// Pending or future report presentation must use the captured prompt,
		// even after the profile is broken and both live prompt files change.
		for _, file := range []string{profiles, filepath.Join(filepath.Dir(profiles), "prompts", "impl-display-v3.md"), filepath.Join(filepath.Dir(profiles), "prompts", "design-display.md")} {
			if err := os.WriteFile(file, []byte("edited after capture\n"), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	reader := mustReader(t, path)
	state := readRunState(t, path)
	// The Review completes factually during sing and hands off to the
	// downstream composition, so the framing input boundary is presented
	// without an approve-era review-control cue.
	if state.PendingInteraction == nil || stepByRef(&state, "framing_input") == nil || state.ReviewControl.CompletedReviewRef == nil {
		t.Fatalf("fixture Review did not hand off to framing input: %+v", state)
	}
	briefBytes, err := reader.ReadBlob(state.PendingInteraction.Brief)
	if err != nil {
		t.Fatal(err)
	}
	var framing framingInputBriefV1
	if err := json.Unmarshal(briefBytes, &framing); err != nil || framing.Facts.PresentedInputRef.BlobRef == "" {
		t.Fatalf("framing brief lacks presented input facts: %+v %v", framing, err)
	}
	cue := writeStructuredCue(t, root, "051-framing-input.yaml", framing.InteractionRef, map[string]any{"response_schema": framingInputResponseV2, "action": "use_presented", "presented_input_ref": framing.Facts.PresentedInputRef})
	if out, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", cue); e != nil {
		t.Fatalf("accepted Framing input cannot start ballots: %s %v", out, e)
	}
	state = readRunState(t, path)
	framingStep := stepByRef(&state, "framing_input")
	inputRef, found := publishedStepOutput(framingStep, deliberate.FramingInputSchemaV2)
	if !found {
		t.Fatal("report fixture lacks published selected findings")
	}
	selected, err := readJSON[deliberate.FramingInputV2](reader, inputRef)
	if err != nil {
		t.Fatal(err)
	}
	findings := []string{}
	for _, item := range selected.Findings {
		findings = append(findings, item.Finding.StableFindingRef)
	}
	instructions := "Implement a harness with expected concern, plan quote and source association fixed independently before execution; compare the captured review to those expectations and retain honest residual risk."
	problem := deliberate.ProblemV1{ProblemRef: "report-fixture-evidence", Purpose: "The controlled review needs an independently verified evidence baseline.", Outcome: "A harness compares captured review evidence with expectations fixed before execution.", Boundaries: "Keep original captured sources unchanged and preserve their requirements.", Instructions: &instructions, FindingRefs: findings, Disposition: "build", DispositionRationale: "The operator selects this bounded verification work."}
	portfolio := deliberate.ProblemPortfolioV1{Strategy: "Verify captured evidence within the selected source boundaries.", ProblemCountRationale: "One harness covers the selected findings.", Problems: []deliberate.ProblemV1{problem}}
	for transition := 0; transition < 8; transition++ {
		state = readRunState(t, path)
		if state.PendingInteraction == nil {
			if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
				t.Fatalf("report fixture Framing continuation: %s %v", out, e)
			}
			continue
		}
		logged, e := ReadReducedRunLogV2(reader, path)
		if e != nil || logged.FirstUnreadable != nil {
			t.Fatal("report fixture Framing log is unreadable", e)
		}
		family := logged.State.Interactions[state.PendingInteraction.InteractionRef].Presentation
		if family == "options_input" {
			break
		}
		var response map[string]any
		switch family {
		case "framing_questions":
			brief, e := readJSON[semanticQuestionBriefV1](reader, state.PendingInteraction.Brief)
			if e != nil || len(brief.Facts.PresentedQuestionRefs) == 0 {
				t.Fatal("report fixture lacks presented semantic Questions", e)
			}
			answers := []deliberate.SemanticTextAnswer{}
			for _, ref := range brief.Facts.PresentedQuestionRefs {
				answers = append(answers, deliberate.SemanticTextAnswer{QuestionRef: ref, Text: "Require repeatability and a separately fixed correctness oracle for this correction."})
			}
			response = map[string]any{"response_schema": deliberate.FramingTextAnswersV1Schema, "action": "continue", "questionnaire_ref": brief.Facts.QuestionnaireRef, "answers": answers}
		case "framing_portfolio":
			brief, e := readJSON[problemPortfolioBriefWireV1](reader, state.PendingInteraction.Brief)
			if e != nil || len(brief.Contributions) != 3 {
				t.Fatal("report fixture lacks three original Counsel contributions", e)
			}
			response = map[string]any{"response_schema": deliberate.ProblemPortfolioResponseV1Schema, "action": "authorize_complete_portfolio", "facts_ref": brief.OriginRoot, "portfolio": portfolio, "preparation": "manual"}
		default:
			t.Fatalf("unexpected report fixture Framing boundary %q", family)
		}
		cue = writeStructuredCue(t, root, fmt.Sprintf("051-report-framing-%d.yaml", transition), state.PendingInteraction.InteractionRef, response)
		if out, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", cue); e != nil {
			t.Fatalf("report fixture Framing answer: %s %v", out, e)
		}
	}
	state = readRunState(t, path)
	if state.PendingInteraction == nil {
		t.Fatal("completed Framing did not present one Options input")
	}
	for _, family := range []string{"framing_ballots", "framing_questions", "framing_counsel", "framing_portfolio"} {
		step := stepByRef(&state, family)
		if step == nil || step.Status != "completed" {
			t.Fatalf("report fixture lacks completed native %s", family)
		}
	}
	if stepByRef(&state, "framing_proposal") != nil || stepByRef(&state, "framing_unit_factor") != nil {
		t.Fatal("report fixture dispatched a retired Framing producer")
	}
	optionsBrief, err := readJSON[problemOptionsInputBriefWireV1](reader, state.PendingInteraction.Brief)
	if err != nil || optionsBrief.FramingOutputRef.BlobRef == "" || optionsBrief.PresentedWorkRef.BlobRef == "" || optionsBrief.Origin != problemOriginCounselV1 {
		t.Fatalf("Options input brief lacks native captured roots: %+v %v", optionsBrief, err)
	}
	t.Setenv("CHORUS_FIXTURE_INVALID_TASK", fmt.Sprintf("options-generate-%06d", len(state.AssignmentExecution.Assignments)+1))
	cue = writeStructuredCue(t, root, "051-accept-options.yaml", optionsBrief.InteractionRef, map[string]any{"response_schema": deliberate.ProblemOptionsInputResponseV2Schema, "framing_output_ref": optionsBrief.FramingOutputRef, "action": "authorize_complete_options_input", "portfolio": portfolio, "inputs": []deliberate.ProblemOptionsInputV1{{Problem: problem, Guidance: []deliberate.ProblemGuidanceSelection{}}}, "preparation": "manual"})
	if out, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", cue); e != nil {
		t.Fatalf("accepted Options input cannot reach generation: %s %v", out, e)
	}
	supplied := false
	for attempt := 1; attempt <= 8; attempt++ {
		state = readRunState(t, path)
		if state.PendingInteraction == nil {
			if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
				t.Fatalf("Options continuation %d: %s %v", attempt, out, e)
			}
			continue
		}
		var current struct {
			Family string `json:"family"`
			Label  struct {
				Type string `json:"type"`
			} `json:"label"`
			Facts struct {
				Unresolved []struct {
					AssignmentRef     store.ContentRef   `json:"assignment_ref"`
					SourceAttemptRefs []store.ContentRef `json:"source_attempt_refs"`
					AvailableActions  []string           `json:"available_actions"`
				} `json:"unresolved_assignment_facts"`
			} `json:"facts"`
		}
		pending, e := reader.ReadBlob(state.PendingInteraction.Brief)
		if e != nil || json.Unmarshal(pending, &current) != nil {
			t.Fatalf("report fixture pending brief: %v %s", e, pending)
		}
		if current.Family == "option_choice" {
			break
		}
		if current.Label.Type != "assignment_recovery" || supplied || len(current.Facts.Unresolved) != 1 {
			t.Fatalf("report fixture expected one captured generation recovery: %s", pending)
		}
		failure := current.Facts.Unresolved[0]
		owner, e := readJSON[AssignmentV1](reader, failure.AssignmentRef)
		if e != nil || owner.StepRef != "options_generate" || len(failure.SourceAttemptRefs) == 0 || !containsString(failure.AvailableActions, "operator_supply_response") {
			t.Fatalf("report fixture lacks advertised captured Options supply: %+v %v", failure, e)
		}
		value := map[string]any{"candidates": []any{map[string]any{"title": "Independent captured-evidence harness", "approach": "Implement a harness that fixes the expected concern, plan quote and source association before execution, then compares actual captured review evidence while preserving originals.", "implementation_commitments": []string{"Implement the harness with independent expectations fixed before the review and retain the original sources."}, "verification_expectations": []string{"Actual concern, plan quote and source association match the fixed independent expectations."}, "tradeoffs": []string{"Expected evidence must be maintained independently."}, "residual_risks": []string{"A mistaken independent expectation can still permit a false pass."}, "source_refs": []string{"selected-problem"}, "emphasis": map[string]any{"problem_ref": nil, "guidance_ref": nil}}}}
		response, e := json.Marshal(value)
		if e != nil {
			t.Fatal(e)
		}
		responsePath := filepath.Join(root, "051-generation-supply.json")
		if e = os.WriteFile(responsePath, response, 0600); e != nil {
			t.Fatal(e)
		}
		digest := sha256.Sum256(response)
		log, err := ReadReducedRunLogV2(reader, path)
		if err != nil || log.FirstUnreadable != nil {
			t.Fatalf("unreadable captured generation recovery: %v %+v", err, log.FirstUnreadable)
		}
		schema := fixtureRecoveryResponseSchema(t, log.State.Interactions[state.PendingInteraction.InteractionRef])
		cue = writeStructuredCue(t, root, "051-generation-supply.yaml", state.PendingInteraction.InteractionRef, map[string]any{"response_schema": schema, "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": failure.AssignmentRef, "action": "operator_supply_response", "response_path": responsePath, "response_sha256": fmt.Sprintf("%x", digest[:]), "preparation": "manual"}}})
		if out, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", cue); e != nil {
			t.Fatalf("report fixture generation supply: %s %v", out, e)
		}
		supplied = true
	}
	if !supplied {
		t.Fatal("report fixture did not exercise captured generation supply")
	}
	if state.PendingInteraction == nil {
		t.Fatal("generated Options did not present one choice")
	}
	choice, err := readJSON[optionChoiceBriefWireV3](reader, state.PendingInteraction.Brief)
	if err != nil || len(choice.Units) == 0 || len(choice.Units[0].Offers) == 0 {
		t.Fatalf("choice brief lacks units/offers: %+v %v", choice, err)
	}
	selections := make([]any, len(choice.Units))
	for i, unit := range choice.Units {
		selections[i] = map[string]any{"unit_ref": unit.UnitRef, "candidate_ref": unit.Offers[0].CandidateRef}
	}
	cue = writeStructuredCue(t, root, "051-select-choice.yaml", choice.InteractionRef, map[string]any{"response_schema": "chorus-review.option-choice-response.v3", "options_frame_ref": choice.OptionsFrameRef, "action": "select", "selections": selections})
	if out, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", cue); e != nil {
		t.Fatalf("valid generated selection cannot publish brief: %s %v", out, e)
	}
	assertImplementationReportPendingFromBrief(t, installed, path)
	return installed, path
}

// build051ReportResponse returns the valid factual report answer body for the
// presented brief, citing real run-local evidence blobs.
func build051ReportResponse(t *testing.T, path string, brief implementationReportBriefWireV2, evidenceRefs []store.ContentRef) map[string]any {
	t.Helper()
	reader := mustReader(t, path)
	cited := make([]any, 0, len(evidenceRefs))
	for _, ref := range evidenceRefs {
		cited = append(cited, map[string]any{"artifact_type": "chorus-review.cue-response.v2", "content": ref})
	}
	obligations := make([]any, 0, len(brief.Obligations))
	for _, item := range brief.Obligations {
		row := map[string]any{"obligation_ref": item.Ref, "kind": item.Kind, "summary": "Spec051 fixture obligation remains open.", "evidence": map[string]any{"evidence_refs": cited}}
		if item.Kind == "implementation" {
			row["outcome"] = "not_implemented"
		} else {
			row["performance"] = "not_performed"
		}
		obligations = append(obligations, row)
	}
	risks := make([]any, 0, len(brief.Risks))
	for _, item := range brief.Risks {
		risks = append(risks, map[string]any{"risk_ref": item.Ref, "exposure": "remaining", "summary": "Spec051 fixture risk remains.", "evidence": map[string]any{"evidence_refs": cited}})
	}
	if len(risks) == 0 && len(obligations) == 0 {
		t.Fatal("fixture brief carries no obligations or risks")
	}
	if _, err := reader.ReadBlob(evidenceRefs[0]); err != nil {
		t.Fatalf("cited evidence is not a real run-local blob: %v", err)
	}
	return map[string]any{"response_schema": "chorus-review.implementation-report-response.v2", "implementation_brief_ref": brief.ImplementationBriefRef, "action": "report", "terminal_disposition": "unresolved", "rationale": "The selected work has not been implemented or verified by this fixture.", "accepted_risk_refs": []string{}, "report": map[string]any{"summary": "Spec051 factual implementation report.", "preparation": "manual", "obligations": obligations, "original_risks": risks, "new_risks": []any{}}}
}

// cut051ReportLog truncates a test-owned log at a recorded report boundary.
// It is a replay control, not a naturally interrupted CLI command.
func cut051ReportLog(t *testing.T, path, interactionID, boundary string) {
	t.Helper()
	logged, err := ReadReducedRunLogV2(mustReader(t, path), path)
	if err != nil || logged.FirstUnreadable != nil {
		t.Fatalf("report log is unreadable before cutting %s: %v", boundary, err)
	}
	at := 0
	for i, entry := range logged.Entries {
		if entry.StepRef == nil || *entry.StepRef != "implementation_report" {
			continue
		}
		if boundary == "answer" && entry.Kind == "interaction_answered" && entry.Facts["interaction_id"] == interactionID {
			at = i + 1
			break
		}
		if entry.Kind == "artifact_published" && ((boundary == "report" && entry.Facts["artifact_type"] == "chorus-review.implementation-report.v2") || (boundary == "outcome" && entry.Facts["artifact_type"] == implementationReportOutcomeV2)) {
			at = i + 1
			break
		}
		if boundary == "closure" && entry.Kind == "stage_finished" {
			at = i + 1
			break
		}
		if boundary == "terminal" && entry.Kind == "run_terminal" {
			at = i + 1
			break
		}
	}
	if at == 0 {
		t.Fatalf("report boundary %s was not logged", boundary)
	}
	file := filepath.Join(path, store.RunLogV2Name)
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.SplitAfter(raw, []byte{'\n'})
	if at > len(lines) {
		t.Fatal("report cut exceeds log length")
	}
	if err := os.WriteFile(file, bytes.Join(lines[:at], nil), 0600); err != nil {
		t.Fatal(err)
	}
}

// inject051SyntheticAdmittedAnswer is an explicitly synthetic, test-only
// admitted-state sentinel: it rewrites the admitted answer blob referenced by
// the interaction_answered entry through the transform. This is not a
// naturally reachable crash, external input or fixture protocol; it exists
// only to prove completion consumes the once-admitted value and that the
// log's already published refs keep winning over a changed reconstruction.
func inject051SyntheticAdmittedAnswer(t *testing.T, path, interactionID string, transform func(*implementationReportAcceptedAnswerV8)) {
	t.Helper()
	if _, err := ReadReducedRunLogV2(mustReader(t, path), path); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(path, store.RunLogV2Name)
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	trimmed := bytes.TrimRight(raw, "\n")
	if len(trimmed) == 0 {
		t.Fatal("synthetic sentinel requires an admitted log")
	}
	lines := bytes.Split(trimmed, []byte{'\n'})
	hit := -1
	for i, line := range lines {
		var entry store.RunLogEntryV2
		if err := json.Unmarshal(line, &entry); err != nil {
			t.Fatalf("admitted log line %d is unreadable: %v", i, err)
		}
		if entry.Kind == "interaction_answered" && entry.StepRef != nil && *entry.StepRef == "implementation_report" && entry.Facts["interaction_id"] == interactionID {
			hit = i
			break
		}
	}
	if hit < 0 {
		t.Fatal("synthetic sentinel requires the admitted report answer entry")
	}
	var entry store.RunLogEntryV2
	if err := json.Unmarshal(lines[hit], &entry); err != nil {
		t.Fatal(err)
	}
	if len(entry.Refs) != 1 {
		t.Fatal("admitted report answer entry lacks its single answer ref")
	}
	reader := mustReader(t, path)
	value, err := readJSON[implementationReportAcceptedAnswerV8](reader, entry.Refs[0])
	if err != nil {
		t.Fatal(err)
	}
	if value.AdmittedReport == nil {
		t.Fatal("synthetic sentinel requires a normalized admitted report")
	}
	transform(&value)
	canonical, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	newRef, err := reader.PutBlob(canonical)
	if err != nil {
		t.Fatal(err)
	}
	entry.Refs[0] = newRef
	rewritten, err := json.Marshal(entry)
	if err != nil {
		t.Fatal(err)
	}
	lines[hit] = rewritten
	if err := os.WriteFile(file, append(bytes.Join(lines, []byte{'\n'}), '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	logged, err := ReadReducedRunLogV2(mustReader(t, path), path)
	if err != nil || logged.FirstUnreadable != nil {
		t.Fatalf("synthetic sentinel left the admitted log unreadable: %v", err)
	}
	if logged.State.Interactions[interactionID].Answer == nil || *logged.State.Interactions[interactionID].Answer != newRef {
		t.Fatal("synthetic sentinel did not become the admitted answer")
	}
}

// The existing report consumer keeps its external contract: every first
// ingress negative is refused without retained bytes, the valid report keeps
// report/stop identities and meaning, and the published report stays visible
// to the existing read-only consumer.
func Test051ExistingReportConsumer(t *testing.T) {
	counter := filepath.Join(t.TempDir(), "view-processes")
	t.Setenv("CHORUS_FIXTURE_COUNT_FILE", counter)
	installed, path := start051ReportJourney(t)
	t.Run("Options_views", func(t *testing.T) {
		assert051ProblemViews(t, path, counter, "options_input")
	})
	state := readRunState(t, path)
	if state.PendingInteraction == nil {
		t.Fatal("journey lost its pending report")
	}
	reportBrief, err := readJSON[implementationReportBriefWireV2](mustReader(t, path), state.PendingInteraction.Brief)
	if err != nil || reportBrief.Schema != implementationReportBriefV2 || len(reportBrief.Obligations) == 0 || len(reportBrief.Actions) != 2 {
		t.Fatalf("presented report brief changed selected work: %+v %v", reportBrief, err)
	}
	// A run captured with the earlier display keeps that exact display even
	// when the packaged default changes; its non-design focus stays visible.
	display, err := mustReader(t, path).ReadBlob(reportBrief.DisplayPrompt)
	if err != nil || string(display) != "Captured distinct Options prompt for impl-display-v3.\n" {
		t.Fatalf("captured report display changed: %q %v", display, err)
	}
	listen, _, err := Listen(path, "json")
	var pendingView ListenView
	if err != nil || json.Unmarshal(listen, &pendingView) != nil || pendingView.SelectedFocus != "controlled-v2" {
		t.Fatalf("report's captured focus unavailable in listen: %s %v", listen, err)
	}
	evidenceRef, err := mustReader(t, path).PutBlob([]byte("Spec051 run-local report evidence.\n"))
	if err != nil {
		t.Fatal(err)
	}
	valid := build051ReportResponse(t, path, reportBrief, []store.ContentRef{evidenceRef})
	foreignBrief := map[string]any{}
	for k, v := range valid {
		foreignBrief[k] = v
	}
	foreignBrief["implementation_brief_ref"] = store.ContentRef{BlobRef: "sha256:" + strings.Repeat("0", 64), ByteLength: 1}
	unavailableEvidence := map[string]any{}
	for k, v := range valid {
		unavailableEvidence[k] = v
	}
	fake := append([]any(nil), valid["report"].(map[string]any)["obligations"].([]any)...)
	first := map[string]any{}
	for k, v := range fake[0].(map[string]any) {
		first[k] = v
	}
	first["evidence"] = map[string]any{"evidence_refs": []any{map[string]any{"artifact_type": "chorus-review.cue-response.v2", "content": store.ContentRef{BlobRef: "sha256:" + strings.Repeat("1", 64), ByteLength: 1}}}}
	fake[0] = first
	unavailableEvidence["report"] = map[string]any{"summary": "Cites unavailable evidence.", "preparation": "manual", "obligations": fake, "original_risks": valid["report"].(map[string]any)["original_risks"], "new_risks": []any{}}
	stopCarryingReport := map[string]any{"response_schema": "chorus-review.implementation-report-response.v2", "implementation_brief_ref": reportBrief.ImplementationBriefRef, "action": "stop", "report": valid["report"]}
	for i, cell := range []struct {
		id   string
		body map[string]any
	}{
		{reportBrief.InteractionRef + "-stale", valid},
		{reportBrief.InteractionRef, foreignBrief},
		{reportBrief.InteractionRef, map[string]any{"response_schema": "chorus-review.implementation-report-response.v2", "implementation_brief_ref": reportBrief.ImplementationBriefRef, "action": "confirm", "terminal_disposition": "unresolved", "rationale": "Unknown action.", "accepted_risk_refs": []string{}, "report": valid["report"]}},
		{reportBrief.InteractionRef, stopCarryingReport},
		{reportBrief.InteractionRef, unavailableEvidence},
	} {
		before := managedBytes(t, path)
		cue := writeStructuredCue(t, root051(t), fmt.Sprintf("051-bad-report-%d.yaml", i), cell.id, cell.body)
		if out, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", cue); e == nil || !equalBytes(before, managedBytes(t, path)) {
			t.Fatalf("invalid report cue %d was retained or admitted: %s %v", i, out, e)
		}
	}
	before := managedBytes(t, path)
	malformed := filepath.Join(root051(t), "051-malformed-report.yaml")
	if err := os.WriteFile(malformed, []byte("response: [invalid\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if out, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", malformed); e == nil || !equalBytes(before, managedBytes(t, path)) {
		t.Fatalf("malformed report cue was retained or admitted: %s %v", out, e)
	}
	cue := writeStructuredCue(t, root051(t), "051-valid-report.yaml", reportBrief.InteractionRef, valid)
	if out, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", cue); e != nil {
		t.Fatalf("complete factual report cannot close: %s %v", out, e)
	}
	terminal := readRunState(t, path)
	reportStep := stepByRef(&terminal, "implementation_report")
	if terminal.Run.Status != "terminal" || terminal.PendingInteraction != nil || reportStep == nil || reportStep.Status != "completed" || len(reportStep.Outputs) != 2 || reportStep.Outputs[0].ArtifactType != "chorus-review.implementation-report.v2" || reportStep.Outputs[1].ArtifactType != implementationReportOutcomeV2 || terminal.Terminal == nil {
		t.Fatalf("report did not publish exact report and linked terminal: %+v", terminal)
	}
	published, err := readJSON[deliberate.ImplementationReportV2Wire](mustReader(t, path), reportStep.Outputs[0].Content)
	if err != nil || published.Schema != "chorus-review.implementation-report.v2" || published.ReportRef != "implementation-report-000001" || published.RunID != terminal.Run.RunID || published.InteractionRef != reportBrief.InteractionRef || published.ImplementationBriefRef != reportBrief.ImplementationBriefRef || published.TerminalDisposition != "unresolved" || published.Report.Summary != "Spec051 factual implementation report." {
		t.Fatalf("published report lost its exact identities/meaning: %+v %v", published, err)
	}
	outcome, err := readJSON[interactionOutcomeV2](mustReader(t, path), reportStep.Outputs[1].Content)
	if err != nil || outcome.Schema != implementationReportOutcomeV2 || outcome.InteractionRef != reportBrief.InteractionRef || outcome.Action != "report" || outcome.Result != "reported" || len(outcome.ResultRefs) != 1 || outcome.ResultRefs[0] != reportStep.Outputs[0] {
		t.Fatalf("published outcome lost its exact identities: %+v %v", outcome, err)
	}
	retained := managedBytes(t, path)
	if out, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", cue); e == nil || !equalBytes(retained, managedBytes(t, path)) {
		t.Fatalf("duplicate terminal report cue was retained or accepted: %s %v", out, e)
	}
	before = managedBytes(t, path)
	data, _, err := Listen(path, "json")
	if err != nil {
		t.Fatal(err)
	}
	var view ListenView
	if err = json.Unmarshal(data, &view); err != nil {
		t.Fatal(err)
	}
	actual := view.DeliberationSummary
	if view.Status != "terminal" || !actual.FramingOutput || !actual.OptionsFrame || !actual.OptionChoice || !actual.ImplementationBrief || !actual.ImplementationReport || actual.DecisionFrame || actual.OptionGroups != 0 || actual.SelectedUnitCount != 1 {
		t.Fatalf("native report Listen lost completed stages: %+v", actual)
	}
	roots := map[string]bool{}
	for _, location := range view.EvidenceLocations {
		roots[location.ArtifactType] = true
	}
	for _, kind := range []string{ConfigurationResolutionArtifactV8, "chorus-review.interaction-brief.v2", "chorus-review.cue-response.v2", "chorus-review.framing-input.v2", framingOutputV2, problemOptionsInputArtifactV1, problemOptionsOutcomeV1, optionsFrameV2, optionChoiceOutcomeV4, "chorus-review.implementation-brief.v4", implementationReportOutcomeV2, "chorus-review.implementation-report.v2"} {
		if !roots[kind] {
			t.Fatalf("native report Listen omitted directly rooted %s", kind)
		}
	}
	human, _, err := Listen(path, "human")
	if err != nil || !bytes.Contains(human, []byte("composition: framing=")) || bytes.Contains(human, []byte("decision_frame=")) {
		t.Fatalf("native report human Listen: %s %v", human, err)
	}
	if !equalBytes(before, managedBytes(t, path)) {
		t.Fatal("native JSON/human Listen mutated managed bytes")
	}
	assertCompositionPublishedReport(t, path, true)
}

func root051(t *testing.T) string {
	t.Helper()
	return t.TempDir()
}

// Completion consumes the once-admitted answer value: report and stop
// publication cuts rebuild only missing effects from the log, already
// published refs are consumed without reconstruction, post-admission
// schema/evidence are not consulted again, and a missing selected answer is
// an honest read fault rather than a synthesized empty report.
func Test051ReportCompletionUsesAdmittedAnswer(t *testing.T) {
	t.Run("completion_has_no_later_validators", func(t *testing.T) {
		source, err := os.ReadFile("implementation_report_complete_v8.go")
		if err != nil {
			t.Fatal(err)
		}
		text := string(source)
		for _, forbidden := range []string{"validateImplementationReportResponseV2", "validateImplementationReportEvidenceV2", "readSelectedImplementationBriefV3", "encodeCapturedFramingWrapperV8", "responsecontract", "reflect.DeepEqual", "ValidateTerminal", "has unknown action", "immutable brief input", "foreign answer root", "outputs exceed accepted answer", "differs at output"} {
			if strings.Contains(text, forbidden) {
				t.Fatalf("completion re-admits or reproves admitted work through %s", forbidden)
			}
		}
	})
	t.Run("admission_normalizes_once_before_answered", func(t *testing.T) {
		source, err := os.ReadFile("implementation_report_answer_v8.go")
		if err != nil {
			t.Fatal(err)
		}
		text := string(source)
		for _, forbidden := range []string{"readSelectedImplementationBriefV3", "reflect.DeepEqual", "capturedForwardSchema", "report brief is not current"} {
			if strings.Contains(text, forbidden) {
				t.Fatalf("report admission rebuilds or reproves admitted objects through %s", forbidden)
			}
		}
		for _, required := range []string{"implementation_brief_ref", "presentation_ref", "admitted_report", "implementationReportAcceptedAnswerV8"} {
			if !strings.Contains(text, required) {
				t.Fatalf("accepted report answer lost its recorded %s binding", required)
			}
		}
		if strings.Contains(text, "reader.PutBlob(") || strings.Contains(text, "emitAnsweredInteractionRunLogV2(") {
			t.Fatal("typed report preparation owns a publication effect")
		}
		common, err := os.ReadFile("stage_operator_admission.go")
		if err != nil {
			t.Fatal(err)
		}
		publisher := string(common)
		storeIndex := strings.Index(publisher, "reader.PutBlob(prepared.Answer.Canonical)")
		eventIndex := strings.Index(publisher, "emitAnsweredInteractionRunLogV2(")
		if storeIndex < 0 || eventIndex <= storeIndex {
			t.Fatal("common publisher does not store the accepted report before interaction_answered")
		}
	})
	t.Run("report_publication_cuts", func(t *testing.T) {
		installed, path := start051ReportJourney(t)
		state := readRunState(t, path)
		reportBrief, err := readJSON[implementationReportBriefWireV2](mustReader(t, path), state.PendingInteraction.Brief)
		if err != nil {
			t.Fatal(err)
		}
		evidenceRef, err := mustReader(t, path).PutBlob([]byte("Spec051 run-local cut evidence.\n"))
		if err != nil {
			t.Fatal(err)
		}
		cue := writeStructuredCue(t, root051(t), "051-cut-report.yaml", reportBrief.InteractionRef, build051ReportResponse(t, path, reportBrief, []store.ContentRef{evidenceRef}))
		if out, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", cue); e != nil {
			t.Fatalf("factual report cannot close before cuts: %s %v", out, e)
		}
		terminal := readRunState(t, path)
		owner := stepByRef(&terminal, "implementation_report")
		if terminal.Run.Status != "terminal" || owner == nil || len(owner.Outputs) != 2 {
			t.Fatalf("report did not close with exact outputs: %+v", terminal)
		}
		wantOutputs := append([]ArtifactRef{}, owner.Outputs...)
		wantTerminal := *terminal.Terminal
		for _, cut := range []string{"answer", "report", "outcome", "closure", "terminal"} {
			cut051ReportLog(t, path, reportBrief.InteractionRef, cut)
			if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
				t.Fatalf("report %s cut cannot complete from the admitted answer: %s %v", cut, out, e)
			}
			repaired := readRunState(t, path)
			resumed := stepByRef(&repaired, "implementation_report")
			if repaired.Run.Status != "terminal" || resumed == nil || len(resumed.Outputs) != 2 || resumed.Outputs[0] != wantOutputs[0] || resumed.Outputs[1] != wantOutputs[1] || repaired.Terminal == nil || repaired.Terminal.Content != wantTerminal.Content {
				t.Fatalf("report %s cut lost exact output/terminal: %+v", cut, repaired)
			}
			logged, err := ReadReducedRunLogV2(mustReader(t, path), path)
			if err != nil || logged.FirstUnreadable != nil {
				t.Fatalf("repaired report log is unreadable after %s cut: %v", cut, err)
			}
			reports, outcomes, terminals := 0, 0, 0
			for _, entry := range logged.Entries {
				if entry.StepRef == nil || *entry.StepRef != "implementation_report" {
					continue
				}
				if entry.Kind == "artifact_published" {
					if entry.Facts["artifact_type"] == "chorus-review.implementation-report.v2" {
						reports++
					}
					if entry.Facts["artifact_type"] == implementationReportOutcomeV2 {
						outcomes++
					}
				}
				if entry.Kind == "run_terminal" {
					terminals++
				}
			}
			if reports != 1 || outcomes != 1 || terminals != 1 {
				t.Fatalf("report %s cut duplicated effects: report=%d outcome=%d terminal=%d", cut, reports, outcomes, terminals)
			}
		}
		// A genuinely unreadable selected answer is a read fault, never a
		// synthesized empty accepted report.
		cut051ReportLog(t, path, reportBrief.InteractionRef, "answer")
		logged, err := ReadReducedRunLogV2(mustReader(t, path), path)
		if err != nil {
			t.Fatal(err)
		}
		acceptedAnswer := logged.State.Interactions[reportBrief.InteractionRef].Answer
		if acceptedAnswer == nil {
			t.Fatal("cut answer lacks its recorded answer ref")
		}
		blobPath, err := mustReader(t, path).BlobPath(*acceptedAnswer)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(blobPath, []byte("{"), 0600); err != nil {
			t.Fatal(err)
		}
		if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e == nil {
			t.Fatalf("unreadable selected answer was completed or synthesized: %s", out)
		} else if combined := string(out) + e.Error(); !strings.Contains(combined, "report") && !strings.Contains(combined, "invalid") && !strings.Contains(combined, "unmarshal") && !strings.Contains(combined, "digest") {
			t.Fatalf("unreadable selected answer produced an unrelated fault: %v", e)
		}
		broken := readRunState(t, path)
		if broken.Run.Status == "terminal" || stepByRef(&broken, "implementation_report") == nil || len(stepByRef(&broken, "implementation_report").Outputs) != 0 {
			t.Fatalf("unreadable selected answer synthesized terminal or empty report: %+v", broken)
		}
	})
	t.Run("stop_publication_cut", func(t *testing.T) {
		installed, path := start051ReportJourney(t)
		state := readRunState(t, path)
		reportBrief, err := readJSON[implementationReportBriefWireV2](mustReader(t, path), state.PendingInteraction.Brief)
		if err != nil {
			t.Fatal(err)
		}
		cue := writeStructuredCue(t, root051(t), "051-cut-stop.yaml", reportBrief.InteractionRef, map[string]any{"response_schema": "chorus-review.implementation-report-response.v2", "implementation_brief_ref": reportBrief.ImplementationBriefRef, "action": "stop"})
		if out, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", cue); e != nil {
			t.Fatalf("report Stop could not close: %s %v", out, e)
		}
		stopped := readRunState(t, path)
		owner := stepByRef(&stopped, "implementation_report")
		if stopped.Run.Status != "terminal" || owner == nil || len(owner.Outputs) != 1 || owner.Outputs[0].ArtifactType != implementationReportOutcomeV2 || stopped.Terminal == nil {
			t.Fatalf("report Stop fabricated report or lost outcome: %+v", stopped)
		}
		wantOutcome, wantTerminal := owner.Outputs[0], *stopped.Terminal
		for _, cut := range []string{"answer", "outcome", "closure", "terminal"} {
			cut051ReportLog(t, path, reportBrief.InteractionRef, cut)
			if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
				t.Fatalf("stop %s cut cannot complete from the admitted answer: %s %v", cut, out, e)
			}
			repaired := readRunState(t, path)
			resumed := stepByRef(&repaired, "implementation_report")
			if repaired.Run.Status != "terminal" || resumed == nil || len(resumed.Outputs) != 1 || resumed.Outputs[0] != wantOutcome || repaired.Terminal == nil || repaired.Terminal.Content != wantTerminal.Content {
				t.Fatalf("stop %s cut lost exact outcome/terminal: %+v", cut, repaired)
			}
			logged, err := ReadReducedRunLogV2(mustReader(t, path), path)
			if err != nil || logged.FirstUnreadable != nil {
				t.Fatalf("stop %s cut has unreadable log: %v", cut, err)
			}
			accepted := logged.State.Interactions[reportBrief.InteractionRef]
			if accepted.Answer == nil {
				t.Fatal("stop lost its admitted answer")
			}
			answer, err := readJSON[map[string]json.RawMessage](mustReader(t, path), *accepted.Answer)
			if err != nil {
				t.Fatal(err)
			}
			if _, exists := answer["admitted_report"]; exists {
				t.Fatal("stop answer synthesized an admitted report")
			}
			reports, outcomes, terminals := 0, 0, 0
			for _, entry := range logged.Entries {
				if entry.StepRef == nil || *entry.StepRef != "implementation_report" {
					continue
				}
				if entry.Kind == "artifact_published" {
					switch entry.Facts["artifact_type"] {
					case deliberate.ImplementationReportV2:
						reports++
					case implementationReportOutcomeV2:
						outcomes++
					}
				}
				if entry.Kind == "run_terminal" {
					terminals++
				}
			}
			if reports != 0 || outcomes != 1 || terminals != 1 {
				t.Fatalf("stop %s cut changed effect counts: report=%d outcome=%d terminal=%d", cut, reports, outcomes, terminals)
			}
		}
	})
	t.Run("completes_without_post_admission_schema_or_evidence", func(t *testing.T) {
		installed, path := start051ReportJourney(t)
		reader := mustReader(t, path)
		state := readRunState(t, path)
		reportBrief, err := readJSON[implementationReportBriefWireV2](reader, state.PendingInteraction.Brief)
		if err != nil {
			t.Fatal(err)
		}
		evidenceRef, err := reader.PutBlob([]byte("Spec051 run-local evidence deleted after admission.\n"))
		if err != nil {
			t.Fatal(err)
		}
		cue := writeStructuredCue(t, root051(t), "051-unavailable-after-admission.yaml", reportBrief.InteractionRef, build051ReportResponse(t, path, reportBrief, []store.ContentRef{evidenceRef}))
		if out, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", cue); e != nil {
			t.Fatalf("valid cited report cannot be admitted: %s %v", out, e)
		}
		cut051ReportLog(t, path, reportBrief.InteractionRef, "answer")
		// Make the captured forward schemas and the cited evidence blob
		// unavailable after admission. Completion of the admitted answer no
		// longer consults them.
		state = readRunState(t, path)
		resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
		if err != nil {
			t.Fatal(err)
		}
		deleted := 0
		for _, schemaName := range []string{"implementation-report-v2", "implementation-report-outcome-v2"} {
			ref, _, e := capturedForwardSchema(reader, resolution, schemaName)
			if e != nil {
				t.Fatal(e)
			}
			blobPath, e := reader.BlobPath(ref)
			if e != nil {
				t.Fatal(e)
			}
			if err := os.Remove(blobPath); err != nil {
				t.Fatal(err)
			}
			deleted++
		}
		evidencePath, err := reader.BlobPath(evidenceRef)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(evidencePath); err != nil {
			t.Fatal(err)
		}
		deleted++
		if deleted != 3 {
			t.Fatalf("unexpected deletion count: %d", deleted)
		}
		if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
			t.Fatalf("completion consulted post-admission schema/evidence: %s %v", out, e)
		}
		repaired := readRunState(t, path)
		owner := stepByRef(&repaired, "implementation_report")
		if repaired.Run.Status != "terminal" || owner == nil || len(owner.Outputs) != 2 || owner.Outputs[0].ArtifactType != "chorus-review.implementation-report.v2" || owner.Outputs[1].ArtifactType != implementationReportOutcomeV2 {
			t.Fatalf("completion without post-admission schema/evidence lost exact effects: %+v", repaired)
		}
	})
	t.Run("stored_response_preserves_submitted_array", func(t *testing.T) {
		installed, path := start051ReportJourney(t)
		reader := mustReader(t, path)
		state := readRunState(t, path)
		reportBrief, err := readJSON[implementationReportBriefWireV2](reader, state.PendingInteraction.Brief)
		if err != nil {
			t.Fatal(err)
		}
		evidenceRef, err := reader.PutBlob([]byte("Spec051 array-shape run-local evidence.\n"))
		if err != nil {
			t.Fatal(err)
		}
		cue := writeStructuredCue(t, root051(t), "051-array-report.yaml", reportBrief.InteractionRef, build051ReportResponse(t, path, reportBrief, []store.ContentRef{evidenceRef}))
		if out, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", cue); e != nil {
			t.Fatalf("report with an explicit empty accepted-risk array cannot close: %s %v", out, e)
		}
		logged, err := ReadReducedRunLogV2(mustReader(t, path), path)
		if err != nil || logged.FirstUnreadable != nil {
			t.Fatalf("closed report log is unreadable: %v", err)
		}
		answerRef := logged.State.Interactions[reportBrief.InteractionRef].Answer
		if answerRef == nil {
			t.Fatal("closed report answer lacks its recorded answer ref")
		}
		stored, err := mustReader(t, path).ReadBlob(*answerRef)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(stored, []byte(`"accepted_risk_refs":[]`)) {
			t.Fatalf("accepted answer lost the submitted required empty array: %s", stored)
		}
		terminal := readRunState(t, path)
		owner := stepByRef(&terminal, "implementation_report")
		if terminal.Run.Status != "terminal" || owner == nil || len(owner.Outputs) != 2 {
			t.Fatalf("array-shape report did not publish exact outputs: %+v", terminal)
		}
		published, err := mustReader(t, path).ReadBlob(owner.Outputs[0].Content)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(published, []byte(`"accepted_risk_refs":null`)) || !bytes.Contains(published, []byte(`"accepted_risk_refs":[]`)) {
			t.Fatalf("published report lost its canonical accepted_risk_refs array shape: %s", published)
		}
		resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
		if err != nil {
			t.Fatal(err)
		}
		_, shape, e := capturedForwardSchema(reader, resolution, "implementation-report-v2")
		if e != nil {
			t.Fatal(e)
		}
		if _, e := responsecontract.Validate(shape, published); e != nil {
			t.Fatalf("published report differs from its canonical schema: %v", e)
		}
	})
	t.Run("admitted_value_and_published_ref_oracle", func(t *testing.T) {
		// The once-admitted normalized value owns the published report; a
		// changed admitted value is projected, never re-derived from the
		// original response bytes.
		installed, path := start051ReportJourney(t)
		reader := mustReader(t, path)
		state := readRunState(t, path)
		reportBrief, err := readJSON[implementationReportBriefWireV2](reader, state.PendingInteraction.Brief)
		if err != nil {
			t.Fatal(err)
		}
		evidenceRef, err := reader.PutBlob([]byte("Spec051 sentinel run-local evidence.\n"))
		if err != nil {
			t.Fatal(err)
		}
		cue := writeStructuredCue(t, root051(t), "051-sentinel-report.yaml", reportBrief.InteractionRef, build051ReportResponse(t, path, reportBrief, []store.ContentRef{evidenceRef}))
		if out, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", cue); e != nil {
			t.Fatalf("sentinel report cannot be admitted: %s %v", out, e)
		}
		cut051ReportLog(t, path, reportBrief.InteractionRef, "answer")
		inject051SyntheticAdmittedAnswer(t, path, reportBrief.InteractionRef, func(value *implementationReportAcceptedAnswerV8) {
			value.AdmittedReport.Summary = "Spec051 synthetic sentinel normalized summary."
		})
		if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
			t.Fatalf("completion cannot consume the admitted normalized value: %s %v", out, e)
		}
		terminal := readRunState(t, path)
		owner := stepByRef(&terminal, "implementation_report")
		if terminal.Run.Status != "terminal" || owner == nil || len(owner.Outputs) != 2 {
			t.Fatalf("sentinel completion lost exact outputs: %+v", terminal)
		}
		published, err := readJSON[deliberate.ImplementationReportV2Wire](mustReader(t, path), owner.Outputs[0].Content)
		if err != nil || published.Report.Summary != "Spec051 synthetic sentinel normalized summary." {
			t.Fatalf("published report did not project the admitted normalized value: %+v %v", published, err)
		}
		// A previously published report ref remains selected even when a
		// changed admitted value would reconstruct different report bytes.
		installed, path = start051ReportJourney(t)
		reader = mustReader(t, path)
		state = readRunState(t, path)
		reportBrief, err = readJSON[implementationReportBriefWireV2](reader, state.PendingInteraction.Brief)
		if err != nil {
			t.Fatal(err)
		}
		evidenceRef, err = reader.PutBlob([]byte("Spec051 published-ref evidence.\n"))
		if err != nil {
			t.Fatal(err)
		}
		cue = writeStructuredCue(t, root051(t), "051-published-ref-report.yaml", reportBrief.InteractionRef, build051ReportResponse(t, path, reportBrief, []store.ContentRef{evidenceRef}))
		if out, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", cue); e != nil {
			t.Fatalf("published-ref report cannot close before its cut: %s %v", out, e)
		}
		closed := readRunState(t, path)
		owner = stepByRef(&closed, "implementation_report")
		if closed.Run.Status != "terminal" || owner == nil || len(owner.Outputs) != 2 {
			t.Fatalf("published-ref report did not close with exact outputs: %+v", closed)
		}
		wantReport := owner.Outputs[0]
		wantSummary := "Spec051 factual implementation report."
		cut051ReportLog(t, path, reportBrief.InteractionRef, "outcome")
		inject051SyntheticAdmittedAnswer(t, path, reportBrief.InteractionRef, func(value *implementationReportAcceptedAnswerV8) {
			value.AdmittedReport.Summary = "Spec051 synthetic reconstruction that must not win."
		})
		if out, e := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); e != nil {
			t.Fatalf("published-ref completion cannot resume from the log: %s %v", out, e)
		}
		repaired := readRunState(t, path)
		resumed := stepByRef(&repaired, "implementation_report")
		if repaired.Run.Status != "terminal" || resumed == nil || len(resumed.Outputs) != 2 || resumed.Outputs[0] != wantReport {
			t.Fatalf("existing published report ref lost the selection to a changed reconstruction: %+v", repaired)
		}
		published, err = readJSON[deliberate.ImplementationReportV2Wire](mustReader(t, path), resumed.Outputs[0].Content)
		if err != nil || published.Report.Summary != wantSummary {
			t.Fatalf("published report content changed under a changed admitted value: %+v %v", published, err)
		}
		logged, err := ReadReducedRunLogV2(mustReader(t, path), path)
		if err != nil || logged.FirstUnreadable != nil {
			t.Fatalf("published-ref log is unreadable after resume: %v", err)
		}
		reports := 0
		for _, entry := range logged.Entries {
			if entry.StepRef == nil || *entry.StepRef != "implementation_report" || entry.Kind != "artifact_published" || entry.Facts["artifact_type"] != "chorus-review.implementation-report.v2" {
				continue
			}
			reports++
		}
		if reports != 1 {
			t.Fatalf("published-ref resume duplicated report publication: %d", reports)
		}
	})
}
