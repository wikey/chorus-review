package bundle

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestVerifyRootDifferenceMatrixAndReadOnlyResult(t *testing.T) {
	repo, _ := filepath.Abs("../..")
	release, binary := releaseBinary(t, repo)
	stage := func(t *testing.T) string {
		t.Helper()
		root := filepath.Join(t.TempDir(), "bundle")
		if _, err := Stage(StageRequest{SourceRoot: repo, LayoutPath: filepath.Join(repo, "config", "bundle-layout-v1.json"), BinaryPath: binary, OutputRoot: root, Release: release}); err != nil {
			t.Fatal(err)
		}
		return root
	}
	root := stage(t)
	before := treeSnapshot(t, root)
	result, err := VerifyRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	after := treeSnapshot(t, root)
	if fmt.Sprint(before) != fmt.Sprint(after) {
		t.Fatal("verification mutated tree")
	}
	if result.SchemaVersion != VerificationSchemaV1 || result.Outcome != "verified" || result.MemberCount != 236 || result.BundleRoot != root {
		t.Fatalf("unexpected result: %#v", result)
	}
	cases := map[string]struct {
		mutate func(*testing.T, string)
		class  string
	}{
		"missing": {func(t *testing.T, r string) { _ = os.Remove(filepath.Join(r, "LICENSE")) }, "missing"},
		"extra":   {func(t *testing.T, r string) { _ = os.WriteFile(filepath.Join(r, "extra"), []byte("x"), 0644) }, "extra"},
		"type": {func(t *testing.T, r string) {
			p := filepath.Join(r, "LICENSE")
			_ = os.Remove(p)
			_ = os.Mkdir(p, 0755)
		}, "type"},
		"symlink": {func(t *testing.T, r string) {
			p := filepath.Join(r, "LICENSE")
			_ = os.Remove(p)
			_ = os.Symlink("COPYRIGHTS", p)
		}, "type"},
		"special": {func(t *testing.T, r string) {
			p := filepath.Join(r, "LICENSE")
			_ = os.Remove(p)
			_ = syscall.Mkfifo(p, 0644)
		}, "type"},
		"link": {func(t *testing.T, r string) {
			_ = os.Link(filepath.Join(r, "LICENSE"), filepath.Join(t.TempDir(), "outside"))
		}, "link"},
		"manifest link": {func(t *testing.T, r string) {
			_ = os.Link(filepath.Join(r, "bundle-manifest.json"), filepath.Join(t.TempDir(), "manifest"))
		}, "link"},
		"mode":           {func(t *testing.T, r string) { _ = os.Chmod(filepath.Join(r, "LICENSE"), 0600) }, "mode"},
		"manifest mode":  {func(t *testing.T, r string) { _ = os.Chmod(filepath.Join(r, "bundle-manifest.json"), 0600) }, "mode"},
		"directory mode": {func(t *testing.T, r string) { _ = os.Chmod(filepath.Join(r, "share"), 0700) }, "mode"},
		"root mode":      {func(t *testing.T, r string) { _ = os.Chmod(r, 0700) }, "mode"},
		"size":           {func(t *testing.T, r string) { _ = os.WriteFile(filepath.Join(r, "LICENSE"), []byte("short"), 0644) }, "size"},
		"digest": {func(t *testing.T, r string) {
			p := filepath.Join(r, "LICENSE")
			b, _ := os.ReadFile(p)
			b[0] ^= 1
			_ = os.WriteFile(p, b, 0644)
		}, "digest"},
		"profile capacity digest": {func(t *testing.T, r string) {
			p := filepath.Join(r, "share/chorus-review/config/managed-fixture/profiles.yaml")
			original, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			changed := bytes.Replace(original, []byte("max_parallel_calls: 9"), []byte("max_parallel_calls: 8"), 1)
			if bytes.Equal(original, changed) {
				t.Fatal("packaged capacity mutation did not change fixture bytes")
			}
			if err := os.WriteFile(p, changed, 0644); err != nil {
				t.Fatal(err)
			}
		}, "digest"},
		"empty directory": {func(t *testing.T, r string) { _ = os.Mkdir(filepath.Join(r, "empty"), 0755) }, "extra"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			r := stage(t)
			tc.mutate(t, r)
			failure := verifyFailure(t, r)
			if len(failure.Differences) == 0 || failure.Differences[0].Class != tc.class {
				t.Fatalf("failure=%#v", failure)
			}
		})
	}
	t.Run("renamed binary retains missing and extra", func(t *testing.T) {
		r := stage(t)
		_ = os.Rename(filepath.Join(r, "bin", "chorus-review"), filepath.Join(r, "bin", "renamed"))
		failure := verifyFailure(t, r)
		if failure.Differences[0].Class != "missing" || failure.Differences[0].Path != "bin/chorus-review" {
			t.Fatalf("failure=%#v", failure)
		}
		found := false
		for _, d := range failure.Differences {
			found = found || (d.Class == "extra" && d.Path == "bin/renamed")
		}
		if !found {
			t.Fatal("renamed binary extra fact missing")
		}
	})
	t.Run("malformed manifest", func(t *testing.T) {
		r := stage(t)
		_ = os.WriteFile(filepath.Join(r, "bundle-manifest.json"), []byte("{}\n{}\n"), 0644)
		failure := verifyFailure(t, r)
		if failure.Code != "bundle_manifest_invalid" {
			t.Fatalf("failure=%#v", failure)
		}
	})
	t.Run("self-consistent truncated manifest and tree", func(t *testing.T) {
		r := stage(t)
		p := filepath.Join(r, "bundle-manifest.json")
		data, _ := os.ReadFile(p)
		manifest, _ := DecodeManifest(data)
		group := manifest.InstalledAssets.RunnerContracts.Members
		removed := group[len(group)-1]
		manifest.InstalledAssets.RunnerContracts.Members = group[:len(group)-1]
		for index, member := range manifest.Members {
			if member.Path == removed {
				manifest.Members = append(manifest.Members[:index], manifest.Members[index+1:]...)
				break
			}
		}
		_ = os.Remove(filepath.Join(r, filepath.FromSlash(removed)))
		data, _ = json.MarshalIndent(manifest, "", "  ")
		_ = os.WriteFile(p, append(data, '\n'), 0644)
		failure := verifyFailure(t, r)
		if failure.Code != "bundle_manifest_invalid" {
			t.Fatalf("failure=%#v", failure)
		}
	})
	t.Run("escaping manifest path", func(t *testing.T) {
		r := stage(t)
		p := filepath.Join(r, "bundle-manifest.json")
		data, _ := os.ReadFile(p)
		manifest, _ := DecodeManifest(data)
		manifest.Members[0].Path = "../escape"
		data, _ = json.Marshal(manifest)
		_ = os.WriteFile(p, append(data, '\n'), 0644)
		failure := verifyFailure(t, r)
		if failure.Code != "bundle_manifest_invalid" {
			t.Fatalf("failure=%#v", failure)
		}
	})
	t.Run("identity", func(t *testing.T) {
		r := stage(t)
		p := filepath.Join(r, "bundle-manifest.json")
		data, _ := os.ReadFile(p)
		manifest, _ := DecodeManifest(data)
		manifest.Release.Version = "v-other"
		data, _ = json.MarshalIndent(manifest, "", "  ")
		_ = os.WriteFile(p, append(data, '\n'), 0644)
		failure := verifyFailure(t, r)
		if failure.Code != "bundle_identity_mismatch" {
			t.Fatalf("failure=%#v", failure)
		}
	})
}

func TestVerifyBundleCLIPhysicalSelfAndOtherRoot(t *testing.T) {
	repo, _ := filepath.Abs("../..")
	release, binary := releaseBinary(t, repo)
	stage := func() string {
		root := filepath.Join(t.TempDir(), "bundle")
		if _, err := Stage(StageRequest{SourceRoot: repo, LayoutPath: filepath.Join(repo, "config", "bundle-layout-v1.json"), BinaryPath: binary, OutputRoot: root, Release: release}); err != nil {
			t.Fatal(err)
		}
		return root
	}
	a, b := stage(), stage()
	executable := filepath.Join(a, "bin", "chorus-review")
	for name, args := range map[string][]string{"self": {"verify-bundle"}, "other": {"verify-bundle", "--bundle-root", b}} {
		t.Run(name, func(t *testing.T) {
			stdout, stderr, status := runBinary(executable, args...)
			if status != 0 || len(stderr) != 0 || !bytes.HasSuffix(stdout, []byte("\n")) || !bytes.HasPrefix(stdout, []byte(`{"schema_version":"chorus-review.bundle-verification.v1","outcome":"verified","bundle_root":`)) {
				t.Fatalf("status=%d stdout=%s stderr=%s", status, stdout, stderr)
			}
			var value map[string]any
			if json.Unmarshal(stdout, &value) != nil || value["schema_version"] != VerificationSchemaV1 || value["schema"] != nil {
				t.Fatalf("result=%s", stdout)
			}
		})
	}
	link := filepath.Join(t.TempDir(), "launcher")
	if err := os.Symlink(executable, link); err != nil {
		t.Fatal(err)
	}
	if _, _, status := runBinary(link, "verify-bundle"); status != 0 {
		t.Fatal("symlink launcher did not use physical root")
	}
	_ = os.WriteFile(filepath.Join(b, "extra"), []byte("x"), 0644)
	stdout, _, status := runBinary(executable, "verify-bundle", "--bundle-root", b)
	if status != 1 || len(stdout) != 0 {
		t.Fatalf("failure status=%d stdout=%s", status, stdout)
	}
	outside := filepath.Join(t.TempDir(), "chorus-review")
	data, _ := os.ReadFile(executable)
	_ = os.WriteFile(outside, data, 0755)
	stdout, stderr, status := runBinary(outside, "verify-bundle")
	if status != 1 || len(stdout) != 0 || !bytes.Contains(stderr, []byte("bundle_root_discovery_failed")) {
		t.Fatalf("status=%d stdout=%s stderr=%s", status, stdout, stderr)
	}
}

func verifyFailure(t *testing.T, root string) *VerificationError {
	t.Helper()
	_, err := VerifyRoot(root)
	var failure *VerificationError
	if !errors.As(err, &failure) {
		t.Fatalf("unexpected error: %v", err)
	}
	return failure
}
func runBinary(path string, args ...string) ([]byte, []byte, int) {
	cmd := exec.Command(path, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	status := 0
	if err != nil {
		status = err.(*exec.ExitError).ExitCode()
	}
	return stdout.Bytes(), stderr.Bytes(), status
}

func TestVerifyConcurrentMemberMutationRemainsBounded(t *testing.T) {
	repo, _ := filepath.Abs("../..")
	release, binary := releaseBinary(t, repo)
	root := filepath.Join(t.TempDir(), "bundle")
	if _, err := Stage(StageRequest{SourceRoot: repo, LayoutPath: filepath.Join(repo, "config", "bundle-layout-v1.json"), BinaryPath: binary, OutputRoot: root, Release: release}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "LICENSE")
	original, _ := os.ReadFile(path)
	changed := append([]byte{}, original...)
	changed[0] ^= 1
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 40; i++ {
			_ = os.WriteFile(path, changed, 0644)
			_ = os.WriteFile(path, original, 0644)
		}
	}()
	for i := 0; i < 40; i++ {
		result, err := VerifyRoot(root)
		if err == nil && result.SchemaVersion != VerificationSchemaV1 {
			t.Fatalf("invalid success: %#v", result)
		}
	}
	<-done
}

func TestDiscoverBundleRoot(t *testing.T) {
	root := t.TempDir()
	_ = os.Mkdir(filepath.Join(root, "bin"), 0755)
	target := filepath.Join(root, "bin", "chorus-review")
	_ = os.WriteFile(target, []byte("x"), 0755)
	link := filepath.Join(t.TempDir(), "link")
	_ = os.Symlink(target, link)
	got, physical, err := DiscoverBundleRoot(link)
	if err != nil || got != root || physical != target {
		t.Fatalf("root=%q physical=%q err=%v", got, physical, err)
	}
	_, _, err = DiscoverBundleRoot(filepath.Join(root, "elsewhere"))
	if err == nil || !strings.Contains(err.Error(), "bundle_root_discovery_failed") {
		t.Fatalf("err=%v", err)
	}
}
