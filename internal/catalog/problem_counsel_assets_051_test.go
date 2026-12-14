package catalog

import (
	"os"
	"slices"
	"strings"
	"testing"
)

func Test051CounselActiveAssets(t *testing.T) {
	read := func(path string) []byte {
		t.Helper()
		data, err := os.ReadFile(productPath(t, path))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	targetBytes := read("packaging/assets/fixture-target-catalog.yaml")
	targets, err := DecodeTargetCatalogV4ForSource(targetBytes, TargetCatalogSourceVerifiedFixture)
	if err != nil {
		t.Fatal(err)
	}
	for _, source := range []struct {
		name, path string
		class      SemanticSourceClass
		suffix     string
	}{
		{"canonical", "config/review-semantics-source/profiles.yaml", SemanticSourceUser, ""},
		{"user_seed", "packaging/assets/user-config-seed/profiles.yaml", SemanticSourceUser, ""},
		{"managed", "packaging/assets/managed-fixture/profiles.yaml", SemanticSourceManagedFixture, "-fixture"},
	} {
		profiles, err := DecodeProfileCatalogV4(read(source.path), source.class)
		if err != nil {
			t.Fatal(err)
		}
		for _, profile := range profiles.Profiles {
			t.Run(source.name+"/"+profile.ProfileID, func(t *testing.T) {
				if profile.FramingStrategy != "component_preserving_chorus" || profile.FramingChorus == nil || profile.PromptRefs.FramingCounsel == nil || profile.PromptRefs.FramingCounsel.PromptID != "framing-problem-counsel-v1"+source.suffix {
					t.Fatal("chorus profile still selects the old Counsel prompt")
				}
				for _, role := range profile.ReviewChorus.Roles {
					refs := RequiredMemberProjectionRefsV3(profile, role.RoleID)
					if !slices.Contains(refs, ProblemCounselProjectionRef) || slices.Contains(refs, "role-portfolio-payload-v1-shared") {
						t.Fatalf("role %s projection obligations: %v", role.RoleID, refs)
					}
				}
				if _, _, _, _, err := resolvePreparedTargetSetV3(profile, targets); err != nil {
					t.Fatalf("packaged target declarations are incompatible: %v", err)
				}
				oldOnly := strings.ReplaceAll(string(targetBytes), "problem-counsel-v2-shared", "role-portfolio-payload-v1-shared")
				if _, err := DecodeTargetCatalogV4ForSource([]byte(oldOnly), TargetCatalogSourceVerifiedFixture); err == nil || !strings.Contains(err.Error(), "unknown generation projection") {
					t.Fatalf("retired Counsel projection did not reach target admission refusal: %v", err)
				}
				missing := strings.ReplaceAll(string(targetBytes), "        - problem-counsel-v2-shared\n", "")
				missingTargets, err := DecodeTargetCatalogV4ForSource([]byte(missing), TargetCatalogSourceVerifiedFixture)
				if err != nil {
					t.Fatal(err)
				}
				_, _, _, _, err = resolvePreparedTargetSetV3(profile, missingTargets)
				if err == nil || !strings.Contains(err.Error(), ProblemCounselProjectionRef) {
					t.Fatalf("target lacking Counsel projection should fail compatibility: %v", err)
				}
			})
		}
	}
}
