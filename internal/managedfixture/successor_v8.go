package managedfixture

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"github.com/wikey/chorus-review/internal/normalize"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/review"
	"github.com/wikey/chorus-review/internal/store"
)

// These are the three complete captured source bodies from the one supported
// native fixture. Source names, excerpts, or untrusted paths are insufficient.
const (
	fixtureSeedSpec         = "# Fixture feature\n\n## User Scenarios & Testing\n\n### User Story 1 - Review fixture configuration (Priority: P1)\n\nAs a contributor I want deterministic review evidence so that I can verify the fixture.\n"
	fixtureSeedPlan         = "# Fixture plan\n\nImplement the bounded fixture correction.\n"
	fixtureSeedConstitution = "# Fixture Constitution\n\n## Core Principles\n\n### I. Deterministic Evidence\n\nFixture evidence remains deterministic.\n"
	fixtureGapConcern       = "The plan states a bounded fixture correction but identifies no check that verifies the deterministic review evidence requested by the spec."
	fixtureGapTitle         = "Specify deterministic fixture verification"
)

// fixtureTask admits exactly one task part for the selected model context.
// The caller's verified v8 envelope separately binds these parts to the log.
func fixtureTask(value request.ExecutorRequestV7, prefix string) (map[string]any, error) {
	var task map[string]any
	for _, part := range value.RequestSuffixParts {
		if !strings.HasPrefix(part.PartRef, prefix) {
			continue
		}
		if task != nil || part.Kind != request.PartKindSourceContent || len(part.Content) == 0 {
			return nil, fmt.Errorf("fixture task %q is duplicate or unavailable", prefix)
		}
		if err := json.Unmarshal(part.Content, &task); err != nil || task == nil {
			return nil, fmt.Errorf("fixture task %q is invalid: %v", prefix, err)
		}
	}
	if task == nil {
		return nil, fmt.Errorf("fixture task %q is absent", prefix)
	}
	return task, nil
}

// fixtureSelectedFinding is the single admitted finding derived from the
// exact seed. The selected input body, task identity and original plan bytes
// must all be present; a ref or a request task alone is never evidence.
func fixtureSelectedFinding(value request.ExecutorRequestV7, task map[string]any) (string, error) {
	var selected struct {
		Findings []struct {
			Finding struct {
				StableFindingRef    string         `json:"stable_finding_ref"`
				CanonicalizedFields map[string]any `json:"canonicalized_fields"`
			} `json:"finding"`
			SourceRefs []store.ContentRef `json:"source_refs"`
		} `json:"findings"`
	}
	found := false
	spec, constitution := false, false
	plan := false
	for _, part := range value.RequestSuffixParts {
		switch part.PartRef {
		case "source:spec":
			if spec || part.Kind != request.PartKindSourceContent || !bytes.Equal(part.Content, []byte(fixtureSeedSpec)) {
				return "", fmt.Errorf("fixture selected spec differs from seed")
			}
			spec = true
		case "source:constitution":
			if constitution || part.Kind != request.PartKindSourceContent || !bytes.Equal(part.Content, []byte(fixtureSeedConstitution)) {
				return "", fmt.Errorf("fixture selected constitution differs from seed")
			}
			constitution = true
		default:
			if strings.HasPrefix(part.PartRef, "source:") && part.PartRef != "source:selected-framing-input" && part.PartRef != "source:plan" {
				return "", fmt.Errorf("fixture selected source %q is outside the exact seed domain", part.PartRef)
			}
		}
		if part.PartRef == "source:selected-framing-input" && part.Kind == request.PartKindSourceContent {
			if found || json.Unmarshal(part.Content, &selected) != nil {
				return "", fmt.Errorf("fixture selected input is malformed or duplicated")
			}
			found = true
		}
		if part.PartRef == "source:plan" && part.Kind == request.PartKindSourceContent {
			if plan || !bytes.Equal(part.Content, []byte(fixtureSeedPlan)) {
				return "", fmt.Errorf("fixture presented plan differs from seed")
			}
			plan = true
		}
	}
	if !found || !plan || !spec || !constitution || len(selected.Findings) != 1 {
		return "", fmt.Errorf("fixture requires one selected finding and captured plan")
	}
	item := selected.Findings[0]
	ref := item.Finding.StableFindingRef
	refs, ok := task["finding_refs"].([]any)
	expectedRef, identityErr := fixtureExpectedFindingRef()
	if !ok || len(refs) != 1 || refs[0] != ref || identityErr != nil || ref != expectedRef {
		return "", fmt.Errorf("fixture task does not select the captured seed finding: actual %q expected %q identity_error %v", ref, expectedRef, identityErr)
	}
	fields := item.Finding.CanonicalizedFields
	seed, err := fixtureReviewResponse(fixtureSeedRequestForValidation())
	if err != nil {
		return "", err
	}
	var expected map[string]any
	encoded, _ := json.Marshal(seed.Findings[0])
	if json.Unmarshal(encoded, &expected) != nil || !reflect.DeepEqual(fields, expected) {
		return "", fmt.Errorf("fixture selected finding is outside the supported complete seed finding domain")
	}
	rationale, _ := fields["rationale"].(string)
	if !strings.Contains(rationale, "deterministic review evidence") || !strings.Contains(rationale, "captured plan") {
		return "", fmt.Errorf("fixture selected rationale differs from seed")
	}
	evidence, ok := fields["evidence"].([]any)
	if !ok || len(evidence) != 1 {
		return "", fmt.Errorf("fixture finding has unsupported evidence")
	}
	cited, ok := evidence[0].(map[string]any)
	if !ok || cited["source_ref"] != "S2" || cited["quote"] != "Implement the bounded fixture correction." {
		return "", fmt.Errorf("fixture finding does not cite the seed plan")
	}
	if len(item.SourceRefs) != 1 || item.SourceRefs[0] != fixturePlanRef() {
		return "", fmt.Errorf("fixture finding source differs from captured plan")
	}
	return ref, nil
}

func fixtureBallot(value request.ExecutorRequestV7) ([]byte, error) {
	task, err := fixtureTask(value, "ballot-task:")
	if err != nil {
		return nil, err
	}
	finding, err := fixtureSelectedFinding(value, task)
	if err != nil {
		return nil, err
	}
	return json.Marshal(map[string]any{"judgments": []any{map[string]any{"finding_ref": finding, "disposition": "build", "major_effort": false, "rationale": "The selected finding cites the exact plan instruction but its plan contains no deterministic verification method despite the spec's explicit evidence goal. Add a bounded repeatability check rather than claiming a code defect or completed implementation.", "amendments": []any{}}}})
}

// Counsel uses the captured question context's supported fixture meaning.
// Unsupported meanings refuse simulation rather than supplying an answer.
func fixtureCounsel(value request.ExecutorRequestV7) ([]byte, error) {
	task, err := fixtureTask(value, "counsel-task:")
	if err != nil {
		return nil, err
	}
	return fixtureSemanticCounsel(value, task)
}

func fixtureCounselBase(value request.ExecutorRequestV7, task map[string]any) ([]byte, error) {
	findings, ok := task["findings"].([]any)
	if !ok || len(findings) != 1 {
		return nil, fmt.Errorf("fixture counsel requires one selected finding")
	}
	selected, ok := findings[0].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("fixture counsel finding is invalid")
	}
	finding, ok := selected["finding"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("fixture counsel finding is absent")
	}
	ref, ok := finding["stable_finding_ref"].(string)
	if !ok || ref == "" {
		return nil, fmt.Errorf("fixture counsel finding has no stable ref")
	}
	bound := map[string]any{"finding_refs": []any{ref}}
	confirmed, err := fixtureSelectedFinding(value, bound)
	if err != nil || confirmed != ref {
		return nil, fmt.Errorf("fixture counsel selection differs from captured finding: %v", err)
	}
	fields, ok := finding["canonicalized_fields"].(map[string]any)
	if !ok || fields["concern"] != fixtureGapConcern {
		return nil, fmt.Errorf("fixture counsel task has unsupported finding")
	}
	seed, _ := fixtureReviewResponse(fixtureSeedRequestForValidation())
	var expected map[string]any
	encoded, _ := json.Marshal(seed.Findings[0])
	if json.Unmarshal(encoded, &expected) != nil || !reflect.DeepEqual(fields, expected) {
		return nil, fmt.Errorf("fixture counsel task changes selected finding meaning")
	}
	// This finite response assigns medium priority on the evidence, rather than
	// changing its assessment to fit a smaller allowance.
	limits, _ := task["priority_limits"].(map[string]any)
	medium, _ := limits["medium"].(float64)
	if medium < 1 {
		return nil, fmt.Errorf("unsupported fixture simulation: medium Counsel priority needs captured capacity")
	}
	planAlias := ""
	for _, source := range value.SourceAliases {
		if source.SourceRef == "plan" {
			planAlias = "source:" + source.Alias
			break
		}
	}
	if planAlias == "" {
		return nil, fmt.Errorf("fixture counsel lacks its recorded plan alias")
	}
	supports := []string{"finding:" + ref, planAlias}
	disposition := "build"
	explanation := "The selected plan instruction has no verification method for the deterministic evidence goal stated by the spec."
	advice := []any{}
	addAdvice := func(ref, text, rationale, qualification string) {
		advice = append(advice, map[string]any{"item_ref": ref, "text": text, "rationale": rationale, "qualifications": []string{qualification}, "support_refs": supports})
	}
	addAdvice("fixture-repeat-advice", "Explore reviewing identical captured inputs twice and comparing the observed findings and evidence against an expectation fixed before either run.", "Repetition can expose unstable evidence for the spec's deterministic-evidence goal.", "Agreement between two runs alone does not establish accuracy.")
	addAdvice("fixture-oracle-advice", "Explore fixing the expected concern, plan quote and source association independently, then compare the actual captured review against that expectation.", "An independent expectation can expose a consistently wrong result that repetition would miss.", "Fix the expectation before execution and report mismatches rather than adjusting it to the observed result.")
	addAdvice("fixture-mutation-advice", "Explore an isolated changed-copy check after checking the original captured evidence against an independently fixed expectation.", "The selected concern requires evidence associated with actual plan bytes rather than a fixed answer for any source.", "Keep the presented originals intact and do not treat source sensitivity alone as proof of accuracy.")
	problem := map[string]any{
		"item_ref":     "fixture-counsel-verification",
		"finding_refs": []string{ref}, "resolution_basis": "options_candidate",
		"disposition": map[string]string{"value": disposition, "rationale": explanation},
		"priority":    map[string]string{"value": "medium", "rationale": "The missing check prevents credible closure of the stated fixture evidence goal, but the supplied sources establish no broader production urgency. This priority is independent of whether the work is built, deferred or declined."},
		"effort":      map[string]string{"estimate": "unknown", "basis": "The spec and plan supply an evidence goal and a bounded correction, not the harness implementation or its integration surface.", "uncertainty": "Existing test facilities, dependencies and the cost of fixing an independent expectation are not supplied."},
		"advice":      advice, "support_refs": []string{"finding:" + ref},
	}
	return json.Marshal(map[string]any{"perspective": map[string]any{"item_ref": "fixture-perspective", "text": "Treat verification as an evidence obligation, distinguish repeatability from accuracy, and keep the actual operator disposition separate from claims of completed work.", "support_refs": []string{"finding:" + ref, planAlias}}, "items": []any{problem}, "bundles": []any{}})
}

// Use the same pure normalization as the actual Review producer over the fixed
// captured seed; a plausible finding-v1 prefix cannot authenticate a finding.
func fixtureExpectedFindingRef() (string, error) {
	seed, err := fixtureReviewResponse(fixtureSeedRequestForValidation())
	if err != nil {
		return "", err
	}
	normalized := normalize.Run([]normalize.Slot{{Role: "seed", Response: &seed}}, []normalize.Source{{SourceRef: "plan", Content: []byte(fixtureSeedPlan)}}, []normalize.Alias{{Alias: "S2", SourceRef: "plan"}})
	if len(normalized.Findings) != 1 {
		return "", fmt.Errorf("fixture seed does not normalize to one finding")
	}
	return normalized.Findings[0].StableFindingRef, nil
}

func fixtureSeedRequestForValidation() request.ExecutorRequestV7 {
	return request.ExecutorRequestV7{Sources: []request.Source{{SourceRef: "spec", Content: []byte(fixtureSeedSpec)}, {SourceRef: "plan", Content: []byte(fixtureSeedPlan)}, {SourceRef: "constitution", Content: []byte(fixtureSeedConstitution)}}, SourceAliases: []request.SourceAlias{{SourceRef: "spec", Alias: "S1"}, {SourceRef: "plan", Alias: "S2"}, {SourceRef: "constitution", Alias: "S3"}}}
}

func fixturePlanRef() store.ContentRef {
	sum := sha256.Sum256([]byte(fixtureSeedPlan))
	return store.ContentRef{BlobRef: fmt.Sprintf("sha256:%x", sum), ByteLength: int64(len(fixtureSeedPlan))}
}

// Only this exact three-source example has a justified deterministic review
// response. Other in-process inputs refuse rather than inventing a defect.
func fixtureReviewResponse(value request.ExecutorRequestV7) (review.Response, error) {
	var empty review.Response
	if len(value.Sources) != 3 || len(value.SourceAliases) != 3 {
		return empty, fmt.Errorf("v8 fixture seed requires three captured sources")
	}
	expected := map[string]string{"spec": fixtureSeedSpec, "plan": fixtureSeedPlan, "constitution": fixtureSeedConstitution}
	seen := map[string]bool{}
	for _, source := range value.Sources {
		body, ok := expected[source.SourceRef]
		if !ok || seen[source.SourceRef] || !bytes.Equal(source.Content, []byte(body)) {
			return empty, fmt.Errorf("v8 fixture source %q is outside the captured seed domain", source.SourceRef)
		}
		seen[source.SourceRef] = true
	}
	allowedAliases := map[string]string{"spec": "S1", "plan": "S2", "constitution": "S3"}
	for _, alias := range value.SourceAliases {
		if !seen[alias.SourceRef] || alias.Alias != allowedAliases[alias.SourceRef] {
			return empty, fmt.Errorf("v8 fixture source aliases differ from seed domain")
		}
		delete(seen, alias.SourceRef)
	}
	if len(seen) != 0 {
		return empty, fmt.Errorf("v8 fixture source alias is absent")
	}
	severity := "medium"
	return review.Response{Findings: []review.Finding{{
		FindingType: "defect", Severity: &severity, Title: fixtureGapTitle,
		Concern:         fixtureGapConcern,
		Rationale:       "The spec asks for deterministic review evidence so that a contributor can verify the fixture, while the captured plan contains only an instruction to implement a bounded correction. Its verification method is unstated.",
		Evidence:        []review.Evidence{{SourceRef: "S2", Quote: "Implement the bounded fixture correction."}},
		SuggestedAction: "Add a deterministic check of the captured review evidence to the fixture correction plan.",
	}}}, nil
}
