package run

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/store"
)

type recoveryPrefixFixture051 struct {
	run, id    string
	reader     *store.Store
	full       AdmittedRunLogV2
	wire       []byte
	answer     int
	capture    recoveryCommitCaptureV1
	captureRef store.ContentRef
}

// These generic capture-address projection tests use genuine current Review
// mixed recovery. Ballot-specific mixed recovery remains a separate T007 owner.
// Later healthy-log cuts are synthetic, never controller-death evidence.
func newReviewMixedRecoverySeed051(t *testing.T) mixedRecoveryFixture {
	t.Helper()
	root := t.TempDir()
	selection := contrastoSelection(t, root, buildFixture(t), map[string]string{"systems_architect": "malformed-fallback", "documentation_writer": "malformed-fallback"}, "")
	selection.Profile.FramingChorus = nil
	selection.Profile.OptionsChorus = nil
	selection.Profile.OptionMode = ""
	selection.Deliberation = nil
	fixture := newCurrentReviewFixture(t, root, selection)
	initial, err := (Service{}).Sing(context.Background(), fixture.Input)
	if err != nil || initial.Run == nil {
		t.Fatalf("current Review mixed seed creation: %#v %v", initial, err)
	}
	state := readRunState(t, *initial.Run)
	reader := mustReader(t, *initial.Run)
	log, err := ReadReducedRunLogV2(reader, *initial.Run)
	if err != nil || log.FirstUnreadable != nil || state.PendingInteraction == nil {
		t.Fatal("current Review mixed seed admission", err)
	}
	interaction := state.PendingInteraction.InteractionRef
	recovery := log.State.Interactions[interaction].Recovery
	if recovery == nil || len(recovery.Failures) != 2 || recovery.Failures[0].Step != "review" || recovery.Failures[1].Step != "review" {
		t.Fatal("current Review mixed seed lacks exactly two failed calls")
	}
	brief, err := readJSON[assignmentRecoveryBriefV1](reader, state.PendingInteraction.Brief)
	if err != nil {
		t.Fatal(err)
	}
	var exact []byte
	target := ""
	for _, artifact := range reviewStep(&state).Attempts {
		if artifact.ArtifactType != ReviewAttemptArtifactV3 {
			continue
		}
		attempt, err := readJSON[reviewAttemptWire](reader, artifact.Content)
		if err != nil {
			t.Fatal(err)
		}
		if attempt.ProviderContentRef != nil && attempt.StructuredValueRef != nil {
			exact, err = reader.ReadBlob(*attempt.ProviderContentRef)
			if err != nil {
				t.Fatal(err)
			}
			target = attempt.TargetRef
			break
		}
	}
	if len(exact) == 0 || target == recovery.Failures[1].Target || recovery.RecoverySchema != scopedRecoveryInteractionSchema && !containsString(recovery.Failures[1].CompatibleTargets, target) {
		t.Fatalf("current Review seed lacks exact accepted supply/distinct compatible retry target: bytes=%d peer=%q current=%q compatible=%v", len(exact), target, recovery.Failures[1].Target, recovery.Failures[1].CompatibleTargets)
	}
	file := filepath.Join(root, "accepted-review.json")
	if err := os.WriteFile(file, exact, 0600); err != nil {
		t.Fatal(err)
	}
	return mixedRecoveryFixture{run: *initial.Run, responsePath: file, interaction: interaction, reader: reader, state: state, brief: brief, exact: exact, step: "review", target: target}
}

func newRecoveryPrefixFixture051(t *testing.T) recoveryPrefixFixture051 {
	t.Helper()
	mixed := newReviewMixedRecoverySeed051(t)
	action := "dispatch_target"
	if mixed.brief.Facts.FactsSchema == scopedAssignmentRecoveryFacts {
		action = "retry_same_target"
	}
	if _, e := submitReviewCue(t, mixed.run, mixed.interaction, mixedRecoveryAnswer(mixed, action)); e != nil {
		t.Fatal(e)
	}
	full, e := ReadReducedRunLogV2(mixed.reader, mixed.run)
	if e != nil || full.FirstUnreadable != nil {
		t.Fatal("mixed recovery fixture", e, full.FirstUnreadable)
	}
	interaction := full.State.Interactions[mixed.interaction]
	if interaction.Capture == nil {
		t.Fatal("fixture lacks accepted capture")
	}
	capture, e := readJSON[recoveryCommitCaptureV1](mixed.reader, *interaction.Capture)
	if e != nil {
		t.Fatal(e)
	}
	answer := -1
	for i, entry := range full.Entries {
		if entry.Kind == "interaction_answered" && entry.Facts["interaction_id"] == mixed.interaction {
			answer = i
			break
		}
	}
	if answer < 0 {
		t.Fatal("fixture lacks accepted answer")
	}
	// The family-neutral fixture must retain both an operator publication and
	// a real launching wave, not substitute a supply-only or retry-only seed.
	required := map[string]bool{"artifact_published": false, "wave_recorded": false, "call_authorized": false, "attempt_started": false}
	for _, entry := range full.Entries[answer+1:] {
		if _, ok := required[entry.Kind]; ok {
			required[entry.Kind] = true
		}
	}
	for kind, present := range required {
		if !present {
			t.Fatalf("current mixed Review capture lacks required generic effect %s", kind)
		}
	}
	wire, e := os.ReadFile(filepath.Join(mixed.run, store.RunLogV2Name))
	if e != nil {
		t.Fatal(e)
	}
	return recoveryPrefixFixture051{mixed.run, mixed.interaction, mixed.reader, full, wire, answer, capture, *interaction.Capture}
}
func (f recoveryPrefixFixture051) cut(t *testing.T, count int) []byte {
	t.Helper()
	lines := bytes.SplitAfter(f.wire, []byte{'\n'})
	prefix := bytes.Join(lines[:f.answer+1+count], nil)
	if e := os.WriteFile(filepath.Join(f.run, store.RunLogV2Name), prefix, 0600); e != nil {
		t.Fatal(e)
	}
	return prefix
}
func (f recoveryPrefixFixture051) reopen(t *testing.T) (AdmittedRunLogV2, error) {
	t.Helper()
	w, r, _, _, _, e := openLockedRun(f.run)
	if e != nil {
		return AdmittedRunLogV2{}, e
	}
	defer w.Close()
	return ReadReducedRunLogV2(r, f.run)
}
func (f recoveryPrefixFixture051) replaceCapture(t *testing.T, capture recoveryCommitCaptureV1) {
	t.Helper()
	ref, e := putJSON(f.reader, capture)
	if e != nil {
		t.Fatal(e)
	}
	rewriteCapturedV2Ref(t, f.run, f.captureRef, ref, false)
}

func Test051RecoveryCommitProjection(t *testing.T) {
	f := newRecoveryPrefixFixture051(t)
	for count := 0; count <= len(f.capture.PreDispatch); count++ {
		name := "accepted answer"
		if count > 0 {
			name = f.capture.PreDispatch[count-1].Kind
		}
		t.Run(name, func(t *testing.T) {
			prefix := f.cut(t, count)
			before, e := ReadReducedRunLogV2(f.reader, f.run)
			if e != nil || before.FirstUnreadable != nil {
				t.Fatal(e, before.FirstUnreadable)
			}
			managed := waveManagedSnapshot(t, f.run)
			fresh, freshErr := missingPreparedWaveEffects(f.reader, f.run, reviewCallsOperationDescription(), before.State)
			shared, sharedErr := missingPreparedWaveEffectsAtPrefix(f.reader, f.run, reviewCallsOperationDescription(), before.State, &before)
			if freshErr != nil || sharedErr != nil || !reflect.DeepEqual(fresh, shared) || !reflect.DeepEqual(managed, waveManagedSnapshot(t, f.run)) {
				t.Fatalf("scan-prefix projection differs from fresh ordered facts or has effects: fresh=%v shared=%v", freshErr, sharedErr)
			}
			restored, e := f.reopen(t)
			if e != nil || restored.FirstUnreadable != nil {
				t.Fatal("missing effects failed", e, restored.FirstUnreadable)
			}
			if len(restored.Entries) != f.answer+1+len(f.capture.PreDispatch) || len(restored.State.Attempts) != len(before.State.Attempts) {
				t.Fatal("missing effects duplicated or dispatched")
			}
			wire, e := os.ReadFile(filepath.Join(f.run, store.RunLogV2Name))
			if e != nil || !bytes.HasPrefix(wire, prefix) {
				t.Fatal("published prefix rewritten", e)
			}
			again, e := f.reopen(t)
			if e != nil || len(again.Entries) != len(restored.Entries) {
				t.Fatal("repeat changed completed prefix", e)
			}
		})
	}
	t.Run("copied capture identity is not readmitted", func(t *testing.T) {
		f.cut(t, 0)
		capture := f.capture
		capture.Schema = "recorded marker"
		capture.RunID = "copied-run"
		capture.InteractionID = "copied-interaction"
		capture.AnswerRef = store.ContentRef{}
		capture.Stage = "copied-stage"
		capture.Step = "copied-step"
		f.replaceCapture(t, capture)
		if _, e := f.reopen(t); e != nil {
			t.Fatal("copied capture identity readmitted", e)
		}
	})
	t.Run("published references win", func(t *testing.T) {
		f.cut(t, len(f.capture.PreDispatch))
		capture := f.capture
		capture.PreDispatch = append([]recoveryCommitFactV1{}, capture.PreDispatch...)
		changed := false
		for i, effect := range capture.PreDispatch {
			if effect.Kind != "step_inputs_recorded" {
				continue
			}
			var facts struct {
				Step   string        `json:"step"`
				First  int           `json:"first_index"`
				Inputs []ArtifactRef `json:"inputs"`
			}
			if e := json.Unmarshal(effect.Facts, &facts); e != nil {
				t.Fatal(e)
			}
			if len(facts.Inputs) == 0 {
				continue
			}
			facts.Inputs[0].Content = mustBlob(t, f.reader, "different copied input")
			wire, e := json.Marshal(facts)
			if e != nil {
				t.Fatal(e)
			}
			capture.PreDispatch[i].Facts = wire
			changed = true
			break
		}
		if !changed {
			t.Fatal("fixture lacks captured input effect")
		}
		before, e := ReadReducedRunLogV2(f.reader, f.run)
		if e != nil {
			t.Fatal(e)
		}
		f.replaceCapture(t, capture)
		restored, e := f.reopen(t)
		if e != nil {
			t.Fatal("published refs compared with capture", e)
		}
		if !reflect.DeepEqual(restored.State.AssignmentExecution, before.State.AssignmentExecution) || !reflect.DeepEqual(restored.State.Steps, before.State.Steps) {
			t.Fatal("published references or rows replaced")
		}
	})
	for _, kind := range []string{"revision_recorded", "assignment_recorded", "wave_recorded", "artifact_published"} {
		t.Run("published address "+kind, func(t *testing.T) {
			f.cut(t, len(f.capture.PreDispatch))
			before, e := ReadReducedRunLogV2(f.reader, f.run)
			if e != nil {
				t.Fatal(e)
			}
			capture := f.capture
			capture.PreDispatch = append([]recoveryCommitFactV1{}, capture.PreDispatch...)
			changed := false
			for i, effect := range capture.PreDispatch {
				if effect.Kind != kind {
					continue
				}
				var facts map[string]json.RawMessage
				if e = json.Unmarshal(effect.Facts, &facts); e != nil {
					t.Fatal(e)
				}
				switch kind {
				case "revision_recorded":
					facts["revision"] = json.RawMessage(`"unneeded copy"`)
				case "assignment_recorded":
					facts["assignment"] = json.RawMessage(`"unneeded copy"`)
				case "wave_recorded":
					facts["wave"] = json.RawMessage(`"unneeded copy"`)
				case "artifact_published":
					facts["artifact_type"] = json.RawMessage(`"unneeded copy"`)
				}
				wire, e := json.Marshal(facts)
				if e != nil {
					t.Fatal(e)
				}
				capture.PreDispatch[i].Facts = wire
				capture.PreDispatch[i].Refs = []store.ContentRef{}
				changed = true
				break
			}
			if !changed {
				t.Fatal("fixture lacks publication kind", kind)
			}
			f.replaceCapture(t, capture)
			after, e := f.reopen(t)
			if e != nil {
				t.Fatal("published address readmitted", e)
			}
			if len(after.Entries) != len(before.Entries) || !reflect.DeepEqual(after.State.AssignmentExecution, before.State.AssignmentExecution) || !reflect.DeepEqual(after.State.Steps, before.State.Steps) {
				t.Fatal("published address replaced")
			}
		})
	}
	t.Run("partial input batch retains slots", func(t *testing.T) {
		f.cut(t, len(f.capture.PreDispatch))
		wanted, e := ReadReducedRunLogV2(f.reader, f.run)
		if e != nil {
			t.Fatal(e)
		}
		for i, effect := range f.capture.PreDispatch {
			if effect.Kind != "step_inputs_recorded" {
				continue
			}
			var input struct {
				Step   string        `json:"step"`
				First  int           `json:"first_index"`
				Inputs []ArtifactRef `json:"inputs"`
			}
			if e = json.Unmarshal(effect.Facts, &input); e != nil {
				t.Fatal(e)
			}
			if len(input.Inputs) < 2 {
				continue
			}
			f.cut(t, i)
			w, e := store.OpenRunWriter(f.run)
			if e != nil {
				t.Fatal(e)
			}
			// This is an explicit shorter admitted batch, not an atomic writer tear.
			e = appendAdmittedRunLogV2(w, f.reader, f.run, time.Now().UTC(), effect.Kind, effect.StageRef, effect.StepRef, []store.ContentRef{input.Inputs[0].Content}, map[string]any{"step": input.Step, "first_index": input.First, "inputs": input.Inputs[:1]})
			if closeErr := w.Close(); e != nil || closeErr != nil {
				t.Fatal(e, closeErr)
			}
			input.Inputs[0].Content = mustBlob(t, f.reader, "unneeded copied first slot")
			wire, e := json.Marshal(input)
			if e != nil {
				t.Fatal(e)
			}
			capture := f.capture
			capture.PreDispatch = append([]recoveryCommitFactV1{}, capture.PreDispatch...)
			capture.PreDispatch[i].Facts = wire
			f.replaceCapture(t, capture)
			after, e := f.reopen(t)
			if e != nil {
				t.Fatal("partial batch projection failed", e)
			}
			if !reflect.DeepEqual(after.State.Steps, wanted.State.Steps) {
				t.Fatal("partial batch retained or missing slots changed")
			}
			again, e := f.reopen(t)
			if e != nil || len(again.Entries) != len(after.Entries) {
				t.Fatal("partial batch repeat changed", e)
			}
			return
		}
		t.Fatal("fixture lacks a multi-input batch")
	})
	for _, kind := range []string{"call_authorized", "attempt_started"} {
		t.Run("obsolete capture after "+kind, func(t *testing.T) {
			cut := -1
			for i, entry := range f.full.Entries {
				if i > f.answer && entry.Kind == kind {
					cut = i
					break
				}
			}
			if cut < 0 {
				t.Fatal("fixture lacks execution boundary")
			}
			f.cut(t, cut-f.answer)
			before, e := ReadReducedRunLogV2(f.reader, f.run)
			if e != nil {
				t.Fatal(e)
			}
			path, e := f.reader.BlobPath(f.captureRef)
			if e != nil {
				t.Fatal(e)
			}
			saved, e := os.ReadFile(path)
			if e != nil {
				t.Fatal(e)
			}
			if e = os.Remove(path); e != nil {
				t.Fatal(e)
			}
			defer func() {
				if e := os.WriteFile(path, saved, 0600); e != nil {
					t.Error(e)
				}
			}()
			after, e := f.reopen(t)
			if e != nil {
				t.Fatal("crossed phase reopened obsolete capture", e)
			}
			if len(after.State.Calls) != len(before.State.Calls) || len(after.State.Attempts) != len(before.State.Attempts) {
				t.Fatal("opener dispatched from obsolete capture")
			}
		})
	}
	t.Run("later execution makes obsolete capture unnecessary", func(t *testing.T) {
		if e := os.WriteFile(filepath.Join(f.run, store.RunLogV2Name), f.wire, 0600); e != nil {
			t.Fatal(e)
		}
		path, e := f.reader.BlobPath(f.captureRef)
		if e != nil {
			t.Fatal(e)
		}
		saved, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		if e = os.Remove(path); e != nil {
			t.Fatal(e)
		}
		defer func() {
			if e := os.WriteFile(path, saved, 0600); e != nil {
				t.Error(e)
			}
		}()
		restored, e := f.reopen(t)
		if e != nil {
			t.Fatal("completed execution reopened old capture", e)
		}
		if len(restored.Entries) != len(f.full.Entries) || !reflect.DeepEqual(restored.State.AssignmentExecution, f.full.State.AssignmentExecution) {
			t.Fatal("later row evolution replaced")
		}
	})
}

func Test051RecoveryCommitNeededData(t *testing.T) {
	for _, kind := range []string{"assignment_recorded", "wave_recorded", "step_inputs_recorded", "artifact_published"} {
		t.Run("missing address "+kind, func(t *testing.T) {
			f := newRecoveryPrefixFixture051(t)
			f.cut(t, 0)
			capture := f.capture
			capture.PreDispatch = append([]recoveryCommitFactV1{}, capture.PreDispatch...)
			changed := false
			for i, effect := range capture.PreDispatch {
				if effect.Kind == kind {
					capture.PreDispatch[i].Facts = json.RawMessage(`{}`)
					changed = true
					break
				}
			}
			if !changed {
				t.Fatal("fixture lacks required effect", kind)
			}
			f.replaceCapture(t, capture)
			before, e := ReadReducedRunLogV2(f.reader, f.run)
			if e != nil {
				t.Fatal(e)
			}
			f.assertProjectionFaultDifferential(t)
			if _, e = f.reopen(t); e == nil {
				t.Fatal("missing needed address accepted")
			}
			after, e := ReadReducedRunLogV2(f.reader, f.run)
			if e != nil || after.FirstUnreadable != nil || len(after.State.Calls) != len(before.State.Calls) || len(after.State.Attempts) != len(before.State.Attempts) {
				t.Fatal("address fault crossed dispatch boundary", e)
			}
		})
	}
	for _, fault := range []string{"read", "decode"} {
		t.Run(fault, func(t *testing.T) {
			f := newRecoveryPrefixFixture051(t)
			f.cut(t, 0)
			if fault == "read" {
				path, e := f.reader.BlobPath(f.captureRef)
				if e != nil {
					t.Fatal(e)
				}
				if e = os.Remove(path); e != nil {
					t.Fatal(e)
				}
			} else {
				ref := mustBlob(t, f.reader, "{")
				rewriteCapturedV2Ref(t, f.run, f.captureRef, ref, false)
			}
			before, e := os.ReadFile(filepath.Join(f.run, store.RunLogV2Name))
			if e != nil {
				t.Fatal(e)
			}
			f.assertProjectionFaultDifferential(t)
			if _, e = f.reopen(t); e == nil {
				t.Fatal("missing needed capture accepted")
			}
			after, e := os.ReadFile(filepath.Join(f.run, store.RunLogV2Name))
			if e != nil || !bytes.Equal(before, after) {
				t.Fatal("capture fault appended effects", e)
			}
		})
	}
	for _, kind := range []string{"call_authorized", "attempt_started"} {
		t.Run("capture cannot publish "+kind, func(t *testing.T) {
			f := newRecoveryPrefixFixture051(t)
			f.cut(t, 0)
			capture := f.capture
			capture.PreDispatch = append([]recoveryCommitFactV1{}, capture.PreDispatch...)
			added := false
			for _, entry := range f.full.Entries[f.answer+1+len(capture.PreDispatch):] {
				if entry.Kind != "call_authorized" && entry.Kind != "attempt_started" {
					continue
				}
				effect, e := captureRecoveryCommitFact(entry.Kind, entry.StepRef, entry.StageRef, entry.Refs, entry.Facts)
				if e != nil {
					t.Fatal(e)
				}
				capture.PreDispatch = append(capture.PreDispatch, effect)
				if entry.Kind == kind {
					added = true
					break
				}
			}
			if !added {
				t.Fatal("fixture lacks selected dispatch kind")
			}
			if _, e := publishRecoveryCommitCaptureV1(f.reader, capture); e == nil {
				t.Fatal("fresh capture accepted dispatch operation")
			}
			f.replaceCapture(t, capture)
			before, e := ReadReducedRunLogV2(f.reader, f.run)
			if e != nil {
				t.Fatal(e)
			}
			f.assertProjectionFaultDifferential(t)
			if _, e = f.reopen(t); e == nil {
				t.Fatal("recorded capture emitted dispatch operation")
			}
			after, e := ReadReducedRunLogV2(f.reader, f.run)
			if e != nil || len(after.State.Calls) != len(before.State.Calls) || len(after.State.Attempts) != len(before.State.Attempts) {
				t.Fatal("capture crossed dispatch boundary", e)
			}
		})
	}
}

func (f recoveryPrefixFixture051) assertProjectionFaultDifferential(t *testing.T) {
	t.Helper()
	beforePrefix, err := ReadReducedRunLogV2(f.reader, f.run)
	if err != nil || beforePrefix.FirstUnreadable != nil {
		t.Fatal("stable projection fault lacks an actual admitted prefix", err, beforePrefix.FirstUnreadable)
	}
	prefix, err := ReadReducedRunLogV2(f.reader, f.run)
	if err != nil || prefix.FirstUnreadable != nil {
		t.Fatal("stable projection fault prefix changed", err, prefix.FirstUnreadable)
	}
	before := waveManagedSnapshot(t, f.run)
	fresh, freshErr := missingPreparedWaveEffects(f.reader, f.run, reviewCallsOperationDescription(), prefix.State)
	shared, sharedErr := missingPreparedWaveEffectsAtPrefix(f.reader, f.run, reviewCallsOperationDescription(), prefix.State, &prefix)
	if freshErr == nil || sharedErr == nil {
		t.Fatalf("stable required-data fault was accepted: fresh=%v shared=%v", freshErr, sharedErr)
	}
	if reflect.TypeOf(freshErr) != reflect.TypeOf(sharedErr) || freshErr.Error() != sharedErr.Error() || !reflect.DeepEqual(fresh, shared) {
		t.Fatalf("stable first projection error differs: fresh=%T %v shared=%T %v", freshErr, freshErr, sharedErr, sharedErr)
	}
	if !reflect.DeepEqual(beforePrefix, prefix) || !reflect.DeepEqual(before, waveManagedSnapshot(t, f.run)) {
		t.Fatal("fault projection changed its admitted input or managed operands")
	}
	t.Logf("T015_PROJECTION_FAULT_DIFFERENTIAL exact_error_type_message_and_ordered_facts_equal=true admitted_input_and_managed_tree_unchanged=true error_type=%T error=%q", freshErr, freshErr.Error())
}
