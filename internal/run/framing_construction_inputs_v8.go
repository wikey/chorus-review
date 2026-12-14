package run

import (
	"bytes"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/store"
)

func readFramingConstructionInputsV8(reader *store.Store, state State, resolution ConfigurationResolutionV8) (catalog.PreparedConfigurationV3, []catalog.MaterializedSource, error) {
	var p catalog.PreparedConfigurationV3
	var err error
	p.Profile, err = readJSON[catalog.ProfileV3](reader, resolution.EffectiveProfile.ResolvedProfileRef)
	if err != nil {
		return p, nil, err
	}
	for _, item := range resolution.CapturedTargetRegistry {
		target, err := readJSON[catalog.ResolvedTarget](reader, item.ResolvedTargetRef)
		if err != nil {
			return p, nil, err
		}
		p.CapturedTargets = append(p.CapturedTargets, target)
	}
	p.Roles = make([]catalog.PreparedRole, 0, len(resolution.ResolvedRoles))
	for _, item := range resolution.ResolvedRoles {
		lens, err := reader.ReadBlob(item.RoleInstructionRef)
		if err != nil {
			return p, nil, err
		}
		review, err := reader.ReadBlob(item.ReviewInstructionRef)
		if err != nil {
			return p, nil, err
		}
		role := catalog.Role{RoleID: item.RoleID, Instruction: string(lens), OrderedTargetAliases: append([]string{}, item.OrderedTargetAliases...)}
		if !bytes.Equal(lens, review) {
			role.ReviewInstruction = string(review)
		}
		p.Roles = append(p.Roles, catalog.PreparedRole{Role: role})
	}
	sources := make([]catalog.MaterializedSource, 0, len(state.SourcePackage.SourceRecords))
	for _, record := range state.SourcePackage.SourceRecords {
		sources = append(sources, catalog.MaterializedSource{SourceRef: record.SourceRef, RequestAlias: record.RequestAlias, ArtifactRole: record.ArtifactRole, SelectionKind: record.Selection.Kind, ConfiguredPath: record.Selection.ConfiguredPath, PresentedBlobRef: record.Selection.PresentedBlobRef, ReadPath: record.ComputedReadPath})
	}
	return p, sources, nil
}
