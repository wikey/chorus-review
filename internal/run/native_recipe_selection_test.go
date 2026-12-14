package run

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/buildinfo"
	"github.com/wikey/chorus-review/internal/bundle"
	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/store"
)

func TestInstalledNativeRecipeSelection057(t *testing.T) {
	digest := strings.Repeat("a", 64)
	binding := BundleBindingV1{
		BindingSchema: BundleBindingArtifactV1, PhysicalRoot: "/private/verified bundle",
		RootIdentity:   bundle.NativeRootIdentity{Device: 1, Inode: 2},
		ManifestRef:    store.ContentRef{BlobRef: "sha256:" + digest, ByteLength: 100},
		ManifestSHA256: digest, SourceLayoutSHA256: digest,
		Release: buildinfo.Identity{Version: "v0.0.0-057", Commit: strings.Repeat("b", 40), OperatingSystem: "darwin", Architecture: "arm64"},
		SelectedMembers: []bundle.Member{
			{Path: "bin/chorus-review", Kind: "binary", Mode: "0755", ByteLength: 100, SHA256: digest},
			{Path: "share/chorus-review/executors/pi-shim/extension.mjs", Kind: "extension", Mode: "0644", ByteLength: 100, SHA256: digest},
		},
	}
	for _, tc := range []struct {
		name     string
		protocol nativeReviewProtocol
		products int
	}{{"pi", piReviewProtocol, 2}, {"claude", claudeReviewProtocol, 1}} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := mustNativeReviewSampleControl057(t, tc.protocol, "/private/unopened case")
			profileHash, err := inference.ProfileDigest(fixture.profile)
			if err != nil {
				t.Fatal(err)
			}
			expected := fixture.expectedTarget()
			target := catalog.ResolvedTarget{Client: fixture.profile, ClientRef: fixture.profile.ClientRef, WiringKind: fixture.profile.WiringKind, Model: expected.model, ClientProfileSHA256: profileHash}
			definition := installedNativeDefinition{expected, fixture.recipe}
			definition.recipe.ProductHelpers = false
			definition.recipe.Helpers = []inference.NativeRecipeFile{{Path: "/private/vendor/helper", SHA256: "sha256:" + digest}}
			definition.recipe.Selected.Helpers = []string{"/private/vendor/helper"}
			got := selectInstalledNativeDefinition(target, binding, []installedNativeDefinition{definition})
			if got == nil || !got.ProductHelpers || len(got.Helpers) != tc.products+1 || !slices.Equal(got.Selected.Helpers, definition.recipe.Selected.Helpers) || got.Helpers[tc.products] != definition.recipe.Helpers[0] || len(definition.recipe.Helpers) != 1 {
				t.Fatalf("selection did not prepend only the independently expected product pins: %+v", got)
			}
			for i := 0; i < tc.products; i++ {
				member := binding.SelectedMembers[i]
				if got.Helpers[i] != (inference.NativeRecipeFile{Path: filepath.Join(binding.PhysicalRoot, filepath.FromSlash(member.Path)), SHA256: "sha256:" + member.SHA256}) {
					t.Fatal("selected helper does not follow the carried product bundle")
				}
			}
			if (Service{}).selectNativeRecipe(target, binding) != nil || selectInstalledNativeDefinition(target, binding, []installedNativeDefinition{definition, definition}) != nil {
				t.Fatal("stock absence or duplicate code definitions obtained a native recipe")
			}
			for _, channel := range []inference.NativeCredentialChannel{inference.NativeCredentialNone, 255} {
				wrong := definition
				wrong.recipe.CredentialChannel = channel
				if selectInstalledNativeDefinition(target, binding, []installedNativeDefinition{wrong}) != nil {
					t.Fatal("an absent or invalid installed credential channel obtained a native recipe")
				}
			}
			wrongModel := target
			wrongModel.Model += "-different"
			if selectInstalledNativeDefinition(wrongModel, binding, []installedNativeDefinition{definition}) != nil {
				t.Fatal("a similar target without an exact definition obtained a native recipe")
			}
			for _, change := range []func(*BundleBindingV1){
				func(b *BundleBindingV1) { b.Release.OperatingSystem = "linux" },
				func(b *BundleBindingV1) { b.Release.Architecture = "amd64" },
				func(b *BundleBindingV1) { b.SelectedMembers = b.SelectedMembers[1:] },
			} {
				wrong := binding
				change(&wrong)
				if selectInstalledNativeDefinition(target, wrong, []installedNativeDefinition{definition}) != nil {
					t.Fatal("wrong carried platform or missing controller obtained a recipe")
				}
			}
		})
	}
}
