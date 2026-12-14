package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

// Only the two existing first-envelope generation claims change. Every other
// byte, including the complete tail, remains the native producer's output.
func syntheticFirstLayout(t *testing.T, original []byte, from, to string) []byte {
	t.Helper()
	lines := bytes.SplitN(original, []byte{'\n'}, 2)
	var first store.RunLogEntryV2
	if len(lines) != 2 || json.Unmarshal(lines[0], &first) != nil || first.LayoutGeneration == nil || *first.LayoutGeneration != from || first.Facts["layout_generation"] != from {
		t.Fatal("synthetic mutation requires the exact native first-envelope generation")
	}
	old, next := []byte(`"layout_generation":"`+from+`"`), []byte(`"layout_generation":"`+to+`"`)
	if bytes.Count(lines[0], old) != 2 {
		t.Fatal("native first envelope lacks its two exact generation claims")
	}
	header := bytes.ReplaceAll(lines[0], old, next)
	if !bytes.Equal(bytes.ReplaceAll(header, next, old), lines[0]) {
		t.Fatal("synthetic generation change modified other first-envelope bytes")
	}
	return append(append(header, '\n'), lines[1]...)
}

func TestEarlierV2RunLayoutRefusesBeforeActionAndIncompleteLogIsDistinct(t *testing.T) {
	root := t.TempDir()
	var stdout, stderr bytes.Buffer
	if code := Run(context.Background(), append([]string{"sing"}, fixtureArgs(t, root, "review")...), &stdout, &stderr); code != 0 {
		t.Fatalf("fixture sing: %d %s", code, stderr.String())
	}
	runDir := decodeResult(t, stdout.Bytes())["run"].(string)
	path := filepath.Join(runDir, store.RunLogV2Name)
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		wire []byte
		want string
	}{
		{"synthetic-earlier-v2", syntheticFirstLayout(t, original, "chorus-review.layout.run-local.v3", "chorus-review.layout.run-local.v2"), `unsupported layout_generation "chorus-review.layout.run-local.v2"`},
		{"absent", nil, "run log absent or empty: incomplete run"},
		{"empty", []byte{}, "run log absent or empty: incomplete run"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.wire == nil {
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(path, tc.wire, 0600); err != nil {
				t.Fatal(err)
			}
			snapshot := snapshotTree(t, runDir)
			for _, args := range [][]string{{"sing", "--run", runDir}, {"listen", runDir}, {"archive", runDir, "--output", filepath.Join(root, tc.name+".chorus")}} {
				stdout.Reset()
				stderr.Reset()
				if code := Run(context.Background(), args, &stdout, &stderr); code == 0 || !strings.Contains(stdout.String()+stderr.String(), tc.want) {
					t.Fatalf("%v: code=%d out=%s err=%s", args, code, stdout.String(), stderr.String())
				}
				if after := snapshotTree(t, runDir); !equalTree(snapshot, after) {
					t.Fatalf("%v changed rejected run", args)
				}
			}
		})
		if err := os.WriteFile(path, original, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

// The retained Spec051 case uses native current creation and a labelled
// synthetic v1 probe. Refusal names the observed contract, not a creating build.
func Test051OldLayoutEarlyRefusal(t *testing.T) {
	root := t.TempDir()
	var stdout, stderr bytes.Buffer
	if code := Run(context.Background(), append([]string{"sing"}, fixtureArgs(t, root, "review")...), &stdout, &stderr); code != 0 {
		t.Fatalf("fixture sing: %d %s", code, stderr.String())
	}
	runDir := decodeResult(t, stdout.Bytes())["run"].(string)
	path := filepath.Join(runDir, store.RunLogV2Name)
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(original, []byte("chorus-review.layout.run-local.v3")) {
		t.Fatal("current build did not stamp run-local.v3")
	}
	// New-layout positive: the current generation is admitted by its own build.
	snapshot := snapshotTree(t, runDir)
	stdout.Reset()
	stderr.Reset()
	if code := Run(context.Background(), []string{"listen", runDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("current run-local.v3 run refused by its own build: %d %s %s", code, stdout.String(), stderr.String())
	}
	if after := snapshotTree(t, runDir); !equalTree(snapshot, after) {
		t.Fatal("listening at the current layout mutated the run")
	}
	old := syntheticFirstLayout(t, original, "chorus-review.layout.run-local.v3", "chorus-review.layout.run-local.v1")
	if err := os.WriteFile(path, old, 0600); err != nil {
		t.Fatal(err)
	}
	want := `unsupported layout_generation "chorus-review.layout.run-local.v1"`
	snapshot = snapshotTree(t, runDir)
	for _, args := range [][]string{{"sing", "--run", runDir}, {"listen", runDir}, {"archive", runDir, "--output", filepath.Join(root, "spec051-old-layout.chorus")}} {
		stdout.Reset()
		stderr.Reset()
		if code := Run(context.Background(), args, &stdout, &stderr); code == 0 || !strings.Contains(stdout.String()+stderr.String(), want) {
			t.Fatalf("%v: old run-local.v1 layout was admitted: code=%d out=%s err=%s", args, code, stdout.String(), stderr.String())
		}
		if after := snapshotTree(t, runDir); !equalTree(snapshot, after) {
			t.Fatalf("%v changed the refused old-layout run", args)
		}
	}
}
