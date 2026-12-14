// Package normalize performs strict finding identity, exact dedupe, and bounded grounding without repair or filtering.
package normalize

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"github.com/wikey/chorus-review/internal/review"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	MaxSlots              = 64
	MaxEvidencePerFinding = 16
	MaxSources            = 64
	MaxSourceBytes        = 1 << 20
	MaxSourceTotalBytes   = 4 << 20
	MaxGroundingWork      = 32 << 20
)

type Slot struct {
	Role     string
	Response *review.Response
	Failed   bool
}
type Source struct {
	SourceRef string
	Content   []byte
}
type Alias struct{ Alias, SourceRef string }
type Position struct {
	Role         string `json:"role"`
	FindingIndex int    `json:"finding_index"`
}
type Grounding struct {
	EvidenceIndex     int      `json:"evidence_index"`
	Status            string   `json:"status"`
	SelectedSourceRef string   `json:"selected_source_ref,omitempty"`
	LineStart         int      `json:"line_start,omitempty"`
	LineEnd           int      `json:"line_end,omitempty"`
	Diagnostics       []string `json:"diagnostics"`
}
type Finding struct {
	StableFindingRef    string         `json:"stable_finding_ref"`
	Lane                string         `json:"lane"`
	CanonicalizedFields map[string]any `json:"canonicalized_fields"`
	SourcePositions     []Position     `json:"source_positions"`
	DuplicatePositions  []Position     `json:"duplicate_positions"`
	Grounding           []Grounding    `json:"grounding"`
}
type Result struct {
	NormalizedSchema string    `json:"normalized_schema"`
	Findings         []Finding `json:"findings"`
	FailedSlots      []string  `json:"failed_slots"`
	Diagnostics      []string  `json:"diagnostics"`
}

// Run performs one deterministic identity, deduplication, and bounded grounding
// pass while retaining every admitted finding regardless of grounding outcome.
func Run(slots []Slot, sources []Source, aliases []Alias) Result {
	return extend(Result{"chorus-review.normalized-findings.v1", []Finding{}, []string{}, []string{}}, slots, sources, aliases)
}

// Extend normalizes new slots against a prior result without reprocessing existing findings.
func Extend(prior Result, slots []Slot, sources []Source, aliases []Alias) Result {
	out := cloneResult(prior)
	if out.NormalizedSchema != "chorus-review.normalized-findings.v1" {
		return Result{"chorus-review.normalized-findings.v1", []Finding{}, []string{}, []string{"prior_schema_invalid"}}
	}
	recovered := map[string]bool{}
	for _, slot := range slots {
		if !slot.Failed && slot.Response != nil {
			recovered[slot.Role] = true
		}
	}
	kept := out.FailedSlots[:0]
	for _, role := range out.FailedSlots {
		if !recovered[role] {
			kept = append(kept, role)
		}
	}
	out.FailedSlots = kept
	return extend(out, slots, sources, aliases)
}
func extend(out Result, slots []Slot, sources []Source, aliases []Alias) Result {
	if len(slots) > MaxSlots {
		out.Diagnostics = append(out.Diagnostics, "slot_limit")
		return out
	}
	if !validSources(sources) {
		out.Diagnostics = append(out.Diagnostics, "source_limit")
		sources = nil
	}
	aliasMap := map[string]string{}
	for _, a := range aliases {
		if a.Alias == "" || a.SourceRef == "" || aliasMap[a.Alias] != "" {
			out.Diagnostics = append(out.Diagnostics, "alias_map_invalid")
			return out
		}
		aliasMap[a.Alias] = a.SourceRef
	}
	sourceMap := map[string]Source{}
	for _, s := range sources {
		sourceMap[s.SourceRef] = s
	}
	byID := map[string]int{}
	for i := range out.Findings {
		byID[out.Findings[i].StableFindingRef] = i
	}
	failed := map[string]bool{}
	for _, role := range out.FailedSlots {
		failed[role] = true
	}
	budget := MaxGroundingWork
	for _, slot := range slots {
		if slot.Failed || slot.Response == nil {
			if !failed[slot.Role] {
				out.FailedSlots = append(out.FailedSlots, slot.Role)
				failed[slot.Role] = true
			}
			continue
		}
		for i, f := range slot.Response.Findings {
			canonical := canonicalFinding(f)
			id := stableID(canonical)
			pos := Position{slot.Role, i}
			if existing, ok := byID[id]; ok {
				out.Findings[existing].DuplicatePositions = append(out.Findings[existing].DuplicatePositions, pos)
				continue
			}
			grounding := make([]Grounding, 0, len(f.Evidence))
			if len(f.Evidence) > MaxEvidencePerFinding {
				out.Diagnostics = append(out.Diagnostics, "evidence_limit:"+slot.Role)
				grounding = append(grounding, Grounding{0, "not_found", "", 0, 0, []string{"evidence_limit"}})
			} else {
				for n, e := range f.Evidence {
					grounding = append(grounding, ground(n, e, aliasMap, sourceMap, &budget))
				}
			}
			byID[id] = len(out.Findings)
			out.Findings = append(out.Findings, Finding{id, f.FindingType, canonical, []Position{pos}, []Position{}, grounding})
		}
	}
	return out
}
func cloneResult(in Result) Result {
	out := Result{in.NormalizedSchema, make([]Finding, len(in.Findings)), append([]string{}, in.FailedSlots...), append([]string{}, in.Diagnostics...)}
	for i, finding := range in.Findings {
		out.Findings[i] = finding
		out.Findings[i].SourcePositions = append([]Position{}, finding.SourcePositions...)
		out.Findings[i].DuplicatePositions = append([]Position{}, finding.DuplicatePositions...)
		out.Findings[i].Grounding = append([]Grounding{}, finding.Grounding...)
	}
	return out
}
func canonicalFinding(f review.Finding) map[string]any {
	m := map[string]any{"finding_type": f.FindingType, "title": f.Title, "concern": f.Concern, "rationale": f.Rationale, "evidence": f.Evidence, "suggested_action": f.SuggestedAction}
	if f.Severity != nil {
		m["severity"] = *f.Severity
	}
	if f.ContextRef != "" {
		m["context_ref"] = f.ContextRef
	}
	if f.PropertyUnderStrain != "" {
		m["property_under_strain"] = f.PropertyUnderStrain
	}
	return m
}
func stableID(v map[string]any) string {
	data, _ := json.Marshal(struct {
		Contract string         `json:"contract"`
		Finding  map[string]any `json:"finding"`
	}{"chorus-review.review-response.v1", v})
	sum := sha256.Sum256(data)
	return "finding-v1-" + hex.EncodeToString(sum[:])
}
func ground(index int, e review.Evidence, aliases map[string]string, sources map[string]Source, budget *int) Grounding {
	g := Grounding{EvidenceIndex: index, Status: "not_found", Diagnostics: []string{}}
	ref, ok := aliases[e.SourceRef]
	if !ok {
		g.Diagnostics = append(g.Diagnostics, "unknown_source_alias")
		return g
	}
	source, ok := sources[ref]
	if !ok {
		g.Diagnostics = append(g.Diagnostics, "source_unavailable")
		return g
	}
	if e.Quote == "" {
		g.Diagnostics = append(g.Diagnostics, "location_only_unsupported")
		return g
	}
	matches, ok := exactMatches(source.Content, []byte(e.Quote), budget)
	if !ok {
		g.Diagnostics = append(g.Diagnostics, "grounding_budget_exceeded")
		return g
	}
	if len(matches) == 1 {
		g.Status = "verbatim"
		g.SelectedSourceRef = ref
		g.LineStart = matches[0][0]
		g.LineEnd = matches[0][1]
		return g
	}
	if len(matches) > 1 {
		g.Diagnostics = append(g.Diagnostics, "multiple_verbatim_matches")
		return g
	}
	fuzzy, ok := fuzzyMatches(source.Content, e.Quote, budget)
	if !ok {
		g.Diagnostics = append(g.Diagnostics, "grounding_budget_exceeded")
		return g
	}
	if len(fuzzy) == 1 {
		g.Status = "fuzzy"
		g.SelectedSourceRef = ref
		g.LineStart = fuzzy[0]
		g.LineEnd = fuzzy[0]
		return g
	}
	if len(fuzzy) > 1 {
		g.Diagnostics = append(g.Diagnostics, "multiple_fuzzy_matches")
	} else {
		g.Diagnostics = append(g.Diagnostics, "quote_not_found")
	}
	return g
}
func exactMatches(content, quote []byte, budget *int) ([][2]int, bool) {
	if len(quote) == 0 || !consume(budget, len(content)) {
		return nil, len(quote) > 0
	}
	var out [][2]int
	for off := 0; off <= len(content)-len(quote); {
		i := strings.Index(string(content[off:]), string(quote))
		if i < 0 {
			break
		}
		start := off + i
		end := start + len(quote)
		line := 1 + strings.Count(string(content[:start]), "\n")
		out = append(out, [2]int{line, line + strings.Count(string(content[start:end]), "\n")})
		if len(out) > 1 {
			return out, true
		}
		off = start + max(1, len(quote))
	}
	return out, true
}
func fuzzyMatches(content []byte, quote string, budget *int) ([]int, bool) {
	if !consume(budget, len(content)) {
		return nil, false
	}
	q := fold(quote)
	out := []int{}
	for i, line := range strings.Split(string(content), "\n") {
		if fold(line) == q {
			out = append(out, i+1)
			if len(out) > 1 {
				return out, true
			}
		}
	}
	return out, true
}
func fold(v string) string {
	v = strings.Map(func(r rune) rune {
		switch r {
		case '“', '”', '„', '‟':
			return '"'
		case '‘', '’', '‚', '‛':
			return '\''
		case '‐', '‑', '‒', '–', '—', '―':
			return '-'
		default:
			return r
		}
	}, v)
	return strings.Join(strings.FieldsFunc(v, unicode.IsSpace), " ")
}
func consume(budget *int, n int) bool {
	if n < 0 || n > *budget {
		*budget = 0
		return false
	}
	*budget -= n
	return true
}
func validSources(sources []Source) bool {
	if len(sources) > MaxSources {
		return false
	}
	total := 0
	seen := map[string]bool{}
	for _, s := range sources {
		if s.SourceRef == "" || seen[s.SourceRef] || len(s.Content) > MaxSourceBytes || !utf8.Valid(s.Content) {
			return false
		}
		seen[s.SourceRef] = true
		total += len(s.Content)
		if total > MaxSourceTotalBytes {
			return false
		}
	}
	return true
}
