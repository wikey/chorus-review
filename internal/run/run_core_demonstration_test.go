package run_test

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/wikey/chorus-review/internal/cli"
	"github.com/wikey/chorus-review/internal/report"
	"github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
)

type describedReportReader struct {
	*store.Store
	reads, resolves map[string]int
}

func (r describedReportReader) ReadBlob(ref store.ContentRef) ([]byte, error) {
	r.reads[ref.BlobRef]++
	return r.Store.ReadBlob(ref)
}
func (r describedReportReader) ResolveBlob(ref string) ([]byte, store.ContentRef, error) {
	r.resolves[ref]++
	return r.Store.ResolveBlob(ref)
}

func TestDescribedOperationUsesShippedHandlersAndGenericObservation(t *testing.T) {
	run.RunCoreDescribedOperationCase(t, func(ctx context.Context, args []string, out, diagnostic io.Writer, service run.Service, executable string) int {
		return (cli.Handler{Service: service, ExecutablePath: func() (string, error) { return executable, nil }}).Run(ctx, args, out, diagnostic)
	}, func(t *testing.T, path string, selected store.ContentRef, expected []byte, poison store.ContentRef) {
		reader, _, err := store.OpenReader(path)
		if err != nil {
			t.Fatal(err)
		}
		admitted, err := run.ReadReducedRunLogV2(reader, path)
		if err != nil || admitted.FirstUnreadable != nil {
			t.Fatal(err)
		}
		wire, err := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
		if err != nil {
			t.Fatal(err)
		}
		entries := make([]store.LogEntry, 0, len(admitted.Entries))
		outcomes := map[string]string{}
		results := map[string]store.ContentRef{}
		for name, step := range admitted.State.Steps {
			outcomes[name] = step.Outcome
			if step.Result != nil {
				results[name] = *step.Result
			}
		}
		for _, entry := range admitted.Entries {
			entries = append(entries, store.LogEntry{Sequence: entry.Sequence, Kind: entry.Kind, Refs: entry.Refs})
		}
		spy := describedReportReader{Store: reader, reads: map[string]int{}, resolves: map[string]int{}}
		body, err := report.Render(report.Snapshot{RunDir: path, State: run.StateFromReducedRunLogV2(admitted.State), LogBytes: wire, Log: entries, LogIsV2: true, Identity: admitted.Identity, StepOutcomes: outcomes, StepResults: results, Blobs: spy})
		if err != nil || !bytes.Contains(body, []byte(selected.BlobRef)) || spy.reads[selected.BlobRef] == 0 || spy.reads[poison.BlobRef] != 0 || spy.resolves[poison.BlobRef] != 0 {
			t.Fatalf("description-free REPORT selected bytes/opaque child: %v reads=%v resolves=%v", err, spy.reads, spy.resolves)
		}
		got, err := reader.ReadBlob(selected)
		if err != nil || !bytes.Equal(got, expected) {
			t.Fatal("linked admitted result bytes differ", err)
		}
	})
}
