package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

func TestForkRefusesLiveArchiveAndMissingSourcesWithClosedV2Result(t *testing.T) {
	root := t.TempDir()
	live := filepath.Join(root, "runs", "11111111-1111-4111-8111-111111111111")
	if err := os.MkdirAll(live, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(live, "log.jsonl"), []byte("old-run-bytes\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(root, "historical.chorus")
	if err := os.WriteFile(archive, []byte("old-archive-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, source string }{
		{"live", live}, {"archive", archive}, {"missing", filepath.Join(root, "missing")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			destination := filepath.Join(root, tc.name+"-destination")
			var before []byte
			var beforeTree map[string][]byte
			if tc.name == "live" {
				beforeTree = snapshotTree(t, live)
			} else if tc.name == "archive" {
				before, _ = os.ReadFile(archive)
			}
			var stdout, stderr bytes.Buffer
			if code := Run(context.Background(), []string{"fork", tc.source, "--storage-root", destination}, &stdout, &stderr); code != 1 {
				t.Fatalf("code=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
			}
			var result ForkResult
			if err := json.Unmarshal(stdout.Bytes(), &result); err != nil || result != (ForkResult{SchemaVersion: "chorus-review.command-result.v2", Command: "fork", Outcome: "failed", Source: tc.source, FailureCode: "fork_restoration_deferred"}) {
				t.Fatalf("v2 refusal=%#v err=%v", result, err)
			}
			var raw map[string]any
			if err := json.Unmarshal(stdout.Bytes(), &raw); err != nil || !reflect.DeepEqual(sortedKeys(raw), []string{"command", "failure_code", "outcome", "schema_version", "source"}) {
				t.Fatalf("result fields=%v err=%v", sortedKeys(raw), err)
			}
			if !strings.Contains(stderr.String(), "issue #46") || !strings.Contains(stderr.String(), "original build") {
				t.Fatalf("missing fork-restoration and earlier-build advice: %q", stderr.String())
			}
			if _, err := os.Stat(destination); !os.IsNotExist(err) {
				t.Fatalf("fork refusal created destination: %v", err)
			}
			if tc.name == "live" && !equalTree(beforeTree, snapshotTree(t, live)) {
				t.Fatal("fork refusal changed source run")
			}
			if tc.name == "archive" {
				after, err := os.ReadFile(archive)
				if err != nil || !bytes.Equal(before, after) {
					t.Fatalf("fork refusal changed archive: %v", err)
				}
			}
		})
	}
}

func TestForkInvalidUsageAndCancellationCannotEmitSuccess(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	for _, args := range [][]string{
		{}, {source}, {source, "--storage-root", "relative"},
		{source, "--storage-root", root + "/nested/../destination"},
		{source, "--storage-root", filepath.Join(root, "one"), "--storage-root", filepath.Join(root, "two")},
		{source, "--state", filepath.Join(root, "state.yaml"), "--storage-root", filepath.Join(root, "destination")},
	} {
		var stdout, stderr bytes.Buffer
		if code := runFork(context.Background(), args, &stdout, &stderr); code != 2 || stdout.Len() != 0 {
			t.Fatalf("args=%q code=%d stdout=%q stderr=%q", args, code, stdout.String(), stderr.String())
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var stdout, stderr bytes.Buffer
	if code := runFork(ctx, []string{source, "--storage-root", filepath.Join(root, "destination")}, &stdout, &stderr); code != 130 || stdout.Len() != 0 {
		t.Fatalf("cancelled code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	if _, err := os.Stat(filepath.Join(root, "destination")); !os.IsNotExist(err) {
		t.Fatalf("rejected fork created destination: %v", err)
	}
}

func sortedKeys(value map[string]any) []string {
	keys := make([]string, 0, len(value))
	for key := range value {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
