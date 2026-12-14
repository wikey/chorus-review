package run

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/store"
)

func TestInvalidAggregateDiscardsOnlyDraftAndPreservesPreRunSources(t *testing.T) {
	root := t.TempDir()
	storageRoot := filepath.Join(root, "storage")
	ingress, _, err := store.OpenWriter(storageRoot)
	if err != nil {
		t.Fatal(err)
	}
	selection := contrastoSelection(t, root, buildFixture(t), nil, "")
	selection.Sources = nil
	var refs []store.ContentRef
	var original [][]byte
	for index, size := range []int{catalog.MaxPresentedSourceBytes, catalog.MaxPresentedSourceBytes, catalog.MaxPresentedSourceBytes, catalog.MaxPresentedSourceBytes, 1} {
		content := bytes.Repeat([]byte{byte('a' + index)}, size)
		ref, e := ingress.PutBlob(content)
		if e != nil {
			t.Fatal(e)
		}
		refs = append(refs, ref)
		original = append(original, content)
		selection.Sources = append(selection.Sources, catalog.MaterializedSource{SourceRef: fmt.Sprintf("source-%d", index), RequestAlias: fmt.Sprintf("S%d", index+1), ArtifactRole: "plan", SelectionKind: "blob", PresentedBlobRef: ref.BlobRef})
	}
	selection.Profile.FramingChorus, selection.Profile.OptionsChorus, selection.Deliberation = nil, nil, nil
	if result, e := (Service{}).Sing(context.Background(), newCurrentReviewFixture(t, storageRoot, selection).Input); e == nil || result.Run != nil {
		t.Fatalf("invalid aggregate acquired a durable run: %v %+v", e, result)
	}
	entries, e := os.ReadDir(storageRoot)
	if e != nil || len(entries) != 0 {
		t.Fatalf("invalid draft was not discarded: %v %+v", e, entries)
	}
	for index, ref := range refs {
		if value, e := ingress.ReadBlob(ref); e != nil || !bytes.Equal(value, original[index]) {
			t.Fatalf("pre-run source changed on failure: %v %s", e, ref.BlobRef)
		}
	}
}

func TestValidDraftCopiesBlobIngressAndPreservesOriginal(t *testing.T) {
	root := t.TempDir()
	storageRoot := filepath.Join(root, "storage")
	ingress, _, err := store.OpenWriter(storageRoot)
	if err != nil {
		t.Fatal(err)
	}
	content := []byte("exact submitted blob source\n")
	ref, err := ingress.PutBlob(content)
	if err != nil {
		t.Fatal(err)
	}
	selection := contrastoSelection(t, root, buildFixture(t), nil, "")
	selection.Sources[0].SelectionKind = "blob"
	selection.Sources[0].ConfiguredPath = ""
	selection.Sources[0].ReadPath = ""
	selection.Sources[0].PresentedBlobRef = ref.BlobRef
	selection.Sources[0].Content = nil
	selection.Profile.FramingChorus, selection.Profile.OptionsChorus, selection.Deliberation = nil, nil, nil
	result, err := (Service{}).Sing(context.Background(), newCurrentReviewFixture(t, storageRoot, selection).Input)
	if err != nil {
		t.Fatal(err)
	}
	if result.Run == nil {
		t.Fatal("valid draft did not promote")
	}
	reader, _, err := store.OpenReader(*result.Run)
	if err != nil {
		t.Fatal(err)
	}
	state := readRunState(t, *result.Run)
	if len(state.SourcePackage.SourceRecords) == 0 || state.SourcePackage.SourceRecords[0].Materialization.Content == nil || *state.SourcePackage.SourceRecords[0].Materialization.Content != ref {
		t.Fatal("promoted source ref differs from pre-run bytes")
	}
	if copied, e := reader.ReadBlob(ref); e != nil || !bytes.Equal(copied, content) {
		t.Fatalf("run-local copy changed: %q %v", copied, e)
	}
	if original, e := ingress.ReadBlob(ref); e != nil || !bytes.Equal(original, content) {
		t.Fatalf("pre-run source changed on promotion: %q %v", original, e)
	}
}

func TestRunLocalContentSurvivesMovingSiblingWithoutSharedBlobTree(t *testing.T) {
	root := t.TempDir()
	storageRoot := filepath.Join(root, "storage")
	selection := contrastoSelection(t, root, buildFixture(t), nil, "")
	selection.Profile.FramingChorus, selection.Profile.OptionsChorus, selection.Deliberation = nil, nil, nil
	fixture := newCurrentReviewFixture(t, storageRoot, selection)
	first, err := (Service{}).Sing(context.Background(), fixture.Input)
	if err != nil {
		t.Fatal(err)
	}
	second, err := (Service{}).Sing(context.Background(), fixture.Input)
	if err != nil {
		t.Fatal(err)
	}
	firstState, secondState := readRunState(t, *first.Run), readRunState(t, *second.Run)
	sharedRef := firstState.SourcePackage.ReviewBundleContent
	if sharedRef != secondState.SourcePackage.ReviewBundleContent {
		t.Fatal("identical accepted bundle bytes had different content identities")
	}
	a, _, err := store.OpenReader(*first.Run)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := store.OpenReader(*second.Run)
	if err != nil {
		t.Fatal(err)
	}
	pathA, err := a.BlobPath(sharedRef)
	if err != nil {
		t.Fatal(err)
	}
	pathB, err := b.BlobPath(sharedRef)
	if err != nil {
		t.Fatal(err)
	}
	if pathA == pathB || !strings.HasPrefix(pathA, *first.Run+string(os.PathSeparator)) || !strings.HasPrefix(pathB, *second.Run+string(os.PathSeparator)) {
		t.Fatalf("content leaked across run custody: %s / %s", pathA, pathB)
	}
	if _, err = os.Lstat(filepath.Join(storageRoot, "blobs")); !os.IsNotExist(err) {
		t.Fatalf("shared blob tree survived cutover: %v", err)
	}
	if err = os.RemoveAll(*first.Run); err != nil {
		t.Fatal(err)
	}
	if _, err = b.ReadBlob(sharedRef); err != nil {
		t.Fatalf("moving sibling made this run incomplete: %v", err)
	}
	if _, _, err = Listen(*second.Run, "json"); err != nil {
		t.Fatalf("run-local listen depended on sibling: %v", err)
	}
}
