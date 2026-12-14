package store

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestCurrentRunLayoutAdmittedOnceAcrossLockedOpenerAndFreshPerCommand(t *testing.T) {
	root := filepath.Join(t.TempDir(), "storage")
	storage, _, err := OpenWriter(root)
	if err != nil {
		t.Fatal(err)
	}
	writer, runDir, err := storage.CreateRun("88888888-8888-4888-8888-888888888888")
	if err != nil {
		t.Fatal(err)
	}
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}
	writer, err = OpenRunWriter(runDir)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	reader, _, err := OpenReader(runDir)
	if err != nil {
		t.Fatal(err)
	}
	if err = writer.ShareRunLayoutAdmission(reader); err != nil {
		t.Fatal(err)
	}
	checked := 0
	check := func() error { checked++; return nil }
	for _, bound := range []*Store{reader, writer.store, reader, writer.store} {
		if err = bound.AdmitRunLayoutOnce(runDir, check); err != nil {
			t.Fatal(err)
		}
	}
	if checked != 1 {
		t.Fatalf("same opener checked layout %d times", checked)
	}
	fresh, _, err := OpenReader(runDir)
	if err != nil {
		t.Fatal(err)
	}
	if err = fresh.AdmitRunLayoutOnce(runDir, check); err != nil || checked != 2 {
		t.Fatalf("fresh opener skipped layout: %d %v", checked, err)
	}
	failed := errors.New("earlier build")
	second, _, err := OpenReader(runDir)
	if err != nil {
		t.Fatal(err)
	}
	if e := second.AdmitRunLayoutOnce(runDir, func() error { return failed }); !errors.Is(e, failed) {
		t.Fatal(e)
	}
	if e := second.AdmitRunLayoutOnce(runDir, check); !errors.Is(e, failed) || checked != 2 {
		t.Fatalf("earlier-generation refusal was rechecked or cleared: %v %d", e, checked)
	}
}
