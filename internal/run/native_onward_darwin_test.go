//go:build darwin && arm64 && cgo

package run

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

func TestNativeOnwardLinkedActor057(t *testing.T) {
	cli, build := os.Getenv("CHORUS_DARWIN_T007_CLI"), os.Getenv("CHORUS_DARWIN_TEST_BUILD")
	if cli == "" || build == "" {
		t.Skip("exact linked Darwin CLI and OS build required")
	}
	actor, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	identity, err := inference.ObserveIdentity(actor)
	if err != nil {
		t.Fatal(err)
	}
	testNativeOnwardPublisher057(t, nil, func(dir string, scope nativeOnwardScope, id string, revision int64) {
		w, err := store.OpenRunWriter(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer w.Close()
		r, _, err := store.OpenReader(dir)
		if err != nil {
			t.Fatal(err)
		}
		if err := w.BindReopenedAuthority(r); err != nil {
			t.Fatal(err)
		}
		p, err := runLogProducerFor(w, r, dir)
		if err != nil {
			t.Fatal(err)
		}
		if err := w.SyncReopenedAuthority(); err != nil {
			t.Fatal(err)
		}
		at := time.Now().UTC()
		member := scope.Members[0]
		entry := preparedNativeAttemptStart{stage: scope.Stage, step: scope.Step, wave: scope.Wave, attempt: "attempt-onward", assignment: member.Assignment, request: member.Request, target: member.Target}
		runActor := func(name, recipeID string, wantStart bool) {
			t.Helper()
			marker := filepath.Join(dir, name)
			argv := []string{actor, "-test.run=^TestNativeScopedSubmissionActor057$", "--", "scoped-actor", "{evidence_dir}", "{nonce}", "{schema_sha256}", marker, "-", "normal"}
			args := make([]any, len(argv))
			for i, arg := range argv {
				args[i] = arg
			}
			profile := inference.LaunchProfile{ClientRef: "onward-fixture", ClientExecutablePath: actor, WiringKind: inference.WiringMCPStdio, Limits: inference.Limits{TimeoutMS: 3000, TermGraceMS: 100, MaxStdoutBytes: 1024, MaxStderrBytes: 1024}, SubmissionWiring: map[string]any{"argv": args}}
			wiring, err := json.Marshal(profile.SubmissionWiring)
			if err != nil {
				t.Fatal(err)
			}
			recipe := inference.NativeRecipe{ID: recipeID, Platform: inference.NativeRecipePlatform{OS: "darwin", Arch: "arm64", Build: build}, Executable: inference.NativeRecipeFile{Path: identity.Realpath, SHA256: identity.ExecutableSHA256}, Selected: inference.NativeRecipeInputs{Runtime: []string{}, Config: []string{}, Helpers: []string{}, Environment: []string{}}, Runtime: []inference.NativeRecipeFile{}, Config: []inference.NativeRecipeFile{}, Helpers: []inference.NativeRecipeFile{}, Arguments: argv, Environment: []string{}, Wiring: fmt.Sprintf("%s:sha256:%x", profile.WiringKind, sha256.Sum256(wiring))}
			got, err := inference.RunPreparedNativeAttemptV2(t.Context(), inference.AttemptSpec{Profile: profile, ServerBinary: cli, AttemptRoot: r.AttemptRoot(), SchemaBytes: []byte(`{"type":"object"}`)}, recipe, func(attempt inference.Attempt, assessment inference.LaunchAssessment) (inference.NativeOwnerBinding, error) {
				return enterPreparedNativeAttempt(w, r, dir, at, entry, attempt, assessment)
			})
			body, markerErr := os.ReadFile(marker)
			if wantStart {
				if err != nil || got.Outcome != inference.OutcomeAccepted || got.Process == nil || !got.Process.Started || string(body) != "started" || markerErr != nil {
					t.Fatalf("selected onward owner did not start: %+v %q %v %v", got, body, markerErr, err)
				}
			} else if !errors.Is(markerErr, os.ErrNotExist) || got.Process != nil && got.Process.Started {
				t.Fatalf("unauthorized onward marker or start: %+v %q %v %v", got, body, markerErr, err)
			}
		}
		runActor("onward-unanswered", member.Assessment.RecipeID, false)
		if len(p.state.Attempts) != 1 || newNativeOnwardGate(p.state, scope.Step, scope.Wave, scope.Plan) != nil {
			t.Fatal("unanswered choice entered")
		}
		// This is a deliberately modeled test answer to an actual published
		// scope. The earlier wave is also modeled. No real Cue or vendor runs.
		digest, err := prepareWaveJSON(&scope)
		if err != nil {
			t.Fatal(err)
		}
		body, err := json.Marshal(nativeOnwardResponse{nativeOnwardResponseSchema, "proceed", revision, digest.Ref.BlobRef})
		if err != nil {
			t.Fatal(err)
		}
		response, err := r.PutBlob(body)
		if err != nil {
			t.Fatal(err)
		}
		if err := appendAdmittedRunLogV2(w, r, dir, at, "interaction_answered", &scope.Stage, &scope.Step, []store.ContentRef{response}, map[string]any{"interaction_id": id, "revision": revision, "actions": []string{"proceed"}, "answer_input_index": len(p.state.Steps[scope.Step].Inputs), "onward_scope_digest": digest.Ref.BlobRef}); err != nil {
			t.Fatal(err)
		}
		if err := appendAdmittedRunLogV2(w, r, dir, at, "call_authorized", &scope.Stage, &scope.Step, []store.ContentRef{member.Request, member.Assignment, scope.Wave}, map[string]any{"step": scope.Step, "role": "controlled", "target": member.Target, "compatible_targets": []string{member.Target}}); err != nil {
			t.Fatal(err)
		}
		entry.onward = newNativeOnwardGate(p.state, scope.Step, scope.Wave, scope.Plan)
		if entry.onward == nil {
			t.Fatal("modeled answer had no onward gate")
		}
		runActor("onward-drift", "different-assessed-recipe", false)
		if len(p.state.Attempts) != 1 {
			t.Fatal("drift entered")
		}
		runActor("onward-selected", member.Assessment.RecipeID, true)
		if len(p.state.Attempts) != 2 || p.state.Attempts[entry.attempt].Assignment != member.Assignment {
			t.Fatal("wrong exact entered position")
		}
		runActor("onward-replay", member.Assessment.RecipeID, false)
		if len(p.state.Attempts) != 2 {
			t.Fatal("same onward position replayed")
		}
	})
}

func TestNativeOnwardProductionDispatch057(t *testing.T) {
	build := os.Getenv("CHORUS_DARWIN_TEST_BUILD")
	if build == "" {
		t.Skip("exact Darwin OS build required")
	}
	actor, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	identity, err := inference.ObserveIdentity(actor)
	if err != nil {
		t.Fatal(err)
	}
	testNativeOnwardPublisher057(t, nil, func(dir string, scope nativeOnwardScope, id string, revision int64) {
		w, err := store.OpenRunWriter(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer w.Close()
		r, _, err := store.OpenReader(dir)
		if err != nil {
			t.Fatal(err)
		}
		if err := w.BindReopenedAuthority(r); err != nil {
			t.Fatal(err)
		}
		p, err := runLogProducerFor(w, r, dir)
		if err != nil {
			t.Fatal(err)
		}
		if err := w.SyncReopenedAuthority(); err != nil {
			t.Fatal(err)
		}
		member := scope.Members[0]
		marker := filepath.Join(dir, "production-onward-start")
		argv := []string{actor, "-test.run=^TestNativeScopedSubmissionActor057$", "--", "scoped-actor", "{evidence_dir}", "{nonce}", "{schema_sha256}", marker, "-", "normal"}
		args := make([]any, len(argv))
		for i, arg := range argv {
			args[i] = arg
		}
		controls := map[string]any{}
		profile := inference.LaunchProfile{ClientRef: "onward-fixture", ClientExecutablePath: actor, WiringKind: inference.WiringMCPStdio, ClientDeclaredControls: &controls, Limits: inference.Limits{TimeoutMS: 3500, TermGraceMS: 100, MaxStdoutBytes: 1024, MaxStderrBytes: 1024}, SubmissionWiring: map[string]any{"argv": args}}
		profileSHA, err := inference.ProfileDigest(profile)
		if err != nil {
			t.Fatal(err)
		}
		wiring, err := json.Marshal(profile.SubmissionWiring)
		if err != nil {
			t.Fatal(err)
		}
		platform := inference.NativeRecipePlatform{OS: "darwin", Arch: "arm64", Build: build}
		recipe := inference.NativeRecipe{ID: member.Assessment.RecipeID, Platform: platform, Executable: inference.NativeRecipeFile{Path: identity.Realpath, SHA256: identity.ExecutableSHA256}, Selected: inference.NativeRecipeInputs{Runtime: []string{}, Config: []string{}, Helpers: []string{}, Environment: []string{}}, Runtime: []inference.NativeRecipeFile{}, Config: []inference.NativeRecipeFile{}, Helpers: []inference.NativeRecipeFile{}, Arguments: argv, Environment: []string{}, Wiring: fmt.Sprintf("%s:sha256:%x", profile.WiringKind, sha256.Sum256(wiring))}
		target := catalog.ResolvedTarget{TargetRef: member.Target, ClientRef: profile.ClientRef, Client: profile, WiringKind: profile.WiringKind, ClientProfileSHA256: profileSHA}
		binding := darwinOnwardDispatchFixture{scope, target}
		description := OperationDescription{ID: "controlled-onward-production", Kind: StepKindWave, StageRef: scope.Stage, StepRef: scope.Step, Wave: binding}
		run := waveRun{ctx: t.Context(), service: Service{nativeRecipeFor: func(catalog.ResolvedTarget) *inference.NativeRecipe { return &recipe }}, writer: w, reader: r, runDir: dir}
		dispatch := func() error {
			state := stateFromReducedRunLogV2(p.state)
			position, err := binding.locateWave(r, state, p.state)
			if err != nil {
				return err
			}
			action := waveAction{Kind: waveDispatchCaptured, Members: []store.ContentRef{member.Assignment}}
			_, err = (ordinaryWaveEffects{}).applyWaveAction(&run, description, position, action)
			return err
		}
		if err := dispatch(); !errors.Is(err, errCleanupCapacityUnestablished) {
			t.Fatalf("unanswered onward dispatch: %v", err)
		}
		if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("unanswered production dispatch produced a marker: %v", err)
		}
		digest, err := prepareWaveJSON(&scope)
		if err != nil {
			t.Fatal(err)
		}
		body, err := json.Marshal(nativeOnwardResponse{nativeOnwardResponseSchema, "proceed", revision, digest.Ref.BlobRef})
		if err != nil {
			t.Fatal(err)
		}
		response, err := r.PutBlob(body)
		if err != nil {
			t.Fatal(err)
		}
		if err := appendAdmittedRunLogV2(w, r, dir, time.Now(), "interaction_answered", &scope.Stage, &scope.Step, []store.ContentRef{response}, map[string]any{"interaction_id": id, "revision": revision, "actions": []string{"proceed"}, "answer_input_index": len(p.state.Steps[scope.Step].Inputs), "onward_scope_digest": digest.Ref.BlobRef}); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		w, err = store.OpenRunWriter(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer w.Close()
		r, _, err = store.OpenReader(dir)
		if err != nil {
			t.Fatal(err)
		}
		if err := w.BindReopenedAuthority(r); err != nil {
			t.Fatal(err)
		}
		p, err = runLogProducerFor(w, r, dir)
		if err != nil {
			t.Fatal(err)
		}
		if err := w.SyncReopenedAuthority(); err != nil {
			t.Fatal(err)
		}
		run.writer, run.reader = w, r
		if err := dispatch(); err != nil {
			t.Fatalf("exact production dispatcher did not finish: %v", err)
		}
		if body, err := os.ReadFile(marker); err != nil || string(body) != "started" {
			t.Fatalf("production scheduler did not launch its exact actor: %q %v", body, err)
		}
		if len(p.state.Attempts) != 2 || p.state.Attempts["attempt-onward-task"].Outcome != "accepted" || !nativeOrdinaryCoverage(p.state.RunID, p.state.Attempts["attempt-onward-task"]) {
			t.Fatal("production scheduler lost its admitted result or scoped observation")
		}
		risks, _, err := nativeRetryRiskSnapshot(p.state)
		if err != nil || len(risks) != 1 || risks[0].Attempt != "attempt-exact" {
			t.Fatalf("onward result changed the older obligation: %+v %v", risks, err)
		}
	})
}

type darwinOnwardDispatchFixture struct {
	scope  nativeOnwardScope
	target catalog.ResolvedTarget
}

func (b darwinOnwardDispatchFixture) locateWave(r *store.Store, state State, log ReducedRunLog) (wavePosition, error) {
	member := b.scope.Members[0]
	wave, err := readJSON[AssignmentWaveV1](r, b.scope.Wave)
	if err != nil {
		return wavePosition{}, err
	}
	plan, err := readJSON[ParallelCallPlanV1](r, b.scope.Plan)
	if err != nil {
		return wavePosition{}, err
	}
	owner, err := readJSON[AssignmentV1](r, member.Assignment)
	if err != nil {
		return wavePosition{}, err
	}
	return wavePosition{Owner: stepByRef(&state, b.scope.Step), WaveRef: b.scope.Wave, Wave: &wave, WaveStatus: "authorized", Plan: &plan, PlanRef: b.scope.Plan, Members: []waveMemberPosition{{Owner: owner, Row: log.AssignmentExecution.Assignments[1], Request: member.Request}}}, nil
}

func (b darwinOnwardDispatchFixture) hydrateWaveMember(_ *store.Store, _ State, position wavePosition, member waveMemberPosition) (waveCallV8, error) {
	contract := admissionContract()
	contract.GenerationProjection.ProjectionRef = "fixture-projection"
	contract.GenerationProjection.GenerationSchemaSHA256 = framingRecoveryRecordRef(contract.GenerationProjection.GenerationSchema).BlobRef
	contract.GenerationProjection.Enforcement = catalog.EnforcementSubmissionTool
	call := stageCall{TaskRef: member.Owner.TaskRef, StageRef: member.Owner.StageRef, Role: member.Owner.RoleID, AssignmentRef: member.Row.AssignmentArtifactRef, DecisionRef: *member.Row.DecisionRef, WaveRef: position.WaveRef, Target: b.target, Contract: contract.GenerationProjection.GenerationSchema, CompatibleTargetRefs: []string{b.target.TargetRef}, Parse: func(body []byte) (any, error) { var v map[string]any; err := json.Unmarshal(body, &v); return v, err }, Semantic: func(any) error { return nil }}
	return waveCallV8{call: call, requestRef: member.Request, wire: []byte(nativeOnwardFixtureRequest057), envelope: request.ExecutorRequestV3{RequestSchema: request.ExecutorRequestSchemaV8, AssignmentRef: call.AssignmentRef, AssignmentDecisionRef: call.DecisionRef, ResponseContract: contract}}, nil
}
