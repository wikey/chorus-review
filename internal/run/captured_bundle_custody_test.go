package run

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/buildinfo"
	"github.com/wikey/chorus-review/internal/bundle"
	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/store"
)

func TestCapturedManifestOriginsUsesPinnedInventory(t *testing.T) {
	_, original := validRunTestManifest(t)
	// A captured layout is independent of this build's inventory. Both use
	// the same manifest representation and structural checks.
	manifest := original
	manifest.SourceLayoutSHA256 = strings.Repeat("a", 64)
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bundle.DecodeManifest(data); err == nil {
		t.Fatal("fresh admission accepted a different layout")
	}
	ref := contentRefForCapturedBytes(data)
	binding := BundleBindingV1{ManifestRef: ref, ManifestSHA256: strings.TrimPrefix(ref.BlobRef, "sha256:"), SourceLayoutSHA256: manifest.SourceLayoutSHA256, Release: manifest.Release, SelectedMembers: append([]bundle.Member{}, manifest.Members...)}
	managedPath := manifest.InstalledAssets.ManagedFixture.Members[0]
	var originRef store.ContentRef
	for _, member := range manifest.Members {
		if member.Path == managedPath {
			originRef = store.ContentRef{BlobRef: "sha256:" + member.SHA256, ByteLength: member.ByteLength}
		}
	}
	origins := []catalog.ConfigurationOriginV1{{OriginClass: catalog.OriginClassManagedFixture, BundleMemberPath: managedPath, ContentRef: originRef}}
	fixture := &catalog.FixtureExecutionBindingV1{BehaviorIdentity: manifest.InstalledAssets.ManagedFixture.BehaviorIdentity}
	check := func(b BundleBindingV1, o []catalog.ConfigurationOriginV1, f *catalog.FixtureExecutionBindingV1, bytes []byte) error {
		return validateCapturedManifestV8(b, ConfigurationResolutionV8{Origins: o, FixtureExecutionBinding: f}, bytes)
	}
	if err := check(binding, origins, fixture, data); err != nil {
		t.Fatalf("captured layout rejected: %v", err)
	}
	if err := validateCapturedManifestV2(binding, ConfigurationResolutionV6{Origins: origins, FixtureExecutionBinding: fixture}, data); err != nil {
		t.Fatalf("shared captured manifest invariant rejected: %v", err)
	}
	for name, mutate := range map[string]func(*BundleBindingV1){
		"foreign manifest pin": func(b *BundleBindingV1) { b.ManifestSHA256 = strings.Repeat("b", 64) },
		"empty manifest pin":   func(b *BundleBindingV1) { b.ManifestSHA256 = "" },
		"layout":               func(b *BundleBindingV1) { b.SourceLayoutSHA256 = strings.Repeat("b", 64) },
		"release":              func(b *BundleBindingV1) { b.Release.Version = "v-other" },
		"members":              func(b *BundleBindingV1) { b.SelectedMembers = b.SelectedMembers[:len(b.SelectedMembers)-1] },
	} {
		t.Run(name, func(t *testing.T) {
			b := binding
			mutate(&b)
			if check(b, origins, fixture, data) == nil {
				t.Fatal("changed captured binding accepted")
			}
		})
	}
	if check(binding, origins, fixture, append(append([]byte{}, data...), '\n')) == nil {
		t.Fatal("changed physical manifest bytes accepted")
	}
	wrongOrigin := append([]catalog.ConfigurationOriginV1{}, origins...)
	wrongOrigin[0].ContentRef = successorRef("f")
	if check(binding, wrongOrigin, fixture, data) == nil {
		t.Fatal("foreign managed origin accepted")
	}
	if check(binding, origins, &catalog.FixtureExecutionBindingV1{BehaviorIdentity: "changed"}, data) == nil {
		t.Fatal("changed fixture behavior accepted")
	}
}

func TestValidateBundleCustodyUsesPinnedInventory(t *testing.T) {
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	commit := exec.Command("git", "rev-parse", "HEAD")
	commit.Dir = repo
	output, err := commit.Output()
	if err != nil {
		t.Fatal(err)
	}
	release := buildinfo.Identity{Version: "v0.0.0-custody-test", Commit: strings.TrimSpace(string(output)), OperatingSystem: runtime.GOOS, Architecture: runtime.GOARCH}
	binary := filepath.Join(t.TempDir(), "chorus-review")
	build := exec.Command("go", "build", "-mod=readonly", "-buildvcs=false", "-trimpath", "-ldflags", fmt.Sprintf("-X github.com/wikey/chorus-review/internal/buildinfo.version=%s -X github.com/wikey/chorus-review/internal/buildinfo.commit=%s", release.Version, release.Commit), "-o", binary, "./cmd/chorus-review")
	build.Dir = repo
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}
	root := filepath.Join(t.TempDir(), "bundle")
	if _, err := bundle.Stage(bundle.StageRequest{SourceRoot: repo, LayoutPath: filepath.Join(repo, "config/bundle-layout-v1.json"), BinaryPath: binary, OutputRoot: root, Release: release}); err != nil {
		t.Fatal(err)
	}
	current, err := bundle.OpenSession(root)
	if err != nil {
		t.Fatal(err)
	}
	manifest := current.Manifest
	manifest.SourceLayoutSHA256 = strings.Repeat("a", 64)
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "bundle-manifest.json"), data, 0644); err != nil {
		t.Fatal(err)
	}
	ref := contentRefForCapturedBytes(data)
	binding := BundleBindingV1{BindingSchema: BundleBindingArtifactV1, PhysicalRoot: root, RootIdentity: current.RootIdentity, ManifestRef: ref, ManifestSHA256: strings.TrimPrefix(ref.BlobRef, "sha256:"), SourceLayoutSHA256: manifest.SourceLayoutSHA256, Release: manifest.Release, SelectedMembers: append([]bundle.Member{}, manifest.Members...)}
	if err := ValidateBundleBindingV1(binding); err != nil {
		t.Fatal(err)
	}
	if err := validateBundleCustody(binding, ""); err != nil {
		t.Fatalf("captured bundle rejected: %v", err)
	}
	for name, mutate := range map[string]func(*BundleBindingV1){
		"root":     func(b *BundleBindingV1) { b.RootIdentity.Inode++ },
		"manifest": func(b *BundleBindingV1) { b.ManifestSHA256 = strings.Repeat("b", 64) },
		"layout":   func(b *BundleBindingV1) { b.SourceLayoutSHA256 = strings.Repeat("b", 64) },
		"release":  func(b *BundleBindingV1) { b.Release.Version = "v-other" },
		"member":   func(b *BundleBindingV1) { b.SelectedMembers[0].SHA256 = strings.Repeat("b", 64) },
	} {
		t.Run(name, func(t *testing.T) {
			b := binding
			b.SelectedMembers = append([]bundle.Member{}, binding.SelectedMembers...)
			mutate(&b)
			if validateBundleCustody(b, "") == nil {
				t.Fatal("changed binding accepted")
			}
		})
	}
	if validateBundleCustody(binding, "LICENSE") == nil {
		t.Fatal("non-adapter member accepted as adapter")
	}
	if validateBundleCustody(binding, "share/chorus-review/executors/missing.mjs") == nil {
		t.Fatal("absent adapter accepted")
	}
	path := filepath.Join(root, "share/chorus-review/executors/pi-shim/extension.mjs")
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	changed := append([]byte{}, original...)
	changed[0] ^= 1
	if err := os.WriteFile(path, changed, 0644); err != nil {
		t.Fatal(err)
	}
	if validateBundleCustody(binding, "") == nil {
		t.Fatal("changed extension accepted")
	}
	if err := os.WriteFile(path, original, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(root, root+"-moved"); err != nil {
		t.Fatal(err)
	}
	if validateBundleCustody(binding, "") == nil {
		t.Fatal("relocated root accepted")
	}
}
