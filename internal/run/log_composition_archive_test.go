package run

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/store"
)

func TestCompositionArchiveOutcomeAfterRelocation(t *testing.T) {
	t.Run("selected_report", func(t *testing.T) {
		t.Setenv("CHORUS_TEST_V8_ARCHIVE", "1")
		t.Setenv("CHORUS_TEST_OPTIONS_ACCEPT", "1")
		t.Setenv("CHORUS_TEST_OPTIONS_CHOICE", "1")
		t.Setenv("CHORUS_TEST_IMPLEMENTATION_REPORT_RED", "1")
		t.Setenv("CHORUS_TEST_OPTIONS_DELETE_LIVE", "1")
		testFramingInputProcess(t, "use_presented", "options_enabled")
	})
	t.Run("framing_completed", func(t *testing.T) {
		t.Setenv("CHORUS_TEST_V8_ARCHIVE", "1")
		testFramingInputProcess(t, "use_presented", "")
	})
	t.Run("no_build", func(t *testing.T) {
		t.Setenv("CHORUS_TEST_V8_ARCHIVE", "1")
		t.Setenv("CHORUS_TEST_OPTIONS_NO_BUILD", "1")
		testFramingInputProcess(t, "use_presented", "options_enabled")
	})
	t.Run("stop", func(t *testing.T) {
		t.Setenv("CHORUS_TEST_V8_ARCHIVE", "1")
		t.Setenv("CHORUS_TEST_OPTIONS_STOP", "1")
		testFramingInputProcess(t, "use_presented", "options_enabled")
	})
}

// Assert the operator projection with the physical CLI, then resolve each
// citation from authenticated archive bytes after the live run is gone.
func assertChosenArchive(t *testing.T, binary, path, outcome string, briefRef store.ContentRef, brief deliberate.ImplementationBriefV4Wire, open int) {
	t.Helper()
	liveRaw, err := parallelFixtureCLI(t.Context(), binary, "listen", "--format", "json", path)
	var live ListenView
	if err != nil || json.Unmarshal(liveRaw, &live) != nil {
		t.Fatalf("live listen: %s %v", liveRaw, err)
	}
	if s := live.DeliberationSummary; s.OptionsOutcome != outcome || !s.OptionsFrame || s.SelectedUnitCount != open || !s.ImplementationBrief || !s.ImplementationReport || s.OptionChoice != (open != 0) {
		t.Fatalf("wrong live handoff summary: %+v", s)
	}
	liveReport, err := os.ReadFile(filepath.Join(path, "report.md"))
	if err != nil {
		t.Fatal(err)
	}
	if open == 0 && (!bytes.Contains(liveReport, []byte("The operator settled every build Problem")) || bytes.Contains(liveReport, []byte("recorded outcome is unresolved"))) {
		t.Fatal("all-bound report misstates its empty frame")
	}
	for _, unit := range brief.Units {
		label := "settled at Options input"
		if unit.Origin.Kind != "chosen" {
			label = "selected at Option Choice"
		}
		if !bytes.Contains(liveReport, []byte(fmt.Sprintf("`%q`: %s", unit.UnitRef, label))) {
			t.Fatalf("report omitted the recorded origin for %s", unit.UnitRef)
		}
	}
	created := filepath.Join(t.TempDir(), "original.chorus")
	if out, err := parallelFixtureCLI(t.Context(), binary, "archive", path, "--output", created); err != nil {
		t.Fatalf("archive: %v %s", err, out)
	}
	moved := filepath.Join(t.TempDir(), "relocated.chorus")
	if err := os.Rename(created, moved); err != nil {
		t.Fatal(err)
	}
	withheld := path + ".fixture-withheld"
	if err := os.Rename(path, withheld); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := os.Rename(withheld, path); err != nil {
			t.Error(err)
		}
	}()
	archivedRaw, err := parallelFixtureCLI(t.Context(), binary, "listen", "--format", "json", moved)
	var archived ListenView
	if err != nil || json.Unmarshal(archivedRaw, &archived) != nil || !reflect.DeepEqual(live.DeliberationSummary, archived.DeliberationSummary) {
		t.Fatalf("relocated listen differs: %s %v", archivedRaw, err)
	}
	members := archiveChosenFixtureMembers(t, moved, liveReport)
	archivedBrief, err := members.ReadBlob(briefRef)
	var handoff deliberate.ImplementationBriefV4Wire
	if err != nil || json.Unmarshal(archivedBrief, &handoff) != nil || !reflect.DeepEqual(brief, handoff) {
		t.Fatalf("relocated run lost exact brief: %v", err)
	}
	var selected [][]byte
	for _, unit := range handoff.Units {
		if unit.Origin.Kind != "chosen" {
			if _, err := members.ReadBlob(*unit.FrameContentRef); err != nil {
				t.Fatalf("lost recorded Options input for %s: %v", unit.UnitRef, err)
			}
			continue
		}
		sources, err := ResolveChosenBriefSources(members, unit)
		if err != nil || len(sources) != len(unit.Solution.SourceRefs) || len(sources) < 2 || sources[0].Alias != "selected-problem" || sources[0].Evidence != *unit.Origin.OptionsInputAnswerRef || sources[1].Alias != "original-counsel-1" {
			t.Fatalf("relocated run lost chosen sources for %s: %v", unit.UnitRef, err)
		}
		var p deliberate.ProblemV1
		if err := json.Unmarshal(sources[0].Content, &p); err != nil || !reflect.DeepEqual(p, unit.WorkFrame.Problem) {
			t.Fatalf("resolved wrong selected-problem for %s: %+v %v", unit.UnitRef, p, err)
		}
		root, err := members.ReadBlob(sources[1].Evidence)
		var wave counselWaveResultV8
		if err != nil || json.Unmarshal(root, &wave) != nil || len(wave.Roles) == 0 {
			t.Fatalf("cannot read captured upstream namespace: %v", err)
		}
		if want, err := members.ReadBlob(wave.Roles[0].ResponseRef); err != nil || !bytes.Equal(want, sources[1].Content) {
			t.Fatalf("upstream alias does not resolve to the captured Counsel bytes: %v", err)
		}
		selected = append(selected, sources[0].Content)
	}
	if len(selected) < 2 || bytes.Equal(selected[0], selected[1]) {
		t.Fatal("distinct chosen units resolved to an interchangeable source")
	}
}

type chosenArchiveMembers map[store.ContentRef][]byte

func (m chosenArchiveMembers) ReadBlob(ref store.ContentRef) ([]byte, error) {
	if data, ok := m[ref]; ok {
		return data, nil
	}
	return nil, fmt.Errorf("relocated archive lacks %v", ref)
}

func archiveChosenFixtureMembers(t *testing.T, path string, wantReport []byte) chosenArchiveMembers {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	tr := tar.NewReader(f)
	members := chosenArchiveMembers{}
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		if h.Name == "report.md" && bytes.Equal(data, wantReport) {
			wantReport = nil
		}
		if strings.HasPrefix(h.Name, "blobs/sha256/") {
			digest := fmt.Sprintf("%x", sha256.Sum256(data))
			if h.Name != "blobs/sha256/"+digest[:2]+"/"+digest[2:] {
				t.Fatalf("archive blob identity mismatch: %s", h.Name)
			}
			members[store.ContentRef{BlobRef: "sha256:" + digest, ByteLength: h.Size}] = data
		}
	}
	if wantReport != nil {
		t.Fatal("relocated archive did not retain the exact live report")
	}
	return members
}

func assertCompositionArchiveParity(t *testing.T, binary, path, outcome string) {
	t.Helper()
	before := managedBytes(t, path)
	liveRaw, e := parallelFixtureCLI(context.Background(), binary, "listen", "--format", "json", path)
	if e != nil {
		t.Fatalf("live listen: %v %s", e, liveRaw)
	}
	var live ListenView
	if e = json.Unmarshal(liveRaw, &live); e != nil {
		t.Fatal(e)
	}
	if live.DeliberationSummary.OptionsOutcome != outcome {
		t.Fatalf("live outcome %q expected %q", live.DeliberationSummary.OptionsOutcome, outcome)
	}
	root := t.TempDir()
	created := filepath.Join(root, "created.chorus")
	if out, e := parallelFixtureCLI(context.Background(), binary, "archive", path, "--output", created); e != nil {
		t.Fatalf("archive: %v %s", e, out)
	}
	foreign := t.TempDir()
	moved := filepath.Join(foreign, "relocated.chorus")
	if e = os.Rename(created, moved); e != nil {
		t.Fatal(e)
	}
	archiveBefore, e := os.ReadFile(moved)
	if e != nil {
		t.Fatal(e)
	}
	if !equalBytes(before, managedBytes(t, path)) {
		t.Fatal("archive creation or live listen mutated managed run bytes")
	}
	if e = os.RemoveAll(path); e != nil {
		t.Fatal(e)
	}
	archivedRaw, e := parallelFixtureCLI(context.Background(), binary, "listen", "--format", "json", moved)
	if e != nil {
		t.Fatalf("relocated listen: %v %s", e, archivedRaw)
	}
	var archived ListenView
	if e = json.Unmarshal(archivedRaw, &archived); e != nil {
		t.Fatal(e)
	}
	if archived.Run != live.Run || archived.DeliberationSummary.OptionsOutcome != outcome || archived.DeliberationSummary.FramingOutcome != live.DeliberationSummary.FramingOutcome || archived.DeliberationSummary.DecisionFrame || archived.DeliberationSummary.OptionGroups != 0 || archived.DeliberationSummary.OptionsFrame != live.DeliberationSummary.OptionsFrame || archived.DeliberationSummary.LastCompletedOutputType != live.DeliberationSummary.LastCompletedOutputType {
		t.Fatalf("archived outcome/result diverged from admitted live log: live=%+v archived=%+v", live.DeliberationSummary, archived.DeliberationSummary)
	}
	kinds := []string{ConfigurationResolutionArtifactV8, "chorus-review.framing-input.v2", framingOutputV2}
	if outcome != "" {
		kinds = append(kinds, problemOptionsOutcomeV1)
	}
	if outcome == "completed" {
		kinds = append(kinds, optionsFrameV2, optionChoiceOutcomeV4, "chorus-review.implementation-brief.v4", implementationReportOutcomeV2, "chorus-review.implementation-report.v2")
	}
	for _, kind := range kinds {
		found := false
		for _, item := range archived.EvidenceLocations {
			if item.ArtifactType == kind {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("relocated archive lost direct producer root %s", kind)
		}
	}
	archiveAfter, e := os.ReadFile(moved)
	if e != nil || !bytes.Equal(archiveBefore, archiveAfter) {
		t.Fatalf("read mutated archive: %v", e)
	}

	if files, e := os.ReadDir(foreign); e != nil || len(files) != 1 {
		t.Fatalf("archive inspection materialized a run: %v %v", files, e)
	}
}
