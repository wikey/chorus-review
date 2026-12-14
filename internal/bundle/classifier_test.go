package bundle

import (
	"reflect"
	"testing"
)

func TestExpectedTreeAndDifferenceOrder(t *testing.T) {
	tree, err := ExpectedTree(validManifest())
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"", "bin", "share", "share/chorus-review", "share/chorus-review/config", "bundle-manifest.json", "bin/chorus-review"} {
		if _, ok := tree[path]; !ok {
			t.Fatalf("missing expected node %q", path)
		}
	}
	d := []Difference{{Class: "digest", Path: "a"}, {Class: "missing", Path: "z"}, {Class: "missing", Path: "a"}, {Class: "extra", Path: "b"}}
	SortDifferences(d)
	got := []string{d[0].Class + ":" + d[0].Path, d[1].Class + ":" + d[1].Path, d[2].Class + ":" + d[2].Path, d[3].Class + ":" + d[3].Path}
	want := []string{"missing:a", "missing:z", "extra:b", "digest:a"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}
