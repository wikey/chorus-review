package run

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/bundle"
	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/progress"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/responsecontract"
	"github.com/wikey/chorus-review/internal/store"
	productschema "github.com/wikey/chorus-review/schemas"
)

const nativeOnwardFixtureRequest057 = "next captured request body"

func TestNativeOnwardPublisher057(t *testing.T) {
	testNativeOnwardPublisher057(t, nil, nil)
}

func TestNativeCatalogOnwardPublisher057(t *testing.T) {
	testNativeOnwardPublisherForMode057(t, true, nil, nil)
}

func testNativeOnwardPublisher057(t *testing.T, pinned *bundle.Session, follow func(string, nativeOnwardScope, string, int64)) {
	t.Helper()
	testNativeOnwardPublisherForMode057(t, false, pinned, follow)
}

func testNativeOnwardPublisherForMode057(t *testing.T, catalogOwner bool, pinned *bundle.Session, follow func(string, nativeOnwardScope, string, int64)) {
	t.Helper()
	w, r, dir, old := nativeAdmissionFixtureWithDisplay057(t, true, pinned)
	if catalogOwner {
		old.catalog = true
		old.assessment = inference.NativeCatalogLaunchAssessment()
	}
	at := time.Unix(33, 0)
	if _, err := emitPreparedNativeAttemptStart(w, r, dir, at, old); err != nil {
		t.Fatal(err)
	}
	if err := appendAdmittedRunLogV2(w, r, dir, at, "process_interrupted", &old.stage, &old.step, []store.ContentRef{}, map[string]string{"step": old.step, "attempt_id": old.attempt, "artifact_capture": "none"}); err != nil {
		t.Fatal(err)
	}
	put := func(body string) store.ContentRef {
		t.Helper()
		ref, err := r.PutBlob([]byte(body))
		if err != nil {
			t.Fatal(err)
		}
		return ref
	}
	desc := OperationDescription{StageRef: "framing", StepRef: "framing_counsel"}
	if err := ensureStageStartedRunLogV2(w, r, dir, at, desc.StageRef, desc.StepRef); err != nil {
		t.Fatal(err)
	}
	p, err := runLogProducerFor(w, r, dir)
	if err != nil {
		t.Fatal(err)
	}
	putWire := func(item any) store.ContentRef {
		t.Helper()
		wire, err := json.Marshal(item)
		if err != nil {
			t.Fatal(err)
		}
		return put(string(wire))
	}
	owner := AssignmentV1{AssignmentRef: "assignment-000002", ConfigurationResolutionRef: p.state.Configuration.Resolution.Content, StageRef: desc.StageRef, StepRef: desc.StepRef, RoleID: "controlled", TaskRef: "onward-task", TargetPolicySource: "approved_downstream_pin"}
	assignment := putWire(owner)
	decision := putWire(AssignmentDecisionV1{AssignmentRef: assignment, Source: "profile_policy", Action: "dispatch_profile_target", SelectedTargetRef: old.target})
	wave := putWire(AssignmentWaveV1{WaveSchema: AssignmentWaveArtifactV1, WaveRef: "wave-2", Mode: "profile_policy", AssignmentRefs: []store.ContentRef{assignment}, PlannedStartOffsets: []plannedStartOffsetV1{{AssignmentRef: assignment}}})
	planBody, err := buildParallelCallPlan(parallelPlanInput{StageRef: desc.StageRef, CallFamilyRef: "wave-2", Mode: "profile_policy", ConfiguredMaxParallelCalls: 1, AssignmentWaveRef: wave}, []parallelCallInput{{TaskRef: owner.TaskRef, AssignmentRef: assignment, PrefixKey: owner.TaskRef}})
	if err != nil {
		t.Fatal(err)
	}
	plan, req := putWire(planBody), put(nativeOnwardFixtureRequest057)
	row := AssignmentState{AssignmentRef: owner.AssignmentRef, AssignmentArtifactRef: assignment, Status: "authorized", DecisionRef: &decision, AttemptRefs: []store.ContentRef{}}
	if err := emitAssignmentRowRunLogV2(w, r, dir, at, 1, row); err != nil {
		t.Fatal(err)
	}
	if err := emitWaveRowRunLogV2(w, r, dir, at, 1, AssignmentWaveState{WaveRef: "wave-2", ArtifactRef: wave, Status: "authorized"}); err != nil {
		t.Fatal(err)
	}
	inputs := []ArtifactRef{{AssignmentArtifactV1, assignment}, {AssignmentDecisionArtifactV1, decision}, {AssignmentWaveArtifactV1, wave}, {ParallelCallPlanArtifactV1, plan}, {request.ExecutorRequestSchemaV8, req}}
	if err := emitAddedStepInputsRunLogV2(w, r, dir, at, desc.StageRef, desc.StepRef, 0, inputs); err != nil {
		t.Fatal(err)
	}
	_, digest, err := nativeRetryRiskSnapshot(p.state)
	if err != nil {
		t.Fatal(err)
	}
	scope := nativeOnwardScope{Stage: desc.StageRef, Step: desc.StepRef, Wave: wave, Plan: plan, Cap: 1, RiskDigest: digest, Members: []nativeOnwardMember{{assignment, req, old.target, old.assessment}}}
	if err := awaitNativeOnwardOverlap(waveRun{writer: w, reader: r, runDir: dir}, p, desc, &scope); err != nil {
		t.Fatal(err)
	}
	prefix, err := ReadReducedRunLogV2(r, dir)
	if err != nil || prefix.FirstUnreadable != nil || prefix.State.PendingInteraction == nil || len(prefix.State.Attempts) != 1 {
		t.Fatalf("published choice did not survive readback: %v %v", err, prefix.FirstUnreadable)
	}
	id := prefix.State.PendingInteraction.InteractionRef
	item := prefix.State.Interactions[id]
	if item.Onward == nil || item.Answer != nil || item.ScopedRetry != nil || item.Onward.Risks[0].Attempt != old.attempt {
		t.Fatalf("published choice changed its uncertainty or granted effects: %+v", item)
	}
	brief, err := readJSON[genericBrief](r, prefix.State.PendingInteraction.Brief)
	if err != nil || brief.Label.Type != nativeOnwardPresentation || len(brief.Choices) != 2 || brief.Target.InteractionRef != id {
		t.Fatalf("invalid captured brief: %+v %v", brief, err)
	}
	rawBrief, err := r.ReadBlob(prefix.State.PendingInteraction.Brief)
	if err != nil {
		t.Fatal(err)
	}
	wantFacts := nativeOnwardFactsSchema
	if catalogOwner {
		wantFacts = nativeOnwardCatalogFactsSchema
	}
	checkInteractionBriefSchema057(t, fixtureInteractionBriefSchema057(t, os.Getenv("CHORUS057_CATALOG_CLI")), rawBrief, wantFacts)
	shape, err := readOperatorResponseSchema(r, brief.FactsSchema)
	if err != nil {
		t.Fatal(err)
	}
	wire, err := json.Marshal(brief.Facts)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := responsecontract.Validate(shape, wire); err != nil {
		t.Fatal(err)
	}
	if catalogOwner {
		var facts nativeOnwardFacts
		if err := json.Unmarshal(wire, &facts); err != nil || facts.FactsSchema != nativeOnwardCatalogFactsSchema || facts.Scope.Members[0].Assessment != inference.NativeCatalogLaunchAssessment() {
			t.Fatal("catalog offer did not retain its distinct unassessed member")
		}
		older, err := productschema.Read("onward-overlap-facts-v1.schema.json")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := responsecontract.Validate(older, wire); err == nil {
			t.Fatal("catalog disclosure was admitted as a historical recipe disclosure")
		}
	}
	answerShape, err := readOperatorResponseSchema(r, brief.ResponseSchema)
	if err != nil {
		t.Fatal(err)
	}
	for _, choice := range brief.Choices {
		wire, err := json.Marshal(choice.ResponseValue)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := responsecontract.Validate(answerShape, wire); err != nil {
			t.Fatal(err)
		}
	}
	attached, err := resultForState("sing", r, dir, stateFromReducedRunLogV2(p.state), nil, false, p.state)
	if err != nil || attached.NativeRecovery == nil || attached.AttachedBoundary.Kind != progress.Waiting || attached.AttachedBoundary.Decision != progress.OnwardOverlap {
		t.Fatalf("attached view omitted the exact native choice: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := ReadNativeRecoveryView(dir)
	if err != nil || !reflect.DeepEqual(reopened, attached.NativeRecovery) {
		t.Fatalf("read-only reopen changed native facts: %#v %v", reopened, err)
	}
	if reopened.Disclosure == nil || !reopened.Disclosure.RiskMatches || reopened.Disclosure.Brief != prefix.State.PendingInteraction.Brief {
		t.Fatalf("projection lost the exact disclosed choice: %#v", reopened)
	}
	var human strings.Builder
	reopened.WriteHuman(&human)
	if !strings.Contains(human.String(), old.attempt) || !strings.Contains(human.String(), "may incur additional provider cost") {
		t.Fatalf("human output hides material facts: %s", human.String())
	}
	checkNativeRecoveryOutputShape057(t, reopened)
	if follow != nil {
		follow(dir, scope, id, item.Revision)
	}
}

func checkNativeRecoveryOutputShape057(t *testing.T, view *NativeRecoveryView) {
	t.Helper()
	wire, err := json.Marshal(view)
	if err != nil {
		t.Fatal(err)
	}
	var previous map[string]any
	for _, name := range []string{"command-result-v2.schema.json", "listen-result-v2.schema.json"} {
		shape, err := productschema.Read(name)
		if err != nil {
			t.Fatal(err)
		}
		var document struct {
			Defs map[string]any `json:"$defs"`
		}
		if err := json.Unmarshal(shape, &document); err != nil {
			t.Fatal(err)
		}
		defs := map[string]any{}
		for _, key := range []string{"nativeRecovery", "nativeRecoveryRef", "nativeRecoveryRisk"} {
			defs[key] = document.Defs[key]
		}
		if previous != nil && !reflect.DeepEqual(previous, defs) {
			t.Fatal("public result forms disagree about the native projection shape")
		}
		previous = defs
		schema, err := json.Marshal(map[string]any{"$schema": "https://json-schema.org/draft/2020-12/schema", "$defs": defs, "$ref": "#/$defs/nativeRecovery"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := responsecontract.Validate(schema, wire); err != nil {
			t.Fatal(err)
		}
	}
}

func TestNativeLogicalSettlementRetainsEarlierRisk057(t *testing.T) {
	w, r, dir, old := nativeAdmissionFixture057(t)
	if _, err := emitPreparedNativeAttemptStart(w, r, dir, time.Unix(33, 0), old); err != nil {
		t.Fatal(err)
	}
	producer, err := runLogProducerFor(w, r, dir)
	if err != nil {
		t.Fatal(err)
	}
	log := cloneReducedLog(producer.state)
	earlier := log.Attempts[old.attempt]
	earlier.Status, earlier.Outcome, earlier.ClosedSequence = "complete", "interrupted", log.LastSequence+1
	log.Attempts[old.attempt] = earlier
	ref := func(label string) store.ContentRef { return framingRecoveryRecordRef([]byte(label)) }
	replacement, wave, value := ref("new assignment"), ref("new wave"), ref("result")
	current := earlier
	start, native := *earlier.start, *earlier.native
	current.Wave, current.Assignment, current.Response, current.nativeProcess = wave, replacement, &value, ref("process")
	start.Attempt, start.Assignment, start.Wave, start.Sequence = "later", replacement, wave, log.LastSequence+2
	native.sequence = start.Sequence
	current.start, current.native, current.Outcome, current.ClosedSequence = &start, &native, "accepted", start.Sequence+1
	binding, ok := nativeScopeBinding(log.RunID, current)
	if !ok {
		t.Fatal("controlled result lacks exact native binding")
	}
	current.nativeScope = &nativeScopedObservation{Binding: binding, NonGroup: "unknown", Trigger: "selected_exit", SampleNS: 1, SupervisionJoined: true}
	if !nativeOrdinaryCoverage(log.RunID, current) {
		t.Fatal("fixture's later result lacks ordinary coverage")
	}
	log.Attempts[start.Attempt] = current
	log.AssignmentWaves[replacement] = wave
	log.AssignmentExecution.Assignments = append(log.AssignmentExecution.Assignments, AssignmentState{AssignmentArtifactRef: replacement, Status: "selected", SelectedValueRef: &value})
	captured := AssignmentWaveV1{AssignmentRefs: []store.ContentRef{replacement}}
	if ready, err := nativeLogicalWaveSettlementReady(log, old.step, wave, captured); err != nil || !ready {
		t.Fatalf("earlier uncertainty blocks already selected wave settlement: %v %v", ready, err)
	}
	if risks, _, err := nativeRetryRiskSnapshot(log); err != nil || len(risks) != 1 || risks[0].Attempt != old.attempt {
		t.Fatalf("new selected result altered earlier risk: %+v %v", risks, err)
	}
	delete(log.Attempts, start.Attempt)
	if ready, err := nativeLogicalWaveSettlementReady(log, old.step, wave, captured); err != nil || ready {
		t.Fatalf("no-launch settlement invented a closed attempt: %v %v", ready, err)
	}
}

func TestNativeTerminalBoundary057(t *testing.T) {
	w, r, dir, old := nativeAdmissionFixture057(t)
	if _, err := emitPreparedNativeAttemptStart(w, r, dir, time.Unix(33, 0), old); err != nil {
		t.Fatal(err)
	}
	p, err := runLogProducerFor(w, r, dir)
	if err != nil {
		t.Fatal(err)
	}
	// Exercise the writer's local decision with a modeled reopened
	// obligation. Closing the result does not cover its physical risk.
	p.restoredCleanup = []restoredCleanupObligation{{native: true, attempt: old.attempt}}
	if err := p.requireNativeNonLaunchBoundary(r); !errors.Is(err, errCleanupCapacityUnestablished) {
		t.Fatalf("incomplete native entry allowed terminal publication: %v", err)
	}
	oldRow := p.state.Attempts[old.attempt]
	oldRow.Status, oldRow.Outcome, oldRow.ClosedSequence = "complete", "interrupted", p.state.LastSequence+1
	p.state.Attempts[old.attempt] = oldRow
	if err := p.requireNativeNonLaunchBoundary(r); err != nil {
		t.Fatalf("closed semantic result could not finish: %v", err)
	}
	if err := p.restoredCleanupError(r); !errors.Is(err, errCleanupCapacityUnestablished) {
		t.Fatalf("terminal boundary rewrote dispatch eligibility: %v", err)
	}
	p.state.PendingAttemptArtifact = old.attempt
	if err := p.requireNativeNonLaunchBoundary(r); !errors.Is(err, errCleanupCapacityUnestablished) {
		t.Fatalf("incomplete result association was treated as terminal: %v", err)
	}
	p.state.PendingAttemptArtifact = ""
	p.restoredCleanup = append(p.restoredCleanup, restoredCleanupObligation{attempt: "legacy", sequence: oldRow.ClosedSequence + 1})
	if err := p.requireNativeNonLaunchBoundary(r); !errors.Is(err, errCleanupCapacityUnestablished) {
		t.Fatalf("native terminal path ignored a legacy obligation: %v", err)
	}
}

func TestNativeOnwardScope057(t *testing.T) {
	w, r, dir, previous := nativeAdmissionFixture057(t)
	if _, err := emitPreparedNativeAttemptStart(w, r, dir, time.Unix(33, 0), previous); err != nil {
		t.Fatal(err)
	}
	producer, err := runLogProducerFor(w, r, dir)
	if err != nil {
		t.Fatal(err)
	}
	// The exact older entry comes from the real reducer. The new wave is a
	// synthetic graph position here, not evidence of a later actor start.
	log := cloneReducedLog(producer.state)
	a := log.Attempts[previous.attempt]
	a.Status, a.Outcome, a.ClosedSequence = "complete", "interrupted", log.LastSequence+1
	log.Attempts[previous.attempt] = a
	ref := func(label string) store.ContentRef { return framingRecoveryRecordRef([]byte(label)) }
	waveRef, planRef := ref("onward wave"), ref("onward plan")
	ready := []store.ContentRef{ref("one"), ref("two")}
	stage, step := "framing", "framing_counsel"
	desc := OperationDescription{ID: "controlled-onward", StageRef: stage, StepRef: step, Kind: StepKindWave}
	plan, err := buildParallelCallPlan(parallelPlanInput{StageRef: stage, CallFamilyRef: "onward-wave", Mode: "profile_policy", ConfiguredMaxParallelCalls: 1, AssignmentWaveRef: waveRef}, []parallelCallInput{{TaskRef: "one", AssignmentRef: ready[0], PrefixKey: "one"}, {TaskRef: "two", AssignmentRef: ready[1], PrefixKey: "two"}})
	if err != nil {
		t.Fatal(err)
	}
	owner := ReducedLogStep{Stage: stage, Status: "open", Started: true, Inputs: []ArtifactRef{{ParallelCallPlanArtifactV1, planRef}, {AssignmentWaveArtifactV1, waveRef}}}
	position := wavePosition{Owner: &StepState{StageRef: stage, StepRef: step, Status: "running"}, WaveRef: waveRef, WaveStatus: "authorized", PlanRef: planRef, Plan: plan, Wave: &AssignmentWaveV1{WaveRef: "onward-wave", AssignmentRefs: ready}}
	members := map[store.ContentRef]nativeOnwardMember{}
	for i, item := range ready {
		decision, req := ref("decision"+item.BlobRef), ref("request"+item.BlobRef)
		row := AssignmentState{Status: "authorized", AssignmentArtifactRef: item, DecisionRef: &decision}
		position.Members = append(position.Members, waveMemberPosition{Row: row, Owner: AssignmentV1{StepRef: step, StageRef: stage, TaskRef: plan.Batches[i].Calls[0].TaskRef}, Request: req})
		log.AssignmentExecution.Assignments = append(log.AssignmentExecution.Assignments, row)
		owner.Inputs = append(owner.Inputs, ArtifactRef{AssignmentArtifactV1, item}, ArtifactRef{request.ExecutorRequestSchemaV8, req})
		members[item] = nativeOnwardMember{item, req, previous.target, previous.assessment}
	}
	log.Steps[step] = owner
	log.AssignmentExecution.Waves = append(log.AssignmentExecution.Waves, AssignmentWaveState{WaveRef: "onward-wave", ArtifactRef: waveRef, Status: "authorized"})
	action, err := selectWaveAction(desc, position, nil)
	if err != nil || action.Kind != waveDispatchCaptured {
		t.Fatalf("no eligible dispatch: %+v %v", action, err)
	}
	scope, err := deriveNativeOnwardScope(log, desc, position, action, members)
	if err != nil || scope == nil || scope.Cap != 1 || len(scope.Members) != 2 || scope.Members[0].Assignment != ready[0] || scope.Members[1].Assignment != ready[1] {
		t.Fatalf("onward scope differs from recorded dispatch: %+v %v", scope, err)
	}
	checkNativeOnwardResponse057(t, scope)
	checkNativeOnwardReduction057(t, log, *scope, previous.attempt, ref("brief"), ref("cue response"))
	for _, label := range []string{"different plan", "fallback", "retry", "missing dependency", "subset", "crossed request", "crossed call", "already entered", "active peer", "no native risk"} {
		t.Run(label, func(t *testing.T) {
			changed, pos, act := cloneReducedLog(log), position, action
			selected := make(map[store.ContentRef]nativeOnwardMember, len(members))
			for key, candidate := range members {
				selected[key] = candidate
			}
			other := *plan
			pos.Plan = &other
			switch label {
			case "different plan":
				pos.PlanRef = ref("alien plan")
			case "fallback":
				other.Mode = "automatic_fallback"
			case "retry":
				other.Mode, other.InteractionRef = "recovery", stringPtr("interaction-000001")
			case "missing dependency":
				pos.Members = nil
			case "subset":
				act.Members = ready[:1]
			case "crossed request":
				first := selected[ready[0]]
				first.Request = selected[ready[1]].Request
				selected[ready[0]] = first
			case "crossed call":
				changed.Calls = append(changed.Calls, ReducedLogCall{Step: step, Target: previous.target, Assignment: ready[0], Wave: waveRef, Request: members[ready[1]].Request})
			case "already entered":
				changed.Attempts["earlier-use"] = ReducedLogAttempt{Assignment: ready[0], Status: "complete"}
			case "active peer":
				changed.Attempts["active"] = ReducedLogAttempt{Status: "running"}
			case "no native risk":
				delete(changed.Attempts, previous.attempt)
			}
			got, _ := deriveNativeOnwardScope(changed, desc, pos, act, selected)
			if got != nil {
				t.Fatalf("invalid onward scope: %+v", got)
			}
		})
	}
}

func checkNativeOnwardReduction057(t *testing.T, log ReducedRunLog, scope nativeOnwardScope, olderAttempt string, brief, response store.ContentRef) {
	t.Helper()
	id := fmt.Sprintf("interaction-%06d", log.NextInteractionNumber)
	rev := log.RunRevision + 1
	entry := func(sequence int, kind string, refs []store.ContentRef, facts map[string]any) store.RunLogEntryV2 {
		t.Helper()
		wire, err := json.Marshal(facts)
		if err != nil {
			t.Fatal(err)
		}
		e, err := store.NewRunLogEntryV2(sequence, time.Unix(40, 0), kind, &scope.Step, &scope.Stage, refs, wire, "")
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	p := cloneReducedLog(log)
	e := entry(p.LastSequence+1, "interaction_requested", []store.ContentRef{brief, scope.Wave, scope.Plan}, map[string]any{
		"interaction_id": id, "revision": rev, "presentation": nativeOnwardPresentation, "brief_output_index": len(p.Steps[scope.Step].Outputs), "onward_scope": scope,
	})
	if err := p.applyEntry(e); err != nil {
		t.Fatal(err)
	}
	computed := p.Interactions[id]
	if computed.Onward == nil || computed.ScopedRetry != nil || len(computed.Onward.Risks) != 1 || computed.Onward.Risks[0].Attempt != olderAttempt || !computed.Open {
		t.Fatalf("onward request was not isolated from retry authority: %+v", computed)
	}
	digest, err := prepareWaveJSON(&scope)
	if err != nil {
		t.Fatal(err)
	}
	build := func(action, digest string) store.RunLogEntryV2 {
		return entry(p.LastSequence+1, "interaction_answered", []store.ContentRef{response}, map[string]any{
			"interaction_id": id, "revision": rev, "actions": []string{action}, "answer_input_index": len(p.Steps[scope.Step].Inputs), "onward_scope_digest": digest,
		})
	}
	stale := cloneReducedLog(p)
	changed := stale.Attempts[olderAttempt]
	changed.Outcome = "different current recorded observation"
	stale.Attempts[olderAttempt] = changed
	if err := stale.applyEntry(build("proceed", digest.Ref.BlobRef)); err == nil || stale.PendingInteraction == nil {
		t.Fatal("stale digest recorded an onward answer")
	}
	if err := p.applyEntry(build("resolve_assignments", digest.Ref.BlobRef)); err == nil || p.PendingInteraction == nil {
		t.Fatal("retry action consumed onward disclosure")
	}
	stopped := cloneReducedLog(p)
	if err := stopped.applyEntry(build("stop", digest.Ref.BlobRef)); err != nil || stopped.Status != "failed" || len(stopped.Attempts) != len(p.Attempts) {
		t.Fatalf("stop did not preserve the recorded attempt set: %v", err)
	}
	if newNativeOnwardGate(p, scope.Step, scope.Wave, scope.Plan) != nil || newNativeOnwardGate(stopped, scope.Step, scope.Wave, scope.Plan) != nil {
		t.Fatal("pending or stopped interaction granted onward authority")
	}
	if err := p.applyEntry(build("proceed", digest.Ref.BlobRef)); err != nil || p.PendingInteraction != nil || len(p.Attempts) != len(log.Attempts) || p.Interactions[id].Answer == nil {
		t.Fatalf("onward answer did not close exactly its pending interaction: %v", err)
	}
	checkNativeOnwardGate057(t, p, scope, olderAttempt)
}

func checkNativeOnwardGate057(t *testing.T, log ReducedRunLog, scope nativeOnwardScope, olderAttempt string) {
	t.Helper()
	if newNativeOnwardGate(log, scope.Step, scope.Wave, framingRecoveryRecordRef([]byte("foreign plan"))) != nil {
		t.Fatal("admitted choice extended to a different plan")
	}
	gate := newNativeOnwardGate(log, scope.Step, scope.Wave, scope.Plan)
	if gate == nil {
		t.Fatal("exact proceeded choice did not bind its wave")
	}
	first := scope.Members[0]
	entry := preparedNativeAttemptStart{stage: scope.Stage, step: scope.Step, wave: scope.Wave, request: first.Request, assignment: first.Assignment, target: first.Target, onward: gate}
	if gate.checkEntry(log, entry, first.Assessment) == nil {
		t.Fatal("onward entry skipped the recorded call")
	}
	for _, member := range scope.Members {
		log.Calls = append(log.Calls, ReducedLogCall{Step: scope.Step, Wave: scope.Wave, Assignment: member.Assignment, Request: member.Request, Target: member.Target})
		log.AssignmentWaves[member.Assignment] = scope.Wave
	}
	if err := gate.checkEntry(log, entry, first.Assessment); err != nil {
		t.Fatal(err)
	}
	changed := first.Assessment
	changed.RecipeID = "changed recipe"
	if gate.checkEntry(log, entry, changed) == nil {
		t.Fatal("changed recipe gained launch entry")
	}
	started := log.Attempts[olderAttempt]
	start, native := *started.start, *started.native
	start.Attempt, start.Sequence, start.Assignment, start.Wave = "first onward", log.LastSequence+1, first.Assignment, scope.Wave
	native.sequence = start.Sequence
	started.start, started.native, started.Status, started.Outcome = &start, &native, "running", ""
	started.Step, started.Wave, started.Assignment, started.Request, started.Target = scope.Step, scope.Wave, first.Assignment, &first.Request, first.Target
	log.Attempts[start.Attempt] = started
	gate.supervised[start.Attempt] = start.Sequence
	second := scope.Members[1]
	next := preparedNativeAttemptStart{stage: scope.Stage, step: scope.Step, wave: scope.Wave, request: second.Request, assignment: second.Assignment, target: second.Target, onward: gate}
	if err := gate.checkEntry(log, next, second.Assessment); err != nil {
		t.Fatalf("current writer lost exact supervised peer: %v", err)
	}
	if gate.checkEntry(log, entry, first.Assessment) == nil {
		t.Fatal("previously entered onward position replayed")
	}
	reopened := newNativeOnwardGate(log, scope.Step, scope.Wave, scope.Plan)
	if reopened.checkEntry(log, next, second.Assessment) == nil {
		t.Fatal("restored writer borrowed prior live supervision")
	}
}

func checkNativeOnwardResponse057(t *testing.T, offered *nativeOnwardScope) {
	t.Helper()
	blob, err := prepareWaveJSON(offered)
	if err != nil {
		t.Fatal(err)
	}
	shape, err := productschema.Read("onward-overlap-response-v1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	answer := nativeOnwardResponse{nativeOnwardResponseSchema, "proceed", 5, blob.Ref.BlobRef}
	wire, err := json.Marshal(answer)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := responsecontract.Validate(shape, wire); err != nil {
		t.Fatal(err)
	}
	if _, err := responsecontract.Validate(shape, append(wire[:len(wire)-1], []byte(`,"target":"foreign"}`)...)); err == nil {
		t.Fatal("onward response schema accepted retargeting")
	}
	for _, label := range []string{"exact", "wrong revision", "other mode", "missing scope", "changed risk", "changed recipe", "other wave", "stop"} {
		t.Run(label, func(t *testing.T) {
			probe := answer
			changed := *offered
			changed.Members = append([]nativeOnwardMember(nil), offered.Members...)
			current := &changed
			switch label {
			case "wrong revision":
				probe.Revision++
			case "other mode":
				probe.ResponseSchema, probe.Action = scopedAssignmentRecoveryResponse, "resolve_assignments"
			case "missing scope":
				current = nil
			case "changed risk":
				changed.RiskDigest = framingRecoveryRecordRef([]byte("changed risk")).BlobRef
			case "changed recipe":
				changed.Members[0].Assessment.RecipeID = "a different assessed recipe"
			case "other wave":
				changed.Wave = framingRecoveryRecordRef([]byte("foreign wave"))
			case "stop":
				probe.Action, current = "stop", nil
			}
			if err := validateNativeOnwardResponse(probe, 5, offered, current); (err == nil) != (label == "exact" || label == "stop") {
				t.Fatalf("incorrect onward answer admission: %v", err)
			}
		})
	}
}
