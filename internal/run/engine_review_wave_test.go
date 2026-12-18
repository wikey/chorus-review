package run

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/catalog"
)

func TestReviewWaveRealEngineUsesCapturedCallsAndSharedPresentation(t *testing.T) {
	for _, count := range []int{1, 3, 6} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			root := t.TempDir()
			selected, _ := fixtureSelection(t, root, buildFixture(t), "review")
			base := selected.Roles[0]
			selected.Roles = nil
			selected.Profile.ReviewChorus.Roles = nil
			selected.Profile.ReviewChorus.RequiredRoles = nil
			for i := 0; i < count; i++ {
				role := base.Role
				role.RoleID = fmt.Sprintf("generalist-%d", i+1)
				selected.Roles = append(selected.Roles, catalog.PreparedRole{Role: role, Targets: append([]catalog.ResolvedTarget(nil), base.Targets...)})
				selected.Profile.ReviewChorus.Roles = append(selected.Profile.ReviewChorus.Roles, role)
				selected.Profile.ReviewChorus.RequiredRoles = append(selected.Profile.ReviewChorus.RequiredRoles, role.RoleID)
			}
			selected.Profile.ReviewChorus.MinSuccessfulRoles = count
			selected.Profile.ReviewChorus.MaxParallelCalls = 2
			fixture := newCurrentReviewFixture(t, filepath.Join(root, "storage"), selected)
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			initial, err := (Service{}).Sing(ctx, fixture.Input)
			if err != nil || initial.Run == nil || !initial.Interrupted {
				t.Fatalf("genuine pre-launch captured Review: kind=%v interrupted=%t err=%v", initial.Outcome, initial.Interrupted, err)
			}
			path := *initial.Run
			state := readRunState(t, path)
			reader := mustReader(t, path)
			before, err := ReadReducedRunLogV2(reader, path)
			if err != nil || before.FirstUnreadable != nil || len(before.State.Attempts) != 0 || before.State.PendingInteraction != nil {
				t.Fatal("pre-cancelled root entered Review or lacks its supported native prefix")
			}
			prepared, sources, err := restorePreparedV8(reader, state, *reviewStep(&state))
			if err != nil {
				t.Fatal(err)
			}
			resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
			if err != nil {
				t.Fatal(err)
			}
			originalInputs := append([]ArtifactRef(nil), reviewStep(&state).Inputs...)
			personaPath, err := reader.BlobPath(resolution.ReviewConstructionBinding.PersonaPromptRef)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(personaPath); err != nil {
				t.Fatal(err)
			}
			for _, name := range fixture.InputPaths {
				if err := os.Remove(name); err != nil && !os.IsNotExist(err) {
					t.Fatal(err)
				}
			}
			role := prepared.Roles[0]
			if _, _, err := prepareReviewCallBytesV8(reader, prepared, sources, state.Configuration.Resolution.Content, 0, 0, state.AssignmentExecution.NextAssignmentNumber, 2, role.Role, role.Targets[0], "", "", nil, nil, ""); err == nil {
				t.Fatal("matched construction trap did not require original captured persona")
			}
			writer, current, _, runDir, err := openRunCustody(path)
			if err != nil {
				t.Fatal(err)
			}
			defer writer.Close()
			graph := StageGraph{Entry: "review-calls", Operations: []OperationDescription{reviewCallsOperationDescription(), reviewDecisionOperationDescription(), {ID: "unselected-terminal", StageRef: "review", StepRef: "review", Kind: StepKindTerminal, Terminal: preparedTerminalBinding{}}}, Edges: []stageGraphEdge{{From: "review-calls", Outcome: "decision_ready", To: "review-decision"}, {From: "review-decision", Outcome: "adjust_roles", To: "review-calls"}, {From: "review-decision", Outcome: "approve_review", To: "unselected-terminal"}, {From: "review-decision", Outcome: "stop", To: "unselected-terminal"}}}
			out, err := runStageEngine(waveRun{ctx: context.Background(), service: Service{}, writer: writer, reader: current, runDir: runDir, graph: &graph, effects: ordinaryWaveEffects{}, operatorEffects: ordinaryOperatorEffects{}, terminalEffects: ordinaryTerminalEffects{}}, OperationDescription{})
			if err != nil || out.Kind != StageAwaitingOperator {
				t.Fatalf("real shared Review Wave outcome=%v err=%v", out.Kind, err)
			}
			after, err := ReadReducedRunLogV2(current, runDir)
			if err != nil || after.FirstUnreadable != nil || len(after.State.Attempts) != count || after.State.PendingInteraction == nil {
				t.Fatalf("shared Review prefix calls=%d want=%d err=%v", len(after.State.Attempts), count, err)
			}
			step := after.State.Steps["review"]
			if !reflect.DeepEqual(step.Inputs, originalInputs) {
				t.Fatal("captured common Review rebuilt request/plan/input authority")
			}
			for _, row := range after.State.AssignmentExecution.Assignments {
				if row.Status != "selected" || len(row.AttemptRefs) != 1 {
					t.Fatal("shared Review lost once-selected actual attempt")
				}
			}
			interaction := after.State.Interactions[after.State.PendingInteraction.InteractionRef]
			if interaction.Presentation != "review-control" || interaction.Requested == nil {
				t.Fatal("shared Review did not reach actual common Operator presentation")
			}
			candidate, err := readJSON[reviewCandidateWire](current, interaction.Requested.Refs[1])
			if err != nil || !candidate.Composition.ApprovalReady || candidate.Composition.SelectedCount != count {
				t.Fatalf("shared Review changed roster/candidate: %+v %v", candidate.Composition, err)
			}
			snapshot := waveManagedSnapshot(t, runDir)
			out, err = runStageEngine(waveRun{ctx: context.Background(), service: Service{}, writer: writer, reader: current, runDir: runDir, graph: &graph, effects: ordinaryWaveEffects{}, operatorEffects: ordinaryOperatorEffects{}, terminalEffects: ordinaryTerminalEffects{}}, OperationDescription{})
			if err != nil || out.Kind != StageAwaitingOperator || !reflect.DeepEqual(snapshot, waveManagedSnapshot(t, runDir)) {
				t.Fatalf("shared Review reopen repeated starts/effects outcome=%v err=%v", out.Kind, err)
			}
		})
	}
}

func reviewComponentGraph() StageGraph {
	return StageGraph{Entry: "review-calls", Operations: []OperationDescription{reviewCallsOperationDescription(), reviewDecisionOperationDescription(), {ID: "unselected-terminal", StageRef: "review", StepRef: "review", Kind: StepKindTerminal, Terminal: preparedTerminalBinding{}}}, Edges: []stageGraphEdge{{From: "review-calls", Outcome: "decision_ready", To: "review-decision"}, {From: "review-decision", Outcome: "adjust_roles", To: "review-calls"}, {From: "review-decision", Outcome: "approve_review", To: "unselected-terminal"}, {From: "review-decision", Outcome: "stop", To: "unselected-terminal"}}}
}

func executeReviewComponent(t *testing.T, ctx context.Context, path string) (StageOutcome, error) {
	t.Helper()
	writer, reader, _, dir, err := openRunCustody(path)
	if err != nil {
		return StageOutcome{}, err
	}
	defer writer.Close()
	graph := reviewComponentGraph()
	return runStageEngine(waveRun{ctx: ctx, service: Service{}, writer: writer, reader: reader, runDir: dir, graph: &graph, effects: ordinaryWaveEffects{}, operatorEffects: ordinaryOperatorEffects{}, terminalEffects: ordinaryTerminalEffects{}}, OperationDescription{})
}

func TestReviewWaveActualFallbackAndCapturedReuse(t *testing.T) {
	requireLegacyAutomaticFallback(t)
	for _, tc := range []struct {
		kind            string
		capture         bool
		attempts        int
		unknown, triage bool
	}{{"launch-refused", false, 2, false, false}, {"wiring", false, 2, false, false}, {"schema-invalid", false, 1, false, true}, {"launch-refused", true, 2, false, false}, {"exhausted", false, 2, false, true}} {
		t.Run(fmt.Sprintf("%s/capture=%t", tc.kind, tc.capture), func(t *testing.T) {
			root := t.TempDir()
			kind := tc.kind
			if kind == "exhausted" {
				kind = "launch-refused"
			}
			selected := fallbackSelection(t, root, buildFixture(t), kind, 1)
			if tc.kind == "exhausted" {
				selected.Roles[0].Targets[1] = fixtureTargetV3(t, "secondary", "fixture-v1", filepath.Join(root, "also-missing"), nil, 15000)
			}
			fixture := newCurrentReviewFixture(t, filepath.Join(root, "storage"), selected)
			pre, cancel := context.WithCancel(context.Background())
			cancel()
			initial, err := (Service{}).Sing(pre, fixture.Input)
			if err != nil || initial.Run == nil || !initial.Interrupted {
				t.Fatalf("genuine captured prefix: %v", err)
			}
			path := *initial.Run
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			prior := transitionFault
			if tc.capture {
				transitionFault = func(phase string) error {
					if phase == "fallback-published" {
						cancel()
					}
					return nil
				}
				t.Cleanup(func() { transitionFault = prior })
			}
			out, err := executeReviewComponent(t, ctx, path)
			transitionFault = prior
			if tc.unknown {
				if !errors.Is(err, errCleanupCapacityUnestablished) {
					t.Fatalf("unqualified external client manufactured cleanup: %v", err)
				}
				state := readRunState(t, path)
				if len(state.AssignmentExecution.Assignments) != 1 || len(state.AssignmentExecution.Waves) != 1 || state.PendingInteraction != nil || state.ReviewControl.CurrentCandidateRef != nil {
					t.Fatal("Unknown allowed descendant/result/new presentation")
				}
				return
			}
			if err != nil {
				t.Fatalf("actual common Review fallback: %v", err)
			}
			if tc.capture {
				if out.Kind != StageInterrupted {
					t.Fatalf("captured cancellation outcome=%v", out.Kind)
				}
				before := readRunState(t, path)
				if len(before.AssignmentExecution.Assignments) != 2 || before.AssignmentExecution.Assignments[1].Status != "authorized" {
					t.Fatal("common fallback did not retain exact captured unlaunched descendant")
				}
				inputs := append([]ArtifactRef(nil), reviewStep(&before).Inputs...)
				reader := mustReader(t, path)
				resolution, err := readJSON[ConfigurationResolutionV8](reader, before.Configuration.Resolution.Content)
				if err != nil {
					t.Fatal(err)
				}
				persona, err := reader.BlobPath(resolution.ReviewConstructionBinding.PersonaPromptRef)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(persona); err != nil {
					t.Fatal(err)
				}
				for _, name := range fixture.InputPaths {
					if err := os.Remove(name); err != nil && !os.IsNotExist(err) {
						t.Fatal(err)
					}
				}
				out, err = executeReviewComponent(t, context.Background(), path)
				if err != nil || !reflect.DeepEqual(inputs, reviewStep(&out.State).Inputs) {
					t.Fatalf("captured common fallback replayed construction/authority: %v", err)
				}
			}
			if out.Kind != StageAwaitingOperator {
				t.Fatalf("actual fallback did not reach common decision: %v", out.Kind)
			}
			state := readRunState(t, path)
			attempts := roleAttempts(t, path)
			if len(attempts) != tc.attempts || len(state.AssignmentExecution.Assignments) != tc.attempts || len(state.AssignmentExecution.Waves) != tc.attempts {
				t.Fatalf("fallback authority/attempt count=%d/%d/%d want=%d", len(attempts), len(state.AssignmentExecution.Assignments), len(state.AssignmentExecution.Waves), tc.attempts)
			}
			if tc.triage {
				admitted, err := ReadReducedRunLogV2(mustReader(t, path), path)
				if err != nil || admitted.FirstUnreadable != nil || state.PendingInteraction == nil || state.ReviewControl.CurrentCandidateRef != nil {
					t.Fatal("uncovered Review did not reach actual recovery before candidate")
				}
				pending := admitted.State.Interactions[state.PendingInteraction.InteractionRef]
				if pending.Recovery == nil || len(pending.Recovery.Failures) != 1 {
					t.Fatal("Review recovery lost exact failed leaf/current Wave")
				}
				for _, wave := range state.AssignmentExecution.Waves {
					if wave.Status != "complete" {
						t.Fatal("Review recovery preceded family settlement")
					}
				}
			} else if tc.attempts == 2 {
				if state.AssignmentExecution.Assignments[0].Status != "superseded" || state.AssignmentExecution.Assignments[1].Status != "selected" || attempts[0].PreInferenceFailure == "" {
					t.Fatal("actual common fallback lost cause/current supersession/selected result")
				}
			} else if state.AssignmentExecution.Assignments[0].Status != "unresolved" {
				t.Fatal("semantic/schema failure silently advanced automatic chain")
			}
		})
	}
}

func TestReviewWaveActualHeldFallbackKeepsOriginalBarriers(t *testing.T) {
	requireLegacyAutomaticFallback(t)
	root := t.TempDir()
	helper := buildFixture(t)
	selection := contrastoSelection(t, root, helper, nil, "")
	selection.Profile.FramingChorus = nil
	selection.Profile.OptionsChorus = nil
	selection.Profile.OptionMode = ""
	selection.Deliberation = nil
	selection.Profile.ReviewChorus.MaxParallelCalls = 2
	selection.Profile.ReviewChorus.AutomaticFallbackTolerance = 1
	dir := filepath.Join(root, "review-held")
	roles := []string{}
	for i, role := range selection.Roles {
		roles = append(roles, role.Role.RoleID)
		target := fixtureTargetV3(t, "held-"+role.Role.RoleID, "held-client-"+role.Role.RoleID, helper, []string{"CHORUS_FIXTURE_PARALLEL_DIR=" + filepath.Join(dir, role.Role.RoleID), "CHORUS_FIXTURE_COOPERATIVE_HOLD=1"}, 60000)
		selection.CapturedTargets = append(selection.CapturedTargets, target)
		selection.Roles[i].Targets = []catalog.ResolvedTarget{target}
		selection.Roles[i].Role.OrderedTargetAliases = []string{target.TargetRef}
		if i == 0 {
			broken := fixtureTargetV3(t, "held-primary-unavailable", "held-primary-client", filepath.Join(root, "missing-client"), nil, 15000)
			selection.CapturedTargets = append(selection.CapturedTargets, broken)
			selection.Roles[i].Targets = []catalog.ResolvedTarget{broken, target}
			selection.Roles[i].Role.OrderedTargetAliases = []string{broken.TargetRef, target.TargetRef}
		}
		selection.Profile.ReviewChorus.Roles[i] = selection.Roles[i].Role
	}
	fixture := newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection)
	pre, cancel := context.WithCancel(context.Background())
	cancel()
	initial, err := (Service{}).Sing(pre, fixture.Input)
	if err != nil || initial.Run == nil || !initial.Interrupted {
		t.Fatalf("native captured Review prefix: %v", err)
	}
	path := *initial.Run
	for _, name := range fixture.InputPaths {
		if err := os.Remove(name); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	journey := &heldFramingJourney{dir: dir, roles: roles, run: path}
	ctx, cancel := context.WithCancel(context.Background())
	type result struct {
		out StageOutcome
		err error
	}
	done := make(chan result, 1)
	returned := false
	sink := newReviewProgressCapture()
	go func() {
		out, err := executeReviewComponent(t, attachReviewProgressCapture(ctx, sink), path)
		done <- result{out, err}
	}()
	t.Cleanup(func() {
		cancel()
		if !returned {
			select {
			case <-done:
			case <-time.After(15 * time.Second):
				t.Error("actual common Review held clients failed to join")
			}
		}
	})
	waitReviewHeldStarts(t, journey, 2)
	awaitReviewProgress(t, sink, "Review · Configured fallback · 1 call planned\n")
	for _, role := range roles[:2] {
		if len(heldStarts(t, filepath.Join(dir, role))) != 1 {
			t.Fatal("fallback did not immediately use failed member's physically closed slot while peer stayed held")
		}
	}
	time.Sleep(40 * time.Millisecond)
	if len(reviewHeldStarts(t, journey)) != 2 {
		t.Fatal("later original batch escaped active fallback/healthy peer")
	}
	releaseReviewHeld(t, journey, roles[0])
	awaitReviewProgress(t, sink, "1/1 settled · "+expectedReviewTestLabel(roles[0])+" — response accepted\n")
	time.Sleep(40 * time.Millisecond)
	if len(reviewHeldStarts(t, journey)) != 2 {
		t.Fatal("next batch escaped still-held healthy original peer")
	}
	releaseReviewHeld(t, journey, roles[1])
	waitReviewHeldStarts(t, journey, 4)
	for _, role := range roles[2:4] {
		releaseReviewHeld(t, journey, role)
	}
	waitReviewHeldStarts(t, journey, 6)
	for _, role := range roles[4:] {
		releaseReviewHeld(t, journey, role)
	}
	select {
	case result := <-done:
		returned = true
		if result.err != nil || result.out.Kind != StageAwaitingOperator {
			t.Fatalf("actual common held Review: outcome=%v err=%v", result.out.Kind, result.err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("actual common held Review did not close")
	}
	state := readRunState(t, path)
	if len(state.AssignmentExecution.Assignments) != 7 || len(state.AssignmentExecution.Waves) != 2 || len(roleAttempts(t, path)) != 7 {
		t.Fatal("actual held Review duplicated/lost captured fallback authority/results")
	}
	for _, role := range roles {
		if len(heldStarts(t, filepath.Join(dir, role))) != 1 {
			t.Fatal("actual common Review replayed an original or fallback member")
		}
	}
}
