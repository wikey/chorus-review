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
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
)

// Test051NativeOptionsGridRecovery drives the physical default Contrasto
// profile through the real offline fakeclient MCP channel. Two actual selected
// finding partitions become two Problems; all original generation and
// evaluation slots fail against the current schemas, and only operator-owned
// mixed recovery answers close them. The Linux journey stops at the pending
// implementation_report. Darwin also submits an explicit unresolved report
// to observe the final non-launch edge under scoped uncertainty.
func Test051NativeOptionsGridRecovery(t *testing.T) {
	root := t.TempDir()
	helper := filepath.Join(t.TempDir(), "fakeclient")
	if output, err := (exec.Command("go", "build", "-o", helper, "../inference/testdata/fakeclient")).CombinedOutput(); err != nil {
		t.Fatalf("build offline fakeclient: %v\n%s", err, output)
	}
	launches := filepath.Join(root, "fakeclient-launches")
	t.Setenv("CHORUS_FIXTURE_COUNT_FILE", launches)
	t.Setenv("CHORUS_FIXTURE_BALLOT_CONSENSUS", "1")
	invalidTasks := make([]string, 0, 256)
	for number := 1; number <= 128; number++ {
		invalidTasks = append(invalidTasks, fmt.Sprintf("options-generate-%06d", number), fmt.Sprintf("options-evaluate-%06d", number))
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
	aliases := []string{
		"systems-architect-primary", "product-manager-primary", "documentation-writer-primary",
		"qa-contracts-primary", "runtime-reliability-primary", "radical-pragmatist-primary", "options-remap",
	}
	configPath := installUserConfig(t, root, grid051Catalog(helper, aliases))
	traversals := 0
	command := func(argv ...string) map[string]any {
		t.Helper()
		traversals++
		if traversals > 36 {
			t.Fatalf("grid051 CLI traversal budget exceeded at %d", traversals)
		}
		var out, errors bytes.Buffer
		cmd := exec.CommandContext(context.Background(), binary, argv...)
		cmd.Stdout = &out
		cmd.Stderr = &errors
		if err := cmd.Run(); err != nil {
			var failed struct {
				Run string `json:"run"`
			}
			if json.Unmarshal(out.Bytes(), &failed) == nil && failed.Run != "" {
				if reader, _, e := store.OpenReader(failed.Run); e == nil {
					if admitted, e := run.ReadReducedRunLogV2(reader, failed.Run); e == nil && admitted.FirstUnreadable == nil {
						start := max(0, len(admitted.Entries)-8)
						for _, entry := range admitted.Entries[start:] {
							step := ""
							if entry.StepRef != nil {
								step = *entry.StepRef
							}
							t.Logf("grid051 last effects: %s %s", entry.Kind, step)
						}
					}
				}
			}
			t.Fatalf("physical binary %s %v: %v stdout=%s stderr=%s", binary, argv, err, out.String(), errors.String())
		}
		var result map[string]any
		if err := json.Unmarshal(out.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	initial := command("sing", "--profile", "contrasto", "--focus", "design-review", "--review-bundle", bundle)
	path, _ := initial["run"].(string)
	if initial["status"] != "awaiting_input" || path == "" {
		t.Fatalf("grid051 initial=%v", initial)
	}
	answer := func(name string, response any) map[string]any {
		t.Helper()
		state := readState(t, path)
		if state.PendingInteraction == nil {
			t.Fatalf("%s missing interaction", name)
		}
		file := filepath.Join(root, name+".yaml")
		grid051WriteCue(t, file, state.PendingInteraction.InteractionRef, response)
		return command("cue", path, "--answer", file)
	}
	// The satisfied Review completes factually and parks the journey at its
	// Framing input; no approval answer exists on the completion basis.
	review := readState(t, path)
	if review.ReviewControl.CompletedReviewRef == nil || review.ReviewControl.ApprovedReviewRecordRef != nil {
		t.Fatalf("grid051 review lacks its factual completion: %+v", review.ReviewControl)
	}
	for _, original := range []string{inputDir, filepath.Dir(configPath), bundle} {
		if err := os.RemoveAll(original); err != nil {
			t.Fatal(err)
		}
	}

	supply := recovery051Supply(t)
	var findings []string
	var inputs []deliberate.ProblemOptionsInputV1
	var selectedCandidates = map[string]grid051ChoiceOffer{}
	genFirst, genSecond, evalFirst, evalSecond := []grid051Failure{}, []grid051Failure{}, []grid051Failure{}, []grid051Failure{}
	evalExact := map[store.ContentRef][]byte{}
	for i := 0; i < 30; i++ {
		state := readState(t, path)
		if state.PendingInteraction == nil && state.Run.Status != "terminal" {
			command("sing", "--run", path)
			state = readState(t, path)
		}
		if state.Run.Status == "terminal" {
			t.Fatalf("grid051 reached terminal before its report cue: %+v", state.Run)
		}
		if state.PendingInteraction == nil {
			continue
		}
		reader, _, err := store.OpenReader(path)
		if err != nil {
			t.Fatal(err)
		}
		raw := journey051Blob(t, reader, state.PendingInteraction.Brief)
		var brief map[string]json.RawMessage
		if json.Unmarshal(raw, &brief) != nil {
			t.Fatalf("grid051 brief is unreadable: %s", raw)
		}
		family := grid051Family(t, brief, raw)
		switch family {
		case "framing_input":
			var facts map[string]json.RawMessage
			if json.Unmarshal(brief["facts"], &facts) != nil {
				t.Fatalf("grid051 framing_input lacks facts: %s", raw)
			}
			answer(fmt.Sprintf("grid051-%02d", i), map[string]any{
				"response_schema": "chorus-review.framing-input-response.v2", "action": "use_presented",
				"presented_input_ref": facts["presented_input_ref"],
			})
		case "framing_questions":
			answer(fmt.Sprintf("grid051-%02d", i), recovery051QuestionAnswer(t, raw))
		case "framing_portfolio":
			findings = journey051SelectedFindings(t, reader, state)
			if len(findings) < 2 {
				t.Fatalf("grid051 lacks two actual selected findings: %v", findings)
			}
			portfolio := grid051Portfolio(findings)
			answer(fmt.Sprintf("grid051-%02d", i), map[string]any{
				"response_schema": "chorus-review.problem-portfolio-response.v1", "action": "authorize_complete_portfolio",
				"facts_ref": brief["origin_root"], "portfolio": portfolio, "preparation": "manual",
			})
		case "options_input":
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
				t.Fatalf("grid051 lacks an actual presented contribution: %s", raw)
			}
			original := presented.Contributions[0]
			pair := deliberate.CounselItemRef{ContributionRef: original.ContributionRef, ItemRef: original.Candidate.Problems[0].ProblemRef}
			inputs = grid051Inputs(grid051Portfolio(findings), pair)
			answer(fmt.Sprintf("grid051-%02d", i), map[string]any{
				"response_schema": "chorus-review.problem-options-input-response.v2", "action": "authorize_complete_options_input",
				"framing_output_ref": brief["framing_output_ref"], "portfolio": grid051Portfolio(findings),
				"inputs": inputs, "preparation": "manual",
			})
		case "native_onward_overlap":
			var facts struct {
				Schema      string `json:"facts_schema"`
				Interaction string `json:"interaction_ref"`
				Revision    int    `json:"revision"`
				ScopeDigest string `json:"scope_digest"`
				Scope       struct {
					Step string `json:"step"`
				} `json:"scope"`
			}
			if runtime.GOOS != "darwin" || json.Unmarshal(brief["facts"], &facts) != nil || facts.Schema != "chorus-review.onward-overlap-facts.v2" || facts.Interaction != state.PendingInteraction.InteractionRef || facts.Revision != state.Run.Revision || facts.Scope.Step != "options_evaluate" || len(genSecond) != 1 || recovery051LaunchCount(t, launches) != 18 {
				t.Fatalf("grid051 unexpected onward scope before evaluation: %+v", facts)
			}
			answer(fmt.Sprintf("grid051-eval-onward-%02d", i), map[string]any{
				"response_schema": "chorus-review.onward-overlap-response.v1", "action": "proceed", "revision": facts.Revision, "scope_digest": facts.ScopeDigest,
			})
		case "assignment_recovery":
			log, err := run.ReadReducedRunLogV2(reader, path)
			if err != nil || log.FirstUnreadable != nil {
				t.Fatalf("grid051 recovery is unreadable: %v %+v", err, log.FirstUnreadable)
			}
			schema := reviewFixtureRecoverySchema(t, log.State.Interactions[state.PendingInteraction.InteractionRef])
			failures := grid051Failures(t, reader, state, raw)
			switch step := grid051Step(t, reader, failures[0].Assignment); step {
			case "options_generate":
				if len(genFirst) == 0 {
					if len(failures) != 4 || recovery051LaunchCount(t, launches) != 17 {
						t.Fatalf("grid051 first generation recovery rows/launches=%d/%d", len(failures), recovery051LaunchCount(t, launches))
					}
					genFirst = failures
					actions := grid051GenerationActions(t, root, reader, failures, inputs, supply)
					grid051RefuseInvalidMixed(t, binary, path, root, launches, &traversals, state.PendingInteraction.InteractionRef, schema, actions, len(actions)-1)
					answer(fmt.Sprintf("grid051-gen-mixed-%02d", i), grid051RecoveryResponse(schema, actions))
				} else if len(genSecond) == 0 {
					if len(failures) != 1 || recovery051LaunchCount(t, launches) != 18 {
						t.Fatalf("grid051 remap recovery rows/launches=%d/%d", len(failures), recovery051LaunchCount(t, launches))
					}
					genSecond = failures
					action := grid051GenerationAction(t, root, reader, failures[0], inputs, supply, "grid051-gen-manual")
					answer(fmt.Sprintf("grid051-gen-manual-%02d", i), grid051RecoveryResponse(schema, []any{action}))
				} else {
					t.Fatalf("grid051 unexpected generation recovery: %s", raw)
				}
			case "options_evaluate":
				if len(evalFirst) == 0 {
					if len(failures) != 4 || recovery051LaunchCount(t, launches) != 22 {
						t.Fatalf("grid051 first evaluation recovery rows/launches=%d/%d", len(failures), recovery051LaunchCount(t, launches))
					}
					evalFirst = failures
					actions := grid051EvaluationActions(t, root, reader, failures, inputs, seed, evalExact)
					answer(fmt.Sprintf("grid051-eval-mixed-%02d", i), grid051RecoveryResponse(schema, actions))
				} else if len(evalSecond) == 0 {
					if len(failures) != 1 || recovery051LaunchCount(t, launches) != 23 {
						t.Fatalf("grid051 retry recovery rows/launches=%d/%d", len(failures), recovery051LaunchCount(t, launches))
					}
					evalSecond = failures
					action := grid051EvaluationAction(t, root, reader, failures[0], inputs, seed, evalExact, "grid051-eval-manual")
					answer(fmt.Sprintf("grid051-eval-manual-%02d", i), grid051RecoveryResponse(schema, []any{action}))
				} else {
					t.Fatalf("grid051 unexpected evaluation recovery: %s", raw)
				}
			default:
				t.Fatalf("grid051 unexpected recovery step=%q brief=%s", step, raw)
			}
		case "option_choice":
			if runtime.GOOS == "darwin" {
				command("sing", "--run", path)
				if current := readState(t, path); !reflect.DeepEqual(current.PendingInteraction, state.PendingInteraction) || recovery051LaunchCount(t, launches) != 23 {
					t.Fatal("reopening the native choice changed its pending authority or launched work")
				}
			}
			var choice struct {
				OptionsFrameRef json.RawMessage `json:"options_frame_ref"`
				Units           []struct {
					UnitRef string               `json:"unit_ref"`
					Offers  []grid051ChoiceOffer `json:"offers"`
				} `json:"units"`
			}
			if json.Unmarshal(raw, &choice) != nil || len(choice.Units) != 2 {
				t.Fatalf("grid051 choice does not present two Problems: %s", raw)
			}
			selections := []any{}
			for _, unit := range choice.Units {
				if len(unit.Offers) == 0 {
					t.Fatalf("grid051 choice lacks offers: %s", raw)
				}
				selectedCandidates[unit.UnitRef] = unit.Offers[0]
				selections = append(selections, map[string]any{"unit_ref": unit.UnitRef, "candidate_ref": unit.Offers[0].CandidateRef})
			}
			answer(fmt.Sprintf("grid051-choice-%02d", i), map[string]any{
				"response_schema": "chorus-review.option-choice-response.v3", "action": "select",
				"options_frame_ref": choice.OptionsFrameRef, "selections": selections,
			})
		case "implementation_report":
			if runtime.GOOS == "darwin" {
				command("sing", "--run", path)
				if current := readState(t, path); !reflect.DeepEqual(current.PendingInteraction, state.PendingInteraction) || recovery051LaunchCount(t, launches) != 23 {
					t.Fatal("reopening the native report cue changed its pending authority or launched work")
				}
			}
			var pending struct {
				ImplementationBriefRef json.RawMessage `json:"implementation_brief_ref"`
			}
			if json.Unmarshal(raw, &pending) != nil || len(pending.ImplementationBriefRef) == 0 {
				t.Fatalf("grid051 report cue lacks its brief: %s", raw)
			}
			grid051Verify(t, path, inputs, findings, aliases, selectedCandidates, genFirst, genSecond, evalFirst, evalSecond, evalExact, supply, seed, launches)
			if runtime.GOOS == "darwin" {
				result := answer("grid051-unresolved-report", journey051UnresolvedReportAnswer(t, raw))
				closed := readState(t, path)
				if result["status"] != "terminal" || closed.Terminal == nil || closed.PendingInteraction != nil || recovery051LaunchCount(t, launches) != 23 {
					t.Fatal("explicit native report did not reach the terminal boundary without another launch")
				}
			}
			return
		default:
			t.Fatalf("grid051 unexpected interaction family=%q brief=%s", family, raw)
		}
	}
	t.Fatal("grid051 journey exceeded the bounded CLI traversal budget")
}

type grid051Failure struct {
	Assignment  store.ContentRef
	Attempts    []store.ContentRef
	Target      string
	Interaction string
	Reason      string
	Actions     []string
	Compatible  []string
}

type grid051ExpectedSupply struct {
	Exact       []byte
	Attempts    []store.ContentRef
	Interaction string
	Items       int
	Target      string
}

type grid051ChoiceOffer struct {
	CandidateRef         string                               `json:"candidate_ref"`
	Solution             deliberate.OptionSolutionV3          `json:"solution"`
	GenerationResultRef  store.ContentRef                     `json:"generation_result_ref"`
	SelectedValueRef     store.ContentRef                     `json:"selected_value_ref"`
	AssignmentRef        store.ContentRef                     `json:"assignment_ref"`
	Authorship           string                               `json:"authorship"`
	OperatorResponseRef  *store.ContentRef                    `json:"operator_response_ref,omitempty"`
	EvaluationResultRefs []store.ContentRef                   `json:"evaluation_result_refs"`
	Evaluations          []deliberate.BriefOptionEvaluationV3 `json:"evaluations"`
}

func grid051Family(t *testing.T, brief map[string]json.RawMessage, raw []byte) string {
	t.Helper()
	var family string
	if json.Unmarshal(brief["family"], &family) == nil {
		return family
	}
	var label struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(brief["label"], &label) != nil || (label.Type != "assignment_recovery" && label.Type != "native_onward_overlap") {
		t.Fatalf("grid051 brief lacks family: %s", raw)
	}
	return label.Type
}

func grid051WriteCue(t *testing.T, path, interaction string, response any) {
	t.Helper()
	encoded, err := json.Marshal(response)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, []byte(fmt.Sprintf("cue_schema: chorus-review.cue-response.v2\ninteraction_ref: %s\nresponse: %s\n", interaction, encoded)), 0o600); err != nil {
		t.Fatal(err)
	}
}

func grid051RecoveryResponse(schema string, actions []any) map[string]any {
	return map[string]any{
		"response_schema": schema, "action": "resolve_assignments",
		"assignment_actions": actions,
	}
}

// Questions inherits the architect's target. That test-owned alias supports
// its dedicated Questions projection as well as the shared stage projections.
func grid051Catalog(executable string, aliases []string) string {
	projections := []string{
		catalog.SuccessorReviewProjectionRef, catalog.RawFindingBallotProjectionRef,
		catalog.ProblemCounselProjectionRef, catalog.FramedOptionCandidatesGeneralProjectionRefV2,
		catalog.FramedOptionEvaluationsProjectionRefV2,
	}
	var out strings.Builder
	fmt.Fprintf(&out, `catalog_version: 4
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
`, executable)
	for _, alias := range aliases {
		refs := projections
		if alias == "systems-architect-primary" {
			refs = append(append([]string{}, projections...), catalog.SemanticQuestionsProjectionRef)
		}
		model := "fixture-v2"
		if alias == "options-remap" {
			model = "fixture-v2-remap"
		}
		fmt.Fprintf(&out, "  - alias: %s\n    realization: {client_ref: controlled, model: %s, model_options: {temperature: 0, max_output_tokens: 4096}, supported_projection_refs: [%s], dispatch_options: {same_prefix_follower_offset_ms: 5}}\n", alias, model, strings.Join(refs, ", "))
	}
	return out.String()
}

func grid051Portfolio(findings []string) deliberate.ProblemPortfolioV1 {
	mid := (len(findings) + 1) / 2
	problems := grid051Problems(findings[:mid], findings[mid:])
	return deliberate.ProblemPortfolioV1{
		Strategy:              "Cover the selected findings in two separately owned partitions while retaining the deterministic evidence goal.",
		ProblemCountRationale: "Two separately owned finding partitions retain every selected finding once; they share the same fixed-baseline harness meaning and make no distinct usefulness claim.",
		Problems:              problems,
	}
}

func grid051Problems(groups ...[]string) []deliberate.ProblemV1 {
	problems := make([]deliberate.ProblemV1, 0, len(groups))
	for index, group := range groups {
		problem := journey051AuthoredProblem(nil)
		problem.ProblemRef = fmt.Sprintf("grid-evidence-partition-%02d", index+1)
		problem.FindingRefs = append([]string{}, group...)
		problems = append(problems, problem)
	}
	return problems
}

func grid051Inputs(portfolio deliberate.ProblemPortfolioV1, pair deliberate.CounselItemRef) []deliberate.ProblemOptionsInputV1 {
	inputs := make([]deliberate.ProblemOptionsInputV1, 0, len(portfolio.Problems))
	for _, problem := range portfolio.Problems {
		input := deliberate.ProblemOptionsInputV1{
			Problem: problem, Guidance: journey051Guidance(problem.ProblemRef), Exclusions: journey051Exclusions(problem.ProblemRef),
		}
		input.Guidance[1].CounselRefs = []deliberate.CounselItemRef{pair}
		input.Exclusions[0].CounselRefs = []deliberate.CounselItemRef{pair}
		inputs = append(inputs, input)
	}
	return inputs
}

func grid051Step(t *testing.T, reader *store.Store, assignment store.ContentRef) string {
	t.Helper()
	var value struct {
		StepRef string `json:"step_ref"`
	}
	if json.Unmarshal(journey051Blob(t, reader, assignment), &value) != nil || value.StepRef == "" {
		t.Fatalf("grid051 assignment is unreadable: %+v", assignment)
	}
	return value.StepRef
}

func grid051Failures(t *testing.T, reader *store.Store, state run.State, raw []byte) []grid051Failure {
	t.Helper()
	var brief struct {
		Facts struct {
			Unresolved []struct {
				AssignmentRef        store.ContentRef   `json:"assignment_ref"`
				Reason               string             `json:"reason"`
				SourceAttemptRefs    []store.ContentRef `json:"source_attempt_refs"`
				CurrentTargetRef     string             `json:"current_target_ref"`
				CompatibleTargetRefs []string           `json:"compatible_target_refs"`
				AvailableActions     []string           `json:"available_actions"`
			} `json:"unresolved_assignment_facts"`
			Stop bool `json:"stop_available"`
		} `json:"facts"`
	}
	if json.Unmarshal(raw, &brief) != nil || !brief.Facts.Stop || len(brief.Facts.Unresolved) == 0 {
		t.Fatalf("grid051 recovery facts are unreadable: %s", raw)
	}
	failures := make([]grid051Failure, 0, len(brief.Facts.Unresolved))
	for _, row := range brief.Facts.Unresolved {
		legacyRemap := slices.Contains(row.CompatibleTargetRefs, "options-remap") && slices.Contains(row.AvailableActions, "dispatch_target")
		if runtime.GOOS == "darwin" {
			legacyRemap = slices.Equal(row.CompatibleTargetRefs, []string{row.CurrentTargetRef}) && !slices.Contains(row.AvailableActions, "dispatch_target")
		}
		if row.Reason != "missing" || len(row.SourceAttemptRefs) == 0 || row.CurrentTargetRef == "" ||
			!slices.Contains(row.CompatibleTargetRefs, row.CurrentTargetRef) || !legacyRemap ||
			!slices.Contains(row.AvailableActions, "retry_same_target") || !slices.Contains(row.AvailableActions, "operator_supply_response") {
			t.Fatalf("grid051 failure is not fully advertised: %+v", row)
		}
		for _, attemptRef := range row.SourceAttemptRefs {
			grid051VerifyAttempt(t, reader, attemptRef)
		}
		failures = append(failures, grid051Failure{
			Assignment: row.AssignmentRef, Attempts: row.SourceAttemptRefs, Target: row.CurrentTargetRef,
			Interaction: state.PendingInteraction.InteractionRef, Reason: row.Reason, Actions: row.AvailableActions,
			Compatible: row.CompatibleTargetRefs,
		})
	}
	return failures
}

func grid051VerifyAttempt(t *testing.T, reader *store.Store, ref store.ContentRef) {
	t.Helper()
	var attempt struct {
		ParseStatus           string            `json:"parse_status"`
		ProviderContentRef    *store.ContentRef `json:"provider_content_ref"`
		ProcessObservationRef *store.ContentRef `json:"process_observation_ref"`
	}
	if json.Unmarshal(journey051Blob(t, reader, ref), &attempt) != nil || attempt.ParseStatus != "absent" || attempt.ProviderContentRef != nil || attempt.ProcessObservationRef == nil {
		t.Fatalf("grid051 failed attempt lacks actual process evidence: %+v", attempt)
	}
	var process struct {
		Evidence struct {
			Outcome    string `json:"outcome"`
			Server     bool   `json:"server_started"`
			Submission struct {
				RecordState     string `json:"record_state"`
				AdmissionResult string `json:"admission_result"`
			} `json:"submission"`
		} `json:"evidence"`
	}
	if json.Unmarshal(journey051Blob(t, reader, *attempt.ProcessObservationRef), &process) != nil ||
		process.Evidence.Outcome != "schema_invalid_submission" || !process.Evidence.Server ||
		process.Evidence.Submission.RecordState != "valid" || process.Evidence.Submission.AdmissionResult != "schema_invalid" {
		t.Fatalf("grid051 process is not a real schema-invalid MCP submission: %+v", process)
	}
}

func grid051Envelope(t *testing.T, reader *store.Store, failure grid051Failure) request.ExecutorRequestV8 {
	t.Helper()
	var attempt struct {
		RequestRef store.ContentRef `json:"request_ref"`
	}
	if json.Unmarshal(journey051Blob(t, reader, failure.Attempts[0]), &attempt) != nil || attempt.RequestRef.BlobRef == "" {
		t.Fatalf("grid051 failed attempt lacks its request: %+v", failure)
	}
	envelope, err := request.DecodeCapturedExecutorRequestV8(journey051Blob(t, reader, attempt.RequestRef))
	if err != nil {
		t.Fatal(err)
	}
	return envelope
}

func grid051Task(t *testing.T, envelope request.ExecutorRequestV8, inputs []deliberate.ProblemOptionsInputV1) (string, deliberate.ProblemOptionsInputV1) {
	t.Helper()
	for _, part := range envelope.RequestSuffixParts {
		if !strings.HasPrefix(part.PartRef, "options-task:") {
			continue
		}
		var task struct {
			UnitRef string                           `json:"unit_ref"`
			Content deliberate.ProblemOptionsInputV1 `json:"content"`
		}
		if json.Unmarshal(part.Content, &task) != nil || task.UnitRef == "" {
			t.Fatalf("grid051 captured task is unreadable: %s", part.Content)
		}
		for _, input := range inputs {
			if input.Problem.ProblemRef == task.UnitRef && reflect.DeepEqual(task.Content, input) {
				return task.UnitRef, input
			}
		}
		t.Fatalf("grid051 captured task does not equal its full submitted input: %s", part.Content)
	}
	t.Fatal("grid051 request lacks its captured Options task")
	return "", deliberate.ProblemOptionsInputV1{}
}

func grid051GenerationAction(t *testing.T, root string, reader *store.Store, failure grid051Failure, inputs []deliberate.ProblemOptionsInputV1, supply recovery051OperatorSupply, name string) map[string]any {
	t.Helper()
	envelope := grid051Envelope(t, reader, failure)
	for _, part := range envelope.RequestSuffixParts {
		if !strings.HasPrefix(part.PartRef, "options-task:") {
			continue
		}
		var task request.OptionsGenerationInputV8
		if json.Unmarshal(part.Content, &task) != nil || len(task.SourceLocations) == 0 {
			t.Fatalf("grid051 generation task lacks actual source locations: %s", part.Content)
		}
		grid051Task(t, envelope, inputs)
		aliases := make([]string, 0, len(task.SourceLocations))
		for _, location := range task.SourceLocations {
			aliases = append(aliases, location.Alias)
		}
		for _, solution := range supply.Solutions {
			for _, source := range solution.SourceRefs {
				if !slices.Contains(aliases, source) {
					t.Fatalf("grid051 supplied source ref %q is not a captured source alias %v", source, aliases)
				}
			}
		}
		break
	}
	file := filepath.Join(root, name+".json")
	if err := os.WriteFile(file, supply.Exact, 0o600); err != nil {
		t.Fatal(err)
	}
	return map[string]any{
		"assignment_ref": failure.Assignment, "action": "operator_supply_response", "response_path": file,
		"response_sha256": supply.SHA256, "preparation": "manual",
	}
}

func grid051GenerationActions(t *testing.T, root string, reader *store.Store, failures []grid051Failure, inputs []deliberate.ProblemOptionsInputV1, supply recovery051OperatorSupply) []any {
	t.Helper()
	actions := make([]any, 0, len(failures))
	for index, failure := range failures {
		if index == 0 {
			if runtime.GOOS == "darwin" {
				actions = append(actions, map[string]any{"assignment_ref": failure.Assignment, "action": "retry_same_target"})
			} else {
				actions = append(actions, map[string]any{"assignment_ref": failure.Assignment, "action": "dispatch_target", "target_ref": "options-remap"})
			}
			continue
		}
		actions = append(actions, grid051GenerationAction(t, root, reader, failure, inputs, supply, fmt.Sprintf("grid051-gen-supply-%02d", index)))
	}
	return actions
}

func grid051EvaluationAction(t *testing.T, root string, reader *store.Store, failure grid051Failure, inputs []deliberate.ProblemOptionsInputV1, seed map[string][]byte, exact map[store.ContentRef][]byte, name string) map[string]any {
	t.Helper()
	envelope := grid051Envelope(t, reader, failure)
	unitRef, _ := grid051Task(t, envelope, inputs)
	grid051AssertPeers(t, envelope, unitRef)
	var task request.OptionsEvaluationInputV8
	for _, part := range envelope.RequestSuffixParts {
		if strings.HasPrefix(part.PartRef, "options-task:") {
			if json.Unmarshal(part.Content, &task) != nil || task.UnitRef != unitRef || len(task.PeerCandidates) != 2 {
				t.Fatalf("grid051 evaluation task lacks its actual two peers: %s", part.Content)
			}
			break
		}
	}
	peers := make([]deliberate.OptionSolutionV3, 0, len(task.PeerCandidates))
	for _, peer := range task.PeerCandidates {
		if peer.UnitRef != unitRef {
			t.Fatalf("grid051 peer belongs to another Problem: %+v", peer)
		}
		var solution deliberate.OptionSolutionV3
		if json.Unmarshal(peer.Content, &solution) != nil {
			t.Fatalf("grid051 peer content is unreadable: %s", peer.Content)
		}
		peers = append(peers, solution)
	}
	if peers[0].Title == peers[1].Title {
		t.Fatalf("grid051 peer methods are not two actual methods: %+v", peers)
	}
	rows := []map[string]any{}
	classifications := grid051Classifications()
	for _, peer := range task.PeerCandidates {
		rows = append(rows, map[string]any{
			"candidate_ref": peer.CandidateRef, "classifications": classifications,
			"rationale": "Baseline fixed before execution. Both proposals implement a harness with concern, plan quote and source association expected independently before execution, preserving the original spec's and constitution's deterministic-evidence requirements within the plan's bounded correction. One checks a single observed review; the other compares each repeated review to that fixed baseline as well as to its peer run, so the two methods are materially distinct. These checks can close the Problem's evidence gap and obey its instructions, selected restriction and qualifications. Repeat, oracle and isolated-copy suggestions remain explorations rather than requirements to implement every method. The scoped exclusion preserves original sources, and both proposals name the residual risk of a mistaken independent expectation after the harness works.",
		})
	}
	encoded, err := json.Marshal(map[string]any{"evaluations": rows})
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, name+".json")
	if err = os.WriteFile(file, encoded, 0o600); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(encoded)
	exact[failure.Assignment] = encoded
	return map[string]any{
		"assignment_ref": failure.Assignment, "action": "operator_supply_response", "response_path": file,
		"response_sha256": hex.EncodeToString(digest[:]), "preparation": "manual",
	}
}

func grid051EvaluationActions(t *testing.T, root string, reader *store.Store, failures []grid051Failure, inputs []deliberate.ProblemOptionsInputV1, seed map[string][]byte, exact map[store.ContentRef][]byte) []any {
	t.Helper()
	actions := make([]any, 0, len(failures))
	for index, failure := range failures {
		if index == 0 {
			actions = append(actions, map[string]any{"assignment_ref": failure.Assignment, "action": "retry_same_target"})
			continue
		}
		actions = append(actions, grid051EvaluationAction(t, root, reader, failure, inputs, seed, exact, fmt.Sprintf("grid051-eval-supply-%02d", index)))
	}
	return actions
}

func grid051Classifications() map[string]string {
	return map[string]string{
		"not_supported_by_selected_unit_content": "no", "addresses_selected_unit_concern_and_work": "yes",
		"plan_specific_implementation_path": "yes", "respects_operator_alignment": "yes",
		"verification_can_prove_closure": "yes", "residual_risk_is_post_resolution": "yes",
		"materially_distinct_from_peer_options": "yes",
	}
}

func grid051RefuseInvalidMixed(t *testing.T, binary, path, root, launches string, traversals *int, interaction, schema string, actions []any, invalidIndex int) {
	t.Helper()
	invalid := recovery051InvalidSupply(t)
	digest := sha256.Sum256(invalid)
	file := filepath.Join(root, "grid051-invalid-generation.json")
	if err := os.WriteFile(file, invalid, 0o600); err != nil {
		t.Fatal(err)
	}
	refused := make([]any, len(actions))
	copy(refused, actions)
	action, ok := actions[invalidIndex].(map[string]any)
	if !ok || action["action"] != "operator_supply_response" {
		t.Fatalf("grid051 invalid action is not a supply: %+v", actions[invalidIndex])
	}
	bad := map[string]any{
		"assignment_ref": action["assignment_ref"], "action": "operator_supply_response", "response_path": file,
		"response_sha256": hex.EncodeToString(digest[:]), "preparation": "manual",
	}
	refused[invalidIndex] = bad
	answerFile := filepath.Join(root, "grid051-invalid-generation.yaml")
	grid051WriteCue(t, answerFile, interaction, grid051RecoveryResponse(schema, refused))
	beforeLog, err := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
	if err != nil {
		t.Fatal(err)
	}
	beforeState := readState(t, path)
	beforeLaunches := recovery051LaunchCount(t, launches)
	output, err := func() ([]byte, error) {
		*traversals++
		if *traversals > 36 {
			t.Fatalf("grid051 CLI traversal budget exceeded at %d", *traversals)
		}
		return exec.CommandContext(context.Background(), binary, "cue", path, "--answer", answerFile).CombinedOutput()
	}()
	if err == nil || !bytes.Contains(output, []byte("Options operator supply failed captured response or selected semantic admission")) {
		t.Fatalf("grid051 invalid mixed supply was not refused: err=%v output=%s", err, output)
	}
	afterLog, err := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
	if err != nil {
		t.Fatal(err)
	}
	afterState := readState(t, path)
	if !bytes.Equal(beforeLog, afterLog) || !reflect.DeepEqual(beforeState.PendingInteraction, afterState.PendingInteraction) ||
		beforeState.Run.Revision != afterState.Run.Revision ||
		recovery051LaunchCount(t, launches) != beforeLaunches {
		t.Fatal("grid051 refused mixed supply changed the run")
	}
}

type grid051Captured struct {
	envelope request.ExecutorRequestV8
	ref      store.ContentRef
	unit     string
}

func grid051Verify(t *testing.T, path string, inputs []deliberate.ProblemOptionsInputV1, findings, aliases []string, selected map[string]grid051ChoiceOffer, genFirst, genSecond, evalFirst, evalSecond []grid051Failure, evalExact map[store.ContentRef][]byte, supply recovery051OperatorSupply, seed map[string][]byte, launches string) {
	t.Helper()
	state := readState(t, path)
	if state.Run.Status == "terminal" || state.PendingInteraction == nil {
		t.Fatalf("grid051 expected pending implementation_report: %+v", state.Run)
	}
	if len(inputs) != 2 || hasNativeStep(state, "framing_unit_factor") {
		t.Fatalf("grid051 input grid or retired step is wrong: units=%d", len(inputs))
	}
	grid051AssertPartition(t, inputs, findings)
	reader, _, err := store.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	grid051AssertReviewPins(t, reader, state, aliases)
	captured, totalRequests := grid051CaptureRequests(t, reader, state, inputs, seed)
	if totalRequests != 23 || len(captured["options_generate"]) != 5 || len(captured["options_evaluate"]) != 5 {
		t.Fatalf("grid051 request grid=%d generation=%d evaluation=%d", totalRequests, len(captured["options_generate"]), len(captured["options_evaluate"]))
	}
	remapped := 0
	for _, value := range captured["options_generate"] {
		if value.envelope.Target.TargetRef == "options-remap" {
			remapped++
		}
	}
	wantRemaps, nextTarget := 1, "options-remap"
	if runtime.GOOS == "darwin" {
		wantRemaps, nextTarget = 0, ""
	}
	if remapped != wantRemaps {
		t.Fatalf("grid051 remapped generation lineages=%d, want %d", remapped, wantRemaps)
	}
	for _, value := range captured["options_evaluate"] {
		if value.envelope.Target.TargetRef == "options-remap" {
			t.Fatal("grid051 evaluation remapped a lineage")
		}
	}
	grid051AssertMemberSlots(t, reader, captured, genFirst)
	grid051AssertMemberSlots(t, reader, captured, evalFirst)
	grid051AssertFresh(t, captured["options_generate"][genFirst[0].Assignment].envelope, captured["options_generate"][genSecond[0].Assignment].envelope, nextTarget)
	grid051AssertFresh(t, captured["options_evaluate"][evalFirst[0].Assignment].envelope, captured["options_evaluate"][evalSecond[0].Assignment].envelope, "")

	rows, rowsByID := map[store.ContentRef]run.AssignmentState{}, map[string]run.AssignmentState{}
	for _, row := range state.AssignmentExecution.Assignments {
		rows[row.AssignmentArtifactRef], rowsByID[row.AssignmentRef] = row, row
	}
	for _, family := range []struct {
		first, second []grid051Failure
		step          string
	}{{genFirst, genSecond, "options_generate"}, {evalFirst, evalSecond, "options_evaluate"}} {
		for index, failure := range family.first {
			original := rows[failure.Assignment]
			if original.Status != "superseded" || original.SupersededBy == nil || !reflect.DeepEqual(original.AttemptRefs, failure.Attempts) {
				t.Fatalf("grid051 %s original chain=%+v", family.step, original)
			}
			successor := rowsByID[*original.SupersededBy]
			if index == 0 {
				if successor.AssignmentArtifactRef != family.second[0].Assignment || !reflect.DeepEqual(successor.AttemptRefs, family.second[0].Attempts) {
					t.Fatalf("grid051 %s dispatched successor=%+v", family.step, successor)
				}
				if successor.Status != "superseded" || successor.SupersededBy == nil {
					t.Fatalf("grid051 %s failed successor lacks manual chain: %+v", family.step, successor)
				}
				manual := rowsByID[*successor.SupersededBy]
				if manual.Status != "selected" || manual.OperatorResponseRef == nil || manual.SelectedValueRef == nil {
					t.Fatalf("grid051 %s manual successor=%+v", family.step, manual)
				}
			} else if successor.Status != "selected" || successor.OperatorResponseRef == nil || successor.SelectedValueRef == nil || successor.DecisionRef == nil {
				t.Fatalf("grid051 %s supplied successor=%+v", family.step, successor)
			}
		}
	}

	expected := map[store.ContentRef]grid051ExpectedSupply{}
	for _, failure := range append(append([]grid051Failure{}, genFirst[1:]...), genSecond[0]) {
		expected[failure.Assignment] = grid051ExpectedSupply{Exact: supply.Exact, Attempts: failure.Attempts, Interaction: failure.Interaction, Items: 2, Target: failure.Target}
	}
	for _, failure := range append(append([]grid051Failure{}, evalFirst[1:]...), evalSecond[0]) {
		expected[failure.Assignment] = grid051ExpectedSupply{Exact: evalExact[failure.Assignment], Attempts: failure.Attempts, Interaction: failure.Interaction, Items: 2, Target: failure.Target}
	}
	operatorRows := grid051AssertOperatorEvidence(t, reader, state, rows, expected, captured, supply)
	generationRefs, evaluationRefs := grid051AssertResults(t, reader, state, rows, operatorRows, expected, captured)
	grid051AssertBrief(t, reader, state, inputs, selected, operatorRows, supply, generationRefs, evaluationRefs)
	recovery051AssertCommonRequests(t, state, 6, 3)
	if count := recovery051LaunchCount(t, launches); count != 23 {
		t.Fatalf("grid051 fakeclient launches=%d, want 23", count)
	}
}

func grid051AssertPartition(t *testing.T, inputs []deliberate.ProblemOptionsInputV1, findings []string) {
	t.Helper()
	if len(inputs) != 2 || len(inputs[0].Problem.FindingRefs) == 0 || len(inputs[1].Problem.FindingRefs) == 0 {
		t.Fatalf("grid051 Problem partitions are empty: %+v", inputs)
	}
	for _, left := range inputs[0].Problem.FindingRefs {
		if slices.Contains(inputs[1].Problem.FindingRefs, left) {
			t.Fatalf("grid051 finding partitions overlap at %q", left)
		}
	}
	observed := append(append([]string{}, inputs[0].Problem.FindingRefs...), inputs[1].Problem.FindingRefs...)
	if len(observed) != len(findings) {
		t.Fatalf("grid051 partition count=%d findings=%d", len(observed), len(findings))
	}
	for _, finding := range findings {
		if !slices.Contains(observed, finding) {
			t.Fatalf("grid051 partition invented or omitted finding %q", finding)
		}
	}
}

func grid051AssertReviewPins(t *testing.T, reader *store.Store, state run.State, aliases []string) {
	t.Helper()
	targets := map[string]int{}
	for _, row := range state.AssignmentExecution.Assignments {
		var assignment struct {
			StageRef string `json:"stage_ref"`
		}
		if json.Unmarshal(journey051Blob(t, reader, row.AssignmentArtifactRef), &assignment) != nil || assignment.StageRef != "review" {
			continue
		}
		if row.SelectedTargetRef == "" || row.SelectedTargetRef == "options-remap" {
			continue
		}
		if slices.Contains(aliases[:6], row.SelectedTargetRef) {
			targets[row.SelectedTargetRef]++
		}
	}
	if len(targets) != 6 {
		t.Fatalf("grid051 initial profile pins=%v", targets)
	}
	for _, alias := range aliases[:6] {
		if targets[alias] != 1 {
			t.Fatalf("grid051 initial pin %q count=%d", alias, targets[alias])
		}
	}
}

func grid051CaptureRequests(t *testing.T, reader *store.Store, state run.State, inputs []deliberate.ProblemOptionsInputV1, seed map[string][]byte) (map[string]map[store.ContentRef]grid051Captured, int) {
	t.Helper()
	captured := map[string]map[store.ContentRef]grid051Captured{"options_generate": {}, "options_evaluate": {}}
	total := 0
	for i := range state.Steps {
		step := &state.Steps[i]
		for _, input := range step.Inputs {
			if input.ArtifactType != request.ExecutorRequestSchemaV8 {
				continue
			}
			total++
			if step.StepRef != "options_generate" && step.StepRef != "options_evaluate" {
				continue
			}
			envelope, err := request.DecodeCapturedExecutorRequestV8(journey051Blob(t, reader, input.Content))
			if err != nil {
				t.Fatal(err)
			}
			unit, _ := grid051Task(t, envelope, inputs)
			if !grid051HasSeed(envelope, seed) {
				t.Fatalf("grid051 %s request lacks original seed bytes", step.StepRef)
			}
			projection := ""
			if step.StepRef == "options_generate" {
				projection = catalog.FramedOptionCandidatesGeneralProjectionRefV2
			} else {
				projection = catalog.FramedOptionEvaluationsProjectionRefV2
			}
			if envelope.ResponseContract.GenerationProjection == nil || envelope.ResponseContract.GenerationProjection.ProjectionRef != projection {
				t.Fatalf("grid051 %s request lost its current native projection: %+v", step.StepRef, envelope.ResponseContract.GenerationProjection)
			}
			if step.StepRef == "options_evaluate" {
				grid051AssertPeers(t, envelope, unit)
			}
			captured[step.StepRef][envelope.AssignmentRef] = grid051Captured{envelope: envelope, ref: input.Content, unit: unit}
		}
	}
	return captured, total
}

func grid051HasSeed(envelope request.ExecutorRequestV8, seed map[string][]byte) bool {
	for _, data := range seed {
		found := false
		for _, source := range envelope.Sources {
			if bytes.Equal(source.Content, data) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func grid051AssertPeers(t *testing.T, envelope request.ExecutorRequestV8, unit string) {
	t.Helper()
	for _, part := range envelope.RequestSuffixParts {
		if !strings.HasPrefix(part.PartRef, "options-task:") {
			continue
		}
		var task request.OptionsEvaluationInputV8
		if json.Unmarshal(part.Content, &task) != nil || task.UnitRef != unit || len(task.PeerCandidates) != 2 {
			t.Fatalf("grid051 peer grid is wrong: %s", part.Content)
		}
		unitNumber := 0
		switch unit {
		case "grid-evidence-partition-01":
			unitNumber = 1
		case "grid-evidence-partition-02":
			unitNumber = 2
		default:
			t.Fatalf("grid051 unknown Problem %q", unit)
		}
		peerMember := 0
		switch envelope.RoleID {
		case "systems_architect":
			peerMember = 2
		case "radical_pragmatist":
			peerMember = 1
		default:
			t.Fatalf("grid051 unknown evaluator %q", envelope.RoleID)
		}
		want := recovery051Supply(t).Solutions
		for i, peer := range task.PeerCandidates {
			var content deliberate.OptionSolutionV3
			if peer.UnitRef != unit || peer.CandidateRef != fmt.Sprintf("unit-%d-member-%d-candidate-%d", unitNumber, peerMember, i+1) || json.Unmarshal(peer.Content, &content) != nil || !reflect.DeepEqual(content, want[i]) {
				t.Fatalf("grid051 peer is not the other member's exact same-Problem supplied candidate: %+v", peer)
			}
		}
		return
	}
	t.Fatal("grid051 evaluation request lacks its task")
}

func grid051AssertMemberSlots(t *testing.T, reader *store.Store, captured map[string]map[store.ContentRef]grid051Captured, failures []grid051Failure) {
	t.Helper()
	roles := map[string]map[string]int{}
	for _, failure := range failures {
		var assignment struct {
			RoleID string `json:"role_id"`
		}
		if json.Unmarshal(journey051Blob(t, reader, failure.Assignment), &assignment) != nil || assignment.RoleID == "" {
			t.Fatalf("grid051 assignment lacks role: %+v", failure)
		}
		step := "options_generate"
		if _, ok := captured["options_evaluate"][failure.Assignment]; ok {
			step = "options_evaluate"
		}
		unit := captured[step][failure.Assignment].unit
		if roles[unit] == nil {
			roles[unit] = map[string]int{}
		}
		roles[unit][assignment.RoleID]++
	}
	if len(roles) != 2 {
		t.Fatalf("grid051 member grid lacks two Problems: %+v", roles)
	}
	for unit, members := range roles {
		if len(members) != 2 || members["systems_architect"] != 1 || members["radical_pragmatist"] != 1 {
			t.Fatalf("grid051 unit %s member slots=%v", unit, members)
		}
	}
}

func grid051AssertFresh(t *testing.T, original, successor request.ExecutorRequestV8, target string) {
	t.Helper()
	if successor.FreshInvocation == nil || successor.FreshInvocation.CacheRead || successor.FreshInvocation.FreshnessRef == "" {
		t.Fatal("grid051 successor lost its fresh invocation")
	}
	if !reflect.DeepEqual(original.Sources, successor.Sources) || !reflect.DeepEqual(original.SourceAliases, successor.SourceAliases) ||
		!reflect.DeepEqual(original.ReusablePrefixParts, successor.ReusablePrefixParts) || !reflect.DeepEqual(original.ResponseContract, successor.ResponseContract) ||
		!bytes.Equal(original.RenderedReusablePrefix, successor.RenderedReusablePrefix) || !bytes.Equal(original.RenderedRequest, successor.RenderedRequest) ||
		!reflect.DeepEqual(original.ConstructionInputRefs, successor.ConstructionInputRefs) || !reflect.DeepEqual(original.FixtureExecutionBinding, successor.FixtureExecutionBinding) {
		t.Fatal("grid051 successor remade captured input/assets/sources/contract")
	}
	if len(original.RequestSuffixParts) != len(successor.RequestSuffixParts) {
		t.Fatal("grid051 successor changed task suffix count")
	}
	for i, part := range original.RequestSuffixParts {
		other := successor.RequestSuffixParts[i]
		if part.Kind != other.Kind || part.SemanticIdentity != other.SemanticIdentity || !bytes.Equal(part.Content, other.Content) ||
			!strings.HasPrefix(part.PartRef, "options-task:") && part.PartRef != other.PartRef {
			t.Fatal("grid051 successor changed captured task meaning or unrelated navigation")
		}
	}
	if target != "" {
		if successor.Target.TargetRef != target || original.Target.TargetRef == target || successor.ResolvedTargetRef == original.ResolvedTargetRef {
			t.Fatalf("grid051 remap target=%q original=%q", successor.Target.TargetRef, original.Target.TargetRef)
		}
		return
	}
	if !reflect.DeepEqual(original.Target, successor.Target) || original.ResolvedTargetRef != successor.ResolvedTargetRef {
		t.Fatal("grid051 same-target retry changed its target")
	}
}

func grid051AssertOperatorEvidence(t *testing.T, reader *store.Store, state run.State, rows map[store.ContentRef]run.AssignmentState, expected map[store.ContentRef]grid051ExpectedSupply, captured map[string]map[store.ContentRef]grid051Captured, supply recovery051OperatorSupply) map[string]map[store.ContentRef]run.AssignmentState {
	t.Helper()
	published := map[store.ContentRef]bool{}
	for i := range state.Steps {
		for _, input := range state.Steps[i].Inputs {
			published[input.Content] = true
		}
		for _, output := range state.Steps[i].Outputs {
			published[output.Content] = true
		}
	}
	operators := map[string]map[store.ContentRef]run.AssignmentState{"options_generate": {}, "options_evaluate": {}}
	counts := map[string]int{}
	selectedRoles := map[string]map[string]map[string]int{"options_generate": {}, "options_evaluate": {}}
	for _, row := range rows {
		if row.OperatorResponseRef == nil || row.SelectedValueRef == nil || row.DecisionRef == nil || row.SelectedTargetRef == "" {
			continue
		}
		var assignment run.AssignmentV1
		var decision run.AssignmentDecisionV1
		if json.Unmarshal(journey051Blob(t, reader, row.AssignmentArtifactRef), &assignment) != nil || assignment.StepRef == "" || assignment.PredecessorAssignmentRef == nil || json.Unmarshal(journey051Blob(t, reader, *row.DecisionRef), &decision) != nil || decision.PredecessorAssignmentRef == nil {
			t.Fatalf("grid051 operator assignment/decision lacks predecessor: %+v", row)
		}
		predecessor := *decision.PredecessorAssignmentRef
		if *assignment.PredecessorAssignmentRef != rows[predecessor].AssignmentRef {
			t.Fatal("grid051 assignment ID and decision content address identify different predecessors")
		}
		want, ok := expected[predecessor]
		if !ok || assignment.RoleID == "" || row.SelectedTargetRef != want.Target {
			t.Fatalf("grid051 operator row lacks expected predecessor: %+v", assignment)
		}
		if !published[row.AssignmentArtifactRef] || !published[*row.OperatorResponseRef] {
			t.Fatalf("grid051 operator row is unpublished: %+v", row)
		}
		var wire struct {
			OperatorResponseSchema       string             `json:"operator_response_schema"`
			AssignmentRef                store.ContentRef   `json:"assignment_ref"`
			InteractionRef               string             `json:"interaction_ref"`
			Preparation                  string             `json:"preparation"`
			AnswerRef                    store.ContentRef   `json:"answer_ref"`
			SourceAttemptRefs            []store.ContentRef `json:"source_attempt_refs"`
			ExactResponseRef             store.ContentRef   `json:"exact_response_ref"`
			CanonicalResponseContractRef store.ContentRef   `json:"canonical_response_contract_ref"`
			StructuredValueRef           *store.ContentRef  `json:"structured_value_ref"`
			ParseFactRef                 store.ContentRef   `json:"parse_fact_ref"`
			AdmissionFactRef             *store.ContentRef  `json:"admission_fact_ref"`
			StageSummary                 struct {
				State     string `json:"state"`
				ItemCount int    `json:"item_count"`
			} `json:"stage_summary"`
		}
		if json.Unmarshal(journey051Blob(t, reader, *row.OperatorResponseRef), &wire) != nil || wire.StageSummary.State != "selected" || wire.StageSummary.ItemCount != want.Items ||
			wire.OperatorResponseSchema != "chorus-review.operator-stage-response.v1" || wire.AssignmentRef != row.AssignmentArtifactRef || wire.InteractionRef != want.Interaction || wire.Preparation != "manual" ||
			!reflect.DeepEqual(wire.SourceAttemptRefs, want.Attempts) || wire.ExactResponseRef.BlobRef == "" || !bytes.Equal(journey051Blob(t, reader, wire.ExactResponseRef), want.Exact) ||
			wire.StructuredValueRef == nil || *wire.StructuredValueRef != *row.SelectedValueRef || wire.ParseFactRef.BlobRef == "" || wire.AdmissionFactRef == nil ||
			wire.AnswerRef.BlobRef == "" || wire.CanonicalResponseContractRef.BlobRef == "" {
			t.Fatalf("grid051 operator stage response lost evidence: %+v", wire)
		}
		if decision.Source != "operator_cue" || decision.Action != "operator_supply_response" {
			t.Fatalf("grid051 operator decision is not a manual cue supply: %+v", decision)
		}
		unit := captured[assignment.StepRef][predecessor].unit
		if assignment.StepRef == "options_generate" {
			var value struct {
				Candidates []deliberate.OptionSolutionV3 `json:"candidates"`
			}
			if json.Unmarshal(journey051Blob(t, reader, *row.SelectedValueRef), &value) != nil || !reflect.DeepEqual(value.Candidates, supply.Solutions) {
				t.Fatalf("grid051 selected generation candidates are not the supplied candidates: %+v", value)
			}
		} else {
			var value struct {
				Evaluations []struct {
					CandidateRef    string            `json:"candidate_ref"`
					Classifications map[string]string `json:"classifications"`
					Rationale       string            `json:"rationale"`
				} `json:"evaluations"`
			}
			if json.Unmarshal(journey051Blob(t, reader, *row.SelectedValueRef), &value) != nil || len(value.Evaluations) != 2 {
				t.Fatalf("grid051 selected evaluation is not two admitted rows: %+v", value)
			}
			refs := map[string]bool{}
			for _, evaluation := range value.Evaluations {
				refs[evaluation.CandidateRef] = true
				if !reflect.DeepEqual(evaluation.Classifications, grid051Classifications()) || !strings.HasPrefix(evaluation.Rationale, "Baseline fixed before execution.") {
					t.Fatalf("grid051 selected evaluation row changed: %+v", evaluation)
				}
			}
			for _, peer := range grid051PeerRefs(t, captured["options_evaluate"][predecessor].envelope, unit) {
				if !refs[peer] {
					t.Fatalf("grid051 selected evaluation omitted peer %q", peer)
				}
			}
		}
		if operators[assignment.StepRef][row.AssignmentArtifactRef].AssignmentArtifactRef.BlobRef != "" {
			t.Fatalf("grid051 %s has two selected rows for %v", assignment.StepRef, row.AssignmentArtifactRef)
		}
		operators[assignment.StepRef][row.AssignmentArtifactRef] = row
		if selectedRoles[assignment.StepRef][unit] == nil {
			selectedRoles[assignment.StepRef][unit] = map[string]int{}
		}
		selectedRoles[assignment.StepRef][unit][assignment.RoleID]++
		counts[assignment.StepRef]++
	}
	if counts["options_generate"] != 4 || counts["options_evaluate"] != 4 {
		t.Fatalf("grid051 selected operator rows generation=%d evaluation=%d", counts["options_generate"], counts["options_evaluate"])
	}
	for step, units := range selectedRoles {
		if len(units) != 2 {
			t.Fatalf("grid051 %s selected rows lack two Problems: %+v", step, units)
		}
		for unit, members := range units {
			if len(members) != 2 || members["systems_architect"] != 1 || members["radical_pragmatist"] != 1 {
				t.Fatalf("grid051 %s unit %s selected member slots=%v", step, unit, members)
			}
		}
	}
	return operators
}

func grid051PeerRefs(t *testing.T, envelope request.ExecutorRequestV8, unit string) []string {
	t.Helper()
	for _, part := range envelope.RequestSuffixParts {
		if !strings.HasPrefix(part.PartRef, "options-task:") {
			continue
		}
		var task request.OptionsEvaluationInputV8
		if json.Unmarshal(part.Content, &task) != nil || task.UnitRef != unit || len(task.PeerCandidates) != 2 {
			t.Fatalf("grid051 peer task is wrong: %s", part.Content)
		}
		refs := make([]string, 0, len(task.PeerCandidates))
		for _, peer := range task.PeerCandidates {
			refs = append(refs, peer.CandidateRef)
		}
		slices.Sort(refs)
		return refs
	}
	t.Fatal("grid051 evaluation request lacks its task")
	return nil
}

func grid051AssertResults(t *testing.T, reader *store.Store, state run.State, rows map[store.ContentRef]run.AssignmentState, operators map[string]map[store.ContentRef]run.AssignmentState, expected map[store.ContentRef]grid051ExpectedSupply, captured map[string]map[store.ContentRef]grid051Captured) (map[store.ContentRef]store.ContentRef, map[string][]store.ContentRef) {
	t.Helper()
	type resultWire struct {
		Schema              string            `json:"schema"`
		UnitRef             string            `json:"unit_ref"`
		MemberRef           string            `json:"member_ref"`
		FrameContentRef     store.ContentRef  `json:"frame_content_ref"`
		PeerCandidateRefs   []string          `json:"peer_candidate_refs"`
		AssignmentRef       store.ContentRef  `json:"assignment_ref"`
		RequestRef          store.ContentRef  `json:"request_ref"`
		AttemptRef          store.ContentRef  `json:"attempt_ref"`
		AdmissionRef        store.ContentRef  `json:"admission_ref"`
		SelectedValueRef    store.ContentRef  `json:"selected_value_ref"`
		Authorship          string            `json:"authorship"`
		OperatorResponseRef *store.ContentRef `json:"operator_response_ref,omitempty"`
	}
	results := map[string]map[store.ContentRef]resultWire{"options_generate": {}, "options_evaluate": {}}
	resultContent := map[string]map[store.ContentRef]store.ContentRef{"options_generate": {}, "options_evaluate": {}}
	counts := map[string]int{}
	for i := range state.Steps {
		step := &state.Steps[i]
		for _, output := range step.Outputs {
			if step.StepRef != "options_generate" && step.StepRef != "options_evaluate" {
				continue
			}
			switch output.ArtifactType {
			case "chorus-review.options-generation-result.v2", "chorus-review.options-evaluation-result.v2":
				var result resultWire
				if json.Unmarshal(journey051Blob(t, reader, output.Content), &result) != nil || result.AssignmentRef.BlobRef == "" {
					t.Fatalf("grid051 result is unreadable: %s", journey051Blob(t, reader, output.Content))
				}
				results[step.StepRef][result.AssignmentRef] = result
				resultContent[step.StepRef][result.AssignmentRef] = output.Content
				counts[step.StepRef]++
			}
		}
	}
	if counts["options_generate"] != 4 || counts["options_evaluate"] != 4 {
		t.Fatalf("grid051 result counts generation=%d evaluation=%d", counts["options_generate"], counts["options_evaluate"])
	}
	generationRefs, evaluationRefs := map[store.ContentRef]store.ContentRef{}, map[string][]store.ContentRef{}
	for _, step := range []string{"options_generate", "options_evaluate"} {
		for _, row := range operators[step] {
			result, ok := results[step][row.AssignmentArtifactRef]
			if !ok || result.UnitRef == "" || result.AssignmentRef != row.AssignmentArtifactRef || result.RequestRef.BlobRef == "" || result.AttemptRef.BlobRef == "" ||
				result.AdmissionRef.BlobRef == "" || result.FrameContentRef.BlobRef == "" || result.Authorship != "operator" || result.SelectedValueRef != *row.SelectedValueRef ||
				result.OperatorResponseRef == nil || *result.OperatorResponseRef != *row.OperatorResponseRef {
				t.Fatalf("grid051 %s result is not operator-owned: row=%+v result=%+v", step, row, result)
			}
			var assignment run.AssignmentV1
			var decision run.AssignmentDecisionV1
			if json.Unmarshal(journey051Blob(t, reader, row.AssignmentArtifactRef), &assignment) != nil || assignment.PredecessorAssignmentRef == nil || assignment.RoleID != result.MemberRef || row.DecisionRef == nil || json.Unmarshal(journey051Blob(t, reader, *row.DecisionRef), &decision) != nil || decision.PredecessorAssignmentRef == nil {
				t.Fatalf("grid051 result member is wrong: assignment=%+v result=%+v", assignment, result)
			}
			predecessor := *decision.PredecessorAssignmentRef
			if *assignment.PredecessorAssignmentRef != rows[predecessor].AssignmentRef || result.UnitRef != captured[step][predecessor].unit {
				t.Fatal("grid051 result crossed its recorded Problem or predecessor")
			}
			want := expected[predecessor]
			if result.RequestRef != captured[step][predecessor].ref || result.AttemptRef != want.Attempts[0] {
				t.Fatalf("grid051 %s result lost request/attempt attribution: %+v", step, result)
			}
			unit := result.UnitRef
			if step == "options_generate" {
				generationRefs[row.AssignmentArtifactRef] = resultContent[step][row.AssignmentArtifactRef]
			} else {
				actualPeers := slices.Clone(result.PeerCandidateRefs)
				slices.Sort(actualPeers)
				if !reflect.DeepEqual(actualPeers, grid051PeerRefs(t, captured[step][predecessor].envelope, unit)) {
					t.Fatalf("grid051 evaluation result peers=%v", result.PeerCandidateRefs)
				}
			}
		}
	}
	for i := range state.Steps {
		if state.Steps[i].StepRef != "options_evaluate" {
			continue
		}
		for _, output := range state.Steps[i].Outputs {
			if output.ArtifactType != "chorus-review.options-evaluation-result.v2" {
				continue
			}
			var result struct {
				UnitRef string `json:"unit_ref"`
			}
			if json.Unmarshal(journey051Blob(t, reader, output.Content), &result) == nil {
				evaluationRefs[result.UnitRef] = append(evaluationRefs[result.UnitRef], output.Content)
			}
		}
	}
	for unit, refs := range evaluationRefs {
		slices.SortFunc(refs, func(left, right store.ContentRef) int { return strings.Compare(left.BlobRef, right.BlobRef) })
		evaluationRefs[unit] = refs
	}
	return generationRefs, evaluationRefs
}

func grid051AssertBrief(t *testing.T, reader *store.Store, state run.State, inputs []deliberate.ProblemOptionsInputV1, selected map[string]grid051ChoiceOffer, operators map[string]map[store.ContentRef]run.AssignmentState, supply recovery051OperatorSupply, generationRefs map[store.ContentRef]store.ContentRef, evaluationRefs map[string][]store.ContentRef) {
	t.Helper()
	var frameRef, briefRef store.ContentRef
	inputRefs := map[store.ContentRef]bool{}
	for i := range state.Steps {
		step := &state.Steps[i]
		for _, output := range step.Outputs {
			if step.StepRef == "options_input" {
				switch output.ArtifactType {
				case "chorus-review.options-frame.v2":
					frameRef = output.Content
				case "chorus-review.problem-options-input.v1":
					inputRefs[output.Content] = true
				}
			}
			if step.StepRef == "option_choice" && output.ArtifactType == "chorus-review.implementation-brief.v4" {
				if briefRef.BlobRef != "" {
					t.Fatal("grid051 published two implementation briefs")
				}
				briefRef = output.Content
			}
		}
		if step.StepRef == "implementation_report" && (step.Status != "awaiting_input" || len(step.Outputs) != 0 || len(step.Inputs) != 1 || step.Inputs[0] != (run.ArtifactRef{ArtifactType: "chorus-review.implementation-brief.v4", Content: briefRef})) {
			t.Fatalf("grid051 report step is not pending on its real brief: %+v", step)
		}
	}
	if frameRef.BlobRef == "" || briefRef.BlobRef == "" || len(inputRefs) != 2 {
		t.Fatalf("grid051 frame/brief/input publication is wrong: frame=%v brief=%v inputs=%d", frameRef, briefRef, len(inputRefs))
	}
	var frame struct {
		Units []struct {
			UnitRef    string           `json:"unit_ref"`
			ContentRef store.ContentRef `json:"content_ref"`
		} `json:"units"`
	}
	if json.Unmarshal(journey051Blob(t, reader, frameRef), &frame) != nil || len(frame.Units) != 2 {
		t.Fatalf("grid051 options frame lacks two Problems: %s", journey051Blob(t, reader, frameRef))
	}
	briefJSON := journey051Blob(t, reader, briefRef)
	var brief deliberate.ImplementationBriefV4Wire
	if json.Unmarshal(briefJSON, &brief) != nil || brief.Schema != "chorus-review.implementation-brief.v4" || brief.OptionsFrameRef != frameRef || len(brief.Units) != 2 {
		t.Fatalf("grid051 implementation brief is wrong: %s", briefJSON)
	}
	for _, frameUnit := range frame.Units {
		if !inputRefs[frameUnit.ContentRef] {
			t.Fatalf("grid051 frame unit %q lacks its published input", frameUnit.UnitRef)
		}
		var expected deliberate.ProblemOptionsInputV1
		found := false
		for _, input := range inputs {
			if input.Problem.ProblemRef == frameUnit.UnitRef {
				expected, found = input, true
			}
		}
		var actualInput deliberate.ProblemOptionsInputV1
		if !found || json.Unmarshal(journey051Blob(t, reader, frameUnit.ContentRef), &actualInput) != nil || !reflect.DeepEqual(actualInput, expected) {
			t.Fatalf("grid051 frame input changed for %q", frameUnit.UnitRef)
		}
		var unit *deliberate.BriefOptionUnitV4
		for i := range brief.Units {
			if brief.Units[i].UnitRef == frameUnit.UnitRef {
				unit = &brief.Units[i]
			}
		}
		offer, ok := selected[frameUnit.UnitRef]
		row, selectedRow := operators["options_generate"][offer.AssignmentRef]
		if unit == nil || !ok || !selectedRow || (unit.FrameContentRef == nil || *unit.FrameContentRef != frameUnit.ContentRef) || !reflect.DeepEqual(unit.WorkFrame, expected) ||
			!reflect.DeepEqual(unit.Solution, supply.Solutions[0]) || !reflect.DeepEqual(unit.Solution, offer.Solution) {
			t.Fatalf("grid051 brief unit does not preserve its submitted input/solution: unit=%+v offer=%+v", unit, offer)
		}
		origin := unit.Origin
		if origin.Kind != "generated" || origin.CandidateRef == nil || *origin.CandidateRef != offer.CandidateRef || origin.GenerationResultRef == nil || *origin.GenerationResultRef != offer.GenerationResultRef ||
			generationRefs[offer.AssignmentRef] != offer.GenerationResultRef || origin.SelectedValueRef == nil || *origin.SelectedValueRef != offer.SelectedValueRef || origin.AssignmentRef == nil || *origin.AssignmentRef != offer.AssignmentRef ||
			*origin.AssignmentRef != row.AssignmentArtifactRef || origin.Authorship == nil || *origin.Authorship != "operator" || *origin.Authorship != offer.Authorship || offer.OperatorResponseRef == nil || origin.OperatorResponseRef == nil ||
			*origin.OperatorResponseRef != *offer.OperatorResponseRef || row.OperatorResponseRef == nil || *origin.OperatorResponseRef != *row.OperatorResponseRef || row.SelectedValueRef == nil || *origin.SelectedValueRef != *row.SelectedValueRef ||
			origin.ChoiceAnswerRef != nil ||
			len(origin.EvaluationResultRefs) == 0 || len(origin.Evaluations) == 0 || !reflect.DeepEqual(origin.Evaluations, offer.Evaluations) {
			t.Fatalf("grid051 brief origin lost operator recovery evidence: origin=%+v offer=%+v row=%+v", origin, offer, row)
		}
		originRefs, offerRefs := slices.Clone(origin.EvaluationResultRefs), slices.Clone(offer.EvaluationResultRefs)
		slices.SortFunc(originRefs, func(left, right store.ContentRef) int { return strings.Compare(left.BlobRef, right.BlobRef) })
		slices.SortFunc(offerRefs, func(left, right store.ContentRef) int { return strings.Compare(left.BlobRef, right.BlobRef) })
		if !reflect.DeepEqual(originRefs, offerRefs) {
			t.Fatalf("grid051 brief origin evaluation roots changed: %v %v", originRefs, offerRefs)
		}
		for _, ref := range originRefs {
			if !slices.Contains(evaluationRefs[frameUnit.UnitRef], ref) {
				t.Fatalf("grid051 brief origin cites a foreign evaluation result %v", ref)
			}
		}
		for _, evaluation := range origin.Evaluations {
			if evaluation.Authorship != "operator" || !reflect.DeepEqual(evaluation.Classifications, grid051Classifications()) || !strings.HasPrefix(evaluation.Rationale, "Baseline fixed before execution.") ||
				evaluation.SelectedValueRef.BlobRef == "" || evaluation.EvaluationResultRef.BlobRef == "" || evaluation.EvaluatorMemberRef == "" {
				t.Fatalf("grid051 brief evaluation lost its admitted judgment: %+v", evaluation)
			}
		}
	}
	if brief.BriefRef == "" || brief.RunID != state.Run.RunID || brief.ChoiceAnswerRef.BlobRef == "" || brief.ChoicePresentationRef.BlobRef == "" || brief.OptionsInputOutcomeRef.BlobRef == "" {
		t.Fatalf("grid051 brief roots are incomplete: %+v", brief)
	}
}
