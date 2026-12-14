package catalog

import (
	"errors"
	"fmt"
	"regexp"
	"regexp/syntax"
	"strings"
	"unicode/utf8"

	"github.com/wikey/chorus-review/internal/store"
	"go.yaml.in/yaml/v3"
)

// Goal-mapping definitions are small, local, declarative registrations that
// name how goals and non-goals are extracted from already-presented plan
// material. This file owns definition admission only: strict decode of one
// selected registration's file, one compilation of its fixed rules, and one
// bounded diagnostic formatter. Interpretation of presented sources against
// compiled rules lives in plan support and never reads a definition file.

const (
	// MaxGoalMappingDefinitionBytes bounds one registration's definition
	// file. The existing opened-file limit-plus-one read stops at this exact
	// count before YAML decode, so an oversized definition is refused by
	// capture without being decoded.
	MaxGoalMappingDefinitionBytes = 65_536

	// MaxGoalMappingPatternBytes bounds one rule's match pattern in UTF-8
	// bytes, counted on the raw configured pattern.
	MaxGoalMappingPatternBytes = 1_024

	// MaxGoalMappingRegistrations bounds the root configuration's
	// goal_adapters list.
	MaxGoalMappingRegistrations = 32

	// MaxGoalMappingDiagnosticBytes bounds one formatted diagnostic message.
	MaxGoalMappingDiagnosticBytes = 512
)

// GoalMappingSelectors are the two fixed extraction selectors. No discovery
// mechanism and no executable plugin exist.
const (
	GoalMappingSelectorField        = "field"
	GoalMappingSelectorSectionItems = "section_items"
)

// GoalAdapterIdentityValid reports whether one adapter identity matches the
// single retained syntax `[a-z][a-z0-9-]{0,63}`. The retained built-in
// identity and any registered identity both satisfy it; no alias table
// exists.
func GoalAdapterIdentityValid(identity string) bool {
	if len(identity) == 0 || len(identity) > 64 {
		return false
	}
	if identity[0] < 'a' || identity[0] > 'z' {
		return false
	}
	for i := 1; i < len(identity); i++ {
		c := identity[i]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' {
			continue
		}
		return false
	}
	return true
}

// goalMappingRuleInput is the decoded shape of one rule. Heading stays a node
// so presence is observable before value use: `heading` is required on
// section_items selectors and refused on field selectors, including when the
// value is empty or null.
type goalMappingRuleInput struct {
	Select  string    `yaml:"select"`
	Match   string    `yaml:"match"`
	Heading yaml.Node `yaml:"heading"`
}

type goalMappingDefinitionInput struct {
	GoalMappingVersion int                   `yaml:"goal_mapping_version"`
	AdapterID          string                `yaml:"adapter_id"`
	Goals              goalMappingRuleInput  `yaml:"goals"`
	NonGoals           *goalMappingRuleInput `yaml:"non_goals"`
}

// CompiledGoalMappingRuleV1 is one admitted and compiled extraction rule.
// The pattern is absolutely anchored to complete candidate lines, and only
// the two optional data captures (ref, priority) are recorded for later use.
type CompiledGoalMappingRuleV1 struct {
	Selector         string
	Heading          string
	Pattern          *regexp.Regexp
	CapturesRef      bool
	CapturesPriority bool
}

// CompiledGoalMappingV1 is one admitted registration: the exact definition
// ingress bytes, their content identity, and the compiled data-only rules.
// Later consumers receive this value; they do not re-resolve, reopen, or
// re-decode the registration.
type CompiledGoalMappingV1 struct {
	AdapterID       string
	Version         int
	DefinitionBytes []byte
	DefinitionRef   store.ContentRef
	Goals           CompiledGoalMappingRuleV1
	NonGoals        *CompiledGoalMappingRuleV1
}

// DecodeGoalMappingV1 strictly decodes and compiles one selected
// registration's definition bytes. It performs one strict YAML decode, one
// identity/version/rules check, and one compilation of the fixed rules with
// absolutely anchored complete-candidate matching. Failures are descriptive
// and name nothing about any file; the caller names the registration.
func DecodeGoalMappingV1(data []byte) (CompiledGoalMappingV1, error) {
	var out CompiledGoalMappingV1
	var input goalMappingDefinitionInput
	if err := decodeStrictYAML(data, &input); err != nil {
		return out, err
	}
	if input.GoalMappingVersion != 1 {
		return out, fmt.Errorf("goal_mapping_version must be exactly 1, got %d", input.GoalMappingVersion)
	}
	if !GoalAdapterIdentityValid(input.AdapterID) {
		return out, fmt.Errorf("adapter_id %q does not match the retained identity syntax", input.AdapterID)
	}
	goals, err := compileGoalMappingRule(input.Goals, false)
	if err != nil {
		return out, fmt.Errorf("goal rule: %w", err)
	}
	var nonGoals *CompiledGoalMappingRuleV1
	if input.NonGoals != nil {
		rule, err := compileGoalMappingRule(*input.NonGoals, true)
		if err != nil {
			return out, fmt.Errorf("non-goal rule: %w", err)
		}
		nonGoals = &rule
	}
	return CompiledGoalMappingV1{
		AdapterID:       input.AdapterID,
		Version:         1,
		DefinitionBytes: append([]byte{}, data...),
		DefinitionRef:   contentRefForBytes(data),
		Goals:           goals,
		NonGoals:        nonGoals,
	}, nil
}

// compileGoalMappingRule admits one decoded rule. It validates the selector,
// the heading's presence applicability, the pattern's UTF-8 and byte bounds,
// refuses counted repetition before compilation, checks the fixed capture
// inventory, and compiles exactly once, absolutely anchored.
func compileGoalMappingRule(input goalMappingRuleInput, nonGoal bool) (CompiledGoalMappingRuleV1, error) {
	var out CompiledGoalMappingRuleV1
	var heading string
	switch input.Select {
	case GoalMappingSelectorField:
		if input.Heading.Kind != 0 {
			return out, errors.New("heading is refused on field selectors")
		}
	case GoalMappingSelectorSectionItems:
		if input.Heading.Kind == 0 {
			return out, errors.New("section_items requires a heading")
		}
		value, err := goalMappingHeadingValue(&input.Heading)
		if err != nil {
			return out, err
		}
		trimmed := strings.TrimSpace(value)
		if !goalMappingLevelTwoHeading(trimmed) {
			return out, fmt.Errorf("heading %q is not a level-two markdown heading", trimmed)
		}
		heading = trimmed
	default:
		return out, fmt.Errorf("selector %q is not one of the two fixed selectors", input.Select)
	}
	capturesRef, capturesPriority, err := checkGoalMappingPattern(input.Match, nonGoal)
	if err != nil {
		return out, err
	}
	pattern, err := regexp.Compile(`\A(?:` + input.Match + `)\z`)
	if err != nil {
		return out, fmt.Errorf("match pattern does not compile: %w", err)
	}
	return CompiledGoalMappingRuleV1{
		Selector:         input.Select,
		Heading:          heading,
		Pattern:          pattern,
		CapturesRef:      capturesRef,
		CapturesPriority: capturesPriority,
	}, nil
}

// goalMappingHeadingValue reads one present heading node as a strict string.
// Null, empty, and non-string headings are refused before any use.
func goalMappingHeadingValue(node *yaml.Node) (string, error) {
	if node.Kind != yaml.ScalarNode {
		return "", errors.New("heading must be a string")
	}
	if node.ShortTag() == "!!null" {
		return "", errors.New("heading must be a string, not null")
	}
	if node.ShortTag() != "!!str" {
		return "", fmt.Errorf("heading must be a string, not a %s", strings.TrimPrefix(node.ShortTag(), "!!"))
	}
	return node.Value, nil
}

// goalMappingLevelTwoHeading reports whether one trimmed heading value is a
// level-two markdown heading: exactly two leading number signs followed by
// a space or tab or the end of the line.
func goalMappingLevelTwoHeading(value string) bool {
	if !strings.HasPrefix(value, "##") {
		return false
	}
	if len(value) == 2 {
		return true
	}
	return value[2] == ' ' || value[2] == '\t'
}

// checkGoalMappingPattern validates one raw configured pattern. It refuses
// invalid UTF-8 and patterns beyond MaxGoalMappingPatternBytes, parses once,
// refuses counted repetition before any compilation or expansion, and checks
// the fixed capture inventory: exactly one statement capture, optional ref
// and priority captures, priority refused on non-goals, and no unnamed or
// other named captures.
func checkGoalMappingPattern(pattern string, nonGoal bool) (capturesRef, capturesPriority bool, err error) {
	if !utf8.ValidString(pattern) {
		return false, false, errors.New("match pattern is not valid UTF-8")
	}
	if len(pattern) > MaxGoalMappingPatternBytes {
		return false, false, fmt.Errorf("match pattern exceeds %d bytes", MaxGoalMappingPatternBytes)
	}
	parsed, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return false, false, fmt.Errorf("match pattern does not parse: %w", err)
	}
	var statements, refs, priorities, unnamed, other int
	var walk func(re *syntax.Regexp)
	walk = func(re *syntax.Regexp) {
		switch re.Op {
		case syntax.OpRepeat:
			err = fmt.Errorf("counted repetition %q is refused", re.String())
			return
		case syntax.OpCapture:
			switch re.Name {
			case "statement":
				statements++
			case "ref":
				refs++
			case "priority":
				priorities++
			case "":
				unnamed++
			default:
				other++
			}
		}
		if err != nil {
			return
		}
		for _, sub := range re.Sub {
			walk(sub)
			if err != nil {
				return
			}
		}
	}
	walk(parsed)
	if err != nil {
		return false, false, err
	}
	if unnamed > 0 {
		return false, false, errors.New("unnamed capture groups are refused")
	}
	if other > 0 {
		return false, false, errors.New("only statement, ref, and priority captures are allowed")
	}
	if statements != 1 {
		return false, false, errors.New("the match pattern must capture exactly one statement")
	}
	if refs > 1 || priorities > 1 {
		return false, false, errors.New("duplicate ref or priority captures are refused")
	}
	if priorities > 0 && nonGoal {
		return false, false, errors.New("priority captures are refused on non-goal rules")
	}
	return refs == 1, priorities == 1, nil
}

// captureGoalMapping captures one selected registration's
// definition file through the existing opened-file limit-plus-one read. The
// exact 65,537th byte stops capture before YAML decode.
func captureGoalMapping(ledger *captureLedger, path string) ([]byte, store.ContentRef, error) {
	return ledger.capture(path, "", captureGoalMappingDefinition)
}

// captureGoalMappingDefinition is the single capture kind for goal-mapping
// definitions. It is separate from MaxConfigurationInputBytes so the
// definition ceiling stays exact and small.
const captureGoalMappingDefinition captureKind = "goal_mapping_definition"

const goalMappingDiagnosticMarker = "…[truncated]"

// FormatGoalMappingDiagnostic builds one bounded, valid-UTF-8 diagnostic
// message for a goal-mapping admission or interpretation failure. The
// complete bounded adapter identity comes first; a source reference follows
// when one is supplied, clearly abbreviated when it does not fit its bounded
// share; the concise reason comes last. Content that does not fit is cut at
// rune boundaries, and the message then ends with an explicit truncation
// marker whose space was reserved. Invalid input sequences are replaced with
// U+FFFD, no source excerpt is included, and no unbounded intermediate error
// string is built: every append is bounded by the 512-byte limit and the
// sanitized length is computed without allocation.
func FormatGoalMappingDiagnostic(adapterID, sourceRef, reason string) string {
	limit := MaxGoalMappingDiagnosticBytes
	buf := make([]byte, 0, limit)
	truncated := false
	buf = appendGoalMappingDiagnosticField(buf, adapterID, limit, "", "", &truncated)
	if sourceRef != "" {
		buf = appendGoalMappingDiagnosticField(buf, sourceRef, limit/4, " [", "]", &truncated)
	}
	if reason != "" {
		buf = appendGoalMappingDiagnosticField(buf, reason, limit, ": ", "", &truncated)
	}
	if truncated {
		for len(buf)+len(goalMappingDiagnosticMarker) > limit && len(buf) > 0 {
			_, size := utf8.DecodeLastRune(buf)
			buf = buf[:len(buf)-size]
		}
		buf = append(buf, goalMappingDiagnosticMarker...)
	}
	return string(buf)
}

// appendGoalMappingDiagnosticField appends one field inside its bounded share
// of the final message, framed by the given open/close fragments. Values
// that fit are appended sanitized; values that do not fit are abbreviated
// head…tail at rune boundaries with the truncation marker's space reserved.
func appendGoalMappingDiagnosticField(buf []byte, value string, share int, open, close string, truncated *bool) []byte {
	limit := MaxGoalMappingDiagnosticBytes
	budget := share
	if budget > limit {
		budget = limit
	}
	if len(buf)+len(open)+len(close) >= budget {
		*truncated = true
		return buf
	}
	budget -= len(buf) + len(open) + len(close)
	if goalMappingSanitizedLength(value) <= budget {
		buf = append(buf, open...)
		var cut bool
		buf, cut = appendGoalMappingSanitizedRunes(buf, value, MaxGoalMappingDiagnosticBytes)
		if cut {
			*truncated = true
		}
		buf = append(buf, close...)
		return buf
	}
	abbreviated := budget - len(goalMappingDiagnosticMarker)
	if abbreviated < 1 {
		abbreviated = 1
	}
	head, tail := goalMappingHeadTail(value, abbreviated)
	buf = append(buf, open...)
	buf, _ = appendGoalMappingSanitizedRunes(buf, head, MaxGoalMappingDiagnosticBytes)
	buf, _ = appendGoalMappingSanitizedRunes(buf, "…", MaxGoalMappingDiagnosticBytes)
	buf, _ = appendGoalMappingSanitizedRunes(buf, tail, MaxGoalMappingDiagnosticBytes)
	buf = append(buf, close...)
	*truncated = true
	return buf
}

// appendGoalMappingSanitizedRunes appends value's runes, replacing invalid
// input sequences with U+FFFD, until value is exhausted or the limit is
// reached. It never splits a rune and returns whether input remained.
func appendGoalMappingSanitizedRunes(buf []byte, value string, limit int) ([]byte, bool) {
	for i := 0; i < len(value); {
		r, size := utf8.DecodeRuneInString(value[i:])
		if r == utf8.RuneError && size == 1 {
			r = utf8.RuneError
		}
		if len(buf)+utf8.RuneLen(r) > limit {
			return buf, true
		}
		buf = utf8.AppendRune(buf, r)
		i += size
	}
	return buf, false
}

// goalMappingSanitizedLength reports value's byte length after invalid
// sequences are replaced with U+FFFD, without allocating.
func goalMappingSanitizedLength(value string) int {
	total := 0
	for i := 0; i < len(value); {
		r, size := utf8.DecodeRuneInString(value[i:])
		if r == utf8.RuneError && size == 1 {
			r = utf8.RuneError
		}
		total += utf8.RuneLen(r)
		i += size
	}
	return total
}

// goalMappingHeadTail abbreviates value to head + ellipsis + tail within
// budget bytes, cut at rune boundaries. The value must be longer than the
// budget. The abbreviation is only a display fragment; no excerpt of
// presented or definition content is required to reach it.
func goalMappingHeadTail(value string, budget int) (string, string) {
	if len(value) <= budget {
		return value, ""
	}
	headLen := budget / 2
	if headLen > len(value) {
		headLen = len(value)
	}
	for headLen > 0 && !utf8.RuneStart(value[headLen]) {
		headLen--
	}
	tailLen := budget - headLen - len("…")
	if tailLen < 0 {
		tailLen = 0
	}
	if tailLen > budget/4 {
		tailLen = budget / 4
	}
	tailStart := len(value) - tailLen
	for tailStart < len(value) && !utf8.RuneStart(value[tailStart]) {
		tailStart++
	}
	return value[:headLen], value[tailStart:]
}

// GoalAdapterBuiltIn is the retained built-in goal adapter identity. It
// selects the built-in goal-contract projection and opens no local file, so
// it needs no registration.
const GoalAdapterBuiltIn = "speckit"

// GoalAdapterRegistrationV1 is one entry of the root configuration's
// goal_adapters list. Every entry has exactly the two required scalar
// fields. The file is only a registration until a Review Bundle binding
// selects this identity; its canonical-relative path and existence are
// checked at that selection, not at registration.
type GoalAdapterRegistrationV1 struct {
	AdapterID string `yaml:"adapter_id" json:"adapter_id"`
	File      string `yaml:"file" json:"file"`
}

// validateGoalAdapterRegistrations admits the root's registrations: bounded
// count, retained identity syntax, a nonempty file field, and identity
// uniqueness including collision with the built-in identity. Any other
// identity, including a syntactically valid but unregistered one, fails
// preparation later without substitution.
func validateGoalAdapterRegistrations(entries []GoalAdapterRegistrationV1) error {
	if len(entries) > MaxGoalMappingRegistrations {
		return fmt.Errorf("goal_adapters exceeds %d registrations", MaxGoalMappingRegistrations)
	}
	seen := map[string]bool{GoalAdapterBuiltIn: true}
	for _, entry := range entries {
		if !GoalAdapterIdentityValid(entry.AdapterID) {
			return fmt.Errorf("goal_adapters identity %q does not match the retained identity syntax", entry.AdapterID)
		}
		if entry.File == "" {
			return fmt.Errorf("goal_adapters entry %q must name a file", entry.AdapterID)
		}
		if seen[entry.AdapterID] {
			return fmt.Errorf("goal_adapters identity %q collides with another registration", entry.AdapterID)
		}
		seen[entry.AdapterID] = true
	}
	return nil
}

func findGoalAdapterRegistration(entries []GoalAdapterRegistrationV1, identity string) (GoalAdapterRegistrationV1, bool) {
	for _, entry := range entries {
		if entry.AdapterID == identity {
			return entry, true
		}
	}
	return GoalAdapterRegistrationV1{}, false
}

// resolveGoalAdapter performs the single selected-goal-adapter resolution at
// preparation time. A nil binding selects no adapter; the retained built-in
// identity opens no local file. Any other identity must name one registered
// mapping: its file is captured once through the exact definition ceiling,
// strictly decoded, and compiled once. Later consumers receive the returned
// compiled value and never re-resolve, reopen, or reinterpret it; a stored
// or runtime failure to reopen the same path does not exist, because only
// the single first-boundary capture reads the file. Failures are preparation
// refusals identifying the registration, never a silent fallback.
func resolveGoalAdapter(ledger *captureLedger, rootDir string, root RootConfigurationV1, binding *SupportBinding) (*CompiledGoalMappingV1, error) {
	if binding == nil || binding.Type == GoalAdapterBuiltIn {
		return nil, nil
	}
	registration, ok := findGoalAdapterRegistration(root.GoalAdapters, binding.Type)
	if !ok {
		return nil, &PreparationError{Class: PreparationSelectionFailed, InputKind: ConfigurationInputRoot, OriginClass: OriginClassUser, Reference: binding.Type, SafeDetail: "selected goal adapter is not registered"}
	}
	path, err := resolveConfigurationPath(rootDir, registration.File)
	if err != nil {
		return nil, &PreparationError{Class: PreparationPathRejected, InputKind: ConfigurationInputRoot, OriginClass: OriginClassUser, Reference: registration.AdapterID, Cause: err}
	}
	data, ref, err := captureGoalMapping(ledger, path)
	if err != nil {
		return nil, preparationCaptureError(ConfigurationInputRoot, OriginClassUser, registration.AdapterID, path, "", err)
	}
	compiled, err := DecodeGoalMappingV1(data)
	if err != nil {
		return nil, preparationDecodeError(ConfigurationInputRoot, OriginClassUser, registration.AdapterID, path, "", fmt.Errorf("goal mapping registration %q: %w", registration.AdapterID, err))
	}
	if compiled.DefinitionRef != ref {
		return nil, &PreparationError{Class: PreparationDecodeFailed, InputKind: ConfigurationInputRoot, OriginClass: OriginClassUser, Reference: registration.AdapterID, AbsolutePath: path, SafeDetail: "captured definition ref detached from admitted bytes"}
	}
	if compiled.AdapterID != binding.Type {
		return nil, &PreparationError{Class: PreparationDecodeFailed, InputKind: ConfigurationInputRoot, OriginClass: OriginClassUser, Reference: registration.AdapterID, AbsolutePath: path, SafeDetail: "definition identity does not match the selected registration"}
	}
	return &compiled, nil
}
