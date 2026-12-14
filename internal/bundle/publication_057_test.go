package bundle

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/buildinfo"
)

func TestStagePublication057(t *testing.T) {
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	binary := filepath.Join(root, "inert-binary")
	source := filepath.Join(root, "main.go")
	id := buildinfo.Identity{Version: "v0.0.0-stage-fixture-057", Commit: strings.Repeat("b", 40), OperatingSystem: runtime.GOOS, Architecture: runtime.GOARCH}
	// Verify the complete staged bundle without building or running the real
	// CLI. The binary is inspected as bytes only.
	body := fmt.Sprintf("package main\nimport \"fmt\"\nfunc main(){fmt.Println(%q)}\n", id.Version+" "+id.Commit)
	if err := os.WriteFile(source, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, "go", "build", "-buildvcs=false", "-trimpath", "-o", binary, source)
	command.Dir = root
	command.Env = append(os.Environ(), "CGO_ENABLED=0", "GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local")
	if out, err := command.CombinedOutput(); err != nil {
		t.Fatalf("build inert bundle member: %v: %s", err, out)
	}
	cut := errors.New("staging cut")
	for _, tc := range []string{"publish", "incumbent", "dir_sync", "success"} {
		t.Run(tc, func(t *testing.T) {
			out := filepath.Join(root, tc)
			var original os.FileInfo
			req := StageRequest{SourceRoot: repo, LayoutPath: filepath.Join(repo, "config", "bundle-layout-v1.json"), BinaryPath: binary, OutputRoot: out, Release: id}
			result, err := stage(req, func(point string) error {
				if point == "publish" && tc == "incumbent" {
					if err := os.Mkdir(out, 0700); err != nil {
						return err
					}
					original, err = os.Stat(out)
					return err
				}
				if tc == point {
					return cut
				}
				return nil
			})
			switch tc {
			case "publish":
				if !errors.Is(err, cut) || errors.Is(err, ErrStageVisible) || result.Outcome != "" {
					t.Fatalf("before-publication failure misclassified: %+v, %v", result, err)
				}
				if _, err := os.Lstat(out); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("new bundle became visible: %v", err)
				}
			case "incumbent":
				if !errors.Is(err, os.ErrExist) || original == nil || errors.Is(err, ErrStageVisible) {
					t.Fatalf("empty directory not treated as a protected incumbent: %v", err)
				}
				info, statErr := os.Stat(out)
				entries, listErr := os.ReadDir(out)
				if statErr != nil || !os.SameFile(original, info) || info.Mode().Perm() != 0700 || listErr != nil || len(entries) != 0 {
					t.Fatalf("incumbent changed: %v, %v, %v", statErr, entries, listErr)
				}
			case "dir_sync", "success":
				if tc == "dir_sync" {
					if !errors.Is(err, cut) || !errors.Is(err, ErrStageVisible) || result.Outcome != "" || result.ManifestSHA256 != "" {
						t.Fatalf("post-publication failure acknowledged: %+v, %v", result, err)
					}
				} else if err != nil || result.Outcome != "staged" || result.ManifestSHA256 == "" {
					t.Fatalf("complete bundle not acknowledged: %+v, %v", result, err)
				}
				if verified, err := VerifyRoot(out); err != nil || verified.MemberCount == 0 {
					t.Fatalf("visible bundle is not complete: %+v, %v", verified, err)
				}
				if _, err := Stage(req); err == nil {
					t.Fatal("retry did not refuse visible bundle")
				}
			}
			if leftovers, err := filepath.Glob(filepath.Join(root, "."+tc+".tmp-*")); err != nil || len(leftovers) != 0 {
				t.Fatalf("temporary staging unsettled: %v, %v", leftovers, err)
			}
		})
	}
}
