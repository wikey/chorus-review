package run

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/wikey/chorus-review/internal/store"
)

func assert051FramingCollection(t *testing.T, reader *store.Store, runDir, counter string, state State, resolution ConfigurationResolutionV8, roles []ballotRoleAuthorityV8, selected selectedRawBallotV8, family string) {
	t.Helper()
	for _, path := range []string{filepath.Join(runDir, store.RunLogV2Name), counter} {
		before, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(before, after) {
				t.Error("collection changed the admitted log or launched a process", err)
			}
		})
	}
	stepName := "framing_" + family
	if family == "ballot" {
		stepName += "s"
	}
	state.Steps = slices.Clone(state.Steps)
	state.PendingInteraction = nil
	step := stepByRef(&state, stepName)
	step.Status = "running"
	step.Outputs = nil
	waveIndex := -1
	for i, input := range step.Inputs {
		if input.ArtifactType == AssignmentWaveArtifactV1 {
			waveIndex = i
			break
		}
	}
	if waveIndex < 0 {
		t.Fatal("actual collection prefix lacks initial wave")
	}
	waveRef := step.Inputs[waveIndex].Content
	wave, err := readJSON[AssignmentWaveV1](reader, waveRef)
	if err != nil {
		t.Fatal(err)
	}
	providerIndex, suppliedIndex, priorIndex := -1, -1, -1
	for i, row := range state.AssignmentExecution.Assignments {
		owner, err := readJSON[AssignmentV1](reader, row.AssignmentArtifactRef)
		if err != nil {
			t.Fatal(err)
		}
		if owner.StepRef != stepName || row.Status != "selected" {
			continue
		}
		if row.OperatorResponseRef != nil {
			suppliedIndex = i
		} else if providerIndex < 0 {
			providerIndex = i
		}
	}
	if providerIndex < 0 || suppliedIndex < 0 {
		t.Fatal("actual wave lacks selected provider and operator members")
	}
	for i, row := range state.AssignmentExecution.Assignments {
		if row.SupersededBy != nil && *row.SupersededBy == state.AssignmentExecution.Assignments[suppliedIndex].AssignmentRef {
			priorIndex = i
		}
	}
	if priorIndex < 0 {
		t.Fatal("actual supplied member lacks predecessor")
	}
	provider := state.AssignmentExecution.Assignments[providerIndex]
	attempt, err := readJSON[inferenceAttemptWire](reader, provider.AttemptRefs[len(provider.AttemptRefs)-1])
	if err != nil {
		t.Fatal(err)
	}
	collect := func(s State, suppliedRoles []ballotRoleAuthorityV8) ([]counselRoleResultV8, error) {
		if family == "counsel" {
			got, outputs, err := collectAdmittedCounselWaveV8(reader, s, suppliedRoles)
			if err == nil && len(outputs) != len(got.Roles) {
				t.Fatal("Counsel projection lost output order")
			}
			for i, role := range got.Roles {
				if outputs[i].Content != role.ResponseRef {
					t.Fatal("Counsel output differs from selected value")
				}
			}
			return got.Roles, err
		}
		got, outputs, err := collectAdmittedRawBallotWaveV8(reader, s, selected, suppliedRoles, resolution)
		if err != nil {
			return nil, err
		}
		if len(outputs) != 2*len(got.RoleIDs) {
			t.Fatal("ballot projection lost output order")
		}
		values := []counselRoleResultV8{}
		for i, ref := range got.BallotRefs {
			identity, err := readJSON[rawFindingBallotV2](reader, ref)
			if err != nil {
				t.Fatal(err)
			}
			if identity.SelectedInputRef != selected.InputRef || identity.SelectionRef != selected.OutcomeRef || identity.ApprovedRosterRef != *reviewAuthorityPinV8(state) || identity.RoleID != got.RoleIDs[i] || identity.ResponseRef != got.ResponseRefs[i] || identity.AssignmentRef != got.AssignmentRefs[i] || identity.AttemptRef != got.AttemptRefs[i] || identity.AdmissionRef != got.AdmissionRefs[i] || outputs[2*i].Content != identity.ResponseRef || outputs[2*i+1].Content != ref {
				t.Fatal("ballot publication lost selected values or attribution")
			}
			values = append(values, counselRoleResultV8{identity.RoleID, identity.AssignmentRef, identity.RequestRef, identity.AttemptRef, identity.AdmissionRef, identity.ResponseRef})
		}
		return values, nil
	}
	expected, err := collect(state, roles)
	if err != nil || len(expected) != len(wave.AssignmentRefs) {
		t.Fatal("ordinary selected collection", err)
	}
	providerPosition, suppliedPosition := -1, -1
	for i, value := range expected {
		if value.AssignmentRef == provider.AssignmentArtifactRef {
			providerPosition = i
		}
		if value.AssignmentRef == state.AssignmentExecution.Assignments[suppliedIndex].AssignmentArtifactRef {
			suppliedPosition = i
		}
	}
	if providerPosition < 0 || suppliedPosition < 0 {
		t.Fatal("ordinary projection omitted actual selected members")
	}
	cases := []string{"ordinary", "old role inputs absent", "old role order reversed", "old approved body absent", "captured owner metadata", "captured successor metadata", "captured wave metadata", "captured provider metadata", "admission proof body absent", "request proof body absent", "selected payload proof body absent", "earlier attempt", "multi hop operator selection", "unrelated owner body absent", "missing members", "closed step", "pending interaction", "missing wave input", "missing current wave", "missing wave body", "malformed wave", "missing owner body", "malformed owner", "missing row", "duplicate row", "unresolved member", "missing selected value", "selected leaf has successor", "missing successor", "cyclic successor", "missing attempt", "unreadable attempt", "malformed attempt", "missing request identity", "missing admission identity"}
	if family == "ballot" {
		cases = append(cases, "wrapper schema body absent")
	}
	for _, name := range cases {
		t.Run(name, func(t *testing.T) {
			s := state
			s.Steps = slices.Clone(state.Steps)
			current := stepByRef(&s, stepName)
			current.Inputs = slices.Clone(step.Inputs)
			s.AssignmentExecution = captureExecutionBeforeMutation(state.AssignmentExecution)
			row := &s.AssignmentExecution.Assignments[providerIndex]
			want, rs, source := slices.Clone(expected), slices.Clone(roles), attempt
			wantError, rewriteAttempt := false, false
			put := func(v any) store.ContentRef {
				ref, err := putJSON(reader, v)
				if err != nil {
					t.Fatal(err)
				}
				return ref
			}
			remove := func(ref store.ContentRef) {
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
						t.Fatal("restore exact collection fixture blob", err)
					}
				})
			}
			rewriteWave := func(w AssignmentWaveV1) {
				ref := put(w)
				current.Inputs[waveIndex].Content = ref
				for i := range s.AssignmentExecution.Waves {
					if s.AssignmentExecution.Waves[i].ArtifactRef == waveRef {
						s.AssignmentExecution.Waves[i].ArtifactRef = ref
					}
				}
			}
			switch name {
			case "old role inputs absent":
				rs = nil
			case "old role order reversed":
				slices.Reverse(rs)
			case "old approved body absent":
				// The downstream authority pin is the factual completion record
				// on the completion basis.
				remove(*reviewAuthorityPinV8(state))
			case "captured owner metadata", "malformed owner":
				owner, err := readJSON[AssignmentV1](reader, row.AssignmentArtifactRef)
				if err != nil {
					t.Fatal(err)
				}
				owner.AssignmentSchema, owner.StageRef = "synthetic-captured-owner", "captured-stage"
				owner.ConfigurationResolutionRef, owner.ApprovedDownstreamPinRef = store.ContentRef{}, nil
				if validateAssignment(owner) == nil {
					t.Fatal("fresh assignment accepted synthetic schema")
				}
				ref := put(owner)
				if name == "malformed owner" {
					ref, wantError = mustBlob(t, reader, "not JSON"), true
				}
				w := wave
				w.AssignmentRefs = slices.Clone(wave.AssignmentRefs)
				for i, old := range w.AssignmentRefs {
					if old == row.AssignmentArtifactRef {
						w.AssignmentRefs[i] = ref
					}
				}
				row.AssignmentArtifactRef, want[providerPosition].AssignmentRef = ref, ref
				rewriteWave(w)
			case "captured successor metadata":
				supplied := &s.AssignmentExecution.Assignments[suppliedIndex]
				owner, err := readJSON[AssignmentV1](reader, supplied.AssignmentArtifactRef)
				if err != nil {
					t.Fatal(err)
				}
				owner.StageRef, owner.StepRef, owner.RoleID = "captured-stage", "captured-step", "captured-role"
				owner.PredecessorAssignmentRef, owner.ApprovedDownstreamPinRef = nil, nil
				ref := put(owner)
				supplied.AssignmentArtifactRef, want[suppliedPosition].AssignmentRef = ref, ref
			case "captured wave metadata":
				w := wave
				w.WaveSchema, w.Mode = "synthetic-captured-wave", "captured-mode"
				rewriteWave(w)
			case "captured provider metadata":
				source.StageRef, source.Role, source.ParseStatus = "captured-stage", "captured-role", "captured-parse"
				source.AssignmentRef, source.AssignmentWaveRef = store.ContentRef{}, store.ContentRef{}
				source.StructuredValueRef, source.ProviderContentRef = nil, nil
				rewriteAttempt = true
			case "admission proof body absent":
				remove(*source.AdmissionFactRef)
			case "request proof body absent":
				remove(source.RequestRef)
			case "selected payload proof body absent":
				remove(*row.SelectedValueRef)
			case "earlier attempt":
				row.AttemptRefs = append([]store.ContentRef{{}}, row.AttemptRefs...)
			case "multi hop operator selection":
				prior := s.AssignmentExecution.Assignments[priorIndex]
				middle := prior
				middle.AssignmentRef += "-synthetic-middle"
				owner, err := readJSON[AssignmentV1](reader, prior.AssignmentArtifactRef)
				if err != nil {
					t.Fatal(err)
				}
				owner.AssignmentRef = middle.AssignmentRef
				middle.AssignmentArtifactRef = put(owner)
				s.AssignmentExecution.Assignments[priorIndex].SupersededBy = stringPtr(middle.AssignmentRef)
				s.AssignmentExecution.Assignments = append(s.AssignmentExecution.Assignments, middle)
			case "unrelated owner body absent":
				found := false
				for _, other := range s.AssignmentExecution.Assignments {
					owner, err := readJSON[AssignmentV1](reader, other.AssignmentArtifactRef)
					if err != nil {
						t.Fatal(err)
					}
					if owner.StepRef == "review" {
						remove(other.AssignmentArtifactRef)
						found = true
						break
					}
				}
				if !found {
					t.Fatal("fixture lacks unrelated Review assignment")
				}
			case "missing members":
				w := wave
				w.AssignmentRefs = nil
				rewriteWave(w)
				wantError = true
			case "wrapper schema body absent":
				ref, _, err := capturedForwardSchema(reader, resolution, "raw-finding-ballot-v2")
				if err != nil {
					t.Fatal(err)
				}
				remove(ref)
			case "closed step":
				current.Status, wantError = "completed", true
			case "pending interaction":
				s.PendingInteraction, wantError = &PendingInteraction{InteractionRef: "pending"}, true
			case "missing wave input":
				current.Inputs = slices.Delete(current.Inputs, waveIndex, waveIndex+1)
				wantError = true
			case "missing current wave":
				s.AssignmentExecution.Waves, wantError = nil, true
			case "missing wave body":
				remove(waveRef)
				wantError = true
			case "malformed wave":
				ref := mustBlob(t, reader, "not JSON")
				current.Inputs[waveIndex].Content, wantError = ref, true
				for i := range s.AssignmentExecution.Waves {
					if s.AssignmentExecution.Waves[i].ArtifactRef == waveRef {
						s.AssignmentExecution.Waves[i].ArtifactRef = ref
					}
				}
			case "missing owner body":
				remove(row.AssignmentArtifactRef)
				wantError = true
			case "missing row":
				s.AssignmentExecution.Assignments = slices.Delete(s.AssignmentExecution.Assignments, providerIndex, providerIndex+1)
				wantError = true
			case "duplicate row":
				s.AssignmentExecution.Assignments = append(s.AssignmentExecution.Assignments, *row)
				wantError = true
			case "unresolved member":
				row.Status, wantError = "unresolved", true
			case "missing selected value":
				row.SelectedValueRef, wantError = nil, true
			case "selected leaf has successor":
				row.SupersededBy, wantError = stringPtr("later-selection"), true
			case "missing successor", "cyclic successor":
				prior := &s.AssignmentExecution.Assignments[priorIndex]
				prior.SupersededBy = stringPtr("absent-successor")
				if name == "cyclic successor" {
					prior.SupersededBy = stringPtr(prior.AssignmentRef)
				}
				wantError = true
			case "missing attempt":
				row.AttemptRefs, wantError = nil, true
			case "unreadable attempt":
				remove(row.AttemptRefs[len(row.AttemptRefs)-1])
				wantError = true
			case "malformed attempt":
				row.AttemptRefs, wantError = []store.ContentRef{mustBlob(t, reader, "not JSON")}, true
			case "missing request identity":
				source.RequestRef = store.ContentRef{}
				rewriteAttempt, wantError = true, true
			case "missing admission identity":
				source.AdmissionFactRef = nil
				rewriteAttempt, wantError = true, true
			}
			if rewriteAttempt {
				ref := put(source)
				row.AttemptRefs, want[providerPosition].AttemptRef = []store.ContentRef{ref}, ref
			}
			got, err := collect(s, rs)
			if wantError {
				if err == nil {
					t.Fatal("collection concealed missing selection or needed attribution data")
				}
			} else if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("collection re-proved captured data or changed order/attribution: got=%+v want=%+v err=%v", got, want, err)
			}
		})
	}
}
