package run

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/bundle"
	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/store"
)

func TestNativeAttemptDurableEntry057(t *testing.T) { testNativeAttemptAdmission057(t, false) }
func TestNativeScopeAdmissionOnce057(t *testing.T)  { testNativeAttemptAdmission057(t, true) }

func TestNativeCatalogEntryRetainsUnassessedScope057(t *testing.T) {
	writer, reader, runDir, start := nativeAdmissionFixture057(t)
	at := time.Unix(17, 0)
	start.catalog = true
	if got, err := emitPreparedNativeAttemptStart(writer, reader, runDir, at, start); err == nil || got != (nativeAttemptLaunchBinding{}) {
		t.Fatal("catalog entry admitted a conflicting scoped recipe assertion")
	}
	start.assessment = inference.NativeCatalogLaunchAssessment()
	crossed := start
	crossed.catalog = false
	if got, err := emitPreparedNativeAttemptStart(writer, reader, runDir, at, crossed); err == nil || got != (nativeAttemptLaunchBinding{}) {
		t.Fatal("catalog assessment acquired an older recipe binding")
	}
	entered, err := emitPreparedNativeAttemptStart(writer, reader, runDir, at, start)
	if err != nil {
		t.Fatal(err)
	}
	binding, ok := entered.ownerBinding()
	if !ok || !entered.catalog || binding.RecipeID != inference.NativeCatalogOwnerID || binding.EntrySequence != 6 || entered.assessment != start.assessment {
		t.Fatal("catalog entry did not bind its exact owner with unassessed client configuration")
	}
	adopt := func(_ string, expected inference.NativeOwnerBinding, client string) (inference.NativeOwnerReceipt, error) {
		if expected != binding || client != "fixture" {
			t.Fatal("receipt ingress lost catalog entry identity")
		}
		return inference.NativeOwnerReceipt{AttemptID: start.nonce, ClientRef: client, Binding: &expected, NonGroup: "unknown", Trigger: "selected_exit", SampleNS: 71}, nil
	}
	if scope, err := admitPreparedNativeScopeWith(writer, reader, runDir, at, start.attempt, "fixture", adopt); err != nil || !scope.matches(binding) {
		t.Fatalf("owner scope must remain independently admissible: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	log, err := ReadReducedRunLogV2(reader, runDir)
	if err != nil || log.FirstUnreadable != nil || log.State.LastSequence != 7 {
		t.Fatalf("catalog entry did not reopen: %v %v", err, log.FirstUnreadable)
	}
	a := log.State.Attempts[start.attempt]
	if a.native == nil || !a.native.catalog || a.native.assessment != inference.NativeCatalogLaunchAssessment() || a.nativeScope == nil || a.nativeScope.SupervisionJoined || nativeOrdinaryCoverage(log.State.RunID, a) {
		t.Fatal("admitted catalog scope promoted an unassessed or previously unjoined launch")
	}
}

func nativeAdmissionFixture057(t *testing.T, requestWire ...string) (*store.RunWriter, *store.Store, string, preparedNativeAttemptStart) {
	t.Helper()
	return nativeAdmissionFixtureWithDisplay057(t, false, nil, requestWire...)
}

func nativeAdmissionFixtureWithDisplay057(t *testing.T, withDisplay bool, pinned *bundle.Session, requestWire ...string) (*store.RunWriter, *store.Store, string, preparedNativeAttemptStart) {
	t.Helper()
	fixtureDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	storage, _, err := store.OpenWriter(filepath.Join(fixtureDir, "store"))
	if err != nil {
		t.Fatal(err)
	}
	writer, runDir, err := createRunFixture(storage, "77777777-7777-4777-8777-777777777777")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = writer.Close() })
	reader, err := storage.BoundRun(runDir)
	if err != nil {
		t.Fatal(err)
	}
	put := func(s string) store.ContentRef {
		t.Helper()
		r, e := reader.PutBlob([]byte(s))
		if e != nil {
			t.Fatal(e)
		}
		return r
	}
	rootWire := `{"configuration_resolution_schema":"chorus-review.configuration-resolution.v8"}`
	if withDisplay {
		display := put("Controlled onward disclosure display")
		rootWire = fmt.Sprintf(`{"configuration_resolution_schema":"chorus-review.configuration-resolution.v8","prompt_bindings":[{"prompt_kind":"review_control_display","content":{"blob_ref":%q,"byte_length":%d}}]}`, display.BlobRef, display.ByteLength)
	}
	root := put(rootWire)
	canonical := "request"
	if len(requestWire) == 1 {
		canonical = requestWire[0]
	}
	request, assignment, wave := put(canonical), put("assignment"), put("wave")
	rootRefs := []store.ContentRef{root}
	if pinned != nil {
		binding := BundleBindingV1{BindingSchema: BundleBindingArtifactV1, PhysicalRoot: pinned.PhysicalRoot, RootIdentity: pinned.RootIdentity, ManifestRef: put(string(pinned.ManifestBytes)), ManifestSHA256: pinned.ManifestSHA256, SourceLayoutSHA256: pinned.SourceLayoutSHA256, Release: pinned.Manifest.Release, SelectedMembers: pinned.Manifest.Members}
		wire, err := json.Marshal(binding)
		if err != nil {
			t.Fatal(err)
		}
		rootRefs = []store.ContentRef{root, root, root, root, root, root, put(string(wire)), root, root}
	}
	entries := []store.RunLogEntryV2{
		reducedTestEntry(t, 1, "run_created", `{"run_id":"controlled-run","layout_generation":"chorus-review.layout.run-local.v3"}`, rootRefs...),
		reducedTestEntry(t, 2, "stage_started", `{"stage":"review","step":"review"}`),
	}
	rows := bornCallRows(t, assignment, wave)
	if withDisplay {
		decision := put("older recorded decision")
		row := AssignmentState{AssignmentRef: "assignment-000001", AssignmentArtifactRef: assignment, Status: "authorized", DecisionRef: &decision, AttemptRefs: []store.ContentRef{}}
		facts, err := json.Marshal(map[string]any{"assignment_index": 0, "assignment": row})
		if err != nil {
			t.Fatal(err)
		}
		rows[0] = reducedTestEntry(t, 3, "assignment_recorded", string(facts), assignmentRowRefs(row)...)
	}
	entries = append(entries, rows...)
	entries = append(entries, reducedTestEntry(t, 5, "call_authorized", `{"step":"review","role":"critic","target":"target","compatible_targets":["target"]}`, request, assignment, wave))
	state := newReducedRunLog()
	for i, e := range entries {
		e.Sequence = i + 1
		if _, err = writer.AppendRunLogV2(e, nil, state.applyEntry); err != nil {
			t.Fatal(err)
		}
	}
	start := preparedNativeAttemptStart{
		stage: "review", step: "review", attempt: "attempt-exact", target: "target", nonce: "00112233445566778899aabbccddeeff",
		request: request, assignment: assignment, wave: wave, assessment: inference.LaunchAssessment{RecipeID: "fixture-recipe", Support: inference.LaunchSupportScoped},
	}
	return writer, reader, runDir, start
}

func testNativeAttemptAdmission057(t *testing.T, withScope bool) {
	t.Helper()
	writer, reader, runDir, start := nativeAdmissionFixture057(t)
	at := time.Unix(17, 0)
	bad := start
	var err error
	bad.assignment, err = reader.PutBlob([]byte("foreign-assignment"))
	if err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(runDir, store.RunLogV2Name)
	before, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := emitPreparedNativeAttemptStart(writer, reader, runDir, at, bad); err == nil || got != (nativeAttemptLaunchBinding{}) {
		t.Fatalf("wrong assignment yielded admission: %+v %v", got, err)
	}
	if after, err := os.ReadFile(logPath); err != nil || string(before) != string(after) {
		t.Fatalf("refused exact entry changed the log: %v", err)
	}
	binding, err := emitPreparedNativeAttemptStart(writer, reader, runDir, at, start)
	if err != nil || binding.runID != "controlled-run" || binding.nonce != start.nonce || binding.assessment != start.assessment || binding.dispatch.Attempt != start.attempt || binding.dispatch.Assignment != start.assignment || binding.dispatch.Sequence != 6 || binding.dispatch.StartSHA256 == "" {
		t.Fatalf("native entry did not return the synchronized exact binding: %+v %v", binding, err)
	}
	if got, err := emitPreparedNativeAttemptStart(writer, reader, runDir, at, start); err == nil || got != (nativeAttemptLaunchBinding{}) {
		t.Fatalf("already entered attempt yielded new binding: %+v %v", got, err)
	}
	var scope nativeScopedObservation
	last := 6
	if withScope {
		owner, ok := binding.ownerBinding()
		if !ok {
			t.Fatalf("scoped entry did not derive owner binding: %+v", binding)
		}
		before, err = os.ReadFile(logPath)
		if err != nil {
			t.Fatal(err)
		}
		calls := 0
		adopt := func(path string, expected inference.NativeOwnerBinding, client string) (inference.NativeOwnerReceipt, error) {
			calls++
			if path != filepath.Join(reader.AttemptRoot(), "attempt-"+start.nonce, "evidence") || expected != owner || client != "fixture" {
				t.Fatalf("wrong first-admission coordinates: %s %+v %s", path, expected, client)
			}
			if calls == 1 {
				expected.EntrySequence++
			}
			return inference.NativeOwnerReceipt{AttemptID: start.nonce, ClientRef: client, Binding: &expected, NonGroup: "unknown", Trigger: "selected_exit", SampleNS: 71}, nil
		}
		if v, err := admitPreparedNativeScopeWith(writer, reader, runDir, at, start.attempt, "fixture", adopt); err == nil || v != (nativeScopedObservation{}) {
			t.Fatalf("crossed scope admitted: %+v %v", v, err)
		}
		if after, err := os.ReadFile(logPath); err != nil || string(before) != string(after) {
			t.Fatalf("scope refusal mutated log: %v", err)
		}
		scope, err = admitPreparedNativeScopeWith(writer, reader, runDir, at, start.attempt, "fixture", adopt)
		if err != nil || !scope.matches(owner) || calls != 2 {
			t.Fatalf("scope admission failed: %+v %v calls=%d", scope, err, calls)
		}
		if again, err := admitPreparedNativeScopeWith(writer, reader, runDir, at, start.attempt, "fixture", nil); err != nil || again != scope {
			t.Fatalf("repeated admission requires raw handoff: %+v %v", again, err)
		}
		if err := appendAdmittedRunLogV2(writer, reader, runDir, at, "attempt_scope_observed", &start.stage, &start.step, []store.ContentRef{}, map[string]any{"attempt_id": start.attempt, "scope": scope}); err == nil {
			t.Fatal("duplicate durable scope fact admitted")
		}
		last++
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	prefix, err := ReadReducedRunLogV2(reader, runDir)
	if err != nil || prefix.FirstUnreadable != nil {
		t.Fatalf("admitted exact entry did not reopen: %v %v", err, prefix.FirstUnreadable)
	}
	restored := prefix.State.Attempts[start.attempt]
	if restored.native == nil || restored.start == nil || restored.native.assessment != binding.assessment || *restored.start != binding.dispatch || prefix.State.LastSequence != last {
		t.Fatalf("readback changed or appended the admitted facts: %+v", restored)
	}
	if withScope && (restored.nativeScope == nil || *restored.nativeScope != scope) {
		t.Fatalf("reducer required a raw receipt after admission: %+v", restored)
	}
}

func TestNativeOrdinaryCoverage057(t *testing.T) {
	for _, cut := range []string{"receipt-only", "result-only", "unjoined", "joined"} {
		t.Run(cut, func(t *testing.T) {
			writer, reader, runDir, start := nativeAdmissionFixture057(t)
			at := time.Unix(21, 0)
			launch, err := emitPreparedNativeAttemptStart(writer, reader, runDir, at, start)
			if err != nil {
				t.Fatal(err)
			}
			owner, ok := launch.ownerBinding()
			if !ok {
				t.Fatal("missing bound start")
			}
			if cut != "result-only" {
				adopt := func(_ string, b inference.NativeOwnerBinding, client string) (inference.NativeOwnerReceipt, error) {
					return inference.NativeOwnerReceipt{AttemptID: b.AttemptNonce, Binding: &b, ClientRef: client, Trigger: "selected_exit", NonGroup: "unknown", SampleNS: 100}, nil
				}
				live := &nativeDispatchPreparation{binding: owner, supervisionJoined: cut != "unjoined"}
				if _, err := admitNativeScopeWith(writer, reader, runDir, at, start.attempt, "fixture", live, adopt); err != nil {
					t.Fatal(err)
				}
			}
			if cut != "receipt-only" {
				put := func(s string) store.ContentRef {
					t.Helper()
					ref, e := reader.PutBlob([]byte(s))
					if e != nil {
						t.Fatal(e)
					}
					return ref
				}
				response, parent, process := put("accepted"), put("parent"), put("process")
				if err := appendAdmittedRunLogV2(writer, reader, runDir, at, "attempt_finished", &start.stage, &start.step, []store.ContentRef{response}, map[string]string{"attempt_id": start.attempt, "step": start.step, "outcome": "accepted", "diagnostic": "", "artifact_capture": "required"}); err != nil {
					t.Fatal(err)
				}
				if err := appendAdmittedRunLogV2(writer, reader, runDir, at, "attempt_artifacts_recorded", &start.stage, &start.step, []store.ContentRef{parent, process}, map[string]any{"attempt_id": start.attempt, "step": start.step, "assignment_index": 0, "artifacts": []ArtifactRef{{ReviewAttemptArtifactV3, parent}, {InferenceProcessArtifactV2, process}}}); err != nil {
					t.Fatal(err)
				}
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			prefix, err := ReadReducedRunLogV2(reader, runDir)
			if err != nil || prefix.FirstUnreadable != nil {
				t.Fatalf("typed reopen refused: %v %v", err, prefix.FirstUnreadable)
			}
			attempt := prefix.State.Attempts[start.attempt]
			if (attempt.Outcome == "accepted") != (cut != "receipt-only") || (attempt.nativeScope != nil) != (cut != "result-only") {
				t.Fatalf("independent facts changed: %+v", attempt)
			}
			reopened := &runLogProducer{state: prefix.State, restoredCleanup: restoredCleanupAtAdmission(prefix.Entries), restoredPhysicalCoverage: map[int]bool{owner.EntrySequence: true}}
			if ready := reopened.restoredCleanupError(reader) == nil; ready != (cut == "joined") {
				t.Fatalf("wrong ordinary restored outcome: ready=%t for %s", ready, cut)
			}
		})
	}
}

func TestReduceNativeAttemptEntry057(t *testing.T) {
	ref := func(c string) store.ContentRef {
		return store.ContentRef{BlobRef: "sha256:" + strings.Repeat(c, 64), ByteLength: 1}
	}
	authorized := ReducedLogCall{Step: "review", Target: "target", Request: ref("a"), Assignment: ref("b"), Wave: ref("c")}
	legacy := map[string]any{"step": "review", "target": "target", "attempt_id": "attempt-1"}
	const nonce = "00112233445566778899aabbccddeeff"
	native := maps.Clone(legacy)
	for k, v := range map[string]string{"native_entry": nativeDarwinAttemptEntry, "native_nonce": nonce, "native_recipe": "controlled-recipe", "native_support": string(inference.LaunchSupportScoped), "native_facet": ""} {
		native[k] = v
	}
	state := func() ReducedRunLog { s := newReducedRunLog(); s.Calls = []ReducedLogCall{authorized}; return s }
	entry := func(facts map[string]any) store.RunLogEntryV2 {
		return store.RunLogEntryV2{
			Sequence: 12, Kind: "attempt_started", Refs: []store.ContentRef{authorized.Request, authorized.Assignment, authorized.Wave}, Facts: facts,
		}
	}
	for _, tc := range []struct {
		name    string
		facts   map[string]any
		mutate  func(map[string]any)
		support inference.LaunchSupport
		refuses bool
	}{
		{"legacy", legacy, nil, "", false},
		{"scoped", native, nil, inference.LaunchSupportScoped, false},
		{"changed", native, func(m map[string]any) {
			m["native_recipe"] = ""
			m["native_support"] = string(inference.LaunchSupportUnassessed)
			m["native_facet"] = "environment"
		}, inference.LaunchSupportUnassessed, false},
		{"missing discriminant", native, func(m map[string]any) { delete(m, "native_entry") }, "", true},
		{"missing exact nonce", native, func(m map[string]any) { delete(m, "native_nonce") }, "", true},
		{"invalid exact nonce", native, func(m map[string]any) { m["native_nonce"] = "xyz" }, "", true},
		{"unknown native shape", native, func(m map[string]any) { m["native_other"] = true }, "", true},
		{"unassessed cannot claim recipe", native, func(m map[string]any) {
			m["native_support"] = string(inference.LaunchSupportUnassessed)
			m["native_facet"] = "runtime"
		}, "", true},
		{"scoped requires observed ID", native, func(m map[string]any) { m["native_recipe"] = "" }, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			facts := maps.Clone(tc.facts)
			if tc.mutate != nil {
				tc.mutate(facts)
			}
			s := state()
			err := reduceAttemptStarted(&s, entry(facts))
			if tc.refuses {
				if err == nil || len(s.Attempts) != 0 {
					t.Fatalf("ambiguous entry admitted: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			attempt := s.Attempts["attempt-1"]
			if attempt.Status != "running" || attempt.Assignment != authorized.Assignment {
				t.Fatalf("missing exact attempt binding: %+v", attempt)
			}
			if tc.support == "" {
				if attempt.native != nil {
					t.Fatal("legacy entry reinterpreted as native")
				}
				return
			}
			if attempt.native == nil || attempt.native.nonce != nonce || attempt.native.sequence != 12 || attempt.native.assessment.Support != tc.support {
				t.Fatalf("native binding missing: %+v", attempt.native)
			}
			facts["native_support"] = "corrupt mutable source"
			if attempt.native.assessment.Support != tc.support {
				t.Fatal("admitted typed value changed with source")
			}
		})
	}
	s := state()
	if err := reduceAttemptStarted(&s, entry(native)); err != nil {
		t.Fatal(err)
	}
	cross := maps.Clone(native)
	cross["attempt_id"] = "attempt-2"
	crossed := entry(cross)
	crossed.Sequence++
	if err := reduceAttemptStarted(&s, crossed); err == nil || len(s.Attempts) != 1 {
		t.Fatalf("same native nonce crossed execution entries: %v", err)
	}
}
