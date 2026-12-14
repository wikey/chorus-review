package run

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

const optionChoiceBriefV3 = "chorus-review.option-choice-brief.v3"
const optionChoiceOutcomeV3 = "chorus-review.option-choice-outcome.v3"
const optionChoiceOutcomeV4 = "chorus-review.option-choice-outcome.v4"

type optionChoiceEvaluationV3 struct {
	EvaluatorMemberRef  string            `json:"evaluator_member_ref"`
	EvaluationResultRef store.ContentRef  `json:"evaluation_result_ref"`
	SelectedValueRef    store.ContentRef  `json:"selected_value_ref"`
	Authorship          string            `json:"authorship"`
	Classifications     map[string]string `json:"classifications"`
	Rationale           string            `json:"rationale"`
}
type optionChoiceOfferV3 struct {
	CandidateRef         string                      `json:"candidate_ref"`
	Solution             deliberate.OptionSolutionV3 `json:"solution"`
	GenerationResultRef  store.ContentRef            `json:"generation_result_ref"`
	SelectedValueRef     store.ContentRef            `json:"selected_value_ref"`
	AssignmentRef        store.ContentRef            `json:"assignment_ref"`
	Authorship           string                      `json:"authorship"`
	OperatorResponseRef  *store.ContentRef           `json:"operator_response_ref,omitempty"`
	EvaluationResultRefs []store.ContentRef          `json:"evaluation_result_refs"`
	Evaluations          []optionChoiceEvaluationV3  `json:"evaluations"`
}
type optionChoiceUnitV3 struct {
	UnitRef         string                `json:"unit_ref"`
	UnitIndex       int                   `json:"unit_index"`
	FrameContentRef store.ContentRef      `json:"frame_content_ref"`
	SourceAliases   []string              `json:"source_aliases"`
	Offers          []optionChoiceOfferV3 `json:"offers"`
}
type optionChoiceBriefWireV3 struct {
	Schema                 string               `json:"schema"`
	InteractionRef         string               `json:"interaction_ref"`
	StageRef               string               `json:"stage_ref"`
	StepRef                string               `json:"step_ref"`
	Family                 string               `json:"family"`
	OptionsFrameRef        store.ContentRef     `json:"options_frame_ref"`
	OptionsInputOutcomeRef store.ContentRef     `json:"options_input_outcome_ref"`
	GenerationWaveRef      store.ContentRef     `json:"generation_wave_ref"`
	EvaluationWaveRef      *store.ContentRef    `json:"evaluation_wave_ref,omitempty"`
	Units                  []optionChoiceUnitV3 `json:"units"`
	Actions                []string             `json:"actions"`
	DisplayPrompt          store.ContentRef     `json:"display_prompt"`
	ResponseSchema         store.ContentRef     `json:"response_schema"`
}

// Offers follow the closed stages' published waves, never an unselected or
// latest attempt. Solutions and judgments retain their admitted values.
func selectedOptionChoiceOffersV8(reader *store.Store, log ReducedRunLog, state State, resolution ConfigurationResolutionV8, selected selectedOptionsFrameV8, cross bool) (optionChoiceBriefWireV3, error) {
	fail := func(err error) (optionChoiceBriefWireV3, error) { return optionChoiceBriefWireV3{}, err }
	generation := stepByRef(&state, "options_generate")
	closed, ok := log.Steps["options_generate"]
	if !ok || generation == nil || generation.Status != "completed" || closed.Status != "closed" || closed.Outcome != "completed" {
		return fail(errors.New("Options choice requires closed candidate generation"))
	}
	generationRef, published := publishedStepOutput(generation, optionsGenerationWaveV2)
	if !published {
		return fail(errors.New("Options choice lacks its published candidate wave"))
	}
	wave, err := readJSON[optionsGenerationWaveWireV2](reader, generationRef)
	if err != nil {
		return fail(err)
	}
	result := optionChoiceBriefWireV3{Schema: optionChoiceBriefV3, StageRef: "options", StepRef: "option_choice", Family: "option_choice", OptionsFrameRef: selected.FrameRef, OptionsInputOutcomeRef: selected.OutcomeRef, GenerationWaveRef: generationRef, Units: []optionChoiceUnitV3{}, Actions: []string{"select", "stop"}}
	unitIndexes := map[string]int{}
	for i, content := range selected.Contents {
		if i >= len(selected.ContentRefs) {
			return fail(errors.New("Options choice lacks its submitted Problem input reference"))
		}
		unitIndexes[content.Problem.ProblemRef] = i
		result.Units = append(result.Units, optionChoiceUnitV3{UnitRef: content.Problem.ProblemRef, UnitIndex: i, FrameContentRef: selected.ContentRefs[i], SourceAliases: []string{}, Offers: []optionChoiceOfferV3{}})
	}
	// Completion records each Problem's members in original assignment order.
	memberNumbers := make([]int, len(result.Units))
	for _, ref := range wave.ResultRefs {
		value, err := readJSON[optionsGenerationResultWireV2](reader, ref)
		if err != nil {
			return fail(err)
		}
		unitIndex, found := unitIndexes[value.UnitRef]
		if !found {
			return fail(errors.New("Options candidate lacks its submitted Problem input"))
		}
		memberNumbers[unitIndex]++
		memberNumber := memberNumbers[unitIndex]
		unit := &result.Units[unitIndex]
		if memberNumber == 1 {
			aliases, err := capturedOptionsSourceAliasesV8(reader, value.RequestRef)
			if err != nil {
				return fail(err)
			}
			unit.SourceAliases = aliases
		}
		selectedValue, err := readJSON[optionsCandidatesResponseV8](reader, value.SelectedValueRef)
		if err != nil {
			return fail(err)
		}
		for number, candidate := range selectedValue.Candidates {
			unit.Offers = append(unit.Offers, optionChoiceOfferV3{CandidateRef: fmt.Sprintf("unit-%d-member-%d-candidate-%d", unitIndex+1, memberNumber, number+1), Solution: candidate.solutionV3(), GenerationResultRef: ref, SelectedValueRef: value.SelectedValueRef, AssignmentRef: value.AssignmentRef, Authorship: value.Authorship, OperatorResponseRef: value.OperatorResponseRef, EvaluationResultRefs: []store.ContentRef{}, Evaluations: []optionChoiceEvaluationV3{}})
		}
	}
	if cross {
		evaluation := stepByRef(&state, "options_evaluate")
		finished, exists := log.Steps["options_evaluate"]
		if !exists || evaluation == nil || evaluation.Status != "completed" || finished.Status != "closed" || finished.Outcome != "completed" {
			return fail(errors.New("Options choice requires closed evaluation"))
		}
		evalRef, published := publishedStepOutput(evaluation, optionsEvaluationWaveV2)
		if !published {
			return fail(errors.New("Options choice lacks its published evaluation wave"))
		}
		evalWave, err := readJSON[optionsEvaluationWaveWireV2](reader, evalRef)
		if err != nil {
			return fail(err)
		}
		for _, ref := range evalWave.ResultRefs {
			evaluated, err := readJSON[optionsEvaluationResultWireV2](reader, ref)
			if err != nil {
				return fail(err)
			}
			actual, err := readJSON[optionsEvaluationsResponseV8](reader, evaluated.SelectedValueRef)
			if err != nil {
				return fail(err)
			}
			for _, item := range actual.Evaluations {
				for u := range result.Units {
					for o := range result.Units[u].Offers {
						offer := &result.Units[u].Offers[o]
						if offer.CandidateRef == item.CandidateRef {
							offer.EvaluationResultRefs = append(offer.EvaluationResultRefs, ref)
							offer.Evaluations = append(offer.Evaluations, optionChoiceEvaluationV3{EvaluatorMemberRef: evaluated.MemberRef, EvaluationResultRef: ref, SelectedValueRef: evaluated.SelectedValueRef, Authorship: evaluated.Authorship, Classifications: item.Classifications, Rationale: item.Rationale})
						}
					}
				}
			}
		}
		result.EvaluationWaveRef = &evalRef
	}
	return result, nil
}

func capturedOptionsSourceAliasesV8(reader *store.Store, ref store.ContentRef) ([]string, error) {
	wire, err := reader.ReadBlob(ref)
	if err != nil {
		return nil, err
	}
	envelope, err := request.DecodeCapturedExecutorRequestV8(wire)
	if err != nil {
		return nil, err
	}
	if len(envelope.RequestSuffixParts) < 2 {
		return nil, errors.New("Options candidate request lacks its captured task")
	}
	var semantic request.OptionsGenerationInputV8
	if err := json.Unmarshal(envelope.RequestSuffixParts[1].Content, &semantic); err != nil {
		return nil, err
	}
	aliases := make([]string, len(semantic.SourceLocations))
	for i, location := range semantic.SourceLocations {
		aliases[i] = location.Alias
	}
	return aliases, nil
}
