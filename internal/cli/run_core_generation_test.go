package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

type generationTreeEntry struct {
	Mode fs.FileMode
	Data string
	Link string
}

func generationTree(t *testing.T, dir string) map[string]generationTreeEntry {
	t.Helper()
	result := map[string]generationTreeEntry{}
	if err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		value := generationTreeEntry{Mode: info.Mode()}
		if info.Mode()&os.ModeSymlink != 0 {
			value.Link, err = os.Readlink(path)
		} else if info.Mode().IsRegular() {
			var data []byte
			data, err = os.ReadFile(path)
			if os.IsPermission(err) && info.Mode().Perm()&0400 == 0 {
				// The observer fingerprints an intentionally unreadable fixture
				// between commands, then restores the exact faulting mode.
				if err = os.Chmod(path, info.Mode().Perm()|0400); err != nil {
					return err
				}
				data, err = os.ReadFile(path)
				if restoreErr := os.Chmod(path, info.Mode().Perm()); restoreErr != nil {
					return restoreErr
				}
			}
			value.Data = string(data)
		}
		result[rel] = value
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return result
}

func assertRunContractRefusal(t *testing.T, runDir, answer, want string) {
	t.Helper()
	before := generationTree(t, runDir)
	entriesBefore := generationClientEntries(t, runDir)
	var stdout, stderr bytes.Buffer
	for _, args := range [][]string{{"sing", "--run", runDir}, {"cue", runDir, "--answer", answer}, {"listen", runDir}} {
		stdout.Reset()
		stderr.Reset()
		code := Run(context.Background(), args, &stdout, &stderr)
		if code == 0 || !strings.Contains(stdout.String()+stderr.String(), want) {
			t.Errorf("%v: code=%d out=%s err=%s", args, code, stdout.String(), stderr.String())
		}
		if !reflect.DeepEqual(before, generationTree(t, runDir)) {
			t.Fatalf("%v changed refused bytes, modes or symlinks", args)
		}
		if !bytes.Equal(entriesBefore, generationClientEntries(t, runDir)) {
			t.Fatalf("%v entered the finite client after refusal", args)
		}
	}
	for _, publish := range []bool{false, true} {
		reader, _, err := store.OpenReader(runDir)
		if err != nil {
			t.Fatal(err)
		}
		if publish {
			_, err = store.PublishLogReport(runDir, renderReport)
		} else {
			_, err = renderReport(store.ReportInput{RunDir: runDir, Blobs: reader})
		}
		if err == nil || !strings.Contains(fmt.Sprint(err), want) {
			t.Errorf("actual report publish=%t: %v", publish, err)
		}
		if !reflect.DeepEqual(before, generationTree(t, runDir)) {
			t.Fatalf("actual report publish=%t changed refused bytes, modes or symlinks", publish)
		}
		if !bytes.Equal(entriesBefore, generationClientEntries(t, runDir)) {
			t.Fatalf("actual report publish=%t entered the finite client", publish)
		}
	}
}

func TestRunCoreConfigurationNativeBoundary(t *testing.T) {
	testRunCoreConfigurationBoundary(t, false)
}

func testRunCoreConfigurationBoundary(t *testing.T, interrupted bool) {
	root, dir := generationNativePrefix(t, interrupted)
	path := filepath.Join(dir, store.RunLogV2Name)
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.SplitN(original, []byte{'\n'}, 2)
	var entry store.RunLogEntryV2
	if len(lines) != 2 || json.Unmarshal(lines[0], &entry) != nil || entry.LayoutGeneration == nil || *entry.LayoutGeneration != "chorus-review.layout.run-local.v3" || len(entry.Refs) < 9 {
		t.Fatal("configuration matrix requires a natively created supported run")
	}
	reader, _, err := store.OpenReader(dir)
	if err != nil {
		t.Fatal(err)
	}
	configRef := entry.Refs[7]
	config, err := reader.ReadBlob(configRef)
	if err != nil {
		t.Fatal(err)
	}
	configPath, err := reader.BlobPath(configRef)
	if err != nil {
		t.Fatal(err)
	}
	answer := filepath.Join(root, "synthetic-answer.yaml")
	if err := os.WriteFile(answer, []byte("cue_schema: chorus-review.cue-response.v2\ninteraction_ref: interaction-000001\nresponse: {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"configuration_artifact_type", "configuration_resolution_schema"} {
		for _, tc := range []struct{ name, raw, want string }{
			{"absent", "", "missing"}, {"null", "null", "null"}, {"number", "8", "malformed"}, {"object", "{}", "malformed"}, {"empty", "\"\"", "malformed"}, {"whitespace", "\" \\t \"", "malformed"}, {"foreign", "\"chorus-review.configuration-resolution.v6\"", "unsupported"},
		} {
			t.Run(field+"/synthetic-"+tc.name, func(t *testing.T) {
				var first map[string]json.RawMessage
				if err := json.Unmarshal(lines[0], &first); err != nil {
					t.Fatal(err)
				}
				values := map[string]json.RawMessage{}
				if field == "configuration_artifact_type" {
					if err := json.Unmarshal(first["facts"], &values); err != nil {
						t.Fatal(err)
					}
				} else if err := json.Unmarshal(config, &values); err != nil {
					t.Fatal(err)
				}
				if tc.raw == "" {
					delete(values, field)
				} else {
					values[field] = json.RawMessage(tc.raw)
				}
				body, err := json.Marshal(values)
				if err != nil {
					t.Fatal(err)
				}
				if field == "configuration_artifact_type" {
					first["facts"] = body
					if interrupted {
						// A labelled mixed fault: the earlier fact must win over
						// a malformed configuration reference on a real prefix.
						var refs []json.RawMessage
						if err := json.Unmarshal(first["refs"], &refs); err != nil {
							t.Fatal(err)
						}
						refs[7] = json.RawMessage(`"malformed-configuration-ref"`)
						first["refs"], err = json.Marshal(refs)
						if err != nil {
							t.Fatal(err)
						}
					}
				} else {
					ref, err := reader.PutBlob(body)
					if err != nil {
						t.Fatal(err)
					}
					refs := append([]store.ContentRef(nil), entry.Refs...)
					refs[7] = ref
					first["refs"], err = json.Marshal(refs)
					if err != nil {
						t.Fatal(err)
					}
				}
				encoded, err := json.Marshal(first)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, append(append(encoded, '\n'), lines[1]...), 0600); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					if err := os.WriteFile(path, original, 0600); err != nil {
						t.Error(err)
					}
				})
				assertRunContractRefusal(t, dir, answer, tc.want+" "+field)
			})
		}
	}
	for _, fault := range []string{"missing", "unreadable"} {
		t.Run("required-config-"+fault, func(t *testing.T) {
			if fault == "missing" {
				if err := os.Remove(configPath); err != nil {
					t.Fatal(err)
				}
			} else if err := os.Chmod(configPath, 0); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := os.Chmod(configPath, 0600); err != nil && !os.IsNotExist(err) {
					t.Error(err)
				}
				if err := os.WriteFile(configPath, config, 0600); err != nil {
					t.Error(err)
				}
			})
			if _, readErr := os.ReadFile(configPath); fault == "unreadable" && !os.IsPermission(readErr) || fault == "missing" && !os.IsNotExist(readErr) {
				t.Fatalf("required physical config fault not exercised: %v", readErr)
			}
			assertRunContractRefusal(t, dir, answer, "required run configuration")
		})
	}
	if _, err := renderReport(store.ReportInput{RunDir: dir, Blobs: reader}); err != nil {
		t.Fatalf("restored supported native report: %v", err)
	}
	if interrupted {
		assertGenerationNativeResume(t, dir)
	}
}

func TestRunCoreGenerationNativeBoundary(t *testing.T) {
	testRunCoreGenerationBoundary(t, false)
}

func testRunCoreGenerationBoundary(t *testing.T, interrupted bool) {
	root, runDir := generationNativePrefix(t, interrupted)
	logPath := filepath.Join(runDir, store.RunLogV2Name)
	original, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.SplitN(original, []byte{'\n'}, 2)
	var first map[string]json.RawMessage
	if len(lines) != 2 || json.Unmarshal(lines[0], &first) != nil || string(first["layout_generation"]) != `"chorus-review.layout.run-local.v3"` {
		t.Fatal("NewBuild must natively create run-local.v3, not relabel an older run")
	}
	reader, _, err := store.OpenReader(runDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := renderReport(store.ReportInput{RunDir: runDir, Blobs: reader}); err != nil {
		t.Fatalf("supported native report: %v", err)
	}
	if err := os.Symlink("outside-evidence", filepath.Join(runDir, "untouched-link")); err != nil {
		t.Fatal(err)
	}
	answer := filepath.Join(root, "synthetic-answer.yaml")
	if err := os.WriteFile(answer, []byte("cue_schema: chorus-review.cue-response.v2\ninteraction_ref: interaction-000001\nresponse: {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, raw, want string
	}{
		{"synthetic-absent", "", "missing layout_generation"},
		{"synthetic-null", "null", "null layout_generation"},
		{"synthetic-number", "7", "malformed layout_generation"},
		{"synthetic-object", "{}", "malformed layout_generation"},
		{"synthetic-empty", `""`, "malformed layout_generation"},
		{"synthetic-whitespace", `" \t "`, "malformed layout_generation"},
		{"synthetic-previous", `"chorus-review.layout.run-local.v2"`, "unsupported layout_generation"},
		{"synthetic-future", `"chorus-review.layout.run-local.v900"`, "unsupported layout_generation"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var mutated map[string]json.RawMessage
			if err := json.Unmarshal(lines[0], &mutated); err != nil {
				t.Fatal(err)
			}
			if interrupted {
				// These mutations are synthetic; the unfinished prefix itself
				// was genuinely produced by the current CLI cancellation path.
				var facts map[string]json.RawMessage
				if err := json.Unmarshal(mutated["facts"], &facts); err != nil {
					t.Fatal(err)
				}
				delete(facts, "configuration_artifact_type")
				mutated["facts"], err = json.Marshal(facts)
				if err != nil {
					t.Fatal(err)
				}
				var refs []json.RawMessage
				if err := json.Unmarshal(mutated["refs"], &refs); err != nil {
					t.Fatal(err)
				}
				refs[7] = json.RawMessage(`"malformed-configuration-ref"`)
				mutated["refs"], err = json.Marshal(refs)
				if err != nil {
					t.Fatal(err)
				}
			}
			if tc.raw == "" {
				delete(mutated, "layout_generation")
			} else {
				mutated["layout_generation"] = json.RawMessage(tc.raw)
			}
			header, err := json.Marshal(mutated)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(logPath, append(append(header, '\n'), lines[1]...), 0600); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := os.WriteFile(logPath, original, 0600); err != nil {
					t.Error(err)
				}
			})
			assertRunContractRefusal(t, runDir, answer, tc.want)
		})
	}
	if interrupted {
		assertGenerationNativeResume(t, runDir)
	}
}
