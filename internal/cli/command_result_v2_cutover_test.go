package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestSingResultV2DoesNotPublishStateCache(t *testing.T) {
	root := t.TempDir()
	var out, diag bytes.Buffer
	if code := Run(context.Background(), append([]string{"sing"}, fixtureArgs(t, root, "review")...), &out, &diag); code != 0 {
		t.Fatalf("fixture sing: %d %s", code, diag.String())
	}
	validateCLIJSON(t, "../../schemas/command-result-v2.schema.json", out.Bytes())
	if !bytes.HasSuffix(out.Bytes(), []byte("}\n")) {
		t.Fatalf("command result lost exact LF framing: %q", out.Bytes())
	}
	result := decodeResult(t, out.Bytes())
	if result["schema_version"] != "chorus-review.command-result.v2" {
		t.Fatalf("stale command result schema: %v", result["schema_version"])
	}
	if _, ok := result["state"]; ok {
		t.Fatal("command result advertised removed state cache")
	}
	runDir := result["run"].(string)
	if _, err := os.Lstat(filepath.Join(runDir, "state.yaml")); !os.IsNotExist(err) {
		t.Fatalf("run retained state cache: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(runDir, "log.jsonl")); !os.IsNotExist(err) {
		t.Fatalf("run retained predecessor log: %v", err)
	}
	if _, err := os.Stat(filepath.Join(runDir, "run-log.jsonl")); err != nil {
		t.Fatalf("run omitted executable log: %v", err)
	}
	out.Reset()
	diag.Reset()
	if code := Run(context.Background(), []string{"cue", runDir, "--answer", filepath.Join(root, "missing-answer.json")}, &out, &diag); code != 1 {
		t.Fatalf("operational cue failure: %d %s", code, diag.String())
	}
	validateCLIJSON(t, "../../schemas/command-result-v2.schema.json", out.Bytes())
	failed := decodeResult(t, out.Bytes())
	if failed["schema_version"] != "chorus-review.command-result.v2" || failed["outcome"] != "failed" || failed["command"] != "cue" {
		t.Fatalf("cue emitted stale or incorrect result: %v", failed)
	}
	if _, ok := failed["state"]; ok {
		t.Fatal("failed cue exposed removed state member")
	}
	out.Reset()
	diag.Reset()
	if code := Run(context.Background(), []string{"cue", "--answer", filepath.Join(root, "must-not-read.json")}, &out, &diag); code != 2 || out.Len() != 0 || diag.String() != "cue requires one run path before --answer\n" {
		t.Fatalf("usage error crossed into result/progress or changed exact diagnostic: %d %q %q", code, out.Bytes(), diag.Bytes())
	}
}
