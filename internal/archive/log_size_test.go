package archive

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

func TestArchiveIngressRetainsTypedLocalBlobMismatchForWriteFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "payload")
	if err := os.WriteFile(path, []byte("bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, role := range []string{"blob", "state"} {
		member := outerMember{path: "payload", size: 3, dataOffset: 0}
		manifest := Manifest{PayloadByteLength: 3, Members: []ManifestMember{{Path: "payload", Role: role, ByteLength: 3, Digest: "sha256:" + strings.Repeat("0", 64)}}}
		err := invalid(3, verifyIntegrity(path, []outerMember{member}, manifest))
		var archiveErr *InvalidError
		if !errors.As(err, &archiveErr) || archiveErr.Stage != 3 || errors.Is(err, errArchiveMemberDigestMismatch) != (role == "blob") {
			t.Fatalf("role %s verification identity: %v", role, err)
		}
	}
}

func TestDecodeArchiveLogUsesLiveEntrySizeBound(t *testing.T) {
	entry := store.LogEntry{LogSchema: "chorus-review.log-entry.v1", Sequence: 1, ObservedAt: "2026-09-24T00:00:00.000000Z", Kind: "run_created", Refs: []store.ContentRef{}, Facts: json.RawMessage(`{"padding":""}`)}
	base, err := json.Marshal(entry)
	if err != nil {
		t.Fatal(err)
	}
	for _, size := range []int{store.MaxRunLogEntryBytes, store.MaxRunLogEntryBytes + 1} {
		entry.Facts = json.RawMessage(`{"padding":"` + strings.Repeat("x", size-len(base)-1) + `"}`)
		line, err := json.Marshal(entry)
		if err != nil || len(line)+1 != size {
			t.Fatalf("line size=%d want=%d err=%v", len(line)+1, size, err)
		}
		entries, err := decodeArchiveLog(bytes.NewReader(append(line, '\n')))
		if size == store.MaxRunLogEntryBytes {
			if err != nil || len(entries) != 1 {
				t.Fatalf("exact max rejected: entries=%d err=%v", len(entries), err)
			}
		} else if err == nil {
			t.Fatalf("archive admitted oversized entry: %+v", entries)
		}
	}
}
