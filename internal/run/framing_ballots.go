package run

import (
	"errors"
	"fmt"
	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/store"
)

// Ballots consume the directly selected Framing input and its captured sources.
type selectedRawBallotV8 struct {
	Input      deliberate.FramingInputV2
	Context    deliberate.ReviewContext
	InputRef   store.ContentRef
	OutcomeRef store.ContentRef
	Outcome    interactionOutcomeV2
	Sources    []store.ContentRef
}

func readSelectedBallotInputV8(reader *store.Store, state State) (selectedRawBallotV8, error) {
	var selected selectedRawBallotV8
	choice, consumer := stepByRef(&state, "framing_input"), stepByRef(&state, "framing_ballots")
	if choice == nil || choice.Status != "completed" || consumer == nil || consumer.Status != "running" && consumer.Status != "completed" && consumer.Status != "awaiting_input" || len(consumer.Inputs) < 2 || consumer.Inputs[0].ArtifactType != deliberate.FramingInputSchemaV2 || consumer.Inputs[1].ArtifactType != framingInputFamilyV8.ResultType {
		return selected, errors.New("ballots lack a completed Framing selection and recorded inputs")
	}
	selected.InputRef, selected.OutcomeRef = consumer.Inputs[0].Content, consumer.Inputs[1].Content
	var err error
	selected.Outcome, err = readJSON[interactionOutcomeV2](reader, selected.OutcomeRef)
	if err != nil {
		return selected, err
	}
	selected.Input, err = readJSON[deliberate.FramingInputV2](reader, selected.InputRef)
	if err != nil {
		return selected, err
	}
	selected.Context, err = readJSON[deliberate.ReviewContext](reader, selected.Input.ReviewContextRef)
	if err != nil {
		return selected, err
	}
	selected.Sources = deliberate.FramingAvailableSourceRefs(selected.Input, selected.Context)
	if selected.Outcome.Action == "submit_alternate" {
		answer, err := readJSON[struct {
			Response framingInputResponseWireV2 `json:"response"`
		}](reader, selected.Outcome.AnswerRef)
		if err != nil {
			return selected, err
		}
		if answer.Response.AlternateInput == nil {
			return selected, errors.New("selected ballot input lacks its recorded attachment metadata")
		}
		for _, attachment := range answer.Response.AlternateInput.Attachments {
			ref := store.ContentRef{BlobRef: attachment.SHA256, ByteLength: attachment.ByteLength}
			if !containsContentRef(selected.Sources, ref) {
				selected.Sources = append(selected.Sources, ref)
			}
		}
	}
	return selected, nil
}

type ballotRoleAuthorityV8 struct {
	Role      catalog.Role
	Resolved  ResolvedRoleV8
	Target    catalog.ResolvedTarget
	Pin       store.ContentRef
	TargetRef store.ContentRef
}

// A Framing chorus takes the captured Review role order, retains every
// required role, and fills remaining seats from the approved, successful
// frozen roster. Omitted and unresolved Review roles cannot cast a ballot.
func readBallotRoleAuthoritiesV8(reader *store.Store, state State, p catalog.PreparedConfigurationV3, resolution ConfigurationResolutionV8) ([]ballotRoleAuthorityV8, error) {
	if p.Profile.FramingChorus == nil || reviewAuthorityPinV8(state) == nil {
		return nil, errors.New("ballot roster lacks a captured approved Framing chorus")
	}
	authorityView, err := readReviewAuthorityV8(reader, state)
	if err != nil {
		return nil, err
	}
	policy := p.Profile.FramingChorus
	if policy.Size < 1 || policy.Size > len(authorityView.FrozenRoster) {
		return nil, errors.New("ballot roster cannot satisfy captured chorus size")
	}
	frozen := map[string]FrozenReviewRoleV2{}
	for _, member := range authorityView.FrozenRoster {
		frozen[member.RoleID] = member
	}
	required := map[string]bool{}
	for _, role := range policy.RequiredRoles {
		required[role] = true
		if frozen[role].RoleID == "" {
			return nil, fmt.Errorf("required ballot role %s lacks an approved Review result", role)
		}
	}
	chosen := map[string]bool{}
	for role := range required {
		chosen[role] = true
	}
	for _, member := range p.Profile.ReviewChorus.Roles {
		if len(chosen) == policy.Size {
			break
		}
		if frozen[member.RoleID].RoleID != "" {
			chosen[member.RoleID] = true
		}
	}
	if len(chosen) != policy.Size {
		return nil, errors.New("ballot roster does not fill captured chorus size")
	}
	result := make([]ballotRoleAuthorityV8, 0, policy.Size)
	for _, member := range p.Roles {
		roleID := member.Role.RoleID
		if !chosen[roleID] {
			continue
		}
		approval := frozen[roleID]
		authority := ballotRoleAuthorityV8{Role: member.Role, Pin: authorityView.Pin}
		for _, role := range resolution.ResolvedRoles {
			if role.RoleID == roleID {
				authority.Resolved = role
				break
			}
		}
		if authority.Resolved.RoleID != roleID || authority.Resolved.RoleInstructionRef.BlobRef == "" || authority.Resolved.ReviewInstructionRef.BlobRef == "" {
			return nil, errors.New("ballot member lacks distinct captured role instructions")
		}
		for _, target := range resolution.CapturedTargetRegistry {
			if target.TargetRef != approval.DownstreamTargetRef {
				continue
			}
			for _, captured := range p.CapturedTargets {
				if captured.TargetRef == target.TargetRef {
					authority.Target, authority.TargetRef = captured, target.ResolvedTargetRef
					break
				}
			}
			if authority.Target.TargetRef != target.TargetRef {
				return nil, errors.New("ballot pin is outside captured targets")
			}
			break
		}
		if authority.Target.TargetRef == "" || authority.TargetRef.BlobRef == "" {
			return nil, errors.New("approved ballot target is not captured")
		}
		result = append(result, authority)
	}
	if len(result) != policy.Size {
		return nil, errors.New("selected ballot role is outside captured Review role order")
	}
	return result, nil
}
