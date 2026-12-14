package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestPublishLogReportReplacesOnlyWithCompleteRenderUnderWriterLock(t *testing.T) {
	root := filepath.Join(t.TempDir(), "storage")
	storage, _, err := OpenWriter(root)
	if err != nil {
		t.Fatal(err)
	}
	writer, runDir, err := storage.CreateRun("55555555-5555-4555-8555-555555555555")
	if err != nil {
		t.Fatal(err)
	}
	bound, err := storage.BoundRun(runDir)
	if err != nil {
		t.Fatal(err)
	}
	blob, err := bound.PutBlob([]byte("evidence"))
	if err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, root)
	if _, err := PublishLogReport(runDir, func(ReportInput) ([]byte, error) { return []byte("stale"), nil }); !errors.Is(err, ErrRunBusy) {
		t.Fatalf("busy writer error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(runDir, "report.md")); !os.IsNotExist(err) {
		t.Fatalf("busy publication created report: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	var seen ReportInput
	path, err := PublishLogReport(runDir, func(input ReportInput) ([]byte, error) {
		seen = input
		if data, err := input.Blobs.ReadBlob(blob); err != nil || string(data) != "evidence" {
			t.Fatalf("blob read = %q, %v", data, err)
		}
		return []byte("# report one\n"), nil
	})
	if err != nil || path != filepath.Join(runDir, "report.md") {
		t.Fatalf("publish = %q, %v", path, err)
	}
	if seen.RunDir != runDir || seen.Blobs == nil {
		t.Fatalf("run-local report input = %#v", seen)
	}
	assertMode(t, path, 0o600)
	if got, _ := os.ReadFile(path); string(got) != "# report one\n" {
		t.Fatalf("report = %q", got)
	}
	after := snapshot(t, root)
	for name, mode := range before {
		if after[name] != mode {
			t.Fatalf("publication changed managed path %s", name)
		}
	}
	if _, err := PublishLogReport(runDir, func(ReportInput) ([]byte, error) { return nil, errors.New("render failed") }); err == nil {
		t.Fatal("render failure accepted")
	}
	if got, _ := os.ReadFile(path); string(got) != "# report one\n" {
		t.Fatalf("failed render replaced report: %q", got)
	}
	if _, err := PublishLogReport(runDir, func(ReportInput) ([]byte, error) { return []byte("# report two\n"), nil }); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != "# report two\n" {
		t.Fatalf("report = %q", got)
	}
	held, err := OpenRunWriter(runDir)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	if _, err := PublishLogReport(runDir, func(ReportInput) ([]byte, error) { return []byte("x"), nil }); !errors.Is(err, ErrRunBusy) {
		t.Fatalf("held writer error = %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != "# report two\n" {
		t.Fatalf("busy publication replaced report: %q", got)
	}
}
