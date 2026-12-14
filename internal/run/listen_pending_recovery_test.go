package run

import (
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

// Exercise the listener's projection of a scoped response contract without
// starting a native retry. Use the real captured schema and the same brief
// wire the scoped recovery publisher uses.
func TestListenPendingScopedRecoveryContractProjection(t *testing.T) {
	storage, _, err := store.OpenWriter(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	factsRef, responseRef, err := captureScopedRecoverySchemas(storage)
	if err != nil {
		t.Fatal(err)
	}
	var brief genericBrief
	brief.InteractionSchema = InteractionBriefArtifactV2
	brief.Label.Type = "assignment_recovery"
	brief.Target.InteractionRef = "interaction-000001"
	brief.ResponseSchema = responseRef
	fixed := mustBlob(t, storage, "unchanged evidence")
	state := State{
		Configuration: ConfigurationState{
			Catalogs: CatalogRefs{
				RootConfiguration: fixed,
				ReviewProfiles:    fixed,
				TargetCatalog:     fixed,
				Focuses:           fixed,
				Prompts:           fixed,
			},
			BundleBinding: ArtifactRef{BundleBindingArtifactV1, fixed},
			Resolution:    ArtifactRef{ConfigurationResolutionArtifactV8, fixed},
		},
		SourcePackage: SourcePackage{ReviewBundleContent: fixed},
	}
	wantPath, err := storage.BlobPath(responseRef)
	if err != nil {
		t.Fatal(err)
	}
	const kind = "chorus-review.schema.assignment-recovery-response-v2.schema.json"
	for _, tc := range []struct {
		name, pendingID string
		schema          store.ContentRef
		want            int
	}{
		{"exact", brief.Target.InteractionRef, responseRef, 1},
		{"stale brief", "interaction-000002", responseRef, 0},
		{"not a response contract", brief.Target.InteractionRef, factsRef, 0},
		{"missing response contract", brief.Target.InteractionRef, store.ContentRef{BlobRef: "sha256:" + strings.Repeat("0", 64), ByteLength: 1}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := brief
			b.ResponseSchema = tc.schema
			briefRef, err := putJSON(storage, b)
			if err != nil {
				t.Fatal(err)
			}
			pending := state
			pending.PendingInteraction = &PendingInteraction{InteractionRef: tc.pendingID, Brief: briefRef}
			pending.Steps = []StepState{{Outputs: []ArtifactRef{{InteractionBriefArtifactV2, briefRef}}}}
			rows, err := collectEvidence(storage, pending, nil)
			if err != nil {
				t.Fatal(err)
			}
			count := 0
			for _, row := range rows {
				if row.ArtifactType == kind || row.Content == responseRef {
					if row.ArtifactType != kind || row.Content != responseRef || row.Path != wantPath {
						t.Fatalf("indexed the wrong scoped contract: %+v", row)
					}
					count++
				}
			}
			if count != tc.want {
				t.Fatalf("indexed %d scoped recovery contracts, want %d", count, tc.want)
			}
		})
	}
}
