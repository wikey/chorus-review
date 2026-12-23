package installconfig

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"sort"
	"strings"
	"testing"

	productconfig "github.com/wikey/chorus-review/config"
	"github.com/wikey/chorus-review/internal/buildinfo"
	"github.com/wikey/chorus-review/internal/bundle"
	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/store"
)

var expectedDestinations = []string{
	"config.yaml",
	"focuses.yaml",
	"profiles.yaml",
	"prompts.yaml",
	"prompts/decision-frame-display-v1.1.2.md",
	"prompts/design-revision-report-display-v1.md",
	"prompts/focus-design-review-v1.1.0.md",
	"prompts/focus-implementation-readiness-v1.2.0.md",
	"prompts/framing-ballot-v1.0.0.md",
	"prompts/framing-input-display-v3.md",
	"prompts/framing-problem-counsel-v1.md",
	"prompts/framing-question-generation-v1.md",
	"prompts/framing-semantic-questions-display-v1.md",
	"prompts/implementation-disposition-display-v1.0.2.md",
	"prompts/implementation-report-display-v3.md",
	"prompts/option-choice-display-v1.0.2.md",
	"prompts/option-choice-display-v3.md",
	"prompts/option-generation-aria-v1.0.0.md",
	"prompts/option-generation-assigned-v1.0.0.md",
	"prompts/option-generation-v1.0.0.md",
	"prompts/option-peer-evaluation-v1.0.0.md",
	"prompts/options-evaluation-v3.md",
	"prompts/options-generation-assigned-v3.md",
	"prompts/options-generation-general-v3.md",
	"prompts/persona-instruction-v1.1.0.md",
	"prompts/plan-review-aria-v1.1.0.md",
	"prompts/plan-review-contrasto-v1.1.0.md",
	"prompts/problem-options-input-display-v1.md",
	"prompts/problem-portfolio-display-v1.md",
	"prompts/raw-finding-ballot-v3.md",
	"prompts/remediation-grouping-v1.0.0.md",
	"prompts/review-control-display-v2.0.0.md",
	"prompts/terminal-response-display-v1.0.1.md",
	"target-catalog.yaml",
}

func TestMaterializeInputValidationPrecedenceAndZeroResult(t *testing.T) {
	valid := validInput(t)
	tests := []struct {
		name      string
		ctx       context.Context
		input     Input
		supported bool
		class     InputErrorClass
	}{
		{name: "context", ctx: nil, input: Input{}, supported: false, class: InvalidContext},
		{name: "seed", ctx: context.Background(), input: Input{}, supported: false, class: InvalidSeedBinding},
		{name: "destination before storage", ctx: context.Background(), input: withStorage(withDestination(valid, "."), "relative"), supported: false, class: InvalidDestinationRoot},
		{name: "destination", ctx: context.Background(), input: withDestination(valid, "."), supported: false, class: InvalidDestinationRoot},
		{name: "storage", ctx: context.Background(), input: withStorage(valid, "relative"), supported: false, class: InvalidStorageRoot},
		{name: "platform", ctx: context.Background(), input: valid, supported: false, class: UnsupportedPlatform},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result, err := materialize(test.ctx, test.input, test.supported)
			var inputErr *InputError
			if !errors.As(err, &inputErr) || inputErr.Class != test.class || inputErr.Cause == nil {
				t.Fatalf("result=%#v err=%#v, want %s InputError", result, err, test.class)
			}
			if result.Entries != nil {
				t.Fatalf("input failure returned nonzero result: %#v", result)
			}
		})
	}

	removed := valid.SeedBinding.Members[0].Path
	if err := os.Remove(filepath.Join(valid.Session.PhysicalRoot, filepath.FromSlash(removed))); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name  string
		input Input
		class InputErrorClass
	}{
		{name: "invalid destination before seed read", input: withDestination(valid, "."), class: InvalidDestinationRoot},
		{name: "invalid storage before seed read", input: withStorage(valid, "relative"), class: InvalidStorageRoot},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := materialize(context.Background(), test.input, true)
			var inputErr *InputError
			if !errors.As(err, &inputErr) || inputErr.Class != test.class {
				t.Fatalf("err=%#v, want %s", err, test.class)
			}
		})
	}
	_, err := materialize(context.Background(), valid, false)
	var unsupported *InputError
	if !errors.As(err, &unsupported) || unsupported.Class != UnsupportedPlatform {
		t.Fatalf("unsupported platform read seed members: %#v", err)
	}
}

func TestMaterializeRejectsIncompleteWrongOrStaleSeedBinding(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Input)
	}{
		{name: "missing member", mutate: func(input *Input) { input.SeedBinding.Members = input.SeedBinding.Members[1:] }},
		{name: "wrong digest", mutate: func(input *Input) { input.SeedBinding.ManifestSHA256 = strings.Repeat("0", 64) }},
		{name: "wrong order", mutate: func(input *Input) {
			input.SeedBinding.Members[0], input.SeedBinding.Members[1] = input.SeedBinding.Members[1], input.SeedBinding.Members[0]
		}},
		{name: "wrong record", mutate: func(input *Input) { input.SeedBinding.Members[0].ByteLength++ }},
		{name: "stale manifest bytes", mutate: func(input *Input) { input.Session.ManifestBytes = append(input.Session.ManifestBytes, '\n') }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			input := validInput(t)
			test.mutate(&input)
			result, err := materialize(context.Background(), input, true)
			var inputErr *InputError
			if !errors.As(err, &inputErr) || inputErr.Class != InvalidSeedBinding || result.Entries != nil {
				t.Fatalf("result=%#v err=%#v", result, err)
			}
		})
	}

	input := validInput(t)
	name := input.SeedBinding.Members[0].Path
	if err := os.WriteFile(filepath.Join(input.Session.PhysicalRoot, filepath.FromSlash(name)), []byte("changed"), 0644); err != nil {
		t.Fatal(err)
	}
	result, err := materialize(context.Background(), input, true)
	var inputErr *InputError
	if !errors.As(err, &inputErr) || inputErr.Class != InvalidSeedBinding || result.Entries != nil {
		t.Fatalf("changed member result=%#v err=%#v", result, err)
	}
}

func TestPrepareInventoryRendersAndCopiesExactIntendedBytes(t *testing.T) {
	input := validInput(t)
	plan, err := prepareInventory(input)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.result.Entries) != len(expectedDestinations) || len(plan.files) != len(expectedDestinations) {
		t.Fatalf("entries=%d files=%d", len(plan.result.Entries), len(plan.files))
	}
	paths := make([]string, len(plan.result.Entries))
	for index, entry := range plan.result.Entries {
		paths[index] = entry.DestinationPath
		if entry.Status != StatusUnattempted || entry.ContentRef == (store.ContentRef{}) || entry.ObservedType != nil || entry.PublicationCompleted != nil {
			t.Fatalf("entry %d has invalid initial evidence: %#v", index, entry)
		}
		sum := sha256.Sum256(plan.files[index].content)
		wantRef := store.ContentRef{BlobRef: fmt.Sprintf("sha256:%x", sum), ByteLength: int64(len(plan.files[index].content))}
		if entry.ContentRef != wantRef || plan.files[index].destinationPath != entry.DestinationPath {
			t.Fatalf("entry %d intended content mismatch", index)
		}
	}
	if !reflect.DeepEqual(paths, expectedDestinations) || !slices.IsSorted(paths) {
		t.Fatalf("destination inventory mismatch:\n%q", paths)
	}

	configBytes := plannedContent(t, plan, "config.yaml")
	root, err := catalog.DecodeRootConfigurationV1(configBytes)
	if err != nil {
		t.Fatal(err)
	}
	if root.StorageRoot != input.StorageRoot || root.ProfilesCatalog != "profiles.yaml" || root.FocusesCatalog != "focuses.yaml" || root.PromptsCatalog != "prompts.yaml" || root.TargetCatalog != "target-catalog.yaml" {
		t.Fatalf("rendered root config mismatch: %#v", root)
	}
	wantConfig := "configuration_version: 1\nprofiles_catalog: profiles.yaml\nfocuses_catalog: focuses.yaml\nprompts_catalog: prompts.yaml\ntarget_catalog: target-catalog.yaml\nstorage_root: " + input.StorageRoot + "\n"
	if string(configBytes) != wantConfig {
		t.Fatalf("config bytes:\n%s\nwant:\n%s", configBytes, wantConfig)
	}
	if got := string(plannedContent(t, plan, "target-catalog.yaml")); got != "catalog_version: 4\nclients: []\naliases: []\n" {
		t.Fatalf("target scaffold changed:\n%s", got)
	}
	profiles, err := input.Session.ReadMember("share/chorus-review/config/user-config-seed/profiles.yaml")
	if err != nil || !reflect.DeepEqual(plannedContent(t, plan, "profiles.yaml"), profiles) {
		t.Fatalf("profiles were not copied exactly: %v", err)
	}
}

func TestResultTransitionsAndTypedErrors(t *testing.T) {
	plan := materializationPlan{result: Result{Entries: []Entry{
		{DestinationPath: "a", Status: StatusUnattempted, ContentRef: store.ContentRef{BlobRef: "sha256:" + strings.Repeat("a", 64), ByteLength: 1}},
		{DestinationPath: "b", Status: StatusUnattempted, ContentRef: store.ContentRef{BlobRef: "sha256:" + strings.Repeat("b", 64), ByteLength: 1}},
		{DestinationPath: "c", Status: StatusUnattempted, ContentRef: store.ContentRef{BlobRef: "sha256:" + strings.Repeat("c", 64), ByteLength: 1}},
	}}}
	markCreated(&plan.result.Entries[0])
	if plan.result.Entries[0].Status != StatusCreated || plan.result.Entries[0].ObservedType != nil || plan.result.Entries[0].PublicationCompleted != nil {
		t.Fatalf("created evidence mismatch: %#v", plan.result.Entries[0])
	}
	markObserved(&plan.result.Entries[1], StatusPreserved, ObservedRegular)
	if plan.result.Entries[1].Status != StatusPreserved || plan.result.Entries[1].ObservedType == nil || *plan.result.Entries[1].ObservedType != ObservedRegular || plan.result.Entries[1].PublicationCompleted != nil {
		t.Fatalf("preserved evidence mismatch: %#v", plan.result.Entries[1])
	}

	cause := errors.New("write failed")
	result, err := operationFailure(plan.result, 2, false, cause)
	var operationErr *OperationError
	if !errors.As(err, &operationErr) || !errors.Is(err, cause) || operationErr.DestinationPath != "c" {
		t.Fatalf("operation error mismatch: %#v", err)
	}
	failed := result.Entries[2]
	if failed.Status != StatusFailed || failed.ObservedType != nil || failed.PublicationCompleted == nil || *failed.PublicationCompleted {
		t.Fatalf("failed evidence mismatch: %#v", failed)
	}
	markObserved(&result.Entries[1], StatusConflict, ObservedDirectory)
	if result.Entries[1].Status != StatusConflict || *result.Entries[1].ObservedType != ObservedDirectory {
		t.Fatalf("conflict evidence mismatch: %#v", result.Entries[1])
	}
}

func TestCanceledContextReturnsCompleteInventoryBeforeTraversal(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("T004 accepted platform assertion")
	}
	input := validInput(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result, err := Materialize(ctx, input)
	var operationErr *OperationError
	if !errors.As(err, &operationErr) || !errors.Is(err, context.Canceled) || operationErr.Cause != context.Canceled || len(result.Entries) != len(expectedDestinations) {
		t.Fatalf("result=%#v err=%#v", result, err)
	}
	for index, entry := range result.Entries {
		want := StatusUnattempted
		if index == 0 {
			want = StatusFailed
			if operationErr.DestinationPath != entry.DestinationPath || entry.PublicationCompleted == nil || *entry.PublicationCompleted {
				t.Fatalf("first entry/error mismatch: %#v %#v", entry, operationErr)
			}
		}
		if entry.Status != want {
			t.Fatalf("entry %d status=%s want=%s", index, entry.Status, want)
		}
	}
	if _, statErr := os.Stat(input.DestinationRoot); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("canceled call traversed destination: %v", statErr)
	}
}

func validInput(t *testing.T) Input {
	t.Helper()
	session := exactSeedSession(t)
	base := t.TempDir()
	return Input{
		Session:         session,
		SeedBinding:     session.UserConfigurationSeedBinding(),
		DestinationRoot: filepath.Join(base, "configuration"),
		StorageRoot:     filepath.Join(base, "runs"),
	}
}

func exactSeedSession(t *testing.T) *bundle.Session {
	t.Helper()
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	layoutBytes := productconfig.BundleLayoutV1()
	layout, err := bundle.DecodeLayout(layoutBytes)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	members := []bundle.Member{{Path: "bin/chorus-review", Kind: "binary", ByteLength: 1, Mode: "0755", SHA256: strings.Repeat("0", 64)}}
	assets := bundle.InstalledAssetsV2{ManagedFixture: bundle.ManagedFixtureGroup{BehaviorIdentity: bundle.ManagedFixtureBehaviorV1}}
	for _, item := range layout.Members {
		member := bundle.Member{Path: item.BundlePath, Kind: item.Kind, ByteLength: item.SourceByteLength, Mode: item.Mode, SHA256: item.SourceSHA256}
		members = append(members, member)
		switch {
		case isSeedPath(member.Path):
			assets.UserConfigurationSeed.Members = append(assets.UserConfigurationSeed.Members, member.Path)
			data, readErr := os.ReadFile(filepath.Join(repo, filepath.FromSlash(item.SourcePath)))
			if readErr != nil {
				t.Fatal(readErr)
			}
			target := filepath.Join(root, filepath.FromSlash(member.Path))
			if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(target, data, 0644); err != nil {
				t.Fatal(err)
			}
		case isManagedPath(member.Path):
			assets.ManagedFixture.Members = append(assets.ManagedFixture.Members, member.Path)
		case strings.HasPrefix(member.Path, "share/chorus-review/"):
			assets.RunnerContracts.Members = append(assets.RunnerContracts.Members, member.Path)
		}
	}
	sort.Slice(members, func(i, j int) bool { return members[i].Path < members[j].Path })
	sort.Strings(assets.UserConfigurationSeed.Members)
	sort.Strings(assets.ManagedFixture.Members)
	sort.Strings(assets.RunnerContracts.Members)
	layoutSum := sha256.Sum256(layoutBytes)
	manifest := bundle.ManifestV2{
		Schema:             bundle.ManifestSchemaV2,
		LayoutVersion:      1,
		Release:            buildinfo.Identity{Version: "v0.0.0-install-test", Commit: strings.Repeat("a", 40), OperatingSystem: runtime.GOOS, Architecture: runtime.GOARCH},
		SourceLayoutSHA256: fmt.Sprintf("%x", layoutSum),
		InstalledAssets:    assets,
		Members:            members,
	}
	manifestBytes, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bundle.DecodeManifest(manifestBytes); err != nil {
		t.Fatal(err)
	}
	session, err := bundle.NewSession(root, manifestBytes, manifest)
	if err != nil {
		t.Fatal(err)
	}
	return session
}

func isSeedPath(name string) bool {
	return strings.HasPrefix(name, "share/chorus-review/config/user-config-seed/") || strings.HasPrefix(name, "share/chorus-review/prompts/user-config-seed/")
}

func isManagedPath(name string) bool {
	return strings.HasPrefix(name, "share/chorus-review/config/managed-fixture/") || strings.HasPrefix(name, "share/chorus-review/prompts/managed-fixture/") || strings.HasPrefix(name, "share/chorus-review/fixtures/managed-fixture-behavior-v1/")
}

func withDestination(input Input, root string) Input {
	input.DestinationRoot = root
	return input
}

func withStorage(input Input, root string) Input {
	input.StorageRoot = root
	return input
}

func plannedContent(t *testing.T, plan materializationPlan, name string) []byte {
	t.Helper()
	for _, file := range plan.files {
		if file.destinationPath == name {
			return file.content
		}
	}
	t.Fatalf("planned content %q is absent", name)
	return nil
}
