package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/archive"
	runpkg "github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
)

func TestCompositionCurrentContainerIsObservableButForkDeferred(t *testing.T) {
	root := t.TempDir()
	var stdout, diagnostic bytes.Buffer
	if code := Run(context.Background(), append([]string{"sing"}, fixtureArgs(t, root, "review")...), &stdout, &diagnostic); code != 0 {
		t.Fatalf("v8 Review sing: %d %s", code, diagnostic.String())
	}
	path := decodeResult(t, stdout.Bytes())["run"].(string)
	live, _, e := runpkg.Listen(path, "json")
	if e != nil {
		t.Fatal(e)
	}
	var observed runpkg.ListenView
	if e = json.Unmarshal(live, &observed); e != nil {
		t.Fatal(e)
	}
	foundV8 := false
	for _, item := range observed.EvidenceLocations {
		if item.ArtifactType == runpkg.ConfigurationResolutionArtifactV8 {
			foundV8 = true
			break
		}
	}
	if !foundV8 {
		t.Fatal("fixture did not produce a v8 captured root")
	}
	// An unfamiliar run-local blob remains inspectable, but contributes no
	// interpreted stage authority without an admitted typed log producer.
	bound, _, e := store.OpenReader(path)
	if e != nil {
		t.Fatal(e)
	}
	unknown, e := bound.PutBlob([]byte("future-domain-v9 fixture only"))
	if e != nil {
		t.Fatal(e)
	}
	first := filepath.Join(root, "current.chorus")
	stdout.Reset()
	diagnostic.Reset()
	if code := runArchive(context.Background(), []string{path, "--output", first}, &stdout, &diagnostic); code != 0 {
		t.Fatalf("current archive: %d %s", code, diagnostic.String())
	}
	foreign := t.TempDir()
	relocated := filepath.Join(foreign, "relocated.chorus")
	if e = os.Rename(first, relocated); e != nil {
		t.Fatal(e)
	}
	if e = os.RemoveAll(filepath.Join(root, "storage")); e != nil {
		t.Fatal(e)
	}
	before, e := os.ReadFile(relocated)
	if e != nil {
		t.Fatal(e)
	}
	file, e := archive.Open(relocated)
	if e != nil {
		t.Fatal(e)
	}
	unfamiliar, e := file.ReadBlob(unknown)
	if e != nil || string(unfamiliar) != "future-domain-v9 fixture only" {
		t.Fatalf("unfamiliar captured content is not inspectable: %v", e)
	}
	archived, e := runpkg.ListenFromReader(file, relocated, "archive", relocated, file.LogLocator(), "json")
	if e != nil {
		t.Fatal(e)
	}
	var read runpkg.ListenView
	if e = json.Unmarshal(archived, &read); e != nil {
		t.Fatal(e)
	}
	if read.Run != observed.Run || read.SourceKind != "archive" || read.Status != observed.Status {
		t.Fatalf("relocation lost run identity/status: %+v", read)
	}
	destination := filepath.Join(foreign, "fork-storage")
	stdout.Reset()
	diagnostic.Reset()
	if code := runFork(context.Background(), []string{relocated, "--storage-root", destination}, &stdout, &diagnostic); code != 1 || !strings.Contains(stdout.String(), "fork_restoration_deferred") {
		t.Fatalf("fork response: code=%d %s %s", code, stdout.String(), diagnostic.String())
	}
	if _, e = os.Stat(destination); !os.IsNotExist(e) {
		t.Fatalf("fork created destination: %v", e)
	}
	after, e := os.ReadFile(relocated)
	if e != nil || !bytes.Equal(before, after) {
		t.Fatalf("inspection/fork modified source: %v", e)
	}
	if files, e := os.ReadDir(foreign); e != nil || len(files) != 1 {
		t.Fatalf("reader or deferred fork created files: %v %v", files, e)
	}
	// A file swapped *after* Open must not change bytes served under an
	// already-admitted content ref.
	replacement := append([]byte{}, before...)
	offset := bytes.Index(replacement, []byte("future-domain-v9 fixture only"))
	if offset < 0 {
		t.Fatal("captured unfamiliar blob absent from archive")
	}
	replacement[offset] = 'F'
	swapped := filepath.Join(foreign, "replacement")
	if e = os.WriteFile(swapped, replacement, 0600); e != nil {
		t.Fatal(e)
	}
	if e = os.Rename(swapped, relocated); e != nil {
		t.Fatal(e)
	}
	if _, e = file.ReadBlob(unknown); e == nil {
		t.Fatal("verified reader served changed bytes after archive pathname replacement")
	}
}

func TestCompositionUnknownLogRootIsObservableWithoutDomainAuthority(t *testing.T) {
	root := t.TempDir()
	var stdout, diagnostic bytes.Buffer
	if code := Run(context.Background(), append([]string{"sing"}, fixtureArgs(t, root, "review")...), &stdout, &diagnostic); code != 0 {
		t.Fatalf("sing: %d %s", code, diagnostic.String())
	}
	path := decodeResult(t, stdout.Bytes())["run"].(string)
	bound, _, e := store.OpenReader(path)
	if e != nil {
		t.Fatal(e)
	}
	admitted, e := runpkg.ReadReducedRunLogV2(bound, path)
	if e != nil || admitted.FirstUnreadable != nil {
		t.Fatalf("current log: %v", e)
	}
	step, ok := admitted.State.Steps["review"]
	if !ok {
		t.Fatal("fixture has no real Review step")
	}
	// Inject one test-only *directly logged* future-domain output on the
	// admitted step. The archive understands its wire/content roots, not v9.
	ref, e := bound.PutBlob([]byte(`{"future-domain-v9":"unresolved fixture"}`))
	if e != nil {
		t.Fatal(e)
	}
	facts, _ := json.Marshal(map[string]any{"step": "review", "output_index": len(step.Outputs), "artifact_type": "chorus-review.future-domain.v9"})
	stepRef, stageRef := "review", step.Stage
	event, e := store.NewRunLogEntryV2(admitted.State.LastSequence+1, time.Now(), "artifact_published", &stepRef, &stageRef, []store.ContentRef{ref}, facts, "")
	if e != nil {
		t.Fatal(e)
	}
	writer, e := store.OpenRunWriter(path)
	if e != nil {
		t.Fatal(e)
	}
	_, e = writer.AppendRunLogV2(event, nil, func(next store.RunLogEntryV2) error {
		_, err := runpkg.ReduceRunLog(append(append([]store.RunLogEntryV2{}, admitted.Entries...), next))
		return err
	})
	closeErr := writer.Close()
	if e != nil || closeErr != nil {
		t.Fatalf("fixture log append: %v %v", e, closeErr)
	}
	source := filepath.Join(root, "future.chorus")
	stdout.Reset()
	diagnostic.Reset()
	if code := runArchive(context.Background(), []string{path, "--output", source}, &stdout, &diagnostic); code != 0 {
		t.Fatalf("archive unfamiliar logged output: %d %s", code, diagnostic.String())
	}
	foreign := t.TempDir()
	moved := filepath.Join(foreign, "relocated.chorus")
	if e = os.Rename(source, moved); e != nil {
		t.Fatal(e)
	}
	if e = os.RemoveAll(filepath.Join(root, "storage")); e != nil {
		t.Fatal(e)
	}
	file, e := archive.Open(moved)
	if e != nil {
		t.Fatalf("unknown domain wrongly made a current container incompatible: %v", e)
	}
	data, e := file.ReadBlob(ref)
	if e != nil || !bytes.Equal(data, []byte(`{"future-domain-v9":"unresolved fixture"}`)) {
		t.Fatalf("unknown declared bytes lost: %v", e)
	}
	output, e := runpkg.ListenFromReader(file, moved, "archive", moved, file.LogLocator(), "json")
	if e != nil {
		t.Fatal(e)
	}
	var view runpkg.ListenView
	if e = json.Unmarshal(output, &view); e != nil {
		t.Fatal(e)
	}
	found := false
	for _, item := range view.EvidenceLocations {
		if item.ArtifactType == "chorus-review.future-domain.v9" && item.Content == ref {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("unknown directly logged output was not observable as uninterpreted evidence")
	}
	if view.DeliberationSummary.DecisionFrame {
		t.Fatal("unknown content acquired native frame authority")
	}
}

func TestCompositionArchiveRefusesMissingDirectV8Root(t *testing.T) {
	root := t.TempDir()
	var stdout, diagnostic bytes.Buffer
	if code := Run(context.Background(), append([]string{"sing"}, fixtureArgs(t, root, "review")...), &stdout, &diagnostic); code != 0 {
		t.Fatalf("sing: %d %s", code, diagnostic.String())
	}
	path := decodeResult(t, stdout.Bytes())["run"].(string)
	raw, _, e := runpkg.Listen(path, "json")
	if e != nil {
		t.Fatal(e)
	}
	var view runpkg.ListenView
	if e = json.Unmarshal(raw, &view); e != nil {
		t.Fatal(e)
	}
	var missing string
	for _, item := range view.EvidenceLocations {
		if item.ArtifactType == runpkg.ConfigurationResolutionArtifactV8 {
			missing = item.Path
			break
		}
	}
	if missing == "" {
		t.Fatal("no directly rooted v8 configuration")
	}
	if e = os.Remove(missing); e != nil {
		t.Fatal(e)
	}
	destination := filepath.Join(root, "must-not-exist.chorus")
	stdout.Reset()
	diagnostic.Reset()
	if code := runArchive(context.Background(), []string{path, "--output", destination}, &stdout, &diagnostic); code == 0 {
		t.Fatal("archive accepted missing directly declared content")
	}
	if _, e = os.Stat(destination); !os.IsNotExist(e) {
		t.Fatalf("missing root created an archive: %v", e)
	}
}
