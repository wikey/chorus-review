package run

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	productschema "github.com/wikey/chorus-review/schemas"
)

func Test051QuestionInitialCapture(t *testing.T) {
	for _, profile := range []string{"aria", "contrasto", "ode"} {
		t.Run(profile, func(t *testing.T) {
			root := t.TempDir()
			input, _ := managedAuthoritySingInputFor(t, root, profile, "design-review")
			if input.testPrepared != nil || input.Selection.ProfileID != profile {
				t.Fatal("expected public ID-only selection")
			}
			result, err := (Service{}).Sing(context.Background(), input)
			if err != nil || result.Run == nil {
				t.Fatalf("initial capture: %+v %v", result, err)
			}
			state := readRunState(t, *result.Run)
			if state.PendingInteraction == nil || state.ReviewControl.CompletedReviewRef == nil || stepByRef(&state, "framing_input") == nil || stepByRef(&state, "framing_questions") != nil {
				t.Fatal("expected completed Review at Framing input before Questions")
			}
			reader := mustReader(t, *result.Run)
			raw, err := reader.ReadBlob(state.Configuration.Resolution.Content)
			if err != nil {
				t.Fatal(err)
			}
			resolution, err := DecodeConfigurationResolutionV8(raw)
			if err != nil {
				t.Fatal(err)
			}
			role := "systems_architect"
			if profile == "aria" {
				role = "generalist"
			}
			if resolution.EffectiveProfile.QuestionReviewRole != role || resolution.EffectiveProfile.ProfileID != profile {
				t.Fatalf("captured selection: %+v", resolution.EffectiveProfile)
			}
			check := func(captured ConfigurationResolutionV8) {
				t.Helper()
				for kind, path := range map[string]string{
					"semantic-framing-questions-v1":            "semantic-framing-questions-v1.schema.json",
					"semantic-framing-questions-generation-v1": "generation/semantic-framing-questions-v1.shared.schema.json",
					"framing-text-answers-v1":                  "framing-text-answers-v1.schema.json",
				} {
					want, err := productschema.Read(path)
					if err != nil {
						t.Fatal(err)
					}
					ref, got, err := capturedForwardSchema(reader, captured, kind)
					if err != nil || !bytes.Equal(got, want) || ref != contentRefForCapturedBytes(want) {
						t.Fatalf("captured %s: %v", kind, err)
					}
				}
				for kind, id := range map[catalog.PromptKind]string{
					catalog.PromptKindFramingQuestionGeneration: "framing-question-generation-v1",
					catalog.PromptKindFramingQuestionsDisplay:   "framing-semantic-questions-display-v1",
					catalog.PromptKindFramingCounsel:            "framing-problem-counsel-v1",
				} {
					found := false
					for _, p := range captured.PromptBindings {
						if p.PromptKind != kind {
							continue
						}
						want, err := os.ReadFile(productTestPath(t, "config/review-semantics-source/prompts/"+id+".md"))
						if err != nil {
							t.Fatal(err)
						}
						got, err := reader.ReadBlob(p.Content)
						if err != nil || found || p.PromptID != id || !bytes.Equal(got, want) {
							t.Fatalf("captured prompt %s: %+v %v", kind, p, err)
						}
						found = true
					}
					if !found {
						t.Fatalf("missing captured prompt %s", kind)
					}
				}
			}
			check(resolution)
			for _, name := range []string{"input", "config-home", "bundle"} {
				if err := os.RemoveAll(filepath.Join(root, name)); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Remove(filepath.Join(root, "review-bundle.yaml")); err != nil {
				t.Fatal(err)
			}
			reopened := readRunState(t, *result.Run)
			if reopened.Configuration.Resolution.Content != state.Configuration.Resolution.Content || reopened.PendingInteraction == nil || reopened.PendingInteraction.InteractionRef != state.PendingInteraction.InteractionRef {
				t.Fatal("recorded selection changed after live input deletion")
			}
			after, err := reader.ReadBlob(reopened.Configuration.Resolution.Content)
			if err != nil || !bytes.Equal(after, raw) {
				t.Fatalf("recorded resolution changed: %v", err)
			}
			captured, err := DecodeConfigurationResolutionV8(after)
			if err != nil {
				t.Fatal(err)
			}
			check(captured)
		})
	}
}
