package store

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAppendRunLogV2ExactSizeAndOversizeBeforeWriting(t *testing.T) {
	storage, _, err := OpenWriter(filepath.Join(t.TempDir(), "store"))
	if err != nil {
		t.Fatal(err)
	}
	writer, runDir, err := storage.CreateRun("44444444-4444-4444-8444-444444444444")
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	first, err := NewRunLogEntryV2(1, time.Unix(1, 0), "run_created", nil, nil, []ContentRef{}, json.RawMessage(`{"run_id":"r","layout_generation":"shared"}`), "shared")
	if err != nil {
		t.Fatal(err)
	}
	written, err := writer.AppendRunLogV2(first, [][]byte{[]byte("artifact")}, func(RunLogEntryV2) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	second, err := NewRunLogEntryV2(2, time.Unix(2, 0), "artifact_published", nil, nil, []ContentRef{written.Refs[0]}, json.RawMessage(`{"step":"s","artifact_type":"type","padding":""}`), "")
	if err != nil {
		t.Fatal(err)
	}
	base, err := json.Marshal(second)
	if err != nil {
		t.Fatal(err)
	}
	second.Facts["padding"] = strings.Repeat("x", MaxRunLogEntryBytes-len(base)-1)
	line, err := json.Marshal(second)
	if err != nil || len(line)+1 != MaxRunLogEntryBytes {
		t.Fatalf("line length=%d, err=%v", len(line)+1, err)
	}
	if _, err := writer.AppendRunLogV2(second, nil, func(RunLogEntryV2) error { return nil }); err != nil {
		t.Fatalf("exact maximum refused: %v", err)
	}
	path := filepath.Join(runDir, RunLogV2Name)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	oversized, err := NewRunLogEntryV2(3, time.Unix(3, 0), "artifact_published", nil, nil, []ContentRef{written.Refs[0]}, json.RawMessage(`{"step":"s","artifact_type":"type"}`), "")
	if err != nil {
		t.Fatal(err)
	}
	oversized.Facts["padding"] = strings.Repeat("x", MaxRunLogEntryBytes)
	if _, err := writer.AppendRunLogV2(oversized, [][]byte{[]byte("unpublished oversized content")}, func(RunLogEntryV2) error { return nil }); err == nil || !strings.Contains(err.Error(), "65536") || !strings.Contains(err.Error(), "step s") {
		t.Fatalf("oversized entry not refused with step/size: %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("oversized entry changed log: err=%v", err)
	}
	digest := sha256.Sum256([]byte("unpublished oversized content"))
	if _, _, err := storage.ResolveBlob(fmt.Sprintf("sha256:%x", digest)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("oversized entry published orphan content: %v", err)
	}
}
