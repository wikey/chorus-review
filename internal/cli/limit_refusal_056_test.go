//go:build linux

package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/bundle"
)

// Add an unused second client containing the range fault. The selected first
// client remains valid so the public diagnostic must identify the right entry.
func invalidUnusedClient056(t *testing.T, raw []byte, ref, timeout, grace string) []byte {
	t.Helper()
	parts := strings.SplitN(string(raw), "aliases:\n", 2)
	if len(parts) != 2 {
		t.Fatal("missing aliases")
	}
	prefix := "catalog_version: 4\nclients:\n"
	if !strings.HasPrefix(parts[0], prefix) {
		t.Fatal("unexpected client fixture")
	}
	client := strings.TrimPrefix(parts[0], prefix)
	second := strings.Replace(client, "client_ref: "+ref, "client_ref: sensitive-client-canary", 1)
	second = strings.Replace(second, "timeout_ms: "+timeout, "timeout_ms: 3600001", 1)
	second = strings.Replace(second, "term_grace_ms: "+grace, "term_grace_ms: -1", 1)
	if second == client || !strings.Contains(second, "timeout_ms: 3600001") || !strings.Contains(second, "term_grace_ms: -1") || !strings.Contains(second, "sensitive-client-canary") {
		t.Fatal("invalid client fixture")
	}
	return []byte(parts[0] + second + "aliases:\n" + parts[1])
}

// Stage a fully verified private bundle from a controlled source overlay. The
// fixture limit is changed before staging and its layout digest is recalculated.
func activate056FixtureBundle(t *testing.T, invalid bool) {
	t.Helper()
	source := cliProductPath(t, ".")
	overlay := t.TempDir()
	if err := os.Mkdir(filepath.Join(overlay, "docs"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, top := range []string{
		"COPYRIGHTS", "LICENSE", "config", "executors", "packaging", "schemas",
		"docs/release-guide.md", "docs/agent-operating-instructions.md",
	} {
		err := filepath.WalkDir(filepath.Join(source, top), func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			rel, err := filepath.Rel(source, path)
			if err != nil {
				return err
			}
			dst := filepath.Join(overlay, rel)
			if entry.IsDir() {
				return os.MkdirAll(dst, 0700)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			return os.WriteFile(dst, data, 0600)
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	layoutPath := filepath.Join(overlay, "config/bundle-layout-v1.json")
	layoutBytes, err := os.ReadFile(layoutPath)
	if err != nil {
		t.Fatal(err)
	}
	layout, err := bundle.DecodeLayout(layoutBytes)
	if err != nil {
		t.Fatal(err)
	}
	if invalid {
		path := filepath.Join(overlay, "packaging/assets/fixture-target-catalog.yaml")
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		changed := invalidUnusedClient056(t, raw, "managed-fixture-client", "120000", "1000")
		if err := os.WriteFile(path, changed, 0600); err != nil {
			t.Fatal(err)
		}
		digest := sha256.Sum256(changed)
		found := false
		for i := range layout.Members {
			if layout.Members[i].SourcePath == "packaging/assets/fixture-target-catalog.yaml" {
				layout.Members[i].SourceByteLength = int64(len(changed))
				layout.Members[i].SourceSHA256 = fmt.Sprintf("%x", digest)
				found = true
			}
		}
		if !found {
			t.Fatal("fixture layout entry missing")
		}
		layoutBytes, err = json.MarshalIndent(layout, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(layoutPath, append(layoutBytes, '\n'), 0600); err != nil {
			t.Fatal(err)
		}
	}
	release, binary := cliReleaseBinary(t)
	root := filepath.Join(t.TempDir(), "bundle")
	if _, err := bundle.Stage(bundle.StageRequest{SourceRoot: overlay, LayoutPath: layoutPath, BinaryPath: binary, OutputRoot: root, Release: release}); err != nil {
		t.Fatal(err)
	}
	if _, err := bundle.VerifyRoot(root); err != nil {
		t.Fatal(err)
	}
	prior := executablePath
	executablePath = func() (string, error) { return filepath.Join(root, "bin", "chorus-review"), nil }
	t.Cleanup(func() { executablePath = prior })
}

// The trace starts before setup, but only syscalls following the invocation
// marker count. The valid case establishes that the observation is sensitive.
func Test056LimitRefusalBeforeEffects(t *testing.T) {
	if mode := os.Getenv("CHORUS_056_TRACE_MODE"); mode != "" {
		root := os.Getenv("CHORUS_056_TRACE_ROOT")
		if strings.HasPrefix(mode, "packaged-") {
			activate056FixtureBundle(t, mode == "packaged-invalid")
			review := writeManagedFixtureReviewBundle(t, root)
			installUserConfig(t, root, directCatalogYAML("/forbidden/external-client", []string{"generalist-primary"}))
			if err := os.WriteFile(filepath.Join(root, "client-path"), []byte("/forbidden/external-client"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, "invocation-marker"), []byte("begin"), 0600); err != nil {
				t.Fatal(err)
			}
			var stdout, stderr bytes.Buffer
			code := Run(context.Background(), []string{"sing", "--profile", "aria-fixture", "--focus", "design-review-fixture", "--review-bundle", review, "--catalog", "fixture"}, &stdout, &stderr)
			if mode == "packaged-valid" {
				if code != 0 {
					t.Fatalf("fixture control: code=%d stdout=%s stderr=%s", code, &stdout, &stderr)
				}
				var result struct {
					Run string `json:"run"`
				}
				if err := json.Unmarshal(stdout.Bytes(), &result); err != nil || result.Run == "" {
					t.Fatalf("fixture result: %s %v", &stdout, err)
				}
				assertManagedFixtureAttempts(t, result.Run)
			}
			if mode == "packaged-invalid" && (code == 0 || !strings.Contains(stderr.String(), "client entry 2: timeout_ms is 3600001; supported range is 1–3600000 ms | client entry 2: term_grace_ms is -1; supported range is 0–30000 ms") || strings.Contains(stderr.String(), "sensitive-client-canary")) {
				t.Fatalf("fixture refusal: code=%d stderr=%s", code, &stderr)
			}
			return
		}
		args := fixtureArgs(t, root, "")
		catalogPath := filepath.Join(cliFixtureConfigRoot(root), "target-catalog.yaml")
		raw, err := os.ReadFile(catalogPath)
		if err != nil {
			t.Fatal(err)
		}
		var originalClient string
		for _, line := range strings.Split(string(raw), "\n") {
			if strings.Contains(line, "client_executable_path:") {
				originalClient = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "client_executable_path:"))
			}
		}
		if originalClient == "" || strings.ContainsAny(originalClient+root, "'\n") {
			t.Fatal("invalid fixture path")
		}
		// This credential-neutral canary is read by the controlled client only
		// after launch. Its valid control proves the trace can see the read.
		credential := filepath.Join(root, "fake-credential")
		if err := os.WriteFile(credential, []byte("fixture-canary\n"), 0600); err != nil {
			t.Fatal(err)
		}
		client := filepath.Join(root, "controlled-client")
		script := fmt.Sprintf("#!/bin/sh\nIFS= read -r ignored < '%s'\nexec '%s' \"$@\"\n", credential, originalClient)
		if err := os.WriteFile(client, []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
		raw = bytes.Replace(raw, []byte("client_executable_path: "+originalClient), []byte("client_executable_path: "+client), 1)
		if err := os.WriteFile(filepath.Join(root, "client-path"), []byte(client), 0600); err != nil {
			t.Fatal(err)
		}
		if mode != "valid" {
			var changed []byte
			if mode == "invalid" || mode == "mixed" {
				changed = invalidUnusedClient056(t, raw, "controlled", "20000", "200")
				if mode == "mixed" {
					changed = bytes.Replace(changed, []byte("term_grace_ms: -1"), []byte("term_grace_ms: -99999999999999999999"), 1)
				}
			} else {
				changed = []byte(strings.Replace(string(raw), "timeout_ms: 20000", "timeout_ms: not-a-number", 1))
			}
			if bytes.Equal(changed, raw) || !bytes.Contains(changed, []byte("client_executable_path: "+client)) {
				t.Fatal("refusal control does not name the traced executable or limit")
			}
			raw = changed
		}
		if err := os.WriteFile(catalogPath, raw, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "invocation-marker"), []byte("begin"), 0600); err != nil {
			t.Fatal(err)
		}
		var stdout, stderr bytes.Buffer
		code := Run(context.Background(), append([]string{"sing"}, args...), &stdout, &stderr)
		if mode == "valid" {
			if code != 0 {
				t.Fatalf("valid control: code=%d stdout=%s stderr=%s", code, &stdout, &stderr)
			}
		} else {
			if code == 0 {
				t.Fatal("invalid input was admitted")
			}
			text := stderr.String()
			if mode == "invalid" && (!strings.Contains(text, "client entry 2: timeout_ms is 3600001; supported range is 1–3600000 ms | client entry 2: term_grace_ms is -1; supported range is 0–30000 ms") || strings.Contains(text, "sensitive-client-canary")) {
				t.Fatalf("unsafe or missing range detail: %s", text)
			}
			if mode == "mixed" && (!strings.Contains(text, "client entry 2: timeout_ms is 3600001; supported range is 1–3600000 ms | other numeric limits could not be represented") || strings.Contains(text, "-99999999999999999999") || strings.Contains(text, "sensitive-client-canary")) {
				t.Fatalf("incorrect mixed-fault detail: %s", text)
			}
			if mode == "generic" && (!strings.Contains(text, "target catalog is malformed or incompatible") || strings.Contains(text, "not-a-number")) {
				t.Fatalf("incorrect generic detail: %s", text)
			}
		}
		return
	}
	if os.Getenv("CHORUS_SC006_OUTER_TRACE") == "1" {
		t.Skip("the offline gate runs the limit refusal witness in its independently traced phase")
	}
	strace, err := exec.LookPath("strace")
	if err != nil {
		t.Fatal("strace required for attempted-effect witness:", err)
	}
	for _, mode := range []string{"invalid", "mixed", "generic", "valid", "packaged-invalid", "packaged-valid"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			tracePath := filepath.Join(t.TempDir(), "trace")
			testBinary := os.Args[0]
			if mode == "packaged-invalid" {
				// The executable pins the exact embedded layout. Rebuild this test
				// binary with the same private altered layout used by staging.
				source := cliProductPath(t, ".")
				layoutRaw, err := os.ReadFile(filepath.Join(source, "config/bundle-layout-v1.json"))
				if err != nil {
					t.Fatal(err)
				}
				layout, err := bundle.DecodeLayout(layoutRaw)
				if err != nil {
					t.Fatal(err)
				}
				fixture, err := os.ReadFile(filepath.Join(source, "packaging/assets/fixture-target-catalog.yaml"))
				if err != nil {
					t.Fatal(err)
				}
				fixture = invalidUnusedClient056(t, fixture, "managed-fixture-client", "120000", "1000")
				digest := sha256.Sum256(fixture)
				for i := range layout.Members {
					if layout.Members[i].SourcePath == "packaging/assets/fixture-target-catalog.yaml" {
						layout.Members[i].SourceByteLength = int64(len(fixture))
						layout.Members[i].SourceSHA256 = fmt.Sprintf("%x", digest)
					}
				}
				changed, err := json.MarshalIndent(layout, "", "  ")
				if err != nil {
					t.Fatal(err)
				}
				layoutFile := filepath.Join(root, "altered-layout.json")
				if err := os.WriteFile(layoutFile, append(changed, '\n'), 0600); err != nil {
					t.Fatal(err)
				}
				mapBytes, err := json.Marshal(map[string]any{"Replace": map[string]string{filepath.Join(source, "config/bundle-layout-v1.json"): layoutFile}})
				if err != nil {
					t.Fatal(err)
				}
				mapFile := filepath.Join(root, "go-overlay.json")
				if err := os.WriteFile(mapFile, mapBytes, 0600); err != nil {
					t.Fatal(err)
				}
				testBinary = filepath.Join(root, "cli-test")
				build := exec.Command("go", "test", "-p", "1", "-c", "-overlay", mapFile, "-o", testBinary, ".")
				if output, err := build.CombinedOutput(); err != nil {
					t.Fatalf("build integrity-valid test binary: %v\n%s", err, output)
				}
			}
			cmd := exec.Command(strace, "-f", "-qq", "-s", "4096", "-e", "trace=open,openat,openat2,stat,newfstatat,statx,access,faccessat,faccessat2,execve,mkdir,mkdirat,rename,renameat,renameat2,unlink,unlinkat", "-o", tracePath, testBinary, "-test.run=^Test056LimitRefusalBeforeEffects$", "-test.count=1")
			cmd.Env = append(os.Environ(), "CHORUS_056_TRACE_MODE="+mode, "CHORUS_056_TRACE_ROOT="+root)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("traced child: %v\n%s", err, out)
			}
			trace, err := os.ReadFile(tracePath)
			if err != nil {
				t.Fatal(err)
			}
			marker := []byte(filepath.Join(root, "invocation-marker"))
			i := bytes.LastIndex(trace, marker)
			if i < 0 {
				t.Fatal("trace marker missing")
			}
			lineEnd := bytes.IndexByte(trace[i:], '\n')
			if lineEnd < 0 {
				t.Fatal("incomplete trace marker")
			}
			after := string(trace[i+lineEnd+1:])
			client, err := os.ReadFile(filepath.Join(root, "client-path"))
			if err != nil {
				t.Fatal(err)
			}
			clientSeen, clientGate, clientExec, storageSeen, storageWrite, canaryRead := false, false, false, false, false, false
			for _, line := range strings.Split(after, "\n") {
				if strings.Contains(line, filepath.Join(root, "fake-credential")) && traceOpenLine(line) {
					canaryRead = true
				}
				if strings.Contains(line, string(client)) {
					clientSeen = true
					clientGate = clientGate || strings.Contains(line, "stat(") || strings.Contains(line, "statat(") || strings.Contains(line, "statx(") || strings.Contains(line, "access(")
					clientExec = clientExec || strings.Contains(line, "execve(")
				}
				if strings.Contains(line, filepath.Join(root, "storage")) {
					storageSeen = true
					storageWrite = storageWrite || strings.Contains(line, "mkdir(") || strings.Contains(line, "mkdirat(") || strings.Contains(line, "O_CREAT") || strings.Contains(line, "O_WRONLY") || strings.Contains(line, "O_RDWR")
				}
			}
			if mode == "valid" && (!clientGate || !clientExec || !storageWrite || !canaryRead) {
				t.Fatalf("observer insensitive: gate=%v exec=%v storage-write=%v canary-read=%v", clientGate, clientExec, storageWrite, canaryRead)
			}
			if mode == "packaged-valid" && !storageWrite {
				t.Fatal("packaged fixture control did not attempt a storage write")
			}
			if mode != "valid" && mode != "packaged-valid" && (clientSeen || storageSeen || canaryRead) {
				t.Fatalf("refusal attempted client, storage or canary effect: client=%v storage=%v canary=%v", clientSeen, storageSeen, canaryRead)
			}
		})
	}
}
