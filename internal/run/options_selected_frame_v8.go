package run

import (
	"errors"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/store"
)

// selectedOptionsFrameV8 is the projection of one *completed* direct native
// Options input selection from its published frame, full submitted inputs,
// portfolio and outcome, plus the ordinary allocated exploration pairs
// recorded in the accepted answer blob reachable from the published frame.
type selectedOptionsFrameV8 struct {
	Frame             optionsFrameWireV2
	FrameRef          store.ContentRef
	Origin            string
	OriginRoot        store.ContentRef
	Work              deliberate.ProblemPortfolioV1
	WorkRef           store.ContentRef
	Contents          []deliberate.ProblemOptionsInputV1
	ContentRefs       []store.ContentRef
	AllocatedTilts    [][]deliberate.ProblemDirectionRef
	Outcome           interactionOutcomeV2
	OutcomeRef        store.ContentRef
	AcceptedAnswerRef store.ContentRef
}

// readSelectedOptionsFrameV8 projects one completed direct native Options
// input selection from the published frame, its full submitted inputs, the
// selected portfolio and the outcome. The allocated exploration pairs come
// from the accepted answer blob the published frame names, so the original
// presentation, the Counsel wave and the proposal need not remain available;
// no admitted value is re-compared, re-materialized or re-validated here, and
// this reader makes no operator choice.
func readSelectedOptionsFrameV8(reader *store.Store, log ReducedRunLog, state State, resolution ConfigurationResolutionV8) (selectedOptionsFrameV8, error) {
	fail := func(err error) (selectedOptionsFrameV8, error) { return selectedOptionsFrameV8{}, err }
	step := stepByRef(&state, "options_input")
	closed, ok := log.Steps["options_input"]
	if !ok || step == nil || step.Status != "completed" || closed.Status != "closed" || closed.Outcome != "completed" {
		return fail(errors.New("Options generation lacks a directly completed input selection"))
	}
	frameRef, hasFrame := publishedStepOutput(step, optionsFrameV2)
	outcomeRef, hasOutcome := publishedStepOutput(step, problemOptionsOutcomeV1)
	if !hasFrame || !hasOutcome {
		return fail(errors.New("Options generation lacks its published selected frame/outcome"))
	}
	return readOptionsFrameV8(reader, frameRef, outcomeRef)
}

// The recorded frame owns full work and allocation. Call preparation reads this
// content only when a request has not already been published.
func readOptionsFrameV8(reader *store.Store, frameRef, outcomeRef store.ContentRef) (selectedOptionsFrameV8, error) {
	fail := func(err error) (selectedOptionsFrameV8, error) { return selectedOptionsFrameV8{}, err }
	frame, err := readJSON[optionsFrameWireV2](reader, frameRef)
	if err != nil {
		return fail(errors.Join(errors.New("Options selected frame is unavailable"), err))
	}
	if len(frame.Units) == 0 {
		return fail(errors.New("Options generation cannot infer build work from a no-build frame"))
	}
	contents := make([]deliberate.ProblemOptionsInputV1, 0, len(frame.Units))
	refs := make([]store.ContentRef, 0, len(frame.Units))
	for _, unit := range frame.Units {
		input, e := readJSON[deliberate.ProblemOptionsInputV1](reader, unit.ContentRef)
		if e != nil {
			return fail(e)
		}
		contents = append(contents, input)
		refs = append(refs, unit.ContentRef)
	}
	work, err := readJSON[deliberate.ProblemPortfolioV1](reader, frame.PortfolioRef)
	if err != nil {
		return fail(err)
	}
	// Project only the scheduling inputs recorded by admission. The logical
	// submission and normalized chosen answers are not part of this reader.
	answer, err := readJSON[struct {
		Origin         string                             `json:"origin"`
		OriginRoot     store.ContentRef                   `json:"origin_root"`
		AllocatedTilts [][]deliberate.ProblemDirectionRef `json:"allocated_tilts"`
	}](reader, frame.AcceptedAnswerRef)
	if err != nil {
		return fail(errors.Join(errors.New("Options selected frame lacks its accepted answer record"), err))
	}
	tilts := make([][]deliberate.ProblemDirectionRef, len(answer.AllocatedTilts))
	for i, pairs := range answer.AllocatedTilts {
		tilts[i] = append([]deliberate.ProblemDirectionRef{}, pairs...)
	}
	outcome, err := readJSON[interactionOutcomeV2](reader, outcomeRef)
	if err != nil {
		return fail(errors.Join(errors.New("Options selected outcome is unavailable"), err))
	}
	return selectedOptionsFrameV8{Frame: frame, FrameRef: frameRef, Origin: answer.Origin, OriginRoot: answer.OriginRoot, Work: work, WorkRef: frame.PortfolioRef, Contents: contents, ContentRefs: refs, AllocatedTilts: tilts, Outcome: outcome, OutcomeRef: outcomeRef, AcceptedAnswerRef: frame.AcceptedAnswerRef}, nil
}
