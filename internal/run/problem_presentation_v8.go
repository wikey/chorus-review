package run

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

// Problem portfolio and input values travel through the existing Framing,
// Options and interaction-outcome envelopes. Presentations retain the original
// contributions. Fresh operator answers use the captured response contracts.
const (
	problemPortfolioBriefV1       = "chorus-review.problem-portfolio-brief.v1"
	problemOptionsInputBriefV1    = "chorus-review.problem-options-input-brief.v1"
	problemOptionsInputArtifactV1 = "chorus-review.problem-options-input.v1"
	problemPortfolioArtifactV1    = "chorus-review.problem-portfolio.v1"
	problemOptionsOutcomeV1       = "chorus-review.problem-options-input-outcome.v1"
	problemPortfolioOutcomeV1     = "chorus-review.problem-portfolio-outcome.v1"
	problemOriginCounselV1        = "counsel_wave"
	problemContributionCounselV1  = "counsel"
)

// problemFieldLocationV1 addresses one original item or field in a
// contribution's original payload by RFC 6901 pointer. The payload ref
// navigates actual text; it is deliberately separate from the contribution's
// role-specific identity ref.
type problemFieldLocationV1 struct {
	PayloadRef store.ContentRef `json:"payload_ref"`
	Pointer    string           `json:"pointer"`
}

type problemFieldOriginV1 struct {
	ProblemRef string                 `json:"problem_ref"`
	Field      string                 `json:"field"`
	Location   problemFieldLocationV1 `json:"location"`
}

type problemOriginalItemV1 struct {
	ItemRef    string                 `json:"item_ref"`
	Kind       string                 `json:"kind"`
	ProblemRef string                 `json:"problem_ref,omitempty"`
	Location   problemFieldLocationV1 `json:"location"`
}

// problemOriginalBundleV1 presents one proposed bundle as a
// joint-consideration suggestion separate from its member assessments:
// the bundle's own identity, its member item references, and original
// payload pointers to its rationale and boundaries. Member priorities,
// effort estimates and dispositions stay attributable to the members in
// the item inventory; nothing here replaces them with a bundle-wide
// rating. Bundles never become candidate Problems.
type problemOriginalBundleV1 struct {
	BundleRef  string                 `json:"bundle_ref"`
	ItemRefs   []string               `json:"item_refs"`
	Rationale  problemFieldLocationV1 `json:"rationale"`
	Boundaries problemFieldLocationV1 `json:"boundaries"`
	Location   problemFieldLocationV1 `json:"location"`
}

// problemPresentedFindingV1 carries one selected finding into the authoring
// briefs: its stable identity and its canonical concern, in recorded order.
// The concern is captured context for navigation and authoring, not Counsel
// output and not a Problem identity; an absent canonical concern stays an
// honest empty value. The editable display prompts own how these are rendered
// conversationally, including concern-based presentation titles.
type problemPresentedFindingV1 struct {
	FindingRef string `json:"finding_ref"`
	Concern    string `json:"concern"`
}

// problemOriginalContributionV1 presents one original Counsel contribution.
// ContributionRef identifies the role's admission for provenance and base
// selection. PayloadRef and Payload retain the complete original for display,
// and field pointers address its actual text. Candidate projects the proposed
// Problem work without inventing selected advice, Instructions or exclusions.
type problemOriginalContributionV1 struct {
	Kind                 string                               `json:"kind"`
	ContributionRef      store.ContentRef                     `json:"contribution_ref"`
	Role                 string                               `json:"role"`
	PayloadRef           store.ContentRef                     `json:"payload_ref"`
	Payload              json.RawMessage                      `json:"payload"`
	Candidate            deliberate.ProblemPortfolioCandidate `json:"candidate"`
	StrategyOrigin       *problemFieldLocationV1              `json:"strategy_origin,omitempty"`
	CountRationaleOrigin *problemFieldLocationV1              `json:"count_rationale_origin,omitempty"`
	ProblemOrigins       []problemFieldOriginV1               `json:"problem_origins"`
	Items                []problemOriginalItemV1              `json:"items"`
	Bundles              []problemOriginalBundleV1            `json:"bundles"`
}

type problemPortfolioBriefWireV1 struct {
	Schema         string           `json:"schema"`
	InteractionRef string           `json:"interaction_ref"`
	StageRef       string           `json:"stage_ref"`
	StepRef        string           `json:"step_ref"`
	Family         string           `json:"family"`
	Origin         string           `json:"origin"`
	OriginRoot     store.ContentRef `json:"origin_root"`
	// QuestionContext is the shared captured Questions view: the presented
	// questions in recorded order and the operator's verbatim answers,
	// projected from the captured presented-question and answer roots. It is
	// nil when Questions were disabled (the key stays absent), and non-nil
	// with an empty question list when Questions ran and presented none. Its
	// question-to-finding links aid navigation only and never establish
	// answer sufficiency; answers keep their qualifications verbatim.
	QuestionContext   *request.CounselSemanticContext `json:"question_context,omitempty"`
	PresentedFindings []problemPresentedFindingV1     `json:"presented_findings"`
	Contributions     []problemOriginalContributionV1 `json:"contributions"`
	Actions           []string                        `json:"actions"`
	DisplayPrompt     store.ContentRef                `json:"display_prompt"`
	ResponseSchema    store.ContentRef                `json:"response_schema"`
}

type problemOptionsInputBriefWireV1 struct {
	Schema           string           `json:"schema"`
	InteractionRef   string           `json:"interaction_ref"`
	StageRef         string           `json:"stage_ref"`
	StepRef          string           `json:"step_ref"`
	Family           string           `json:"family"`
	Origin           string           `json:"origin"`
	OriginRoot       store.ContentRef `json:"origin_root"`
	FramingOutputRef store.ContentRef `json:"framing_output_ref"`
	PresentedWorkRef store.ContentRef `json:"presented_work_ref"`
	// QuestionContext carries the same shared captured Questions view as the
	// portfolio brief: presented questions in recorded order with verbatim
	// operator answers, navigation-only finding links, nil only when
	// Questions were disabled.
	QuestionContext   *request.CounselSemanticContext `json:"question_context,omitempty"`
	PresentedFindings []problemPresentedFindingV1     `json:"presented_findings"`
	Contributions     []problemOriginalContributionV1 `json:"contributions"`
	Actions           []string                        `json:"actions"`
	DisplayPrompt     store.ContentRef                `json:"display_prompt"`
	ResponseSchema    store.ContentRef                `json:"response_schema"`
	ChosenAnswers     *chosenAnswersNoticeV1          `json:"chosen_answers,omitempty"`
}

type chosenAnswersNoticeV1 struct {
	SettledProblem string `json:"settled_problem"`
	AllBound       string `json:"all_bound"`
}

// problemPortfolioAcceptedAnswerV8 is the once-normalized admitted value
// stored inside the single interaction_answered answer blob for the native
// Problem portfolio cue. It keeps the logical external response as JSON
// (including explicitly supplied empty arrays that typed remarshaling would
// drop) together with the normalized final work and every bound root
// completion needs. It is referenced by the answered event itself, so
// completion never re-materializes admitted work or depends on the original
// presentation or Counsel availability. Stop records no work.
type problemPortfolioAcceptedAnswerV8 struct {
	CueSchema          string                         `json:"cue_schema"`
	InteractionRef     string                         `json:"interaction_ref"`
	Response           json.RawMessage                `json:"response"`
	Origin             string                         `json:"origin"`
	OriginRoot         store.ContentRef               `json:"origin_root"`
	PresentationRef    store.ContentRef               `json:"presentation_ref"`
	FramingInputRef    store.ContentRef               `json:"framing_input_ref"`
	SelectionRef       store.ContentRef               `json:"selection_ref"`
	ConfigurationRef   store.ContentRef               `json:"configuration_ref"`
	FramingStrategy    string                         `json:"framing_strategy"`
	OptionsEnabled     bool                           `json:"options_enabled"`
	ProblemPortfolio   *deliberate.ProblemPortfolioV1 `json:"problem_portfolio,omitempty"`
	BuildProblemRefs   []string                       `json:"build_problem_refs"`
	BoundCandidateRefs []store.ContentRef             `json:"bound_candidate_refs"`
}

// problemOptionsAcceptedAnswerV8 is the once-normalized admitted value stored
// inside the single interaction_answered answer blob for the native Options
// cue: the raw response bytes, the normalized final portfolio, the ordered
// complete submitted inputs and the ordinary allocated exploration pairs
// recorded by the fresh Choice A check, plus every bound completion root.
// Later builders project these recorded values; none re-runs scarcity
// eligibility or re-admits the answer. Stop records no materialized work.
type problemOptionsAcceptedAnswerV8 struct {
	CueSchema        string                             `json:"cue_schema"`
	InteractionRef   string                             `json:"interaction_ref"`
	Response         json.RawMessage                    `json:"response"`
	Origin           string                             `json:"origin"`
	OriginRoot       store.ContentRef                   `json:"origin_root"`
	PresentationRef  store.ContentRef                   `json:"presentation_ref"`
	FramingStrategy  string                             `json:"framing_strategy"`
	FramingOutputRef store.ContentRef                   `json:"framing_output_ref"`
	FramingInputRef  store.ContentRef                   `json:"framing_input_ref"`
	SelectionRef     store.ContentRef                   `json:"selection_ref"`
	ConfigurationRef store.ContentRef                   `json:"configuration_ref"`
	ProblemPortfolio *deliberate.ProblemPortfolioV1     `json:"problem_portfolio,omitempty"`
	Inputs           []deliberate.ProblemOptionsInputV1 `json:"inputs"`
	AllocatedTilts   [][]deliberate.ProblemDirectionRef `json:"allocated_tilts"`
	Action           string                             `json:"action,omitempty"`
	ChosenAnswers    []deliberate.ChosenProblemAnswerV2 `json:"chosen_answers,omitempty"`
}

// problemCandidateSources projects the presented contributions' partial
// candidates into the materializer's candidate inventory, keyed by the
// role-specific contribution identity. Equal payload bytes from two roles
// never merge identity here.
func problemCandidateSources(contributions []problemOriginalContributionV1) []deliberate.ProblemCandidateSource {
	sources := make([]deliberate.ProblemCandidateSource, 0, len(contributions))
	for _, contribution := range contributions {
		sources = append(sources, deliberate.ProblemCandidateSource{Ref: contribution.ContributionRef, Candidate: contribution.Candidate})
	}
	return sources
}

// presentedProblemCounselItems projects the presented original inventory the
// Options-input response's provenance pairs must come from. Item locations
// retain their original meaning and role-specific contribution identity.
// This is reference binding for new provenance, not advice adjudication.
func presentedProblemCounselItems(contributions []problemOriginalContributionV1) []deliberate.CounselItemRef {
	items := []deliberate.CounselItemRef{}
	for _, contribution := range contributions {
		for _, item := range contribution.Items {
			items = append(items, deliberate.CounselItemRef{ContributionRef: contribution.ContributionRef, ItemRef: item.ItemRef})
		}
	}
	return items
}

func problemCounselLocation(payload store.ContentRef, pointer string) problemFieldLocationV1 {
	return problemFieldLocationV1{PayloadRef: payload, Pointer: pointer}
}

// presentProblemCounselContributionV2 projects recorded typed Counsel. The
// AdmissionRef identifies the role's contribution. Payload locations address
// the original text. Perspective is not portfolio strategy. Assessments and
// advice remain in the complete original, not operator Instructions. The v2
// item has no purpose/outcome/boundaries prose, so each projected candidate
// leaves those pointers absent instead of filling them. Every assessed item
// projects regardless of disposition: Options candidates and defer or
// won't-do items stay in the candidate inventory, none filtered. Bundles are
// joint-consideration groupings of items, not Problem identity: each bundle
// is presented separately with its own identity, member references and
// original rationale/boundaries pointers, and joins the item inventory so a
// newly submitted bundle provenance reference resolves at the existing fresh
// response boundary.
func presentProblemCounselContributionV2(role counselRoleResultV8, payload deliberate.ProblemCounselV2, original []byte) (problemOriginalContributionV1, error) {
	contribution := problemOriginalContributionV1{
		Kind:            problemContributionCounselV1,
		ContributionRef: role.AdmissionRef,
		Role:            role.RoleID,
		PayloadRef:      role.ResponseRef,
		Payload:         append(json.RawMessage(nil), original...),
		Candidate:       deliberate.ProblemPortfolioCandidate{Problems: make([]deliberate.ProblemCandidate, 0, len(payload.Items))},
		ProblemOrigins:  []problemFieldOriginV1{},
		Items:           []problemOriginalItemV1{{ItemRef: payload.Perspective.ItemRef, Kind: "perspective", Location: problemCounselLocation(role.ResponseRef, "/perspective")}},
		Bundles:         []problemOriginalBundleV1{},
	}
	for i, item := range payload.Items {
		contribution.Candidate.Problems = append(contribution.Candidate.Problems, deliberate.ProblemCandidate{
			ProblemRef:  item.ItemRef,
			FindingRefs: slices.Clone(item.FindingRefs),
			Disposition: item.Disposition.Value, DispositionRationale: &item.Disposition.Rationale,
		})
		base := fmt.Sprintf("/items/%d", i)
		contribution.Items = append(contribution.Items, problemOriginalItemV1{ItemRef: item.ItemRef, Kind: "problem", ProblemRef: item.ItemRef, Location: problemCounselLocation(role.ResponseRef, base)})
		for j, advice := range item.Advice {
			contribution.Items = append(contribution.Items, problemOriginalItemV1{ItemRef: advice.ItemRef, Kind: "advice", ProblemRef: item.ItemRef, Location: problemCounselLocation(role.ResponseRef, fmt.Sprintf("%s/advice/%d", base, j))})
		}
		for _, mapped := range []struct{ field, pointer string }{
			{"problem_ref", base}, {"finding_refs", base + "/finding_refs"},
			{"disposition", base + "/disposition/value"}, {"disposition_rationale", base + "/disposition/rationale"},
			{"resolution_basis", base + "/resolution_basis"}, {"priority", base + "/priority/value"},
			{"priority_rationale", base + "/priority/rationale"}, {"effort", base + "/effort/estimate"},
		} {
			contribution.ProblemOrigins = append(contribution.ProblemOrigins, problemFieldOriginV1{ProblemRef: item.ItemRef, Field: mapped.field, Location: problemCounselLocation(role.ResponseRef, mapped.pointer)})
		}
	}
	for i, bundle := range payload.Bundles {
		base := fmt.Sprintf("/bundles/%d", i)
		contribution.Bundles = append(contribution.Bundles, problemOriginalBundleV1{
			BundleRef:  bundle.BundleRef,
			ItemRefs:   slices.Clone(bundle.ItemRefs),
			Rationale:  problemCounselLocation(role.ResponseRef, base+"/rationale"),
			Boundaries: problemCounselLocation(role.ResponseRef, base+"/boundaries"),
			Location:   problemCounselLocation(role.ResponseRef, base),
		})
		contribution.Items = append(contribution.Items, problemOriginalItemV1{ItemRef: bundle.BundleRef, Kind: "bundle", Location: problemCounselLocation(role.ResponseRef, base)})
	}
	return contribution, nil
}

// problemOriginViewsV8 is the assembled native presentation for one origin.
type problemOriginViewsV8 struct {
	Origin          string
	OriginRoot      store.ContentRef
	Contributions   []problemOriginalContributionV1
	Findings        []string
	FramingInputRef store.ContentRef
	SelectionRef    store.ContentRef
	// QuestionContext is the wave's captured shared Questions view: the
	// projected snapshot, never re-derived from the questionnaire or answer
	// packet documents at presentation time. Nil only when Questions were
	// disabled.
	QuestionContext *request.CounselSemanticContext
	// PresentedFindings is the expanded item inventory shared by both
	// authoring briefs: each selected finding's stable identity and captured
	// canonical concern, in recorded order, so covered concerns stay
	// inspectable per assessed item and concern-based navigation titles can
	// be computed without re-reading the Framing input documents.
	PresentedFindings []problemPresentedFindingV1
}

// presentProblemOriginViewsV8 assembles the interaction from the recorded
// Counsel wave and Framing input. Original payloads and role attribution are
// projected directly rather than admitted again.
func presentProblemOriginViewsV8(reader *store.Store, state State, resolution ConfigurationResolutionV8, origin string, originRoot store.ContentRef) (problemOriginViewsV8, error) {
	fail := func(err error) (problemOriginViewsV8, error) { return problemOriginViewsV8{}, err }
	views := problemOriginViewsV8{Origin: origin, OriginRoot: originRoot}
	switch origin {
	case problemOriginCounselV1:
		wave, e := readJSON[counselWaveResultV8](reader, originRoot)
		if e != nil {
			return fail(e)
		}
		views.QuestionContext = wave.QuestionContext
		for _, role := range wave.Roles {
			original, e := reader.ReadBlob(role.ResponseRef)
			if e != nil {
				return fail(e)
			}
			var payload deliberate.ProblemCounselV2
			if e = json.Unmarshal(original, &payload); e != nil {
				return fail(e)
			}
			contribution, e := presentProblemCounselContributionV2(role, payload, original)
			if e != nil {
				return fail(e)
			}
			views.Contributions = append(views.Contributions, contribution)
		}
	default:
		return fail(errors.New("problem origin is not a captured upstream source kind"))
	}
	choice := stepByRef(&state, "framing_input")
	if choice == nil {
		return fail(errors.New("problem origin Framing input is unavailable"))
	}
	inputRef, hasInput := publishedStepOutput(choice, deliberate.FramingInputSchemaV2)
	selectionRef, hasSelection := publishedStepOutput(choice, framingInputFamilyV8.ResultType)
	if !hasInput || !hasSelection {
		return fail(errors.New("problem origin Framing selection is unavailable"))
	}
	views.FramingInputRef, views.SelectionRef = inputRef, selectionRef
	input, e := readJSON[deliberate.FramingInputV2](reader, inputRef)
	if e != nil {
		return fail(e)
	}
	for _, finding := range input.Findings {
		views.Findings = append(views.Findings, finding.Finding.StableFindingRef)
		concern, _ := finding.Finding.CanonicalizedFields["concern"].(string)
		views.PresentedFindings = append(views.PresentedFindings, problemPresentedFindingV1{FindingRef: finding.Finding.StableFindingRef, Concern: concern})
	}
	return views, nil
}

// readProblemPortfolioOriginV8 locates the published wave of completed Counsel
// for the portfolio interaction.
func readProblemPortfolioOriginV8(reader *store.Store, state State, resolution ConfigurationResolutionV8) (problemOriginViewsV8, error) {
	fail := func(err error) (problemOriginViewsV8, error) { return problemOriginViewsV8{}, err }
	counsel := stepByRef(&state, "framing_counsel")
	if counsel == nil || counsel.Status != "completed" {
		return fail(errors.New("portfolio lacks completed Counsel"))
	}
	ref, found := publishedStepOutput(counsel, "chorus-review.counsel-wave.v1")
	if !found {
		return fail(errors.New("portfolio Counsel wave is unavailable"))
	}
	return presentProblemOriginViewsV8(reader, state, resolution, problemOriginCounselV1, ref)
}
