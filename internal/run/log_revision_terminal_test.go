package run

import (
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

func TestReduceRevisionAndTypedTerminalRefAtTheirOwnPublications(t *testing.T) {
	rootRef := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("a", 64), ByteLength: 2}
	responseRef := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("b", 64), ByteLength: 23}
	created := reducedTestEntry(t, 1, "run_created", `{"run_id":"r","layout_generation":"chorus-review.layout.shared-state.v1","revision":1}`, rootRef)
	configured := reducedTestEntry(t, 2, "run_configured", `{"configuration_identity":"config"}`, rootRef)
	revision := reducedTestEntry(t, 3, "revision_recorded", `{"revision":2}`)
	terminal := reducedTestEntry(t, 4, "run_terminal", `{"disposition":"completed","run_status":"terminal","terminal":{"artifact_type":"chorus-review.terminal-response.v1","content":{"blob_ref":"`+responseRef.BlobRef+`","byte_length":23}}}`, responseRef)
	entries := []store.RunLogEntryV2{created, configured, revision, terminal}
	projection, err := ReduceRunLog(entries)
	if err != nil || projection.RunRevision != 2 || projection.Terminal == nil || projection.Terminal.Content != responseRef || projection.Status != "terminal" {
		t.Fatalf("revision/terminal from published facts: %+v err=%v", projection, err)
	}
	for name, bad := range map[string]store.RunLogEntryV2{
		"duplicate revision": reducedTestEntry(t, 3, "revision_recorded", `{"revision":1}`),
		"skipped revision":   reducedTestEntry(t, 3, "revision_recorded", `{"revision":3}`),
		"missing ref":        reducedTestEntry(t, 4, "run_terminal", `{"disposition":"completed","run_status":"terminal","terminal":{"artifact_type":"chorus-review.terminal-response.v1","content":{"blob_ref":"`+responseRef.BlobRef+`","byte_length":23}}}`),
		"mismatched ref":     reducedTestEntry(t, 4, "run_terminal", `{"disposition":"completed","run_status":"terminal","terminal":{"artifact_type":"chorus-review.terminal-response.v1","content":{"blob_ref":"`+responseRef.BlobRef+`","byte_length":23}}}`, rootRef),
		"missing terminal":   reducedTestEntry(t, 4, "run_terminal", `{"disposition":"completed","run_status":"terminal"}`, responseRef),
	} {
		t.Run(name, func(t *testing.T) {
			candidate := append([]store.RunLogEntryV2{}, entries...)
			if bad.Sequence == 3 {
				candidate[2] = bad
			} else {
				candidate[3] = bad
			}
			if _, err := ReduceRunLog(candidate); err == nil {
				t.Fatal("accepted contradictory publication fact")
			}
		})
	}
	failed := reducedTestEntry(t, 4, "run_terminal", `{"disposition":"failed","run_status":"failed"}`)
	if projection, err := ReduceRunLog(append(entries[:3:3], failed)); err != nil || projection.Terminal != nil || projection.Status != "failed" {
		t.Fatalf("failed run incorrectly acquired terminal artifact: %+v err=%v", projection, err)
	}
}
