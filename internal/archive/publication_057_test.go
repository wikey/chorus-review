package archive

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
)

func TestArchivePublication057(t *testing.T) {
	const id = "57000000-0000-4000-8000-000000000005"
	root := t.TempDir()
	s, _, err := store.OpenWriter(filepath.Join(root, "runs"))
	if err != nil {
		t.Fatal(err)
	}
	draft, err := s.CreateRunDraft(id)
	if err != nil {
		t.Fatal(err)
	}
	defer draft.Discard()
	writer, source, err := draft.Promote()
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	facts := json.RawMessage(fmt.Sprintf(`{"run_id":%q,"layout_generation":%q,"revision":1,"configuration_artifact_type":%q,"pre_dispatch_blocked":false,"source_count":0,"source_base_dir":%q}`, id, run.RunLocalLayoutGeneration, run.ConfigurationResolutionArtifactV8, root))
	entry, err := store.NewRunLogEntryV2(1, time.Unix(1, 0), "run_created", nil, nil, []store.ContentRef{}, facts, run.RunLocalLayoutGeneration)
	if err != nil {
		t.Fatal(err)
	}
	inputs := make([][]byte, 9)
	for i := range inputs {
		inputs[i] = []byte(fmt.Sprintf("archive fixture %d", i))
	}
	inputs[7] = []byte(fmt.Sprintf(`{"configuration_resolution_schema":%q}`, run.ConfigurationResolutionSchemaV8))
	if _, err := writer.AppendRunLogV2(entry, inputs, func(store.RunLogEntryV2) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := Create(t.Context(), source, filepath.Join(root, "busy.chorus")); archiveCode057(t, err).Code != "writer_conflict" {
		t.Fatalf("active source writer not excluded: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	cut := errors.New("archive cut")
	for _, tc := range []string{"success", "file_sync", "publish", "incumbent", "dir_sync"} {
		t.Run(tc, func(t *testing.T) {
			dst := filepath.Join(root, tc+".chorus")
			w := Writer{Fault: func(point string) error {
				if point == "publish" && tc == "incumbent" {
					return os.WriteFile(dst, []byte("concurrent incumbent"), 0640)
				}
				if tc == point {
					return cut
				}
				return nil
			}}
			result, err := w.Create(context.Background(), source, dst)
			switch tc {
			case "file_sync", "publish":
				if !errors.Is(err, cut) || archiveCode057(t, err).PublicationCompleted {
					t.Fatalf("pre-publication cut misreported: %+v, %v", result, err)
				}
				if _, err := os.Lstat(dst); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("archive exposed before publication: %v", err)
				}
			case "incumbent":
				if archiveCode057(t, err).Code != "archive_destination_exists" {
					t.Fatalf("incumbent not classified: %v", err)
				}
				data, err := os.ReadFile(dst)
				info, statErr := os.Stat(dst)
				if err != nil || string(data) != "concurrent incumbent" || statErr != nil || info.Mode().Perm() != 0640 {
					t.Fatalf("incumbent bytes or mode changed: %q, %v, %v", data, err, statErr)
				}
			case "dir_sync", "success":
				if tc == "dir_sync" {
					if !errors.Is(err, cut) || !archiveCode057(t, err).PublicationCompleted || result.ArchiveDigest != "" || result.ByteLength != 0 {
						t.Fatalf("visible archive incorrectly acknowledged: %+v, %v", result, err)
					}
				} else if err != nil || result.ArchiveDigest == "" || result.ByteLength == 0 {
					t.Fatalf("valid archive not acknowledged: %+v, %v", result, err)
				}
				if _, err := Open(dst); err != nil {
					t.Fatalf("visible archive not complete: %v", err)
				}
				info, err := os.Stat(dst)
				if err != nil || info.Mode().Perm() != 0600 {
					t.Fatalf("unexpected archive mode: %v, %v", info, err)
				}
				if _, err := Create(t.Context(), source, dst); archiveCode057(t, err).Code != "archive_destination_exists" {
					t.Fatalf("retry replaced visible archive: %v", err)
				}
			}
			if leftovers, err := filepath.Glob(filepath.Join(root, ".chorus-archive-*")); err != nil || len(leftovers) != 0 {
				t.Fatalf("temporary archive not settled: %v, %v", leftovers, err)
			}
		})
	}
}

func archiveCode057(t *testing.T, err error) *CreateError {
	t.Helper()
	var coded *CreateError
	if !errors.As(err, &coded) {
		t.Fatalf("expected typed archive error, got %v", err)
	}
	return coded
}
