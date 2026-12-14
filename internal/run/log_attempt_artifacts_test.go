package run

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

func TestReduceAttemptArtifactsOnlyReordersParentSlotsAndRefusesIncompleteCapture(t *testing.T) {
	ref := func(letter string, n int64) store.ContentRef {
		return store.ContentRef{BlobRef: "sha256:" + strings.Repeat(letter, 64), ByteLength: n}
	}
	root, req, parentA, auxA, parentB, auxB := ref("a", 1), ref("b", 2), ref("c", 3), ref("d", 4), ref("e", 5), ref("f", 6)
	stage, step := "review", "review"
	makeArtifacts := func(seq int, id string, rank int, parent, aux store.ContentRef) store.RunLogEntryV2 {
		e := reducedTestEntry(t, seq, "attempt_artifacts_recorded", `{"step":"review","attempt_id":"`+id+`","assignment_index":`+strconv.Itoa(rank)+`,"artifacts":[{"artifact_type":"chorus-review.review-attempt.v3","content":{"blob_ref":"`+parent.BlobRef+`","byte_length":`+strconv.FormatInt(parent.ByteLength, 10)+`}},{"artifact_type":"chorus-review.inference-observation.v2","content":{"blob_ref":"`+aux.BlobRef+`","byte_length":`+strconv.FormatInt(aux.ByteLength, 10)+`}}]}`, parent, aux)
		e.StepRef, e.StageRef = &step, &stage
		return e
	}
	entries := []store.RunLogEntryV2{
		reducedTestEntry(t, 1, "run_created", `{"run_id":"r","layout_generation":"chorus-review.layout.shared-state.v1"}`, root),
		reducedTestEntry(t, 2, "run_configured", `{"configuration_identity":"config"}`, root),
		reducedTestEntry(t, 3, "stage_started", `{"stage":"review","step":"review","initial_input_count":0}`),
		reducedTestEntry(t, 4, "call_authorized", `{"step":"review","role":"b","target":"t","compatible_targets":["t"]}`, req, root, root),
		reducedTestEntry(t, 5, "attempt_started", `{"step":"review","attempt_id":"attempt-b","target":"t"}`, req, root, root),
		reducedTestEntry(t, 6, "attempt_finished", `{"step":"review","attempt_id":"attempt-b","outcome":"accepted","diagnostic":"","artifact_capture":"required"}`),
		makeArtifacts(7, "attempt-b", 1, parentB, auxB),
		reducedTestEntry(t, 8, "attempt_started", `{"step":"review","attempt_id":"attempt-a","target":"t"}`, req, root, root),
		reducedTestEntry(t, 9, "attempt_finished", `{"step":"review","attempt_id":"attempt-a","outcome":"accepted","diagnostic":"","artifact_capture":"required"}`),
		makeArtifacts(10, "attempt-a", 0, parentA, auxA),
	}
	for _, index := range []int{5, 8} {
		entries[index].StepRef, entries[index].StageRef = &step, &stage
	}
	births := bornCallRows(t, root, root)
	second := AssignmentState{AssignmentRef: "assignment-000002", AssignmentArtifactRef: req, Status: "authorized", AttemptRefs: []store.ContentRef{}}
	secondFacts, _ := json.Marshal(map[string]any{"assignment_index": 1, "assignment": second})
	births = append(births[:1], append([]store.RunLogEntryV2{reducedTestEntry(t, 2, "assignment_recorded", string(secondFacts), req)}, births[1:]...)...)
	entries = append(entries[:3], append(births, entries[3:]...)...)
	for i := range entries {
		entries[i].Sequence = i + 1
	}
	computed, err := ReduceRunLog(entries)
	if err != nil {
		t.Fatal(err)
	}
	artifacts := computed.Steps[step].Attempts
	if len(artifacts) != 4 || artifacts[0].Content != parentA || artifacts[1].Content != auxB || artifacts[2].Content != parentB || artifacts[3].Content != auxA {
		t.Fatalf("parent rank reordered auxiliary chronology: %+v", artifacts)
	}
	prefix, err := ReduceRunLog(entries[:9])
	if err != nil || prefix.PendingAttemptArtifact != "attempt-b" {
		t.Fatalf("incomplete attempt capture became executable: %+v err=%v", prefix, err)
	}
	if _, err := ReduceRunLog(append(append([]store.RunLogEntryV2{}, entries[:9]...), reducedTestEntry(t, 10, "wave_settled", `{"step":"review","wave_ref":"wave"}`))); err == nil {
		t.Fatal("admitted another effect before required artifact capture")
	}
	bad := entries[9]
	bad.Refs = []store.ContentRef{parentB, auxA}
	if _, err := ReduceRunLog(append(append([]store.RunLogEntryV2{}, entries[:9]...), bad)); err == nil {
		t.Fatal("accepted a typed artifact whose required ref differed")
	}
	unlaunched := reducedTestEntry(t, 9, "process_interrupted", `{"step":"review","attempt_id":"attempt-b","artifact_capture":"none"}`)
	unlaunched.StepRef, unlaunched.StageRef = &step, &stage
	beforeFinish := append([]store.RunLogEntryV2{}, entries[:8]...)
	noArtifact, err := ReduceRunLog(append(beforeFinish, unlaunched))
	if err != nil || len(noArtifact.Steps[step].Attempts) != 0 || noArtifact.PendingAttemptArtifact != "" {
		t.Fatalf("unlaunched dispatch invented attempt artifacts: %+v err=%v", noArtifact, err)
	}
}
