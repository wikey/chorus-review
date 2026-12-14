package run

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/store"
)

// These synthetic entries check ordered coverage only. Native controller-death
// controls establish the physical meaning of the guarded producer boundaries.
func TestRestoredCleanupOrderedCoverage(t *testing.T) {
	ref := func(c byte) store.ContentRef {
		return store.ContentRef{BlobRef: fmt.Sprintf("sha256:%064x", c), ByteLength: 1}
	}
	request, assignment, waveA, waveB := ref('r'), ref('a'), ref('w'), ref('x')
	authorize := func(step string, wave store.ContentRef) store.RunLogEntryV2 {
		return store.RunLogEntryV2{Kind: "call_authorized", Refs: []store.ContentRef{request, assignment, wave}, Facts: map[string]any{"step": step}}
	}
	start := func(id, step string, wave store.ContentRef) store.RunLogEntryV2 {
		return store.RunLogEntryV2{Kind: "attempt_started", Refs: []store.ContentRef{request, assignment, wave}, Facts: map[string]any{"attempt_id": id, "step": step, "target": "target"}}
	}
	closeWave := func(wave store.ContentRef) store.RunLogEntryV2 {
		return store.RunLogEntryV2{Kind: "wave_recorded", Refs: []store.ContentRef{wave}, Facts: map[string]any{"wave": AssignmentWaveState{WaveRef: "wave", ArtifactRef: wave, Status: "complete"}}}
	}
	finish := store.RunLogEntryV2{Kind: "attempt_finished", Facts: map[string]any{"attempt_id": "one", "outcome": "accepted"}}
	cases := []struct {
		name    string
		entries []store.RunLogEntryV2
		want    []string
	}{
		{"no start", []store.RunLogEntryV2{authorize("review", waveA)}, nil},
		{"uncovered", []store.RunLogEntryV2{authorize("review", waveA), start("one", "review", waveA)}, []string{"one"}},
		{"semantic acceptance", []store.RunLogEntryV2{authorize("review", waveA), start("one", "review", waveA), finish}, []string{"one"}},
		{"exact prior closure", []store.RunLogEntryV2{authorize("review", waveA), start("one", "review", waveA), closeWave(waveA)}, nil},
		{"different wave", []store.RunLogEntryV2{authorize("review", waveA), start("one", "review", waveA), closeWave(waveB)}, []string{"one"}},
		{"later dispatch", []store.RunLogEntryV2{authorize("review", waveA), start("one", "review", waveA), closeWave(waveA), start("one:dispatch-000002", "review", waveA)}, []string{"one:dispatch-000002"}},
		{"all ancestors", []store.RunLogEntryV2{authorize("review", waveA), start("one", "review", waveA), start("one:dispatch-000002", "review", waveA)}, []string{"one", "one:dispatch-000002"}},
		{"child does not cover ancestor", []store.RunLogEntryV2{authorize("review", waveA), start("one", "review", waveA), authorize("review", waveB), start("two", "review", waveB), closeWave(waveB)}, []string{"one"}},
		{"ambiguous step", []store.RunLogEntryV2{authorize("review", waveA), start("one", "review", waveA), authorize("other", waveA), closeWave(waveA)}, []string{"one"}},
		{"missing call correspondence", []store.RunLogEntryV2{start("one", "review", waveA), closeWave(waveA)}, []string{"one"}},
		{"pending is not closure", []store.RunLogEntryV2{authorize("review", waveA), start("one", "review", waveA), {Kind: "interaction_requested"}}, []string{"one"}},
		{"interruption is not closure", []store.RunLogEntryV2{authorize("review", waveA), start("one", "review", waveA), {Kind: "process_interrupted"}}, []string{"one"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for i := range tc.entries {
				tc.entries[i].Sequence = i + 1
			}
			pending := restoredCleanupAtAdmission(tc.entries)
			var got []string
			for _, obligation := range pending {
				got = append(got, obligation.attempt)
				if obligation.sequence < 1 || obligation.request != request || obligation.assignment != assignment || obligation.target != "target" {
					t.Fatalf("lost captured obligation: %#v", obligation)
				}
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("pending=%v want=%v", got, tc.want)
			}
		})
	}
}

func TestRestoredNativeEntryRejectsLegacyCoverage057(t *testing.T) {
	wave := store.ContentRef{BlobRef: "wave"}
	refs := []store.ContentRef{{BlobRef: "request"}, {BlobRef: "assignment"}, wave}
	entries := []store.RunLogEntryV2{
		{Sequence: 1, Kind: "call_authorized", Refs: refs, Facts: map[string]any{"step": "review"}},
		{Sequence: 2, Kind: "attempt_started", Refs: refs, Facts: map[string]any{"step": "review", "attempt_id": "native", "target": "target", "native_entry": nativeDarwinAttemptEntry}},
		{Sequence: 3, Kind: "attempt_started", Refs: refs, Facts: map[string]any{"step": "review", "attempt_id": "legacy", "target": "target"}},
		{Sequence: 4, Kind: "attempt_finished", Facts: map[string]any{"step": "review", "attempt_id": "native", "outcome": "accepted", "diagnostic": ""}},
		{Sequence: 5, Kind: "attempt_artifacts_recorded", Facts: map[string]any{"step": "review", "attempt_id": "native"}},
		{Sequence: 6, Kind: "wave_recorded", Refs: []store.ContentRef{wave}, Facts: map[string]any{"wave": AssignmentWaveState{WaveRef: "wave", ArtifactRef: wave, Status: "complete"}}},
	}
	for _, cut := range []int{5, 6} {
		got := restoredCleanupAtAdmission(entries[:cut])
		if len(got) == 0 || got[0].attempt != "native" || !got[0].native {
			t.Fatalf("legacy closure discharged native entry at %d: %+v", cut, got)
		}
		if cut == 6 && len(got) != 1 {
			t.Fatalf("native change altered legacy closure: %+v", got)
		}
	}
}

func TestRestoredCleanupResultCheckpoint(t *testing.T) {
	for _, outcome := range []string{"accepted", "transport_failed"} {
		for _, state := range []inference.CleanupState{inference.CleanupComplete, inference.CleanupUnknown, inference.CleanupActive} {
			t.Run(fmt.Sprintf("%s/cleanup=%d", outcome, state), func(t *testing.T) {
				wave := store.ContentRef{BlobRef: "wave"}
				observation := inference.CleanupObservation{State: state, AttemptID: "one", Reason: "source_owned_resource_history"}
				diagnostic := ""
				if outcome != "accepted" {
					diagnostic = "ordinary transport failure"
				}
				recorded := cleanupResultDiagnostic(diagnostic, observation)
				if observation.Established() && recorded != diagnostic {
					t.Fatal("established cleanup changed semantic diagnostic")
				}
				entries := []store.RunLogEntryV2{
					{Sequence: 1, Kind: "call_authorized", Refs: []store.ContentRef{{BlobRef: "request"}, {BlobRef: "assignment"}, wave}, Facts: map[string]any{"step": "review"}},
					{Sequence: 2, Kind: "attempt_started", Refs: []store.ContentRef{{BlobRef: "request"}, {BlobRef: "assignment"}, wave}, Facts: map[string]any{"step": "review", "attempt_id": "one", "target": "target"}},
					{Sequence: 3, Kind: "attempt_finished", Facts: map[string]any{"step": "review", "attempt_id": "one", "outcome": outcome, "diagnostic": recorded}},
					{Sequence: 4, Kind: "attempt_artifacts_recorded", Facts: map[string]any{"step": "review", "attempt_id": "one"}},
				}
				if pending := restoredCleanupAtAdmission(entries[:3]); len(pending) != 1 {
					t.Fatal("closure without bound artifacts released a dispatch")
				}
				pending := restoredCleanupAtAdmission(entries)
				if (len(pending) == 0) != observation.Established() {
					t.Fatalf("semantic outcome manufactured physical coverage: cleanup=%v pending=%v", observation, pending)
				}
				entries[3].Facts["attempt_id"] = "other"
				if len(restoredCleanupAtAdmission(entries)) != 1 {
					t.Fatal("foreign artifact pair released a dispatch")
				}
				entries[3].Facts["attempt_id"] = "one"
				entries[3].Facts["step"] = "other"
				if len(restoredCleanupAtAdmission(entries)) != 1 {
					t.Fatal("foreign step released a dispatch")
				}
				entries[3].Facts["step"] = "review"
				entries[3].Sequence++
				if len(restoredCleanupAtAdmission(entries)) != 1 {
					t.Fatal("nonadjacent artifact pair released a dispatch")
				}
			})
		}
	}
	if diagnostic := cleanupResultDiagnostic("accepted", inference.CleanupObservation{}); diagnostic == "accepted" {
		t.Fatal("missing repair observation invented physical proof")
	}
}

// These joins and coverage bits test bookkeeping, not physical completion.
func TestRestoredCleanupResultProcessJoin(t *testing.T) {
	process := store.ContentRef{BlobRef: "process", ByteLength: 1}
	cases := []struct {
		name string
		edit func([]store.RunLogEntryV2)
		want bool
	}{
		{"exact", func([]store.RunLogEntryV2) {}, true},
		{"unreferenced", func(e []store.RunLogEntryV2) { e[2].Refs = nil }, false},
		{"foreign attempt", func(e []store.RunLogEntryV2) { e[2].Facts["attempt_id"] = "other" }, false},
		{"foreign step", func(e []store.RunLogEntryV2) { e[2].Facts["step"] = "other" }, false},
		{"nonadjacent", func(e []store.RunLogEntryV2) { e[2].Sequence++ }, false},
		{"duplicate process", func(e []store.RunLogEntryV2) {
			e[2].Facts["artifacts"] = []ArtifactRef{{InferenceProcessArtifactV2, process}, {InferenceProcessArtifactV2, process}}
		}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			entries := []store.RunLogEntryV2{
				{Sequence: 1, Kind: "attempt_started", Facts: map[string]any{"step": "review", "attempt_id": "one", "target": "target"}},
				{Sequence: 2, Kind: "attempt_finished", Facts: map[string]any{"step": "review", "attempt_id": "one", "diagnostic": "cleanup-capacity-unestablished: directory_cleanup_unestablished"}},
				{Sequence: 3, Kind: "attempt_artifacts_recorded", Refs: []store.ContentRef{process}, Facts: map[string]any{"step": "review", "attempt_id": "one", "artifacts": []ArtifactRef{{InferenceProcessArtifactV2, process}}}},
			}
			tc.edit(entries)
			pending := restoredCleanupAtAdmission(entries)
			if len(pending) != 1 || (pending[0].resultProcess == process) != tc.want {
				t.Fatalf("process join=%#v want=%v", pending, tc.want)
			}
			producer := &runLogProducer{restoredCleanup: pending}
			producer.observeNativeBuiltinCleanup(context.Background(), nil)
			if !errors.Is(producer.restoredCleanupError(nil), errCleanupCapacityUnestablished) {
				t.Fatal("stored join alone discharged physical uncertainty")
			}
		})
	}
	original := []restoredCleanupObligation{{attempt: "one", sequence: 1}, {attempt: "two", sequence: 2}}
	producer := &runLogProducer{restoredCleanup: append([]restoredCleanupObligation{}, original...), restoredPhysicalCoverage: map[int]bool{1: true}}
	if err := producer.restoredCleanupError(nil); err == nil || !strings.Contains(err.Error(), `attempt="two"`) {
		t.Fatalf("one physical observation covered another dispatch: %v", err)
	}
	if !reflect.DeepEqual(producer.restoredCleanup, original) {
		t.Fatal("physical coverage changed immutable admission")
	}
	if err := (&runLogProducer{restoredCleanup: original}).restoredCleanupError(nil); err == nil {
		t.Fatal("fresh writer inherited an earlier writer's physical coverage")
	}
}

func TestRestoredCleanupDirectorySafety(t *testing.T) {
	root := t.TempDir()
	real := filepath.Join(root, "real")
	if err := os.MkdirAll(filepath.Join(real, "client-work"), 0700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "file")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path string
		want bool
	}{
		{filepath.Join(real, "client-work"), true},
		{filepath.Join(root, "absent", "client-work"), true},
		{filepath.Join(link, "client-work"), false},
		{filepath.Join(file, "client-work"), false},
		{link, false},
		{"relative/client-work", false},
		{root + "/real/../real/client-work", false},
	} {
		if got := restoredCleanupDirectorySafe(tc.path); got != tc.want {
			t.Fatalf("path=%q safe=%v want=%v", tc.path, got, tc.want)
		}
	}
	if _, err := os.Stat(filepath.Join(real, "client-work")); err != nil {
		t.Fatalf("safety classification performed cleanup: %v", err)
	}
}

func TestRestoredCleanupSnapshotCannotBeLaundered(t *testing.T) {
	producer := &runLogProducer{state: newReducedRunLog(), restoredCleanup: []restoredCleanupObligation{{attempt: "original", step: "review", sequence: 7}}}
	producer.state.Attempts["original"] = ReducedLogAttempt{Status: "complete", Outcome: "accepted"}
	producer.state.AssignmentExecution.Waves = []AssignmentWaveState{{WaveRef: "wave", Status: "complete"}}
	wave := store.ContentRef{BlobRef: "sha256:wave"}
	entries := []store.RunLogEntryV2{
		{Kind: "attempt_started"}, {Kind: "wave_settled"}, {Kind: "interaction_requested"},
		{Kind: "wave_recorded", Refs: []store.ContentRef{wave}, Facts: map[string]any{"wave": AssignmentWaveState{WaveRef: "wave", Status: "complete", ArtifactRef: wave}}},
	}
	for _, entry := range entries {
		// A veto must precede the writer append, so no writer is supplied.
		if err := producer.append(nil, entry); !errors.Is(err, errCleanupCapacityUnestablished) {
			t.Fatalf("%s lost obligation: %v", entry.Kind, err)
		}
	}
	if len(producer.restoredCleanup) != 1 {
		t.Fatal("logical projection released restored obligation")
	}
	if err := (&runLogProducer{state: producer.state}).restoredCleanupError(nil); err != nil {
		t.Fatalf("fresh producer reinterpreted live events as inherited starts: %v", err)
	}
}

func TestRestoredCleanupDispatchBeforeEffects(t *testing.T) {
	for _, capacity := range []int{0, 1, 4} {
		for _, empty := range []bool{false, true} {
			t.Run(fmt.Sprintf("capacity=%d/empty=%v", capacity, empty), func(t *testing.T) {
				input, calls := parallelInputs(2, capacity)
				plan, err := buildParallelCallPlan(input, calls)
				if err != nil {
					t.Fatal(err)
				}
				producer := &runLogProducer{restoredCleanup: []restoredCleanupObligation{{attempt: "original", step: "review", sequence: 7}}}
				ctx := context.WithValue(context.Background(), restoredCleanupContextKey{}, restoredCleanupContext{producer: producer})
				batches := plan.Batches
				if empty {
					batches = nil
				}
				before, launched, published := 0, 0, 0
				_, err = executeParallelBatches(ctx, *plan, batches, func(ParallelCallBatchV1) error { before++; return nil }, func(child context.Context, call ParallelPlannedCallV1) indexedParallelResult[int] {
					launched++
					return indexedParallelResult[int]{Call: call}
				}, func(indexedParallelResult[int]) error { published++; return nil })
				if !errors.Is(err, errCleanupCapacityUnestablished) || before != 0 || launched != 0 || published != 0 {
					t.Fatalf("pre-effect refusal: error=%v before=%d launched=%d published=%d", err, before, launched, published)
				}
				gate := newCleanupCapacityGate(ctx, capacity)
				defer gate.stopLaunches()
				child := inference.WithCleanupBoundary(ctx, gate.boundary(cleanupCapacityCall{"next", "next", "wave"}))
				if err := inference.GuardCleanupStart(child, func() error { launched++; return nil }); !errors.Is(err, errCleanupCapacityUnestablished) || launched != 0 {
					t.Fatalf("actual start escaped restored denial: %v starts=%d", err, launched)
				}
			})
		}
	}
}
