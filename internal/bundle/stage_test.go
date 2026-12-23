package bundle

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/wikey/chorus-review/internal/buildinfo"
)

func TestStageDeterministicClosedBundle(t *testing.T) {
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	release, binary := releaseBinary(t, repo)
	layout := filepath.Join(repo, "config", "bundle-layout-v1.json")
	outA, outB := filepath.Join(t.TempDir(), "a"), filepath.Join(t.TempDir(), "b")
	for _, out := range []string{outA, outB} {
		result, err := Stage(StageRequest{SourceRoot: repo, LayoutPath: layout, BinaryPath: binary, OutputRoot: out, Release: release})
		if err != nil || result.MemberCount == 0 || result.ManifestSHA256 == "" {
			t.Fatalf("result=%#v err=%v", result, err)
		}
		sourceProfiles, err := os.ReadFile(filepath.Join(repo, "packaging/assets/user-config-seed/profiles.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		stagedProfiles, err := os.ReadFile(filepath.Join(out, "share/chorus-review/config/user-config-seed/profiles.yaml"))
		if err != nil || !bytes.Equal(sourceProfiles, stagedProfiles) {
			t.Fatalf("stage changed profile capacity bytes: %v", err)
		}
		manifestBytes, err := os.ReadFile(filepath.Join(out, "bundle-manifest.json"))
		if err != nil {
			t.Fatal(err)
		}
		manifestSchema, err := jsonschema.NewCompiler().Compile(filepath.Join(repo, "schemas/bundle-manifest-v2.schema.json"))
		if err != nil {
			t.Fatal(err)
		}
		var manifestValue any
		if err := json.Unmarshal(manifestBytes, &manifestValue); err != nil {
			t.Fatal(err)
		}
		if err := manifestSchema.Validate(manifestValue); err != nil {
			t.Fatalf("staged manifest schema: %v", err)
		}
		manifest, err := DecodeManifest(manifestBytes)
		if err != nil {
			t.Fatal(err)
		}
		if got := len(manifest.InstalledAssets.UserConfigurationSeed.Members); got != 34 {
			t.Fatalf("seed group count=%d", got)
		}
		if got := len(manifest.InstalledAssets.ManagedFixture.Members); got != 51 {
			t.Fatalf("managed group count=%d", got)
		}
		if got := len(manifest.InstalledAssets.RunnerContracts.Members); got != 146 {
			t.Fatalf("runner group count=%d", got)
		}
		if manifest.InstalledAssets.ManagedFixture.BehaviorIdentity != ManagedFixtureBehaviorV1 || bytes.Count(manifestBytes, []byte(ManagedFixtureBehaviorV1)) != 1 || bytes.Contains(manifestBytes, []byte("source-map")) || bytes.Contains(manifestBytes, []byte("source_map")) {
			t.Fatal("manifest custody identity or source-map retirement mismatch")
		}
	}
	if a, b := treeSnapshot(t, outA), treeSnapshot(t, outB); !reflect.DeepEqual(a, b) {
		t.Fatalf("stages differ\n%v\n%v", a, b)
	}
	if _, err := Stage(StageRequest{SourceRoot: repo, LayoutPath: layout, BinaryPath: binary, OutputRoot: outA, Release: release}); err == nil {
		t.Fatal("existing output accepted")
	}
	if matches, _ := filepath.Glob(filepath.Join(filepath.Dir(outA), ".a.tmp-*")); len(matches) != 0 {
		t.Fatalf("private tree leaked: %v", matches)
	}
}

const stageUmaskProbeEnv = "CHORUS_REVIEW_STAGE_UMASK_PROBE"

// TestStageDeliversDeclaredModesUnderIndependentUmask stages the closed bundle
// in child test processes that each install their own umask, so the test
// runner's process-wide mask is never modified. Each child reuses the same
// end-to-end staging helpers as the other stage tests and asserts the exact
// declared member, manifest, and directory modes on the staged tree.
func TestStageDeliversDeclaredModesUnderIndependentUmask(t *testing.T) {
	if mask := os.Getenv(stageUmaskProbeEnv); mask != "" {
		stageDeclaredModesUnderUmask(t, mask)
		return
	}
	for _, mask := range []string{"022", "077"} {
		t.Run("umask_"+mask, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^TestStageDeliversDeclaredModesUnderIndependentUmask$", "-test.count=1")
			cmd.Env = append(os.Environ(), stageUmaskProbeEnv+"="+mask)
			output, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("umask %s child: %v\n%s", mask, err, output)
			}
		})
	}
}

func stageDeclaredModesUnderUmask(t *testing.T, mask string) {
	t.Helper()
	value, err := strconv.ParseInt(mask, 8, 16)
	if err != nil {
		t.Fatalf("invalid probe umask %q", mask)
	}
	previous := syscall.Umask(int(value))
	defer syscall.Umask(previous)
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	release, binary := releaseBinary(t, repo)
	layout := filepath.Join(repo, "config", "bundle-layout-v1.json")
	out := filepath.Join(t.TempDir(), "bundle")
	request := StageRequest{SourceRoot: repo, LayoutPath: layout, BinaryPath: binary, OutputRoot: out, Release: release}
	result, err := Stage(request)
	if err != nil {
		t.Fatalf("stage under umask %s: %v", mask, err)
	}
	if result.MemberCount == 0 || result.ManifestSHA256 == "" {
		t.Fatalf("result=%#v", result)
	}
	manifestBytes, err := os.ReadFile(filepath.Join(out, "bundle-manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := DecodeManifest(manifestBytes)
	if err != nil {
		t.Fatal(err)
	}
	manifestInfo, err := os.Lstat(filepath.Join(out, "bundle-manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !manifestInfo.Mode().IsRegular() || manifestInfo.Mode().Perm() != 0644 {
		t.Errorf("manifest mode under umask %s = %04o, want 0644", mask, manifestInfo.Mode().Perm())
	}
	for _, member := range manifest.Members {
		info, err := os.Lstat(filepath.Join(out, filepath.FromSlash(member.Path)))
		if err != nil {
			t.Fatal(err)
		}
		want := os.FileMode(0644)
		if member.Mode == "0755" {
			want = 0755
		}
		if !info.Mode().IsRegular() || info.Mode().Perm() != want || info.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 {
			t.Errorf("member %s mode under umask %s = %04o, want %04o", member.Path, mask, info.Mode().Perm(), want)
		}
	}
	err = filepath.WalkDir(out, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			info, err := os.Lstat(p)
			if err != nil {
				return err
			}
			if info.Mode().Perm() != 0755 || info.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 {
				t.Errorf("directory %s mode under umask %s = %04o, want 0755", p, mask, info.Mode().Perm())
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyRoot(out); err != nil {
		t.Errorf("verification under umask %s: %v", mask, err)
	}
	if _, err := Stage(request); err == nil {
		t.Error("existing output accepted")
	}
	if matches, _ := filepath.Glob(filepath.Join(filepath.Dir(out), ".bundle.tmp-*")); len(matches) != 0 {
		t.Fatalf("private tree leaked: %v", matches)
	}
}

func TestStageRejectsChangedLinkedAndForbiddenSources(t *testing.T) {
	repo, _ := filepath.Abs("../..")
	layoutBytes, err := os.ReadFile(filepath.Join(repo, "config", "bundle-layout-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	layout, err := DecodeLayout(layoutBytes)
	if err != nil {
		t.Fatal(err)
	}
	source := t.TempDir()
	for _, m := range layout.Members {
		dst := filepath.Join(source, filepath.FromSlash(m.SourcePath))
		if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(repo, filepath.FromSlash(m.SourcePath)))
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(dst, data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	copySourceTree(t, repo, source, "config/review-semantics-source")
	copySourceFile(t, repo, source, "config/review-semantics-baseline-797397a.json")
	release, binary := releaseBinary(t, repo)
	request := StageRequest{SourceRoot: source, LayoutPath: filepath.Join(repo, "config", "bundle-layout-v1.json"), BinaryPath: filepath.Join(t.TempDir(), "invalid"), OutputRoot: filepath.Join(t.TempDir(), "out"), Release: release}
	if err := os.WriteFile(request.BinaryPath, []byte("not-a-go-binary"), 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := Stage(request); err == nil {
		t.Fatal("invalid binary accepted")
	}
	request.BinaryPath = binary
	if _, err := Stage(request); err != nil {
		t.Fatalf("unmodified source failed: %v", err)
	}
	_ = os.RemoveAll(request.OutputRoot)
	first := layout.Members[0]
	p := filepath.Join(source, filepath.FromSlash(first.SourcePath))
	original, _ := os.ReadFile(filepath.Join(repo, filepath.FromSlash(first.SourcePath)))
	if err := os.WriteFile(p, []byte("changed"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Stage(request); err == nil {
		t.Fatal("changed source accepted")
	}
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(repo, filepath.FromSlash(first.SourcePath)), p); err != nil {
		t.Fatal(err)
	}
	if _, err := Stage(request); err == nil {
		t.Fatal("symlinked source accepted")
	}
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(p, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Stage(request); err == nil {
		t.Fatal("special source accepted")
	}
	_ = os.Remove(p)
	_ = os.WriteFile(p, original, 0644)
	data := []byte("/home/ian/.worktrees/private")
	if err := os.WriteFile(p, data, 0644); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	layout.Members[0].SourceByteLength = int64(len(data))
	layout.Members[0].SourceSHA256 = fmt.Sprintf("%x", sum)
	encoded, _ := json.Marshal(layout)
	custom := filepath.Join(t.TempDir(), "layout.json")
	_ = os.WriteFile(custom, encoded, 0644)
	request.LayoutPath = custom
	if _, err := Stage(request); err == nil || !strings.Contains(err.Error(), "forbidden") {
		t.Fatalf("forbidden result: %v", err)
	}
	other := filepath.Join(source, "linked")
	if err := os.Link(p, other); err != nil {
		t.Fatal(err)
	}
	if _, err := Stage(request); err == nil {
		t.Fatal("multiply-linked source accepted")
	}
}

func TestStageRejectsEveryForbiddenContentClass(t *testing.T) {
	repo, _ := filepath.Abs("../..")
	layoutBytes, err := os.ReadFile(filepath.Join(repo, "config", "bundle-layout-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	layout, err := DecodeLayout(layoutBytes)
	if err != nil {
		t.Fatal(err)
	}
	source := t.TempDir()
	for _, m := range layout.Members {
		dst := filepath.Join(source, filepath.FromSlash(m.SourcePath))
		if err = os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
			t.Fatal(err)
		}
		data, readErr := os.ReadFile(filepath.Join(repo, filepath.FromSlash(m.SourcePath)))
		if readErr != nil {
			t.Fatal(readErr)
		}
		if err = os.WriteFile(dst, data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	copySourceTree(t, repo, source, "config/review-semantics-source")
	copySourceFile(t, repo, source, "config/review-semantics-baseline-797397a.json")
	release, binary := releaseBinary(t, repo)
	first := layout.Members[0]

	for _, tc := range []struct {
		name       string
		sourcePath string
		bundlePath string
		data       []byte
	}{
		{name: "source control", bundlePath: "share/chorus-review/.git/config", data: []byte("reviewed")},
		{name: "planning evidence", bundlePath: "share/chorus-review/specs/plan.md", data: []byte("reviewed")},
		{name: "package tree", bundlePath: "share/chorus-review/vendor/module/file", data: []byte("reviewed")},
		{name: "laundered package source", sourcePath: "vendor/provider/file", bundlePath: "share/chorus-review/support/settings", data: []byte("reviewed")},
		{name: "credential path", bundlePath: "share/chorus-review/.aws/credentials", data: []byte("[default]\nregion=local\n")},
		{name: "credential bytes", bundlePath: "share/chorus-review/support/settings", data: []byte("OPENAI_API_KEY=acceptance-secret\n")},
		{name: "session", bundlePath: "share/chorus-review/sessions/default.json", data: []byte(`{"subject":"operator"}`)},
		{name: "session bytes", bundlePath: "share/chorus-review/support/settings", data: []byte(`{"session_token":"acceptance-secret"}`)},
		{name: "account", bundlePath: "share/chorus-review/accounts/default.json", data: []byte(`{"subject":"operator"}`)},
		{name: "account bytes", bundlePath: "share/chorus-review/support/settings", data: []byte(`{"account_id":"operator"}`)},
		{name: "model catalog path", bundlePath: "share/chorus-review/support/models.json", data: []byte(`{"entries":[]}`)},
		{name: "model catalog bytes", bundlePath: "share/chorus-review/support/inventory", data: []byte("model_catalog:\n  - id: provider-model\n")},
		{name: "fixture executable", bundlePath: "share/chorus-review/support/fixture", data: []byte("#!/bin/sh\nexit 0\n")},
		{name: "nested archive path", bundlePath: "share/chorus-review/support/release.tar", data: []byte("not an archive")},
		{name: "nested archive bytes", bundlePath: "share/chorus-review/support/release.data", data: []byte("PK\x03\x04archive")},
		{name: "nested ar archive bytes", bundlePath: "share/chorus-review/support/release.data", data: []byte("!<arch>\narchive")},
		{name: "nested cpio archive bytes", bundlePath: "share/chorus-review/support/release.data", data: []byte("070701archive")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sourcePath := tc.sourcePath
			if sourcePath == "" {
				sourcePath = first.SourcePath
			}
			fullSourcePath := filepath.Join(source, filepath.FromSlash(sourcePath))
			if err := os.MkdirAll(filepath.Dir(fullSourcePath), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(fullSourcePath, tc.data, 0644); err != nil {
				t.Fatal(err)
			}
			candidate := layout
			candidate.Members = append([]LayoutMember(nil), layout.Members...)
			sum := sha256.Sum256(tc.data)
			candidate.Members[0].SourcePath = sourcePath
			candidate.Members[0].SourceByteLength = int64(len(tc.data))
			candidate.Members[0].SourceSHA256 = fmt.Sprintf("%x", sum)
			candidate.Members[0].BundlePath = tc.bundlePath
			candidate.Members[0].Kind = "support"
			encoded, marshalErr := json.Marshal(candidate)
			if marshalErr != nil {
				t.Fatal(marshalErr)
			}
			custom := filepath.Join(t.TempDir(), "layout.json")
			if err := os.WriteFile(custom, encoded, 0644); err != nil {
				t.Fatal(err)
			}
			_, stageErr := Stage(StageRequest{SourceRoot: source, LayoutPath: custom, BinaryPath: binary, OutputRoot: filepath.Join(t.TempDir(), "out"), Release: release})
			if stageErr == nil || !strings.Contains(stageErr.Error(), "forbidden") {
				t.Fatalf("forbidden result: %v", stageErr)
			}
		})
	}
}

func TestForbiddenClassifierPreservesReviewedTextAssets(t *testing.T) {
	for _, tc := range []struct {
		name string
		kind string
		data []byte
	}{
		{name: "prompt prose", kind: "prompt", data: []byte("Models:\nReview their behavior.\n")},
		{name: "adapter script", kind: "adapter", data: []byte("#!/bin/sh\nexec reviewed-adapter\n")},
		{name: "extension script", kind: "extension", data: []byte("#!/usr/bin/env node\n")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if forbidden("share/chorus-review/runtime/reviewed", tc.data, tc.kind) {
				t.Fatal("reviewed text asset rejected")
			}
		})
	}
}

func TestStageRejectsGeneratedDriftBeforeCandidateCreation(t *testing.T) {
	repo, _ := filepath.Abs("../..")
	layoutBytes, err := os.ReadFile(filepath.Join(repo, "config", "bundle-layout-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	layout, err := DecodeLayout(layoutBytes)
	if err != nil {
		t.Fatal(err)
	}
	release, binary := releaseBinary(t, repo)

	for name, mutate := range map[string]func(*testing.T, string) string{
		"stale": func(t *testing.T, source string) string {
			path := filepath.Join(source, "packaging/assets/user-config-seed/profiles.yaml")
			if err := os.WriteFile(path, []byte("changed"), 0644); err != nil {
				t.Fatal(err)
			}
			return filepath.Join(repo, "config", "bundle-layout-v1.json")
		},
		"missing": func(t *testing.T, source string) string {
			if err := os.Remove(filepath.Join(source, "packaging/assets/managed-fixture/focuses.yaml")); err != nil {
				t.Fatal(err)
			}
			return filepath.Join(repo, "config", "bundle-layout-v1.json")
		},
		"missing seed template": func(t *testing.T, source string) string {
			if err := os.Remove(filepath.Join(source, "packaging/assets/user-config-seed/config-template.yaml")); err != nil {
				t.Fatal(err)
			}
			return filepath.Join(repo, "config", "bundle-layout-v1.json")
		},
		"extra": func(t *testing.T, source string) string {
			if err := os.WriteFile(filepath.Join(source, "packaging/assets/managed-fixture/extra.yaml"), []byte("extra"), 0644); err != nil {
				t.Fatal(err)
			}
			return filepath.Join(repo, "config", "bundle-layout-v1.json")
		},
		"relocated": func(t *testing.T, source string) string {
			old := filepath.Join(source, "packaging/assets/user-config-seed/prompts/persona-instruction-v1.1.0.md")
			if err := os.Rename(old, filepath.Join(filepath.Dir(old), "relocated.md")); err != nil {
				t.Fatal(err)
			}
			return filepath.Join(repo, "config", "bundle-layout-v1.json")
		},
		"reclassified": func(t *testing.T, _ string) string {
			candidate := layout
			candidate.Members = append([]LayoutMember{}, layout.Members...)
			for index := range candidate.Members {
				if candidate.Members[index].BundlePath == "share/chorus-review/config/user-config-seed/profiles.yaml" {
					candidate.Members[index].Kind = "support"
				}
			}
			data, err := json.Marshal(candidate)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "layout.json")
			if err := os.WriteFile(path, data, 0644); err != nil {
				t.Fatal(err)
			}
			return path
		},
		"cross-custody source swap": func(t *testing.T, _ string) string {
			candidate := layout
			candidate.Members = append([]LayoutMember{}, layout.Members...)
			seed, managed := -1, -1
			for index := range candidate.Members {
				switch candidate.Members[index].BundlePath {
				case "share/chorus-review/config/user-config-seed/profiles.yaml":
					seed = index
				case "share/chorus-review/config/managed-fixture/profiles.yaml":
					managed = index
				}
			}
			candidate.Members[seed].SourcePath, candidate.Members[managed].SourcePath = candidate.Members[managed].SourcePath, candidate.Members[seed].SourcePath
			candidate.Members[seed].SourceByteLength, candidate.Members[managed].SourceByteLength = candidate.Members[managed].SourceByteLength, candidate.Members[seed].SourceByteLength
			candidate.Members[seed].SourceSHA256, candidate.Members[managed].SourceSHA256 = candidate.Members[managed].SourceSHA256, candidate.Members[seed].SourceSHA256
			data, err := json.Marshal(candidate)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "layout.json")
			if err := os.WriteFile(path, data, 0644); err != nil {
				t.Fatal(err)
			}
			return path
		},
		"wrong generated custody base": func(t *testing.T, _ string) string {
			candidate := layout
			candidate.Members = append([]LayoutMember{}, layout.Members...)
			for index := range candidate.Members {
				if candidate.Members[index].BundlePath == "share/chorus-review/prompts/managed-fixture/plan-review-aria-v1.1.0.md" {
					candidate.Members[index].BundlePath = "share/chorus-review/config/managed-fixture/prompts/plan-review-aria-v1.1.0.md"
				}
			}
			data, err := json.Marshal(candidate)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "layout.json")
			if err := os.WriteFile(path, data, 0644); err != nil {
				t.Fatal(err)
			}
			return path
		},
		"self-authorized prompt drift": func(t *testing.T, source string) string {
			canonical := "config/review-semantics-source/prompts/plan-review-aria-v1.1.0.md"
			editable := "packaging/assets/user-config-seed/prompts/plan-review-aria-v1.1.0.md"
			managed := "packaging/assets/managed-fixture/prompts/plan-review-aria-v1.1.0.md"
			original, err := os.ReadFile(filepath.Join(source, canonical))
			if err != nil {
				t.Fatal(err)
			}
			changed := append(append([]byte{}, original...), []byte("unauthorized drift\n")...)
			for _, relative := range []string{canonical, editable, managed} {
				if err := os.WriteFile(filepath.Join(source, relative), changed, 0644); err != nil {
					t.Fatal(err)
				}
			}
			oldDigest, newDigest := sha256.Sum256(original), sha256.Sum256(changed)
			baselinePath := filepath.Join(source, "config/review-semantics-baseline-797397a.json")
			baseline, err := os.ReadFile(baselinePath)
			if err != nil {
				t.Fatal(err)
			}
			baseline = bytes.Replace(baseline, []byte(fmt.Sprintf("%x", oldDigest)), []byte(fmt.Sprintf("%x", newDigest)), 1)
			if err := os.WriteFile(baselinePath, baseline, 0644); err != nil {
				t.Fatal(err)
			}
			candidate := layout
			candidate.Members = append([]LayoutMember{}, layout.Members...)
			for index := range candidate.Members {
				if candidate.Members[index].SourcePath == editable || candidate.Members[index].SourcePath == managed {
					candidate.Members[index].SourceByteLength = int64(len(changed))
					candidate.Members[index].SourceSHA256 = fmt.Sprintf("%x", newDigest)
				}
			}
			data, err := json.Marshal(candidate)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "layout.json")
			if err := os.WriteFile(path, data, 0644); err != nil {
				t.Fatal(err)
			}
			return path
		},
	} {
		t.Run(name, func(t *testing.T) {
			source := t.TempDir()
			for _, member := range layout.Members {
				copySourceFile(t, repo, source, member.SourcePath)
			}
			copySourceTree(t, repo, source, "config/review-semantics-source")
			copySourceFile(t, repo, source, "config/review-semantics-baseline-797397a.json")
			layoutPath := mutate(t, source)
			output := filepath.Join(t.TempDir(), "candidate")
			if _, err := Stage(StageRequest{SourceRoot: source, LayoutPath: layoutPath, BinaryPath: binary, OutputRoot: output, Release: release}); err == nil {
				t.Fatal("generated mutation accepted")
			}
			if _, err := os.Lstat(output); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("candidate exists after generated rejection: %v", err)
			}
			matches, err := filepath.Glob(filepath.Join(filepath.Dir(output), ".candidate.tmp-*"))
			if err != nil || len(matches) != 0 {
				t.Fatalf("private candidate leaked: %v %v", matches, err)
			}
		})
	}
}

func copySourceTree(t *testing.T, repo, destination, relativeRoot string) {
	t.Helper()
	root := filepath.Join(repo, filepath.FromSlash(relativeRoot))
	err := filepath.WalkDir(root, func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		relative, err := filepath.Rel(repo, name)
		if err != nil {
			return err
		}
		copySourceFile(t, repo, destination, filepath.ToSlash(relative))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func copySourceFile(t *testing.T, repo, destination, relative string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(repo, filepath.FromSlash(relative)))
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(destination, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, data, 0644); err != nil {
		t.Fatal(err)
	}
}

func releaseBinary(t *testing.T, repo string) (buildinfo.Identity, string) {
	t.Helper()
	commit := strings.TrimSpace(runOutput(t, repo, "git", "rev-parse", "HEAD"))
	release := buildinfo.Identity{Version: "v0.0.0-stage-test", Commit: commit, OperatingSystem: runtime.GOOS, Architecture: runtime.GOARCH}
	binary := filepath.Join(t.TempDir(), "chorus-review")
	run(t, repo, "go", "build", "-buildvcs=false", "-trimpath", "-ldflags", fmt.Sprintf("-X github.com/wikey/chorus-review/internal/buildinfo.version=%s -X github.com/wikey/chorus-review/internal/buildinfo.commit=%s", release.Version, release.Commit), "-o", binary, "./cmd/chorus-review")
	return release, binary
}

func treeSnapshot(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		info, err := os.Lstat(p)
		if err != nil {
			return err
		}
		if rel != "." {
			if info.Mode().IsRegular() {
				data, _ := os.ReadFile(p)
				sum := sha256.Sum256(data)
				out = append(out, fmt.Sprintf("%s %04o %d %x", filepath.ToSlash(rel), info.Mode().Perm(), info.Size(), sum))
			} else {
				out = append(out, fmt.Sprintf("%s %04o dir", filepath.ToSlash(rel), info.Mode().Perm()))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(out)
	return out
}
func run(t *testing.T, dir, name string, args ...string) {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v\n%s", name, err, data)
	}
}
func runOutput(t *testing.T, dir, name string, args ...string) string {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	data, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
