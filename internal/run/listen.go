package run

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/review"
	"github.com/wikey/chorus-review/internal/store"
	"go.yaml.in/yaml/v3"
)

type EvidenceLocation struct {
	ArtifactType string           `json:"artifact_type"`
	Content      store.ContentRef `json:"content"`
	Path         string           `json:"path"`
}
type SlotSummary struct {
	StepRef           string   `json:"step_ref"`
	StageRef          string   `json:"stage_ref"`
	Status            string   `json:"status"`
	RoleID            string   `json:"role_id,omitempty"`
	TargetRef         string   `json:"target_ref,omitempty"`
	AttemptTypes      []string `json:"attempt_types"`
	OutputTypes       []string `json:"output_types"`
	ParseState        string   `json:"parse_state"`
	FindingCount      int      `json:"finding_count"`
	ContextRef        string   `json:"context_ref,omitempty"`
	SemanticPolicyRef string   `json:"semantic_policy_ref,omitempty"`
	AdmissionOutcome  string   `json:"admission_outcome,omitempty"`
}
type ReviewSummary struct {
	RoleCount              int      `json:"role_count"`
	SelectedCount          int      `json:"selected_count"`
	ProviderSelectedCount  int      `json:"provider_selected_count"`
	OperatorSelectedCount  int      `json:"operator_selected_count"`
	MinSuccessfulRoles     int      `json:"min_successful_roles"`
	CompositionSatisfied   bool     `json:"composition_satisfied"`
	OperatorAuthorityUsed  bool     `json:"operator_authority_used"`
	CleanProviderRoster    bool     `json:"clean_provider_roster"`
	RosterFrozen           bool     `json:"roster_frozen"`
	FrozenRoles            []string `json:"frozen_roles"`
	PendingRoleCount       int      `json:"pending_role_count"`
	NormalizedFindingCount int      `json:"normalized_finding_count"`
	FailedSlotCount        int      `json:"failed_slot_count"`
}
type ReviewRoleSelection struct {
	Role                        string             `json:"role"`
	State                       string             `json:"state"`
	SelectedResult              string             `json:"selected_result"`
	SelectionSource             string             `json:"selection_source,omitempty"`
	AttemptRefs                 []store.ContentRef `json:"attempt_refs"`
	SelectedAttemptRef          *store.ContentRef  `json:"selected_attempt_ref,omitempty"`
	SelectedTargetRef           string             `json:"selected_target_ref,omitempty"`
	SelectedOperatorResponseRef *store.ContentRef  `json:"selected_operator_response_ref,omitempty"`
	DownstreamTargetRef         string             `json:"downstream_target_ref,omitempty"`
	AdmissionStatus             string             `json:"admission_status,omitempty"`
	Preparation                 string             `json:"preparation,omitempty"`
	AuthoritySource             string             `json:"authority_source,omitempty"`
	ContextRef                  string             `json:"context_ref,omitempty"`
	SemanticPolicyRef           string             `json:"semantic_policy_ref,omitempty"`
	AdmissionOutcome            string             `json:"admission_outcome,omitempty"`
}
type ReviewProjection struct {
	RoleSelections []ReviewRoleSelection `json:"role_selections"`
}
type DeliberationSummary struct {
	FramingStatus           string `json:"framing_status"`
	OptionsStatus           string `json:"options_status"`
	DecisionFrame           bool   `json:"decision_frame"`
	ImplementationBrief     bool   `json:"implementation_brief"`
	OptionGroups            int    `json:"option_groups"`
	VisibleCandidates       int    `json:"visible_candidates"`
	FramingOutput           bool   `json:"framing_output"`
	OptionsFrame            bool   `json:"options_frame"`
	SelectedUnitCount       int    `json:"selected_unit_count"`
	OptionChoice            bool   `json:"option_choice"`
	ImplementationReport    bool   `json:"implementation_report"`
	FramingOutcome          string `json:"framing_outcome"`
	OptionsOutcome          string `json:"options_outcome"`
	LastCompletedOutputType string `json:"last_completed_output_type"`
}
type ListenView struct {
	SchemaVersion       string              `json:"schema_version"`
	SourceKind          string              `json:"source_kind"`
	Source              string              `json:"source"`
	Run                 string              `json:"run"`
	Revision            int                 `json:"revision"`
	Status              string              `json:"status"`
	Log                 string              `json:"log"`
	SelectedProfile     string              `json:"selected_profile"`
	SelectedFocus       string              `json:"selected_focus"`
	RecentProgress      []map[string]any    `json:"recent_progress"`
	SlotSummary         []SlotSummary       `json:"slot_summary"`
	ReviewSummary       *ReviewSummary      `json:"review_summary"`
	Review              *ReviewProjection   `json:"review"`
	DeliberationSummary DeliberationSummary `json:"deliberation_summary"`
	PendingInteraction  *PendingInteraction `json:"pending_interaction"`
	NativeRecovery      *NativeRecoveryView `json:"native_recovery,omitempty"`
	TerminalDisposition *ArtifactRef        `json:"terminal_disposition"`
	EvidenceLocations   []EvidenceLocation  `json:"evidence_locations"`
	Completeness        string              `json:"completeness"`
	SourceCount         int                 `json:"source_count"`
}

// Reader is the complete read authority used by listen. Implementations may
// read a live store or an already fully verified portable archive.
type Reader interface {
	ReadBlob(store.ContentRef) ([]byte, error)
	BlobPath(store.ContentRef) (string, error)
}

func Listen(runPath, format string) ([]byte, []store.Warning, error) {
	absolute, err := filepath.Abs(runPath)
	if err != nil {
		return nil, nil, err
	}
	absolute = filepath.Clean(absolute)
	reader, warnings, err := store.OpenReader(absolute)
	if err != nil {
		return nil, nil, err
	}
	admitted, err := ReadReducedRunLogV2(reader, absolute)
	if err != nil {
		return nil, warnings, ClassifyMissingRunLogV2(reader, absolute, err)
	}
	if admitted.FirstUnreadable != nil {
		return nil, warnings, fmt.Errorf("run log first unreadable sequence %d: %s", admitted.FirstUnreadable.Sequence, admitted.FirstUnreadable.Reason)
	}
	data, err := renderListenState(reader, stateFromReducedRunLogV2(admitted.State), "live_run", absolute, filepath.Join(absolute, store.RunLogV2Name), format, admitted.State)
	return data, warnings, err
}

// ListenFromReader presents only a fully admitted log reduction from a foreign
// reader. An archive's content may never substitute a stored state member.
func ListenFromReader(reader Reader, runPath, sourceKind, source, logLocator, format string) ([]byte, error) {
	admitted, ok := reader.(interface{ AdmittedRunState() State })
	if !ok {
		return nil, errors.New("listen reader has no admitted run log")
	}
	if full, ok := reader.(interface{ AdmittedRunLog() ReducedRunLog }); ok {
		return renderListenState(reader, admitted.AdmittedRunState(), sourceKind, source, logLocator, format, full.AdmittedRunLog())
	}
	return renderListenState(reader, admitted.AdmittedRunState(), sourceKind, source, logLocator, format)
}

func renderListenState(reader Reader, state State, sourceKind, source, logLocator, format string, admitted ...ReducedRunLog) ([]byte, error) {
	if origin := state.Run.Origin.ForkConstructionRef; origin != nil {
		data, e := reader.ReadBlob(origin.Content)
		if e != nil || ValidateForkConstructionArtifact(origin.ArtifactType, data) != nil {
			return nil, errors.New("invalid captured fork construction")
		}
		var construction ForkConstructionV2
		if json.Unmarshal(data, &construction) != nil || ValidateForkConstructionAgainstState(construction, state) != nil {
			return nil, errors.New("fork construction differs from captured state")
		}
	}
	if len(state.Steps) == 0 {
		return nil, errors.New("state has no steps")
	}
	resolutionBytes, err := reader.ReadBlob(state.Configuration.Resolution.Content)
	if err != nil {
		return nil, err
	}
	profileID, focusID := "", ""
	if state.Configuration.Resolution.ArtifactType == ConfigurationResolutionArtifactV8 {
		resolution, e := DecodeConfigurationResolutionV8(resolutionBytes)
		if e != nil || resolution.BundleBindingRef != state.Configuration.BundleBinding.Content || resolution.SelectedTargetCatalogRef != state.Configuration.Catalogs.TargetCatalog || resolution.EffectiveProfile.ProfileCatalogRef != state.Configuration.Catalogs.ReviewProfiles || resolution.EffectiveFocus.FocusCatalogRef != state.Configuration.Catalogs.Focuses || resolution.RootConfigurationRef != state.Configuration.Catalogs.RootConfiguration || resolution.PromptCatalogRef != state.Configuration.Catalogs.Prompts || resolution.ReviewBundleRef != state.SourcePackage.ReviewBundleContent {
			return nil, errors.New("invalid captured v8 configuration resolution")
		}
		profileID, focusID = resolution.EffectiveProfile.ProfileID, resolution.EffectiveFocus.FocusID
	} else {
		var resolution ConfigurationResolutionV6
		if json.Unmarshal(resolutionBytes, &resolution) != nil || ValidateConfigurationResolutionV6(resolution) != nil || resolution.BundleBindingRef != state.Configuration.BundleBinding.Content || resolution.SelectedTargetCatalogRef != state.Configuration.Catalogs.TargetCatalog || resolution.EffectiveProfile.ProfileCatalogRef != state.Configuration.Catalogs.ReviewProfiles || resolution.EffectiveFocus.FocusCatalogRef != state.Configuration.Catalogs.Focuses || resolution.RootConfigurationRef != state.Configuration.Catalogs.RootConfiguration || resolution.PromptCatalogRef != state.Configuration.Catalogs.Prompts || resolution.ReviewBundleRef != state.SourcePackage.ReviewBundleContent {
			return nil, errors.New("invalid captured configuration resolution")
		}
		profileID, focusID = resolution.EffectiveProfile.ProfileID, resolution.EffectiveFocus.FocusID
	}
	var interactions map[string]ReducedLogInteraction
	if len(admitted) > 0 {
		interactions = admitted[0].Interactions
	}
	evidence, err := collectEvidence(reader, state, interactions)
	if err != nil {
		return nil, err
	}
	summaries, err := summarize(reader, state)
	if err != nil {
		return nil, err
	}
	reviewSummary, reviewProjection, err := summarizeReview(reader, state)
	if err != nil {
		return nil, err
	}
	var facts map[string]ReducedLogStep
	if len(admitted) > 0 {
		facts = admitted[0].Steps
	}
	deliberation := summarizeDeliberation(reader, state, facts)
	completeness := "partial"
	if state.Run.Status == "terminal" {
		completeness = "complete"
	}
	view := ListenView{SchemaVersion: "chorus-review.listen-result.v2", SourceKind: sourceKind, Source: source, Run: state.Run.RunID, Revision: state.Run.Revision, Status: state.Run.Status, Log: logLocator, SelectedProfile: profileID, SelectedFocus: focusID, RecentProgress: []map[string]any{}, SlotSummary: summaries, ReviewSummary: reviewSummary, Review: reviewProjection, DeliberationSummary: deliberation, PendingInteraction: state.PendingInteraction, TerminalDisposition: state.Terminal, EvidenceLocations: evidence, Completeness: completeness, SourceCount: len(state.SourcePackage.SourceRecords)}
	if len(admitted) != 0 {
		view.NativeRecovery, err = projectNativeRecovery(admitted[0])
		if err != nil {
			return nil, err
		}
	}
	switch format {
	case "json":
		return json.Marshal(view)
	case "human":
		var b strings.Builder
		fmt.Fprintf(&b, "source: %s\nlog: %s\nrun: %s\nrevision: %d\nstatus: %s (%s)\nprofile: %s\nfocus: %s\nsources: %d\n", view.Source, view.Log, view.Run, view.Revision, view.Status, view.Completeness, view.SelectedProfile, view.SelectedFocus, view.SourceCount)
		for _, summary := range summaries {
			fmt.Fprintf(&b, "role: %s target: %s step: %s (%s) parse: %s findings: %d\n", summary.RoleID, summary.TargetRef, summary.StepRef, summary.Status, summary.ParseState, summary.FindingCount)
		}
		if reviewSummary != nil {
			fmt.Fprintf(&b, "review: selected %d/%d provider=%d operator=%d minimum %d composition=%t operator_authority=%t clean_provider_roster=%t roster_frozen=%t pending=%d normalized=%d failed_slots=%d\n", reviewSummary.SelectedCount, reviewSummary.RoleCount, reviewSummary.ProviderSelectedCount, reviewSummary.OperatorSelectedCount, reviewSummary.MinSuccessfulRoles, reviewSummary.CompositionSatisfied, reviewSummary.OperatorAuthorityUsed, reviewSummary.CleanProviderRoster, reviewSummary.RosterFrozen, reviewSummary.PendingRoleCount, reviewSummary.NormalizedFindingCount, reviewSummary.FailedSlotCount)
		}
		if state.Configuration.Resolution.ArtifactType == ConfigurationResolutionArtifactV8 {
			fmt.Fprintf(&b, "composition: framing=%s framing_outcome=%s selected_framing_output=%t options=%s options_outcome=%s selected_options_frame=%t selected_units=%d option_choice=%t implementation_brief=%t implementation_report=%t last_output=%s\n", deliberation.FramingStatus, deliberation.FramingOutcome, deliberation.FramingOutput, deliberation.OptionsStatus, deliberation.OptionsOutcome, deliberation.OptionsFrame, deliberation.SelectedUnitCount, deliberation.OptionChoice, deliberation.ImplementationBrief, deliberation.ImplementationReport, deliberation.LastCompletedOutputType)
		} else {
			fmt.Fprintf(&b, "deliberation: framing=%s options=%s decision_frame=%t groups=%d visible=%d implementation_brief=%t\n", deliberation.FramingStatus, deliberation.OptionsStatus, deliberation.DecisionFrame, deliberation.OptionGroups, deliberation.VisibleCandidates, deliberation.ImplementationBrief)
		}
		if state.PendingInteraction != nil && state.NextStepRef != nil && *state.NextStepRef == "options_input" {
			if data, err := reader.ReadBlob(state.PendingInteraction.Brief); err == nil {
				var brief problemOptionsInputBriefWireV1
				if json.Unmarshal(data, &brief) == nil && brief.ChosenAnswers != nil {
					fmt.Fprintln(&b, brief.ChosenAnswers.SettledProblem)
					fmt.Fprintln(&b, brief.ChosenAnswers.AllBound)
				}
			}
		}
		if deliberation.FramingStatus == "omitted" {
			fmt.Fprintf(&b, "framing: %s\n", deliberate.StageSkippedNote)
		}
		if view.TerminalDisposition != nil {
			fmt.Fprintf(&b, "terminal: %s %s\n", view.TerminalDisposition.ArtifactType, view.TerminalDisposition.Content.BlobRef)
		}
		view.NativeRecovery.WriteHuman(&b)
		fmt.Fprintf(&b, "evidence: %d\n", len(view.EvidenceLocations))
		return []byte(b.String()), nil
	default:
		return nil, errors.New("listen format must be human or json")
	}
}
func summarizeDeliberation(reader Reader, state State, admitted ...map[string]ReducedLogStep) DeliberationSummary {
	out := DeliberationSummary{FramingStatus: "not_run", OptionsStatus: "not_run"}
	fresh := state.Configuration.Resolution.ArtifactType == ConfigurationResolutionArtifactV8
	var steps map[string]ReducedLogStep
	if len(admitted) > 0 {
		steps = admitted[0]
	}
	for _, step := range state.Steps {
		if record, ok := steps[step.StepRef]; ok && record.Outcome != "" {
			if step.StageRef == "framing" {
				out.FramingOutcome = record.Outcome
			}
			if step.StageRef == "options" {
				out.OptionsOutcome = record.Outcome
			}
			if len(record.Outputs) > 0 {
				out.LastCompletedOutputType = record.Outputs[len(record.Outputs)-1].ArtifactType
			}
		}
		if step.StageRef == "framing" {
			out.FramingStatus = step.Status
		}
		if step.StageRef == "options" {
			out.OptionsStatus = step.Status
		}
		for _, x := range step.Outputs {
			if fresh {
				switch x.ArtifactType {
				case framingOutputV2:
					out.FramingOutput = true
				case optionsFrameV2:
					out.OptionsFrame = true
					var frame optionsFrameWireV2
					if data, e := reader.ReadBlob(x.Content); e == nil && json.Unmarshal(data, &frame) == nil {
						out.SelectedUnitCount = len(frame.Units)
					}
				case deliberate.ImplementationBriefV3, deliberate.ImplementationBriefV4:
					out.ImplementationBrief = true
				case optionChoiceOutcomeV3, optionChoiceOutcomeV4:
					out.OptionChoice = true
				case "chorus-review.implementation-report.v2":
					out.ImplementationReport = true
				}
				continue
			}
			switch x.ArtifactType {
			case "chorus-review.decision-frame.v1":
				out.DecisionFrame = true
			case "chorus-review.implementation-brief.v1":
				out.ImplementationBrief = true
			case "chorus-review.options-record.v1":
				var r deliberate.OptionsRecord
				if data, e := reader.ReadBlob(x.Content); e == nil && json.Unmarshal(data, &r) == nil {
					out.OptionGroups++
					out.VisibleCandidates += len(r.VisibleCandidateRefs)
				}
			}
		}
	}
	return out
}
func summarize(reader Reader, state State) ([]SlotSummary, error) {
	out := []SlotSummary{}
	for _, step := range state.Steps {
		byRole := map[string]SlotSummary{}
		completionOrder := []string{}
		for _, item := range step.Attempts {
			if item.ArtifactType != ReviewAttemptArtifactV3 {
				continue
			}
			data, err := reader.ReadBlob(item.Content)
			if err != nil {
				return nil, err
			}
			var attempt reviewAttemptWire
			if err = json.Unmarshal(data, &attempt); err != nil || attempt.AttemptSchema != ReviewAttemptArtifactV3 {
				return nil, errors.New("invalid captured Review attempt generation")
			}
			summary, exists := byRole[attempt.Role]
			if !exists {
				summary = SlotSummary{StepRef: step.StepRef, StageRef: step.StageRef, Status: step.Status, RoleID: attempt.Role, AttemptTypes: []string{}, OutputTypes: artifactTypes(step.Outputs), ParseState: "unavailable"}
				completionOrder = append(completionOrder, attempt.Role)
			}
			summary.TargetRef = attempt.TargetRef
			summary.AttemptTypes = append(summary.AttemptTypes, item.ArtifactType)
			summary.FindingCount, summary.ContextRef, summary.SemanticPolicyRef = attempt.FindingCount, attempt.ContextRef, attempt.SemanticPolicyRef
			if attempt.AdmissionFactRef != nil {
				if fact, e := readReaderJSON[ModelCallAdmissionV1](reader, *attempt.AdmissionFactRef); e == nil {
					summary.AdmissionOutcome, summary.ParseState = fact.Outcome, fact.Outcome
				}
			}
			if summary.AdmissionOutcome == "" {
				switch attempt.ParseStatus {
				case "malformed":
					summary.ParseState = "failed"
				case "parsed":
					if attempt.FindingCount == 0 {
						summary.ParseState = "parsed_empty"
					} else {
						summary.ParseState = "parsed"
					}
				default:
					summary.ParseState = "unavailable"
				}
			}
			byRole[attempt.Role] = summary
		}
		for _, item := range step.Outputs {
			if item.ArtifactType != "chorus-review.operator-stage-response.v1" {
				continue
			}
			wire, e := readReaderJSON[OperatorStageResponseV1](reader, item.Content)
			if e != nil || wire.AdmissionFactRef == nil {
				continue
			}
			assignment, e := readReaderJSON[AssignmentV1](reader, wire.AssignmentRef)
			if e != nil {
				continue
			}
			fact, e := readReaderJSON[ModelCallAdmissionV1](reader, *wire.AdmissionFactRef)
			if e != nil {
				continue
			}
			summary := byRole[assignment.RoleID]
			summary.ContextRef, summary.SemanticPolicyRef, summary.AdmissionOutcome, summary.ParseState = fact.ContextRef, fact.SemanticPolicyRef, fact.Outcome, fact.Outcome
			byRole[assignment.RoleID] = summary
		}
		if len(byRole) > 0 {
			order := completionOrder
			for _, item := range step.Outputs {
				if item.ArtifactType == ReviewCandidateArtifactV1 {
					data, err := reader.ReadBlob(item.Content)
					if err != nil {
						return nil, err
					}
					var candidate reviewCandidateWire
					if err = json.Unmarshal(data, &candidate); err != nil {
						return nil, err
					}
					order = []string{}
					for _, role := range candidate.RoleBranches {
						order = append(order, role.RoleID)
					}
					continue
				}
				if item.ArtifactType != "chorus-review.review-record.v2" {
					continue
				}
				data, err := reader.ReadBlob(item.Content)
				if err != nil {
					return nil, err
				}
				var record reviewRecordWire
				if err = json.Unmarshal(data, &record); err != nil {
					return nil, err
				}
				recordOrder := []string{}
				for _, role := range record.RoleResolutions {
					recordOrder = append(recordOrder, role.Role)
				}
				if len(recordOrder) > 0 {
					order = recordOrder
				}
			}
			for _, role := range order {
				out = append(out, byRole[role])
			}
			continue
		}
		summary := SlotSummary{StepRef: step.StepRef, StageRef: step.StageRef, Status: step.Status, AttemptTypes: artifactTypes(step.Attempts), OutputTypes: artifactTypes(step.Outputs), ParseState: "unavailable"}
		for _, item := range step.Attempts {
			if item.ArtifactType != "chorus-review.inference-attempt.v2" {
				continue
			}
			attempt, e := readReaderJSON[inferenceAttemptWire](reader, item.Content)
			if e != nil {
				return nil, e
			}
			summary.ContextRef, summary.SemanticPolicyRef = attempt.ContextRef, attempt.SemanticPolicyRef
			if attempt.AdmissionFactRef != nil {
				fact, readErr := readReaderJSON[ModelCallAdmissionV1](reader, *attempt.AdmissionFactRef)
				if readErr != nil {
					return nil, readErr
				}
				summary.AdmissionOutcome, summary.ParseState = fact.Outcome, fact.Outcome
			}
		}
		for _, item := range step.Outputs {
			if item.ArtifactType == "chorus-review.operator-stage-response.v1" {
				wire, e := readReaderJSON[OperatorStageResponseV1](reader, item.Content)
				if e == nil && wire.AdmissionFactRef != nil {
					fact, readErr := readReaderJSON[ModelCallAdmissionV1](reader, *wire.AdmissionFactRef)
					if readErr == nil {
						summary.ContextRef, summary.SemanticPolicyRef, summary.AdmissionOutcome, summary.ParseState = fact.ContextRef, fact.SemanticPolicyRef, fact.Outcome, fact.Outcome
					}
				}
				continue
			}
			if item.ArtifactType != "chorus-review.review-parse-fact.v1" {
				continue
			}
			data, err := reader.ReadBlob(item.Content)
			if err != nil {
				return nil, err
			}
			var fact review.ParseFact
			if err = json.Unmarshal(data, &fact); err != nil {
				return nil, err
			}
			summary.FindingCount = fact.FindingCount
			if !fact.Parsed {
				summary.ParseState = "failed"
			} else if fact.ParsedEmpty {
				summary.ParseState = "parsed_empty"
			} else {
				summary.ParseState = "parsed"
			}
		}
		out = append(out, summary)
	}
	return out, nil
}
func summarizeReview(reader Reader, state State) (*ReviewSummary, *ReviewProjection, error) {
	// The reference-only completion record is the authoritative basis for a
	// completed Review: it takes precedence over raw candidate material, and
	// its own damage refuses listen rather than degrading to the raw bytes.
	for _, step := range state.Steps {
		for i := len(step.Outputs) - 1; i >= 0; i-- {
			if step.Outputs[i].ArtifactType == ReviewCompletionArtifactV1 {
				return summarizeReviewCompletionV1(reader, state, step.Outputs[i].Content)
			}
		}
	}
	for _, step := range state.Steps {
		for i := len(step.Outputs) - 1; i >= 0; i-- {
			item := step.Outputs[i]
			if item.ArtifactType == "chorus-review.review-record.v2" {
				return summarizeReviewRecordV2(reader, state, item.Content)
			}
			if item.ArtifactType == ReviewCandidateArtifactV1 {
				data, err := reader.ReadBlob(item.Content)
				if err != nil {
					return nil, nil, err
				}
				var candidate reviewCandidateWire
				if err = json.Unmarshal(data, &candidate); err != nil {
					return nil, nil, err
				}
				summary := &ReviewSummary{RoleCount: len(candidate.RoleBranches), SelectedCount: candidate.Composition.SelectedCount, MinSuccessfulRoles: candidate.Composition.MinSuccessfulRoles, CompositionSatisfied: candidate.Composition.Coherent, RosterFrozen: false, FrozenRoles: []string{}, PendingRoleCount: candidate.Composition.UnresolvedCount, ProviderSelectedCount: candidate.ProviderSelectedCount, OperatorSelectedCount: candidate.OperatorSelectedCount}
				projection := &ReviewProjection{RoleSelections: []ReviewRoleSelection{}}
				for _, role := range candidate.RoleBranches {
					roleState, result := "selected", "nonempty"
					if role.Source == "unresolved" {
						roleState, result = "awaiting_operator", "none"
					}
					if role.Source == "omitted" {
						roleState, result = "omitted", "none"
					}
					selection := ReviewRoleSelection{Role: role.RoleID, State: roleState, SelectedResult: result, AttemptRefs: append([]store.ContentRef(nil), role.Attempts...)}
					if roleState == "selected" {
						selection.SelectedResult, err = selectedReviewResult(reader, role.SelectedValueRef)
						if err != nil {
							return nil, nil, err
						}
						selection.SelectionSource = role.Source
						if role.Source == "provider_attempt" {
							selection.SelectedTargetRef = role.SelectedTargetRef
						}
						if role.Source == "operator_response" {
							selection.DownstreamTargetRef = role.SelectedTargetRef
						}
						if role.Source == "provider_attempt" && len(role.Attempts) > 0 {
							ref := role.Attempts[len(role.Attempts)-1]
							selection.SelectedAttemptRef = &ref
							if attempt, readErr := readReaderJSON[reviewAttemptWire](reader, ref); readErr == nil {
								selection.ContextRef, selection.SemanticPolicyRef = attempt.ContextRef, attempt.SemanticPolicyRef
								if attempt.AdmissionFactRef != nil {
									if fact, factErr := readReaderJSON[ModelCallAdmissionV1](reader, *attempt.AdmissionFactRef); factErr == nil {
										selection.AdmissionOutcome = fact.Outcome
									}
								}
							}
						}
						if role.Source == "operator_response" && role.SelectedValueRef != nil {
							for _, assignment := range state.AssignmentExecution.Assignments {
								if assignment.SelectedValueRef != nil && *assignment.SelectedValueRef == *role.SelectedValueRef && assignment.OperatorResponseRef != nil {
									matches, err := reviewAssignmentHasRole(reader, assignment, role.RoleID)
									if err != nil {
										return nil, nil, err
									}
									if !matches {
										continue
									}
									ref := *assignment.OperatorResponseRef
									selection.SelectedOperatorResponseRef, selection.AdmissionStatus, selection.AuthoritySource = &ref, "contract_valid", "operator_cue"
									if wire, readErr := readReaderJSON[OperatorStageResponseV1](reader, ref); readErr == nil {
										selection.Preparation = wire.Preparation
										if wire.AdmissionFactRef != nil {
											if fact, factErr := readReaderJSON[ModelCallAdmissionV1](reader, *wire.AdmissionFactRef); factErr == nil {
												selection.ContextRef, selection.SemanticPolicyRef, selection.AdmissionOutcome = fact.ContextRef, fact.SemanticPolicyRef, fact.Outcome
											}
										}
									}
								}
							}
						}
					}
					projection.RoleSelections = append(projection.RoleSelections, selection)
				}
				if candidate.NormalizedPreviewRef == nil {
					return nil, nil, errors.New("Review Candidate lacks normalized preview")
				}
				normalized, err := reader.ReadBlob(*candidate.NormalizedPreviewRef)
				if err != nil {
					return nil, nil, err
				}
				var value struct {
					Findings    []json.RawMessage `json:"findings"`
					FailedSlots []string          `json:"failed_slots"`
				}
				if err = json.Unmarshal(normalized, &value); err != nil {
					return nil, nil, err
				}
				summary.NormalizedFindingCount, summary.FailedSlotCount = len(value.Findings), len(value.FailedSlots)
				return summary, projection, nil
			}

		}
	}
	return nil, nil, nil
}

func summarizeReviewRecordV2(reader Reader, state State, ref store.ContentRef) (*ReviewSummary, *ReviewProjection, error) {
	record, err := readReaderJSON[ReviewRecordV2](reader, ref)
	if err != nil {
		return nil, nil, err
	}
	candidate, err := readReaderJSON[reviewCandidateWire](reader, record.FinalCandidateRef)
	if err != nil {
		return nil, nil, err
	}
	summary := &ReviewSummary{RoleCount: len(candidate.RoleBranches), SelectedCount: record.ProviderSelectedCount + record.OperatorSelectedCount, ProviderSelectedCount: record.ProviderSelectedCount, OperatorSelectedCount: record.OperatorSelectedCount, MinSuccessfulRoles: candidate.Composition.MinSuccessfulRoles, CompositionSatisfied: candidate.Composition.Coherent, OperatorAuthorityUsed: record.OperatorSelectedCount > 0, CleanProviderRoster: record.CleanProviderRoster, RosterFrozen: record.RosterFrozen, FrozenRoles: []string{}, PendingRoleCount: candidate.Composition.UnresolvedCount}
	projection := &ReviewProjection{RoleSelections: []ReviewRoleSelection{}}
	for _, pin := range record.FrozenRoster {
		summary.FrozenRoles = append(summary.FrozenRoles, pin.RoleID)
	}
	roleSelections, err := projectReviewCandidateRoles(reader, state, candidate)
	if err != nil {
		return nil, nil, err
	}
	projection.RoleSelections = roleSelections
	if candidate.NormalizedPreviewRef != nil {
		findings, failed, err := reviewNormalizedPreviewCounts(reader, *candidate.NormalizedPreviewRef)
		if err != nil {
			return nil, nil, err
		}
		summary.NormalizedFindingCount, summary.FailedSlotCount = findings, failed
	}
	return summary, projection, nil
}

// summarizeReviewCompletionV1 derives the completed Review's listen summary
// and projection from the admitted candidate the reference-only completion
// record names. The record carries no roster or approval fact, so every
// projected value comes from that candidate; a damaged record, a foreign
// record shape, or a severed candidate reference refuses listen.
func summarizeReviewCompletionV1(reader Reader, state State, ref store.ContentRef) (*ReviewSummary, *ReviewProjection, error) {
	record, err := readReaderJSON[ReviewCompletionRecordV1](reader, ref)
	if err != nil {
		return nil, nil, err
	}
	if record.CompletionSchema != ReviewCompletionArtifactV1 || record.ProcessingOutcome != reviewCompletionProcessingOutcome {
		return nil, nil, errors.New("completed Review record differs from its completion schema")
	}
	candidate, err := readReaderJSON[reviewCandidateWire](reader, record.FinalCandidateRef)
	if err != nil {
		return nil, nil, err
	}
	provider, operator := 0, 0
	for _, branch := range candidate.RoleBranches {
		switch branch.Source {
		case "provider_attempt":
			provider++
		case "operator_response":
			operator++
		}
	}
	summary := &ReviewSummary{RoleCount: len(candidate.RoleBranches), SelectedCount: provider + operator, ProviderSelectedCount: provider, OperatorSelectedCount: operator, MinSuccessfulRoles: candidate.Composition.MinSuccessfulRoles, CompositionSatisfied: candidate.Composition.Coherent, OperatorAuthorityUsed: operator > 0, RosterFrozen: false, FrozenRoles: []string{}, PendingRoleCount: candidate.Composition.UnresolvedCount}
	roleSelections, err := projectReviewCandidateRoles(reader, state, candidate)
	if err != nil {
		return nil, nil, err
	}
	projection := &ReviewProjection{RoleSelections: roleSelections}
	if candidate.NormalizedPreviewRef == nil {
		return nil, nil, errors.New("completed Review candidate lacks its normalized findings")
	}
	findings, failed, err := reviewNormalizedPreviewCounts(reader, *candidate.NormalizedPreviewRef)
	if err != nil {
		return nil, nil, err
	}
	summary.NormalizedFindingCount, summary.FailedSlotCount = findings, failed
	return summary, projection, nil
}

// projectReviewCandidateRoles derives the per-role outcomes with their
// authorship provenance from the candidate's role branches. Omitted and
// awaiting roles keep their own states; selected roles carry their actual
// source, attempt, and admission material.
func projectReviewCandidateRoles(reader Reader, state State, candidate reviewCandidateWire) ([]ReviewRoleSelection, error) {
	selections := []ReviewRoleSelection{}
	for _, branch := range candidate.RoleBranches {
		selection := ReviewRoleSelection{Role: branch.RoleID, State: map[string]string{"unresolved": "awaiting_operator", "omitted": "omitted"}[branch.Source], SelectedResult: "none", AttemptRefs: append([]store.ContentRef{}, branch.Attempts...)}
		if selection.State == "" {
			selection.State, selection.SelectionSource = "selected", branch.Source
			result, err := selectedReviewResult(reader, branch.SelectedValueRef)
			if err != nil {
				return nil, err
			}
			selection.SelectedResult = result
			if branch.Source == "provider_attempt" {
				selection.SelectedTargetRef = branch.SelectedTargetRef
			}
			if branch.Source == "operator_response" {
				selection.DownstreamTargetRef = branch.SelectedTargetRef
			}
		}
		if branch.SelectedValueRef != nil {
			for _, attemptRef := range branch.Attempts {
				attempt, e := readReaderJSON[reviewAttemptWire](reader, attemptRef)
				if e == nil && attempt.StructuredValueRef != nil && *attempt.StructuredValueRef == *branch.SelectedValueRef {
					copy := attemptRef
					selection.SelectedAttemptRef = &copy
					selection.ContextRef, selection.SemanticPolicyRef = attempt.ContextRef, attempt.SemanticPolicyRef
					if attempt.AdmissionFactRef != nil {
						if fact, readErr := readReaderJSON[ModelCallAdmissionV1](reader, *attempt.AdmissionFactRef); readErr == nil {
							selection.AdmissionOutcome = fact.Outcome
						}
					}
				}
			}
			if branch.Source == "operator_response" {
				for _, assignment := range state.AssignmentExecution.Assignments {
					if assignment.SelectedValueRef != nil && *assignment.SelectedValueRef == *branch.SelectedValueRef && assignment.OperatorResponseRef != nil {
						matches, err := reviewAssignmentHasRole(reader, assignment, branch.RoleID)
						if err != nil {
							return nil, err
						}
						if !matches {
							continue
						}
						copy := *assignment.OperatorResponseRef
						selection.SelectedOperatorResponseRef, selection.AdmissionStatus, selection.AuthoritySource = &copy, "contract_valid", "operator_cue"
						authority, e := readReaderJSON[OperatorStageResponseV1](reader, copy)
						if e != nil {
							return nil, e
						}
						selection.Preparation = authority.Preparation
						if authority.AdmissionFactRef != nil {
							if fact, readErr := readReaderJSON[ModelCallAdmissionV1](reader, *authority.AdmissionFactRef); readErr == nil {
								selection.ContextRef, selection.SemanticPolicyRef, selection.AdmissionOutcome = fact.ContextRef, fact.SemanticPolicyRef, fact.Outcome
							}
						}
					}
				}
			}
		}
		selections = append(selections, selection)
	}
	return selections, nil
}

// reviewNormalizedPreviewCounts reads the candidate's normalized finding
// preview for its retained finding and failed-slot counts.
func reviewNormalizedPreviewCounts(reader Reader, ref store.ContentRef) (int, int, error) {
	data, err := reader.ReadBlob(ref)
	if err != nil {
		return 0, 0, err
	}
	var value struct {
		Findings    []json.RawMessage `json:"findings"`
		FailedSlots []string          `json:"failed_slots"`
	}
	if json.Unmarshal(data, &value) != nil {
		return 0, 0, errors.New("invalid normalized Review preview")
	}
	return len(value.Findings), len(value.FailedSlots), nil
}

func readReaderJSON[T any](reader Reader, ref store.ContentRef) (T, error) {
	var value T
	data, err := reader.ReadBlob(ref)
	if err == nil {
		err = json.Unmarshal(data, &value)
	}
	return value, err
}
func artifactTypes(items []ArtifactRef) []string {
	out := []string{}
	for _, item := range items {
		out = append(out, item.ArtifactType)
	}
	return out
}

// presentedBriefKind reads a presented interaction brief's own schema label so
// the listener can enumerate every presentation as a separate readable record.
func presentedBriefKind(reader Reader, ref store.ContentRef) (string, error) {
	data, err := reader.ReadBlob(ref)
	if err != nil {
		return "", err
	}
	var labels struct {
		Schema            string `json:"schema"`
		InteractionSchema string `json:"interaction_schema"`
	}
	if json.Unmarshal(data, &labels) != nil {
		return "", errors.New("presented interaction brief lacks readable JSON")
	}
	if labels.Schema != "" {
		return labels.Schema, nil
	}
	if labels.InteractionSchema != "" {
		return labels.InteractionSchema, nil
	}
	return "", errors.New("presented interaction brief lacks its schema label")
}

func collectEvidence(reader Reader, state State, interactions map[string]ReducedLogInteraction) ([]EvidenceLocation, error) {
	locations := []EvidenceLocation{}
	seen := map[string]bool{}
	add := func(kind string, ref store.ContentRef) error {
		key := kind + "\x00" + ref.BlobRef
		if seen[key] {
			return nil
		}
		if _, err := reader.ReadBlob(ref); err != nil {
			return err
		}
		path, err := reader.BlobPath(ref)
		if err != nil {
			return err
		}
		seen[key] = true
		locations = append(locations, EvidenceLocation{kind, ref, path})
		return nil
	}
	fixed := []ArtifactRef{{"chorus-review.root-configuration.v1", state.Configuration.Catalogs.RootConfiguration}, {"chorus-review.review-profiles-catalog.v1", state.Configuration.Catalogs.ReviewProfiles}, {targetCatalogArtifactType(reader, state.Configuration.Catalogs.TargetCatalog), state.Configuration.Catalogs.TargetCatalog}, {"chorus-review.focus-catalog.v1", state.Configuration.Catalogs.Focuses}, {"chorus-review.prompt-catalog.v1", state.Configuration.Catalogs.Prompts}, {catalog.ReviewBundleArtifactType, state.SourcePackage.ReviewBundleContent}, {BundleBindingArtifactV1, state.Configuration.BundleBinding.Content}, state.Configuration.Resolution}
	if state.Run.Origin.ForkConstructionRef != nil {
		fixed = append(fixed, *state.Run.Origin.ForkConstructionRef)
	}
	for _, item := range fixed {
		if err := add(item.ArtifactType, item.Content); err != nil {
			return nil, err
		}
	}
	// The completion basis presents its operator boundaries through prepared
	// presentations, so each presented brief is a first-class durable record
	// enumerated alongside the step artifacts.
	interactionIDs := make([]string, 0, len(interactions))
	for id := range interactions {
		interactionIDs = append(interactionIDs, id)
	}
	slices.Sort(interactionIDs)
	for _, id := range interactionIDs {
		interaction := interactions[id]
		if interaction.Presented == nil {
			continue
		}
		kind, err := presentedBriefKind(reader, *interaction.Presented)
		if err != nil {
			return nil, err
		}
		if err := add(kind, *interaction.Presented); err != nil {
			return nil, err
		}
	}
	// The pending assignment-recovery presentation roots only its brief in
	// the step record; its operator answer contract stays a brief-linked
	// captured record. Index the exact pending contract so a reader resolves
	// it through the same evidence index instead of guessing a locator.
	if state.PendingInteraction != nil {
		if kind, ref := pendingRecoveryResponseContract(reader, *state.PendingInteraction); kind != "" {
			if err := add(kind, ref); err != nil {
				return nil, err
			}
		}
	}
	for _, step := range state.Steps {
		for _, items := range [][]ArtifactRef{step.Inputs, step.Attempts, step.Outputs, step.Diagnostics} {
			for _, item := range items {
				if err := add(item.ArtifactType, item.Content); err != nil {
					return nil, err
				}
				if item.ArtifactType == "chorus-review.plan-support.v1" {
					data, err := reader.ReadBlob(item.Content)
					if err != nil {
						return nil, err
					}
					var support planSupportWire
					if err = json.Unmarshal(data, &support); err != nil {
						return nil, err
					}
					if support.GoalContract.ContractRef != nil {
						if err = add("chorus-review.goal-contract.v1", *support.GoalContract.ContractRef); err != nil {
							return nil, err
						}
					}
					if support.ProjectGuidance.DocumentRef != nil {
						if err = add("chorus-review.project-guidance.v1", *support.ProjectGuidance.DocumentRef); err != nil {
							return nil, err
						}
					}
				}
			}
		}
	}
	return locations, nil
}

func targetCatalogArtifactType(reader Reader, ref store.ContentRef) string {
	data, err := reader.ReadBlob(ref)
	if err != nil {
		return "chorus-review.target-catalog.v3"
	}
	var header struct {
		CatalogVersion int `yaml:"catalog_version"`
	}
	if yaml.Unmarshal(data, &header) == nil && header.CatalogVersion == 4 {
		return "chorus-review.target-catalog.v4"
	}
	return "chorus-review.target-catalog.v3"
}

// pendingRecoveryResponseContract locates the exact captured response
// contract the pending assignment-recovery brief binds for its operator
// answer. Only the two admitted recovery generations are indexed; older,
// foreign or variant pending shapes, and presentations whose captured
// contract is absent or unreadable, keep the existing index unchanged
// rather than admitting or counting an artifact that is not exactly there.
func pendingRecoveryResponseContract(reader Reader, pending PendingInteraction) (string, store.ContentRef) {
	data, err := reader.ReadBlob(pending.Brief)
	if err != nil {
		return "", store.ContentRef{}
	}
	var brief genericBrief
	if json.Unmarshal(data, &brief) != nil || brief.InteractionSchema != InteractionBriefArtifactV2 || brief.Label.Type != "assignment_recovery" || brief.Target.InteractionRef != pending.InteractionRef || brief.ResponseSchema.BlobRef == "" {
		return "", store.ContentRef{}
	}
	shape, err := reader.ReadBlob(brief.ResponseSchema)
	if err != nil {
		return "", store.ContentRef{}
	}
	var contract struct {
		Properties struct {
			ResponseSchema struct {
				Const string `json:"const"`
			} `json:"response_schema"`
		} `json:"properties"`
	}
	if json.Unmarshal(shape, &contract) != nil {
		return "", store.ContentRef{}
	}
	switch contract.Properties.ResponseSchema.Const {
	case "chorus-review.assignment-recovery-response.v1":
		return "chorus-review.schema.assignment-recovery-response-v1.schema.json", brief.ResponseSchema
	case scopedAssignmentRecoveryResponse:
		return "chorus-review.schema.assignment-recovery-response-v2.schema.json", brief.ResponseSchema
	}
	return "", store.ContentRef{}
}
