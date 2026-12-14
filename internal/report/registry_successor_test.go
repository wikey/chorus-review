package report

import (
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
)

func TestTargetCatalogReportIdentityTracksCapturedGeneration(t *testing.T) {
	storage, _, err := store.OpenWriter(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for want, body := range map[string][]byte{"chorus-review.target-catalog.v3": []byte("catalog_version: 3\n"), "chorus-review.target-catalog.v4": []byte("catalog_version: 4\n")} {
		ref, err := storage.PutBlob(body)
		if err != nil {
			t.Fatal(err)
		}
		if got := targetCatalogArtifactType(storage, ref); got != want {
			t.Fatalf("captured catalog identity=%q want=%q", got, want)
		}
	}
}

func TestConfigurationResolutionV6ReportRootTraversesDeclaredRefs(t *testing.T) {
	f := newFixture()
	refs := map[string]store.ContentRef{
		"profile": f.blobs.put([]byte("resolved profile\n")),
		"origin":  f.blobs.put([]byte("configuration origin\n")),
		"typed":   f.blobs.put([]byte("response contract\n")),
	}
	contentRef := func(ref store.ContentRef) map[string]any {
		return map[string]any{"blob_ref": ref.BlobRef, "byte_length": ref.ByteLength}
	}
	resolution := f.blobs.put(map[string]any{
		"configuration_resolution_schema": run.ConfigurationResolutionArtifactV6,
		"effective_profile": map[string]any{
			"resolved_profile_ref": contentRef(refs["profile"]),
		},
		"origins": []any{map[string]any{"content_ref": contentRef(refs["origin"])}},
		"response_contract_registry": []any{map[string]any{
			"artifact_type": "chorus-review.response-authority.v1",
			"content":       contentRef(refs["typed"]),
		}},
	})
	state := cloneState(f.state)
	state.Configuration.Resolution = run.ArtifactRef{ArtifactType: run.ConfigurationResolutionArtifactV6, Content: resolution}

	data, err := renderProjection(f.snapshot(state, false))
	if err != nil {
		t.Fatal(err)
	}
	report := string(data)
	if !strings.Contains(report, run.ConfigurationResolutionArtifactV6) {
		t.Fatalf("configuration resolution root is absent from evidence\n%s", report)
	}
	for name, ref := range refs {
		if !strings.Contains(report, blobLink(ref)) {
			t.Fatalf("configuration resolution %s ref is absent from evidence\n%s", name, report)
		}
	}
}

func TestProfileFreeSuccessorReportRegistrationsRetainAttemptCustody(t *testing.T) {
	requestRefs := typeRegistry["chorus-review.executor-request.v7"]
	if len(requestRefs) != 10 || len(requestRefs[8].path) != 2 || requestRefs[8].path[0] != "fixture_execution_binding" || requestRefs[8].path[1] != "manifest_ref" || requestRefs[8].kind != refContent || len(requestRefs[9].path) != 2 || requestRefs[9].path[0] != "fixture_execution_binding" || requestRefs[9].path[1] != "target_catalog_ref" || requestRefs[9].kind != refContent {
		t.Fatal("executor request v7 report traversal or fixture authority is incomplete")
	}
	for _, artifactType := range []string{"chorus-review.review-attempt.v2", "chorus-review.review-attempt.v3"} {
		seen := map[string]bool{}
		for _, declaration := range typeRegistry[artifactType] {
			if len(declaration.path) == 1 {
				seen[declaration.path[0]] = true
			}
		}
		for _, field := range []string{"request_ref", "process_observation_ref", "wrapper_observation_ref", "semantic_cache_key_ref", "generation_contract_ref", "executor_generation_contract_ref"} {
			if !seen[field] {
				t.Fatalf("%s does not traverse %s", artifactType, field)
			}
		}
	}
	successor := map[string]refKind{}
	for _, declaration := range typeRegistry["chorus-review.review-attempt.v3"] {
		if len(declaration.path) == 1 {
			successor[declaration.path[0]] = declaration.kind
		}
	}
	if successor["request_ref"] != refExecutorRequestV7 || successor["semantic_cache_key_ref"] != refSemanticCacheKeyV7 || successor["cache_record_ref"] != refProviderCacheV3 {
		t.Fatalf("Review successor refs are not typed exactly: %#v", successor)
	}
	inference := map[string]refKind{}
	for _, declaration := range typeRegistry["chorus-review.inference-attempt.v2"] {
		if len(declaration.path) == 1 {
			inference[declaration.path[0]] = declaration.kind
		}
	}
	if inference["request_ref"] != refExecutorRequestV7 || inference["cache_record_ref"] != refProviderCacheV3 {
		t.Fatalf("inference cache-parent refs are not typed exactly: %#v", inference)
	}
	for _, kind := range []string{"chorus-review.provider-cache.v3", "chorus-review.semantic-cache-key.v7"} {
		if registeredArtifactType(kind) {
			t.Fatalf("retired cache %s must remain an opaque encountered leaf", kind)
		}
	}
	if declarations, ok := typeRegistry["chorus-review.inference-process.v2"]; !ok || len(declarations) != 0 {
		t.Fatalf("process v2 must be a registered closed leaf: %#v", declarations)
	}
	historical := map[string]bool{}
	for _, declaration := range typeRegistry["chorus-review.inference-observation.v1"] {
		if len(declaration.path) == 1 {
			historical[declaration.path[0]] = true
		}
	}
	if !historical["event_stream"] || !historical["provider_content"] {
		t.Fatalf("historical observation v1 traversal changed: %#v", historical)
	}
	declarations, ok := typeRegistry["chorus-review.inference-observation.v2"]
	if !ok || len(declarations) != 1 || len(declarations[0].path) != 1 || declarations[0].path[0] != "provider_content" {
		t.Fatalf("observation v2 traversal is not exact: %#v", declarations)
	}
	for _, declaration := range declarations {
		for _, segment := range declaration.path {
			for _, retired := range []string{"event_stream", "diagnostics", "usage", "cost", "response_id", "provider_error"} {
				if segment == retired {
					t.Fatalf("observation v2 traverses retired field %q", retired)
				}
			}
		}
	}
}
