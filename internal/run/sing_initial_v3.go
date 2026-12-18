package run

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/wikey/chorus-review/internal/bundle"
	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/plansupport"
	"github.com/wikey/chorus-review/internal/progress"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
	productschema "github.com/wikey/chorus-review/schemas"
)

// singInitialV3 is the public ID-only entry. Only admitted first-boundary
// configuration bytes and the verified session become root facts.
func (s Service) singInitialV3(ctx context.Context, input SingInput, p catalog.PreparedConfigurationV3) (result SingResult, err error) {
	var createdRun string
	defer func() {
		if err != nil && createdRun != "" {
			result = failedRunResult("sing", "sing_failed", createdRun)
		}
	}()
	now := s.now()
	newID := s.NewID
	if newID == nil {
		newID = newUUID
	}
	sources, err := p.MaterializeSources()
	if err != nil {
		return SingResult{}, err
	}
	storage, warnings, err := store.OpenWriter(p.StorageRoot)
	if err != nil {
		return SingResult{}, err
	}
	runID, err := newID()
	if err != nil {
		return SingResult{}, err
	}
	draft, err := storage.CreateRunDraft(runID)
	if err != nil {
		return SingResult{}, err
	}
	defer draft.Discard()
	draftContent, err := draft.Store()
	if err != nil {
		return SingResult{}, err
	}
	for _, source := range sources {
		if source.UnavailableError == "" {
			if _, e := draftContent.PutBlob(source.Content); e != nil {
				return SingResult{}, e
			}
		}
	}
	writer, runDir, err := draft.Promote()
	if err != nil {
		return SingResult{}, err
	}
	createdRun = runDir
	defer writer.Close()
	storage, err = storage.BoundRun(runDir)
	if err != nil {
		return SingResult{}, err
	}
	for _, captured := range p.CapturedInputs {
		ref, e := storage.PutBlob(captured.Bytes)
		if e != nil {
			return SingResult{}, e
		}
		if ref != captured.Origin.ContentRef {
			return SingResult{}, errors.New("v3 captured input differs from admitted bytes")
		}
	}
	rootRef, profileRef, focusRef, promptRef, targetCatalogRef := p.CapturedInputs[0].Origin.ContentRef, p.CapturedInputs[1].Origin.ContentRef, p.CapturedInputs[2].Origin.ContentRef, p.CapturedInputs[3].Origin.ContentRef, p.CapturedInputs[4].Origin.ContentRef
	manifestRef, err := storage.PutBlob(p.Session.ManifestBytes)
	if err != nil {
		return SingResult{}, err
	}
	targetRefs := make([]string, 0, len(p.TargetFacts))
	for ref := range p.TargetFacts {
		targetRefs = append(targetRefs, ref)
	}
	sort.Strings(targetRefs)
	external := make([]ExternalTargetBindingV1, 0, len(targetRefs))
	for _, ref := range targetRefs {
		facts := p.TargetFacts[ref]
		external = append(external, ExternalTargetBindingV1{TargetRef: ref, ClientRef: facts.ClientRef, WiringKind: facts.WiringKind, ClientExecutablePath: facts.ClientExecutablePath, ClientProfileSHA256: facts.ClientProfileSHA256})
	}
	members := make([]bundle.Member, len(p.Session.Members))
	for i, member := range p.Session.Members {
		members[i] = bundle.Member{Path: member.Path, Kind: member.Kind, ByteLength: member.ByteLength, Mode: member.Mode, SHA256: member.SHA256}
	}
	binding := BundleBindingV1{BindingSchema: BundleBindingArtifactV1, PhysicalRoot: p.Session.PhysicalRoot, RootIdentity: bundle.NativeRootIdentity{Device: p.Session.RootDevice, Inode: p.Session.RootInode}, ManifestRef: manifestRef, ManifestSHA256: p.Session.ManifestSHA256, SourceLayoutSHA256: p.Session.SourceLayoutSHA256, Release: p.Session.Release, SelectedMembers: members, ExternalTargets: external}
	if err = ValidateBundleBindingV1(binding); err != nil {
		return SingResult{}, err
	}
	bindingRef, err := putJSON(storage, binding)
	if err != nil {
		return SingResult{}, err
	}
	reviewSchemaRef, err := storage.PutBlob(p.Contracts.Review)
	if err != nil {
		return SingResult{}, err
	}
	// The capture records the review-control interaction contract generation
	// its captured graph identity selects, so the retained family contract
	// stays byte-identical for earlier captures while the completion
	// identity's capture omits the retired final approval requirement.
	capturedFactsBytes, capturedResponseBytes, err := capturedReviewControlContractBytes(p.Contracts, freshRunGraphIdentity)
	if err != nil {
		return SingResult{}, err
	}
	factsSchemaRef, err := storage.PutBlob(capturedFactsBytes)
	if err != nil {
		return SingResult{}, err
	}
	responseSchemaRef, err := storage.PutBlob(capturedResponseBytes)
	if err != nil {
		return SingResult{}, err
	}
	displayRef, err := storage.PutBlob(p.Contracts.ResolutionDisplay)
	if err != nil {
		return SingResult{}, err
	}
	// Enabled forward contracts are captured once with the configuration, not
	// read from a live installation when the later operator interaction opens.
	deliberation := []ArtifactRef{}
	if p.Profile.Framing != nil {
		optionsInputResponse := "problem-options-input-response-v1"
		if freshRunGraphIdentity == RunChosenAnswersGraphIdentityV1 {
			optionsInputResponse = "problem-options-input-response-v2"
		}
		for _, name := range []string{"forward-interaction-brief-v1", "framing-input-response-v2", "framing-input-v2", "interaction-outcome-v2", "review-context-v1", "framing-output-v2", "problem-portfolio-v1", "problem-portfolio-response-v1", "problem-options-input-v1", optionsInputResponse} {
			shape, e := productschema.Read(name + ".schema.json")
			if e != nil {
				return SingResult{}, e
			}
			ref, e := storage.PutBlob(shape)
			if e != nil {
				return SingResult{}, e
			}
			deliberation = append(deliberation, ArtifactRef{"chorus-review." + name + ".schema", ref})
		}
		if p.Profile.FramingStrategy == "component_preserving_chorus" {
			mapping, e := catalog.GenerationContractForContext(catalog.RawFindingBallotArtifactType, catalog.ContextFramingRawBallot)
			if e != nil {
				return SingResult{}, e
			}
			for _, pair := range []struct {
				kind, path string
				projection bool
			}{
				{"raw-finding-ballot-response-v2", "raw-finding-ballot-response-v2.schema.json", false},
				{"raw-finding-ballot-generation-v2", "generation/raw-finding-ballot-response-v2.shared.schema.json", true},
			} {
				shape, readErr := productschema.Read(pair.path)
				if readErr != nil {
					return SingResult{}, readErr
				}
				if pair.projection {
					if !bytes.Equal(shape, mapping.ProjectionBytes) {
						return SingResult{}, errors.New("raw ballot generation schema differs from captured mapping")
					}
				}
				if !pair.projection {
					if e := catalog.ValidateGenerationContract(mapping, shape); e != nil {
						return SingResult{}, e
					}
				}
				ref, putErr := storage.PutBlob(shape)
				if putErr != nil {
					return SingResult{}, putErr
				}
				deliberation = append(deliberation, ArtifactRef{"chorus-review." + pair.kind + ".schema", ref})
			}
			counselMapping, e := catalog.GenerationContractForContext(catalog.ProblemCounselArtifactType, catalog.ContextProblemCounsel)
			if e != nil {
				return SingResult{}, e
			}
			for _, pair := range []struct {
				kind, path string
				projection bool
			}{{"problem-counsel-v2", "problem-counsel-v2.schema.json", false}, {"problem-counsel-generation-v2", "generation/problem-counsel-v2.shared.schema.json", true}} {
				shape, readErr := productschema.Read(pair.path)
				if readErr != nil {
					return SingResult{}, readErr
				}
				if pair.projection && !bytes.Equal(shape, counselMapping.ProjectionBytes) {
					return SingResult{}, errors.New("counsel projection differs from embedded captured schema")
				}
				if !pair.projection {
					if e := catalog.ValidateGenerationContract(counselMapping, shape); e != nil {
						return SingResult{}, e
					}
				}
				ref, putErr := storage.PutBlob(shape)
				if putErr != nil {
					return SingResult{}, putErr
				}
				deliberation = append(deliberation, ArtifactRef{"chorus-review." + pair.kind + ".schema", ref})
			}
			questionMapping, e := catalog.GenerationContractForContext(catalog.SemanticQuestionsArtifactType, catalog.ContextSemanticQuestions)
			if e != nil {
				return SingResult{}, e
			}
			for _, pair := range []struct {
				kind, path string
				projection bool
			}{{"semantic-framing-questions-v1", questionMapping.CanonicalSchema, false}, {"semantic-framing-questions-generation-v1", questionMapping.ProjectionSchema, true}} {
				shape, readErr := productschema.Read(pair.path)
				if readErr != nil {
					return SingResult{}, readErr
				}
				if pair.projection && !bytes.Equal(shape, questionMapping.ProjectionBytes) {
					return SingResult{}, errors.New("question projection differs from embedded captured schema")
				}
				if !pair.projection {
					if e := catalog.ValidateGenerationContract(questionMapping, shape); e != nil {
						return SingResult{}, e
					}
				}
				ref, putErr := storage.PutBlob(shape)
				if putErr != nil {
					return SingResult{}, putErr
				}
				deliberation = append(deliberation, ArtifactRef{"chorus-review." + pair.kind + ".schema", ref})
			}
			names := []string{"raw-finding-ballot-v2", "raw-ballot-wave-v2", "counsel-wave-v1", "framing-text-answers-v1"}
			for _, name := range names {
				shape, readErr := productschema.Read(name + ".schema.json")
				if readErr != nil {
					return SingResult{}, readErr
				}
				ref, putErr := storage.PutBlob(shape)
				if putErr != nil {
					return SingResult{}, putErr
				}
				deliberation = append(deliberation, ArtifactRef{"chorus-review." + name + ".schema", ref})
			}
		}
	}
	if p.Profile.OptionsChorus != nil {
		choiceOutcome, implementationBrief := "option-choice-outcome-v3", "implementation-brief-v3"
		if freshRunGraphIdentity == RunChosenAnswersGraphIdentityV1 {
			choiceOutcome, implementationBrief = "option-choice-outcome-v4", "implementation-brief-v4"
		}
		for _, name := range []string{"options-frame-v2", "options-generation-result-v2", "options-generation-wave-v2", "options-evaluation-result-v2", "options-evaluation-wave-v2", "option-choice-response-v3", "option-choice-brief-v3", choiceOutcome, implementationBrief, "implementation-report-response-v2", "implementation-report-brief-v2", "implementation-report-v2", "implementation-report-outcome-v2"} {
			shape, e := productschema.Read(name + ".schema.json")
			if e != nil {
				return SingResult{}, e
			}
			ref, e := storage.PutBlob(shape)
			if e != nil {
				return SingResult{}, e
			}
			deliberation = append(deliberation, ArtifactRef{"chorus-review." + name + ".schema", ref})
		}
		generationContext, e := catalog.FramedOptionsContextFor(p.Profile.OptionsChorus.GenerationContext, false)
		if e != nil {
			return SingResult{}, e
		}
		projectionName := "framed-option-candidates-general-v2"
		if p.Profile.OptionsChorus.GenerationContext == "framed_assigned" {
			projectionName = "framed-option-candidates-assigned-v2"
		}
		bindings := []struct{ artifact, context, canonicalName, projectionName string }{{catalog.FramedOptionCandidatesArtifactTypeV2, generationContext, "framed-option-candidates-v2", projectionName}}
		if p.Profile.Posture != nil && p.Profile.Posture.OptionMode == "cross_scored" {
			bindings = append(bindings, struct{ artifact, context, canonicalName, projectionName string }{catalog.FramedOptionEvaluationsArtifactTypeV2, catalog.ContextOptionEvaluationsV2, "framed-option-evaluations-v2", "framed-option-evaluations-v2-shared"})
		}
		for _, binding := range bindings {
			mapping, e := catalog.GenerationContractForContext(binding.artifact, binding.context)
			if e != nil {
				return SingResult{}, e
			}
			for _, shape := range []struct {
				name, path string
				projection bool
			}{{binding.canonicalName, mapping.CanonicalSchema, false}, {binding.projectionName, mapping.ProjectionSchema, true}} {
				content, readErr := productschema.Read(shape.path)
				if readErr != nil {
					return SingResult{}, readErr
				}
				if shape.projection {
					if !bytes.Equal(content, mapping.ProjectionBytes) {
						return SingResult{}, errors.New("Options projection differs from captured active generation binding")
					}
				} else if e = catalog.ValidateGenerationContract(mapping, content); e != nil {
					return SingResult{}, e
				}
				ref, putErr := storage.PutBlob(content)
				if putErr != nil {
					return SingResult{}, putErr
				}
				deliberation = append(deliberation, ArtifactRef{"chorus-review." + shape.name + ".schema", ref})
			}
		}
	}
	records := make([]SourceRecord, 0, len(sources))
	sourceArtifacts := []ArtifactRef{}
	for _, source := range sources {
		record := SourceRecord{SourceRef: source.SourceRef, RequestAlias: source.RequestAlias, ArtifactRole: source.ArtifactRole, Selection: SourceSelection{Kind: source.SelectionKind, ConfiguredPath: source.ConfiguredPath, PresentedBlobRef: source.PresentedBlobRef}, ComputedReadPath: source.ReadPath}
		if source.UnavailableError != "" {
			code := "file_unavailable"
			if source.SelectionKind == "blob" {
				code = "blob_unavailable"
			}
			record.Materialization = Materialization{State: "unavailable", Diagnostics: []Diagnostic{{Code: code, Message: source.UnavailableError}}}
		} else {
			ref, e := storage.PutBlob(source.Content)
			if e != nil {
				return SingResult{}, e
			}
			record.Materialization = Materialization{State: "materialized", Content: &ref, Diagnostics: []Diagnostic{}}
			sourceArtifacts = append(sourceArtifacts, ArtifactRef{"chorus-review.source-content.v1", ref})
		}
		records = append(records, record)
	}
	goalRequirement, guidanceRequirement := "", ""
	if p.Profile.PlanSupport.GoalContract != nil {
		goalRequirement = *p.Profile.PlanSupport.GoalContract
	}
	if p.Profile.PlanSupport.ProjectGuidance != nil {
		guidanceRequirement = *p.Profile.PlanSupport.ProjectGuidance
	}
	support := plansupport.EvaluatePolicies(goalRequirement, guidanceRequirement, p.ReviewBundle.GoalContract, p.ReviewBundle.ProjectGuidance, sources, p.GoalAdapter)
	supportWire, err := materializePlanSupport(storage, support)
	if err != nil {
		return SingResult{}, err
	}
	supportRef, err := putJSON(storage, supportWire)
	if err != nil {
		return SingResult{}, err
	}
	resolutionRef, err := materializeConfigurationResolutionV8(storage, p, bindingRef, reviewSchemaRef, factsSchemaRef, responseSchemaRef, supportRef, supportWire, deliberation)
	if err != nil {
		return SingResult{}, err
	}
	blocked := support.BlocksDispatch() || requiredFocusUnavailable(p.Focus.RequiredArtifactRoles, sources)
	inputs := []ArtifactRef{{ConfigurationResolutionArtifactV8, resolutionRef}, {BundleBindingArtifactV1, bindingRef}, {"chorus-review.review-response-schema.v1", reviewSchemaRef}, {"chorus-review.review-control-facts-schema.v1", factsSchemaRef}, {"chorus-review.review-control-response-schema.v1", responseSchemaRef}, {"chorus-review.plan-support.v1", supportRef}}
	for _, prompt := range p.Prompts {
		inputs = append(inputs, ArtifactRef{catalog.PromptContentArtifactType, prompt.Content})
	}
	inputs = append(inputs, ArtifactRef{catalog.PromptContentArtifactType, displayRef})
	inputs = append(inputs, sourceArtifacts...)
	inputs = append(inputs, deliberation...)
	// The exact admitted goal-mapping definition is one ordinary Review
	// input, captured before root publication and dispatch. It is run
	// evidence for the mapped lane, not extra model-facing context, and it
	// adds no capture receipt or ordered capture slot: the definition was
	// admitted once at preparation and these are its unchanged bytes.
	if p.GoalAdapter != nil {
		definitionRef, putErr := storage.PutBlob(p.GoalAdapter.DefinitionBytes)
		if putErr != nil {
			return SingResult{}, putErr
		}
		inputs = append(inputs, ArtifactRef{GoalMappingDefinitionArtifactV1, definitionRef})
	}
	stepRef := "review"
	state := State{StateSchema: StateSchemaV5, Run: RunState{RunID: runID, Revision: 1, Status: "running", Origin: Origin{Kind: "root"}, NextInteractionNumber: 1}, Configuration: ConfigurationState{Catalogs: CatalogRefs{RootConfiguration: rootRef, ReviewProfiles: profileRef, TargetCatalog: targetCatalogRef, Focuses: focusRef, Prompts: promptRef}, BundleBinding: ArtifactRef{BundleBindingArtifactV1, bindingRef}, Resolution: ArtifactRef{ConfigurationResolutionArtifactV8, resolutionRef}}, SourcePackage: SourcePackage{ReviewBundleContent: p.ReviewBundleRef, SourceBaseDir: p.ReviewBundle.SourceBaseDir, SourceRecords: records}, AssignmentExecution: AssignmentExecutionState{NextAssignmentNumber: 1, Assignments: []AssignmentState{}, Waves: []AssignmentWaveState{}}, ReviewControl: ReviewControlState{}, Steps: []StepState{{StepRef: stepRef, StageRef: "review", Status: "running", Inputs: inputs, Attempts: []ArtifactRef{}, Outputs: []ArtifactRef{}, Diagnostics: []ArtifactRef{}}}, NextStepRef: &stepRef}
	if blocked {
		state.Run.Status = "failed"
		state.Steps[0].Status = "failed"
		state.NextStepRef = nil
	}
	if err = validateState(state); err != nil {
		return SingResult{}, err
	}
	refs := []store.ContentRef{rootRef, profileRef, targetCatalogRef, focusRef, promptRef, p.ReviewBundleRef, bindingRef, resolutionRef, supportRef}
	if blocked {
		_, captureRef, e := captureRootCreationV3(storage, state, nil, p.Roles)
		if e != nil {
			return SingResult{}, e
		}
		at := now()
		if e = publish(writer, state, at, store.Event{Kind: "run_created", SubjectRef: stringPtr(runID), Outcome: stringPtr("failed"), Refs: refs, Facts: map[string]any{"revision": 1, "pre_dispatch_blocked": true}}); e != nil {
			return SingResult{}, e
		}
		if e = emitCreatedRunLogV3(writer, state, at, append(append([]store.ContentRef{}, refs...), captureRef), nil, p.Roles); e != nil {
			return SingResult{}, e
		}
		return successfulSingResult(runDir, "failed", nil, ctx.Err() != nil, warnings), nil
	}
	calls := make([]preparedCall, 0, len(p.Roles))
	for i, role := range p.Roles {
		call, e := prepareCallAttemptV8(storage, p, sources, resolutionRef, i, 0, i+1, 1, role.Role, role.Targets[0], "", "", nil, nil, "")
		if e != nil {
			return SingResult{}, fmt.Errorf("v8 initial Review %s: %w", role.Role.RoleID, e)
		}
		calls = append(calls, call)
	}
	limit := p.Profile.ReviewChorus.MaxParallelCalls
	waveRef, plan, planRef, err := materializeReviewFamilyWithLimit(storage, limit, "review-wave-0001", calls, nil, "profile_policy", nil)
	if err != nil {
		return SingResult{}, err
	}
	for i := range calls {
		decisionRef := calls[i].AssignmentDecisionRef
		state.AssignmentExecution.Assignments = append(state.AssignmentExecution.Assignments, AssignmentState{AssignmentRef: calls[i].AssignmentID, AssignmentArtifactRef: calls[i].AssignmentRef, Status: "authorized", DecisionRef: &decisionRef, AttemptRefs: []store.ContentRef{}})
		state.AssignmentExecution.NextAssignmentNumber++
		state.Steps[0].Inputs = append(state.Steps[0].Inputs, ArtifactRef{AssignmentArtifactV1, calls[i].AssignmentRef}, ArtifactRef{AssignmentDecisionArtifactV1, calls[i].AssignmentDecisionRef}, ArtifactRef{request.ExecutorRequestSchemaV8, calls[i].RequestRef})
	}
	state.AssignmentExecution.Waves = append(state.AssignmentExecution.Waves, AssignmentWaveState{WaveRef: "review-wave-0001", ArtifactRef: waveRef, Status: "authorized"})
	state.Steps[0].Inputs = append(state.Steps[0].Inputs, ArtifactRef{AssignmentWaveArtifactV1, waveRef}, ArtifactRef{ParallelCallPlanArtifactV1, planRef})
	if err = validateParallelPlanAuthorityWithLimit(storage, state, state.Steps[0], limit, *plan); err != nil {
		return SingResult{}, err
	}
	_, captureRef, err := captureRootCreationV3(storage, state, calls, p.Roles)
	if err != nil {
		return SingResult{}, err
	}
	refs = append(refs, waveRef)
	at := now()
	if err = publish(writer, state, at, store.Event{Kind: "run_created", SubjectRef: stringPtr(runID), Outcome: stringPtr("running"), Refs: refs, Facts: map[string]any{"revision": 1, "role_count": len(calls)}}); err != nil {
		return SingResult{}, err
	}
	if err = emitCreatedRunLogV3(writer, state, at, append(append([]store.ContentRef{}, refs...), captureRef), calls, p.Roles); err != nil {
		return SingResult{}, err
	}
	resolution, err := readJSON[ConfigurationResolutionV8](storage, resolutionRef)
	if err != nil {
		return SingResult{}, err
	}
	if display := AttachedProgress(ctx); display != nil && ctx.Err() == nil {
		// Both selected IDs already belong to the durable root. Do not
		// resolve display labels again or add a presentation dependency.
		display.Orient(progress.Orientation{
			Focus:   progressReviewFocus(p.Focus.FocusID),
			Profile: progressReviewProfile(p.Profile.ProfileID),
		})
	}
	return s.runBuiltinStageGraph(ctx, writer, storage, runDir, warnings, resolution, freshRunGraphIdentity, nil)
}

func progressReviewFocus(id string) string {
	switch id {
	case "design-review":
		return "Design Review"
	case "implementation-readiness":
		return "Implementation Readiness"
	default:
		return id
	}
}

func progressReviewProfile(id string) string {
	switch id {
	case "aria":
		return "Aria"
	case "contrasto":
		return "Contrasto"
	case "ode":
		return "Ode"
	default:
		return id
	}
}
