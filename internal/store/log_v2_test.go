package store

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestRunLogV2EnvelopeCarriesFirstLayoutOnly(t *testing.T) {
	at := time.Date(2026, 9, 24, 12, 0, 0, 0, time.FixedZone("local", 3600))
	facts := json.RawMessage(`{"run_id":"11111111-1111-4111-8111-111111111111"}`)
	first, err := NewRunLogEntryV2(1, at, "run_created", nil, nil, []ContentRef{}, facts, "chorus-review.layout.shared-state.v1")
	if err != nil {
		t.Fatal(err)
	}
	if first.LogSchema != "chorus-review.log-entry.v2" || first.Sequence != 1 || first.LayoutGeneration == nil || *first.LayoutGeneration != "chorus-review.layout.shared-state.v1" || first.ObservedAt != "2026-09-24T11:00:00.000000Z" || first.Refs == nil {
		t.Fatalf("first entry envelope=%#v", first)
	}
	line, err := json.Marshal(first)
	if err != nil || !strings.Contains(string(line), `"layout_generation":"chorus-review.layout.shared-state.v1"`) || !strings.Contains(string(line), `"refs":[]`) {
		t.Fatalf("first entry bytes=%s err=%v", line, err)
	}
	second, err := NewRunLogEntryV2(2, at, "stage_started", nil, nil, []ContentRef{}, json.RawMessage(`{"step":"review"}`), "")
	if err != nil {
		t.Fatal(err)
	}
	line, err = json.Marshal(second)
	if err != nil || strings.Contains(string(line), "layout_generation") || second.LayoutGeneration != nil {
		t.Fatalf("later entry exposed layout generation: %s err=%v", line, err)
	}
}

func TestRunLogV2EnvelopeRejectsMissingOrMisplacedLayoutAndInvalidRefs(t *testing.T) {
	at := time.Now().UTC()
	valid := json.RawMessage(`{"run_id":"one"}`)
	for _, tc := range []struct {
		name, kind, layout string
		sequence           int
		facts              json.RawMessage
		refs               []ContentRef
	}{
		{name: "missing first layout", sequence: 1, kind: "run_created", facts: valid, refs: []ContentRef{}},
		{name: "wrong first kind", sequence: 1, kind: "stage_started", layout: "shared", facts: valid, refs: []ContentRef{}},
		{name: "later layout", sequence: 2, kind: "stage_started", layout: "shared", facts: valid, refs: []ContentRef{}},
		{name: "zero sequence", sequence: 0, kind: "run_created", layout: "shared", facts: valid, refs: []ContentRef{}},
		{name: "null refs", sequence: 1, kind: "run_created", layout: "shared", facts: valid},
		{name: "null facts", sequence: 1, kind: "run_created", layout: "shared", refs: []ContentRef{}},
		{name: "array facts", sequence: 1, kind: "run_created", layout: "shared", facts: json.RawMessage(`[]`), refs: []ContentRef{}},
		{name: "invalid ref", sequence: 1, kind: "run_created", layout: "shared", facts: valid, refs: []ContentRef{{BlobRef: "invalid", ByteLength: 1}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if entry, err := NewRunLogEntryV2(tc.sequence, at, tc.kind, nil, nil, tc.refs, tc.facts, tc.layout); err == nil {
				t.Fatalf("invalid envelope accepted: %#v", entry)
			}
		})
	}
}
