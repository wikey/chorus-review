package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	runpkg "github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
)

// This is a real cancellation-produced current prefix, not a rewound healthy
// log, relabelled historical run, or controller-death qualification.
func TestOpenLockedRunEffects(t *testing.T) {
	t.Run("generation-before-mixed-config-faults", func(t *testing.T) {
		testRunCoreGenerationBoundary(t, true)
	})
	t.Run("configuration-before-effects", func(t *testing.T) {
		testRunCoreConfigurationBoundary(t, true)
	})
	t.Run("physical-first-envelope-faults", testGenerationPhysicalPrefixFaults)
}

func generationNativePrefix(t *testing.T, interrupted bool) (string, string) {
	t.Helper()
	root := t.TempDir()
	args := fixtureArgs(t, root, "review")
	instrumentGenerationFixtureClient(t, root)
	ctx := context.Background()
	wantCode := 0
	if interrupted {
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		cancel()
		wantCode = 130
	}
	var stdout, stderr bytes.Buffer
	if code := Run(ctx, append([]string{"sing"}, args...), &stdout, &stderr); code != wantCode {
		t.Fatalf("native fixture creation: %d want %d out=%s err=%s", code, wantCode, stdout.String(), stderr.String())
	}
	if !interrupted {
		dir := decodeResult(t, stdout.Bytes())["run"].(string)
		if len(generationClientEntries(t, dir)) == 0 {
			t.Fatal("native supported control never entered the observed finite client")
		}
		return root, dir
	}
	if stdout.Len() != 0 {
		t.Fatal("interrupted CLI published a stdout command result")
	}
	runs, err := os.ReadDir(filepath.Join(root, "storage"))
	if err != nil || len(runs) != 1 || !runs[0].IsDir() {
		t.Fatalf("interrupted native run: %v %v", runs, err)
	}
	dir := filepath.Join(root, "storage", runs[0].Name())
	reader, _, err := store.OpenReader(dir)
	if err != nil {
		t.Fatal(err)
	}
	admitted, err := runpkg.ReadReducedRunLogV2(reader, dir)
	if err != nil || admitted.FirstUnreadable != nil {
		t.Fatalf("interrupted native admission: %v %#v", err, admitted.FirstUnreadable)
	}
	state := admitted.State
	if state.LayoutGeneration != runpkg.RunLocalLayoutGeneration || state.Status != "running" || state.PendingInteraction != nil || state.Steps["review"].Status != "open" || len(state.Calls) == 0 {
		t.Fatalf("not a current native unfinished Review prefix: %#v", state)
	}
	starts := 0
	for _, entry := range admitted.Entries {
		if entry.Kind == "attempt_started" {
			starts++
		}
	}
	if starts != 0 || len(generationClientEntries(t, dir)) != 0 {
		t.Fatal("pre-cancelled native fixture admitted a start or entered its client")
	}
	t.Logf("genuine cancellation-native prefix: generation=%s last_sequence=%d captured_calls=%d admitted_starts=%d pending=nil", state.LayoutGeneration, state.LastSequence, len(state.Calls), starts)
	return root, dir
}

func assertGenerationNativeResume(t *testing.T, dir string) {
	t.Helper()
	entriesBefore := generationClientEntries(t, dir)
	path := filepath.Join(dir, store.RunLogV2Name)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := Run(context.Background(), []string{"sing", "--run", dir}, &stdout, &stderr); code != 0 {
		t.Fatalf("restored supported native continuation: %d %s %s", code, stdout.String(), stderr.String())
	}
	if entriesAfter := generationClientEntries(t, dir); len(entriesAfter) <= len(entriesBefore) || !bytes.HasPrefix(entriesAfter, entriesBefore) {
		t.Fatal("supported continuation did not enter the actual finite client")
	}
	if result := decodeResult(t, stdout.Bytes()); result["status"] != "terminal" {
		t.Fatalf("restored native prefix did not execute to its completed Review: %v", result)
	}
	after, err := os.ReadFile(path)
	if err != nil || bytes.Equal(before, after) {
		t.Fatalf("supported native continuation made no progress: %v", err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := Run(context.Background(), []string{"listen", dir}, &stdout, &stderr); code != 0 {
		t.Fatalf("supported post-continuation LISTEN: %d %s %s", code, stdout.String(), stderr.String())
	}
	if _, err := store.PublishLogReport(dir, renderReport); err != nil {
		t.Fatalf("supported post-continuation REPORT publication: %v", err)
	}
}

// A test-owned entry counter observes the sole configured finite client. It is
// never a product input or evidence of physical completion.
func instrumentGenerationFixtureClient(t *testing.T, root string) {
	t.Helper()
	marker := filepath.Join(root, "contract-client-entries")
	if err := os.WriteFile(marker, nil, 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(cliFixtureConfigRoot(root), "target-catalog.yaml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	const prefix = "    client_executable_path: "
	line, executable := "", ""
	for _, candidate := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(candidate, prefix) {
			if line != "" {
				t.Fatal("generation fixture requires exactly one observed client")
			}
			line, executable = candidate, strings.TrimPrefix(candidate, prefix)
		}
	}
	if !filepath.IsAbs(executable) || filepath.Clean(executable) != executable {
		t.Fatal("generation fixture client is not a controlled absolute executable")
	}
	quote := func(value string) string { return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'" }
	wrapper := filepath.Join(root, "contract-finite-client")
	body := "#!/bin/sh\nset -eu\nprintf 'entry\\n' >> " + quote(marker) + "\nexec " + quote(executable) + " \"$@\"\n"
	if err := os.WriteFile(wrapper, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(data), line, prefix+wrapper, 1)), 0600); err != nil {
		t.Fatal(err)
	}
}

func generationClientEntries(t *testing.T, dir string) []byte {
	t.Helper()
	path := filepath.Join(filepath.Dir(filepath.Dir(dir)), "contract-client-entries")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func testGenerationPhysicalPrefixFaults(t *testing.T) {
	root, dir := generationNativePrefix(t, true)
	path := filepath.Join(dir, store.RunLogV2Name)
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	answer := filepath.Join(root, "synthetic-answer.yaml")
	if err := os.WriteFile(answer, []byte("cue_schema: chorus-review.cue-response.v2\ninteraction_ref: interaction-000001\nresponse: {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, body, want string }{
		{"missing", "", store.ErrRunLogIncomplete.Error()},
		{"unreadable", "", "permission denied"},
		{"empty", "", store.ErrRunLogIncomplete.Error()},
		{"malformed-json", "{broken\n", "malformed entry"},
		{"non-object", "[]\n", "malformed entry: json: cannot unmarshal array"},
		{"truncated-framing", string(bytes.SplitN(original, []byte{'\n'}, 2)[0]), "unterminated final entry"},
	} {
		t.Run("synthetic-"+tc.name, func(t *testing.T) {
			t.Cleanup(func() {
				if err := os.Chmod(path, 0600); err != nil && !os.IsNotExist(err) {
					t.Error(err)
				}
				if err := os.WriteFile(path, original, 0600); err != nil {
					t.Error(err)
				}
			})
			switch tc.name {
			case "missing":
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			case "unreadable":
				if err := os.Chmod(path, 0); err != nil {
					t.Fatal(err)
				}
				if _, err := os.ReadFile(path); !os.IsPermission(err) {
					t.Fatalf("physical first-log permission fault not exercised: %v", err)
				}
			default:
				if err := os.WriteFile(path, []byte(tc.body), 0600); err != nil {
					t.Fatal(err)
				}
			}
			assertRunContractRefusal(t, dir, answer, tc.want)
		})
	}
	assertGenerationNativeResume(t, dir)
}
