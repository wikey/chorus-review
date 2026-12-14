package cli

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

// Fixed projections of Ref6080's nine accepted journeys, extracted once from
// the migration proof at ce12c3dc. Never refresh these from the tested binary.
// Migration-only build/clock/graph equivalence stays in that immutable history;
// these checks protect command/pending/publication/semantic/report outcomes.
// The command-boundary yields were removed for #053 (T003): the fixed oracles
// were deliberately re-fixed once, per reviewed one-invocation boundary
// semantics, by collapsing each answers-cue boundary into the next operator
// boundary. They were re-fixed once more for #053 (T018): boundary 0 now
// records the completed-Review journey (the satisfied Review publishes its
// completion factually during sing and parks the run at the Framing input),
// and the former approve-era approval boundary was collapsed away. Do not
// regenerate them from a run of the binary under test.
type journeyObservation struct {
	Result   map[string]any `json:"result"`
	Family   string         `json:"family"`
	Actions  []string       `json:"actions"`
	Outputs  []string       `json:"outputs"`
	Semantic []string       `json:"semantic"`
	Sections []string       `json:"sections"`
}

var journeySections = regexp.MustCompile(`(?m)^(## [^\n]+)\n\n\*\*Section state:\*\* ([^\n]+)`)

func journeyOracle(t *testing.T, name string) func(map[string]any) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "native-journey-oracle", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var expected []journeyObservation
	if err := json.Unmarshal(raw, &expected); err != nil {
		t.Fatal(err)
	}
	at := 0
	priorOutputs, priorSemantic := []string{}, []string{}
	t.Cleanup(func() {
		if !t.Failed() && at != len(expected) {
			t.Errorf("journey oracle consumed %d/%d command boundaries", at, len(expected))
		}
	})
	return func(result map[string]any) {
		t.Helper()
		if result["command"] != "sing" && result["command"] != "cue" {
			return
		}
		keys := []string{"schema_version", "command", "status", "outcome", "failure_code", "run", "log", "report", "pending_interaction"}
		if len(result) != len(keys) {
			t.Fatal("command result field set changed", result)
		}
		for _, key := range keys {
			if _, ok := result[key]; !ok {
				t.Fatal("command result missing field", key)
			}
		}
		got := journeyObservation{Result: map[string]any{}, Actions: []string{}, Outputs: []string{}, Semantic: []string{}, Sections: []string{}}
		for _, key := range []string{"schema_version", "command", "status", "outcome", "failure_code"} {
			got.Result[key] = result[key]
		}
		path, ok := result["run"].(string)
		if !ok || result["log"] != filepath.Join(path, store.RunLogV2Name) || result["report"] != filepath.Join(path, "report.md") {
			t.Fatal("command result lost native run/log/report joins")
		}
		state := readState(t, path)
		reader, _, err := store.OpenReader(path)
		if err != nil {
			t.Fatal(err)
		}
		if state.PendingInteraction != nil {
			ref := state.PendingInteraction.Brief
			blob, err := reader.BlobPath(ref)
			if err != nil || result["pending_interaction"] != blob {
				t.Fatal("command pending path lost actual Brief join", err)
			}
			raw, err := reader.ReadBlob(ref)
			if err != nil {
				t.Fatal(err)
			}
			var brief struct {
				Family string `json:"family"`
				Label  struct {
					Type string `json:"type"`
				} `json:"label"`
				Actions []string `json:"actions"`
				Choices []struct {
					Ref string `json:"choice_ref"`
				} `json:"choices"`
			}
			if err := json.Unmarshal(raw, &brief); err != nil {
				t.Fatal(err)
			}
			got.Family, got.Actions = brief.Family, brief.Actions
			if got.Family == "" {
				got.Family = brief.Label.Type
			}
			for _, choice := range brief.Choices {
				got.Actions = append(got.Actions, choice.Ref)
			}
			if got.Actions == nil {
				got.Actions = []string{}
			}
		} else if result["pending_interaction"] != nil {
			t.Fatal("command invented pending interaction")
		}
		for _, step := range state.Steps {
			for _, output := range step.Outputs {
				key := step.StepRef + "/" + output.ArtifactType
				got.Outputs = append(got.Outputs, key)
				switch output.ArtifactType {
				case "chorus-review.normalized-findings.v1", "chorus-review.problem-portfolio.v1", "chorus-review.problem-options-input.v1":
					raw, err := reader.ReadBlob(output.Content)
					if err != nil {
						t.Fatal(err)
					}
					got.Semantic = append(got.Semantic, fmt.Sprintf("%s=%x", key, sha256.Sum256(raw)))
				}
			}
		}
		outputs, semantic := got.Outputs, got.Semantic
		got.Outputs, got.Semantic = journeyDelta(priorOutputs, outputs), journeyDelta(priorSemantic, semantic)
		priorOutputs, priorSemantic = outputs, semantic
		report, err := os.ReadFile(filepath.Join(path, "report.md"))
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range journeySections.FindAllStringSubmatch(string(report), -1) {
			got.Sections = append(got.Sections, row[1]+"="+row[2])
		}
		if at >= len(expected) {
			t.Fatalf("journey emitted unexpected boundary %+v", got)
		}
		if err := compareJourneyObservation(expected[at], got); err != nil {
			t.Fatalf("journey %s boundary %d: %v", name, at, err)
		}
		at++
	}
}

func journeyDelta(before, after []string) []string {
	delta := []string{}
	counts := map[string]int{}
	for _, v := range before {
		counts[v]--
	}
	for _, v := range after {
		counts[v]++
	}
	for v, n := range counts {
		for ; n > 0; n-- {
			delta = append(delta, "+"+v)
		}
		for ; n < 0; n++ {
			delta = append(delta, "-"+v)
		}
	}
	sort.Strings(delta)
	return delta
}

func compareJourneyObservation(want, got journeyObservation) error {
	if !reflect.DeepEqual(want, got) {
		a, _ := json.Marshal(want)
		b, _ := json.Marshal(got)
		return fmt.Errorf("fixed oracle mismatch\nwant %s\ngot  %s", a, b)
	}
	return nil
}

func TestNativeJourneyOracleSensitivity(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "native-journey-oracle", "full__aria-fixture.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rows []journeyObservation
	if err := json.Unmarshal(raw, &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 7 {
		t.Fatal("fixed reference trace changed")
	}
	want := rows[0]
	if err := compareJourneyObservation(want, want); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"result", "family", "actions", "outputs", "semantic", "sections"} {
		t.Run(field, func(t *testing.T) {
			body, _ := json.Marshal(want)
			var got journeyObservation
			if err := json.Unmarshal(body, &got); err != nil {
				t.Fatal(err)
			}
			switch field {
			case "result":
				got.Result["outcome"] = "failed"
			case "family":
				got.Family = "unrelated"
			case "actions":
				got.Actions = got.Actions[1:]
			case "outputs":
				got.Outputs = got.Outputs[1:]
			case "semantic":
				got.Semantic[0] = strings.Repeat("0", 64)
			case "sections":
				got.Sections[0] = "changed"
			}
			if compareJourneyObservation(want, got) == nil {
				t.Fatal("oracle ignored changed " + field)
			}
		})
	}
	if !reflect.DeepEqual(journeyDelta([]string{"a", "a", "b"}, []string{"a", "c"}), []string{"+c", "-a", "-b"}) {
		t.Fatal("delta lost multiplicity or removals")
	}
}
