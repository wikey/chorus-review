package run

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/store"
)

// Explicit Review choices use the captured registry and the role's complete
// requirements. Ordered profile targets remain automatic progression policy.
func compatibleReviewTargets(targets []ResolvedTargetV4, downstream []string) []string {
	out := []string{}
	for _, target := range targets {
		if !slices.Contains(target.SupportedProjectionRefs, catalog.SuccessorReviewProjectionRef) {
			continue
		}
		compatible := true
		for _, projection := range downstream {
			compatible = compatible && slices.Contains(target.SupportedProjectionRefs, projection)
		}
		if compatible {
			out = append(out, target.TargetRef)
		}
	}
	return out
}

func capturedReviewTargets(reader *store.Store, state State, owner AssignmentV1) ([]string, error) {
	if owner.StageRef != "review" || owner.StepRef != "review" || owner.ProjectionRef != catalog.SuccessorReviewProjectionRef || owner.ConfigurationResolutionRef != state.Configuration.Resolution.Content {
		return nil, errors.New("Review target eligibility lacks its captured assignment owner")
	}
	resolution, err := readJSON[ConfigurationResolutionV8](reader, owner.ConfigurationResolutionRef)
	if err != nil {
		return nil, err
	}
	found := false
	for _, role := range resolution.ResolvedRoles {
		if role.RoleID != owner.RoleID {
			continue
		}
		if found || role.MemberID != owner.MemberID || role.ReviewInstructionRef != owner.RoleInstructionRef || !slices.Equal(role.RequiredDownstreamProjectionRefs, owner.RequiredDownstreamProjectionRefs) || resolution.ReviewConstructionBinding.CanonicalReviewSchemaRef != owner.CanonicalResponseContractRef || resolution.ReviewConstructionBinding.GenerationProjectionRef != owner.GenerationProjectionRef {
			return nil, errors.New("Review target requirements differ from the captured role")
		}
		found = true
	}
	if !found {
		return nil, errors.New("Review target eligibility lacks its captured role")
	}
	return compatibleReviewTargets(resolution.CapturedTargetRegistry, owner.RequiredDownstreamProjectionRefs), nil
}

// A new explicit answer can authorize one replacement beyond an old call's
// automatic menu. It does not modify that call, its reduced menu or the brief.
func validateReviewRecoveryChoice(reader *store.Store, state State, owner AssignmentV1, assignment, presentation store.ContentRef, interaction, action, current, chosen string) error {
	if err := validateCapturedReviewChoice(reader, state, owner, action, current, chosen); err != nil {
		return err
	}
	return validateReviewRecoveryAdvertisement(reader, owner, assignment, presentation, interaction, action, current, chosen)
}

func validateCapturedReviewChoice(reader *store.Store, state State, owner AssignmentV1, action, current, chosen string) error {
	if chosen == "" || action == "dispatch_target" && chosen == current || action == "retry_same_target" && chosen != current || action != "dispatch_target" && action != "retry_same_target" {
		return errors.New("Review recovery target contradicts its selected action")
	}
	eligible, err := capturedReviewTargets(reader, state, owner)
	if err != nil {
		return err
	}
	if !slices.Contains(eligible, chosen) {
		return errors.New("Review recovery target lacks captured Review or downstream support")
	}
	resolution, err := readJSON[ConfigurationResolutionV8](reader, owner.ConfigurationResolutionRef)
	if err != nil {
		return err
	}
	for _, record := range resolution.CapturedTargetRegistry {
		if record.TargetRef != chosen {
			continue
		}
		target, err := readJSON[catalog.ResolvedTarget](reader, record.ResolvedTargetRef)
		if err != nil || target.TargetRef != chosen || target.ClientRef != record.ClientRef || !slices.Equal(target.SupportedProjectionRefs, record.SupportedProjectionRefs) {
			return errors.New("Review recovery target differs from its captured realization")
		}
	}
	return nil
}

func validateReviewRecoveryAdvertisement(reader *store.Store, owner AssignmentV1, assignment, presentation store.ContentRef, interaction, action, current, chosen string) error {
	brief, err := readJSON[genericBrief](reader, presentation)
	if err != nil {
		return err
	}
	if brief.InteractionSchema != InteractionBriefArtifactV2 || brief.StageRef != "review" || brief.Label.Type != "assignment_recovery" || brief.Target.InteractionRef != interaction {
		return errors.New("Review retarget lacks its actual recovery presentation")
	}
	wire, err := json.Marshal(brief.Facts)
	if err != nil {
		return err
	}
	var facts assignmentRecoveryFactsV1
	decoder := json.NewDecoder(bytes.NewReader(wire))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&facts); err != nil {
		return err
	}
	if facts.FactsSchema != "chorus-review.assignment-recovery-facts.v1" || facts.InteractionRef != interaction {
		return errors.New("Review recovery target was not advertised")
	}
	found := false
	for _, member := range facts.Unresolved {
		if member.AssignmentRef != assignment {
			continue
		}
		if found || member.AssignmentID != owner.AssignmentRef || member.CurrentTargetRef != current || !slices.Contains(member.AvailableActions, action) || !slices.Contains(member.CompatibleTargetRefs, chosen) {
			return errors.New("Review recovery target differs from its advertised assignment")
		}
		found = true
	}
	if !found {
		return errors.New("Review recovery presentation lacks its actual failed assignment")
	}
	return nil
}

// Restart uses the accepted raw choice, not a copied decision naming some other
// eligible target. The admitted interaction and prepared-publication joins are
// still required by the caller before any replacement can execute.
func validateAcceptedReviewRecoveryChoice(reader *store.Store, state State, accepted ReducedLogInteraction, interaction string, failure ComputedRecoveryFailure, replacement AssignmentV1, selectedAction, chosen string) error {
	if accepted.Answer == nil || accepted.Presented == nil || accepted.Recovery == nil {
		return errors.New("Review recovery lacks its admitted answer and presentation")
	}
	wire, err := reader.ReadBlob(*accepted.Answer)
	if err != nil {
		return err
	}
	cue, err := decodeStrict[capturedAssignmentRecoveryCue](wire)
	if err != nil || cue.CueSchema != "chorus-review.cue-response.v2" || cue.InteractionRef != interaction || cue.Response.ResponseSchema != "chorus-review.assignment-recovery-response.v1" || cue.Response.Action != "resolve_assignments" || len(cue.Response.AssignmentActions) != len(accepted.Recovery.Failures) {
		return errors.New("Review recovery decision lacks its exact accepted raw Cue")
	}
	seen := map[store.ContentRef]bool{}
	matched := false
	for _, action := range cue.Response.AssignmentActions {
		if seen[action.AssignmentRef] {
			return errors.New("Review recovery raw Cue repeats an assignment")
		}
		seen[action.AssignmentRef] = true
		if action.AssignmentRef != failure.Assignment {
			continue
		}
		if action.Action != selectedAction || selectedAction == "dispatch_target" && action.TargetRef != chosen || selectedAction == "retry_same_target" && action.TargetRef != "" || action.ResponsePath != "" || action.ResponseSHA256 != "" || action.Preparation != "" {
			return errors.New("Review recovery decision differs from the accepted raw target choice")
		}
		matched = true
	}
	for _, member := range accepted.Recovery.Failures {
		if !seen[member.Assignment] {
			return errors.New("Review recovery raw Cue differs from the complete failure set")
		}
	}
	if !matched {
		return errors.New("Review recovery raw Cue lacks this target choice")
	}
	owner, err := readJSON[AssignmentV1](reader, failure.Assignment)
	if err != nil {
		return err
	}
	if replacement.StageRef != owner.StageRef || replacement.StepRef != owner.StepRef || replacement.MemberID != owner.MemberID || replacement.RoleID != owner.RoleID || replacement.RoleInstructionRef != owner.RoleInstructionRef || replacement.ConfigurationResolutionRef != owner.ConfigurationResolutionRef || replacement.CanonicalResponseContractRef != owner.CanonicalResponseContractRef || replacement.GenerationProjectionRef != owner.GenerationProjectionRef || replacement.ProjectionRef != owner.ProjectionRef || !slices.Equal(replacement.RequiredDownstreamProjectionRefs, owner.RequiredDownstreamProjectionRefs) {
		return errors.New("Review replacement differs from its predecessor's role or requirements")
	}
	// Advertisement was checked by the privately prepared answer before it
	// was admitted with this capture. Restart joins that answer and its current
	// publications, rather than reopening a consumed presentation or schema.
	return validateCapturedReviewChoice(reader, state, owner, selectedAction, failure.Target, chosen)
}
