package run

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/store"
)

func reducedTestEntry(t *testing.T, sequence int, kind, facts string, refs ...store.ContentRef) store.RunLogEntryV2 {
	t.Helper()
	if refs == nil {
		refs = []store.ContentRef{}
	}
	// Old reducer unit cases use one dummy identity for all root slots. These
	// cases test effects rather than root configuration; slot-specific
	// tests use distinct refs. The final ref is the durable root input anchor.
	if kind == "run_created" && len(refs) == 1 {
		refs = []store.ContentRef{refs[0], refs[0], refs[0], refs[0], refs[0], refs[0], refs[0], refs[0], refs[0]}
	}
	if kind == "run_configured" && len(refs) == 1 {
		refs = []store.ContentRef{refs[0], refs[0], refs[0]}
	}
	layout := ""
	if sequence == 1 {
		layout = "chorus-review.layout.shared-state.v1"
		var rootFacts map[string]any
		if json.Unmarshal([]byte(facts), &rootFacts) == nil {
			if named, ok := rootFacts["layout_generation"].(string); ok {
				layout = named
			}
		}
	}
	if kind == "run_terminal" {
		var terminalFacts map[string]any
		if err := json.Unmarshal([]byte(facts), &terminalFacts); err == nil {
			if _, exists := terminalFacts["run_status"]; !exists {
				if terminalFacts["disposition"] == "failed" {
					terminalFacts["run_status"] = "failed"
				} else {
					terminalFacts["run_status"] = "terminal"
				}
			}
			if encoded, err := json.Marshal(terminalFacts); err == nil {
				facts = string(encoded)
			}
		}
	}
	if kind == "stage_started" {
		var stageFacts map[string]any
		if err := json.Unmarshal([]byte(facts), &stageFacts); err == nil {
			if _, exists := stageFacts["initial_input_count"]; !exists {
				stageFacts["initial_input_count"] = 0
			}
			if encoded, err := json.Marshal(stageFacts); err == nil {
				facts = string(encoded)
			}
		}
	}
	if kind == "run_created" {
		// Legacy unit scenarios without sources get the new root-capture
		// envelope; tests supplying explicit source facts retain their values.
		var envelope map[string]any
		if err := json.Unmarshal([]byte(facts), &envelope); err == nil {
			if _, exists := envelope["revision"]; !exists {
				envelope["revision"] = 1
			}
			if _, exists := envelope["pre_dispatch_blocked"]; !exists {
				envelope["pre_dispatch_blocked"] = false
			}
			if _, exists := envelope["source_count"]; !exists {
				envelope["source_count"] = 0
			}
			if _, exists := envelope["source_base_dir"]; !exists {
				envelope["source_base_dir"] = "/fixture"
			}
			// Ordinary effect fixtures construct valid synthetic current facts,
			// not executable configuration. Presence negatives use the raw
			// envelope; explicit invalid values remain untouched here.
			if _, exists := envelope["configuration_artifact_type"]; !exists {
				envelope["configuration_artifact_type"] = ConfigurationResolutionArtifactV8
			}
			if encoded, err := json.Marshal(envelope); err == nil {
				facts = string(encoded)
			}
		}
	}
	entry, err := store.NewRunLogEntryV2(sequence, time.Unix(int64(sequence), 0), kind, nil, nil, refs, json.RawMessage(facts), layout)
	if err != nil {
		t.Fatal(err)
	}
	return entry
}

func TestSyntheticRootConfigurationFacts(t *testing.T) {
	ref := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("a", 64), ByteLength: 1}
	first := reducedTestEntry(t, 1, "run_created", `{"run_id":"synthetic","layout_generation":"chorus-review.layout.run-local.v3"}`, ref)
	state, err := ReduceRunLog([]store.RunLogEntryV2{first})
	if err != nil || state.Configuration.Resolution.ArtifactType != ConfigurationResolutionArtifactV8 {
		t.Fatalf("valid synthetic root lost current configuration fact: %v %#v", err, state.Configuration)
	}
	for _, raw := range []string{"", "null", `""`, "8", "{}", `"chorus-review.configuration-resolution.v6"`} {
		t.Run("raw-"+raw, func(t *testing.T) {
			facts := map[string]any{}
			for key, value := range first.Facts {
				facts[key] = value
			}
			if raw == "" {
				delete(facts, "configuration_artifact_type")
			} else {
				var value any
				if err := json.Unmarshal([]byte(raw), &value); err != nil {
					t.Fatal(err)
				}
				facts["configuration_artifact_type"] = value
			}
			body, err := json.Marshal(facts)
			if err != nil {
				t.Fatal(err)
			}
			entry := first
			if raw == "" {
				entry.Facts = facts // Raw absence must bypass convenience defaults.
			} else {
				entry = reducedTestEntry(t, 1, "run_created", string(body), ref)
			}
			if _, err := ReduceRunLog([]store.RunLogEntryV2{entry}); err == nil || !strings.Contains(err.Error(), "configuration_artifact_type") {
				t.Fatalf("synthetic fixture hid invalid identity %q: %v", raw, err)
			}
		})
	}
}

func TestReduceRunLogFifteenEffectsUseAdmittedFactsOnly(t *testing.T) {
	ref := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("a", 64), ByteLength: 1}
	entries := []store.RunLogEntryV2{
		reducedTestEntry(t, 1, "run_created", `{"run_id":"r-1","layout_generation":"chorus-review.layout.shared-state.v1"}`, ref),
		reducedTestEntry(t, 2, "run_configured", `{"configuration_identity":"config-1"}`, ref),
		reducedTestEntry(t, 3, "stage_started", `{"stage":"review","step":"review-1"}`),
		reducedTestEntry(t, 4, "call_authorized", `{"step":"review-1","role":"critic","target":"t1","compatible_targets":["t1","t2"]}`, ref, ref, ref),
		reducedTestEntry(t, 5, "attempt_started", `{"step":"review-1","attempt_id":"a-1","target":"t1"}`, ref, ref, ref),
		reducedTestEntry(t, 6, "attempt_finished", `{"step":"review-1","attempt_id":"a-1","outcome":"accepted","diagnostic":"","artifact_capture":"required"}`, ref),
		reducedTestEntry(t, 7, "attempt_artifacts_recorded", `{"step":"review-1","attempt_id":"a-1","assignment_index":0,"artifacts":[{"artifact_type":"chorus-review.review-attempt.v3","content":{"blob_ref":"`+ref.BlobRef+`","byte_length":1}}]}`, ref),
		reducedTestEntry(t, 8, "attempt_started", `{"step":"review-1","attempt_id":"a-2","target":"t1"}`, ref, ref, ref),
		reducedTestEntry(t, 9, "process_interrupted", `{"step":"review-1","attempt_id":"a-2","artifact_capture":"none"}`),
		reducedTestEntry(t, 10, "wave_settled", `{"step":"review-1","wave_ref":"wave-1"}`),
		reducedTestEntry(t, 11, "interaction_requested", `{"interaction_id":"interaction-000001","revision":2,"presentation":"failure"}`, ref),
		reducedTestEntry(t, 12, "interaction_rejected", `{"interaction_id":"interaction-000001","revision":2,"reason":"bad answer"}`),
		reducedTestEntry(t, 13, "interaction_answered", `{"interaction_id":"interaction-000001","revision":2,"actions":["stop"]}`, ref),
		reducedTestEntry(t, 14, "artifact_published", `{"step":"review-1","output_index":0,"artifact_type":"review.result"}`, ref),
		reducedTestEntry(t, 15, "stage_finished", `{"stage":"review","step":"review-1","outcome":"complete"}`, ref),
		reducedTestEntry(t, 16, "run_terminal", `{"disposition":"complete","terminal":{"artifact_type":"chorus-review.terminal-response.v1","content":{"blob_ref":"`+ref.BlobRef+`","byte_length":1}}}`, ref),
	}
	step, stage := "review-1", "review"
	for _, index := range []int{6, 10, 11, 12, 13} {
		entries[index].StepRef, entries[index].StageRef = &step, &stage
	}
	entries = append(entries[:3], append(bornCallRows(t, ref, ref), entries[3:]...)...)
	for i := range entries {
		entries[i].Sequence = i + 1
	}
	first, err := ReduceRunLog(entries)
	if err != nil {
		t.Fatal(err)
	}
	second, err := ReduceRunLog(entries)
	if err != nil || !reflect.DeepEqual(first, second) {
		t.Fatalf("not deterministic: first=%+v second=%+v err=%v", first, second, err)
	}
	if first.RunID != "r-1" || first.LayoutGeneration != "chorus-review.layout.shared-state.v1" || first.ConfigurationIdentity != "config-1" || first.Status != "terminal" || first.NextStepRef != nil || first.LastSequence != 18 {
		t.Fatalf("run projection=%+v", first)
	}
	if got := first.Steps["review-1"]; got.Status != "closed" || got.Outcome != "complete" || got.Result == nil || *got.Result != ref {
		t.Fatalf("step=%+v", got)
	}
	if len(first.Calls) != 1 || first.Calls[0].Role != "critic" || len(first.Calls[0].CompatibleTargets) != 2 || first.Attempts["a-1"].Outcome != "accepted" || first.Attempts["a-2"].Outcome != "interrupted" {
		t.Fatalf("call/attempt projection=%+v %+v", first.Calls, first.Attempts)
	}
	if got := first.Waves["wave-1"]; got.Step != "review-1" || got.Status != "complete" {
		t.Fatalf("wave=%+v", got)
	}
	if got := first.Interactions["interaction-000001"]; got.Open || got.Revision != 2 || got.RejectionReason != "bad answer" || len(got.Actions) != 1 {
		t.Fatalf("interaction=%+v", got)
	}
	if got := first.Artifacts["review-1"]; len(got) != 1 || got[0].ArtifactType != "review.result" || got[0].Content != ref {
		t.Fatalf("artifacts=%+v", got)
	}
}

func TestReduceRunLogOmittedStageWithoutCallOrResult(t *testing.T) {
	ref := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("a", 64), ByteLength: 1}
	created := reducedTestEntry(t, 1, "run_created", `{"run_id":"r-1","layout_generation":"chorus-review.layout.shared-state.v1"}`, ref)
	omitted := reducedTestEntry(t, 2, "stage_finished", `{"stage":"framing","step":"framing","outcome":"omitted"}`)
	state, err := ReduceRunLog([]store.RunLogEntryV2{created, omitted})
	if err != nil {
		t.Fatalf("omitted step with no start or result: %v", err)
	}
	if step := state.Steps["framing"]; step.Stage != "framing" || step.Status != "omitted" || step.Outcome != "omitted" || step.Result != nil || state.NextStepRef != nil {
		t.Fatalf("omitted step projection: %+v, next=%v", step, state.NextStepRef)
	}
	for _, tc := range []struct {
		name    string
		entries []store.RunLogEntryV2
	}{
		{"duplicate omission", []store.RunLogEntryV2{created, omitted, reducedTestEntry(t, 3, "stage_finished", `{"stage":"framing","step":"framing","outcome":"omitted"}`)}},
		{"omission with a result", []store.RunLogEntryV2{created, reducedTestEntry(t, 2, "stage_finished", `{"stage":"framing","step":"framing","outcome":"omitted"}`, ref)}},
		{"completion without a result", []store.RunLogEntryV2{created, reducedTestEntry(t, 2, "stage_started", `{"stage":"framing","step":"framing"}`), reducedTestEntry(t, 3, "stage_finished", `{"stage":"framing","step":"framing","outcome":"completed"}`)}},
		{"omission over an open step", []store.RunLogEntryV2{created, reducedTestEntry(t, 2, "stage_started", `{"stage":"framing","step":"framing"}`), reducedTestEntry(t, 3, "stage_finished", `{"stage":"framing","step":"framing","outcome":"omitted"}`)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if projected, err := ReduceRunLog(tc.entries); err == nil {
				t.Fatalf("invalid stage finish admitted: %+v", projected)
			}
		})
	}
}

func TestReduceWaveSettlementSeparatesQuiescenceFromAttemptAndKeepsStageOpen(t *testing.T) {
	ref := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("a", 64), ByteLength: 1}
	created := reducedTestEntry(t, 1, "run_created", `{"run_id":"r-1","layout_generation":"chorus-review.layout.shared-state.v1"}`, ref)
	started := reducedTestEntry(t, 2, "stage_started", `{"stage":"options","step":"options"}`)
	settled := reducedTestEntry(t, 3, "wave_settled", `{"step":"options","wave_ref":"options-wave-000001"}`)
	before, err := ReduceRunLog([]store.RunLogEntryV2{created, started})
	if err != nil || len(before.Waves) != 0 {
		t.Fatalf("wave settled before its own entry: %+v err=%v", before.Waves, err)
	}
	after, err := ReduceRunLog([]store.RunLogEntryV2{created, started, settled})
	if err != nil || after.LastSequence != before.LastSequence+1 || after.Steps["options"].Status != "open" || after.Waves["options-wave-000001"] != (ReducedLogWave{Step: "options", Status: "complete"}) {
		t.Fatalf("quiescence must have a distinct prefix and keep stage open: %+v err=%v", after, err)
	}
	for _, tc := range []struct {
		name    string
		entries []store.RunLogEntryV2
	}{
		{"duplicate", []store.RunLogEntryV2{created, started, settled, reducedTestEntry(t, 4, "wave_settled", `{"step":"options","wave_ref":"options-wave-000001"}`)}},
		{"artifact ref", []store.RunLogEntryV2{created, started, reducedTestEntry(t, 3, "wave_settled", `{"step":"options","wave_ref":"options-wave-000001"}`, ref)}},
		{"missing wave", []store.RunLogEntryV2{created, started, reducedTestEntry(t, 3, "wave_settled", `{"step":"options"}`)}},
		{"wrong stage envelope", []store.RunLogEntryV2{created, started, func() store.RunLogEntryV2 {
			entry := reducedTestEntry(t, 3, "wave_settled", `{"step":"options","wave_ref":"options-wave-000001"}`)
			entry.StageRef = stringPtr("review")
			return entry
		}()}},
		{"no open step", []store.RunLogEntryV2{created, reducedTestEntry(t, 2, "wave_settled", `{"step":"options","wave_ref":"options-wave-000001"}`)}},
		{"closed step", []store.RunLogEntryV2{created, started, reducedTestEntry(t, 3, "stage_finished", `{"stage":"options","step":"options","outcome":"complete"}`, ref), reducedTestEntry(t, 4, "wave_settled", `{"step":"options","wave_ref":"options-wave-000001"}`)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if projected, err := ReduceRunLog(tc.entries); err == nil {
				t.Fatalf("invalid wave settlement admitted: %+v", projected)
			}
		})
	}
}

func TestReviewAttemptLogOutcomeRetainsOriginalDiagnostic(t *testing.T) {
	for _, tc := range []struct{ admission, process, want, diagnostic string }{
		{"accepted", inference.OutcomeAccepted, "accepted", ""},
		{"projection_invalid", inference.OutcomeAccepted, "schema_invalid", "projection_invalid"},
		{"canonical_invalid", inference.OutcomeAccepted, "schema_invalid", "canonical_invalid"},
		{"semantic_invalid", inference.OutcomeAccepted, "schema_invalid", "semantic_invalid"},
		{"absent", inference.OutcomeLaunchRefused, "refused", inference.OutcomeLaunchRefused},
		{"absent", inference.OutcomeTimeLimitExceeded, "timeout", inference.OutcomeTimeLimitExceeded},
		{"absent", inference.OutcomeWiringFailure, "transport_failed", inference.OutcomeWiringFailure},
		{"absent", inference.OutcomeSchemaInvalid, "schema_invalid", inference.OutcomeSchemaInvalid},
		{"absent", inference.OutcomeNoSubmission, "process_failed", inference.OutcomeNoSubmission},
		{"absent", inference.OutcomeDuplicate, "process_failed", inference.OutcomeDuplicate},
		{"absent", inference.OutcomeIncompleteRecord, "process_failed", inference.OutcomeIncompleteRecord},
		{"absent", inference.OutcomeProcessFailure, "process_failed", inference.OutcomeProcessFailure},
	} {
		t.Run(tc.admission+"/"+tc.process, func(t *testing.T) {
			result, diagnostic, err := attemptOutcomeV2(attemptResult{AdmissionOutcome: tc.admission, RunOutcome: tc.process})
			if err != nil || result != tc.want || diagnostic != tc.diagnostic {
				t.Fatalf("outcome=%q diagnostic=%q err=%v; want %q %q", result, diagnostic, err, tc.want, tc.diagnostic)
			}
		})
	}
	for _, result := range []attemptResult{{AdmissionOutcome: "unknown"}, {AdmissionOutcome: "absent", RunOutcome: "unknown"}} {
		if outcome, _, err := attemptOutcomeV2(result); err == nil {
			t.Fatalf("unrecognized attempt outcome %q admitted as %q", result.AdmissionOutcome, outcome)
		}
	}
}

func TestReduceRunLogEffectsMatchClosedKindTable(t *testing.T) {
	kinds := store.RunLogKindsV2()
	if len(kinds) != len(runLogEffects) {
		t.Fatalf("kind/effect count mismatch: %d vs %d", len(kinds), len(runLogEffects))
	}
	for i, effect := range runLogEffects {
		if effect.kind != kinds[i] || effect.apply == nil {
			t.Fatalf("kind %d %s has missing or mismatched effect: %+v", i, kinds[i], effect)
		}
	}
}

func TestReduceRunLogRefusesUnplannedDispatch(t *testing.T) {
	ref := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("a", 64), ByteLength: 1}
	first := reducedTestEntry(t, 1, "run_created", `{"run_id":"r-1","layout_generation":"chorus-review.layout.shared-state.v1"}`, ref)
	attempt := reducedTestEntry(t, 2, "attempt_started", `{"step":"review-1","attempt_id":"a-1","target":"t1"}`, ref, ref, ref)
	if _, err := ReduceRunLog([]store.RunLogEntryV2{first, attempt}); err == nil || !strings.Contains(err.Error(), "authorized call") {
		t.Fatalf("unplanned attempt accepted or misclassified: %v", err)
	}
}

func TestReduceRunLogRefusesIncompleteFactsBeforeProjection(t *testing.T) {
	ref := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("a", 64), ByteLength: 1}
	first := reducedTestEntry(t, 1, "run_created", `{"run_id":"r-1","layout_generation":"chorus-review.layout.shared-state.v1"}`, ref)
	for _, tc := range []struct {
		kind, facts string
		refs        []store.ContentRef
	}{
		{"run_created", `{"layout_generation":"shared"}`, []store.ContentRef{ref}},
		{"run_configured", `{}`, []store.ContentRef{ref}},
		{"stage_started", `{"step":"one"}`, nil},
		{"stage_finished", `{"stage":"review","step":"one"}`, []store.ContentRef{ref}},
		{"call_authorized", `{"step":"one","target":"t1","compatible_targets":["t1"]}`, []store.ContentRef{ref}},
		{"attempt_started", `{"step":"one","target":"t1"}`, []store.ContentRef{ref}},
		{"attempt_finished", `{"step":"one","attempt_id":"a","diagnostic":""}`, nil},
		{"process_interrupted", `{"step":"one"}`, nil},
		{"wave_settled", `{"step":"one"}`, nil},
		{"interaction_requested", `{"interaction_id":"i","revision":2}`, []store.ContentRef{ref}},
		{"interaction_answered", `{"interaction_id":"i","revision":2}`, []store.ContentRef{ref}},
		{"interaction_rejected", `{"interaction_id":"i","revision":2}`, nil},
		{"artifact_published", `{"step":"one"}`, []store.ContentRef{ref}},
		{"run_terminal", `{}`, nil},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			sequence := 2
			prefix := []store.RunLogEntryV2{first}
			if tc.kind == "run_created" {
				sequence = 1
				prefix = nil
			}
			entry := reducedTestEntry(t, sequence, tc.kind, tc.facts, tc.refs...)
			if projected, err := ReduceRunLog(append(prefix, entry)); err == nil {
				t.Fatalf("missing fact accepted: %+v", projected)
			}
		})
	}
}
