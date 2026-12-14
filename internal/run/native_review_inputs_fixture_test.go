package run

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/buildinfo"
	"github.com/wikey/chorus-review/internal/bundle"
	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/prepareinstalled"
	"github.com/wikey/chorus-review/internal/store"
)

const nativeFixtureProfile = `catalog_version: 4
profiles:
  - profile_id: spec057-native-review
    plan_support: {goal_contract: optional, project_guidance: optional}
    review_chorus:
      roles:
        - {role_id: systems_architect, instruction: Inspect the test evidence., ordered_inference_targets: [spec057-native-review-only]}
      required_roles: [systems_architect]
      min_successful_roles: 1
      automatic_fallback_tolerance: 0
      max_parallel_calls: 1
    prompt_refs:
      persona: {prompt_id: persona-v3}
      review: {prompt_id: review-v3}
      review_control_display: {prompt_id: control-v3}
`

// Prepare only new private files for the public product configuration path.
// No caller environment, installed selection or credential is copied.
func writeNativeReviewFixtureInputs(root, userConfigDir string, control nativeReviewFixtureControl, display []byte) (catalog.InitialSelection, error) {
	var out catalog.InitialSelection
	if !nativeReviewPrivatePath(root) || !nativeReviewPrivatePath(userConfigDir) || len(display) == 0 {
		return out, errors.New("invalid native fixture case input")
	}
	inside := func(child string) bool {
		return len(child) > len(root)+1 && child[:len(root)+1] == root+"/"
	}
	if !inside(userConfigDir) {
		return out, errors.New("fixture configuration directory is outside its case")
	}
	config := filepath.Join(userConfigDir, "chorus-review")
	storage := filepath.Join(root, "storage")
	input := filepath.Join(root, "input")
	for _, dir := range []string{config, storage, input, filepath.Join(config, "prompts"), filepath.Join(root, "agent"), filepath.Join(root, "tmp"), filepath.Join(root, "home")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return out, err
		}
	}
	write := func(path string, wire []byte) error {
		if !inside(path) || !nativeReviewPrivatePath(path) || len(wire) == 0 {
			return errors.New("fixture input is outside its named private scope")
		}
		file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		_, err = file.Write(wire)
		return errors.Join(err, file.Close())
	}
	jsonWire := func(value any) ([]byte, error) { return json.Marshal(value) }
	rootWire, err := jsonWire(map[string]any{"configuration_version": 1, "profiles_catalog": "profiles.yaml", "focuses_catalog": "focuses.yaml", "prompts_catalog": "prompts.yaml", "target_catalog": "target-catalog.yaml", "storage_root": storage})
	if err != nil {
		return out, err
	}
	catalogWire, err := nativeReviewFixtureTargetCatalog(control)
	if err != nil {
		return out, err
	}
	bundle := filepath.Join(root, "review-bundle.json")
	bundleWire, err := jsonWire(map[string]any{"review_bundle_version": 1, "source_base_dir": input, "sources": []map[string]any{{"source_ref": "plan", "artifact_role": "plan", "file": "plan.md"}}})
	if err != nil {
		return out, err
	}
	files := map[string][]byte{
		filepath.Join(config, "config.yaml"):           rootWire,
		filepath.Join(config, "profiles.yaml"):         []byte(nativeFixtureProfile),
		filepath.Join(config, "focuses.yaml"):          []byte("catalog_version: 2\nfocuses:\n  - focus_id: spec057-native-focus\n    version: 1\n    review_prompt_ref: {prompt_id: focus-v3}\n    required_artifact_roles: [plan]\n    optional_artifact_roles: []\n"),
		filepath.Join(config, "prompts.yaml"):          []byte("prompt_catalog_version: 2\nprompts:\n  - {prompt_id: persona-v3, file: prompts/persona-v3.md}\n  - {prompt_id: review-v3, file: prompts/review-v3.md}\n  - {prompt_id: control-v3, file: prompts/control-v3.md}\n  - {prompt_id: focus-v3, file: prompts/focus-v3.md}\n"),
		filepath.Join(config, "target-catalog.yaml"):   catalogWire,
		filepath.Join(config, "prompts/persona-v3.md"): []byte("Review local fixture evidence.\n"),
		filepath.Join(config, "prompts/review-v3.md"):  []byte("Submit the structured review using the selected tool.\n"),
		filepath.Join(config, "prompts/focus-v3.md"):   []byte("Check this test plan for concrete findings.\n"),
		filepath.Join(config, "prompts/control-v3.md"): display,
		filepath.Join(input, "plan.md"):                []byte("# Native fixture Review\n\nVerify one local controlled submission.\n"),
		bundle:                                         bundleWire,
	}
	for name, data := range control.settings {
		if !inside(name) || files[name] != nil {
			return out, errors.New("fixture settings collide with product inputs")
		}
		files[name] = data
	}
	for name, data := range files {
		if err := write(name, data); err != nil {
			return out, err
		}
	}
	return catalog.InitialSelection{ProfileID: "spec057-native-review", FocusID: "spec057-native-focus", ReviewBundlePath: bundle}, nil
}

// Run by the controlled assembly check with a separately staged real product
// bundle. It joins ordinary captured selection to the fixture-only selector
// and intentionally stops before starting a run or a provider listener.
func TestNativeReviewOrdinaryInputs057(t *testing.T) {
	installed := os.Getenv("CHORUS057_TEST_REVIEW_BUNDLE_BINARY")
	if installed == "" {
		if os.Getenv("CHORUS057_TEST_BUILD_ORDINARY") != "1" {
			t.Skip("exact staged product bundle not selected")
		}
		buildRoot := t.TempDir()
		binary := filepath.Join(buildRoot, "candidate")
		release := buildinfo.Identity{Version: "v0.0.0-spec057-native-fixture", Commit: "2e7df800ee0dbe46fd8d18d8e65d12aba1758f1c", OperatingSystem: runtime.GOOS, Architecture: runtime.GOARCH}
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		defer cancel()
		build := exec.CommandContext(ctx, "go", "build", "-mod=readonly", "-p=1", "-buildvcs=false", "-trimpath", "-ldflags", "-X github.com/wikey/chorus-review/internal/buildinfo.version="+release.Version+" -X github.com/wikey/chorus-review/internal/buildinfo.commit="+release.Commit, "-o", binary, "./cmd/chorus-review")
		build.Dir = productTestPath(t, ".")
		if output, err := build.CombinedOutput(); err != nil {
			t.Fatalf("build product fixture: %v %s", err, output)
		}
		installed = stageParallelProcessBundle(t, buildRoot, build.Dir, binary, release)
	}
	display, err := os.ReadFile(productTestPath(t, "config/review-semantics-source/prompts/review-control-display-v2.0.0.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name     string
		protocol nativeReviewProtocol
	}{{"pi", piReviewProtocol}, {"claude", claudeReviewProtocol}} {
		t.Run(tc.name, func(t *testing.T) {
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(filepath.Join(root, "home"), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("HOME", filepath.Join(root, "home"))
			t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config-home"))
			configHome, err := os.UserConfigDir()
			if err != nil {
				t.Fatal(err)
			}
			control := mustNativeReviewSampleControl057(t, tc.protocol, root)
			selection, err := writeNativeReviewFixtureInputs(root, configHome, control, display)
			if err != nil {
				t.Fatal(err)
			}
			prepared, err := prepareinstalled.PrepareInitialV3(installed, selection)
			if err != nil {
				t.Fatal(err)
			}
			if len(prepared.Roles) != 1 || len(prepared.Roles[0].Targets) != 1 || control.selectRecipe(prepared.Roles[0].Targets[0]) == nil {
				t.Fatalf("ordinary fixture selection lost its one exact registered client: %s", selection.ProfileID)
			}
			checkNativeInstalledFixtureProducts(t, prepared.Session, prepared.Roles[0].Targets[0].WiringKind)
			changed := prepared.Roles[0].Targets[0]
			changed.Model += "-different"
			if control.selectRecipe(changed) != nil {
				t.Fatal("same captured registration selected an incompatible model")
			}
		})
	}
}

func checkNativeInstalledFixtureProducts(t *testing.T, session *catalog.InstalledSession, wiring string) {
	t.Helper()
	binding := BundleBindingV1{
		BindingSchema: BundleBindingArtifactV1, PhysicalRoot: session.PhysicalRoot,
		RootIdentity:   bundle.NativeRootIdentity{Device: session.RootDevice, Inode: session.RootInode},
		ManifestRef:    store.ContentRef{BlobRef: "sha256:" + session.ManifestSHA256, ByteLength: int64(len(session.ManifestBytes))},
		ManifestSHA256: session.ManifestSHA256, SourceLayoutSHA256: session.SourceLayoutSHA256, Release: session.Release,
	}
	for _, m := range session.Members {
		binding.SelectedMembers = append(binding.SelectedMembers, bundle.Member{Path: m.Path, Kind: m.Kind, ByteLength: m.ByteLength, Mode: m.Mode, SHA256: m.SHA256})
	}
	wantMembers := []string{"bin/chorus-review"}
	if wiring == inference.WiringPiExtension {
		wantMembers = append(wantMembers, "share/chorus-review/executors/pi-shim/extension.mjs")
	}
	helpers, err := installedNativeProducts(binding, wiring)
	if err != nil || len(helpers) != len(wantMembers) {
		t.Fatalf("installed helper pin set refused: count=%d err=%v", len(helpers), err)
	}
	for index, member := range wantMembers {
		path := filepath.Join(session.PhysicalRoot, filepath.FromSlash(member))
		wire, err := os.ReadFile(path)
		if err != nil || helpers[index] != (inference.NativeRecipeFile{Path: path, SHA256: "sha256:" + nativeReviewHex(wire)}) {
			t.Fatalf("installed helper pin disagrees with staged member %s: %v", member, err)
		}
		where := slices.IndexFunc(binding.SelectedMembers, func(m bundle.Member) bool { return m.Path == member })
		for _, tc := range []struct {
			name   string
			change func([]bundle.Member) []bundle.Member
		}{
			{"missing", func(ms []bundle.Member) []bundle.Member { return slices.Delete(ms, where, where+1) }},
			{"duplicate", func(ms []bundle.Member) []bundle.Member { return slices.Insert(ms, where, ms[where]) }},
			{"wrong-role", func(ms []bundle.Member) []bundle.Member { ms[where].Kind = "example"; return ms }},
			{"invalid-digest", func(ms []bundle.Member) []bundle.Member { ms[where].SHA256 = "invalid"; return ms }},
			{"wrong-mode", func(ms []bundle.Member) []bundle.Member { ms[where].Mode = "0600"; return ms }},
		} {
			changed := binding
			changed.SelectedMembers = tc.change(slices.Clone(binding.SelectedMembers))
			if got, err := installedNativeProducts(changed, wiring); err == nil || got != nil {
				t.Fatalf("installed helper pin admitted %s member %s", tc.name, member)
			}
		}
	}
	if got, err := installedNativeProducts(binding, inference.WiringInProcessFixture); err == nil || got != nil {
		t.Fatal("in-process fixture gained installed external helper pins")
	}
}

func mustNativeReviewSampleControl057(t *testing.T, protocol nativeReviewProtocol, root string) nativeReviewFixtureControl {
	t.Helper()
	pin := strings.Repeat("a", 64)
	files := map[string]inference.NativeRecipeFile{}
	order := []string{"claude/claude", "node/bin/node", fixturePiEntry, "pi/package-lock.json"}
	for _, name := range order {
		files[name] = inference.NativeRecipeFile{Path: filepath.Join("/private/sealed", name), SHA256: "sha256:" + pin}
	}
	assets := nativeReviewAssetSet{root: "/private/sealed", files: files, order: order, links: map[string]string{}}
	controller := inference.NativeRecipeFile{Path: "/private/controller/bin/controlled", SHA256: "sha256:" + pin}
	shim := inference.NativeRecipeFile{Path: "/private/controller/share/extension.mjs", SHA256: "sha256:" + pin}
	result, err := prepareNativeReviewFixtureControl(protocol, assets, root, netip.MustParseAddrPort("127.0.0.1:22442"), controller, shim)
	if err != nil {
		t.Fatal(err)
	}
	return result
}
