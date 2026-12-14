package store

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestTrustedRunBlobReaderHasNoIdentityReconciliation(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate store reader")
	}
	data, err := os.ReadFile(filepath.Join(filepath.Dir(file), "store.go"))
	if err != nil {
		t.Fatal(err)
	}
	source := string(data)
	start := strings.Index(source, "func (s *Store) ReadBlob(ref ContentRef)")
	end := strings.Index(source, "func (s *Store) TrustedBlobRef(")
	boundary := strings.Index(source, "func (s *Store) ReadState(")
	if start < 0 || end <= start || boundary <= end {
		t.Fatal("trusted resolver boundary moved; refresh this source assertion")
	}
	body := source[start:end]
	for _, forbidden := range []string{"s.digest(", "sha256.Sum256(", "ref.ByteLength"} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("run-local resolver recomputes admitted identity: %s", forbidden)
		}
	}
	for _, forbidden := range []string{"s.digest(", "sha256.Sum256("} {
		if strings.Contains(source[end:boundary], forbidden) {
			t.Fatalf("string-only trusted resolver rehashes admitted content: %s", forbidden)
		}
	}
}

func TestPresentedBlobMismatchIsNotWriteCollision(t *testing.T) {
	storage, _, err := OpenWriter(filepath.Join(t.TempDir(), "storage"))
	if err != nil {
		t.Fatal(err)
	}
	ref, err := storage.PutBlob([]byte("presented"))
	if err != nil {
		t.Fatal(err)
	}
	path, err := storage.BlobPath(ref)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("different"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := storage.ResolveBlob(ref.BlobRef); !errors.Is(err, ErrPresentedBlobMismatch) || errors.Is(err, ErrCollision) {
		t.Fatalf("presented-source mismatch classified as a write collision: %v", err)
	}
}

func TestReadBlobTrustsRunContentAfterPublication(t *testing.T) {
	storage, _, err := OpenWriter(filepath.Join(t.TempDir(), "storage"))
	if err != nil {
		t.Fatal(err)
	}
	original := []byte("exact content")
	ref, err := storage.PutBlob(original)
	if err != nil {
		t.Fatal(err)
	}
	storage.digest = func([]byte) string { panic("read rehashed admitted content") }
	if got, err := storage.ReadBlob(ref); err != nil || !bytes.Equal(got, original) {
		t.Fatalf("trusted read=%q err=%v", got, err)
	}
	path, err := storage.BlobPath(ref)
	if err != nil {
		t.Fatal(err)
	}
	changed := []byte("changed content, new size")
	if err := os.WriteFile(path, changed, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := storage.ReadBlob(ref); err != nil || !bytes.Equal(got, changed) {
		t.Fatalf("resolver recomputed identity after admission: got=%q err=%v", got, err)
	}
	if known, err := storage.TrustedBlobRef(ref.BlobRef); err != nil || known.BlobRef != ref.BlobRef || known.ByteLength != int64(len(changed)) {
		t.Fatalf("trusted string-only reference did not use stored length: %+v err=%v", known, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.ReadBlob(ref); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing content error=%v", err)
	}
	if _, err := storage.TrustedBlobRef(ref.BlobRef); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing string-only reference error=%v", err)
	}
}
