package run

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

// ChosenBriefSource locates a solution citation in its recorded source
// namespace. For an upstream alias, Evidence points to the captured root of
// that namespace, not to a file named by the alias.
type ChosenBriefSource struct {
	Alias    string
	Evidence store.ContentRef
	Content  []byte
}

func ResolveChosenBriefSources(reader CapturedBlobReader, unit deliberate.BriefOptionUnitV4) ([]ChosenBriefSource, error) {
	if unit.Origin.Kind != "chosen" || unit.Origin.OptionsInputAnswerRef == nil {
		return nil, fmt.Errorf("unit %q has no chosen answer reference", unit.UnitRef)
	}
	answer := *unit.Origin.OptionsInputAnswerRef
	data, err := reader.ReadBlob(answer)
	if err != nil {
		return nil, err
	}
	var accepted problemOptionsAcceptedAnswerV8
	if err := json.Unmarshal(data, &accepted); err != nil {
		return nil, err
	}
	if accepted.ProblemPortfolio == nil {
		return nil, fmt.Errorf("unit %q has no recorded final portfolio", unit.UnitRef)
	}
	var problem *deliberate.ProblemV1
	for i := range accepted.ProblemPortfolio.Problems {
		p := &accepted.ProblemPortfolio.Problems[i]
		if p.ProblemRef == unit.UnitRef {
			problem = p
			break
		}
	}
	if problem == nil || !reflect.DeepEqual(*problem, unit.WorkFrame.Problem) || !slices.ContainsFunc(accepted.ChosenAnswers, func(chosen deliberate.ChosenProblemAnswerV2) bool {
		return reflect.DeepEqual(chosen.Problem, *problem) && slices.Equal(chosen.Solution.SourceRefs, unit.Solution.SourceRefs)
	}) {
		return nil, fmt.Errorf("unit %q does not match its recorded chosen answer", unit.UnitRef)
	}
	var upstream []request.PresentedSourceV2
	out := make([]ChosenBriefSource, 0, len(unit.Solution.SourceRefs))
	for _, alias := range unit.Solution.SourceRefs {
		if alias == "selected-problem" {
			content, err := json.Marshal(problem)
			if err != nil {
				return nil, err
			}
			out = append(out, ChosenBriefSource{Alias: alias, Evidence: answer, Content: content})
			continue
		}
		if upstream == nil {
			upstream, err = optionsOriginalSourcesV8(reader, accepted.Origin, accepted.OriginRoot)
			if err != nil {
				return nil, err
			}
		}
		i := slices.IndexFunc(upstream, func(source request.PresentedSourceV2) bool { return source.Alias == alias })
		if i < 0 {
			return nil, fmt.Errorf("unit %q has no recorded source for %q", unit.UnitRef, alias)
		}
		out = append(out, ChosenBriefSource{Alias: alias, Evidence: accepted.OriginRoot, Content: upstream[i].Content})
	}
	return out, nil
}
