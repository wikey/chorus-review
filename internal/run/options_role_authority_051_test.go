package run

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/store"
)

func Test051OptionsRecordedMembers(t *testing.T) {
	type fixture struct {
		reader     *store.Store
		state      State
		prepared   catalog.PreparedConfigurationV3
		resolution ConfigurationResolutionV8
		record     ReviewRecordV2
	}
	put := func(t *testing.T, r *store.Store, v any) store.ContentRef {
		t.Helper()
		ref, e := putJSON(r, v)
		if e != nil {
			t.Fatal(e)
		}
		return ref
	}
	save := func(t *testing.T, f *fixture) {
		ref := put(t, f.reader, f.record)
		f.state.ReviewControl.ApprovedReviewRecordRef = &ref
	}
	makeFixture := func(t *testing.T) fixture {
		_, reader, _ := choiceRunFixture(t)
		f := fixture{reader: reader}
		config := mustBlob(t, reader, "captured configuration")
		f.state.Configuration.Resolution = ArtifactRef{ConfigurationResolutionArtifactV8, config}
		if e := json.Unmarshal([]byte(`{"options_chorus":{"roles":["member-2","member-1"]}}`), &f.prepared.Profile); e != nil {
			t.Fatal(e)
		}
		f.record = ReviewRecordV2{Outcome: "approved", RosterFrozen: true, ConfigurationResolutionRef: config}
		for _, id := range []string{"member-1", "member-2"} {
			role := catalog.Role{RoleID: id, Instruction: "original lens " + id}
			f.prepared.Roles = append(f.prepared.Roles, catalog.PreparedRole{Role: role})
			f.resolution.ResolvedRoles = append(f.resolution.ResolvedRoles, ResolvedRoleV8{RoleID: id, MemberID: id, RoleInstructionRef: mustBlob(t, reader, role.Instruction), ReviewInstructionRef: mustBlob(t, reader, role.EffectiveReviewInstruction())})
			target := catalog.ResolvedTarget{TargetRef: "captured-" + id}
			f.prepared.CapturedTargets = append(f.prepared.CapturedTargets, target)
			f.resolution.CapturedTargetRegistry = append(f.resolution.CapturedTargetRegistry, ResolvedTargetV4{TargetRef: target.TargetRef, ResolvedTargetRef: put(t, reader, target), SupportedProjectionRefs: []string{"recorded-projection"}})
			f.record.FrozenRoster = append(f.record.FrozenRoster, FrozenReviewRoleV2{RoleID: id, DownstreamTargetRef: target.TargetRef, SelectedValueRef: mustBlob(t, reader, "selected Review "+id)})
		}
		save(t, &f)
		return f
	}
	remove := func(t *testing.T, r *store.Store, ref store.ContentRef) {
		t.Helper()
		path, e := r.BlobPath(ref)
		if e != nil {
			t.Fatal(e)
		}
		if e = os.Remove(path); e != nil && !os.IsNotExist(e) {
			t.Fatal(e)
		}
	}
	for _, name := range []string{"original order", "record metadata markers", "Review values absent", "repeated frozen inventory", "repeated role inventory", "repeated resolved inventory", "unused capability metadata", "unused asset bodies unavailable", "unused asset copies differ", "unused projection argument"} {
		t.Run(name, func(t *testing.T) {
			f := makeFixture(t)
			projection := "recorded-projection"
			switch name {
			case "record metadata markers":
				f.record.Outcome = "copied-marker"
				f.record.RosterFrozen = false
				f.record.ConfigurationResolutionRef = mustBlob(t, f.reader, "unused copy")
				save(t, &f)
			case "Review values absent":
				for i := range f.record.FrozenRoster {
					f.record.FrozenRoster[i].SelectedValueRef = store.ContentRef{}
				}
				save(t, &f)
			case "repeated frozen inventory":
				f.record.FrozenRoster = append(f.record.FrozenRoster, f.record.FrozenRoster[0])
				save(t, &f)
			case "repeated role inventory":
				f.prepared.Roles = append(f.prepared.Roles, f.prepared.Roles[0])
			case "repeated resolved inventory":
				f.resolution.ResolvedRoles = append(f.resolution.ResolvedRoles, f.resolution.ResolvedRoles[0])
			case "unused capability metadata":
				for i := range f.resolution.CapturedTargetRegistry {
					f.resolution.CapturedTargetRegistry[i].SupportedProjectionRefs = nil
				}
			case "unused asset bodies unavailable":
				for _, role := range f.resolution.ResolvedRoles {
					remove(t, f.reader, role.RoleInstructionRef)
					remove(t, f.reader, role.ReviewInstructionRef)
				}
				for _, target := range f.resolution.CapturedTargetRegistry {
					remove(t, f.reader, target.ResolvedTargetRef)
				}
			case "unused asset copies differ":
				marker := mustBlob(t, f.reader, "captured asset copy marker")
				for i := range f.resolution.ResolvedRoles {
					f.resolution.ResolvedRoles[i].RoleInstructionRef = marker
					f.resolution.ResolvedRoles[i].ReviewInstructionRef = marker
				}
				for i := range f.resolution.CapturedTargetRegistry {
					f.resolution.CapturedTargetRegistry[i].ResolvedTargetRef = marker
				}
			case "unused projection argument":
				projection = ""
			}
			got, e := readOptionsRoleAuthoritiesV8(f.reader, f.state, f.prepared, f.resolution, projection)
			if e != nil {
				t.Fatal("captured members were readmitted", e)
			}
			if len(got) != 2 {
				t.Fatal("configured grid changed")
			}
			for i, index := range []int{1, 0} {
				if !reflect.DeepEqual(got[i].Role, f.prepared.Roles[index].Role) || !reflect.DeepEqual(got[i].Resolved, f.resolution.ResolvedRoles[index]) || !reflect.DeepEqual(got[i].Target, f.prepared.CapturedTargets[index]) || got[i].TargetRef != f.resolution.CapturedTargetRegistry[index].ResolvedTargetRef || got[i].Pin != *f.state.ReviewControl.ApprovedReviewRecordRef {
					t.Fatal("recorded order/member/lens/target/pin changed")
				}
			}
		})
	}
	for _, name := range []string{"Options policy", "members", "approved record ref", "record read", "record decode", "frozen member", "role", "resolved role", "role instruction ref", "Review instruction ref", "target registry", "target value", "target ref"} {
		t.Run("missing "+name, func(t *testing.T) {
			f := makeFixture(t)
			switch name {
			case "Options policy":
				f.prepared.Profile.OptionsChorus = nil
			case "members":
				f.prepared.Profile.OptionsChorus.Roles = nil
			case "approved record ref":
				f.state.ReviewControl.ApprovedReviewRecordRef = nil
			case "record read":
				remove(t, f.reader, *f.state.ReviewControl.ApprovedReviewRecordRef)
			case "record decode":
				ref := mustBlob(t, f.reader, "{")
				f.state.ReviewControl.ApprovedReviewRecordRef = &ref
			case "frozen member":
				f.record.FrozenRoster = f.record.FrozenRoster[:1]
				save(t, &f)
			case "role":
				f.prepared.Roles = f.prepared.Roles[:1]
			case "resolved role":
				f.resolution.ResolvedRoles = f.resolution.ResolvedRoles[:1]
			case "role instruction ref":
				f.resolution.ResolvedRoles[1].RoleInstructionRef = store.ContentRef{}
			case "Review instruction ref":
				f.resolution.ResolvedRoles[1].ReviewInstructionRef = store.ContentRef{}
			case "target registry":
				f.resolution.CapturedTargetRegistry = nil
			case "target value":
				f.prepared.CapturedTargets = nil
			case "target ref":
				f.resolution.CapturedTargetRegistry[1].ResolvedTargetRef = store.ContentRef{}
			}
			if _, e := readOptionsRoleAuthoritiesV8(f.reader, f.state, f.prepared, f.resolution, "recorded-projection"); e == nil {
				t.Fatal("missing required member data accepted")
			}
		})
	}
}
