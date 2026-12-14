package cli

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

func TestReportReadsReductionAfterStoredStateDeletionAndLabelsDamagedTail(t *testing.T) {
	root := t.TempDir()
	args := fixtureArgs(t, root, "ok")
	var stdout, stderr bytes.Buffer
	if code := Run(context.Background(), append([]string{"sing"}, args...), &stdout, &stderr); code != 0 {
		t.Fatalf("sing: %d %s", code, stderr.String())
	}
	result := decodeResult(t, stdout.Bytes())
	runDir := result["run"].(string)
	old, err := os.ReadFile(filepath.Join(runDir, "report.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, obsolete := range []string{"state.yaml", "log.jsonl"} {
		if _, err := os.Lstat(filepath.Join(runDir, obsolete)); !os.IsNotExist(err) {
			t.Fatalf("removed cache %s reappeared: %v", obsolete, err)
		}
	}
	_, err = store.PublishLogReport(runDir, renderReport)
	if err != nil {
		t.Fatalf("report depends on stored state: %v", err)
	}
	current, err := os.ReadFile(filepath.Join(runDir, "report.md"))
	if err != nil || !bytes.Equal(old, current) {
		t.Fatalf("healthy report changed after stored-state deletion: %v", err)
	}
	storage, _, err := store.OpenReader(runDir)
	if err != nil {
		t.Fatal(err)
	}
	prefix, err := storage.ReadRunLogV2(runDir)
	if err != nil {
		t.Fatal(err)
	}
	line, err := os.OpenFile(filepath.Join(runDir, store.RunLogV2Name), os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = line.WriteString("{damaged"); err != nil {
		t.Fatal(err)
	}
	if err = line.Close(); err != nil {
		t.Fatal(err)
	}
	_, err = store.PublishLogReport(runDir, renderReport)
	if err != nil {
		t.Fatalf("report refused readable prefix: %v", err)
	}
	damaged, err := os.ReadFile(filepath.Join(runDir, "report.md"))
	if err != nil || !bytes.Contains(damaged, []byte("first unreadable sequence")) || !bytes.Contains(damaged, []byte(fmt.Sprint(len(prefix.Entries)+1))) || !bytes.Contains(damaged, []byte("unavailable")) {
		t.Fatalf("damaged report did not disclose unresolved prefix: %v %s", err, damaged)
	}
}
