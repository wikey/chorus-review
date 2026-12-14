package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"time"
)

const RunLogSchemaV2 = "chorus-review.log-entry.v2"

// RunLogEntryV2 is the envelope of the next run log. Kind-specific facts and
// the closed kind set are owned by the reducer, not by this wire shape.
type RunLogEntryV2 struct {
	LogSchema        string         `json:"log_schema"`
	Sequence         int            `json:"sequence"`
	ObservedAt       string         `json:"observed_at"`
	Kind             string         `json:"kind"`
	StepRef          *string        `json:"step_ref,omitempty"`
	StageRef         *string        `json:"stage_ref,omitempty"`
	Refs             []ContentRef   `json:"refs"`
	Facts            map[string]any `json:"facts"`
	LayoutGeneration *string        `json:"layout_generation,omitempty"`
}

// NewRunLogEntryV2 makes a complete envelope before a producer can append it.
// The first entry owns the directory layout generation; subsequent entries
// inherit it from the admitted first entry rather than restating it.
func NewRunLogEntryV2(sequence int, at time.Time, kind string, stepRef, stageRef *string, refs []ContentRef, facts json.RawMessage, layoutGeneration string) (RunLogEntryV2, error) {
	if sequence < 1 || !validRunLogKindV2(kind) || refs == nil || stepRef != nil && *stepRef == "" || stageRef != nil && *stageRef == "" {
		return RunLogEntryV2{}, errors.New("run log envelope identity is invalid")
	}
	if sequence == 1 {
		if kind != "run_created" || layoutGeneration == "" {
			return RunLogEntryV2{}, errors.New("first run log entry needs run_created and layout generation")
		}
	} else if layoutGeneration != "" {
		return RunLogEntryV2{}, errors.New("layout generation belongs only to the first entry")
	}
	var object map[string]any
	decoder := json.NewDecoder(bytes.NewReader(facts))
	decoder.UseNumber()
	if len(facts) == 0 || decoder.Decode(&object) != nil || object == nil {
		return RunLogEntryV2{}, errors.New("run log facts must be an object")
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF {
		return RunLogEntryV2{}, errors.New("run log facts contain trailing material")
	}
	for _, ref := range refs {
		if _, err := parseRef(ref); err != nil {
			return RunLogEntryV2{}, err
		}
	}
	entry := RunLogEntryV2{
		LogSchema: RunLogSchemaV2, Sequence: sequence,
		ObservedAt: at.UTC().Format("2006-01-02T15:04:05.000000Z"), Kind: kind,
		StepRef: stepRef, StageRef: stageRef, Refs: append([]ContentRef{}, refs...),
		Facts: object,
	}
	if sequence == 1 {
		entry.LayoutGeneration = &layoutGeneration
	}
	return entry, nil
}
