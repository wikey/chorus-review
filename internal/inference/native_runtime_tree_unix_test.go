//go:build darwin || linux

package inference

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNativeRuntimeTree057(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "bin"), 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "entry.js")
	const body = "approved fixture body\n"
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "bin", "entry")
	if err := os.Symlink("../entry.js", link); err != nil {
		t.Fatal(err)
	}
	want := NativeRuntimeTree{
		Root: root, ShapeSHA256: digestHex([]byte("d\tbin\t\nl\tbin/entry\t../entry.js\nf\tentry.js\t\n")),
		ContentsSHA256: digestHex([]byte("entry.js\t" + digestHex([]byte(body))[len("sha256:"):] + "\n")),
	}
	check := func() NativeRuntimeTree { return observeNativeRuntimeTree(t.Context(), root, want) }
	if got := check(); got != want {
		t.Fatalf("exact sealed fixture did not match: %+v", got)
	}
	extra := filepath.Join(root, "unlisted.js")
	if err := os.WriteFile(extra, []byte("not an approved input"), 0000); err != nil {
		t.Fatal(err)
	}
	if got := check(); got.ShapeSHA256 == "" || got.ShapeSHA256 == want.ShapeSHA256 || got.ContentsSHA256 != "" {
		t.Fatal("an unlisted name did not prevent every content observation")
	}
	if err := os.Remove(extra); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("different"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := check(); got.ShapeSHA256 != want.ShapeSHA256 || got.ContentsSHA256 == "" || got.ContentsSHA256 == want.ContentsSHA256 {
		t.Fatal("shape and content drift did not remain independent")
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../../escaped.js", link); err != nil {
		t.Fatal(err)
	}
	if got := check(); got != (NativeRuntimeTree{}) {
		t.Fatal("an outside link became observable runtime evidence")
	}
}

func TestPinnedPiRuntimeTree057(t *testing.T) {
	root := os.Getenv("CHORUS057_TEST_PINNED_PI_TREE")
	if root == "" {
		t.Skip("no exact independently sealed Pi tree selected")
	}
	want := NativeRuntimeTree{
		Root:           root,
		ShapeSHA256:    "sha256:7acab3983e9e555e2f780f43c5e20ba1d969c43c25b8bb66d03796e8d152dcba",
		ContentsSHA256: "sha256:f3cdb2aa9dc34f95da54da43ba85e3e895ed9ec956bfd15a0fd8cda32cdb345e",
	}
	if got := observeNativeRuntimeTree(t.Context(), root, want); got != want {
		t.Fatalf("observed package does not match the independently sealed Pi closure: shape=%v content=%v", got.ShapeSHA256 == want.ShapeSHA256, got.ContentsSHA256 == want.ContentsSHA256)
	}
}
