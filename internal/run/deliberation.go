package run

import (
	"context"
	"errors"
	"fmt"
	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/normalize"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
	"sort"
)

type stageCall struct {
	TaskRef, StageRef, Role, ContractType string
	ContextRef                            string
	Target                                catalog.ResolvedTarget
	Prompt, Contract                      []byte
	CompiledPrompt                        catalog.CompiledPrompt
	Input                                 any
	Parse                                 func([]byte) (any, error)
	Semantic                              func(any) error
	BundleBinding                         BundleBindingV1
	ManagedAdapterPath                    string
	AssignmentID                          string
	AssignmentRef, DecisionRef, WaveRef   store.ContentRef
	CompatibleTargetRefs                  []string
	ResolvedTargetRef, ResolvedClientRef  store.ContentRef
	Recovery                              *stageRecoveryAuthority
	Fresh, LegacyFramingPrompt            bool
	progressProblem                       string // typed UnitRef from the admitted Options task
}
type stageResult struct {
	Review                              *attemptResult                      `json:"-"`
	Cleanup                             inference.CleanupObservation        `json:"-"`
	CleanupDone                         <-chan inference.CleanupObservation `json:"-"`
	TaskRef                             string
	Value                               any
	Admission                           ModelCallAdmissionV1
	Attempt                             inferenceAttemptWire
	Ref                                 store.ContentRef
	Parts                               []ArtifactRef
	Err                                 error
	ClientStarted, Skipped, Interrupted bool
	RunOutcome                          string // original process outcome for v2 attempt diagnostic
}
type stageRecoveryAuthority struct {
	InteractionRef, Action                                string
	AnswerRef, OperatorInputRef, PredecessorAssignmentRef store.ContentRef
	PredecessorAssignmentID                               string
	// Review adjustment can explicitly dispatch to the existing target too.
	TargetChanged bool
}

type inferenceAttemptWire struct {
	AttemptSchema            string                        `json:"attempt_schema"`
	AttemptRef               string                        `json:"attempt_ref"`
	TaskRef                  string                        `json:"task_ref"`
	StageRef                 string                        `json:"stage_ref"`
	Role                     string                        `json:"role"`
	TargetRef                string                        `json:"target_ref"`
	RequestRef               store.ContentRef              `json:"request_ref"`
	ResponseContractRef      store.ContentRef              `json:"response_contract_ref"`
	AssignmentRef            store.ContentRef              `json:"assignment_ref"`
	AssignmentDecisionRef    store.ContentRef              `json:"assignment_decision_ref"`
	AssignmentWaveRef        store.ContentRef              `json:"assignment_wave_ref"`
	RoutingSource            string                        `json:"routing_source"`
	ProcessObservationRef    *store.ContentRef             `json:"process_observation_ref,omitempty"`
	WrapperObservationRef    *store.ContentRef             `json:"wrapper_observation_ref,omitempty"`
	ProviderContentRef       *store.ContentRef             `json:"provider_content_ref,omitempty"`
	StructuredValueRef       *store.ContentRef             `json:"structured_value_ref,omitempty"`
	BindingRef               string                        `json:"binding_ref,omitempty"`
	ContextRef               string                        `json:"context_ref,omitempty"`
	SemanticPromptRef        string                        `json:"semantic_prompt_ref,omitempty"`
	CanonicalDecoderRef      string                        `json:"canonical_decoder_ref,omitempty"`
	SemanticValidatorRef     string                        `json:"semantic_validator_ref,omitempty"`
	SemanticPolicyRef        string                        `json:"semantic_policy_ref,omitempty"`
	SemanticPolicyContentRef *store.ContentRef             `json:"semantic_policy_content_ref,omitempty"`
	AdmissionFactRef         *store.ContentRef             `json:"admission_fact_ref,omitempty"`
	ExecutorKind             string                        `json:"executor_kind,omitempty"`
	ProjectionRef            string                        `json:"projection_ref,omitempty"`
	GenerationSchemaSHA256   string                        `json:"generation_schema_sha256,omitempty"`
	GenerationContractRef    *store.ContentRef             `json:"generation_contract_ref,omitempty"`
	GenerationEnforcement    string                        `json:"generation_enforcement,omitempty"`
	GenerationTransformation *generationTransformationWire `json:"generation_transformation,omitempty"`
	ExecutorGenerationSHA256 string                        `json:"executor_generation_schema_sha256,omitempty"`
	ExecutorGenerationRef    *store.ContentRef             `json:"executor_generation_contract_ref,omitempty"`
	StrictApplied            *bool                         `json:"strict_applied,omitempty"`
	SchemaSHA256             string                        `json:"schema_sha256,omitempty"`
	ToolChoiceMode           string                        `json:"tool_choice_mode,omitempty"`
	ExecutionSource          string                        `json:"execution_source"`
	CachePublication         string                        `json:"cache_publication,omitempty"`
	CacheRecordRef           *store.ContentRef             `json:"cache_record_ref,omitempty"`
	CacheProducingEvidence   []ArtifactRef                 `json:"cache_producing_evidence,omitempty"`
	Availability             string                        `json:"availability"`
	ParseStatus              string                        `json:"parse_status"`
	ParseFactRef             store.ContentRef              `json:"parse_fact_ref"`
}
type genericBrief struct {
	InteractionSchema string `json:"interaction_schema"`
	Label             struct {
		Type   string `json:"type"`
		Number int    `json:"number"`
	} `json:"label"`
	Target struct {
		InteractionRef string `json:"interaction_ref"`
	} `json:"target"`
	StageRef       string              `json:"stage_ref"`
	FactsSchema    store.ContentRef    `json:"facts_schema"`
	Facts          any                 `json:"facts"`
	Choices        []interactionChoice `json:"choices"`
	ResponseSchema store.ContentRef    `json:"response_schema"`
	EvidenceRefs   []ArtifactRef       `json:"evidence_refs"`
	DisplayPrompt  store.ContentRef    `json:"display_prompt"`
}
type groupingInput struct {
	Findings []map[string]any `json:"findings"`
}
type ballotInput struct {
	Role   string               `json:"role"`
	Units  []deliberate.Unit    `json:"units"`
	Limits catalog.BallotLimits `json:"limits"`
}
type generationInput struct {
	Group                deliberate.FrameGroup   `json:"group"`
	Dimensions           []deliberate.Dimension  `json:"dimensions"`
	AssignedDimensionRef string                  `json:"assigned_dimension_ref,omitempty"`
	Constraints          []deliberate.Constraint `json:"constraints"`
	SourceRefs           []string                `json:"source_refs"`
	Sources              []request.Source        `json:"sources"`
	MaxCandidates        int                     `json:"max_candidates"`
}
type evaluationInput struct {
	Group          deliberate.FrameGroup   `json:"group"`
	Constraints    []deliberate.Constraint `json:"constraints"`
	SourceRefs     []string                `json:"source_refs"`
	Sources        []request.Source        `json:"sources"`
	PeerCandidates []deliberate.Candidate  `json:"peer_candidates"`
	Criteria       []string                `json:"criteria"`
}

// stageRecoveryAnswerTransition names the answer and exact step-input delta
// committed together with a newly authorized downstream recovery wave.
type stageRecoveryAnswerTransition struct {
	InteractionRef string
	AnswerRef      store.ContentRef
	Supplies       []AcceptedRecoverySupply
	ScopedRetry    *acceptedScopedRetry
	FirstInput     int
	Inputs         []ArtifactRef
}

type stageOutputTransition struct {
	First   int
	Outputs []ArtifactRef
}

type stageCallPublication struct {
	RecoveryAnswer  *stageRecoveryAnswerTransition
	OutputDelta     *stageOutputTransition
	ExecutionBefore *AssignmentExecutionState
}

var parallelPublicationFault func(string) error

func (s Service) publishStageAttempt(writer *store.RunWriter, reader *store.Store, runDir string, state *State, step *StepState, r stageResult) (store.ContentRef, error) {
	ref, err := putJSON(reader, r.Attempt)
	if err != nil {
		return ref, err
	}
	step.Attempts = append(step.Attempts, ArtifactRef{"chorus-review.inference-attempt.v2", ref})
	executionBefore := captureExecutionBeforeMutation(state.AssignmentExecution)
	for i := range state.AssignmentExecution.Assignments {
		assignment := &state.AssignmentExecution.Assignments[i]
		if assignment.AssignmentArtifactRef == r.Attempt.AssignmentRef {
			assignment.AttemptRefs = append(assignment.AttemptRefs, ref)
			assignment.Status = "unresolved"
			if r.Admission.Outcome == "accepted" && r.Attempt.StructuredValueRef != nil {
				assignment.Status, assignment.SelectedValueRef, assignment.SelectedTargetRef = "selected", r.Attempt.StructuredValueRef, r.Attempt.TargetRef
			}
		}
	}
	step.Attempts = append(step.Attempts, r.Parts...)
	// Main attempt associations follow precommitted assignment/plan order even
	// in an intermediate publication; auxiliary observations retain chronology.
	ranks := map[store.ContentRef]int{}
	for i, assignment := range state.AssignmentExecution.Assignments {
		ranks[assignment.AssignmentArtifactRef] = i
	}
	parents, positions := []ArtifactRef{}, []int{}
	parentRanks := map[store.ContentRef]int{}
	for i, item := range step.Attempts {
		if item.ArtifactType != "chorus-review.inference-attempt.v2" {
			continue
		}
		attempt, e := readJSON[inferenceAttemptWire](reader, item.Content)
		if e != nil {
			return ref, e
		}
		rank, ok := ranks[attempt.AssignmentRef]
		if !ok {
			return ref, errors.New("attempt has no captured assignment position")
		}
		parents, positions = append(parents, item), append(positions, i)
		parentRanks[item.Content] = rank
	}
	sort.SliceStable(parents, func(i, j int) bool { return parentRanks[parents[i].Content] < parentRanks[parents[j].Content] })
	for i, position := range positions {
		step.Attempts[position] = parents[i]
	}
	kind, outcome, refs := "attempt_finished", r.Attempt.ParseStatus, []store.ContentRef{ref}
	if r.Interrupted {
		fact, e := putJSON(reader, map[string]any{"interruption_fact_schema": "chorus-review.stage-interruption-fact.v1", "task_ref": r.TaskRef, "process_observed": r.Attempt.ProcessObservationRef != nil})
		if e != nil {
			return ref, e
		}
		step.Diagnostics = append(step.Diagnostics, ArtifactRef{"chorus-review.stage-interruption-fact.v1", fact})
		kind, outcome, refs = "process_interrupted", "incomplete", append(refs, fact)
	}
	state.Run.Revision++
	if parallelPublicationFault != nil {
		if err := parallelPublicationFault(r.TaskRef); err != nil {
			return ref, err
		}
	}
	at := s.now()()
	if err = publish(writer, *state, at, store.Event{Kind: kind, StageRef: &step.StageRef, StepRef: &step.StepRef, SubjectRef: &r.TaskRef, Outcome: &outcome, Refs: refs, Facts: map[string]any{"revision": state.Run.Revision, "role": r.Attempt.Role}}); err != nil {
		return ref, err
	}
	if step.StepRef == "framing_questions" && state.Configuration.Resolution.ArtifactType == ConfigurationResolutionArtifactV8 {
		if err := emitExecutionMutationRunLogV2(writer, reader, runDir, at, executionBefore, state.AssignmentExecution); err != nil {
			return ref, err
		}
		if semanticQuestionAttemptPublicationFault != nil {
			if err := semanticQuestionAttemptPublicationFault("rooted"); err != nil {
				return ref, err
			}
		}
		return ref, completeSemanticQuestionAttemptCaptureV8(writer, reader, runDir, at, r)
	}
	assignmentIndex, err := assignmentIndexAtAttempt(state.AssignmentExecution.Assignments, r.Attempt.AssignmentRef)
	if err != nil {
		return ref, err
	}
	artifacts := append([]ArtifactRef{{"chorus-review.inference-attempt.v2", ref}}, r.Parts...)
	if r.Interrupted {
		id, idErr := runningAttemptLogID(writer, reader, runDir, step.StepRef, r.Attempt.AttemptRef)
		if idErr != nil {
			return ref, idErr
		}
		if err := emitReviewProcessInterruptedRunLogV2(writer, reader, runDir, at, step.StepRef, r.Attempt.AttemptRef, true); err != nil {
			return ref, err
		}
		if err := emitAttemptArtifactsRunLogV2(writer, reader, runDir, at, step.StageRef, step.StepRef, id, assignmentIndex, artifacts); err != nil {
			return ref, err
		}
		return ref, emitExecutionMutationRunLogV2(writer, reader, runDir, at, executionBefore, state.AssignmentExecution)
	}
	category, diagnostic, err := attemptOutcomeV2(attemptResult{RunOutcome: r.RunOutcome, AdmissionOutcome: r.Admission.Outcome})
	if err != nil {
		return ref, err
	}
	diagnostic = cleanupResultDiagnostic(diagnostic, r.Cleanup)
	id, err := runningAttemptLogID(writer, reader, runDir, step.StepRef, r.Attempt.AttemptRef)
	if err != nil {
		return ref, err
	}
	responseRefs := []store.ContentRef{}
	if r.Attempt.ProviderContentRef != nil {
		responseRefs = append(responseRefs, *r.Attempt.ProviderContentRef)
	}
	if err := appendAdmittedRunLogV2(writer, reader, runDir, at, "attempt_finished", &step.StageRef, &step.StepRef, responseRefs, map[string]string{"step": step.StepRef, "attempt_id": id, "outcome": category, "diagnostic": diagnostic, "artifact_capture": "required"}); err != nil {
		return ref, err
	}
	if err := emitAttemptArtifactsRunLogV2(writer, reader, runDir, at, step.StageRef, step.StepRef, id, assignmentIndex, artifacts); err != nil {
		return ref, err
	}
	return ref, emitExecutionMutationRunLogV2(writer, reader, runDir, at, executionBefore, state.AssignmentExecution)
}

func executeStage(ctx context.Context, storage *store.Store, call stageCall, envelope request.ExecutorRequestV3, canonical []byte, requestRef store.ContentRef) stageResult {
	r := stageResult{TaskRef: call.TaskRef, Cleanup: inference.NoLaunchCleanup("attempt-" + call.TaskRef)}
	r.Cleanup.ClientRef = call.Target.Client.ClientRef
	if ctx.Err() != nil {
		r.Skipped = true
		r.Err = publishInvocationNotEntered(ctx, "attempt-"+call.TaskRef, requestRef, call.Target.TargetRef)
		return r
	}
	routing := "approved_pin"
	if call.Recovery != nil {
		routing = "recovery_remap"
	}
	a := inferenceAttemptWire{AttemptSchema: "chorus-review.inference-attempt.v2", AttemptRef: "attempt-" + call.TaskRef, TaskRef: call.TaskRef, StageRef: call.StageRef, Role: call.Role, TargetRef: call.Target.TargetRef, RequestRef: requestRef, AssignmentRef: call.AssignmentRef, AssignmentDecisionRef: call.DecisionRef, AssignmentWaveRef: call.WaveRef, RoutingSource: routing, ExecutionSource: "fresh", Availability: "other_failure", ParseStatus: "absent"}
	r.Attempt = a
	r.Attempt.SchemaSHA256 = envelope.ResponseContract.SHA256
	if envelope.RequestSchema == request.ExecutorRequestSchemaV8 {
		// Native v8 builders own fixture closure and initial response admission;
		// the captured projection and target executor kind become evidence and
		// the resolution/manifest/request are not re-admitted at dispatch.
		generation, err := materializeCapturedGenerationAttemptV8(storage, envelope.ResponseContract, call.Target)
		if err != nil {
			r.Err = err
			return r
		}
		applyGenerationEvidenceInference(&r.Attempt, generation)
	} else {
		if _, err := validateFixtureAttemptAuthority(storage, call.Target, envelope, call.BundleBinding); err != nil {
			r.Err = err
			return r
		}
		generation, err := materializeGenerationAttempt(storage, envelope.ResponseContract, call.Target)
		if err != nil {
			r.Err = err
			return r
		}
		applyGenerationEvidenceInference(&r.Attempt, generation)
	}
	contractRef, err := storage.PutBlob(call.Contract)
	if err != nil {
		r.Err = err
		return r
	}
	r.Attempt.ResponseContractRef = contractRef
	contentRef := store.ContentRef{}
	if ctx.Err() != nil {
		r.Skipped = true
		r.Err = publishInvocationNotEntered(ctx, r.Attempt.AttemptRef, requestRef, call.Target.TargetRef)
		return r
	}
	attemptRun, processRef, dispatchErr := dispatchInferenceAttemptV2(ctx, storage, call.Target, envelope, canonical, call.BundleBinding, r.Attempt.AttemptRef)
	r.Cleanup = attemptRun.Cleanup.ForAttempt(r.Attempt.AttemptRef)
	r.CleanupDone = attemptRun.CleanupDone
	r.RunOutcome = attemptRun.Outcome
	r.ClientStarted = attemptRun.Process != nil && attemptRun.Process.Started
	if attemptRun.Evidence.Identity.Kind == inference.FixtureProcessKindV2 {
		r.ClientStarted = true
	}
	r.Interrupted = ctx.Err() != nil && r.ClientStarted
	if dispatchErr != nil {
		r.Err = dispatchErr
		return r
	}
	r.Attempt.ProcessObservationRef = &processRef
	r.Parts = append(r.Parts, ArtifactRef{InferenceProcessArtifactV2, processRef})
	wrapped := inference.ObservationV2(seamTargetFor(call.Target, envelope.ResponseContract), attemptRun.Admitted, attemptRun.Evidence)
	fact := materializeWrapperFactV2(wrapped)
	switch wrapped.Availability {
	case "provider_content":
		contentRef, err = storage.PutBlob(wrapped.ProviderContent)
		if err != nil {
			r.Err = err
			return r
		}
		r.Attempt.ProviderContentRef = &contentRef
		r.Attempt.Availability = "provider_content"
		fact.ProviderContent = &contentRef
	}
	wrapperRef, err := putJSON(storage, fact)
	if err != nil {
		r.Err = err
		return r
	}
	r.Attempt.WrapperObservationRef = &wrapperRef
	r.Parts = append(r.Parts, ArtifactRef{InferenceObservationArtifactV2, wrapperRef})
	var designated *store.ContentRef
	if r.Attempt.Availability == "provider_content" && len(wrapped.ProviderContent) > 0 {
		designated = r.Attempt.ProviderContentRef
	}
	admission, e := admitModelCall(storage, r.Attempt.AttemptRef, r.Attempt.RequestRef, envelope.ResponseContract, wrapped, designated, call.Parse, call.Semantic)
	if e != nil {
		r.Err = e
		return r
	}
	admissionRef, e := publishModelCallAdmission(storage, admission.Fact)
	if e != nil {
		r.Err = e
		return r
	}
	applyAdmissionEvidenceInference(&r.Attempt, envelope.ResponseContract, admission, admissionRef)
	r.Admission = admission.Fact
	r.Attempt.ParseStatus = legacyParseStatus(admission.Fact.Outcome)
	parse := map[string]any{"parsed": admission.Fact.CanonicalStatus == "accepted", "outcome": admission.Fact.Outcome}
	if admission.Fact.ContextRef == catalog.ContextFramingRawBallot && admission.CanonicalError != nil {
		parse["error"] = admission.CanonicalError.Error()
		var limits *deliberate.RawBallotLimitError
		if errors.As(admission.CanonicalError, &limits) {
			parse["limit_violation"] = limits
		}
	}
	if admission.Fact.ContextRef == catalog.ContextProblemCounsel && admission.SemanticError != nil {
		parse["error"] = admission.SemanticError.Error()
	}
	if admission.Fact.CanonicalStatus == "accepted" {
		r.Value, r.Attempt.StructuredValueRef = admission.Value, admission.Fact.StructuredValueRef
		r.Parts = append(r.Parts, ArtifactRef{"chorus-review.stage-structured-value.v1", *admission.Fact.StructuredValueRef})
	}
	if admission.Fact.ContextRef == catalog.ContextSemanticQuestions {
		parse["interrupted"] = r.Interrupted && r.Attempt.ProviderContentRef == nil
	}
	parseRef, e := putJSON(storage, parse)
	if e != nil {
		r.Err = e
		return r
	}
	r.Attempt.ParseFactRef = parseRef
	r.Parts = append(r.Parts, ArtifactRef{"chorus-review.stage-parse-fact.v1", parseRef})
	r.Interrupted = r.Interrupted && r.Attempt.ProviderContentRef == nil
	return r
}

// publishGenericBrief keeps typed facts, response schema, display prompt, choices,
// and evidence refs distinct while installing one immutable pending interaction.
func publishGenericBrief(reader *store.Store, state *State, step *StepState, label string, facts any, choices []interactionChoice, factsSchema, responseSchema, display store.ContentRef, evidence []ArtifactRef) (store.ContentRef, string, error) {
	if !registeredInteraction(label) {
		return store.ContentRef{}, "", errors.New("unregistered interaction label")
	}
	n := state.Run.NextInteractionNumber
	b := genericBrief{InteractionSchema: "chorus-review.interaction-brief.v2", StageRef: step.StageRef, FactsSchema: factsSchema, Facts: facts, Choices: choices, ResponseSchema: responseSchema, EvidenceRefs: evidence, DisplayPrompt: display}
	b.Label.Type = label
	b.Label.Number = n
	b.Target.InteractionRef = fmt.Sprintf("interaction-%06d", n)
	ref, err := putJSON(reader, b)
	if err != nil {
		return ref, "", err
	}
	path, err := reader.BlobPath(ref)
	if err != nil {
		return ref, "", err
	}
	state.Run.NextInteractionNumber++
	state.Run.Status = "awaiting_input"
	step.Status = "awaiting_input"
	state.PendingInteraction = &PendingInteraction{b.Target.InteractionRef, ref}
	state.NextStepRef = &step.StepRef
	step.Outputs = append(step.Outputs, ArtifactRef{"chorus-review.interaction-brief.v2", ref})
	return ref, path, nil
}
func stepByRef(state *State, ref string) *StepState {
	for i := range state.Steps {
		if state.Steps[i].StepRef == ref {
			return &state.Steps[i]
		}
	}
	return nil
}

func artifactRef(step StepState, kind string) (store.ContentRef, bool) {
	for i := len(step.Outputs) - 1; i >= 0; i-- {
		if step.Outputs[i].ArtifactType == kind {
			return step.Outputs[i].Content, true
		}
	}
	return store.ContentRef{}, false
}

func findAcross[T any](reader *store.Store, state State, kind string) (T, store.ContentRef, error) {
	for i := len(state.Steps) - 1; i >= 0; i-- {
		if ref, ok := artifactRef(state.Steps[i], kind); ok {
			v, e := readJSON[T](reader, ref)
			return v, ref, e
		}
	}
	var z T
	return z, store.ContentRef{}, errors.New("artifact missing: " + kind)
}
func latestNormalized(reader *store.Store, state State) (normalize.Result, string, error) {
	v, ref, e := findAcross[normalize.Result](reader, state, "chorus-review.normalized-findings.v1")
	return v, ref.BlobRef, e
}

func inputRef(step StepState, kind string) store.ContentRef {
	for _, x := range step.Inputs {
		if x.ArtifactType == kind {
			return x.Content
		}
	}
	return store.ContentRef{}
}
func attemptsByTask(reader *store.Store, step StepState) map[string]inferenceAttemptWire {
	out := map[string]inferenceAttemptWire{}
	for _, x := range step.Attempts {
		if x.ArtifactType == "chorus-review.inference-attempt.v2" {
			a, e := readJSON[inferenceAttemptWire](reader, x.Content)
			if e == nil {
				out[a.TaskRef] = a
			}
		}
	}
	return out
}

func allArtifacts[T any](reader *store.Store, step StepState, kind string) []T {
	out := []T{}
	for _, x := range step.Outputs {
		if x.ArtifactType == kind {
			if v, e := readJSON[T](reader, x.Content); e == nil {
				out = append(out, v)
			}
		}
	}
	return out
}

func stageSources(p catalog.Prepared) ([]request.Source, []string) {
	out, refs := []request.Source{}, []string{}
	for _, s := range p.Sources {
		if s.Content != nil && !rawNativeGuidance(p, s.SourceRef) {
			out = append(out, request.Source{SourceRef: s.SourceRef, ArtifactRole: s.ArtifactRole, Content: append([]byte{}, s.Content...)})
			refs = append(refs, s.SourceRef)
		}
	}
	if len(p.GoalContractBytes) > 0 && p.GoalContract != nil {
		out = append(out, request.Source{SourceRef: "goal-contract", ArtifactRole: "goal-contract", Content: append([]byte{}, p.GoalContractBytes...)})
		refs = append(refs, "goal-contract")
	}
	if len(p.ProjectGuidanceBytes) > 0 && p.ProjectGuidance != nil {
		out = append(out, request.Source{SourceRef: "project-guidance", ArtifactRole: "project-guidance", Content: append([]byte{}, p.ProjectGuidanceBytes...)})
		refs = append(refs, "project-guidance")
	}
	return out, refs
}

func resolvedOptionsRoles(reader *store.Store, state State, profile catalog.Profile) ([]string, error) {
	if profile.OptionsChorus == nil {
		return nil, errors.New("Options is not enabled")
	}
	if len(profile.OptionsChorus.Roles) > 0 {
		return append([]string{}, profile.OptionsChorus.Roles...), nil
	}
	selection, _, err := findAcross[deliberate.Selection](reader, state, "chorus-review.framing-selection.v1")
	if err != nil {
		return nil, err
	}
	if profile.OptionsChorus.Size < 1 || profile.OptionsChorus.Size > len(selection.Selected) {
		return nil, errors.New("derived Options membership exceeds resolved Framing membership")
	}
	selectionOrder := make([]string, 0, len(selection.Selected))
	selected := map[string]bool{}
	for _, role := range selection.Selected {
		selected[role] = true
	}
	seen := map[string]bool{}
	for _, step := range selection.Steps {
		if step.Chosen == "" || !selected[step.Chosen] || seen[step.Chosen] {
			return nil, errors.New("resolved Framing selection order is invalid")
		}
		seen[step.Chosen] = true
		selectionOrder = append(selectionOrder, step.Chosen)
	}
	if len(selectionOrder) != len(selection.Selected) {
		return nil, errors.New("resolved Framing selection order is incomplete")
	}
	return append([]string{}, selectionOrder[:profile.OptionsChorus.Size]...), nil
}
