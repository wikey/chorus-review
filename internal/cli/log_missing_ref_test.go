package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	runpkg "github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
)

func TestRunLocalMissingRequiredRefRefusesBeforeDispatchButReportOnlyRefIsUnresolved(t *testing.T) {
	for _, kind := range []string{"required", "report-only"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			var out, diagnostic bytes.Buffer
			if code := Run(context.Background(), append([]string{"sing"}, fixtureArgs(t, root, "review")...), &out, &diagnostic); code != 0 {
				t.Fatalf("sing: %d %s", code, diagnostic.String())
			}
			runDir := decodeResult(t, out.Bytes())["run"].(string)
			reader, _, err := store.OpenReader(runDir)
			if err != nil {
				t.Fatal(err)
			}
			admitted, err := runpkg.ReadReducedRunLogV2(reader, runDir)
			if err != nil || admitted.FirstUnreadable != nil {
				t.Fatalf("initial log: %v %+v", err, admitted.FirstUnreadable)
			}
			var chosen store.ContentRef
			if kind == "required" {
				chosen = admitted.Entries[0].Refs[0]
			} else {
				for _, entry := range admitted.Entries {
					if entry.Kind == "attempt_finished" && len(entry.Refs) != 0 {
						chosen = entry.Refs[0]
						break
					}
				}
				if chosen.BlobRef == "" {
					t.Fatal("fixture has no report-only attempt response")
				}
			}
			path, err := reader.BlobPath(chosen)
			if err != nil || !strings.HasPrefix(path, filepath.Join(runDir, "blobs", "sha256")+string(os.PathSeparator)) {
				t.Fatalf("reference not run-local: %v %q", err, path)
			}
			if err = os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if kind == "required" {
				before, err := os.ReadFile(filepath.Join(runDir, store.RunLogV2Name))
				if err != nil {
					t.Fatal(err)
				}
				out.Reset()
				diagnostic.Reset()
				if code := Run(context.Background(), []string{"sing", "--run", runDir}, &out, &diagnostic); code == 0 {
					t.Fatalf("required ref missing but dispatch admitted: %s %s", out.String(), diagnostic.String())
				}
				after, err := os.ReadFile(filepath.Join(runDir, store.RunLogV2Name))
				if err != nil || !bytes.Equal(before, after) {
					t.Fatalf("refusal wrote a fact: %v", err)
				}
			} else {
				if _, err = store.PublishLogReport(runDir, renderReport); err != nil {
					t.Fatalf("report refused missing report-only bytes: %v", err)
				}
				report, err := os.ReadFile(filepath.Join(runDir, "report.md"))
				if err != nil || !bytes.Contains(report, []byte(chosen.BlobRef)) || !bytes.Contains(report, []byte("unavailable")) {
					t.Fatalf("report did not label missing evidence %s: %v", chosen.BlobRef, err)
				}
				blob := strings.TrimPrefix(chosen.BlobRef, "sha256:")
				if bytes.Contains(report, []byte("](blobs/sha256/"+blob[:2]+"/"+blob[2:]+")")) {
					t.Fatal("unavailable report-only evidence has a fabricated open link")
				}
			}
		})
	}
}
