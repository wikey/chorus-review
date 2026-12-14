package run

import (
	"crypto/sha256"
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
	"github.com/wikey/chorus-review/internal/prepareinstalled"
)

func managedAuthoritySingInputFor(t *testing.T, root, profile, focus string) (SingInput, string) {
	t.Helper()
	sourceRoot := productTestPath(t, ".")
	layoutBytes, err := os.ReadFile(filepath.Join(sourceRoot, "config/bundle-layout-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	layout, err := bundle.DecodeLayout(layoutBytes)
	if err != nil {
		t.Fatal(err)
	}
	sourcesByMember := map[string]string{}
	for _, member := range layout.Members {
		sourcesByMember[member.BundlePath] = filepath.Join(sourceRoot, filepath.FromSlash(member.SourcePath))
	}
	manifestBytes, manifest := validRunTestManifest(t)
	manifestSum := sha256.Sum256(manifestBytes)
	installedMembers := make([]catalog.InstalledMember, len(manifest.Members))
	for i, member := range manifest.Members {
		installedMembers[i] = catalog.InstalledMember{Path: member.Path, Kind: member.Kind, ByteLength: member.ByteLength, Mode: member.Mode, SHA256: member.SHA256}
	}
	storageRoot := filepath.Join(root, "storage")
	session := &catalog.InstalledSession{
		PhysicalRoot: storageRoot, ManifestSHA256: fmt.Sprintf("%x", manifestSum), ManifestBytes: manifestBytes,
		SourceLayoutSHA256: manifest.SourceLayoutSHA256, Release: manifest.Release, Members: installedMembers,
		ManagedFixtureBehaviorIdentity: manifest.InstalledAssets.ManagedFixture.BehaviorIdentity,
		ReadMember: func(name string) ([]byte, error) {
			path := sourcesByMember[name]
			if path == "" {
				return nil, fmt.Errorf("unknown installed member %q", name)
			}
			return os.ReadFile(path)
		},
	}
	if profile != "aria-fixture" || focus != "design-review-fixture" {
		release := buildinfo.Identity{Version: "v0.0.0-managed-dependency-test", Commit: strings.Repeat("c", 40), OperatingSystem: runtime.GOOS, Architecture: runtime.GOARCH}
		binary := filepath.Join(root, "candidate")
		command := exec.Command("go", "build", "-p=1", "-buildvcs=false", "-trimpath", "-ldflags", fmt.Sprintf("-X github.com/wikey/chorus-review/internal/buildinfo.version=%s -X github.com/wikey/chorus-review/internal/buildinfo.commit=%s", release.Version, release.Commit), "-o", binary, "./cmd/chorus-review")
		command.Dir = sourceRoot
		if output, buildErr := buildRunTestExecutable(t, command, binary); buildErr != nil {
			t.Fatalf("managed dependency candidate build: %v\n%s", buildErr, output)
		}
		bundleRoot := filepath.Join(root, "bundle")
		if _, err = bundle.Stage(bundle.StageRequest{SourceRoot: sourceRoot, LayoutPath: filepath.Join(sourceRoot, "config", "bundle-layout-v1.json"), BinaryPath: binary, OutputRoot: bundleRoot, Release: release}); err != nil {
			t.Fatal(err)
		}
		verified, openErr := bundle.OpenSession(bundleRoot)
		if openErr != nil {
			t.Fatal(openErr)
		}
		manifest = verified.Manifest
		session = prepareinstalled.Snapshot(verified)
	}
	configHome := filepath.Join(root, "config-home")
	configRoot := runFixtureConfigRoot(configHome)
	if err := os.MkdirAll(configRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	if profile == "aria" || profile == "contrasto" || profile == "ode" {
		seed := filepath.Join(sourceRoot, "packaging/assets/user-config-seed")
		if err := filepath.Walk(seed, func(path string, info os.FileInfo, e error) error {
			if e != nil {
				return e
			}
			rel, e := filepath.Rel(seed, path)
			if e != nil {
				return e
			}
			dest := filepath.Join(configRoot, rel)
			if info.IsDir() {
				return os.MkdirAll(dest, 0700)
			}
			raw, e := os.ReadFile(path)
			if e != nil {
				return e
			}
			return os.WriteFile(dest, raw, 0600)
		}); err != nil {
			t.Fatal(err)
		}
	}
	configuration := fmt.Sprintf("configuration_version: 1\nprofiles_catalog: profiles.yaml\nfocuses_catalog: focuses.yaml\nprompts_catalog: prompts.yaml\ntarget_catalog: target-catalog.yaml\nstorage_root: %s\n", filepath.ToSlash(storageRoot))
	if err := os.WriteFile(filepath.Join(configRoot, "config.yaml"), []byte(configuration), 0o600); err != nil {
		t.Fatal(err)
	}
	setRunFixtureConfigHome(t, configHome)
	inputRoot := filepath.Join(root, "input")
	if err := os.MkdirAll(inputRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"spec.md":         "# Managed fixture specification\n\n## User Scenarios & Testing\n\n### User Story 1 - Review fixture configuration (Priority: P1)\n\nAs a contributor I want deterministic review evidence so that I can verify the fixture.\n",
		"plan.md":         "# Managed fixture plan\n\nImplement the bounded fixture correction.\n",
		"constitution.md": "# Fixture Constitution\n\n## Core Principles\n\n### I. Deterministic Evidence\n\nFixture evidence remains deterministic.\n",
	} {
		if err := os.WriteFile(filepath.Join(inputRoot, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	reviewBundle := filepath.Join(root, "review-bundle.yaml")
	reviewBundleBytes := fmt.Sprintf("review_bundle_version: 1\nsource_base_dir: %s\nsources:\n  - {source_ref: spec, artifact_role: spec, file: spec.md}\n  - {source_ref: plan, artifact_role: plan, file: plan.md}\n  - {source_ref: constitution, artifact_role: constitution, file: constitution.md}\ngoal_contract: {type: speckit, source_ref: spec}\n", filepath.ToSlash(inputRoot))
	if profile == "aria" || profile == "contrasto" || profile == "ode" {
		for name, content := range map[string]string{
			"spec.md": "# Fixture feature\n\n## User Scenarios & Testing\n\n### User Story 1 - Review fixture configuration (Priority: P1)\n\nAs a contributor I want deterministic review evidence so that I can verify the fixture.\n",
			"plan.md": "# Fixture plan\n\nImplement the bounded fixture correction.\n",
		} {
			if err := os.WriteFile(filepath.Join(inputRoot, name), []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
		}
		reviewBundleBytes += "project_guidance: {type: speckit, source_ref: constitution}\n"
	}
	if err := os.WriteFile(reviewBundle, []byte(reviewBundleBytes), 0o600); err != nil {
		t.Fatal(err)
	}
	if profile == "aria" || profile == "contrasto" || profile == "ode" {
		return SingInput{ExecutablePath: filepath.Join(session.PhysicalRoot, "bin/chorus-review"), Selection: catalog.InitialSelection{ProfileID: profile, FocusID: focus, ReviewBundlePath: reviewBundle, FixtureCatalog: true}}, storageRoot
	}
	t.Fatalf("managed current fixture requires an ordinary seed profile, got %q", profile)
	return SingInput{}, storageRoot
}
