package run

import (
	"errors"
	"fmt"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/store"
)

// Options members use the captured approved Review roster's downstream pins,
// never the historical route/cache or the ballot/counsel/first-proposer roster.
// Callers supply only the explicit selected v3 Options member order and context.
func readOptionsRoleAuthoritiesV8(reader *store.Store, state State, p catalog.PreparedConfigurationV3, resolution ConfigurationResolutionV8, _ string) ([]ballotRoleAuthorityV8, error) {
	if p.Profile.OptionsChorus == nil || reviewAuthorityPinV8(state) == nil {
		return nil, errors.New("Options role selection lacks approved captured policy")
	}
	authorityView, err := readReviewAuthorityV8(reader, state)
	if err != nil {
		return nil, err
	}
	frozen := map[string]FrozenReviewRoleV2{}
	for _, member := range authorityView.FrozenRoster {
		frozen[member.RoleID] = member
	}
	roles := map[string]catalog.Role{}
	for _, member := range p.Roles {
		roles[member.Role.RoleID] = member.Role
	}
	resolved := map[string]ResolvedRoleV8{}
	for _, member := range resolution.ResolvedRoles {
		resolved[member.RoleID] = member
	}
	selected := make([]ballotRoleAuthorityV8, 0, len(p.Profile.OptionsChorus.Roles))
	for _, id := range p.Profile.OptionsChorus.Roles {
		role, ok := roles[id]
		approval, approved := frozen[id]
		member, materialized := resolved[id]
		if !ok || !approved || !materialized || member.RoleInstructionRef.BlobRef == "" || member.ReviewInstructionRef.BlobRef == "" {
			return nil, fmt.Errorf("Options member %q lacks selected frozen Review authority", id)
		}
		authority := ballotRoleAuthorityV8{Role: role, Resolved: member, Pin: authorityView.Pin}
		for _, registered := range resolution.CapturedTargetRegistry {
			if registered.TargetRef != approval.DownstreamTargetRef {
				continue
			}
			for _, target := range p.CapturedTargets {
				if target.TargetRef == registered.TargetRef {
					authority.Target = target
					authority.TargetRef = registered.ResolvedTargetRef
					break
				}
			}
			break
		}
		if authority.Target.TargetRef == "" || authority.TargetRef.BlobRef == "" {
			return nil, fmt.Errorf("Options member %q pinned target is not captured", id)
		}
		selected = append(selected, authority)
	}
	if len(selected) == 0 {
		return nil, errors.New("Options generation lacks a selected member")
	}
	return selected, nil
}
