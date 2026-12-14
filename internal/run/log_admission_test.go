package run

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/store"
)

func TestCapturedManifestReaderDoesNotRehashAdmittedContent(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate manifest reader")
	}
	data, err := os.ReadFile(filepath.Join(filepath.Dir(file), "state.go"))
	if err != nil {
		t.Fatal(err)
	}
	source := string(data)
	start := strings.Index(source, "func validateCapturedManifestV2(")
	end := strings.Index(source, "func contentRefForCapturedBytes(")
	if start < 0 || end <= start {
		t.Fatal("manifest reader boundary moved; refresh this assertion")
	}
	for _, forbidden := range []string{"contentRefForCapturedBytes(data)", "sha256.Sum256("} {
		if strings.Contains(source[start:end], forbidden) {
			t.Fatalf("manifest reader re-admitted resolved content: %s", forbidden)
		}
	}
}

func TestReadReducedRunLogV2ClassifiesFirstMissingFactAtAdmission(t *testing.T) {
	storage, _, err := store.OpenWriter(filepath.Join(t.TempDir(), "storage"))
	if err != nil {
		t.Fatal(err)
	}
	writer, runDir, err := createRunFixture(storage, "66666666-6666-4666-8666-666666666666")
	if err != nil {
		t.Fatal(err)
	}
	first, err := store.NewRunLogEntryV2(1, time.Unix(1, 0), "run_created", nil, nil, []store.ContentRef{}, json.RawMessage(`{"run_id":"r","revision":1,"pre_dispatch_blocked":false,"layout_generation":"chorus-review.layout.run-local.v3","configuration_artifact_type":"chorus-review.configuration-resolution.v8","source_count":0,"source_base_dir":"/fixture"}`), RunLocalLayoutGeneration)
	if err != nil {
		t.Fatal(err)
	}
	configuration := []byte(`{"configuration_resolution_schema":"chorus-review.configuration-resolution.v8"}`)
	written, err := writer.AppendRunLogV2(first, [][]byte{configuration, configuration, configuration, configuration, configuration, configuration, configuration, configuration, configuration}, func(entry store.RunLogEntryV2) error {
		_, reduceErr := ReduceRunLog([]store.RunLogEntryV2{entry})
		return reduceErr
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	// Simulate a damaged external log: wire-valid, but missing the identity
	// needed by the second kind's reducer. No content is read for this verdict.
	second, err := store.NewRunLogEntryV2(2, time.Unix(2, 0), "run_configured", nil, nil, []store.ContentRef{written.Refs[0]}, json.RawMessage(`{}`), "")
	if err != nil {
		t.Fatal(err)
	}
	line, err := json.Marshal(second)
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(filepath.Join(runDir, store.RunLogV2Name), os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write(append(line, '\n')); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	reader, _, err := store.OpenReader(runDir)
	if err != nil {
		t.Fatal(err)
	}
	admitted, err := ReadReducedRunLogV2(reader, runDir)
	if err != nil || admitted.FirstUnreadable == nil || admitted.FirstUnreadable.Sequence != 2 || !strings.Contains(admitted.FirstUnreadable.Reason, "configuration_identity") || len(admitted.Entries) != 1 || admitted.State.RunID != "r" || admitted.State.LastSequence != 1 {
		t.Fatalf("semantic admission=%+v err=%v", admitted, err)
	}
}
