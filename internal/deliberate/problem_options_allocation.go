package deliberate

import "errors"

// ProblemDirectionRef identifies one supplied exploration selection for a Problem.
// It replaces the compiler factor/direction identity, not the selected meaning.
type ProblemDirectionRef struct {
	ProblemRef  string `json:"problem_ref"`
	GuidanceRef string `json:"guidance_ref"`
}

// AllocateProblemOptionsAssignedTilts allocates the first distinct exploration
// references in admitted selection order. Restrictions are binding input, not
// assignment slots. Explicit general exploration counts once like any other ref.
func AllocateProblemOptionsAssignedTilts(input ProblemOptionsInputV1, members int) ([]ProblemDirectionRef, error) {
	if members < 1 {
		return nil, errors.New("assigned Options requires fixed members")
	}
	allocated := []ProblemDirectionRef{}
	seen := map[string]bool{}
	for _, guidance := range input.Guidance {
		if guidance.Use != "exploration" || seen[guidance.GuidanceRef] {
			continue
		}
		seen[guidance.GuidanceRef] = true
		allocated = append(allocated, ProblemDirectionRef{ProblemRef: input.Problem.ProblemRef, GuidanceRef: guidance.GuidanceRef})
		if len(allocated) == members {
			return allocated, nil
		}
	}
	return nil, errors.New("assigned Options lacks enough distinct supplied exploration references")
}
