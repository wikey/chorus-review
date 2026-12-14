package deliberate

import (
	"fmt"
	"slices"
	"strings"

	"github.com/wikey/chorus-review/internal/responsecontract"
	"github.com/wikey/chorus-review/internal/store"
)

const ProblemCounselSchemaV2 = "chorus-review.problem-counsel.v2"

// CounselSourceLocation identifies captured evidence, not a claim that it proves advice.
type CounselSourceLocation struct {
	ContentRef store.ContentRef `json:"content_ref"`
	Pointer    string           `json:"pointer,omitempty"`
}

type CounselAssessment struct {
	Value     string `json:"value"`
	Rationale string `json:"rationale"`
}

type CounselEffort struct {
	Estimate    string `json:"estimate"`
	Basis       string `json:"basis"`
	Uncertainty string `json:"uncertainty"`
}

// The wire and recorded value have the same meaning fields. Only supplied source
// aliases become captured locations when a new response is decoded.
type counselPerspective[Source any] struct {
	ItemRef     string   `json:"item_ref"`
	Text        string   `json:"text"`
	SupportRefs []Source `json:"support_refs"`
}

type counselAdvice[Source any] struct {
	ItemRef        string   `json:"item_ref"`
	Text           string   `json:"text"`
	Rationale      string   `json:"rationale"`
	Qualifications []string `json:"qualifications"`
	SupportRefs    []Source `json:"support_refs"`
}

// counselItem is one role-local assessed work item: its finding coverage, its
// resolution basis and its retained independent work judgments. Purpose,
// outcome and boundaries prose is deliberately not part of this contract.
type counselItem[Source any] struct {
	ItemRef         string                  `json:"item_ref"`
	FindingRefs     []string                `json:"finding_refs"`
	ResolutionBasis string                  `json:"resolution_basis"`
	Disposition     CounselAssessment       `json:"disposition"`
	Priority        CounselAssessment       `json:"priority"`
	Effort          CounselEffort           `json:"effort"`
	Note            string                  `json:"note,omitempty"`
	Advice          []counselAdvice[Source] `json:"advice"`
	SupportRefs     []Source                `json:"support_refs"`
}

// counselBundle is one optional role-authored joint-consideration grouping.
// Members retain their own judgments; there is no nested membership and no
// bundle-wide rating.
type counselBundle struct {
	BundleRef  string   `json:"bundle_ref"`
	ItemRefs   []string `json:"item_refs"`
	Rationale  string   `json:"rationale"`
	Boundaries string   `json:"boundaries"`
}

type counselContributionV2[Source any] struct {
	Perspective counselPerspective[Source] `json:"perspective"`
	Items       []counselItem[Source]      `json:"items"`
	Bundles     []counselBundle            `json:"bundles"`
}

type ProblemCounselV2 = counselContributionV2[CounselSourceLocation]
type ProblemCounselPerspective = counselPerspective[CounselSourceLocation]
type ProblemCounselItem = counselItem[CounselSourceLocation]
type ProblemCounselAdvice = counselAdvice[CounselSourceLocation]
type ProblemCounselBundle = counselBundle

// DecodeProblemCounselV2 admits new response bytes against the captured v2
// schema and binds supplied aliases once. It does not fetch evidence or judge
// citation truth. Recorded consumers decode the resulting typed JSON instead
// of calling it again.
func DecodeProblemCounselV2(data, schema []byte, aliases map[string]CounselSourceLocation) (ProblemCounselV2, error) {
	if err := ValidateFramingJSON(data); err != nil {
		return ProblemCounselV2{}, err
	}
	return DecodeAdmittedProblemCounselV2(data, schema, aliases)
}

// DecodeAdmittedProblemCounselV2 consumes the exact body already checked for
// member uniqueness and UTF-8. Its schema and alias policies remain in force.
func DecodeAdmittedProblemCounselV2(data, schema []byte, aliases map[string]CounselSourceLocation) (ProblemCounselV2, error) {
	var wire counselContributionV2[string]
	if err := framingUnicodeEscapes(data); err != nil {
		return ProblemCounselV2{}, err
	}
	if err := responsecontract.Decode(schema, data, &wire); err != nil {
		return ProblemCounselV2{}, err
	}
	text := func(field, value string) error {
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("Counsel %s must contain nonblank text", field)
		}
		return nil
	}
	bind := func(refs []string) ([]CounselSourceLocation, error) {
		locations := make([]CounselSourceLocation, 0, len(refs))
		for _, alias := range refs {
			location, ok := aliases[alias]
			if !ok {
				return nil, fmt.Errorf("Counsel support alias %q is not in the supplied packet", alias)
			}
			locations = append(locations, location)
		}
		return locations, nil
	}
	if err := text("perspective.item_ref", wire.Perspective.ItemRef); err != nil {
		return ProblemCounselV2{}, err
	}
	if err := text("perspective.text", wire.Perspective.Text); err != nil {
		return ProblemCounselV2{}, err
	}
	support, err := bind(wire.Perspective.SupportRefs)
	if err != nil {
		return ProblemCounselV2{}, err
	}
	value := ProblemCounselV2{
		Perspective: ProblemCounselPerspective{ItemRef: wire.Perspective.ItemRef, Text: wire.Perspective.Text, SupportRefs: support},
		Items:       make([]ProblemCounselItem, 0, len(wire.Items)),
		Bundles:     make([]ProblemCounselBundle, 0, len(wire.Bundles)),
	}
	for _, item := range wire.Items {
		for _, field := range []struct{ name, value string }{
			{"item_ref", item.ItemRef},
			{"disposition.rationale", item.Disposition.Rationale},
			{"priority.rationale", item.Priority.Rationale},
			{"effort.basis", item.Effort.Basis}, {"effort.uncertainty", item.Effort.Uncertainty},
		} {
			if err := text(field.name, field.value); err != nil {
				return ProblemCounselV2{}, err
			}
		}
		if item.Note != "" {
			if err := text("item.note", item.Note); err != nil {
				return ProblemCounselV2{}, err
			}
		}
		support, err := bind(item.SupportRefs)
		if err != nil {
			return ProblemCounselV2{}, err
		}
		out := ProblemCounselItem{
			ItemRef: item.ItemRef, FindingRefs: slices.Clone(item.FindingRefs),
			ResolutionBasis: item.ResolutionBasis,
			Disposition:     item.Disposition, Priority: item.Priority, Effort: item.Effort, Note: item.Note,
			Advice: make([]ProblemCounselAdvice, 0, len(item.Advice)), SupportRefs: support,
		}
		for _, advice := range item.Advice {
			for _, field := range []struct{ name, value string }{
				{"advice.item_ref", advice.ItemRef}, {"advice.text", advice.Text}, {"advice.rationale", advice.Rationale},
			} {
				if err := text(field.name, field.value); err != nil {
					return ProblemCounselV2{}, err
				}
			}
			support, err := bind(advice.SupportRefs)
			if err != nil {
				return ProblemCounselV2{}, err
			}
			out.Advice = append(out.Advice, ProblemCounselAdvice{ItemRef: advice.ItemRef, Text: advice.Text, Rationale: advice.Rationale, Qualifications: slices.Clone(advice.Qualifications), SupportRefs: support})
		}
		value.Items = append(value.Items, out)
	}
	for _, bundle := range wire.Bundles {
		for _, field := range []struct{ name, value string }{
			{"bundle_ref", bundle.BundleRef}, {"bundle.rationale", bundle.Rationale}, {"bundle.boundaries", bundle.Boundaries},
		} {
			if err := text(field.name, field.value); err != nil {
				return ProblemCounselV2{}, err
			}
		}
		value.Bundles = append(value.Bundles, ProblemCounselBundle{BundleRef: bundle.BundleRef, ItemRefs: slices.Clone(bundle.ItemRefs), Rationale: bundle.Rationale, Boundaries: bundle.Boundaries})
	}
	return value, nil
}

// ValidateAdmittedProblemCounselV2 applies the captured policy to one freshly
// decoded v2 contribution: one shared local identity namespace across
// perspective, items, advice and bundles; exactly-once coverage of every
// selected finding, with no unknown, repeated or empty finding coverage; bundle
// members bound to this contribution's assessed items, distinct and at least
// two; and each assessed item counted once against its captured priority
// ceiling, with bundles and advice never counting. Counts are local to this
// call, never pooled across roles. It neither decodes the response again nor
// certifies the supplied packet, and it never judges whether a rationale
// supports a label.
func ValidateAdmittedProblemCounselV2(value ProblemCounselV2, findings []string, limits map[string]int) error {
	known := make(map[string]bool, len(findings))
	for _, finding := range findings {
		known[finding] = true
	}
	identities := map[string]bool{value.Perspective.ItemRef: true}
	identity := func(ref string) error {
		if identities[ref] {
			return fmt.Errorf("Counsel repeats local identity %q", ref)
		}
		identities[ref] = true
		return nil
	}
	membership, counts, items := map[string]bool{}, map[string]int{}, map[string]bool{}
	for _, item := range value.Items {
		if err := identity(item.ItemRef); err != nil {
			return err
		}
		items[item.ItemRef] = true
		for _, advice := range item.Advice {
			if err := identity(advice.ItemRef); err != nil {
				return err
			}
		}
		if len(item.FindingRefs) == 0 {
			return fmt.Errorf("Counsel assessed item %q covers no selected finding", item.ItemRef)
		}
		for _, finding := range item.FindingRefs {
			if !known[finding] {
				return fmt.Errorf("Counsel finding %q is not in the selected inventory", finding)
			}
			if membership[finding] {
				return fmt.Errorf("Counsel finding %q repeats partition membership", finding)
			}
			membership[finding] = true
		}
		counts[item.Priority.Value]++
	}
	if len(membership) != len(known) {
		return fmt.Errorf("Counsel lacks the complete selected finding partition")
	}
	for _, bundle := range value.Bundles {
		if err := identity(bundle.BundleRef); err != nil {
			return err
		}
		if len(bundle.ItemRefs) < 2 {
			return fmt.Errorf("Counsel bundle %q needs at least two distinct members", bundle.BundleRef)
		}
		seen := map[string]bool{}
		for _, member := range bundle.ItemRefs {
			if !items[member] {
				return fmt.Errorf("Counsel bundle %q names %q, which is not an assessed item of this contribution", bundle.BundleRef, member)
			}
			if seen[member] {
				return fmt.Errorf("Counsel bundle %q repeats member %q", bundle.BundleRef, member)
			}
			seen[member] = true
		}
	}
	for _, priority := range []string{"high", "medium", "low"} {
		if counts[priority] > limits[priority] {
			return fmt.Errorf("Counsel priority %q exceeds captured per-role limit %d (received %d)", priority, limits[priority], counts[priority])
		}
	}
	return nil
}
