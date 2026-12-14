package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/archive"
	"github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
)

func TestListenIndexesPendingAssignmentRecoveryResponseContract(t *testing.T) {
	activateInstalledTestBundle(t)
	command := func(args ...string) []byte {
		t.Helper()
		var out, diag bytes.Buffer
		if code := Run(context.Background(), args, &out, &diag); code != 0 {
			t.Fatalf("%s: exit %d: %s", args[0], code, diag.String())
		}
		return out.Bytes()
	}
	decode := func(data []byte, value any) {
		t.Helper()
		if err := json.Unmarshal(data, value); err != nil {
			t.Fatal(err)
		}
	}
	var start struct {
		Run, Status string
		Brief       string `json:"pending_interaction"`
	}
	decode(command(append([]string{"sing"}, fixtureArgs(t, t.TempDir(), "malformed")...)...), &start)
	if start.Status != "awaiting_input" || !filepath.IsAbs(start.Run) || !filepath.IsAbs(start.Brief) {
		t.Fatalf("no pending recovery: %+v", start)
	}
	wantRun := snapshotTree(t, start.Run)
	readLive, _, err := store.OpenReader(start.Run)
	if err != nil {
		t.Fatal(err)
	}

	// Both readers authenticate the content digest and length. Follow only
	// locators actually published for the current pending interaction.
	inspect := func(source string, reader run.Reader) run.ListenView {
		t.Helper()
		raw := command("listen", "--format", "json", source)
		var view run.ListenView
		decode(raw, &view)
		if view.Source != source || view.PendingInteraction == nil {
			t.Fatalf("no pending recovery view for %q", source)
		}
		readIndexed := func(name, kind string, ref store.ContentRef) ([]byte, string) {
			t.Helper()
			var paths []string
			for _, row := range view.EvidenceLocations {
				if row.Content == ref && (kind == "" || row.ArtifactType == kind) {
					paths = append(paths, row.Path)
				}
			}
			if len(paths) != 1 {
				t.Fatalf("pending %s has %d indexed rows, want one", name, len(paths))
			}
			if path, err := reader.BlobPath(ref); err != nil || path != paths[0] {
				t.Fatalf("pending %s locator %q, want %q: %v", name, paths[0], path, err)
			}
			data, err := reader.ReadBlob(ref)
			if err != nil {
				t.Fatal(err)
			}
			return data, paths[0]
		}
		var brief struct {
			Label struct {
				Type string `json:"type"`
			} `json:"label"`
			Target struct {
				InteractionRef string `json:"interaction_ref"`
			} `json:"target"`
			DisplayPrompt  store.ContentRef `json:"display_prompt"`
			ResponseSchema store.ContentRef `json:"response_schema"`
		}
		wire, briefPath := readIndexed("brief", "", view.PendingInteraction.Brief)
		decode(wire, &brief)
		if brief.Label.Type != "assignment_recovery" || brief.Target.InteractionRef != view.PendingInteraction.InteractionRef {
			t.Fatal("indexed brief does not bind the pending assignment recovery")
		}
		readIndexed("display prompt", "", brief.DisplayPrompt)
		_, contractPath := readIndexed("response contract", "chorus-review.schema.assignment-recovery-response-v1.schema.json", brief.ResponseSchema)
		if source == start.Run && briefPath != start.Brief {
			t.Fatalf("indexed brief path %q, want %q", briefPath, start.Brief)
		}
		if source != start.Run && (view.SourceKind != "portable_archive" || !strings.HasPrefix(contractPath, source+"#")) {
			t.Fatalf("response contract locator %q is not a member of %q", contractPath, source)
		}
		if !bytes.Equal(raw, command("listen", "--format", "json", source)) {
			t.Fatal("repeat listen returned different evidence")
		}
		return view
	}
	live := inspect(start.Run, readLive)
	if !equalTree(wantRun, snapshotTree(t, start.Run)) {
		t.Fatal("listen mutated the live run")
	}

	created := filepath.Join(t.TempDir(), "pending.chorus")
	command("archive", start.Run, "--output", created)
	moved := filepath.Join(t.TempDir(), "relocated.chorus")
	if err := os.Rename(created, moved); err != nil {
		t.Fatal(err)
	}
	readFile := func(path string) []byte {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	wantArchive := readFile(moved)
	if err := os.Rename(start.Run, start.Run+".withheld"); err != nil {
		t.Fatal(err)
	}
	readArchive, err := archive.Open(moved)
	if err != nil {
		t.Fatal(err)
	}
	archived := inspect(moved, readArchive)
	if *archived.PendingInteraction != *live.PendingInteraction || archived.Log != readArchive.LogLocator() {
		t.Fatal("relocated archive did not preserve the same pending presentation")
	}
	if !bytes.Equal(wantArchive, readFile(moved)) || !equalTree(wantRun, snapshotTree(t, start.Run+".withheld")) {
		t.Fatal("archived listen mutated its archive or source run")
	}
}
