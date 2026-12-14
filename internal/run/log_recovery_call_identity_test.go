package run

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

// bornCallRows supplies authentic assignment/wave births for older reducer
// effect tests. Their call and dispatch must still name both typed refs.
func bornCallRows(t *testing.T, assignment, wave store.ContentRef) []store.RunLogEntryV2 {
	t.Helper()
	row := AssignmentState{AssignmentRef: "assignment-000001", AssignmentArtifactRef: assignment, Status: "authorized", AttemptRefs: []store.ContentRef{}}
	rowFacts, _ := json.Marshal(map[string]any{"assignment_index": 0, "assignment": row})
	waveRow := AssignmentWaveState{WaveRef: "wave-1", ArtifactRef: wave, Status: "authorized"}
	waveFacts, _ := json.Marshal(map[string]any{"wave_index": 0, "wave": waveRow})
	return []store.RunLogEntryV2{reducedTestEntry(t, 99, "assignment_recorded", string(rowFacts), assignment), reducedTestEntry(t, 100, "wave_recorded", string(waveFacts), wave)}
}

func TestRecoveryCallIdentityBindsAlreadyBornAssignmentAndWave(t *testing.T) {
	ref := func(letter string) store.ContentRef {
		return store.ContentRef{BlobRef: "sha256:" + strings.Repeat(letter, 64), ByteLength: 1}
	}
	base, request, first, second, waveRef, unknown := ref("a"), ref("b"), ref("c"), ref("d"), ref("e"), ref("f")
	row := func(index int, artifact store.ContentRef) store.RunLogEntryV2 {
		assignment := AssignmentState{AssignmentRef: fmt.Sprintf("assignment-%06d", index+1), AssignmentArtifactRef: artifact, Status: "authorized", AttemptRefs: []store.ContentRef{}}
		fact, _ := json.Marshal(map[string]any{"assignment_index": index, "assignment": assignment})
		return reducedTestEntry(t, 3+index, "assignment_recorded", string(fact), artifact)
	}
	wave := AssignmentWaveState{WaveRef: "wave-1", ArtifactRef: waveRef, Status: "authorized"}
	waveFact, _ := json.Marshal(map[string]any{"wave_index": 0, "wave": wave})
	entries := []store.RunLogEntryV2{
		reducedTestEntry(t, 1, "run_created", `{"run_id":"r","layout_generation":"chorus-review.layout.shared-state.v1","source_count":0,"source_base_dir":"/tmp"}`, base),
		reducedTestEntry(t, 2, "run_configured", fmt.Sprintf(`{"configuration_identity":%q}`, base.BlobRef), base, base, base),
		row(0, first), row(1, second),
		reducedTestEntry(t, 5, "wave_recorded", string(waveFact), waveRef),
		reducedTestEntry(t, 6, "stage_started", `{"stage":"review","step":"review","initial_input_count":0}`),
	}
	authorize := func(seq int, assignment store.ContentRef) store.RunLogEntryV2 {
		return reducedTestEntry(t, seq, "call_authorized", `{"step":"review","role":"r","target":"target","compatible_targets":["target"]}`, request, assignment, waveRef)
	}
	start := func(seq int, id string, assignment, wave store.ContentRef) store.RunLogEntryV2 {
		return reducedTestEntry(t, seq, "attempt_started", fmt.Sprintf(`{"step":"review","attempt_id":%q,"target":"target"}`, id), request, assignment, wave)
	}
	otherWave := AssignmentWaveState{WaveRef: "wave-2", ArtifactRef: unknown, Status: "authorized"}
	otherWaveFacts, _ := json.Marshal(map[string]any{"wave_index": 1, "wave": otherWave})
	otherWaveBirth := reducedTestEntry(t, 7, "wave_recorded", string(otherWaveFacts), unknown)
	for _, case_ := range []struct {
		name      string
		events    []store.RunLogEntryV2
		permitted bool
	}{
		{"missing-call-link-refs", []store.RunLogEntryV2{reducedTestEntry(t, 7, "call_authorized", `{"step":"review","role":"r","target":"target","compatible_targets":["target"]}`, request)}, false},
		{"missing-attempt-link-refs", []store.RunLogEntryV2{authorize(7, first), reducedTestEntry(t, 8, "attempt_started", `{"step":"review","attempt_id":"a-1","target":"target"}`, request)}, false},
		{"missing-assignment-birth", []store.RunLogEntryV2{authorize(7, unknown)}, false},
		{"missing-wave-birth", []store.RunLogEntryV2{reducedTestEntry(t, 7, "call_authorized", `{"step":"review","role":"r","target":"target","compatible_targets":["target"]}`, request, first, unknown)}, false},
		{"matching-second-of-identical-requests", []store.RunLogEntryV2{authorize(7, first), authorize(8, second), start(9, "a-1", second, waveRef)}, true},
		{"wrong-assignment-at-dispatch", []store.RunLogEntryV2{authorize(7, first), start(8, "a-1", second, waveRef)}, false},
		{"wrong-wave-at-dispatch", []store.RunLogEntryV2{authorize(7, first), start(8, "a-1", first, unknown)}, false},
		{"same-assignment-two-waves", []store.RunLogEntryV2{otherWaveBirth, authorize(8, first), reducedTestEntry(t, 9, "call_authorized", `{"step":"review","role":"r","target":"target","compatible_targets":["target"]}`, request, first, unknown)}, false},
	} {
		t.Run(case_.name, func(t *testing.T) {
			state, err := ReduceRunLog(append(append([]store.RunLogEntryV2{}, entries...), case_.events...))
			if case_.permitted {
				if err != nil || state.Attempts["a-1"].Assignment != second || state.Attempts["a-1"].Wave != waveRef {
					t.Fatalf("lost unambiguous call lineage: err=%v attempt=%+v", err, state.Attempts["a-1"])
				}
			} else if err == nil {
				t.Fatalf("accepted unbound recovery identity: %+v", state)
			}
		})
	}
}
