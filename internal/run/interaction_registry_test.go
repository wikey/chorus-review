package run

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInteractionRegistryEqualsCanonicalTableAndHasNoAnswerConstructor(t *testing.T) {
	want := []string{"assignment_recovery", nativeOnwardPresentation, "review_control", "decision_frame", "option_choice", "implementation_disposition", "terminal_response"}
	if len(InteractionRegistry) != len(want) {
		t.Fatalf("registry=%#v", InteractionRegistry)
	}
	seen := map[string]bool{}
	for i, item := range InteractionRegistry {
		if item.Label != want[i] || seen[item.Label] || item.AnswerArtifact != "chorus-review.cue-response.v2" || item.Class == "recovery" && !item.CompleteRepair || item.Class == "operator_choice" && !item.ProductOwnedChoice {
			t.Fatalf("entry=%#v", item)
		}
		seen[item.Label] = true
	}
	for _, forbidden := range []string{"assignment_control", "review_resolution", "options_generation_resolution", "omit_assignment"} {
		if seen[forbidden] {
			t.Fatalf("forbidden interaction %s", forbidden)
		}
	}
	err := filepath.WalkDir("..", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		data, e := os.ReadFile(path)
		if e != nil {
			return e
		}
		text := string(data)
		for _, token := range []string{"constructOperatorChoiceAnswer", "submitOperatorChoiceAnswer", "assignment_control", "review_resolution", "options_generation_resolution", "omit_assignment", "chorus-review.cue-response.v1", "chorus-review.interaction-brief.v1"} {
			if strings.Contains(text, token) {
				t.Errorf("forbidden runtime token %s in %s", token, path)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
