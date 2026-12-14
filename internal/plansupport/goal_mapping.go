// Mapped goal-contract interpretation. This file owns the B2 grammar and
// capture stage and the exact-counting canonical construction stage: one
// forward source-line traversal with both compiled rule states, exact
// untrimmed fragment capture, inclusive source ranges, grammar and
// cardinality failures, then admission of each candidate against the fixed
// item and canonical JSON ceilings with complete-envelope counting, the one
// final ordinary marshal, and the owned immutable contract bytes. Only the
// compiled data-only rules from catalog are consumed here; no definition
// file is read and no source is reinterpreted later.

package plansupport

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/wikey/chorus-review/internal/catalog"
)

// mappedGrammarError is one grammar or cardinality failure at a specific
// one-based source line. The line travels with the failure so later
// diagnostics can name it without re-reading the source.
type mappedGrammarError struct {
	line    int
	message string
}

func (e *mappedGrammarError) Error() string {
	return fmt.Sprintf("%s at line %d", e.message, e.line)
}

// mappedCandidate is one grammar-stage extraction candidate: the exact
// untrimmed initial statement capture, the contributing continuation lines
// with their original bytes, the initial ref and priority captures, and the
// inclusive one-based source range from the initial match line through the
// last contributing line. Ref and priority come only from the initial line
// and are never altered here.
type mappedCandidate struct {
	initial     string
	fragments   []string
	ref         string
	hasRef      bool
	priority    string
	hasPriority bool
	lineStart   int
	lineEnd     int
}

// mappedExtraction is the grammar-stage capture result for both collections,
// in document order.
type mappedExtraction struct {
	goals    []mappedCandidate
	nonGoals []mappedCandidate
}

// isBlank reports whether a retained line is empty or entirely ASCII space
// and tab. CR, VT, FF, NBSP, and every other Unicode space or control are
// nonblank content; this predicate classifies lines without rewriting the
// values it classifies.
func isBlank(line string) bool {
	for i := 0; i < len(line); i++ {
		if line[i] != ' ' && line[i] != '\t' {
			return false
		}
	}
	return true
}

// isListMarker reports whether a line is a list marker at any indentation:
// the meaning of `^[ \t]*(?:[-*+]|[0-9]+[.)])(?:[ \t]|$)` as one byte scan.
// Indentation may be spaces or tabs; ordered markers are one or more ASCII
// digits followed by `.` or `)`; the separator is a space, a tab, or the end
// of the line. `---`, `***`, `-x`, `*em*`, `**Goal:**`, and `1.5x` are not
// markers.
func isListMarker(line string) bool {
	i := 0
	for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
		i++
	}
	if i >= len(line) {
		return false
	}
	if line[i] == '-' || line[i] == '*' || line[i] == '+' {
		i++
	} else {
		digits := 0
		for i < len(line) && line[i] >= '0' && line[i] <= '9' {
			i++
			digits++
		}
		if digits == 0 || i >= len(line) || (line[i] != '.' && line[i] != ')') {
			return false
		}
		i++
	}
	return i >= len(line) || line[i] == ' ' || line[i] == '\t'
}

// isSectionItemStart reports whether a line starts an extracted section
// item: a column-zero `-`, `*`, or `+` followed by a space or tab. This is
// narrower than the marker predicate: ordered, indented, and separator-less
// markers are not extracted.
func isSectionItemStart(line string) bool {
	if len(line) == 0 || (line[0] != '-' && line[0] != '*' && line[0] != '+') {
		return false
	}
	return len(line) > 1 && (line[1] == ' ' || line[1] == '\t')
}

// joinStatement joins one completed statement: a nonblank initial capture is
// kept byte-for-byte, a blank initial capture is dropped, each contributing
// fragment's leading space/tab run is removed while all its trailing
// whitespace is kept, and the retained fragments are joined with exactly
// one space, once at completion. There is no other trimming, no punctuation
// or backtick rewriting, and no growing-prefix concatenation.
func joinStatement(initial string, fragments []string) string {
	parts := make([]string, 0, len(fragments)+1)
	if !isBlank(initial) {
		parts = append(parts, initial)
	}
	for _, fragment := range fragments {
		parts = append(parts, strings.TrimLeft(fragment, " \t"))
	}
	return strings.Join(parts, " ")
}

// mappedLine is one retained source line with its original one-based
// position.
type mappedLine struct {
	text string
	num  int
}

// splitMappedLines splits source bytes on LF, removing exactly one CR
// immediately before each LF. An unterminated final segment is a line, and
// a CR elsewhere is content. One-based positions are retained and no other
// normalization happens.
func splitMappedLines(data []byte) []mappedLine {
	lines := make([]mappedLine, 0, 64)
	start, num := 0, 1
	for i := 0; i < len(data); i++ {
		if data[i] != '\n' {
			continue
		}
		end := i
		if end > start && data[end-1] == '\r' {
			end--
		}
		lines = append(lines, mappedLine{text: string(data[start:end]), num: num})
		num++
		start = i + 1
	}
	if start < len(data) {
		lines = append(lines, mappedLine{text: string(data[start:]), num: num})
	}
	return lines
}

// headingLevel classifies one line as a Markdown heading: zero to three
// leading spaces, then one to six `#` characters, then a space, a tab, or
// the end of the line. A tab before the `#` is content, not a permitted
// leading space, so such a line is not a heading.
func headingLevel(line string) (int, bool) {
	i := 0
	for i < len(line) && line[i] == ' ' {
		i++
	}
	if i > 3 || i >= len(line) || line[i] != '#' {
		return 0, false
	}
	level := 0
	for i < len(line) && line[i] == '#' {
		level++
		i++
	}
	if level > 6 {
		return 0, false
	}
	if i < len(line) && line[i] != ' ' && line[i] != '\t' {
		return 0, false
	}
	return level, true
}

// fenceOpen reports whether a line opens a fenced block: at most three
// leading spaces, then at least three backticks or tildes. A tab before the
// delimiter is content, not a permitted leading space.
func fenceOpen(line string) (delimiter byte, width int, opens bool) {
	i := 0
	for i < len(line) && line[i] == ' ' {
		i++
	}
	if i > 3 || i >= len(line) || (line[i] != '`' && line[i] != '~') {
		return 0, 0, false
	}
	delimiter = line[i]
	for i < len(line) && line[i] == delimiter {
		width++
		i++
	}
	if width < 3 {
		return 0, 0, false
	}
	return delimiter, width, true
}

// fenceClose reports whether a line closes an open fence of the given
// delimiter and opening width: at most three leading spaces, at least the
// opening width of the same delimiter, and only trailing whitespace after
// it.
func fenceClose(line string, delimiter byte, width int) bool {
	i := 0
	for i < len(line) && line[i] == ' ' {
		i++
	}
	if i > 3 {
		return false
	}
	run := 0
	for i < len(line) && line[i] == delimiter {
		run++
		i++
	}
	if run < width {
		return false
	}
	for i < len(line) {
		if line[i] != ' ' && line[i] != '\t' {
			return false
		}
		i++
	}
	return true
}

// mappedRuleMatch is one line's cached named-capture indices from a rule's
// compiled pattern, held as extracted values. It is computed once per line
// and reused by candidate construction so continuation and cardinality
// checks never rematch the line.
type mappedRuleMatch struct {
	statement   string
	ref         string
	hasRef      bool
	priority    string
	hasPriority bool
}

// mappedRuleState carries one rule's traversal state. A field rule counts
// occurrences across every visible non-structural line and accumulates one
// continuation; a section rule accumulates items inside every instance of
// its configured section. A terminated continuation never reopens: the
// active candidate is finished, and later lines contribute nothing until a
// new match or item start appears.
type mappedRuleState struct {
	rule       catalog.CompiledGoalMappingRuleV1
	section    bool
	inside     bool
	current    *mappedCandidate
	occurred   int
	candidates *[]mappedCandidate
}

func newMappedRuleState(rule catalog.CompiledGoalMappingRuleV1, candidates *[]mappedCandidate) *mappedRuleState {
	return &mappedRuleState{rule: rule, section: rule.Selector == catalog.GoalMappingSelectorSectionItems, candidates: candidates}
}

// match computes and caches one line's applicable match. Field rules test
// every visible non-structural line for occurrence counting; section rules
// test only item starts inside a selected section. The compiled pattern is
// absolutely anchored to complete candidate lines by admission.
func (s *mappedRuleState) match(line mappedLine) *mappedRuleMatch {
	if s.rule.Pattern == nil {
		return nil
	}
	if s.section {
		if !s.inside || !isSectionItemStart(line.text) {
			return nil
		}
	}
	indices := s.rule.Pattern.FindStringSubmatchIndex(line.text)
	if indices == nil {
		return nil
	}
	capture := func(name string) (string, bool) {
		index := s.rule.Pattern.SubexpIndex(name)
		if index < 0 || len(indices) < 2*index+2 {
			return "", false
		}
		lo, hi := indices[2*index], indices[2*index+1]
		if lo < 0 || hi < 0 {
			return "", false
		}
		return line.text[lo:hi], true
	}
	m := &mappedRuleMatch{}
	m.statement, _ = capture("statement")
	if s.rule.CapturesRef {
		m.ref, m.hasRef = capture("ref")
	}
	if s.rule.CapturesPriority {
		m.priority, m.hasPriority = capture("priority")
	}
	return m
}

// finishItem completes the active candidate. Blank completion — a blank
// initial capture and no contributing fragments — emits neither an item nor
// an anchor.
func (s *mappedRuleState) finishItem() {
	if s.current == nil {
		return
	}
	candidate := *s.current
	s.current = nil
	if isBlank(candidate.initial) && len(candidate.fragments) == 0 {
		return
	}
	*s.candidates = append(*s.candidates, candidate)
}

// heading applies one structural heading. Any heading terminates an active
// field continuation. For section rules, a level-one or level-two heading
// ends the selected section, a deeper heading terminates the current item
// but stays inside, and a level-two heading that matches the configured
// heading after outer-whitespace trimming starts a new section instance, so
// repeated sections accumulate in document order.
func (s *mappedRuleState) heading(line mappedLine, level int) {
	if !s.section {
		s.finishItem()
		return
	}
	if level <= 2 {
		s.finishItem()
		s.inside = level == 2 && strings.TrimSpace(line.text) == s.rule.Heading
		return
	}
	s.finishItem()
}

// line applies one visible non-structural line to the rule. A section item
// start inside a selected section must match the rule or the support is
// malformed. Only indented, nonblank lines that are not a list marker, a
// heading, or a fence opener contribute; blank lines, any heading, fences,
// any-depth list markers, and unindented non-item text terminate
// continuation. After termination, indented lines are ignored until the
// next item start. A field rule counts every matching visible line: a
// second occurrence is malformed even if its capture is blank.
func (s *mappedRuleState) line(line mappedLine, match *mappedRuleMatch) error {
	if s.section {
		if s.inside && isSectionItemStart(line.text) {
			if match == nil {
				return &mappedGrammarError{line: line.num, message: "section item start does not match the configured rule"}
			}
			s.finishItem()
			s.current = &mappedCandidate{initial: match.statement, ref: match.ref, hasRef: match.hasRef, priority: match.priority, hasPriority: match.hasPriority, lineStart: line.num, lineEnd: line.num}
			return nil
		}
		if s.current != nil {
			if isBlank(line.text) || isListMarker(line.text) {
				s.finishItem()
			} else if line.text[0] == ' ' || line.text[0] == '\t' {
				s.current.fragments = append(s.current.fragments, line.text)
				s.current.lineEnd = line.num
			} else {
				s.finishItem()
			}
		}
		return nil
	}
	if match != nil {
		s.occurred++
		if s.occurred > 1 {
			return &mappedGrammarError{line: line.num, message: "second field occurrence is malformed"}
		}
		s.finishItem()
		s.current = &mappedCandidate{initial: match.statement, ref: match.ref, hasRef: match.hasRef, priority: match.priority, hasPriority: match.hasPriority, lineStart: line.num, lineEnd: line.num}
		return nil
	}
	if s.current != nil {
		if isBlank(line.text) || isListMarker(line.text) {
			s.finishItem()
		} else {
			s.current.fragments = append(s.current.fragments, line.text)
			s.current.lineEnd = line.num
		}
	}
	return nil
}

// parseMappedGoalContractGrammar performs the complete B2 grammar and
// capture stage: one forward traversal over the presented source with both
// compiled rule states, document-level fence exclusion, structural heading
// classification, cached per-line match indices, exact untrimmed fragment
// capture, inclusive source ranges, and grammar/cardinality failures.
// Blank-completed candidates are omitted here; canonical admission,
// counting, and the final marshal are the next stage's work. There is no
// backward restart, no repeated matching of one line, and no growing
// concatenation: fragments are retained per candidate and joined once at
// completion.
func parseMappedGoalContractGrammar(mapping catalog.CompiledGoalMappingV1, data []byte) (mappedExtraction, error) {
	extraction := mappedExtraction{}
	goalRule := newMappedRuleState(mapping.Goals, &extraction.goals)
	var nonGoalRule *mappedRuleState
	if mapping.NonGoals != nil {
		nonGoalRule = newMappedRuleState(*mapping.NonGoals, &extraction.nonGoals)
	}
	inFence := false
	var fenceDelimiter byte
	var fenceWidth int
	for _, line := range splitMappedLines(data) {
		if inFence {
			if fenceClose(line.text, fenceDelimiter, fenceWidth) {
				inFence = false
			}
			continue
		}
		if delimiter, width, opens := fenceOpen(line.text); opens {
			// A fence opener terminates every rule's active continuation and
			// excludes everything through its closing line.
			goalRule.finishItem()
			if nonGoalRule != nil {
				nonGoalRule.finishItem()
			}
			inFence, fenceDelimiter, fenceWidth = true, delimiter, width
			continue
		}
		if level, ok := headingLevel(line.text); ok {
			goalRule.heading(line, level)
			if nonGoalRule != nil {
				nonGoalRule.heading(line, level)
			}
			continue
		}
		goalMatch := goalRule.match(line)
		nonGoalMatch := (*mappedRuleMatch)(nil)
		if nonGoalRule != nil {
			nonGoalMatch = nonGoalRule.match(line)
		}
		if err := goalRule.line(line, goalMatch); err != nil {
			return extraction, err
		}
		if nonGoalRule != nil {
			if err := nonGoalRule.line(line, nonGoalMatch); err != nil {
				return extraction, err
			}
		}
	}
	goalRule.finishItem()
	if nonGoalRule != nil {
		nonGoalRule.finishItem()
	}
	return extraction, nil
}

// mappedConstructionError is one canonical-construction refusal with a
// message bounded within the mapped diagnostic budget: the fixed item
// ceiling, the canonical JSON ceiling, a duplicate ref, or a counting
// overflow. It is one failure, never a repair path.
type mappedConstructionError struct {
	message string
}

func (e *mappedConstructionError) Error() string { return e.message }

const (
	// maxMappedContractItems is the fixed combined-item ceiling for one
	// mapped contract.
	maxMappedContractItems = 512
	// maxMappedContractJSONBytes is the fixed canonical JSON ceiling for
	// one mapped contract.
	maxMappedContractJSONBytes = 1_048_576
)

// checkedAdd adds two nonnegative counts, reporting overflow instead of
// wrapping. It is the only accumulation path for exact construction
// counting.
func checkedAdd(a, b int) (int, bool) {
	sum := a + b
	if sum < a || sum < b {
		return 0, false
	}
	return sum, true
}

// countDecimal counts one decimal line integer using a fixed scratch
// buffer, so anchor line numbers cost their ordinary encoding.
func countDecimal(value int) int {
	var scratch [24]byte
	return len(strconv.AppendInt(scratch[:0], int64(value), 10))
}

// countJSONStringContent counts the escaped content of one JSON string,
// matching ordinary encoding/json HTML-escaping behavior byte for byte:
// quote, backslash, and the short control escapes cost two bytes; other
// ASCII controls and <>& cost six; U+2028/U+2029 cost six; other valid
// runes retain their UTF-8 width; invalid one-byte sequences cost the
// encoder's six-byte replacement escape. A validly encoded U+FFFD rune
// retains its ordinary three-byte width.
func countJSONStringContent(s string) (int, bool) {
	total := 0
	for i := 0; i < len(s); {
		c := s[i]
		if c < utf8.RuneSelf {
			i++
			switch {
			case c == '"' || c == '\\' || c == '\n' || c == '\r' || c == '\t':
				total += 2
			case c < 0x20 || c == '<' || c == '>' || c == '&':
				total += 6
			default:
				total++
			}
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size
		if r == utf8.RuneError && size == 1 {
			total += 6
			continue
		}
		if r == 0x2028 || r == 0x2029 {
			total += 6
			continue
		}
		total += size
	}
	return total, true
}

// countJSONString counts one complete JSON string: its two quotes plus the
// escaped content.
func countJSONString(s string) (int, bool) {
	content, ok := countJSONStringContent(s)
	if !ok {
		return 0, false
	}
	return checkedAdd(2, content)
}

// countAnchor counts one complete anchor value: braces, keys, separators,
// the source-ref string, and the two decimal line integers.
func countAnchor(anchor Anchor) (int, bool) {
	refCost, ok := countJSONString(anchor.SourceRef)
	if !ok {
		return 0, false
	}
	total, ok := checkedAdd(1, 13+refCost) // { "source_ref": <string>
	if !ok {
		return 0, false
	}
	total, ok = checkedAdd(total, 1+13+countDecimal(anchor.LineStart)) // ,"line_start": <int>
	if !ok {
		return 0, false
	}
	total, ok = checkedAdd(total, 1+11+countDecimal(anchor.LineEnd)) // ,"line_end": <int>
	if !ok {
		return 0, false
	}
	return checkedAdd(total, 1) // }
}

// countAnchors counts one complete anchors array: brackets, the anchors,
// and the separating commas. A nil anchors array costs ordinary null.
func countAnchors(anchors []Anchor) (int, bool) {
	if anchors == nil {
		return 4, true
	}
	total := 1 // [
	for i, anchor := range anchors {
		cost, ok := countAnchor(anchor)
		if !ok {
			return 0, false
		}
		total, ok = checkedAdd(total, cost)
		if !ok {
			return 0, false
		}
		if i > 0 {
			total, ok = checkedAdd(total, 1)
			if !ok {
				return 0, false
			}
		}
	}
	return checkedAdd(total, 1) // ]
}

// countGoalShape counts one goal's complete encoded size from its ref, a
// pre-counted statement, its present-or-omitted priority, and a
// pre-counted anchors array, so admission can count a candidate's exact
// complete contribution before the statement is joined or the item is
// appended.
func countGoalShape(ref string, statementCost int, priority string, anchorsCost int) (int, bool) {
	refCost, ok := countJSONString(ref)
	if !ok {
		return 0, false
	}
	total, ok := checkedAdd(1, 6+refCost) // { "ref": <string>
	if !ok {
		return 0, false
	}
	total, ok = checkedAdd(total, 1+12+statementCost) // ,"statement": <string>
	if !ok {
		return 0, false
	}
	if priority != "" {
		priorityCost, ok := countJSONString(priority)
		if !ok {
			return 0, false
		}
		total, ok = checkedAdd(total, 1+11+priorityCost) // ,"priority": <string>
		if !ok {
			return 0, false
		}
	}
	total, ok = checkedAdd(total, 1+17+anchorsCost) // ,"source_anchors": <array>
	if !ok {
		return 0, false
	}
	return checkedAdd(total, 1) // }
}

// countItemShape counts one item's complete encoded size from its ref, a
// pre-counted statement, and a pre-counted anchors array.
func countItemShape(ref string, statementCost int, anchorsCost int) (int, bool) {
	return countGoalShape(ref, statementCost, "", anchorsCost)
}

// countGoal counts one complete goal value.
func countGoal(goal Goal) (int, bool) {
	statementCost, ok := countJSONString(goal.Statement)
	if !ok {
		return 0, false
	}
	anchorsCost, ok := countAnchors(goal.SourceAnchors)
	if !ok {
		return 0, false
	}
	return countGoalShape(goal.Ref, statementCost, goal.Priority, anchorsCost)
}

// countItem counts one complete item value.
func countItem(item Item) (int, bool) {
	statementCost, ok := countJSONString(item.Statement)
	if !ok {
		return 0, false
	}
	anchorsCost, ok := countAnchors(item.SourceAnchors)
	if !ok {
		return 0, false
	}
	return countItemShape(item.Ref, statementCost, anchorsCost)
}

// countRequirement counts one complete requirement value. The mapped path
// never creates requirements; the counter exists so countContract is exact
// for the actual typed fields and tags.
func countRequirement(requirement Requirement) (int, bool) {
	refCost, ok := countJSONString(requirement.Ref)
	if !ok {
		return 0, false
	}
	statementCost, ok := countJSONString(requirement.Statement)
	if !ok {
		return 0, false
	}
	polarityCost, ok := countJSONString(requirement.Polarity)
	if !ok {
		return 0, false
	}
	anchorsCost, ok := countAnchors(requirement.SourceAnchors)
	if !ok {
		return 0, false
	}
	total, ok := checkedAdd(1, 6+refCost) // { "ref": <string>
	if !ok {
		return 0, false
	}
	total, ok = checkedAdd(total, 1+12+statementCost) // ,"statement": <string>
	if !ok {
		return 0, false
	}
	total, ok = checkedAdd(total, 1+11+polarityCost) // ,"polarity": <string>
	if !ok {
		return 0, false
	}
	total, ok = checkedAdd(total, 1+17+anchorsCost) // ,"source_anchors": <array>
	if !ok {
		return 0, false
	}
	return checkedAdd(total, 1) // }
}

// countArray counts one complete array: brackets, items, and separating
// commas. A nil array costs ordinary null.
func countArray[T any](items []T, count func(T) (int, bool)) (int, bool) {
	if items == nil {
		return 4, true
	}
	total := 1 // [
	for i, item := range items {
		cost, ok := count(item)
		if !ok {
			return 0, false
		}
		total, ok = checkedAdd(total, cost)
		if !ok {
			return 0, false
		}
		if i > 0 {
			total, ok = checkedAdd(total, 1)
			if !ok {
				return 0, false
			}
		}
	}
	return checkedAdd(total, 1) // ]
}

// countContract counts one complete contract value: the opening brace, the
// fixed schema field, and every collection with its key, separator,
// brackets, commas, and closing syntax. Nil arrays cost ordinary null;
// mapped collections are always non-nil empty arrays.
func countContract(contract Contract) (int, bool) {
	schemaCost, ok := countJSONString(contract.ContractSchema)
	if !ok {
		return 0, false
	}
	total, ok := checkedAdd(1, 18+schemaCost) // { "contract_schema": <string>
	if !ok {
		return 0, false
	}
	addCollection := func(keyWidth int, cost int) (int, bool) {
		return checkedAdd(total, 1+keyWidth+1+cost) // ,"key": <array>
	}
	goalsCost, ok := countArray(contract.Goals, countGoal)
	if !ok {
		return 0, false
	}
	total, ok = addCollection(7, goalsCost)
	if !ok {
		return 0, false
	}
	requirementsCost, ok := countArray(contract.Requirements, countRequirement)
	if !ok {
		return 0, false
	}
	total, ok = addCollection(14, requirementsCost)
	if !ok {
		return 0, false
	}
	successCriteriaCost, ok := countArray(contract.SuccessCriteria, countItem)
	if !ok {
		return 0, false
	}
	total, ok = addCollection(18, successCriteriaCost)
	if !ok {
		return 0, false
	}
	nonGoalsCost, ok := countArray(contract.NonGoals, countItem)
	if !ok {
		return 0, false
	}
	total, ok = addCollection(11, nonGoalsCost)
	if !ok {
		return 0, false
	}
	presentedContextCost, ok := countArray(contract.PresentedContext, countItem)
	if !ok {
		return 0, false
	}
	total, ok = addCollection(19, presentedContextCost)
	if !ok {
		return 0, false
	}
	return checkedAdd(total, 1) // }
}

// mappedContractBuilder carries the admitted contract prefix and its exact
// encoded size. total is the invariant T: the ordinary encoded size of the
// admitted prefix including the complete envelope and closing syntax, so
// T equals the exact encoded size of the final admitted contract and never
// exceeds the canonical JSON ceiling.
type mappedContractBuilder struct {
	sourceRef      string
	contract       Contract
	total          int
	goalOrdinal    int
	nonGoalOrdinal int
	goalRefs       []string
	nonGoalRefs    []string
	admitted       int
}

// newMappedContractBuilder initializes the builder to the exact encoded
// complete empty contract, with every mapped collection a non-nil empty
// array.
func newMappedContractBuilder(sourceRef string) (*mappedContractBuilder, error) {
	contract := Contract{"chorus-review.goal-contract.v1", []Goal{}, []Requirement{}, []Item{}, []Item{}, []Item{}}
	total, ok := countContract(contract)
	if !ok || total > maxMappedContractJSONBytes {
		return nil, &mappedConstructionError{message: fmt.Sprintf("mapped contract exceeds the %d-byte canonical JSON ceiling", maxMappedContractJSONBytes)}
	}
	return &mappedContractBuilder{sourceRef: sourceRef, contract: contract, total: total}, nil
}

// admitMappedItem admits one grammar-stage candidate into the contract
// under construction. It checks the item slot, generates the emitted
// ordinal for an empty ref, retains explicit refs including nonempty
// whitespace-only ones, refuses explicit/generated and cross-collection
// collisions without renaming, and counts the candidate's exact complete
// contribution — including the separating comma when the target
// collection is nonempty — against the remaining canonical budget with
// subtraction-based checked arithmetic before the statement is joined and
// the item appended. Only after admission does it join the statement once,
// append the typed item, and update the total.
func (b *mappedContractBuilder) admitMappedItem(candidate mappedCandidate, nonGoal bool) error {
	if b.admitted >= maxMappedContractItems {
		return &mappedConstructionError{message: fmt.Sprintf("mapped contract exceeds the %d-item ceiling at line %d", maxMappedContractItems, candidate.lineStart)}
	}
	ref := candidate.ref
	if nonGoal {
		b.nonGoalOrdinal++
		if ref == "" {
			ref = "NG-" + strconv.Itoa(b.nonGoalOrdinal)
		}
	} else {
		b.goalOrdinal++
		if ref == "" {
			ref = "GOAL-" + strconv.Itoa(b.goalOrdinal)
		}
	}
	for _, existing := range b.goalRefs {
		if existing == ref {
			return &mappedConstructionError{message: fmt.Sprintf("duplicate mapped ref at line %d", candidate.lineStart)}
		}
	}
	for _, existing := range b.nonGoalRefs {
		if existing == ref {
			return &mappedConstructionError{message: fmt.Sprintf("duplicate mapped ref at line %d", candidate.lineStart)}
		}
	}
	priority := candidate.priority
	if isBlank(priority) {
		priority = ""
	}
	anchor := Anchor{SourceRef: b.sourceRef, LineStart: candidate.lineStart, LineEnd: candidate.lineEnd}
	anchorsCost, ok := countAnchors([]Anchor{anchor})
	if !ok {
		return &mappedConstructionError{message: fmt.Sprintf("mapped contract counting overflow at line %d", candidate.lineStart)}
	}
	statementCost, ok := countStatementFragments(candidate.initial, candidate.fragments)
	if !ok {
		return &mappedConstructionError{message: fmt.Sprintf("mapped contract counting overflow at line %d", candidate.lineStart)}
	}
	var contribution int
	if nonGoal {
		contribution, ok = countItemShape(ref, statementCost, anchorsCost)
	} else {
		contribution, ok = countGoalShape(ref, statementCost, priority, anchorsCost)
	}
	if !ok {
		return &mappedConstructionError{message: fmt.Sprintf("mapped contract counting overflow at line %d", candidate.lineStart)}
	}
	if (nonGoal && len(b.contract.NonGoals) > 0) || (!nonGoal && len(b.contract.Goals) > 0) {
		contribution++
	}
	if contribution > maxMappedContractJSONBytes-b.total {
		return &mappedConstructionError{message: fmt.Sprintf("mapped contract exceeds the %d-byte canonical JSON ceiling at line %d", maxMappedContractJSONBytes, candidate.lineStart)}
	}
	statement := joinStatement(candidate.initial, candidate.fragments)
	if nonGoal {
		b.contract.NonGoals = append(b.contract.NonGoals, Item{Ref: ref, Statement: statement, SourceAnchors: []Anchor{anchor}})
		b.nonGoalRefs = append(b.nonGoalRefs, ref)
	} else {
		b.contract.Goals = append(b.contract.Goals, Goal{Ref: ref, Statement: statement, Priority: priority, SourceAnchors: []Anchor{anchor}})
		b.goalRefs = append(b.goalRefs, ref)
	}
	b.admitted++
	total, ok := checkedAdd(b.total, contribution)
	if !ok {
		return &mappedConstructionError{message: fmt.Sprintf("mapped contract counting overflow at line %d", candidate.lineStart)}
	}
	b.total = total
	return nil
}

// countStatementFragments counts the candidate's complete encoded statement
// string — its two quotes, the escaped content of each retained fragment,
// and one byte per joining space — without constructing the joined string
// or its escaped JSON. The count matches countJSONString of the joined
// statement because escaping is per byte and the joining space is
// unescaped.
func countStatementFragments(initial string, fragments []string) (int, bool) {
	total := 2 // quotes
	retained := 0
	if !isBlank(initial) {
		content, ok := countJSONStringContent(initial)
		if !ok {
			return 0, false
		}
		total, ok = checkedAdd(total, content)
		if !ok {
			return 0, false
		}
		retained++
	}
	for _, fragment := range fragments {
		content, ok := countJSONStringContent(strings.TrimLeft(fragment, " \t"))
		if !ok {
			return 0, false
		}
		total, ok = checkedAdd(total, content)
		if !ok {
			return 0, false
		}
		retained++
	}
	if retained > 1 {
		total, ok := checkedAdd(total, retained-1)
		if !ok {
			return 0, false
		}
		return total, true
	}
	return total, true
}

// admitMappedExtraction admits every grammar-stage candidate, goals then
// non-goals in document order, into one canonical contract.
func admitMappedExtraction(sourceRef string, extraction mappedExtraction) (Contract, error) {
	builder, err := newMappedContractBuilder(sourceRef)
	if err != nil {
		return Contract{}, err
	}
	for _, candidate := range extraction.goals {
		if err := builder.admitMappedItem(candidate, false); err != nil {
			return Contract{}, err
		}
	}
	for _, candidate := range extraction.nonGoals {
		if err := builder.admitMappedItem(candidate, true); err != nil {
			return Contract{}, err
		}
	}
	return builder.contract, nil
}

// parseMappedGoalContract interprets one presented source against the
// compiled data-only goal mapping rules: the B2 grammar/capture stage,
// canonical admission with exact complete-envelope counting, and, only
// after full admission, the one ordinary final marshal. It returns the
// admitted typed contract and its owned immutable encoded bytes. Marshal
// failure is a construction failure, never a fallback or repair path.
func parseMappedGoalContract(mapping catalog.CompiledGoalMappingV1, sourceRef string, data []byte) (Contract, []byte, error) {
	extraction, err := parseMappedGoalContractGrammar(mapping, data)
	if err != nil {
		return Contract{}, nil, err
	}
	contract, err := admitMappedExtraction(sourceRef, extraction)
	if err != nil {
		return Contract{}, nil, err
	}
	encoded, err := json.Marshal(contract)
	if err != nil {
		return Contract{}, nil, &mappedConstructionError{message: "mapped contract marshal failed"}
	}
	return contract, encoded, nil
}
