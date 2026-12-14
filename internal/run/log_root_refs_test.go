package run

import (
	"fmt"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

func TestReduceRunLogUsesNamedRootRefSlotsWithoutReadingContent(t *testing.T) {
	refs := make([]store.ContentRef, 9)
	for index := range refs {
		refs[index] = store.ContentRef{BlobRef: "sha256:" + strings.Repeat(fmt.Sprintf("%x", index+1), 64), ByteLength: int64(index + 1)}
	}
	created := reducedTestEntry(t, 1, "run_created", `{"run_id":"r","layout_generation":"chorus-review.layout.shared-state.v1","source_count":0,"source_base_dir":"/tmp"}`, refs...)
	configured := reducedTestEntry(t, 2, "run_configured", `{"configuration_identity":"config-1"}`, refs[7], refs[6], refs[0])
	state, err := ReduceRunLog([]store.RunLogEntryV2{created, configured})
	if err != nil {
		t.Fatal(err)
	}
	if c := state.Configuration.Catalogs; c.RootConfiguration != refs[0] || c.ReviewProfiles != refs[1] || c.TargetCatalog != refs[2] || c.Focuses != refs[3] || c.Prompts != refs[4] {
		t.Fatalf("catalog ref slots: %+v", c)
	}
	if state.SourcePackage.ReviewBundleContent != refs[5] || state.Configuration.BundleBinding.Content != refs[6] || state.Configuration.Resolution.Content != refs[7] || state.ConfigurationIdentity != "config-1" {
		t.Fatalf("other root ref slots: %+v %+v", state.Configuration, state.SourcePackage)
	}
	if state.Configuration.BundleBinding.ArtifactType != BundleBindingArtifactV1 || state.Configuration.Resolution.ArtifactType != ConfigurationResolutionArtifactV8 {
		t.Fatalf("root refs lost artifact types: %+v", state.Configuration)
	}
	missing := created
	missing.Refs = refs[:7]
	if _, err := ReduceRunLog([]store.RunLogEntryV2{missing}); err == nil {
		t.Fatal("missing mandatory root ref slot admitted")
	}
	mismatch := configured
	mismatch.Refs = []store.ContentRef{refs[7], refs[6], refs[1]}
	if _, err := ReduceRunLog([]store.RunLogEntryV2{created, mismatch}); err == nil {
		t.Fatal("configuration refs that disagree with root capture admitted")
	}
}
