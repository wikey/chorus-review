package run

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

// The US1 boundary set: each Counsel request is constructed from the assigned
// role's own admitted ballot, the selected findings, the captured sources and
// the actual Questions handoff, with peer bodies, substitute summaries and
// generated role-position records excluded.

// Test055CounselQuestionContext witnesses the shared question context (E-03):
// presented questions and verbatim operator answers in recorded order, no
// generated role positions, and the disabled Questions stage kept distinct
// from a completed stage that presented no questions.
func Test055CounselQuestionContext(t *testing.T) {
	// Completed Questions with a custom, qualified answer whose leading and
	// trailing whitespace and Unicode content must survive verbatim.
	const answer = "  Correct the first premise rather than force a choice.\nΩ "
	_, path, state := questionNativeToGeneration051(t, "contrasto", false)
	brief := questionAnswerBrief051(t, path)
	if len(brief.Facts.PresentedQuestionRefs) == 0 {
		t.Fatal("expected a presented question")
	}
	result, err := questionNativeCue051(t, path, state.PendingInteraction.InteractionRef, questionAnswerResponse051(brief, answer))
	if err != nil || result.Outcome == "failed" {
		t.Fatalf("Cue: %+v %v", result, err)
	}
	state = readRunState(t, path)
	reader := mustReader(t, path)
	resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
	if err != nil {
		t.Fatal(err)
	}
	context, waveRef, aliases, err := readCounselQuestionContextV8(reader, state, resolution)
	if err != nil || context == nil {
		t.Fatalf("shared question context unavailable: %v", err)
	}
	if len(context.Questions) != len(brief.Facts.PresentedQuestionRefs) || len(context.Answers) != len(brief.Facts.PresentedQuestionRefs) {
		t.Fatalf("presented question or answer count changed: %+v", context)
	}
	for i, ref := range brief.Facts.PresentedQuestionRefs {
		if context.Questions[i].QuestionRef != ref {
			t.Fatalf("presented order changed: %+v", context.Questions)
		}
		questionRaw, e := json.Marshal(context.Questions[i])
		if e != nil {
			t.Fatal(e)
		}
		if bytes.Contains(questionRaw, []byte(`"role_positions"`)) {
			t.Fatal("generated role positions entered the Counsel evidence")
		}
		if location := aliases["question:"+ref]; location.ContentRef != brief.Facts.QuestionnaireRef || location.Pointer != "/questions/0" {
			t.Fatalf("question alias lost its captured location: %+v", location)
		}
		if location := aliases["answer:"+ref]; location.Pointer != "/answers/0" {
			t.Fatalf("answer alias lost its captured location: %+v", location)
		}
	}
	if context.Answers[0].Text != answer || context.Answers[0].QuestionRef != brief.Facts.PresentedQuestionRefs[0] {
		t.Fatalf("operator answer was not preserved verbatim: %+q", context.Answers[0].Text)
	}
	for _, outcome := range context.Questions[0].OfferedOutcomes {
		if outcome.Stance == answer || outcome.OutcomeRef == answer {
			t.Fatal("answer was reconstructed from an offered outcome")
		}
	}
	if waveRef.BlobRef == "" {
		t.Fatal("question context lost its recorded ballot-wave reference")
	}
	// A completed Questions stage that presented no questions yields an empty
	// context, not the nil context of a disabled stage.
	empty := state
	empty.Steps = slices.Clone(state.Steps)
	step := stepByRef(&empty, "framing_counsel")
	presentation, e := readJSON[semanticQuestionPresentationWireV1](reader, step.Inputs[0].Content)
	if e != nil {
		t.Fatal(e)
	}
	presentation.PresentedQuestionRefs = nil
	ref, e := putJSON(reader, presentation)
	if e != nil {
		t.Fatal(e)
	}
	step.Inputs = slices.Clone(step.Inputs)
	step.Inputs[0].Content = ref
	emptyContext, _, emptyAliases, e := readCounselQuestionContextV8(reader, empty, resolution)
	if e != nil || emptyContext == nil || len(emptyContext.Questions) != 0 || len(emptyContext.Answers) != 0 || len(emptyAliases) != 0 {
		t.Fatalf("completed-empty handoff lost its empty-context meaning: %+v %v", emptyContext, e)
	}
	// A disabled Questions stage yields no context at all.
	_, zeroPath, zeroState := questionNativeToGeneration051(t, "aria", true)
	zeroReader := mustReader(t, zeroPath)
	zeroResolution, e := readJSON[ConfigurationResolutionV8](zeroReader, zeroState.Configuration.Resolution.Content)
	if e != nil {
		t.Fatal(e)
	}
	zeroContext, zeroWave, zeroAliases, e := readCounselQuestionContextV8(zeroReader, zeroState, zeroResolution)
	if e != nil || zeroContext != nil || zeroAliases != nil || zeroWave.BlobRef == "" {
		t.Fatalf("disabled Questions did not stay absent rather than empty: %+v %v", zeroContext, e)
	}
}

// Test055CounselOwnBallot witnesses own-ballot selection (E-04): with the
// admitted shared context fixed, a peer's ballot body can be changed or made
// unavailable without altering another role's task, while changing a role's
// own body changes only that role's task.
func Test055CounselOwnBallot(t *testing.T) {
	path, state, resolution := counselSemanticState051(t, "contrasto", false)
	reader := mustReader(t, path)
	roles := counselWaveRoles051(t, reader, state)
	if len(roles) != 3 {
		t.Fatalf("expected the three-role fixture roster: %v", roles)
	}
	baseline := map[string]request.CounselTaskInput{}
	for _, role := range roles {
		task, err := readCounselTaskInputV8(reader, state, resolution, role)
		if err != nil {
			t.Fatal(err)
		}
		baseline[role] = task
	}
	step := stepByRef(&state, "framing_counsel")
	presentation, err := readJSON[semanticQuestionPresentationWireV1](reader, step.Inputs[0].Content)
	if err != nil {
		t.Fatal(err)
	}
	wave, err := readJSON[rawBallotWaveV2](reader, presentation.BallotWaveRef)
	if err != nil {
		t.Fatal(err)
	}
	// Copy the wave with the first role's own ballot response changed; every
	// other ballot byte stays identical.
	changed, err := readJSON[deliberate.RawFindingBallotResponse](reader, wave.BallotRefs[0])
	if err != nil {
		t.Fatal(err)
	}
	changed.Judgments = append(slices.Clone(changed.Judgments), deliberate.RawFindingJudgment{FindingRef: "f1", Disposition: "blocker", Rationale: "changed recorded own rationale"})
	changedRef, err := putJSON(reader, changed)
	if err != nil {
		t.Fatal(err)
	}
	ownBallot, err := readJSON[rawFindingBallotV2](reader, wave.BallotRefs[0])
	if err != nil {
		t.Fatal(err)
	}
	ownBallot.ResponseRef = changedRef
	ownRef, err := putJSON(reader, ownBallot)
	if err != nil {
		t.Fatal(err)
	}
	copiedWave := wave
	copiedWave.BallotRefs = slices.Clone(wave.BallotRefs)
	copiedWave.BallotRefs[0] = ownRef
	copiedRef, err := putJSON(reader, copiedWave)
	if err != nil {
		t.Fatal(err)
	}
	copied := state
	copied.Steps = slices.Clone(state.Steps)
	copiedPresentation := presentation
	copiedPresentation.BallotWaveRef = copiedRef
	presentationRef, err := putJSON(reader, copiedPresentation)
	if err != nil {
		t.Fatal(err)
	}
	stepByRef(&copied, "framing_counsel").Inputs = slices.Clone(step.Inputs)
	stepByRef(&copied, "framing_counsel").Inputs[0].Content = presentationRef
	changedBallot, err := readJSON[rawFindingBallotV2](reader, wave.BallotRefs[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, role := range roles {
		task, err := readCounselTaskInputV8(reader, copied, resolution, role)
		if err != nil {
			t.Fatal(err)
		}
		if role == changedBallot.RoleID {
			if len(task.OwnBallot.Response.Judgments) == 0 || task.OwnBallot.Response.Judgments[len(task.OwnBallot.Response.Judgments)-1].Rationale != "changed recorded own rationale" || !reflect.DeepEqual(task.OwnBallot.Response, changed) || task.OwnBallot.BallotRef != ownRef {
				t.Fatalf("own body change did not reach its own task: %+v", task.OwnBallot)
			}
		} else if !reflect.DeepEqual(task, baseline[role]) {
			t.Fatalf("peer body change altered %s's task", role)
		}
	}
	// Making a role's own response body unavailable must not force any other
	// role's task to read it, while the owning role reports unavailable
	// required input. Because the fixture's identical scripted responses share
	// one content-addressed blob, the victim's row is first pointed at a fresh
	// response body; removing that body then perturbs only the victim.
	victim := roles[1]
	victimRowRef, victimRef := store.ContentRef{}, store.ContentRef{}
	for _, ref := range wave.BallotRefs {
		ballot, err := readJSON[rawFindingBallotV2](reader, ref)
		if err != nil {
			t.Fatal(err)
		}
		if ballot.RoleID == victim {
			victimRowRef, victimRef = ref, ballot.ResponseRef
			break
		}
	}
	if victimRef.BlobRef == "" {
		t.Fatalf("roster role %s has no recorded ballot", victim)
	}
	freshRef, err := putJSON(reader, deliberate.RawFindingBallotResponse{Judgments: []deliberate.RawFindingJudgment{{FindingRef: "f1", Disposition: "blocker", Rationale: "victim-only recorded rationale"}}})
	if err != nil {
		t.Fatal(err)
	}
	victimRow, err := readJSON[rawFindingBallotV2](reader, victimRowRef)
	if err != nil {
		t.Fatal(err)
	}
	victimRow.ResponseRef = freshRef
	freshRowRef, err := putJSON(reader, victimRow)
	if err != nil {
		t.Fatal(err)
	}
	unavailableWave := wave
	unavailableWave.BallotRefs = slices.Clone(wave.BallotRefs)
	for i, ref := range unavailableWave.BallotRefs {
		if ref == victimRowRef {
			unavailableWave.BallotRefs[i] = freshRowRef
		}
	}
	unavailableRef, err := putJSON(reader, unavailableWave)
	if err != nil {
		t.Fatal(err)
	}
	unavailable := state
	unavailable.Steps = slices.Clone(state.Steps)
	unavailablePresentation := presentation
	unavailablePresentation.BallotWaveRef = unavailableRef
	unavailablePresentationRef, err := putJSON(reader, unavailablePresentation)
	if err != nil {
		t.Fatal(err)
	}
	stepByRef(&unavailable, "framing_counsel").Inputs = slices.Clone(step.Inputs)
	stepByRef(&unavailable, "framing_counsel").Inputs[0].Content = unavailablePresentationRef
	questionAnswerRemove051(t, reader, freshRef)
	for _, role := range roles {
		task, err := readCounselTaskInputV8(reader, unavailable, resolution, role)
		if role == victim {
			if err == nil {
				t.Fatal("unavailable own ballot was silently admitted")
			}
			continue
		}
		if err != nil {
			t.Fatalf("peer unavailability failed %s's task: %v", role, err)
		}
		if !reflect.DeepEqual(task, baseline[role]) {
			t.Fatalf("peer unavailability altered %s's task", role)
		}
	}
}

// Test055CounselActualRequests inspects the constructed requests and the wave
// recipe (E-05): role-local tasks and aliases with no peer bodies or generated
// positions, single-role and no-question handoffs, member construction that
// never depends on a peer, captured capacity, and a construction fault that
// returns before any publication.
func Test055CounselActualRequests(t *testing.T) {
	for _, variant := range []struct {
		profile string
		roles   int
		zero    bool
	}{{"contrasto", 3, false}, {"aria", 1, false}, {"aria", 1, true}} {
		name := variant.profile
		if variant.zero {
			name += "-zero"
		}
		t.Run(name, func(t *testing.T) {
			path, state, resolution := counselSemanticState051(t, variant.profile, variant.zero)
			reader := mustReader(t, path)
			selected, err := readSelectedBallotInputV8(reader, state)
			if err != nil {
				t.Fatal(err)
			}
			prepared, sources, err := readFramingConstructionInputsV8(reader, state, resolution)
			if err != nil {
				t.Fatal(err)
			}
			roles, err := readBallotRoleAuthoritiesV8(reader, state, prepared, resolution)
			if err != nil || len(roles) != variant.roles {
				t.Fatalf("roster changed: %d %v", len(roles), err)
			}
			seen := map[string]bool{}
			for _, role := range roles {
				task, err := readCounselTaskInputV8(reader, state, resolution, role.Role.RoleID)
				if err != nil {
					t.Fatal(err)
				}
				call, err := prepareCounselCallV8(reader, state, resolution, prepared, sources, selected, task, role, state.AssignmentExecution.NextAssignmentNumber)
				if err != nil {
					t.Fatal(err)
				}
				envelope := call.envelope
				raw := envelope.RequestSuffixParts[1].Content
				if envelope.RoleID != role.Role.RoleID || task.OwnBallot == nil || task.OwnBallot.RoleRef != envelope.RoleID {
					t.Fatal("request lost its role-local attribution")
				}
				if bytes.Contains(raw, []byte(`"ballots"`)) || bytes.Contains(raw, []byte(`"role_positions"`)) {
					t.Fatalf("peer bodies or generated positions entered the task: %s", raw)
				}
				ballotAliases := 0
				for alias := range task.SupportAliases {
					if strings.HasPrefix(alias, "ballot:") {
						ballotAliases++
					}
				}
				if ballotAliases != 1 {
					t.Fatalf("task carries %d ballot aliases, want only its own", ballotAliases)
				}
				if len(task.Findings) != len(selected.Input.Findings) {
					t.Fatal("task lost selected findings")
				}
				if len(envelope.Sources) != len(selected.Sources)+1 {
					t.Fatal("task lost captured sources")
				}
				if variant.zero && task.QuestionContext != nil || !variant.zero && task.QuestionContext == nil {
					t.Fatal("question-context presence changed for this handoff")
				}
				seen[role.Role.RoleID] = true
			}
			if len(seen) != variant.roles {
				t.Fatal("requests were not constructed per role")
			}
			// The wave recipe carries the captured capacity, and each member
			// constructs alone: no member's Build reads another member.
			recipe, err := counselRecordedBindingV8{}.initialWave(reader, state)
			if err != nil {
				t.Fatal(err)
			}
			if recipe.Capacity != *resolution.EffectiveProfile.FramingMaxParallelCalls || len(recipe.Members) != variant.roles {
				t.Fatalf("recipe capacity or roster changed: %d %d", recipe.Capacity, len(recipe.Members))
			}
			for i := range recipe.Members {
				call, err := recipe.Members[i].Build(state.AssignmentExecution.NextAssignmentNumber+i, nil)
				if err != nil {
					t.Fatalf("member %d cannot construct alone: %v", i, err)
				}
				taskRaw := call.envelope.RequestSuffixParts[1].Content
				if bytes.Contains(taskRaw, []byte(`"ballots"`)) || bytes.Contains(taskRaw, []byte(`"role_positions"`)) {
					t.Fatalf("recipe member %d lost role locality: %s", i, taskRaw)
				}
			}
			// A construction fault — an own ballot whose response body became
			// unavailable — returns before any wave or plan publication: the
			// recorded state is unchanged, and no blob-free rollback is
			// required of earlier member construction.
			step := stepByRef(&state, "framing_counsel")
			var faultPresentation semanticQuestionPresentationWireV1
			waveRef := step.Inputs[0].Content
			if !variant.zero {
				if faultPresentation, err = readJSON[semanticQuestionPresentationWireV1](reader, waveRef); err != nil {
					t.Fatal(err)
				}
				waveRef = faultPresentation.BallotWaveRef
			}
			faultWave, err := readJSON[rawBallotWaveV2](reader, waveRef)
			if err != nil {
				t.Fatal(err)
			}
			faultBallot, err := readJSON[rawFindingBallotV2](reader, faultWave.BallotRefs[0])
			if err != nil {
				t.Fatal(err)
			}
			questionAnswerRemove051(t, reader, faultBallot.ResponseRef)
			before, _ := json.Marshal(state)
			if _, err := (counselRecordedBindingV8{}).initialWave(reader, state); err == nil {
				t.Fatal("construction fault was concealed")
			}
			after := readRunState(t, path)
			afterRaw, _ := json.Marshal(after)
			if string(before) != string(afterRaw) {
				t.Fatal("fault construction published state")
			}
		})
	}
}

// Test055CounselBallotConsumerSeparation witnesses that role-local Counsel
// input does not narrow the other captured ballot consumers: the Questions
// generation task and the recorded questionnaire still retain every ballot
// with its original role attribution.
func Test055CounselBallotConsumerSeparation(t *testing.T) {
	path, state, resolution := counselSemanticState051(t, "contrasto", false)
	reader := mustReader(t, path)
	roles := counselWaveRoles051(t, reader, state)
	// The Questions generation task retains the complete ballot set.
	questions := stepByRef(&state, "framing_questions")
	if questions == nil || questions.Status != "completed" {
		t.Fatal("expected a completed Questions stage")
	}
	questionState := state
	questionState.Steps = slices.Clone(state.Steps)
	questionState.PendingInteraction = nil
	stepByRef(&questionState, "framing_questions").Status = "running"
	operands, err := readSemanticQuestionOperandsV8(reader, questionState)
	if err != nil {
		t.Fatal(err)
	}
	if len(operands.task.Ballots) != len(roles) {
		t.Fatalf("Questions task lost complete ballots: %d", len(operands.task.Ballots))
	}
	questionBallots := map[string]bool{}
	for _, ballot := range operands.task.Ballots {
		questionBallots[ballot.RoleRef] = true
	}
	for _, role := range roles {
		if !questionBallots[role] {
			t.Fatalf("Questions task lost role %s's ballot", role)
		}
	}
	// The recorded questionnaire keeps every ballot's generated position with
	// its role attribution, while Counsel tasks carry only their own ballot.
	step := stepByRef(&state, "framing_counsel")
	presentation, err := readJSON[semanticQuestionPresentationWireV1](reader, step.Inputs[0].Content)
	if err != nil {
		t.Fatal(err)
	}
	questionnaire, err := readJSON[deliberate.SemanticQuestionsV1](reader, presentation.QuestionnaireRef)
	if err != nil {
		t.Fatal(err)
	}
	positions := map[string]bool{}
	for _, question := range questionnaire.Questions {
		for _, position := range question.RolePositions {
			positions[position.RoleRef] = true
		}
	}
	for _, role := range roles {
		if !positions[role] {
			t.Fatalf("questionnaire lost role %s's original ballot position", role)
		}
		task, err := readCounselTaskInputV8(reader, state, resolution, role)
		if err != nil {
			t.Fatal(err)
		}
		taskRaw, _ := json.Marshal(task)
		if bytes.Contains(taskRaw, []byte(`"role_positions"`)) || task.OwnBallot == nil || task.OwnBallot.RoleRef != role {
			t.Fatalf("Counsel task for %s is not role-local: %s", role, taskRaw)
		}
		for _, ballot := range operands.task.Ballots {
			if ballot.RoleRef == role {
				continue
			}
			if _, ok := task.SupportAliases[ballot.Alias]; ok {
				t.Fatalf("Counsel task for %s leaked peer alias %s", role, ballot.Alias)
			}
		}
	}
}

// Test055CounselRecoveryRoleLocal witnesses captured recovery (E-07): an
// authorized retry or remap of one failed Counsel member re-addresses only
// that member's ordinary attempt identity; the captured role-local task
// content, aliases and response contract are reused as recorded, with no
// rebuild from ambient ballots or sources.
func Test055CounselRecoveryRoleLocal(t *testing.T) {
	path, state, resolution := counselSemanticState051(t, "contrasto", false)
	reader := mustReader(t, path)
	selected, err := readSelectedBallotInputV8(reader, state)
	if err != nil {
		t.Fatal(err)
	}
	prepared, sources, err := readFramingConstructionInputsV8(reader, state, resolution)
	if err != nil {
		t.Fatal(err)
	}
	roles, err := readBallotRoleAuthoritiesV8(reader, state, prepared, resolution)
	if err != nil || len(roles) != 3 {
		t.Fatalf("roster changed: %v", err)
	}
	failed, kept := roles[0], roles[1:]
	task, err := readCounselTaskInputV8(reader, state, resolution, failed.Role.RoleID)
	if err != nil {
		t.Fatal(err)
	}
	call, err := prepareCounselCallV8(reader, state, resolution, prepared, sources, selected, task, failed, 42)
	if err != nil {
		t.Fatal(err)
	}
	envelope := call.envelope
	taskRaw := envelope.RequestSuffixParts[1].Content
	var decoded request.CounselTaskInput
	if err := json.Unmarshal(taskRaw, &decoded); err != nil || decoded.OwnBallot == nil {
		t.Fatalf("captured retry operand lost its role-local task: %v", err)
	}
	prior := AssignmentV1{AssignmentSchema: AssignmentArtifactV1, AssignmentRef: "assignment-000042", StageRef: "framing", StepRef: "framing_counsel", TaskRef: "framing-counsel-000042", RoleID: failed.Role.RoleID, AttemptNumber: 1, CompatibleRegistryTargetRefs: []string{"current", "alternate"}}
	answerRef := framingRecoveryRecordRef([]byte("authorized answer"))
	for _, action := range []string{"retry_same_target", "dispatch_target"} {
		t.Run(action, func(t *testing.T) {
			target := envelope.Target
			targetRef := envelope.ResolvedTargetRef
			if action == "dispatch_target" {
				target.TargetRef = "alternate"
			}
			recovery := stageRetryV8{InteractionRef: "interaction-000003", Action: action, AnswerRef: answerRef, PriorRef: framingRecoveryRecordRef([]byte("prior")), Prior: prior, Target: target, TargetRef: targetRef}
			records, err := prepareFramingRecoveryRecordsV8(envelope, recovery, 77, time.Unix(123, 456).UTC())
			if err != nil {
				t.Fatal(err)
			}
			// Ordinary identity changes only; the captured role-local task
			// bytes, aliases and contract are reused verbatim.
			if !bytes.Equal(records.Envelope.RequestSuffixParts[1].Content, taskRaw) || records.Envelope.RequestSuffixParts[1].PartRef != "counsel-task:framing-counsel-000077" {
				t.Fatal("retry rebuilt or changed the captured task meaning")
			}
			if !reflect.DeepEqual(records.Envelope.ResponseContract, envelope.ResponseContract) {
				t.Fatal("retry changed the captured response contract")
			}
			if action == "retry_same_target" && (!reflect.DeepEqual(records.Envelope.Target, envelope.Target) || records.Envelope.ResolvedTargetRef != envelope.ResolvedTargetRef) {
				t.Fatal("same-target retry changed the captured target")
			}
			if action == "dispatch_target" && records.Envelope.Target.TargetRef != "alternate" {
				t.Fatal("remap lost its newly selected target")
			}
			// The remapped records hydrate through the same captured consumer
			// that demands the recorded role-local ballot task.
			hydrated, err := hydratePreparedCounselRecoveryV8(reader, state.Configuration.BundleBinding.Content, store.ContentRef{}, records)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(hydrated.envelope.RequestSuffixParts[1].Content, taskRaw) || !bytes.Contains(hydrated.envelope.RequestSuffixParts[1].Content, []byte(`"own_ballot"`)) || bytes.Contains(hydrated.envelope.RequestSuffixParts[1].Content, []byte(`"ballots"`)) {
				t.Fatal("hydrated recovery lost role locality")
			}
		})
	}
	// Successful peers are neither relaunched nor re-admitted by one member's
	// recovery: the preparation is private to the failed member's captured
	// operands and touches no peer envelope.
	for _, peer := range kept {
		if peer.Role.RoleID == failed.Role.RoleID {
			t.Fatal("roster repeated a role")
		}
	}
	before, _ := json.Marshal(envelope)
	after, _ := json.Marshal(call.envelope)
	if !bytes.Equal(before, after) {
		t.Fatal("recovery preparation mutated the captured operand in place")
	}
}
