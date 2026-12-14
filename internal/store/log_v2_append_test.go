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

func TestAppendRunLogV2PublishesContentFirstAndAppendsInPlace(t *testing.T) {
	root := filepath.Join(t.TempDir(), "store")
	content := []byte("owned content")
	var runDir string
	var seenBeforeAppend bool
	storage, _, err := openWriter(root, func(point string) error {
		if point == "run-log.before_append" {
			seenBeforeAppend = true
			entries, err := os.ReadDir(filepath.Join(runDir, "blobs", "sha256"))
			if err != nil || len(entries) == 0 {
				t.Errorf("content not published before append: entries=%v err=%v", entries, err)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	writer, runDir, err := storage.CreateRun("11111111-1111-4111-8111-111111111111")
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	first, err := NewRunLogEntryV2(1, time.Unix(1, 0), "run_created", nil, nil, []ContentRef{}, json.RawMessage(`{"run_id":"r","layout_generation":"shared"}`), "shared")
	if err != nil {
		t.Fatal(err)
	}
	admit := func(entry RunLogEntryV2) error {
		if len(entry.Refs) != 1 {
			return errors.New("missing published ref")
		}
		return nil
	}
	written, err := writer.AppendRunLogV2(first, [][]byte{content}, admit)
	if err != nil || !seenBeforeAppend || len(written.Refs) != 1 {
		t.Fatalf("first append=%#v err=%v before=%v", written, err, seenBeforeAppend)
	}
	bound, err := storage.BoundRun(runDir)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := bound.ReadBlob(written.Refs[0]); err != nil || !bytes.Equal(got, content) {
		t.Fatalf("published content=%q err=%v", got, err)
	}
	logPath := filepath.Join(runDir, "run-log.jsonl")
	prior, err := os.Stat(logPath)
	if err != nil {
		t.Fatal(err)
	}
	second, err := NewRunLogEntryV2(2, time.Unix(2, 0), "run_configured", nil, nil, []ContentRef{written.Refs[0]}, json.RawMessage(`{"configuration_identity":"c"}`), "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.AppendRunLogV2(second, nil, admit); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(logPath)
	if err != nil || !os.SameFile(prior, after) {
		t.Fatalf("append replaced log file: before=%v after=%v err=%v", prior, after, err)
	}
	log, err := os.ReadFile(logPath)
	if err != nil || len(bytes.Split(bytes.TrimSuffix(log, []byte("\n")), []byte("\n"))) != 2 || !bytes.HasSuffix(log, []byte("\n")) {
		t.Fatalf("incomplete v2 prefix=%s err=%v", log, err)
	}
	if _, err := OpenRunWriter(runDir); !errors.Is(err, ErrRunBusy) {
		t.Fatalf("concurrent writer=%v", err)
	}
}

func TestAppendRunLogV2ReopenRefusesTornTailRatherThanRepair(t *testing.T) {
	storage, _, err := OpenWriter(filepath.Join(t.TempDir(), "store"))
	if err != nil {
		t.Fatal(err)
	}
	writer, runDir, err := storage.CreateRun("33333333-3333-4333-8333-333333333333")
	if err != nil {
		t.Fatal(err)
	}
	first, err := NewRunLogEntryV2(1, time.Unix(1, 0), "run_created", nil, nil, []ContentRef{}, json.RawMessage(`{"run_id":"r","layout_generation":"shared"}`), "shared")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.AppendRunLogV2(first, [][]byte{[]byte("configuration")}, func(RunLogEntryV2) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(runDir, RunLogV2Name)
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write([]byte(`{"sequence":2`)); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenRunWriter(runDir)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	second, err := NewRunLogEntryV2(2, time.Unix(2, 0), "run_configured", nil, nil, []ContentRef{}, json.RawMessage(`{"configuration_identity":"c"}`), "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reopened.AppendRunLogV2(second, [][]byte{[]byte("other")}, func(RunLogEntryV2) error { return nil }); err == nil {
		t.Fatal("torn tail accepted")
	} else {
		var damaged *RunLogDamageV2
		if !errors.As(err, &damaged) || damaged.Sequence != 2 {
			t.Fatalf("torn tail position=%v", err)
		}
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("torn log changed: before=%q after=%q err=%v", before, after, err)
	}
}

func TestAppendRunLogV2RefusesInvalidEntryBeforePublication(t *testing.T) {
	storage, _, err := OpenWriter(filepath.Join(t.TempDir(), "store"))
	if err != nil {
		t.Fatal(err)
	}
	writer, runDir, err := storage.CreateRun("22222222-2222-4222-8222-222222222222")
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	entry, err := NewRunLogEntryV2(1, time.Unix(1, 0), "run_created", nil, nil, []ContentRef{}, json.RawMessage(`{"run_id":"r","layout_generation":"shared"}`), "shared")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.AppendRunLogV2(entry, [][]byte{[]byte("inert")}, func(RunLogEntryV2) error { return errors.New("missing reducer fact") }); err == nil {
		t.Fatal("invalid entry accepted")
	}
	if _, err := os.Stat(filepath.Join(runDir, "run-log.jsonl")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("invalid entry created log: %v", err)
	}
	entry.Sequence = 2
	if _, err := writer.AppendRunLogV2(entry, nil, func(RunLogEntryV2) error { return nil }); err == nil || !strings.Contains(err.Error(), "sequence") {
		t.Fatalf("out of order entry accepted: %v", err)
	}
}
