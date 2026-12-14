package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	archivepkg "github.com/wikey/chorus-review/internal/archive"
	"github.com/wikey/chorus-review/internal/plansupport"
	"github.com/wikey/chorus-review/internal/request"
	runpkg "github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
)

// Test054MappedGoalsStockBinaryJourney (T010) drives the candidate binary
// through the ordinary installed configuration with a registered mapped
// goal adapter: the historical plan fixture maps through the checked-in
// definition to one goal and three non-goals with exact anchors, the
// definition is admitted once as ordinary Review evidence with identity
// and build attribution, the mapped lane itself makes no model calls while
// the configured offline local client answers the ordinary Review
// assignment, the final sing --run continuation adds no calls, and the
// ordinary listen/archive surfaces inspect the completed run.
func Test054MappedGoalsStockBinaryJourney(t *testing.T) {
	root := t.TempDir()
	launchCounter := filepath.Join(root, "fakeclient-launches")
	t.Setenv("CHORUS_FIXTURE_COUNT_FILE", launchCounter)

	helper := filepath.Join(t.TempDir(), "fixture")
	cmd := exec.Command("go", "build", "-o", helper, "../inference/testdata/fakeclient")
	cmd.Dir = "."
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build fixture: %v\n%s", err, output)
	}

	planFixture, err := os.ReadFile(cliProductPath(t, "internal/plansupport/testdata/goal-mappings/superpowers-plan.md"))
	if err != nil {
		t.Fatal(err)
	}
	golden, err := os.ReadFile(cliProductPath(t, "internal/plansupport/testdata/goal-mappings/superpowers-plan.goal-contract.golden.json"))
	if err != nil {
		t.Fatal(err)
	}
	definitionPath := cliProductPath(t, "config/examples/goal-mappings/superpowers-plan.yaml")
	definition, err := os.ReadFile(definitionPath)
	if err != nil {
		t.Fatal(err)
	}

	input := filepath.Join(root, "input")
	if err := os.MkdirAll(input, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(input, "plan.md"), planFixture, 0o600); err != nil {
		t.Fatal(err)
	}
	reviewBundle := filepath.Join(root, "review-bundle.yaml")
	bundleBytes := "review_bundle_version: 1\nsource_base_dir: " + filepath.ToSlash(input) + "\nsources:\n  - {source_ref: plan, artifact_role: plan, file: plan.md}\ngoal_contract: {type: superpowers-plan, source_ref: plan}\n"
	if err := os.WriteFile(reviewBundle, []byte(bundleBytes), 0o600); err != nil {
		t.Fatal(err)
	}

	configPath := installUserConfig(t, root, directCatalogYAML(helper, []string{"generalist-primary"}))
	installReviewOnlyV3UserFixture(t, root, directCatalogYAML(helper, []string{"generalist-primary"}))
	configRoot := filepath.Dir(configPath)
	profilesPath := filepath.Join(configRoot, "profiles.yaml")
	profileBytes, err := os.ReadFile(profilesPath)
	if err != nil {
		t.Fatal(err)
	}
	profileBytes = []byte(strings.Replace(string(profileBytes), "goal_contract: optional", "goal_contract: required", 1))
	if err := os.WriteFile(profilesPath, profileBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	configBytes, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	configBytes = append(configBytes, []byte("goal_adapters:\n  - {adapter_id: superpowers-plan, file: goal-mappings/superpowers-plan.yaml}\n")...)
	if err := os.WriteFile(configPath, configBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(configRoot, "goal-mappings"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(configRoot, "goal-mappings", "superpowers-plan.yaml"), definition, 0o600); err != nil {
		t.Fatal(err)
	}
	binary := activateInstalledTestBundle(t)
	call := func(args []string, stdout, stderr *bytes.Buffer) int {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, binary, args...)
		cmd.Stdout, cmd.Stderr = stdout, stderr
		if err := cmd.Run(); err != nil {
			if exit, ok := err.(*exec.ExitError); ok {
				return exit.ExitCode()
			}
			t.Fatalf("execute staged binary: %v", err)
		}
		return 0
	}

	var stdout, stderr bytes.Buffer
	code := call([]string{"sing", "--profile", "aria", "--focus", "implementation-readiness", "--review-bundle", reviewBundle}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	runDir := decodeResult(t, stdout.Bytes())["run"].(string)
	state := readState(t, runDir)
	if state.Run.Status != "terminal" || state.ReviewControl.CompletedReviewRef == nil {
		t.Fatalf("run status=%q completed=%v", state.Run.Status, state.ReviewControl.CompletedReviewRef)
	}

	reader, _, err := store.OpenReader(runDir)
	if err != nil {
		t.Fatal(err)
	}

	// One goal and three non-goals with exact anchors: the stored mapped
	// contract is byte-identical to the checked-in golden contract.
	var definitionInputs, planSupportInputs int
	var definitionRef store.ContentRef
	var wire struct {
		GoalContract struct {
			Requirement string                 `json:"requirement"`
			State       string                 `json:"state"`
			Selection   *plansupport.Selection `json:"selection"`
			ContractRef *store.ContentRef      `json:"contract_ref"`
		} `json:"goal_contract"`
	}
	for _, ref := range state.Steps[0].Inputs {
		switch ref.ArtifactType {
		case runpkg.GoalMappingDefinitionArtifactV1:
			definitionInputs++
			definitionRef = ref.Content
			stored, err := reader.ReadBlob(ref.Content)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(stored, definition) {
				t.Fatalf("stored definition differs from the staged file:\n%s", stored)
			}
		case "chorus-review.plan-support.v1":
			planSupportInputs++
			stored, err := reader.ReadBlob(ref.Content)
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(stored, &wire); err != nil {
				t.Fatal(err)
			}
			if wire.GoalContract.Requirement != "required" || wire.GoalContract.State != "present" {
				t.Fatalf("goal contract requirement=%q state=%q", wire.GoalContract.Requirement, wire.GoalContract.State)
			}
			if wire.GoalContract.Selection == nil || wire.GoalContract.Selection.Type != "superpowers-plan" || wire.GoalContract.Selection.SourceRef != "plan" || wire.GoalContract.Selection.AdapterVersion != 1 {
				t.Fatalf("goal selection=%#v", wire.GoalContract.Selection)
			}
			if wire.GoalContract.ContractRef == nil {
				t.Fatal("mapped run stores no contract ref")
			}
			contractBytes, err := reader.ReadBlob(*wire.GoalContract.ContractRef)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(contractBytes, golden) {
				t.Fatalf("stored contract differs from the golden contract:\n%s", contractBytes)
			}
			var contract plansupport.Contract
			if err := json.Unmarshal(contractBytes, &contract); err != nil {
				t.Fatal(err)
			}
			if len(contract.Goals) != 1 || contract.Goals[0].Ref != "GOAL-1" || len(contract.Goals[0].SourceAnchors) != 1 || contract.Goals[0].SourceAnchors[0].SourceRef != "plan" || contract.Goals[0].SourceAnchors[0].LineStart != 3 || contract.Goals[0].SourceAnchors[0].LineEnd != 5 {
				t.Fatalf("goal=%#v", contract.Goals[0])
			}
			if len(contract.NonGoals) != 3 {
				t.Fatalf("non-goals=%#v", contract.NonGoals)
			}
			for index, want := range []struct {
				ref       string
				line      int
				statement string
			}{
				{"NG-1", 16, "Broad Markdown parsing or model-backed extraction."},
				{"NG-2", 17, "New contract schema fields, priorities, or success-criteria inference."},
				{"NG-3", 18, "Changes to Speckit, prepared, or disabled-contract behavior."},
			} {
				nonGoal := contract.NonGoals[index]
				if nonGoal.Ref != want.ref || len(nonGoal.SourceAnchors) != 1 || nonGoal.SourceAnchors[0].SourceRef != "plan" || nonGoal.SourceAnchors[0].LineStart != want.line || nonGoal.SourceAnchors[0].LineEnd != want.line || nonGoal.Statement != want.statement {
					t.Fatalf("non-goal %d=%#v", index, nonGoal)
				}
			}
		}
	}
	if definitionInputs != 1 || planSupportInputs != 1 {
		t.Fatalf("definition inputs=%d plan-support inputs=%d", definitionInputs, planSupportInputs)
	}

	// Build attribution: the admitted binding validates against the staged
	// installed bundle.
	if state.Configuration.BundleBinding.ArtifactType != runpkg.BundleBindingArtifactV1 {
		t.Fatalf("bundle binding artifact=%q", state.Configuration.BundleBinding.ArtifactType)
	}
	bindingBytes, err := reader.ReadBlob(state.Configuration.BundleBinding.Content)
	if err != nil {
		t.Fatal(err)
	}
	var binding runpkg.BundleBindingV1
	if err := json.Unmarshal(bindingBytes, &binding); err != nil {
		t.Fatal(err)
	}
	if err := runpkg.ValidateBundleBindingV1(binding); err != nil {
		t.Fatalf("binding=%#v err=%v", binding, err)
	}

	// Real request contract: the executor request carries the historical
	// plan bytes under their alias, and exactly one client launch answers
	// the ordinary Review assignment (the mapped lane itself makes no
	// model calls).
	var envelope *request.ExecutorRequestV8
	for _, ref := range state.Steps[0].Inputs {
		if ref.ArtifactType != request.ExecutorRequestSchemaV8 {
			continue
		}
		if envelope != nil {
			t.Fatal("multiple executor requests")
		}
		requestBytes, err := reader.ReadBlob(ref.Content)
		if err != nil {
			t.Fatal(err)
		}
		decoded, err := request.DecodeExecutorRequestV8(requestBytes)
		if err != nil {
			t.Fatal(err)
		}
		envelope = &decoded
	}
	if envelope == nil {
		t.Fatal("no executor request")
	}
	if len(envelope.SourceAliases) != 1 || envelope.SourceAliases[0].Alias != "S1" || envelope.SourceAliases[0].SourceRef != "plan" {
		t.Fatalf("aliases=%#v", envelope.SourceAliases)
	}
	if len(envelope.Sources) != 1 || envelope.Sources[0].SourceRef != "plan" || !bytes.Equal(envelope.Sources[0].Content, planFixture) {
		t.Fatalf("sources=%#v", envelope.Sources)
	}
	goalParts := 0
	for _, part := range envelope.RequestSuffixParts {
		if part.Kind == request.PartKindGoalContract {
			goalParts++
			if !bytes.Equal(part.Content, golden) {
				t.Fatalf("real request changed the captured goal contract: %s", part.Content)
			}
		}
	}
	if goalParts != 1 {
		t.Fatalf("real request goal-contract parts=%d", goalParts)
	}
	launches, err := os.ReadFile(launchCounter)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(launches), "call"); got != 1 {
		t.Fatalf("client launches=%d (mapped lane must make no model calls)", got)
	}

	// The final sing --run continuation adds no calls.
	var stdout2, stderr2 bytes.Buffer
	if code := call([]string{"sing", "--run", runDir}, &stdout2, &stderr2); code != 0 {
		t.Fatalf("continuation code=%d stdout=%q stderr=%q", code, stdout2.String(), stderr2.String())
	}
	launchesAfter, err := os.ReadFile(launchCounter)
	if err != nil || !bytes.Equal(launches, launchesAfter) {
		t.Fatalf("continuation launched inference: before=%q after=%q err=%v", launches, launchesAfter, err)
	}

	// Ordinary listen and archive surfaces inspect the completed mapped run.
	var listenOut, listenErr bytes.Buffer
	if code := call([]string{"listen", "--format", "json", runDir}, &listenOut, &listenErr); code != 0 {
		t.Fatalf("listen code=%d stdout=%q stderr=%q", code, listenOut.String(), listenErr.String())
	}
	if !bytes.Contains(listenOut.Bytes(), []byte(`"source_kind":"live_run"`)) {
		t.Fatalf("listen output=%q", listenOut.String())
	}
	archivePath := filepath.Join(root, "run.chorus")
	var archiveOut, archiveErr bytes.Buffer
	if code := call([]string{"archive", runDir, "--output", archivePath}, &archiveOut, &archiveErr); code != 0 {
		t.Fatalf("archive code=%d stdout=%q stderr=%q", code, archiveOut.String(), archiveErr.String())
	}
	if info, err := os.Stat(archivePath); err != nil || info.Size() == 0 {
		t.Fatalf("archive=%v err=%v", info, err)
	}
	archived, err := archivepkg.Open(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	for _, captured := range []struct {
		ref  store.ContentRef
		data []byte
	}{{definitionRef, definition}, {*wire.GoalContract.ContractRef, golden}} {
		data, err := archived.ReadBlob(captured.ref)
		if err != nil || !bytes.Equal(data, captured.data) {
			t.Fatalf("archive changed captured evidence %s: %v", captured.ref.BlobRef, err)
		}
	}
	var archivedListen, archivedListenErr bytes.Buffer
	if code := call([]string{"listen", "--format", "json", archivePath}, &archivedListen, &archivedListenErr); code != 0 {
		t.Fatalf("archive listen code=%d stdout=%q stderr=%q", code, archivedListen.String(), archivedListenErr.String())
	}
	for _, ref := range []store.ContentRef{definitionRef, *wire.GoalContract.ContractRef} {
		if !bytes.Contains(archivedListen.Bytes(), []byte(ref.BlobRef)) {
			t.Fatalf("archive inspection omitted captured evidence %s: %s", ref.BlobRef, archivedListen.String())
		}
	}
}
