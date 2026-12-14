package run

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

// replayGap is test-only. It names an exact value the current reduction fails
// to reproduce, including absent objects, array position and nil/empty values.
type replayGap struct {
	Path             string
	Stored, Computed any
}

func replayStateFromReduction(computed ReducedRunLog) State {
	candidate := State{StateSchema: StateSchemaV5, Run: RunState{RunID: computed.RunID, Status: computed.Status, Origin: Origin{Kind: "root"}, Revision: computed.RunRevision, NextInteractionNumber: computed.NextInteractionNumber}, Terminal: computed.Terminal, Configuration: computed.Configuration, ReviewControl: computed.ReviewControl, AssignmentExecution: computed.AssignmentExecution, SourcePackage: computed.SourcePackage, Steps: []StepState{}, NextStepRef: computed.NextStepRef, PendingInteraction: computed.PendingInteraction}
	for _, ref := range computed.StepOrder {
		item := computed.Steps[ref]
		status := item.Status
		switch status {
		case "open":
			status = "running"
		case "closed":
			status = "completed"
		}
		candidate.Steps = append(candidate.Steps, StepState{StepRef: ref, StageRef: item.Stage, Status: status, Inputs: item.Inputs, Attempts: append([]ArtifactRef{}, item.Attempts...), Outputs: append([]ArtifactRef{}, item.Outputs...), Diagnostics: []ArtifactRef{}})
	}
	return candidate
}

func replayValues(value any) (any, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var result any
	if err := decoder.Decode(&result); err != nil {
		return nil, err
	}
	return result, nil
}

func replayDiff(path string, stored, computed any, gaps *[]replayGap) {
	a, aMap := stored.(map[string]any)
	b, bMap := computed.(map[string]any)
	if aMap && bMap {
		keys := make([]string, 0, len(a)+len(b))
		seen := map[string]bool{}
		for key := range a {
			if !seen[key] {
				keys = append(keys, key)
				seen[key] = true
			}
		}
		for key := range b {
			if !seen[key] {
				keys = append(keys, key)
				seen[key] = true
			}
		}
		sort.Strings(keys)
		for _, key := range keys {
			av, hasA := a[key]
			bv, hasB := b[key]
			if !hasA || !hasB {
				*gaps = append(*gaps, replayGap{path + "." + key, presence(av, hasA), presence(bv, hasB)})
				continue
			}
			replayDiff(path+"."+key, av, bv, gaps)
		}
		return
	}
	aList, aArray := stored.([]any)
	bList, bArray := computed.([]any)
	if aArray && bArray {
		if len(aList) != len(bList) {
			*gaps = append(*gaps, replayGap{path + ".length", len(aList), len(bList)})
		}
		for index := 0; index < len(aList) && index < len(bList); index++ {
			replayDiff(path+"["+strconv.Itoa(index)+"]", aList[index], bList[index], gaps)
		}
		for index := len(bList); index < len(aList); index++ {
			*gaps = append(*gaps, replayGap{path + "[" + strconv.Itoa(index) + "]", aList[index], "<absent>"})
		}
		for index := len(aList); index < len(bList); index++ {
			*gaps = append(*gaps, replayGap{path + "[" + strconv.Itoa(index) + "]", "<absent>", bList[index]})
		}
		return
	}
	if !reflect.DeepEqual(stored, computed) {
		*gaps = append(*gaps, replayGap{path, stored, computed})
	}
}

func presence(value any, has bool) any {
	if has {
		return value
	}
	return "<absent>"
}

func compareStoredReplayBoundary(pair storedReplayBoundary) ([]replayGap, error) {
	computed, err := ReduceRunLog(pair.Entries)
	if err != nil {
		return nil, fmt.Errorf("%s/%s: %w", pair.Consumer, pair.Boundary, err)
	}
	storedTree, err := replayValues(pair.State)
	if err != nil {
		return nil, err
	}
	computedTree, err := replayValues(replayStateFromReduction(computed))
	if err != nil {
		return nil, err
	}
	gaps := []replayGap{}
	replayDiff("State", storedTree, computedTree, &gaps)
	return gaps, nil
}

// The CLI and run journey tests export exact, paired on-build snapshots only
// when asked. This test consumes every such boundary in a separate invocation;
// no checked-in or earlier-layout fixture can silently satisfy the replay gate.
func TestReplayAllCapturedBoundaries(t *testing.T) {
	dir := os.Getenv("SPEC046_REPLAY_CAPTURE_DIR")
	if dir == "" {
		t.Skip("set SPEC046_REPLAY_CAPTURE_DIR and run the capture journeys first")
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no on-build paired replay boundaries")
	}
	counts := make(map[string]int)
	totalGaps := 0
	for _, file := range files {
		if file.IsDir() || filepath.Ext(file.Name()) != ".json" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, file.Name()))
		if err != nil {
			t.Fatal(err)
		}
		var pair storedReplayBoundary
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.UseNumber()
		if err := decoder.Decode(&pair); err != nil {
			t.Fatalf("%s: %v", file.Name(), err)
		}
		stored, err := DecodeState(pair.StateBytes)
		if err != nil || !reflect.DeepEqual(stored, pair.State) {
			t.Fatalf("%s: stored state bytes disagree with captured state: %v", file.Name(), err)
		}
		if pair.Consumer == "" || pair.Boundary == "" || !bytes.HasSuffix(pair.LogBytes, []byte{'\n'}) || len(pair.Entries) == 0 || pair.Entries[len(pair.Entries)-1].Sequence != len(pair.Entries) || bytes.Count(pair.LogBytes, []byte{'\n'}) != len(pair.Entries) {
			t.Fatalf("%s: captured log prefix is incomplete or mislabeled", file.Name())
		}
		gaps, err := compareStoredReplayBoundary(pair)
		if err != nil {
			t.Errorf("%s/%s: cannot reduce prefix: %v", pair.Consumer, pair.Boundary, err)
			continue
		}
		counts[pair.Consumer]++
		totalGaps += len(gaps)
		for _, gap := range gaps {
			t.Logf("REPLAY_GAP consumer=%q boundary=%q path=%q stored=%v computed=%v", pair.Consumer, pair.Boundary, gap.Path, gap.Stored, gap.Computed)
		}
		if len(gaps) > 0 {
			t.Errorf("%s/%s: %d field gaps at sequence %d", pair.Consumer, pair.Boundary, len(gaps), len(pair.Entries))
		} else {
			t.Logf("REPLAY_PASS consumer=%q boundary=%q sequence=%d status=%q fields=all-State-nested", pair.Consumer, pair.Boundary, len(pair.Entries), pair.State.Run.Status)
		}
	}
	for _, name := range []string{"Service.Continue", "Service.Cue", "Recovery wave quiescence", "ListenFromReader", "report.Render", "archive.Write", "archive.Open", "archive.listen", "Review publication-failure drain"} {
		if counts[name] == 0 {
			t.Errorf("no on-build replay boundary for consumer %q", name)
		}
	}
	t.Logf("REPLAY_COVERAGE boundaries=%d gaps=%d consumers=%v", len(files), totalGaps, counts)
}

func TestReplayComparisonReportsDistinctNestedAndClearedFields(t *testing.T) {
	ref := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("a", 64), ByteLength: 1}
	created := reducedTestEntry(t, 1, "run_created", `{"run_id":"r-1","layout_generation":"chorus-review.layout.shared-state.v1"}`, ref)
	started := reducedTestEntry(t, 2, "stage_started", `{"stage":"review","step":"review"}`)
	pair := storedReplayBoundary{Consumer: "Service.Continue", Boundary: "test/awaiting_input", Entries: []store.RunLogEntryV2{created, started}, State: State{StateSchema: StateSchemaV5, Run: RunState{RunID: "r-1", Status: "awaiting_input", Revision: 2, Origin: Origin{Kind: "root"}}, Steps: []StepState{{StepRef: "review", StageRef: "review", Status: "awaiting_input", Inputs: []ArtifactRef{}, Attempts: []ArtifactRef{}, Outputs: []ArtifactRef{}, Diagnostics: []ArtifactRef{}}}, PendingInteraction: &PendingInteraction{InteractionRef: "i-1", Brief: ref}}}
	gaps, err := compareStoredReplayBoundary(pair)
	if err != nil {
		t.Fatal(err)
	}
	paths := map[string]bool{}
	for _, gap := range gaps {
		paths[gap.Path] = true
	}
	for _, path := range []string{"State.run.revision", "State.run.status", "State.steps[0].status", "State.pending_interaction"} {
		if !paths[path] {
			t.Fatalf("missing field gap %s: %+v", path, gaps)
		}
	}

	// A later boundary may clear the pending field, but cannot erase the
	// earlier boundary's discrepancy from the comparison evidence.
	pair.Boundary = "test/cleared"
	pair.State.PendingInteraction = nil
	clearedGaps, err := compareStoredReplayBoundary(pair)
	if err != nil {
		t.Fatal(err)
	}
	for _, gap := range clearedGaps {
		if gap.Path == "State.pending_interaction" {
			t.Fatalf("cleared boundary unexpectedly reports pending interaction: %+v", clearedGaps)
		}
	}
}

func TestReplayComparisonKeepsOriginalArrayOrder(t *testing.T) {
	ref := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("a", 64), ByteLength: 1}
	entries := []store.RunLogEntryV2{
		reducedTestEntry(t, 1, "run_created", `{"run_id":"r-1","layout_generation":"chorus-review.layout.shared-state.v1"}`, ref),
		reducedTestEntry(t, 2, "stage_started", `{"stage":"review","step":"step-b"}`),
		reducedTestEntry(t, 3, "stage_started", `{"stage":"review","step":"step-a"}`),
	}
	steps := []StepState{
		{StepRef: "step-b", StageRef: "review", Status: "running", Inputs: []ArtifactRef{}, Attempts: []ArtifactRef{}, Outputs: []ArtifactRef{}, Diagnostics: []ArtifactRef{}},
		{StepRef: "step-a", StageRef: "review", Status: "running", Inputs: []ArtifactRef{}, Attempts: []ArtifactRef{}, Outputs: []ArtifactRef{}, Diagnostics: []ArtifactRef{}},
	}
	pair := storedReplayBoundary{Consumer: "Service.Continue", Boundary: "ordered-steps", Entries: entries, State: State{StateSchema: StateSchemaV5, Run: RunState{RunID: "r-1", Status: "running", Revision: 1, Origin: Origin{Kind: "root"}}, Steps: steps}}
	gaps, err := compareStoredReplayBoundary(pair)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, gap := range gaps {
		found[gap.Path] = true
	}
	if found["State.steps[0].step_ref"] || found["State.steps[1].step_ref"] {
		t.Fatalf("comparison lost the original step order: %+v", gaps)
	}
}
