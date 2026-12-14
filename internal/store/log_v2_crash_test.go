package store

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRunLogV2SubprocessCrashSeams(t *testing.T) {
	if point := os.Getenv("CHORUS_TEST_RUN_LOG_CRASH"); point != "" {
		root := os.Getenv("CHORUS_TEST_RUN_LOG_ROOT")
		storage, _, err := openWriter(root, func(at string) error {
			if at == point {
				os.Exit(77)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		bound, err := storage.BoundRun(filepath.Join(root, "77777777-7777-4777-8777-777777777777"))
		if err != nil {
			t.Fatal(err)
		}
		writer, err := acquire(bound, filepath.Join(root, "77777777-7777-4777-8777-777777777777"))
		if err != nil {
			t.Fatal(err)
		}
		defer writer.Close()
		firstRef := ContentRef{BlobRef: fmt.Sprintf("sha256:%x", sha256.Sum256([]byte("first"))), ByteLength: 5}
		entry, err := NewRunLogEntryV2(2, time.Unix(2, 0), "run_configured", nil, nil, []ContentRef{firstRef}, json.RawMessage(`{"configuration_identity":"c"}`), "")
		if err != nil {
			t.Fatal(err)
		}
		_, err = writer.AppendRunLogV2(entry, [][]byte{[]byte("second")}, func(RunLogEntryV2) error { return nil })
		if err != nil {
			t.Fatal(err)
		}
		t.Fatal("crash seam was never reached")
	}
	for _, point := range []string{"run-log.before_append", "run-log.after_partial_bytes", "run-log.after_append_bytes", "run-log.after_file_sync", "run-log.after_dir_sync"} {
		t.Run(point, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "storage")
			storage, _, err := OpenWriter(root)
			if err != nil {
				t.Fatal(err)
			}
			writer, runDir, err := storage.CreateRun("77777777-7777-4777-8777-777777777777")
			if err != nil {
				t.Fatal(err)
			}
			first, err := NewRunLogEntryV2(1, time.Unix(1, 0), "run_created", nil, nil, []ContentRef{}, json.RawMessage(`{"run_id":"r","layout_generation":"shared"}`), "shared")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := writer.AppendRunLogV2(first, [][]byte{[]byte("first")}, func(RunLogEntryV2) error { return nil }); err != nil {
				t.Fatal(err)
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestRunLogV2SubprocessCrashSeams$")
			command.Env = append(os.Environ(), "CHORUS_TEST_RUN_LOG_CRASH="+point, "CHORUS_TEST_RUN_LOG_ROOT="+root)
			output, err := command.CombinedOutput()
			var exited *exec.ExitError
			if ctx.Err() != nil || !errors.As(err, &exited) || exited.ExitCode() != 77 {
				t.Fatalf("child did not crash at %s: err=%v output=%s", point, err, output)
			}
			read, err := storage.ReadRunLogV2(runDir)
			if err != nil || len(read.Entries) == 0 || read.Entries[0].Kind != "run_created" {
				t.Fatalf("restart lacks complete first entry: %+v err=%v", read, err)
			}
			secondRef := ContentRef{BlobRef: fmt.Sprintf("sha256:%x", sha256.Sum256([]byte("second"))), ByteLength: 6}
			bound, err := storage.BoundRun(runDir)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := bound.ReadBlob(secondRef); err != nil {
				t.Fatalf("content not durable before entry crash: %v", err)
			}
			switch point {
			case "run-log.before_append":
				if len(read.Entries) != 1 || read.FirstUnreadable != nil {
					t.Fatalf("unreferenced content changed log: %+v", read)
				}
			case "run-log.after_partial_bytes":
				if len(read.Entries) != 1 || read.FirstUnreadable == nil || read.FirstUnreadable.Sequence != 2 {
					t.Fatalf("torn tail was repaired or missed: %+v", read)
				}
				reopened, err := OpenRunWriter(runDir)
				if err != nil {
					t.Fatal(err)
				}
				defer reopened.Close()
				entry, err := NewRunLogEntryV2(2, time.Unix(3, 0), "run_configured", nil, nil, []ContentRef{secondRef}, json.RawMessage(`{"configuration_identity":"c"}`), "")
				if err != nil {
					t.Fatal(err)
				}
				if _, err := reopened.AppendRunLogV2(entry, nil, func(RunLogEntryV2) error { return nil }); err == nil || !strings.Contains(err.Error(), "first unreadable sequence 2") {
					t.Fatalf("continuation repaired torn tail: %v", err)
				}
			default:
				if len(read.Entries) != 2 || read.FirstUnreadable != nil {
					t.Fatalf("complete entry lost after process exit: %+v", read)
				}
			}
		})
	}
}
