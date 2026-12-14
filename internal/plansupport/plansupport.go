// Package plansupport derives bounded framework-neutral support only from explicitly selected captured sources.
package plansupport

import (
	"bytes"
	"errors"
	"fmt"
	"github.com/wikey/chorus-review/internal/catalog"
	"regexp"
	"strings"
	"unicode/utf8"
)

type Anchor struct {
	SourceRef string `json:"source_ref"`
	LineStart int    `json:"line_start"`
	LineEnd   int    `json:"line_end"`
}
type Item struct {
	Ref           string   `json:"ref"`
	Statement     string   `json:"statement"`
	SourceAnchors []Anchor `json:"source_anchors"`
}
type Goal struct {
	Ref           string   `json:"ref"`
	Statement     string   `json:"statement"`
	Priority      string   `json:"priority,omitempty"`
	SourceAnchors []Anchor `json:"source_anchors"`
}
type Requirement struct {
	Ref           string   `json:"ref"`
	Statement     string   `json:"statement"`
	Polarity      string   `json:"polarity"`
	SourceAnchors []Anchor `json:"source_anchors"`
}
type Contract struct {
	ContractSchema   string        `json:"contract_schema"`
	Goals            []Goal        `json:"goals"`
	Requirements     []Requirement `json:"requirements"`
	SuccessCriteria  []Item        `json:"success_criteria"`
	NonGoals         []Item        `json:"non_goals"`
	PresentedContext []Item        `json:"presented_context"`
}
type Selection struct {
	Type           string `json:"type"`
	SourceRef      string `json:"source_ref"`
	AdapterVersion int    `json:"adapter_version"`
}
type Diagnostic struct {
	Phase   string `json:"phase"`
	Code    string `json:"code"`
	Message string `json:"message"`
}
type GuidanceItem struct {
	Statement  string   `json:"statement" yaml:"statement"`
	Rationale  string   `json:"rationale,omitempty" yaml:"rationale,omitempty"`
	SourceRefs []string `json:"source_refs" yaml:"source_refs"`
}
type UnclassifiedSection struct {
	Heading   string `json:"heading,omitempty" yaml:"heading,omitempty"`
	ExactText string `json:"exact_text" yaml:"exact_text"`
}
type GuidanceDocument struct {
	ProjectGuidanceVersion int                   `json:"project_guidance_version" yaml:"project_guidance_version"`
	Scope                  string                `json:"scope" yaml:"scope"`
	SourcesConsulted       []string              `json:"sources_consulted" yaml:"sources_consulted"`
	Architecture           []GuidanceItem        `json:"architecture" yaml:"architecture"`
	ImplementationPatterns []GuidanceItem        `json:"implementation_patterns" yaml:"implementation_patterns"`
	TestRuntimeConstraints []GuidanceItem        `json:"test_runtime_constraints" yaml:"test_runtime_constraints"`
	LimitationsAndUnknowns []string              `json:"limitations_and_unknowns" yaml:"limitations_and_unknowns"`
	UnclassifiedSections   []UnclassifiedSection `json:"unclassified_sections" yaml:"unclassified_sections"`
}
type Result struct {
	Requirement   string            `json:"requirement"`
	State         string            `json:"state"`
	Selection     *Selection        `json:"selection,omitempty"`
	Diagnostics   []Diagnostic      `json:"diagnostics"`
	Contract      *Contract         `json:"-"`
	ContractBytes []byte            `json:"-"`
	Document      *GuidanceDocument `json:"-"`
	DocumentBytes []byte            `json:"-"`
}
type Evaluation struct {
	GoalContract    Result
	ProjectGuidance Result
}

var storyRE = regexp.MustCompile(`^### User Story ([0-9]+) - (.+?)(?: \(Priority: P?([^\)]+)\))?$`)
var requirementRE = regexp.MustCompile(`^- \*\*(FR-[0-9]+)\*\*: (.+)$`)
var criterionRE = regexp.MustCompile(`^- \*\*(SC-[0-9]+)\*\*: (.+)$`)

// Evaluate applies the profile's support requirements to explicit captured
// bindings and sources; it never discovers ambient project material. The
// mapping is the admitted compiled goal mapping selected at preparation, or
// nil when the goal binding uses the built-in adapter.
func Evaluate(profile catalog.Profile, goal, guidance *catalog.SupportBinding, sources []catalog.MaterializedSource, mapping *catalog.CompiledGoalMappingV1) Evaluation {
	return EvaluatePolicies(profile.PlanSupport.GoalContract, profile.PlanSupport.ProjectGuidance, goal, guidance, sources, mapping)
}

// EvaluatePolicies accepts the selected v3 requirements directly, so a fresh
// run does not construct or persist a predecessor profile as support authority.
// A non-nil mapping is the single admitted compiled goal mapping for the
// goal binding's identity; it interprets only that binding's captured source
// and never reopens any definition or source file.
func EvaluatePolicies(goalRequirement, guidanceRequirement string, goal, guidance *catalog.SupportBinding, sources []catalog.MaterializedSource, mapping *catalog.CompiledGoalMappingV1) Evaluation {
	return Evaluation{
		GoalContract:    evaluateGoal(goalRequirement, goal, sources, mapping),
		ProjectGuidance: evaluateGuidance(guidanceRequirement, guidance, sources),
	}
}
func evaluateGoal(requirement string, binding *catalog.SupportBinding, sources []catalog.MaterializedSource, mapping *catalog.CompiledGoalMappingV1) Result {
	result := base(requirement, binding)
	if binding == nil {
		return absent(result)
	}
	source := find(sources, binding.SourceRef)
	if source == nil || source.UnavailableError != "" {
		result.State = "absent"
		result.Diagnostics = []Diagnostic{{"read", "source_unavailable", "selected source record is unavailable: " + binding.SourceRef}}
		return result
	}
	if binding.Type != catalog.GoalAdapterBuiltIn {
		if mapping == nil || mapping.AdapterID != binding.Type {
			result.State = "malformed"
			result.Diagnostics = []Diagnostic{{"adapter", "adapter_rejected", "Spec Kit adapter is not selected"}}
			return result
		}
		return evaluateMappedGoal(result, binding, source, mapping)
	}
	if !utf8.Valid(source.Content) {
		result.State = "malformed"
		result.Diagnostics = []Diagnostic{{"decode", "decode_failed", "selected source is not UTF-8"}}
		return result
	}
	contract, err := parseSpecKit(binding.SourceRef, source.Content)
	if err != nil {
		result.State = "malformed"
		result.Diagnostics = []Diagnostic{{"source_parse", "source_parse_failed", err.Error()}}
		return result
	}
	result.Contract = &contract
	if len(contract.Goals) == 0 {
		result.State = "empty"
	} else {
		result.State = "present"
	}
	return result
}

// evaluateMappedGoal interprets the binding's captured source bytes through
// the single admitted compiled mapping. It reads only the captured source
// content, opens no file, and produces the typed contract together with its
// exact canonical bytes; every refusal is a malformed result with one
// bounded mapping-local diagnostic, so no blocking path carries a contract
// or reaches any inference call.
func evaluateMappedGoal(result Result, binding *catalog.SupportBinding, source *catalog.MaterializedSource, mapping *catalog.CompiledGoalMappingV1) Result {
	if !utf8.Valid(source.Content) {
		result.State = "malformed"
		result.Diagnostics = []Diagnostic{{"decode", "decode_failed", catalog.FormatGoalMappingDiagnostic(mapping.AdapterID, binding.SourceRef, "selected source is not UTF-8")}}
		return result
	}
	contract, encoded, err := parseMappedGoalContract(*mapping, binding.SourceRef, source.Content)
	if err != nil {
		phase, code := "contract", "contract_parse_failed"
		var grammar *mappedGrammarError
		if errors.As(err, &grammar) {
			phase, code = "source_parse", "source_parse_failed"
		}
		result.State = "malformed"
		result.Diagnostics = []Diagnostic{{phase, code, catalog.FormatGoalMappingDiagnostic(mapping.AdapterID, binding.SourceRef, err.Error())}}
		return result
	}
	result.Contract = &contract
	result.ContractBytes = encoded
	if len(contract.Goals) == 0 {
		result.State = "empty"
	} else {
		result.State = "present"
	}
	return result
}
func evaluateGuidance(requirement string, binding *catalog.SupportBinding, sources []catalog.MaterializedSource) Result {
	result := base(requirement, binding)
	if binding == nil {
		if requirement == "required" {
			return guidanceRequired(result, "required project guidance was not selected")
		}
		return result
	}
	source := find(sources, binding.SourceRef)
	if source == nil || source.UnavailableError != "" {
		if requirement == "required" {
			return guidanceRequired(result, "required project guidance is unavailable")
		}
		result.State = "absent"
		result.Diagnostics = []Diagnostic{{"read", "source_unavailable", "selected source record is unavailable: " + binding.SourceRef}}
		return result
	}
	if binding.Type != "speckit" && binding.Type != "cr-native" {
		result.State = "malformed"
		result.Diagnostics = []Diagnostic{{"adapter", "adapter_rejected", "selected project guidance adapter is unsupported"}}
		return result
	}
	if !utf8.Valid(source.Content) {
		result.State = "malformed"
		result.Diagnostics = []Diagnostic{{"decode", "decode_failed", "selected project guidance is not UTF-8"}}
		return result
	}
	var document GuidanceDocument
	var documentBytes []byte
	var empty bool
	if binding.Type == "speckit" {
		var err error
		document, empty, err = parseSpecKitGuidance(binding.SourceRef, source.Content)
		if err != nil {
			result.State = "malformed"
			result.Diagnostics = []Diagnostic{{"source_parse", "source_parse_failed", err.Error()}}
			return result
		}
	} else {
		var diagnostic *Diagnostic
		document, documentBytes, empty, diagnostic = parseNativeGuidance(source.Content)
		if diagnostic != nil {
			result.State = "malformed"
			result.Diagnostics = []Diagnostic{*diagnostic}
			return result
		}
	}
	if empty {
		result.State = "empty"
		if requirement == "required" {
			result.Diagnostics = []Diagnostic{{"selection", "guidance_required", "required project guidance contains no guidance sections"}}
		}
		return result
	}
	result.State, result.Document, result.DocumentBytes = "present", &document, documentBytes
	return result
}
func guidanceRequired(result Result, message string) Result {
	result.State = "absent"
	result.Diagnostics = []Diagnostic{{"selection", "guidance_required", message}}
	return result
}
func parseSpecKitGuidance(sourceRef string, data []byte) (GuidanceDocument, bool, error) {
	document := GuidanceDocument{ProjectGuidanceVersion: 1, SourcesConsulted: []string{sourceRef}, Architecture: []GuidanceItem{}, ImplementationPatterns: []GuidanceItem{}, TestRuntimeConstraints: []GuidanceItem{}, LimitationsAndUnknowns: []string{}, UnclassifiedSections: []UnclassifiedSection{}}
	if len(bytes.TrimSpace(data)) == 0 {
		return document, true, nil
	}
	lines := strings.Split(string(data), "\n")
	first, err := firstLineAfterLeadingHTMLComments(lines)
	if err != nil {
		return document, false, err
	}
	if first < 0 || !strings.HasPrefix(strings.TrimSpace(lines[first]), "# ") {
		return document, false, errors.New("Spec Kit constitution must begin with one level-one heading")
	}
	document.Scope = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(lines[first]), "# "))
	if document.Scope == "" {
		return document, false, errors.New("Spec Kit constitution scope heading is empty")
	}
	start := first + 1
	for start < len(lines) {
		for start < len(lines) && strings.TrimSpace(lines[start]) == "" {
			start++
		}
		if start >= len(lines) {
			break
		}
		end := start + 1
		for end < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[end]), "## ") {
			end++
		}
		exact := strings.TrimSpace(strings.Join(lines[start:end], "\n"))
		if exact != "" {
			heading, statement := "", exact
			if strings.HasPrefix(strings.TrimSpace(lines[start]), "## ") {
				heading = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(lines[start]), "#"))
				statement = strings.TrimSpace(strings.Join(lines[start+1:end], "\n"))
			}
			item := GuidanceItem{Statement: statement, SourceRefs: []string{sourceRef}}
			switch strings.ToLower(heading) {
			case "architecture":
				document.Architecture = append(document.Architecture, item)
			case "implementation", "implementation patterns":
				document.ImplementationPatterns = append(document.ImplementationPatterns, item)
			case "test and runtime", "test/runtime", "test and runtime constraints":
				document.TestRuntimeConstraints = append(document.TestRuntimeConstraints, item)
			case "limitations and unknowns":
				document.LimitationsAndUnknowns = append(document.LimitationsAndUnknowns, statement)
			default:
				document.UnclassifiedSections = append(document.UnclassifiedSections, UnclassifiedSection{Heading: heading, ExactText: exact})
			}
		}
		start = end
	}
	empty := len(document.Architecture)+len(document.ImplementationPatterns)+len(document.TestRuntimeConstraints)+len(document.LimitationsAndUnknowns)+len(document.UnclassifiedSections) == 0
	return document, empty, nil
}

func firstLineAfterLeadingHTMLComments(lines []string) (int, error) {
	for i := 0; i < len(lines); {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			i++
			continue
		}
		if !strings.HasPrefix(line, "<!--") {
			return i, nil
		}

		commentRemainder := strings.TrimPrefix(line, "<!--")
		for {
			if end := strings.Index(commentRemainder, "-->"); end >= 0 {
				if strings.TrimSpace(commentRemainder[end+len("-->"):]) != "" {
					return -1, errors.New("Spec Kit constitution has content after leading HTML comment")
				}
				i++
				break
			}
			i++
			if i >= len(lines) {
				return -1, errors.New("Spec Kit constitution has unterminated leading HTML comment")
			}
			commentRemainder = lines[i]
		}
	}
	return -1, nil
}

func base(requirement string, binding *catalog.SupportBinding) Result {
	r := Result{Requirement: requirement, State: "unrequested", Diagnostics: []Diagnostic{}}
	if binding != nil {
		r.Selection = &Selection{binding.Type, binding.SourceRef, 1}
	}
	return r
}
func absent(r Result) Result {
	if r.Requirement == "required" {
		r.State = "absent"
		r.Diagnostics = []Diagnostic{{"selection", "source_not_selected", "required plan-support source was not selected"}}
	}
	return r
}
func find(sources []catalog.MaterializedSource, ref string) *catalog.MaterializedSource {
	for i := range sources {
		if sources[i].SourceRef == ref {
			return &sources[i]
		}
	}
	return nil
}

// BlocksDispatch reports whether either support lane's required-state result
// forbids executor launch.
func (e Evaluation) BlocksDispatch() bool { return blocks(e.GoalContract) || blocks(e.ProjectGuidance) }
func blocks(r Result) bool {
	return r.State == "malformed" || r.Requirement == "required" && (r.State == "absent" || r.State == "empty")
}
func parseSpecKit(sourceRef string, data []byte) (Contract, error) {
	out := Contract{"chorus-review.goal-contract.v1", []Goal{}, []Requirement{}, []Item{}, []Item{}, []Item{}}
	if !utf8.Valid(data) {
		return out, fmt.Errorf("selected source is not UTF-8")
	}
	lines := strings.Split(string(data), "\n")
	section := ""
	ng := 0
	for i, raw := range lines {
		line := strings.TrimSpace(raw)
		lower := strings.ToLower(strings.TrimSpace(strings.TrimLeft(line, "#")))
		if strings.HasPrefix(line, "## ") {
			switch lower {
			case "non-goals", "non goals", "out of scope":
				section = "non_goals"
			default:
				section = ""
			}
		}
		if m := storyRE.FindStringSubmatch(line); m != nil {
			out.Goals = append(out.Goals, Goal{"US" + m[1], strings.TrimSpace(m[2]), strings.TrimSpace(strings.TrimPrefix(m[3], "P")), []Anchor{{sourceRef, i + 1, i + 1}}})
			continue
		}
		if strings.HasPrefix(line, "### User Story") {
			return out, fmt.Errorf("malformed User Story heading at line %d", i+1)
		}
		if m := requirementRE.FindStringSubmatch(line); m != nil {
			polarity := "require"
			if strings.Contains(m[2], "MUST NOT") {
				polarity = "forbid"
			}
			out.Requirements = append(out.Requirements, Requirement{m[1], m[2], polarity, []Anchor{{sourceRef, i + 1, i + 1}}})
			continue
		}
		if strings.HasPrefix(line, "- **FR-") {
			return out, fmt.Errorf("malformed functional requirement at line %d", i+1)
		}
		if m := criterionRE.FindStringSubmatch(line); m != nil {
			out.SuccessCriteria = append(out.SuccessCriteria, Item{m[1], m[2], []Anchor{{sourceRef, i + 1, i + 1}}})
			continue
		}
		if strings.HasPrefix(line, "- **SC-") {
			return out, fmt.Errorf("malformed success criterion at line %d", i+1)
		}
		if section == "non_goals" && strings.HasPrefix(line, "- ") {
			ng++
			out.NonGoals = append(out.NonGoals, Item{fmt.Sprintf("NG-%03d", ng), strings.TrimSpace(strings.TrimPrefix(line, "- ")), []Anchor{{sourceRef, i + 1, i + 1}}})
		}
	}
	return out, nil
}
