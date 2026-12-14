package run

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/store"
)

// The replay proof must cover the accepted Review Bundle envelope rather than
// assuming that source identities fit in one or several creation entries.
func TestReplaySourceCapacityAdmitsMoreIdentitiesThanBlockedCreationEntries(t *testing.T) {
	bundle := catalog.ReviewBundleV1{ReviewBundleVersion: 1, SourceBaseDir: "/tmp", Sources: make([]catalog.SourceItemV2, catalog.MaxPresentedSources)}
	for index := range bundle.Sources {
		bundle.Sources[index] = catalog.SourceItemV2{
			SourceRef:    fmt.Sprintf("%04d%s", index, strings.Repeat("x", 4092)),
			ArtifactRole: "supplemental",
			File:         "missing-source.md",
		}
	}
	encoded, err := json.Marshal(bundle) // JSON is a valid Review Bundle YAML document.
	if err != nil {
		t.Fatal(err)
	}
	if len(encoded) >= catalog.MaxReviewBundleBytes {
		t.Fatalf("witness bundle unexpectedly exceeds the accepted limit: %d", len(encoded))
	}
	if _, err := catalog.DecodeReviewBundleV1(encoded); err != nil {
		t.Fatalf("valid long-identity bundle refused: %v", err)
	}
	identityBytes := 0
	for _, item := range bundle.Sources {
		identityBytes += len(item.SourceRef)
	}
	// A blocked root currently emits run_created, run_configured, run_terminal.
	// No encoding of all identities across those three entries can fit, even
	// before required envelope, aliases, roles, diagnostics or other fields.
	if identityBytes <= 3*store.MaxRunLogEntryBytes {
		t.Fatalf("source metadata lower bound not demonstrated: %d", identityBytes)
	}
}
