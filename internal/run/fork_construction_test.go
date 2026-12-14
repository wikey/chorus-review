package run

import (
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

func TestForkConstructionV2IsExactSnapshotOnly(t *testing.T) {
	value := ForkConstructionV2{ConstructionSchema: ForkConstructionArtifactV2, ConstructionKind: "exact_snapshot", SourceKind: "live_run", SourceRunID: "123e4567-e89b-42d3-a456-426614174000", SourceRevision: 3, SourceStateDigest: successorRef("a").BlobRef, InheritedConfigurationResolutionRef: successorRef("b"), InheritedReviewBundleRef: successorRef("c"), InheritedSourceContentRefs: []store.ContentRef{}, InheritedBundleBindingRef: successorRef("d"), Substitutions: []any{}}
	if err := ValidateForkConstructionV2(value); err != nil {
		t.Fatal(err)
	}
	if !RegisteredForkConstructionType(ForkConstructionArtifactV2) || RegisteredForkConstructionType("chorus-review.fork-construction.v1") {
		t.Fatal("fork construction registry is not closed")
	}
	state := validStateV5()
	state.Run.Origin = Origin{Kind: "fork", SourceKind: "live_run", SourceRunID: value.SourceRunID, SourceRevision: value.SourceRevision, SourceStateDigest: value.SourceStateDigest, ForkConstructionRef: &ArtifactRef{ArtifactType: ForkConstructionArtifactV2, Content: successorRef("f")}}
	value.InheritedConfigurationResolutionRef, value.InheritedReviewBundleRef, value.InheritedBundleBindingRef = state.Configuration.Resolution.Content, state.SourcePackage.ReviewBundleContent, state.Configuration.BundleBinding.Content
	if err := ValidateForkConstructionAgainstState(value, state); err != nil {
		t.Fatal(err)
	}
	value.InheritedReviewBundleRef = successorRef("e")
	if err := ValidateForkConstructionAgainstState(value, state); err == nil {
		t.Fatal("fork/state meaning mismatch accepted")
	}
	value.Substitutions = []any{map[string]any{"replace": true}}
	if err := ValidateForkConstructionV2(value); err == nil {
		t.Fatal("fork substitution accepted")
	}
}
