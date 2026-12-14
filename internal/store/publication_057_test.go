//go:build linux || darwin

package store

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestStorePublicationCuts057(t *testing.T) {
	mark := errors.New("publication cut")
	data := []byte("complete captured content")
	for _, tc := range []struct {
		point string
		shown bool
		reuse bool
	}{
		{"blob.file_sync", false, false}, {"blob.publish", false, false},
		{"blob.published", true, false}, {"blob.dir_sync", true, false},
		{"blob.reuse_file_sync", true, true}, {"blob.reuse_dir_sync", true, true},
	} {
		t.Run(tc.point, func(t *testing.T) {
			point := ""
			s, _, err := openWriter(filepath.Join(t.TempDir(), "runs"), func(at string) error {
				if at == point {
					return mark
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if tc.reuse {
				if _, err := s.PutBlob(data); err != nil {
					t.Fatal(err)
				}
			}
			point = tc.point
			ref, err := s.PutBlob(data)
			if !errors.Is(err, mark) {
				t.Fatalf("sync or publication cut reported success: %v", err)
			}
			path, err := s.BlobPath(ref)
			if err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(path)
			if tc.shown {
				if err != nil || !bytes.Equal(got, data) {
					t.Fatalf("visible blob not complete: %q, %v", got, err)
				}
				info, err := os.Stat(path)
				if err != nil || info.Mode().Perm() != 0600 {
					t.Fatalf("unexpected incumbent mode: %v, %v", info, err)
				}
			} else if !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("pre-publication cut exposed blob: %q, %v", got, err)
			}
			point = ""
			if next, err := s.PutBlob(data); err != nil || next != ref {
				t.Fatalf("identical publication/reuse after cut: %v, %v", next, err)
			}
		})
	}
}

func TestStoreDirectorySyncRetry057(t *testing.T) {
	cut := errors.New("directory sync cut")
	for _, tc := range []struct {
		point string
		index int
	}{
		{"blob.base_parent_sync", 0}, {"blob.blobs_parent_sync", 1},
		{"blob.sha256_parent_sync", 2}, {"blob.shard_parent_sync", 3},
	} {
		t.Run(tc.point, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "runs")
			calls, fail := 0, true
			s, _, err := openWriter(root, func(point string) error {
				if point == tc.point {
					calls++
					if fail {
						return cut
					}
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			data := []byte("blob with a new parent")
			digest := s.digest(data)
			base := root + ".pre-run-inputs"
			blobs := filepath.Join(base, "blobs")
			sha := filepath.Join(blobs, "sha256")
			shard := filepath.Join(sha, digest[:2])
			dir := []string{base, blobs, sha, shard}[tc.index]
			final := filepath.Join(shard, digest[2:])
			for attempt := 1; attempt <= 2; attempt++ {
				if _, err := s.PutBlob(data); !errors.Is(err, cut) || calls != attempt {
					t.Fatalf("attempt %d skipped required sync: calls=%d err=%v", attempt, calls, err)
				}
				if info, err := os.Stat(dir); err != nil || !info.IsDir() {
					t.Fatalf("expected visible directory after cut: %v, %v", info, err)
				}
				if _, err := os.Lstat(final); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("blob published despite sync error: %v", err)
				}
			}
			fail = false
			if _, err := s.PutBlob(data); err != nil || calls != 3 {
				t.Fatalf("retry did not pass required directory sync: calls=%d err=%v", calls, err)
			}
			if got, err := os.ReadFile(final); err != nil || !bytes.Equal(got, data) {
				t.Fatalf("retry did not publish exact bytes: %q, %v", got, err)
			}
		})
	}
}

func TestStorePromotionCustody057(t *testing.T) {
	const id = "57575757-5757-4757-8757-575757575757"
	cut := errors.New("draft publication cut")
	for _, name := range []string{"success", "collision", "empty_collision", "draft.sha256_dir_sync", "draft.blobs_dir_sync", "draft.file_tree_sync", "draft.publish", "after"} {
		t.Run(name, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "runs")
			final := filepath.Join(root, id)
			observedBusy := false
			s, _, err := openWriter(root, func(point string) error {
				if point == name {
					return cut
				}
				if point == "draft.dir_sync" {
					opener, openErr := OpenRunWriter(final)
					_ = opener.Close()
					if !errors.Is(openErr, ErrRunBusy) {
						t.Fatalf("visible draft did not retain its original lock: %v", openErr)
					}
					observedBusy = true
					if name == "after" {
						return cut
					}
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			draft, err := s.CreateRunDraft(id)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(draft.path, "fixture"), []byte("draft"), 0600); err != nil {
				t.Fatal(err)
			}
			var emptyIncumbent os.FileInfo
			if name == "collision" || name == "empty_collision" {
				if err := os.Mkdir(final, 0700); err != nil {
					t.Fatal(err)
				}
				if name == "empty_collision" {
					emptyIncumbent, err = os.Stat(final)
					if err != nil {
						t.Fatal(err)
					}
				} else if err := os.WriteFile(filepath.Join(final, "fixture"), []byte("incumbent"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			writer, path, err := draft.Promote()
			defer writer.Close()
			if err := draft.Discard(); err != nil {
				t.Fatal(err)
			}
			content, readErr := os.ReadFile(filepath.Join(final, "fixture"))
			switch name {
			case "success":
				if err != nil || writer == nil || path != final || !observedBusy || readErr != nil || string(content) != "draft" {
					t.Fatalf("promote=%v path=%s busy=%t content=%q/%v", err, path, observedBusy, content, readErr)
				}
				lock, err := writer.file.Stat()
				if err != nil {
					t.Fatal(err)
				}
				name, err := os.Stat(filepath.Join(final, "writer.lock"))
				if err != nil || !os.SameFile(lock, name) || lock.Mode().Perm() != 0600 {
					t.Fatalf("final lock lost ownership or mode: %v, %v", name, err)
				}
			case "collision":
				if !errors.Is(err, os.ErrExist) || writer != nil || path != "" || readErr != nil || string(content) != "incumbent" {
					t.Fatalf("collision damaged incumbent: %v/%s, %q/%v", err, path, content, readErr)
				}
			case "empty_collision":
				info, statErr := os.Stat(final)
				entries, listErr := os.ReadDir(final)
				if !errors.Is(err, os.ErrExist) || writer != nil || path != "" || statErr != nil || !os.SameFile(emptyIncumbent, info) || listErr != nil || len(entries) != 0 {
					t.Fatalf("empty incumbent replaced: promote=%v/%s stat=%v list=%v/%v", err, path, statErr, entries, listErr)
				}
			case "draft.sha256_dir_sync", "draft.blobs_dir_sync", "draft.file_tree_sync", "draft.publish":
				if !errors.Is(err, cut) || writer != nil || path != "" || !errors.Is(readErr, os.ErrNotExist) {
					t.Fatalf("pre-publication cut exposed a final object: %v/%s, %q/%v", err, path, content, readErr)
				}
			case "after":
				if !errors.Is(err, cut) || writer != nil || path != final || !observedBusy || readErr != nil || string(content) != "draft" {
					t.Fatalf("post-publication cut lost visibility or incorrectly acknowledged: %v/%s, %q/%v", err, path, content, readErr)
				}
				reopened, err := OpenRunWriter(final)
				if err != nil {
					t.Fatal(err)
				}
				_ = reopened.Close()
			}
		})
	}
}

func TestStoreWriterDeath057(t *testing.T) {
	if run := os.Getenv("CHORUS_TEST_057_HOLD_RUN"); run != "" {
		writer, err := OpenRunWriter(run)
		if err != nil {
			t.Fatal(err)
		}
		defer writer.Close()
		_, _ = fmt.Fprint(os.Stdout, "locked\n")
		_, _ = io.Copy(io.Discard, os.Stdin)
		return
	}
	s, _, err := OpenWriter(filepath.Join(t.TempDir(), "runs"))
	if err != nil {
		t.Fatal(err)
	}
	writer, path, err := s.CreateRun("57575757-5757-4757-8757-575757575757")
	if err != nil {
		t.Fatal(err)
	}
	_ = writer.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestStoreWriterDeath057$")
	command.Env = append(os.Environ(), "CHORUS_TEST_057_HOLD_RUN="+path)
	command.Stderr = os.Stderr
	in, err := command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	waited := false
	defer func() {
		_ = in.Close()
		if !waited {
			_ = command.Wait()
		}
	}()
	var marker [7]byte
	if _, err := io.ReadFull(out, marker[:]); err != nil || string(marker[:]) != "locked\n" {
		t.Fatalf("independent writer did not hold lock: %q, %v", marker, err)
	}
	other, err := OpenRunWriter(path)
	_ = other.Close()
	if !errors.Is(err, ErrRunBusy) {
		t.Fatalf("independent process exclusion not enforced: %v", err)
	}
	if err := command.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	err = command.Wait()
	waited = true
	var exit *exec.ExitError
	if ctx.Err() != nil || !errors.As(err, &exit) {
		t.Fatalf("exact writer did not exit from injected death: %v", err)
	}
	writer, err = OpenRunWriter(path)
	if err != nil {
		t.Fatalf("writer exclusion survived death: %v", err)
	}
	_ = writer.Close()
}
