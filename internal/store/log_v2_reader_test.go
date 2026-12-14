package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReadRunLogV2DistinguishesIncompleteRunFromDamagedTail(t *testing.T) {
	storage, _, err := OpenWriter(filepath.Join(t.TempDir(), "storage"))
	if err != nil {
		t.Fatal(err)
	}
	writer, runDir, err := storage.CreateRun("55555555-5555-4555-8555-555555555555")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(runDir, RunLogV2Name)
	if _, err := storage.ReadRunLogV2(runDir); !errors.Is(err, ErrRunLogIncomplete) {
		t.Fatalf("absent log=%v", err)
	}
	if err := os.WriteFile(path, []byte{}, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.ReadRunLogV2(runDir); !errors.Is(err, ErrRunLogIncomplete) {
		t.Fatalf("empty log=%v", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	first, err := NewRunLogEntryV2(1, time.Unix(1, 0), "run_created", nil, nil, []ContentRef{}, json.RawMessage(`{"run_id":"r","layout_generation":"shared"}`), "shared")
	if err != nil {
		t.Fatal(err)
	}
	written, err := writer.AppendRunLogV2(first, [][]byte{[]byte("config")}, func(RunLogEntryV2) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	prefix, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	second, err := NewRunLogEntryV2(2, time.Unix(2, 0), "run_configured", nil, nil, []ContentRef{written.Refs[0]}, json.RawMessage(`{"configuration_identity":"config"}`), "")
	if err != nil {
		t.Fatal(err)
	}
	validLine, err := json.Marshal(second)
	if err != nil {
		t.Fatal(err)
	}
	wrongSchema := second
	wrongSchema.LogSchema = "chorus-review.log-entry.v1"
	wrongSchemaLine, _ := json.Marshal(wrongSchema)
	gap := second
	gap.Sequence = 3
	gapLine, _ := json.Marshal(gap)
	repeated := second
	repeated.Sequence = 1
	repeatedLine, _ := json.Marshal(repeated)
	for _, tc := range []struct {
		name string
		tail []byte
	}{
		{"unterminated", []byte(`{"sequence":2`)},
		{"malformed", []byte("{\"sequence\":2}\n")},
		{"wrong schema", append(wrongSchemaLine, '\n')},
		{"unknown kind", append(bytes.Replace(validLine, []byte(`"run_configured"`), []byte(`"unknown_kind"`), 1), '\n')},
		{"sequence gap", append(gapLine, '\n')},
		{"sequence repeat", append(repeatedLine, '\n')},
		{"oversized line", append([]byte(strings.Repeat("x", MaxRunLogEntryBytes)), '\n')},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(path, append(append([]byte{}, prefix...), tc.tail...), 0o600); err != nil {
				t.Fatal(err)
			}
			read, err := storage.ReadRunLogV2(runDir)
			if err != nil || read.FirstUnreadable == nil || read.FirstUnreadable.Sequence != 2 || len(read.Entries) != 1 || read.Entries[0].Sequence != 1 {
				t.Fatalf("bad classification: prefix=%d first=%+v err=%v", len(read.Entries), read.FirstUnreadable, err)
			}
		})
	}
}
