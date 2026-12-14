package run

import (
	"reflect"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/store"
)

func test051ConstructionInputsProjection(t *testing.T, reader *store.Store, state State, resolution ConfigurationResolutionV8, baseline catalog.PreparedConfigurationV3, sources []catalog.MaterializedSource, removeBlob func(*testing.T, store.ContentRef), put func(*testing.T, any) store.ContentRef) {
	t.Helper()
	if len(baseline.Roles) == 0 || len(baseline.CapturedTargets) == 0 || len(sources) == 0 {
		t.Fatal("captured fixture baseline lacks roles, targets or sources")
	}
	needed := []store.ContentRef{resolution.EffectiveProfile.ResolvedProfileRef}
	for _, item := range resolution.CapturedTargetRegistry {
		needed = append(needed, item.ResolvedTargetRef)
	}
	for _, item := range resolution.ResolvedRoles {
		needed = append(needed, item.RoleInstructionRef, item.ReviewInstructionRef)
	}
	guard := func(t *testing.T, label string, ref store.ContentRef) {
		t.Helper()
		for _, item := range needed {
			if item.BlobRef != "" && item.BlobRef == ref.BlobRef {
				t.Fatalf("%s blob is physically shared with needed native profile/role/target bytes", label)
			}
		}
	}
	putBytes := func(t *testing.T, data []byte) store.ContentRef {
		t.Helper()
		ref, err := reader.PutBlob(data)
		if err != nil {
			t.Fatal(err)
		}
		return ref
	}
	project := func(t *testing.T, s State, r ConfigurationResolutionV8) (catalog.PreparedConfigurationV3, []catalog.MaterializedSource) {
		t.Helper()
		got, gotSources, err := readFramingConstructionInputsV8(reader, s, r)
		if err != nil {
			t.Fatalf("projected construction inputs refused captured data: %v", err)
		}
		return got, gotSources
	}
	refuse := func(t *testing.T, s State, r ConfigurationResolutionV8) {
		t.Helper()
		if _, _, err := readFramingConstructionInputsV8(reader, s, r); err == nil {
			t.Fatal("projected construction inputs concealed a needed profile, role or target fault")
		}
	}
	comparePrepared := func(t *testing.T, got catalog.PreparedConfigurationV3) {
		t.Helper()
		if !reflect.DeepEqual(got.Profile, baseline.Profile) {
			t.Fatal("projected profile differs from the captured profile body")
		}
		if len(got.Roles) != len(baseline.Roles) {
			t.Fatal("projected role inventory differs from captured data")
		}
		for i := range got.Roles {
			if !reflect.DeepEqual(got.Roles[i].Role, baseline.Roles[i].Role) {
				t.Fatal("projected role instruction values differ from captured bodies")
			}
		}
		if !reflect.DeepEqual(got.CapturedTargets, baseline.CapturedTargets) {
			t.Fatal("projected captured targets differ from captured bodies")
		}
	}
	compareSources := func(t *testing.T, got []catalog.MaterializedSource) {
		t.Helper()
		if len(got) != len(sources) {
			t.Fatal("projected source presentation changed the captured source count")
		}
		for i := range got {
			want, have := sources[i], got[i]
			if have.SourceRef != want.SourceRef || have.RequestAlias != want.RequestAlias || have.ArtifactRole != want.ArtifactRole || have.SelectionKind != want.SelectionKind || have.ConfiguredPath != want.ConfiguredPath || have.PresentedBlobRef != want.PresentedBlobRef || have.ReadPath != want.ReadPath || have.UnavailableError != want.UnavailableError {
				t.Fatalf("projected source %d metadata differs from the captured presentation", i)
			}
		}
	}
	t.Run("ordinary captured projection", func(t *testing.T) {
		got, gotSources := project(t, state, resolution)
		comparePrepared(t, got)
		compareSources(t, gotSources)
	})
	t.Run("copied resolution identity metadata", func(t *testing.T) {
		for _, name := range []string{"schema envelope", "profile identity", "target registry wiring"} {
			t.Run(name, func(t *testing.T) {
				r := resolution
				switch name {
				case "schema envelope":
					r.ConfigurationResolutionSchema = "chorus-review.configuration-resolution.synthetic"
				case "profile identity":
					r.EffectiveProfile.ProfileID = "synthetic-admitted-profile-id"
				case "target registry wiring":
					r.CapturedTargetRegistry = append([]ResolvedTargetV4{}, r.CapturedTargetRegistry...)
					r.CapturedTargetRegistry[0].WiringKind = "synthetic-admitted-wiring"
				}
				s := state
				s.Configuration.Resolution.Content = put(t, r)
				if name == "schema envelope" {
					data, err := reader.ReadBlob(s.Configuration.Resolution.Content)
					if err != nil {
						t.Fatal(err)
					}
					if _, err := DecodeConfigurationResolutionV8(data); err == nil {
						t.Fatal("fresh external resolution decoder admitted an invalid schema-metadata variant")
					}
				}
				got, gotSources := project(t, s, r)
				comparePrepared(t, got)
				compareSources(t, gotSources)
			})
		}
	})
	t.Run("unneeded captured bodies", func(t *testing.T) {
		for _, name := range []string{"resolved focus body", "canonical Review schema body", "unused Review prompt body", "captured origin Review bundle body", "captured resolution bytes", "original source bodies"} {
			t.Run(name, func(t *testing.T) {
				s, r := state, resolution
				switch name {
				case "resolved focus body":
					guard(t, name, r.EffectiveFocus.ResolvedFocusRef)
					removeBlob(t, r.EffectiveFocus.ResolvedFocusRef)
				case "canonical Review schema body":
					guard(t, name, r.ReviewConstructionBinding.CanonicalReviewSchemaRef)
					removeBlob(t, r.ReviewConstructionBinding.CanonicalReviewSchemaRef)
				case "unused Review prompt body":
					var ref store.ContentRef
					for _, prompt := range r.PromptBindings {
						if prompt.PromptKind == catalog.PromptKindReview {
							ref = prompt.Content
						}
					}
					if ref.BlobRef == "" {
						t.Fatal("captured resolution lacks its Review prompt binding")
					}
					guard(t, name, ref)
					removeBlob(t, ref)
				case "captured origin Review bundle body":
					if len(r.Origins) == 0 || r.Origins[len(r.Origins)-1].ContentRef != r.ReviewBundleRef {
						t.Fatal("captured Review bundle origin is detached from the resolution")
					}
					guard(t, name, r.ReviewBundleRef)
					removeBlob(t, r.ReviewBundleRef)
				case "captured resolution bytes":
					guard(t, name, s.Configuration.Resolution.Content)
					removeBlob(t, s.Configuration.Resolution.Content)
				case "original source bodies":
					materialized := 0
					for _, record := range s.SourcePackage.SourceRecords {
						if record.Materialization.Content == nil {
							continue
						}
						materialized++
						guard(t, name, *record.Materialization.Content)
						removeBlob(t, *record.Materialization.Content)
					}
					if materialized == 0 {
						t.Fatal("captured fixture lacks materialized source bodies")
					}
				}
				got, gotSources := project(t, s, r)
				comparePrepared(t, got)
				compareSources(t, gotSources)
			})
		}
	})
	t.Run("needed profile, role and target data", func(t *testing.T) {
		for _, name := range []string{"unavailable profile body", "malformed profile body", "missing role instruction body", "missing effective Review instruction body", "unreadable target body", "malformed target body"} {
			t.Run(name, func(t *testing.T) {
				s, r := state, resolution
				switch name {
				case "unavailable profile body":
					removeBlob(t, r.EffectiveProfile.ResolvedProfileRef)
				case "malformed profile body":
					r.EffectiveProfile.ResolvedProfileRef = putBytes(t, []byte("not JSON"))
					s.Configuration.Resolution.Content = put(t, r)
				case "missing role instruction body":
					removeBlob(t, r.ResolvedRoles[0].RoleInstructionRef)
				case "missing effective Review instruction body":
					ref := r.ResolvedRoles[0].ReviewInstructionRef
					if ref == r.ResolvedRoles[0].RoleInstructionRef {
						t.Log("effective Review instruction shares its blob with the role instruction lens; one removal reports the shared need")
					}
					removeBlob(t, ref)
				case "unreadable target body":
					removeBlob(t, r.CapturedTargetRegistry[0].ResolvedTargetRef)
				case "malformed target body":
					r.CapturedTargetRegistry = append([]ResolvedTargetV4{}, r.CapturedTargetRegistry...)
					r.CapturedTargetRegistry[0].ResolvedTargetRef = putBytes(t, []byte("not JSON"))
					s.Configuration.Resolution.Content = put(t, r)
				}
				refuse(t, s, r)
			})
		}
	})
}
