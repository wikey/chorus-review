package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
)

// Real offline MCP submissions fail schema admission, then an operator retry
// and manual supply reach the native choice and full-input Brief. Original
// sources/configuration are removed after capture. The test stops at the report
// interaction and makes no report, archive, or live-provider qualification claim.
func Test051NativeOptionsCapturedRecovery(t *testing.T) {
	root := t.TempDir()
	helper := filepath.Join(t.TempDir(), "fakeclient")
	if output, err := (exec.Command("go", "build", "-o", helper, "../inference/testdata/fakeclient")).CombinedOutput(); err != nil {
		t.Fatalf("build offline fakeclient: %v\n%s", err, output)
	}
	launches := filepath.Join(root, "fakeclient-launches")
	t.Setenv("CHORUS_FIXTURE_COUNT_FILE", launches)
	invalidTasks := make([]string, 0, 128)
	for number := 1; number <= 128; number++ {
		invalidTasks = append(invalidTasks, fmt.Sprintf("options-generate-%06d", number))
	}
	t.Setenv("CHORUS_FIXTURE_INVALID_TASKS", strings.Join(invalidTasks, ","))
	binary := activateInstalledTestBundle(t)
	inputDir := filepath.Join(root, "input")
	bundle := writeManagedFixtureReviewBundle(t, root)
	seed := map[string][]byte{}
	for _, name := range []string{"spec.md", "plan.md", "constitution.md"} {
		data, err := os.ReadFile(filepath.Join(inputDir, name))
		if err != nil {
			t.Fatal(err)
		}
		seed[name] = data
	}
	configPath := installUserConfig(t, root, recovery051Catalog(helper))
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
		return result
	}
	initial := command("sing", "--profile", "aria", "--focus", "design-review", "--review-bundle", bundle)
	path, _ := initial["run"].(string)
	if initial["status"] != "awaiting_input" || path == "" {
		t.Fatalf("recovery051 initial=%v", initial)
	}
	answer := func(name string, response any) map[string]any {
		t.Helper()
		state := readState(t, path)
		if state.PendingInteraction == nil {
			t.Fatalf("%s missing interaction", name)
		}
		encoded, err := json.Marshal(response)
		if err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(root, fmt.Sprintf("%s.yaml", name))
		if err = os.WriteFile(file, []byte(fmt.Sprintf("cue_schema: chorus-review.cue-response.v2\ninteraction_ref: %s\nresponse: %s\n", state.PendingInteraction.InteractionRef, encoded)), 0600); err != nil {
			t.Fatal(err)
		}
		return command("cue", path, "--answer", file)
	}
	// The satisfied Review completes factually and parks the journey at its
	// Framing input; no approval answer exists on the completion basis.
	review := readState(t, path)
	if review.ReviewControl.CompletedReviewRef == nil || review.ReviewControl.ApprovedReviewRecordRef != nil {
		t.Fatalf("recovery051 review state lacks its factual completion: %+v", review.ReviewControl)
	}
	// The journey continues on captured input only: remove the original
	// sources, user configuration and review bundle, while preserving the
	// fakeclient helper executable and the installed CLI bundle that later
	// dispatches still need.
	for _, original := range []string{inputDir, filepath.Dir(configPath), bundle} {
		if err := os.RemoveAll(original); err != nil {
			t.Fatal(err)
		}
	}
	supply := recovery051Supply(t)
	var submitted deliberate.ProblemOptionsInputV1
	failures, recoveryIDs := []recovery051Failure{}, []string{}
	for i := 0; i < 24; i++ {
		state := readState(t, path)
		if state.PendingInteraction == nil && state.Run.Status != "terminal" {
			command("sing", "--run", path)
			state = readState(t, path)
		}
		if state.PendingInteraction == nil {
			if state.Run.Status == "terminal" {
				t.Fatalf("recovery051 reached terminal before its report cue: %+v", state.Run)
			}
			continue
		}
		reader, _, err := store.OpenReader(path)
		if err != nil {
			t.Fatal(err)
		}
		raw := journey051Blob(t, reader, state.PendingInteraction.Brief)
		var brief map[string]json.RawMessage
		if json.Unmarshal(raw, &brief) != nil {
			t.Fatalf("recovery051 brief is unreadable: %s", raw)
		}
		var family string
		if json.Unmarshal(brief["family"], &family) != nil {
			var label struct {
				Type string `json:"type"`
			}
			if json.Unmarshal(brief["label"], &label) != nil || label.Type != "assignment_recovery" {
				t.Fatalf("recovery051 brief lacks family: %s", raw)
			}
			family = label.Type
		}
		switch family {
		case "assignment_recovery":
			log, err := run.ReadReducedRunLogV2(reader, path)
			if err != nil || log.FirstUnreadable != nil {
				t.Fatalf("recovery051 recovery is unreadable: %v %+v", err, log.FirstUnreadable)
			}
			schema := reviewFixtureRecoverySchema(t, log.State.Interactions[state.PendingInteraction.InteractionRef])
			var facts struct {
				Unresolved []struct {
					AssignmentRef        store.ContentRef   `json:"assignment_ref"`
					Reason               string             `json:"reason"`
					SourceAttemptRefs    []store.ContentRef `json:"source_attempt_refs"`
					CurrentTargetRef     string             `json:"current_target_ref"`
					CompatibleTargetRefs []string           `json:"compatible_target_refs"`
					AvailableActions     []string           `json:"available_actions"`
				} `json:"unresolved_assignment_facts"`
				Stop bool `json:"stop_available"`
			}
			if json.Unmarshal(brief["facts"], &facts) != nil || len(facts.Unresolved) != 1 || !facts.Stop {
				t.Fatalf("recovery051 captured recovery facts=%s", raw)
			}
			failure := facts.Unresolved[0]
			if failure.Reason != "missing" || len(failure.SourceAttemptRefs) == 0 || failure.CurrentTargetRef == "" ||
				!slices.Contains(failure.CompatibleTargetRefs, failure.CurrentTargetRef) ||
				!slices.Contains(failure.AvailableActions, "retry_same_target") || !slices.Contains(failure.AvailableActions, "operator_supply_response") {
				t.Fatalf("recovery051 captured failure is not supply-advertised: %+v", failure)
			}
			// A rejected MCP submission has captured process/admission evidence,
			// but it does not designate provider content to the Options parser.
			var attempt struct {
				ParseStatus           string            `json:"parse_status"`
				ProviderContentRef    *store.ContentRef `json:"provider_content_ref"`
				ProcessObservationRef *store.ContentRef `json:"process_observation_ref"`
			}
			if json.Unmarshal(journey051Blob(t, reader, failure.SourceAttemptRefs[0]), &attempt) != nil || attempt.ParseStatus != "absent" || attempt.ProviderContentRef != nil || attempt.ProcessObservationRef == nil {
				t.Fatalf("recovery051 lacks actual captured failed process: %+v", attempt)
			}
			var process struct {
				Evidence struct {
					Outcome    string `json:"outcome"`
					Marker     bool   `json:"server_started"`
					Submission struct {
						RecordState     string `json:"record_state"`
						AdmissionResult string `json:"admission_result"`
					} `json:"submission"`
				} `json:"evidence"`
			}
			if json.Unmarshal(journey051Blob(t, reader, *attempt.ProcessObservationRef), &process) != nil || process.Evidence.Outcome != "schema_invalid_submission" || !process.Evidence.Marker || process.Evidence.Submission.RecordState != "valid" || process.Evidence.Submission.AdmissionResult != "schema_invalid" {
				t.Fatalf("recovery051 failure is not a real rejected MCP submission: %+v", process)
			}
			failures = append(failures, recovery051Failure{Assignment: failure.AssignmentRef, Attempts: failure.SourceAttemptRefs})
			recoveryIDs = append(recoveryIDs, state.PendingInteraction.InteractionRef)
			if len(failures) == 1 {
				answer(fmt.Sprintf("recovery051-retry-%02d", i), map[string]any{"response_schema": schema, "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": failure.AssignmentRef, "action": "retry_same_target"}}})
			} else if len(failures) == 2 {
				// A manual supply with retired emphasis fields is refused
				// without a new call or any run-state change.
				invalid := recovery051InvalidSupply(t)
				beforeLog, e := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
				if e != nil {
					t.Fatal(e)
				}
				beforeState := readState(t, path)
				beforeLaunches := recovery051LaunchCount(t, launches)
				refusedFile := filepath.Join(root, fmt.Sprintf("recovery051-invalid-%02d.json", i))
				if e = os.WriteFile(refusedFile, invalid, 0o600); e != nil {
					t.Fatal(e)
				}
				invalidDigest := sha256.Sum256(invalid)
				refusedAnswer := filepath.Join(root, fmt.Sprintf("recovery051-invalid-%02d.yaml", i))
				encoded, e := json.Marshal(map[string]any{"response_schema": schema, "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": failure.AssignmentRef, "action": "operator_supply_response", "response_path": refusedFile, "response_sha256": hex.EncodeToString(invalidDigest[:]), "preparation": "manual"}}})
				if e != nil {
					t.Fatal(e)
				}
				if e = os.WriteFile(refusedAnswer, []byte(fmt.Sprintf("cue_schema: chorus-review.cue-response.v2\ninteraction_ref: %s\nresponse: %s\n", state.PendingInteraction.InteractionRef, encoded)), 0o600); e != nil {
					t.Fatal(e)
				}
				output, e := exec.CommandContext(context.Background(), binary, "cue", path, "--answer", refusedAnswer).CombinedOutput()
				if e == nil || !bytes.Contains(output, []byte("Options operator supply failed captured response or selected semantic admission")) {
					t.Fatalf("recovery051 invalid supply was not refused: err=%v output=%s", e, output)
				}
				afterLog, e := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
				if e != nil {
					t.Fatal(e)
				}
				afterState := readState(t, path)
				if !bytes.Equal(beforeLog, afterLog) || !reflect.DeepEqual(beforeState.PendingInteraction, afterState.PendingInteraction) ||
					beforeState.Run.Revision != afterState.Run.Revision || recovery051LaunchCount(t, launches) != beforeLaunches {
					t.Fatal("recovery051 refused supply changed the run")
				}
				// The operator then supplies an independent valid current
				// general response on the same admitted interaction.
				supplyFile := filepath.Join(root, fmt.Sprintf("recovery051-supply-%02d.json", i))
				if e = os.WriteFile(supplyFile, supply.Exact, 0o600); e != nil {
					t.Fatal(e)
				}
				answer(fmt.Sprintf("recovery051-supply-%02d", i), map[string]any{"response_schema": schema, "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": failure.AssignmentRef, "action": "operator_supply_response", "response_path": supplyFile, "response_sha256": supply.SHA256, "preparation": "manual"}}})
			} else {
				t.Fatalf("recovery051 unexpected third recovery: %s", raw)
			}
		case "framing_input":
			var facts map[string]json.RawMessage
			if json.Unmarshal(brief["facts"], &facts) != nil {
				t.Fatalf("recovery051 %s brief lacks facts: %s", family, raw)
			}
			answer(fmt.Sprintf("recovery051-%02d", i), map[string]any{"response_schema": "chorus-review.framing-input-response.v2", "action": "use_presented", "presented_input_ref": facts["presented_input_ref"]})
		case "framing_questions":
			answer(fmt.Sprintf("recovery051-%02d", i), recovery051QuestionAnswer(t, raw))
		case "framing_portfolio":
			problem := journey051AuthoredProblem(journey051SelectedFindings(t, reader, state))
			portfolio := deliberate.ProblemPortfolioV1{Strategy: journey051Strategy, ProblemCountRationale: journey051CountBasis, Problems: []deliberate.ProblemV1{problem}}
			answer(fmt.Sprintf("recovery051-%02d", i), map[string]any{"response_schema": "chorus-review.problem-portfolio-response.v1", "action": "authorize_complete_portfolio", "facts_ref": brief["origin_root"], "portfolio": portfolio, "preparation": "manual"})
		case "options_input":
			problem := journey051AuthoredProblem(journey051SelectedFindings(t, reader, state))
			submitted = deliberate.ProblemOptionsInputV1{Problem: problem, Guidance: journey051Guidance(problem.ProblemRef), Exclusions: journey051Exclusions(problem.ProblemRef)}
			var presented struct {
				Contributions []struct {
					ContributionRef store.ContentRef `json:"contribution_ref"`
					Candidate       struct {
						Problems []struct {
							ProblemRef string `json:"problem_ref"`
						} `json:"problems"`
					} `json:"candidate"`
				} `json:"contributions"`
			}
			if json.Unmarshal(raw, &presented) != nil || len(presented.Contributions) == 0 || len(presented.Contributions[0].Candidate.Problems) == 0 {
				t.Fatalf("recovery051 lacks presented contribution: %s", raw)
			}
			pair := deliberate.CounselItemRef{ContributionRef: presented.Contributions[0].ContributionRef, ItemRef: presented.Contributions[0].Candidate.Problems[0].ProblemRef}
			submitted.Guidance[1].CounselRefs = []deliberate.CounselItemRef{pair}
			submitted.Exclusions[0].CounselRefs = []deliberate.CounselItemRef{pair}
			portfolio := deliberate.ProblemPortfolioV1{Strategy: journey051Strategy, ProblemCountRationale: journey051CountBasis, Problems: []deliberate.ProblemV1{problem}}
			answer(fmt.Sprintf("recovery051-%02d", i), map[string]any{"response_schema": "chorus-review.problem-options-input-response.v2", "framing_output_ref": brief["framing_output_ref"], "action": "authorize_complete_options_input", "portfolio": portfolio, "inputs": []deliberate.ProblemOptionsInputV1{submitted}, "preparation": "manual"})
		case "option_choice":
			var choice struct {
				OptionsFrameRef json.RawMessage `json:"options_frame_ref"`
				Units           []struct {
					UnitRef string `json:"unit_ref"`
					Offers  []struct {
						CandidateRef string `json:"candidate_ref"`
					} `json:"offers"`
				} `json:"units"`
			}
			if json.Unmarshal(raw, &choice) != nil || len(choice.Units) == 0 || len(choice.Units[0].Offers) == 0 {
				t.Fatalf("recovery051 choice brief %s", raw)
			}
			selections := []any{}
			for _, unit := range choice.Units {
				selections = append(selections, map[string]any{"unit_ref": unit.UnitRef, "candidate_ref": unit.Offers[0].CandidateRef})
			}
			answer(fmt.Sprintf("recovery051-%02d", i), map[string]any{"response_schema": "chorus-review.option-choice-response.v3", "action": "select", "options_frame_ref": choice.OptionsFrameRef, "selections": selections})
		case "implementation_report":
			var pending struct {
				ImplementationBriefRef json.RawMessage `json:"implementation_brief_ref"`
			}
			if json.Unmarshal(raw, &pending) != nil || len(pending.ImplementationBriefRef) == 0 {
				t.Fatalf("recovery051 report cue lacks its brief: %s", raw)
			}
			recovery051Verify(t, path, submitted, supply, failures, recoveryIDs, seed, launches)
			return
		default:
			t.Fatalf("unexpected recovery051 interaction family=%q brief=%s", family, raw)
		}
	}
	t.Fatal("recovery051 journey exceeded 24 traversal steps")
}

func recovery051QuestionAnswer(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var brief struct {
		Facts struct {
			QuestionnaireRef      store.ContentRef `json:"questionnaire_ref"`
			PresentedQuestionRefs []string         `json:"presented_question_refs"`
		} `json:"facts"`
	}
	if err := json.Unmarshal(raw, &brief); err != nil || brief.Facts.QuestionnaireRef.BlobRef == "" || len(brief.Facts.PresentedQuestionRefs) == 0 {
		t.Fatalf("recovery051 lacks presented semantic Questions: %v %s", err, raw)
	}
	answers := []deliberate.SemanticTextAnswer{}
	for _, ref := range brief.Facts.PresentedQuestionRefs {
		answers = append(answers, deliberate.SemanticTextAnswer{QuestionRef: ref, Text: "Require repeatability and a separately fixed correctness oracle for this correction."})
	}
	return map[string]any{"response_schema": deliberate.FramingTextAnswersV1Schema, "action": "continue", "questionnaire_ref": brief.Facts.QuestionnaireRef, "answers": answers}
}

func recovery051AssertCommonRequests(t *testing.T, state run.State, reviewRoles, framingRoles int) {
	t.Helper()
	wanted := map[string]int{"review": reviewRoles, "framing_ballots": framingRoles, "framing_questions": 1, "framing_counsel": framingRoles}
	observed := map[string]int{}
	for _, step := range state.Steps {
		if step.StepRef == "framing_proposal" || step.StepRef == "framing_unit_factor" {
			t.Fatalf("recovery051 used retired step %s", step.StepRef)
		}
		if _, ok := wanted[step.StepRef]; !ok {
			continue
		}
		for _, input := range step.Inputs {
			if input.ArtifactType == request.ExecutorRequestSchemaV8 {
				observed[step.StepRef]++
			}
		}
	}
	if !reflect.DeepEqual(observed, wanted) {
		t.Fatalf("recovery051 common Framing requests=%v want %v", observed, wanted)
	}
}

type recovery051Failure struct {
	Assignment store.ContentRef
	Attempts   []store.ContentRef
}

type recovery051OperatorSupply struct {
	Exact     []byte
	SHA256    string
	Solutions []deliberate.OptionSolutionV3
}

// recovery051Verify closes the journey at the pending implementation_report
// interaction: the two real captured failures, the fresh retry, the refused
// invalid supply boundary, the admitted manual supply with operator
// attribution, and the full-input Brief carrying the exact supplied solution.
func recovery051Verify(t *testing.T, path string, submitted deliberate.ProblemOptionsInputV1, supply recovery051OperatorSupply, failures []recovery051Failure, recoveryIDs []string, seed map[string][]byte, launches string) {
	t.Helper()
	state := readState(t, path)
	if state.Run.Status == "terminal" || state.PendingInteraction == nil {
		t.Fatalf("recovery051 expected pending implementation_report: %+v", state.Run)
	}
	if len(failures) != 2 || len(recoveryIDs) != 2 || failures[0].Assignment == failures[1].Assignment || recoveryIDs[0] == recoveryIDs[1] ||
		slices.EqualFunc(failures[0].Attempts, failures[1].Attempts, func(a, b store.ContentRef) bool { return a == b }) {
		t.Fatalf("recovery051 recovery identities=%+v %v", failures, recoveryIDs)
	}
	reader, _, err := store.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	if hasNativeStep(state, "options_evaluate") {
		t.Fatal("recovery051 generated_only profile evaluated options")
	}
	// The two captured generation requests: the original and its fresh retry.
	requests, requestRefs := []request.ExecutorRequestV8{}, []store.ContentRef{}
	for i := range state.Steps {
		step := &state.Steps[i]
		if step.StepRef != "options_generate" {
			continue
		}
		for _, input := range step.Inputs {
			if input.ArtifactType != request.ExecutorRequestSchemaV8 {
				continue
			}
			envelope, e := request.DecodeCapturedExecutorRequestV8(journey051Blob(t, reader, input.Content))
			if e != nil {
				t.Fatal(e)
			}
			requests = append(requests, envelope)
			requestRefs = append(requestRefs, input.Content)
		}
	}
	if len(requests) != 2 {
		t.Fatalf("recovery051 captured generation requests=%d, want 2", len(requests))
	}
	original, successor := requests[0], requests[1]
	if original.AssignmentRef != failures[0].Assignment || successor.AssignmentRef != failures[1].Assignment {
		t.Fatal("recovery051 requests do not match the recovered assignments")
	}
	if successor.FreshInvocation == nil || successor.FreshInvocation.CacheRead || successor.FreshInvocation.FreshnessRef == "" {
		t.Fatal("recovery051 retry lost its fresh invocation identity")
	}
	if !reflect.DeepEqual(original.Sources, successor.Sources) || !reflect.DeepEqual(original.SourceAliases, successor.SourceAliases) ||
		!reflect.DeepEqual(original.ReusablePrefixParts, successor.ReusablePrefixParts) || !reflect.DeepEqual(original.ResponseContract, successor.ResponseContract) ||
		len(original.RequestSuffixParts) != len(successor.RequestSuffixParts) {
		t.Fatal("recovery051 retry remade captured source/assets/contract")
	}
	for i, part := range original.RequestSuffixParts {
		other := successor.RequestSuffixParts[i]
		if part.Kind != other.Kind || part.SemanticIdentity != other.SemanticIdentity || !bytes.Equal(part.Content, other.Content) {
			t.Fatal("recovery051 retry changed captured task meaning/bytes")
		}
		if !strings.HasPrefix(part.PartRef, "options-task:") && part.PartRef != other.PartRef {
			t.Fatal("recovery051 retry changed unrelated source navigation")
		}
	}
	for _, envelope := range requests {
		matched := false
		for _, part := range envelope.RequestSuffixParts {
			if !strings.HasPrefix(part.PartRef, "options-task:") {
				continue
			}
			var task struct {
				UnitRef string                           `json:"unit_ref"`
				Content deliberate.ProblemOptionsInputV1 `json:"content"`
			}
			if err := json.Unmarshal(part.Content, &task); err != nil || task.UnitRef != submitted.Problem.ProblemRef || !reflect.DeepEqual(task.Content, submitted) {
				t.Fatalf("recovery051 captured task lost submitted work: %v %s", err, part.Content)
			}
			matched = true
		}
		if !matched {
			t.Fatal("recovery051 request lacks its captured Options task")
		}
		seeded := map[string]bool{}
		for _, source := range envelope.Sources {
			for name, data := range seed {
				seeded[name] = seeded[name] || bytes.Equal(source.Content, data)
			}
		}
		for name := range seed {
			if !seeded[name] {
				t.Fatalf("recovery051 request lacks captured seed bytes for %s", name)
			}
		}
	}
	rows := map[store.ContentRef]run.AssignmentState{}
	for _, row := range state.AssignmentExecution.Assignments {
		rows[row.AssignmentArtifactRef] = row
	}
	originalRow, retryRow := rows[failures[0].Assignment], rows[failures[1].Assignment]
	if originalRow.Status != "superseded" || originalRow.SupersededBy == nil || *originalRow.SupersededBy != retryRow.AssignmentRef || !reflect.DeepEqual(originalRow.AttemptRefs, failures[0].Attempts) {
		t.Fatalf("recovery051 original assignment chain=%+v", originalRow)
	}
	var operatorRow *run.AssignmentState
	for i := range state.AssignmentExecution.Assignments {
		row := &state.AssignmentExecution.Assignments[i]
		if row.AssignmentArtifactRef == failures[0].Assignment || row.AssignmentArtifactRef == failures[1].Assignment {
			continue
		}
		var assignment struct {
			StepRef string `json:"step_ref"`
		}
		if json.Unmarshal(journey051Blob(t, reader, row.AssignmentArtifactRef), &assignment) != nil || assignment.StepRef != "options_generate" {
			continue
		}
		if row.Status == "selected" {
			if operatorRow != nil {
				t.Fatal("recovery051 selected more than one options assignment")
			}
			operatorRow = row
		}
	}
	if operatorRow == nil || operatorRow.OperatorResponseRef == nil || operatorRow.SelectedValueRef == nil || operatorRow.DecisionRef == nil {
		t.Fatalf("recovery051 supplied assignment lacks operator attribution: %+v", operatorRow)
	}
	if retryRow.Status != "superseded" || retryRow.SupersededBy == nil || *retryRow.SupersededBy != operatorRow.AssignmentRef || !reflect.DeepEqual(retryRow.AttemptRefs, failures[1].Attempts) {
		t.Fatalf("recovery051 retry assignment chain=%+v", retryRow)
	}
	// The admitted manual supply: exact operator bytes, the failed source
	// attempts, and the operator decision that authorized them.
	wires, decisions, results := 0, 0, 0
	for i := range state.Steps {
		step := &state.Steps[i]
		if step.StepRef != "options_generate" {
			continue
		}
		for _, out := range step.Outputs {
			switch out.ArtifactType {
			case "chorus-review.operator-stage-response.v1":
				wires++
				var wire struct {
					OperatorResponseSchema string             `json:"operator_response_schema"`
					InteractionRef         string             `json:"interaction_ref"`
					Preparation            string             `json:"preparation"`
					SourceAttemptRefs      []store.ContentRef `json:"source_attempt_refs"`
					ExactResponseRef       store.ContentRef   `json:"exact_response_ref"`
					StructuredValueRef     *store.ContentRef  `json:"structured_value_ref"`
					StageSummary           struct {
						State     string `json:"state"`
						ItemCount int    `json:"item_count"`
					} `json:"stage_summary"`
				}
				if json.Unmarshal(journey051Blob(t, reader, out.Content), &wire) != nil {
					t.Fatal("recovery051 operator stage response is unreadable")
				}
				if out.Content != *operatorRow.OperatorResponseRef || wire.OperatorResponseSchema != "chorus-review.operator-stage-response.v1" || wire.Preparation != "manual" || wire.InteractionRef != recoveryIDs[1] ||
					!reflect.DeepEqual(wire.SourceAttemptRefs, failures[1].Attempts) || !bytes.Equal(journey051Blob(t, reader, wire.ExactResponseRef), supply.Exact) ||
					wire.StructuredValueRef == nil || *wire.StructuredValueRef != *operatorRow.SelectedValueRef ||
					wire.StageSummary.State != "selected" || wire.StageSummary.ItemCount != len(supply.Solutions) {
					t.Fatalf("recovery051 admitted supply lost operator attribution: %+v", wire)
				}
			case "chorus-review.options-generation-result.v2":
				results++
				var result struct {
					UnitRef             string            `json:"unit_ref"`
					AssignmentRef       store.ContentRef  `json:"assignment_ref"`
					RequestRef          store.ContentRef  `json:"request_ref"`
					AttemptRef          store.ContentRef  `json:"attempt_ref"`
					SelectedValueRef    store.ContentRef  `json:"selected_value_ref"`
					Authorship          string            `json:"authorship"`
					OperatorResponseRef *store.ContentRef `json:"operator_response_ref"`
				}
				if json.Unmarshal(journey051Blob(t, reader, out.Content), &result) != nil ||
					result.UnitRef != submitted.Problem.ProblemRef || result.AssignmentRef != operatorRow.AssignmentArtifactRef ||
					result.RequestRef != requestRefs[1] || result.AttemptRef != failures[1].Attempts[0] || result.SelectedValueRef != *operatorRow.SelectedValueRef ||
					result.Authorship != "operator" || result.OperatorResponseRef == nil || *result.OperatorResponseRef != *operatorRow.OperatorResponseRef {
					t.Fatalf("recovery051 generation result lost the operator supply: %+v", result)
				}
			}
		}
		for _, input := range step.Inputs {
			if input.ArtifactType != "chorus-review.assignment-decision.v1" {
				continue
			}
			var decision struct {
				Source string `json:"source"`
				Action string `json:"action"`
			}
			if json.Unmarshal(journey051Blob(t, reader, input.Content), &decision) != nil {
				t.Fatal("recovery051 assignment decision is unreadable")
			}
			if decision.Action == "operator_supply_response" {
				decisions++
				if decision.Source != "operator_cue" {
					t.Fatalf("recovery051 supply decision lacks operator custody: %+v", decision)
				}
			}
		}
	}
	if wires != 1 || decisions != 1 || results != 1 {
		t.Fatalf("recovery051 supply evidence counts=%d/%d/%d, want 1/1/1", wires, decisions, results)
	}
	// The published frame roots the whole submitted input; the Brief carries
	// it beside the exact supplied solution with operator provenance.
	var frameRef, inputRef, briefRef store.ContentRef
	for i := range state.Steps {
		step := &state.Steps[i]
		for _, out := range step.Outputs {
			switch {
			case step.StepRef == "options_input" && out.ArtifactType == "chorus-review.options-frame.v2":
				frameRef = out.Content
			case step.StepRef == "options_input" && out.ArtifactType == "chorus-review.problem-options-input.v1":
				inputRef = out.Content
			case step.StepRef == "option_choice" && out.ArtifactType == deliberate.ImplementationBriefV4:
				briefRef = out.Content
			}
		}
	}
	if frameRef.BlobRef == "" || inputRef.BlobRef == "" || briefRef.BlobRef == "" {
		t.Fatalf("recovery051 frame/input/brief publications missing: frame=%v input=%v brief=%v", frameRef, inputRef, briefRef)
	}
	var frame struct {
		Units []struct {
			UnitRef    string           `json:"unit_ref"`
			ContentRef store.ContentRef `json:"content_ref"`
		} `json:"units"`
	}
	if json.Unmarshal(journey051Blob(t, reader, frameRef), &frame) != nil || len(frame.Units) != 1 || frame.Units[0].UnitRef != submitted.Problem.ProblemRef || frame.Units[0].ContentRef != inputRef {
		t.Fatal("recovery051 frame does not root the submitted input")
	}
	var brief deliberate.ImplementationBriefV4Wire
	if json.Unmarshal(journey051Blob(t, reader, briefRef), &brief) != nil || brief.Schema != deliberate.ImplementationBriefV4 || len(brief.Units) != 1 {
		t.Fatalf("recovery051 brief is not the published full-input Brief: %v", briefRef)
	}
	unit := brief.Units[0]
	if unit.UnitRef != submitted.Problem.ProblemRef || !reflect.DeepEqual(unit.WorkFrame, submitted) {
		t.Fatal("recovery051 brief work_frame differs from the submitted input")
	}
	if !reflect.DeepEqual(unit.Solution, supply.Solutions[0]) {
		t.Fatalf("recovery051 brief solution differs from the supplied candidate: %+v", unit.Solution)
	}
	if unit.Origin.Kind != "generated" || unit.Origin.Authorship == nil || *unit.Origin.Authorship != "operator" ||
		unit.Origin.OperatorResponseRef == nil || *unit.Origin.OperatorResponseRef != *operatorRow.OperatorResponseRef {
		t.Fatalf("recovery051 brief lost operator provenance: %+v", unit.Origin)
	}
	// Review, ballots, Questions and Counsel each launch once, followed by
	// two failed generation attempts. The admitted supply dispatches nothing.
	recovery051AssertCommonRequests(t, state, 1, 1)
	if count := recovery051LaunchCount(t, launches); count != 6 {
		t.Fatalf("recovery051 fakeclient processes=%d, want 6", count)
	}
}

// recovery051Catalog routes Review, common Framing and general Options to
// the external offline fakeclient with their native capability refs.
func recovery051Catalog(executable string) string {
	return fmt.Sprintf(`catalog_version: 4
clients:
  - client_ref: controlled
    wiring_kind: mcp_stdio
    client_executable_path: %s
    client_declared_controls: {}
    submission_wiring:
      stdin_source: executor_request
      argv: ["{client_executable}", "{mcp_config}"]
      mcp_config:
        mcpServers:
          chorus:
            command: "{server_binary}"
            args: ["mcp-submit", "{evidence_dir}", "{nonce}", "{schema_sha256}", "{lifetime_ms}"]
    limits: {timeout_ms: 20000, term_grace_ms: 200, max_stdout_bytes: 1048576, max_stderr_bytes: 1048576}
    client_options: {}
aliases:
  - alias: generalist-primary
    realization: {client_ref: controlled, model: fixture-v2, model_options: {temperature: 0, max_output_tokens: 4096}, supported_projection_refs: [review-response-v1-shared-v2, raw-finding-ballot-response-v2-shared, semantic-framing-questions-v1-shared, problem-counsel-v2-shared, framed-option-candidates-general-v2-shared], dispatch_options: {same_prefix_follower_offset_ms: 5}}
`, executable)
}

// recovery051Supply is an independent valid current general response: two
// complete solutions with the nullable problem_ref/guidance_ref free
// emphasis and only presented source aliases.
func recovery051Supply(t *testing.T) recovery051OperatorSupply {
	t.Helper()
	type candidate struct {
		Title                     string             `json:"title"`
		Approach                  string             `json:"approach"`
		ImplementationCommitments []string           `json:"implementation_commitments"`
		VerificationExpectations  []string           `json:"verification_expectations"`
		Tradeoffs                 []string           `json:"tradeoffs"`
		ResidualRisks             []string           `json:"residual_risks"`
		SourceRefs                []string           `json:"source_refs"`
		Emphasis                  map[string]*string `json:"emphasis"`
	}
	values := []candidate{
		{
			Title:                     "Operator-supplied fixed-evidence harness",
			Approach:                  "Implement a harness that freezes expected concern, plan quote and source association independently before execution, then checks one captured review against those fixed expectations while preserving the original sources.",
			ImplementationCommitments: []string{"Implement the harness with fixed independent expectations before the review and compare actual concern, plan quote and source association."},
			VerificationExpectations:  []string{"The observed captured review matches the independently fixed expected concern, plan quote and source association."},
			Tradeoffs:                 []string{"The fixed expectation is maintained separately from the run it checks."},
			ResidualRisks:             []string{"A mistaken independently fixed expectation can still produce a false pass."},
			SourceRefs:                []string{"selected-problem"},
			Emphasis:                  map[string]*string{"problem_ref": nil, "guidance_ref": nil},
		},
		{
			Title:                     "Operator-supplied repeat-run comparison",
			Approach:                  "Fix expected concern, plan quote and source association independently before execution, run the captured review twice on unchanged inputs, and check each against the fixed baseline and each other while preserving originals.",
			ImplementationCommitments: []string{"Implement a repeat harness with independent expectations fixed before either execution and retain both observations for comparison."},
			VerificationExpectations:  []string{"Both observations match the fixed concern, plan quote and source association and agree with each other."},
			Tradeoffs:                 []string{"The check costs a second observation of unchanged input."},
			ResidualRisks:             []string{"Both runs can share a systematic error if the independently fixed expectation is mistaken."},
			SourceRefs:                []string{"selected-problem"},
			Emphasis:                  map[string]*string{"problem_ref": nil, "guidance_ref": nil},
		},
	}
	encoded, err := json.Marshal(map[string]any{"candidates": values})
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(encoded)
	solutions := make([]deliberate.OptionSolutionV3, 0, len(values))
	for _, value := range values {
		solutions = append(solutions, deliberate.OptionSolutionV3{Title: value.Title, Approach: value.Approach, ImplementationCommitments: value.ImplementationCommitments, VerificationExpectations: value.VerificationExpectations, Tradeoffs: value.Tradeoffs, ResidualRisks: value.ResidualRisks, SourceRefs: value.SourceRefs})
	}
	return recovery051OperatorSupply{Exact: encoded, SHA256: hex.EncodeToString(digest[:]), Solutions: solutions}
}

// recovery051InvalidSupply builds an independent invalid operator stimulus.
// Complete solution fields carry retired factor/direction emphasis so fresh
// supply admission must refuse it while preserving the pending interaction.
func recovery051InvalidSupply(t *testing.T) []byte {
	t.Helper()
	invalid := map[string]any{"candidates": []any{map[string]any{
		"title":                      "generalist selected solution 1",
		"approach":                   "Implement the complete selected build unit, preserving its factors, effects and constraints.",
		"implementation_commitments": []any{"Apply selected unit work with captured source custody."},
		"verification_expectations":  []any{"Verify the selected concern and preserved boundary."},
		"tradeoffs":                  []any{"Scope remains limited to selected unit."},
		"residual_risks":             []any{},
		"source_refs":                []any{"selected-problem"},
		"emphasis":                   map[string]any{"factor_ref": nil, "direction_ref": nil},
	}}}
	encoded, err := json.Marshal(invalid)
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

func recovery051LaunchCount(t *testing.T, path string) int {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return 0
		}
		t.Fatal(err)
	}
	return strings.Count(string(data), "call")
}
