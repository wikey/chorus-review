package run

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
	terminaldomain "github.com/wikey/chorus-review/internal/terminal"
)

const describedStep = "described_wave"
const describedResult = "test.description-result.v1"
const describedTaskPrefix = "framing-ballot-described-"
const describedSecret = "T013-PRIVATE-SEMANTICS-ARE-NOT-REPORT-PROSE"

type describedHooks struct {
	mu     sync.Mutex
	counts map[string]int
	absent atomic.Bool
}

func (h *describedHooks) parse(key string, refs []string, limits catalog.BallotLimits) func([]byte) (any, error) {
	if h.absent.Load() {
		return nil
	}
	return func(raw []byte) (any, error) {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.counts[key]++
		if h.counts[key] != 1 {
			return nil, fmt.Errorf("fresh result %s admitted a second time", key)
		}
		return deliberate.DecodeRawFindingBallot(raw, refs, limits.MaxMajorEffortSelections, limits.MaxBoundaryAmendments)
	}
}

func (h *describedHooks) total() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for _, count := range h.counts {
		if count != 1 {
			return -1
		}
		n += count
	}
	return n
}

type describedWave struct{ hooks *describedHooks }

func (describedWave) prepareStageInputs(reader *store.Store, state State, log ReducedRunLog) ([]ArtifactRef, error) {
	return (builtinStageInputsV8{StepRef: "framing_ballots"}).prepareStageInputs(reader, state, log)
}

func (describedWave) locateWave(reader *store.Store, state State, log ReducedRunLog) (wavePosition, error) {
	return locateFramingWaveV8(reader, state, log, describedStep, describedResult)
}

func describedSelection(reader *store.Store, state State) (selectedRawBallotV8, error) {
	step := stepByRef(&state, describedStep)
	if step == nil || len(step.Inputs) < 2 {
		return selectedRawBallotV8{}, errors.New("described operation lacks actual selected inputs")
	}
	selected := selectedRawBallotV8{InputRef: step.Inputs[0].Content, OutcomeRef: step.Inputs[1].Content}
	var err error
	selected.Input, err = readJSON[deliberate.FramingInputV2](reader, selected.InputRef)
	if err != nil {
		return selected, err
	}
	selected.Outcome, err = readJSON[interactionOutcomeV2](reader, selected.OutcomeRef)
	if err != nil {
		return selected, err
	}
	selected.Context, err = readJSON[deliberate.ReviewContext](reader, selected.Input.ReviewContextRef)
	selected.Sources = deliberate.FramingAvailableSourceRefs(selected.Input, selected.Context)
	return selected, err
}

func (binding describedWave) initialWave(reader *store.Store, state State) (waveInitialRecipe, error) {
	resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
	if err != nil {
		return waveInitialRecipe{}, err
	}
	selected, err := describedSelection(reader, state)
	if err != nil {
		return waveInitialRecipe{}, err
	}
	prepared, sources, err := readFramingConstructionInputsV8(reader, state, resolution)
	if err != nil {
		return waveInitialRecipe{}, err
	}
	principals, err := readBallotRoleAuthoritiesV8(reader, state, prepared, resolution)
	if err != nil {
		return waveInitialRecipe{}, err
	}
	step := stepByRef(&state, describedStep)
	recipe := waveInitialRecipe{Capacity: *resolution.EffectiveProfile.FramingMaxParallelCalls, Mode: "profile_policy", BaseInputCount: len(step.Inputs)}
	for _, principal := range principals {
		principal := principal
		recipe.Members = append(recipe.Members, waveInitialMember{Role: principal.Role.RoleID, Key: principal.Role.RoleID, PrefixKey: "described:" + principal.Role.RoleID, Build: func(number int, decision *store.ContentRef) (waveCallV8, error) {
			if decision != nil {
				value, err := readJSON[AssignmentDecisionV1](reader, *decision)
				if err != nil {
					return waveCallV8{}, err
				}
				row := AssignmentState{AssignmentArtifactRef: value.AssignmentRef, DecisionRef: decision}
				return binding.hydrate(reader, state, row, store.ContentRef{})
			}
			// The existing constructor supplies typed input/request DATA only.
			// New records below name our own owner; only common publication and
			// actual current log joins can later authorize their execution.
			_, envelope, _, _, err := prepareBallotCallV8(reader, state, prepared, sources, resolution, selected, principal, number)
			if err != nil {
				return waveCallV8{}, err
			}
			owner, err := readJSON[AssignmentV1](reader, envelope.AssignmentRef)
			if err != nil {
				return waveCallV8{}, err
			}
			owner.StepRef, owner.TaskRef = describedStep, fmt.Sprintf("%s%06d", describedTaskPrefix, number)
			ownerRef, err := putJSON(reader, owner)
			if err != nil {
				return waveCallV8{}, err
			}
			choice, err := readJSON[AssignmentDecisionV1](reader, envelope.AssignmentDecisionRef)
			if err != nil {
				return waveCallV8{}, err
			}
			choice.AssignmentRef = ownerRef
			decisionRef, err := putJSON(reader, choice)
			if err != nil {
				return waveCallV8{}, err
			}
			envelope.AssignmentRef, envelope.AssignmentDecisionRef = ownerRef, decisionRef
			envelope.RequestSuffixParts = append([]request.PartV2(nil), envelope.RequestSuffixParts...)
			envelope.RequestSuffixParts[1].PartRef = "ballot-task:" + owner.TaskRef
			wire, err := json.Marshal(envelope)
			if err != nil {
				return waveCallV8{}, err
			}
			ref, err := reader.PutBlob(wire)
			if err != nil {
				return waveCallV8{}, err
			}
			return binding.call(reader, state, owner, ownerRef, decisionRef, envelope, wire, ref, store.ContentRef{})
		}})
	}
	return recipe, nil
}

func (binding describedWave) call(reader *store.Store, state State, owner AssignmentV1, ownerRef, decisionRef store.ContentRef, envelope request.ExecutorRequestV8, wire []byte, ref, wave store.ContentRef) (waveCallV8, error) {
	var task capturedBallotTaskV8
	if len(envelope.RequestSuffixParts) < 2 || json.Unmarshal(envelope.RequestSuffixParts[1].Content, &task) != nil || task.Limits == nil || task.FindingRefs == nil {
		return waveCallV8{}, errors.New("described captured request lacks task inventory")
	}
	bundle, err := readJSON[BundleBindingV1](reader, state.Configuration.BundleBinding.Content)
	if err != nil {
		return waveCallV8{}, err
	}
	call := stageCall{TaskRef: owner.TaskRef, StageRef: owner.StageRef, Role: owner.RoleID, Target: envelope.Target, ContractType: "test.description-member.v1", ContextRef: envelope.ResponseContract.ModelCallBinding.ContextRef, Contract: envelope.ResponseContract.CanonicalSchema, AssignmentID: owner.AssignmentRef, AssignmentRef: ownerRef, DecisionRef: decisionRef, WaveRef: wave, CompatibleTargetRefs: owner.CompatibleRegistryTargetRefs, ResolvedTargetRef: envelope.ResolvedTargetRef, BundleBinding: bundle, Parse: binding.hooks.parse(ownerRef.BlobRef, task.FindingRefs, *task.Limits)}
	return waveCallV8{call: call, envelope: envelope, wire: wire, requestRef: ref}, nil
}

func (binding describedWave) hydrate(reader *store.Store, state State, row AssignmentState, wave store.ContentRef) (waveCallV8, error) {
	step := stepByRef(&state, describedStep)
	envelope, wire, ref, err := readCapturedFramingRequestV8(reader, row.AssignmentArtifactRef, step.Inputs)
	if err != nil {
		return waveCallV8{}, err
	}
	owner, err := readJSON[AssignmentV1](reader, row.AssignmentArtifactRef)
	if err != nil {
		return waveCallV8{}, err
	}
	return binding.call(reader, state, owner, row.AssignmentArtifactRef, *row.DecisionRef, envelope, wire, ref, wave)
}

func (binding describedWave) hydrateWaveMember(reader *store.Store, state State, position wavePosition, member waveMemberPosition) (waveCallV8, error) {
	return binding.hydrate(reader, state, member.Row, position.WaveRef)
}

func (describedWave) recoveryWaveSchemas(*store.Store, State) (wavePresentationSchemas, error) {
	return framingRecoveryWaveSchemasV8()
}
func (describedWave) recoveryWaveCapacity(_ *store.Store, _ State, p wavePosition) (int, error) {
	if p.Plan == nil || p.Plan.ConfiguredMaxParallelCalls != 2 {
		return 0, errors.New("described recovery lost captured cap2")
	}
	return p.Plan.ConfiguredMaxParallelCalls, nil
}
func (describedWave) prepareWaveSupply(*store.Store, State, assignmentRecoveryFailure, assignmentRecoveryActionV1) (preparedStageSupply, error) {
	return preparedStageSupply{}, errors.New("uncertain described member has no supply witness")
}
func (describedWave) prepareWaveRetry(reader *store.Store, state State, failure assignmentRecoveryFailure, action assignmentRecoveryActionV1, interaction string, answer store.ContentRef, number int, at time.Time) (preparedWaveRetryMember, error) {
	step := stepByRef(&state, describedStep)
	envelope, _, _, err := readCapturedFramingRequestV8(reader, failure.AssignmentContent, step.Inputs)
	if err != nil {
		return preparedWaveRetryMember{}, err
	}
	retry := stageRetryV8{InteractionRef: interaction, Action: action.Action, AnswerRef: answer, PriorRef: failure.AssignmentContent, Prior: failure.Assignment, Target: envelope.Target, TargetRef: envelope.ResolvedTargetRef}
	prepared, err := prepareStageRecoveryRecordsV8(envelope, retry, number, at, strings.TrimSuffix(describedTaskPrefix, "-"), "ballot-task:", 1)
	if err != nil {
		return preparedWaveRetryMember{}, err
	}
	return framingWaveRetryMemberV8(prepared, "described:"), nil
}

func (describedWave) waveResultPartTypes() []string { return nil }
func (describedWave) deriveWaveResult(reader *store.Store, state State) (ArtifactRef, []ArtifactRef, error) {
	refs := []store.ContentRef{}
	for _, row := range state.AssignmentExecution.Assignments {
		owner, err := readJSON[AssignmentV1](reader, row.AssignmentArtifactRef)
		if err != nil {
			return ArtifactRef{}, nil, err
		}
		if owner.StepRef != describedStep || row.SupersededBy != nil {
			continue
		}
		if row.Status != "selected" || row.SelectedValueRef == nil {
			return ArtifactRef{}, nil, errors.New("described aggregate lacks actual selected member")
		}
		if _, err := reader.ReadBlob(*row.SelectedValueRef); err != nil {
			return ArtifactRef{}, nil, err
		}
		refs = append(refs, *row.SelectedValueRef)
	}
	if len(refs) != 3 {
		return ArtifactRef{}, nil, fmt.Errorf("described aggregate has %d selected members", len(refs))
	}
	ref, err := putJSON(reader, map[string]any{"schema": "test.description-result.v1", "semantic_secret": describedSecret, "poison_child": framingRecoveryRecordRef([]byte("poison child deliberately absent")), "members": refs})
	return ArtifactRef{ArtifactType: describedResult, Content: ref}, nil, err
}

type describedTerminal struct{}

func (describedTerminal) locateTerminal(reader *store.Store, state State, log ReducedRunLog) (terminalPosition, error) {
	owner, ok := log.Steps[describedStep]
	if !ok || owner.Result == nil {
		return terminalPosition{}, errors.New("described terminal lacks admitted owner result")
	}
	intent := stageTerminalIntent{Command: "sing", StageRef: "framing", StepRef: describedStep, Response: terminaldomain.TerminalResponse{TerminalResponseSchema: terminaldomain.TerminalResponseSchema, Disposition: "completed", Rationale: "The described operation completed.", AcceptedRiskRefs: []string{}, EvidenceRefs: []terminaldomain.TypedArtifactRef{}}, EventRefs: []store.ContentRef{*owner.Result}}
	return (preparedTerminalBinding{Intent: intent}).locateTerminal(reader, state, log)
}

func describedService(hooks *describedHooks) Service {
	binding := describedWave{hooks: hooks}
	return Service{StageGraph: func(resolution ConfigurationResolutionV8) (StageGraph, error) {
		base, err := builtinReviewCompletionStageGraphV8(resolution)
		if err != nil {
			return StageGraph{}, err
		}
		graph := StageGraph{Entry: base.Entry}
		for _, id := range []string{"review-calls", "review-completion", "review-decision", "review-stop", "framing-input", "framing-input-stop"} {
			d, found := base.operation(id)
			if !found {
				return graph, fmt.Errorf("missing unchanged operation %s", id)
			}
			graph.Operations = append(graph.Operations, d)
		}
		graph.Operations = append(graph.Operations, OperationDescription{ID: "described-wave", StageRef: "framing", StepRef: describedStep, Kind: StepKindWave, Wave: binding, StartInputs: binding}, OperationDescription{ID: "described-terminal", StageRef: "framing", StepRef: describedStep, Kind: StepKindTerminal, Terminal: describedTerminal{}})
		for _, edge := range base.Edges {
			if _, from := graph.operation(edge.From); !from {
				continue
			}
			if _, to := graph.operation(edge.To); to {
				graph.Edges = append(graph.Edges, edge)
			}
		}
		graph.Edges = append(graph.Edges, stageGraphEdge{From: "framing-input", Outcome: "completed", To: "described-wave"}, stageGraphEdge{From: "described-wave", Outcome: "completed", To: "described-terminal"})
		return graph, graph.validateDeclarations()
	}}
}

// RunCoreDescribedOperationCase is a test-only bridge to the unchanged shipped
// handler receiver. It owns no private lifecycle/effect executor.
func RunCoreDescribedOperationCase(t *testing.T, command func(context.Context, []string, io.Writer, io.Writer, Service, string) int, reportWitness func(*testing.T, string, store.ContentRef, []byte, store.ContentRef)) {
	root := t.TempDir()
	held := filepath.Join(root, "held")
	helper := buildFixture(t)
	selected, _ := fixtureSelection(t, root, helper, "review")
	base := selected.Roles[0]
	selected.Roles = nil
	selected.Profile.ReviewChorus.Roles = nil
	selected.Profile.ReviewChorus.RequiredRoles = nil
	selected.Profile.ReviewChorus.MinSuccessfulRoles = 3
	selected.Profile.ReviewChorus.MaxParallelCalls = 2
	for i := 0; i < 3; i++ {
		role := base.Role
		role.RoleID = fmt.Sprintf("described-role-%d", i+1)
		target := fixtureTargetV3(t, "target-"+role.RoleID, "client-"+role.RoleID, helper, []string{"CHORUS_FIXTURE_PARALLEL_DIR=" + held, "CHORUS_FIXTURE_PARALLEL_TASK_PREFIX=" + describedTaskPrefix, "CHORUS_FIXTURE_COOPERATIVE_HOLD=1"}, 60000)
		target.SupportedProjectionRefs = append(fixtureProjectionRefs(), catalog.RawFindingBallotProjectionRef, catalog.ProblemCounselProjectionRef, catalog.SemanticQuestionsProjectionRef)
		role.OrderedTargetAliases = []string{target.TargetRef}
		selected.Roles = append(selected.Roles, catalog.PreparedRole{Role: role, Targets: []catalog.ResolvedTarget{target}})
		selected.Profile.ReviewChorus.Roles = append(selected.Profile.ReviewChorus.Roles, role)
		selected.Profile.ReviewChorus.RequiredRoles = append(selected.Profile.ReviewChorus.RequiredRoles, role.RoleID)
	}
	fixture := newCurrentBallotFixture(t, filepath.Join(root, "storage"), selected, 3, 2)
	hooks := &describedHooks{counts: map[string]int{}}
	service := describedService(hooks)
	type returned struct {
		result     SingResult
		code       int
		diagnostic string
	}
	call := func(ctx context.Context, s Service, args ...string) returned {
		var out, diagnostic bytes.Buffer
		code := command(ctx, args, &out, &diagnostic, s, fixture.Input.ExecutablePath)
		var result SingResult
		_ = json.Unmarshal(bytes.TrimSpace(out.Bytes()), &result)
		return returned{result, code, diagnostic.String()}
	}
	invoke := func(args ...string) SingResult {
		t.Helper()
		r := call(context.Background(), service, args...)
		if r.code != 0 || r.result.Run == nil {
			t.Fatalf("actual described handler %v: %d %+v %s", args, r.code, r.result, r.diagnostic)
		}
		return r.result
	}
	initial := invoke("sing", "--profile", fixture.Input.Selection.ProfileID, "--focus", fixture.Input.Selection.FocusID, "--review-bundle", fixture.Input.Selection.ReviewBundlePath)
	path := *initial.Run
	state := readRunState(t, path)
	if state.ReviewControl.CompletedReviewRef == nil || state.PendingInteraction == nil || stepByRef(&state, "framing_input") == nil {
		t.Fatal("described graph did not preserve factual Review completion and the Framing seam")
	}
	brief, err := readJSON[framingInputBriefV1](mustReader(t, path), state.PendingInteraction.Brief)
	if err != nil {
		t.Fatal(err)
	}
	input := writeStructuredCue(t, root, "input.yaml", state.PendingInteraction.InteractionRef, map[string]any{"response_schema": framingInputResponseV2, "action": "use_presented", "presented_input_ref": brief.Facts.PresentedInputRef})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan returned, 1)
	go func() { done <- call(ctx, service, "cue", path, "--answer", input) }()
	joined := false
	t.Cleanup(func() {
		cancel()
		if !joined {
			select {
			case <-done:
			case <-time.After(15 * time.Second):
				t.Error("described native handler did not join")
			}
		}
	})
	events := func() [][]string {
		wire, err := os.ReadFile(filepath.Join(held, "events"))
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			t.Fatal(err)
		}
		var result [][]string
		for _, line := range strings.Split(strings.TrimSpace(string(wire)), "\n") {
			parts := strings.Fields(line)
			if len(parts) == 4 {
				result = append(result, parts)
			}
		}
		return result
	}
	starts := func() [][]string {
		var result [][]string
		for _, e := range events() {
			if e[0] == "start" {
				result = append(result, e)
			}
		}
		return result
	}
	wait := func(label string, ready func() bool) {
		t.Helper()
		limit := time.Now().Add(20 * time.Second)
		for !ready() {
			select {
			case r := <-done:
				joined = true
				t.Fatalf("%s: handler returned early %d %s", label, r.code, r.diagnostic)
			default:
			}
			if time.Now().After(limit) {
				t.Fatalf("%s deadline; events=%v", label, events())
			}
			time.Sleep(2 * time.Millisecond)
		}
	}
	wait("first full cap2 batch", func() bool { return len(starts()) == 2 })
	first := starts()
	if len(events()) != 2 {
		t.Fatalf("two starts failed to overlap: %v", events())
	}
	release := func(task, role string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(held, "release-"+task+"-"+role), []byte("release\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	release(first[0][1], first[0][2])
	wait("first member published while healthy peer held", func() bool {
		r := mustReader(t, path)
		a, e := ReadReducedRunLogV2(r, path)
		if e != nil || a.FirstUnreadable != nil {
			return false
		}
		for _, row := range a.State.AssignmentExecution.Assignments {
			owner, e := readJSON[AssignmentV1](r, row.AssignmentArtifactRef)
			if e == nil && owner.StepRef == describedStep && owner.RoleID == first[0][2] && row.Status == "selected" {
				return true
			}
		}
		return false
	})
	if len(starts()) != 2 {
		t.Fatal("third escaped original batch quiescence")
	}
	release(first[1][1], first[1][2])
	wait("third after full original batch", func() bool { return len(starts()) == 3 })
	finished, entered := map[string]bool{}, 0
	for _, event := range events() {
		if event[0] == "finish" {
			finished[event[1]+"\x00"+event[2]] = true
		}
		if event[0] == "start" {
			entered++
			if entered == 3 && (!finished[first[0][1]+"\x00"+first[0][2]] || !finished[first[1][1]+"\x00"+first[1][2]]) {
				t.Fatal("native event chronology crossed a still-held first-batch member")
			}
		}
	}
	reader := mustReader(t, path)
	admitted, err := ReadReducedRunLogV2(reader, path)
	if err != nil || admitted.FirstUnreadable != nil {
		t.Fatal(err)
	}
	cut := 0
	for _, e := range admitted.Entries {
		if e.Kind == "attempt_started" && e.StepRef != nil && *e.StepRef == describedStep {
			cut = e.Sequence
		}
	}
	if cut == 0 || hooks.total() != 2 {
		t.Fatalf("native last-start prefix/hook count: cut=%d hooks=%d", cut, hooks.total())
	}
	observe := func(status string) {
		t.Helper()
		trap := Service{StageGraph: func(ConfigurationResolutionV8) (StageGraph, error) {
			return StageGraph{}, errors.New("observer requested demonstration description")
		}}
		var out, diagnostic bytes.Buffer
		if code := command(context.Background(), []string{"listen", "--format", "json", path}, &out, &diagnostic, trap, fixture.Input.ExecutablePath); code != 0 {
			t.Fatalf("description-free LISTEN %s: %d %s", status, code, &diagnostic)
		}
		var view ListenView
		if err := json.Unmarshal(out.Bytes(), &view); err != nil {
			t.Fatal(err)
		}
		found := false
		for _, slot := range view.SlotSummary {
			if slot.StepRef == describedStep && slot.Status == status {
				found = true
			}
		}
		if !found {
			t.Fatalf("generic lifecycle %s absent: %+v", status, view.SlotSummary)
		}
	}
	observe("running")
	cancel()
	select {
	case r := <-done:
		joined = true
		if r.code != 130 {
			t.Fatalf("held cancellation: %d %s", r.code, r.diagnostic)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("held native cancellation did not join")
	}
	if hooks.total() != 2 {
		t.Fatal("cancelled held result entered fresh admission")
	}
	wire, err := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.SplitAfter(wire, []byte{'\n'})
	if err := os.WriteFile(filepath.Join(path, store.RunLogV2Name), bytes.Join(lines[:cut], nil), 0600); err != nil {
		t.Fatal(err)
	}
	hooks.absent.Store(true)
	invoke("sing", "--run", path)
	state = readRunState(t, path)
	admitted, err = ReadReducedRunLogV2(reader, path)
	if err != nil || admitted.FirstUnreadable != nil || state.PendingInteraction == nil {
		t.Fatal("native recorded-start did not reach shared uncertain Recovery", err)
	}
	recovery := admitted.State.Interactions[state.PendingInteraction.InteractionRef].Recovery
	if recovery == nil || len(recovery.Failures) != 1 || len(starts()) != 3 || hooks.total() != 2 {
		t.Fatalf("uncertain member auto-relaunched or peer lost: %+v starts=%d hooks=%d", recovery, len(starts()), hooks.total())
	}
	observe("awaiting_input")
	action := map[string]any{"assignment_ref": recovery.Failures[0].Assignment, "action": "retry_same_target"}
	retry := writeStructuredCue(t, root, "retry.yaml", state.PendingInteraction.InteractionRef, map[string]any{"response_schema": "chorus-review.assignment-recovery-response.v1", "action": "resolve_assignments", "assignment_actions": []any{action}})
	if err := os.WriteFile(filepath.Join(held, "release-all"), []byte("release\n"), 0600); err != nil {
		t.Fatal(err)
	}
	hooks.absent.Store(false)
	completed := invoke("cue", path, "--answer", retry)
	if completed.Status == nil || *completed.Status != "terminal" || len(starts()) != 4 || hooks.total() != 3 {
		t.Fatalf("one authorized descendant/terminal: %+v starts=%d hooks=%d", completed, len(starts()), hooks.total())
	}
	admitted, err = ReadReducedRunLogV2(reader, path)
	if err != nil || admitted.FirstUnreadable != nil {
		t.Fatal(err)
	}
	original, err := readJSON[AssignmentV1](reader, recovery.Failures[0].Assignment)
	if err != nil {
		t.Fatal(err)
	}
	descendants, startsInOwner, selectedPeers := 0, 0, 0
	for _, row := range admitted.State.AssignmentExecution.Assignments {
		assignment, err := readJSON[AssignmentV1](reader, row.AssignmentArtifactRef)
		if err != nil {
			t.Fatal(err)
		}
		if assignment.StepRef != describedStep {
			continue
		}
		if assignment.PredecessorAssignmentRef == nil {
			if row.AssignmentArtifactRef == recovery.Failures[0].Assignment {
				if row.Status != "superseded" || row.SupersededBy == nil {
					t.Fatal("uncertain original lost actual supersession")
				}
			} else if row.Status == "selected" && len(row.AttemptRefs) == 1 {
				selectedPeers++
			}
			continue
		}
		descendants++
		decision, err := readJSON[AssignmentDecisionV1](reader, *row.DecisionRef)
		if err != nil || *assignment.PredecessorAssignmentRef != original.AssignmentRef || assignment.AttemptNumber != original.AttemptNumber+1 || row.Status != "selected" || decision.Source != "operator_cue" || decision.Action != "retry_same_target" || decision.PredecessorAssignmentRef == nil || *decision.PredecessorAssignmentRef != recovery.Failures[0].Assignment || decision.AnswerRef == nil || decision.OperatorInputRef == nil || *decision.AnswerRef != *decision.OperatorInputRef {
			t.Fatal("descendant lost actual accepted retry joins", err)
		}
		calls := 0
		for _, attempt := range admitted.State.Attempts {
			if attempt.Assignment == row.AssignmentArtifactRef {
				calls++
			}
		}
		if calls != 1 {
			t.Fatal("authorized descendant launched more or less than once")
		}
	}
	for _, attempt := range admitted.State.Attempts {
		if attempt.Step == describedStep {
			startsInOwner++
		}
	}
	if descendants != 1 || selectedPeers != 2 || startsInOwner != 4 {
		t.Fatalf("actual native row/start account: descendants=%d retainedPeers=%d starts=%d", descendants, selectedPeers, startsInOwner)
	}
	owner := admitted.State.Steps[describedStep]
	if owner.Result == nil {
		t.Fatal("described result absent")
	}
	selectedRef := *owner.Result
	body, err := reader.ReadBlob(selectedRef)
	if err != nil {
		t.Fatal(err)
	}
	poison := framingRecoveryRecordRef([]byte("poison child deliberately absent"))
	hooks.absent.Store(true)
	observe("completed")
	spy := runCoreObservedReader{Store: reader, reads: map[string]int{}}
	if _, err := renderListenState(spy, stateFromReducedRunLogV2(admitted.State), "live_run", path, filepath.Join(path, store.RunLogV2Name), "json", admitted.State); err != nil || spy.reads[poison.BlobRef] != 0 || spy.reads[selectedRef.BlobRef] == 0 {
		t.Fatal("described LISTEN opaque leaf failure", err)
	}
	reportWitness(t, path, selectedRef, body, poison)
	cut = 0
	for _, e := range admitted.Entries {
		if e.Kind == "artifact_published" && e.StepRef != nil && *e.StepRef == describedStep && e.Facts["artifact_type"] == describedResult {
			cut = e.Sequence - 1
			break
		}
	}
	wire, err = os.ReadFile(filepath.Join(path, store.RunLogV2Name))
	if err != nil || cut < 1 {
		t.Fatal("actual admitted-member completion cut absent", err)
	}
	lines = bytes.SplitAfter(wire, []byte{'\n'})
	if err := os.WriteFile(filepath.Join(path, store.RunLogV2Name), bytes.Join(lines[:cut], nil), 0600); err != nil {
		t.Fatal(err)
	}
	completed = invoke("sing", "--run", path)
	if completed.Status == nil || *completed.Status != "terminal" || hooks.total() != 3 || len(starts()) != 4 {
		t.Fatal("accepted completion re-admitted/relaunched fresh result")
	}
	final, err := ReadReducedRunLogV2(reader, path)
	if err != nil || final.State.Steps[describedStep].Result == nil || *final.State.Steps[describedStep].Result != selectedRef {
		t.Fatal("accepted completion changed exact selected bytes", err)
	}
	got, err := reader.ReadBlob(selectedRef)
	if err != nil || !bytes.Equal(got, body) {
		t.Fatal("admitted bytes were normalized again", err)
	}
	trap := Service{StageGraph: func(ConfigurationResolutionV8) (StageGraph, error) {
		return StageGraph{}, errors.New("closed observer requested description")
	}}
	r := call(context.Background(), trap, "sing", "--run", path)
	if r.code != 0 || r.result.Report == nil || hooks.total() != 3 {
		t.Fatalf("description-free actual attached REPORT: %d %s", r.code, r.diagnostic)
	}
	reportBody, err := os.ReadFile(*r.result.Report)
	if err != nil || !bytes.Contains(reportBody, []byte(selectedRef.BlobRef)) || bytes.Contains(reportBody, []byte(describedSecret)) || bytes.Contains(reportBody, []byte(poison.BlobRef)) {
		t.Fatal("actual REPORT lost selected ref or rendered unfamiliar semantics", err)
	}
	t.Logf("T013_NATIVE_WITNESS cap=2 original_starts=3 descendant_starts=1 fresh_hook_total=%d hook_absent_reopen_completion_observation=true exact_result=%s/%d bytes", hooks.total(), selectedRef.BlobRef, selectedRef.ByteLength)
}
