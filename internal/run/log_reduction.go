package run

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"reflect"
	"sort"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/store"
)

// ReducedRunLog is a projection of admitted entry envelopes and parsed facts.
// It is never persisted; later consumer replay tests determine which additional
// facts are needed to reproduce each former state-file consumer.
type ReducedRunLog struct {
	RunID, LayoutGeneration, ConfigurationIdentity, Status string
	RunRevision                                            int
	BlockedRoot                                            bool
	// CapturedGraphIdentity is the run's captured graph identity from its
	// run_created facts. It is the sole flow discriminator: empty means the
	// run keeps its earlier captured graph.
	CapturedGraphIdentity                    string
	Terminal                                 *ArtifactRef
	TerminalDisposition                      string `json:"-"`
	RootCaptureRef                           *store.ContentRef
	ConfigurationRefs                        []store.ContentRef
	Configuration                            ConfigurationState
	ReviewControl                            ReviewControlState
	AssignmentExecution                      AssignmentExecutionState
	SourcePackage                            SourcePackage
	ExpectedSources                          int
	SourceFragment                           []byte
	SourceFragmentIndex, SourceFragmentCount int
	SourceFragmentRef                        *store.ContentRef
	SourceFragmentActive                     bool
	NextInteractionNumber                    int
	PendingInteraction                       *PendingInteraction
	PendingAttemptArtifact                   string
	AttemptRanks                             map[store.ContentRef]int
	LastSequence                             int
	NextStepRef                              *string
	StepOrder                                []string
	Steps                                    map[string]ReducedLogStep
	Calls                                    []ReducedLogCall
	AssignmentWaves                          map[store.ContentRef]store.ContentRef
	Attempts                                 map[string]ReducedLogAttempt
	Waves                                    map[string]ReducedLogWave
	Interactions                             map[string]ReducedLogInteraction
	Artifacts                                map[string][]ArtifactRef
}

type ReducedLogStep struct {
	Stage, Status, Outcome    string
	Started                   bool
	Inputs, Outputs, Attempts []ArtifactRef
	ExpectedInputs            int
	Result                    *store.ContentRef
}

type ReducedLogCall struct {
	Step, Role, Target        string
	CompatibleTargets         []string
	Request, Assignment, Wave store.ContentRef
}

type ReducedLogAttempt struct {
	// Exact admitted-entry coordinates only; never serialized or a capability.
	start         *attemptResultBinding
	native        *nativeAttemptEntry
	nativeScope   *nativeScopedObservation
	nativeProcess store.ContentRef
	// Immutable operands of the exact Options close/association pair.
	nativeOptionsCapture                      *[]ArtifactRef
	Step, Target, Status, Outcome, Diagnostic string
	Request, Response                         *store.ContentRef
	Assignment, Wave                          store.ContentRef
	ClosedSequence                            int
}

type ReducedLogWave struct {
	Step, Status string
}

type AcceptedRecoverySupply struct {
	AssignmentIndex  int
	AdmissionFactRef store.ContentRef
}

type recordedInteractionRequest struct {
	Stage, Step string
	Sequence    int
	OutputIndex int
	Refs        []store.ContentRef
}

type ReducedLogInteraction struct {
	Requested         *recordedInteractionRequest `json:"-"`
	AnsweredSequence  int                         `json:"-"`
	Recovery          *ComputedRecoveryInteraction
	Capture           *store.ContentRef
	Supplies          []AcceptedRecoverySupply
	ScopedRetry       *acceptedScopedRetry
	Onward            *nativeOnwardDisclosure
	Revision          int64
	Presentation      any
	Actions           []any
	Open              bool
	RejectionReason   string
	StepPriorStatus   string
	Presented, Answer *store.ContentRef
}

type runLogEffect struct {
	kind  string
	apply func(*ReducedRunLog, store.RunLogEntryV2) error
}

// Keep the explicit array length independent of the store kind count. Adding a
// kind in store without supplying its effect makes this assignment fail to build.
var runLogEffects = [...]runLogEffect{
	{"run_created", reduceRunCreated},
	{"run_configured", reduceRunConfigured},
	{"source_recorded", reduceSourceRecorded},
	{"step_planned", reduceStepPlanned},
	{"step_refused", reduceStepRefused},
	{"stage_started", reduceStageStarted},
	{"step_inputs_recorded", reduceStepInputsRecorded},
	{"stage_finished", reduceStageFinished},
	{"assignment_recorded", reduceAssignmentRecorded},
	{"wave_recorded", reduceWaveRecorded},
	{"call_authorized", reduceCallAuthorized},
	{"attempt_started", reduceAttemptStarted},
	{"attempt_finished", reduceAttemptFinished},
	{"process_interrupted", reduceProcessInterrupted},
	{"attempt_artifacts_recorded", reduceAttemptArtifactsRecorded},
	{"wave_settled", reduceWaveSettled},
	{"interaction_requested", reduceInteractionRequested},
	{"interaction_answered", reduceInteractionAnswered},
	{"interaction_rejected", reduceInteractionRejected},
	{"artifact_published", reduceArtifactPublished},
	{"revision_recorded", reduceRevisionRecorded},
	{"run_terminal", reduceRunTerminal},
	{"attempt_scope_observed", reduceNativeAttemptScope},
	{"interaction_invalidated", reduceScopedRecoveryInvalidated},
}

var _ [store.RunLogKindCountV2]runLogEffect = runLogEffects

// ReduceRunLog consumes already admitted, parsed entries. It has no content
// reader, does not parse entry bytes, and does not compare a stored state file.
// The opener will call it while admitting entries; later consumers use its
// result rather than re-parsing or re-validating the same log.
func newReducedRunLog() ReducedRunLog {
	return ReducedRunLog{
		SourcePackage:       SourcePackage{SourceRecords: []SourceRecord{}},
		AssignmentExecution: AssignmentExecutionState{NextAssignmentNumber: 1, Assignments: []AssignmentState{}, Waves: []AssignmentWaveState{}},
		StepOrder:           []string{},
		Steps:               make(map[string]ReducedLogStep),
		Attempts:            make(map[string]ReducedLogAttempt),
		AssignmentWaves:     make(map[store.ContentRef]store.ContentRef),
		AttemptRanks:        make(map[store.ContentRef]int),
		Waves:               make(map[string]ReducedLogWave),
		Interactions:        make(map[string]ReducedLogInteraction),
		Artifacts:           make(map[string][]ArtifactRef),
	}
}

func (state *ReducedRunLog) applyEntry(entry store.RunLogEntryV2) error {
	var effect *runLogEffect
	for i := range runLogEffects {
		if runLogEffects[i].kind == entry.Kind {
			effect = &runLogEffects[i]
			break
		}
	}
	if effect == nil || effect.apply == nil {
		return fmt.Errorf("log entry %d has no reduction effect for %q", entry.Sequence, entry.Kind)
	}
	if state.RunID == "" && entry.Kind != "run_created" {
		return fmt.Errorf("log entry %d precedes run creation", entry.Sequence)
	}
	if state.RunID != "" && entry.Kind != "source_recorded" && entry.Kind != "run_configured" &&
		(len(state.SourcePackage.SourceRecords) != state.ExpectedSources || state.SourceFragmentActive) {
		return fmt.Errorf("log entry %d precedes completion of source capture", entry.Sequence)
	}
	if state.PendingAttemptArtifact != "" && entry.Kind != "attempt_artifacts_recorded" {
		return fmt.Errorf("log entry %d precedes artifact capture for attempt %s", entry.Sequence, state.PendingAttemptArtifact)
	}
	if entry.Kind != "step_inputs_recorded" {
		for step, item := range state.Steps {
			if len(item.Inputs) < item.ExpectedInputs {
				return fmt.Errorf("log entry %d precedes completion of step %s initial inputs", entry.Sequence, step)
			}
		}
	}
	if err := effect.apply(state, entry); err != nil {
		return fmt.Errorf("log entry %d (%s): %w", entry.Sequence, entry.Kind, err)
	}
	state.LastSequence = entry.Sequence
	return nil
}

func ReduceRunLog(entries []store.RunLogEntryV2) (ReducedRunLog, error) {
	state := newReducedRunLog()
	for _, entry := range entries {
		if err := state.applyEntry(entry); err != nil {
			return ReducedRunLog{}, err
		}
	}
	return state, nil
}

func fact(e store.RunLogEntryV2, key string) (any, error) {
	value, ok := e.Facts[key]
	if !ok || value == nil {
		return nil, fmt.Errorf("missing fact %s", key)
	}
	return value, nil
}

func factString(e store.RunLogEntryV2, key string, allowEmpty bool) (string, error) {
	value, err := fact(e, key)
	if err != nil {
		return "", err
	}
	text, ok := value.(string)
	if !ok || !allowEmpty && text == "" {
		return "", fmt.Errorf("invalid fact %s", key)
	}
	return text, nil
}

func factRevision(e store.RunLogEntryV2) (int64, error) {
	value, err := fact(e, "revision")
	if err != nil {
		return 0, err
	}
	var n int64
	switch v := value.(type) {
	case json.Number:
		n, err = v.Int64()
	case int64:
		n = v
	case int:
		n = int64(v)
	case float64: // Decoder users must use UseNumber; accept exact in-memory entries.
		if v < 1 || v > 1<<53 || math.Trunc(v) != v {
			return 0, errors.New("invalid fact revision")
		}
		n = int64(v)
	default:
		return 0, errors.New("invalid fact revision")
	}
	if err != nil || n < 1 {
		return 0, errors.New("invalid fact revision")
	}
	return n, nil
}

func factStrings(e store.RunLogEntryV2, key string) ([]string, error) {
	value, err := fact(e, key)
	if err != nil {
		return nil, err
	}
	values, ok := value.([]any)
	if !ok {
		return nil, fmt.Errorf("invalid fact %s", key)
	}
	result := make([]string, 0, len(values))
	for _, value := range values {
		text, ok := value.(string)
		if !ok || text == "" {
			return nil, fmt.Errorf("invalid fact %s", key)
		}
		result = append(result, text)
	}
	return result, nil
}

func refCount(e store.RunLogEntryV2, min, max int) error {
	if len(e.Refs) < min || len(e.Refs) > max {
		return fmt.Errorf("%s requires %d..%d refs, got %d", e.Kind, min, max, len(e.Refs))
	}
	return nil
}

func factNonnegativeInt(e store.RunLogEntryV2, key string) (int, error) {
	value, err := fact(e, key)
	if err != nil {
		return 0, err
	}
	return nonnegativeFactValue(value, key)
}

func nonnegativeFactValue(value any, key string) (int, error) {
	var err error
	var number int64
	switch v := value.(type) {
	case json.Number:
		number, err = v.Int64()
	case int:
		number = int64(v)
	case int64:
		number = v
	case float64:
		if math.Trunc(v) != v || v < 0 || v > 1<<53 {
			return 0, fmt.Errorf("invalid fact %s", key)
		}
		number = int64(v)
	default:
		return 0, fmt.Errorf("invalid fact %s", key)
	}
	if err != nil || number < 0 || number > math.MaxInt {
		return 0, fmt.Errorf("invalid fact %s", key)
	}
	return int(number), nil
}

func reduceRunCreated(state *ReducedRunLog, e store.RunLogEntryV2) error {
	id, err := factString(e, "run_id", false)
	if err != nil {
		return err
	}
	layout, err := factString(e, "layout_generation", false)
	if err != nil {
		return err
	}
	revision, err := factRevision(e)
	if err != nil || revision != 1 {
		return errors.New("root revision must be one")
	}
	blockedValue, err := fact(e, "pre_dispatch_blocked")
	blocked, ok := blockedValue.(bool)
	if err != nil || !ok {
		return errors.New("root must declare whether dispatch was blocked")
	}
	count, err := factNonnegativeInt(e, "source_count")
	if err != nil || count > catalog.MaxPresentedSources {
		return errors.New("invalid source count")
	}
	baseDir, err := factString(e, "source_base_dir", false)
	if err != nil {
		return err
	}
	if err := refCount(e, 9, math.MaxInt); err != nil {
		return err
	}
	if state.RunID != "" || e.LayoutGeneration == nil || layout != *e.LayoutGeneration {
		return errors.New("run creation or layout generation disagrees with the first entry")
	}
	resolutionType, err := factString(e, "configuration_artifact_type", false)
	if err != nil || resolutionType != ConfigurationResolutionArtifactV8 {
		return errors.New("invalid or missing root configuration_artifact_type")
	}
	// The captured graph identity is optional so runs created under the
	// earlier capture contract reduce unchanged; a present identity must be
	// one this code knows.
	identity := ""
	if value, exists := e.Facts["graph_identity"]; exists && value != nil {
		text, ok := value.(string)
		if !ok || (text != RunReviewCompletionGraphIdentityV1 && text != RunChosenAnswersGraphIdentityV1) {
			return errors.New("run creation has an unsupported graph identity")
		}
		identity = text
	}
	state.CapturedGraphIdentity = identity
	state.RunID, state.LayoutGeneration, state.Status = id, layout, "running"
	state.RunRevision = int(revision)
	state.BlockedRoot = blocked
	state.NextInteractionNumber = 1
	state.ExpectedSources, state.SourcePackage.SourceBaseDir = count, baseDir
	state.Configuration = ConfigurationState{
		Catalogs:      CatalogRefs{RootConfiguration: e.Refs[0], ReviewProfiles: e.Refs[1], TargetCatalog: e.Refs[2], Focuses: e.Refs[3], Prompts: e.Refs[4]},
		BundleBinding: ArtifactRef{ArtifactType: BundleBindingArtifactV1, Content: e.Refs[6]},
		Resolution:    ArtifactRef{ArtifactType: resolutionType, Content: e.Refs[7]},
	}
	state.SourcePackage.ReviewBundleContent = e.Refs[5]
	anchor := e.Refs[len(e.Refs)-1]
	state.RootCaptureRef = &anchor
	return nil
}

func reduceRunConfigured(state *ReducedRunLog, e store.RunLogEntryV2) error {
	identity, err := factString(e, "configuration_identity", false)
	if err != nil {
		return err
	}
	if err := refCount(e, 3, 3); err != nil {
		return err
	}
	if state.ConfigurationIdentity != "" || e.Refs[0] != state.Configuration.Resolution.Content || e.Refs[1] != state.Configuration.BundleBinding.Content || e.Refs[2] != state.Configuration.Catalogs.RootConfiguration {
		return errors.New("configuration references disagree with root capture or were already resolved")
	}
	state.ConfigurationIdentity = identity
	state.ConfigurationRefs = append([]store.ContentRef{}, e.Refs...)
	return nil
}

// reduceSourceRecorded assembles one bounded source-capture record from entry
// facts. The reducer never resolves the content ref or reads the Review Bundle.
func reduceSourceRecorded(state *ReducedRunLog, e store.RunLogEntryV2) error {
	if state.ConfigurationIdentity == "" || len(state.SourcePackage.SourceRecords) >= state.ExpectedSources {
		return errors.New("source capture has no matching configured run or exceeds source count")
	}
	index, err := factNonnegativeInt(e, "source_index")
	if err != nil || index != len(state.SourcePackage.SourceRecords) {
		return errors.New("source capture index is not the next source")
	}
	part, err := factNonnegativeInt(e, "fragment_index")
	if err != nil {
		return err
	}
	count, err := factNonnegativeInt(e, "fragment_count")
	if err != nil || count < 1 || count > 1024 || part >= count {
		return errors.New("invalid source fragment count or index")
	}
	text, err := factString(e, "fragment", false)
	if err != nil {
		return err
	}
	fragment, err := base64.StdEncoding.Strict().DecodeString(text)
	if err != nil || len(fragment) == 0 || len(fragment) > 24_576 {
		return errors.New("invalid or oversized source fragment")
	}
	if !state.SourceFragmentActive {
		if part != 0 || len(e.Refs) > 1 {
			return errors.New("source record must begin at fragment zero with at most one ref")
		}
		state.SourceFragmentActive, state.SourceFragmentCount = true, count
		state.SourceFragmentIndex = 0
		if len(e.Refs) == 1 {
			ref := e.Refs[0]
			state.SourceFragmentRef = &ref
		}
	} else if part != state.SourceFragmentIndex || count != state.SourceFragmentCount || len(e.Refs) != 0 {
		return errors.New("noncontiguous source fragment or unexpected content ref")
	}
	state.SourceFragment = append(state.SourceFragment, fragment...)
	state.SourceFragmentIndex++
	if state.SourceFragmentIndex == count {
		var record SourceRecord
		decoder := json.NewDecoder(bytes.NewReader(state.SourceFragment))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&record) != nil || decoder.Decode(new(any)) != io.EOF {
			return errors.New("invalid source record facts")
		}
		if record.SourceRef == "" || record.RequestAlias == "" || record.ArtifactRole == "" || record.Selection.Kind == "" || record.Materialization.Diagnostics == nil {
			return errors.New("incomplete source record facts")
		}
		for _, previous := range state.SourcePackage.SourceRecords {
			if previous.SourceRef == record.SourceRef || previous.RequestAlias == record.RequestAlias {
				return errors.New("duplicate source identity")
			}
		}
		if record.Materialization.State == "materialized" {
			if record.Materialization.Content == nil || state.SourceFragmentRef == nil || *record.Materialization.Content != *state.SourceFragmentRef || len(record.Materialization.Diagnostics) != 0 {
				return errors.New("materialized source content ref disagrees with facts")
			}
		} else if record.Materialization.State != "unavailable" || record.Materialization.Content != nil || state.SourceFragmentRef != nil || len(record.Materialization.Diagnostics) == 0 {
			return errors.New("unavailable source must be ref-free with diagnostic facts")
		}
		state.SourcePackage.SourceRecords = append(state.SourcePackage.SourceRecords, record)
		state.SourceFragment, state.SourceFragmentRef = nil, nil
		state.SourceFragmentIndex, state.SourceFragmentCount = 0, 0
		state.SourceFragmentActive = false
	}
	return nil
}

func stepFacts(e store.RunLogEntryV2) (string, string, error) {
	stage, err := factString(e, "stage", false)
	if err != nil {
		return "", "", err
	}
	step, err := factString(e, "step", false)
	return stage, step, err
}

func reduceStepPlanned(state *ReducedRunLog, e store.RunLogEntryV2) error {
	stage, step, err := stepFacts(e)
	if err != nil {
		return err
	}
	count, err := factNonnegativeInt(e, "planned_input_count")
	if err != nil {
		return err
	}
	if err := refCount(e, 0, 0); err != nil {
		return err
	}
	if e.StepRef == nil || *e.StepRef != step || e.StageRef == nil || *e.StageRef != stage {
		return errors.New("planned step disagrees with its envelope")
	}
	if _, exists := state.Steps[step]; exists {
		return fmt.Errorf("step %s already planned", step)
	}
	state.StepOrder = append(state.StepOrder, step)
	state.Steps[step] = ReducedLogStep{Stage: stage, Status: "pending", Inputs: []ArtifactRef{}, Outputs: []ArtifactRef{}, Attempts: []ArtifactRef{}, ExpectedInputs: count}
	state.NextStepRef = &step
	return nil
}

func reduceStepRefused(state *ReducedRunLog, e store.RunLogEntryV2) error {
	stage, step, err := stepFacts(e)
	if err != nil {
		return err
	}
	count, err := factNonnegativeInt(e, "initial_input_count")
	if err != nil {
		return err
	}
	if err := refCount(e, 0, 0); err != nil {
		return err
	}
	if !state.BlockedRoot || state.Status != "running" || stage != "review" || step != "review" || len(state.StepOrder) != 0 || e.StepRef == nil || *e.StepRef != step || e.StageRef == nil || *e.StageRef != stage {
		return errors.New("refused step requires the single blocked pre-dispatch Review root")
	}
	state.StepOrder = append(state.StepOrder, step)
	state.Steps[step] = ReducedLogStep{Stage: stage, Status: "failed", Inputs: []ArtifactRef{}, Outputs: []ArtifactRef{}, Attempts: []ArtifactRef{}, ExpectedInputs: count}
	return nil
}

func reduceStageStarted(state *ReducedRunLog, e store.RunLogEntryV2) error {
	if state.BlockedRoot {
		return errors.New("blocked root cannot start a stage")
	}
	stage, step, err := stepFacts(e)
	if err != nil {
		return err
	}
	count, err := factNonnegativeInt(e, "initial_input_count")
	if err != nil {
		return err
	}
	if err := refCount(e, 0, 0); err != nil {
		return err
	}
	if previous, exists := state.Steps[step]; exists {
		if previous.Stage != stage || previous.Status != "pending" || len(previous.Inputs) < previous.ExpectedInputs || count != len(previous.Inputs) {
			return fmt.Errorf("step %s cannot start from its recorded plan", step)
		}
		previous.Started = true
		// Model-call steps stay pending until the first wave settles. A
		// forward input decision has no model wave: its started brief is
		// immediately eligible to request the operator's input.
		if step == "framing_input" {
			previous.Status = "open"
		}
		state.Steps[step] = previous
	} else {
		state.StepOrder = append(state.StepOrder, step)
		state.Steps[step] = ReducedLogStep{Stage: stage, Status: "open", Started: true, Inputs: []ArtifactRef{}, Outputs: []ArtifactRef{}, Attempts: []ArtifactRef{}, ExpectedInputs: count}
	}
	state.NextStepRef = &step
	return nil
}

func reduceStepInputsRecorded(state *ReducedRunLog, e store.RunLogEntryV2) error {
	step, err := factString(e, "step", false)
	if err != nil {
		return err
	}
	first, err := factNonnegativeInt(e, "first_index")
	if err != nil {
		return err
	}
	current, exists := state.Steps[step]
	if !exists || current.Status != "open" && current.Status != "awaiting_input" && current.Status != "pending" && !(state.BlockedRoot && current.Status == "failed" && len(current.Inputs) < current.ExpectedInputs) || first != len(current.Inputs) || e.StepRef == nil || *e.StepRef != step || e.StageRef != nil && *e.StageRef != current.Stage {
		return fmt.Errorf("input batch has no matching open step %s or next index %d", step, first)
	}
	value, err := fact(e, "inputs")
	if err != nil {
		return err
	}
	wire, ok := value.([]any)
	if !ok || len(wire) < 1 || len(wire) > 32 || len(e.Refs) != len(wire) {
		return errors.New("input batch requires 1..32 ordered execution refs")
	}
	inputs := make([]ArtifactRef, 0, len(wire))
	for index, item := range wire {
		object, ok := item.(map[string]any)
		if !ok {
			return fmt.Errorf("invalid stage input %d", index)
		}
		kind, ok := object["artifact_type"].(string)
		if !ok || kind == "" {
			return fmt.Errorf("invalid stage input type %d", index)
		}
		content, ok := object["content"].(map[string]any)
		if !ok {
			return fmt.Errorf("invalid stage input content %d", index)
		}
		blob, ok := content["blob_ref"].(string)
		if !ok || blob == "" {
			return fmt.Errorf("invalid stage input blob %d", index)
		}
		length, err := factNonnegativeInt(store.RunLogEntryV2{Facts: map[string]any{"n": content["byte_length"]}}, "n")
		if err != nil || e.Refs[index] != (store.ContentRef{BlobRef: blob, ByteLength: int64(length)}) {
			return fmt.Errorf("stage input %d content differs from required ref", index)
		}
		inputs = append(inputs, ArtifactRef{ArtifactType: kind, Content: e.Refs[index]})
	}
	current.Inputs = append(current.Inputs, inputs...)
	if first < current.ExpectedInputs && len(current.Inputs) > current.ExpectedInputs {
		return errors.New("input batch exceeds declared initial step inputs")
	}
	state.Steps[step] = current
	return nil
}

func reduceStageFinished(state *ReducedRunLog, e store.RunLogEntryV2) error {
	stage, step, err := stepFacts(e)
	if err != nil {
		return err
	}
	outcome, err := factString(e, "outcome", false)
	if err != nil {
		return err
	}
	if outcome == "omitted" {
		if err := refCount(e, 0, 0); err != nil {
			return err
		}
		if _, exists := state.Steps[step]; exists {
			return fmt.Errorf("step %s already recorded; cannot omit", step)
		}
		state.StepOrder = append(state.StepOrder, step)
		state.Steps[step] = ReducedLogStep{Stage: stage, Status: "omitted", Outcome: outcome, Inputs: []ArtifactRef{}, Outputs: []ArtifactRef{}, Attempts: []ArtifactRef{}}
		return nil
	}
	if err := refCount(e, 1, 1); err != nil {
		return err
	}
	prior, ok := state.Steps[step]
	if !ok || prior.Stage != stage || !prior.Started || prior.Status != "open" && prior.Status != "pending" {
		return fmt.Errorf("step %s is not open for stage %s", step, stage)
	}
	ref := e.Refs[0]
	if outcome == "brief_ready" {
		if state.CapturedGraphIdentity != RunChosenAnswersGraphIdentityV1 || stage != "options" || step != "options_input" {
			return errors.New("brief_ready has no owner under the captured graph")
		}
		outputs := prior.Outputs
		if len(outputs) != 4 || outputs[0].ArtifactType != problemPortfolioArtifactV1 || outputs[1].ArtifactType != optionsFrameV2 || outputs[2] != (ArtifactRef{problemOptionsOutcomeV1, ref}) || outputs[3].ArtifactType != deliberate.ImplementationBriefV4 {
			return errors.New("brief_ready lacks its recorded direct brief outputs")
		}
	}
	prior.Status, prior.Outcome, prior.Result = "closed", outcome, &ref
	if stage == "review" && step == "review" && outcome == "completed" {
		if state.ReviewControl.CurrentCandidateRef == nil || state.ReviewControl.ApprovedReviewRecordRef != nil {
			return errors.New("approved Review result lacks a pending candidate or duplicates its record")
		}
		state.ReviewControl.ApprovedReviewRecordRef = &ref
		state.ReviewControl.RosterFrozen = true
	}
	state.Steps[step] = prior
	if state.NextStepRef != nil && *state.NextStepRef == step {
		state.NextStepRef = nil
	}
	return nil
}

func reduceAssignmentRecorded(state *ReducedRunLog, e store.RunLogEntryV2) error {
	index, err := factNonnegativeInt(e, "assignment_index")
	if err != nil {
		return err
	}
	value, err := fact(e, "assignment")
	if err != nil {
		return err
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.DisallowUnknownFields()
	var row AssignmentState
	if err = decoder.Decode(&row); err != nil || row.AssignmentRef != fmt.Sprintf("assignment-%06d", index+1) || row.AssignmentArtifactRef.BlobRef == "" || row.AttemptRefs == nil {
		return fmt.Errorf("invalid assignment row at index %d: %v", index, err)
	}
	switch row.Status {
	case "authorized", "running", "unresolved", "selected", "superseded", "stopped", "failed":
	default:
		return fmt.Errorf("assignment %s has invalid status %s", row.AssignmentRef, row.Status)
	}
	refs := []store.ContentRef{row.AssignmentArtifactRef}
	if row.DecisionRef != nil {
		refs = append(refs, *row.DecisionRef)
	}
	refs = append(refs, row.AttemptRefs...)
	if row.OperatorResponseRef != nil {
		refs = append(refs, *row.OperatorResponseRef)
	}
	if row.SelectedValueRef != nil {
		refs = append(refs, *row.SelectedValueRef)
	}
	if len(refs) != len(e.Refs) {
		return errors.New("assignment row has missing or extra required refs")
	}
	for position, ref := range refs {
		if e.Refs[position] != ref {
			return fmt.Errorf("assignment row ref %d differs from its typed fact", position)
		}
	}
	if index > len(state.AssignmentExecution.Assignments) {
		return fmt.Errorf("assignment birth skipped index %d after %d captured rows", index, len(state.AssignmentExecution.Assignments))
	}
	if index == len(state.AssignmentExecution.Assignments) {
		for _, existing := range state.AssignmentExecution.Assignments {
			if existing.AssignmentArtifactRef == row.AssignmentArtifactRef {
				return errors.New("assignment birth repeats an existing artifact identity")
			}
		}
		state.AssignmentExecution.Assignments = append(state.AssignmentExecution.Assignments, row)
		state.AssignmentExecution.NextAssignmentNumber = len(state.AssignmentExecution.Assignments) + 1
		return nil
	}
	prior := state.AssignmentExecution.Assignments[index]
	if prior.AssignmentRef != row.AssignmentRef || prior.AssignmentArtifactRef != row.AssignmentArtifactRef || !reflect.DeepEqual(prior.DecisionRef, row.DecisionRef) || len(row.AttemptRefs) < len(prior.AttemptRefs) {
		return errors.New("assignment update replaces its identity, decision or existing attempt refs")
	}
	if prior.OperatorResponseRef != nil && !reflect.DeepEqual(prior.OperatorResponseRef, row.OperatorResponseRef) || prior.SelectedValueRef != nil && !reflect.DeepEqual(prior.SelectedValueRef, row.SelectedValueRef) || prior.SupersededBy != nil && !reflect.DeepEqual(prior.SupersededBy, row.SupersededBy) {
		return errors.New("assignment update rewrites a recorded operator, selection or supersession ref")
	}
	for position, ref := range prior.AttemptRefs {
		if row.AttemptRefs[position] != ref {
			return errors.New("assignment update replaces a captured attempt ref")
		}
	}
	if prior.Status == "stopped" || prior.Status == "superseded" || reflect.DeepEqual(prior, row) {
		return fmt.Errorf("assignment update %d repeats or reopens a closed row: prior=%s next=%s equal=%t", index, prior.Status, row.Status, reflect.DeepEqual(prior, row))
	}
	state.AssignmentExecution.Assignments[index] = row
	return nil
}

func reduceWaveRecorded(state *ReducedRunLog, e store.RunLogEntryV2) error {
	index, err := factNonnegativeInt(e, "wave_index")
	if err != nil {
		return err
	}
	value, err := fact(e, "wave")
	if err != nil {
		return err
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.DisallowUnknownFields()
	var row AssignmentWaveState
	if err = decoder.Decode(&row); err != nil || row.WaveRef == "" || row.ArtifactRef.BlobRef == "" || row.Status != "authorized" && row.Status != "complete" || len(e.Refs) != 1 || e.Refs[0] != row.ArtifactRef {
		return fmt.Errorf("wave row %d lacks its typed required artifact or status: %v", index, err)
	}
	if index > len(state.AssignmentExecution.Waves) {
		return errors.New("wave birth skipped an index")
	}
	if index == len(state.AssignmentExecution.Waves) {
		for _, existing := range state.AssignmentExecution.Waves {
			if existing.WaveRef == row.WaveRef || existing.ArtifactRef == row.ArtifactRef {
				return errors.New("wave birth repeats a recorded wave identity")
			}
		}
		state.AssignmentExecution.Waves = append(state.AssignmentExecution.Waves, row)
		return nil
	}
	prior := state.AssignmentExecution.Waves[index]
	if prior.WaveRef != row.WaveRef || prior.ArtifactRef != row.ArtifactRef || prior.Status != "authorized" || row.Status != "complete" {
		return errors.New("wave update replaces immutable identity or lifecycle")
	}
	state.AssignmentExecution.Waves[index] = row
	return nil
}

func reduceCallAuthorized(state *ReducedRunLog, e store.RunLogEntryV2) error {
	step, err := factString(e, "step", false)
	if err != nil {
		return err
	}
	role, err := factString(e, "role", false)
	if err != nil {
		return err
	}
	target, err := factString(e, "target", false)
	if err != nil {
		return err
	}
	compatible, err := factStrings(e, "compatible_targets")
	if err != nil {
		return err
	}
	if err := refCount(e, 3, 3); err != nil {
		return err
	}
	var foundAssignment, foundWave bool
	for _, row := range state.AssignmentExecution.Assignments {
		if row.AssignmentArtifactRef == e.Refs[1] {
			foundAssignment = true
			break
		}
	}
	for _, row := range state.AssignmentExecution.Waves {
		if row.ArtifactRef == e.Refs[2] && row.Status == "authorized" {
			foundWave = true
			break
		}
	}
	if !foundAssignment || !foundWave {
		return errors.New("call authorization lacks recorded assignment or authorized wave")
	}
	if prior, exists := state.AssignmentWaves[e.Refs[1]]; exists && prior != e.Refs[2] {
		return errors.New("assignment authorization contradicts its recorded wave")
	}
	state.AssignmentWaves[e.Refs[1]] = e.Refs[2]
	state.Calls = append(state.Calls, ReducedLogCall{Step: step, Role: role, Target: target, CompatibleTargets: compatible, Request: e.Refs[0], Assignment: e.Refs[1], Wave: e.Refs[2]})
	return nil
}

func reduceAttemptStarted(state *ReducedRunLog, e store.RunLogEntryV2) error {
	step, err := factString(e, "step", false)
	if err != nil {
		return err
	}
	id, err := factString(e, "attempt_id", false)
	if err != nil {
		return err
	}
	target, err := factString(e, "target", false)
	if err != nil {
		return err
	}
	if err := refCount(e, 3, 3); err != nil {
		return err
	}
	if _, exists := state.Attempts[id]; exists {
		return fmt.Errorf("duplicate attempt %s", id)
	}
	var authorized bool
	for _, call := range state.Calls {
		if call.Step == step && call.Target == target && call.Request == e.Refs[0] && call.Assignment == e.Refs[1] && call.Wave == e.Refs[2] {
			authorized = true
			break
		}
	}
	if !authorized {
		return fmt.Errorf("attempt %s lacks an authorized call", id)
	}
	native, err := decodeNativeAttemptEntry(e)
	if err != nil {
		return err
	}
	if native != nil {
		for _, prior := range state.Attempts {
			if prior.native != nil && prior.native.nonce == native.nonce {
				return errors.New("native attempt nonce is already bound to an execution entry")
			}
		}
	}
	ref := e.Refs[0]
	attempt := ReducedLogAttempt{Step: step, Target: target, Status: "running", Request: &ref, Assignment: e.Refs[1], Wave: e.Refs[2], native: native}
	if binding, ok := attemptResultBindingAtStart(e); ok {
		attempt.start = &binding
	}
	state.Attempts[id] = attempt
	return nil
}

func reduceAttemptFinished(state *ReducedRunLog, e store.RunLogEntryV2) error {
	step, err := factString(e, "step", false)
	if err != nil {
		return err
	}
	id, err := factString(e, "attempt_id", false)
	if err != nil {
		return err
	}
	outcome, err := factString(e, "outcome", false)
	if err != nil {
		return err
	}
	diagnostic, err := factString(e, "diagnostic", true)
	if err != nil {
		return err
	}
	capture, err := factString(e, "artifact_capture", false)
	if err != nil || capture != "required" {
		return errors.New("closed attempt requires its materialized artifact capture")
	}
	if err := refCount(e, 0, 1); err != nil {
		return err
	}
	switch outcome {
	case "accepted", "schema_invalid", "refused", "timeout", "transport_failed", "process_failed":
	default:
		return fmt.Errorf("invalid attempt outcome %s", outcome)
	}
	attempt, ok := state.Attempts[id]
	if !ok || attempt.Step != step || attempt.Status != "running" {
		return fmt.Errorf("attempt %s is not running for step %s", id, step)
	}
	attempt.Status, attempt.Outcome, attempt.Diagnostic, attempt.ClosedSequence = "complete", outcome, diagnostic, e.Sequence
	if len(e.Refs) == 1 {
		ref := e.Refs[0]
		attempt.Response = &ref
	}
	state.Attempts[id] = attempt
	state.PendingAttemptArtifact = id
	return nil
}

func reduceProcessInterrupted(state *ReducedRunLog, e store.RunLogEntryV2) error {
	step, err := factString(e, "step", false)
	if err != nil {
		return err
	}
	id, err := factString(e, "attempt_id", false)
	if err != nil {
		return err
	}
	capture, err := factString(e, "artifact_capture", false)
	if err != nil || capture != "none" && capture != "required" {
		return errors.New("interruption lacks its artifact capture classification")
	}
	if err := refCount(e, 0, 0); err != nil {
		return err
	}
	attempt, ok := state.Attempts[id]
	if !ok || attempt.Step != step || attempt.Status != "running" {
		return fmt.Errorf("attempt %s is not running for step %s", id, step)
	}
	attempt.Status, attempt.Outcome, attempt.ClosedSequence = "complete", "interrupted", e.Sequence
	state.Attempts[id] = attempt
	if capture == "required" {
		state.PendingAttemptArtifact = id
	}
	return nil
}

func reduceAttemptArtifactsRecorded(state *ReducedRunLog, e store.RunLogEntryV2) error {
	step, err := factString(e, "step", false)
	if err != nil {
		return err
	}
	id, err := factString(e, "attempt_id", false)
	if err != nil {
		return err
	}
	rank, err := factNonnegativeInt(e, "assignment_index")
	if err != nil {
		return err
	}
	attempt, exists := state.Attempts[id]
	current, hasStep := state.Steps[step]
	if state.PendingAttemptArtifact != id || !exists || attempt.Step != step || attempt.Status != "complete" || !hasStep || e.StepRef == nil || *e.StepRef != step || e.StageRef == nil || *e.StageRef != current.Stage {
		return fmt.Errorf("attempt %s lacks its immediately preceding materialized closure", id)
	}
	value, err := fact(e, "artifacts")
	if err != nil {
		return err
	}
	wire, ok := value.([]any)
	if !ok || len(wire) < 1 || len(wire) > 32 || len(wire) != len(e.Refs) {
		return errors.New("attempt capture requires 1..32 ordered typed artifact refs")
	}
	artifacts := make([]ArtifactRef, 0, len(wire))
	for index, item := range wire {
		object, ok := item.(map[string]any)
		if !ok {
			return fmt.Errorf("invalid attempt artifact %d", index)
		}
		kind, ok := object["artifact_type"].(string)
		if !ok || kind == "" {
			return fmt.Errorf("invalid attempt artifact type %d", index)
		}
		content, ok := object["content"].(map[string]any)
		if !ok {
			return fmt.Errorf("invalid attempt artifact content %d", index)
		}
		blob, ok := content["blob_ref"].(string)
		if !ok || blob == "" {
			return fmt.Errorf("invalid attempt artifact blob %d", index)
		}
		length, err := factNonnegativeInt(store.RunLogEntryV2{Facts: map[string]any{"n": content["byte_length"]}}, "n")
		if err != nil || e.Refs[index] != (store.ContentRef{BlobRef: blob, ByteLength: int64(length)}) {
			return fmt.Errorf("attempt artifact %d content differs from required ref", index)
		}
		artifacts = append(artifacts, ArtifactRef{ArtifactType: kind, Content: e.Refs[index]})
	}
	parentType := ReviewAttemptArtifactV3
	if current.Stage != "review" {
		parentType = "chorus-review.inference-attempt.v2"
	}
	if artifacts[0].ArtifactType != parentType {
		return errors.New("attempt capture lacks its typed parent")
	}
	if _, duplicated := state.AttemptRanks[artifacts[0].Content]; duplicated {
		return errors.New("attempt parent artifact was previously recorded")
	}
	for _, item := range artifacts[1:] {
		if item.ArtifactType == parentType {
			return errors.New("attempt capture has an extra parent")
		}
		if attempt.native != nil && item.ArtifactType == InferenceProcessArtifactV2 {
			if attempt.nativeProcess.BlobRef != "" {
				return errors.New("native capture repeats its exact process result")
			}
			attempt.nativeProcess = item.Content
		}
	}
	if attempt.native != nil {
		if current.Stage == "options" && (step == "options_generate" || step == "options_evaluate") {
			attempt.nativeOptionsCapture = &artifacts
		}
		state.Attempts[id] = attempt
	}
	state.AttemptRanks[artifacts[0].Content] = rank
	current.Attempts = append(current.Attempts, artifacts...)
	parents, positions := []ArtifactRef{}, []int{}
	for index, item := range current.Attempts {
		if item.ArtifactType == parentType {
			parents, positions = append(parents, item), append(positions, index)
		}
	}
	sort.SliceStable(parents, func(i, j int) bool {
		return state.AttemptRanks[parents[i].Content] < state.AttemptRanks[parents[j].Content]
	})
	for index, position := range positions {
		current.Attempts[position] = parents[index]
	}
	state.Steps[step] = current
	state.PendingAttemptArtifact = ""
	return nil
}

func reduceWaveSettled(state *ReducedRunLog, e store.RunLogEntryV2) error {
	step, err := factString(e, "step", false)
	if err != nil {
		return err
	}
	waveRef, err := factString(e, "wave_ref", false)
	if err != nil {
		return err
	}
	if err := refCount(e, 0, 0); err != nil {
		return err
	}
	current, exists := state.Steps[step]
	if !exists || !current.Started || current.Status != "open" && current.Status != "pending" {
		return fmt.Errorf("wave %s has no started step %s", waveRef, step)
	}
	if current.Status == "pending" {
		current.Status = "open"
		state.Steps[step] = current
	}
	if e.StepRef != nil && *e.StepRef != step || e.StageRef != nil && *e.StageRef != current.Stage {
		return fmt.Errorf("wave %s disagrees with its step envelope", waveRef)
	}
	if _, exists := state.Waves[waveRef]; exists {
		return fmt.Errorf("wave %s already settled", waveRef)
	}
	state.Waves[waveRef] = ReducedLogWave{Step: step, Status: "complete"}
	return nil
}

func interactionFacts(e store.RunLogEntryV2) (string, int64, error) {
	id, err := factString(e, "interaction_id", false)
	if err != nil {
		return "", 0, err
	}
	revision, err := factRevision(e)
	return id, revision, err
}

func reduceInteractionRequested(state *ReducedRunLog, e store.RunLogEntryV2) error {
	id, revision, err := interactionFacts(e)
	if err != nil {
		return err
	}
	presentation, err := fact(e, "presentation")
	if err != nil {
		return err
	}
	if presentation == "review-control" {
		if err := refCount(e, 3, 3); err != nil {
			return err
		}
		if e.StepRef == nil || *e.StepRef != "review" || e.StageRef == nil || *e.StageRef != "review" {
			return errors.New("Review-control presentation lacks its Review step")
		}
	} else if presentation == nativeOnwardPresentation {
		if err := refCount(e, 3, 3); err != nil {
			return err
		}
		if revision != int64(state.RunRevision)+1 {
			return errors.New("onward interaction lacks its next durable revision")
		}
	} else if presentation == "recovery" {
		if err := refCount(e, 2, 2); err != nil {
			return err
		}
		schema, err := factString(e, "recovery_schema", false)
		if err != nil || (schema != sharedRecoveryInteractionSchemaV1 && schema != scopedRecoveryInteractionSchema) || revision != int64(state.RunRevision)+1 {
			return errors.New("recovery presentation lacks the shared schema or its next durable revision")
		}
	} else if err := refCount(e, 1, 1); err != nil {
		return err
	}
	if _, exists := state.Interactions[id]; exists || state.PendingInteraction != nil || state.Status != "running" || id != fmt.Sprintf("interaction-%06d", state.NextInteractionNumber) {
		return fmt.Errorf("interaction %s is duplicate, unnumbered or requested while another is pending", id)
	}
	if e.StepRef == nil || e.StageRef == nil {
		return errors.New("interaction presentation lacks owning step and stage")
	}
	step, exists := state.Steps[*e.StepRef]
	if !exists || step.Stage != *e.StageRef || step.Status != "open" && step.Status != "pending" {
		return fmt.Errorf("interaction %s has no open or pending owning step", id)
	}
	requestedOutputIndex := len(step.Outputs)
	ref := e.Refs[0]
	if presentation == "review-control" {
		candidate := e.Refs[1]
		state.ReviewControl.CurrentCandidateRef = &candidate
		state.ReviewControl.CandidateRevision = state.NextInteractionNumber
	}
	var computed *ComputedRecoveryInteraction
	var onward *nativeOnwardDisclosure
	if presentation == "recovery" || presentation == nativeOnwardPresentation {
		briefIndex, indexErr := factNonnegativeInt(e, "brief_output_index")
		if indexErr != nil || briefIndex != len(step.Outputs) {
			return errors.New("wave interaction brief output lacks its actual next index")
		}
		if presentation == "recovery" {
			computed, err = computeRecoveryFromPresentation(state, e, *e.StepRef, id, revision)
		} else {
			onward, err = computeNativeOnwardDisclosure(*state, e)
		}
		if err != nil {
			return err
		}
		step.Outputs = append(step.Outputs, ArtifactRef{ArtifactType: "chorus-review.interaction-brief.v2", Content: ref})
		state.RunRevision = int(revision)
	}
	state.Interactions[id] = ReducedLogInteraction{Revision: revision, Presentation: presentation, Open: true, Presented: &ref, StepPriorStatus: step.Status, Recovery: computed, Onward: onward, Requested: &recordedInteractionRequest{Stage: *e.StageRef, Step: *e.StepRef, Sequence: e.Sequence, OutputIndex: requestedOutputIndex, Refs: append([]store.ContentRef(nil), e.Refs...)}}
	step.Status = "awaiting_input"
	state.Steps[*e.StepRef] = step
	state.PendingInteraction = &PendingInteraction{InteractionRef: id, Brief: ref}
	state.NextInteractionNumber++
	state.Status = "awaiting_input"
	return nil
}

func reduceInteractionAnswered(state *ReducedRunLog, e store.RunLogEntryV2) error {
	id, revision, err := interactionFacts(e)
	if err != nil {
		return err
	}
	value, err := fact(e, "actions")
	if err != nil {
		return err
	}
	actions, ok := value.([]any)
	if !ok {
		return errors.New("invalid fact actions")
	}
	interaction, exists := state.Interactions[id]
	if !exists || !interaction.Open || interaction.Revision != revision || state.PendingInteraction == nil || state.PendingInteraction.InteractionRef != id || state.Status != "awaiting_input" || e.StepRef == nil || e.StageRef == nil {
		return fmt.Errorf("interaction %s is not pending at revision %d", id, revision)
	}
	step, ok := state.Steps[*e.StepRef]
	if !ok || step.Stage != *e.StageRef || step.Status != "awaiting_input" {
		return fmt.Errorf("interaction %s answer disagrees with its owning step", id)
	}
	if interaction.Recovery != nil {
		raw, has := e.Facts["supply_failure_indexes"]
		if !has {
			return errors.New("recovery acceptance lacks its complete supply index set")
		}
		indexes, ok := raw.([]any)
		if !ok || len(indexes) > len(interaction.Recovery.Failures) {
			return errors.New("recovery accepted supply refs disagree with its index set")
		}
		if rawCapture, has := e.Facts["commit_capture_ref_index"]; has {
			index, indexErr := nonnegativeFactValue(rawCapture, "commit_capture_ref_index")
			if indexErr != nil || index != len(indexes)+1 || len(e.Refs) != index+1 || len(actions) != 1 || actions[0] != "resolve_assignments" {
				return errors.New("recovery commit capture is not the one final required ref")
			}
			capture := e.Refs[index]
			interaction.Capture = &capture
		} else if len(e.Refs) != len(indexes)+1 {
			return errors.New("recovery accepted supply refs disagree with its index set")
		}

		seen := make(map[int]bool, len(indexes))
		for i, rawIndex := range indexes {
			index, indexErr := nonnegativeFactValue(rawIndex, "supply_failure_indexes")
			if indexErr != nil || index >= len(state.AssignmentExecution.Assignments) || seen[index] {
				return errors.New("recovery supply has invalid or duplicate failed assignment")
			}
			seen[index] = true
			found := false
			for _, failure := range interaction.Recovery.Failures {
				if failure.AssignmentIndex == index {
					found = true
					break
				}
			}
			if !found {
				return errors.New("recovery supply does not name an admitted failure")
			}
			interaction.Supplies = append(interaction.Supplies, AcceptedRecoverySupply{AssignmentIndex: index, AdmissionFactRef: e.Refs[i+1]})
		}
		if len(actions) == 1 && actions[0] == "stop" && len(indexes) > 0 {
			return errors.New("stop answer carries a supplied response")
		}
		selected, err := decodeAcceptedScopedRetry(state, e, interaction, len(actions) == 1 && actions[0] == "resolve_assignments")
		if err != nil {
			return err
		}
		interaction.ScopedRetry = selected
	} else if err := refCount(e, 1, 1); err != nil {
		return err
	}
	ref := e.Refs[0]
	if interaction.Onward != nil {
		if err := validateRecordedNativeOnwardAnswer(*state, e, interaction, actions, len(step.Inputs)); err != nil {
			return err
		}
		step.Inputs = append(step.Inputs, ArtifactRef{ArtifactType: "chorus-review.cue-response.v2", Content: ref})
	}
	if interaction.Recovery != nil {
		index, indexErr := factNonnegativeInt(e, "answer_input_index")
		if indexErr != nil || index != len(step.Inputs) || len(actions) != 1 || actions[0] != "resolve_assignments" && actions[0] != "stop" {
			return errors.New("recovery answer lacks one recorded action and its next input index")
		}
		step.Inputs = append(step.Inputs, ArtifactRef{ArtifactType: "chorus-review.cue-response.v2", Content: ref})
	}
	interaction.Open, interaction.Answer, interaction.Actions = false, &ref, append([]any{}, actions...)
	interaction.AnsweredSequence = e.Sequence
	state.Interactions[id] = interaction
	step.Status = interaction.StepPriorStatus
	state.Steps[*e.StepRef] = step
	state.PendingInteraction = nil
	state.Status = "running"
	if (interaction.Recovery != nil || interaction.Onward != nil) && actions[0] == "stop" {
		if interaction.Recovery != nil && interaction.Recovery.RefreshOf == "" {
			for _, failure := range interaction.Recovery.Failures {
				state.AssignmentExecution.Assignments[failure.AssignmentIndex].Status = "stopped"
			}
		}
		step.Status = "failed"
		state.Steps[*e.StepRef] = step
		state.NextStepRef = nil
		state.Status = "failed"
	}
	return nil
}

func reduceInteractionRejected(state *ReducedRunLog, e store.RunLogEntryV2) error {
	id, revision, err := interactionFacts(e)
	if err != nil {
		return err
	}
	reason, err := factString(e, "reason", false)
	if err != nil {
		return err
	}
	if err := refCount(e, 0, 0); err != nil {
		return err
	}
	interaction, exists := state.Interactions[id]
	if !exists || !interaction.Open || interaction.Revision != revision || state.PendingInteraction == nil || state.PendingInteraction.InteractionRef != id || state.Status != "awaiting_input" || e.StepRef == nil || e.StageRef == nil {
		return fmt.Errorf("interaction %s is not pending at revision %d", id, revision)
	}
	step, ok := state.Steps[*e.StepRef]
	if !ok || step.Stage != *e.StageRef || step.Status != "awaiting_input" {
		return fmt.Errorf("interaction %s rejection disagrees with its owning step", id)
	}
	interaction.RejectionReason = reason
	state.Interactions[id] = interaction
	return nil
}

func reduceArtifactPublished(state *ReducedRunLog, e store.RunLogEntryV2) error {
	step, err := factString(e, "step", false)
	if err != nil {
		return err
	}
	index, err := factNonnegativeInt(e, "output_index")
	if err != nil {
		return err
	}
	kind, err := factString(e, "artifact_type", false)
	if err != nil {
		return err
	}
	if err := refCount(e, 1, 1); err != nil {
		return err
	}
	prior, exists := state.Steps[step]
	if !exists || e.StepRef == nil || *e.StepRef != step || e.StageRef == nil || *e.StageRef != prior.Stage || prior.Status == "omitted" || index != len(prior.Outputs) {
		return fmt.Errorf("output %d has no matching step %s or next index", index, step)
	}
	item := ArtifactRef{ArtifactType: kind, Content: e.Refs[0]}
	prior.Outputs = append(prior.Outputs, item)
	state.Steps[step] = prior
	state.Artifacts[step] = append(state.Artifacts[step], item)
	// The committing event for factual Review completion is the completion
	// record's publication at the review_completion step (D6). The binding is
	// published-once, mirroring the approved-record rule, and uses the
	// admitted reference without decoding record content. A clean completion
	// presents no interaction, so no operator-attributed event carries it.
	if prior.Stage == "review" && step == reviewCompletionStepRef && kind == ReviewCompletionArtifactV1 {
		if state.ReviewControl.CompletedReviewRef != nil {
			return errors.New("completed Review result duplicates its record")
		}
		ref := e.Refs[0]
		state.ReviewControl.CompletedReviewRef = &ref
	}
	return nil
}

func reduceRevisionRecorded(state *ReducedRunLog, e store.RunLogEntryV2) error {
	revision, err := factRevision(e)
	if err != nil || revision != int64(state.RunRevision)+1 || revision > math.MaxInt || state.RunID == "" || state.Status == "terminal" || state.Status == "failed" {
		return fmt.Errorf("revision does not advance active run by exactly one: prior=%d new=%d status=%s", state.RunRevision, revision, state.Status)
	}
	if err := refCount(e, 0, 0); err != nil {
		return err
	}
	state.RunRevision = int(revision)
	return nil
}

func reduceRunTerminal(state *ReducedRunLog, e store.RunLogEntryV2) error {
	disposition, err := factString(e, "disposition", false)
	if err != nil {
		return err
	}
	status, err := factString(e, "run_status", false)
	if err != nil || status != "terminal" && status != "failed" {
		return errors.New("invalid observed terminal run status")
	}
	if status == "terminal" {
		value, err := fact(e, "terminal")
		if err != nil {
			return err
		}
		encoded, err := json.Marshal(value)
		if err != nil {
			return err
		}
		decoder := json.NewDecoder(bytes.NewReader(encoded))
		decoder.DisallowUnknownFields()
		var terminal ArtifactRef
		if err := decoder.Decode(&terminal); err != nil || terminal.ArtifactType != "chorus-review.terminal-response.v1" || terminal.Content.BlobRef == "" || len(e.Refs) != 1 || e.Refs[0] != terminal.Content {
			return errors.New("terminal response fact and required ref disagree")
		}
		state.Terminal = &terminal
	} else {
		if _, exists := e.Facts["terminal"]; exists {
			return errors.New("failed run invents a terminal response")
		}
		if err := refCount(e, 0, 0); err != nil {
			return err
		}
	}
	if state.Status != "running" {
		return errors.New("run is already terminal")
	}
	if state.BlockedRoot && (status != "failed" || len(state.StepOrder) != 1 || state.StepOrder[0] != "review" || state.Steps["review"].Status != "failed" || len(state.Steps["review"].Inputs) != state.Steps["review"].ExpectedInputs) {
		return errors.New("blocked root terminal requires one complete failed Review step")
	}
	state.Status, state.NextStepRef = status, nil
	state.TerminalDisposition = disposition
	return nil
}
