// Package report renders a committed run without writing run storage.
package report

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
)

const (
	complete      = "complete"
	partial       = "partial"
	notRun        = "not_run"
	notApplicable = "not_applicable"
	unavailable   = "unavailable"
)

var sections = []struct {
	anchor, heading string
}{
	{"identity-status", "Identity and status"},
	{"inputs-configuration", "Inputs and configuration"},
	{"execution-summary", "Execution summary"},
	{"findings", "Findings"},
	{"grouping-selection", "Grouping and framing-member selection"},
	{"framing", "Ballots, dissent, and operator frame"},
	{"plan-support", "Plan support"},
	{"options-choice", "Options and operator choice"},
	{"implementation-disposition", "Implementation disposition"},
	{"terminal", "Terminal response"},
	{"unresolved", "Unresolved and unavailable facts"},
	{"evidence-index", "Evidence index"},
}

type BlobReader interface {
	ReadBlob(store.ContentRef) ([]byte, error)
	ResolveBlob(string) ([]byte, store.ContentRef, error)
}

type Snapshot struct {
	RunDir     string
	State      run.State
	StateBytes []byte
	LogBytes   []byte
	Log        []store.LogEntry
	LogDamage  *store.RunLogDamageV2
	// LogIsV2 selects log presentation, never an identity-admission exemption.
	LogIsV2      bool
	Identity     *run.RunContractIdentity
	StepOutcomes map[string]string           // admitted stage_finished.outcome only; never inferred from terminal disposition
	StepResults  map[string]store.ContentRef // admitted stage_finished.result_ref only
	Blobs        BlobReader
}

// Render creates the deterministic twelve-section human projection from one
// complete committed snapshot without writing run storage or repairing evidence.
func Render(snapshot Snapshot) ([]byte, error) {
	if snapshot.RunDir == "" || snapshot.Blobs == nil || len(snapshot.LogBytes) == 0 {
		return nil, errors.New("report requires one complete run snapshot")
	}
	if err := run.AdmitReportContract(snapshot.LogBytes, snapshot.State.Configuration.Resolution, snapshot.Blobs, snapshot.Identity); err != nil {
		return nil, err
	}
	return renderProjection(snapshot)
}

// renderProjection owns evidence availability and section rendering. Container
// callers enter through Render. Synthetic projection tests use this separately
// so they do not create an exemption in the product's admission boundary.
func renderProjection(snapshot Snapshot) ([]byte, error) {
	if snapshot.RunDir == "" || snapshot.Blobs == nil || len(snapshot.LogBytes) == 0 {
		return nil, errors.New("report requires one complete run snapshot")
	}
	if snapshot.State.Run.RunID == "" || len(snapshot.Log) == 0 {
		return nil, errors.New("report snapshot has no identity or log")
	}
	if origin := snapshot.State.Run.Origin.ForkConstructionRef; origin != nil {
		data, e := snapshot.Blobs.ReadBlob(origin.Content)
		if e != nil || run.ValidateForkConstructionArtifact(origin.ArtifactType, data) != nil {
			return nil, errors.New("invalid captured fork construction")
		}
		var construction run.ForkConstructionV2
		if json.Unmarshal(data, &construction) != nil || run.ValidateForkConstructionAgainstState(construction, snapshot.State) != nil {
			return nil, errors.New("fork construction differs from captured state")
		}
	}
	r := renderer{snapshot: snapshot}
	r.evidence = collectEvidence(snapshot)
	r.objects = map[string]map[string]any{}
	r.write("# Chorus Review Run Report\n\n")
	for number := 1; number <= 11; number++ {
		r.section(number, r.sectionState(number), func() { r.sectionBody(number) })
	}
	r.evidence.assignRemainder()
	r.section(12, r.sectionState(12), r.renderEvidence)
	return []byte(strings.TrimRight(r.out.String(), "\n") + "\n"), nil
}

type renderer struct {
	snapshot Snapshot
	evidence *evidenceIndex
	objects  map[string]map[string]any
	out      strings.Builder
}

func (r *renderer) write(format string, args ...any) { fmt.Fprintf(&r.out, format, args...) }

func (r *renderer) section(number int, state string, body func()) {
	s := sections[number-1]
	heading := s.heading
	if r.snapshot.State.Configuration.Resolution.ArtifactType == run.ConfigurationResolutionArtifactV8 {
		switch number {
		case 5:
			heading = "Selected Framing input"
		case 6:
			heading = "Framing work and selected output"
		case 8:
			heading = "Options and selected implementation"
		}
	}
	r.write("<a id=\"%s\"></a>\n## %d. %s\n\n**Section state:** %s\n\n", s.anchor, number, heading, state)
	body()
	r.write("\n")
}

func (r *renderer) sectionState(number int) string {
	if r.evidence.unavailable[number] {
		return unavailable
	}
	state := r.snapshot.State
	review, framing, options := stage(state, "review"), stage(state, "framing"), stage(state, "options")
	switch number {
	case 1, 2:
		return complete
	case 11:
		if r.snapshot.LogDamage != nil {
			return unavailable
		}
		return complete
	case 7:
		if review != nil && hasArtifact(*review, "chorus-review.plan-support.v1") {
			ref, ok := r.latestRef("chorus-review.plan-support.v1")
			if ok && !r.evidence.isAvailable(ref) {
				return unavailable
			}
			return complete
		}
		return complete
	case 3:
		if state.Run.Status == "terminal" || state.Run.Status == "failed" {
			return complete
		}
		return partial
	case 4:
		if review == nil || review.Status == "pending" {
			return notRun
		}
		if review.Status == "omitted" {
			return notApplicable
		}
		if review.Status == "completed" && reviewStageHasArtifact(state, "chorus-review.normalized-findings.v1") {
			return complete
		}
		return partial
	case 5:
		if framing == nil {
			return notRun
		}
		if framing.Status == "omitted" {
			return notApplicable
		}
		if hasArtifact(*framing, "chorus-review.grouping.v1") && hasArtifact(*framing, "chorus-review.framing-selection.v1") || completedStepOutput(state, "framing_input", "chorus-review.framing-input.v2") {
			return complete
		}
		return partial
	case 6:
		if framing == nil {
			return notRun
		}
		if framing.Status == "omitted" {
			return notApplicable
		}
		if hasArtifact(*framing, "chorus-review.decision-frame.v1") || framing.Status == "completed" && hasArtifact(*framing, "chorus-review.framing-output.v2") {
			return complete
		}
		return partial
	case 8:
		if options == nil {
			return notRun
		}
		if options.Status == "omitted" {
			return notApplicable
		}
		if hasArtifact(*options, "chorus-review.implementation-brief.v1") || hasArtifact(*options, deliberate.ImplementationBriefV3) || hasArtifact(*options, deliberate.ImplementationBriefV4) || options.Status == "completed" && hasArtifact(*options, "chorus-review.options-frame.v2") {
			return complete
		}
		return partial
	case 9:
		// The v2 report records factual accounting, including failed or
		// unperformed work. Completeness here means one admitted report was
		// published, never that implementation or verification passed.
		if ref, ok := r.latestRef("chorus-review.implementation-report.v2"); ok {
			if r.evidence.isAvailable(ref) {
				return complete
			}
			return unavailable
		}
		if ref, ok := r.latestRef("chorus-review.disposition-matrix.v1"); ok {
			if object, ok := r.object(ref); ok {
				if coverage, ok := object["coverage"].(map[string]any); ok && boolValue(coverage["complete"]) {
					return complete
				}
			}
			return partial
		}
		if _, ok := r.latestRef("chorus-review.implementation-brief.v1"); ok {
			return partial
		}
		if _, ok := r.latestNativeBrief(); ok {
			return partial
		}
		return notRun
	case 10:
		if state.Terminal != nil && state.Terminal.ArtifactType == "chorus-review.terminal-response.v1" {
			return complete
		}
		if r.pendingLabel() == "terminal_response" || r.pendingLabel() == "terminal" {
			return partial
		}
		return notRun
	case 12:
		if len(r.evidence.unavailable) > 0 {
			return unavailable
		}
		if state.Run.Status == "terminal" || state.Run.Status == "failed" {
			return complete
		}
		return partial
	default:
		return unavailable
	}
}

func (r *renderer) sectionBody(number int) {
	switch number {
	case 1:
		r.identity()
	case 2:
		r.inputs()
	case 3:
		r.execution()
	case 4:
		r.findings()
	case 5:
		r.grouping()
	case 6:
		r.framing()
	case 7:
		r.planSupport()
	case 8:
		r.options()
	case 9:
		r.disposition()
	case 10:
		r.terminal()
	case 11:
		r.unresolved()
	}
}

func (r *renderer) identity() {
	s := r.snapshot.State
	profile, focus := "unavailable", "unavailable"
	if resolution, ok := r.object(s.Configuration.Resolution.Content); ok {
		if effective, ok := resolution["effective_profile"].(map[string]any); ok {
			profile = stringValue(effective["profile_id"])
		}
		if effective, ok := resolution["effective_focus"].(map[string]any); ok {
			focus = stringValue(effective["focus_id"])
		}
	}
	if r.snapshot.LogIsV2 {
		r.write("- Run: %s\n- Status: %s\n- Revision: %s\n- Log: [run evidence](run-log.jsonl), %s entries\n- Profile / focus: %s / %s\n",
			md(s.Run.RunID), md(s.Run.Status), md(strconv.Itoa(s.Run.Revision)), md(strconv.Itoa(len(r.snapshot.Log))), md(profile), md(focus))
	} else {
		r.write("- Run: %s\n- Status: %s\n- State revision: %s ([state](state.yaml))\n- Log: [observations](log.jsonl), %s entries\n- Profile / focus: %s / %s\n",
			md(s.Run.RunID), md(s.Run.Status), md(strconv.Itoa(s.Run.Revision)), md(strconv.Itoa(len(r.snapshot.Log))), md(profile), md(focus))
	}
	if s.Run.Origin.Kind == "fork" {
		r.write("- Origin: exact snapshot of %s run %s revision %s; source state %s", md(s.Run.Origin.SourceKind), md(s.Run.Origin.SourceRunID), md(strconv.Itoa(s.Run.Origin.SourceRevision)), md(s.Run.Origin.SourceStateDigest))
		if s.Run.Origin.ForkConstructionRef != nil {
			r.write("; construction %s", r.link(s.Run.Origin.ForkConstructionRef.Content, "evidence"))
		}
		r.write("\n")
	}
	if s.PendingInteraction != nil {
		r.write("- Pending interaction: %s\n", md(s.PendingInteraction.InteractionRef))
	}
	for i := len(r.snapshot.Log) - 1; i >= 0; i-- {
		if r.snapshot.Log[i].Kind == "process_interrupted" {
			r.write("- Latest execution boundary: interrupted at log sequence %s\n", md(strconv.Itoa(r.snapshot.Log[i].Sequence)))
			break
		}
	}
}

func (r *renderer) inputs() {
	s := r.snapshot.State
	r.write("Selected configuration is captured; source paths below are provenance only.\n\n")
	r.write("- Profile catalog: %s\n- Target catalog: %s\n- Focus catalog: %s\n- Bundle binding: %s\n- Effective resolution: %s\n",
		r.link(s.Configuration.Catalogs.ReviewProfiles, "review profiles"), r.link(s.Configuration.Catalogs.TargetCatalog, "target catalog"), r.link(s.Configuration.Catalogs.Focuses, "focuses"), r.link(s.Configuration.BundleBinding.Content, "bundle binding"), r.link(s.Configuration.Resolution.Content, "resolution"))
	for _, source := range s.SourcePackage.SourceRecords {
		line := fmt.Sprintf("- Source %s (%s): %s", md(source.SourceRef), md(source.ArtifactRole), md(source.Materialization.State))
		if source.Materialization.Content != nil {
			line += " " + r.link(*source.Materialization.Content, "captured bytes")
		}
		if source.ComputedReadPath != "" {
			line += "; recorded path " + md(source.ComputedReadPath)
		}
		r.write("%s\n", line)
	}
}

func (r *renderer) execution() {
	for _, step := range r.snapshot.State.Steps {
		// Only attempt records count as attempts; their component artifacts
		// (process/wrapper observations, provider content, parse facts,
		// structured values) share the attempts slot but are not attempts.
		attemptRecords := 0
		for _, artifact := range step.Attempts {
			if isAttemptRecord(artifact.ArtifactType) {
				attemptRecords++
			}
		}
		interrupted := 0
		for _, artifact := range step.Diagnostics {
			if artifact.ArtifactType == "chorus-review.stage-interruption-fact.v1" {
				interrupted++
			}
		}
		line := fmt.Sprintf("- %s / %s: %s; %s attempts, %s outputs, %s diagnostics",
			md(step.StepRef), md(step.StageRef), md(step.Status),
			md(strconv.Itoa(attemptRecords)), md(strconv.Itoa(len(step.Outputs))), md(strconv.Itoa(len(step.Diagnostics))))
		if interrupted > 0 {
			line += fmt.Sprintf(" (%s interrupted call(s) without an attempt record)", md(strconv.Itoa(interrupted)))
		}
		if outcome := r.snapshot.StepOutcomes[step.StepRef]; outcome != "" {
			line += "; recorded outcome " + md(outcome)
		}
		r.write("%s\n", line)
		r.renderStepDepth(step)
		if selected, ok := r.snapshot.StepResults[step.StepRef]; ok {
			for _, output := range step.Outputs {
				if output.Content == selected && !hasResultProjection(output.ArtifactType) {
					r.write("  - Selected result: %s; content ref %s / %s bytes.\n", r.link(selected, "opaque result"), md(selected.BlobRef), md(strconv.FormatInt(selected.ByteLength, 10)))
					break
				}
			}
		}
	}
	if len(r.snapshot.State.Steps) == 0 {
		r.write("No executable step is recorded.\n")
	}
}

func hasResultProjection(kind string) bool {
	switch kind {
	case "chorus-review.interaction-outcome.v2", "chorus-review.implementation-report-outcome.v2":
		return true
	default:
		return registeredArtifactType(kind)
	}
}

func (r *renderer) renderStepDepth(step run.StepState) {
	if ref, ok := r.latestRefForStep(step, "chorus-review.review-candidate.v1"); ok {
		if obj, readable := r.object(ref); readable {
			r.renderCandidate(obj)
		}
	}
	// Roster/composition from approved review-record.
	if ref, ok := r.latestRefForStep(step, "chorus-review.review-record.v2"); ok {
		if obj, readable := r.object(ref); readable {
			r.renderRoster(obj)
			r.renderResolutions(obj)
			r.renderPins(obj)
		}
	}
	// Completed result and its attribution, from the reference-only record.
	if ref, ok := r.latestRefForStep(step, "chorus-review.review-completion.v1"); ok {
		if obj, readable := r.object(ref); readable {
			r.renderCompletion(obj)
		}
	}
	// Per-attempt facts. Only attempt records are attempts; their component
	// artifacts (process/wrapper observations, provider content, parse facts,
	// structured values) are reachable through the attempt's declared refs
	// and the evidence index, not rendered as attempts.
	attempts := 0
	for _, artifact := range step.Attempts {
		if isAttemptRecord(artifact.ArtifactType) {
			attempts++
			r.renderAttempt(artifact)
		}
	}
	for _, artifact := range step.Outputs {
		if artifact.ArtifactType == "chorus-review.operator-stage-response.v1" {
			r.renderOperatorAdmission(artifact)
		}
	}
	if attempts == 0 && len(step.Attempts) > 0 {
		r.write("  - Attempt records: %s\n", md("none"))
	}
}

func isAttemptRecord(kind string) bool {
	return kind == run.ReviewAttemptArtifactV2 || kind == run.ReviewAttemptArtifactV3 || kind == "chorus-review.inference-attempt.v2"
}

func (r *renderer) renderCandidate(obj map[string]any) {
	if composition, ok := obj["composition"].(map[string]any); ok {
		r.write("  - Review Candidate: %s; revision %s; selected %s; unresolved %s; omitted %s; coherent %s; approval-ready %s; provisional %s\n", md(stringValue(obj["candidate_ref"])), md(numberValue(obj["candidate_revision"])), md(numberValue(composition["selected_count"])), md(numberValue(composition["unresolved_count"])), md(numberValue(composition["omitted_count"])), md(strconv.FormatBool(boolValue(composition["coherent"]))), md(strconv.FormatBool(boolValue(composition["approval_ready"]))), md("true"))
		for _, raw := range array(obj["role_branches"]) {
			branch, _ := raw.(map[string]any)
			r.write("  - Candidate role %s: source %s; target %s; attempts %s\n", md(stringValue(branch["role_id"])), md(stringValue(branch["source"])), md(stringValue(branch["selected_target_ref"])), md(strconv.Itoa(len(array(branch["attempts"])))))
		}
		return
	}
	r.write("  - Review Candidate: %s; selected %s; unresolved %s; composition %s; provisional %s\n", md(stringValue(obj["candidate_ref"])), md(numberValue(obj["selected_count"])), md(numberValue(obj["unresolved_count"])), md(strconv.FormatBool(boolValue(obj["composition_satisfied"]))), md("true"))
}

// renderCompletion renders the factual completion record and derives the
// completed result's attribution from the final candidate the record names.
func (r *renderer) renderCompletion(obj map[string]any) {
	r.write("  - Review completion: processing %s; final candidate %s\n", md(stringValue(obj["processing_outcome"])), r.linkOrNone(obj["final_candidate_ref"], "final candidate"))
	r.renderResolutions(obj)
}

// reviewStageHasArtifact reports whether any step of the review stage
// carries the artifact: a completed stage may publish its finding set on an
// earlier step than the one that finished the stage. The completion signal
// itself stays the latest review step's stage outcome.
func reviewStageHasArtifact(state run.State, kind string) bool {
	for i := range state.Steps {
		if state.Steps[i].StageRef == "review" && hasArtifact(state.Steps[i], kind) {
			return true
		}
	}
	return false
}

func (r *renderer) renderRoster(obj map[string]any) {
	if _, current := obj["outcome"]; current {
		r.write("  - Roster: outcome %s; selected %s (provider %s, operator %s); omitted %s; clean provider roster %s; frozen %s\n", md(stringValue(obj["outcome"])), md(strconv.Itoa(len(array(obj["frozen_roster"])))), md(numberValue(obj["provider_selected_count"])), md(numberValue(obj["operator_selected_count"])), md(strconv.Itoa(len(array(obj["explicitly_omitted_roles"])))), md(strconv.FormatBool(boolValue(obj["clean_provider_roster"]))), md(strconv.FormatBool(boolValue(obj["roster_frozen"]))))
		return
	}
	required := joinValues(obj["required_roles"])
	provider, operator := reviewCounts(obj)
	selectedCount := numberValue(obj["selected_count"])
	compositionSatisfied := boolValue(obj["composition_satisfied"])
	rosterFrozen := boolValue(obj["roster_frozen"])
	operatorUsed, clean := operator > 0, rosterFrozen && operator == 0
	r.write("  - Roster: required %s; min successful %s; selected %s (provider %s, operator %s); composition %s; operator authority %s; clean provider roster %s; frozen %s\n",
		md(required), md(numberValue(obj["min_successful_roles"])), md(selectedCount), md(strconv.Itoa(provider)), md(strconv.Itoa(operator)),
		md(strconv.FormatBool(compositionSatisfied)), md(strconv.FormatBool(operatorUsed)), md(strconv.FormatBool(clean)), md(strconv.FormatBool(rosterFrozen)))
}

func reviewCounts(obj map[string]any) (int, int) {
	provider, operator := 0, 0
	for _, raw := range array(obj["role_resolutions"]) {
		resolution, _ := raw.(map[string]any)
		if stringValue(resolution["state"]) != "selected" {
			continue
		}
		if stringValue(resolution["selection_source"]) == "operator_response" {
			operator++
		} else if _, ok := parseContentRef(resolution["selected_attempt_ref"]); ok {
			provider++
		}
	}
	return provider, operator
}

func (r *renderer) renderResolutions(obj map[string]any) {
	if ref, ok := parseContentRef(obj["final_candidate_ref"]); ok {
		if candidate, readable := r.object(ref); readable {
			for _, raw := range array(candidate["role_branches"]) {
				branch, _ := raw.(map[string]any)
				r.write("  - Role %s: source %s; authority %s; target %s; value %s\n", md(stringValue(branch["role_id"])), md(stringValue(branch["source"])), md(map[bool]string{true: "operator_cue", false: "not_applicable"}[stringValue(branch["source"]) == "operator_response"]), md(stringValue(branch["selected_target_ref"])), r.linkOrNone(branch["selected_value_ref"], "selected value"))
			}
		}
		return
	}
	for _, raw := range array(obj["role_resolutions"]) {
		resolution, _ := raw.(map[string]any)
		role, state := stringValue(resolution["role"]), stringValue(resolution["state"])
		result, source := stringValue(resolution["selected_result"]), stringValue(resolution["selection_source"])
		if source == "" {
			if _, ok := parseContentRef(resolution["selected_attempt_ref"]); ok {
				source = "provider_attempt"
			}
		}
		line := fmt.Sprintf("  - Role %s: state %s; result %s", md(role), md(state), md(result))
		if source == "provider_attempt" {
			line += fmt.Sprintf("; source %s; provider target %s; attempt %s", md(source), md(stringValue(resolution["selected_target_ref"])), r.linkOrNone(resolution["selected_attempt_ref"], "attempt"))
		} else if source == "operator_response" {
			line += fmt.Sprintf("; source %s; downstream target %s; operator response %s", md(source), md(stringValue(resolution["downstream_target_ref"])), r.linkOrNone(resolution["selected_operator_response_ref"], "operator response"))
			preparation, admission := unavailable, unavailable
			if ref, ok := parseContentRef(resolution["selected_operator_response_ref"]); ok {
				if authority, readable := r.object(ref); readable {
					preparation = stringValue(authority["preparation"])
					if parseRef, ok := parseContentRef(authority["parse_fact_ref"]); ok {
						if fact, readable := r.object(parseRef); readable && boolValue(fact["parsed"]) && numberValue(fact["finding_count"]) == numberValue(authority["finding_count"]) {
							admission = "contract_valid"
						}
					}
				}
			}
			line += fmt.Sprintf("; preparation %s; admission %s", md(preparation), md(admission))
		}
		r.write("%s\n", line)
	}
}

func (r *renderer) renderPins(obj map[string]any) {
	for _, raw := range array(obj["frozen_roster"]) {
		pin, _ := raw.(map[string]any)
		if stringValue(pin["role_id"]) != "" {
			r.write("  - Pin %s: source %s; downstream target %s; value %s; projections %s\n", md(stringValue(pin["role_id"])), md(stringValue(pin["selection_source"])), md(stringValue(pin["downstream_target_ref"])), r.linkOrNone(pin["selected_value_ref"], "selected value"), md(joinValues(pin["required_downstream_projection_refs"])))
			continue
		}
		if stringValue(pin["selection_source"]) == "operator_response" {
			r.write("  - Pin %s: operator response %s; downstream target %s\n", md(stringValue(pin["role"])), r.linkOrNone(pin["operator_response_ref"], "operator response"), md(stringValue(pin["downstream_target_ref"])))
		} else {
			r.write("  - Pin %s: provider target %s; attempt %s\n", md(stringValue(pin["role"])), md(stringValue(pin["target_ref"])), r.linkOrNone(pin["attempt_ref"], "attempt"))
		}
	}
}

func (r *renderer) renderOperatorAdmission(artifact run.ArtifactRef) {
	obj, readable := r.object(artifact.Content)
	if !readable {
		return
	}
	admissionRef, ok := parseContentRef(obj["admission_fact_ref"])
	if !ok {
		return
	}
	fact, readable := r.object(admissionRef)
	if !readable {
		return
	}
	r.write("  - Operator admission: context %s; policy %s; outcome %s; generation %s; canonical %s; semantic %s; evidence %s\n", md(stringValue(fact["context_ref"])), md(stringValue(fact["semantic_policy_ref"])), md(stringValue(fact["outcome"])), md(stringValue(fact["generation_status"])), md(stringValue(fact["canonical_status"])), md(stringValue(fact["semantic_status"])), r.link(artifact.Content, "operator response"))
}

func (r *renderer) renderAttempt(artifact run.ArtifactRef) {
	obj, readable := r.object(artifact.Content)
	if !readable {
		r.write("  - Attempt %s: unavailable\n", md(artifact.ArtifactType))
		return
	}
	role := stringValue(obj["role"])
	target := stringValue(obj["target_ref"])
	source := stringValue(obj["execution_source"])
	if routing := stringValue(obj["routing_source"]); routing != "" {
		source += "/" + routing
	}
	availability := stringValue(obj["availability"])
	parseStatus := stringValue(obj["parse_status"])
	line := fmt.Sprintf("  - Attempt %s: role %s; target %s; source %s; availability %s; parse %s",
		md(artifact.ArtifactType), md(role), md(target), md(source), md(availability), md(parseStatus))
	if cache := stringValue(obj["cache_publication"]); cache != "" {
		line += "; cache " + md(cache)
	}
	if recovery := stringValue(obj["recovery_interaction_ref"]); recovery != "" {
		line += "; recovery " + md(recovery)
	}
	if admissionRef, ok := parseContentRef(obj["admission_fact_ref"]); ok {
		if fact, readable := r.object(admissionRef); readable {
			line += "; context " + md(stringValue(fact["context_ref"])) + "; policy " + md(stringValue(fact["semantic_policy_ref"])) + "; admission " + md(stringValue(fact["outcome"]))
		}
	}
	if _, present := obj["finding_count"]; present {
		line += "; findings " + md(numberValue(obj["finding_count"]))
	}
	if planned := stringValue(obj["planned_start"]); planned != "" {
		line += "; planned " + md(planned)
	}
	if started := stringValue(obj["actual_start"]); started != "" {
		line += "; started " + md(started)
	}
	line += "; evidence " + r.link(artifact.Content, "attempt")
	r.write("%s\n", line)
	if stringValue(obj["context_ref"]) == "framing_ballot.v2" {
		if parseRef, ok := parseContentRef(obj["parse_fact_ref"]); ok {
			if fact, readable := r.object(parseRef); readable && stringValue(fact["outcome"]) == "canonical_invalid" {
				if detail := stringValue(fact["error"]); detail != "" {
					r.write("    - Ballot rejection: %s; evidence %s\n", md(detail), r.link(parseRef, "parse fact"))
				}
			}
		}
	}
	if observationRef, ok := parseContentRef(obj["wrapper_observation_ref"]); ok {
		if observation, readable := r.object(observationRef); readable {
			identity := stringValue(observation["wrapper_schema"])
			if identity == "chorus-review.inference-observation.v1" || identity == "chorus-review.inference-observation.v2" {
				r.write("    - Submission: wiring %s; outcome %s; availability %s; error %s; evidence %s\n", md(stringValue(observation["executor_kind"])), md(stringValue(observation["operation_outcome"])), md(stringValue(observation["availability"])), md(stringValue(observation["error_code"])), r.link(observationRef, "observation"))
			}
		}
	}
	// An automatic advance renders from the shared typed projection (spec
	// 031 FR-014), so this sub-line and issue #13's packets cannot drift.
	if assignmentRef, ok := parseContentRef(obj["assignment_ref"]); ok {
		if raw, readable := r.object(assignmentRef); readable {
			encoded, _ := json.Marshal(raw)
			var assignment run.AssignmentV1
			if json.Unmarshal(encoded, &assignment) == nil {
				if line, advanced := run.ProjectAdvanceDispatch(assignment); advanced {
					r.write("    - %s; evidence %s\n", run.FormatAdvanceDispatch(line), r.link(assignmentRef, "assignment"))
				}
			}
		}
	}
	// Client self-reported material always carries the host-declared label
	// (SC-006); the report renders no usage, cost, or token accounting.
	if processRef, ok := parseContentRef(obj["process_observation_ref"]); ok {
		if record, readable := r.object(processRef); readable {
			declared := objectMap(objectMap(record["evidence"])["host_declared"])
			if version := stringValue(declared["version_self_description"]); version != "" {
				r.write("    - Host-declared (unverified client self-report): version %s; redactions %s under %s\n", md(version), md(numberValue(declared["redaction_count"])), md(stringValue(declared["redaction_ruleset"])))
			}
		}
	}
}

func (r *renderer) linkOrNone(value any, label string) string {
	if ref, ok := parseContentRef(value); ok {
		return r.link(ref, label)
	}
	return md("none")
}

func (r *renderer) latestRefForStep(step run.StepState, kind string) (store.ContentRef, bool) {
	for i := len(step.Outputs) - 1; i >= 0; i-- {
		if step.Outputs[i].ArtifactType == kind {
			return step.Outputs[i].Content, true
		}
	}
	return store.ContentRef{}, false
}

func (r *renderer) findings() {
	ref, ok := r.latestRef("chorus-review.normalized-findings.v1")
	if !ok {
		r.write("No normalized finding set is recorded.\n")
		return
	}
	object, readable := r.object(ref)
	r.write("Normalized finding set: %s.\n", r.link(ref, "evidence"))
	if !readable {
		r.write("Exact finding bytes are unavailable.\n")
		return
	}
	values := array(object["findings"])
	if len(values) == 0 {
		r.write("No usable findings were recorded.\n")
	}
	for _, raw := range values {
		finding, _ := raw.(map[string]any)
		fields, _ := finding["canonicalized_fields"].(map[string]any)
		severity := stringValue(fields["severity"])
		if severity == "" {
			severity = stringValue(finding["lane"])
		}
		r.write("- %s (%s): %s — %s\n", md(stringValue(finding["stable_finding_ref"])), md(severity), md(stringValue(fields["title"])), md(stringValue(fields["concern"])))
		for _, g := range array(finding["grounding"]) {
			ground, _ := g.(map[string]any)
			r.write("  - Grounding %s: %s", md(numberValue(ground["evidence_index"])), md(stringValue(ground["status"])))
			if source := stringValue(ground["selected_source_ref"]); source != "" {
				r.write(" at %s lines %s–%s", md(source), md(numberValue(ground["line_start"])), md(numberValue(ground["line_end"])))
			}
			r.write("\n")
		}
	}
}

func (r *renderer) grouping() {
	if ref, ok := r.latestRef("chorus-review.framing-input.v2"); ok {
		value, available := r.object(ref)
		if available {
			r.write("Selected Framing input: %s; findings %d; Review context %s.\n", r.link(ref, "evidence"), len(array(value["findings"])), r.linkedContentField(value, "review_context_ref"))
		} else {
			r.write("Selected Framing input is unavailable: %s.\n", r.link(ref, "unavailable evidence"))
		}
		return
	}
	if r.hasFreshStage("framing") {
		r.write("Framing input and operator selection are in progress.\n")
		return
	}
	if framing, ok := r.omittedFraming(); ok {
		r.write("%s\n", md(framing))
		return
	}
	groupRef, grouped := r.latestRef("chorus-review.grouping.v1")
	selectionRef, selected := r.latestRef("chorus-review.framing-selection.v1")
	if !grouped && !selected {
		r.write("No grouping or member selection has run.\n")
		return
	}
	if grouped {
		object, _ := r.object(groupRef)
		r.write("Initial grouping: %s; %s units.\n", r.link(groupRef, "evidence"), md(strconv.Itoa(len(array(object["units"])))))
	}
	if selected {
		object, _ := r.object(selectionRef)
		r.write("Predicted dissent-likelihood selection: %s. Eligible %s; selected %s; excluded/unknown %s.\n", r.link(selectionRef, "evidence"), md(joinValues(object["eligible"])), md(joinValues(object["selected"])), md(joinValues(object["excluded"])))
		for i, raw := range array(object["steps"]) {
			step, _ := raw.(map[string]any)
			r.write("- Step %s: selected before %s; chose %s; reason %s; nearest %s; aggregate %s\n", md(strconv.Itoa(i+1)), md(joinValues(step["selected_before"])), md(stringValue(step["chosen"])), md(stringValue(step["reason"])), md(vectorSummary(step["nearest"])), md(vectorSummary(step["aggregate"])))
		}
	}
}

func (r *renderer) questionsCause() {
	configuration, available := r.object(r.snapshot.State.Configuration.Resolution.Content)
	if !available {
		return
	}
	profile := objectMap(configuration["effective_profile"])
	value, present := profile["question_max_immediate"].(json.Number)
	if !present {
		return
	}
	cap, err := value.Int64()
	if err != nil || cap < 0 {
		return
	}
	var ballots, questions *run.StepState
	for i := range r.snapshot.State.Steps {
		step := &r.snapshot.State.Steps[i]
		if step.StageRef != "framing" {
			continue
		}
		switch step.StepRef {
		case "framing_ballots":
			ballots = step
		case "framing_questions":
			questions = step
		}
	}
	if cap == 0 {
		if questions == nil && ballots != nil && ballots.Status == "completed" && r.snapshot.StepOutcomes["framing_ballots"] == "completed" && hasArtifact(*ballots, "chorus-review.raw-ballot-wave.v2") {
			r.write("- Questions are disabled by the captured profile.\n")
		}
		return
	}
	if questions == nil || questions.Status != "completed" || r.snapshot.StepOutcomes["framing_questions"] != "completed" {
		return
	}
	questionnaire, found := r.latestRefForStep(*questions, "chorus-review.semantic-framing-questions.v1")
	if !found {
		return
	}
	selected, available := r.object(questionnaire)
	if !available {
		return
	}
	generated, valid := selected["questions"].([]any)
	if !valid || len(generated) != 0 {
		return
	}
	contextRef, found := r.latestRefForStep(*questions, "chorus-review.semantic-question-presentation.v1")
	if !found {
		return
	}
	context, available := r.object(contextRef)
	if !available {
		return
	}
	linked, valid := parseContentRef(context["questionnaire_ref"])
	presented, ordered := context["presented_question_refs"].([]any)
	if !valid || linked != questionnaire || !ordered || len(presented) != 0 {
		return
	}
	r.write("- Questions generation returned an empty result.\n")
}

func (r *renderer) framing() {
	if r.hasFreshStage("framing") {
		r.questionsCause()
		for _, step := range r.snapshot.State.Steps {
			if step.StageRef != "framing" {
				continue
			}
			r.write("- Framing %s: %s", md(step.StepRef), md(step.Status))
			for _, output := range step.Outputs {
				r.write("; %s %s", md(output.ArtifactType), r.link(output.Content, "evidence"))
			}
			r.write(".\n")
		}
		if ref, ok := r.latestRef("chorus-review.framing-output.v2"); ok {
			value, available := r.object(ref)
			if available {
				label := "Selected Framing output published; stage completion pending"
				if framing := stage(r.snapshot.State, "framing"); framing != nil && framing.Status == "completed" {
					for _, output := range framing.Outputs {
						if output.ArtifactType == "chorus-review.framing-output.v2" && output.Content == ref {
							label = "Completed selected Framing output"
							break
						}
					}
				}
				r.write("- %s: %s; strategy %s; selection %s.\n", label, r.link(ref, "evidence"), md(stringValue(value["framing_strategy"])), r.linkedContentField(value, "selection_ref"))
			} else {
				r.write("- Selected Framing output unavailable: %s.\n", r.link(ref, "unavailable evidence"))
			}
		}
		return
	}
	if framing, ok := r.omittedFraming(); ok {
		r.write("%s\n", md(framing))
		return
	}
	refs := r.refs("chorus-review.framing-ballot.v1")
	if len(refs) == 0 {
		r.write("No framing ballot is recorded.\n")
	} else {
		r.write("- Parseable ballot evidence: %s\n", md(strconv.Itoa(len(refs))))
	}
	if ref, ok := r.latestRef("chorus-review.framing-record.v1"); ok {
		object, _ := r.object(ref)
		r.write("- Framing record: %s; consensus units %s; contested units %s\n", r.link(ref, "evidence"), md(strconv.Itoa(len(objectMap(object["consensus"])))), md(strconv.Itoa(len(objectMap(object["contested"])))))
	}
	if ref, ok := r.latestRef("chorus-review.decision-frame.v1"); ok {
		object, _ := r.object(ref)
		r.write("- Operator frame: %s; authority `operator_cue`; objective %s; groups %s; constraints %s\n", r.link(ref, "evidence"), md(stringValue(object["objective"])), md(strconv.Itoa(len(array(object["frame_groups"])))), md(strconv.Itoa(len(array(object["constraints"])))))
	} else if r.pendingLabel() == "decision_frame" {
		r.write("The complete framing evidence awaits the operator Decision Frame.\n")
	}
}

func (r *renderer) planSupport() {
	ref, ok := r.latestRef("chorus-review.plan-support.v1")
	if !ok {
		r.write("Plan-support evidence is unavailable from the selected state.\n")
		return
	}
	object, readable := r.object(ref)
	r.write("Plan-support record: %s.\n", r.link(ref, "evidence"))
	if !readable {
		return
	}
	for _, key := range []string{"goal_contract", "project_guidance"} {
		value, _ := object[key].(map[string]any)
		r.write("- %s: requirement %s; state %s; diagnostics %s\n", md(key), md(stringValue(value["requirement"])), md(stringValue(value["state"])), md(strconv.Itoa(len(array(value["diagnostics"])))))
	}
	// The admitted goal-mapping definition is ordinary run evidence: it
	// is linked here so an operator can reach the exact definition bytes
	// beside the plan-support record, with no parsing or reinterpretation.
	if ref, ok := r.latestRef(run.GoalMappingDefinitionArtifactV1); ok {
		r.write("- Goal mapping definition: %s\n", r.link(ref, "evidence"))
	}
}

func (r *renderer) options() {
	if r.hasFreshStage("options") {
		for _, step := range r.snapshot.State.Steps {
			if step.StageRef != "options" {
				continue
			}
			r.write("- Options %s: %s", md(step.StepRef), md(step.Status))
			for _, output := range step.Outputs {
				r.write("; %s %s", md(output.ArtifactType), r.link(output.Content, "evidence"))
			}
			r.write(".\n")
		}
		if ref, ok := r.latestRef("chorus-review.options-frame.v2"); ok {
			value, available := r.object(ref)
			if available {
				r.write("- Selected Options frame: %s; selected units %d; Framing output %s.\n", r.link(ref, "evidence"), len(array(value["units"])), r.linkedContentField(value, "framing_output_ref"))
				if len(array(value["units"])) == 0 && r.snapshot.StepOutcomes["options_input"] == "no_build" {
					r.write("- Selected Options input authorized no build; no generation or evaluation was performed.\n")
				} else if len(array(value["units"])) == 0 && r.snapshot.StepOutcomes["options_input"] == "brief_ready" {
					r.write("- The operator settled every build Problem at Options input. No generation, evaluation, or Option Choice ran.\n")
				} else if len(array(value["units"])) == 0 {
					r.write("- Selected Options frame has zero build units; the recorded outcome is unresolved.\n")
				}
			} else {
				r.write("- Selected Options frame unavailable: %s.\n", r.link(ref, "unavailable evidence"))
			}
		}
		if ref, ok := r.latestRef(deliberate.ImplementationBriefV4); ok {
			r.optionsV4Brief(ref)
		} else if ref, ok := r.latestRef(deliberate.ImplementationBriefV3); ok {
			r.write("- Historical Implementation Brief: %s.\n", r.link(ref, "evidence"))
		}
		return
	}
	for _, ref := range r.refs("chorus-review.options-record.v1") {
		object, _ := r.object(ref)
		candidateCount := len(array(object["candidates"]))
		visibleCount := len(array(object["visible_candidate_refs"]))
		if candidateCount == 0 && visibleCount > 0 {
			// generated_only stores candidate bodies in option-candidates.v1 and
			// records visibility here without scoring-specific result fields.
			candidateCount = visibleCount
		}
		r.write("- Group %s: %s; candidates %s; visible %s; member failures %s\n", md(stringValue(object["group_ref"])), r.link(ref, "options evidence"), md(strconv.Itoa(candidateCount)), md(strconv.Itoa(visibleCount)), md(strconv.Itoa(len(array(object["member_failures"])))))
	}
	for _, ref := range r.refs("chorus-review.option-choice.v1") {
		object, _ := r.object(ref)
		r.write("- Operator choice %s for %s: authority `operator_cue`; origin %s; selected %s. %s\n", md(stringValue(object["option_choice_ref"])), md(stringValue(object["group_ref"])), md(stringValue(object["origin"])), md(joinValues(object["selected_candidate_refs"])), r.link(ref, "evidence"))
	}
	if ref, ok := r.latestRef(deliberate.ImplementationBriefV3); ok {
		r.write("Historical Implementation Brief: %s.\n", r.link(ref, "evidence"))
	} else if ref, ok := r.latestRef("chorus-review.implementation-brief.v1"); ok {
		object, _ := r.object(ref)
		if origin := stringValue(object["frame_origin"]); origin == "implicit_no_framing" {
			r.write("Framing: %s\n", md(deliberate.StageSkippedNote))
		}
		r.write("Implementation Brief %s contains %s addressable elements. %s\n", md(stringValue(object["implementation_brief_ref"])), md(strconv.Itoa(len(array(object["elements"])))), r.link(ref, "evidence"))
	} else if r.pendingLabel() == "option_choice" {
		r.write("Candidate evidence awaits one complete operator option choice.\n")
	} else if len(r.refs("chorus-review.options-record.v1")) == 0 {
		r.write("No options or operator choice exists.\n")
	}
}

func (r *renderer) latestNativeBrief() (store.ContentRef, bool) {
	if ref, ok := r.latestRef(deliberate.ImplementationBriefV4); ok {
		return ref, true
	}
	return r.latestRef(deliberate.ImplementationBriefV3)
}

func (r *renderer) optionsV4Brief(ref store.ContentRef) {
	var brief deliberate.ImplementationBriefV4Wire
	data, err := r.snapshot.Blobs.ReadBlob(ref)
	if err != nil || json.Unmarshal(data, &brief) != nil || brief.Schema != deliberate.ImplementationBriefV4 {
		r.write("- Selected Implementation Brief unavailable: %s.\n", r.link(ref, "unavailable evidence"))
		return
	}
	r.write("- Selected Implementation Brief %s: units %d; obligations %d. %s\n", md(brief.BriefRef), len(brief.Units), len(brief.Obligations), r.link(ref, "evidence"))
	for _, unit := range brief.Units {
		if unit.Origin.Kind != "chosen" {
			if unit.FrameContentRef != nil {
				r.write("  - %s: selected at Option Choice; %s.\n", md(unit.UnitRef), r.link(*unit.FrameContentRef, "recorded Options input"))
			}
			continue
		}
		r.write("  - %s: settled at Options input", md(unit.UnitRef))
		if unit.Origin.OptionsInputAnswerRef != nil {
			r.write("; %s", r.link(*unit.Origin.OptionsInputAnswerRef, "accepted answer"))
		}
		if sources, err := run.ResolveChosenBriefSources(r.snapshot.Blobs, unit); err == nil {
			for _, source := range sources {
				r.write("; %s", r.link(source.Evidence, source.Alias))
			}
		} else {
			r.write("; source evidence unavailable")
		}
		r.write(".\n")
	}
}

func (r *renderer) disposition() {
	if ref, hasBrief := r.latestNativeBrief(); hasBrief {
		r.write("Selected Implementation Brief handoff: %s.\n", r.link(ref, "evidence"))
		if reportRef, hasReport := r.latestRef("chorus-review.implementation-report.v2"); hasReport {
			value, available := r.object(reportRef)
			if !available {
				r.write("Factual implementation report is unavailable. %s\n", r.link(reportRef, "unavailable evidence"))
				return
			}
			r.write("Factual implementation report: %s. Terminal disposition recorded by the operator: %s.\n", r.link(reportRef, "evidence"), md(stringValue(value["terminal_disposition"])))
			report := objectMap(value["report"])
			for _, raw := range array(report["obligations"]) {
				row := objectMap(raw)
				status := stringValue(row["outcome"])
				if status == "" {
					status = stringValue(row["performance"])
					if result := stringValue(row["result"]); result != "" {
						status += " / " + result
					}
				}
				r.write("- Obligation %s: %s; %s%s.\n", md(stringValue(row["obligation_ref"])), md(status), md(stringValue(row["summary"])), reportGapDetail(row))
			}
			for _, raw := range array(report["original_risks"]) {
				row := objectMap(raw)
				r.write("- Original risk %s: %s%s.\n", md(stringValue(row["risk_ref"])), md(stringValue(row["exposure"])), reportGapDetail(row))
			}
			for _, raw := range array(report["new_risks"]) {
				row := objectMap(raw)
				r.write("- New risk %s: %s%s.\n", md(stringValue(row["new_risk_ref"])), md(stringValue(row["exposure"])), reportGapDetail(row))
			}
		} else if r.snapshot.State.Run.Status == "terminal" {
			r.write("No implementation report was submitted before terminal Stop.\n")
		} else {
			r.write("Factual implementation accounting is pending; an accepted answer may still be completing.\n")
		}
		return
	}
	briefRef, brief := r.latestRef("chorus-review.implementation-brief.v1")
	if brief {
		r.write("Implementation Brief handoff: %s.\n", r.link(briefRef, "evidence"))
	}
	matrixRef, matrix := r.latestRef("chorus-review.disposition-matrix.v1")
	if !matrix {
		if brief {
			r.write("No exact implementation submission or disposition matrix is recorded.\n")
		} else {
			r.write("No Implementation Brief or disposition matrix exists.\n")
		}
		return
	}
	object, _ := r.object(matrixRef)
	coverage := objectMap(object["coverage"])
	r.write("Disposition matrix: %s. Authority `operator_cue`; coverage %s expected / %s received; complete %s.\n", r.link(matrixRef, "evidence"), md(numberValue(coverage["expected_count"])), md(numberValue(coverage["received_count"])), md(strconv.FormatBool(boolValue(coverage["complete"]))))
	r.write("- Missing: %s; duplicate: %s; unknown: %s\n", md(joinValues(coverage["missing_element_refs"])), md(joinValues(coverage["duplicate_element_refs"])), md(joinValues(coverage["unknown_element_refs"])))
	for _, raw := range array(object["elements"]) {
		row, _ := raw.(map[string]any)
		r.write("- %s: %s; citations %s; remaining risks %s; introduced risks %s\n", md(stringValue(row["element_ref"])), md(stringValue(row["disposition"])), md(strconv.Itoa(len(array(row["citations"])))), md(riskSummary(row["remaining_risks"])), md(riskSummary(row["introduced_risks"])))
	}
}

func reportGapDetail(row map[string]any) string {
	reason := stringValue(objectMap(row["evidence"])["evidence_unavailable_reason"])
	if reason == "" {
		return ""
	}
	return "; evidence unavailable: " + md(reason)
}

func (r *renderer) terminal() {
	if r.snapshot.State.Terminal == nil {
		if r.pendingLabel() == "terminal_response" || r.pendingLabel() == "terminal" {
			r.write("A terminal operator response is pending.\n")
		} else {
			r.write("No ordinary terminal operator response is recorded.\n")
		}
		return
	}
	ref := r.snapshot.State.Terminal.Content
	object, readable := r.object(ref)
	r.write("Terminal evidence: %s. Authority `operator_cue`.\n", r.link(ref, "evidence"))
	if !readable {
		return
	}
	r.write("- Disposition: %s\n- Rationale: %s\n- Accepted risks: %s\n", md(stringValue(object["disposition"])), md(stringValue(object["rationale"])), md(joinValues(object["accepted_risk_refs"])))
}

func (r *renderer) unresolved() {
	facts := 0
	if damage := r.snapshot.LogDamage; damage != nil {
		r.write("- Run log first unreadable sequence %s: %s. Later facts and referenced material are unavailable.\n", md(strconv.Itoa(damage.Sequence)), md(damage.Reason))
		facts++
	}
	if pending := r.snapshot.State.PendingInteraction; pending != nil {
		r.write("- Pending interaction %s (%s).\n", md(pending.InteractionRef), md(r.pendingLabel()))
		facts++
	}
	for _, source := range r.snapshot.State.SourcePackage.SourceRecords {
		if source.Materialization.State == "unavailable" {
			r.write("- Source %s is unavailable; no substitute was discovered.\n", md(source.SourceRef))
			facts++
		}
	}
	for _, step := range r.snapshot.State.Steps {
		if step.Status == "failed" || step.Status == "stopped" || step.Status == "omitted" {
			r.write("- Step %s is %s.\n", md(step.StepRef), md(step.Status))
			facts++
		}
	}
	missingSections := make([]int, 0, len(r.evidence.unavailable))
	for section := range r.evidence.unavailable {
		if section != 12 {
			missingSections = append(missingSections, section)
		}
	}
	sort.Ints(missingSections)
	for _, section := range missingSections {
		r.write("- Section %s has referenced evidence whose exact bytes are unavailable.\n", md(strconv.Itoa(section)))
		facts++
	}
	if ref, ok := r.latestRef("chorus-review.disposition-matrix.v1"); ok {
		object, _ := r.object(ref)
		// One row per unique risk_ref. A risk carried by more than one matrix
		// element is classified duplicate by the terminal domain and can never
		// be accepted; label it instead of repeating it per element.
		seen := map[string]bool{}
		elements := map[string]map[string]bool{}
		occurrences := map[string]int{}
		order := []string{}
		statements := map[string]string{}
		for _, raw := range array(object["elements"]) {
			row, _ := raw.(map[string]any)
			elementRef := stringValue(row["element_ref"])
			for _, key := range []string{"remaining_risks", "introduced_risks"} {
				for _, risk := range array(row[key]) {
					value, _ := risk.(map[string]any)
					riskRef := stringValue(value["risk_ref"])
					occurrences[riskRef]++
					if elements[riskRef] == nil {
						elements[riskRef] = map[string]bool{}
					}
					elements[riskRef][elementRef] = true
					if !seen[riskRef] {
						seen[riskRef] = true
						order = append(order, riskRef)
						statements[riskRef] = stringValue(value["statement"])
					}
				}
			}
		}
		for _, riskRef := range order {
			line := fmt.Sprintf("- Risk %s: %s", md(riskRef), md(statements[riskRef]))
			// The terminal domain classifies a risk ref occurring more than
			// once as duplicate and refuses to accept it; mirror that rule.
			if occurrences[riskRef] > 1 {
				line += fmt.Sprintf(" (listed %s times on %s elements; duplicate risk refs are ineligible for acceptance)", md(strconv.Itoa(occurrences[riskRef])), md(strconv.Itoa(len(elements[riskRef]))))
			}
			r.write("%s\n", line)
			facts++
		}
	}
	if ref, ok := r.latestRef("chorus-review.implementation-report.v2"); ok {
		if value, readable := r.object(ref); readable {
			report := objectMap(value["report"])
			for _, family := range []struct{ field, identity string }{{"obligations", "obligation_ref"}, {"original_risks", "risk_ref"}, {"new_risks", "new_risk_ref"}} {
				for _, raw := range array(report[family.field]) {
					row := objectMap(raw)
					reason := stringValue(objectMap(row["evidence"])["evidence_unavailable_reason"])
					if reason != "" {
						r.write("- Factual report %s %s records unavailable evidence: %s.\n", md(family.field), md(stringValue(row[family.identity])), md(reason))
						facts++
					}
				}
			}
		}
	}
	if facts == 0 {
		r.write("No unresolved or unavailable fact is recorded.\n")
	}
}

func (r *renderer) renderEvidence() {
	for _, item := range r.evidence.ordered() {
		r.write("<a id=\"evidence-e-%06d\"></a>\n### E-%06d — %s\n", item.ordinal, item.ordinal, safeTitle(item.kinds))
		switch item.kind {
		case evidenceState:
			if r.snapshot.LogIsV2 {
				r.write("- Revision: %s\n- Open: [run log](run-log.jsonl)\n", md(strconv.Itoa(item.stateRevision)))
			} else {
				r.write("- State revision: %s\n- Open: [state](state.yaml)\n", md(strconv.Itoa(item.stateRevision)))
			}
		case evidenceLog:
			if r.snapshot.LogIsV2 {
				r.write("- Log sequence: %s\n- Open: [log](run-log.jsonl)\n", md(strconv.Itoa(item.logSequence)))
			} else {
				r.write("- Log sequence: %s\n- Open: [log](log.jsonl)\n", md(strconv.Itoa(item.logSequence)))
			}
		case evidenceBlob:
			r.write("- Content ref: %s / %s bytes\n- Availability: %s\n", md(item.ref.BlobRef), md(strconv.FormatInt(item.ref.ByteLength, 10)), md(map[bool]string{true: "available", false: "unavailable"}[item.available]))
			if item.available {
				r.write("- Open: [blob](%s)\n", blobLink(item.ref))
			}
		}
		if len(item.semanticRefs) > 0 {
			r.write("- Semantic refs: %s\n", md(strings.Join(item.semanticRefs, ", ")))
		}
		r.write("\n")
	}
}

func (r *renderer) refs(kind string) []store.ContentRef {
	out := []store.ContentRef{}
	seen := map[string]bool{}
	add := func(ref store.ContentRef) {
		if !seen[ref.BlobRef] {
			seen[ref.BlobRef] = true
			out = append(out, ref)
		}
	}
	for _, step := range r.snapshot.State.Steps {
		for _, group := range [][]run.ArtifactRef{step.Inputs, step.Attempts, step.Outputs, step.Diagnostics} {
			for _, artifact := range group {
				if artifact.ArtifactType == kind {
					add(artifact.Content)
				}
			}
		}
	}
	if r.snapshot.State.Terminal != nil && r.snapshot.State.Terminal.ArtifactType == kind {
		add(r.snapshot.State.Terminal.Content)
	}
	return out
}

func (r *renderer) latestRef(kind string) (store.ContentRef, bool) {
	refs := r.refs(kind)
	if len(refs) == 0 {
		return store.ContentRef{}, false
	}
	return refs[len(refs)-1], true
}

func (r *renderer) object(ref store.ContentRef) (map[string]any, bool) {
	if value, ok := r.objects[ref.BlobRef]; ok {
		return value, true
	}
	item := r.evidence.items[blobKey(ref.BlobRef)]
	if item == nil || !item.available {
		return map[string]any{}, false
	}
	value, err := decodeObject(item.data)
	if err != nil {
		return map[string]any{}, false
	}
	r.objects[ref.BlobRef] = value
	return value, true
}

func (r *renderer) hasFreshStage(stageRef string) bool {
	if r.snapshot.State.Configuration.Resolution.ArtifactType != run.ConfigurationResolutionArtifactV8 {
		return false
	}
	for _, step := range r.snapshot.State.Steps {
		if step.StageRef == stageRef && step.Status != "omitted" {
			return true
		}
	}
	return false
}
func (r *renderer) linkedContentField(object map[string]any, key string) string {
	field, ok := object[key].(map[string]any)
	if !ok {
		return "unrecorded"
	}
	blob := stringValue(field["blob_ref"])
	if blob == "" {
		return "unrecorded"
	}
	length, ok := field["byte_length"].(json.Number)
	if !ok {
		return "unrecorded"
	}
	size, err := length.Int64()
	if err != nil || size < 0 {
		return "unrecorded"
	}
	return r.link(store.ContentRef{BlobRef: blob, ByteLength: size}, "evidence")
}
func (r *renderer) pendingLabel() string {
	if r.snapshot.State.PendingInteraction == nil {
		return ""
	}
	object, ok := r.object(r.snapshot.State.PendingInteraction.Brief)
	if !ok {
		return "unavailable"
	}
	label, _ := object["label"].(map[string]any)
	return stringValue(label["type"])
}

func (r *renderer) link(ref store.ContentRef, label string) string {
	// The label describes the reference; the ordinal keeps first-inline-use
	// numbering and identity reuse observable in prose (plan §4.3).
	ordinal := r.evidence.useBlob(ref)
	return fmt.Sprintf("[%s E-%06d](#evidence-e-%06d)", label, ordinal, ordinal)
}

func stage(state run.State, stageRef string) *run.StepState {
	var found *run.StepState
	for i := range state.Steps {
		if state.Steps[i].StageRef == stageRef {
			found = &state.Steps[i]
		}
	}
	return found
}

// omittedFraming reports the fixed skipped-stage note when the resolved
// profile omitted Framing (a persisted framing step with status omitted and
// no call or artifact).
func (r *renderer) omittedFraming() (string, bool) {
	for _, step := range r.snapshot.State.Steps {
		if step.StageRef == "framing" && step.Status == "omitted" {
			return deliberate.StageSkippedNote, true
		}
	}
	return "", false
}

func completedStepOutput(state run.State, stepRef, kind string) bool {
	for _, step := range state.Steps {
		if step.StepRef == stepRef && step.Status == "completed" {
			for _, out := range step.Outputs {
				if out.ArtifactType == kind {
					return true
				}
			}
		}
	}
	return false
}
func hasArtifact(step run.StepState, kind string) bool {
	for _, group := range [][]run.ArtifactRef{step.Inputs, step.Attempts, step.Outputs, step.Diagnostics} {
		for _, artifact := range group {
			if artifact.ArtifactType == kind {
				return true
			}
		}
	}
	return false
}

func md(value string) string {
	return "`" + strings.ReplaceAll(strconv.Quote(value), "`", `\u0060`) + "`"
}

func stringValue(value any) string {
	s, _ := value.(string)
	return s
}
func numberValue(value any) string {
	switch v := value.(type) {
	case json.Number:
		return v.String()
	case float64:
		return strconv.FormatInt(int64(v), 10)
	case int:
		return strconv.Itoa(v)
	default:
		return "0"
	}
}
func boolValue(value any) bool { b, _ := value.(bool); return b }
func array(value any) []any    { values, _ := value.([]any); return values }
func objectMap(value any) map[string]any {
	values, _ := value.(map[string]any)
	return values
}
func joinValues(value any) string {
	values := array(value)
	out := make([]string, 0, len(values))
	for _, value := range values {
		out = append(out, fmt.Sprint(value))
	}
	if len(out) == 0 {
		return "none"
	}
	return strings.Join(out, ", ")
}
func vectorSummary(value any) string {
	object, parts := objectMap(value), []string{}
	if len(object) == 0 {
		return "none"
	}
	for _, key := range []string{"exclusive_critical", "exclusive_high", "exclusive_medium", "exclusive_low", "exclusive_severityless", "shared_gap_3", "shared_gap_2", "shared_gap_1", "observed_agreement"} {
		if number := numberValue(object[key]); number != "0" {
			parts = append(parts, key+"="+number)
		}
	}
	if len(parts) == 0 {
		return "zero vector"
	}
	return strings.Join(parts, ", ")
}
func riskSummary(value any) string {
	out := []string{}
	for _, raw := range array(value) {
		risk, _ := raw.(map[string]any)
		ref := stringValue(risk["risk_ref"])
		statement := stringValue(risk["statement"])
		if statement != "" {
			out = append(out, ref+" ("+statement+")")
		} else {
			out = append(out, ref)
		}
	}
	if len(out) == 0 {
		return "none"
	}
	return strings.Join(out, ", ")
}
func safeTitle(kinds []string) string {
	title := strings.NewReplacer("`", " ", "<", " ", ">", " ", "#", " ", "[", " ", "]", " ", "\n", " ", "\r", " ", "\"", " ", "=", " ").Replace(strings.Join(kinds, ", "))
	title = strings.Join(strings.Fields(title), " ")
	if title == "" {
		return "Evidence"
	}
	return title
}
