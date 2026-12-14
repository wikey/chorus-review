package store

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

// Even the final member of a multi-content entry must be durable before any
// executable log fact can reference it.
func TestAppendRunLogV2PublishesFinalReferenceBeforeAnyEntryFact(t *testing.T) {
	root := filepath.Join(t.TempDir(), "store")
	last := []byte("last unique captured source")
	lastRef := ContentRef{BlobRef: fmt.Sprintf("sha256:%x", sha256.Sum256(last)), ByteLength: int64(len(last))}
	var runDir string
	checked := false
	storage, _, err := openWriter(root, func(point string) error {
		if point != "run-log.before_append" {
			return nil
		}
		bound, _, err := OpenReader(runDir)
		if err != nil {
			t.Fatal(err)
		}
		data, err := bound.ReadBlob(lastRef)
		if err != nil || !bytes.Equal(data, last) {
			t.Fatalf("last content not published before entry: %q %v", data, err)
		}
		admitted, err := bound.ReadRunLogV2(runDir)
		if !errors.Is(err, ErrRunLogIncomplete) || len(admitted.Entries) != 0 {
			t.Fatalf("last content publication wrote a log fact: %+v %v", admitted, err)
		}
		checked = true
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	writer, path, err := storage.CreateRun("11111111-1111-4111-8111-111111111111")
	if err != nil {
		t.Fatal(err)
	}
	runDir = path
	defer writer.Close()
	entry, err := NewRunLogEntryV2(1, time.Unix(1, 0), "run_created", nil, nil, []ContentRef{}, json.RawMessage(`{"run_id":"r","layout_generation":"shared"}`), "shared")
	if err != nil {
		t.Fatal(err)
	}
	published, err := writer.AppendRunLogV2(entry, [][]byte{[]byte("first unique captured source"), last}, func(fact RunLogEntryV2) error {
		if len(fact.Refs) != 2 || fact.Refs[1] != lastRef {
			return fmt.Errorf("last ref absent from admitted fact: %+v", fact.Refs)
		}
		return nil
	})
	if err != nil || !checked || len(published.Refs) != 2 {
		t.Fatalf("multi-content append: checked=%v fact=%+v err=%v", checked, published, err)
	}
}
