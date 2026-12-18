package run

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/progress"
	"github.com/wikey/chorus-review/internal/store"
)

func reviewCompletionGraphEdges(t *testing.T, graph StageGraph) map[string]string {
	t.Helper()
	edges := map[string]string{}
	for _, edge := range graph.Edges {
		edges[edge.From+"\x00"+edge.Outcome] = edge.To
	}
	return edges
}

func TestReviewCompletionGraphIdentitySelectsCapturedShape(t *testing.T) {
	for _, resolution := range []ConfigurationResolutionV8{graphTestResolution(0, true, false), graphTestResolution(0, false, false), {EffectiveProfile: EffectiveProfileV8{}}} {
		downstream := resolution.EffectiveProfile.FramingStrategy != ""
		legacy, err := (Service{}).newStageGraph(resolution, "")
		if err != nil {
			t.Fatal(err)
		}
		if _, exists := legacy.operation("review-completion"); exists {
			t.Fatal("legacy captured identity invented a Review completion node")
		}
		if edge, exists := legacy.edge(reviewDecisionOperationDescription().ID, "approve_review"); !exists {
			t.Fatal("legacy captured identity lost its approved successor")
		} else if downstream && edge.To != "framing-input" {
			t.Fatalf("legacy approved successor differs: %q", edge.To)
		} else if !downstream && edge.To != "review-only-completion" {
			t.Fatalf("legacy review-only approved successor differs: %q", edge.To)
		}
		completion, err := (Service{}).newStageGraph(resolution, RunReviewCompletionGraphIdentityV1)
		if err != nil {
			t.Fatal(err)
		}
		if err := completion.validateDeclarations(); err != nil {
			t.Fatal(err)
		}
		if _, exists := completion.operation("review-completion"); !exists {
			t.Fatal("completion identity lacks its Review completion node")
		}
		edges := reviewCompletionGraphEdges(t, completion)
		want := map[string]string{
			"review-calls\x00decision_ready":    "review-decision",
			"review-calls\x00publication_ready": "review-completion",
			"review-completion\x00unresolved":   "review-decision",
			"review-decision\x00adjust_roles":   "review-calls",
			"review-decision\x00stop":           "review-stop",
		}
		for key, target := range want {
			if edges[key] != target {
				t.Fatalf("completion graph edge %q targets %q, want %q", key, edges[key], target)
			}
		}
		if edges["review-decision\x00approve_review"] != "" {
			t.Fatal("completion identity retained the retired approve edge")
		}
		if _, exists := completion.edge("review-completion", "completed"); !exists {
			t.Fatal("completion node lacks its completed successor edge")
		}
		if downstream && edges["review-completion\x00completed"] != "framing-input" {
			t.Fatalf("completion node lacks its Framing successor: %q", edges["review-completion\x00completed"])
		}
		if !downstream && edges["review-completion\x00completed"] != "review-only-completion" {
			t.Fatalf("completion node lacks its Review-only terminal successor: %q", edges["review-completion\x00completed"])
		}
		if _, err := (Service{}).newStageGraph(resolution, "chorus-review.graph.unknown.v1"); err == nil {
			t.Fatal("unknown captured graph identity was accepted")
		}
	}
}

func TestReviewCompletionPredicateReadsAdmittedComposition(t *testing.T) {
	completed := reviewCandidateWire{Composition: reviewCandidateComposition{RequiredRoles: []string{"aria"}, MinSuccessfulRoles: 1, SelectedCount: 2, UnresolvedCount: 0, OmittedCount: 0, Coherent: true, ApprovalReady: true}, RoleBranches: []reviewCandidateRoleBranch{{RoleID: "aria", Source: "provider_attempt"}, {RoleID: "ode", Source: "provider_attempt"}}}
	if !reviewCandidateCompletesReview(completed) {
		t.Fatal("satisfied admitted composition did not complete Review")
	}
	omitted := completed
	omitted.Composition = reviewCandidateComposition{RequiredRoles: []string{"aria"}, MinSuccessfulRoles: 1, SelectedCount: 1, UnresolvedCount: 0, OmittedCount: 1, Coherent: true, ApprovalReady: true}
	omitted.RoleBranches = []reviewCandidateRoleBranch{{RoleID: "aria", Source: "provider_attempt"}, {RoleID: "ode", Source: "omitted"}}
	if !reviewCandidateCompletesReview(omitted) {
		t.Fatal("composition-safe explicit omission did not complete Review")
	}
	unresolvedRequired := completed
	unresolvedRequired.Composition = reviewCandidateComposition{RequiredRoles: []string{"aria", "ode"}, MinSuccessfulRoles: 1, SelectedCount: 1, UnresolvedCount: 1, OmittedCount: 0, Coherent: false, ApprovalReady: false}
	if reviewCandidateCompletesReview(unresolvedRequired) {
		t.Fatal("unresolved required role completed Review")
	}
	unresolvedExtra := completed
	unresolvedExtra.Composition = reviewCandidateComposition{RequiredRoles: []string{"aria"}, MinSuccessfulRoles: 1, SelectedCount: 1, UnresolvedCount: 1, OmittedCount: 0, Coherent: true, ApprovalReady: false}
	if reviewCandidateCompletesReview(unresolvedExtra) {
		t.Fatal("configured-but-not-required unresolved role completed Review")
	}
}

func graph2For(t *testing.T, path string, resolution ConfigurationResolutionV8) StageGraph {
	t.Helper()
	graph, err := (Service{}).newStageGraph(resolution, RunReviewCompletionGraphIdentityV1)
	if err != nil {
		t.Fatal(err)
	}
	return graph
}

// reviewCompletionJourneyFixture creates a genuine Review-only run under the
// S2 capture identity: a cancelled initial Sing admits the captured root and
// leaves the Review wave undispatched. minimum overrides the captured
// minimum-successful count so a cleanly settled wave can still miss the D2
// composition predicate.
func reviewCompletionJourneyFixture(t *testing.T) (string, ConfigurationResolutionV8, currentReviewFixture) {
	t.Helper()
	root := t.TempDir()
	selected, _ := fixtureSelection(t, root, buildFixture(t), "review")
	fixture := newCurrentReviewFixture(t, filepath.Join(root, "storage"), selected)
	pre, cancel := context.WithCancel(context.Background())
	cancel()
	initial, err := (Service{}).Sing(pre, fixture.Input)
	if err != nil || initial.Run == nil || !initial.Interrupted {
		t.Fatalf("genuine pre-launch captured Review: kind=%v interrupted=%t err=%v", initial.Outcome, initial.Interrupted, err)
	}
	path := *initial.Run
	reader := mustReader(t, path)
	admitted, err := ReadReducedRunLogV2(reader, path)
	if err != nil || admitted.FirstUnreadable != nil {
		t.Fatal(err)
	}
	if admitted.State.CapturedGraphIdentity != RunChosenAnswersGraphIdentityV1 {
		t.Fatalf("captured root lost its completion graph identity: %q", admitted.State.CapturedGraphIdentity)
	}
	state := stateFromReducedRunLogV2(admitted.State)
	resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
	if err != nil {
		t.Fatal(err)
	}
	return path, resolution, fixture
}

// executeReviewCompletionGraph drives the genuine stage engine over the run
// with the graph its captured identity selects.
func executeReviewCompletionGraph(t *testing.T, path string) (StageOutcome, error) {
	t.Helper()
	writer, reader, _, dir, err := openRunCustody(path)
	if err != nil {
		return StageOutcome{}, err
	}
	defer writer.Close()
	resolution, err := readJSON[ConfigurationResolutionV8](reader, readRunState(t, path).Configuration.Resolution.Content)
	if err != nil {
		return StageOutcome{}, err
	}
	graph, err := (Service{}).newStageGraph(resolution, RunReviewCompletionGraphIdentityV1)
	if err != nil {
		return StageOutcome{}, err
	}
	return runStageEngine(waveRun{ctx: context.Background(), service: Service{}, writer: writer, reader: reader, runDir: dir, graph: &graph, effects: ordinaryWaveEffects{}, operatorEffects: ordinaryOperatorEffects{}, terminalEffects: ordinaryTerminalEffects{}}, OperationDescription{})
}

// cutReviewCompletionLog truncates the durable run log just before the first
// entry matching the kind, step, and artifact facts.
func cutReviewCompletionLog(t *testing.T, path string, kind, step, artifact string) {
	t.Helper()
	admitted, err := ReadReducedRunLogV2(mustReader(t, path), path)
	if err != nil || admitted.FirstUnreadable != nil {
		t.Fatal(err)
	}
	cut := -1
	for i, entry := range admitted.Entries {
		if entry.Kind != kind || entry.StepRef == nil || *entry.StepRef != step {
			continue
		}
		if artifact != "" && fmt.Sprint(entry.Facts["artifact_type"]) != artifact {
			continue
		}
		cut = i
		break
	}
	if cut < 0 {
		t.Fatalf("cut boundary %s/%s/%s is absent from the actual log", kind, step, artifact)
	}
	wire, err := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.SplitAfter(wire, []byte{'\n'})
	if err := os.WriteFile(filepath.Join(path, store.RunLogV2Name), bytes.Join(lines[:cut], nil), 0600); err != nil {
		t.Fatal(err)
	}
}

func cutReviewCompletionLogAnyStep(t *testing.T, path string, kind string) {
	t.Helper()
	admitted, err := ReadReducedRunLogV2(mustReader(t, path), path)
	if err != nil || admitted.FirstUnreadable != nil {
		t.Fatal(err)
	}
	cut := -1
	for i, entry := range admitted.Entries {
		if entry.Kind == kind {
			cut = i
			break
		}
	}
	if cut < 0 {
		t.Fatalf("cut boundary %s is absent from the actual log", kind)
	}
	wire, err := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.SplitAfter(wire, []byte{'\n'})
	if err := os.WriteFile(filepath.Join(path, store.RunLogV2Name), bytes.Join(lines[:cut], nil), 0600); err != nil {
		t.Fatal(err)
	}
}

func reviewCompletionLog(t *testing.T, path string) AdmittedRunLogV2 {
	t.Helper()
	admitted, err := ReadReducedRunLogV2(mustReader(t, path), path)
	if err != nil || admitted.FirstUnreadable != nil {
		t.Fatalf("reduced run log is unreadable: %v %+v", err, admitted.FirstUnreadable)
	}
	return admitted
}

func TestReviewCompletionJourneyPublishesRecordWithoutOperatorTurn(t *testing.T) {
	path, _, _ := reviewCompletionJourneyFixture(t)
	out, err := executeReviewCompletionGraph(t, path)
	if err != nil || out.Kind != StageTerminal || out.Command != "sing" {
		t.Fatalf("satisfied completion journey outcome=%v command=%v err=%v", out.Kind, out.Command, err)
	}
	admitted := reviewCompletionLog(t, path)
	state := stateFromReducedRunLogV2(admitted.State)
	if state.Run.Status != "terminal" {
		t.Fatalf("completion journey did not reach its terminal: %s", state.Run.Status)
	}
	completion, exists := admitted.State.Steps[reviewCompletionStepRef]
	if !exists || completion.Stage != "review" || completion.Status != "closed" || completion.Outcome != "completed" || completion.Result == nil {
		t.Fatalf("completion step differs from its admitted publication: %+v", completion)
	}
	if state.ReviewControl.CompletedReviewRef == nil || *state.ReviewControl.CompletedReviewRef != *completion.Result {
		t.Fatal("completion record was not bound at its committing event")
	}
	record, err := readJSON[ReviewCompletionRecordV1](mustReader(t, path), *completion.Result)
	if err != nil || record.CompletionSchema != ReviewCompletionArtifactV1 || record.ProcessingOutcome != reviewCompletionProcessingOutcome {
		t.Fatalf("published completion record differs: %+v %v", record, err)
	}
	review, exists := admitted.State.Steps["review"]
	if !exists || review.Status != "open" || len(review.Outputs) < 2 || review.Outputs[0].ArtifactType != "chorus-review.normalized-findings.v1" || review.Outputs[1].ArtifactType != ReviewCandidateArtifactV1 || review.Outputs[1].Content != record.FinalCandidateRef {
		t.Fatalf("admitted candidate material was not published to the settled Review step: outputs=%+v record=%+v reviewstatus=%v exists=%v", review.Outputs, record, review.Status, exists)
	}
	candidate, err := readJSON[reviewCandidateWire](mustReader(t, path), record.FinalCandidateRef)
	if err != nil || !candidate.Composition.ApprovalReady || candidate.Composition.SelectedCount != 1 || candidate.Composition.UnresolvedCount != 0 {
		t.Fatalf("completion record references a non-completing candidate: %+v %v", candidate.Composition, err)
	}
	if candidate.CandidateRef != fmt.Sprintf("review-candidate-%06d", state.Run.NextInteractionNumber) {
		t.Fatalf("candidate numbering differs from admitted interaction numbering: %s", candidate.CandidateRef)
	}
	for _, entry := range admitted.Entries {
		if bytes.Contains([]byte(fmt.Sprint(entry.Facts)), []byte("approve_review")) || entry.Kind == "interaction_requested" {
			t.Fatalf("completion journey recorded an operator turn: kind=%s facts=%v", entry.Kind, entry.Facts)
		}
	}
	if len(admitted.State.Interactions) != 0 || state.PendingInteraction != nil {
		t.Fatal("completion journey presented an interaction")
	}
	// Re-entry is inert: the completed run makes no further progress.
	before := reviewCompletionManagedBytes(t, path)
	again, err := executeReviewCompletionGraph(t, path)
	if err != nil || again.Kind != StageTerminal || !bytes.Equal(before, reviewCompletionManagedBytes(t, path)) {
		t.Fatalf("completed journey re-entry changed the run: kind=%v err=%v", again.Kind, err)
	}
}

func TestProgressReviewClosureNotArtifactAndNotReplayed(t *testing.T) {
	path, _, _ := reviewCompletionJourneyFixture(t)
	base, err := (Service{}).Continue(t.Context(), path)
	if err != nil || base.Status == nil || *base.Status != "terminal" {
		t.Fatalf("did not build the original complete Review: %+v %v", base, err)
	}
	cutReviewCompletionLog(t, path, "stage_finished", reviewCompletionStepRef, "")
	before := reviewCompletionLog(t, path).State
	if owner := before.Steps[reviewCompletionStepRef]; owner.Status != "open" || len(owner.Outputs) != 1 || owner.Outputs[0].ArtifactType != ReviewCompletionArtifactV1 {
		t.Fatalf("test needs a real published record with unfinished closure: %+v", owner)
	}
	fault := fmt.Errorf("synthetic preclosure refusal")
	prior := reviewProgressAppendTestFault
	t.Cleanup(func() { reviewProgressAppendTestFault = prior })
	reviewProgressAppendTestFault = func(e store.RunLogEntryV2) error {
		if e.Kind == "stage_finished" && e.StepRef != nil && *e.StepRef == reviewCompletionStepRef {
			return fault
		}
		return nil
	}
	sink := newReviewProgressCapture()
	if _, err := (Service{}).Continue(attachReviewProgressCapture(t.Context(), sink), path); err == nil || !strings.Contains(err.Error(), fault.Error()) || len(sink.snapshot()) != 0 {
		t.Fatalf("artifact-only prefix announced completion: %v %q", err, sink.snapshot())
	}
	reviewProgressAppendTestFault = prior
	sink = newReviewProgressCapture()
	completed, err := (Service{}).Continue(attachReviewProgressCapture(t.Context(), sink), path)
	if err != nil || completed.AttachedBoundary.Kind != progress.RunComplete || strings.Count(strings.Join(sink.snapshot(), ""), "Review complete · ") != 1 {
		t.Fatalf("repair did not observe newly durable closure exactly once: %+v %v %q", completed, err, sink.snapshot())
	}
	after := reviewCompletionLog(t, path).State
	if owner := after.Steps[reviewCompletionStepRef]; owner.Status != "closed" || !reflect.DeepEqual(owner.Outputs, before.Steps[reviewCompletionStepRef].Outputs) || len(after.Attempts) != len(before.Attempts) {
		t.Fatal("repair did not preserve original evidence and calls")
	}
	sink = newReviewProgressCapture()
	if _, err := (Service{}).Continue(attachReviewProgressCapture(t.Context(), sink), path); err != nil || len(sink.snapshot()) != 0 {
		t.Fatalf("reopened closure replayed a milestone: %v %q", err, sink.snapshot())
	}
}

func reviewCompletionManagedBytes(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestReviewCompletionJourneyRestartsAtEveryPublicationCut(t *testing.T) {
	for _, tc := range []struct {
		name     string
		kind     string
		step     string
		artifact string
	}{
		{"before-candidate-publications", "artifact_published", "review", "chorus-review.normalized-findings.v1"},
		{"before-committing-event", "artifact_published", reviewCompletionStepRef, ReviewCompletionArtifactV1},
		{"before-step-closure", "stage_finished", reviewCompletionStepRef, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path, _, _ := reviewCompletionJourneyFixture(t)
			if _, err := executeReviewCompletionGraph(t, path); err != nil {
				t.Fatal(err)
			}
			whole := reviewCompletionLog(t, path)
			cutReviewCompletionLog(t, path, tc.kind, tc.step, tc.artifact)
			out, err := executeReviewCompletionGraph(t, path)
			if err != nil || out.Kind != StageTerminal {
				t.Fatalf("restart outcome=%v err=%v", out.Kind, err)
			}
			restarted := reviewCompletionLog(t, path)
			if !reflect.DeepEqual(whole.State, restarted.State) {
				t.Fatal("restart recomputation changed the reduced state")
			}
			if restarted.State.Status != "terminal" {
				t.Fatal("restart did not finish the successors")
			}
		})
	}
}

// TestReviewCompletionRoutePurityReadsOnlyTheCapturedIdentity proves no route
// is derived from result references: on one admitted log with the completion
// record committed but the run not yet terminal, the legacy captured identity
// still selects the Review calls while the completion identity walks through
// its committed publication to the Review-only terminal seam.
func TestReviewCompletionRoutePurityReadsOnlyTheCapturedIdentity(t *testing.T) {
	path, _, _ := reviewCompletionJourneyFixture(t)
	if _, err := executeReviewCompletionGraph(t, path); err != nil {
		t.Fatal(err)
	}
	cutReviewCompletionLogAnyStep(t, path, "run_terminal")
	open := reviewCompletionLog(t, path)
	if open.State.Status == "terminal" || open.State.Steps[reviewCompletionStepRef].Status != "closed" {
		t.Fatalf("purity witness lacks its committed open-run shape: status=%s", open.State.Status)
	}
	state := stateFromReducedRunLogV2(open.State)
	resolution, err := readJSON[ConfigurationResolutionV8](mustReader(t, path), state.Configuration.Resolution.Content)
	if err != nil {
		t.Fatal(err)
	}
	legacy, err := (Service{}).newStageGraph(resolution, "")
	if err != nil {
		t.Fatal(err)
	}
	legacySelected, err := selectGraphOperation(legacy, open.State)
	if err != nil || legacySelected.Operation.ID != "review-calls" {
		t.Fatalf("legacy graph derived a route from completion results: %+v %v", legacySelected, err)
	}
	completionSelected, err := selectGraphOperation(graph2For(t, path, resolution), open.State)
	if err != nil || completionSelected.Operation.ID != "review-only-completion" {
		t.Fatalf("completion graph lost its committed route: %+v %v", completionSelected, err)
	}
}

// TestReviewCompletionRoutingDecisionReadsOnlyItsRecordedPosition is the
// focused US1-AC2 decision witness: the completion node's action mapping
// reads no log and no blob, so an unresolved configured composition routes to
// the retained decision surface and a satisfied composition publishes, while
// a committed publication has no further action.
func TestReviewCompletionRoutingDecisionReadsOnlyItsRecordedPosition(t *testing.T) {
	binding := reviewCompletionPublicationBindingV8{}
	unresolved, err := binding.selectCompletionAction(wavePosition{CompletionSatisfied: false})
	if err != nil || unresolved.Kind != waveRouteToDecision {
		t.Fatalf("unresolved composition did not route: %+v %v", unresolved, err)
	}
	satisfied, err := binding.selectCompletionAction(wavePosition{CompletionSatisfied: true})
	if err != nil || satisfied.Kind != wavePublishCompletion {
		t.Fatalf("satisfied composition did not publish: %+v %v", satisfied, err)
	}
	resumed, err := binding.selectCompletionAction(wavePosition{CompletionSatisfied: true, Owner: &StepState{StageRef: "review", Status: "running"}})
	if err != nil || resumed.Kind != wavePublishCompletion {
		t.Fatalf("open publication step lost its resumable progress: %+v %v", resumed, err)
	}
	if _, err := binding.selectCompletionAction(wavePosition{CompletionSatisfied: true, Owner: &StepState{StageRef: "review", Status: "completed"}}); err == nil {
		t.Fatal("committed publication invented a further recorded action")
	}
	if _, err := binding.selectCompletionAction(wavePosition{CompletionSatisfied: false, Owner: &StepState{StageRef: "review", Status: "running"}}); err == nil {
		t.Fatal("contradictory open publication was accepted")
	}
}

// TestReviewCompletionRoutingReplacesTheActionWithTheDecisionSurface drives
// the routing replacement on real admitted operands: on a settled wave whose
// recorded composition is unresolved, the routed Wave action is replaced by
// the retained decision surface's own presentation action before any effect
// applies, so the routing never reaches the Wave effect receiver.
func TestReviewCompletionRoutingReplacesTheActionWithTheDecisionSurface(t *testing.T) {
	path, _, _ := reviewCompletionJourneyFixture(t)
	if _, err := executeReviewCompletionGraph(t, path); err != nil {
		t.Fatal(err)
	}
	cutReviewCompletionLog(t, path, "artifact_published", "review", "chorus-review.normalized-findings.v1")
	writer, reader, _, dir, err := openRunCustody(path)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	admitted := reviewCompletionLog(t, path)
	state := stateFromReducedRunLogV2(admitted.State)
	resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
	if err != nil {
		t.Fatal(err)
	}
	graph := graph2For(t, path, resolution)
	completionOp, exists := graph.operation("review-completion")
	if !exists {
		t.Fatal("completion graph lacks its publication node")
	}
	run := waveRun{ctx: context.Background(), service: Service{}, writer: writer, reader: reader, runDir: dir, graph: &graph, effects: ordinaryWaveEffects{}, operatorEffects: ordinaryOperatorEffects{}, terminalEffects: ordinaryTerminalEffects{}}
	position, err := (reviewCompletionPublicationBindingV8{}).locateWaveOccurrence(reader, state, admitted.State, stageGraphOccurrence{})
	if err != nil {
		t.Fatal(err)
	}
	if !position.CompletionSatisfied || position.Completion == nil {
		t.Fatal("settled fixture lost its satisfied located composition")
	}
	// The recorded position drives the routing: an unresolved settled
	// composition routes without reading any further log or blob.
	position.CompletionSatisfied = false
	decision, err := locateReviewCompletionDecision(run, graph, completionOp, stageGraphOccurrence{}, admitted.State)
	if err != nil {
		t.Fatal(err)
	}
	routed, err := nextGraphAction(graph, admitted.State, stageGraphPosition{Operation: completionOp}, stagePosition{Wave: &position}, nil, decision, nil)
	if err != nil {
		t.Fatal(err)
	}
	if routed.Description.ID != "review-decision" || routed.Action.Operator.Kind != operatorPresent || !routed.SharedCompletion {
		t.Fatalf("unresolved composition lost its retained decision surface: id=%s action=%d shared=%t", routed.Description.ID, routed.Action.Operator.Kind, routed.SharedCompletion)
	}
	if routed.Position.Operator == nil {
		t.Fatal("routed action lost its located decision surface position")
	}
}

// TestReviewCompletionDamagedAdmittedMaterialRefusesPublication restores the
// plan's inventory obligation. Mutation: the settled attempt's structured
// response blob is removed after the wave settled and before the completion
// publications. Reading boundary: the completion node's candidate derivation
// (restoreRoleResultsV8 reading the admitted response). Observed fault: the
// publication is refused with the run remaining under operator authority, and
// replaying the logged events reproduces the same reduced state.
func TestReviewCompletionDamagedAdmittedMaterialRefusesPublication(t *testing.T) {
	path, _, _ := reviewCompletionJourneyFixture(t)
	if _, err := executeReviewCompletionGraph(t, path); err != nil {
		t.Fatal(err)
	}
	cutReviewCompletionLog(t, path, "artifact_published", "review", "chorus-review.normalized-findings.v1")
	reader := mustReader(t, path)
	state := readRunState(t, path)
	review := stepByRef(&state, "review")
	if review == nil || len(review.Attempts) == 0 {
		t.Fatal("settled Review lost its admitted attempt")
	}
	attempt, err := readJSON[reviewAttemptWire](reader, review.Attempts[0].Content)
	if err != nil || attempt.StructuredValueRef == nil {
		t.Fatalf("settled attempt lacks its structured response: %+v %v", attempt, err)
	}
	responsePath, err := reader.BlobPath(*attempt.StructuredValueRef)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(responsePath); err != nil {
		t.Fatal(err)
	}
	before := reviewCompletionManagedBytes(t, path)
	out, err := executeReviewCompletionGraph(t, path)
	if err == nil || out.Kind != StageRefused {
		t.Fatalf("damaged admitted material completed publication: kind=%v err=%v", out.Kind, err)
	}
	if !bytes.Equal(before, reviewCompletionManagedBytes(t, path)) {
		t.Fatal("refused publication changed the durable run log")
	}
	restarted := readRunState(t, path)
	if stepByRef(&restarted, reviewCompletionStepRef) != nil || restarted.ReviewControl.CompletedReviewRef != nil {
		t.Fatalf("refused publication invented a completion: %+v", restarted.ReviewControl)
	}
	// The logged events still reduce to the same state: the damage is a read
	// fault, not recorded progress.
	admitted := reviewCompletionLog(t, path)
	if !reflect.DeepEqual(stateFromReducedRunLogV2(admitted.State).Steps, state.Steps) {
		t.Fatal("replaying the logged events changed the reduced state")
	}
}

// TestReviewCompletionPresentedDecisionSurfaceStaysAnswerable is the IFR-006
// correction witness. Under the completion identity, a presented review-control
// coordinate must walk to the retained decision node, never to the completion
// publication node: the presented surface awaits there, an admitted
// adjust_roles answer re-enters the calls with its answered occurrence so the
// wave re-settles, and an admitted stop closes through the retained decision
// machinery. A fresh S2 run cannot naturally present the retained surface
// (S3 owns that reachability), so this witness drives the walk on a committed
// completion-identity capture whose log carries the presented coordinate.
func TestReviewCompletionPresentedDecisionSurfaceStaysAnswerable(t *testing.T) {
	path, resolution, _ := reviewCompletionJourneyFixture(t)
	graph := graph2For(t, path, resolution)
	presented := []store.ContentRef{
		{BlobRef: "sha256:brief"}, {BlobRef: "sha256:candidate"}, {BlobRef: "sha256:facts"},
	}
	answer := store.ContentRef{BlobRef: "sha256:answer"}
	logWith := func(interaction ReducedLogInteraction, reviewStep *ReducedLogStep) ReducedRunLog {
		log := ReducedRunLog{Status: "running", Interactions: map[string]ReducedLogInteraction{"interaction-000001": interaction}}
		if reviewStep != nil {
			log.Steps = map[string]ReducedLogStep{"review": *reviewStep}
		}
		return log
	}
	presentedInteraction := ReducedLogInteraction{
		Presentation: "review-control",
		Requested:    &recordedInteractionRequest{Sequence: 5, Stage: "review", Step: "review", Refs: presented},
		Open:         true,
	}
	// A presented, unanswered coordinate selects the retained decision
	// surface, which awaits the operator there.
	open, err := selectGraphOperation(graph, logWith(presentedInteraction, nil))
	if err != nil || open.Operation.ID != "review-decision" {
		t.Fatalf("presented coordinate left the retained decision surface: %+v %v", open.Operation.ID, err)
	}
	if open.Operation.Occurrence.Sequence != 5 || open.Operation.Occurrence.InteractionID != "interaction-000001" || open.Operation.Occurrence.Operand != presented[1] {
		t.Fatalf("presented coordinate lost its occurrence: %+v", open.Operation.Occurrence)
	}
	// An admitted adjust_roles answer maps through the retained decision
	// record: the walk re-enters the calls with the answered occurrence so
	// the wave re-settles under the admitted adjustment.
	answered := presentedInteraction
	answered.Open = false
	answered.Answer = &answer
	answered.AnsweredSequence = 7
	answered.Actions = []any{"adjust_roles"}
	adjusted, err := selectGraphOperation(graph, logWith(answered, nil))
	if err != nil || adjusted.Operation.ID != "review-calls" {
		t.Fatalf("admitted adjustment lost its calls re-entry: %+v %v", adjusted.Operation.ID, err)
	}
	if adjusted.Operation.Occurrence.Sequence != 7 || adjusted.Operation.Occurrence.InteractionID != "interaction-000001" || adjusted.Operation.Occurrence.Operand != answer {
		t.Fatalf("admitted adjustment lost its answered occurrence: %+v", adjusted.Operation.Occurrence)
	}
	// An admitted stop answer keeps the retained decision node selected until
	// its machinery closes the owner, and follows the stop terminal once the
	// closure is published.
	stopped := answered
	stopped.Actions = []any{"stop"}
	stoppedReview := ReducedLogStep{Stage: "review", Status: "open"}
	pendingStop, err := selectGraphOperation(graph, logWith(stopped, &stoppedReview))
	if err != nil || pendingStop.Operation.ID != "review-decision" {
		t.Fatalf("admitted stop lost its retained decision machinery: %+v %v", pendingStop.Operation.ID, err)
	}
	result := store.ContentRef{BlobRef: "sha256:stop-result"}
	closedStop := ReducedLogStep{Stage: "review", Status: "closed", Outcome: "stopped", Result: &result, Outputs: []ArtifactRef{{Content: result}}}
	finishedStop, err := selectGraphOperation(graph, logWith(stopped, &closedStop))
	if err != nil || finishedStop.Operation.ID != "review-stop" {
		t.Fatalf("admitted stop lost its stop terminal: %+v %v", finishedStop.Operation.ID, err)
	}
}

// TestReviewCompletionOpenPublicationHandsTheWalkItsCarriedOccurrence
// witnesses the calls record's publication_ready contract: with no presented
// interaction, an interrupted (still open) completion step hands the walk to
// the completion publication node with the occurrence the walk carried, so an
// adjusted publication re-derives its exact adjusted candidate and a clean
// publication its clean one.
func TestReviewCompletionOpenPublicationHandsTheWalkItsCarriedOccurrence(t *testing.T) {
	path, resolution, _ := reviewCompletionJourneyFixture(t)
	graph := graph2For(t, path, resolution)
	open := ReducedRunLog{Status: "running", Steps: map[string]ReducedLogStep{reviewCompletionStepRef: {Stage: "review", Status: "open"}}}
	selected, err := selectGraphOperation(graph, open)
	if err != nil || selected.Operation.ID != "review-completion" {
		t.Fatalf("open publication lost its completion resume: %+v %v", selected.Operation.ID, err)
	}
	if selected.Operation.Occurrence.Sequence != 0 {
		t.Fatalf("clean open publication lost its clean occurrence: %+v", selected.Operation.Occurrence)
	}
	// The same branch must carry an answered adjust occurrence through to the
	// completion node so the restart re-derives the adjusted candidate.
	answer := store.ContentRef{BlobRef: "sha256:answer"}
	adjusted := ReducedRunLog{Status: "running", Steps: map[string]ReducedLogStep{reviewCompletionStepRef: {Stage: "review", Status: "open"}}}
	carried := stageGraphOccurrence{Sequence: 7, InteractionID: "interaction-000001", Operand: answer}
	record, err := (reviewCompletionCallsGraphRecordV8{}).locateGraphRecord(adjusted, carried)
	if err != nil || !record.Completed || record.Outcome != "publication_ready" || record.Next != carried {
		t.Fatalf("open publication lost its carried occurrence: %+v %v", record, err)
	}
}
