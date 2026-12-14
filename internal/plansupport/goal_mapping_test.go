package plansupport

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/wikey/chorus-review/internal/catalog"
)

// Test054MappingGrammarAndCanonicalAdmission owns the B2 grammar and
// capture cases and the canonical admission cases. T004 asserts the
// grammar-stage subcases: predicate behavior, field and section grammar,
// exact untrimmed fragment capture, initial ref/priority captures,
// inclusive source ranges, candidate omission, and grammar/cardinality
// errors. T005 extends this same test with the final canonical assertions.

// test054FieldMapping is a field-rule mapping whose goal pattern is the
// published `**Goal:**` field shape.
const test054FieldMapping = `goal_mapping_version: 1
adapter_id: test-field
goals:
  select: field
  match: '^[ \t]*\*\*Goal:\*\*[ \t]*(?P<statement>.*)$'
`

// test054Field0Mapping is a field-rule mapping whose goal pattern captures
// everything after the literal marker, including the separator run.
const test054Field0Mapping = `goal_mapping_version: 1
adapter_id: test-field0
goals:
  select: field
  match: '^\*\*Goal:\*\*(?P<statement>.*)$'
`

// test054SectionMapping is a section-rule mapping over `## Goals`.
const test054SectionMapping = `goal_mapping_version: 1
adapter_id: test-section
goals:
  select: section_items
  heading: '## Goals'
  match: '^[-*+][ \t]+(?P<statement>.*)$'
`

// test054AnnotatedMapping is a section-rule mapping with explicit ref and
// priority captures.
const test054AnnotatedMapping = `goal_mapping_version: 1
adapter_id: test-annotated
goals:
  select: section_items
  heading: '## Goals'
  match: '^[-*+][ \t]+(?P<ref>G-[0-9]+)[ \t]+\[(?P<priority>[^]]+)\][ \t]+(?P<statement>.*)$'
`

// test054DesignMapping and test054PlanMapping are the contract's two
// example mappings, exact-byte.
const test054DesignMapping = `goal_mapping_version: 1
adapter_id: superpowers-design
goals:
  select: section_items
  heading: '## Goals'
  match: '^[-*+][ \t]+(?P<statement>.*)$'
non_goals:
  select: section_items
  heading: '## Non-Goals'
  match: '^[-*+][ \t]+(?P<statement>.*)$'
`

const test054PlanMapping = `goal_mapping_version: 1
adapter_id: superpowers-plan
goals:
  select: field
  match: '^[ \t]*\*\*Goal:\*\*[ \t]*(?P<statement>.*)$'
non_goals:
  select: section_items
  heading: '## Non-Goals'
  match: '^[-*+][ \t]+(?P<statement>.*)$'
`

// test054RefMapping is a section-rule mapping with explicit bracketed ref
// captures in both collections, for ordinal, collision, and cross-collection
// admission cases. Empty bracket contents are empty refs.
const test054RefMapping = `goal_mapping_version: 1
adapter_id: test-refs
goals:
  select: section_items
  heading: '## Goals'
  match: '^[-*+][ 	]+\[(?P<ref>[^]]*)\][ 	]+(?P<statement>.*)$'
non_goals:
  select: section_items
  heading: '## Non-Goals'
  match: '^[-*+][ 	]+\[(?P<ref>[^]]*)\][ 	]+(?P<statement>.*)$'
`

func test054CompileMapping(t *testing.T, definition string) catalog.CompiledGoalMappingV1 {
	t.Helper()
	mapping, err := catalog.DecodeGoalMappingV1([]byte(definition))
	if err != nil {
		t.Fatalf("mapping definition refused: %v", err)
	}
	return mapping
}

func test054Parse(t *testing.T, definition, source string) (mappedExtraction, error) {
	t.Helper()
	return parseMappedGoalContractGrammar(test054CompileMapping(t, definition), []byte(source))
}

type test054WantCandidate struct {
	initial   string
	fragments []string
	lineStart int
	lineEnd   int
	joined    string
}

func test054CheckCandidates(t *testing.T, label string, got []mappedCandidate, want []test054WantCandidate) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: %d candidates, want %d (got %+v)", label, len(got), len(want), got)
	}
	for i := range want {
		if got[i].initial != want[i].initial {
			t.Errorf("%s candidate %d initial = %q, want %q", label, i, got[i].initial, want[i].initial)
		}
		if len(got[i].fragments) != len(want[i].fragments) {
			t.Fatalf("%s candidate %d has %d fragments, want %d (got %q)", label, i, len(got[i].fragments), len(want[i].fragments), got[i].fragments)
		}
		for j := range want[i].fragments {
			if got[i].fragments[j] != want[i].fragments[j] {
				t.Errorf("%s candidate %d fragment %d = %q, want %q", label, i, j, got[i].fragments[j], want[i].fragments[j])
			}
		}
		if got[i].lineStart != want[i].lineStart || got[i].lineEnd != want[i].lineEnd {
			t.Errorf("%s candidate %d range = %d-%d, want %d-%d", label, i, got[i].lineStart, got[i].lineEnd, want[i].lineStart, want[i].lineEnd)
		}
		if got[i].hasRef || got[i].hasPriority {
			t.Errorf("%s candidate %d unexpectedly captured ref or priority", label, i)
		}
		if joined := joinStatement(got[i].initial, got[i].fragments); joined != want[i].joined {
			t.Errorf("%s candidate %d joined = %q, want %q", label, i, joined, want[i].joined)
		}
	}
}

func Test054MappingGrammarAndCanonicalAdmission(t *testing.T) {
	t.Run("predicates", func(t *testing.T) {
		t.Run("isBlank", func(t *testing.T) {
			for _, row := range []struct {
				line string
				want bool
			}{
				{"", true},
				{" ", true},
				{"\t", true},
				{" \t ", true},
				{"a", false},
				{"a ", false},
				{" a", false},
				{"\r", false},
				{"\v", false},
				{"\f", false},
				{" ", false},
				{"​", false},
			} {
				if got := isBlank(row.line); got != row.want {
					t.Errorf("isBlank(%q) = %v, want %v", row.line, got, row.want)
				}
			}
		})
		t.Run("isListMarker", func(t *testing.T) {
			for _, row := range []struct {
				line string
				want bool
			}{
				{"-", true},
				{"*", true},
				{"+", true},
				{"- x", true},
				{"*\ty", true},
				{" - ", true},
				{"1. x", true},
				{"1)", true},
				{"10.", true},
				{"123) x", true},
				{"  \t- x", true},
				{"", false},
				{"a", false},
				{"---", false},
				{"***", false},
				{"-x", false},
				{"*em*", false},
				{"**Goal:** x", false},
				{"1.5x faster", false},
				{"1.. x", false},
			} {
				if got := isListMarker(row.line); got != row.want {
					t.Errorf("isListMarker(%q) = %v, want %v", row.line, got, row.want)
				}
			}
		})
		t.Run("isSectionItemStart", func(t *testing.T) {
			for _, row := range []struct {
				line string
				want bool
			}{
				{"- x", true},
				{"-\tx", true},
				{"* x", true},
				{"+ x", true},
				{"- ", true},
				{" - x", false},
				{"\t- x", false},
				{"-x", false},
				{"-", false},
				{"1. x", false},
				{"", false},
			} {
				if got := isSectionItemStart(row.line); got != row.want {
					t.Errorf("isSectionItemStart(%q) = %v, want %v", row.line, got, row.want)
				}
			}
		})
		t.Run("headingLevel", func(t *testing.T) {
			for _, row := range []struct {
				line  string
				want  int
				isOne bool
			}{
				{"# a", 1, true},
				{"## Goals", 2, true},
				{"### a", 3, true},
				{"###### a", 6, true},
				{"##", 2, true},
				{"#", 1, true},
				{"   ## a", 2, true},
				{"####### a", 0, false},
				{"    ## a", 0, false},
				{"\t# a", 0, false},
				{"##a", 0, false},
				{"a # a", 0, false},
				{"", 0, false},
			} {
				got, ok := headingLevel(row.line)
				if got != row.want || ok != row.isOne {
					t.Errorf("headingLevel(%q) = (%d, %v), want (%d, %v)", row.line, got, ok, row.want, row.isOne)
				}
			}
		})
		t.Run("fences", func(t *testing.T) {
			for _, row := range []struct {
				line  string
				want  byte
				width int
				opens bool
			}{
				{"```", '`', 3, true},
				{"```yaml", '`', 3, true},
				{"````", '`', 4, true},
				{"~~~", '~', 3, true},
				{"   ```", '`', 3, true},
				{"``", 0, 0, false},
				{"    ```", 0, 0, false},
				{"\t```", 0, 0, false},
				{"a```", 0, 0, false},
				{"", 0, 0, false},
			} {
				got, width, opens := fenceOpen(row.line)
				if got != row.want || width != row.width || opens != row.opens {
					t.Errorf("fenceOpen(%q) = (%q, %d, %v), want (%q, %d, %v)", row.line, got, width, opens, row.want, row.width, row.opens)
				}
			}
			if !fenceClose("```", '`', 3) || !fenceClose("````", '`', 3) || !fenceClose("``` ", '`', 3) || !fenceClose("  ```", '`', 3) {
				t.Error("a closing line of at least the opening width with only trailing whitespace was refused")
			}
			if fenceClose("``` x", '`', 3) || fenceClose("``", '`', 3) || fenceClose("~~~", '`', 3) || fenceClose("    ```", '`', 3) {
				t.Error("a non-closing line was accepted as a fence close")
			}
		})
	})

	t.Run("field grammar", func(t *testing.T) {
		for _, row := range []struct {
			name       string
			definition string
			source     string
			wantErr    string
			want       []test054WantCandidate
		}{
			{
				name:       "continuation joins with exactly one space",
				definition: test054FieldMapping,
				source:     "**Goal:** Ship it\n quickly",
				want: []test054WantCandidate{
					{initial: "Ship it", fragments: []string{" quickly"}, lineStart: 1, lineEnd: 2, joined: "Ship it quickly"},
				},
			},
			{
				name:       "blank line terminates continuation",
				definition: test054FieldMapping,
				source:     "**Goal:** Ship\n\nMore",
				want: []test054WantCandidate{
					{initial: "Ship", lineStart: 1, lineEnd: 1, joined: "Ship"},
				},
			},
			{
				name:       "whitespace-only lines are blank",
				definition: test054FieldMapping,
				source:     "**Goal:** Ship\n \t \nMore",
				want: []test054WantCandidate{
					{initial: "Ship", lineStart: 1, lineEnd: 1, joined: "Ship"},
				},
			},
			{
				name:       "blank initial capture dropped",
				definition: test054FieldMapping,
				source:     "**Goal:**\n Ship it",
				want: []test054WantCandidate{
					{initial: "", fragments: []string{" Ship it"}, lineStart: 1, lineEnd: 2, joined: "Ship it"},
				},
			},
			{
				name:       "blank field emits no item",
				definition: test054FieldMapping,
				source:     "**Goal:**  \n\nShip",
				want:       nil,
			},
			{
				name:       "byte fidelity",
				definition: test054Field0Mapping,
				source:     "**Goal:**  Ship  ",
				want: []test054WantCandidate{
					{initial: "  Ship  ", lineStart: 1, lineEnd: 1, joined: "  Ship  "},
				},
			},
			{
				name:       "leading run removed trailing kept",
				definition: test054Field0Mapping,
				source:     "**Goal:** Ship  \n\t\tquickly ",
				want: []test054WantCandidate{
					{initial: " Ship  ", fragments: []string{"\t\tquickly "}, lineStart: 1, lineEnd: 2, joined: " Ship   quickly "},
				},
			},
			{
				name:       "ordered marker terminates",
				definition: test054FieldMapping,
				source:     "**Goal:** Ship\n1. step",
				want: []test054WantCandidate{
					{initial: "Ship", lineStart: 1, lineEnd: 1, joined: "Ship"},
				},
			},
			{
				name:       "second ordered marker shape",
				definition: test054FieldMapping,
				source:     "**Goal:** Ship\n2)\tx",
				want: []test054WantCandidate{
					{initial: "Ship", lineStart: 1, lineEnd: 1, joined: "Ship"},
				},
			},
			{
				name:       "bare marker terminates",
				definition: test054FieldMapping,
				source:     "**Goal:** Ship\n10.",
				want: []test054WantCandidate{
					{initial: "Ship", lineStart: 1, lineEnd: 1, joined: "Ship"},
				},
			},
			{
				name:       "marker-like content contributes",
				definition: test054FieldMapping,
				source:     "**Goal:** Ship\n1.5x faster",
				want: []test054WantCandidate{
					{initial: "Ship", fragments: []string{"1.5x faster"}, lineStart: 1, lineEnd: 2, joined: "Ship 1.5x faster"},
				},
			},
			{
				name:       "em-dash content contributes",
				definition: test054FieldMapping,
				source:     "**Goal:** Ship\n-x faster",
				want: []test054WantCandidate{
					{initial: "Ship", fragments: []string{"-x faster"}, lineStart: 1, lineEnd: 2, joined: "Ship -x faster"},
				},
			},
			{
				name:       "star-em content contributes",
				definition: test054FieldMapping,
				source:     "**Goal:** Ship\n*em* strong",
				want: []test054WantCandidate{
					{initial: "Ship", fragments: []string{"*em* strong"}, lineStart: 1, lineEnd: 2, joined: "Ship *em* strong"},
				},
			},
			{
				name:       "indented marker terminates",
				definition: test054FieldMapping,
				source:     "**Goal:** Ship\n\t- sub",
				want: []test054WantCandidate{
					{initial: "Ship", lineStart: 1, lineEnd: 1, joined: "Ship"},
				},
			},
			{
				name:       "heading terminates",
				definition: test054FieldMapping,
				source:     "**Goal:** Ship\n   # Next",
				want: []test054WantCandidate{
					{initial: "Ship", lineStart: 1, lineEnd: 1, joined: "Ship"},
				},
			},
			{
				name:       "tab heading is content",
				definition: test054FieldMapping,
				source:     "**Goal:** Ship\n\t# tag",
				want: []test054WantCandidate{
					{initial: "Ship", fragments: []string{"\t# tag"}, lineStart: 1, lineEnd: 2, joined: "Ship # tag"},
				},
			},
			{
				name:       "second occurrence malformed even if blank",
				definition: test054FieldMapping,
				source:     "**Goal:** A\n\n**Goal:**",
				wantErr:    "second field occurrence",
			},
		} {
			t.Run(row.name, func(t *testing.T) {
				extraction, err := test054Parse(t, row.definition, row.source)
				if row.wantErr != "" {
					if err == nil || !strings.Contains(err.Error(), row.wantErr) {
						t.Fatalf("parse error = %v, want it to contain %q", err, row.wantErr)
					}
					var grammarError *mappedGrammarError
					if !errors.As(err, &grammarError) || grammarError.line != 3 {
						t.Fatalf("parse error = %v, want a grammar error at line 3", err)
					}
					return
				}
				if err != nil {
					t.Fatalf("parse failed: %v", err)
				}
				test054CheckCandidates(t, "goals", extraction.goals, row.want)
				if len(extraction.nonGoals) != 0 {
					t.Errorf("non-goals = %+v, want none", extraction.nonGoals)
				}
			})
		}
	})

	t.Run("section grammar", func(t *testing.T) {
		for _, row := range []struct {
			name    string
			source  string
			wantErr string
			want    []test054WantCandidate
		}{
			{
				name:   "items with continuations and tab separators",
				source: "## Goals\n- Alpha\n  more\n-\tBeta",
				want: []test054WantCandidate{
					{initial: "Alpha", fragments: []string{"  more"}, lineStart: 2, lineEnd: 3, joined: "Alpha more"},
					{initial: "Beta", lineStart: 4, lineEnd: 4, joined: "Beta"},
				},
			},
			{
				name:   "nested marker terminates and indented lines after it are ignored",
				source: "## Goals\n- Alpha\n  - nested\n    tail\n- Beta",
				want: []test054WantCandidate{
					{initial: "Alpha", lineStart: 2, lineEnd: 2, joined: "Alpha"},
					{initial: "Beta", lineStart: 5, lineEnd: 5, joined: "Beta"},
				},
			},
			{
				name:   "ordered lines terminate",
				source: "## Goals\n- Alpha\n1. ord\n  tail",
				want: []test054WantCandidate{
					{initial: "Alpha", lineStart: 2, lineEnd: 2, joined: "Alpha"},
				},
			},
			{
				name:   "no top-level items yields empty not malformed",
				source: "## Goals\n\t- A\n-A\n-",
				want:   nil,
			},
			{
				name:   "blank-completed item emits nothing",
				source: "## Goals\n- \n  Alpha  \n- \n\n  late",
				want: []test054WantCandidate{
					{initial: "", fragments: []string{"  Alpha  "}, lineStart: 2, lineEnd: 3, joined: "Alpha  "},
				},
			},
		} {
			t.Run(row.name, func(t *testing.T) {
				extraction, err := test054Parse(t, test054SectionMapping, row.source)
				if row.wantErr != "" {
					if err == nil || !strings.Contains(err.Error(), row.wantErr) {
						t.Fatalf("parse error = %v, want it to contain %q", err, row.wantErr)
					}
					return
				}
				if err != nil {
					t.Fatalf("parse failed: %v", err)
				}
				test054CheckCandidates(t, "goals", extraction.goals, row.want)
				if len(extraction.nonGoals) != 0 {
					t.Errorf("non-goals = %+v, want none", extraction.nonGoals)
				}
			})
		}
	})

	t.Run("section boundaries", func(t *testing.T) {
		extraction, err := test054Parse(t, test054SectionMapping, "# Title\n## Goals\n- One\n### deeper\n- Two\n## Elsewhere\n- Ignored\n## Goals\n- Three")
		if err != nil {
			t.Fatalf("parse failed: %v", err)
		}
		test054CheckCandidates(t, "goals", extraction.goals, []test054WantCandidate{
			{initial: "One", lineStart: 3, lineEnd: 3, joined: "One"},
			{initial: "Two", lineStart: 5, lineEnd: 5, joined: "Two"},
			{initial: "Three", lineStart: 9, lineEnd: 9, joined: "Three"},
		})
	})

	t.Run("section item start must match rule", func(t *testing.T) {
		_, err := test054Parse(t, test054AnnotatedMapping, "## Goals\n- G-1 [ high ] Ship\n- unannotated")
		if err == nil {
			t.Fatal("parse succeeded, want a grammar error")
		}
		var grammarError *mappedGrammarError
		if !errors.As(err, &grammarError) || grammarError.line != 3 {
			t.Fatalf("parse error = %v, want a grammar error at line 3", err)
		}
	})

	t.Run("fences exclude rule matching", func(t *testing.T) {
		extraction, err := test054Parse(t, test054FieldMapping, "pre\n```go\n**Goal:** Fenced\n```\n**Goal:** Real\n\n```go\n**Goal:** Fenced too\n")
		if err != nil {
			t.Fatalf("parse failed: %v", err)
		}
		test054CheckCandidates(t, "goals", extraction.goals, []test054WantCandidate{
			{initial: "Real", lineStart: 5, lineEnd: 5, joined: "Real"},
		})
	})

	t.Run("initial captures preserved exactly", func(t *testing.T) {
		extraction, err := test054Parse(t, test054AnnotatedMapping, "## Goals\n- G-1 [ high ] Ship\n- G-2 [ ] Sail")
		if err != nil {
			t.Fatalf("parse failed: %v", err)
		}
		if len(extraction.goals) != 2 {
			t.Fatalf("%d goals, want 2", len(extraction.goals))
		}
		first, second := extraction.goals[0], extraction.goals[1]
		if !first.hasRef || first.ref != "G-1" {
			t.Errorf("first ref = %q (present %v), want G-1", first.ref, first.hasRef)
		}
		if !first.hasPriority || first.priority != " high " {
			t.Errorf("first priority = %q (present %v), want \" high \" exactly", first.priority, first.hasPriority)
		}
		if first.initial != "Ship" {
			t.Errorf("first initial = %q, want Ship", first.initial)
		}
		if !second.hasRef || second.ref != "G-2" {
			t.Errorf("second ref = %q (present %v), want G-2", second.ref, second.hasRef)
		}
		if !second.hasPriority || second.priority != " " {
			t.Errorf("second priority = %q (present %v), want one space exactly", second.priority, second.hasPriority)
		}
		if second.initial != "Sail" {
			t.Errorf("second initial = %q, want Sail", second.initial)
		}
	})

	t.Run("LF and CRLF identical", func(t *testing.T) {
		lf, err := test054Parse(t, test054FieldMapping, "**Goal:** Ship\nquickly\n")
		if err != nil {
			t.Fatalf("LF parse failed: %v", err)
		}
		crlf, err := test054Parse(t, test054FieldMapping, "**Goal:** Ship\r\nquickly\r\n")
		if err != nil {
			t.Fatalf("CRLF parse failed: %v", err)
		}
		if !test054SameExtraction(lf, crlf) {
			t.Errorf("LF extraction %+v differs from CRLF extraction %+v", lf, crlf)
		}
		test054CheckCandidates(t, "goals", crlf.goals, []test054WantCandidate{
			{initial: "Ship", fragments: []string{"quickly"}, lineStart: 1, lineEnd: 2, joined: "Ship quickly"},
		})
	})

	t.Run("historical design fixture", func(t *testing.T) {
		data, err := os.ReadFile("testdata/goal-mappings/superpowers-design.md")
		if err != nil {
			t.Fatalf("fixture read failed: %v", err)
		}
		extraction, err := parseMappedGoalContractGrammar(test054CompileMapping(t, test054DesignMapping), data)
		if err != nil {
			t.Fatalf("parse failed: %v", err)
		}
		test054CheckCandidates(t, "goals", extraction.goals, []test054WantCandidate{
			{initial: "Move goal-contract dependency policy from source definitions to review", fragments: []string{"  profiles."}, lineStart: 41, lineEnd: 42, joined: "Move goal-contract dependency policy from source definitions to review profiles."},
			{initial: "Make Contrasto prefer goal authority while permitting an explicit warned", fragments: []string{"  degraded mode."}, lineStart: 43, lineEnd: 44, joined: "Make Contrasto prefer goal authority while permitting an explicit warned degraded mode."},
			{initial: "Make Ode require goal authority and fail before provider dispatch when it is", fragments: []string{"  unavailable."}, lineStart: 45, lineEnd: 46, joined: "Make Ode require goal authority and fail before provider dispatch when it is unavailable."},
			{initial: "Keep Aria independent of goal-contract extraction.", lineStart: 47, lineEnd: 47, joined: "Keep Aria independent of goal-contract extraction."},
			{initial: "Derive Superpowers design-review goal authority from the one design document", fragments: []string{"  mapped to `spec`."}, lineStart: 48, lineEnd: 49, joined: "Derive Superpowers design-review goal authority from the one design document mapped to `spec`."},
			{initial: "Preserve Superpowers implementation-readiness extraction from the one", fragments: []string{"  implementation plan mapped to `plan`."}, lineStart: 50, lineEnd: 51, joined: "Preserve Superpowers implementation-readiness extraction from the one implementation plan mapped to `plan`."},
			{initial: "Extract only declared Goals and Non-Goals from Superpowers design documents.", lineStart: 52, lineEnd: 52, joined: "Extract only declared Goals and Non-Goals from Superpowers design documents."},
			{initial: "Make empty correctness authority a harness-owned deterministic state rather", fragments: []string{"  than a model inference problem."}, lineStart: 53, lineEnd: 54, joined: "Make empty correctness authority a harness-owned deterministic state rather than a model inference problem."},
			{initial: "Preserve strict authority-class validation without repairing invalid provider", fragments: []string{"  output."}, lineStart: 55, lineEnd: 56, joined: "Preserve strict authority-class validation without repairing invalid provider output."},
			{initial: "Add end-to-end fixture coverage for the complete no-goal-authority path.", lineStart: 57, lineEnd: 57, joined: "Add end-to-end fixture coverage for the complete no-goal-authority path."},
		})
		test054CheckCandidates(t, "non-goals", extraction.nonGoals, []test054WantCandidate{
			{initial: "Do not add goal alignment as a new Review-stage finding axis.", lineStart: 61, lineEnd: 61, joined: "Do not add goal alignment as a new Review-stage finding axis."},
			{initial: "Do not expose goal or non-goal aliases to Review-stage finding generation.", lineStart: 62, lineEnd: 62, joined: "Do not expose goal or non-goal aliases to Review-stage finding generation."},
			{initial: "Do not extract Acceptance Criteria from Superpowers design documents.", lineStart: 63, lineEnd: 63, joined: "Do not extract Acceptance Criteria from Superpowers design documents."},
			{initial: "Do not split goal and non-goal source material into independent user-facing", fragments: []string{"  contracts."}, lineStart: 64, lineEnd: 65, joined: "Do not split goal and non-goal source material into independent user-facing contracts."},
			{initial: "Do not require a finding's resolved authority anchor to equal a package's", fragments: []string{"  `goals_served` or an amendment's boundary anchor."}, lineStart: 66, lineEnd: 67, joined: "Do not require a finding's resolved authority anchor to equal a package's `goals_served` or an amendment's boundary anchor."},
			{initial: "Do not add public overrides for finding mappings, `goals_served`, or boundary", fragments: []string{"  amendments."}, lineStart: 68, lineEnd: 69, joined: "Do not add public overrides for finding mappings, `goals_served`, or boundary amendments."},
			{initial: "Do not weaken wrong-class, stale-registry, budget, membership, or amendment", fragments: []string{"  linkage validation."}, lineStart: 70, lineEnd: 71, joined: "Do not weaken wrong-class, stale-registry, budget, membership, or amendment linkage validation."},
			{initial: "Do not reinterpret operating-context or constitution authority as goal or", fragments: []string{"  non-goal authority."}, lineStart: 72, lineEnd: 73, joined: "Do not reinterpret operating-context or constitution authority as goal or non-goal authority."},
			{initial: "Do not mutate already materialized durable runs.", lineStart: 74, lineEnd: 74, joined: "Do not mutate already materialized durable runs."},
		})
	})

	t.Run("historical plan fixture", func(t *testing.T) {
		data, err := os.ReadFile("testdata/goal-mappings/superpowers-plan.md")
		if err != nil {
			t.Fatalf("fixture read failed: %v", err)
		}
		extraction, err := parseMappedGoalContractGrammar(test054CompileMapping(t, test054PlanMapping), data)
		if err != nil {
			t.Fatalf("parse failed: %v", err)
		}
		test054CheckCandidates(t, "goals", extraction.goals, []test054WantCandidate{
			{initial: "Derive an enabled Superpowers `goal_contract` directly from the mapped", fragments: []string{"implementation plan's declared Goal and Non-Goals, matching the deterministic", "Speckit adapter pattern."}, lineStart: 3, lineEnd: 5, joined: "Derive an enabled Superpowers `goal_contract` directly from the mapped implementation plan's declared Goal and Non-Goals, matching the deterministic Speckit adapter pattern."},
		})
		test054CheckCandidates(t, "non-goals", extraction.nonGoals, []test054WantCandidate{
			{initial: "Broad Markdown parsing or model-backed extraction.", lineStart: 16, lineEnd: 16, joined: "Broad Markdown parsing or model-backed extraction."},
			{initial: "New contract schema fields, priorities, or success-criteria inference.", lineStart: 17, lineEnd: 17, joined: "New contract schema fields, priorities, or success-criteria inference."},
			{initial: "Changes to Speckit, prepared, or disabled-contract behavior.", lineStart: 18, lineEnd: 18, joined: "Changes to Speckit, prepared, or disabled-contract behavior."},
		})
	})

	t.Run("fixture CRLF equivalence", func(t *testing.T) {
		data, err := os.ReadFile("testdata/goal-mappings/superpowers-design.md")
		if err != nil {
			t.Fatalf("fixture read failed: %v", err)
		}
		mapping := test054CompileMapping(t, test054DesignMapping)
		lf, err := parseMappedGoalContractGrammar(mapping, data)
		if err != nil {
			t.Fatalf("LF parse failed: %v", err)
		}
		crlf, err := parseMappedGoalContractGrammar(mapping, []byte(strings.ReplaceAll(string(data), "\n", "\r\n")))
		if err != nil {
			t.Fatalf("CRLF parse failed: %v", err)
		}
		if !test054SameExtraction(lf, crlf) {
			t.Error("LF and CRLF fixture extractions differ")
		}
	})

	t.Run("canonical admission", func(t *testing.T) {
		for _, row := range []struct {
			name       string
			definition string
			source     string
			state      string
			goals      []test054WantGoal
			nonGoals   []test054WantGoal
		}{
			{name: "case 1 continuation joins", definition: test054FieldMapping, source: "**Goal:** Ship it\n quickly", state: "present", goals: []test054WantGoal{{ref: "GOAL-1", statement: "Ship it quickly", lineStart: 1, lineEnd: 2}}},
			{name: "case 2 blank terminates", definition: test054FieldMapping, source: "**Goal:** Ship\n\nMore", state: "present", goals: []test054WantGoal{{ref: "GOAL-1", statement: "Ship"}}},
			{name: "case 3 whitespace-only line is blank", definition: test054FieldMapping, source: "**Goal:** Ship\n \t \nMore", state: "present", goals: []test054WantGoal{{ref: "GOAL-1", statement: "Ship"}}},
			{name: "case 4 blank initial captured", definition: test054FieldMapping, source: "**Goal:**\n Ship it", state: "present", goals: []test054WantGoal{{ref: "GOAL-1", statement: "Ship it", lineStart: 1, lineEnd: 2}}},
			{name: "case 5 blank field is empty", definition: test054FieldMapping, source: "**Goal:**  \n\nShip", state: "empty"},
			{name: "case 6 byte fidelity", definition: test054Field0Mapping, source: "**Goal:**  Ship  ", state: "present", goals: []test054WantGoal{{ref: "GOAL-1", statement: "  Ship  "}}},
			{name: "case 7 leading removed trailing kept", definition: test054Field0Mapping, source: "**Goal:** Ship  \n\t\tquickly ", state: "present", goals: []test054WantGoal{{ref: "GOAL-1", statement: " Ship   quickly ", lineStart: 1, lineEnd: 2}}},
			{name: "case 8 ordered marker terminates", definition: test054FieldMapping, source: "**Goal:** Ship\n1. step", state: "present", goals: []test054WantGoal{{ref: "GOAL-1", statement: "Ship"}}},
			{name: "case 9 marker-like content contributes", definition: test054FieldMapping, source: "**Goal:** Ship\n1.5x faster", state: "present", goals: []test054WantGoal{{ref: "GOAL-1", statement: "Ship 1.5x faster", lineStart: 1, lineEnd: 2}}},
			{name: "case 10 indented marker terminates", definition: test054FieldMapping, source: "**Goal:** Ship\n\t- sub", state: "present", goals: []test054WantGoal{{ref: "GOAL-1", statement: "Ship"}}},
			{name: "case 11 heading terminates", definition: test054FieldMapping, source: "**Goal:** Ship\n   # Next", state: "present", goals: []test054WantGoal{{ref: "GOAL-1", statement: "Ship"}}},
			{name: "case 11 tab heading contributes", definition: test054FieldMapping, source: "**Goal:** Ship\n\t# tag", state: "present", goals: []test054WantGoal{{ref: "GOAL-1", statement: "Ship # tag", lineStart: 1, lineEnd: 2}}},
			{name: "case 12 section items", definition: test054SectionMapping, source: "## Goals\n- Alpha\n  more\n-\tBeta", state: "present", goals: []test054WantGoal{{ref: "GOAL-1", statement: "Alpha more", lineStart: 2, lineEnd: 3}, {ref: "GOAL-2", statement: "Beta", lineStart: 4, lineEnd: 4}}},
			{name: "case 13 nested marker terminates", definition: test054SectionMapping, source: "## Goals\n- Alpha\n  - nested\n    tail\n- Beta", state: "present", goals: []test054WantGoal{{ref: "GOAL-1", statement: "Alpha", lineStart: 2, lineEnd: 2}, {ref: "GOAL-2", statement: "Beta", lineStart: 5, lineEnd: 5}}},
			{name: "case 14 ordered terminates", definition: test054SectionMapping, source: "## Goals\n- Alpha\n1. ord\n  tail", state: "present", goals: []test054WantGoal{{ref: "GOAL-1", statement: "Alpha", lineStart: 2, lineEnd: 2}}},
			{name: "case 15 no items is empty", definition: test054SectionMapping, source: "## Goals\n\t- A\n-A\n-", state: "empty"},
			{name: "case 16 blank-completed item omitted", definition: test054SectionMapping, source: "## Goals\n- \n  Alpha  \n- \n\n  late", state: "present", goals: []test054WantGoal{{ref: "GOAL-1", statement: "Alpha  ", lineStart: 2, lineEnd: 3}}},
			{name: "case 17 explicit captures", definition: test054AnnotatedMapping, source: "## Goals\n- G-1 [ high ] Ship\n- G-2 [ ] Sail", state: "present", goals: []test054WantGoal{{ref: "G-1", statement: "Ship", priority: " high ", lineStart: 2, lineEnd: 2}, {ref: "G-2", statement: "Sail", lineStart: 3, lineEnd: 3}}},
			{name: "case 18 LF", definition: test054FieldMapping, source: "**Goal:** Ship\nquickly\n", state: "present", goals: []test054WantGoal{{ref: "GOAL-1", statement: "Ship quickly", lineStart: 1, lineEnd: 2}}},
			{name: "case 18 CRLF", definition: test054FieldMapping, source: "**Goal:** Ship\r\nquickly\r\n", state: "present", goals: []test054WantGoal{{ref: "GOAL-1", statement: "Ship quickly", lineStart: 1, lineEnd: 2}}},
			{name: "case 19 blank second occurrence is malformed", definition: test054FieldMapping, source: "**Goal:** A\n\n**Goal:**", state: "malformed"},
		} {
			t.Run(row.name, func(t *testing.T) {
				mapping := test054CompileMapping(t, row.definition)
				contract, encoded, err := parseMappedGoalContract(mapping, "spec", []byte(row.source))
				if state := test054State(contract, err); state != row.state {
					t.Fatalf("state = %q (err %v), want %q", state, err, row.state)
				}
				if err != nil {
					if contract.Goals != nil || encoded != nil {
						t.Fatalf("malformed parse returned goals %v or bytes %v", contract.Goals, encoded)
					}
					return
				}
				if encoded == nil {
					t.Fatal("successful parse returned no contract bytes")
				}
				test054CheckContract(t, "goals", contract, "spec", row.goals, row.nonGoals)
			})
		}
	})

	t.Run("ref ordinals and collisions", func(t *testing.T) {
		mapping := test054CompileMapping(t, test054RefMapping)
		t.Run("ordinals count explicitly referenced items", func(t *testing.T) {
			contract, _, err := parseMappedGoalContract(mapping, "spec", []byte("## Goals\n- [A1] Alpha\n- [] Beta"))
			if err != nil {
				t.Fatal(err)
			}
			test054CheckContract(t, "goals", contract, "spec", []test054WantGoal{{ref: "A1", statement: "Alpha", lineStart: 2, lineEnd: 2}, {ref: "GOAL-2", statement: "Beta", lineStart: 3, lineEnd: 3}}, nil)
		})
		t.Run("empty non-goal refs use NG ordinals", func(t *testing.T) {
			contract, _, err := parseMappedGoalContract(mapping, "spec", []byte("## Non-Goals\n- [] First\n- [] Second"))
			if err != nil {
				t.Fatal(err)
			}
			test054CheckContract(t, "non-goals", contract, "spec", nil, []test054WantGoal{{ref: "NG-1", statement: "First", lineStart: 2, lineEnd: 2}, {ref: "NG-2", statement: "Second", lineStart: 3, lineEnd: 3}})
		})
		t.Run("whitespace-only explicit ref retained", func(t *testing.T) {
			contract, _, err := parseMappedGoalContract(mapping, "spec", []byte("## Goals\n- [ ] Alpha"))
			if err != nil {
				t.Fatal(err)
			}
			if len(contract.Goals) != 1 || contract.Goals[0].Ref != " " {
				t.Fatalf("goals = %+v, want one goal whose ref is one space retained exactly", contract.Goals)
			}
		})
		t.Run("explicit duplicate refused", func(t *testing.T) {
			_, _, err := parseMappedGoalContract(mapping, "spec", []byte("## Goals\n- [X] Alpha\n- [X] Beta"))
			if err == nil || !strings.Contains(err.Error(), "duplicate mapped ref at line 3") {
				t.Fatalf("err = %v, want duplicate mapped ref at line 3", err)
			}
		})
		t.Run("explicit generated collision refused", func(t *testing.T) {
			_, _, err := parseMappedGoalContract(mapping, "spec", []byte("## Goals\n- [GOAL-2] Alpha\n- [] Beta"))
			if err == nil || !strings.Contains(err.Error(), "duplicate mapped ref at line 3") {
				t.Fatalf("err = %v, want duplicate mapped ref at line 3", err)
			}
		})
		t.Run("cross-collection collision refused", func(t *testing.T) {
			_, _, err := parseMappedGoalContract(mapping, "spec", []byte("## Goals\n- [X] Alpha\n\n## Non-Goals\n- [X] Beta"))
			if err == nil || !strings.Contains(err.Error(), "duplicate mapped ref at line 5") {
				t.Fatalf("err = %v, want duplicate mapped ref at line 5", err)
			}
		})
	})

	t.Run("canonical historical fixtures", func(t *testing.T) {
		designData, err := os.ReadFile("testdata/goal-mappings/superpowers-design.md")
		if err != nil {
			t.Fatal(err)
		}
		planData, err := os.ReadFile("testdata/goal-mappings/superpowers-plan.md")
		if err != nil {
			t.Fatal(err)
		}
		design, designBytes, err := parseMappedGoalContract(test054CompileMapping(t, test054DesignMapping), "spec", designData)
		if err != nil {
			t.Fatalf("design parse failed: %v", err)
		}
		plan, planBytes, err := parseMappedGoalContract(test054CompileMapping(t, test054PlanMapping), "plan", planData)
		if err != nil {
			t.Fatalf("plan parse failed: %v", err)
		}
		if len(design.Goals) != 10 || len(design.NonGoals) != 9 {
			t.Fatalf("design counts = %d goals, %d non-goals, want 10 and 9", len(design.Goals), len(design.NonGoals))
		}
		if len(plan.Goals) != 1 || len(plan.NonGoals) != 3 {
			t.Fatalf("plan counts = %d goals, %d non-goals, want 1 and 3", len(plan.Goals), len(plan.NonGoals))
		}
		for i, goal := range design.Goals {
			if goal.Ref != "GOAL-"+test054Decimal(i+1) || goal.Priority != "" || len(goal.SourceAnchors) != 1 || goal.SourceAnchors[0].SourceRef != "spec" {
				t.Fatalf("design goal %d = %+v", i, goal)
			}
		}
		for i, nonGoal := range design.NonGoals {
			if nonGoal.Ref != "NG-"+test054Decimal(i+1) || len(nonGoal.SourceAnchors) != 1 {
				t.Fatalf("design non-goal %d = %+v", i, nonGoal)
			}
		}
		if plan.Goals[0].Ref != "GOAL-1" || len(plan.Goals[0].SourceAnchors) != 1 || plan.Goals[0].SourceAnchors[0].LineStart != 3 || plan.Goals[0].SourceAnchors[0].LineEnd != 5 {
			t.Fatalf("plan goal = %+v", plan.Goals[0])
		}
		designGolden, err := os.ReadFile("testdata/goal-mappings/superpowers-design.goal-contract.golden.json")
		if err != nil || !bytes.Equal(designBytes, designGolden) {
			t.Fatalf("design contract bytes differ from the golden (err %v, got %s", err, designBytes)
		}
		planGolden, err := os.ReadFile("testdata/goal-mappings/superpowers-plan.goal-contract.golden.json")
		if err != nil || !bytes.Equal(planBytes, planGolden) {
			t.Fatalf("plan contract bytes differ from the golden (err %v, got %s", err, planBytes)
		}
	})

	t.Run("schema conformance", func(t *testing.T) {
		schema, err := jsonschema.NewCompiler().Compile("../../schemas/goal-contract-v1.schema.json")
		if err != nil {
			t.Fatal(err)
		}
		contract := Contract{"chorus-review.goal-contract.v1", []Goal{}, []Requirement{}, []Item{}, []Item{}, []Item{}}
		empty, err := json.Marshal(contract)
		if err != nil {
			t.Fatal(err)
		}
		for name, data := range map[string][]byte{
			"design golden": mustRead054(t, "testdata/goal-mappings/superpowers-design.goal-contract.golden.json"),
			"plan golden":   mustRead054(t, "testdata/goal-mappings/superpowers-plan.goal-contract.golden.json"),
			"empty":         empty,
		} {
			var value any
			if err := json.Unmarshal(data, &value); err != nil {
				t.Fatalf("%s is not valid JSON: %v", name, err)
			}
			if err := schema.Validate(value); err != nil {
				t.Fatalf("%s does not conform to goal-contract-v1: %v", name, err)
			}
		}
	})
}

func test054SameExtraction(a, b mappedExtraction) bool {
	if len(a.goals) != len(b.goals) || len(a.nonGoals) != len(b.nonGoals) {
		return false
	}
	sameCandidate := func(x, y mappedCandidate) bool {
		if x.initial != y.initial || x.ref != y.ref || x.hasRef != y.hasRef || x.priority != y.priority || x.hasPriority != y.hasPriority || x.lineStart != y.lineStart || x.lineEnd != y.lineEnd {
			return false
		}
		if len(x.fragments) != len(y.fragments) {
			return false
		}
		for i := range x.fragments {
			if x.fragments[i] != y.fragments[i] {
				return false
			}
		}
		return true
	}
	for i := range a.goals {
		if !sameCandidate(a.goals[i], b.goals[i]) {
			return false
		}
	}
	for i := range a.nonGoals {
		if !sameCandidate(a.nonGoals[i], b.nonGoals[i]) {
			return false
		}
	}
	return true
}

// test054WantGoal is one expected canonical goal or non-goal. A zero
// lineStart means only the anchor count and source ref are checked.
type test054WantGoal struct {
	ref       string
	statement string
	priority  string
	lineStart int
	lineEnd   int
}

// test054State classifies one mapped parse into the observable result
// states: malformed for any parse failure, empty when no goal was admitted,
// present otherwise.
func test054State(contract Contract, err error) string {
	if err != nil {
		return "malformed"
	}
	if len(contract.Goals) == 0 {
		return "empty"
	}
	return "present"
}

func test054CheckContract(t *testing.T, label string, contract Contract, sourceRef string, goals, nonGoals []test054WantGoal) {
	t.Helper()
	if len(contract.Goals) != len(goals) {
		t.Fatalf("%s: %d goals, want %d", label, len(contract.Goals), len(goals))
	}
	if len(contract.NonGoals) != len(nonGoals) {
		t.Fatalf("%s: %d non-goals, want %d", label, len(contract.NonGoals), len(nonGoals))
	}
	if contract.Requirements == nil || len(contract.Requirements) != 0 || contract.SuccessCriteria == nil || len(contract.SuccessCriteria) != 0 || contract.PresentedContext == nil || len(contract.PresentedContext) != 0 {
		t.Fatalf("%s: unmapped collections are not non-nil empty arrays: %+v", label, contract)
	}
	if contract.ContractSchema != "chorus-review.goal-contract.v1" {
		t.Fatalf("%s: schema = %q", label, contract.ContractSchema)
	}
	check := func(label string, items []test054WantGoal, refs []string, statements []string, priorities []string, anchors [][]Anchor) {
		for i, want := range items {
			if refs[i] != want.ref {
				t.Errorf("%s item %d ref = %q, want %q", label, i, refs[i], want.ref)
			}
			if want.statement != "" && statements[i] != want.statement {
				t.Errorf("%s item %d statement = %q, want %q", label, i, statements[i], want.statement)
			}
			if priorities[i] != want.priority {
				t.Errorf("%s item %d priority = %q, want %q", label, i, priorities[i], want.priority)
			}
			if len(anchors[i]) != 1 {
				t.Fatalf("%s item %d has %d anchors, want exactly 1", label, i, len(anchors[i]))
			}
			if anchors[i][0].SourceRef != sourceRef {
				t.Errorf("%s item %d anchor source = %q, want %q", label, i, anchors[i][0].SourceRef, sourceRef)
			}
			if want.lineStart != 0 && (anchors[i][0].LineStart != want.lineStart || anchors[i][0].LineEnd != want.lineEnd) {
				t.Errorf("%s item %d anchor range = %d-%d, want %d-%d", label, i, anchors[i][0].LineStart, anchors[i][0].LineEnd, want.lineStart, want.lineEnd)
			}
		}
	}
	goalRefs := make([]string, len(contract.Goals))
	goalStatements := make([]string, len(contract.Goals))
	goalPriorities := make([]string, len(contract.Goals))
	goalAnchors := make([][]Anchor, len(contract.Goals))
	for i, goal := range contract.Goals {
		goalRefs[i], goalStatements[i], goalPriorities[i], goalAnchors[i] = goal.Ref, goal.Statement, goal.Priority, goal.SourceAnchors
	}
	nonGoalRefs := make([]string, len(contract.NonGoals))
	nonGoalStatements := make([]string, len(contract.NonGoals))
	nonGoalPriorities := make([]string, len(contract.NonGoals))
	nonGoalAnchors := make([][]Anchor, len(contract.NonGoals))
	for i, nonGoal := range contract.NonGoals {
		nonGoalRefs[i], nonGoalStatements[i], nonGoalAnchors[i] = nonGoal.Ref, nonGoal.Statement, nonGoal.SourceAnchors
	}
	// Items carry no priority field; the zero priorities assert canonical
	// omission without a second struct shape.
	check("goals", goals, goalRefs, goalStatements, goalPriorities, goalAnchors)
	check("non-goals", nonGoals, nonGoalRefs, nonGoalStatements, nonGoalPriorities, nonGoalAnchors)
}

func test054Decimal(value int) string {
	return strconv.Itoa(value)
}

func mustRead054(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func Test054MappingEncodingParity(t *testing.T) {
	designData := mustRead054(t, "testdata/goal-mappings/superpowers-design.md")
	planData := mustRead054(t, "testdata/goal-mappings/superpowers-plan.md")
	stress := "## Goals\n- [] quote \"x\" and backslash \\\n- [] control \x01\x02 and DEL \x7f\n- [] html <b>&amp;</b> and \u2028\u2029\n- [] bytes \xff\xfe and héllo → 世界\n- [ ] whitespace ref\n- [] join me\n  second part\n\n## Non-Goals\n- [] one\n- [two] two\n"
	for _, row := range []struct {
		name       string
		definition string
		sourceRef  string
		data       []byte
	}{
		{"design fixture", test054DesignMapping, "spec", designData},
		{"plan fixture", test054PlanMapping, "plan", planData},
		{"escaping stress", test054RefMapping, "spec", []byte(stress)},
	} {
		t.Run(row.name, func(t *testing.T) {
			mapping := test054CompileMapping(t, row.definition)
			extraction, err := parseMappedGoalContractGrammar(mapping, row.data)
			if err != nil {
				t.Fatal(err)
			}
			builder, err := newMappedContractBuilder(row.sourceRef)
			if err != nil {
				t.Fatal(err)
			}
			admit := func(candidates []mappedCandidate, nonGoal bool) {
				for i, candidate := range candidates {
					if err := builder.admitMappedItem(candidate, nonGoal); err != nil {
						t.Fatalf("admission of item %d failed: %v", i, err)
					}
					encoded, err := json.Marshal(builder.contract)
					if err != nil {
						t.Fatal(err)
					}
					if len(encoded) != builder.total {
						t.Fatalf("prefix invariant broken at item %d: T = %d, ordinary encoding of the admitted prefix = %d", i, builder.total, len(encoded))
					}
					counted, ok := countContract(builder.contract)
					if !ok || counted != builder.total {
						t.Fatalf("prefix recount at item %d = %d (ok %v), T = %d", i, counted, ok, builder.total)
					}
				}
			}
			admit(extraction.goals, false)
			admit(extraction.nonGoals, true)
			contract, encoded, err := parseMappedGoalContract(mapping, row.sourceRef, row.data)
			if err != nil {
				t.Fatal(err)
			}
			if len(encoded) != builder.total {
				t.Fatalf("final encoded = %d bytes, T = %d", len(encoded), builder.total)
			}
			if !reflect.DeepEqual(contract, builder.contract) {
				t.Fatal("final contract differs from the admitted prefix")
			}
		})
	}
}

func Test054MappingConstructionBounds(t *testing.T) {
	t.Run("512 items admitted", func(t *testing.T) {
		mapping := test054CompileMapping(t, test054SectionMapping)
		source := "## Goals\n" + strings.Repeat("- item\n", 512)
		contract, encoded, err := parseMappedGoalContract(mapping, "spec", []byte(source))
		if err != nil {
			t.Fatalf("512 items refused: %v", err)
		}
		if len(contract.Goals) != 512 {
			t.Fatalf("%d goals, want 512", len(contract.Goals))
		}
		if encoded == nil {
			t.Fatal("no contract bytes")
		}
	})
	t.Run("513th item refused", func(t *testing.T) {
		mapping := test054CompileMapping(t, test054SectionMapping)
		source := "## Goals\n" + strings.Repeat("- item\n", 513)
		contract, encoded, err := parseMappedGoalContract(mapping, "spec", []byte(source))
		if err == nil || !strings.Contains(err.Error(), "512-item ceiling at line 514") {
			t.Fatalf("err = %v, want the 512-item ceiling refusal at line 514", err)
		}
		if contract.Goals != nil || encoded != nil {
			t.Fatalf("refused parse returned contract %v or bytes %v", contract.Goals, encoded)
		}
	})
	t.Run("combined collections share the item ceiling", func(t *testing.T) {
		mapping := test054CompileMapping(t, test054DesignMapping)
		source := "## Goals\n" + strings.Repeat("- item\n", 256) + "## Non-Goals\n" + strings.Repeat("- item\n", 257)
		_, _, err := parseMappedGoalContract(mapping, "spec", []byte(source))
		if err == nil || !strings.Contains(err.Error(), "512-item ceiling at line 515") {
			t.Fatalf("err = %v, want the 512-item ceiling refusal at line 515", err)
		}
	})
	t.Run("exact canonical budget boundary", func(t *testing.T) {
		mapping := test054CompileMapping(t, test054FieldMapping)
		builder, err := newMappedContractBuilder("spec")
		if err != nil {
			t.Fatal(err)
		}
		oneChar, ok := countGoal(Goal{Ref: "GOAL-1", Statement: "a", SourceAnchors: []Anchor{{SourceRef: "spec", LineStart: 1, LineEnd: 1}}})
		if !ok {
			t.Fatal("countGoal failed")
		}
		length := maxMappedContractJSONBytes - builder.total - oneChar + 1
		source := "**Goal:** " + strings.Repeat("a", length)
		contract, encoded, err := parseMappedGoalContract(mapping, "spec", []byte(source))
		if err != nil {
			t.Fatalf("exact-budget contract refused: %v", err)
		}
		if len(contract.Goals) != 1 || contract.Goals[0].Statement != strings.Repeat("a", length) {
			t.Fatalf("goal = %+v", contract.Goals)
		}
		if len(encoded) != maxMappedContractJSONBytes {
			t.Fatalf("encoded = %d bytes, want exactly %d", len(encoded), maxMappedContractJSONBytes)
		}
		_, _, err = parseMappedGoalContract(mapping, "spec", []byte("**Goal:** "+strings.Repeat("a", length+1)))
		if err == nil || !strings.Contains(err.Error(), "canonical JSON ceiling at line 1") {
			t.Fatalf("err = %v, want the canonical JSON ceiling refusal at line 1", err)
		}
	})
}

func Test054MappingDeterminism(t *testing.T) {
	designData := mustRead054(t, "testdata/goal-mappings/superpowers-design.md")
	planData := mustRead054(t, "testdata/goal-mappings/superpowers-plan.md")
	refSource := []byte("## Goals\n- [A1] Alpha\n- [] Beta\n\n## Non-Goals\n- [] Gamma")
	for _, row := range []struct {
		name       string
		definition string
		sourceRef  string
		data       []byte
	}{
		{"design fixture", test054DesignMapping, "spec", designData},
		{"plan fixture", test054PlanMapping, "plan", planData},
		{"mixed refs", test054RefMapping, "spec", refSource},
	} {
		t.Run(row.name, func(t *testing.T) {
			mapping := test054CompileMapping(t, row.definition)
			first, firstBytes, err := parseMappedGoalContract(mapping, row.sourceRef, row.data)
			if err != nil {
				t.Fatal(err)
			}
			second, secondBytes, err := parseMappedGoalContract(mapping, row.sourceRef, row.data)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(firstBytes, secondBytes) {
				t.Error("repeated parse produced different contract bytes")
			}
			if !reflect.DeepEqual(first, second) {
				t.Error("repeated parse produced different contracts")
			}
		})
	}
	t.Run("LF and CRLF fixtures produce identical canonical bytes", func(t *testing.T) {
		data := mustRead054(t, "testdata/goal-mappings/superpowers-design.md")
		mapping := test054CompileMapping(t, test054DesignMapping)
		_, lfBytes, err := parseMappedGoalContract(mapping, "spec", data)
		if err != nil {
			t.Fatal(err)
		}
		_, crlfBytes, err := parseMappedGoalContract(mapping, "spec", []byte(strings.ReplaceAll(string(data), "\n", "\r\n")))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(lfBytes, crlfBytes) {
			t.Error("LF and CRLF fixtures produced different contract bytes")
		}
	})
}

// Test054CapturedSourceOnly owns the captured-source-only ingress of the
// mapped lane at the policy boundary (T007). Evaluation consumes only the
// materialized captured source bytes: a live file at the captured configured
// path may change or disappear without changing the result, no later source
// reopen occurs, invalid UTF-8 is refused at the initial mapped ingress, and
// the result carries the exact admitted canonical bytes.
func Test054CapturedSourceOnly(t *testing.T) {
	mapping := test054CompileMapping(t, test054DesignMapping)
	design := mustRead054(t, "testdata/goal-mappings/superpowers-design.md")
	golden := mustRead054(t, "testdata/goal-mappings/superpowers-design.goal-contract.golden.json")
	binding := &catalog.SupportBinding{Type: "superpowers-design", SourceRef: "spec"}

	path := filepath.Join(t.TempDir(), "design.md")
	if err := os.WriteFile(path, design, 0o644); err != nil {
		t.Fatal(err)
	}
	captured := []catalog.MaterializedSource{{SourceRef: "spec", SelectionKind: "file", ConfiguredPath: path, Content: design}}

	// The live file at the captured path changes after capture. Evaluation
	// must use only the captured bytes: the contract still reflects the
	// captured fixture, and the result bytes are exactly the golden
	// canonical bytes, exposing any live re-read or reinterpretation.
	replacement := []byte("# Changed after capture\n\n## Goals\n- Live replacement goal that was never captured.\n")
	if err := os.WriteFile(path, replacement, 0o644); err != nil {
		t.Fatal(err)
	}
	evaluation := EvaluatePolicies("required", "optional", binding, nil, captured, &mapping)
	goal := evaluation.GoalContract
	if goal.State != "present" || goal.Contract == nil || len(goal.Contract.Goals) != 10 {
		t.Fatalf("state=%s contract=%v goals=%d", goal.State, goal.Contract, len(goal.Contract.Goals))
	}
	if !bytes.Equal(goal.ContractBytes, golden) {
		t.Fatalf("captured-source result bytes differ from golden: %d vs %d bytes", len(goal.ContractBytes), len(golden))
	}
	if evaluation.BlocksDispatch() {
		t.Fatal("present mapped goal must not block dispatch")
	}
	if goal.ContractBytes == nil || len(goal.ContractBytes) == 0 {
		t.Fatal("mapped present result must carry exact canonical bytes")
	}

	// Removing the live file entirely must not change the outcome: no
	// later source reopen occurs.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	after := EvaluatePolicies("required", "optional", binding, nil, captured, &mapping)
	if after.GoalContract.State != "present" || !bytes.Equal(after.GoalContract.ContractBytes, golden) {
		t.Fatalf("removal changed the result: state=%s bytes=%d", after.GoalContract.State, len(after.GoalContract.ContractBytes))
	}

	// A captured source with no backing file at all evaluates identically;
	// the source record itself is the only input.
	fileless := EvaluatePolicies("required", "optional", binding, nil, []catalog.MaterializedSource{{SourceRef: "spec", Content: design}}, &mapping)
	if fileless.GoalContract.State != "present" || !bytes.Equal(fileless.GoalContract.ContractBytes, golden) {
		t.Fatalf("fileless evaluation differs: state=%s bytes=%d", fileless.GoalContract.State, len(fileless.GoalContract.ContractBytes))
	}

	// The result bytes are exactly parseMappedGoalContract's admitted
	// output; re-admitting the same captured bytes reproduces them.
	contract, encoded, err := parseMappedGoalContract(mapping, "spec", design)
	if err != nil || !bytes.Equal(encoded, golden) {
		t.Fatalf("parseMappedGoalContract differs from result bytes: err=%v", err)
	}
	if !reflect.DeepEqual(contract, *goal.Contract) {
		t.Fatal("evaluated contract differs from direct parse of the same captured bytes")
	}

	// Invalid UTF-8 at the initial mapped ingress is a bounded decode
	// refusal with no contract on the blocking path.
	invalid := EvaluatePolicies("required", "optional", binding, nil,
		[]catalog.MaterializedSource{{SourceRef: "spec", Content: []byte("## Goals\n- before \xff\xfe after\n")}}, &mapping)
	if invalid.GoalContract.State != "malformed" || !invalid.BlocksDispatch() {
		t.Fatalf("invalid UTF-8: state=%s blocks=%v", invalid.GoalContract.State, invalid.BlocksDispatch())
	}
	if invalid.GoalContract.Contract != nil || invalid.GoalContract.ContractBytes != nil {
		t.Fatal("blocking decode refusal must carry no contract")
	}
	if len(invalid.GoalContract.Diagnostics) != 1 {
		t.Fatalf("diagnostics=%+v", invalid.GoalContract.Diagnostics)
	}
	test054CheckMappedDiagnostic(t, invalid.GoalContract.Diagnostics[0], "decode", "decode_failed", "superpowers-design")
}

// Test054MappedPolicyMatrix owns the mapped lane's policy outcomes (T007):
// present, empty, absent, unavailable, unrequested, and the malformed decode,
// grammar, construction, and adapter refusals under required and optional
// policies, with either-policy malformed blocking and no contract on any
// blocking path.
func Test054MappedPolicyMatrix(t *testing.T) {
	designMapping := test054CompileMapping(t, test054DesignMapping)
	fieldMapping := test054CompileMapping(t, test054FieldMapping)
	design := mustRead054(t, "testdata/goal-mappings/superpowers-design.md")
	designBinding := &catalog.SupportBinding{Type: "superpowers-design", SourceRef: "spec"}
	fieldBinding := &catalog.SupportBinding{Type: "test-field", SourceRef: "spec"}
	blank := []catalog.MaterializedSource{{SourceRef: "spec", Content: []byte("# Nothing here\n")}}
	grammarRefused := []catalog.MaterializedSource{{SourceRef: "spec", Content: []byte("**Goal:** Ship\n\n**Goal:**\n")}}
	refMapping := test054CompileMapping(t, test054RefMapping)
	refBinding := &catalog.SupportBinding{Type: "test-refs", SourceRef: "spec"}
	duplicateRefs := []catalog.MaterializedSource{{SourceRef: "spec", Content: []byte("## Goals\n- [R1] First\n- [R1] Second\n")}}
	cells := []struct {
		name        string
		requirement string
		binding     *catalog.SupportBinding
		mapping     *catalog.CompiledGoalMappingV1
		sources     []catalog.MaterializedSource
		wantState   string
		wantBlock   bool
		wantPhase   string
		wantCode    string
		// mappedDiagnostic selects the mapping-local identity-leading
		// form; the shared baseline diagnostics keep their own message.
		mappedDiagnostic bool
		wantContract     bool
		wantBytes        bool
	}{
		{name: "required present", requirement: "required", binding: designBinding, mapping: &designMapping, sources: []catalog.MaterializedSource{{SourceRef: "spec", Content: design}}, wantState: "present", wantContract: true, wantBytes: true},
		{name: "optional present", requirement: "optional", binding: designBinding, mapping: &designMapping, sources: []catalog.MaterializedSource{{SourceRef: "spec", Content: design}}, wantState: "present", wantContract: true, wantBytes: true},
		{name: "required empty", requirement: "required", binding: designBinding, mapping: &designMapping, sources: blank, wantState: "empty", wantBlock: true, wantContract: true, wantBytes: true},
		{name: "optional empty", requirement: "optional", binding: designBinding, mapping: &designMapping, sources: blank, wantState: "empty", wantContract: true, wantBytes: true},
		{name: "required unavailable", requirement: "required", binding: designBinding, mapping: &designMapping, sources: []catalog.MaterializedSource{{SourceRef: "spec", UnavailableError: "missing"}}, wantState: "absent", wantBlock: true, wantPhase: "read", wantCode: "source_unavailable"},
		{name: "optional unavailable", requirement: "optional", binding: designBinding, mapping: &designMapping, sources: []catalog.MaterializedSource{{SourceRef: "spec", UnavailableError: "missing"}}, wantState: "absent", wantPhase: "read", wantCode: "source_unavailable"},
		{name: "required unselected", requirement: "required", binding: nil, mapping: &designMapping, sources: nil, wantState: "absent", wantBlock: true, wantPhase: "selection", wantCode: "source_not_selected"},
		{name: "optional unrequested", requirement: "optional", binding: nil, mapping: &designMapping, sources: nil, wantState: "unrequested"},
		{name: "required malformed grammar", requirement: "required", binding: fieldBinding, mapping: &fieldMapping, sources: grammarRefused, wantState: "malformed", wantBlock: true, wantPhase: "source_parse", wantCode: "source_parse_failed", mappedDiagnostic: true},
		{name: "optional malformed grammar", requirement: "optional", binding: fieldBinding, mapping: &fieldMapping, sources: grammarRefused, wantState: "malformed", wantBlock: true, wantPhase: "source_parse", wantCode: "source_parse_failed", mappedDiagnostic: true},
		{name: "required malformed construction", requirement: "required", binding: refBinding, mapping: &refMapping, sources: duplicateRefs, wantState: "malformed", wantBlock: true, wantPhase: "contract", wantCode: "contract_parse_failed", mappedDiagnostic: true},
		{name: "required malformed decode", requirement: "required", binding: designBinding, mapping: &designMapping, sources: []catalog.MaterializedSource{{SourceRef: "spec", Content: []byte("## Goals\n- \xff\n")}}, wantState: "malformed", wantBlock: true, wantPhase: "decode", wantCode: "decode_failed", mappedDiagnostic: true},
		{name: "mapped identity without admitted mapping", requirement: "required", binding: &catalog.SupportBinding{Type: "unregistered", SourceRef: "spec"}, mapping: nil, sources: []catalog.MaterializedSource{{SourceRef: "spec", Content: design}}, wantState: "malformed", wantBlock: true, wantPhase: "adapter", wantCode: "adapter_rejected"},
		{name: "built-in ignores supplied mapping", requirement: "required", binding: &catalog.SupportBinding{Type: catalog.GoalAdapterBuiltIn, SourceRef: "spec"}, mapping: &designMapping, sources: []catalog.MaterializedSource{{SourceRef: "spec", Content: []byte("# Feature\n\n### User Story 1 - Ship it\n")}}, wantState: "present", wantContract: true},
	}
	for _, cell := range cells {
		t.Run(cell.name, func(t *testing.T) {
			evaluation := EvaluatePolicies(cell.requirement, "optional", cell.binding, nil, cell.sources, cell.mapping)
			got := evaluation.GoalContract
			if got.State != cell.wantState {
				t.Fatalf("state=%s want %s", got.State, cell.wantState)
			}
			if evaluation.BlocksDispatch() != cell.wantBlock {
				t.Fatalf("blocks=%v want %v", evaluation.BlocksDispatch(), cell.wantBlock)
			}
			if got.Requirement != cell.requirement {
				t.Fatalf("requirement=%s want %s", got.Requirement, cell.requirement)
			}
			if cell.wantContract && got.Contract == nil {
				t.Fatal("missing admitted contract")
			}
			if !cell.wantContract && got.Contract != nil {
				t.Fatalf("unexpected contract: %+v", got.Contract)
			}
			if cell.wantBytes && got.ContractBytes == nil {
				t.Fatal("missing exact canonical bytes")
			}
			if !cell.wantBytes && got.ContractBytes != nil {
				t.Fatalf("unexpected canonical bytes: %d bytes", len(got.ContractBytes))
			}
			if cell.wantPhase != "" {
				if len(got.Diagnostics) != 1 {
					t.Fatalf("diagnostics=%+v", got.Diagnostics)
				}
				if cell.mappedDiagnostic {
					test054CheckMappedDiagnostic(t, got.Diagnostics[0], cell.wantPhase, cell.wantCode, cell.binding.Type)
				} else if got.Diagnostics[0].Phase != cell.wantPhase || got.Diagnostics[0].Code != cell.wantCode {
					t.Fatalf("diagnostic=%+v want %s/%s", got.Diagnostics[0], cell.wantPhase, cell.wantCode)
				}
			} else if len(got.Diagnostics) != 0 {
				t.Fatalf("unexpected diagnostics=%+v", got.Diagnostics)
			}
			if cell.binding != nil {
				if got.Selection == nil || got.Selection.Type != cell.binding.Type || got.Selection.SourceRef != cell.binding.SourceRef || got.Selection.AdapterVersion != 1 {
					t.Fatalf("selection=%+v want identity %s/%s", got.Selection, cell.binding.Type, cell.binding.SourceRef)
				}
			}
		})
	}
}

// test054CheckMappedDiagnostic asserts one bounded mapping-local diagnostic:
// exact phase/code, at most 512 valid UTF-8 bytes, complete adapter identity
// first.
func test054CheckMappedDiagnostic(t *testing.T, got Diagnostic, phase, code, adapterID string) {
	t.Helper()
	if got.Phase != phase || got.Code != code {
		t.Fatalf("diagnostic=%+v want %s/%s", got, phase, code)
	}
	if len(got.Message) > catalog.MaxGoalMappingDiagnosticBytes {
		t.Fatalf("message over ceiling: %d bytes", len(got.Message))
	}
	if !utf8.ValidString(got.Message) {
		t.Fatalf("message is not valid UTF-8: %q", got.Message)
	}
	if !strings.HasPrefix(got.Message, adapterID) {
		t.Fatalf("message %q does not lead with the complete adapter identity %q", got.Message, adapterID)
	}
}
