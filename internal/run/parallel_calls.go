package run

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/responsecontract"
	"github.com/wikey/chorus-review/internal/store"
	productschemas "github.com/wikey/chorus-review/schemas"
	"go.yaml.in/yaml/v3"
)

const ParallelCallPlanArtifactV1 = "chorus-review.parallel-call-plan.v1"

type ParallelCallPlanV1 struct {
	ParallelCallPlanSchema     string                `json:"parallel_call_plan_schema"`
	PlanRef                    string                `json:"plan_ref"`
	StageRef                   string                `json:"stage_ref"`
	CallFamilyRef              string                `json:"call_family_ref"`
	Mode                       string                `json:"mode"`
	InteractionRef             *string               `json:"interaction_ref"`
	ConfiguredMaxParallelCalls int                   `json:"configured_max_parallel_calls"`
	AssignmentWaveRef          store.ContentRef      `json:"assignment_wave_ref"`
	Batches                    []ParallelCallBatchV1 `json:"batches"`
}

type ParallelCallBatchV1 struct {
	BatchRef   string                  `json:"batch_ref"`
	BatchIndex int                     `json:"batch_index"`
	Calls      []ParallelPlannedCallV1 `json:"calls"`
}

type ParallelPlannedCallV1 struct {
	TaskRef          string           `json:"task_ref"`
	AssignmentRef    store.ContentRef `json:"assignment_ref"`
	CallPosition     int              `json:"call_position"`
	BatchPosition    int              `json:"batch_position"`
	LeaderTaskRef    string           `json:"leader_task_ref"`
	FollowerOffsetMS int              `json:"follower_offset_ms"`
}

type parallelCallInput struct {
	TaskRef          string
	AssignmentRef    store.ContentRef
	PrefixKey        string
	FollowerOffsetMS int
}

type parallelPlanInput struct {
	StageRef, CallFamilyRef, Mode string
	InteractionRef                *string
	ConfiguredMaxParallelCalls    int
	AssignmentWaveRef             store.ContentRef
}

func buildParallelCallPlan(input parallelPlanInput, calls []parallelCallInput) (*ParallelCallPlanV1, error) {
	if err := validateParallelPlanInput(input); err != nil {
		return nil, err
	}
	if input.AssignmentWaveRef != (store.ContentRef{}) && !validContentRef(input.AssignmentWaveRef) {
		return nil, errors.New("invalid assignment wave ref")
	}
	seenTasks, seenRefs := map[string]bool{}, map[string]bool{}
	for _, call := range calls {
		if strings.TrimSpace(call.TaskRef) == "" || strings.TrimSpace(call.PrefixKey) == "" || !validContentRef(call.AssignmentRef) || call.FollowerOffsetMS < 0 || seenTasks[call.TaskRef] || seenRefs[call.AssignmentRef.BlobRef] {
			return nil, errors.New("invalid or duplicate parallel call input")
		}
		seenTasks[call.TaskRef], seenRefs[call.AssignmentRef.BlobRef] = true, true
	}
	// Absence is internal, after validation; it allocates no durable identity.
	if len(calls) == 0 {
		return nil, nil
	}
	if !validContentRef(input.AssignmentWaveRef) {
		return nil, errors.New("parallel family lacks an assignment wave")
	}
	plan := &ParallelCallPlanV1{ParallelCallPlanSchema: ParallelCallPlanArtifactV1, PlanRef: input.CallFamilyRef + "-parallel-plan", StageRef: input.StageRef, CallFamilyRef: input.CallFamilyRef, Mode: input.Mode, InteractionRef: input.InteractionRef, ConfiguredMaxParallelCalls: input.ConfiguredMaxParallelCalls, AssignmentWaveRef: input.AssignmentWaveRef, Batches: []ParallelCallBatchV1{}}
	limit := input.ConfiguredMaxParallelCalls
	if limit == 0 || limit > len(calls) {
		limit = len(calls)
	}
	for start := 0; start < len(calls); {
		end := start + min(limit, len(calls)-start)
		batch := ParallelCallBatchV1{BatchRef: fmt.Sprintf("%s-batch-%06d", plan.PlanRef, len(plan.Batches)+1), BatchIndex: len(plan.Batches) + 1, Calls: []ParallelPlannedCallV1{}}
		leaders := map[string]string{}
		for i := start; i < end; i++ {
			call := calls[i]
			leader, found := leaders[call.PrefixKey]
			offset := call.FollowerOffsetMS
			if !found {
				leader, offset = call.TaskRef, 0
				leaders[call.PrefixKey] = leader
			}
			batch.Calls = append(batch.Calls, ParallelPlannedCallV1{call.TaskRef, call.AssignmentRef, i + 1, i - start + 1, leader, offset})
		}
		plan.Batches = append(plan.Batches, batch)
		start = end
	}
	return plan, ValidateParallelCallPlan(*plan)
}

func validateParallelPlanInput(input parallelPlanInput) error {
	if input.StageRef != "review" && input.StageRef != "framing" && input.StageRef != "options" || strings.TrimSpace(input.CallFamilyRef) == "" || input.ConfiguredMaxParallelCalls < 0 {
		return errors.New("invalid parallel plan stage, family or capacity")
	}
	switch input.Mode {
	case "profile_policy", "automatic_fallback":
		if input.InteractionRef != nil {
			return errors.New("profile/fallback plan must not claim an operator interaction")
		}
	case "review_control", "recovery":
		if input.InteractionRef == nil || strings.TrimSpace(*input.InteractionRef) == "" {
			return errors.New("operator-authorized plan requires its interaction")
		}
	default:
		return errors.New("invalid parallel plan mode")
	}
	if (input.Mode == "review_control" || input.Mode == "automatic_fallback") && input.StageRef != "review" {
		return errors.New("Review-only parallel plan mode")
	}
	return nil
}

// ValidateParallelCallPlan checks value invariants. DecodeParallelCallPlan also
// checks exact wire shape and field presence before this validator is reached.
func ValidateParallelCallPlan(plan ParallelCallPlanV1) error {
	if err := validateParallelPlanInput(parallelPlanInput{plan.StageRef, plan.CallFamilyRef, plan.Mode, plan.InteractionRef, plan.ConfiguredMaxParallelCalls, plan.AssignmentWaveRef}); err != nil {
		return err
	}
	if plan.ParallelCallPlanSchema != ParallelCallPlanArtifactV1 || strings.TrimSpace(plan.PlanRef) == "" || !validContentRef(plan.AssignmentWaveRef) || len(plan.Batches) == 0 || plan.ConfiguredMaxParallelCalls == 0 && len(plan.Batches) != 1 {
		return errors.New("invalid parallel plan identity, wave or batches")
	}
	batches, tasks, assignments := map[string]bool{}, map[string]bool{}, map[string]bool{}
	position := 0
	for i, batch := range plan.Batches {
		if strings.TrimSpace(batch.BatchRef) == "" || batches[batch.BatchRef] || batch.BatchIndex != i+1 || len(batch.Calls) == 0 {
			return errors.New("invalid or noncontiguous parallel batch")
		}
		batches[batch.BatchRef] = true
		if limit := plan.ConfiguredMaxParallelCalls; limit > 0 && (len(batch.Calls) > limit || i < len(plan.Batches)-1 && len(batch.Calls) != limit) {
			return errors.New("parallel batches violate exact contiguous partitioning")
		}
		leaders := map[string]bool{}
		for j, call := range batch.Calls {
			position++
			if strings.TrimSpace(call.TaskRef) == "" || tasks[call.TaskRef] || !validContentRef(call.AssignmentRef) || assignments[call.AssignmentRef.BlobRef] || call.CallPosition != position || call.BatchPosition != j+1 || call.FollowerOffsetMS < 0 {
				return errors.New("invalid or duplicate planned call position/identity")
			}
			// Timer representation constrains offsets, not stage call capacity.
			if int64(call.FollowerOffsetMS) > int64(^uint64(0)>>1)/int64(time.Millisecond) {
				return errors.New("captured follower offset exceeds duration representation")
			}
			tasks[call.TaskRef], assignments[call.AssignmentRef.BlobRef] = true, true
			if call.LeaderTaskRef == call.TaskRef {
				if call.FollowerOffsetMS != 0 {
					return errors.New("parallel prefix leader must have zero offset")
				}
				leaders[call.TaskRef] = true
			} else if !leaders[call.LeaderTaskRef] {
				return errors.New("parallel follower must reference an earlier leader in the same batch")
			}
		}
	}
	if plan.Mode == "automatic_fallback" && position != 1 {
		return errors.New("automatic fallback plan must contain one successor")
	}
	return nil
}

var parallelPlanSchemaBytes = sync.OnceValues(func() ([]byte, error) {
	return productschemas.Read("parallel-call-plan-v1.schema.json")
})

func DecodeParallelCallPlan(data []byte) (ParallelCallPlanV1, error) {
	var plan ParallelCallPlanV1
	if err := validateUniqueJSON(data); err != nil {
		return plan, err
	}
	schema, err := parallelPlanSchemaBytes()
	if err != nil {
		return plan, err
	}
	if err = responsecontract.Decode(schema, data, &plan); err != nil {
		return plan, fmt.Errorf("invalid parallel call plan wire: %w", err)
	}
	return plan, ValidateParallelCallPlan(plan)
}

func validateUniqueJSON(data []byte) error {
	if !json.Valid(data) {
		return errors.New("expected one JSON value")
	}
	// YAML's duplicate-key check is used only on already-valid JSON. Number
	// interpretation for the actual contract remains the JSON decoder's job.
	var duplicateCheck any
	return yaml.Unmarshal(data, &duplicateCheck)
}

func capturedStageParallelism(profile catalog.Profile, stage string) (int, error) {
	var limit int
	switch stage {
	case "review":
		limit = profile.ReviewChorus.MaxParallelCalls
	case "framing":
		if profile.FramingChorus == nil {
			return 0, errors.New("Framing stage is disabled")
		}
		limit = profile.FramingChorus.MaxParallelCalls
	case "options":
		if profile.OptionsChorus == nil {
			return 0, errors.New("Options stage is disabled")
		}
		limit = profile.OptionsChorus.MaxParallelCalls
	default:
		return 0, errors.New("unregistered parallel stage")
	}
	if limit < 0 {
		return 0, errors.New("invalid captured stage capacity")
	}
	return limit, nil
}

func readParallelProfile(reader *store.Store, state State, resolution ConfigurationResolutionV6) (catalog.Profile, error) {
	var profile catalog.Profile
	refuse := func(reason string) (catalog.Profile, error) {
		binding, _ := readJSON[BundleBindingV1](reader, state.Configuration.BundleBinding.Content)
		return catalog.Profile{}, fmt.Errorf("parallel_capture_incompatible: %s; continue with the run's captured original bundle at %q (binding %s)", reason, binding.PhysicalRoot, state.Configuration.BundleBinding.Content.BlobRef)
	}
	data, err := reader.ReadBlob(resolution.EffectiveProfile.ResolvedProfileRef)
	if err != nil {
		return profile, err
	}
	if validateUniqueJSON(data) != nil || json.Unmarshal(data, &profile) != nil || profile.ProfileID != resolution.EffectiveProfile.ProfileID || profile.Version != resolution.EffectiveProfile.ProfileVersion {
		return refuse("invalid or inconsistent resolved profile")
	}
	if profile.Version < 3 {
		return refuse("profile version predates version 3")
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(data, &fields) != nil {
		return refuse("invalid resolved profile object")
	}
	for _, stage := range []string{"review_chorus", "framing_chorus", "options_chorus"} {
		raw, present := fields[stage]
		if stage != "review_chorus" && (!present || bytes.Equal(bytes.TrimSpace(raw), []byte("null"))) {
			continue
		}
		var block map[string]json.RawMessage
		if !present || json.Unmarshal(raw, &block) != nil {
			return refuse(stage + " is missing or malformed")
		}
		var value *int
		effective, exists := block["max_parallel_calls"]
		if !exists || json.Unmarshal(effective, &value) != nil || value == nil || *value < 0 {
			return refuse(stage + " lacks an explicit non-negative effective max_parallel_calls")
		}
	}
	return profile, nil
}

// Only an actually selected, still-required Wave plan is read here. Published
// results and irrelevant historical refs are not construction/admission inputs.
func validateSelectedCapturedPlanWire(reader *store.Store, position wavePosition) error {
	if position.PublishedResult.BlobRef != "" {
		return nil
	}
	if position.PlanRef.BlobRef != "" {
		wire, err := reader.ReadBlob(position.PlanRef)
		if err != nil {
			return err
		}
		var typed ParallelCallPlanV1
		decode := json.NewDecoder(bytes.NewReader(wire))
		decode.DisallowUnknownFields()
		if err := decode.Decode(&typed); err != nil {
			return err
		}
		if err := decode.Decode(new(any)); !errors.Is(err, io.EOF) {
			if err != nil {
				return err
			}
			return errors.New("selected captured plan has multiple JSON values")
		}
		if err := validateUniqueJSON(wire); err != nil {
			return err
		}
		// Recorded mode/schema/interaction labels supply no fresh policy. Actual
		// owner/member/decision/request/plan joins remain effect-owned.
	}
	for _, continuation := range position.Continuations {
		if continuation.Position != nil {
			if err := validateSelectedCapturedPlanWire(reader, *continuation.Position); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateCapturedParallelism(reader *store.Store, state State, acceptedRecovery ...*ReducedRunLog) error {
	var limitForStage func(string) (int, error)
	if state.Configuration.Resolution.ArtifactType == ConfigurationResolutionArtifactV8 {
		data, err := reader.ReadBlob(state.Configuration.Resolution.Content)
		if err != nil {
			return err
		}
		resolution, err := DecodeConfigurationResolutionV8(data)
		if err != nil {
			return errors.New("invalid captured v8 configuration resolution")
		}
		limitForStage = func(stage string) (int, error) {
			switch stage {
			case "review":
				return resolution.EffectiveProfile.ReviewMaxParallelCalls, nil
			case "framing":
				if resolution.EffectiveProfile.FramingMaxParallelCalls != nil {
					return *resolution.EffectiveProfile.FramingMaxParallelCalls, nil
				}
			case "options":
				if resolution.EffectiveProfile.OptionsMaxParallelCalls != nil {
					return *resolution.EffectiveProfile.OptionsMaxParallelCalls, nil
				}
			}
			return 0, errors.New("stage is disabled or unknown")
		}
	} else {
		resolution, err := readJSON[ConfigurationResolutionV6](reader, state.Configuration.Resolution.Content)
		if err != nil || ValidateConfigurationResolutionV6(resolution) != nil {
			return errors.New("invalid captured configuration resolution")
		}
		profile, err := readParallelProfile(reader, state, resolution)
		if err != nil {
			return err
		}
		limitForStage = func(stage string) (int, error) { return capturedStageParallelism(profile, stage) }
	}
	if len(acceptedRecovery) > 0 && acceptedRecovery[0] != nil {
		// Validate captured authority without confusing a recorded result's
		// missing assignment publication with eligibility to launch it again.
		projected, changed, err := projectRecordedReviewResultTail(reader, state, acceptedRecovery[0])
		if err != nil {
			return err
		}
		if changed {
			state.AssignmentExecution = projected // validator-only; Continue owns the guarded publication
		}
	}
	plans, families := map[string]bool{}, map[string]bool{}
	for _, step := range state.Steps {
		for _, input := range step.Inputs {
			if input.ArtifactType == "chorus-review.stage-call-plan.v1" {
				return errors.New("retired stage-call plan cannot authorize successor continuation; use the captured original bundle")
			}
			if input.ArtifactType != ParallelCallPlanArtifactV1 {
				continue
			}
			data, err := reader.ReadBlob(input.Content)
			if err != nil {
				return err
			}
			plan, err := DecodeParallelCallPlan(data)
			if err != nil {
				return err
			}
			if plans[plan.PlanRef] || families[plan.CallFamilyRef] {
				return errors.New("duplicate parallel plan/family authority")
			}
			plans[plan.PlanRef], families[plan.CallFamilyRef] = true, true
			limit, err := limitForStage(plan.StageRef)
			if err != nil {
				return err
			}
			if err = validateParallelPlanAuthorityWithLimit(reader, state, step, limit, plan); err != nil {
				return err
			}
			var log *ReducedRunLog
			if len(acceptedRecovery) > 0 {
				log = acceptedRecovery[0]
			}
			assignments, err := capturedParallelValidationRows(state.AssignmentExecution.Assignments, step, plan, log)
			if err != nil {
				return err
			}
			if _, err = selectParallelBatches(plan, assignments); err != nil {
				return err
			}
		}
	}
	return nil
}

// The caller has validated the actual plan, owner, wave, decision, capacity
// and offsets. This private selection view only lets preflight inspect a
// partially published batch. It neither changes live rows nor authorizes a
// replay: shared Wave effects still consume the original actual log/state and
// independent cleanup obligations. Every recorded start remains excluded.
func capturedParallelValidationRows(rows []AssignmentState, step StepState, plan ParallelCallPlanV1, log *ReducedRunLog) ([]AssignmentState, error) {
	view := append([]AssignmentState(nil), rows...)
	if log == nil {
		return view, nil
	}
	if plan.StageRef != step.StageRef {
		return nil, errors.New("parallel validation view differs from its actual owner")
	}
	planned := map[store.ContentRef]bool{}
	for _, batch := range plan.Batches {
		for _, call := range batch.Calls {
			if planned[call.AssignmentRef] {
				return nil, errors.New("parallel validation view repeats a planned member")
			}
			planned[call.AssignmentRef] = true
		}
	}
	for i, row := range view {
		if !planned[row.AssignmentArtifactRef] || row.Status != "running" || len(row.AttemptRefs) != 0 {
			continue
		}
		started := false
		for _, attempt := range log.Attempts {
			if attempt.Assignment != row.AssignmentArtifactRef {
				continue
			}
			if attempt.Step != step.StepRef || attempt.Wave != plan.AssignmentWaveRef {
				return nil, errors.New("parallel validation found a foreign started member")
			}
			started = true
		}
		for _, call := range log.Calls {
			if call.Assignment == row.AssignmentArtifactRef && (call.Step != step.StepRef || call.Wave != plan.AssignmentWaveRef) {
				return nil, errors.New("parallel validation found a foreign call member")
			}
		}
		if started {
			view[i].Status = "unresolved"
		} else {
			view[i].Status = "authorized"
		}
	}
	return view, nil
}

func validateParallelPlanAuthority(reader *store.Store, state State, step StepState, profile catalog.Profile, plan ParallelCallPlanV1) error {
	if err := ValidateParallelCallPlan(plan); err != nil {
		return err
	}
	limit, err := capturedStageParallelism(profile, plan.StageRef)
	if err != nil {
		return err
	}
	return validateParallelPlanAuthorityWithLimit(reader, state, step, limit, plan)
}

func validateParallelPlanAuthorityWithLimit(reader *store.Store, state State, step StepState, limit int, plan ParallelCallPlanV1) error {
	if err := ValidateParallelCallPlan(plan); err != nil {
		return err
	}
	if limit != plan.ConfiguredMaxParallelCalls || step.StageRef != plan.StageRef {
		return errors.New("parallel plan differs from captured stage authority")
	}
	wave, err := readJSON[AssignmentWaveV1](reader, plan.AssignmentWaveRef)
	mode := plan.Mode
	if mode == "automatic_fallback" {
		mode = "profile_policy"
	}
	if err != nil || wave.WaveSchema != AssignmentWaveArtifactV1 || wave.Mode != mode || !sameInteraction(wave.InteractionRef, plan.InteractionRef) {
		return errors.New("parallel plan differs from assignment wave authority")
	}
	found := false
	for _, entry := range state.AssignmentExecution.Waves {
		if entry.ArtifactRef == plan.AssignmentWaveRef && entry.WaveRef == wave.WaveRef {
			found = true
		}
	}
	if !found {
		return errors.New("parallel plan wave is not state-authorized")
	}
	byRef := map[string]AssignmentState{}
	for _, entry := range state.AssignmentExecution.Assignments {
		if _, exists := byRef[entry.AssignmentArtifactRef.BlobRef]; exists {
			return errors.New("duplicate assignment ref")
		}
		byRef[entry.AssignmentArtifactRef.BlobRef] = entry
	}
	flat := []ParallelPlannedCallV1{}
	for _, batch := range plan.Batches {
		flat = append(flat, batch.Calls...)
	}
	offsets := map[store.ContentRef]int64{}
	for _, offset := range wave.PlannedStartOffsets {
		if _, exists := offsets[offset.AssignmentRef]; exists || offset.OffsetMS < 0 {
			return errors.New("invalid or duplicate wave offset")
		}
		offsets[offset.AssignmentRef] = offset.OffsetMS
	}
	if len(offsets) != len(wave.AssignmentRefs) {
		return errors.New("incomplete wave offsets")
	}
	position := 0
	seen := map[store.ContentRef]bool{}
	for _, ref := range wave.AssignmentRefs {
		if seen[ref] {
			return errors.New("duplicate wave assignment")
		}
		seen[ref] = true
		entry, exists := byRef[ref.BlobRef]
		if !exists || entry.AssignmentArtifactRef != ref || entry.DecisionRef == nil {
			return errors.New("wave assignment is not state-authorized")
		}
		assignment, err := readJSON[AssignmentV1](reader, ref)
		if err != nil || validateAssignment(assignment) != nil || assignment.AssignmentRef != entry.AssignmentRef || assignment.ConfigurationResolutionRef != state.Configuration.Resolution.Content || assignment.StageRef != plan.StageRef || assignment.StepRef != step.StepRef {
			return errors.New("parallel assignment differs from captured stage/configuration")
		}
		decision, err := readJSON[AssignmentDecisionV1](reader, *entry.DecisionRef)
		if err != nil || validateAssignmentDecision(decision) != nil || decision.AssignmentRef != ref {
			return errors.New("invalid parallel assignment decision")
		}
		if plan.InteractionRef != nil {
			if decision.Source != "operator_cue" || decision.AnswerRef == nil {
				return errors.New("parallel call lacks operator authority")
			}
			answer, err := reader.ReadBlob(*decision.AnswerRef)
			if err != nil {
				return err
			}
			header, err := decodeStrict[cueHeader](answer)
			if err != nil || header.InteractionRef != *plan.InteractionRef {
				return errors.New("parallel call interaction differs from its answer")
			}
		}
		if decision.Action == "operator_supply_response" {
			continue
		}
		if position >= len(flat) || flat[position].AssignmentRef != ref || flat[position].TaskRef != assignment.TaskRef {
			return errors.New("parallel plan does not preserve complete authorized call order")
		}
		offset, present := offsets[ref]
		if !present || offset != int64(flat[position].FollowerOffsetMS) {
			return errors.New("parallel plan differs from captured wave offsets")
		}
		if plan.Mode == "automatic_fallback" && (assignment.AdvanceCause != "automatic" || assignment.PredecessorAssignmentRef == nil) {
			return errors.New("fallback plan lacks successor lineage")
		}
		position++
	}
	if position != len(flat) {
		return errors.New("parallel plan includes unauthorized calls")
	}
	return nil
}

func sameInteraction(a, b *string) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

// Selection retains original indexes and holes; it never refills an interrupted
// batch from later membership, and it does not dispose a recovery barrier.
func selectParallelBatches(plan ParallelCallPlanV1, assignments []AssignmentState) ([]ParallelCallBatchV1, error) {
	byRef := map[store.ContentRef]AssignmentState{}
	for _, entry := range assignments {
		byRef[entry.AssignmentArtifactRef] = entry
	}
	selected := []ParallelCallBatchV1{}
	for _, batch := range plan.Batches {
		pending := ParallelCallBatchV1{BatchRef: batch.BatchRef, BatchIndex: batch.BatchIndex, Calls: []ParallelPlannedCallV1{}}
		for _, call := range batch.Calls {
			entry, exists := byRef[call.AssignmentRef]
			if !exists || !assignmentStatus[entry.Status] || entry.Status == "planned" || entry.DecisionRef == nil || entry.DecisionRef.BlobRef == "" {
				return nil, errors.New("planned call lacks valid assignment authority")
			}
			if entry.Status == "running" && len(entry.AttemptRefs) == 0 {
				return nil, fmt.Errorf("parallel_dispatch_incomplete: %s has a started or uncertain call; automatic replay is refused", entry.AssignmentRef)
			}
			if entry.Status == "authorized" && len(entry.AttemptRefs) == 0 && entry.OperatorResponseRef == nil && entry.SelectedValueRef == nil {
				pending.Calls = append(pending.Calls, call)
			}
		}
		if len(pending.Calls) > 0 {
			selected = append(selected, pending)
		}
	}
	return selected, nil
}

type indexedParallelResult[T any] struct {
	Cleanup     inference.CleanupObservation        `json:"-"`
	CleanupDone <-chan inference.CleanupObservation `json:"-"`
	native      *nativeDispatchPreparation
	Call        ParallelPlannedCallV1
	Launched    bool
	Skipped     bool
	Value       T
	Err         error
}
type parallelResults[T any] struct {
	calls []ParallelPlannedCallV1
	slots []*indexedParallelResult[T]
}

func newParallelResults[T any](plan ParallelCallPlanV1) (*parallelResults[T], error) {
	results := &parallelResults[T]{}
	for _, batch := range plan.Batches {
		results.calls = append(results.calls, batch.Calls...)
	}
	results.slots = make([]*indexedParallelResult[T], len(results.calls))
	return results, nil
}

// insert is controller-owned. Its ordered slots are immediately available for
// state insertion/publication; waiting for ordered() is not a publication gate.
func (r *parallelResults[T]) insert(result indexedParallelResult[T]) error {
	i := result.Call.CallPosition - 1
	if i < 0 || i >= len(r.slots) || r.calls[i] != result.Call || r.slots[i] != nil {
		return errors.New("invalid, foreign or duplicate indexed parallel result")
	}
	r.slots[i] = &result
	return nil
}
func (r *parallelResults[T]) ordered() []indexedParallelResult[T] {
	out := []indexedParallelResult[T]{}
	for _, slot := range r.slots {
		if slot != nil {
			out = append(out, *slot)
		}
	}
	return out
}

// Bounded controller fault seam; ordinary execution leaves it nil.
var parallelControllerFault func(ParallelPlannedCallV1) error

var errCleanupCapacityUnestablished = errors.New("cleanup-capacity-unestablished")

func onlyCleanupCapacityRefusal(err error) bool {
	return onlyErrorCause(err, errCleanupCapacityUnestablished)
}

func onlyErrorCause(err, want error) bool {
	if err == want {
		return true
	}
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		causes := joined.Unwrap()
		if len(causes) == 0 {
			return false
		}
		for _, cause := range causes {
			if !onlyErrorCause(cause, want) {
				return false
			}
		}
		return true
	}
	if cause := errors.Unwrap(err); cause != nil {
		return onlyErrorCause(cause, want)
	}
	return false
}

// A continuation carries admitted coordinates, not permission to execute them.
// The common effect receiver still owns the actual current-authority joins.
type parallelPlannedStartKey struct{}

func capturedParallelPlannedStart(ctx context.Context) time.Time {
	value, _ := ctx.Value(parallelPlannedStartKey{}).(time.Time)
	return value
}

type parallelCapturedContinuation struct {
	ParentAssignment store.ContentRef
	RootAssignment   store.ContentRef
	PlanRef          store.ContentRef
	Plan             ParallelCallPlanV1
}

type parallelClosedMember[T any] struct {
	PlanRef        store.ContentRef
	Plan           ParallelCallPlanV1
	RootAssignment store.ContentRef
	Result         indexedParallelResult[T]
}

type parallelContinuationEffects[T any] struct {
	PlanRef        store.ContentRef
	Captured       []parallelCapturedContinuation
	NativeDeferred func(ParallelPlannedCallV1) bool
	// AfterPublish consumes invocation-local observations, even when an error
	// followed a durable fact. It runs after the publication and capacity locks.
	AfterPublish func()
	Before       func(ParallelCallPlanV1, ParallelCallBatchV1) error
	Closed       func(parallelClosedMember[T]) (*parallelCapturedContinuation, error)
}

// Preparation failures leave closed-peer publication available. A failed
// durable continuation publication has the same stop-writes effect as publish.
type parallelContinuationPublicationError struct{ Err error }

func (err parallelContinuationPublicationError) Error() string { return err.Err.Error() }
func (err parallelContinuationPublicationError) Unwrap() error { return err.Err }

// executeParallelBatches owns live capacity and original-batch barriers, never
// persisted work authority. Descendants retain their own captured plan slots.
func executeParallelBatches[T any](ctx context.Context, plan ParallelCallPlanV1, selected []ParallelCallBatchV1, beforeBatch func(ParallelCallBatchV1) error, execute func(context.Context, ParallelPlannedCallV1) indexedParallelResult[T], publish func(indexedParallelResult[T]) error, continuation ...parallelContinuationEffects[T]) ([]indexedParallelResult[T], error) {
	if len(continuation) > 1 {
		return nil, errors.New("parallel scheduler has multiple continuation effect receivers")
	}
	var effects parallelContinuationEffects[T]
	if len(continuation) == 1 {
		effects = continuation[0]
	}
	type planKey struct {
		ref, wave store.ContentRef
		name      string
	}
	type family struct {
		ref     store.ContentRef
		plan    ParallelCallPlanV1
		results *parallelResults[T]
	}
	type member struct {
		family *family
		call   ParallelPlannedCallV1
		root   store.ContentRef
	}
	families := map[planKey]*family{}
	familyOrder := []*family{}
	assignments := map[store.ContentRef]bool{}
	newFamily := func(value ParallelCallPlanV1, ref store.ContentRef) (*family, error) {
		key := planKey{ref, value.AssignmentWaveRef, value.PlanRef}
		if families[key] != nil {
			return nil, errors.New("parallel continuation repeats a captured plan")
		}
		results, err := newParallelResults[T](value)
		if err != nil {
			return nil, err
		}
		for _, call := range results.calls {
			if assignments[call.AssignmentRef] {
				return nil, errors.New("parallel continuation repeats a captured assignment")
			}
		}
		for _, call := range results.calls {
			assignments[call.AssignmentRef] = true
		}
		f := &family{ref, value, results}
		families[key] = f
		familyOrder = append(familyOrder, f)
		return f, nil
	}
	root, err := newFamily(plan, effects.PlanRef)
	if err != nil {
		return nil, err
	}
	ordered := func() []indexedParallelResult[T] {
		out := []indexedParallelResult[T]{}
		for _, f := range familyOrder {
			out = append(out, f.results.ordered()...)
		}
		return out
	}
	if err := restoredCleanupContextError(ctx); err != nil {
		return ordered(), err
	}
	maxMillis := int64(^uint64(0)>>1) / int64(time.Millisecond)
	duration := func(call ParallelPlannedCallV1) (time.Duration, error) {
		millis := int64(call.FollowerOffsetMS)
		if millis > maxMillis || millis < -maxMillis {
			return 0, errors.New("captured follower offset exceeds duration representation")
		}
		return time.Duration(millis) * time.Millisecond, nil
	}
	// Captured plan admission is not repeated. Duration conversion must precede
	// any batch effect, including for an already captured unlaunched descendant.
	selectedRoots := map[store.ContentRef]bool{}
	for _, batch := range selected {
		for _, call := range batch.Calls {
			if _, err := duration(call); err != nil {
				return nil, err
			}
			selectedRoots[call.AssignmentRef] = true
		}
	}
	register := func(next parallelCapturedContinuation, anchor, parent store.ContentRef, restoring bool) (member, error) {
		value := next.Plan
		if next.RootAssignment != anchor || !selectedRoots[anchor] || next.ParentAssignment == (store.ContentRef{}) || !restoring && next.ParentAssignment != parent || !validContentRef(next.PlanRef) || value.StageRef != plan.StageRef || value.Mode != "automatic_fallback" || value.ConfiguredMaxParallelCalls != plan.ConfiguredMaxParallelCalls || !validContentRef(value.AssignmentWaveRef) || len(value.Batches) != 1 || len(value.Batches[0].Calls) != 1 {
			return member{}, errors.New("parallel continuation differs from its captured parent, slot or capacity")
		}
		call := value.Batches[0].Calls[0]
		if call.CallPosition != 1 || call.BatchPosition != 1 || call.LeaderTaskRef != call.TaskRef || call.FollowerOffsetMS != 0 || call.AssignmentRef == next.ParentAssignment {
			return member{}, errors.New("parallel continuation lacks its captured single-member coordinates")
		}
		if _, err := duration(call); err != nil {
			return member{}, err
		}
		f, err := newFamily(value, next.PlanRef)
		if err != nil {
			return member{}, err
		}
		return member{f, call, anchor}, nil
	}
	captured := map[store.ContentRef]member{}
	for _, next := range effects.Captured {
		if _, duplicate := captured[next.RootAssignment]; duplicate {
			return ordered(), errors.New("parallel original slot has multiple captured continuations")
		}
		work, err := register(next, next.RootAssignment, next.ParentAssignment, true)
		if err != nil {
			return ordered(), err
		}
		captured[next.RootAssignment] = work
	}
	child, cancel := context.WithCancel(ctx)
	defer cancel()
	capacity := newCleanupCapacityGate(child, plan.ConfiguredMaxParallelCalls)
	defer capacity.stopLaunches()
	launchCtx := capacity.launchCtx
	physicalCall := func(work member) cleanupCapacityCall {
		return cleanupCapacityCall{work.call.AssignmentRef.BlobRef + "@" + work.family.plan.AssignmentWaveRef.BlobRef, work.call.TaskRef, work.family.plan.CallFamilyRef}
	}
	observe := func(work member, proof inference.CleanupObservation) inference.CleanupObservation {
		return capacity.observe(physicalCall(work), proof)
	}
	var fatal error
	writable := true
	fail := func(err error, publication bool) {
		fatal = errors.Join(fatal, err)
		if publication {
			writable = false
		}
		cancel()
	}
	for _, batch := range selected {
		if launchCtx.Err() != nil {
			break
		}
		if beforeBatch != nil {
			if err := beforeBatch(batch); err != nil {
				return ordered(), err
			}
		}
		type completion struct {
			work   member
			result indexedParallelResult[T]
		}
		type cleanupClosed struct {
			work  member
			proof inference.CleanupObservation
		}
		closed := make(chan completion, len(batch.Calls))
		cleanupEvents := make(chan cleanupClosed, len(batch.Calls))
		var workers sync.WaitGroup
		pending, active := 0, 0
		completed := map[store.ContentRef]bool{}
		launch := func(work []member) {
			type startSignal struct {
				at    time.Time
				ready chan struct{}
			}
			starts := map[string]*startSignal{}
			selectedTasks := map[string]bool{}
			for _, value := range work {
				selectedTasks[value.call.TaskRef] = true
			}
			origin := time.Now()
			for _, value := range work {
				call := value.call
				if starts[call.LeaderTaskRef] != nil {
					continue
				}
				signal := &startSignal{at: origin, ready: make(chan struct{})}
				if !selectedTasks[call.LeaderTaskRef] {
					close(signal.ready)
				}
				starts[call.LeaderTaskRef] = signal
			}
			for _, value := range work {
				pending++
				workers.Add(1)
				go func(work member) {
					defer workers.Done()
					call := work.call
					skipped := indexedParallelResult[T]{Call: call, Skipped: true, Cleanup: inference.NoLaunchCleanup(call.TaskRef)}
					notEntered := func() error {
						if effects.NativeDeferred != nil && effects.NativeDeferred(call) {
							return nil
						}
						return publishPlannedInvocationNotEntered(child, call, work.family.plan.AssignmentWaveRef)
					}
					if launchCtx.Err() != nil {
						skipped.Err = notEntered()
						closed <- completion{work, skipped}
						return
					}
					signal := starts[call.LeaderTaskRef]
					if call.LeaderTaskRef == call.TaskRef {
						signal.at = time.Now()
						close(signal.ready)
					}
					select {
					case <-launchCtx.Done():
						skipped.Err = notEntered()
						closed <- completion{work, skipped}
						return
					case <-signal.ready:
					}
					delay, _ := duration(call)
					waitUntil(launchCtx, signal.at.Add(delay))
					if launchCtx.Err() != nil {
						skipped.Err = notEntered()
						closed <- completion{work, skipped}
						return
					}
					workCtx := inference.WithCleanupBoundary(child, capacity.boundary(physicalCall(work)))
					workCtx = context.WithValue(workCtx, parallelPlannedStartKey{}, signal.at.Add(delay))
					result := execute(workCtx, call)
					if result.native == nil {
						result.Cleanup = observe(work, result.Cleanup)
					}
					closed <- completion{work, result}
				}(value)
			}
		}
		initial := []member{}
		for _, call := range batch.Calls {
			if next, ok := captured[call.AssignmentRef]; ok {
				initial = append(initial, next)
			} else {
				initial = append(initial, member{root, call, call.AssignmentRef})
			}
		}
		// Original members retain their common batch origin/leader relationships.
		// A captured descendant retains its own plan and zero-offset call instead.
		original := []member{}
		for _, work := range initial {
			if work.family == root {
				original = append(original, work)
			}
		}
		launch(original)
		for _, work := range initial {
			if work.family == root {
				continue
			}
			if effects.Before != nil {
				if err := effects.Before(work.family.plan, work.family.plan.Batches[0]); err != nil {
					var publication parallelContinuationPublicationError
					fail(err, errors.As(err, &publication))
					break
				}
			}
			launch([]member{work})
		}
		continueClosed := func(work member) {
			slot := work.family.results.slots[work.call.CallPosition-1]
			if effects.Closed == nil || slot == nil || completed[work.call.AssignmentRef] || slot.Skipped || !slot.Cleanup.Established() || fatal != nil || !writable || child.Err() != nil || capacity.err() != nil {
				return
			}
			completed[work.call.AssignmentRef] = true
			next, err := effects.Closed(parallelClosedMember[T]{work.family.ref, work.family.plan, work.root, *slot})
			if err != nil {
				var publication parallelContinuationPublicationError
				fail(err, errors.As(err, &publication))
				return
			}
			if next == nil || launchCtx.Err() != nil {
				return
			}
			successor, err := register(*next, work.root, work.call.AssignmentRef, false)
			if err != nil {
				fail(err, false)
				return
			}
			if effects.Before != nil {
				if err := effects.Before(successor.family.plan, successor.family.plan.Batches[0]); err != nil {
					var publication parallelContinuationPublicationError
					fail(err, errors.As(err, &publication))
					return
				}
			}
			launch([]member{successor})
		}
		for pending > 0 || active > 0 {
			select {
			case completion := <-cleanupEvents:
				active--
				slot := completion.work.family.results.slots[completion.work.call.CallPosition-1]
				if slot != nil {
					slot.Cleanup, slot.CleanupDone = completion.proof, nil
				}
				continueClosed(completion.work)
			case value := <-closed:
				pending--
				work, result := value.work, value.result
				if err := work.family.results.insert(result); err != nil {
					fail(err, false)
					continue
				}
				if result.Err != nil {
					fatal = errors.Join(fatal, result.Err)
					if result.native == nil && !onlyCleanupCapacityRefusal(result.Err) {
						cancel()
					}
				}
				if parallelControllerFault != nil && !result.Skipped {
					if err := parallelControllerFault(result.Call); err != nil {
						fail(err, false)
					}
				}
				if result.native != nil {
					var commit func() error
					if writable {
						commit = func() error { return publish(result) }
					}
					if err := capacity.settleScoped(physicalCall(work), result.Call.AssignmentRef, result.native, result.Cleanup, commit); err != nil {
						fail(err, true)
					}
					if commit != nil && effects.AfterPublish != nil {
						effects.AfterPublish()
					}
					continue
				}
				if writable {
					if err := publish(result); err != nil {
						fail(err, true)
					}
					if effects.AfterPublish != nil {
						effects.AfterPublish()
					}
				}
				if result.Cleanup.State != inference.CleanupActive {
					continueClosed(work)
					continue
				}
				if result.CleanupDone == nil || result.Cleanup.Deadline.IsZero() {
					proof := result.Cleanup
					proof.State, proof.Reason = inference.CleanupUnknown, "cleanup_live_wait_missing"
					proof = observe(work, proof)
					slot := work.family.results.slots[work.call.CallPosition-1]
					slot.Cleanup, slot.CleanupDone = proof, nil
					continue
				}
				active++
				workers.Add(1)
				go func(work member, result indexedParallelResult[T]) {
					defer workers.Done()
					proof := observe(work, waitCleanupTerminal(child, result.Cleanup, result.CleanupDone))
					cleanupEvents <- cleanupClosed{work, proof}
				}(work, result)
			}
		}
		workers.Wait()
		if fatal != nil || capacity.err() != nil {
			fatal = errors.Join(capacity.err(), fatal)
			break
		}
	}
	if fatal == nil {
		fatal = capacity.err()
	}
	return ordered(), fatal
}
