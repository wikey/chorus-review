//go:build darwin && arm64 && cgo

package run

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/store"
)

// Exercise the shipped CLI rather than supplying the old test recipe selector.
// The provider/model/client strings deliberately name no compiled definition.
func TestNativeCatalogCLISubmission057(t *testing.T) {
	t.Run("finite-submission", func(t *testing.T) { testNativeCatalogCLISubmission(t, true) })
	t.Run("uncharacterized-transport", func(t *testing.T) { testNativeCatalogCLISubmission(t, false) })
}

func testNativeCatalogCLISubmission(t *testing.T, finite bool) {
	t.Helper()
	product, actor := os.Getenv("CHORUS057_CATALOG_CLI"), os.Getenv("CHORUS057_CATALOG_ACTOR")
	if !filepath.IsAbs(product) || !filepath.IsAbs(actor) {
		t.Skip("requires the exact staged Darwin CLI and finite MCP fixture")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(root, "controller-home")
	t.Setenv("HOME", home)
	userConfig, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	controls := map[string]any{}
	profile := inference.LaunchProfile{ClientRef: "catalog-fixture-without-recipe", ClientExecutablePath: actor, WiringKind: inference.WiringMCPStdio,
		ClientDeclaredControls: &controls, ClientOptions: map[string]string{},
		Limits: inference.Limits{TimeoutMS: 4500, TermGraceMS: 200, MaxStdoutBytes: 4096, MaxStderrBytes: 4096},
		SubmissionWiring: map[string]any{
			"argv": []any{"{client_executable}", "{mcp_config}"}, "stdin_source": "executor_request",
			"mcp_config": map[string]any{"mcpServers": map[string]any{"chorus": map[string]any{"command": "{server_binary}", "args": []any{"mcp-submit", "{evidence_dir}", "{nonce}", "{schema_sha256}", "{lifetime_ms}"}}}},
		},
	}
	if !finite {
		// The synthetic client ignores this extra field. The catalog
		// launch must still run, but the known finite topology does not apply.
		profile.SubmissionWiring["mcp_config"].(map[string]any)["extra"] = map[string]any{}
	}
	def := nativeRecipeTarget{profile: profile, provider: "ordinary-fixture-provider", model: "ordinary/model:declared", api: "ordinary-mcp-fixture"}
	display, err := os.ReadFile(productTestPath(t, "config/review-semantics-source/prompts/review-control-display-v2.0.0.md"))
	if err != nil {
		t.Fatal(err)
	}
	selection, err := writeNativeReviewFixtureInputs(root, userConfig, nativeReviewFixtureControl{stockTarget: &def, profile: profile}, display)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, product, "sing", "--profile", selection.ProfileID, "--focus", selection.FocusID, "--review-bundle", selection.ReviewBundlePath)
	cmd.Env = []string{"HOME=" + home, "TMPDIR=" + root, "PATH=/usr/bin:/bin", "LC_ALL=C", "CHORUS_FIXTURE_EMPTY_REVIEW_ROLE=systems_architect"}
	output, err := cmd.Output()
	var result SingResult
	if json.Unmarshal(output, &result) != nil || result.Run == nil {
		t.Fatalf("ordinary catalog CLI lost its attempted run: %s %v", output, err)
	}
	if finite && (err != nil || result.Outcome != "succeeded" || result.Status == nil || *result.Status != "terminal" || result.Report == nil || result.PendingInteraction != nil) {
		t.Fatalf("finite catalog submission did not reach the terminal report: %s %v", output, err)
	}
	reader, _, err := store.OpenReader(*result.Run)
	if err != nil {
		t.Fatal(err)
	}
	log, err := ReadReducedRunLogV2(reader, *result.Run)
	if err != nil || log.FirstUnreadable != nil || len(log.State.Attempts) != 1 {
		t.Fatalf("ordinary catalog CLI lost one exact attempt: %v %v", err, log.FirstUnreadable)
	}
	for _, attempt := range log.State.Attempts {
		if attempt.native == nil || !attempt.native.catalog || attempt.native.catalogSubmissionBound != finite || attempt.native.assessment != inference.NativeCatalogLaunchAssessment() || nativeOrdinaryCoverage(log.State.RunID, attempt) != finite || attempt.Outcome != "accepted" || attempt.nativeScope == nil || attempt.nativeScope.NonGroup != "unknown" {
			t.Fatal("catalog launch lost its result or overstated its observed progress scope")
		}
		index, err := assignmentIndexAtAttempt(log.State.AssignmentExecution.Assignments, attempt.Assignment)
		if err != nil {
			t.Fatal(err)
		}
		refs := log.State.AssignmentExecution.Assignments[index].AttemptRefs
		if len(refs) != 1 || attempt.Response == nil {
			t.Fatal("catalog Review must keep one attempt and its exact provider body")
		}
		wire, err := readJSON[reviewAttemptWire](reader, refs[0])
		if err != nil || wire.ProviderContentRef == nil || *wire.ProviderContentRef != *attempt.Response || wire.AdmissionFactRef == nil || wire.ProcessObservationRef == nil {
			t.Fatalf("catalog Review lost accepted provider evidence: %+v %v", wire, err)
		}
		fact, err := readJSON[ModelCallAdmissionV1](reader, *wire.AdmissionFactRef)
		if err != nil || fact.AttemptID != wire.AttemptRef || fact.Authorship != "provider" || fact.GenerationStatus != "accepted" || fact.CanonicalStatus != "accepted" || fact.Outcome != "accepted" || fact.DesignatedContentRef == nil || *fact.DesignatedContentRef != *attempt.Response {
			t.Fatalf("native catalog consumer did not retain the exact writer verdict: %+v %v", fact, err)
		}
		process, err := readJSON[inferenceProcessRecordV2](reader, *wire.ProcessObservationRef)
		if err != nil || process.Evidence.Submission.AdmissionResult != inference.AdmissionAccepted || process.Evidence.Submission.SubmissionSHA256 != attempt.Response.BlobRef {
			t.Fatalf("catalog consumer body differs from the product writer's receipt: %+v %v", process.Evidence.Submission, err)
		}
	}
}

func testNativeStockFixtureSing(t *testing.T, ctx context.Context, root, client string, endpoint netip.AddrPort, protocol nativeReviewProtocol) {
	t.Helper()
	vendor := filepath.Join(root, "v")
	if err := os.Mkdir(vendor, 0700); err != nil {
		t.Fatal(err)
	}
	wiring, member, dirs := inference.WiringMCPStdio, pinnedClaude, []string{"claude"}
	if protocol == piReviewProtocol {
		wiring, member, dirs = inference.WiringPiExtension, pinnedPiNode, []string{"node", "pi"}
	}
	for _, dir := range dirs {
		cmd := exec.CommandContext(ctx, "/bin/cp", "-cRP", filepath.Join(nativeReviewAssetRoot, dir), filepath.Join(vendor, dir))
		if err := cmd.Run(); err != nil {
			t.Fatalf("cannot make a private trial copy of the sealed vendor input %s: %v", dir, err)
		}
	}
	origin := "http://" + endpoint.String()
	definition, settings, ok := stockNativeDefinitionAt(wiring, filepath.Join(vendor, member), origin)
	if !ok {
		t.Fatal("private layout did not materialize the one exact installed candidate")
	}
	for _, dir := range definition.recipe.LocalConfiguration.PrivateDirectories {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if os.Getenv("CHORUS057_T012_MODE") == "stock-result-faults" {
		definition.target.profile.Limits = inference.Limits{TimeoutMS: 6500, TermGraceMS: 200, MaxStdoutBytes: 1 << 20, MaxStderrBytes: 1 << 20}
	}
	control := nativeReviewFixtureControl{stockTarget: &definition.target, profile: definition.target.profile, settings: settings}
	userConfig, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	display := nativeFixtureRead(t, filepath.Join(nativeReviewBatchRoot, "driver/review-control-display.md"), 64<<10)
	selection, err := writeNativeReviewFixtureInputs(root, userConfig, control, display)
	if err != nil {
		t.Fatal(err)
	}
	product := filepath.Join(nativeReviewBatchRoot, "bundle", "bin", "chorus-review")
	invoke := func() (SingResult, error) {
		call, cancel := context.WithTimeout(ctx, 12*time.Second)
		defer cancel()
		cmd := exec.CommandContext(call, product, "sing", "--profile", selection.ProfileID, "--focus", selection.FocusID, "--review-bundle", selection.ReviewBundlePath)
		// The audited build overlay is the only consumer of this input. Both
		// owner and client get their independent, code-selected environments.
		cmd.Env = append(os.Environ(), "CHORUS057_TEST_STOCK_ORIGIN="+origin)
		out, err := cmd.Output()
		var result SingResult
		if call.Err() != nil || json.Unmarshal(out, &result) != nil {
			t.Fatalf("stock-selector CLI did not return a bounded result: %v %v", err, call.Err())
		}
		return result, err
	}
	if os.Getenv("CHORUS057_T012_MODE") == "stock-result-faults" {
		testNativeStockResultFaults(t, root, client, definition, invoke)
		return
	}
	opened := map[string]string{}
	for _, phase := range []string{"first", "repeat"} {
		result, err := invoke()
		if err != nil {
			t.Fatalf("ordinary stock-selector CLI failed during %s: %v", phase, err)
		}
		runDir := checkNativeStockFixtureResult(t, root, client, definition, result, phase)
		if _, ok := opened[runDir]; ok {
			t.Fatal("repeat reused the old run identity")
		}
		opened[runDir] = nativeReviewHex(nativeFixtureRead(t, filepath.Join(runDir, store.RunLogV2Name), 8<<20))
	}
	setting := definition.recipe.Config[0].Path
	original := nativeFixtureRead(t, setting, 64<<10)
	if string(original) != string(settings[setting]) {
		t.Fatal("positive run changed its pinned settings")
	}
	if err := os.WriteFile(setting, append(original, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	changed, _ := invoke()
	if changed.Run == nil || filepath.Dir(*changed.Run) != filepath.Join(root, "storage") || changed.Report != nil {
		t.Fatal("settings drift did not return a private run refusal without report")
	}
	reader, _, err := store.OpenReader(*changed.Run)
	if err != nil {
		t.Fatal(err)
	}
	log, err := ReadReducedRunLogV2(reader, *changed.Run)
	if err != nil || log.FirstUnreadable != nil || len(log.State.Attempts) != 0 {
		t.Fatalf("settings drift entered an attempt or had unreadable evidence: %v", err)
	}
	for runDir, hash := range opened {
		if nativeReviewHex(nativeFixtureRead(t, filepath.Join(runDir, store.RunLogV2Name), 8<<20)) != hash {
			t.Fatal("fresh settings drift rewrote a previously admitted run")
		}
	}
	fmt.Printf("native_review_stock_drift=%s scoped_entries=0 original_runs_unchanged=2\n", client)
}

func checkNativeStockFixtureResult(t *testing.T, root, client string, definition installedNativeDefinition, result SingResult, phase string) string {
	t.Helper()
	if result.Outcome != "succeeded" || result.Run == nil || result.Status == nil || *result.Status != "terminal" || result.PendingInteraction != nil || result.Report == nil {
		t.Fatalf("ordinary stock-selector CLI did not finish: outcome=%s run=%t pending=%t report=%t", result.Outcome, result.Run != nil, result.PendingInteraction != nil, result.Report != nil)
	}
	runDir := *result.Run
	if filepath.Dir(runDir) != filepath.Join(root, "storage") || *result.Report != filepath.Join(runDir, "report.md") {
		t.Fatal("ordinary CLI result points outside its private case")
	}
	reader, _, err := store.OpenReader(runDir)
	if err != nil {
		t.Fatal(err)
	}
	log, err := ReadReducedRunLogV2(reader, runDir)
	if err != nil || log.FirstUnreadable != nil || len(log.State.Attempts) != 1 || log.State.Terminal == nil || len(log.State.Interactions) != 0 {
		t.Fatalf("ordinary CLI log does not show one terminal Review attempt: %v", err)
	}
	for _, attempt := range log.State.Attempts {
		binding, bound := nativeScopeBinding(log.State.RunID, attempt)
		if !bound || binding.RecipeID != definition.recipe.ID || !nativeOrdinaryCoverage(log.State.RunID, attempt) {
			t.Fatal("stock selector did not produce the exact scoped ordinary attempt")
		}
	}
	report := nativeFixtureRead(t, *result.Report, 1<<20)
	fmt.Printf("native_review_stock_client=%s phase=%s recipe=%s command=sing opening=ordinary_catalog attempts=1 ordinary_scope=admitted provider_origin=fixture_build_overlay terminal=true report_sha256=%s\n", client, phase, definition.recipe.ID, nativeReviewHex(report))
	return runDir
}
