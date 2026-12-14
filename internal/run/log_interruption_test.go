package run

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/store"
)

func TestNextWriterOpenerRecordsInterruptedV2DispatchOnce(t *testing.T) {
	root := t.TempDir()
	selection, _ := fixtureSelection(t, root, buildFixture(t), "review")
	result, err := (Service{NewID: func() (string, error) { return testRunID, nil }}).Sing(context.Background(), newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection).Input)
	if err != nil || result.Run == nil {
		t.Fatalf("sing=%+v err=%v", result, err)
	}
	storage, _, err := store.OpenReader(*result.Run)
	if err != nil {
		t.Fatal(err)
	}
	writer, err := store.OpenRunWriter(*result.Run)
	if err != nil {
		t.Fatal(err)
	}
	prefix, err := ReadReducedRunLogV2(storage, *result.Run)
	if err != nil || prefix.FirstUnreadable != nil || len(prefix.State.Calls) == 0 {
		t.Fatalf("initial v2 prefix=%+v err=%v", prefix, err)
	}
	call := prefix.State.Calls[0]
	attemptID := "simulated-inflight"
	entry := reducedTestEntry(t, len(prefix.Entries)+1, "attempt_started", fmt.Sprintf(`{"step":%q,"attempt_id":%q,"target":%q}`, call.Step, attemptID, call.Target), call.Request, call.Assignment, call.Wave)
	if _, err = writer.AppendRunLogV2(entry, nil, func(value store.RunLogEntryV2) error { return prefix.State.applyEntry(value) }); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		opener, _, _, _, _, err := openLockedRun(*result.Run)
		if err != nil {
			t.Fatal(err)
		}
		if err := opener.Close(); err != nil {
			t.Fatal(err)
		}
	}
	admitted, err := ReadReducedRunLogV2(storage, *result.Run)
	if err != nil || admitted.FirstUnreadable != nil || len(admitted.Entries) != len(prefix.Entries)+2 || admitted.State.Attempts[attemptID].Outcome != "interrupted" {
		t.Fatalf("next opener failed to record exactly one interruption: %+v err=%v", admitted, err)
	}
}

func TestNextWriterOpenerRefusesDamagedV2TailWithoutRepair(t *testing.T) {
	root := t.TempDir()
	selection, _ := fixtureSelection(t, root, buildFixture(t), "review")
	result, err := (Service{NewID: func() (string, error) { return testRunID, nil }}).Sing(context.Background(), newCurrentReviewFixture(t, filepath.Join(root, "storage"), selection).Input)
	if err != nil || result.Run == nil {
		t.Fatalf("sing=%+v err=%v", result, err)
	}
	path := filepath.Join(*result.Run, store.RunLogV2Name)
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = file.WriteString(`{"sequence":`); err != nil {
		t.Fatal(err)
	}
	if err = file.Close(); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	_, _, _, _, _, err = openLockedRun(*result.Run)
	if err == nil || !strings.Contains(err.Error(), "sequence") {
		t.Fatalf("damaged log error=%v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("opener repaired or changed a torn tail: %v", err)
	}
}

func TestRecordInterruptedRunLogV2OnlyForUnfinishedDispatch(t *testing.T) {
	storage, _, err := store.OpenWriter(filepath.Join(t.TempDir(), "storage"))
	if err != nil {
		t.Fatal(err)
	}
	writer, runDir, err := createRunFixture(storage, "88888888-8888-4888-8888-888888888888")
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	storage, err = storage.BoundRun(runDir)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := storage.PutBlob([]byte("request"))
	if err != nil {
		t.Fatal(err)
	}
	configuration := mustBlob(t, storage, `{"configuration_resolution_schema":"chorus-review.configuration-resolution.v8"}`)
	entries := []store.RunLogEntryV2{
		reducedTestEntry(t, 1, "run_created", `{"run_id":"r","layout_generation":"chorus-review.layout.run-local.v3"}`, ref, ref, ref, ref, ref, ref, ref, configuration, ref),
		reducedTestEntry(t, 2, "run_configured", `{"configuration_identity":"config"}`, configuration, ref, ref),
		reducedTestEntry(t, 3, "stage_started", `{"stage":"review","step":"review-1"}`),
		reducedTestEntry(t, 4, "call_authorized", `{"step":"review-1","role":"critic","target":"t1","compatible_targets":["t1"]}`, ref, ref, ref),
		reducedTestEntry(t, 5, "attempt_started", `{"step":"review-1","attempt_id":"a-1","target":"t1"}`, ref, ref, ref),
	}
	entries = append(entries[:3], append(bornCallRows(t, ref, ref), entries[3:]...)...)
	for i := range entries {
		entries[i].Sequence = i + 1
	}
	var prefix []store.RunLogEntryV2
	for _, entry := range entries {
		written, err := writer.AppendRunLogV2(entry, nil, func(candidate store.RunLogEntryV2) error {
			_, e := ReduceRunLog(append(append([]store.RunLogEntryV2{}, prefix...), candidate))
			return e
		})
		if err != nil {
			t.Fatal(err)
		}
		prefix = append(prefix, written)
	}
	for i := 0; i < 2; i++ {
		if err := RecordInterruptedRunLogV2(writer, storage, runDir, time.Unix(10, 0)); err != nil {
			t.Fatal(err)
		}
	}
	admitted, err := ReadReducedRunLogV2(storage, runDir)
	if err != nil || admitted.FirstUnreadable != nil || len(admitted.Entries) != 8 || admitted.Entries[7].Kind != "process_interrupted" || admitted.State.Attempts["a-1"].Outcome != "interrupted" {
		t.Fatalf("interruption duplicated, lost or unadmitted: %+v err=%v", admitted, err)
	}
}
