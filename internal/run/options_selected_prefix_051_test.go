package run

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

// Recorded terminal artifacts do not establish native supervision. A synthetic
// rewind can restore the exact owner's sample, but not its live join credit.
func assertStockResumeWithoutScopeRefuses057(t *testing.T, installed, path, id string, attempt ReducedLogAttempt, launches func() int) {
	t.Helper()
	if attempt.native == nil || attempt.nativeScope != nil || id == "" || attempt.Request == nil {
		t.Fatal("fixture lacks the exact artifacts-only native attempt")
	}
	read := func() AdmittedRunLogV2 {
		t.Helper()
		log, err := ReadReducedRunLogV2(mustReader(t, path), path)
		if err != nil || log.FirstUnreadable != nil {
			t.Fatalf("unreadable owner scope cut: %v %+v", err, log.FirstUnreadable)
		}
		return log
	}
	prefix := read()
	binding, ok := nativeScopeBinding(prefix.State.RunID, attempt)
	if !ok {
		t.Fatal("uncovered attempt has no authentic scope binding")
	}
	before, count := managedBytes(t, path), launches()
	beforeLog := before[store.RunLogV2Name]
	delete(before, store.RunLogV2Name)
	delete(before, "report.md") // The attached CLI separately updates the derived report.
	for pass := 0; pass < 2; pass++ {
		out, err := parallelFixtureCLI(t.Context(), installed, "sing", "--run", path)
		if err == nil || !bytes.Contains(out, []byte("restored_cleanup_observation_unavailable")) || !bytes.Contains(out, []byte(id)) || !bytes.Contains(out, []byte(attempt.Request.BlobRef)) {
			t.Fatalf("uncovered native attempt did not refuse with its exact bound diagnostic: %s %v", out, err)
		}
		after := managedBytes(t, path)
		wire := after[store.RunLogV2Name]
		delete(after, store.RunLogV2Name)
		delete(after, "report.md")
		if !equalBytes(before, after) || launches() != count || !bytes.HasPrefix(wire, beforeLog) || pass == 1 && !bytes.Equal(wire, beforeLog) {
			t.Fatal("native scope refusal changed operands, rewrote the prefix or started work")
		}
		log := read()
		if len(log.Entries) != len(prefix.Entries)+1 || len(log.State.Attempts) != len(prefix.State.Attempts) {
			t.Fatal("scope reentry did more than retain the original sample once")
		}
		entry := log.Entries[len(prefix.Entries)]
		scope := log.State.Attempts[id].nativeScope
		if entry.Kind != "attempt_scope_observed" || entry.Facts["attempt_id"] != id || scope == nil || !scope.matches(binding) || scope.SupervisionJoined {
			t.Fatal("reopened sample lost its exact binding or claimed live supervision")
		}
		beforeLog = wire
	}
}

func Test051OptionsSelectedPrefixContinuation(t *testing.T) {
	for _, family := range []string{"generate", "evaluate"} {
		for _, boundary := range []string{"artifacts", "selected_row"} {
			t.Run(family+"/"+boundary, func(t *testing.T) {
				t.Setenv("CHORUS_TEST_OPTIONS_RUN", "1")
				t.Setenv("CHORUS_TEST_OPTIONS_CROSS", "1")
				t.Setenv("CHORUS_TEST_OPTIONS_HELD_CAP", "1")
				t.Setenv("CHORUS_TEST_OPTIONS_SELECTED_PREFIX_FAMILY", family)
				t.Setenv("CHORUS_TEST_OPTIONS_SELECTED_PREFIX_BOUNDARY", boundary)
				t.Setenv("CHORUS_FIXTURE_COUNT_FILE", filepath.Join(t.TempDir(), "launches"))
				testCompositionChorusOptionsInput(t, true)
			})
		}
	}
}

// Native-produced operands and explicit counterfactual coordinates exercise
// the actual common consumers. Only the named gate cases rewrite the legal log.
func Test051OptionsSelectedPrefixSafety(t *testing.T) {
	for _, family := range []string{"generate", "evaluate"} {
		t.Run(family, func(t *testing.T) {
			t.Setenv("CHORUS_TEST_OPTIONS_CROSS", "1")
			t.Setenv("CHORUS_TEST_OPTIONS_HELD_CAP", "1")
			counter := filepath.Join(t.TempDir(), "launches")
			t.Setenv("CHORUS_FIXTURE_COUNT_FILE", counter)
			testCompositionChorusOptionsInput(t, true, func(t *testing.T, _, installed, path string, _ store.ContentRef) {
				stepRef := "options_" + family
				commands := 1
				if family == "evaluate" {
					commands = 2
				}
				for i := 0; i < commands; i++ {
					if out, err := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); err != nil {
						t.Fatalf("native family source: %s %v", out, err)
					}
				}
				reader := mustReader(t, path)
				full := readRunState(t, path)
				step := stepByRef(&full, stepRef)
				if step == nil || step.Status != "completed" {
					t.Fatal("native safety source did not complete owning family")
				}
				var original store.ContentRef
				for _, input := range step.Inputs {
					if input.ArtifactType == AssignmentWaveArtifactV1 {
						original = input.Content
						break
					}
				}
				wave, err := readJSON[AssignmentWaveV1](reader, original)
				if err != nil || len(wave.AssignmentRefs) != 6 {
					t.Fatal("native source lacks six original members", err)
				}
				logged, err := ReadReducedRunLogV2(reader, path)
				if err != nil || logged.FirstUnreadable != nil {
					t.Fatal(err)
				}
				selectedCut, artifactsCut, allSelectedCut, startedCut, capturePendingCut := 0, 0, 0, 0, 0
				starts := []store.RunLogEntryV2{}
				for i, entry := range logged.Entries {
					if entry.Kind != "assignment_recorded" && (entry.StepRef == nil || *entry.StepRef != stepRef) {
						continue
					}
					if entry.Kind == "attempt_started" {
						starts = append(starts, entry)
						if len(starts) == 2 {
							startedCut = i + 1
						}
					}
					if entry.Kind == "attempt_finished" && capturePendingCut == 0 {
						capturePendingCut = i + 1
					}
					if entry.Kind == "attempt_artifacts_recorded" && artifactsCut == 0 {
						artifactsCut = i + 1
					}
					if entry.Kind == "assignment_recorded" {
						var fact struct {
							Assignment AssignmentState `json:"assignment"`
						}
						raw, _ := json.Marshal(entry.Facts)
						if err := json.Unmarshal(raw, &fact); err != nil {
							t.Fatal(err)
						}
						if fact.Assignment.Status == "selected" && containsRef(wave.AssignmentRefs, fact.Assignment.AssignmentArtifactRef) {
							allSelectedCut = i + 1
							if fact.Assignment.AssignmentArtifactRef == wave.AssignmentRefs[0] {
								selectedCut = i + 1
							}
						}
					}
				}
				if selectedCut == 0 || artifactsCut == 0 || startedCut == 0 || capturePendingCut == 0 || allSelectedCut == 0 {
					t.Fatalf("native source missed exact prefixes selected=%d artifacts=%d all=%d second-start=%d pending=%d", selectedCut, artifactsCut, allSelectedCut, startedCut, capturePendingCut)
				}
				description, _ := sharedOptionsWaveDescriptionV8(stepRef)
				counts := func() int {
					data, err := os.ReadFile(counter)
					if err != nil {
						t.Fatal(err)
					}
					return len(strings.Fields(string(data)))
				}
				beforeManaged := waveManagedSnapshot(t, path)
				beforeCount := counts()
				fresh := func(cut int) (State, ReducedRunLog) {
					log, err := ReduceRunLog(logged.Entries[:cut])
					if err != nil {
						t.Fatal(err)
					}
					return stateFromReducedRunLogV2(log), log
				}
				rowAt := func(state *State, ref store.ContentRef) *AssignmentState {
					for i := range state.AssignmentExecution.Assignments {
						if state.AssignmentExecution.Assignments[i].AssignmentArtifactRef == ref {
							return &state.AssignmentExecution.Assignments[i]
						}
					}
					t.Fatal("native row absent")
					return nil
				}
				for _, name := range []string{"eligible missing plan", "no selected row", "superseded selection", "superseded all selected", "other step", "recovery wave", "closed wave", "live peer", "closed started peer", "captured peer", "pending interaction", "unreadable wave", "malformed wave", "unreadable published plan", "malformed published plan"} {
					t.Run(name, func(t *testing.T) {
						cut := selectedCut
						if name == "no selected row" {
							cut = artifactsCut
						}
						if name == "superseded all selected" {
							cut = allSelectedCut
						}
						if name == "live peer" || name == "closed started peer" {
							cut = startedCut
						}
						state, log := fresh(cut)
						owner := stepByRef(&state, stepRef)
						expected := wave.AssignmentRefs[1:]
						want := waveDispatchCaptured
						wantError := false
						var restore func()
						switch name {
						case "eligible missing plan":
							inputs := []ArtifactRef{}
							for _, input := range owner.Inputs {
								if input.ArtifactType != ParallelCallPlanArtifactV1 {
									inputs = append(inputs, input)
								}
							}
							owner.Inputs = inputs
							want = waveCompletePreparation
						case "no selected row":
							want = waveRepairAttempt
							expected = wave.AssignmentRefs[:1]
						case "superseded selection", "superseded all selected":
							rowAt(&state, wave.AssignmentRefs[0]).SupersededBy = stringPtr(rowAt(&state, wave.AssignmentRefs[1]).AssignmentRef)
							wantError = true
						case "other step":
							for id, attempt := range log.Attempts {
								if attempt.Assignment == wave.AssignmentRefs[0] {
									attempt.Step = "unrelated"
									log.Attempts[id] = attempt
								}
							}
						case "closed wave":
							for i := range state.AssignmentExecution.Waves {
								if state.AssignmentExecution.Waves[i].ArtifactRef == original {
									state.AssignmentExecution.Waves[i].Status = "complete"
								}
							}
							wantError = true
						case "live peer":
							expected = wave.AssignmentRefs[2:]
						case "closed started peer":
							for id, attempt := range log.Attempts {
								if attempt.Assignment == wave.AssignmentRefs[1] {
									attempt.Status = "complete"
									attempt.Outcome = "interrupted"
									attempt.ClosedSequence = log.LastSequence
									log.Attempts[id] = attempt
								}
							}
							expected = wave.AssignmentRefs[2:]
						case "captured peer":
							rowAt(&state, wave.AssignmentRefs[1]).AttemptRefs = append([]store.ContentRef{}, rowAt(&state, wave.AssignmentRefs[0]).AttemptRefs...)
							wantError = true
						case "pending interaction":
							state.PendingInteraction = &PendingInteraction{}
							wantError = true
						case "unreadable wave", "malformed wave", "unreadable published plan", "malformed published plan":
							ref := original
							if strings.Contains(name, "plan") {
								for _, input := range owner.Inputs {
									if input.ArtifactType == ParallelCallPlanArtifactV1 {
										ref = input.Content
										break
									}
								}
							}
							file, err := reader.BlobPath(ref)
							if err != nil {
								t.Fatal(err)
							}
							raw, err := os.ReadFile(file)
							if err != nil {
								t.Fatal(err)
							}
							info, err := os.Stat(file)
							if err != nil {
								t.Fatal(err)
							}
							restore = func() {
								if err := os.WriteFile(file, raw, info.Mode().Perm()); err != nil {
									t.Fatal(err)
								}
							}
							defer restore()
							if strings.HasPrefix(name, "unreadable") {
								if err := os.Remove(file); err != nil {
									t.Fatal(err)
								}
							} else {
								if err := os.WriteFile(file, []byte("{"), info.Mode().Perm()); err != nil {
									t.Fatal(err)
								}
							}
							wantError = true
						}
						log.AssignmentExecution = state.AssignmentExecution
						position, err := description.Wave.locateWave(reader, state, log)
						if err == nil && name == "recovery wave" {
							copy := *position.Wave
							copy.Mode = "recovery"
							position.Wave = &copy
						}
						action := waveAction{}
						if err == nil {
							action, err = selectWaveAction(description, position, nil)
						}
						if wantError {
							if err == nil {
								t.Fatal("required current-coordinate refusal absent")
							}
							if strings.HasPrefix(name, "unreadable") && !errors.Is(err, os.ErrNotExist) {
								t.Fatal("physical read error concealed", err)
							}
							return
						}
						if err != nil || action.Kind != want || !reflect.DeepEqual(action.Members, expected) {
							t.Fatalf("action/member projection changed: %+v want%d/%v: %v", action, want, expected, err)
						}
						if name == "eligible missing plan" {
							if _, err := description.Wave.(waveCapturedInitialBinding).prepareCapturedInitialWave(reader, state, log, position); err == nil {
								t.Fatal("started original wave rebuilt its missing plan")
							}
						}
						if action.Kind == waveDispatchCaptured {
							for _, member := range position.Members {
								if containsRef(action.Members, member.Row.AssignmentArtifactRef) {
									work, err := description.Wave.(waveValueBinding).hydrateWaveMember(reader, state, position, member)
									if err != nil {
										t.Fatal(err)
									}
									if err := validateCapturedWaveMember(reader, log, description, position, member, &work); err != nil {
										t.Fatal("actual current dispatch operands", err)
									}
								}
							}
						}
					})
				}
				if !reflect.DeepEqual(beforeManaged, waveManagedSnapshot(t, path)) || counts() != beforeCount {
					t.Fatal("coordinate-only probes changed managed state or launched")
				}
				raw, err := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
				if err != nil {
					t.Fatal(err)
				}
				lines := bytes.SplitAfter(raw, []byte{'\n'})
				for _, gate := range []string{"cancelled", "pending artifacts", "live peer Unknown"} {
					t.Run(gate, func(t *testing.T) {
						cut := selectedCut
						if gate == "pending artifacts" {
							cut = capturePendingCut
						}
						if gate == "live peer Unknown" {
							cut = startedCut
							binding, ok := attemptResultBindingAtStart(starts[1])
							if !ok {
								t.Fatal("second actual start lacks binding")
							}
							attempt := logged.State.Attempts[binding.Attempt]
							if attempt.native != nil {
								owner, ok := nativeScopeBinding(logged.State.RunID, attempt)
								if !ok || attempt.nativeScope == nil || !attempt.nativeScope.matches(owner) {
									t.Fatal("second native start lacks its original owner observation")
								}
								// The launch produced a bound native receipt, not a
								// legacy complete-graph checkpoint.
								defer withholdTestFiles(t, filepath.Join(reader.AttemptRoot(), "attempt-"+owner.AttemptNonce, "evidence", "darwin-owner-observation.json"))()
							} else {
								checkpoint, ok := attemptResultCheckpointPath(reader, binding)
								if !ok {
									t.Fatal("second actual start lacks result path")
								}
								body, err := os.ReadFile(checkpoint)
								if err != nil {
									t.Fatal("naturally bound result absent before removal", err)
								}
								info, err := os.Stat(checkpoint)
								if err != nil {
									t.Fatal(err)
								}
								defer func() {
									if err := os.WriteFile(checkpoint, body, info.Mode().Perm()); err != nil {
										t.Fatal(err)
									}
								}()
								if err := os.Remove(checkpoint); err != nil {
									t.Fatal(err)
								}
								if _, err := os.Lstat(checkpoint); !os.IsNotExist(err) {
									t.Fatal("required result was not actually absent", err)
								}
							}
						}
						if err := os.WriteFile(filepath.Join(path, store.RunLogV2Name), bytes.Join(lines[:cut], nil), 0600); err != nil {
							t.Fatal(err)
						}
						writer, err := store.OpenRunWriter(path)
						if err != nil {
							t.Fatal(err)
						}
						defer writer.Close()
						source := mustReader(t, path)
						producer, err := runLogProducerFor(writer, source, path)
						if err != nil {
							t.Fatal(err)
						}
						producer.observeAttemptResultCheckpoints(context.Background(), source)
						snapshot := waveManagedSnapshot(t, path)
						launches := counts()
						ctx := context.Background()
						if gate == "cancelled" {
							var cancel context.CancelFunc
							ctx, cancel = context.WithCancel(ctx)
							cancel()
						}
						outcome, err := runStageEngine(waveRun{ctx: ctx, service: Service{}, writer: writer, reader: source, runDir: path, effects: ordinaryWaveEffects{}}, description)
						if gate == "live peer Unknown" {
							if !errors.Is(err, errCleanupCapacityUnestablished) {
								t.Fatal("Unknown admitted an effect or lost its cleanup refusal", err)
							}
						} else {
							want := StageInterrupted
							if gate == "pending artifacts" {
								want = StageProgress
							}
							if err != nil || outcome.Kind != want {
								t.Fatal("actual common stop gate changed", outcome.Kind, err)
							}
						}
						if !reflect.DeepEqual(snapshot, waveManagedSnapshot(t, path)) || counts() != launches {
							t.Fatal("stop gate changed managed state or launched")
						}
					})
				}
			})
		})
	}
}

// Deliberate physical cuts retain one closed accepted call and the original
// authorization for its unstarted peers. These are not natural-crash witnesses.
func assertOptionsSelectedPrefixResume051(t *testing.T, installed, path, stepRef string) (nativeCutHandled bool) {
	t.Helper()
	reader := mustReader(t, path)
	full := readRunState(t, path)
	original := stepByRef(&full, stepRef)
	if original == nil || original.Status != "completed" {
		t.Fatal("selected-prefix source wave is incomplete")
	}
	rows := []AssignmentState{}
	for _, row := range full.AssignmentExecution.Assignments {
		owner, err := readJSON[AssignmentV1](reader, row.AssignmentArtifactRef)
		if err != nil {
			t.Fatal(err)
		}
		if owner.StepRef == stepRef {
			rows = append(rows, row)
		}
	}
	if len(rows) != 6 || rows[0].Status != "selected" || len(rows[0].AttemptRefs) != 1 {
		t.Fatal("selected-prefix fixture lacks six original members")
	}
	// One-invocation semantics with cross-scoring: the accepted Options-input
	// cue already ran the evaluate wave; the selected-prefix cut removes its
	// entries, so the replay legitimately re-dispatches those peers too.
	downstream := 0
	if stepRef == "options_generate" {
		for _, row := range full.AssignmentExecution.Assignments {
			owner, err := readJSON[AssignmentV1](reader, row.AssignmentArtifactRef)
			if err != nil {
				t.Fatal(err)
			}
			if owner.StepRef == "options_evaluate" {
				downstream++
			}
		}
	}
	count := func() int {
		data, err := os.ReadFile(os.Getenv("CHORUS_FIXTURE_COUNT_FILE"))
		if err != nil {
			t.Fatal(err)
		}
		return len(strings.Fields(string(data)))
	}
	launches := count()
	if os.Getenv("CHORUS_TEST_OPTIONS_SELECTED_PREFIX_BOUNDARY") == "artifacts" {
		cutOptionsAfterFirstAttemptArtifacts(t, path, stepRef)
	} else {
		log, err := ReadReducedRunLogV2(reader, path)
		if err != nil || log.FirstUnreadable != nil {
			t.Fatal("selected-row log", err)
		}
		cut := 0
		for i, entry := range log.Entries {
			if entry.Kind != "assignment_recorded" {
				continue
			}
			var facts struct {
				Assignment AssignmentState `json:"assignment"`
			}
			raw, err := json.Marshal(entry.Facts)
			if err != nil {
				t.Fatal(err)
			}
			if err = json.Unmarshal(raw, &facts); err != nil {
				t.Fatal(err)
			}
			if facts.Assignment.AssignmentArtifactRef == rows[0].AssignmentArtifactRef && facts.Assignment.Status == "selected" {
				cut = i + 1
				break
			}
		}
		if cut == 0 {
			t.Fatal("selected-prefix fixture missed its selected row")
		}
		file := filepath.Join(path, store.RunLogV2Name)
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(file, bytes.Join(bytes.SplitAfter(raw, []byte{'\n'})[:cut], nil), 0600); err != nil {
			t.Fatal(err)
		}
	}
	prefix, err := ReadReducedRunLogV2(reader, path)
	if err != nil || prefix.FirstUnreadable != nil {
		t.Fatalf("unreadable selected-prefix cut: %v %+v", err, prefix.FirstUnreadable)
	}
	for _, attempt := range prefix.State.Attempts {
		if attempt.Assignment != rows[0].AssignmentArtifactRef || attempt.native == nil {
			continue
		}
		nativeCutHandled = true
		if os.Getenv("CHORUS_TEST_OPTIONS_SELECTED_PREFIX_BOUNDARY") == "artifacts" {
			assertNativeOptionsAssignmentRepair(t, installed, path, stepRef, "accepted", count, store.ContentRef{})
		}
		break
	}
	answerRoot := t.TempDir()
	for i := 0; i < 3; i++ {
		if out, err := parallelFixtureCLI(context.Background(), installed, "sing", "--run", path); err != nil {
			t.Fatalf("selected prefix cannot resume: %s %v", out, err)
		}
		current := readRunState(t, path)
		current = continueCountedFixtureOnward(t, answerRoot, installed, path, current, stepRef, len(rows)-1, count)
		if step := stepByRef(&current, stepRef); step != nil && step.Status == "completed" {
			if downstream != 0 {
				continueCountedFixtureOnward(t, answerRoot, installed, path, current, "options_evaluate", downstream, count)
			}
			break
		}
	}
	after := readRunState(t, path)
	step := stepByRef(&after, stepRef)
	wantInputs := append([]ArtifactRef{}, original.Inputs...)
	if nativeCutHandled {
		log, err := ReadReducedRunLogV2(reader, path)
		if err != nil || log.FirstUnreadable != nil {
			t.Fatalf("cannot authenticate replay input tail: %v %+v", err, log.FirstUnreadable)
		}
		added := 0
		for _, interaction := range log.State.Interactions {
			if interaction.Onward == nil || interaction.Onward.Scope.Step != stepRef || interaction.Answer == nil || interaction.AnsweredSequence <= len(prefix.Entries) {
				continue
			}
			wantInputs = append(wantInputs, ArtifactRef{ArtifactType: "chorus-review.cue-response.v2", Content: *interaction.Answer})
			added++
		}
		if added != 1 {
			t.Fatalf("native selected prefix appended %d owning onward answers, want one", added)
		}
	}
	if step == nil || step.Status != "completed" || !reflect.DeepEqual(step.Inputs, wantInputs) {
		t.Fatal("selected prefix changed original assignment/decision/request/wave/plan roots or added an unexpected input")
	}
	if count() != launches+len(rows)-1+downstream {
		t.Fatalf("selected call replayed or peer omitted: launches=%d want%d", count(), launches+len(rows)-1+downstream)
	}
	got := map[store.ContentRef]AssignmentState{}
	for _, row := range after.AssignmentExecution.Assignments {
		got[row.AssignmentArtifactRef] = row
	}
	for i, want := range rows {
		row := got[want.AssignmentArtifactRef]
		if row.Status != "selected" || !reflect.DeepEqual(row.DecisionRef, want.DecisionRef) || !reflect.DeepEqual(row.SelectedValueRef, want.SelectedValueRef) || !reflect.DeepEqual(row.SelectedTargetRef, want.SelectedTargetRef) {
			t.Fatal("original selected work or peer identity changed")
		}
		if i == 0 && !reflect.DeepEqual(row, want) {
			t.Fatal("closed selected row was replaced")
		}
	}
	if nativeCutHandled {
		if stepRef == "options_generate" {
			if _, ok := publishedStepOutput(step, optionsGenerationWaveV2); !ok {
				t.Fatal("restored original generation lacks its result")
			}
			step = stepByRef(&after, "options_evaluate")
		}
		if step == nil || step.Status != "completed" || len(step.Outputs) == 0 || step.Outputs[len(step.Outputs)-1].ArtifactType != optionsEvaluationWaveV2 {
			t.Fatal("restored evaluation lacks its result")
		}
	}
	return nativeCutHandled
}
