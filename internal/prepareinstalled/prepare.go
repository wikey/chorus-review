package prepareinstalled

import (
	"errors"

	"github.com/wikey/chorus-review/internal/bundle"
	"github.com/wikey/chorus-review/internal/catalog"
)

// PrepareInitialV3 resolves the same verified bundle session as the historical
// entry, but admits only the ID-only v3/v2 catalogs for fresh 047 runs.
func PrepareInitialV3(executable string, selection catalog.InitialSelection) (catalog.PreparedConfigurationV3, error) {
	return catalog.PrepareInitialV3(selection, func() (*catalog.InstalledSession, error) {
		root, _, err := bundle.DiscoverBundleRoot(executable)
		if err != nil {
			return nil, err
		}
		session, err := bundle.OpenSession(root)
		if err != nil {
			return nil, err
		}
		return Snapshot(session), nil
	})
}

func Snapshot(session *bundle.Session) *catalog.InstalledSession {
	if session == nil {
		return nil
	}
	out := &catalog.InstalledSession{
		PhysicalRoot:                   session.PhysicalRoot,
		RootDevice:                     session.RootIdentity.Device,
		RootInode:                      session.RootIdentity.Inode,
		ManifestSHA256:                 session.ManifestSHA256,
		ManifestBytes:                  append([]byte{}, session.ManifestBytes...),
		SourceLayoutSHA256:             session.SourceLayoutSHA256,
		Release:                        session.Manifest.Release,
		Members:                        members(session.Manifest.Members),
		ManagedFixtureBehaviorIdentity: session.Manifest.InstalledAssets.ManagedFixture.BehaviorIdentity,
	}
	out.ReadMember = func(name string) ([]byte, error) {
		if session == nil {
			return nil, errors.New("verified bundle session is unavailable")
		}
		return session.ReadMember(name)
	}
	return out
}

func members(source []bundle.Member) []catalog.InstalledMember {
	out := make([]catalog.InstalledMember, len(source))
	for index, member := range source {
		out[index] = catalog.InstalledMember{Path: member.Path, Kind: member.Kind, ByteLength: member.ByteLength, Mode: member.Mode, SHA256: member.SHA256}
	}
	return out
}
