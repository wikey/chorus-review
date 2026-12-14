package run

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

// Exercise the same attempt/restoration admission used by v8 dispatch against
// captured native managed Review and the subsequent Framing model request.
func exerciseNativeFixtureBindingTamper(t *testing.T) {
	root := t.TempDir()
	input, _ := managedAuthoritySingInputFor(t, root, "aria", "design-review")
	service := Service{}
	initial, e := service.Sing(context.Background(), input)
	if e != nil || initial.Run == nil {
		t.Fatalf("native managed ingress: %+v %v", initial, e)
	}
	path := *initial.Run
	state := readRunState(t, path)
	// The completed Review hands off factually during sing, so the Framing
	// input boundary is presented without the retired approval cue.
	if state.PendingInteraction == nil || stepByRef(&state, "framing_input") == nil || state.ReviewControl.CompletedReviewRef == nil || state.ReviewControl.ApprovedReviewRecordRef != nil {
		t.Fatalf("native managed completion did not present Framing input: %+v", state)
	}
	facts, e := readJSON[framingInputBriefV1](mustReader(t, path), state.PendingInteraction.Brief)
	if e != nil {
		t.Fatal(e)
	}
	selected := writeStructuredCue(t, root, "select-native.yaml", state.PendingInteraction.InteractionRef, map[string]any{"response_schema": framingInputResponseV2, "action": "use_presented", "presented_input_ref": facts.Facts.PresentedInputRef})
	result, e := service.Cue(context.Background(), CueInput{RunPath: path, AnswerPath: selected})
	if e != nil || result.Run == nil {
		t.Fatalf("native Framing selection: %+v %v", result, e)
	}
	state = readRunState(t, path)
	reader := mustReader(t, path)
	binding, e := readJSON[BundleBindingV1](reader, state.Configuration.BundleBinding.Content)
	if e != nil {
		t.Fatal(e)
	}
	raw, e := reader.ReadBlob(state.Configuration.Resolution.Content)
	if e != nil {
		t.Fatal(e)
	}
	resolution, e := DecodeConfigurationResolutionV8(raw)
	if e != nil || resolution.FixtureExecutionBinding == nil {
		t.Fatalf("captured native fixture resolution: %+v %v", resolution, e)
	}
	for _, stepName := range []string{"review", "framing_ballots"} {
		t.Run(stepName, func(t *testing.T) {
			step := stepByRef(&state, stepName)
			if step == nil {
				t.Fatalf("no native %s step", stepName)
			}
			found := false
			var env request.ExecutorRequestV8
			for _, in := range step.Inputs {
				if in.ArtifactType != request.ExecutorRequestSchemaV8 {
					continue
				}
				data, e := reader.ReadBlob(in.Content)
				if e != nil {
					t.Fatal(e)
				}
				env, e = request.DecodeExecutorRequestV8(data)
				if e != nil {
					t.Fatal(e)
				}
				found = true
				break
			}
			if !found || env.ConfigurationResolutionRef != state.Configuration.Resolution.Content || env.FixtureExecutionBinding == nil {
				t.Fatalf("no captured fixture-bound %s v8 request", stepName)
			}
			if _, e := validateFixtureAttemptAuthority(reader, env.Target, env, binding); e != nil {
				t.Fatalf("valid captured %s fixture authority rejected: %v", stepName, e)
			}
			before, e := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
			if e != nil {
				t.Fatal(e)
			}
			for _, mutation := range []struct {
				name  string
				alter func(*request.ExecutorRequestV8)
			}{
				{"absent binding", func(v *request.ExecutorRequestV8) { v.FixtureExecutionBinding = nil }},
				{"forged catalog ref", func(v *request.ExecutorRequestV8) {
					copy := *v.FixtureExecutionBinding
					copy.TargetCatalogRef.ByteLength++
					v.FixtureExecutionBinding = &copy
				}},
				{"forged manifest ref", func(v *request.ExecutorRequestV8) {
					copy := *v.FixtureExecutionBinding
					copy.ManifestRef.ByteLength++
					v.FixtureExecutionBinding = &copy
				}},
			} {
				t.Run(mutation.name, func(t *testing.T) {
					changed := env
					mutation.alter(&changed)
					if mutation.name != "absent binding" {
						if e := request.ValidateExecutorRequestV8(changed); e != nil {
							t.Fatalf("forged binding must preserve structural v8 request validity: %v", e)
						}
					}
					if _, e := validateFixtureAttemptAuthority(reader, changed.Target, changed, binding); e == nil {
						t.Fatal("tampered native fixture request reached attempt boundary")
					}
					after, e := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
					if e != nil || !bytes.Equal(before, after) {
						t.Fatalf("rejected fixture request appended log: %v", e)
					}
				})
			}
		})
	}
}
