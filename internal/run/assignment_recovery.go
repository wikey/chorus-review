package run

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
	"reflect"
	"sort"
	"strings"
)

type stageRetryV8 struct {
	InteractionRef      string
	Action              string
	AnswerRef, PriorRef store.ContentRef
	Prior               AssignmentV1
	Target              catalog.ResolvedTarget
	TargetRef           store.ContentRef
}

type assignmentRecoveryFailure struct {
	Assignment        AssignmentV1
	AssignmentContent store.ContentRef
	Reason            string
	AttemptRefs       []store.ContentRef
	WaveRef           store.ContentRef
	CurrentTarget     string
}
type assignmentRecoveryFactsV1 struct {
	FactsSchema      string                                `json:"facts_schema"`
	InteractionRef   string                                `json:"interaction_ref"`
	WaveRef          string                                `json:"wave_ref"`
	Unresolved       []assignmentRecoveryAssignmentFactsV1 `json:"unresolved_assignment_facts"`
	AvailableActions []string                              `json:"available_actions"`
	StopAvailable    bool                                  `json:"stop_available"`
}
type assignmentRecoveryAssignmentFactsV1 struct {
	AssignmentID         string             `json:"assignment_id"`
	AssignmentRef        store.ContentRef   `json:"assignment_ref"`
	Reason               string             `json:"reason"`
	SourceAttemptRefs    []store.ContentRef `json:"source_attempt_refs"`
	CurrentTargetRef     string             `json:"current_target_ref"`
	CompatibleTargetRefs []string           `json:"compatible_target_refs"`
	AvailableActions     []string           `json:"available_actions"`
}
type assignmentRecoveryResponseV1 struct {
	ResponseSchema    string                       `json:"response_schema" yaml:"response_schema"`
	Action            string                       `json:"action" yaml:"action"`
	AssignmentActions []assignmentRecoveryActionV1 `json:"assignment_actions,omitempty" yaml:"assignment_actions,omitempty"`
}
type assignmentRecoveryActionV1 struct {
	AssignmentRef  store.ContentRef `json:"assignment_ref" yaml:"assignment_ref"`
	Action         string           `json:"action" yaml:"action"`
	TargetRef      string           `json:"target_ref,omitempty" yaml:"target_ref,omitempty"`
	ResponsePath   string           `json:"response_path,omitempty" yaml:"response_path,omitempty"`
	ResponseSHA256 string           `json:"response_sha256,omitempty" yaml:"response_sha256,omitempty"`
	Preparation    string           `json:"preparation,omitempty" yaml:"preparation,omitempty"`
}
type admittedStageOperatorResponse struct {
	Prior                        assignmentRecoveryFailure
	Action                       assignmentRecoveryActionV1
	Exact, Structured, ParseFact []byte
	Parsed                       any
	Admission                    modelCallAdmissionResult
}

func assignmentFailure(reader *store.Store, state *State, result stageResult, reason string) (assignmentRecoveryFailure, error) {
	var current *AssignmentState
	for i := range state.AssignmentExecution.Assignments {
		if state.AssignmentExecution.Assignments[i].AssignmentArtifactRef == result.Attempt.AssignmentRef {
			current = &state.AssignmentExecution.Assignments[i]
			break
		}
	}
	if current == nil {
		return assignmentRecoveryFailure{}, errors.New("unresolved stage attempt has no assignment")
	}
	current.Status = "unresolved"
	current.SelectedValueRef = nil
	current.SelectedTargetRef = ""
	a, err := readJSON[AssignmentV1](reader, current.AssignmentArtifactRef)
	if err != nil {
		return assignmentRecoveryFailure{}, err
	}
	if !recoveryReason[reason] {
		return assignmentRecoveryFailure{}, errors.New("invalid assignment recovery reason")
	}
	return assignmentRecoveryFailure{a, current.AssignmentArtifactRef, reason, append([]store.ContentRef{}, current.AttemptRefs...), result.Attempt.AssignmentWaveRef, result.Attempt.TargetRef}, nil
}

var recoveryReason = map[string]bool{"missing": true, "empty": true, "malformed": true, "invalid": true, "refused": true, "interrupted": true, "fallback_exhausted": true}

func reasonForStageResult(r stageResult, semanticInvalid bool) string {
	if semanticInvalid {
		return "invalid"
	}
	switch r.Attempt.ParseStatus {
	case "malformed":
		return "malformed"
	case "parsed":
		return "invalid"
	case "absent":
		return "missing"
	}
	return "invalid"
}

func (s Service) awaitAssignmentRecovery(command string, writer *store.RunWriter, reader *store.Store, runDir string, warnings []store.Warning, state State, failures []assignmentRecoveryFailure, capturedSchemas ...wavePresentationSchemas) (SingResult, error) {
	if len(failures) == 0 {
		return SingResult{}, errors.New("assignment recovery requires unresolved assignments")
	}
	producer, err := runLogProducerFor(writer, reader, runDir)
	if err != nil {
		return SingResult{}, err
	}
	step := stepByRef(&state, failures[0].Assignment.StepRef)
	if step == nil {
		return SingResult{}, errors.New("assignment recovery step missing")
	}
	interaction := fmt.Sprintf("interaction-%06d", state.Run.NextInteractionNumber)
	waveID := ""
	if wave, err := readJSON[AssignmentWaveV1](reader, failures[0].WaveRef); err == nil {
		waveID = wave.WaveRef
	}
	if waveID == "" {
		return SingResult{}, errors.New("assignment recovery wave missing")
	}
	facts := assignmentRecoveryFactsV1{"chorus-review.assignment-recovery-facts.v1", interaction, waveID, []assignmentRecoveryAssignmentFactsV1{}, []string{"retry_same_target", "operator_supply_response"}, true}
	evidence := []ArtifactRef{}
	sort.SliceStable(failures, func(i, j int) bool {
		return failures[i].Assignment.AssignmentRef < failures[j].Assignment.AssignmentRef
	})
	failureLinks, recoveryWave, err := recoveryFailureLinksForLogV2(writer, reader, runDir, step.StepRef, failures)
	if err != nil {
		return SingResult{}, err
	}
	scoped, err := scopedRecoveryPresentation(producer.state, step.StageRef, step.StepRef, interaction, recoveryWave, failureLinks)
	if err != nil {
		return SingResult{}, err
	}
	if err := producer.restoredCleanupErrorFor(reader, scoped != nil); err != nil {
		return SingResult{}, err
	}
	retry := []map[string]any{}
	choices := []interactionChoice{}
	for i, f := range failures {
		actions := []string{"retry_same_target", "operator_supply_response"}
		if (step.StepRef == "review" || step.StepRef == "framing_ballots" || step.StepRef == "framing_counsel" || step.StepRef == "framing_questions" || step.StepRef == "options_generate" || step.StepRef == "options_evaluate") && len(f.AttemptRefs) == 0 {
			// An interrupted call has no captured response artifact to supply
			// against. Retry/remap and Stop remain available, but do not
			// advertise a response action the captured parser cannot admit.
			actions = []string{"retry_same_target"}
		}
		compatible := f.Assignment.CompatibleRegistryTargetRefs
		if step.StepRef == "review" {
			var err error
			compatible, err = capturedReviewTargets(reader, state, f.Assignment)
			if err != nil {
				return SingResult{}, err
			}
		}
		if scoped != nil {
			selected := scoped.Failures[i]
			if selected.Assignment != f.AssignmentContent || selected.Target != f.CurrentTarget {
				return SingResult{}, errors.New("scoped recovery announcement changed a failed member")
			}
			compatible = selected.CompatibleTargets
			actions = []string{}
			if containsString(selected.Actions, "retry") {
				actions = append(actions, "retry_same_target")
			}
			if containsString(selected.Actions, "supply") {
				actions = append(actions, "operator_supply_response")
			}
		} else {
			for _, target := range compatible {
				if target != f.CurrentTarget {
					actions = append(actions, "dispatch_target")
					break
				}
			}
		}
		facts.Unresolved = append(facts.Unresolved, assignmentRecoveryAssignmentFactsV1{f.Assignment.AssignmentRef, f.AssignmentContent, f.Reason, append([]store.ContentRef{}, f.AttemptRefs...), f.CurrentTarget, append([]string{}, compatible...), actions})
		if containsString(actions, "retry_same_target") {
			item := map[string]any{"assignment_ref": f.AssignmentContent, "action": "retry_same_target"}
			retry = append(retry, item)
			if scoped != nil {
				choices = append(choices, interactionChoice{ChoiceRef: "retry-" + f.Assignment.AssignmentRef, Label: "Retry " + f.Assignment.AssignmentRef + " on its current target", ResponseValue: map[string]any{"response_schema": scopedAssignmentRecoveryResponse, "action": "resolve_assignments", "assignment_actions": []map[string]any{item}}, EvidenceRefs: []ArtifactRef{{AssignmentArtifactV1, f.AssignmentContent}}})
			}
		}
		evidence = append(evidence, ArtifactRef{AssignmentArtifactV1, f.AssignmentContent})
		attemptType := "chorus-review.inference-attempt.v2"
		if step.StageRef == "review" {
			attemptType = ReviewAttemptArtifactV3
		}
		for _, ref := range f.AttemptRefs {
			evidence = append(evidence, ArtifactRef{attemptType, ref})
			if step.StepRef == "framing_ballots" {
				attempt, e := readJSON[inferenceAttemptWire](reader, ref)
				if e != nil {
					return SingResult{}, e
				}
				if attempt.ContextRef == catalog.ContextFramingRawBallot && attempt.ParseFactRef.BlobRef != "" {
					evidence = append(evidence, ArtifactRef{"chorus-review.stage-parse-fact.v1", attempt.ParseFactRef})
				}
			}
		}
	}
	facts.AvailableActions = []string{}
	for _, action := range []string{"retry_same_target", "operator_supply_response", "dispatch_target"} {
		for _, member := range facts.Unresolved {
			if containsString(member.AvailableActions, action) {
				facts.AvailableActions = append(facts.AvailableActions, action)
				break
			}
		}
	}
	review := reviewStep(&state)
	factsSchema := inputRef(*review, "chorus-review.schema.assignment-recovery-facts-v1.schema.json")
	responseSchema := inputRef(*review, "chorus-review.schema.assignment-recovery-response-v1.schema.json")
	if len(capturedSchemas) != 0 {
		if len(capturedSchemas) != 1 || capturedSchemas[0].Facts.BlobRef == "" || capturedSchemas[0].Response.BlobRef == "" {
			return SingResult{}, errors.New("recovery presentation lacks its captured schema coordinates")
		}
		factsSchema, responseSchema = capturedSchemas[0].Facts, capturedSchemas[0].Response
	}
	display, err := capturedPromptContentRef(reader, state, catalog.PromptKindReviewControlDisplay)
	if err != nil {
		return SingResult{}, err
	}
	responseIdentity := "chorus-review.assignment-recovery-response.v1"
	var presentationFacts any = facts
	if scoped == nil {
		choices = append(choices, interactionChoice{ChoiceRef: "retry_all", Label: "Retry every unresolved assignment on its current target", ResponseValue: map[string]any{"response_schema": responseIdentity, "action": "resolve_assignments", "assignment_actions": retry}, EvidenceRefs: evidence})
	} else {
		factsSchema, responseSchema, err = captureScopedRecoverySchemas(reader)
		if err != nil {
			return SingResult{}, err
		}
		responseIdentity = scopedAssignmentRecoveryResponse
		facts.FactsSchema = scopedAssignmentRecoveryFacts
		presentationFacts = scopedAssignmentRecoveryFactsV2{assignmentRecoveryFactsV1: facts, NativeRisks: scoped.NativeRisks, MayOverlap: true, MayIncurCost: true}
	}
	choices = append(choices, interactionChoice{ChoiceRef: "stop", Label: "Stop and preserve evidence", ResponseValue: map[string]any{"response_schema": responseIdentity, "action": "stop"}, EvidenceRefs: []ArtifactRef{}})
	briefRef, path, err := publishGenericBrief(reader, &state, step, "assignment_recovery", presentationFacts, choices, factsSchema, responseSchema, display, evidence)
	if err != nil {
		return SingResult{}, err
	}
	state.Run.Revision++
	at := s.now()()
	// One admitted fact owns the complete recovery presentation, its
	// revision, and its actual brief output.
	if err = validateState(state); err != nil {
		return SingResult{}, err
	}
	requestFacts := map[string]any{"interaction_id": interaction, "revision": state.Run.Revision, "presentation": "recovery", "recovery_schema": sharedRecoveryInteractionSchemaV1, "brief_output_index": len(step.Outputs) - 1, "failures": failureLinks}
	if scoped != nil {
		requestFacts["recovery_schema"] = scoped.RecoverySchema
		requestFacts["native_risk_digest"] = scoped.NativeRiskDigest
	}
	if err = appendAdmittedRunLogV2(writer, reader, runDir, at, "interaction_requested", &step.StageRef, &step.StepRef, []store.ContentRef{briefRef, recoveryWave}, requestFacts); err != nil {
		return SingResult{}, err
	}
	return successfulResult(command, runDir, "awaiting_input", &path, false, warnings), nil
}

func validPreparation(v string) bool { return v == "manual" || v == "local_agent_assisted" }
func reconstructRecoveryCall(reader *store.Store, state State, prepared catalog.Prepared, f assignmentRecoveryFailure, action assignmentRecoveryActionV1, interaction string) (stageCall, error) {
	if len(f.AttemptRefs) == 0 {
		return stageCall{}, errors.New("recovery source attempt missing")
	}
	attempt, err := readJSON[inferenceAttemptWire](reader, f.AttemptRefs[len(f.AttemptRefs)-1])
	if err != nil {
		return stageCall{}, err
	}
	data, err := reader.ReadBlob(attempt.RequestRef)
	if err != nil {
		return stageCall{}, err
	}
	source, decodeErr := request.DecodeExecutorRequest(data)
	if decodeErr != nil {
		return stageCall{}, errors.New("invalid source stage request")
	}
	prompt, input := []byte{}, []byte{}
	for _, part := range source.ReusablePrefixParts {
		if part.PartRef == "stage-prompt" {
			prompt = append([]byte{}, part.Content...)
		}
	}
	for _, part := range source.RequestSuffixParts {
		if strings.HasPrefix(part.PartRef, "stage-input:") {
			input = append([]byte{}, part.Content...)
		}
	}
	if len(prompt) == 0 || len(input) == 0 {
		return stageCall{}, errors.New("source stage request lacks construction parts")
	}
	target, _, ok := capturedTarget(prepared, action.TargetRef)
	if !ok {
		return stageCall{}, errors.New("recovery target is outside captured catalog")
	}
	parse, err := parserForStageArtifact(source.ResponseContract.ArtifactType)
	if err != nil {
		return stageCall{}, err
	}
	contextRef, err := catalog.ModelCallContextFor(prepared.Profile, source.ResponseContract.ArtifactType)
	if err != nil {
		return stageCall{}, err
	}
	promptIdentity := "captured-stage-prompt@" + attempt.RequestRef.BlobRef
	if source.ResponseContract.ModelCallBinding != nil && len(source.ResponseContract.ModelCallBinding.SemanticPromptParts) > 0 {
		contextRef = source.ResponseContract.ModelCallBinding.ContextRef
		promptIdentity = source.ResponseContract.ModelCallBinding.SemanticPromptParts[0].Identity
	}
	var compiled catalog.CompiledPrompt
	for _, candidate := range prepared.Prompts {
		if candidate.Pair == promptIdentity && bytes.Equal(candidate.Bytes, prompt) {
			compiled = candidate
			break
		}
	}
	if compiled.Pair == "" {
		return stageCall{}, errors.New("source stage prompt is outside captured configuration")
	}
	task := f.Assignment.TaskRef + "-recovery-" + interaction
	authority := &stageRecoveryAuthority{InteractionRef: interaction, Action: action.Action, PredecessorAssignmentRef: f.AssignmentContent, PredecessorAssignmentID: f.Assignment.AssignmentRef}
	call := stageCall{TaskRef: task, StageRef: f.Assignment.StageRef, Role: f.Assignment.RoleID, ContractType: source.ResponseContract.ArtifactType, ContextRef: contextRef, Target: target, Prompt: prompt, CompiledPrompt: compiled, Contract: source.ResponseContract.CanonicalSchema, Input: json.RawMessage(input), Parse: parse, Recovery: authority, Fresh: true}
	// Workers consume an isolated semantic snapshot while the controller may
	// publish attempt fields in the live state's shared step slices.
	snapshotBytes, err := json.Marshal(state)
	if err != nil {
		return stageCall{}, err
	}
	var semanticState State
	if err := json.Unmarshal(snapshotBytes, &semanticState); err != nil {
		return stageCall{}, err
	}
	call.Semantic = func(value any) error { return validateStageOperatorSemantic(reader, semanticState, prepared, f, value) }
	return call, nil
}

func legacyFramingRecoveryPrompt(source request.ExecutorRequestV5, promptIdentity string, prompt []byte) bool {
	fromCapturedLineage := source.RequestSchema == request.ExecutorRequestSchemaV6 ||
		(source.RequestSchema == request.ExecutorRequestSchemaV7 && source.FreshInvocation != nil)
	promptSum := sha256.Sum256(prompt)
	return fromCapturedLineage && source.ResponseContract.ArtifactType == catalog.FramingBallotArtifactType &&
		promptIdentity == "framing-ballot@1.0.0" && hex.EncodeToString(promptSum[:]) == "337c640582e89ef2efafd03cc53d9d10ff3dc681e0863a9ba29eeb37fc509c16"
}

func parserForStageArtifact(kind string) (func([]byte) (any, error), error) {
	switch kind {
	case "chorus-review.grouping-response.v1":
		return func(b []byte) (any, error) { return deliberate.Decode[deliberate.GroupingResponse](b) }, nil
	case "chorus-review.framing-ballot-response.v1":
		return func(b []byte) (any, error) { return deliberate.Decode[deliberate.BallotResponse](b) }, nil
	case "chorus-review.option-candidates-response.v1":
		return func(b []byte) (any, error) { return deliberate.Decode[deliberate.CandidateResponse](b) }, nil
	case "chorus-review.option-evaluations-response.v1":
		return func(b []byte) (any, error) { return deliberate.Decode[deliberate.EvaluationResponse](b) }, nil
	}
	return nil, errors.New("unsupported recovery stage contract")
}
func validateStageOperatorSemantic(reader *store.Store, state State, prepared catalog.Prepared, f assignmentRecoveryFailure, value any) error {
	if len(f.AttemptRefs) == 0 {
		return errors.New("source attempt missing")
	}
	attempt, err := readJSON[inferenceAttemptWire](reader, f.AttemptRefs[len(f.AttemptRefs)-1])
	if err != nil {
		return err
	}
	raw, err := reader.ReadBlob(attempt.RequestRef)
	if err != nil {
		return err
	}
	source, decodeErr := request.DecodeExecutorRequest(raw)
	if decodeErr != nil {
		return errors.New("source request invalid")
	}
	inputBytes := []byte{}
	for _, part := range source.RequestSuffixParts {
		if strings.HasPrefix(part.PartRef, "stage-input:") {
			inputBytes = part.Content
		}
	}
	if len(inputBytes) == 0 {
		return errors.New("source request input missing")
	}
	switch typed := value.(type) {
	case deliberate.GroupingResponse:
		normalized, _, e := latestNormalized(reader, state)
		if e != nil {
			return e
		}
		_, e = deliberate.Group(normalized, typed)
		return e
	case deliberate.BallotResponse:
		grouping, _, e := findAcross[deliberate.Grouping](reader, state, "chorus-review.grouping.v1")
		if e != nil {
			return e
		}
		_, e = deliberate.ValidateBallot(typed, f.Assignment.RoleID, grouping.Units, prepared.Profile.FramingChorus.MemberBallotLimits.MaxMajorEffortSelections, prepared.Profile.FramingChorus.MemberBallotLimits.MaxBoundaryAmendments)
		return e
	case deliberate.CandidateResponse:
		var input generationInput
		if json.Unmarshal(inputBytes, &input) != nil {
			return errors.New("generation input invalid")
		}
		members, e := resolvedOptionsRoles(reader, state, prepared.Profile)
		if e != nil {
			return e
		}
		index := -1
		for i, role := range members {
			if role == f.Assignment.RoleID {
				index = i
			}
		}
		if index < 0 {
			return errors.New("generation role unavailable")
		}
		allowed := map[string]bool{}
		for _, ref := range input.SourceRefs {
			allowed[ref] = true
		}
		binding := source.ResponseContract.ModelCallBinding
		if binding == nil {
			return errors.New("captured Option Candidates binding is missing")
		}
		policy, _, _, e := catalog.SemanticPolicyForContext(binding.ContextRef)
		if e != nil {
			return e
		}
		switch binding.ContextRef {
		case catalog.ContextOptionCandidatesImplicit:
			normalized, _, e := latestNormalized(reader, state)
			if e != nil {
				return e
			}
			findings := map[string]bool{}
			for _, finding := range normalized.Findings {
				findings[finding.StableFindingRef] = true
			}
			_, e = deliberate.ValidateImplicitCandidates(typed, input.Group.GroupRef, f.Assignment.RoleID, index, findings, allowed, policy)
		case catalog.ContextOptionCandidatesAssigned:
			_, e = deliberate.ValidateAssignedCandidates(typed, input.Group.GroupRef, f.Assignment.RoleID, index, input.Dimensions, input.AssignedDimensionRef, allowed, policy)
		case catalog.ContextOptionCandidatesGeneral:
			_, e = deliberate.ValidateCandidates(typed, input.Group.GroupRef, f.Assignment.RoleID, index, input.Dimensions, allowed, policy)
		default:
			e = errors.New("captured Option Candidates context is invalid")
		}
		return e
	case deliberate.EvaluationResponse:
		var input evaluationInput
		if json.Unmarshal(inputBytes, &input) != nil {
			return errors.New("evaluation input invalid")
		}
		_, e := deliberate.ValidateEvaluations(typed, input.PeerCandidates)
		return e
	}
	return errors.New("unsupported operator response semantic type")
}
func responseArtifactForTask(task string) string {
	switch {
	case strings.HasPrefix(task, "review-"):
		return "chorus-review.review-response.v1"
	case strings.HasPrefix(task, "framing-grouping"):
		return "chorus-review.grouping-response.v1"
	case strings.HasPrefix(task, "framing-ballot-"):
		return "chorus-review.framing-ballot-response.v1"
	case strings.HasPrefix(task, "options-generate-"):
		return "chorus-review.option-candidates-response.v1"
	case strings.HasPrefix(task, "options-evaluate-"):
		return "chorus-review.option-evaluations-response.v1"
	}
	return ""
}
func stageItemCount(value any) int {
	if questions, ok := value.(deliberate.SemanticQuestionsV1); ok {
		return len(questions.Questions)
	}
	v := reflect.ValueOf(value)
	if v.Kind() == reflect.Struct {
		for _, name := range []string{"Units", "Items", "Problems", "Positions", "Candidates", "Evaluations"} {
			f := v.FieldByName(name)
			if f.IsValid() && f.Kind() == reflect.Slice {
				return f.Len()
			}
		}
	}
	return 0
}

func containsContentRef(values []store.ContentRef, want store.ContentRef) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
