package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	runpkg "github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
)

const fixtureProgressPending = "/fixture/run/blobs/sha256/aa/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

func assertWaitingProgressWire(t *testing.T, got progressBaselineCapture, path, command string) map[string]any {
	t.Helper()
	validateCLIJSON(t, "../../schemas/command-result-v2.schema.json", []byte(got.Stdout))
	x := decodeResult(t, []byte(got.Stdout))
	brief := checkProgressBaselinePending(t, x, false)
	if x["run"] != path || x["log"] != filepath.Join(path, store.RunLogV2Name) || x["report"] != filepath.Join(path, "report.md") {
		t.Fatalf("unbound result paths: %+v", x)
	}
	want := `{"schema_version":"chorus-review.command-result.v2","command":"` + command + `","outcome":"succeeded","run":"/fixture/run","status":"awaiting_input","log":"/fixture/run/run-log.jsonl","report":"/fixture/run/report.md","pending_interaction":"` + fixtureProgressPending + `","failure_code":null}` + "\n"
	wire := strings.NewReplacer(brief, fixtureProgressPending, path, "/fixture/run").Replace(got.Stdout)
	if got.Exit != 0 || wire != want {
		t.Fatalf("result changed after locator-only normalization: exit=%d\ngot  %q\nwant %q", got.Exit, wire, want)
	}
	return x
}

func spawnProgressJourneyCLI(t *testing.T, binary string, argv ...string) progressBaselineCapture {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, argv...)
	var out, diag bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &diag
	exit := 0
	if err := cmd.Run(); err != nil {
		var status *exec.ExitError
		if !errors.As(err, &status) || ctx.Err() != nil {
			t.Fatalf("fixture %s: %v stderr=%q", argv[0], err, diag.String())
		}
		exit = status.ExitCode()
	}
	return progressBaselineCapture{out.String(), diag.String(), exit}
}

func readLinuxProgressOracle(t *testing.T) map[string]progressBaselineCapture {
	t.Helper()
	data, err := os.ReadFile("testdata/progress/linux-v0.7.0.json")
	if err != nil {
		t.Fatal(err)
	}
	var want map[string]progressBaselineCapture
	if err := json.Unmarshal(data, &want); err != nil || len(want) != 4 {
		t.Fatalf("invalid released baseline: %v", err)
	}
	return want
}

func TestProgressJourneyCounselStreams062(t *testing.T) {
	// Single-member Aria makes line order deterministic; the separate
	// held-peer Review/Framing tests cover renderer order under concurrency.
	const fresh = "design-review-fixture · aria-fixture\n\n" +
		"Review · 1 call planned\n  Generalist — generalist-primary\n\n" +
		"1/1 settled · Generalist — response accepted\n\n" +
		"Review complete · responses accepted for 1 of 1 role\n{warning}" +
		"Waiting for your decision · Framing input\n"
	const framing = "Framing · Raw ballots · 1 call planned\n  Generalist — generalist-primary\n" +
		"1/1 settled · Generalist — ballot accepted\n\n" +
		"Framing · Questions · 1 call planned\n  Generalist — generalist-primary\n" +
		"1/1 settled · Generalist — response accepted\n{warning}Waiting for your decision · Framing questions\n"
	const counsel = "Framing · Problem Counsel · 1 call planned\n  Generalist — generalist-primary\n" +
		"1/1 settled · Generalist — counsel accepted\n{warning}Waiting for your decision · Problem portfolio\n"
	for _, quiet := range []bool{false, true} {
		t.Run(fmt.Sprintf("quiet=%t", quiet), func(t *testing.T) {
			root := t.TempDir()
			binary := activateInstalledTestBundle(t)
			bundle := writeManagedFixtureReviewBundle(t, root)
			installUserConfig(t, root, directCatalogYAML("/forbidden/external-client", []string{"generalist-primary"}))
			storage := filepath.Join(root, "storage")
			if err := os.Mkdir(storage, 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(storage, 0755); err != nil {
				t.Fatal(err)
			}
			call := func(argv ...string) progressBaselineCapture {
				t.Helper()
				if quiet {
					argv = append(argv, "--quiet")
				}
				if runtime.GOOS == "linux" {
					return spawnProgressJourneyCLI(t, binary, argv...)
				}
				got, _ := captureBoundaryProgress(t.Context(), argv, true, nil)
				return got
			}
			warning := "warning: existing managed path " + storage + " has broader mode 0755; unchanged\n"
			check := func(got progressBaselineCapture, progress string) {
				t.Helper()
				want := warning
				if !quiet {
					want = strings.ReplaceAll(progress, "{warning}", warning)
				}
				if got.Stderr != want {
					t.Fatalf("separate ordinary diagnostic/progress comparison: got %q want %q", got.Stderr, want)
				}
			}
			input := []string{"sing", "--profile", "aria-fixture", "--focus", "design-review-fixture", "--review-bundle", bundle, "--catalog", "fixture"}
			initial := call(input...)
			path := decodeResult(t, []byte(initial.Stdout))["run"].(string)
			assertWaitingProgressWire(t, initial, path, "sing")
			check(initial, fresh)
			j := &boundaryJourney{t: t, root: root, path: path}
			j.boundary("framing", "framing_input", "framing_input")
			var last progressBaselineCapture
			j.command = func(argv ...string) map[string]any {
				last = call(argv...)
				return assertWaitingProgressWire(t, last, path, argv[0])
			}
			j.answerDefault("framing-input")
			j.boundary("framing", "framing_questions", "framing_questions")
			check(last, framing)
			historical := filepath.Join(path, store.RunLogV2Name)
			before, err := os.ReadFile(historical)
			if err != nil {
				t.Fatal(err)
			}
			j.command("sing", "--run", path)
			j.boundary("framing", "framing_questions", "framing_questions")
			check(last, "{warning}Waiting for your decision · Framing questions\n")
			if b, err := os.ReadFile(historical); err != nil || !bytes.Equal(before, b) {
				t.Fatalf("re-entry changed the admitted work: %v", err)
			}
			j.answerDefault("framing-answers")
			state := j.boundary("framing", "framing_portfolio", "framing_portfolio")
			check(last, counsel)
			if requests, ok := journeyStepRequests(state, "framing_counsel"); requests != 1 || !ok || journeySettlements(j, "framing_counsel") != 1 {
				t.Fatal("quiet or output transport changed admitted Counsel work")
			}
		})
	}
}

// Executable twins for the admitted single-call actions. Changing fixture
// input after the first failure controls the response, not the captured client,
// request path, or retry authority.
func exerciseProgressRecoveryStreams062(t *testing.T, native, supply bool, execute func(*testing.T, string, ...string) progressBaselineCapture) {
	t.Helper()
	for _, quiet := range []bool{false, true} {
		t.Run(fmt.Sprintf("quiet=%t", quiet), func(t *testing.T) {
			root := t.TempDir()
			binary := activateInstalledTestBundle(t)
			helper, marker := filepath.Join(root, "client"), filepath.Join(root, "initial-malformed")
			if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", helper, "../inference/testdata/fakeclient").CombinedOutput(); err != nil {
				t.Fatalf("build fixture: %v %s", err, out)
			}
			if err := os.WriteFile(marker, nil, 0600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("CHORUS_FIXTURE_MALFORM_WHEN_FILE", marker)
			calls := filepath.Join(root, "calls")
			t.Setenv("CHORUS_FIXTURE_COUNT_FILE", calls)
			const primary, replacement = "generalist-primary", "generalist-replacement"
			config := installReviewOnlyV3UserFixture(t, root, directCatalogYAML(helper, []string{primary, replacement}))
			profiles := filepath.Join(filepath.Dir(config), "profiles.yaml")
			raw, err := os.ReadFile(profiles)
			if err != nil || strings.Count(string(raw), "[generalist-primary]") != 1 {
				t.Fatalf("lost fixture roster preimage: %v", err)
			}
			if err := os.WriteFile(profiles, bytes.Replace(raw, []byte("[generalist-primary]"), []byte("[generalist-primary, generalist-replacement]"), 1), 0600); err != nil {
				t.Fatal(err)
			}
			bundle := writeManagedFixtureReviewBundle(t, root)
			initial := spawnProgressJourneyCLI(t, binary, "sing", "--profile", "aria", "--focus", "implementation-readiness", "--review-bundle", bundle)
			if initial.Exit != 0 {
				t.Fatalf("did not reach recovery: %+v", initial)
			}
			x := decodeResult(t, []byte(initial.Stdout))
			_ = checkProgressBaselinePending(t, x, native)
			path := x["run"].(string)
			reader, _, err := store.OpenReader(path)
			if err != nil {
				t.Fatal(err)
			}
			before, err := runpkg.ReadReducedRunLogV2(reader, path)
			if err != nil || before.FirstUnreadable != nil || len(before.State.Attempts) != 1 {
				t.Fatalf("missing original admitted attempt: %v", err)
			}
			id := before.State.PendingInteraction.InteractionRef
			failure := before.State.Interactions[id].Recovery.Failures[0]
			schema, shownAction, target := "chorus-review.assignment-recovery-response.v1", "Remap authorized", replacement
			choice := map[string]any{"assignment_ref": failure.Assignment, "action": "dispatch_target", "target_ref": replacement}
			if native {
				schema, shownAction, target = "chorus-review.assignment-recovery-response.v2", "Retry authorized", primary
				choice = map[string]any{"assignment_ref": failure.Assignment, "action": "retry_same_target"}
			}
			if supply {
				exact := []byte(`{"findings":[{"finding_type":"defect","severity":"medium","title":"Supplied","concern":"Supplied concern.","rationale":"Supplied rationale.","evidence":[{"source_ref":"plan","quote":"plan"}],"suggested_action":"Supplied action."}]}`)
				file := filepath.Join(root, "supplied.json")
				if err := os.WriteFile(file, exact, 0600); err != nil {
					t.Fatal(err)
				}
				choice = map[string]any{"assignment_ref": failure.Assignment, "action": "operator_supply_response", "response_path": file, "response_sha256": fmt.Sprintf("%x", sha256.Sum256(exact)), "preparation": "manual"}
			}
			if err := os.Remove(marker); err != nil {
				t.Fatal(err)
			}
			var got progressBaselineCapture
			j := &boundaryJourney{t: t, root: root, path: path, command: func(argv ...string) map[string]any {
				if quiet {
					argv = append(argv, "--quiet")
				}
				got = execute(t, binary, argv...)
				return nil
			}}
			j.answer("authorized-recovery", map[string]any{"response_schema": schema, "action": "resolve_assignments", "assignment_actions": []any{choice}})
			if got.Exit != 0 {
				t.Fatalf("authorized recovery failed: %+v", got)
			}
			validateCLIJSON(t, "../../schemas/command-result-v2.schema.json", []byte(got.Stdout))
			core := got.Stdout
			diagnostic := ""
			if native {
				view, err := runpkg.ReadNativeRecoveryView(path)
				if err != nil || view == nil || len(view.Outstanding) != 1 || view.Disclosure != nil {
					t.Fatalf("successful retry lost the original uncertainty or falsely left a pending disclosure: %+v %v", view, err)
				}
				golden, err := os.ReadFile("testdata/progress/darwin-arm64-v0.7.0-assignment.txt")
				if err != nil {
					t.Fatal(err)
				}
				line, _, _ := strings.Cut(string(golden), "\n")
				risk := view.Outstanding[0]
				diagnostic = strings.NewReplacer("{wave}", risk.Wave.BlobRef, "{assignment}", risk.Assignment.BlobRef).Replace(line) + "\n"
				exact, err := json.Marshal(view)
				const resultEnd = ",\"failure_code\":null}\n"
				suffix := `,"native_recovery":` + string(exact) + resultEnd
				if err != nil || !strings.HasSuffix(core, suffix) {
					t.Fatalf("retry did not keep exact native wire bytes: %q %v", core, err)
				}
				core = strings.TrimSuffix(core, suffix) + resultEnd
			}
			want := diagnostic
			if !quiet {
				want = "Review · " + shownAction + " · 1 call planned\n  Generalist — " + target + "\n" + "1/1 settled · Generalist — response accepted\n"
				if supply {
					want = "Review response accepted · Generalist · supplied by you\n"
				}
				want += "\nReview complete · responses accepted for 1 of 1 role\n" + diagnostic + "Run complete\n"
			}
			if got.Stderr != want {
				t.Fatalf("return transcript got %q want %q", got.Stderr, want)
			}
			result := decodeResult(t, []byte(got.Stdout))
			const terminal = `{"schema_version":"chorus-review.command-result.v2","command":"cue","outcome":"succeeded","run":"/fixture/run","status":"terminal","log":"/fixture/run/run-log.jsonl","report":"/fixture/run/report.md","pending_interaction":null,"failure_code":null}` + "\n"
			if result["run"] != path || strings.ReplaceAll(core, path, "/fixture/run") != terminal {
				t.Fatalf("same admitted action did not return exact terminal CLI result: %q", got.Stdout)
			}
			after, err := runpkg.ReadReducedRunLogV2(reader, path)
			b, launchErr := os.ReadFile(calls)
			wantCalls := 2
			if supply {
				wantCalls = 1
			}
			if err != nil || after.FirstUnreadable != nil || len(after.State.Attempts) != wantCalls || after.State.PendingInteraction != nil || after.State.Interactions[id].Answer == nil || launchErr != nil || string(b) != strings.Repeat("call\n", wantCalls) {
				t.Fatalf("observing %s changed authorized work: calls=%q %v %v", shownAction, b, launchErr, err)
			}
			state := readState(t, path)
			if state.ReviewControl.CompletedReviewRef == nil || state.ReviewControl.ApprovedReviewRecordRef != nil {
				t.Fatal("missing Review closure or invented approval")
			}
			selected, supplied := 0, 0
			for _, row := range state.AssignmentExecution.Assignments {
				if row.Status != "selected" {
					continue
				}
				if row.OperatorResponseRef != nil && len(row.AttemptRefs) == 0 {
					supplied++
				} else if row.SelectedTargetRef == target {
					selected++
				}
			}
			if supply {
				if selected != 0 || supplied != 1 || len(after.State.AssignmentExecution.Waves) != len(before.State.AssignmentExecution.Waves) {
					t.Fatal("operator supply credited a provider or added a wave")
				}
			} else if selected != 1 {
				t.Fatal("expected admitted target missing")
			}
			if state.Run.Status != "terminal" {
				t.Fatal("expected terminal state missing")
			}
		})
	}
}

func TestPackagedLinuxRemapProgress062(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("ordinary captured target remap requires the Linux fixture route")
	}
	exerciseProgressRecoveryStreams062(t, false, false, spawnProgressJourneyCLI)
}

func TestPackagedLinuxOperatorSupplyProgress062(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("ordinary recovery supply is bound here to the Linux pipe")
	}
	exerciseProgressRecoveryStreams062(t, false, true, spawnProgressJourneyCLI)
}

// This opt-in evidence case needs a verified v0.7.0 binary plus its original
// bundle assets. It creates only a synthetic run in t.TempDir and never
// activates the release or uses the surrounding configuration.
func TestProgressContinuesReleaseCapturedRecovery062(t *testing.T) {
	baseline := os.Getenv("CHORUS_TEST_V070_BINARY")
	if baseline == "" {
		t.Skip("no verified v0.7.0 bundle supplied; fixed historical oracles still run")
	}
	if !filepath.IsAbs(baseline) {
		t.Fatal("release binary must have an absolute path")
	}
	const released = "1a5bf00cfa5021398cd8ec41a820b0a77ded4935"
	version, err := exec.CommandContext(t.Context(), baseline, "--version").CombinedOutput()
	if err != nil || !strings.Contains(string(version), "v0.7.0 commit="+released+" ") {
		t.Fatalf("release identity mismatch: %q %v", version, err)
	}
	builder := spawnProgressJourneyCLI(t, baseline, append([]string{"sing"}, fixtureArgs(t, t.TempDir(), "malformed")...)...)
	if builder.Exit != 0 {
		t.Fatalf("release could not create pending fixture: %+v", builder)
	}
	seed := decodeResult(t, []byte(builder.Stdout))
	path := seed["run"].(string)
	checkProgressBaselinePending(t, seed, runtime.GOOS == "darwin")
	reader, _, err := store.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	read := func() runpkg.AdmittedRunLogV2 {
		t.Helper()
		got, err := runpkg.ReadReducedRunLogV2(reader, path)
		if err != nil || got.FirstUnreadable != nil {
			t.Fatalf("historical run unreadable: %v %+v", err, got.FirstUnreadable)
		}
		return got
	}
	before := read()
	pending := before.State.PendingInteraction.InteractionRef
	if len(before.State.Attempts) != 1 || before.State.Interactions[pending].Recovery == nil {
		t.Fatal("not an admitted release recovery")
	}
	logPath := filepath.Join(path, store.RunLogV2Name)
	orig, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	candidate, err := executablePath()
	if err != nil {
		t.Fatal(err)
	}
	oldListen := spawnProgressJourneyCLI(t, baseline, "listen", "--format", "json", path)
	newListen := spawnProgressJourneyCLI(t, candidate, "listen", "--format", "json", path)
	validateCLIJSON(t, "../../schemas/listen-result-v2.schema.json", []byte(newListen.Stdout))
	var info struct {
		Recent json.RawMessage `json:"recent_progress"`
	}
	if err := json.Unmarshal([]byte(newListen.Stdout), &info); err != nil || string(info.Recent) != "[]" || oldListen != newListen || newListen.Exit != 0 {
		t.Fatalf("Listen changed historical fixture, populated progress or lost schema: old=%+v new=%+v err=%v", oldListen, newListen, err)
	}
	continueArgs := []string{"sing", "--run", path}
	oldReturn := spawnProgressJourneyCLI(t, baseline, continueArgs...)
	newReturn := spawnProgressJourneyCLI(t, candidate, append(continueArgs, "--quiet")...)
	oldReturn.Stderr = strings.TrimPrefix(oldReturn.Stderr, "continuing captured run\n")
	validateCLIJSON(t, "../../schemas/command-result-v2.schema.json", []byte(newReturn.Stdout))
	if oldReturn != newReturn || oldReturn.Exit != 0 {
		t.Fatalf("progress changed historical machine/diagnostic bytes: old=%+v new=%+v", oldReturn, newReturn)
	}
	if b, err := os.ReadFile(logPath); err != nil || !bytes.Equal(orig, b) {
		t.Fatalf("reading or reopening rewrote the release prefix: %v", err)
	}
	schema := before.State.Interactions[pending].Recovery.RecoverySchema
	if schema == "chorus-review.assignment-recovery-interaction.v2" {
		schema = "chorus-review.assignment-recovery-response.v2"
	} else {
		schema = "chorus-review.assignment-recovery-response.v1"
	}
	file := filepath.Join(t.TempDir(), "stop.yaml")
	wire := fmt.Sprintf("cue_schema: chorus-review.cue-response.v2\ninteraction_ref: %s\nresponse: {response_schema: %s, action: stop}\n", pending, schema)
	if err := os.WriteFile(file, []byte(wire), 0600); err != nil {
		t.Fatal(err)
	}
	stopped := spawnProgressJourneyCLI(t, candidate, "cue", path, "--answer", file, "--quiet")
	after := read()
	settled := after.State.Interactions[pending]
	if stopped.Exit != 0 || after.State.Status != "failed" || after.State.PendingInteraction != nil || settled.Open || settled.Answer == nil || len(after.State.Attempts) != 1 {
		t.Fatalf("valid historical recovery did not use its original authority without replay: %+v", stopped)
	}
}
