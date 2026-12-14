package run

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/store"
)

func TestRunLogProducerAdmitsOnePrefixPerWriterAndRollsBackPreappendFailure(t *testing.T) {
	storage, _, err := store.OpenWriter(filepath.Join(t.TempDir(), "storage"))
	if err != nil {
		t.Fatal(err)
	}
	writer, runDir, err := createRunFixture(storage, "77777777-7777-4777-8777-777777777777")
	if err != nil {
		t.Fatal(err)
	}
	storage, err = storage.BoundRun(runDir)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := storage.PutBlob([]byte(`{"configuration_resolution_schema":"chorus-review.configuration-resolution.v8"}`))
	if err != nil {
		t.Fatal(err)
	}
	first := reducedTestEntry(t, 1, "run_created", `{"run_id":"r","layout_generation":"chorus-review.layout.run-local.v3"}`, ref)
	if _, err := writer.AppendRunLogV2(first, nil, func(entry store.RunLogEntryV2) error {
		_, e := ReduceRunLog([]store.RunLogEntryV2{entry})
		return e
	}); err != nil {
		t.Fatal(err)
	}
	producer, err := runLogProducerFor(writer, storage, runDir)
	if err != nil || producer.state.LastSequence != 1 || writer.RunLogV2Session() != producer {
		t.Fatalf("initial session=%p err=%v", producer, err)
	}
	// Facts are admitted before line-size enforcement. A rejected append may
	// not advance the writer-local projection or leave a partial log line.
	before, err := os.ReadFile(filepath.Join(runDir, store.RunLogV2Name))
	if err != nil {
		t.Fatal(err)
	}
	at := time.Unix(10, 0)
	step, stage := "options", "options"
	err = appendAdmittedRunLogV2(writer, storage, runDir, at, "stage_started", &stage, &step, []store.ContentRef{}, map[string]any{"stage": stage, "step": step, "initial_input_count": 0, "padding": strings.Repeat("x", store.MaxRunLogEntryBytes)})
	if err == nil || !strings.Contains(err.Error(), "entry size") || producer.state.LastSequence != 1 {
		t.Fatalf("preappend failure advanced projection: seq=%d err=%v", producer.state.LastSequence, err)
	}
	after, err := os.ReadFile(filepath.Join(runDir, store.RunLogV2Name))
	if err != nil || string(before) != string(after) {
		t.Fatalf("oversized append changed log: %v", err)
	}
	if err := ensureStageStartedRunLogV2(writer, storage, runDir, at, stage, step); err != nil || producer.state.LastSequence != 2 || writer.RunLogV2Session() != producer {
		t.Fatalf("retry at exact next sequence failed: seq=%d err=%v", producer.state.LastSequence, err)
	}
	if err := appendAdmittedRunLogV2(writer, storage, runDir, at, "stage_finished", &stage, &step, []store.ContentRef{}, map[string]string{"stage": stage, "step": step, "outcome": "completed"}); err == nil || producer.state.LastSequence != 2 {
		t.Fatalf("semantic refusal changed projection: seq=%d err=%v", producer.state.LastSequence, err)
	}
	if err := writer.Close(); err != nil || writer.RunLogV2Session() != nil {
		t.Fatalf("closed writer retained projection: %v", err)
	}
	reopened, err := store.OpenRunWriter(runDir)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	second, err := runLogProducerFor(reopened, storage, runDir)
	if err != nil || second == producer || second.state.LastSequence != 2 || second.state.Steps[step].Status != "open" {
		t.Fatalf("reopened writer did not admit its actual prefix: %+v err=%v", second, err)
	}
	if err := appendAdmittedRunLogV2(reopened, storage, runDir, at, "stage_finished", &stage, &step, []store.ContentRef{ref}, map[string]string{"stage": stage, "step": step, "outcome": "completed"}); err != nil || second.state.LastSequence != 3 {
		t.Fatalf("reopened writer failed to append after one admission: seq=%d err=%v", second.state.LastSequence, err)
	}
}

func TestWaveSettlementSessionRefusesDuplicateAndReopensAtNextSequence(t *testing.T) {
	storage, _, err := store.OpenWriter(filepath.Join(t.TempDir(), "storage"))
	if err != nil {
		t.Fatal(err)
	}
	writer, runDir, err := createRunFixture(storage, "77777777-7777-4777-8777-777777777777")
	if err != nil {
		t.Fatal(err)
	}
	storage, err = storage.BoundRun(runDir)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := storage.PutBlob([]byte(`{"configuration_resolution_schema":"chorus-review.configuration-resolution.v8"}`))
	if err != nil {
		t.Fatal(err)
	}
	first := reducedTestEntry(t, 1, "run_created", `{"run_id":"r","layout_generation":"chorus-review.layout.run-local.v3"}`, ref)
	if _, err := writer.AppendRunLogV2(first, nil, func(entry store.RunLogEntryV2) error {
		_, e := ReduceRunLog([]store.RunLogEntryV2{entry})
		return e
	}); err != nil {
		t.Fatal(err)
	}
	at := time.Unix(10, 0)
	if err := ensureStageStartedRunLogV2(writer, storage, runDir, at, "options", "options"); err != nil {
		t.Fatal(err)
	}
	if err := emitSettledWaveRunLogV2(writer, storage, runDir, at, "options", "options", "wave-1"); err != nil {
		t.Fatal(err)
	}
	if err := emitSettledWaveRunLogV2(writer, storage, runDir, at, "options", "options", "wave-1"); err == nil {
		t.Fatal("duplicate settlement did not fail before append")
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := store.OpenRunWriter(runDir)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	producer, err := runLogProducerFor(reopened, storage, runDir)
	if err != nil || producer.state.LastSequence != 3 || producer.state.Waves["wave-1"].Status != "complete" {
		t.Fatalf("failed duplicate poisoned or erased admitted prefix: %+v err=%v", producer, err)
	}
	if err := emitSettledWaveRunLogV2(reopened, storage, runDir, at, "options", "options", "wave-2"); err != nil || producer.state.LastSequence != 4 || producer.state.Steps["options"].Status != "open" {
		t.Fatalf("next wave could not settle after reopen: %+v err=%v", producer, err)
	}
}

func TestRunLogProducerHasOneSemanticPrefixAdmissionSite(t *testing.T) {
	_, path, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate producer source")
	}
	dir := filepath.Dir(path)
	for _, tc := range []struct {
		file string
		want int
	}{
		{"log_producer.go", 1},
		{"log_interruption.go", 0},
		{"deliberation.go", 0},
		{"assignment_recovery.go", 0},
		{"review_control_current.go", 0},
		{"review_recovery_materialize.go", 0},
	} {
		file, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, tc.file), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		ast.Inspect(file, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			if name, ok := call.Fun.(*ast.Ident); ok && name.Name == "ReadReducedRunLogV2" {
				count++
			}
			return true
		})
		if count != tc.want {
			t.Errorf("%s admits the existing prefix %d times, want %d", tc.file, count, tc.want)
		}
	}
}
