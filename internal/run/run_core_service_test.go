package run

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestServiceGraphConstructorIsInstanceLocalAndValidated(t *testing.T) {
	resolution := ConfigurationResolutionV8{}
	a, b := 0, 0
	serviceA := Service{StageGraph: func(r ConfigurationResolutionV8) (StageGraph, error) { a++; return builtinRunStageGraphV8(r) }}
	serviceB := Service{StageGraph: func(r ConfigurationResolutionV8) (StageGraph, error) { b++; return builtinRunStageGraphV8(r) }}
	for _, s := range []Service{serviceA, serviceB, serviceA, {}} {
		if _, err := s.newStageGraph(resolution, ""); err != nil {
			t.Fatal(err)
		}
	}
	if a != 2 || b != 1 {
		t.Fatalf("constructors leaked across instances: %d %d", a, b)
	}
	if _, err := (Service{StageGraph: func(ConfigurationResolutionV8) (StageGraph, error) { return StageGraph{}, nil }}).newStageGraph(resolution, ""); err == nil {
		t.Fatal("missing graph construction was accepted")
	}
}

func TestServiceGraphConstructorRechecksNormalAndRecoveryCueBeforePublication(t *testing.T) {
	for _, mode := range []string{"review", "malformed"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			selected, _ := fixtureSelection(t, root, buildFixture(t), map[string]string{"review": "review", "malformed": "echo"}[mode])
			fixture := newCurrentReviewFixture(t, filepath.Join(root, "storage"), selected)
			calls, refuse := 0, false
			marker := errors.New("instance construction unavailable")
			service := Service{StageGraph: func(r ConfigurationResolutionV8) (StageGraph, error) {
				calls++
				if refuse {
					return StageGraph{}, marker
				}
				return builtinRunStageGraphV8(r)
			}}
			result, err := service.Sing(context.Background(), fixture.Input)
			if err != nil || result.Run == nil || calls == 0 {
				t.Fatalf("fresh instance: %+v %v calls=%d", result, err, calls)
			}
			path := *result.Run
			if mode == "review" {
				cutReviewCompletionLog(t, path, "artifact_published", "review", "chorus-review.normalized-findings.v1")
				walkRetainedReviewSurface(t, path)
			}
			state := readRunState(t, path)
			responseSchema := ReviewControlResponseV2
			if mode == "malformed" {
				log, err := ReadReducedRunLogV2(mustReader(t, path), path)
				if err != nil || log.FirstUnreadable != nil || state.PendingInteraction == nil {
					t.Fatal("malformed Review lost its captured recovery contract", err, log.FirstUnreadable)
				}
				responseSchema = fixtureRecoveryResponseSchema(t, log.State.Interactions[state.PendingInteraction.InteractionRef])
			}
			answer := writeStructuredCue(t, root, "stop.yaml", state.PendingInteraction.InteractionRef, map[string]any{"response_schema": responseSchema, "action": "stop"})
			body, err := os.ReadFile(answer)
			if err != nil {
				t.Fatal(err)
			}
			header, err := decodeStrict[cueHeader](body)
			if err != nil {
				t.Fatal(err)
			}
			writer, reader, warnings, dir, err := openRunCustody(path)
			if err != nil {
				t.Fatal(err)
			}
			defer writer.Close()
			calls = 0
			before := waveManagedSnapshot(t, path)
			if mode == "review" {
				prepared, err := service.prepareFreshOperatorCue(reader, dir, header, body)
				if err != nil || prepared == nil || calls != 1 || !reflect.DeepEqual(before, waveManagedSnapshot(t, path)) {
					t.Fatalf("normal private construction: %v calls=%d", err, calls)
				}
				refuse = true
				if _, err := service.publishPreparedOperatorCue(writer, reader, dir, warnings, state, *prepared); !errors.Is(err, marker) || calls != 2 || !reflect.DeepEqual(before, waveManagedSnapshot(t, path)) {
					t.Fatalf("normal recheck lost instance or wrote: %v calls=%d", err, calls)
				}
				refuse = false
				if _, err := service.publishPreparedOperatorCue(writer, reader, dir, warnings, state, *prepared); err != nil || calls != 3 {
					t.Fatalf("normal matched publication: %v calls=%d", err, calls)
				}
			} else {
				prepared, err := service.prepareFreshRecoveryCue(reader, dir, header, body, time.Now().UTC())
				if err != nil || prepared == nil || calls != 1 || !reflect.DeepEqual(before, waveManagedSnapshot(t, path)) {
					t.Fatalf("Recovery private construction: %v calls=%d", err, calls)
				}
				refuse = true
				if _, err := service.publishPreparedFreshRecoveryCue(writer, reader, dir, warnings, *prepared); !errors.Is(err, marker) || calls != 2 || !reflect.DeepEqual(before, waveManagedSnapshot(t, path)) {
					t.Fatalf("Recovery recheck lost instance or wrote: %v calls=%d", err, calls)
				}
				refuse = false
				if _, err := service.publishPreparedFreshRecoveryCue(writer, reader, dir, warnings, *prepared); err != nil || calls != 3 {
					t.Fatalf("Recovery matched publication: %v calls=%d", err, calls)
				}
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			if _, err := service.Continue(context.Background(), path); err != nil {
				t.Fatal(err)
			}
			final := readRunState(t, path)
			if final.PendingInteraction != nil || final.Run.Status != "failed" {
				t.Fatalf("Stop completion: %+v", final.Run)
			}
		})
	}
}
