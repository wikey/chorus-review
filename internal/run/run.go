package run

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/normalize"
	"github.com/wikey/chorus-review/internal/plansupport"
	"github.com/wikey/chorus-review/internal/prepareinstalled"
	"github.com/wikey/chorus-review/internal/progress"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/review"
	"github.com/wikey/chorus-review/internal/store"
	"path/filepath"
	"sync"
	"time"
)

type Service struct {
	Now        func() time.Time
	NewID      func() (string, error)
	StageGraph func(ConfigurationResolutionV8) (StageGraph, error)
	// Native recipes are code-selected, never granted by a catalog profile.
	nativeRecipeFor func(catalog.ResolvedTarget) *inference.NativeRecipe
}
type SingInput struct {
	ExecutablePath  string
	Selection       catalog.InitialSelection
	testPrepared    *catalog.Prepared
	testStorageRoot string
	testBinding     *BundleBindingV1
}
type SingResult struct {
	SchemaVersion      string              `json:"schema_version"`
	Command            string              `json:"command"`
	Outcome            string              `json:"outcome"`
	Run                *string             `json:"run"`
	Status             *string             `json:"status"`
	Log                *string             `json:"log"`
	Report             *string             `json:"report"`
	PendingInteraction *string             `json:"pending_interaction"`
	NativeRecovery     *NativeRecoveryView `json:"native_recovery,omitempty"`
	FailureCode        *string             `json:"failure_code"`
	FailureDiagnostic  string              `json:"-"`
	Interrupted        bool                `json:"-"`
	Warnings           []store.Warning     `json:"-"`
	AttachedBoundary   progress.Milestone  `json:"-"` // presentation from the exact returned snapshot
	continueAfterCue   bool
}

func FailedCommandResult(command, code string) SingResult {
	return SingResult{SchemaVersion: "chorus-review.command-result.v2", Command: command, Outcome: "failed", FailureCode: stringPtr(code)}
}

// failedRunResult projects only facts from a run whose storage root has already
// been created or admitted by the caller. It never repairs or mutates the run.
func failedRunResult(command, code, runDir string) SingResult {
	result := FailedCommandResult(command, code)
	reader, _, err := store.OpenReader(runDir)
	if err != nil {
		return result
	}
	admitted, err := ReadReducedRunLogV2(reader, runDir)
	if err != nil || admitted.FirstUnreadable != nil {
		return result
	}
	state := stateFromReducedRunLogV2(admitted.State)
	known, err := resultForState(command, reader, runDir, state, nil, false)
	if err != nil {
		return result
	}
	known.Outcome = "failed"
	known.FailureCode = stringPtr(code)
	return known
}
func successfulResult(command, runDir, status string, pending *string, interrupted bool, warnings []store.Warning) SingResult {
	runPath := filepath.Clean(runDir)
	return SingResult{SchemaVersion: "chorus-review.command-result.v2", Command: command, Outcome: "succeeded", Run: &runPath, Status: stringPtr(status), Log: stringPtr(filepath.Join(runPath, store.RunLogV2Name)), PendingInteraction: pending, Interrupted: interrupted, Warnings: warnings}
}
func successfulSingResult(runDir, status string, pending *string, interrupted bool, warnings []store.Warning) SingResult {
	return successfulResult("sing", runDir, status, pending, interrupted, warnings)
}

type preparedCall struct {
	RoleIndex, TargetPosition int
	AttemptNumber             int
	AssignmentID              string
	CompatibleTargetRefs      []string
	RecoveryInteractionRef    string
	RoutingSource             string
	Role                      catalog.Role
	Target                    catalog.ResolvedTarget
	Envelope                  request.ExecutorRequestV3
	Canonical                 []byte
	RequestRef                store.ContentRef
	AssignmentRef             store.ContentRef
	AssignmentDecisionRef     store.ContentRef
	Call                      DispatchCall
	WaveRef                   store.ContentRef
	BundleBinding             BundleBindingV1
	ManagedAdapterPath        string
}

func (s Service) Sing(ctx context.Context, input SingInput) (SingResult, error) {
	if input.testPrepared != nil {
		return SingResult{}, errors.New("predecessor private execution fixture is unsupported; use current public selection")
	}
	configured, err := prepareinstalled.PrepareInitialV3(input.ExecutablePath, input.Selection)
	if err != nil {
		return SingResult{}, err
	}
	return s.singInitialV3(ctx, input, configured)
}

func materializeDeliberationInputs(storage *store.Store, assets *catalog.DeliberationAssets, prompts []catalog.CompiledPrompt) ([]ArtifactRef, error) {
	out := []ArtifactRef{}
	put := func(kind string, data []byte) error {
		ref, err := storage.PutBlob(data)
		if err == nil {
			out = append(out, ArtifactRef{kind, ref})
		}
		return err
	}
	for _, prompt := range prompts {
		if prompt.PromptKind.Validate() != nil || prompt.Pair != catalog.EncodePromptPair(prompt.Ref()) || len(prompt.Bytes) == 0 {
			return nil, errors.New("compiled prompt material is invalid")
		}
		ref, err := storage.PutBlob(prompt.Bytes)
		if err != nil {
			return nil, err
		}
		if ref != prompt.Content {
			return nil, errors.New("compiled prompt differs from captured content ref")
		}
		out = append(out, ArtifactRef{catalog.PromptContentArtifactType, ref})
	}
	if assets == nil {
		return out, nil
	}
	if len(assets.Manifest) != 0 {
		if err := put("chorus-review.deliberation-assets.v1", assets.Manifest); err != nil {
			return nil, err
		}
	}
	for _, prompt := range prompts {
		if _, ok := assets.Prompts[prompt.Pair]; !ok {
			continue
		}
		if !bytes.Equal(assets.Prompts[prompt.Pair], prompt.Bytes) {
			return nil, fmt.Errorf("materialized downstream prompt %q differs from captured bytes", prompt.Pair)
		}
		if len(prompt.Bytes) == 0 {
			return nil, fmt.Errorf("materialized downstream prompt %q is empty", prompt.Pair)
		}
	}
	if err := put("chorus-review.options-policy.v1", assets.Policy); err != nil {
		return nil, err
	}
	for _, name := range []string{"v4-grouping-response-v1.schema.json", "v4-framing-ballot-response-v1.schema.json", "v4-decision-frame-response-v1.schema.json", "v4-framing-interaction-facts-v1.schema.json", "v4-option-choice-facts-v1.schema.json", "v4-option-candidates-response-v1.schema.json", "v4-option-evaluations-response-v1.schema.json", "v4-option-choice-response-v1.schema.json", "v4-framing-record-v1.schema.json", "v4-decision-frame-v1.schema.json", "v4-dimension-brief-v1.schema.json", "v4-options-policy-v1.schema.json", "v4-options-record-v1.schema.json", "v4-option-choice-v1.schema.json", "v4-inference-attempt-v2.schema.json", "implementation-brief-v1.schema.json", "disposition-matrix-response-v1.schema.json", "disposition-matrix-v1.schema.json", "terminal-response-v1.schema.json", "implementation-disposition-facts-v1.schema.json", "terminal-response-facts-v1.schema.json", "assignment-recovery-facts-v1.schema.json", "assignment-recovery-response-v1.schema.json", "operator-stage-response-v1.schema.json", "model-call-admission-v1.schema.json", "interaction-brief-v2.schema.json", "cue-response-v2.schema.json"} {
		if err := put("chorus-review.schema."+name, assets.Schemas[name]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func prepareBoundedReviewWaveBytes(waveID string, calls []preparedCall, assignmentOrder []store.ContentRef, base time.Time, mode string, interaction *string, limit int) (wavePreparedBlob, []DispatchCall, error) {
	if limit < 0 {
		return wavePreparedBlob{}, nil, errors.New("negative Review capacity")
	}
	planned := make([]DispatchCall, len(calls))
	groups := map[string][]int{}
	order := []string{}
	for i, c := range calls {
		keyBytes, _ := json.Marshal(struct {
			Wiring, ClientRef, ClientProfile, Provider, Model, API string
			ModelOptions                                           catalog.ModelOptions
			Dispatch                                               catalog.DispatchOptions
			Prefix                                                 []byte
		}{c.Target.WiringKind, c.Target.ClientRef, c.Target.ClientProfileSHA256, c.Target.Provider, c.Target.Model, c.Target.API, c.Target.ModelOptions, c.Target.Dispatch, c.Envelope.RenderedReusablePrefix})
		batch := 0
		if limit > 0 {
			batch = i / limit
		}
		// Partition boundaries own prefix grouping, including repeated prefixes
		// on opposite sides of a fixed batch boundary.
		key := fmt.Sprintf("%d:%s", batch, keyBytes)
		if groups[key] == nil {
			order = append(order, key)
		}
		groups[key] = append(groups[key], i)
		planned[i] = DispatchCall{CallRef: fmt.Sprintf("call-%s-%04d", c.Role.RoleID, c.AttemptNumber), Role: c.Role.RoleID, TargetRef: c.Target.TargetRef, PlannedStart: base}
	}
	wire := AssignmentWaveV1{WaveSchema: AssignmentWaveArtifactV1, WaveRef: waveID, AssignmentRefs: append([]store.ContentRef{}, assignmentOrder...), Mode: mode, PlannedStartOffsets: []plannedStartOffsetV1{}, InteractionRef: interaction}
	if len(wire.AssignmentRefs) == 0 {
		for _, call := range calls {
			wire.AssignmentRefs = append(wire.AssignmentRefs, call.AssignmentRef)
		}
	}
	groupNumber := 0
	for _, key := range order {
		indexes := groups[key]
		if len(indexes) < 2 {
			continue
		}
		groupNumber++
		leader := indexes[0]
		groupRef := fmt.Sprintf("%s-group-%04d", waveID, groupNumber)
		for _, i := range indexes {
			planned[i].GroupRef = groupRef
			planned[i].LeaderCallRef = planned[leader].CallRef
			if i != leader {
				planned[i].PlannedStart = base.Add(time.Duration(calls[i].Target.Dispatch.SamePrefixFollowerOffsetMS) * time.Millisecond)
			}
		}
	}
	offsets := map[string]int64{}
	for i, c := range planned {
		offsets[calls[i].AssignmentRef.BlobRef] = c.PlannedStart.Sub(base).Milliseconds()
	}
	for _, ref := range wire.AssignmentRefs {
		wire.PlannedStartOffsets = append(wire.PlannedStartOffsets, plannedStartOffsetV1{ref, offsets[ref.BlobRef]})
	}
	blob, err := prepareWaveJSON(wire)
	return blob, planned, err
}

func materializeReviewFamilyWithLimit(storage *store.Store, limit int, waveID string, calls []preparedCall, assignmentOrder []store.ContentRef, mode string, interaction *string) (store.ContentRef, *ParallelCallPlanV1, store.ContentRef, error) {
	prepared, err := prepareReviewFamilyBytes(limit, waveID, calls, assignmentOrder, mode, interaction, time.Now().UTC(), func(ref store.ContentRef) (AssignmentV1, error) { return readJSON[AssignmentV1](storage, ref) })
	if err != nil {
		return store.ContentRef{}, nil, store.ContentRef{}, err
	}
	for _, blob := range prepared.Blobs {
		ref, err := storage.PutBlob(blob.Wire)
		if err != nil {
			return prepared.WaveRef, nil, store.ContentRef{}, err
		}
		if ref != blob.Ref {
			return prepared.WaveRef, nil, store.ContentRef{}, errors.New("prepared Review family changed before publication")
		}
	}
	copy(calls, prepared.Calls)
	return prepared.WaveRef, prepared.Plan, prepared.PlanRef, nil
}

type preparedReviewFamily struct {
	WaveRef store.ContentRef
	Plan    *ParallelCallPlanV1
	PlanRef store.ContentRef
	Calls   []preparedCall
	Blobs   []wavePreparedBlob
}

// The assignment reader can select privately prepared bytes. No constructor
// needs its new assignment/decision/request to have been published first.
func prepareReviewFamilyBytes(limit int, waveID string, calls []preparedCall, assignmentOrder []store.ContentRef, mode string, interaction *string, base time.Time, assignment func(store.ContentRef) (AssignmentV1, error)) (preparedReviewFamily, error) {
	result := preparedReviewFamily{Calls: append([]preparedCall(nil), calls...)}
	waveMode := mode
	if waveMode == "automatic_fallback" {
		waveMode = "profile_policy"
	}
	wave, planned, err := prepareBoundedReviewWaveBytes(waveID, calls, assignmentOrder, base, waveMode, interaction, limit)
	if err != nil {
		return result, err
	}
	result.WaveRef, result.Blobs = wave.Ref, []wavePreparedBlob{wave}
	inputs := make([]parallelCallInput, len(calls))
	for i := range result.Calls {
		if assignment == nil {
			return result, errors.New("private Review family lacks its captured assignment reader")
		}
		value, err := assignment(calls[i].AssignmentRef)
		if err != nil {
			return result, err
		}
		if value.TaskRef == "" {
			return result, errors.New("private Review family assignment differs from its captured call")
		}
		result.Calls[i].Call, result.Calls[i].WaveRef = planned[i], wave.Ref
		prefix := planned[i].GroupRef
		if prefix == "" {
			prefix = value.TaskRef
		}
		inputs[i] = parallelCallInput{TaskRef: value.TaskRef, AssignmentRef: calls[i].AssignmentRef, PrefixKey: prefix, FollowerOffsetMS: int(planned[i].PlannedStart.Sub(base).Milliseconds())}
	}
	plan, err := buildParallelCallPlan(parallelPlanInput{StageRef: "review", CallFamilyRef: waveID, Mode: mode, InteractionRef: interaction, ConfiguredMaxParallelCalls: limit, AssignmentWaveRef: wave.Ref}, inputs)
	if err != nil || plan == nil {
		return result, err
	}
	blob, err := prepareWaveJSON(plan)
	if err != nil {
		return result, err
	}
	result.Plan, result.PlanRef = plan, blob.Ref
	result.Blobs = append(result.Blobs, blob)
	return result, nil
}

var errReviewCallNotLaunched = errors.New("Review call canceled before dispatch")

// Bounded publication fault seam; ordinary execution leaves it nil.
var reviewAttemptPublicationFault func(reviewAttemptWire) error

func executeAttempt(ctx context.Context, storage *store.Store, reviewSchema []byte, call preparedCall, actual time.Time, starts *sync.Map) attemptResult {
	attempt := reviewAttemptWire{AttemptSchema: ReviewAttemptArtifactV3, AttemptRef: fmt.Sprintf("attempt-%s-%04d", call.Role.RoleID, call.AttemptNumber), Role: call.Role.RoleID, TargetRef: call.Target.TargetRef, TargetPosition: call.TargetPosition, RecoveryInteractionRef: call.RecoveryInteractionRef, ResolvedTarget: call.Target, AssignmentRef: call.AssignmentRef, AssignmentDecisionRef: call.AssignmentDecisionRef, RequestRef: call.RequestRef, AssignmentWaveRef: call.WaveRef, SamePrefixGroupRef: call.Call.GroupRef, LeaderCallRef: call.Call.LeaderCallRef, PlannedStart: call.Call.PlannedStart.Format(time.RFC3339Nano), ActualStart: actual.Format(time.RFC3339Nano), ExecutionSource: "fresh", RoutingSource: call.RoutingSource, Availability: "other_failure", ParseStatus: "absent"}
	result := attemptResult{RoleIndex: call.RoleIndex, TargetPosition: call.TargetPosition, Attempt: attempt, Components: []ArtifactRef{}, Cleanup: inference.NoLaunchCleanup(attempt.AttemptRef)}
	result.Cleanup.ClientRef = call.Target.Client.ClientRef
	result.Attempt.SchemaSHA256 = call.Envelope.ResponseContract.SHA256
	fail := func(err error) attemptResult { result.Err = err; return result }
	if ctx.Err() != nil {
		return fail(errors.Join(errReviewCallNotLaunched, publishInvocationNotEntered(ctx, attempt.AttemptRef, call.RequestRef, call.Target.TargetRef)))
	}
	if call.Envelope.RequestSchema == request.ExecutorRequestSchemaV8 {
		// Native v8 builders own fixture closure and initial response admission;
		// the captured projection and target executor kind become evidence and
		// the resolution/manifest/request are not re-admitted at dispatch.
		generation, err := materializeCapturedGenerationAttemptV8(storage, call.Envelope.ResponseContract, call.Target)
		if err != nil {
			return fail(err)
		}
		applyGenerationEvidenceReview(&result.Attempt, generation)
	} else {
		if _, err := validateFixtureAttemptAuthority(storage, call.Target, call.Envelope, call.BundleBinding); err != nil {
			return fail(err)
		}
		generation, err := materializeGenerationAttempt(storage, call.Envelope.ResponseContract, call.Target)
		if err != nil {
			return fail(err)
		}
		applyGenerationEvidenceReview(&result.Attempt, generation)
	}
	contractRef, err := storage.PutBlob(reviewSchema)
	if err != nil {
		return fail(err)
	}
	result.Attempt.ResponseContractRef = contractRef
	if call.Call.LeaderCallRef != "" && call.Call.LeaderCallRef != call.Call.CallRef {
		if value, ok := starts.Load(call.Call.LeaderCallRef); ok {
			offset := actual.Sub(value.(time.Time)).Milliseconds()
			result.Attempt.ObservedOffsetFromLeaderMS = &offset
		}
	}
	providerRef := store.ContentRef{}
	if ctx.Err() != nil {
		return fail(errors.Join(errReviewCallNotLaunched, publishInvocationNotEntered(ctx, attempt.AttemptRef, call.RequestRef, call.Target.TargetRef)))
	}
	attemptRun, processRef, dispatchErr := dispatchInferenceAttemptV2(ctx, storage, call.Target, call.Envelope, call.Canonical, call.BundleBinding, result.Attempt.AttemptRef)
	result.Cleanup = attemptRun.Cleanup.ForAttempt(result.Attempt.AttemptRef)
	result.CleanupDone = attemptRun.CleanupDone
	if dispatchErr != nil {
		return fail(dispatchErr)
	}
	result.RunOutcome = attemptRun.Outcome
	result.Attempt.ProcessObservationRef = &processRef
	result.Components = append(result.Components, ArtifactRef{InferenceProcessArtifactV2, processRef})
	wrapped := inference.ObservationV2(seamTargetFor(call.Target, call.Envelope.ResponseContract), attemptRun.Admitted, attemptRun.Evidence)
	// The initial Review layer alone stamps eligible fallback triggers.
	if isFallbackTrigger(attemptRun.Outcome) {
		result.PreInferenceFailure = attemptRun.Outcome
		result.Attempt.PreInferenceFailure = attemptRun.Outcome
		wrapped.PreInferenceFailure = attemptRun.Outcome
	}
	wrap := materializeWrapperFactV2(wrapped)
	switch wrapped.Availability {
	case "provider_content":
		providerRef, err = storage.PutBlob(wrapped.ProviderContent)
		if err != nil {
			return fail(err)
		}
		wrap.ProviderContent, result.Attempt.ProviderContentRef = &providerRef, &providerRef
		result.Components = append(result.Components, ArtifactRef{"chorus-review.provider-content.v1", providerRef})
		result.Attempt.Availability = "provider_content"
	}
	wrapBytes, _ := json.Marshal(wrap)
	wrapRef, err := storage.PutBlob(wrapBytes)
	if err != nil {
		return fail(err)
	}
	result.Attempt.WrapperObservationRef = &wrapRef
	result.Components = append(result.Components, ArtifactRef{InferenceObservationArtifactV2, wrapRef})
	var designated *store.ContentRef
	if result.Attempt.Availability == "provider_content" && len(wrapped.ProviderContent) > 0 {
		designated = result.Attempt.ProviderContentRef
	}
	var canonicalFact review.ParseFact
	canonical := func(data []byte) (any, error) {
		fact, value := review.Decode(data)
		canonicalFact = fact
		if !fact.Parsed || value == nil {
			return nil, errors.New("Review canonical admission failed")
		}
		return *value, nil
	}
	admission, err := admitModelCall(storage, result.Attempt.AttemptRef, result.Attempt.RequestRef, call.Envelope.ResponseContract, wrapped, designated, canonical, nil)
	if err != nil {
		return fail(err)
	}
	admissionRef, err := publishModelCallAdmission(storage, admission.Fact)
	if err != nil {
		return fail(err)
	}
	applyAdmissionEvidenceReview(&result.Attempt, call.Envelope.ResponseContract, admission, admissionRef)
	result.AdmissionOutcome = admission.Fact.Outcome
	result.Attempt.ParseStatus = legacyParseStatus(admission.Fact.Outcome)
	fact := canonicalFact
	if fact.SchemaVersion == 0 {
		fact = review.Parse(nil) // no designated content reached the canonical parser
	}
	var parsed *review.Response
	if admission.Fact.Outcome == "accepted" {
		value := admission.Value.(review.Response)
		parsed = &value
		result.Attempt.FindingCount = len(value.Findings)
		result.Attempt.StructuredValueRef = admission.Fact.StructuredValueRef
		result.Components = append(result.Components, ArtifactRef{"chorus-review.review-structured-value.v1", *admission.Fact.StructuredValueRef})
	}
	factBytes, _ := json.Marshal(fact)
	parseRef, err := storage.PutBlob(factBytes)
	if err != nil {
		return fail(err)
	}
	result.Attempt.ParseFactRef = parseRef
	result.Components = append(result.Components, ArtifactRef{"chorus-review.review-parse-fact.v1", parseRef})
	result.Parsed = parsed
	return result
}

func normalizeReviewFromRoles(preparedRoles []catalog.PreparedRole, sources []catalog.MaterializedSource, roles []roleResult) normalize.Result {
	slots := []normalize.Slot{}
	for i, r := range roles {
		if r.Selected != nil {
			slots = append(slots, normalize.Slot{Role: preparedRoles[i].Role.RoleID, Response: r.Selected.Parsed})
		} else if r.Operator != nil {
			slots = append(slots, normalize.Slot{Role: preparedRoles[i].Role.RoleID, Response: r.Operator.Parsed})
		} else {
			slots = append(slots, normalize.Slot{Role: preparedRoles[i].Role.RoleID, Failed: true})
		}
	}
	selected, aliases := []normalize.Source{}, []normalize.Alias{}
	for _, source := range sources {
		if source.Content != nil {
			selected = append(selected, normalize.Source{SourceRef: source.SourceRef, Content: source.Content})
			aliases = append(aliases, normalize.Alias{Alias: source.RequestAlias, SourceRef: source.SourceRef})
		}
	}
	return normalize.Run(slots, selected, aliases)
}
func materializePlanSupport(storage *store.Store, e plansupport.Evaluation) (planSupportWire, error) {
	convert := func(r plansupport.Result) (planSupportResultWire, error) {
		w := planSupportResultWire{Requirement: r.Requirement, State: r.State, Selection: r.Selection, Diagnostics: r.Diagnostics}
		if r.Contract != nil {
			// A mapped result carries its exact admitted canonical bytes;
			// the built-in lane keeps its ordinary whole-contract marshal.
			data := r.ContractBytes
			if data == nil {
				data, _ = json.Marshal(r.Contract)
			}
			ref, err := storage.PutBlob(data)
			if err != nil {
				return w, err
			}
			w.ContractRef = &ref
		}
		if r.Document != nil {
			data := r.DocumentBytes
			if data == nil {
				data, _ = json.Marshal(r.Document)
			}
			ref, err := storage.PutBlob(data)
			if err != nil {
				return w, err
			}
			w.DocumentRef = &ref
		}
		return w, nil
	}
	goal, err := convert(e.GoalContract)
	if err != nil {
		return planSupportWire{}, err
	}
	guidance, err := convert(e.ProjectGuidance)
	if err != nil {
		return planSupportWire{}, err
	}
	return planSupportWire{"chorus-review.plan-support.v1", goal, guidance}, nil
}
func rawNativeGuidance(p catalog.Prepared, sourceRef string) bool {
	return p.ProjectGuidance != nil && p.ProjectGuidance.Type == "cr-native" && p.ProjectGuidance.SourceRef == sourceRef
}
func requiredFocusUnavailable(required []string, sources []catalog.MaterializedSource) bool {
	for _, role := range required {
		available := false
		for _, s := range sources {
			if s.ArtifactRole == role && s.Content != nil {
				available = true
			}
		}
		if !available {
			return true
		}
	}
	return false
}
func publish(writer *store.RunWriter, state State, at time.Time, event store.Event) error {
	if err := validateState(state); err != nil {
		return err
	}
	// Root creation binds its v2 session after recording root facts; its
	// run_created fact carries revision one. Reopened runs bind the admitted
	// prefix under writer custody before publishing their next transition.
	if writer.RunLogV2Session() != nil {
		return appendAdmittedRunLogV2(writer, nil, "", at, "revision_recorded", nil, nil, []store.ContentRef{}, map[string]any{"revision": state.Run.Revision})
	}
	return nil
}

func waitUntil(ctx context.Context, at time.Time) {
	delay := time.Until(at)
	if delay <= 0 {
		return
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}
func newUUID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	raw[6] = (raw[6] & 0x0f) | 0x40
	raw[8] = (raw[8] & 0x3f) | 0x80
	v := hex.EncodeToString(raw[:])
	return fmt.Sprintf("%s-%s-%s-%s-%s", v[:8], v[8:12], v[12:16], v[16:20], v[20:]), nil
}
func stringPtr(v string) *string { return &v }
