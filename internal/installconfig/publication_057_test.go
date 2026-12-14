//go:build linux || darwin

package installconfig

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func TestManagedConfigPublication057(t *testing.T) {
	cut := errors.New("config sync cut")
	for _, tc := range []string{"file_sync", "dir_sync", "concurrent_incumbent", "substitute_root", "substitute_final", "success"} {
		t.Run(tc, func(t *testing.T) {
			input := validInput(t)
			plan, err := prepareInventory(input)
			if err != nil {
				t.Fatal(err)
			}
			first := plan.files[0]
			final := filepath.Join(input.DestinationRoot, filepath.FromSlash(first.destinationPath))
			outside := t.TempDir()
			detached := input.DestinationRoot + "-detached"
			var sawDirSync bool
			renameCalls := 0
			fixture := linuxTestFixture{
				sync: func(destination string, fd int) error {
					if tc == "file_sync" && destination == first.destinationPath {
						return cut
					}
					return unix.Fsync(fd)
				},
				dirSync: func(destination string, fd int) error {
					if destination == first.destinationPath {
						sawDirSync = true
						if tc == "dir_sync" {
							return cut
						}
					}
					return syncDirectoryFD(fd)
				},
				phase: func(phase linuxPhase, destination string, _ int) error {
					if phase == phaseAfterRename && destination == first.destinationPath && tc == "substitute_final" {
						if err := os.Rename(final, final+".displaced"); err != nil {
							return err
						}
						return os.WriteFile(final, []byte("replacement after rename"), 0640)
					}
					if phase != phaseBeforeRename || destination != first.destinationPath {
						return nil
					}
					switch tc {
					case "concurrent_incumbent":
						return os.WriteFile(final, []byte("user incumbent"), 0640)
					case "substitute_root":
						if err := os.Rename(input.DestinationRoot, detached); err != nil {
							return err
						}
						return os.Symlink(outside, input.DestinationRoot)
					}
					return nil
				},
				renameNoReplace: func(call linuxRenameCall) error {
					renameCalls++
					if call.oldDirFD != call.newDirFD || strings.Contains(call.oldName, "/") || strings.Contains(call.newName, "/") || call.flags != renameNoReplaceFlag {
						t.Fatalf("rename lost anchored exclusivity: %+v", call)
					}
					return renameAtNoReplace(call)
				},
			}
			result, err := publishHeld(t.Context(), input, plan, fixture)
			if len(result.Entries) != len(plan.files) {
				t.Fatalf("incomplete result: %+v", result)
			}
			entry := result.Entries[0]
			got, readErr := os.ReadFile(final)
			switch tc {
			case "file_sync", "substitute_root":
				if err == nil || entry.Status != StatusFailed || entry.PublicationCompleted == nil || *entry.PublicationCompleted || sawDirSync || renameCalls != 0 || !errors.Is(readErr, os.ErrNotExist) {
					t.Fatalf("failure exercised publication: %+v, %v, %v, calls=%d", entry, err, readErr, renameCalls)
				}
				if tc == "file_sync" && !errors.Is(err, cut) {
					t.Fatalf("file fault lost: %v", err)
				}
				if tc == "substitute_root" {
					if !strings.Contains(err.Error(), "directory custody mismatch") {
						t.Fatalf("unexpected custody error: %v", err)
					}
					for _, dir := range []string{outside, detached} {
						if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
							t.Fatalf("directory %s changed: %v, %v", dir, entries, err)
						}
					}
				}
			case "concurrent_incumbent":
				info, statErr := os.Stat(final)
				if err != nil || entry.Status != StatusPreserved || entry.PublicationCompleted != nil || sawDirSync || renameCalls < 1 || readErr != nil || string(got) != "user incumbent" || statErr != nil || info.Mode().Perm() != 0640 {
					t.Fatalf("concurrent incumbent not preserved: %+v, %v, bytes=%q, %v", entry, err, got, readErr)
				}
			case "substitute_final":
				original, originalErr := os.ReadFile(final + ".displaced")
				if err == nil || !strings.Contains(err.Error(), "published file custody") || entry.Status != StatusFailed || entry.PublicationCompleted == nil || !*entry.PublicationCompleted || renameCalls != 1 || readErr != nil || string(got) != "replacement after rename" || originalErr != nil || !bytes.Equal(original, first.content) {
					t.Fatalf("observed final replacement misreported or modified: %+v, %v, final=%q/%v, original=%q/%v", entry, err, got, readErr, original, originalErr)
				}
			case "dir_sync", "success":
				info, statErr := os.Stat(final)
				if readErr != nil || !bytes.Equal(got, first.content) || statErr != nil || info.Mode().Perm() != 0600 || !sawDirSync || renameCalls < 1 {
					t.Fatalf("published file incomplete, wrong mode or unsynced: %v, %v, calls=%d", readErr, statErr, renameCalls)
				}
				if tc == "dir_sync" {
					if !errors.Is(err, cut) || entry.Status != StatusFailed || entry.PublicationCompleted == nil || !*entry.PublicationCompleted || renameCalls != 1 {
						t.Fatalf("post-publication cut acknowledged: %+v, %v, calls=%d", entry, err, renameCalls)
					}
					retried, err := Materialize(t.Context(), input)
					if err != nil || retried.Entries[0].Status != StatusPreserved {
						t.Fatalf("retry did not preserve visibly published file: %+v, %v", retried, err)
					}
					if after, err := os.Stat(final); err != nil || !os.SameFile(info, after) {
						t.Fatalf("retry changed incumbent identity: %v", err)
					}
				} else if err != nil || entry.Status != StatusCreated || entry.PublicationCompleted != nil {
					t.Fatalf("successful publication not acknowledged: %+v, %v", entry, err)
				}
			}
		})
	}
}
