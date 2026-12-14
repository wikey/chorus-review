package run

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

// These synthetic captures exercise real input publication with cancelled calls.
// They do not qualify the test schemas/targets or establish native dispatch.
func Test051OptionsInitialPlanProjection(t *testing.T) {
	type fixture struct {
		writer                *store.RunWriter
		reader                *store.Store
		dir, step             string
		state                 State
		resolution            ConfigurationResolutionV8
		selected              selectedOptionsFrameV8
		roots, complete       []ArtifactRef
		requests              []store.ContentRef
		owners                []AssignmentV1
		rows                  []AssignmentState
		wave, profile, origin store.ContentRef
	}
	fixed := time.Unix(100, 0)
	put := func(t *testing.T, r *store.Store, v any) store.ContentRef {
		t.Helper()
		ref, e := putJSON(r, v)
		if e != nil {
			t.Fatal(e)
		}
		return ref
	}
	makeFixture := func(t *testing.T, family, mode string, members, prefix int, recordWave bool) fixture {
		t.Helper()
		r, _, err := store.OpenWriter(filepath.Join(t.TempDir(), "storage"))
		if err != nil {
			t.Fatal(err)
		}
		writer, dir, err := createRunFixture(r, "55555555-5555-4555-8555-555555555555")
		if err != nil {
			t.Fatal(err)
		}
		r, err = r.BoundRun(dir)
		if err != nil {
			t.Fatal(err)
		}
		f := fixture{writer: writer, reader: r, dir: dir, step: "options_" + family}
		mark := mustBlob(t, r, "capture marker")
		prepared := catalog.PreparedConfigurationV3{}
		if err = json.Unmarshal([]byte(fmt.Sprintf(`{"profile_id":"recorded-profile","options_chorus":{"generation_context":%q,"max_candidates_per_member":2},"posture":{"option_mode":"cross_scored"}}`, mode)), &prepared.Profile); err != nil {
			t.Fatal(err)
		}
		f.profile = put(t, r, prepared.Profile)
		f.resolution.EffectiveProfile.ProfileID = "recorded-profile"
		f.resolution.EffectiveProfile.ResolvedProfileRef = f.profile
		f.resolution.EffectiveFocus.FocusID = "recorded-focus"
		limit := 2
		f.resolution.EffectiveProfile.OptionsMaxParallelCalls = &limit
		f.resolution.BundleBindingRef = put(t, r, BundleBindingV1{BindingSchema: "recorded-test-bundle"})
		for _, name := range []string{"framed-option-candidates-v2", "framed-option-candidates-general-v2", "framed-option-candidates-assigned-v2", "framed-option-evaluations-v2", "framed-option-evaluations-v2-shared"} {
			f.resolution.DeliberationBinding = append(f.resolution.DeliberationBinding, ArtifactRef{"chorus-review." + name + ".schema", mustBlob(t, r, `{"type":"object"}`)})
		}
		f.resolution.PromptBindings = []catalog.CompiledPromptV3{{PromptID: "recorded-generation", PromptKind: catalog.PromptKindOptionGeneration, Content: mustBlob(t, r, "Generate complete solutions")}, {PromptID: "recorded-evaluation", PromptKind: catalog.PromptKindOptionEvaluation, Content: mustBlob(t, r, "Evaluate captured peers")}}
		f.resolution.ReviewConstructionBinding.ResponseAuthorityRef = mustBlob(t, r, "recorded authority")
		f.resolution.ReviewConstructionBinding.SourcePresentationContractRef = mustBlob(t, r, "recorded source presentation")
		principals := make([]ballotRoleAuthorityV8, members)
		for i := range principals {
			p := &principals[i]
			p.Role.RoleID = fmt.Sprintf("member-%d", i+1)
			p.Role.Instruction = "recorded role instruction"
			p.Pin = mark
			p.Resolved.RoleInstructionRef = mustBlob(t, r, p.Role.Instruction)
			p.Resolved.ReviewInstructionRef = mustBlob(t, r, "recorded review instruction")
			p.Target.TargetRef = fmt.Sprintf("target-%d", i+1)
			p.TargetRef = put(t, r, p.Target)
			f.resolution.CapturedTargetRegistry = append(f.resolution.CapturedTargetRegistry, ResolvedTargetV4{TargetRef: p.Target.TargetRef, ResolvedTargetRef: p.TargetRef, SupportedProjectionRefs: []string{"framed-option-candidates-general-v2-shared", "framed-option-candidates-assigned-v2-shared", "framed-option-evaluations-v2-shared"}})
		}
		f.resolution.ConfigurationResolutionSchema = ConfigurationResolutionSchemaV8
		configRef := put(t, r, f.resolution)
		refs := []store.ContentRef{mark, mark, mark, mark, mark, mark, f.resolution.BundleBindingRef, configRef, mark}
		entry := reducedTestEntry(t, 1, "run_created", `{"run_id":"r","layout_generation":"chorus-review.layout.run-local.v3","configuration_artifact_type":"chorus-review.configuration-resolution.v8"}`, refs...)
		if _, err = writer.AppendRunLogV2(entry, nil, func(e store.RunLogEntryV2) error { _, x := ReduceRunLog([]store.RunLogEntryV2{e}); return x }); err != nil {
			t.Fatal(err)
		}
		producer, err := runLogProducerFor(writer, r, dir)
		if err != nil {
			t.Fatal(err)
		}
		f.state = stateFromReducedRunLogV2(producer.state)
		upstream := put(t, r, request.ExecutorRequestV8{Sources: []request.Source{{SourceRef: "original-source", ArtifactRole: "requirements", Content: []byte("Original requirements remain binding.")}}, SourceAliases: []request.SourceAlias{{Alias: "S1", SourceRef: "original-source"}}})
		f.origin = put(t, r, counselWaveResultV8{Roles: []counselRoleResultV8{{RoleID: "original-role", RequestRef: upstream, ResponseRef: mustBlob(t, r, `{"counsel":"original Counsel"}`)}}})
		f.selected = selectedOptionsFrameV8{Origin: problemOriginCounselV1, OriginRoot: f.origin, OutcomeRef: mark}
		for u := 0; u < 2; u++ {
			work, _ := choiceWork(t, r, fmt.Sprintf("problem-%d", u+1), "guidance-1")
			pairs := []deliberate.ProblemDirectionRef{}
			for m := 0; m < members; m++ {
				g := fmt.Sprintf("guidance-%d", m+1)
				if m > 0 {
					work.Guidance = append(work.Guidance, deliberate.ProblemGuidanceSelection{GuidanceRef: g, ProblemRef: work.Problem.ProblemRef, Text: "Explore captured alternative", Qualifications: []string{"Keep original requirements"}, Use: "exploration"})
				}
				pairs = append(pairs, deliberate.ProblemDirectionRef{ProblemRef: work.Problem.ProblemRef, GuidanceRef: g})
			}
			f.selected.Contents = append(f.selected.Contents, work)
			f.selected.ContentRefs = append(f.selected.ContentRefs, put(t, r, work))
			f.selected.AllocatedTilts = append(f.selected.AllocatedTilts, pairs)
		}
		f.selected.AcceptedAnswerRef = put(t, r, problemOptionsAcceptedAnswerV8{Origin: f.selected.Origin, OriginRoot: f.origin, AllocatedTilts: f.selected.AllocatedTilts})
		f.selected.Frame = optionsFrameWireV2{Schema: optionsFrameV2, FramingOutputRef: mark, AcceptedAnswerRef: f.selected.AcceptedAnswerRef}
		for i, v := range f.selected.Contents {
			f.selected.Frame.Units = append(f.selected.Frame.Units, optionsFrameUnitWireV2{UnitRef: v.Problem.ProblemRef, ContentRef: f.selected.ContentRefs[i]})
		}
		f.selected.FrameRef = put(t, r, f.selected.Frame)
		if family == "evaluate" {
			wave := optionsGenerationWaveWireV2{Schema: optionsGenerationWaveV2, ResultRefs: []store.ContentRef{}, UnitRefs: []string{}}
			for _, work := range f.selected.Contents {
				for m := range principals {
					value := put(t, r, optionsCandidatesResponseV8{Candidates: []optionsCandidateV8{collectorCompleteCandidate051()}})
					result := put(t, r, optionsGenerationResultWireV2{Schema: optionsGenerationResultV2, UnitRef: work.Problem.ProblemRef, MemberRef: principals[m].Role.RoleID, SelectedValueRef: value})
					wave.ResultRefs = append(wave.ResultRefs, result)
					wave.UnitRefs = append(wave.UnitRefs, work.Problem.ProblemRef)
				}
			}
			waveRef := put(t, r, wave)
			if err = ensureStageStartedRunLogV2(writer, r, dir, fixed, "options", "options_generate"); err != nil {
				t.Fatal(err)
			}
			if err = emitAddedStepOutputsRunLogV2(writer, r, dir, fixed, "options", "options_generate", 0, []ArtifactRef{{optionsGenerationWaveV2, waveRef}}); err != nil {
				t.Fatal(err)
			}
			if err = appendAdmittedRunLogV2(writer, r, dir, fixed, "stage_finished", stringPtr("options"), stringPtr("options_generate"), []store.ContentRef{waveRef}, map[string]string{"stage": "options", "step": "options_generate", "outcome": "completed"}); err != nil {
				t.Fatal(err)
			}
			producer, err = runLogProducerFor(writer, r, dir)
			if err != nil {
				t.Fatal(err)
			}
			f.state = stateFromReducedRunLogV2(producer.state)
		}
		wave := AssignmentWaveV1{WaveSchema: AssignmentWaveArtifactV1, WaveRef: f.step + "-recorded-wave", Mode: "profile_policy", AssignmentRefs: []store.ContentRef{}, PlannedStartOffsets: []plannedStartOffsetV1{}}
		planCalls := []parallelCallInput{}
		for u, work := range f.selected.Contents {
			for m, p := range principals {
				number := len(f.rows) + 1
				var call stageCall
				var requestRef store.ContentRef
				if family == "generate" {
					v, e := prepareOptionsGenerationCallV8(r, f.state, f.resolution, prepared, f.selected, p, u, m, members, number, fixed)
					if e != nil {
						t.Fatal(e)
					}
					call, requestRef = v.call, v.requestRef
				} else {
					peers, e := optionsEvaluationPeersV8(r, f.state, f.resolution, f.selected, principals, u, m)
					if e != nil {
						t.Fatal(e)
					}
					v, e := prepareOptionsEvaluationCallV8(r, f.state, f.resolution, prepared, f.selected, p, u, m, members, number, fixed, peers)
					if e != nil {
						t.Fatal(e)
					}
					call, requestRef = v.call, v.requestRef
				}
				owner, e := readJSON[AssignmentV1](r, call.AssignmentRef)
				if e != nil {
					t.Fatal(e)
				}
				f.owners = append(f.owners, owner)
				decision := call.DecisionRef
				row := AssignmentState{AssignmentRef: call.AssignmentID, AssignmentArtifactRef: call.AssignmentRef, Status: "authorized", DecisionRef: &decision, AttemptRefs: []store.ContentRef{}}
				f.rows = append(f.rows, row)
				f.requests = append(f.requests, requestRef)
				f.complete = append(f.complete, ArtifactRef{AssignmentArtifactV1, call.AssignmentRef}, ArtifactRef{AssignmentDecisionArtifactV1, call.DecisionRef}, ArtifactRef{request.ExecutorRequestSchemaV8, requestRef})
				wave.AssignmentRefs = append(wave.AssignmentRefs, call.AssignmentRef)
				wave.PlannedStartOffsets = append(wave.PlannedStartOffsets, plannedStartOffsetV1{AssignmentRef: call.AssignmentRef})
				planCalls = append(planCalls, parallelCallInput{TaskRef: call.TaskRef, AssignmentRef: call.AssignmentRef, PrefixKey: "options:" + work.Problem.ProblemRef})
			}
		}
		f.wave = put(t, r, wave)
		plan, e := buildParallelCallPlan(parallelPlanInput{StageRef: "options", CallFamilyRef: wave.WaveRef, Mode: "profile_policy", ConfiguredMaxParallelCalls: limit, AssignmentWaveRef: f.wave}, planCalls)
		if e != nil {
			t.Fatal(e)
		}
		f.complete = append(f.complete, ArtifactRef{AssignmentWaveArtifactV1, f.wave}, ArtifactRef{ParallelCallPlanArtifactV1, put(t, r, plan)})
		f.roots = []ArtifactRef{{optionsFrameV2, f.selected.FrameRef}, {problemOptionsOutcomeV1, f.selected.OutcomeRef}, {"chorus-review.cue-response.v2", f.selected.AcceptedAnswerRef}}
		if family == "evaluate" {
			generation, ok := publishedStepOutput(stepByRef(&f.state, "options_generate"), optionsGenerationWaveV2)
			if !ok {
				t.Fatal("fixture lost generation wave")
			}
			f.roots = append(f.roots, ArtifactRef{optionsGenerationWaveV2, generation})
		}
		if e = ensureStageStartedRunLogV2(writer, r, dir, fixed, "options", f.step, f.roots...); e != nil {
			t.Fatal(e)
		}
		for i, row := range f.rows {
			if e = emitAssignmentRowRunLogV2(writer, r, dir, fixed, i, row); e != nil {
				t.Fatal(e)
			}
		}
		if recordWave {
			if e = emitWaveRowRunLogV2(writer, r, dir, fixed, 0, AssignmentWaveState{WaveRef: wave.WaveRef, ArtifactRef: f.wave, Status: "authorized"}); e != nil {
				t.Fatal(e)
			}
		}
		if prefix < 0 {
			prefix = len(f.complete) + prefix + 1
		}
		if prefix > 0 {
			if e = emitAddedStepInputsRunLogV2(writer, r, dir, fixed, "options", f.step, len(f.roots), f.complete[:prefix]); e != nil {
				t.Fatal(e)
			}
		}
		producer, e = runLogProducerFor(writer, r, dir)
		if e != nil {
			t.Fatal(e)
		}
		f.state = stateFromReducedRunLogV2(producer.state)
		return f
	}
	repair := func(t *testing.T, f fixture) (bool, error) {
		t.Helper()
		producer, err := runLogProducerFor(f.writer, f.reader, f.dir)
		if err != nil {
			return false, err
		}
		prepared, err := prepareOptionsCapturedInitialV8(f.reader, f.state, producer.state, f.step)
		if err != nil {
			return false, err
		}
		waveRef := prepared.Inputs[len(prepared.Inputs)-2].Content
		wave, err := readJSON[AssignmentWaveV1](f.reader, waveRef)
		if err != nil {
			return false, err
		}
		position := wavePosition{Owner: stepByRef(&f.state, f.step), WaveRef: waveRef, Wave: &wave, WaveStatus: framingWaveStatusV8(f.state, waveRef)}
		for _, ref := range wave.AssignmentRefs {
			for _, row := range f.state.AssignmentExecution.Assignments {
				if row.AssignmentArtifactRef != ref {
					continue
				}
				owner, err := readJSON[AssignmentV1](f.reader, ref)
				if err != nil {
					return false, err
				}
				member := waveMemberPosition{Owner: owner, Row: row}
				for _, attempt := range producer.state.Attempts {
					if attempt.Assignment == ref {
						member.Attempts = append(member.Attempts, attempt)
					}
				}
				position.Members = append(position.Members, member)
			}
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		run := waveRun{ctx: ctx, service: Service{Now: func() time.Time { return fixed }}, writer: f.writer, reader: f.reader, runDir: f.dir}
		description := OperationDescription{ID: f.step, StageRef: "options", StepRef: f.step, Kind: StepKindWave}
		err = commitCapturedWaveInputSuffix(&run, description, position, &f.state, prepared)
		return err == nil, err
	}
	for _, family := range []string{"generate", "evaluate"} {
		for _, prefix := range []int{0, -1} {
			t.Run(fmt.Sprintf("%s driver captured publication %d", family, prefix), func(t *testing.T) {
				f := makeFixture(t, family, "framed_general", 2, prefix, true)
				if prefix == -1 {
					for _, ref := range []store.ContentRef{f.profile, f.origin, f.selected.FrameRef, f.selected.AcceptedAnswerRef} {
						path, e := f.reader.BlobPath(ref)
						if e != nil {
							t.Fatal(e)
						}
						if e = os.Remove(path); e != nil {
							t.Fatal(e)
						}
					}
				}
				// The common preparation consumer owns this captured suffix;
				// native cancellation/Continue is covered by the public held/cut matrix.
				_, e := repair(t, f)
				if e != nil {
					t.Fatal("driver rebuilt old selection", e)
				}
				p, e := runLogProducerFor(f.writer, f.reader, f.dir)
				if e != nil {
					t.Fatal(e)
				}
				if !slices.Equal(p.state.Steps[f.step].Inputs[len(f.roots):], f.complete) || len(p.state.Attempts) != 0 || len(p.state.Calls) != 0 {
					t.Fatal("driver changed captured recipe or dispatched")
				}
			})
		}
		for _, test := range []struct {
			name, mode      string
			members, prefix int
		}{{"no requests", "framed_general", 2, 0}, {"partial32 inside triple", "framed_general", 6, 32}, {"requests but no wave or plan", "framed_general", 2, 12}, {"wave but no plan", "framed_general", 2, -2}, {"complete publication", "framed_general", 2, -1}, {"assigned unpublished", "framed_assigned", 2, 0}} {
			t.Run(family+" "+test.name, func(t *testing.T) {
				f := makeFixture(t, family, test.mode, test.members, test.prefix, true)
				prior := slices.Clone(stepByRef(&f.state, f.step).Inputs)
				if handled, e := repair(t, f); e != nil || !handled {
					t.Fatalf("repair: handled=%v err=%v", handled, e)
				}
				producer, e := runLogProducerFor(f.writer, f.reader, f.dir)
				if e != nil {
					t.Fatal(e)
				}
				inputs := producer.state.Steps[f.step].Inputs
				if !slices.Equal(inputs[:len(prior)], prior) || len(inputs) != len(f.roots)+len(f.complete) {
					t.Fatal("published prefix or missing suffix changed")
				}
				if !slices.Equal(inputs[len(f.roots):], f.complete) {
					t.Fatal("projected unpublished requests/plan differ from original captured recipe")
				}
				if len(producer.state.Calls) != 0 || len(producer.state.Attempts) != 0 {
					t.Fatal("cancelled repair dispatched a call")
				}
				seq := producer.state.LastSequence
				f.state = stateFromReducedRunLogV2(producer.state)
				if _, e = repair(t, f); e != nil {
					t.Fatal(e)
				}
				producer, e = runLogProducerFor(f.writer, f.reader, f.dir)
				if e != nil {
					t.Fatal(e)
				}
				if producer.state.LastSequence != seq {
					t.Fatal("repeated repair appended effects")
				}
			})
		}
		for _, prefix := range []int{-1, -2} {
			t.Run(fmt.Sprintf("%s plan capacity ownership %d", family, prefix), func(t *testing.T) {
				f := makeFixture(t, family, "framed_general", 2, prefix, true)
				f.resolution.EffectiveProfile.OptionsMaxParallelCalls = nil
				// Inject the required-operand fault into the actual managed capture,
				// not only the displaced private driver\'s resolution argument.
				wire, err := json.Marshal(f.resolution)
				if err != nil {
					t.Fatal(err)
				}
				path, err := f.reader.BlobPath(f.state.Configuration.Resolution.Content)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, wire, 0600); err != nil {
					t.Fatal(err)
				}
				handled, e := repair(t, f)
				if prefix == -1 {
					if e != nil || !handled {
						t.Fatal("published plan rebuilt capacity", e)
					}
				} else if e == nil || e.Error() != "Options torn plan lacks captured capacity" {
					t.Fatal("missing-plan construction lost capacity boundary", e)
				}
			})
		}
		t.Run(family+" existing requests ignore old profile and source", func(t *testing.T) {
			f := makeFixture(t, family, "framed_general", 2, -1, true)
			for _, ref := range []store.ContentRef{f.profile, f.origin} {
				path, e := f.reader.BlobPath(ref)
				if e != nil {
					t.Fatal(e)
				}
				if e = os.Remove(path); e != nil {
					t.Fatal(e)
				}
			}
			if handled, e := repair(t, f); e != nil || !handled {
				t.Fatalf("published request was rebuilt: handled=%v err=%v", handled, e)
			}
		})
		t.Run(family+" missing provisional request is reconstructed", func(t *testing.T) {
			f := makeFixture(t, family, "framed_general", 2, 0, true)
			before, e := f.reader.ReadBlob(f.requests[0])
			if e != nil {
				t.Fatal(e)
			}
			path, e := f.reader.BlobPath(f.requests[0])
			if e != nil {
				t.Fatal(e)
			}
			if e = os.Remove(path); e != nil {
				t.Fatal(e)
			}
			if handled, e := repair(t, f); e != nil || !handled {
				t.Fatalf("unpublished request: handled=%v err=%v", handled, e)
			}
			after, e := f.reader.ReadBlob(f.requests[0])
			if e != nil || !bytes.Equal(before, after) {
				t.Fatal("captured recipe changed", e)
			}
		})
		t.Run(family+" incomplete wave is refused", func(t *testing.T) {
			f := makeFixture(t, family, "framed_general", 2, 0, false)
			if _, e := repair(t, f); e == nil || !strings.Contains(e.Error(), "wave") {
				t.Fatalf("missing recorded wave: %v", e)
			}
		})
		for _, missing := range []string{"unpublished profile", "published request"} {
			t.Run(family+" missing "+missing, func(t *testing.T) {
				prefix := 0
				if missing == "published request" {
					prefix = -1
				}
				f := makeFixture(t, family, "framed_general", 2, prefix, true)
				ref := f.profile
				if missing == "published request" {
					ref = f.requests[0]
				}
				path, e := f.reader.BlobPath(ref)
				if e != nil {
					t.Fatal(e)
				}
				if e = os.Remove(path); e != nil {
					t.Fatal(e)
				}
				producer, e := runLogProducerFor(f.writer, f.reader, f.dir)
				if e != nil {
					t.Fatal(e)
				}
				seq := producer.state.LastSequence
				if _, e = repair(t, f); e == nil {
					t.Fatal("required captured content was replaced")
				}
				producer, e = runLogProducerFor(f.writer, f.reader, f.dir)
				if e != nil {
					t.Fatal(e)
				}
				if producer.state.LastSequence != seq {
					t.Fatal("failed repair published a suffix")
				}
			})
		}
		t.Run(family+" started call is refused before publication", func(t *testing.T) {
			f := makeFixture(t, family, "framed_general", 2, 0, true)
			row := f.rows[0]
			row.Status = "running"
			if e := emitAssignmentRowRunLogV2(f.writer, f.reader, f.dir, fixed, 0, row); e != nil {
				t.Fatal(e)
			}
			target := "target-1"
			if e := appendAdmittedRunLogV2(f.writer, f.reader, f.dir, fixed, "call_authorized", stringPtr("options"), &f.step, []store.ContentRef{f.requests[0], row.AssignmentArtifactRef, f.wave}, map[string]any{"step": f.step, "role": f.owners[0].RoleID, "target": target, "compatible_targets": []string{target}}); e != nil {
				t.Fatal(e)
			}
			if e := emitStartedAttemptRunLogV2(f.writer, f.reader, f.dir, fixed, "options", f.step, "recorded-attempt", target, f.requests[0], row.AssignmentArtifactRef, f.wave); e != nil {
				t.Fatal(e)
			}
			producer, e := runLogProducerFor(f.writer, f.reader, f.dir)
			if e != nil {
				t.Fatal(e)
			}
			f.state = stateFromReducedRunLogV2(producer.state)
			seq := producer.state.LastSequence
			if _, e = repair(t, f); e == nil || !strings.Contains(e.Error(), "started") {
				t.Fatalf("started refusal: %v", e)
			}
			producer, e = runLogProducerFor(f.writer, f.reader, f.dir)
			if e != nil {
				t.Fatal(e)
			}
			if producer.state.LastSequence != seq {
				t.Fatal("started repair appended effects")
			}
		})
		t.Run(family+" published prefix is not reconstructed", func(t *testing.T) {
			f := makeFixture(t, family, "framed_general", 2, 0, true)
			prefix := []ArtifactRef{{AssignmentArtifactV1, mustBlob(t, f.reader, "synthetic published owner-prefix marker")}, {AssignmentDecisionArtifactV1, mustBlob(t, f.reader, "synthetic published decision-prefix marker")}}
			if e := emitAddedStepInputsRunLogV2(f.writer, f.reader, f.dir, fixed, "options", f.step, len(f.roots), prefix); e != nil {
				t.Fatal(e)
			}
			producer, e := runLogProducerFor(f.writer, f.reader, f.dir)
			if e != nil {
				t.Fatal(e)
			}
			f.state = stateFromReducedRunLogV2(producer.state)
			if _, e = repair(t, f); e != nil {
				t.Fatal(e)
			}
			producer, e = runLogProducerFor(f.writer, f.reader, f.dir)
			if e != nil {
				t.Fatal(e)
			}
			if !slices.Equal(producer.state.Steps[f.step].Inputs[len(f.roots):len(f.roots)+2], prefix) {
				t.Fatal("published prefix was replaced")
			}
		})
		t.Run(family+" actual published plan reference wins", func(t *testing.T) {
			f := makeFixture(t, family, "framed_general", 2, 0, true)
			data, e := f.reader.ReadBlob(f.complete[len(f.complete)-1].Content)
			if e != nil {
				t.Fatal(e)
			}
			actual, e := f.reader.PutBlob(append([]byte(" \n"), data...))
			if e != nil {
				t.Fatal(e)
			}
			published := slices.Clone(f.complete)
			published[len(published)-1].Content = actual
			if e = emitAddedStepInputsRunLogV2(f.writer, f.reader, f.dir, fixed, "options", f.step, len(f.roots), published); e != nil {
				t.Fatal(e)
			}
			producer, e := runLogProducerFor(f.writer, f.reader, f.dir)
			if e != nil {
				t.Fatal(e)
			}
			f.state = stateFromReducedRunLogV2(producer.state)
			seq := producer.state.LastSequence
			if _, e = repair(t, f); e != nil {
				t.Fatal(e)
			}
			producer, e = runLogProducerFor(f.writer, f.reader, f.dir)
			if e != nil {
				t.Fatal(e)
			}
			if producer.state.LastSequence != seq || producer.state.Steps[f.step].Inputs[len(f.roots)+len(published)-1].Content != actual {
				t.Fatal("published plan was rebuilt")
			}
		})
	}
}
