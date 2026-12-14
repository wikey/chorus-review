package report

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
)

func TestReportCurrentGenerationBoundary(t *testing.T) {
	for _, tc := range []struct {
		name, generation, artifact, configuration, want string
	}{
		{"generation-missing", "", `"chorus-review.configuration-resolution.v8"`, `{"configuration_resolution_schema":"chorus-review.configuration-resolution.v8"}`, "missing layout_generation"},
		{"generation-null", "null", `"chorus-review.configuration-resolution.v8"`, `{"configuration_resolution_schema":"chorus-review.configuration-resolution.v8"}`, "null layout_generation"},
		{"generation-foreign", `"chorus-review.layout.run-local.v2"`, "null", "not JSON", "unsupported layout_generation"},
		{"artifact-missing", `"chorus-review.layout.run-local.v3"`, "", `{"configuration_resolution_schema":"chorus-review.configuration-resolution.v8"}`, "missing configuration_artifact_type"},
		{"artifact-null", `"chorus-review.layout.run-local.v3"`, "null", `{"configuration_resolution_schema":"chorus-review.configuration-resolution.v8"}`, "null configuration_artifact_type"},
		{"artifact-foreign", `"chorus-review.layout.run-local.v3"`, `"chorus-review.configuration-resolution.v6"`, "not JSON", "unsupported configuration_artifact_type"},
		{"configuration-missing", `"chorus-review.layout.run-local.v3"`, `"chorus-review.configuration-resolution.v8"`, `{}`, "missing configuration_resolution_schema"},
		{"configuration-null", `"chorus-review.layout.run-local.v3"`, `"chorus-review.configuration-resolution.v8"`, `{"configuration_resolution_schema":null}`, "null configuration_resolution_schema"},
		{"configuration-foreign", `"chorus-review.layout.run-local.v3"`, `"chorus-review.configuration-resolution.v8"`, `{"configuration_resolution_schema":"chorus-review.configuration-resolution.v6","unrecognized_payload":true}`, "unsupported configuration_resolution_schema"},
		{"configuration-malformed", `"chorus-review.layout.run-local.v3"`, `"chorus-review.configuration-resolution.v8"`, `{`, "configuration decode fault"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture()
			configuration := f.blobs.put([]byte(tc.configuration))
			f.state.Configuration.Resolution = run.ArtifactRef{ArtifactType: run.ConfigurationResolutionArtifactV8, Content: configuration}
			poison := f.blobs.put([]byte("a fork read must not precede contract refusal"))
			delete(f.blobs, poison.BlobRef)
			f.state.Run.Origin.ForkConstructionRef = &run.ArtifactRef{ArtifactType: "chorus-review.fork-construction.v2", Content: poison}
			refs := make([]store.ContentRef, 9)
			for i := range refs {
				refs[i] = configuration
			}
			entry, err := store.NewRunLogEntryV2(1, time.Unix(1, 0), "run_created", nil, nil, refs, json.RawMessage(`{"configuration_artifact_type":"chorus-review.configuration-resolution.v8"}`), "chorus-review.layout.run-local.v3")
			if err != nil {
				t.Fatal(err)
			}
			line, _ := json.Marshal(entry)
			var raw map[string]json.RawMessage
			if err := json.Unmarshal(line, &raw); err != nil {
				t.Fatal(err)
			}
			if tc.generation == "" {
				delete(raw, "layout_generation")
			} else {
				raw["layout_generation"] = json.RawMessage(tc.generation)
			}
			facts := map[string]json.RawMessage{}
			if tc.artifact != "" {
				facts["configuration_artifact_type"] = json.RawMessage(tc.artifact)
			}
			raw["facts"], _ = json.Marshal(facts)
			line, _ = json.Marshal(raw)
			snapshot := f.snapshot(f.state, false)
			snapshot.LogBytes = append(line, '\n')
			// A supplied flag is not evidence of identity admission.
			snapshot.LogIsV2 = false
			probe := &retiredCacheReads{fakeBlobs: f.blobs, reads: map[string]int{}, resolves: map[string]int{}}
			snapshot.Blobs = probe
			_, err = Render(snapshot)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("direct supplied snapshot: err=%v want=%s", err, tc.want)
			}
			if probe.reads[poison.BlobRef] != 0 || probe.resolves[poison.BlobRef] != 0 {
				t.Error("unsupported/malformed container reached fork/evidence read")
			}
			if strings.HasPrefix(tc.name, "generation-") || strings.HasPrefix(tc.name, "artifact-") {
				if probe.reads[configuration.BlobRef] != 0 || probe.resolves[configuration.BlobRef] != 0 {
					t.Error("earlier identity refusal followed configuration content")
				}
			}
		})
	}
}
