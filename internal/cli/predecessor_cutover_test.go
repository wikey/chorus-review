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

func TestEverySuccessorCommandRejectsPredecessorRunWithoutMutation(t *testing.T) {
	for _, predecessor := range []struct {
		name, stateSchema, resolutionSchema string
	}{
		{name: "state-v4", stateSchema: "chorus-review.state.v4", resolutionSchema: "chorus-review.configuration-resolution.v6"},
		{name: "configuration-v5", stateSchema: "chorus-review.state.v5", resolutionSchema: "chorus-review.configuration-resolution.v5"},
	} {
		t.Run(predecessor.name, func(t *testing.T) {
			root := t.TempDir()
			runDir := filepath.Join(root, "runs", "123e4567-e89b-42d3-a456-426614174000")
			for _, dir := range []string{filepath.Join(root, "blobs", "sha256"), filepath.Join(root, "cache", "sha256"), runDir} {
				_ = os.MkdirAll(dir, 0700)
			}
			state := []byte("state_schema: " + predecessor.stateSchema + "\nconfiguration:\n  resolution:\n    artifact_type: " + predecessor.resolutionSchema + "\n")
			_ = os.WriteFile(filepath.Join(runDir, "state.yaml"), state, 0600)
			_ = os.WriteFile(filepath.Join(runDir, "log.jsonl"), []byte("{\"log_schema\":\"chorus-review.log-entry.v1\",\"sequence\":1,\"observed_at\":\"2026-01-01T00:00:00.000000Z\",\"kind\":\"run_created\",\"stage_ref\":null,\"step_ref\":null,\"subject_ref\":null,\"outcome\":null,\"refs\":[],\"facts\":{}}\n"), 0600)
			_ = os.WriteFile(filepath.Join(runDir, "writer.lock"), nil, 0600)
			answer := filepath.Join(root, "answer.json")
			_ = os.WriteFile(answer, []byte(`{"cue_schema":"chorus-review.cue-response.v2","interaction_ref":"interaction-000001","response":{"action":"stop"}}`), 0600)
			before := snapshotTree(t, root)
			cases := [][]string{{"sing", "--run", runDir}, {"listen", runDir}, {"cue", runDir, "--answer", answer}, {"archive", runDir, "--output", filepath.Join(root, "old.chorus")}, {"fork", runDir, "--storage-root", filepath.Join(root, "fork")}}
			for _, args := range cases {
				var out, errout bytes.Buffer
				if code := Run(context.Background(), args, &out, &errout); code == 0 {
					t.Fatalf("predecessor command accepted: %v stdout=%s", args, out.String())
				}
				if args[0] == "fork" {
					var result ForkResult
					if err := json.Unmarshal(out.Bytes(), &result); err != nil || result.FailureCode != "fork_restoration_deferred" {
						t.Fatalf("fork did not refuse before reading the predecessor: %s, %v", out.String(), err)
					}
					continue
				}
				// Opaque old state/log caches do not supply a current container.
				// Missing current bytes stay a physical fault, not build inference.
				if combined := out.String() + errout.String(); !strings.Contains(combined, store.ErrRunLogIncomplete.Error()) {
					t.Fatalf("predecessor command lost its physical/deferred first fault: %v output=%s", args, combined)
				}
			}
			if _, err := store.PublishLogReport(runDir, renderReport); err == nil || !strings.Contains(err.Error(), store.ErrRunLogIncomplete.Error()) {
				t.Fatalf("predecessor report lost physical missing-container fault=%v", err)
			}
			after := snapshotTree(t, root)
			if !equalTree(before, after) {
				t.Fatal("predecessor command mutated managed tree")
			}
		})
	}
}
func snapshotTree(t *testing.T, root string) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	if err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		data, e := os.ReadFile(path)
		if e != nil {
			return e
		}
		out[rel] = data
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return out
}
func equalTree(a, b map[string][]byte) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if !bytes.Equal(v, b[k]) {
			return false
		}
	}
	return true
}
