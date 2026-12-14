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

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/wikey/chorus-review/internal/buildinfo"
	"github.com/wikey/chorus-review/internal/bundle"
	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/request"
	runpkg "github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
)

func TestSingStdoutAndListenAreExactAndReadOnly(t *testing.T) {
	root := t.TempDir()
	args := fixtureArgs(t, root, "review")
	var stdout, stderr bytes.Buffer
	if code := Run(context.Background(), append([]string{"sing"}, args...), &stdout, &stderr); code != 0 {
		t.Fatalf("sing code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	if bytes.Count(stdout.Bytes(), []byte("\n")) != 1 || !strings.Contains(stderr.String(), "dispatching selected targets") {
		t.Fatalf("stream contract stdout=%q stderr=%q", stdout.String(), stderr.String())
	}
	validateCLIJSON(t, "../../schemas/command-result-v2.schema.json", stdout.Bytes())
	var result struct {
		SchemaVersion string `json:"schema_version"`
		Command       string `json:"command"`
		Outcome       string `json:"outcome"`
		Run           string `json:"run"`
		Status        string `json:"status"`
		Log           string `json:"log"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &result); err != nil || result.SchemaVersion != "chorus-review.command-result.v2" || result.Command != "sing" || result.Outcome != "succeeded" || result.Status != "terminal" {
		t.Fatalf("result = %#v, %v", result, err)
	}
	if !filepath.IsAbs(result.Run) || result.Log != filepath.Join(result.Run, store.RunLogV2Name) {
		t.Fatalf("result locators = %#v", result)
	}
	before := snapshot(t, filepath.Dir(filepath.Dir(result.Run)))
	stdout.Reset()
	stderr.Reset()
	if code := Run(context.Background(), []string{"listen", "--format", "json", result.Run}, &stdout, &stderr); code != 0 {
		t.Fatalf("listen code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	if bytes.Count(stdout.Bytes(), []byte("\n")) != 1 || !json.Valid(bytes.TrimSpace(stdout.Bytes())) {
		t.Fatalf("listen JSON = %q", stdout.String())
	}
	validateCLIJSON(t, "../../schemas/listen-result-v2.schema.json", stdout.Bytes())
	after := snapshot(t, filepath.Dir(filepath.Dir(result.Run)))
	if !equalSnapshot(before, after) {
		t.Fatalf("listen mutated storage: before=%v after=%v", before, after)
	}
}

func TestUnresolvedSingReturnsAwaitingInputAndAbsoluteBrief(t *testing.T) {
	root := t.TempDir()
	args := fixtureArgs(t, root, "malformed")
	var stdout, stderr bytes.Buffer
	if code := Run(context.Background(), append([]string{"sing"}, args...), &stdout, &stderr); code != 0 {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	validateCLIJSON(t, "../../schemas/command-result-v2.schema.json", stdout.Bytes())
	var result struct {
		Run     string `json:"run"`
		Status  string `json:"status"`
		Pending string `json:"pending_interaction"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &result); err != nil || result.Status != "awaiting_input" || !filepath.IsAbs(result.Pending) {
		t.Fatalf("result=%#v err=%v", result, err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := Run(context.Background(), []string{"listen", "--format", "json", result.Run}, &stdout, &stderr); code != 0 {
		t.Fatalf("unresolved listen code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	validateCLIJSON(t, "../../schemas/listen-result-v2.schema.json", stdout.Bytes())
}

// The fixture captures the platform's recovery contract. Keep the historical
// Linux response and require a scoped request before choosing v2 on Darwin.
func reviewFixtureRecoverySchema(t *testing.T, interaction runpkg.ReducedLogInteraction) string {
	t.Helper()
	if interaction.Recovery == nil {
		t.Fatal("fixture did not capture a recovery interaction")
	}
	if runtime.GOOS == "darwin" {
		if interaction.Recovery.RecoverySchema != "chorus-review.assignment-recovery-interaction.v2" {
			t.Fatalf("expected scoped Darwin recovery, got %s", interaction.Recovery.RecoverySchema)
		}
		return "chorus-review.assignment-recovery-response.v2"
	}
	return "chorus-review.assignment-recovery-response.v1"
}

func TestCueCommandCommitsSharedReviewRecoveryStop(t *testing.T) {
	root := t.TempDir()
	args := fixtureArgs(t, root, "malformed")
	var stdout, stderr bytes.Buffer
	if code := Run(context.Background(), append([]string{"sing"}, args...), &stdout, &stderr); code != 0 {
		t.Fatalf("sing code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	var initial struct {
		Run string `json:"run"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &initial); err != nil {
		t.Fatal(err)
	}
	const interactionRef = "interaction-000001"
	reader, _, err := store.OpenReader(initial.Run)
	if err != nil {
		t.Fatal(err)
	}
	before, err := runpkg.ReadReducedRunLogV2(reader, initial.Run)
	if err != nil || before.FirstUnreadable != nil {
		t.Fatalf("could not read pending recovery: %v %+v", err, before.FirstUnreadable)
	}
	schema := reviewFixtureRecoverySchema(t, before.State.Interactions[interactionRef])
	answer := filepath.Join(root, "stop.yaml")
	if err := os.WriteFile(answer, fmt.Appendf(nil, "cue_schema: chorus-review.cue-response.v2\ninteraction_ref: %s\nresponse: {response_schema: %s, action: stop}\n", interactionRef, schema), 0o600); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := Run(context.Background(), []string{"cue", initial.Run, "--answer", answer}, &stdout, &stderr); code != 0 {
		t.Fatalf("cue code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	validateCLIJSON(t, "../../schemas/command-result-v2.schema.json", stdout.Bytes())
	stateBytes, err := testProjectedStateBytes(initial.Run)
	state, decodeErr := runpkg.DecodeState(stateBytes)
	if err != nil || decodeErr != nil || state.Run.Status != "failed" || state.PendingInteraction != nil {
		t.Fatalf("stopped state=%#v read=%v decode=%v", state, err, decodeErr)
	}
	admitted, err := runpkg.ReadReducedRunLogV2(reader, initial.Run)
	if err != nil || admitted.FirstUnreadable != nil || admitted.State.Status != "failed" {
		t.Fatalf("stop absent from v2 log: %+v err=%v", admitted.State, err)
	}
	interaction := admitted.State.Interactions["interaction-000001"]
	if interaction.Open || interaction.Answer == nil || len(interaction.Actions) != 1 || interaction.Actions[0] != "stop" {
		t.Fatalf("v2 stop not answered: %+v", interaction)
	}
	if review := admitted.State.Steps["review"]; review.Status != "failed" || review.Result != nil {
		t.Fatalf("shared recovery stop fabricated a Review result: %+v", review)
	}
	stdout.Reset()
	stderr.Reset()
	if code := Run(context.Background(), []string{"listen", "--format", "json", initial.Run}, &stdout, &stderr); code != 0 {
		t.Fatalf("failed listen code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	validateCLIJSON(t, "../../schemas/listen-result-v2.schema.json", stdout.Bytes())
	var failedView map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &failedView); err != nil || failedView["status"] != "failed" || failedView["pending_interaction"] != nil || failedView["terminal_disposition"] != nil {
		t.Fatalf("failed listen=%v err=%v", failedView, err)
	}
}

func TestArchiveRouterAndListenFileDispatch(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Run(context.Background(), []string{"archive"}, &stdout, &stderr); code != 2 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "archive requires one live run path") {
		t.Fatalf("archive code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	fixture := filepath.Join("..", "..", "testdata", "m2-archive", "format", "terminal.chorus")
	if code := Run(context.Background(), []string{"listen", fixture}, &stdout, &stderr); code != 1 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "archive invalid at stage 2") {
		t.Fatalf("listen code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
}

func TestForkRouterDispatchesUsage(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Run(context.Background(), []string{"fork"}, &stdout, &stderr); code != 2 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "fork requires one source") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
}

func TestTopAndSubcommandHelpAndVersionAreBundleIndependent(t *testing.T) {
	release, binary := cliReleaseBinary(t)
	root := t.TempDir()
	t.Setenv("HOME", root)
	prior := executablePath
	executablePath = func() (string, error) { return "", errors.New("must not inspect executable") }
	t.Cleanup(func() { executablePath = prior })
	for _, test := range []struct {
		name   string
		args   []string
		golden string
	}{
		{name: "top long", args: []string{"--help"}, golden: "top.txt"},
		{name: "top short", args: []string{"-h"}, golden: "top.txt"},
		{name: "sing", args: []string{"sing", "--help"}, golden: "sing.txt"},
		{name: "listen", args: []string{"listen", "--help"}, golden: "listen.txt"},
		{name: "cue", args: []string{"cue", "--help"}, golden: "cue.txt"},
		{name: "fork", args: []string{"fork", "--help"}, golden: "fork.txt"},
		{name: "archive", args: []string{"archive", "--help"}, golden: "archive.txt"},
		{name: "verify bundle", args: []string{"verify-bundle", "--help"}, golden: "verify-bundle.txt"},
		{name: "MCP submit", args: []string{"mcp-submit", "--help"}, golden: "mcp-submit.txt"},
	} {
		t.Run(test.name, func(t *testing.T) {
			want, err := os.ReadFile(filepath.Join("testdata", "help", test.golden))
			if err != nil {
				t.Fatal(err)
			}
			var stdout, stderr bytes.Buffer
			if code := Run(context.Background(), test.args, &stdout, &stderr); code != 0 || !bytes.Equal(stdout.Bytes(), want) || stderr.Len() != 0 {
				t.Fatalf("args=%v code=%d\nstdout=%q\nwant=%q\nstderr=%q", test.args, code, stdout.String(), want, stderr.String())
			}
		})
	}
	var stdout, stderr bytes.Buffer
	if code := Run(context.Background(), []string{"--version"}, &stdout, &stderr); code != 0 || stdout.String() != buildinfo.Current().Render()+"\n" || stderr.Len() != 0 {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	entries, _ := os.ReadDir(root)
	if len(entries) != 0 {
		t.Fatalf("help/version mutated HOME: %v", entries)
	}
	cmd := exec.Command(binary, "--version")
	data, err := cmd.Output()
	if err != nil || string(data) != release.Render()+"\n" {
		t.Fatalf("release version=%q err=%v", data, err)
	}
}

func TestVerifyBundleUsageAndHelp(t *testing.T) {
	for name, args := range map[string][]string{"relative": {"verify-bundle", "--bundle-root", "relative"}, "duplicate": {"verify-bundle", "--bundle-root", "/a", "--bundle-root", "/b"}, "single dash": {"verify-bundle", "-bundle-root=/a"}} {
		t.Run(name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := Run(context.Background(), args, &stdout, &stderr); code != 2 || stdout.Len() != 0 {
				t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
			}
		})
	}
	var stdout, stderr bytes.Buffer
	if code := Run(context.Background(), []string{"verify-bundle", "--help"}, &stdout, &stderr); code != 0 || stdout.Len() == 0 || stderr.Len() != 0 {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
}

func TestCueUsageErrorsEmitNoResult(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Run(context.Background(), []string{"cue", "run"}, &stdout, &stderr); code != 2 || stdout.Len() != 0 {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
}

func TestCueStateReplacementFlagIsUnsupported(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Run(context.Background(), []string{"cue", "/tmp/not-opened", "--state", "/tmp/not-read"}, &stdout, &stderr); code != 2 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "flag provided but not defined") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
}

func TestInterruptedSingExits130WithoutStdoutResult(t *testing.T) {
	root := t.TempDir()
	args := fixtureArgs(t, root, "sleep")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var stdout, stderr bytes.Buffer
	if code := Run(ctx, append([]string{"sing"}, args...), &stdout, &stderr); code != 130 {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	if stdout.Len() != 0 {
		t.Fatalf("interrupt manufactured command result: %q", stdout.String())
	}
}

func TestPostParseFailureEmitsFailedResultAndUsageFailureDoesNot(t *testing.T) {
	root := t.TempDir()
	var stdout, stderr bytes.Buffer
	if code := Run(context.Background(), []string{"sing", "--profile", "aria", "--focus", "implementation-readiness", "--review-bundle", filepath.Join(root, "missing.yaml")}, &stdout, &stderr); code != 1 {
		t.Fatalf("operational failure code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	validateCLIJSON(t, "../../schemas/command-result-v2.schema.json", stdout.Bytes())
	var result map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &result); err != nil || result["schema_version"] != "chorus-review.command-result.v2" || result["command"] != "sing" || result["outcome"] != "failed" || result["failure_code"] != "sing_failed" || result["run"] != nil || result["status"] != nil || result["log"] != nil || result["pending_interaction"] != nil {
		t.Fatalf("failed result=%v err=%v", result, err)
	}
	if !strings.Contains(stderr.String(), "sing:") || !strings.Contains(stderr.String(), "missing.yaml") {
		t.Fatalf("pre-run failure diagnostic changed: %q", stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := Run(context.Background(), []string{"sing", "--not-a-flag"}, &stdout, &stderr); code != 2 || stdout.Len() != 0 {
		t.Fatalf("usage failure code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
}

func TestInitialSingInstalledGrammarRejectsDuplicatesAndLegacyBeforeSideEffects(t *testing.T) {
	root := t.TempDir()
	storage := filepath.Join(root, "storage")
	reviewBundle := writeManagedFixtureReviewBundle(t, root)
	launchMarker := filepath.Join(root, "external-launches")
	trap := filepath.Join(root, "external-client-trap")
	if err := os.WriteFile(trap, []byte("#!/bin/sh\nprintf launched > '"+launchMarker+"'\nexit 99\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	configPath := installUserConfig(t, root, directCatalogYAML(trap, []string{"generalist-primary"}))
	runPath := filepath.Join(root, "runs", "00000000-0000-4000-8000-000000000000")
	if err := os.MkdirAll(runPath, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{
		"sentinel":    []byte("unchanged"),
		"state.yaml":  []byte("invalid\n"),
		"writer.lock": nil,
	} {
		if err := os.WriteFile(filepath.Join(runPath, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Any premature open now changes the expected usage failure into an access failure.
	for _, path := range []string{configPath, reviewBundle, filepath.Join(root, "input", "spec.md"), filepath.Join(root, "input", "plan.md"), filepath.Join(root, "input", "constitution.md"), filepath.Join(runPath, "state.yaml"), filepath.Join(runPath, "writer.lock")} {
		if err := os.Chmod(path, 0); err != nil {
			t.Fatal(err)
		}
	}
	executable := activateInstalledTestBundle(t)
	executableCalls := 0
	prior := executablePath
	executablePath = func() (string, error) {
		executableCalls++
		return executable, nil
	}
	t.Cleanup(func() { executablePath = prior })
	base := []string{"sing", "--profile", "aria", "--focus", "implementation-readiness", "--review-bundle", reviewBundle}
	cases := map[string][]string{
		"missing profile":                       {"sing", "--focus", "implementation-readiness", "--review-bundle", reviewBundle},
		"empty profile":                         {"sing", "--profile=", "--focus", "implementation-readiness", "--review-bundle", reviewBundle},
		"duplicate profile":                     append(append([]string{}, base...), "--profile", "aria"),
		"missing focus":                         {"sing", "--profile", "aria", "--review-bundle", reviewBundle},
		"empty focus":                           {"sing", "--profile", "aria", "--focus=", "--review-bundle", reviewBundle},
		"duplicate focus":                       append(append([]string{}, base...), "--focus", "implementation-readiness"),
		"missing review bundle":                 {"sing", "--profile", "aria", "--focus", "implementation-readiness"},
		"empty review bundle":                   {"sing", "--profile", "aria", "--focus", "implementation-readiness", "--review-bundle="},
		"duplicate review bundle":               append(append([]string{}, base...), "--review-bundle", reviewBundle),
		"relative review bundle":                {"sing", "--profile", "aria", "--focus", "implementation-readiness", "--review-bundle", "relative.yaml"},
		"unclean review bundle":                 {"sing", "--profile", "aria", "--focus", "implementation-readiness", "--review-bundle", root + "/input/../review-bundle.yaml"},
		"empty catalog":                         append(append([]string{}, base...), "--catalog="),
		"path-valued catalog":                   append(append([]string{}, base...), "--catalog", filepath.Join(root, "catalog.yaml")),
		"unknown catalog selector":              append(append([]string{}, base...), "--catalog", "relative"),
		"duplicate catalog":                     append(append([]string{}, base...), "--catalog", "fixture", "--catalog", "fixture"),
		"empty run":                             {"sing", "--run="},
		"duplicate run":                         {"sing", "--run", runPath, "--run", runPath},
		"run plus profile":                      {"sing", "--run", runPath, "--profile", "aria"},
		"run plus empty profile":                {"sing", "--run", runPath, "--profile="},
		"run plus focus":                        {"sing", "--run", runPath, "--focus", "implementation-readiness"},
		"run plus empty focus":                  {"sing", "--run", runPath, "--focus="},
		"run plus review bundle":                {"sing", "--run", runPath, "--review-bundle", reviewBundle},
		"run plus empty review bundle":          {"sing", "--run", runPath, "--review-bundle="},
		"run plus catalog":                      {"sing", "--run", runPath, "--catalog", "fixture"},
		"run plus empty catalog":                {"sing", "--run", runPath, "--catalog="},
		"run plus erased duplicate catalog":     {"sing", "--run", runPath, "--catalog", "fixture", "--catalog="},
		"extra positional argument":             append(append([]string{}, base...), "extra"),
		"single-dash profile":                   {"sing", "-profile", "aria", "--focus", "implementation-readiness", "--review-bundle", reviewBundle},
		"single-dash focus":                     {"sing", "--profile", "aria", "-focus", "implementation-readiness", "--review-bundle", reviewBundle},
		"single-dash review bundle":             {"sing", "--profile", "aria", "--focus", "implementation-readiness", "-review-bundle", reviewBundle},
		"single-dash catalog":                   append(append([]string{}, base...), "-catalog", "fixture"),
		"role override":                         append(append([]string{}, base...), "--role", "reviewer"),
		"legacy source map":                     append(append([]string{}, base...), "--source-map", reviewBundle),
		"legacy config":                         append(append([]string{}, base...), "--config", reviewBundle),
		"legacy storage":                        append(append([]string{}, base...), "--storage-root", storage),
		"bundle root":                           append(append([]string{}, base...), "--bundle-root", root),
		"legacy profiles":                       append(append([]string{}, base...), "--profiles", "x"),
		"legacy inference":                      append(append([]string{}, base...), "--inference", "x"),
		"legacy focuses":                        append(append([]string{}, base...), "--focuses", "x"),
		"legacy deliberation assets":            append(append([]string{}, base...), "--deliberation-assets", "x"),
		"legacy persona prompt":                 append(append([]string{}, base...), "--persona-prompt", "x"),
		"legacy review prompt":                  append(append([]string{}, base...), "--review-prompt", "x"),
		"legacy focus prompt":                   append(append([]string{}, base...), "--focus-prompt", "x"),
		"legacy review schema":                  append(append([]string{}, base...), "--review-schema", "x"),
		"legacy review resolution facts schema": append(append([]string{}, base...), "--review-resolution-facts-schema", "x"),
		"legacy review resolution schema":       append(append([]string{}, base...), "--review-resolution-schema", "x"),
		"legacy review resolution display":      append(append([]string{}, base...), "--review-resolution-display-prompt", "x"),
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			executableCalls = 0
			before := snapshot(t, root)
			var stdout, stderr bytes.Buffer
			if code := Run(context.Background(), args, &stdout, &stderr); code != 2 || stdout.Len() != 0 {
				t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
			}
			if executableCalls != 0 {
				t.Fatalf("usage failure called executable discovery %d times", executableCalls)
			}
			if after := snapshot(t, root); !equalSnapshot(before, after) {
				t.Fatalf("usage failure mutated isolated root: before=%v after=%v", before, after)
			}
			if _, err := os.Stat(storage); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("storage created: %v", err)
			}
			if _, err := os.Stat(launchMarker); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("external launch marker created: %v", err)
			}
		})
	}
}

func TestInitialSingKeepsFlagLikeIdentityValuesLiteral(t *testing.T) {
	root := t.TempDir()
	reviewBundle := filepath.Join(root, "review-bundle.yaml")
	for _, test := range []struct {
		name string
		args []string
	}{
		{name: "single-dash profile value", args: []string{"sing", "--profile", "-focus", "--focus", "design-review", "--review-bundle", reviewBundle}},
		{name: "double-dash profile value", args: []string{"sing", "--profile", "--catalog", "--focus", "design-review", "--review-bundle", reviewBundle}},
		{name: "single-dash focus value", args: []string{"sing", "--profile", "custom", "--focus", "-profile", "--review-bundle", reviewBundle}},
		{name: "double-dash focus value", args: []string{"sing", "--profile", "custom", "--focus", "--run", "--review-bundle", reviewBundle}},
	} {
		t.Run(test.name, func(t *testing.T) {
			calls := 0
			prior := executablePath
			executablePath = func() (string, error) {
				calls++
				return "", errors.New("literal identity reached executable discovery")
			}
			t.Cleanup(func() { executablePath = prior })
			var stdout, stderr bytes.Buffer
			if code := Run(context.Background(), test.args, &stdout, &stderr); code != 1 || calls != 1 || !strings.Contains(stderr.String(), "literal identity reached executable discovery") {
				t.Fatalf("code=%d calls=%d stdout=%q stderr=%q", code, calls, stdout.String(), stderr.String())
			}
		})
	}
}

func TestPublicParseErrorsAdvertiseOnlyExactGrammar(t *testing.T) {
	for _, test := range []struct {
		name string
		args []string
		want string
	}{
		{name: "sing retired", args: []string{"sing", "--source-map", "/not-read"}, want: "Usage: chorus-review sing --profile ID --focus ID --review-bundle CLEAN_ABSOLUTE [--catalog fixture]"},
		{name: "listen unknown", args: []string{"listen", "--unknown"}, want: "Usage: chorus-review listen [--format human|json] RUN-OR-ARCHIVE"},
		{name: "cue unknown", args: []string{"cue", "/not-read", "--unknown"}, want: "Usage: chorus-review cue RUN --answer FILE"},
		{name: "fork unknown", args: []string{"fork", "/not-read", "--unknown"}, want: "Usage: chorus-review fork SOURCE --storage-root CLEAN_ABSOLUTE"},
		{name: "archive unknown", args: []string{"archive", "/not-read", "--unknown"}, want: "Usage: chorus-review archive RUN --output FILE.chorus"},
		{name: "verify unknown", args: []string{"verify-bundle", "--unknown"}, want: "Usage: chorus-review verify-bundle [--bundle-root ABSOLUTE]"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := Run(context.Background(), test.args, &stdout, &stderr); code != 2 || stdout.Len() != 0 || !strings.Contains(stderr.String(), test.want) || strings.Contains(stderr.String(), "Usage of ") || strings.Contains(stderr.String(), "\n  -") {
				t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
			}
		})
	}
}

func TestDerivedCommandGrammarRejectsAliasesAndDuplicatesBeforeSourceAccess(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source-must-not-be-opened")
	answer := filepath.Join(root, "answer-must-not-be-opened")
	destination := filepath.Join(root, "destination")
	archivePath := filepath.Join(root, "output.chorus")
	for _, test := range []struct {
		name string
		args []string
	}{
		{name: "listen single-dash format", args: []string{"listen", "-format", "json", source}},
		{name: "listen duplicate format", args: []string{"listen", "--format", "human", "--format", "json", source}},
		{name: "listen empty format", args: []string{"listen", "--format=", source}},
		{name: "listen unknown format", args: []string{"listen", "--format", "yaml", source}},
		{name: "cue single-dash answer", args: []string{"cue", source, "-answer", answer}},
		{name: "cue duplicate answer", args: []string{"cue", source, "--answer", answer, "--answer", answer}},
		{name: "fork single-dash storage", args: []string{"fork", source, "-storage-root", destination}},
		{name: "archive single-dash output", args: []string{"archive", source, "-output", archivePath}},
		{name: "archive duplicate output", args: []string{"archive", source, "--output", archivePath, "--output", archivePath}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := Run(context.Background(), test.args, &stdout, &stderr); code != 2 || stdout.Len() != 0 {
				t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
			}
			if _, err := os.Stat(destination); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("derived usage failure created destination: %v", err)
			}
			if _, err := os.Stat(archivePath); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("derived usage failure created archive: %v", err)
			}
		})
	}
}

func TestInstalledConfigurationFailuresLeaveStorageAbsent(t *testing.T) {
	activateInstalledTestBundle(t)
	for name, mutate := range map[string]func(string, string){"review bundle v0": func(reviewBundle, _ string) {
		data, _ := os.ReadFile(reviewBundle)
		_ = os.WriteFile(reviewBundle, bytes.Replace(data, []byte("version: 1"), []byte("version: 0"), 1), 0600)
	}, "malformed root configuration": func(_, configPath string) {
		_ = os.WriteFile(configPath, []byte("bad: true\n"), 0600)
	}, "malformed target catalog": func(_, configPath string) {
		_ = os.WriteFile(filepath.Join(filepath.Dir(configPath), "target-catalog.yaml"), []byte("bad: true\n"), 0600)
	}, "unknown alias": func(_, configPath string) {
		_ = os.WriteFile(filepath.Join(filepath.Dir(configPath), "target-catalog.yaml"), []byte(directCatalogYAML("/bin/true", []string{"other"}, "review")), 0600)
	}} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			input := filepath.Join(root, "input")
			_ = os.MkdirAll(input, 0700)
			_ = os.WriteFile(filepath.Join(input, "plan.md"), []byte("plan"), 0600)
			storage := filepath.Join(root, "storage")
			reviewBundle := filepath.Join(root, "review-bundle.yaml")
			_ = os.WriteFile(reviewBundle, []byte("review_bundle_version: 1\nsource_base_dir: "+input+"\nsources:\n  - {source_ref: plan, artifact_role: plan, file: plan.md}\n"), 0600)
			configPath := installUserConfig(t, root, directCatalogYAML("/bin/true", []string{"generalist-primary"}, "review"))
			mutate(reviewBundle, configPath)
			var stdout, stderr bytes.Buffer
			if code := Run(context.Background(), []string{"sing", "--profile", "aria", "--focus", "implementation-readiness", "--review-bundle", reviewBundle}, &stdout, &stderr); code != 1 {
				t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
			}
			if _, err := os.Stat(storage); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("storage created: %v", err)
			}
		})
	}
}

func TestRootConfigurationDiagnosticsAreActionableAndRedacted(t *testing.T) {
	activateInstalledTestBundle(t)
	for _, test := range []struct {
		name, wantClass string
		prepare         func(*testing.T, string)
		relativeRoot    bool
		wantPath        bool
	}{
		{name: "missing", wantClass: "configuration_open_failed", wantPath: true},
		{name: "unopenable symlink", wantClass: "configuration_open_failed", wantPath: true, prepare: func(t *testing.T, path string) {
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Base(path), path); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "malformed", wantClass: "configuration_decode_failed", wantPath: true, prepare: func(t *testing.T, path string) {
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("credential: REDACT_THIS_SECRET\nprompt: REDACT_THIS_PROMPT\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "relative discovery root", wantClass: "configuration_discovery_failed", relativeRoot: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			input := filepath.Join(root, "input")
			if err := os.MkdirAll(input, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(input, "plan.md"), []byte("plan"), 0o600); err != nil {
				t.Fatal(err)
			}
			reviewBundle := filepath.Join(root, "review-bundle.yaml")
			if err := os.WriteFile(reviewBundle, []byte("review_bundle_version: 1\nsource_base_dir: "+filepath.ToSlash(input)+"\nsources:\n  - {source_ref: plan, artifact_role: plan, file: plan.md}\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			configPath := filepath.Join(setCLIFixtureConfigHome(t, root), "config.yaml")
			if test.relativeRoot {
				if runtime.GOOS == "darwin" {
					t.Setenv("HOME", "relative-config-home")
				} else {
					t.Setenv("XDG_CONFIG_HOME", "relative-config-home")
				}
			}
			if test.prepare != nil {
				test.prepare(t, configPath)
			}
			var stdout, stderr bytes.Buffer
			code := Run(context.Background(), []string{"sing", "--profile", "aria", "--focus", "implementation-readiness", "--review-bundle", reviewBundle}, &stdout, &stderr)
			if code != 1 || !strings.Contains(stderr.String(), test.wantClass) || test.wantPath && !strings.Contains(stderr.String(), configPath) || strings.Contains(stderr.String(), "REDACT_THIS") {
				t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
			}
			if _, err := os.Stat(filepath.Join(root, "storage")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("diagnostic failure created storage: %v", err)
			}
		})
	}
}

func TestPublicSemanticSourceMatrixRejectsBeforeStorageOrLaunch(t *testing.T) {
	activateInstalledTestBundle(t)
	for _, test := range []struct {
		name, profile, focus string
		fixture              bool
		fixtureUserCatalog   bool
	}{
		{name: "managed profile with user focus", profile: "aria-fixture", focus: "design-review", fixture: true},
		{name: "user profile with managed focus", profile: "aria", focus: "design-review-fixture", fixture: true},
		{name: "managed semantics with ordinary catalog", profile: "aria-fixture", focus: "design-review-fixture"},
		{name: "fixture wiring in user catalog", profile: "aria", focus: "design-review", fixtureUserCatalog: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			reviewBundle := writeManagedFixtureReviewBundle(t, root)
			catalogBytes := directCatalogYAML("/forbidden/external-client", []string{"generalist-primary"})
			if test.fixtureUserCatalog {
				data, err := os.ReadFile(cliProductPath(t, "packaging/assets/fixture-target-catalog.yaml"))
				if err != nil {
					t.Fatal(err)
				}
				catalogBytes = string(data)
			}
			installUserConfig(t, root, catalogBytes)
			args := []string{"sing", "--profile", test.profile, "--focus", test.focus, "--review-bundle", reviewBundle}
			if test.fixture {
				args = append(args, "--catalog", "fixture")
			}
			var stdout, stderr bytes.Buffer
			if code := Run(context.Background(), args, &stdout, &stderr); code != 1 {
				t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
			}
			if _, err := os.Stat(filepath.Join(root, "storage")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("source-matrix failure created storage: %v", err)
			}
		})
	}
}

func TestInstalledSingUsesManifestPinnedFixtureCatalog(t *testing.T) {
	activateInstalledTestBundle(t)
	root := t.TempDir()
	launchMarker := filepath.Join(root, "external-launches")
	t.Setenv("CHORUS_FIXTURE_COUNT_FILE", launchMarker)
	t.Setenv("HOME", filepath.Join(root, "decoy-home"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(root, "decoy-xdg"))
	reviewBundle := writeManagedFixtureReviewBundle(t, root)
	installReviewOnlyV3UserFixture(t, root, "bad: true\n")
	var stdout, stderr bytes.Buffer
	if code := Run(context.Background(), []string{"sing", "--profile", "aria", "--focus", "implementation-readiness", "--review-bundle", reviewBundle, "--catalog", "fixture"}, &stdout, &stderr); code != 0 {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	var result map[string]any
	_ = json.Unmarshal(stdout.Bytes(), &result)
	if result["status"] != "terminal" {
		t.Fatalf("result=%v", result)
	}
	if _, err := os.Stat(launchMarker); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("fixture selection launched an external client: %v", err)
	}
	for _, decoy := range []string{filepath.Join(root, "decoy-home"), filepath.Join(root, "decoy-xdg")} {
		if _, err := os.Stat(decoy); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("ambient storage used: %s", decoy)
		}
	}
}

func TestManagedPreparationCompletesBeforeUnwritableStorageRefusal(t *testing.T) {
	activateInstalledTestBundle(t)
	root := t.TempDir()
	reviewBundle := writeManagedFixtureReviewBundle(t, root)
	installUserConfig(t, root, "bad: true\n")
	storageRoot := filepath.Join(root, "storage")
	storageSentinel := []byte("storage remains unavailable\n")
	if err := os.WriteFile(storageRoot, storageSentinel, 0o400); err != nil {
		t.Fatal(err)
	}
	before := snapshotTree(t, root)

	var stdout, stderr bytes.Buffer
	code := Run(context.Background(), []string{"sing", "--profile", "aria-fixture", "--focus", "design-review-fixture", "--review-bundle", reviewBundle, "--catalog", "fixture"}, &stdout, &stderr)
	if code != 1 || !strings.Contains(stderr.String(), "not a directory") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	result := decodeResult(t, stdout.Bytes())
	if result["run"] != nil || result["outcome"] != "failed" {
		t.Fatalf("failure result=%v", result)
	}
	if after := snapshotTree(t, root); !equalTree(before, after) {
		t.Fatalf("storage refusal changed the prepared inputs or emitted run, cache, or inference evidence: before=%v after=%v", before, after)
	}
	if data, err := os.ReadFile(storageRoot); err != nil || !bytes.Equal(data, storageSentinel) {
		t.Fatalf("storage sentinel=%q err=%v", data, err)
	}
}

func TestReviewBundleBlobSourcesPreserveAliasesAndAvailabilityPolicy(t *testing.T) {
	root := t.TempDir()
	launchCounter := filepath.Join(root, "fakeclient-launches")
	t.Setenv("CHORUS_FIXTURE_COUNT_FILE", launchCounter)
	args := fixtureArgs(t, root, "review")
	storageRoot := filepath.Join(root, "storage")
	storage, _, err := store.OpenWriter(storageRoot)
	if err != nil {
		t.Fatal(err)
	}
	firstBytes, planBytes := []byte("collision source bytes\n"), []byte("blob-backed plan bytes\n")
	firstRef, err := storage.PutBlob(firstBytes)
	if err != nil {
		t.Fatal(err)
	}
	planRef, err := storage.PutBlob(planBytes)
	if err != nil {
		t.Fatal(err)
	}
	missingRef := "sha256:" + strings.Repeat("f", 64)
	reviewBundle := filepath.Join(root, "review-bundle.yaml")
	bundleBytes := fmt.Sprintf("review_bundle_version: 1\nsource_base_dir: %s\nsources:\n  - {source_ref: S1, artifact_role: spec, blob_ref: %s}\n  - {source_ref: plan, artifact_role: plan, blob_ref: %s}\n  - {source_ref: optional, artifact_role: tasks, blob_ref: %s}\n", filepath.ToSlash(filepath.Join(root, "input")), firstRef.BlobRef, planRef.BlobRef, missingRef)
	if err := os.WriteFile(reviewBundle, []byte(bundleBytes), 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	if code := Run(context.Background(), append([]string{"sing"}, args...), &stdout, &stderr); code != 0 {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	runDir := decodeResult(t, stdout.Bytes())["run"].(string)
	state := readState(t, runDir)
	if state.Run.Status != "terminal" || state.ReviewControl.CompletedReviewRef == nil || state.ReviewControl.ApprovedReviewRecordRef != nil || len(state.SourcePackage.SourceRecords) != 3 {
		t.Fatalf("blob source state=%#v", state)
	}
	wantAliases := []string{"_S1", "S2", "S3"}
	for index, record := range state.SourcePackage.SourceRecords {
		if record.RequestAlias != wantAliases[index] || record.Selection.Kind != "blob" {
			t.Fatalf("source record %d=%#v", index, record)
		}
	}
	if first := state.SourcePackage.SourceRecords[0]; first.Materialization.State != "materialized" || first.Materialization.Content == nil || *first.Materialization.Content != firstRef {
		t.Fatalf("first blob record=%#v", first)
	}
	if plan := state.SourcePackage.SourceRecords[1]; plan.Materialization.State != "materialized" || plan.Materialization.Content == nil || *plan.Materialization.Content != planRef {
		t.Fatalf("plan blob record=%#v", plan)
	}
	if missing := state.SourcePackage.SourceRecords[2]; missing.Materialization.State != "unavailable" || len(missing.Materialization.Diagnostics) != 1 || missing.Materialization.Diagnostics[0].Code != "blob_unavailable" {
		t.Fatalf("optional missing blob record=%#v", missing)
	}
	reader, _, err := store.OpenReader(runDir)
	if err != nil {
		t.Fatal(err)
	}
	requestCount := 0
	for _, input := range state.Steps[0].Inputs {
		if input.ArtifactType != request.ExecutorRequestSchemaV8 {
			continue
		}
		requestBytes, readErr := reader.ReadBlob(input.Content)
		if readErr != nil {
			t.Fatal(readErr)
		}
		envelope, decodeErr := request.DecodeExecutorRequestV8(requestBytes)
		if decodeErr != nil {
			t.Fatal(decodeErr)
		}
		if len(envelope.SourceAliases) != 2 || envelope.SourceAliases[0] != (request.SourceAlias{Alias: "_S1", SourceRef: "S1"}) || envelope.SourceAliases[1] != (request.SourceAlias{Alias: "S2", SourceRef: "plan"}) {
			t.Fatalf("request aliases=%#v", envelope.SourceAliases)
		}
		if len(envelope.Sources) != 2 || envelope.Sources[0].SourceRef != "S1" || !bytes.Equal(envelope.Sources[0].Content, firstBytes) || envelope.Sources[1].SourceRef != "plan" || !bytes.Equal(envelope.Sources[1].Content, planBytes) {
			t.Fatalf("request sources=%#v", envelope.Sources)
		}
		requestCount++
	}
	if requestCount == 0 {
		t.Fatal("blob-backed sources reached no executor request")
	}
	launchesBefore, err := os.ReadFile(launchCounter)
	if err != nil {
		t.Fatal(err)
	}

	missingStorage := filepath.Join(root, "missing-storage")
	configPath := filepath.Join(cliFixtureConfigRoot(root), "config.yaml")
	configBytes, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	configBytes = bytes.Replace(configBytes, []byte(filepath.ToSlash(storageRoot)), []byte(filepath.ToSlash(missingStorage)), 1)
	if err := os.WriteFile(configPath, configBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	requiredMissing := fmt.Sprintf("review_bundle_version: 1\nsource_base_dir: %s\nsources:\n  - {source_ref: plan, artifact_role: plan, blob_ref: %s}\n", filepath.ToSlash(filepath.Join(root, "input")), missingRef)
	if err := os.WriteFile(reviewBundle, []byte(requiredMissing), 0o600); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := Run(context.Background(), append([]string{"sing"}, args...), &stdout, &stderr); code != 0 {
		t.Fatalf("missing required blob code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	failedRun := decodeResult(t, stdout.Bytes())["run"].(string)
	failed := readState(t, failedRun)
	if failed.Run.Status != "failed" || len(failed.AssignmentExecution.Assignments) != 0 || len(failed.Steps[0].Attempts) != 0 || len(failed.SourcePackage.SourceRecords) != 1 || failed.SourcePackage.SourceRecords[0].Materialization.Diagnostics[0].Code != "blob_unavailable" {
		t.Fatalf("required missing blob state=%#v", failed)
	}
	for _, input := range failed.Steps[0].Inputs {
		if input.ArtifactType == request.ExecutorRequestSchemaV8 {
			t.Fatal("required unavailable blob produced an executor request")
		}
	}
	launchesAfter, err := os.ReadFile(launchCounter)
	if err != nil || !bytes.Equal(launchesBefore, launchesAfter) {
		t.Fatalf("blocked blob run launched inference: before=%q after=%q err=%v", launchesBefore, launchesAfter, err)
	}
}

func TestPairedUserRootsRetainRenderedMeaningAndDispatchIndependently(t *testing.T) {
	rootA, rootB := t.TempDir(), t.TempDir()
	launchCounter := filepath.Join(t.TempDir(), "fakeclient-launches")
	t.Setenv("CHORUS_FIXTURE_COUNT_FILE", launchCounter)
	argsA := fixtureArgs(t, rootA, "review")

	runInitial := func(args []string) string {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if code := Run(context.Background(), append([]string{"sing"}, args...), &stdout, &stderr); code != 0 {
			t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
		}
		return decodeResult(t, stdout.Bytes())["run"].(string)
	}
	type observedRequest struct {
		canonical  []byte
		envelope   request.ExecutorRequestV3
		resolution runpkg.ConfigurationResolutionV8
	}
	observe := func(runDir string) observedRequest {
		t.Helper()
		state := readState(t, runDir)
		reader, _, err := store.OpenReader(runDir)
		if err != nil {
			t.Fatal(err)
		}
		resolutionBytes, err := reader.ReadBlob(state.Configuration.Resolution.Content)
		if err != nil {
			t.Fatal(err)
		}
		resolution, err := runpkg.DecodeConfigurationResolutionV8(resolutionBytes)
		if err != nil {
			t.Fatal(err)
		}
		for _, input := range state.Steps[0].Inputs {
			if input.ArtifactType != request.ExecutorRequestSchemaV8 {
				continue
			}
			canonical, readErr := reader.ReadBlob(input.Content)
			if readErr != nil {
				t.Fatal(readErr)
			}
			envelope, decodeErr := request.DecodeExecutorRequestV8(canonical)
			if decodeErr != nil {
				t.Fatal(decodeErr)
			}
			return observedRequest{canonical: canonical, envelope: envelope, resolution: resolution}
		}
		t.Fatal("executor request v8 missing")
		return observedRequest{}
	}

	runA := runInitial(argsA)
	first := observe(runA)
	targetCatalog, err := os.ReadFile(filepath.Join(cliFixtureConfigRoot(rootA), "target-catalog.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	configB := installReviewOnlyV3UserFixture(t, rootB, string(targetCatalog))
	sharedStorage := filepath.Join(t.TempDir(), "shared-storage")
	configBytes, err := os.ReadFile(configB)
	if err != nil {
		t.Fatal(err)
	}
	configBytes = bytes.Replace(configBytes, []byte(filepath.ToSlash(filepath.Join(rootB, "storage"))), []byte(filepath.ToSlash(sharedStorage)), 1)
	if err := os.WriteFile(configB, configBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	inputB := filepath.Join(rootB, "input")
	if err := os.MkdirAll(inputB, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(inputB, "plan.md"), []byte("plan"), 0o600); err != nil {
		t.Fatal(err)
	}
	reviewBundleB := filepath.Join(rootB, "review-bundle.yaml")
	if err := os.WriteFile(reviewBundleB, []byte("review_bundle_version: 1\nsource_base_dir: "+filepath.ToSlash(inputB)+"\nsources:\n  - {source_ref: plan, artifact_role: plan, file: plan.md}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	argsB := []string{"--profile", "aria", "--focus", "implementation-readiness", "--review-bundle", reviewBundleB}
	runB := runInitial(argsB)
	second := observe(runB)
	if first.resolution.Origins[0].AbsolutePath == second.resolution.Origins[0].AbsolutePath || first.resolution.Origins[len(first.resolution.Origins)-1].AbsolutePath == second.resolution.Origins[len(second.resolution.Origins)-1].AbsolutePath {
		t.Fatal("paired runs did not capture distinct absolute roots")
	}
	if bytes.Equal(first.canonical, second.canonical) || !bytes.Equal(first.envelope.RenderedReusablePrefix, second.envelope.RenderedReusablePrefix) || !bytes.Equal(first.envelope.RenderedRequest, second.envelope.RenderedRequest) {
		t.Fatalf("paired identity canonicalEqual=%v prefixEqual=%v renderedEqual=%v", bytes.Equal(first.canonical, second.canonical), bytes.Equal(first.envelope.RenderedReusablePrefix, second.envelope.RenderedReusablePrefix), bytes.Equal(first.envelope.RenderedRequest, second.envelope.RenderedRequest))
	}
	launches, err := os.ReadFile(launchCounter)
	if err != nil || string(launches) != "call\ncall\n" {
		t.Fatalf("paired launches=%q err=%v", launches, err)
	}
	if _, err := os.Stat(filepath.Join(sharedStorage, "cache")); !os.IsNotExist(err) {
		t.Fatalf("paired runs created a shared cache: %v", err)
	}
}

func TestInstalledSingPersistsCurrentSuccessorArtifacts(t *testing.T) {
	root := t.TempDir()
	args := fixtureArgs(t, root, "review")
	var stdout, stderr bytes.Buffer
	if code := Run(context.Background(), append([]string{"sing"}, args...), &stdout, &stderr); code != 0 {
		t.Fatalf("code=%d stderr=%q", code, stderr.String())
	}
	var result struct {
		Run string `json:"run"`
	}
	_ = json.Unmarshal(stdout.Bytes(), &result)
	data, _ := testProjectedStateBytes(result.Run)
	state, err := runpkg.DecodeState(data)
	if err != nil || state.StateSchema != runpkg.StateSchemaV5 || state.Configuration.Resolution.ArtifactType != runpkg.ConfigurationResolutionArtifactV8 || state.Configuration.BundleBinding.ArtifactType != runpkg.BundleBindingArtifactV1 || state.Configuration.Catalogs.TargetCatalog.BlobRef == "" {
		t.Fatalf("state=%#v err=%v", state, err)
	}
	reader, _, _ := store.OpenReader(result.Run)
	bindingBytes, _ := reader.ReadBlob(state.Configuration.BundleBinding.Content)
	var binding runpkg.BundleBindingV1
	if json.Unmarshal(bindingBytes, &binding) != nil || runpkg.ValidateBundleBindingV1(binding) != nil || len(binding.ExternalTargets) == 0 || binding.ExternalTargets[0].ClientRef != "controlled" || binding.ExternalTargets[0].WiringKind != "mcp_stdio" || binding.ExternalTargets[0].ClientProfileSHA256 == "" {
		t.Fatalf("binding=%#v", binding)
	}
	resolutionBytes, _ := reader.ReadBlob(state.Configuration.Resolution.Content)
	validateCLIJSON(t, "../../schemas/configuration-resolution-v8.schema.json", resolutionBytes)
	typed, err := runpkg.DecodeConfigurationResolutionV8(resolutionBytes)
	if err != nil || typed.CapturedTargetRegistryRef == typed.SelectedTargetCatalogRef || len(typed.CapturedTargetRegistry) == 0 || typed.CapturedTargetRegistry[0].ResolvedClientRef.BlobRef == "" || len(typed.ResolvedRoles) == 0 || len(typed.ResolvedRoles[0].MemberCompatibleTargetRefs) == 0 || len(typed.ResponseContractRegistry) < 4 {
		t.Fatalf("typed resolution=%#v err=%v", typed, err)
	}
	if len(typed.Origins) != 10 || len(typed.Origins) != len(typed.PromptBindings)+6 {
		t.Fatalf("origins=%d prompt bindings=%d", len(typed.Origins), len(typed.PromptBindings))
	}
	wantPrefix := []catalog.ConfigurationInputKind{catalog.ConfigurationInputRoot, catalog.ConfigurationInputProfileCatalog, catalog.ConfigurationInputFocusCatalog, catalog.ConfigurationInputPromptCatalog, catalog.ConfigurationInputTargetCatalog}
	for index, origin := range typed.Origins {
		if origin.OriginID != fmt.Sprintf("configuration-origin-%06d", index+1) || origin.BundleMemberPath != "" || !filepath.IsAbs(origin.AbsolutePath) || strings.HasPrefix(origin.AbsolutePath, binding.PhysicalRoot+string(filepath.Separator)) {
			t.Fatalf("origin %d=%#v", index, origin)
		}
		if index < len(wantPrefix) && origin.InputKind != wantPrefix[index] || index >= len(wantPrefix) && index < len(typed.Origins)-1 && origin.InputKind != catalog.ConfigurationInputPrompt || index == len(typed.Origins)-1 && (origin.InputKind != catalog.ConfigurationInputReviewBundle || origin.OriginClass != catalog.OriginClassPresented) {
			t.Fatalf("typed origin %d=%#v", index, origin)
		}
		if index < len(typed.Origins)-1 && origin.OriginClass != catalog.OriginClassUser {
			t.Fatalf("user origin %d=%#v", index, origin)
		}
		captured, readErr := reader.ReadBlob(origin.ContentRef)
		current, fileErr := os.ReadFile(origin.AbsolutePath)
		if readErr != nil || fileErr != nil || !bytes.Equal(captured, current) {
			t.Fatalf("origin %d bytes read=%v file=%v", index, readErr, fileErr)
		}
	}
	if typed.Origins[0].ContentRef != state.Configuration.Catalogs.RootConfiguration || typed.Origins[1].ContentRef != state.Configuration.Catalogs.ReviewProfiles || typed.Origins[2].ContentRef != state.Configuration.Catalogs.Focuses || typed.Origins[3].ContentRef != state.Configuration.Catalogs.Prompts || typed.Origins[4].ContentRef != state.Configuration.Catalogs.TargetCatalog || typed.Origins[len(typed.Origins)-1].ContentRef != state.SourcePackage.ReviewBundleContent {
		t.Fatal("state catalog or Review Bundle refs diverged from typed origins")
	}
	for index, prompt := range typed.PromptBindings {
		if prompt.OriginRef != typed.Origins[5+index].OriginID || prompt.Content != typed.Origins[5+index].ContentRef {
			t.Fatalf("prompt binding %d=%#v origin=%#v", index, prompt, typed.Origins[5+index])
		}
	}
	opened, err := bundle.OpenSession(binding.PhysicalRoot)
	if err != nil || opened.RootIdentity != binding.RootIdentity || opened.ManifestSHA256 != binding.ManifestSHA256 || opened.SourceLayoutSHA256 != binding.SourceLayoutSHA256 || opened.Manifest.Release != binding.Release || len(opened.Manifest.Members) != len(binding.SelectedMembers) {
		t.Fatalf("runner custody session=%#v binding=%#v err=%v", opened, binding, err)
	}
	reportBytes, err := os.ReadFile(filepath.Join(result.Run, "report.md"))
	if err != nil {
		t.Fatal(err)
	}
	for label, ref := range map[string]store.ContentRef{"resolution": state.Configuration.Resolution.Content, "binding": state.Configuration.BundleBinding.Content, "manifest": binding.ManifestRef} {
		if !bytes.Contains(reportBytes, []byte(ref.BlobRef)) {
			t.Fatalf("report lacks %s ref %s", label, ref.BlobRef)
		}
	}
	for _, origin := range typed.Origins {
		if !bytes.Contains(reportBytes, []byte(origin.ContentRef.BlobRef)) {
			t.Fatalf("report lacks origin ref %s", origin.ContentRef.BlobRef)
		}
	}
	registryBytes, _ := reader.ReadBlob(typed.CapturedTargetRegistryRef)
	var registry runpkg.CapturedTargetRegistryV1
	if json.Unmarshal(registryBytes, &registry) != nil || registry.TargetCatalogRef != typed.SelectedTargetCatalogRef || registry.TargetCatalogSHA256 != typed.SelectedTargetCatalogSHA256 || len(registry.Clients) == 0 || len(registry.Targets) != len(typed.CapturedTargetRegistry) || len(registry.Aliases) == 0 {
		t.Fatalf("captured registry=%#v", registry)
	}
	foundRequest := false
	for _, input := range state.Steps[0].Inputs {
		if input.ArtifactType == request.ExecutorRequestSchemaV8 {
			foundRequest = true
			requestBytes, _ := reader.ReadBlob(input.Content)
			validateCLIJSON(t, "../../schemas/executor-request-v8.schema.json", requestBytes)
			if _, err := request.DecodeExecutorRequestV8(requestBytes); err != nil {
				t.Fatalf("captured Review request: %v", err)
			}
		}
	}
	if !foundRequest {
		t.Fatal("executor request v8 missing")
	}
}

func TestActiveRunBundleRelocationAndAdapterMutationFailClosed(t *testing.T) {
	for name, mutate := range map[string]func(*testing.T, runpkg.BundleBindingV1){"moved root": func(t *testing.T, b runpkg.BundleBindingV1) { _ = os.Rename(b.PhysicalRoot, b.PhysicalRoot+"-moved") }, "replaced root": func(t *testing.T, b runpkg.BundleBindingV1) {
		moved := b.PhysicalRoot + "-old"
		_ = os.Rename(b.PhysicalRoot, moved)
		runCommand(t, "", "cp", "-a", moved, b.PhysicalRoot)
	}, "forwarder shim mutation": func(t *testing.T, b runpkg.BundleBindingV1) {
		path := filepath.Join(b.PhysicalRoot, "share/chorus-review/executors/pi-shim/extension.mjs")
		data, _ := os.ReadFile(path)
		data[0] ^= 1
		_ = os.WriteFile(path, data, 0644)
	}} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			args := fixtureArgs(t, root, "review")
			var stdout, stderr bytes.Buffer
			if code := Run(context.Background(), append([]string{"sing"}, args...), &stdout, &stderr); code != 0 {
				t.Fatal(stderr.String())
			}
			var result struct {
				Run string `json:"run"`
			}
			_ = json.Unmarshal(stdout.Bytes(), &result)
			state := readState(t, result.Run)
			reader, _, _ := store.OpenReader(result.Run)
			data, _ := reader.ReadBlob(state.Configuration.BundleBinding.Content)
			var binding runpkg.BundleBindingV1
			_ = json.Unmarshal(data, &binding)
			mutate(t, binding)
			stdout.Reset()
			stderr.Reset()
			if code := Run(context.Background(), []string{"sing", "--run", result.Run}, &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), "bundle_") {
				t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
			}
		})
	}
}

func TestCompleteBundleRelocationBeforeNewRunSucceeds(t *testing.T) {
	root := t.TempDir()
	args := fixtureArgs(t, root, "review")
	firstExecutable, _ := executablePath()
	runOnce := func(arguments []string) runpkg.BundleBindingV1 {
		var stdout, stderr bytes.Buffer
		if code := Run(context.Background(), append([]string{"sing"}, arguments...), &stdout, &stderr); code != 0 {
			t.Fatalf("code=%d stderr=%q", code, stderr.String())
		}
		var result struct {
			Run string `json:"run"`
		}
		_ = json.Unmarshal(stdout.Bytes(), &result)
		state := readState(t, result.Run)
		reader, _, _ := store.OpenReader(result.Run)
		data, _ := reader.ReadBlob(state.Configuration.BundleBinding.Content)
		var binding runpkg.BundleBindingV1
		_ = json.Unmarshal(data, &binding)
		return binding
	}
	first := runOnce(args)
	configPath := filepath.Join(cliFixtureConfigRoot(root), "config.yaml")
	data, _ := os.ReadFile(configPath)
	data = bytes.Replace(data, []byte("storage_root: "+filepath.Join(root, "storage")), []byte("storage_root: "+filepath.Join(root, "storage-two")), 1)
	_ = os.WriteFile(configPath, data, 0600)
	secondRoot := filepath.Join(t.TempDir(), "relocated bundle")
	runCommand(t, "", "cp", "-a", filepath.Dir(filepath.Dir(firstExecutable)), secondRoot)
	prior := executablePath
	executablePath = func() (string, error) { return filepath.Join(secondRoot, "bin", "chorus-review"), nil }
	t.Cleanup(func() { executablePath = prior })
	second := runOnce(args)
	if first.PhysicalRoot == second.PhysicalRoot || second.PhysicalRoot != secondRoot || first.ManifestSHA256 != second.ManifestSHA256 {
		t.Fatalf("first=%#v second=%#v", first, second)
	}
}

func TestListenMissingRunCreatesNothing(t *testing.T) {
	root := t.TempDir()
	missing := filepath.Join(root, "runs", "missing")
	var stdout, stderr bytes.Buffer
	if code := Run(context.Background(), []string{"listen", missing}, &stdout, &stderr); code == 0 {
		t.Fatal("missing run accepted")
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("listen created missing run: %v", err)
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 0 {
		t.Fatalf("listen created storage entries: %v, %v", entries, err)
	}
}

func fixtureArgs(t *testing.T, root, mode string) []string {
	t.Helper()
	helper := filepath.Join(t.TempDir(), "fixture")
	cmd := exec.Command("go", "build", "-o", helper, "../inference/testdata/fakeclient")
	cmd.Dir = "."
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build fixture: %v\n%s", err, output)
	}
	write := func(name, body string) string {
		path := filepath.Join(root, name)
		_ = os.MkdirAll(filepath.Dir(path), 0700)
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	write("input/plan.md", "plan")
	reviewBundle := write("review-bundle.yaml", "review_bundle_version: 1\nsource_base_dir: "+filepath.ToSlash(filepath.Join(root, "input"))+"\nsources:\n  - {source_ref: plan, artifact_role: plan, file: plan.md}\n")
	if mode == "malformed" || mode == "sleep" {
		setting := "CHORUS_FIXTURE_MALFORM_TASK=review"
		if mode == "sleep" {
			setting = "CHORUS_FIXTURE_DELAY_TASK=review"
		}
		wrapper := write("fixture-client-wrapper", "#!/bin/sh\nexport "+setting+"\nexec '"+strings.ReplaceAll(helper, "'", "'\\''")+"' \"$@\"\n")
		if err := os.Chmod(wrapper, 0o700); err != nil {
			t.Fatal(err)
		}
		helper = wrapper
	}
	installReviewOnlyV3UserFixture(t, root, directCatalogYAML(helper, []string{"generalist-primary"}, mode))
	activateInstalledTestBundle(t)
	return []string{"--profile", "aria", "--focus", "implementation-readiness", "--review-bundle", reviewBundle}
}

// This fixture selects Review-only user configuration and retains the copied
// prompt files' actual bytes.
func installReviewOnlyV3UserFixture(t *testing.T, root, targets string) string {
	t.Helper()
	config := installUserConfig(t, root, targets)
	catalogRoot := filepath.Dir(config)
	files := map[string]string{
		"profiles.yaml": `catalog_version: 4
profiles:
  - profile_id: aria
    plan_support: {goal_contract: optional, project_guidance: optional}
    review_chorus:
      roles:
        - {role_id: generalist, instruction: Review as a skeptical senior generalist., ordered_inference_targets: [generalist-primary]}
      required_roles: [generalist]
      min_successful_roles: 1
      automatic_fallback_tolerance: 0
      max_parallel_calls: 0
    prompt_refs:
      persona: {prompt_id: persona-instruction}
      review: {prompt_id: plan-review-aria}
      review_control_display: {prompt_id: review-control-display}
`,
		"focuses.yaml": `catalog_version: 2
focuses:
  - focus_id: implementation-readiness
    version: 1
    review_prompt_ref: {prompt_id: focus-implementation-readiness}
    required_artifact_roles: [plan]
    optional_artifact_roles: [spec, tasks, constitution, research, data_model, quickstart, contract]
  - focus_id: design-review
    version: 1
    review_prompt_ref: {prompt_id: focus-design-review}
    required_artifact_roles: [spec]
    optional_artifact_roles: [plan, tasks, constitution, research, data_model, quickstart, contract]
`,
		"prompts.yaml": `prompt_catalog_version: 2
prompts:
  - {prompt_id: persona-instruction, file: prompts/persona-instruction-v1.1.0.md}
  - {prompt_id: plan-review-aria, file: prompts/plan-review-aria-v1.1.0.md}
  - {prompt_id: review-control-display, file: prompts/review-control-display-v2.0.0.md}
  - {prompt_id: focus-implementation-readiness, file: prompts/focus-implementation-readiness-v1.2.0.md}
  - {prompt_id: focus-design-review, file: prompts/focus-design-review-v1.1.0.md}
`,
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(catalogRoot, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return config
}

func cliFixtureConfigRoot(root string) string {
	home := filepath.Join(root, "config-home")
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "Application Support", "chorus-review")
	}
	return filepath.Join(home, "chorus-review")
}

func setCLIFixtureConfigHome(t *testing.T, root string) string {
	t.Helper()
	home := filepath.Join(root, "config-home")
	if runtime.GOOS == "darwin" {
		t.Setenv("HOME", home)
	} else {
		t.Setenv("XDG_CONFIG_HOME", home)
	}
	return cliFixtureConfigRoot(root)
}

func installUserConfig(t *testing.T, root, targetCatalog string) string {
	t.Helper()
	seedRoot := cliProductPath(t, "packaging/assets/user-config-seed")
	configRoot := setCLIFixtureConfigHome(t, root)
	if err := filepath.Walk(seedRoot, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(seedRoot, path)
		if err != nil {
			return err
		}
		destination := filepath.Join(configRoot, relative)
		if info.IsDir() {
			return os.MkdirAll(destination, info.Mode().Perm())
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(destination, data, info.Mode().Perm())
	}); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(configRoot, "config.yaml")
	config := "configuration_version: 1\nprofiles_catalog: profiles.yaml\nfocuses_catalog: focuses.yaml\nprompts_catalog: prompts.yaml\ntarget_catalog: target-catalog.yaml\nstorage_root: " + filepath.ToSlash(filepath.Join(root, "storage")) + "\n"
	if err := os.WriteFile(configPath, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(configRoot, "target-catalog.yaml"), []byte(targetCatalog), 0600); err != nil {
		t.Fatal(err)
	}
	return configPath
}

func directCatalogYAML(executable string, aliases []string, _ ...string) string {
	var out strings.Builder
	fmt.Fprintf(&out, `catalog_version: 4
clients:
  - client_ref: controlled
    wiring_kind: mcp_stdio
    client_executable_path: %s
    client_declared_controls: {}
    submission_wiring:
      stdin_source: executor_request
      argv: ["{client_executable}", "{mcp_config}"]
      mcp_config:
        mcpServers:
          chorus:
            command: "{server_binary}"
            args: ["mcp-submit", "{evidence_dir}", "{nonce}", "{schema_sha256}", "{lifetime_ms}"]
    limits: {timeout_ms: 20000, term_grace_ms: 200, max_stdout_bytes: 1048576, max_stderr_bytes: 1048576}
    client_options: {}
aliases:
`, executable)
	for _, alias := range aliases {
		fmt.Fprintf(&out, "  - alias: %s\n    realization: {client_ref: controlled, model: fixture-v2, model_options: {temperature: 0, max_output_tokens: 4096}, supported_projection_refs: [review-response-v1-shared-v2, grouping-response-v1-shared, framing-ballot-response-v1-shared, option-candidates-response-v1-shared, option-candidates-implicit-shared.v1, option-candidates-framed-general-shared.v1, option-candidates-framed-assigned-shared.v1, option-evaluations-response-v1-shared], dispatch_options: {same_prefix_follower_offset_ms: 5}}\n", alias)
	}
	return out.String()
}

func activateInstalledTestBundle(t *testing.T) string {
	t.Helper()
	release, binary := cliReleaseBinary(t)
	bundleRoot := filepath.Join(t.TempDir(), "bundle")
	sourceRoot := cliProductPath(t, ".")
	// T012's additive observational schema is not the S09-owned physical
	// manifest yet. In this *test-only* installed fixture keep the accepted
	// exact packaged schema while separately testing the new reader schema.
	layoutPath := filepath.Join(sourceRoot, "config", "bundle-layout-v1.json")
	layoutBytes, e := os.ReadFile(layoutPath)
	if e != nil {
		t.Fatal(e)
	}
	layout, e := bundle.DecodeLayout(layoutBytes)
	if e != nil {
		t.Fatal(e)
	}
	for _, m := range layout.Members {
		if m.SourcePath != "schemas/listen-result-v2.schema.json" {
			continue
		}
		current, e := os.ReadFile(filepath.Join(sourceRoot, m.SourcePath))
		if e != nil {
			t.Fatal(e)
		}
		digest := sha256.Sum256(current)
		if int64(len(current)) == m.SourceByteLength && fmt.Sprintf("%x", digest) == m.SourceSHA256 {
			break
		}
		prior, e := os.ReadFile(filepath.Join(sourceRoot, "internal", "cli", "testdata", "native-journey-oracle", "packaged-listen-result-v2.schema.json"))
		if e != nil {
			t.Fatal(e)
		}
		oldDigest := sha256.Sum256(prior)
		if int64(len(prior)) != m.SourceByteLength || fmt.Sprintf("%x", oldDigest) != m.SourceSHA256 {
			t.Fatal("CLI fixture baseline differs from accepted packaged layout")
		}
		overlay := t.TempDir()
		// Stage requires regular files, not symlinked paths. Copy only the
		// current fixture's declared bundle source directories into scratch.
		for _, top := range []string{"COPYRIGHTS", "LICENSE", "config", "executors", "packaging", "schemas"} {
			origin := filepath.Join(sourceRoot, top)
			e = filepath.Walk(origin, func(path string, info os.FileInfo, walkErr error) error {
				if walkErr != nil {
					return walkErr
				}
				relative, err := filepath.Rel(sourceRoot, path)
				if err != nil {
					return err
				}
				target := filepath.Join(overlay, relative)
				if info.IsDir() {
					return os.MkdirAll(target, 0700)
				}
				content, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				return os.WriteFile(target, content, 0600)
			})
			if e != nil {
				t.Fatal(e)
			}
		}
		if e = os.WriteFile(filepath.Join(overlay, m.SourcePath), prior, 0600); e != nil {
			t.Fatal(e)
		}
		sourceRoot = overlay
		break
	}
	if _, err := bundle.Stage(bundle.StageRequest{SourceRoot: sourceRoot, LayoutPath: filepath.Join(sourceRoot, "config", "bundle-layout-v1.json"), BinaryPath: binary, OutputRoot: bundleRoot, Release: release}); err != nil {
		t.Fatal(err)
	}
	prior := executablePath
	executable := filepath.Join(bundleRoot, "bin", "chorus-review")
	executablePath = func() (string, error) { return executable, nil }
	t.Cleanup(func() { executablePath = prior })
	return executable
}

func cliReleaseBinary(t *testing.T) (buildinfo.Identity, string) {
	t.Helper()
	repo := cliProductPath(t, ".")
	commit := strings.TrimSpace(commandOutput(t, repo, "git", "rev-parse", "HEAD"))
	release := buildinfo.Identity{Version: "v0.0.0-cli-test", Commit: commit, OperatingSystem: runtime.GOOS, Architecture: runtime.GOARCH}
	binary := filepath.Join(t.TempDir(), "chorus-review")
	runCommand(t, repo, "go", "build", "-buildvcs=false", "-trimpath", "-ldflags", fmt.Sprintf("-X github.com/wikey/chorus-review/internal/buildinfo.version=%s -X github.com/wikey/chorus-review/internal/buildinfo.commit=%s", release.Version, release.Commit), "-o", binary, "./cmd/chorus-review")
	return release, binary
}
func runCommand(t *testing.T, dir, name string, args ...string) {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v\n%s", name, err, data)
	}
}
func commandOutput(t *testing.T, dir, name string, args ...string) string {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	data, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func cliProductPath(t *testing.T, name string) string {
	t.Helper()
	path, err := filepath.Abs(filepath.Join("../..", name))
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func snapshot(t *testing.T, root string) map[string]int64 {
	t.Helper()
	out := map[string]int64{}
	if err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		out[rel] = info.ModTime().UnixNano()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func validateCLIJSON(t *testing.T, path string, data []byte) {
	t.Helper()
	schema, err := jsonschema.NewCompiler().Compile(path)
	if err != nil {
		t.Fatal(err)
	}
	var value any
	if err := json.Unmarshal(bytes.TrimSpace(data), &value); err != nil {
		t.Fatal(err)
	}
	if err := schema.Validate(value); err != nil {
		t.Fatalf("%s: %v\n%s", path, err, data)
	}
}

func equalSnapshot(a, b map[string]int64) bool {
	if len(a) != len(b) {
		return false
	}
	for key, value := range a {
		if b[key] != value {
			return false
		}
	}
	return true
}
