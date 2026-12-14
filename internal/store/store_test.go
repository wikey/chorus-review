package store

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// CreateRun builds a test-only v2 run fixture; product creation uses drafts.
func (s *Store) CreateRun(id string) (*RunWriter, string, error) {
	path := filepath.Join(s.Root(), id)
	for _, dir := range []string{path, filepath.Join(path, "blobs"), filepath.Join(path, "blobs", "sha256")} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			return nil, "", err
		}
	}
	if err := os.WriteFile(filepath.Join(path, "writer.lock"), nil, 0o600); err != nil {
		return nil, "", err
	}
	bound, err := s.BoundRun(path)
	if err != nil {
		return nil, "", err
	}
	writer, err := acquire(bound, path)
	return writer, path, err
}

func TestBlobUsesTwoSixtyTwoLayoutAndNeverOverwrites(t *testing.T) {
	root := filepath.Join(t.TempDir(), "storage")
	store, warnings, err := OpenWriter(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 0 {
		t.Fatalf("new root warnings: %#v", warnings)
	}
	ref, err := store.PutBlob([]byte("exact"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(ref.BlobRef, "sha256:") || ref.ByteLength != 5 {
		t.Fatalf("bad ref: %#v", ref)
	}
	digest := strings.TrimPrefix(ref.BlobRef, "sha256:")
	path := filepath.Join(root+".pre-run-inputs", "blobs", "sha256", digest[:2], digest[2:])
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, []byte("exact")) {
		t.Fatalf("blob = %q, %v", got, err)
	}
	assertMode(t, root, 0o700)
	assertMode(t, filepath.Dir(path), 0o700)
	assertMode(t, path, 0o600)
	second, err := store.PutBlob([]byte("exact"))
	if err != nil || second != ref {
		t.Fatalf("idempotent put = %#v, %v", second, err)
	}

	store.digest = func([]byte) string { return digest }
	if _, err := store.PutBlob([]byte("other")); !errors.Is(err, ErrCollision) {
		t.Fatalf("collision error = %v", err)
	}
}

func TestResolveBlobBoundedStopsAtLimitPlusOne(t *testing.T) {
	storage, _, err := OpenWriter(filepath.Join(t.TempDir(), "storage"))
	if err != nil {
		t.Fatal(err)
	}
	for _, size := range []int{8, 9} {
		data := bytes.Repeat([]byte("x"), size)
		ref, putErr := storage.PutBlob(data)
		if putErr != nil {
			t.Fatal(putErr)
		}
		resolved, actual, resolveErr := storage.ResolveBlobBounded(ref.BlobRef, 8)
		if size == 8 {
			if resolveErr != nil || actual != ref || !bytes.Equal(resolved, data) {
				t.Fatalf("inclusive bounded resolve=%#v %#v err=%v", resolved, actual, resolveErr)
			}
		} else if resolveErr == nil || len(resolved) != 0 || actual != (ContentRef{}) {
			t.Fatalf("oversized bounded resolve=%#v %#v err=%v", resolved, actual, resolveErr)
		}
	}
}

func TestPreRunInputReadOnlyResolution(t *testing.T) {
	root := filepath.Join(t.TempDir(), "storage")
	inputs := OpenPreRunInputs(root)
	missing := "sha256:" + strings.Repeat("0", 64)
	if _, _, err := inputs.ResolveBlobBounded(missing, 0); !os.IsNotExist(err) {
		t.Fatalf("missing object: %v", err)
	}
	for _, name := range []string{root, root + ".pre-run-inputs"} {
		if _, err := os.Stat(name); !os.IsNotExist(err) {
			t.Fatalf("read created %s: %v", name, err)
		}
	}
	storage, _, err := OpenWriter(root)
	if err != nil {
		t.Fatal(err)
	}
	empty, err := storage.PutBlob(nil)
	if err != nil {
		t.Fatal(err)
	}
	one, err := storage.PutBlob([]byte{'x'})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(root); err != nil {
		t.Fatal(err)
	}
	if data, ref, err := inputs.ResolveBlobBounded(empty.BlobRef, 0); err != nil || data == nil || len(data) != 0 || ref != empty {
		t.Fatalf("empty at zero: %v %v %v", data, ref, err)
	}
	if data, ref, err := inputs.ResolveBlobBounded(one.BlobRef, 1); err != nil || string(data) != "x" || ref != one {
		t.Fatalf("inclusive: %q %v %v", data, ref, err)
	}
	path, err := storage.BlobPath(one)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, []byte("wrong"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := inputs.ResolveBlobBounded(one.BlobRef, 0); !errors.Is(err, ErrBlobOversized) {
		t.Fatalf("intake should refuse size before digest: %v", err)
	}
	if _, _, err := inputs.ResolveBlobBounded(one.BlobRef, 5); !errors.Is(err, ErrPresentedBlobMismatch) {
		t.Fatalf("digest mismatch within limit: %v", err)
	}
	if _, _, err := storage.ResolveBlobBounded(one.BlobRef, 0); err == nil || errors.Is(err, ErrBlobOversized) || err.Error() != "blob exceeds 0 bytes" {
		t.Fatalf("legacy classification changed: %v", err)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("read created managed root: %v", err)
	}
}

func TestConcurrentBlobPublishLeavesOneExactWinner(t *testing.T) {
	store, _, err := OpenWriter(filepath.Join(t.TempDir(), "storage"))
	if err != nil {
		t.Fatal(err)
	}
	const n = 12
	var wg sync.WaitGroup
	errs := make(chan error, n)
	refs := make(chan ContentRef, n)
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ref, err := store.PutBlob([]byte("same"))
			refs <- ref
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	close(refs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	var first ContentRef
	for ref := range refs {
		if first.BlobRef == "" {
			first = ref
		} else if ref != first {
			t.Fatalf("refs differ: %#v %#v", first, ref)
		}
	}
}

func TestWriterLockIsNonblockingAndReleased(t *testing.T) {
	root := filepath.Join(t.TempDir(), "storage")
	storage, _, err := OpenWriter(root)
	if err != nil {
		t.Fatal(err)
	}
	writer, runDir, err := storage.CreateRun("33333333-3333-4333-8333-333333333333")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := OpenRunWriter(runDir); !errors.Is(err, ErrRunBusy) {
		t.Fatalf("second writer error = %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	next, err := OpenRunWriter(runDir)
	if err != nil {
		t.Fatal(err)
	}
	_ = next.Close()
}

func TestManagedDirectorySymlinkIsRejected(t *testing.T) {
	real := filepath.Join(t.TempDir(), "real")
	if err := os.Mkdir(real, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "storage")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if _, _, err := OpenWriter(link); err == nil {
		t.Fatal("managed root symlink accepted")
	}
}

func TestOpenWriterDoesNotCreateSharedCacheTree(t *testing.T) {
	root := filepath.Join(t.TempDir(), "storage")
	storage, _, err := OpenWriter(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := storage.PutBlob([]byte("managed content")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "cache")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unexpected shared cache directory: %v", err)
	}
}

func TestOpenReaderCreatesNothingAndWarnsWithoutChmod(t *testing.T) {
	root := filepath.Join(t.TempDir(), "storage")
	if _, _, err := OpenWriter(root); err != nil {
		t.Fatal(err)
	}
	runDir := filepath.Join(root, "44444444-4444-4444-8444-444444444444")
	if err := os.Mkdir(runDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root, 0o755); err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, root)
	reader, warnings, err := OpenReader(runDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) == 0 || warnings[0].Path != root {
		t.Fatalf("missing mode warning: %#v", warnings)
	}
	if reader.Root() != root {
		t.Fatalf("reader root = %q, want %q", reader.Root(), root)
	}
	after := snapshot(t, root)
	if !equalMap(before, after) {
		t.Fatalf("reader changed tree: before=%v after=%v", before, after)
	}
	assertMode(t, root, 0o755)

	missing := filepath.Join(root, "runs", "missing")
	if _, _, err := OpenReader(missing); err == nil {
		t.Fatal("missing run accepted")
	}
	if _, err := os.Stat(missing); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("reader created missing path: %v", err)
	}
}

func assertMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != want {
		t.Fatalf("%s mode = %o, want %o", path, got, want)
	}
}

func snapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	if err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		out[rel] = info.Mode().String()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func equalMap(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for key, value := range a {
		if b[key] != value {
			return false
		}
	}
	return true
}
