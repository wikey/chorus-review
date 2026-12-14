package run

import (
	"fmt"
	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/review"
	"github.com/wikey/chorus-review/internal/store"
	"strings"
)

const (
	ReviewCandidateArtifactV1    = "chorus-review.review-candidate.v1"
	ReviewControlFactsArtifactV1 = "chorus-review.review-control-facts.v2"
	ReviewControlResponseV1      = "chorus-review.review-control-response.v1"
	// ReviewControlFactsArtifactV3 and ReviewControlResponseV2 are the
	// completion capture identity's review-control interaction contract
	// generation: the same retained family surface with the final approval
	// requirement retired from its facts and response contract.
	ReviewControlFactsArtifactV3 = "chorus-review.review-control-facts.v3"
	ReviewControlResponseV2      = "chorus-review.review-control-response.v2"
	InteractionBriefArtifactV2   = "chorus-review.interaction-brief.v2"
)

// selectedReviewResult describes an already-admitted selection for observers.
// It decodes the stored value without rerunning canonical or semantic admission.
func selectedReviewResult(reader Reader, ref *store.ContentRef) (string, error) {
	if ref == nil {
		return "", fmt.Errorf("selected Review result lacks its value reference")
	}
	value, err := readReaderJSON[review.Response](reader, *ref)
	if err != nil {
		return "", err
	}
	if len(value.Findings) == 0 {
		return "empty", nil
	}
	return "nonempty", nil
}

// Equal response bytes can be selected by several roles. Origin follows the
// recorded assignment, not the content address shared by those responses.
func reviewAssignmentHasRole(reader Reader, row AssignmentState, role string) (bool, error) {
	assignment, err := readReaderJSON[AssignmentV1](reader, row.AssignmentArtifactRef)
	return assignment.RoleID == role, err
}

func buildReviewCandidateV8(p catalog.PreparedConfigurationV3, roles []roleResult, normalized, resolution store.ContentRef, number int) reviewCandidateWire {
	return buildReviewCandidateFromRoles(p.Roles, p.Profile.ReviewChorus.RequiredRoles, p.Profile.ReviewChorus.MinSuccessfulRoles, func(role string) []string { return catalog.RequiredMemberProjectionRefsV3(p.Profile, role)[1:] }, roles, normalized, resolution, number)
}

func buildReviewCandidateFromRoles(prepared []catalog.PreparedRole, required []string, minimum int, downstream func(string) []string, roles []roleResult, normalized, resolution store.ContentRef, number int) reviewCandidateWire {
	composition := reviewCandidateComposition{RequiredRoles: append([]string{}, required...), MinSuccessfulRoles: minimum}
	candidate := reviewCandidateWire{ReviewCandidateSchema: ReviewCandidateArtifactV1, CandidateRef: fmt.Sprintf("review-candidate-%06d", number), CandidateRevision: number, Cause: "initial_wave", ConfigurationResolutionRef: resolution, RoleBranches: []reviewCandidateRoleBranch{}, Composition: composition, NormalizedPreviewRef: &normalized}
	selected := map[string]bool{}
	for i, configured := range prepared {
		branch := reviewCandidateRoleBranch{RoleID: configured.Role.RoleID, Source: "unresolved", Attempts: []store.ContentRef{}, RequiredDownstreamProjectionRefs: downstream(configured.Role.RoleID)}
		for _, attempt := range roles[i].Attempts {
			branch.Attempts = append(branch.Attempts, attempt.Ref)
		}
		if roles[i].Operator != nil {
			selectedValue := roles[i].Operator.StructuredValueRef
			branch.Source, branch.SelectedValueRef, branch.SelectedTargetRef = "operator_response", &selectedValue, roles[i].Operator.DownstreamTargetRef
			selected[branch.RoleID] = true
			candidate.Composition.SelectedCount++
			candidate.OperatorSelectedCount++
		} else if roles[i].Selected != nil {
			branch.Source, branch.SelectedValueRef, branch.SelectedTargetRef = "provider_attempt", roles[i].Selected.Attempt.StructuredValueRef, roles[i].Selected.Attempt.TargetRef
			selected[branch.RoleID] = true
			candidate.Composition.SelectedCount++
			candidate.ProviderSelectedCount++
		} else {
			candidate.Composition.UnresolvedCount++
		}
		candidate.RoleBranches = append(candidate.RoleBranches, branch)
	}
	candidate.Composition.Coherent = candidate.Composition.SelectedCount >= candidate.Composition.MinSuccessfulRoles
	for _, role := range candidate.Composition.RequiredRoles {
		candidate.Composition.Coherent = candidate.Composition.Coherent && selected[role]
	}
	candidate.Composition.ApprovalReady = candidate.Composition.Coherent && candidate.Composition.UnresolvedCount == 0
	candidate.CleanProviderSelection = candidate.OperatorSelectedCount == 0
	return candidate
}

func buildAdjustedReviewCandidateV8(p catalog.PreparedConfigurationV3, roles []roleResult, normalized, resolution store.ContentRef, revision int, predecessor store.ContentRef, omitted map[string]bool, cause string) reviewCandidateWire {
	return buildAdjustedReviewCandidateFromSeed(buildReviewCandidateV8(p, roles, normalized, resolution, revision), roles, predecessor, omitted, cause)
}

func buildAdjustedReviewCandidateFromSeed(candidate reviewCandidateWire, roles []roleResult, predecessor store.ContentRef, omitted map[string]bool, cause string) reviewCandidateWire {
	candidate.PredecessorCandidateRef, candidate.Cause = &predecessor, cause
	candidate.Composition.SelectedCount, candidate.Composition.UnresolvedCount, candidate.Composition.OmittedCount, candidate.ProviderSelectedCount, candidate.OperatorSelectedCount = 0, 0, 0, 0, 0
	selected := map[string]bool{}
	for i := range candidate.RoleBranches {
		branch := &candidate.RoleBranches[i]
		role := roles[i]
		if omitted[branch.RoleID] {
			branch.Source, branch.SelectedValueRef, branch.SelectedTargetRef = "omitted", nil, ""
			candidate.Composition.OmittedCount++
			continue
		}
		if role.Operator != nil {
			branch.Source, branch.SelectedValueRef, branch.SelectedTargetRef = "operator_response", &role.Operator.StructuredValueRef, role.Operator.DownstreamTargetRef
		}
		switch branch.Source {
		case "provider_attempt":
			candidate.ProviderSelectedCount++
			candidate.Composition.SelectedCount++
			selected[branch.RoleID] = true
		case "operator_response":
			candidate.OperatorSelectedCount++
			candidate.Composition.SelectedCount++
			selected[branch.RoleID] = true
		default:
			candidate.Composition.UnresolvedCount++
		}
	}
	candidate.Composition.Coherent = candidate.Composition.SelectedCount >= candidate.Composition.MinSuccessfulRoles
	for _, role := range candidate.Composition.RequiredRoles {
		candidate.Composition.Coherent = candidate.Composition.Coherent && selected[role]
	}
	candidate.Composition.ApprovalReady = candidate.Composition.Coherent && candidate.Composition.UnresolvedCount == 0
	candidate.CleanProviderSelection = candidate.OperatorSelectedCount == 0
	return candidate
}

// reviewCandidateCompletesReview reports the D2 completion predicate from the
// candidate's own admitted composition. Every configured role is accounted
// for — selected or composition-safe explicit omission — and the coherent
// composition meets its minimum-successful count, so a configured role that
// is neither selected nor explicitly omitted keeps Review incomplete. It
// reuses the recorded composition value without a new certification layer.
func reviewCandidateCompletesReview(candidate reviewCandidateWire) bool {
	return candidate.Composition.ApprovalReady
}

func buildReviewControlFactsV8(reader *store.Store, p catalog.PreparedConfigurationV3, resolution ConfigurationResolutionV8, state State, candidate reviewCandidateWire, candidateRef store.ContentRef, interaction string, actions []string, generation reviewControlContractGeneration) reviewControlFactsWire {
	facts := reviewControlFactsWire{FactsSchema: generation.FactsType, InteractionRef: interaction, CurrentCandidateRef: candidateRef, CandidateRevision: candidate.CandidateRevision, ConfigurationResolutionRef: candidate.ConfigurationResolutionRef, Composition: candidate.Composition, TargetSummaries: []targetSummaryV2{}, RoleFacts: []reviewControlRoleFact{}, AvailableActions: actions}
	if generation.AdvertiseApprove {
		available := candidate.Composition.ApprovalReady
		facts.ApprovalAvailable = &available
	}
	resolvedTargets := map[string]ResolvedTargetV4{}
	for _, target := range resolution.CapturedTargetRegistry {
		resolvedTargets[target.TargetRef] = target
	}
	for _, target := range p.CapturedTargets {
		entry := resolvedTargets[target.TargetRef]
		facts.TargetSummaries = append(facts.TargetSummaries, targetSummaryV2{target.TargetRef, target.ClientRef, target.WiringKind, target.Provider, target.Model, target.API, target.ModelOptions.ReasoningEffort, append([]string{}, target.SupportedProjectionRefs...), entry.ResolvedTargetRef, strings.TrimPrefix(entry.ResolvedTargetRef.BlobRef, "sha256:")})
	}
	required := map[string]bool{}
	for _, role := range candidate.Composition.RequiredRoles {
		required[role] = true
	}
	assignments := map[string][]store.ContentRef{}
	for _, item := range state.AssignmentExecution.Assignments {
		assignment, err := readJSON[AssignmentV1](reader, item.AssignmentArtifactRef)
		if err == nil {
			assignments[assignment.RoleID] = append(assignments[assignment.RoleID], item.AssignmentArtifactRef)
		}
	}
	resolvedRoles := map[string]ResolvedRoleV8{}
	for _, role := range resolution.ResolvedRoles {
		resolvedRoles[role.RoleID] = role
	}
	for _, branch := range candidate.RoleBranches {
		choices := []string{}
		if branch.Source != "omitted" {
			choices = append(choices, "dispatch_target")
		}
		if branch.Source != "omitted" && canOmitReviewRoleV8(p.Profile, candidate, branch.RoleID) {
			choices = append(choices, "omit_role")
		}
		role := resolvedRoles[branch.RoleID]
		compatible := compatibleReviewTargets(resolution.CapturedTargetRegistry, branch.RequiredDownstreamProjectionRefs)
		facts.RoleFacts = append(facts.RoleFacts, reviewControlRoleFact{branch.RoleID, required[branch.RoleID], append([]string{}, role.OrderedTargetAliases...), append([]string{}, role.OrderedTargetRefs...), append([]store.ContentRef{}, assignments[branch.RoleID]...), append([]store.ContentRef{}, branch.Attempts...), branch.Source, branch.SelectedValueRef, branch.SelectedTargetRef, compatible, append([]string{}, branch.RequiredDownstreamProjectionRefs...), choices})
	}
	return facts
}

func canOmitReviewRoleV8(profile catalog.ProfileV3, candidate reviewCandidateWire, role string) bool {
	if containsString(candidate.Composition.RequiredRoles, role) {
		return false
	}
	selected, active := candidate.Composition.SelectedCount, 0
	for _, branch := range candidate.RoleBranches {
		if branch.Source != "omitted" {
			active++
		}
		if branch.RoleID == role && branch.Source != "unresolved" && branch.Source != "omitted" {
			selected--
		}
	}
	if selected < candidate.Composition.MinSuccessfulRoles || active-1 < candidate.Composition.MinSuccessfulRoles {
		return false
	}
	if profile.FramingChorus != nil && (containsString(profile.FramingChorus.RequiredRoles, role) || active-1 < profile.FramingChorus.Size) {
		return false
	}
	return profile.OptionsChorus == nil || !containsString(profile.OptionsChorus.Roles, role)
}

func buildReviewControlBrief(facts reviewControlFactsWire, factsSchema, responseSchema, display store.ContentRef, candidateRef store.ContentRef, attempts []ArtifactRef, number int, generation reviewControlContractGeneration) reviewControlBriefWire {
	brief := reviewControlBriefWire{InteractionSchema: InteractionBriefArtifactV2, StageRef: "review", FactsSchema: factsSchema, Facts: facts, Choices: []interactionChoice{}, ResponseSchema: responseSchema, EvidenceRefs: append([]ArtifactRef{{ReviewCandidateArtifactV1, candidateRef}}, attempts...), DisplayPrompt: display}
	brief.Label.Type, brief.Label.Number = "review_control", number
	brief.Target.InteractionRef = fmt.Sprintf("interaction-%06d", number)
	for _, action := range facts.AvailableActions {
		value := map[string]any{"response_schema": generation.ResponseType, "action": action}
		if action == "approve_review" {
			value["candidate_ref"] = candidateRef
		}
		brief.Choices = append(brief.Choices, interactionChoice{ChoiceRef: action, Label: action, ResponseValue: value, EvidenceRefs: []ArtifactRef{{ReviewCandidateArtifactV1, candidateRef}}})
	}
	return brief
}
