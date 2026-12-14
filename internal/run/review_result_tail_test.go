package run

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/store"
)

// These are admitted protocol markers, not native process/cleanup qualification.
// The real native witness separately retains its permission fault and actual kill.
type reviewResultTailFixture struct {
	writer        *store.RunWriter
	reader        *store.Store
	dir           string
	state         State
	parent, value store.ContentRef
}

func makeReviewResultTailFixture(t *testing.T, selected, dirty bool) reviewResultTailFixture {
	t.Helper()
	writer, reader, dir := choiceRunFixture(t)
	t.Cleanup(func() { _ = writer.Close() })
	put := func(value any) store.ContentRef {
		t.Helper()
		ref, err := putJSON(reader, value)
		if err != nil {
			t.Fatal(err)
		}
		return ref
	}
	at := time.Unix(100, 0)
	owner, decision := mustBlob(t, reader, "recorded owner"), mustBlob(t, reader, "recorded decision")
	request := mustBlob(t, reader, "discardable original request body")
	value := mustBlob(t, reader, "already admitted selected value")
	wave := put(AssignmentWaveV1{WaveSchema: AssignmentWaveArtifactV1, WaveRef: "recorded-review-wave", Mode: "profile_policy", AssignmentRefs: []store.ContentRef{owner}})
	row := AssignmentState{AssignmentRef: "assignment-000001", AssignmentArtifactRef: owner, Status: "running", DecisionRef: &decision, AttemptRefs: []store.ContentRef{}}
	if err := emitAssignmentRowRunLogV2(writer, reader, dir, at, 0, row); err != nil {
		t.Fatal(err)
	}
	if err := emitWaveRowRunLogV2(writer, reader, dir, at, 0, AssignmentWaveState{WaveRef: "recorded-review-wave", ArtifactRef: wave, Status: "authorized"}); err != nil {
		t.Fatal(err)
	}
	if err := ensureStageStartedRunLogV2(writer, reader, dir, at, "review", "review"); err != nil {
		t.Fatal(err)
	}
	if err := appendAdmittedRunLogV2(writer, reader, dir, at, "call_authorized", stringPtr("review"), stringPtr("review"), []store.ContentRef{request, owner, wave}, map[string]any{"step": "review", "role": "member", "target": "original-target", "compatible_targets": []string{"original-target"}}); err != nil {
		t.Fatal(err)
	}
	if err := emitStartedAttemptRunLogV2(writer, reader, dir, at, "review", "review", "recorded-attempt", "original-target", request, owner, wave); err != nil {
		t.Fatal(err)
	}
	outcome, diagnostic := "transport_failed", ""
	if selected {
		outcome = "accepted"
	}
	if dirty {
		diagnostic = "cleanup-capacity-unestablished: protocol_unknown"
	}
	if err := appendAdmittedRunLogV2(writer, reader, dir, at, "attempt_finished", stringPtr("review"), stringPtr("review"), []store.ContentRef{}, map[string]string{"step": "review", "attempt_id": "recorded-attempt", "outcome": outcome, "diagnostic": diagnostic, "artifact_capture": "required"}); err != nil {
		t.Fatal(err)
	}
	// Preserve original terminal source joins without reading or re-admitting
	// the old request/selected-value bodies.
	wire := reviewAttemptWire{AttemptSchema: ReviewAttemptArtifactV3, AttemptRef: "recorded-attempt", AssignmentRef: owner, AssignmentDecisionRef: decision, AssignmentWaveRef: wave, RequestRef: request, TargetRef: "original-target", ParseStatus: "failed"}
	if selected {
		wire.ParseStatus, wire.FindingCount, wire.StructuredValueRef = "parsed", 1, &value
	}
	parent := put(wire)
	if err := emitAttemptArtifactsRunLogV2(writer, reader, dir, at, "review", "review", "recorded-attempt", 0, []ArtifactRef{{ReviewAttemptArtifactV3, parent}}); err != nil {
		t.Fatal(err)
	}
	producer, err := runLogProducerFor(writer, reader, dir)
	if err != nil {
		t.Fatal(err)
	}
	return reviewResultTailFixture{writer, reader, dir, stateFromReducedRunLogV2(producer.state), parent, value}
}

func TestRecordedReviewResultTailProjection(t *testing.T) {
	for _, selected := range []bool{false, true} {
		t.Run(map[bool]string{false: "failure", true: "selected"}[selected], func(t *testing.T) {
			f := makeReviewResultTailFixture(t, selected, false)
			producer, err := runLogProducerFor(f.writer, f.reader, f.dir)
			if err != nil {
				t.Fatal(err)
			}
			before := captureExecutionBeforeMutation(f.state.AssignmentExecution)
			sequence := producer.state.LastSequence
			projected, changed, err := projectRecordedReviewResultTail(f.reader, f.state, &producer.state)
			if err != nil || !changed || !reflect.DeepEqual(before, f.state.AssignmentExecution) || producer.state.LastSequence != sequence {
				t.Fatalf("projection changed authority/log or failed: %v %v", changed, err)
			}
			row := projected.Assignments[0]
			if !slices.Equal(row.AttemptRefs, []store.ContentRef{f.parent}) {
				t.Fatal("recorded parent ref changed")
			}
			if selected && (row.Status != "selected" || row.SelectedValueRef == nil || *row.SelectedValueRef != f.value || row.SelectedTargetRef != "original-target") {
				t.Fatal("recorded selection changed")
			}
			if !selected && (row.Status != "unresolved" || row.SelectedValueRef != nil) {
				t.Fatal("ordinary failure became a selection")
			}
			f.state.AssignmentExecution = projected
			if _, changed, err := projectRecordedReviewResultTail(f.reader, f.state, &producer.state); err != nil || changed {
				t.Fatalf("projection is not idempotent: %v %v", changed, err)
			}
		})
	}
}

func TestRecordedReviewResultTailUsesCapturedRefs(t *testing.T) {
	f := makeReviewResultTailFixture(t, true, false)
	producer, err := runLogProducerFor(f.writer, f.reader, f.dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, ref := range []store.ContentRef{*producer.state.Attempts["recorded-attempt"].Request, f.value} {
		path, err := f.reader.BlobPath(ref)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	if _, changed, err := projectRecordedReviewResultTail(f.reader, f.state, &producer.state); err != nil || !changed {
		t.Fatalf("projection re-admitted discarded request/value body: %v %v", changed, err)
	}
}

func TestRecordedReviewResultTailRequiresCapturedParent(t *testing.T) {
	f := makeReviewResultTailFixture(t, true, false)
	producer, err := runLogProducerFor(f.writer, f.reader, f.dir)
	if err != nil {
		t.Fatal(err)
	}
	f.state.Steps[0].Attempts = nil
	if _, changed, err := projectRecordedReviewResultTail(f.reader, f.state, &producer.state); err != nil || changed {
		t.Fatalf("unreferenced blob supplied a missing result capture: %v %v", changed, err)
	}
}

func TestRecordedReviewResultTailPublicationAndUnknown(t *testing.T) {
	for _, dirty := range []bool{false, true} {
		t.Run(map[bool]string{false: "recorded-clean-protocol", true: "unknown"}[dirty], func(t *testing.T) {
			f := makeReviewResultTailFixture(t, true, dirty)
			// A fresh writer reconstructs original obligations from admitted facts.
			if err := f.writer.Close(); err != nil {
				t.Fatal(err)
			}
			writer, err := store.OpenRunWriter(f.dir)
			if err != nil {
				t.Fatal(err)
			}
			defer writer.Close()
			original, err := os.ReadFile(filepath.Join(f.dir, store.RunLogV2Name))
			if err != nil {
				t.Fatal(err)
			}
			latest, err := (Service{}).completeRecordedReviewResultTail(writer, f.reader, f.dir, f.state)
			if dirty {
				if !errors.Is(err, errCleanupCapacityUnestablished) || !reflect.DeepEqual(latest.AssignmentExecution, f.state.AssignmentExecution) {
					t.Fatalf("unknown cleanup became publication: %v", err)
				}
				now, _ := os.ReadFile(filepath.Join(f.dir, store.RunLogV2Name))
				if !slices.Equal(original, now) {
					t.Fatal("unknown result tail mutated admitted log")
				}
				return
			}
			if err != nil || latest.AssignmentExecution.Assignments[0].Status != "selected" {
				t.Fatalf("missing publication did not complete: %v", err)
			}
			after, err := ReadReducedRunLogV2(f.reader, f.dir)
			if err != nil {
				t.Fatal(err)
			}
			counts := cleanupConsumerCounts(after.Entries, "review")
			if counts["attempt_started"] != 1 || counts["call_authorized"] != 1 || after.Entries[len(after.Entries)-1].Kind != "assignment_recorded" {
				t.Fatal("result tail replayed work or emitted foreign effect")
			}
			sequence := after.State.LastSequence
			if _, err = (Service{}).completeRecordedReviewResultTail(writer, f.reader, f.dir, latest); err != nil {
				t.Fatal(err)
			}
			producer, _ := runLogProducerFor(writer, f.reader, f.dir)
			if producer.state.LastSequence != sequence {
				t.Fatal("repeat appended another assignment row")
			}
		})
	}
}

func TestRecordedReviewResultTailRejectsIncompleteCapture(t *testing.T) {
	for _, mutation := range []string{"missing rank", "foreign rank", "unknown terminal", "live terminal", "interrupted terminal", "missing selected value", "unreadable parent", "duplicate parent", "foreign assignment", "foreign decision", "foreign request", "foreign wave", "foreign target", "foreign attempt", "foreign response", "invalid schema", "undecodable parent", "unaccepted selection", "missing close sequence", "missing logged request"} {
		t.Run(mutation, func(t *testing.T) {
			f := makeReviewResultTailFixture(t, true, false)
			producer, err := runLogProducerFor(f.writer, f.reader, f.dir)
			if err != nil {
				t.Fatal(err)
			}
			log := cloneReducedLog(producer.state)
			switch mutation {
			case "missing rank":
				delete(log.AttemptRanks, f.parent)
			case "foreign rank":
				log.AttemptRanks[f.parent] = 10
			case "unknown terminal":
				delete(log.Attempts, "recorded-attempt")
			case "live terminal", "interrupted terminal", "unaccepted selection", "missing close sequence", "missing logged request":
				attempt := log.Attempts["recorded-attempt"]
				switch mutation {
				case "live terminal":
					attempt.Status = "running"
				case "interrupted terminal":
					attempt.Outcome = "interrupted"
				case "unaccepted selection":
					attempt.Outcome = "transport_failed"
				case "missing close sequence":
					attempt.ClosedSequence = 0
				case "missing logged request":
					attempt.Request = nil
				}
				log.Attempts["recorded-attempt"] = attempt
			case "missing selected value", "foreign assignment", "foreign decision", "foreign request", "foreign wave", "foreign target", "foreign attempt", "foreign response", "invalid schema":
				wire, err := readJSON[reviewAttemptWire](f.reader, f.parent)
				if err != nil {
					t.Fatal(err)
				}
				foreign := mustBlob(t, f.reader, "foreign source tuple marker")
				switch mutation {
				case "missing selected value":
					wire.StructuredValueRef = nil
				case "foreign assignment":
					wire.AssignmentRef = foreign
				case "foreign decision":
					wire.AssignmentDecisionRef = foreign
				case "foreign request":
					wire.RequestRef = foreign
				case "foreign wave":
					wire.AssignmentWaveRef = foreign
				case "foreign target":
					wire.TargetRef = "foreign-target"
				case "foreign attempt":
					wire.AttemptRef = "foreign-attempt"
				case "foreign response":
					wire.ProviderContentRef = &foreign
				case "invalid schema":
					wire.AttemptSchema = "other"
				}
				ref, err := putJSON(f.reader, wire)
				if err != nil {
					t.Fatal(err)
				}
				f.state.Steps[0].Attempts[0].Content, log.AttemptRanks[ref] = ref, 0
			case "undecodable parent":
				ref := mustBlob(t, f.reader, "{")
				f.state.Steps[0].Attempts[0].Content, log.AttemptRanks[ref] = ref, 0
			case "unreadable parent":
				path, _ := f.reader.BlobPath(f.parent)
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			case "duplicate parent":
				f.state.Steps[0].Attempts = append(f.state.Steps[0].Attempts, f.state.Steps[0].Attempts[0])
			}
			before := captureExecutionBeforeMutation(f.state.AssignmentExecution)
			if _, changed, err := projectRecordedReviewResultTail(f.reader, f.state, &log); err == nil || changed {
				t.Fatalf("incomplete capture accepted: %v %v", changed, err)
			}
			if !reflect.DeepEqual(before, f.state.AssignmentExecution) {
				t.Fatal("rejected projection changed real assignment authority")
			}
		})
	}
}
