package run

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/store"
)

type framingPublicationCut051 struct {
	name, step, kind, artifact string
	before                     bool
}

func assert051FramingPublications(t *testing.T, reader *store.Store, path, counter, family string) {
	t.Helper()
	step, waveType := "framing_ballots", rawBallotWaveV2Type
	cuts := []framingPublicationCut051{
		{"settled", step, "artifact_published", deliberate.RawFindingBallotResponseV2, true},
		{"first_value", step, "artifact_published", deliberate.RawFindingBallotResponseV2, false},
		{"first_identity", step, "artifact_published", rawFindingBallotV2Type, false},
		{"wave", step, "artifact_published", waveType, false},
		{"closed", step, "stage_finished", "", false},
		{"question_start", "framing_questions", "stage_started", "", false},
	}
	if family == "counsel" {
		step, waveType = "framing_counsel", "chorus-review.counsel-wave.v1"
		cuts = []framingPublicationCut051{
			{"settled", step, "artifact_published", catalog.ProblemCounselArtifactType, true},
			{"first_value", step, "artifact_published", catalog.ProblemCounselArtifactType, false},
			{"wave", step, "artifact_published", waveType, false},
			{"closed", step, "stage_finished", "", false},
			{"portfolio_start", "framing_portfolio", "stage_started", "", false},
		}
	}
	full, err := ReadReducedRunLogV2(reader, path)
	if err != nil || full.FirstUnreadable != nil {
		t.Fatal("publication fixture lacks readable physical prefix", err)
	}
	state := stateFromReducedRunLogV2(full.State)
	resolution, err := readJSON[ConfigurationResolutionV8](reader, state.Configuration.Resolution.Content)
	if err != nil {
		t.Fatal(err)
	}
	shapes := []store.ContentRef{}
	for _, name := range []string{"raw-finding-ballot-v2", "raw-ballot-wave-v2", "counsel-wave-v1"} {
		ref, _, err := capturedForwardSchema(reader, resolution, name)
		if err != nil {
			t.Fatal(err)
		}
		shapes = append(shapes, ref)
	}
	oldProducers := []store.ContentRef{}
	var selectedValue store.ContentRef
	for _, row := range state.AssignmentExecution.Assignments {
		owner, err := readJSON[AssignmentV1](reader, row.AssignmentArtifactRef)
		if err != nil {
			t.Fatal(err)
		}
		if owner.StepRef != step {
			continue
		}
		oldProducers = append(oldProducers, row.AssignmentArtifactRef)
		oldProducers = append(oldProducers, row.AttemptRefs...)
		if row.SelectedValueRef != nil {
			selectedValue = *row.SelectedValueRef
		}
	}
	if selectedValue.BlobRef == "" {
		t.Fatal("physical publication fixture lacks selected value")
	}
	for _, cut := range cuts {
		faults := []string{"ordinary", "old profile absent", "old focus absent", "internal schemas absent"}
		if cut.name == "wave" || cut.name == "closed" || cut.name == "portfolio_start" {
			faults = append(faults, "old producers absent", "needed wave absent")
		}
		if cut.name == "settled" || cut.name == "question_start" {
			faults = append(faults, "needed selected value absent")
		}
		if family == "ballot" && (cut.name == "first_value" || cut.name == "first_identity") {
			faults = append(faults, "first identity operands absent")
		}
		for _, fault := range faults {
			t.Run(cut.name+"/"+fault, func(t *testing.T) {
				remove := []store.ContentRef{}
				wantError := false
				switch fault {
				case "old profile absent":
					remove = append(remove, resolution.EffectiveProfile.ResolvedProfileRef)
				case "old focus absent":
					remove = append(remove, resolution.EffectiveFocus.ResolvedFocusRef)
				case "internal schemas absent":
					remove = append(remove, shapes...)
				case "first identity operands absent":
					identityRef, ok := publishedStepOutput(stepByRef(&state, step), rawFindingBallotV2Type)
					if !ok {
						t.Fatal("fixture lacks first selected identity")
					}
					identity, err := readJSON[rawFindingBallotV2](reader, identityRef)
					if err != nil {
						t.Fatal(err)
					}
					remove = append(remove, identity.AttemptRef)
					wantError = cut.name == "first_value"
				case "old producers absent":
					remove = append(remove, oldProducers...)
				case "needed wave absent":
					ref, ok := publishedStepOutput(stepByRef(&state, step), waveType)
					if !ok {
						t.Fatal("fixture lacks published wave")
					}
					remove, wantError = append(remove, ref), true
				case "needed selected value absent":
					remove, wantError = append(remove, selectedValue), true
				}
				expectedCalls := map[string]int{}
				if family == "ballot" && !wantError {
					expectedCalls["framing_questions"] = 1
				}
				assert051PublicationReplay(t, reader, path, counter, cut, remove, wantError, expectedCalls, func(after State) {
					got := stepByRef(&after, step)
					if got == nil || got.Status != "completed" || !reflect.DeepEqual(got.Outputs, stepByRef(&state, step).Outputs) {
						t.Fatal("publication replay changed ordinary selected outputs or left completion open")
					}
					if after.PendingInteraction == nil {
						t.Fatal("actual completion did not reach its existing next operator interaction")
					}
					if family == "ballot" && !reflect.DeepEqual(stepByRef(&after, "framing_questions").Outputs, stepByRef(&state, "framing_questions").Outputs) {
						t.Fatal("publication changed the semantic Questions outputs")
					}
				})
			})
		}
	}
}

// Each replay deliberately cuts an offline CLI log and continues with a live
// context. A completed ballot wave may generate its first Questions response.
// Reopening a captured Questions publication launches no additional call.
func assert051PublicationReplay(t *testing.T, reader *store.Store, path, counter string, cut framingPublicationCut051, remove []store.ContentRef, wantError bool, expectedCalls map[string]int, verify func(State)) {
	t.Helper()
	full, err := ReadReducedRunLogV2(reader, path)
	if err != nil || full.FirstUnreadable != nil {
		t.Fatal(err)
	}
	position := -1
	for i, entry := range full.Entries {
		if entry.StepRef != nil && *entry.StepRef == cut.step && entry.Kind == cut.kind && (cut.artifact == "" || entry.Facts["artifact_type"] == cut.artifact) {
			position = i + 1
			if cut.before {
				position--
			}
			break
		}
	}
	if position < 0 {
		t.Fatalf("physical prefix lacks %s %s %s", cut.step, cut.kind, cut.artifact)
	}
	logPath := filepath.Join(path, store.RunLogV2Name)
	original, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	calls, err := os.ReadFile(counter)
	if err != nil {
		t.Fatal(err)
	}
	prefix := bytes.Join(bytes.SplitAfter(original, []byte{'\n'})[:position], nil)
	if err := os.WriteFile(logPath, prefix, 0600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.WriteFile(logPath, original, 0600); err != nil {
			t.Fatal(err)
		}
	})
	seen := map[store.ContentRef]bool{}
	for _, ref := range remove {
		if seen[ref] {
			continue
		}
		seen[ref] = true
		if slices.Contains(full.Entries[0].Refs, ref) {
			t.Fatal("probe tried to remove mandatory first-log root")
		}
		data, err := reader.ReadBlob(ref)
		if err != nil {
			t.Fatal(err)
		}
		file, err := reader.BlobPath(ref)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(file); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			got, err := reader.PutBlob(data)
			if err != nil || got != ref {
				t.Fatal("restore exact publication operand", err)
			}
		})
	}
	_, err = (Service{}).Continue(context.Background(), path)
	afterCalls, callErr := os.ReadFile(counter)
	totalCalls := 0
	for _, count := range expectedCalls {
		totalCalls += count
	}
	wantedCalls := append(append([]byte(nil), calls...), bytes.Repeat([]byte("call\n"), totalCalls)...)
	if callErr != nil || !bytes.Equal(wantedCalls, afterCalls) {
		t.Fatalf("publication expected %d new calls (%v): before=%q after=%q error=%v", totalCalls, expectedCalls, calls, afterCalls, callErr)
	}
	afterBytes, readErr := os.ReadFile(logPath)
	if readErr != nil || !bytes.HasPrefix(afterBytes, prefix) {
		t.Fatal("publication replay replaced already recorded effects", readErr)
	}
	if wantError {
		if err == nil {
			t.Fatal("publication concealed missing required bytes")
		}
		return
	}
	if err != nil {
		t.Fatalf("actual publication path re-proved captured data: %v", err)
	}
	after, err := ReadReducedRunLogV2(reader, path)
	if err != nil || after.FirstUnreadable != nil {
		t.Fatal("publication replay produced unreadable log", err)
	}
	authorized := map[string]int{}
	for _, entry := range after.Entries[position:] {
		if entry.Kind == "call_authorized" {
			if entry.StepRef == nil {
				t.Fatal("publication authorized a call without its owner step")
			}
			authorized[*entry.StepRef]++
		}
	}
	for step, count := range authorized {
		if expectedCalls[step] != count {
			t.Fatalf("publication authorized %d %s calls, expected %d", count, step, expectedCalls[step])
		}
	}
	for step, count := range expectedCalls {
		if authorized[step] != count {
			t.Fatalf("publication authorized %d %s calls, expected %d", authorized[step], step, count)
		}
	}
	verify(stateFromReducedRunLogV2(after.State))
}
