package bundle_test

import (
	"bytes"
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
	"github.com/wikey/chorus-review/internal/plansupport"
)

func TestNativeExamplesDecodeFromSourceAndRelocatedBundle(t *testing.T) {
	repo, _ := filepath.Abs("../..")
	productionCatalogBytes, err := os.ReadFile(filepath.Join(repo, "config/examples/production-target-catalog.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	checkNativeExamples(t, filepath.Join(repo, "packaging/assets/review-bundle-v1.example.yaml"), filepath.Join(repo, "config/examples/project-guidance-v1.yaml"), filepath.Join(repo, "config/examples/project-guidance-authoring-prompt.md"))
	layoutBytes, _ := os.ReadFile(filepath.Join(repo, "config/bundle-layout-v1.json"))
	layout, err := bundle.DecodeLayout(layoutBytes)
	if err != nil || len(layout.Members) != 235 {
		t.Fatalf("layout members=%d err=%v", len(layout.Members), err)
	}
	if bytes.Contains(layoutBytes, []byte("source-map")) || bytes.Contains(layoutBytes, []byte("source_map")) {
		t.Fatal("source-map example remains in successor inventory")
	}
	release := buildinfo.Identity{Version: "v0.0.0-native-example-test", Commit: strings.Repeat("a", 40), OperatingSystem: runtime.GOOS, Architecture: runtime.GOARCH}
	buildRoot := t.TempDir()
	binary := filepath.Join(buildRoot, "chorus-review")
	_ = os.WriteFile(filepath.Join(buildRoot, "main.go"), []byte("package main\nconst identity = \"v0.0.0-native-example-test "+release.Commit+"\"\nfunc main() { println(identity) }\n"), 0o600)
	command := exec.Command("go", "build", "-buildvcs=false", "-trimpath", "-o", binary, "main.go")
	command.Dir = buildRoot
	if output, buildErr := command.CombinedOutput(); buildErr != nil {
		t.Fatalf("build: %v\n%s", buildErr, output)
	}
	root := filepath.Join(t.TempDir(), "bundle")
	result, err := bundle.Stage(bundle.StageRequest{SourceRoot: repo, LayoutPath: filepath.Join(repo, "config/bundle-layout-v1.json"), BinaryPath: binary, OutputRoot: root, Release: release})
	if err != nil || result.MemberCount != 236 {
		t.Fatalf("staged members=%d err=%v", result.MemberCount, err)
	}
	relocated := filepath.Join(t.TempDir(), "relocated")
	if err = os.Rename(root, relocated); err != nil {
		t.Fatal(err)
	}
	verified, err := bundle.VerifyRoot(relocated)
	if err != nil || verified.MemberCount != 236 {
		t.Fatalf("verified=%#v err=%v", verified, err)
	}
	examples := filepath.Join(relocated, "share/chorus-review/examples")
	checkNativeExamples(t, filepath.Join(examples, "review-bundle.yaml"), filepath.Join(examples, "project-guidance-v1.yaml"), filepath.Join(examples, "project-guidance-authoring-prompt.md"))
	relocatedCatalogBytes, err := os.ReadFile(filepath.Join(examples, "production-target-catalog.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(relocatedCatalogBytes, productionCatalogBytes) {
		t.Fatal("relocated production target catalog differs from the exact source example bytes")
	}
	manifestBytes, _ := os.ReadFile(filepath.Join(relocated, "bundle-manifest.json"))
	manifest, err := bundle.DecodeManifest(manifestBytes)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"review-bundle.yaml", "project-guidance-v1.yaml", "project-guidance-authoring-prompt.md", "production-target-catalog.yaml"} {
		path := "share/chorus-review/examples/" + name
		data, _ := os.ReadFile(filepath.Join(examples, name))
		sum := sha256.Sum256(data)
		found := false
		for _, member := range manifest.Members {
			found = found || member.Path == path && member.Kind == "example" && member.Mode == "0644" && member.ByteLength == int64(len(data)) && member.SHA256 == fmt.Sprintf("%x", sum)
		}
		if !found {
			t.Fatalf("exact example metadata missing for %s", path)
		}
	}
}

func checkNativeExamples(t *testing.T, bundlePath, guidancePath, promptPath string) {
	t.Helper()
	bundleBytes, bundleErr := os.ReadFile(bundlePath)
	guidanceBytes, guidanceErr := os.ReadFile(guidancePath)
	promptBytes, promptErr := os.ReadFile(promptPath)
	value, decodeErr := catalog.DecodeReviewBundleV1(bundleBytes)
	if bundleErr != nil || guidanceErr != nil || promptErr != nil || decodeErr != nil || value.ProjectGuidance == nil || value.ProjectGuidance.Type != "cr-native" || value.ProjectGuidance.SourceRef != "project-guidance-input" || len(value.Sources) != 3 {
		t.Fatalf("bundle=%#v errors=%v/%v/%v/%v", value, bundleErr, guidanceErr, promptErr, decodeErr)
	}
	if bytes.Contains(bundleBytes, []byte("source_map_version")) || bytes.Contains(bundleBytes, []byte("storage_root")) {
		t.Fatal("Review Bundle example contains predecessor storage authority")
	}
	selected := value.Sources[2]
	if selected.SourceRef != "project-guidance-input" || selected.ArtifactRole != "project-guidance-input" || selected.File != filepath.Base(guidancePath) {
		t.Fatalf("selected native source=%#v", selected)
	}
	guidance := plansupport.Evaluate(catalog.Profile{PlanSupport: catalog.PlanSupportPolicy{ProjectGuidance: "optional"}}, nil, value.ProjectGuidance, []catalog.MaterializedSource{{SourceRef: "project-guidance-input", Content: guidanceBytes}}, nil).ProjectGuidance
	prompt := string(promptBytes)
	if guidance.State != "present" || !strings.Contains(prompt, "outside Chorus Review") || !strings.Contains(prompt, "only the material") || !strings.Contains(prompt, "exactly one YAML document") || !strings.Contains(prompt, "not a production prompt") || !strings.Contains(prompt, "do not qualify or activate an") {
		t.Fatalf("guidance=%#v prompt boundary missing", guidance)
	}
	selectedReserved := bytes.Replace(bundleBytes, []byte("source_ref: project-guidance-input\n    artifact_role"), []byte("source_ref: project-guidance\n    artifact_role"), 1)
	selectedReserved = bytes.Replace(selectedReserved, []byte("source_ref: project-guidance-input\n"), []byte("source_ref: project-guidance\n"), 1)
	for name, mutation := range map[string][]byte{"wrong role": bytes.Replace(bundleBytes, []byte("artifact_role: project-guidance-input"), []byte("artifact_role: plan"), 1), "selected reserved": selectedReserved, "other reserved ref": bytes.Replace(bundleBytes, []byte("source_ref: feature-spec"), []byte("source_ref: project-guidance"), 1), "other reserved role": bytes.Replace(bundleBytes, []byte("artifact_role: spec"), []byte("artifact_role: project-guidance"), 1)} {
		if _, mutationErr := catalog.DecodeReviewBundleV1(mutation); mutationErr == nil {
			t.Fatalf("%s mutation accepted", name)
		}
	}
}
