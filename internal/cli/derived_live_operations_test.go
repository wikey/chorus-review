package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/wikey/chorus-review/internal/request"
	runpkg "github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
)

func TestLiveExecutionRejectsCapturedCrossRefMismatchWhileArchiveChecksDeclaredIdentities(t *testing.T) {
	root := t.TempDir()
	var stdout, stderr bytes.Buffer
	if code := Run(context.Background(), append([]string{"sing"}, fixtureArgs(t, root, "review")...), &stdout, &stderr); code != 0 {
		t.Fatalf("sing=%d stderr=%s", code, stderr.String())
	}
	runDir := decodeResult(t, stdout.Bytes())["run"].(string)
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
	mismatchedProfile, err := reader.PutBlob([]byte(`{"profile_id":"digest-valid-but-not-derived"}`))
	if err != nil {
		t.Fatal(err)
	}
	resolution.EffectiveProfile.ResolvedProfileRef = mismatchedProfile
	resolutionBytes, err = json.Marshal(resolution)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = runpkg.DecodeConfigurationResolutionV8(resolutionBytes); err != nil {
		t.Fatalf("cross-ref mismatch accidentally malformed v8 envelope: %v", err)
	}
	resolutionRef, err := reader.PutBlob(resolutionBytes)
	if err != nil {
		t.Fatal(err)
	}
	priorResolutionRef := state.Configuration.Resolution.Content
	rewriteCLITracedV2Ref(t, runDir, priorResolutionRef, resolutionRef, true)
	// The satisfied Review now completes during sing. Require the captured
	// configuration at an actual execution boundary, not by reopening its
	// consumed predecessor after completion.
	cutCLIRequiredDispatch(t, runDir, "review")
	assertLiveExecutionRefusesButArchiveChecksDeclaredIdentities(t, root, runDir, "captured cross-ref mismatch")
}

func TestLiveExecutionRejectsMixedDirectRequestGenerationWhileArchiveChecksDeclaredIdentities(t *testing.T) {
	root := t.TempDir()
	var stdout, stderr bytes.Buffer
	if code := Run(context.Background(), append([]string{"sing"}, fixtureArgs(t, root, "review")...), &stdout, &stderr); code != 0 {
		t.Fatalf("sing=%d stderr=%s", code, stderr.String())
	}
	runDir := decodeResult(t, stdout.Bytes())["run"].(string)
	state := readState(t, runDir)
	reader, _, err := store.OpenReader(runDir)
	if err != nil {
		t.Fatal(err)
	}
	mutated := false
	mutatedStep := ""
	for stepIndex := range state.Steps {
		for inputIndex := range state.Steps[stepIndex].Inputs {
			input := &state.Steps[stepIndex].Inputs[inputIndex]
			if input.ArtifactType != request.ExecutorRequestSchemaV8 {
				continue
			}
			requestBytes, readErr := reader.ReadBlob(input.Content)
			executorRequest, decodeErr := request.DecodeExecutorRequestV8(requestBytes)
			if readErr != nil || decodeErr != nil {
				t.Fatalf("read request v8: %v, %v", readErr, decodeErr)
			}
			executorRequest.SchemaVersion = 7
			requestBytes, err = json.Marshal(executorRequest)
			if err != nil {
				t.Fatal(err)
			}
			previousRef := input.Content
			input.Content, err = reader.PutBlob(requestBytes)
			if err != nil {
				t.Fatal(err)
			}
			if runtime.GOOS == "darwin" {
				// Locate the authentic cut before mutation. The native entry
				// binds the original request and rejects the mutated suffix.
				cutCLIRequiredDispatch(t, runDir, state.Steps[stepIndex].StepRef)
			}
			rewriteCLITracedV2Ref(t, runDir, previousRef, input.Content, false)
			mutated = true
			mutatedStep = state.Steps[stepIndex].StepRef
			break
		}
		if mutated {
			break
		}
	}
	if !mutated {
		t.Fatal("fixture produced no direct request-v8 input")
	}
	// Generation is checked where this captured request is actually required,
	// not by reopening a consumed predecessor while awaiting an operator.
	if runtime.GOOS != "darwin" {
		cutCLIRequiredDispatch(t, runDir, mutatedStep)
	}
	assertLiveExecutionRefusesButArchiveChecksDeclaredIdentities(t, root, runDir, "mixed required direct request generation")
}

func cutCLIRequiredDispatch(t *testing.T, runDir, step string) {
	t.Helper()
	reader, _, err := store.OpenReader(runDir)
	if err != nil {
		t.Fatal(err)
	}
	admitted, e := runpkg.ReadReducedRunLogV2(reader, runDir)
	if e != nil || admitted.FirstUnreadable != nil {
		t.Fatal(e)
	}
	cut := -1
	for i, entry := range admitted.Entries {
		if entry.Kind == "call_authorized" && entry.StepRef != nil && *entry.StepRef == step {
			cut = i
			break
		}
	}
	if cut < 0 {
		t.Fatal("actual captured pre-dispatch request boundary absent")
	}
	logPath := filepath.Join(runDir, store.RunLogV2Name)
	wire, e := os.ReadFile(logPath)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(logPath, bytes.Join(bytes.SplitAfter(wire, []byte{'\n'})[:cut], nil), 0600); e != nil {
		t.Fatal(e)
	}
}

func rewriteCLITracedV2Ref(t *testing.T, runDir string, previous, changed store.ContentRef, configuration bool) {
	t.Helper()
	path := filepath.Join(runDir, store.RunLogV2Name)
	wire, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.SplitAfter(wire, []byte{'\n'})
	prior, err := json.Marshal(previous)
	if err != nil {
		t.Fatal(err)
	}
	next, err := json.Marshal(changed)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for i, line := range lines {
		if len(line) == 0 || configuration && i > 1 || !configuration && i <= 1 {
			continue
		}
		updated := bytes.ReplaceAll(line, prior, next)
		if !bytes.Equal(updated, line) {
			lines[i] = updated
			found = true
		}
		if configuration && i == 1 {
			lines[i] = bytes.ReplaceAll(lines[i], []byte(previous.BlobRef), []byte(changed.BlobRef))
		}
	}
	if !found {
		t.Fatal("v2 fixture did not contain changed captured ref")
	}
	if err := os.WriteFile(path, bytes.Join(lines, nil), 0o600); err != nil {
		t.Fatal(err)
	}
}

func assertLiveExecutionRefusesButArchiveChecksDeclaredIdentities(t *testing.T, root, runDir, label string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	reader, _, err := store.OpenReader(runDir)
	if err != nil {
		t.Fatal(err)
	}
	admitted, err := runpkg.ReadReducedRunLogV2(reader, runDir)
	if err != nil || admitted.FirstUnreadable != nil {
		t.Fatalf("%s mutation damaged the log rather than testing captured authority: %v %+v", label, err, admitted.FirstUnreadable)
	}
	before := snapshotTree(t, runDir)
	if _, err := (runpkg.Service{}).Continue(context.Background(), runDir); err == nil {
		t.Fatalf("%s reached continuation", label)
	}
	if !equalTree(before, snapshotTree(t, runDir)) {
		t.Fatalf("%s continuation refusal mutated the source run", label)
	}
	// Rendering presents captured evidence; it does not authorize execution
	// using inconsistent captured request inputs.
	if _, err := store.PublishLogReport(runDir, renderReport); err != nil {
		t.Fatalf("%s log-derived report failed: %v", label, err)
	}
	beforeArchive := snapshotTree(t, runDir)
	archivePath := filepath.Join(root, "mismatch.chorus")
	// Archive admission checks declared log/member identities once; it does
	// not repeat the retired captured-configuration derivation validator.
	if code := runArchive(context.Background(), []string{runDir, "--output", archivePath}, &stdout, &stderr); code != 0 {
		t.Fatalf("%s archive identity capture failed: stdout=%s stderr=%s", label, stdout.String(), stderr.String())
	}
	if !equalTree(beforeArchive, snapshotTree(t, runDir)) {
		t.Fatalf("%s archive mutated the source run", label)
	}
	if _, statErr := os.Stat(archivePath); statErr != nil {
		t.Fatalf("%s archive was not created: %v", label, statErr)
	}
	if _, _, err := listenArchive(archivePath, "json"); err != nil {
		t.Fatalf("%s archive passed capture but failed its one-time ingress: %v", label, err)
	}
}
