package run

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

// readCounselQuestionContextV8 projects the question context shared by every
// Counsel role: the captured presented questions and the operator's verbatim
// answers, in recorded order with generated role positions removed and no
// answer ever inferred. A disabled Questions stage yields a nil context,
// distinct from the empty context of a completed Questions stage that
// presented no questions. It also returns the recorded ballot-wave reference
// and the question and answer support aliases.
func readCounselQuestionContextV8(reader *store.Store, state State, resolution ConfigurationResolutionV8) (*request.CounselSemanticContext, store.ContentRef, map[string]deliberate.CounselSourceLocation, error) {
	fail := func(err error) (*request.CounselSemanticContext, store.ContentRef, map[string]deliberate.CounselSourceLocation, error) {
		return nil, store.ContentRef{}, nil, err
	}
	step, questions := stepByRef(&state, "framing_counsel"), stepByRef(&state, "framing_questions")
	if step == nil || step.StageRef != "framing" || len(step.Inputs) == 0 {
		return fail(errors.New("Counsel lacks its typed current handoff"))
	}
	waveRef := step.Inputs[0].Content
	if step.Inputs[0].ArtifactType == rawBallotWaveV2Type {
		ballots := stepByRef(&state, "framing_ballots")
		if resolution.EffectiveProfile.QuestionMaxImmediate == nil || *resolution.EffectiveProfile.QuestionMaxImmediate != 0 || questions != nil || ballots == nil || ballots.Status != "completed" {
			return fail(errors.New("disabled Counsel lacks captured zero and its completed raw-ballot owner"))
		}
		root, published := publishedStepOutput(ballots, rawBallotWaveV2Type)
		if !published || root != waveRef {
			return fail(errors.New("disabled Counsel raw-ballot input differs from its current selected publication"))
		}
		return nil, waveRef, nil, nil
	}
	if step.Inputs[0].ArtifactType != semanticQuestionPresentationV1 || questions == nil || questions.Status != "completed" {
		return fail(errors.New("Counsel lacks its closed semantic Questions handoff"))
	}
	presentation, err := readJSON[semanticQuestionPresentationWireV1](reader, waveRef)
	if err != nil {
		return fail(err)
	}
	waveRef = presentation.BallotWaveRef
	// A completed Questions stage that presented no questions has no packet
	// input to record: the empty context is truthful, not a missing packet.
	var packetRef store.ContentRef
	if len(step.Inputs) > 1 && step.Inputs[1].ArtifactType == deliberate.SemanticAnswerPacketV1Schema {
		packetRef = step.Inputs[1].Content
	} else if len(presentation.PresentedQuestionRefs) > 0 {
		return fail(errors.New("Counsel lacks its recorded semantic answer packet"))
	}
	context, aliases, err := counselCapturedQuestionContextV8(reader, presentation, packetRef)
	if err != nil {
		return fail(err)
	}
	return context, waveRef, aliases, nil
}

// counselCapturedQuestionContextV8 projects the shared captured Questions
// view from one recorded presentation and answer-packet root pair: the
// presented questions in recorded order with the operator's verbatim
// answers. The projection reads captured bytes only; question-to-finding
// links aid navigation and never establish answer sufficiency. It is used
// both for role-local task assembly and to snapshot the shared view into
// the recorded Counsel wave, so later presentations never re-read the
// questionnaire or answer packet documents.
func counselCapturedQuestionContextV8(reader *store.Store, presentation semanticQuestionPresentationWireV1, packetRef store.ContentRef) (*request.CounselSemanticContext, map[string]deliberate.CounselSourceLocation, error) {
	fail := func(err error) (*request.CounselSemanticContext, map[string]deliberate.CounselSourceLocation, error) {
		return nil, nil, err
	}
	context := &request.CounselSemanticContext{Questions: []request.CounselSemanticQuestion{}, Answers: []deliberate.SemanticTextAnswer{}}
	aliases := map[string]deliberate.CounselSourceLocation{}
	if len(presentation.PresentedQuestionRefs) == 0 {
		return context, aliases, nil
	}
	questionnaire, err := readJSON[deliberate.SemanticQuestionsV1](reader, presentation.QuestionnaireRef)
	if err != nil {
		return fail(err)
	}
	indices := map[string]int{}
	for i, question := range questionnaire.Questions {
		indices[question.QuestionRef] = i
	}
	for _, ref := range presentation.PresentedQuestionRefs {
		index, found := indices[ref]
		if !found {
			return fail(errors.New("Counsel presented question body is unavailable"))
		}
		q := questionnaire.Questions[index]
		context.Questions = append(context.Questions, request.CounselSemanticQuestion{QuestionRef: q.QuestionRef, Text: q.Text, Premise: q.Premise, AskingNowReason: q.AskingNowReason, FindingRefs: q.FindingRefs, SupportRefs: q.SupportRefs, OfferedOutcomes: q.OfferedOutcomes, Dependencies: q.Dependencies})
		aliases["question:"+ref] = deliberate.CounselSourceLocation{ContentRef: presentation.QuestionnaireRef, Pointer: fmt.Sprintf("/questions/%d", index)}
	}
	packet, err := readJSON[deliberate.SemanticAnswerPacketV1](reader, packetRef)
	if err != nil {
		return fail(err)
	}
	context.Answers = slices.Clone(packet.Answers)
	for i, answer := range packet.Answers {
		aliases["answer:"+answer.QuestionRef] = deliberate.CounselSourceLocation{ContentRef: packetRef, Pointer: fmt.Sprintf("/answers/%d", i)}
	}
	return context, aliases, nil
}

// counselOwnBallotV8 pairs the role-local ballot input with its recorded
// response location for the task's alias inventory.
type counselOwnBallotV8 struct {
	Input       request.SemanticQuestionsBallotInput
	ResponseRef store.ContentRef
}

// readCounselOwnBallotV8 selects the assigned role's own admitted original
// ballot through the recorded role-to-ballot association, never by list
// position or peer judgment. An unavailable own ballot is unavailable
// required input: no peer fallback, omission or summary is supplied.
func readCounselOwnBallotV8(reader *store.Store, waveRef store.ContentRef, roleID string) (counselOwnBallotV8, error) {
	fail := func(err error) (counselOwnBallotV8, error) { return counselOwnBallotV8{}, err }
	wave, err := readJSON[rawBallotWaveV2](reader, waveRef)
	if err != nil {
		return fail(err)
	}
	return selectCounselOwnBallotV8(reader, wave, roleID)
}

// selectCounselOwnBallotV8 matches one role's own ballot within an
// already-read wave, preserving the single-ballot association rules.
func selectCounselOwnBallotV8(reader *store.Store, wave rawBallotWaveV2, roleID string) (counselOwnBallotV8, error) {
	fail := func(err error) (counselOwnBallotV8, error) { return counselOwnBallotV8{}, err }
	own := counselOwnBallotV8{}
	for _, ref := range wave.BallotRefs {
		ballot, err := readJSON[rawFindingBallotV2](reader, ref)
		if err != nil {
			return fail(err)
		}
		if ballot.RoleID != roleID {
			continue
		}
		if own.Input.Alias != "" {
			return fail(errors.New("counsel role has duplicate recorded ballots"))
		}
		response, err := readJSON[deliberate.RawFindingBallotResponse](reader, ballot.ResponseRef)
		if err != nil {
			return fail(err)
		}
		own = counselOwnBallotV8{Input: request.SemanticQuestionsBallotInput{Alias: "ballot:" + ballot.RoleID, RoleRef: ballot.RoleID, BallotRef: ref, Response: response}, ResponseRef: ballot.ResponseRef}
	}
	if own.Input.Alias == "" {
		return fail(errors.New("counsel role lacks its admitted original ballot"))
	}
	return own, nil
}

// counselTaskSharedV8 is the role-independent share of every Counsel task:
// the selected ballot input, the shared question context and the priority
// ceilings, read once per wave so per-role task construction stays bounded
// by the role's own ballot.
type counselTaskSharedV8 struct {
	QuestionContext *request.CounselSemanticContext
	WaveRef         store.ContentRef
	QuestionAliases map[string]deliberate.CounselSourceLocation
	Selected        selectedRawBallotV8
	PriorityLimits  map[string]int
}

// readCounselTaskSharedV8 reads the role-independent inputs once.
func readCounselTaskSharedV8(reader *store.Store, state State, resolution ConfigurationResolutionV8) (counselTaskSharedV8, error) {
	fail := func(err error) (counselTaskSharedV8, error) { return counselTaskSharedV8{}, err }
	context, waveRef, questionAliases, err := readCounselQuestionContextV8(reader, state, resolution)
	if err != nil {
		return fail(err)
	}
	selected, err := readSelectedBallotInputV8(reader, state)
	if err != nil {
		return fail(err)
	}
	return counselTaskSharedV8{QuestionContext: context, WaveRef: waveRef, QuestionAliases: questionAliases, Selected: selected, PriorityLimits: resolution.EffectiveProfile.CounselPriorityLimits}, nil
}

// assembleCounselTaskV8 is pure task assembly: the shared evidence plus one
// role's own ballot, with an alias inventory built only from permitted
// content. Peer ballots and their aliases never enter the task.
func assembleCounselTaskV8(shared counselTaskSharedV8, own counselOwnBallotV8) request.CounselTaskInput {
	task := request.CounselTaskInput{Findings: shared.Selected.Input.Findings, OwnBallot: &own.Input, PriorityLimits: maps.Clone(shared.PriorityLimits), SupportAliases: map[string]deliberate.CounselSourceLocation{}}
	if shared.QuestionContext != nil {
		task.QuestionContext = shared.QuestionContext
	}
	for i, finding := range task.Findings {
		task.SupportAliases["finding:"+finding.Finding.StableFindingRef] = deliberate.CounselSourceLocation{ContentRef: shared.Selected.InputRef, Pointer: fmt.Sprintf("/findings/%d", i)}
	}
	task.SupportAliases[own.Input.Alias] = deliberate.CounselSourceLocation{ContentRef: own.ResponseRef}
	maps.Copy(task.SupportAliases, shared.QuestionAliases)
	return task
}

// readCounselTaskInputV8 builds the assigned role's role-local Counsel task:
// the complete selected findings, that role's own admitted original ballot,
// the shared captured question context, and the captured per-role priority
// ceilings. The alias inventory is built only from permitted content: peer
// ballots and their aliases never enter the task.
func readCounselTaskInputV8(reader *store.Store, state State, resolution ConfigurationResolutionV8, roleID string) (request.CounselTaskInput, error) {
	fail := func(err error) (request.CounselTaskInput, error) { return request.CounselTaskInput{}, err }
	shared, err := readCounselTaskSharedV8(reader, state, resolution)
	if err != nil {
		return fail(err)
	}
	own, err := readCounselOwnBallotV8(reader, shared.WaveRef, roleID)
	if err != nil {
		return fail(err)
	}
	return assembleCounselTaskV8(shared, own), nil
}
