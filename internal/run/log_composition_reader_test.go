package run

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompositionLastEnabledAndStopReader(t *testing.T) {
	t.Run("framing_last_completed", func(t *testing.T) {
		t.Setenv("CHORUS_TEST_V8_READER", "1")
		testFramingInputProcess(t, "use_presented", "")
	})
	t.Run("options_stop", func(t *testing.T) {
		t.Setenv("CHORUS_TEST_V8_READER", "1")
		t.Setenv("CHORUS_TEST_OPTIONS_STOP", "1")
		testFramingInputProcess(t, "use_presented", "options_enabled")
	})
}
func assertCompositionLastFramingReader(t *testing.T, path string) {
	t.Helper()
	assertCompositionReadOnlyListen(t, path, true, false, false, false)
	raw, _, e := Listen(path, "json")
	if e != nil {
		t.Fatal(e)
	}
	var view ListenView
	if e = json.Unmarshal(raw, &view); e != nil {
		t.Fatal(e)
	}
	if view.Status != "terminal" || view.DeliberationSummary.FramingOutcome != "completed" || view.DeliberationSummary.OptionsOutcome != "" {
		t.Fatalf("last Framing output was not recorded completed: %+v", view.DeliberationSummary)
	}
	report, e := os.ReadFile(filepath.Join(path, "report.md"))
	if e != nil || !bytes.Contains(report, []byte("recorded outcome `\"completed\"`")) {
		t.Fatalf("Framing report omitted recorded outcome: %v %s", e, string(report)[:min(len(report), 2600)])
	}
}
func assertCompositionStoppedReader(t *testing.T, path string) {
	t.Helper()
	assertCompositionReadOnlyListen(t, path, true, false, false, false)
	raw, _, e := Listen(path, "json")
	if e != nil {
		t.Fatal(e)
	}
	var view ListenView
	if e = json.Unmarshal(raw, &view); e != nil {
		t.Fatal(e)
	}
	if view.Status != "terminal" || view.DeliberationSummary.OptionsOutcome != "stopped" || view.DeliberationSummary.OptionsFrame {
		t.Fatalf("Options Stop was not distinct from no-build: %+v", view.DeliberationSummary)
	}
	report, e := os.ReadFile(filepath.Join(path, "report.md"))
	if e != nil || !bytes.Contains(report, []byte("recorded outcome `\"stopped\"`")) || bytes.Contains(report, []byte("authorized no build")) {
		t.Fatalf("Options Stop report invented no-build: %v %s", e, string(report)[:min(len(report), 2600)])
	}
}

func TestCompositionLiveReadOnlyListenAfterDeletedSources(t *testing.T) {
	t.Run("selected_no_build", func(t *testing.T) {
		t.Setenv("CHORUS_TEST_V8_READER", "1")
		t.Setenv("CHORUS_TEST_OPTIONS_NO_BUILD", "1")
		testFramingInputProcess(t, "use_presented", "options_enabled")
	})
	t.Run("selected_factual_report", func(t *testing.T) {
		t.Setenv("CHORUS_TEST_V8_READER", "1")
		t.Setenv("CHORUS_TEST_OPTIONS_ACCEPT", "1")
		t.Setenv("CHORUS_TEST_OPTIONS_CHOICE", "1")
		t.Setenv("CHORUS_TEST_IMPLEMENTATION_REPORT_RED", "1")
		t.Setenv("CHORUS_TEST_OPTIONS_DELETE_LIVE", "1")
		testFramingInputProcess(t, "use_presented", "options_enabled")
	})
}

func assertCompositionPublishedReport(t *testing.T, path string, factual bool) {
	t.Helper()
	before := managedBytes(t, path)
	raw, e := os.ReadFile(filepath.Join(path, "report.md"))
	if e != nil {
		t.Fatal(e)
	}
	text := string(raw)
	for _, want := range []string{"Selected Framing input:", "Completed selected Framing output:", "Selected Options frame:"} {
		if !strings.Contains(text, want) {
			t.Fatalf("published report lacks %s", want)
		}
	}
	if factual && (!strings.Contains(text, "Factual implementation report") || !strings.Contains(text, "not_performed")) {
		t.Fatal("published factual report lost unperformed accounting")
	}
	if !factual && !strings.Contains(text, "authorized no build") {
		t.Fatal("no-build reported as missing Options")
	}
	if strings.Contains(text, "No grouping or member selection has run.") || strings.Contains(text, "No options or operator choice exists.") {
		t.Fatal("fresh v8 report used native-era absence labels")
	}
	if !equalBytes(before, managedBytes(t, path)) {
		t.Fatal("reading published report mutated managed bytes")
	}
}

// Run against the actual captured log. Callers remove original source files
// before invoking this observer.
func assertCompositionReadOnlyListen(t *testing.T, path string, framing, frame, choice, report bool) {
	t.Helper()
	before := managedBytes(t, path)
	data, _, e := Listen(path, "json")
	if e != nil {
		t.Fatal(e)
	}
	var view ListenView
	if e = json.Unmarshal(data, &view); e != nil {
		t.Fatal(e)
	}
	for repeat := 0; repeat < 16; repeat++ {
		again, _, err := Listen(path, "json")
		if err != nil || !bytes.Equal(data, again) {
			t.Fatal("read-only listen changed its evidence ordering on the same admitted log", err)
		}
	}
	actual := view.DeliberationSummary
	if actual.FramingOutput != framing || actual.OptionsFrame != frame || actual.OptionChoice != choice || actual.ImplementationReport != report || actual.DecisionFrame || actual.OptionGroups != 0 || actual.SelectedUnitCount < 0 || (frame && !choice && actual.SelectedUnitCount != 0 && view.Status == "terminal") {
		t.Fatalf("fresh v8 listen claimed native/incorrect stage state: %+v", actual)
	}
	if view.Status == "terminal" && frame && !choice && (actual.OptionsOutcome != "no_build" || actual.LastCompletedOutputType != problemOptionsOutcomeV1) {
		t.Fatalf("no-build lost recorded outcome and actual result: %+v", actual)
	}
	if choice && !actual.ImplementationBrief {
		t.Fatalf("selected choice lost exact brief: %+v", actual)
	}
	// EvidenceLocations enumerates direct step roots plus the presented
	// interaction briefs, not refs discovered only inside an interaction
	// brief. Exercise the presentation, accepted answer, logged domain
	// outcome and selected result as separate readable records.
	for kind, want := range map[string]bool{ConfigurationResolutionArtifactV8: true, "chorus-review.forward-interaction-brief.v1": framing, "chorus-review.cue-response.v2": framing, "chorus-review.framing-input.v2": framing, framingOutputV2: framing, problemOptionsOutcomeV1: frame, "chorus-review.problem-options-input-brief.v1": frame, optionsFrameV2: frame, optionChoiceOutcomeV4: choice, "chorus-review.implementation-brief.v4": choice, implementationReportOutcomeV2: report, "chorus-review.implementation-report.v2": report} {
		if !want {
			continue
		}
		found := false
		for _, location := range view.EvidenceLocations {
			if location.ArtifactType == kind {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("read-only listen omitted directly rooted %s", kind)
		}
	}
	human, _, e := Listen(path, "human")
	if e != nil || !bytes.Contains(human, []byte("composition: framing=")) || strings.Contains(string(human), "decision_frame=") {
		t.Fatalf("human listen used native-era status: %s %v", human, e)
	}
	if !equalBytes(before, managedBytes(t, path)) {
		t.Fatal("live observational JSON/human listen mutated managed run bytes")
	}
}
