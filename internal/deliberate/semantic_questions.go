package deliberate

import (
	"fmt"
	"slices"
	"strings"

	"github.com/wikey/chorus-review/internal/responsecontract"
	"github.com/wikey/chorus-review/internal/store"
)

const SemanticFramingQuestionsV1Schema = "chorus-review.semantic-framing-questions.v1"

// SemanticQuestionBallotBinding is one captured ballot operand supplied for
// fresh question admission. It records which role authored the captured ballot,
// not a durable authority, a role policy or a claim that the ballot proves
// anything.
type SemanticQuestionBallotBinding struct {
	RoleRef    string           `json:"role_ref"`
	ContentRef store.ContentRef `json:"content_ref"`
}

// SemanticQuestionOutcome is one offered outcome with its free-form stance,
// consequences, conditions and uncertainty. No direction key, decisiveness
// classification or translation of the stance is introduced.
type SemanticQuestionOutcome struct {
	OutcomeRef   string   `json:"outcome_ref"`
	Stance       string   `json:"stance"`
	Consequences []string `json:"consequences"`
	Conditions   []string `json:"conditions"`
	Uncertainty  string   `json:"uncertainty"`
}

// SemanticRolePosition is the generator's attributed restatement of a role's
// original ballot. Its references locate the ballot and do not verify the restatement.
type SemanticRolePosition struct {
	RoleRef        string             `json:"role_ref"`
	BallotRefs     []store.ContentRef `json:"ballot_refs"`
	Position       string             `json:"position"`
	Qualifications []string           `json:"qualifications"`
}

// SemanticQuestionDependency relates this question to a different submitted
// question and records when that other judgment affects this one. Known-reference
// cycles are structurally admissible and remain subject to meaning review.
type SemanticQuestionDependency struct {
	QuestionRef string `json:"question_ref"`
	Condition   string `json:"condition"`
}

// SemanticQuestion is one consequential unresolved judgment the operator is
// asked to resolve, with the findings it concerns, offered outcomes, attributed
// role positions and relationships to other questions.
type SemanticQuestion struct {
	QuestionRef     string                       `json:"question_ref"`
	Text            string                       `json:"text"`
	Premise         string                       `json:"premise"`
	AskingNowReason string                       `json:"asking_now_reason"`
	FindingRefs     []string                     `json:"finding_refs"`
	SupportRefs     []CounselSourceLocation      `json:"support_refs"`
	OfferedOutcomes []SemanticQuestionOutcome    `json:"offered_outcomes"`
	RolePositions   []SemanticRolePosition       `json:"role_positions"`
	Dependencies    []SemanticQuestionDependency `json:"dependencies"`
}

// SemanticQuestionsV1 is the admitted questionnaire in generated order. Empty
// questions is valid. The captured presentation cap selects an ordered prefix
// later and does not limit the admitted question count.
type SemanticQuestionsV1 struct {
	Questions []SemanticQuestion `json:"questions"`
}

// Fresh ingress decodes supplied alias strings; the admitted value keeps
// captured locations and content references instead.
type semanticRolePositionWire struct {
	RoleRef        string   `json:"role_ref"`
	BallotRefs     []string `json:"ballot_refs"`
	Position       string   `json:"position"`
	Qualifications []string `json:"qualifications"`
}

type semanticQuestionWire struct {
	QuestionRef     string                       `json:"question_ref"`
	Text            string                       `json:"text"`
	Premise         string                       `json:"premise"`
	AskingNowReason string                       `json:"asking_now_reason"`
	FindingRefs     []string                     `json:"finding_refs"`
	SupportRefs     []string                     `json:"support_refs"`
	OfferedOutcomes []SemanticQuestionOutcome    `json:"offered_outcomes"`
	RolePositions   []semanticRolePositionWire   `json:"role_positions"`
	Dependencies    []SemanticQuestionDependency `json:"dependencies"`
}

type semanticQuestionsWire struct {
	Questions []semanticQuestionWire `json:"questions"`
}

// DecodeSemanticQuestions admits new question-generation bytes against the
// captured schema exactly once. It preserves every supplied string and the
// generated order, binds supplied support aliases to their captured locations
// and ballot aliases to the named role's captured content references, and
// refuses a role that has no supplied ballot operand even when the position
// cites no ballot. It does not fetch, hash or revalidate the captured
// references, judge usefulness, stance truth, finding coverage or any question
// quota, or mutate the supplied maps. Recorded consumers decode the resulting
// typed JSON instead of calling this decoder again.
func DecodeSemanticQuestions(data, schema []byte, supports map[string]CounselSourceLocation, ballots map[string]SemanticQuestionBallotBinding) (SemanticQuestionsV1, error) {
	if err := ValidateFramingJSON(data); err != nil {
		return SemanticQuestionsV1{}, err
	}
	return DecodeAdmittedSemanticQuestions(data, schema, supports, ballots)
}

// DecodeAdmittedSemanticQuestions consumes the exact body already checked for
// member uniqueness and UTF-8. Captured support and ballot policies still apply.
func DecodeAdmittedSemanticQuestions(data, schema []byte, supports map[string]CounselSourceLocation, ballots map[string]SemanticQuestionBallotBinding) (SemanticQuestionsV1, error) {
	var wire semanticQuestionsWire
	if err := framingUnicodeEscapes(data); err != nil {
		return SemanticQuestionsV1{}, fmt.Errorf("semantic question text: %w", err)
	}
	if err := responsecontract.Decode(schema, data, &wire); err != nil {
		return SemanticQuestionsV1{}, err
	}
	text := func(field, value string) error {
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("semantic question %s must contain nonblank text", field)
		}
		return nil
	}
	entries := func(field string, values []string) error {
		for _, value := range values {
			if err := text(field, value); err != nil {
				return err
			}
		}
		return nil
	}
	bindSupports := func(aliases []string) ([]CounselSourceLocation, error) {
		if err := entries("support alias", aliases); err != nil {
			return nil, err
		}
		locations := make([]CounselSourceLocation, 0, len(aliases))
		for _, alias := range aliases {
			location, ok := supports[alias]
			if !ok {
				return nil, fmt.Errorf("semantic question support alias %q is not in the supplied packet", alias)
			}
			locations = append(locations, location)
		}
		return locations, nil
	}
	roles := make(map[string]bool, len(ballots))
	for _, binding := range ballots {
		roles[binding.RoleRef] = true
	}
	bindBallots := func(roleRef string, aliases []string) ([]store.ContentRef, error) {
		if err := entries("ballot alias", aliases); err != nil {
			return nil, err
		}
		refs := make([]store.ContentRef, 0, len(aliases))
		for _, alias := range aliases {
			binding, ok := ballots[alias]
			if !ok {
				return nil, fmt.Errorf("semantic question ballot alias %q is not in the supplied packet", alias)
			}
			if binding.RoleRef != roleRef {
				return nil, fmt.Errorf("semantic question ballot alias %q belongs to role %q, not role %q", alias, binding.RoleRef, roleRef)
			}
			refs = append(refs, binding.ContentRef)
		}
		return refs, nil
	}
	value := SemanticQuestionsV1{Questions: make([]SemanticQuestion, 0, len(wire.Questions))}
	for _, question := range wire.Questions {
		for _, field := range []struct{ name, value string }{
			{"question_ref", question.QuestionRef}, {"text", question.Text},
			{"premise", question.Premise}, {"asking_now_reason", question.AskingNowReason},
		} {
			if err := text(field.name, field.value); err != nil {
				return SemanticQuestionsV1{}, err
			}
		}
		if err := entries("finding_ref", question.FindingRefs); err != nil {
			return SemanticQuestionsV1{}, err
		}
		support, err := bindSupports(question.SupportRefs)
		if err != nil {
			return SemanticQuestionsV1{}, err
		}
		outcomes := make([]SemanticQuestionOutcome, 0, len(question.OfferedOutcomes))
		for _, outcome := range question.OfferedOutcomes {
			for _, field := range []struct{ name, value string }{
				{"outcome_ref", outcome.OutcomeRef}, {"stance", outcome.Stance},
				{"uncertainty", outcome.Uncertainty},
			} {
				if err := text(field.name, field.value); err != nil {
					return SemanticQuestionsV1{}, err
				}
			}
			if err := entries("consequence", outcome.Consequences); err != nil {
				return SemanticQuestionsV1{}, err
			}
			if err := entries("condition", outcome.Conditions); err != nil {
				return SemanticQuestionsV1{}, err
			}
			outcomes = append(outcomes, SemanticQuestionOutcome{
				OutcomeRef: outcome.OutcomeRef, Stance: outcome.Stance,
				Consequences: slices.Clone(outcome.Consequences),
				Conditions:   slices.Clone(outcome.Conditions),
				Uncertainty:  outcome.Uncertainty,
			})
		}
		positions := make([]SemanticRolePosition, 0, len(question.RolePositions))
		for _, position := range question.RolePositions {
			if err := text("role_ref", position.RoleRef); err != nil {
				return SemanticQuestionsV1{}, err
			}
			if !roles[position.RoleRef] {
				return SemanticQuestionsV1{}, fmt.Errorf("semantic question role %q has no supplied ballot operand", position.RoleRef)
			}
			refs, err := bindBallots(position.RoleRef, position.BallotRefs)
			if err != nil {
				return SemanticQuestionsV1{}, err
			}
			if err := text("position", position.Position); err != nil {
				return SemanticQuestionsV1{}, err
			}
			if err := entries("qualification", position.Qualifications); err != nil {
				return SemanticQuestionsV1{}, err
			}
			positions = append(positions, SemanticRolePosition{
				RoleRef: position.RoleRef, BallotRefs: refs, Position: position.Position,
				Qualifications: slices.Clone(position.Qualifications),
			})
		}
		dependencies := make([]SemanticQuestionDependency, 0, len(question.Dependencies))
		for _, dependency := range question.Dependencies {
			if err := text("dependency question_ref", dependency.QuestionRef); err != nil {
				return SemanticQuestionsV1{}, err
			}
			if err := text("dependency condition", dependency.Condition); err != nil {
				return SemanticQuestionsV1{}, err
			}
			dependencies = append(dependencies, dependency)
		}
		value.Questions = append(value.Questions, SemanticQuestion{
			QuestionRef: question.QuestionRef, Text: question.Text, Premise: question.Premise,
			AskingNowReason: question.AskingNowReason, FindingRefs: slices.Clone(question.FindingRefs),
			SupportRefs: support, OfferedOutcomes: outcomes, RolePositions: positions,
			Dependencies: dependencies,
		})
	}
	return value, nil
}

// ValidateAdmittedSemanticQuestions applies the captured local-reference policy
// to one freshly decoded questionnaire. Question and outcome identities are
// unique across the response, findings resolve to the supplied selected set,
// and dependencies resolve to other submitted questions. Questions are not a
// finding partition, cycles between questions are valid, and no ranking,
// semantic-equivalence or usefulness judgment occurs. It neither decodes the
// response again nor certifies the supplied findings.
func ValidateAdmittedSemanticQuestions(value SemanticQuestionsV1, findings []string) error {
	known := make(map[string]bool, len(findings))
	for _, finding := range findings {
		known[finding] = true
	}
	identities := make(map[string]bool, len(value.Questions))
	questions := make(map[string]bool, len(value.Questions))
	for _, question := range value.Questions {
		if identities[question.QuestionRef] {
			return fmt.Errorf("semantic questions repeat local identity %q", question.QuestionRef)
		}
		identities[question.QuestionRef] = true
		questions[question.QuestionRef] = true
		for _, outcome := range question.OfferedOutcomes {
			if identities[outcome.OutcomeRef] {
				return fmt.Errorf("semantic questions repeat local identity %q", outcome.OutcomeRef)
			}
			identities[outcome.OutcomeRef] = true
		}
		for _, finding := range question.FindingRefs {
			if !known[finding] {
				return fmt.Errorf("semantic question finding %q is not in the selected findings", finding)
			}
		}
	}
	for _, question := range value.Questions {
		for _, dependency := range question.Dependencies {
			if dependency.QuestionRef == question.QuestionRef {
				return fmt.Errorf("semantic question %q depends on itself", question.QuestionRef)
			}
			if !questions[dependency.QuestionRef] {
				return fmt.Errorf("semantic question %q depends on unknown question %q", question.QuestionRef, dependency.QuestionRef)
			}
		}
	}
	return nil
}
