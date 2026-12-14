package run

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/store"
)

func graphTestResolution(questions int, options, cross bool) ConfigurationResolutionV8 {
	capacity := 2
	resolution := ConfigurationResolutionV8{EffectiveProfile: EffectiveProfileV8{FramingStrategy: "component_preserving_chorus", FramingMaxParallelCalls: &capacity, QuestionMaxImmediate: &questions}}
	if options {
		resolution.EffectiveProfile.OptionsMaxParallelCalls = &capacity
	}
	if cross {
		resolution.PromptBindings = []catalog.CompiledPromptV3{{PromptKind: catalog.PromptKindOptionEvaluation}}
	}
	return resolution
}

func TestStageGraphDeclarationsRetainCapturedConditionsAndBoundaries(t *testing.T) {
	for _, cap := range []int{0, 1, 2, 3, 100} {
		for _, options := range []bool{false, true} {
			for _, cross := range []bool{false, true} {
				graph, err := builtinDownstreamStageGraph(graphTestResolution(cap, options, cross))
				if err != nil {
					t.Fatal(err)
				}
				edge, exists := graph.edge(rawBallotOperationDescription().ID, "completed")
				target := semanticQuestionOperationDescription().ID
				if cap == 0 {
					target = counselOperationDescription().ID
				}
				if !exists || edge.To != target {
					t.Fatalf("captured Questions cap=%d edge=%+v", cap, edge)
				}
				edge, _ = graph.edge(problemPortfolioOperationDescription().ID, "completed")
				if options && edge.To != optionsInputOperationDescription().ID || !options && edge.To != "framing-only-completion" {
					t.Fatal("captured Options edge", edge)
				}
				edge, _ = graph.edge(optionsGenerationOperationDescription().ID, "completed")
				target = optionChoiceOperationDescription().ID
				if cross {
					target = optionsEvaluationOperationDescription().ID
				}
				if edge.To != target {
					t.Fatal("captured posture edge", edge)
				}
				if _, invented := graph.edge(optionChoiceOperationDescription().ID, "no_build"); invented {
					t.Fatal("invented public choice no-build outcome")
				}
				graph.Edges = append(graph.Edges, graph.Edges[0])
				if graph.validateDeclarations() == nil {
					t.Fatal("duplicated outcome edge accepted")
				}
			}
		}
	}
}

func TestStageGraphSelectionUsesRecordedClosuresAndSharedOwnerFacts(t *testing.T) {
	graph, err := builtinDownstreamStageGraph(graphTestResolution(3, true, true))
	if err != nil {
		t.Fatal(err)
	}
	log := ReducedRunLog{Status: "running", Steps: map[string]ReducedLogStep{}, Interactions: map[string]ReducedLogInteraction{}}
	ref := store.ContentRef{BlobRef: "recorded", ByteLength: 8}
	close := func(step, stage string) {
		log.Steps[step] = ReducedLogStep{Stage: stage, Status: "closed", Started: true, Outcome: "completed", Result: &ref, Outputs: []ArtifactRef{{"admitted", ref}}}
	}
	selected, err := selectGraphOperation(graph, log)
	if err != nil || selected.Operation.ID != framingInputOperationDescription().ID {
		t.Fatal("entry", selected, err)
	}
	close("framing_input", "framing")
	close("framing_ballots", "framing")
	log.Steps["framing_questions"] = ReducedLogStep{Stage: "framing", Status: "open", Started: true, Outputs: []ArtifactRef{{semanticQuestionPresentationV1, ref}}}
	selected, err = selectGraphOperation(graph, log)
	if err != nil || selected.Operation.ID != semanticQuestionOperationDescription().ID {
		t.Fatal("reader publication alone fabricated an answer phase", selected, err)
	}
	log.Interactions["questions"] = ReducedLogInteraction{Presentation: "framing_questions", Presented: &ref, Open: true}
	selected, err = selectGraphOperation(graph, log)
	if err != nil || selected.Operation.ID != semanticAnswersOperationDescription().ID {
		t.Fatal("normal interaction did not select answers", selected, err)
	}
	log.Interactions = map[string]ReducedLogInteraction{}
	owner := log.Steps["framing_questions"]
	owner.Status, owner.Outcome, owner.Result = "closed", "completed", &ref
	log.Steps["framing_questions"] = owner
	selected, err = selectGraphOperation(graph, log)
	if err != nil || selected.Operation.ID != counselOperationDescription().ID {
		t.Fatal("closed genuine-empty handoff", selected, err)
	}
	owner.Result = nil
	log.Steps["framing_questions"] = owner
	if _, err := selectGraphOperation(graph, log); err == nil {
		t.Fatal("missing recorded empty result was inferred")
	}
	log.Status = "terminal"
	selected, err = selectGraphOperation(graph, log)
	if err != nil || selected.Outcome != StageTerminal {
		t.Fatal("terminal observation reopened prior inputs", selected, err)
	}
}

func TestStageGraphInputsRetainRecordedPrefixBeforeObsoleteSourceReads(t *testing.T) {
	roots := []ArtifactRef{{"selected", store.ContentRef{BlobRef: "selection", ByteLength: 9}}, {"outcome", store.ContentRef{BlobRef: "answer", ByteLength: 6}}}
	log := ReducedRunLog{Steps: map[string]ReducedLogStep{"framing_ballots": {Stage: "framing", Started: true, Status: "open", ExpectedInputs: 2, Inputs: roots}}}
	got, err := (builtinStageInputsV8{StepRef: "framing_ballots"}).prepareStageInputs(nil, State{}, log)
	if err != nil || len(got) != 2 || got[0] != roots[0] || got[1] != roots[1] {
		t.Fatal("recorded prefix demanded obsolete sources", got, err)
	}
	got[0] = ArtifactRef{}
	if log.Steps["framing_ballots"].Inputs[0] != roots[0] {
		t.Fatal("private prepared inputs mutated the admitted prefix")
	}
}

func TestStageGraphTerminalBindingMatchesActualQuestionStop(t *testing.T) {
	_, path, state := questionMCPToGeneration051(t, "aria")
	if state.PendingInteraction == nil {
		t.Fatal("native Questions did not present")
	}
	brief := questionAnswerBrief051(t, path)
	response := deliberate.SemanticAnswersResponseV1{ResponseSchema: deliberate.FramingTextAnswersV1Schema, Action: "stop", QuestionnaireRef: brief.Facts.QuestionnaireRef}
	if _, err := questionNativeCue051(t, path, state.PendingInteraction.InteractionRef, response); err != nil {
		t.Fatal(err)
	}
	reader := mustReader(t, path)
	log, err := ReadReducedRunLogV2(reader, path)
	if err != nil || log.FirstUnreadable != nil {
		t.Fatal(err)
	}
	terminal := stateFromReducedRunLogV2(log.State).Terminal
	if terminal == nil {
		t.Fatal("actual Questions Stop lacks Terminal")
	}
	wire, err := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
	if err != nil {
		t.Fatal(err)
	}
	cut := -1
	for i, entry := range log.Entries {
		if entry.Kind == "run_terminal" {
			cut = i
			break
		}
	}
	if cut < 0 {
		t.Fatal("missing actual terminal boundary")
	}
	prefix := bytes.Join(bytes.SplitAfter(wire, []byte{'\n'})[:cut], nil)
	if err := os.WriteFile(filepath.Join(path, store.RunLogV2Name), prefix, 0600); err != nil {
		t.Fatal(err)
	}
	admitted, err := ReadReducedRunLogV2(reader, path)
	if err != nil || admitted.FirstUnreadable != nil {
		t.Fatal(err)
	}
	current := stateFromReducedRunLogV2(admitted.State)
	resolution, err := readJSON[ConfigurationResolutionV8](reader, current.Configuration.Resolution.Content)
	if err != nil {
		t.Fatal(err)
	}
	graph, err := builtinDownstreamStageGraph(resolution)
	if err != nil {
		t.Fatal(err)
	}
	selected, err := selectGraphOperation(graph, admitted.State)
	if err != nil || selected.Operation.ID != "questions-answer-stop" {
		t.Fatal("actual graph Stop selection", selected, err)
	}
	position, err := selected.Operation.Terminal.locateTerminal(reader, current, admitted.State)
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := prepareWaveJSON(position.Intent.Response)
	if err != nil || prepared.Ref != terminal.Content {
		t.Fatal("graph domain intent changed actual native Terminal bytes", prepared.Ref, terminal, err)
	}
	if _, err := selectTerminalAction(selected.Operation, position); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
	if err != nil || !bytes.Equal(after, prefix) {
		t.Fatal("readonly graph binding changed native log", err)
	}
}

func TestStageGraphEngineExecutesActualFrameRawQuestionsWithoutPrivateRoutes(t *testing.T) {
	_, path, state := questionMCPUntil051(t, "aria", nil, "framing_input")
	reader := mustReader(t, path)
	brief, err := readJSON[framingInputBriefV1](reader, state.PendingInteraction.Brief)
	if err != nil {
		t.Fatal(err)
	}
	answer, err := json.Marshal(map[string]any{"cue_schema": "chorus-review.cue-response.v2", "interaction_ref": state.PendingInteraction.InteractionRef, "response": map[string]any{"response_schema": framingInputResponseV2, "action": "use_presented", "presented_input_ref": brief.Facts.PresentedInputRef}})
	if err != nil {
		t.Fatal(err)
	}
	admitted, err := (Service{}).cueAnswer(context.Background(), path, answer)
	if err != nil || !admitted.continueAfterCue {
		t.Fatal("actual ordinary forward admission", admitted, err)
	}
	writer, reader, current, warnings, dir, err := openLockedRun(path)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	ctx, err := withRestoredCleanup(context.Background(), writer, reader, dir)
	if err != nil {
		t.Fatal(err)
	}
	resolution, err := readJSON[ConfigurationResolutionV8](reader, current.Configuration.Resolution.Content)
	if err != nil {
		t.Fatal(err)
	}
	result, err := (Service{}).runBuiltinStageGraph(ctx, writer, reader, dir, warnings, resolution, RunReviewCompletionGraphIdentityV1, nil)
	if err != nil || result.PendingInteraction == nil || result.Status == nil || *result.Status != "awaiting_input" {
		t.Fatal("graph multi-kind progression", result, err)
	}
	log, err := ReadReducedRunLogV2(reader, dir)
	if err != nil || log.FirstUnreadable != nil {
		t.Fatal(err)
	}
	if log.State.Steps["framing_input"].Status != "closed" || log.State.Steps["framing_ballots"].Status != "closed" || !log.State.Steps["framing_questions"].Started || log.State.Interactions[log.State.PendingInteraction.InteractionRef].Presentation != "framing_questions" {
		t.Fatal("graph did not execute the actual current Wave and Operator edges")
	}
	count := 0
	for _, attempt := range log.State.Attempts {
		if attempt.Step == "framing_questions" {
			count++
		}
	}
	if count != 1 {
		t.Fatal("graph did not retain single Questions model call", count)
	}
}

type preparedEffectScanProbe struct {
	reviewCallsRecordedBindingV8
	inspect func(*AdmittedRunLogV2) ([]recoveryCommitFactV1, error)
}

func (probe preparedEffectScanProbe) projectPreparedWaveEffects(_ *store.Store, _ string, prefix *AdmittedRunLogV2) ([]recoveryCommitFactV1, error) {
	return probe.inspect(prefix)
}

func TestPreparedEffectScanPrefixLifetime(t *testing.T) {
	t.Run("one read-only prepass then fresh boundaries", func(t *testing.T) {
		fixture := newReviewMixedRecoverySeed051(t)
		admitted, err := ReadReducedRunLogV2(fixture.reader, fixture.run)
		if err != nil || admitted.FirstUnreadable != nil || admitted.State.Status == "terminal" || hasAdmittedRecoveryCapture(admitted.State) {
			t.Fatal("need actual pending prefix without an answered capture", err)
		}
		path := filepath.Join(fixture.run, store.RunLogV2Name)
		original, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		before := waveManagedSnapshot(t, fixture.run)
		fault := []byte("{deliberate invalid run log}\n")
		t.Cleanup(func() {
			if err := os.WriteFile(path, original, info.Mode().Perm()); err != nil {
				t.Error(err)
			}
		})
		stop := errors.New("end of read-only prepass probe")
		var firstPrefix *AdmittedRunLogV2
		calls := 0
		first := reviewCallsOperationDescription()
		first.ID = "first-prefix-probe"
		first.Wave = preparedEffectScanProbe{inspect: func(prefix *AdmittedRunLogV2) ([]recoveryCommitFactV1, error) {
			calls++
			if prefix == nil || len(prefix.Entries) != len(admitted.Entries) || prefix.State.LastSequence != admitted.State.LastSequence {
				t.Fatal("prepass did not admit its actual complete entries")
			}
			firstPrefix = prefix
			if err := os.WriteFile(path, fault, info.Mode().Perm()); err != nil {
				t.Fatal(err)
			}
			return nil, nil
		}}
		second := reviewCallsOperationDescription()
		second.ID = "second-prefix-probe"
		second.Wave = preparedEffectScanProbe{inspect: func(prefix *AdmittedRunLogV2) ([]recoveryCommitFactV1, error) {
			calls++
			if prefix == nil || prefix != firstPrefix || len(prefix.Entries) != len(admitted.Entries) {
				t.Fatal("effect-free Wave probes did not share one actual admitted prefix")
			}
			return nil, stop
		}}
		graph := StageGraph{Operations: []OperationDescription{first, second}}
		run := waveRun{reader: fixture.reader, runDir: fixture.run, graph: &graph}
		if _, err := locateGraphOperation(run, admitted.State); !errors.Is(err, stop) || calls != 2 {
			t.Fatalf("pure prepass did not share exactly one admission: calls=%d err=%v", calls, err)
		}
		if _, err := locateGraphOperation(run, admitted.State); err == nil || errors.Is(err, stop) || calls != 2 {
			t.Fatal("next graph prepass reused its prior prefix", err, calls)
		}
		if _, _, err := locateStagePosition(run, reviewCallsOperationDescription(), admitted.State); err == nil || errors.Is(err, stop) {
			t.Fatal("selected locator reused the prepass prefix", err)
		}
		if _, err := missingPreparedWaveEffects(fixture.reader, fixture.run, reviewCallsOperationDescription(), admitted.State); err == nil || errors.Is(err, stop) {
			t.Fatal("fresh effect-owned projection reused the prepass prefix", err)
		}
		want := make(map[string]waveManagedOperand, len(before))
		for name, operand := range before {
			want[name] = operand
		}
		operand, exists := want[store.RunLogV2Name]
		if !exists {
			t.Fatal("snapshot lacks its actual log")
		}
		operand.Content = fault
		want[store.RunLogV2Name] = operand
		if !reflect.DeepEqual(want, waveManagedSnapshot(t, fixture.run)) {
			t.Fatal("read-only projections changed more than the deliberate test fault")
		}
		if err := os.WriteFile(path, original, info.Mode().Perm()); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(before, waveManagedSnapshot(t, fixture.run)) {
			t.Fatal("deliberate log fault did not restore exactly")
		}
	})
	t.Run("no projector stays lazy", func(t *testing.T) {
		graph := StageGraph{}
		log := ReducedRunLog{Status: "running"}
		want, wantErr := selectGraphOperation(graph, log)
		got, gotErr := locateGraphOperation(waveRun{graph: &graph, runDir: filepath.Join(t.TempDir(), "absent")}, log)
		errorText := func(err error) string {
			if err == nil {
				return ""
			}
			return err.Error()
		}
		if !reflect.DeepEqual(want, got) || errorText(wantErr) != errorText(gotErr) {
			t.Fatal("a prepass without projectors opened unrelated storage", wantErr, gotErr)
		}
	})
}

// E4/E5/L6 full-graph controls: false start, false effect and residual
// pending-capture positions fail contextually without synthetic execution
// facts. The diagnostics name the actual owner; graph-less internal stops and
// the separate recorded-progress refusals are preserved elsewhere.
type falseStartStageReceiver struct{ calls int }

func (receiver *falseStartStageReceiver) applyStageStart(*waveRun, OperationDescription) (bool, error) {
	receiver.calls++
	return false, nil
}

type falseWaveEffectReceiver struct{ calls int }

func (receiver *falseWaveEffectReceiver) applyWaveAction(*waveRun, OperationDescription, wavePosition, waveAction) (bool, error) {
	receiver.calls++
	return false, nil
}

// graphEnginePosition admits the actual framing-input answer and returns the
// locked run with its captured resolution for direct engine invocation.
func graphEnginePosition(t *testing.T) (*store.RunWriter, *store.Store, ConfigurationResolutionV8, string, context.Context) {
	t.Helper()
	_, path, state := questionMCPUntil051(t, "aria", nil, "framing_input")
	reader := mustReader(t, path)
	brief, err := readJSON[framingInputBriefV1](reader, state.PendingInteraction.Brief)
	if err != nil {
		t.Fatal(err)
	}
	answer, err := json.Marshal(map[string]any{"cue_schema": "chorus-review.cue-response.v2", "interaction_ref": state.PendingInteraction.InteractionRef, "response": map[string]any{"response_schema": framingInputResponseV2, "action": "use_presented", "presented_input_ref": brief.Facts.PresentedInputRef}})
	if err != nil {
		t.Fatal(err)
	}
	admitted, err := (Service{}).cueAnswer(context.Background(), path, answer)
	if err != nil || !admitted.continueAfterCue {
		t.Fatal("actual ordinary forward admission", admitted, err)
	}
	writer, reader, current, _, dir, err := openLockedRun(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = writer.Close() })
	ctx, err := withRestoredCleanup(context.Background(), writer, reader, dir)
	if err != nil {
		t.Fatal(err)
	}
	resolution, err := readJSON[ConfigurationResolutionV8](reader, current.Configuration.Resolution.Content)
	if err != nil {
		t.Fatal(err)
	}
	return writer, reader, resolution, dir, ctx
}

func lastSequenceAt(t *testing.T, reader *store.Store, dir string) int {
	t.Helper()
	admitted, err := ReadReducedRunLogV2(reader, dir)
	if err != nil || admitted.FirstUnreadable != nil {
		t.Fatalf("unreadable run: %v %+v", err, admitted.FirstUnreadable)
	}
	return admitted.State.LastSequence
}

func TestStageEngineFullGraphNoProgress(t *testing.T) {
	t.Run("false start", func(t *testing.T) {
		writer, reader, resolution, dir, ctx := graphEnginePosition(t)
		graph, err := (Service{}).newStageGraph(resolution, RunReviewCompletionGraphIdentityV1)
		if err != nil {
			t.Fatal(err)
		}
		start := &falseStartStageReceiver{}
		outcome, err := runStageEngine(waveRun{ctx: ctx, service: Service{}, writer: writer, reader: reader, runDir: dir, effects: ordinaryWaveEffects{}, operatorEffects: ordinaryOperatorEffects{}, terminalEffects: ordinaryTerminalEffects{}, startEffects: start, graph: &graph}, OperationDescription{})
		if err == nil || outcome.Kind != StageRefused || !strings.Contains(err.Error(), "made no applied progress") || !strings.Contains(err.Error(), "framing_ballots") {
			t.Fatalf("false start lost its contextual no-progress failure: %+v %v", outcome, err)
		}
		if start.calls != 1 {
			t.Fatalf("false start receiver applied %d starts", start.calls)
		}
		between := lastSequenceAt(t, reader, dir)
		if _, err = runStageEngine(waveRun{ctx: ctx, service: Service{}, writer: writer, reader: reader, runDir: dir, effects: ordinaryWaveEffects{}, operatorEffects: ordinaryOperatorEffects{}, terminalEffects: ordinaryTerminalEffects{}, startEffects: start, graph: &graph}, OperationDescription{}); err == nil || !strings.Contains(err.Error(), "made no applied progress") {
			t.Fatalf("re-entered false start stopped being a refusal: %v", err)
		}
		if start.calls != 2 {
			t.Fatalf("re-entry applied unexpected work: %d starts", start.calls)
		}
		if after := lastSequenceAt(t, reader, dir); after != between {
			t.Fatalf("false start refusal recorded progress anyway: %d -> %d", between, after)
		}
	})
	t.Run("false wave effect", func(t *testing.T) {
		writer, reader, resolution, dir, ctx := graphEnginePosition(t)
		graph, err := (Service{}).newStageGraph(resolution, RunReviewCompletionGraphIdentityV1)
		if err != nil {
			t.Fatal(err)
		}
		effects := &falseWaveEffectReceiver{}
		outcome, err := runStageEngine(waveRun{ctx: ctx, service: Service{}, writer: writer, reader: reader, runDir: dir, effects: effects, operatorEffects: ordinaryOperatorEffects{}, terminalEffects: ordinaryTerminalEffects{}, graph: &graph}, OperationDescription{})
		if err == nil || outcome.Kind != StageRefused || !strings.Contains(err.Error(), "made no applied progress") || !strings.Contains(err.Error(), "framing_ballots") {
			t.Fatalf("false effect lost its contextual no-progress failure: %+v %v", outcome, err)
		}
		if effects.calls == 0 {
			t.Fatal("false effect control never reached the wave receiver")
		}
		firstCalls := effects.calls
		between := lastSequenceAt(t, reader, dir)
		if _, err = runStageEngine(waveRun{ctx: ctx, service: Service{}, writer: writer, reader: reader, runDir: dir, effects: effects, operatorEffects: ordinaryOperatorEffects{}, terminalEffects: ordinaryTerminalEffects{}, graph: &graph}, OperationDescription{}); err == nil || !strings.Contains(err.Error(), "made no applied progress") {
			t.Fatalf("re-entered false effect stopped being a refusal: %v", err)
		}
		if effects.calls != firstCalls+1 {
			t.Fatalf("re-entry applied unexpected work: %d -> %d effects", firstCalls, effects.calls)
		}
		if after := lastSequenceAt(t, reader, dir); after != between {
			t.Fatalf("false effect refusal recorded progress anyway: %d -> %d", between, after)
		}
	})
	t.Run("residual pending capture", func(t *testing.T) {
		counter := filepath.Join(t.TempDir(), "launches")
		t.Setenv("CHORUS_FIXTURE_COUNT_FILE", counter)
		testCompositionChorusOptionsInput(t, true, func(t *testing.T, _, installed, path string, _ store.ContentRef) {
			if out, err := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); err != nil {
				t.Fatalf("options family source: %s %v", out, err)
			}
			reader := mustReader(t, path)
			logged, err := ReadReducedRunLogV2(reader, path)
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
				t.Fatal("options family source lacks its first finished attempt")
			}
			raw, err := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
			if err != nil {
				t.Fatal(err)
			}
			lines := bytes.SplitAfter(raw, []byte{'\n'})
			if err := os.WriteFile(filepath.Join(path, store.RunLogV2Name), bytes.Join(lines[:cut], nil), 0600); err != nil {
				t.Fatal(err)
			}
			state := readRunState(t, path)
			resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
			if err != nil {
				t.Fatal(err)
			}
			graph, err := (Service{}).newStageGraph(resolution, RunReviewCompletionGraphIdentityV1)
			if err != nil {
				t.Fatal(err)
			}
			writer, err := store.OpenRunWriter(path)
			if err != nil {
				t.Fatal(err)
			}
			defer writer.Close()
			pending, err := ReadReducedRunLogV2(reader, path)
			if err != nil || pending.FirstUnreadable != nil {
				t.Fatalf("truncated log unreadable: %v %+v", err, pending.FirstUnreadable)
			}
			marker := pending.State.PendingAttemptArtifact
			if marker == "" {
				t.Fatal("truncated source lacks its pending attempt artifact marker")
			}
			before := pending.State.LastSequence
			outcome, err := runStageEngine(waveRun{ctx: context.Background(), service: Service{}, writer: writer, reader: reader, runDir: path, effects: ordinaryWaveEffects{}, operatorEffects: ordinaryOperatorEffects{}, terminalEffects: ordinaryTerminalEffects{}, graph: &graph}, OperationDescription{})
			if err == nil || outcome.Kind != StageRefused {
				t.Fatalf("residual pending capture lost its full-graph diagnosis: %+v %v", outcome, err)
			}
			if !strings.Contains(err.Error(), "options_generate") || !strings.Contains(err.Error(), marker) || !strings.Contains(err.Error(), "recorded association") {
				t.Fatalf("diagnosis lost its owning step/attempt: %v", err)
			}
			after, err := ReadReducedRunLogV2(reader, path)
			if err != nil || after.FirstUnreadable != nil {
				t.Fatalf("diagnosis damaged the log: %v %+v", err, after.FirstUnreadable)
			}
			if after.State.LastSequence != before || after.State.PendingAttemptArtifact != marker {
				t.Fatal("diagnosis appended a synthetic transition or cleared the blocked marker")
			}
			if len(after.Entries) != len(pending.Entries) {
				t.Fatal("diagnosis appended execution facts")
			}
		})
	})
}
