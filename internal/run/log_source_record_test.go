package run

import (
	"encoding/base64"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

func sourceRecordTestEntries(t *testing.T) ([]store.RunLogEntryV2, SourceRecord, store.ContentRef) {
	t.Helper()
	bundle := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("a", 64), ByteLength: 1}
	content := store.ContentRef{BlobRef: "sha256:" + strings.Repeat("b", 64), ByteLength: 2}
	record := SourceRecord{SourceRef: "plan", RequestAlias: "S1", ArtifactRole: "plan", Selection: SourceSelection{Kind: "file", ConfiguredPath: "plan.md"}, ComputedReadPath: "/tmp/plan.md", Materialization: Materialization{State: "materialized", Content: &content, Diagnostics: []Diagnostic{}}}
	encoded, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	middle := len(encoded) / 2
	first, second := base64.StdEncoding.EncodeToString(encoded[:middle]), base64.StdEncoding.EncodeToString(encoded[middle:])
	entries := []store.RunLogEntryV2{
		reducedTestEntry(t, 1, "run_created", `{"run_id":"r-1","layout_generation":"chorus-review.layout.shared-state.v1","source_count":1,"source_base_dir":"/tmp"}`, bundle),
		reducedTestEntry(t, 2, "run_configured", `{"configuration_identity":"config-1"}`, bundle),
		reducedTestEntry(t, 3, "source_recorded", `{"source_index":0,"fragment_index":0,"fragment_count":2,"fragment":"`+first+`"}`, content),
		reducedTestEntry(t, 4, "source_recorded", `{"source_index":0,"fragment_index":1,"fragment_count":2,"fragment":"`+second+`"}`),
		reducedTestEntry(t, 5, "stage_started", `{"stage":"review","step":"review"}`),
	}
	return entries, record, content
}

func TestReduceSegmentedSourceRecordHasOneOrderedContentFreeEffect(t *testing.T) {
	entries, record, _ := sourceRecordTestEntries(t)
	state, err := ReduceRunLog(entries)
	if err != nil {
		t.Fatal(err)
	}
	if state.SourcePackage.SourceBaseDir != "/tmp" || !reflect.DeepEqual(state.SourcePackage.SourceRecords, []SourceRecord{record}) {
		t.Fatalf("source projection: %+v", state.SourcePackage)
	}
	prefix, err := ReduceRunLog(entries[:3])
	if err != nil || len(prefix.SourcePackage.SourceRecords) != 0 || prefix.LastSequence != 3 {
		t.Fatalf("partially recorded source must not be executable as a complete source: %+v err=%v", prefix, err)
	}
	if _, err := ReduceRunLog(append([]store.RunLogEntryV2{}, entries[:3]...)); err != nil {
		t.Fatalf("durable complete-line prefix should remain readable for reporting: %v", err)
	}
}

func TestReduceSegmentedSourceRecordRefusesWrongOrderAndReference(t *testing.T) {
	entries, _, content := sourceRecordTestEntries(t)
	cases := []struct {
		name string
		edit func([]store.RunLogEntryV2) []store.RunLogEntryV2
	}{
		{"interrupted source before stage", func(entries []store.RunLogEntryV2) []store.RunLogEntryV2 {
			return append(entries[:3], reducedTestEntry(t, 4, "stage_started", `{"stage":"review","step":"review"}`))
		}},
		{"missing first fragment", func(entries []store.RunLogEntryV2) []store.RunLogEntryV2 { return append(entries[:2], entries[3:]...) }},
		{"duplicate fragment", func(entries []store.RunLogEntryV2) []store.RunLogEntryV2 {
			entries[3].Facts["fragment_index"] = json.Number("0")
			return entries
		}},
		{"wrong source index", func(entries []store.RunLogEntryV2) []store.RunLogEntryV2 {
			entries[3].Facts["source_index"] = json.Number("1")
			return entries
		}},
		{"invalid fragment", func(entries []store.RunLogEntryV2) []store.RunLogEntryV2 {
			entries[3].Facts["fragment"] = "!"
			return entries
		}},
		{"content on later fragment", func(entries []store.RunLogEntryV2) []store.RunLogEntryV2 {
			entries[3].Refs = []store.ContentRef{content}
			return entries
		}},
		{"mismatched source content", func(entries []store.RunLogEntryV2) []store.RunLogEntryV2 {
			entries[2].Refs = []store.ContentRef{{BlobRef: "sha256:" + strings.Repeat("c", 64), ByteLength: 3}}
			return entries
		}},
		{"extra source", func(entries []store.RunLogEntryV2) []store.RunLogEntryV2 {
			entries[4] = entries[2]
			entries[4].Sequence = 5
			entries[4].Facts["source_index"] = json.Number("1")
			return entries
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			copy := append([]store.RunLogEntryV2{}, entries...)
			for index := range copy {
				copy[index].Facts = make(map[string]any, len(entries[index].Facts))
				for key, value := range entries[index].Facts {
					copy[index].Facts[key] = value
				}
			}
			if state, err := ReduceRunLog(tc.edit(copy)); err == nil {
				t.Fatalf("invalid source accepted: %+v", state.SourcePackage)
			}
		})
	}
}
