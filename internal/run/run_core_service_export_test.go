package run

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/wikey/chorus-review/internal/store"
	"reflect"
	"testing"
)

// RunCoreServiceHandlerCases is compiled only into the run test package.
// The external test supplies the shipped CLI receiver, avoiding run -> cli.
func RunCoreServiceHandlerCases(t *testing.T, command func(context.Context, []string, io.Writer, io.Writer, Service, string) int) {
	t.Helper()
	for _, mode := range []string{"review", "malformed"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			selected, _ := fixtureSelection(t, root, buildFixture(t), map[string]string{"review": "review", "malformed": "echo"}[mode])
			fixture := newCurrentReviewFixture(t, filepath.Join(root, "storage"), selected)
			calls, deny := 0, false
			service := Service{StageGraph: func(r ConfigurationResolutionV8) (StageGraph, error) {
				calls++
				if deny {
					return StageGraph{}, errors.New("observation must not construct a graph")
				}
				return builtinRunStageGraphV8(r)
			}}
			invoke := func(args ...string) SingResult {
				t.Helper()
				var out, diagnostic bytes.Buffer
				if code := command(context.Background(), args, &out, &diagnostic, service, fixture.Input.ExecutablePath); code != 0 {
					t.Fatalf("actual handler %v: code=%d %s %s", args, code, &out, &diagnostic)
				}
				var result SingResult
				if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &result); err != nil || result.Run == nil || result.Report == nil {
					t.Fatalf("actual attached report result: %+v %v", result, err)
				}
				return result
			}
			initial := invoke("sing", "--profile", fixture.Input.Selection.ProfileID, "--focus", fixture.Input.Selection.FocusID, "--review-bundle", fixture.Input.Selection.ReviewBundlePath)
			if calls == 0 {
				t.Fatal("fresh handler discarded its Service")
			}
			path := *initial.Run
			n := calls
			invoke("sing", "--run", path)
			if calls <= n {
				t.Fatal("ContinueNativeCLI handler discarded its Service")
			}
			state := readRunState(t, path)
			schema := ReviewControlResponseV2
			if mode == "malformed" {
				schema = "chorus-review.assignment-recovery-response.v1"
			}
			response := map[string]any{"response_schema": schema, "action": "stop"}
			answer := writeStructuredCue(t, root, "handler-answer.yaml", state.PendingInteraction.InteractionRef, response)
			n = calls
			invoke("cue", path, "--answer", answer)
			if calls < n+2 {
				t.Fatal("Cue failed to use the instance at private locate and publication recheck")
			}
			deny = true
			n = calls
			before := waveManagedSnapshot(t, path)
			var out, diagnostic bytes.Buffer
			if code := command(context.Background(), []string{"listen", "--format", "json", path}, &out, &diagnostic, service, fixture.Input.ExecutablePath); code != 0 || !json.Valid(bytes.TrimSpace(out.Bytes())) {
				t.Fatalf("description-free LISTEN: %d %s", code, &diagnostic)
			}
			if calls != n || !reflect.DeepEqual(before, waveManagedSnapshot(t, path)) {
				t.Fatal("LISTEN constructed descriptions or wrote")
			}
			invoke("sing", "--run", path)
			if calls != n {
				t.Fatal("closed completion/report publication constructed descriptions")
			}
			if mode == "review" {
				runCoreOpaqueHandlerObservation(t, path, invoke, command, service, fixture.Input.ExecutablePath)
			}
		})
	}
}

type runCoreObservedReader struct {
	*store.Store
	reads map[string]int
}

func (r runCoreObservedReader) ReadBlob(ref store.ContentRef) ([]byte, error) {
	r.reads[ref.BlobRef]++
	return r.Store.ReadBlob(ref)
}

func runCoreOpaqueHandlerObservation(t *testing.T, path string, invoke func(...string) SingResult, command func(context.Context, []string, io.Writer, io.Writer, Service, string) int, service Service, executable string) {
	t.Helper()
	reader := mustReader(t, path)
	admitted, err := ReadReducedRunLogV2(reader, path)
	if err != nil || admitted.FirstUnreadable != nil {
		t.Fatal(err)
	}
	cut := 0
	var terminal store.RunLogEntryV2
	for _, e := range admitted.Entries {
		if e.Kind == "stage_finished" && e.StepRef != nil && *e.StepRef == "review" {
			cut = e.Sequence
		}
		if e.Kind == "run_terminal" {
			terminal = e
		}
	}
	if cut == 0 || terminal.Kind == "" {
		t.Fatal("native Review closure/terminal prefix absent")
	}
	raw, err := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.Split(bytes.TrimSuffix(raw, []byte{'\n'}), []byte{'\n'})
	if err := os.WriteFile(filepath.Join(path, store.RunLogV2Name), append(bytes.Join(lines[:cut], []byte{'\n'}), '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	writer, reader, _, dir, err := openRunCustody(path)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	at := time.Now().UTC()
	stage, step := "opaque-stage", "opaque-step"
	if err := ensureStageStartedRunLogV2(writer, reader, dir, at, stage, step); err != nil {
		t.Fatal(err)
	}
	observe := func(expected string) {
		t.Helper()
		var out, diagnostic bytes.Buffer
		if code := command(context.Background(), []string{"listen", "--format", "json", path}, &out, &diagnostic, service, executable); code != 0 {
			t.Fatalf("opaque native LISTEN: %d %s", code, &diagnostic)
		}
		var view ListenView
		if err := json.Unmarshal(out.Bytes(), &view); err != nil {
			t.Fatal(err)
		}
		found := false
		for _, summary := range view.SlotSummary {
			if summary.StepRef == step && summary.StageRef == stage && summary.Status == expected {
				found = true
			}
		}
		if !found {
			t.Fatalf("opaque lifecycle absent: %+v", view.SlotSummary)
		}
	}
	observe("running")
	poison, err := reader.PutBlob([]byte("unreferenced poison child"))
	if err != nil {
		t.Fatal(err)
	}
	body := []byte(" { \"private_semantics\": \"OPAQUE-SEMANTICS-MUST-NOT-RENDER\", \"child_ref\": \"" + poison.BlobRef + "\" } \n")
	selected, err := reader.PutBlob(body)
	if err != nil {
		t.Fatal(err)
	}
	other, err := reader.PutBlob([]byte("later output is not the selected result"))
	if err != nil {
		t.Fatal(err)
	}
	poisonPath, err := reader.BlobPath(poison)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(poisonPath); err != nil {
		t.Fatal(err)
	}
	if err := emitAddedStepOutputsRunLogV2(writer, reader, dir, at, stage, step, 0, []ArtifactRef{{ArtifactType: "unfamiliar.result.v1", Content: selected}, {ArtifactType: "unfamiliar.other.v1", Content: other}}); err != nil {
		t.Fatal(err)
	}
	if err := appendAdmittedRunLogV2(writer, reader, dir, at, "stage_finished", &stage, &step, []store.ContentRef{selected}, map[string]any{"stage": stage, "step": step, "outcome": "completed"}); err != nil {
		t.Fatal(err)
	}
	observe("completed")
	now, err := ReadReducedRunLogV2(reader, path)
	if err != nil || now.FirstUnreadable != nil || now.State.Steps[step].Result == nil || *now.State.Steps[step].Result != selected {
		t.Fatal("opaque actual selection not admitted", err)
	}
	spy := runCoreObservedReader{Store: reader, reads: map[string]int{}}
	if _, err := renderListenState(spy, stateFromReducedRunLogV2(now.State), "live_run", path, filepath.Join(path, store.RunLogV2Name), "json", now.State); err != nil || spy.reads[poison.BlobRef] != 0 || spy.reads[selected.BlobRef] == 0 {
		t.Fatal("opaque LISTEN skipped root or followed unknown child", err)
	}
	if err := appendAdmittedRunLogV2(writer, reader, dir, at, terminal.Kind, terminal.StageRef, terminal.StepRef, terminal.Refs, terminal.Facts); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	// invoke carries the already armed constructor trap. Closed native
	// completion and its attached production REPORT must remain graph-free.
	result := invoke("sing", "--run", path)
	report, err := os.ReadFile(*result.Report)
	if err != nil {
		t.Fatal(err)
	}
	text := string(report)
	if !strings.Contains(text, "Selected result:") || !strings.Contains(text, selected.BlobRef) || strings.Contains(text, "OPAQUE-SEMANTICS-MUST-NOT-RENDER") || strings.Contains(text, poison.BlobRef) {
		t.Fatal("native report lost selected ref or traversed opaque semantics")
	}
	reader = mustReader(t, path)
	got, err := reader.ReadBlob(selected)
	if err != nil || !bytes.Equal(got, body) {
		t.Fatal("native selected bytes changed", err)
	}
	bodyPath, err := reader.BlobPath(selected)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(bodyPath); err != nil {
		t.Fatal(err)
	}
	var out, diagnostic bytes.Buffer
	if code := command(context.Background(), []string{"listen", "--format", "json", path}, &out, &diagnostic, service, executable); code != 1 || out.Len() != 0 || diagnostic.Len() == 0 {
		t.Fatal("required opaque selected read fault swallowed")
	}
	result = invoke("sing", "--run", path)
	report, err = os.ReadFile(*result.Report)
	if err != nil || !strings.Contains(string(report), "unavailable") || !strings.Contains(string(report), selected.BlobRef) {
		t.Fatal("missing opaque result lost ordinary report availability", err)
	}
}
