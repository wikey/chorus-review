package run

import "github.com/wikey/chorus-review/internal/store"

// Questions records each call beside its assignment. Select that input group
// before opening bodies so a retry does not depend on an earlier call's files.
func semanticQuestionCallInputsV8(inputs []ArtifactRef, assignment store.ContentRef) []ArtifactRef {
	selected := []ArtifactRef{}
	current := false
	for _, input := range inputs {
		if input.ArtifactType == AssignmentArtifactV1 {
			current = input.Content == assignment
		}
		if current {
			selected = append(selected, input)
		}
	}
	return selected
}
