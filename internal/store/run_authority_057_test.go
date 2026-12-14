//go:build linux || darwin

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

	"golang.org/x/sys/unix"
)

func TestLockedRunAuthorityFaults057(t *testing.T) {
	const execID = "57575757-5757-4757-8757-575757575706"
	for _, tc := range []string{
		"success", "explicit_sync", "explicit_sync_failure", "rejected_presented_not_tracked", "busy", "torn", "missing", "symlink_after_open", "swap_after_open", "truncate_after_open", "replace_after_read", "replace_after_presented_read", "replace_log_after_open", "read_error",
		"adopt.ref_file_sync", "adopt.ref_dir_sync", "adopt.log_file_sync", "adopt.run_dir_sync", "adopt.root_dir_sync",
	} {
		t.Run(tc, func(t *testing.T) {
			base := t.TempDir()
			root := filepath.Join(base, "runs")
			final := filepath.Join(root, execID)
			log := filepath.Join(final, RunLogV2Name)
			marker := filepath.Join(base, "effect")
			cut := errors.New("explicit fault")
			var blob string
			active := false
			rootStorage, _, err := openWriter(root, func(point string) error {
				if !active {
					if point == "run-log.after_append_bytes" {
						return cut // visible, deliberately unacknowledged initial log
					}
					return nil
				}
				switch {
				case tc == point || tc == "explicit_sync_failure" && point == "adopt.log_file_sync":
					return cut
				case tc == "replace_log_after_open" && point == "adopt.log_after_open":
					return replaceSameBytes057(log)
				case point != "adopt.ref_after_open":
					return nil
				case tc == "read_error":
					return unix.EIO
				case tc == "swap_after_open":
					return replaceSameBytes057(blob)
				case tc == "symlink_after_open":
					if err := os.Rename(blob, blob+".saved"); err != nil {
						return err
					}
					return os.Symlink(blob+".saved", blob)
				case tc == "truncate_after_open":
					return os.Truncate(blob, 2)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			initial, path, err := rootStorage.CreateRun(execID)
			if err != nil || path != final {
				t.Fatalf("fixture run: %v, %s", err, path)
			}
			defer initial.Close()
			data := []byte("typed chosen effect input")
			bound := initial.store
			ref, err := bound.PutBlob(data)
			if err != nil {
				t.Fatal(err)
			}
			blob, err = bound.BlobPath(ref)
			if err != nil {
				t.Fatal(err)
			}
			var rejectedRef ContentRef
			if tc == "rejected_presented_not_tracked" {
				rejectedRef, err = bound.PutBlob([]byte("original"))
				if err != nil {
					t.Fatal(err)
				}
				name, err := bound.BlobPath(rejectedRef)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(name, []byte("modified"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			first, err := NewRunLogEntryV2(1, time.Unix(1, 0), "run_created", nil, nil, []ContentRef{ref}, json.RawMessage(`{"run_id":"r"}`), "fixture")
			if err != nil {
				t.Fatal(err)
			}
			admit := func(RunLogEntryV2) error { return nil }
			if _, err = initial.AppendRunLogV2(first, nil, admit); !errors.Is(err, cut) {
				t.Fatalf("initial visibility cut not attained: %v", err)
			}
			if tc != "busy" {
				if err := initial.Close(); err != nil {
					t.Fatal(err)
				}
			}
			if tc == "torn" {
				f, err := os.OpenFile(log, os.O_WRONLY|os.O_APPEND, 0)
				if err != nil {
					t.Fatal(err)
				}
				_, writeErr := f.WriteString(`{"sequence":2`)
				if err := errors.Join(writeErr, f.Close()); err != nil {
					t.Fatal(err)
				}
			}
			if tc == "missing" {
				if err := os.Remove(blob); err != nil {
					t.Fatal(err)
				}
			}
			before, err := os.ReadFile(log)
			if err != nil {
				t.Fatal(err)
			}
			active = true
			reader, _, err := OpenReader(final)
			if err != nil {
				t.Fatal(err)
			}
			wire, err := reader.ReadRunLogV2(final)
			if err != nil || len(wire.Entries) != 1 || (wire.FirstUnreadable != nil) != (tc == "torn") {
				t.Fatalf("ordinary reader lost visible prefix: %+v, %v", wire, err)
			}
			attempt := func() error {
				w, err := acquire(bound, final)
				if err != nil {
					return err
				}
				defer w.Close()
				if err := w.BindReopenedAuthority(reader); err != nil {
					return err
				}
				read, err := reader.ReadRunLogV2(final)
				if err != nil {
					return err
				}
				if read.FirstUnreadable != nil {
					return read.FirstUnreadable
				}
				var actual []byte
				if tc == "replace_after_presented_read" {
					actual, _, err = reader.ResolveBlobBounded(ref.BlobRef, ref.ByteLength)
				} else {
					actual, err = reader.ReadBlob(read.Entries[0].Refs[0])
				}
				if err != nil {
					return err
				}
				if !bytes.Equal(actual, data) {
					t.Fatalf("fixture/authorized input drifted: %q", actual)
				}
				if tc == "rejected_presented_not_tracked" {
					if _, _, err := reader.ResolveBlobBounded(rejectedRef.BlobRef, rejectedRef.ByteLength); !errors.Is(err, ErrPresentedBlobMismatch) {
						t.Fatalf("presented identity was not rejected: %v", err)
					}
					if _, seen := w.authority.refs[rejectedRef]; seen {
						t.Fatal("rejected material became a reopened authority observation")
					}
				}
				if tc == "replace_after_read" || tc == "replace_after_presented_read" {
					if err := replaceSameBytes057(blob); err != nil {
						t.Fatal(err)
					}
				}
				if strings.HasPrefix(tc, "explicit_sync") {
					if err := w.SyncReopenedAuthority(); err != nil {
						return err
					}
				}
				if err := w.BindRunLogV2Session(struct{}{}, 2); err != nil {
					return err
				}
				next, err := NewRunLogEntryV2(2, time.Unix(2, 0), "run_configured", nil, nil, []ContentRef{ref}, json.RawMessage(`{"configuration_identity":"fixture"}`), "")
				if err != nil {
					return err
				}
				if _, err := w.AppendRunLogV2(next, nil, admit); err != nil {
					return err
				}
				f, err := os.OpenFile(marker, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
				if err != nil {
					return err
				}
				_, writeErr := f.Write(actual)
				return errors.Join(writeErr, f.Close())
			}
			outcome := attempt()
			effect, effectErr := os.ReadFile(marker)
			after, err := os.ReadFile(log)
			if err != nil {
				t.Fatal(err)
			}
			if tc == "success" || tc == "explicit_sync" || tc == "rejected_presented_not_tracked" {
				if outcome != nil || effectErr != nil || !bytes.Equal(effect, data) || !bytes.HasPrefix(after, before) || len(after) <= len(before) {
					t.Fatalf("successful locked adoption did not precede exactly one effect: effect %q/%v, outcome %v", effect, effectErr, outcome)
				}
			} else {
				if outcome == nil || !errors.Is(effectErr, os.ErrNotExist) || !bytes.Equal(before, after) {
					t.Fatalf("refused adoption mutated authority or released effect: %v, %q/%v", outcome, effect, effectErr)
				}
				if tc == "busy" && !errors.Is(outcome, ErrRunBusy) {
					t.Fatalf("expected busy exclusion: %v", outcome)
				}
				if (strings.HasPrefix(tc, "adopt.") || tc == "explicit_sync_failure") && !errors.Is(outcome, cut) {
					t.Fatalf("sync cut not reached: %v", outcome)
				}
				if tc == "read_error" && !errors.Is(outcome, unix.EIO) {
					t.Fatalf("read fault not preserved: %v", outcome)
				}
			}
		})
	}
}

func replaceSameBytes057(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	next := path + ".replacement"
	if err := os.WriteFile(next, data, 0600); err != nil {
		return err
	}
	return os.Rename(next, path)
}
