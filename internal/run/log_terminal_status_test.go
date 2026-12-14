package run

import (
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

func TestReduceRunTerminalKeepsDispositionSeparateFromRunStatus(t *testing.T) {
	ref := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("a", 64), ByteLength: 1}
	created := reducedTestEntry(t, 1, "run_created", `{"run_id":"r","layout_generation":"chorus-review.layout.shared-state.v1"}`, ref)
	configured := reducedTestEntry(t, 2, "run_configured", `{"configuration_identity":"config"}`, ref)
	for _, tc := range []struct{ disposition, status string }{{"completed", "terminal"}, {"failed", "failed"}} {
		t.Run(tc.disposition, func(t *testing.T) {
			facts := `{"disposition":"` + tc.disposition + `","run_status":"` + tc.status + `"}`
			refs := []store.ContentRef{}
			if tc.status == "terminal" {
				facts = `{"disposition":"completed","run_status":"terminal","terminal":{"artifact_type":"chorus-review.terminal-response.v1","content":{"blob_ref":"` + ref.BlobRef + `","byte_length":1}}}`
				refs = append(refs, ref)
			}
			terminal := reducedTestEntry(t, 3, "run_terminal", facts, refs...)
			state, err := ReduceRunLog([]store.RunLogEntryV2{created, configured, terminal})
			if err != nil || state.Status != tc.status {
				t.Fatalf("terminal disposition %s lost run status %s: %+v %v", tc.disposition, tc.status, state, err)
			}
		})
	}
	missing := reducedTestEntry(t, 3, "run_terminal", `{"disposition":"completed"}`)
	missing.Facts = map[string]any{"disposition": "completed"}
	if state, err := ReduceRunLog([]store.RunLogEntryV2{created, configured, missing}); err == nil {
		t.Fatalf("terminal without observed status admitted: %+v", state)
	}
	wrong := reducedTestEntry(t, 3, "run_terminal", `{"disposition":"completed","run_status":"running"}`)
	if state, err := ReduceRunLog([]store.RunLogEntryV2{created, configured, wrong}); err == nil {
		t.Fatalf("nonterminal status admitted: %+v", state)
	}
}
