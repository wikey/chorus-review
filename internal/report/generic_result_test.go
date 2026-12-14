package report

import (
	"bytes"
	"strconv"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
)

func TestGenericSelectedResultIsOpaqueExactEvidence(t *testing.T) {
	for _, unavailable := range []bool{false, true} {
		t.Run(strconv.FormatBool(unavailable), func(t *testing.T) {
			f := newFixture()
			poison := f.blobs.put([]byte("child must remain unopened"))
			body := []byte(" { \"semantic_secret\": \"NEVER-RENDER-THIS\", \"child_ref\": \"" + poison.BlobRef + "\" } \n")
			selected := f.blobs.put(body)
			other := f.blobs.put([]byte("not the selected result"))
			delete(f.blobs, poison.BlobRef)
			if unavailable {
				delete(f.blobs, selected.BlobRef)
			}
			state := f.state
			state.Steps = []run.StepState{{StepRef: "unfamiliar", StageRef: "unfamiliar", Status: "completed", Outputs: []run.ArtifactRef{{ArtifactType: "unfamiliar.result.v1", Content: selected}, {ArtifactType: "unfamiliar.other.v1", Content: other}}}}
			reads := &retiredCacheReads{fakeBlobs: f.blobs, reads: map[string]int{}, resolves: map[string]int{}}
			snapshot := f.snapshot(state, false)
			snapshot.StepResults = map[string]store.ContentRef{"unfamiliar": selected}
			snapshot.StepOutcomes = map[string]string{"unfamiliar": "completed"}
			snapshot.Blobs = reads
			// Projection component evidence; production admission/adapter is
			// separately exercised by the actual shipped-handler controls.
			report, err := renderProjection(snapshot)
			if err != nil {
				t.Fatal(err)
			}
			text := string(report)
			line := "content ref " + md(selected.BlobRef) + " / " + md(strconv.FormatInt(selected.ByteLength, 10)) + " bytes."
			if !strings.Contains(text, "Selected result:") || !strings.Contains(text, line) || strings.Contains(text, "NEVER-RENDER-THIS") || strings.Contains(text, poison.BlobRef) {
				t.Fatalf("generic result projection: %s", text)
			}
			if reads.reads[poison.BlobRef] != 0 || reads.resolves[poison.BlobRef] != 0 {
				t.Fatal("unknown selected child was traversed")
			}
			index := collectEvidence(snapshot)
			item := index.items[blobKey(selected.BlobRef)]
			if item == nil || item.available == unavailable || !unavailable && !bytes.Equal(item.data, body) {
				t.Fatal("selected evidence bytes changed or availability invented")
			}
			if unavailable && !strings.Contains(text, "Availability: "+md("unavailable")) {
				t.Fatal("missing result lost ordinary evidence diagnostic")
			}
			snapshot.StepResults = nil
			report, err = renderProjection(snapshot)
			if err != nil || strings.Contains(string(report), "Selected result:") {
				t.Fatal("last output was promoted to selection without admitted result coordinate", err)
			}
		})
	}
}
