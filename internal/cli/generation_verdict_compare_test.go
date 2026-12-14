package cli

// TestGenerationDecisionBaselineComparison is the #79 T002 test-only
// harness. It witnesses the unmodified baseline's two generation-decision
// call sites through the real product: the writer admission in
// internal/inference/record.go (WriteSubmission) and the duplicate consumer
// generation validation in internal/run/model_call_admission.go
// (admitModelCall), counted by compiler statement counters on a measurement
// build of unmodified source staged in a private bundle.
//
// The harness never edits either product tree it measures. It builds each
// side's CLI from that side's source root, stages a private product-shaped
// bundle with the existing chorus-review-bundle command, verifies the staged
// root, and drives the staged binary as a real subprocess through four
// isolated cells: Review and deliberation across the actual mcp_stdio
// transport (real mcp-submit server subprocess and the offline fakeclient)
// and the managed in-process fixture. Every measured invocation runs with
// its own GOCOVERDIR so per-step writer and consumer counts stay isolated;
// the submission server child inherits GOCOVERDIR and flushes its own
// per-process counter file.
//
// Inputs are opt-in environment variables (quickstart.md § Pre-change
// comparison):
//
//	CHORUS_GENERATION_MODE          baseline (default) | compare
//	CHORUS_GENERATION_BASELINE_ROOT absolute unmodified baseline source root
//	CHORUS_GENERATION_CANDIDATE_ROOT  absolute candidate root (compare mode)
//	CHORUS_GENERATION_WITNESS_ROOT  absolute scratch-evidence root
//
// Without the roots the test skips: a selector without its registered
// comparison inputs is not evidence. Baseline mode asserts the baseline
// oracle (positive writer counters, the extra consumer generation decision
// at the named span, one provider response per measured cell, ordinary
// uninstrumented behavior control). Compare mode also requires the candidate
// to retain one writer decision and the same accepted results in those
// cells, with no repeated generation decision.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
)

const (
	generationBaselineCommit = "62cad6547fbe0e35097f3b736e306c8aab3536e6"
	generationBaselineTree   = "753da921dbcd9148646c15a423924172145e1c49"

	generationModeEnv     = "CHORUS_GENERATION_MODE"
	generationBaselineEnv = "CHORUS_GENERATION_BASELINE_ROOT"
	generationCandidateEv = "CHORUS_GENERATION_CANDIDATE_ROOT"
	generationWitnessEnv  = "CHORUS_GENERATION_WITNESS_ROOT"

	generationWriterFile     = "internal/inference/record.go"
	generationWriterNeedle   = "responsecontract.Validate(schemaBytes, args)"
	generationConsumerFile   = "internal/run/model_call_admission.go"
	generationConsumerNeedle = "responsecontract.Validate(contract.GenerationProjection.GenerationSchema, content)"

	// Go 1.26's `go build -cover` only activates the counter-flush hookup
	// when the main package is instrumented, so cmd/chorus-review joins the
	// two counted packages; only the two named call-site spans are counted.
	generationCoverPkg = "github.com/wikey/chorus-review/internal/inference,github.com/wikey/chorus-review/internal/run,github.com/wikey/chorus-review/cmd/chorus-review"
	// The covered executable is a measurement build of unmodified source,
	// never the release binary.
	generationMeasurementVersionPrefix = "v0.0.0-t002-measurement-"
)

func TestGenerationDecisionBaselineComparison(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skipf("the registered offline isolation contract (unshare, private mounts) is linux-only; GOOS=%s", runtime.GOOS)
	}
	mode := os.Getenv(generationModeEnv)
	if mode == "" {
		mode = "baseline"
	}
	if mode != "baseline" && mode != "compare" {
		t.Fatalf("%s=%q must be baseline or compare", generationModeEnv, mode)
	}
	baselineRoot := os.Getenv(generationBaselineEnv)
	witnessRoot := os.Getenv(generationWitnessEnv)
	if baselineRoot == "" || witnessRoot == "" {
		t.Skipf("registered comparison inputs absent: set %s and %s (quickstart.md pre-change comparison)", generationBaselineEnv, generationWitnessEnv)
	}
	baselineRoot = generationRequireCleanAbs(t, generationBaselineEnv, baselineRoot)
	witnessRoot = generationRequireCleanAbs(t, generationWitnessEnv, witnessRoot)
	var candidateRoot string
	if mode == "compare" {
		candidateRoot = os.Getenv(generationCandidateEv)
		if candidateRoot == "" {
			t.Fatalf("compare mode requires %s", generationCandidateEv)
		}
		candidateRoot = generationRequireCleanAbs(t, generationCandidateEv, candidateRoot)
	}

	baseline := generationMeasureSide(t, "baseline", baselineRoot, witnessRoot, true)
	if mode == "compare" {
		candidate := generationMeasureSide(t, "candidate", candidateRoot, witnessRoot, false)
		generationWriteComparisonReceipt(t, witnessRoot, baseline, candidate)
	}
}

// generationSideReceipt is the per-side evidence record.
type generationSideReceipt struct {
	Side         string                    `json:"side"`
	SourceRoot   string                    `json:"source_root"`
	Commit       string                    `json:"commit"`
	Tree         string                    `json:"tree"`
	CleanBefore  bool                      `json:"clean_before"`
	CleanAfter   bool                      `json:"clean_after"`
	Harness      map[string]string         `json:"harness"`
	Go           map[string]string         `json:"go"`
	CallSites    map[string]map[string]any `json:"call_sites"`
	Build        map[string]any            `json:"build"`
	Cells        []generationCellRecord    `json:"cells"`
	Control      []generationCellRecord    `json:"ordinary_control_cells"`
	Assertions   map[string]any            `json:"assertions"`
	DeclaredGaps []string                  `json:"declared_gaps,omitempty"`
	Receipt      string                    `json:"receipt_path"`
}

type generationCellRecord struct {
	Name          string                       `json:"name"`
	Transport     string                       `json:"transport"`
	Phase         string                       `json:"phase"`
	ProfileArgs   []string                     `json:"profile_args"`
	Binary        string                       `json:"binary"`
	BundleRoot    string                       `json:"bundle_root"`
	CellRoot      string                       `json:"cell_root"`
	Invocations   []generationInvocationRecord `json:"invocations"`
	MeasuredIndex int                          `json:"measured_invocation_index"`
	Measured      *generationMeasuredRecord    `json:"measured,omitempty"`
	Status        string                       `json:"status"`
	Note          string                       `json:"note,omitempty"`
}

type generationInvocationRecord struct {
	Args          []string `json:"args"`
	ExitCode      int      `json:"exit_code"`
	Status        string   `json:"status"`
	RunDir        string   `json:"run_dir"`
	AttemptsAdded int      `json:"attempts_added"`
	WriterCount   int      `json:"writer_count"`
	ConsumerCount int      `json:"consumer_count"`
	CounterFiles  int      `json:"counter_files"`
	CoverageDir   string   `json:"coverage_dir,omitempty"`
	ProfilePath   string   `json:"profile_path,omitempty"`
	Seconds       float64  `json:"seconds"`
}

type generationMeasuredRecord struct {
	WriterCount   int              `json:"writer_count"`
	ConsumerCount int              `json:"consumer_count"`
	AttemptsAdded int              `json:"attempts_added"`
	CounterFiles  int              `json:"counter_files"`
	WriterBlock   map[string]any   `json:"writer_block"`
	ConsumerBlock map[string]any   `json:"consumer_block"`
	Identities    []map[string]any `json:"attempt_identities"`
}

// generationMeasureSide authenticates one source root, builds its measurement
// and ordinary binaries, stages and verifies private bundles, drives the four
// isolated cells on both binaries, and writes the side receipt.
func generationMeasureSide(t *testing.T, side, sourceRoot, witnessRoot string, pinBaseline bool) *generationSideReceipt {
	t.Helper()
	sideDir := filepath.Join(witnessRoot, side)
	if err := os.Mkdir(sideDir, 0o700); err != nil {
		t.Fatalf("create unused evidence side %s (never overwrite an earlier receipt): %v", sideDir, err)
	}
	receipt := &generationSideReceipt{Side: side, SourceRoot: sourceRoot}
	receipt.CleanBefore = generationAuthenticate(t, receipt, sourceRoot, pinBaseline)
	receipt.Harness = generationHarnessIdentity(t)
	receipt.Go = map[string]string{"version": generationCommandOutput(t, "", nil, "go", "version")}

	// Bind the counted spans to the exact source of this side.
	writerLine, writerCol, writerFound := generationLocateCallSite(t, sourceRoot, generationWriterFile, generationWriterNeedle, pinBaseline)
	consumerLine, consumerCol, consumerFound := generationLocateCallSite(t, sourceRoot, generationConsumerFile, generationConsumerNeedle, pinBaseline)
	receipt.CallSites = map[string]map[string]any{
		"writer":   {"file": generationWriterFile, "line": writerLine, "column": writerCol, "present": writerFound},
		"consumer": {"file": generationConsumerFile, "line": consumerLine, "column": consumerCol, "present": consumerFound},
	}

	version := generationMeasurementVersionPrefix + side
	coveredDir := filepath.Join(sideDir, "covered-build")
	binary := filepath.Join(coveredDir, "chorus-review")
	fakeclient := filepath.Join(coveredDir, "fakeclient")
	generationBuildBinary(t, sourceRoot, binary, version, receipt.Commit, "./cmd/chorus-review", true)
	generationBuildBinary(t, sourceRoot, fakeclient, version, receipt.Commit, "./internal/inference/testdata/fakeclient", false)
	bundleRoot := filepath.Join(sideDir, "covered-bundle")
	generationStageBundle(t, sourceRoot, binary, bundleRoot, version, receipt.Commit)
	generationVerifyBundle(t, bundleRoot)
	// The cells drive the staged binary inside its verified bundle, exactly
	// like an installed product; the build output is only the staging input.
	stagedBinary := filepath.Join(bundleRoot, "bin", "chorus-review")

	controlBinary := filepath.Join(sideDir, "control-build", "chorus-review")
	generationBuildBinary(t, sourceRoot, controlBinary, version, receipt.Commit, "./cmd/chorus-review", false)
	controlBundle := filepath.Join(sideDir, "control-bundle")
	generationStageBundle(t, sourceRoot, controlBinary, controlBundle, version, receipt.Commit)
	generationVerifyBundle(t, controlBundle)
	controlStagedBinary := filepath.Join(controlBundle, "bin", "chorus-review")
	receipt.Build = map[string]any{
		"version":                      version,
		"covered_binary":               binary,
		"covered_bundle_root":          bundleRoot,
		"control_binary":               controlBinary,
		"control_bundle_root":          controlBundle,
		"fakeclient":                   fakeclient,
		"coverpkg":                     generationCoverPkg,
		"covered_is_measurement_build": true,
	}

	transports := []struct {
		transport  string
		profile    []string
		fixture    bool
		targetYAML func(string) string
	}{
		{transport: "mcp_stdio", profile: []string{"--profile", "aria", "--focus", "design-review"}, targetYAML: recovery051Catalog},
		{transport: "managed_fixture", profile: []string{"--profile", "aria-fixture", "--focus", "design-review-fixture", "--catalog", "fixture"}, targetYAML: func(string) string {
			return directCatalogYAML("/forbidden/external-client", []string{"generalist-primary"})
		}},
	}
	for _, phase := range []string{"review", "deliberation"} {
		for _, transport := range transports {
			name := transport.transport + "-" + phase
			covered := generationRunCell(t, generationCellSpec{
				name: name, transport: transport.transport, phase: phase, profile: transport.profile,
				sourceRoot: sourceRoot, binary: stagedBinary, bundleRoot: bundleRoot, fakeclient: fakeclient,
				targetYAML: transport.targetYAML, cellRoot: filepath.Join(sideDir, "cells", name),
				pinBaseline: pinBaseline, covered: true, callSites: receipt.CallSites,
			})
			receipt.Cells = append(receipt.Cells, covered)
			control := generationRunCell(t, generationCellSpec{
				name: name, transport: transport.transport, phase: phase, profile: transport.profile,
				sourceRoot: sourceRoot, binary: controlStagedBinary, bundleRoot: controlBundle, fakeclient: fakeclient,
				targetYAML: transport.targetYAML, cellRoot: filepath.Join(sideDir, "control-cells", name),
				pinBaseline: pinBaseline, covered: false, callSites: receipt.CallSites,
			})
			receipt.Control = append(receipt.Control, control)
			generationAssertCellPair(t, receipt, covered, control)
		}
	}

	receiptPath := filepath.Join(sideDir, "receipt.json")
	receipt.Receipt = receiptPath
	receipt.CleanAfter = generationGitClean(t, sourceRoot)
	generationWriteJSON(t, receiptPath, receipt)
	if !receipt.CleanAfter {
		t.Fatalf("measured source root %s was modified by the harness", sourceRoot)
	}
	return receipt
}

// generationCellSpec is one isolated journey cell on one binary.
type generationCellSpec struct {
	name        string
	transport   string
	phase       string
	profile     []string
	sourceRoot  string
	binary      string
	bundleRoot  string
	fakeclient  string
	targetYAML  func(string) string
	cellRoot    string
	pinBaseline bool
	covered     bool
	callSites   map[string]map[string]any
}

// generationRunCell drives one cell. Review cells measure the initial sing.
// Deliberation cells run the sing prefix unmeasured, then measure each cue
// traversal separately and select the first traversal that dispatches
// exactly one model call as the isolated single-response deliberation cell.
func generationRunCell(t *testing.T, spec generationCellSpec) generationCellRecord {
	t.Helper()
	record := generationCellRecord{
		Name: spec.name, Transport: spec.transport, Phase: spec.phase,
		ProfileArgs: spec.profile, Binary: spec.binary, BundleRoot: spec.bundleRoot,
		CellRoot: spec.cellRoot, MeasuredIndex: -1,
	}
	covered := spec.covered
	env := func(coverDir string) []string {
		return generationProductEnv(filepath.Join(spec.cellRoot, "home"), filepath.Join(spec.cellRoot, "config-home"), filepath.Join(spec.cellRoot, "tmp"), coverDir)
	}
	generationInstallCellConfig(t, spec.sourceRoot, spec.cellRoot, spec.targetYAML(spec.fakeclient))
	reviewBundle := writeManagedFixtureReviewBundle(t, spec.cellRoot)
	singArgs := append([]string{"sing"}, spec.profile...)
	singArgs = append(singArgs, "--review-bundle", reviewBundle)

	var before, beforeRows int
	var lastAdded []map[string]any
	runDir := ""
	status := ""
	invocation := func(args []string, coverDir string) generationInvocationRecord {
		t.Helper()
		start := time.Now()
		code, stdout, stderr := generationRunProduct(t, spec.binary, args, env(coverDir), 60*time.Second)
		inv := generationInvocationRecord{Args: args, ExitCode: code, Seconds: time.Since(start).Seconds()}
		if code != 0 {
			t.Fatalf("%s %v: code=%d stdout=%s stderr=%s", spec.name, args, code, stdout, stderr)
		}
		result := decodeResult(t, []byte(stdout))
		inv.Status, _ = result["status"].(string)
		if run, ok := result["run"].(string); ok {
			inv.RunDir = run
			runDir = run
		}
		status = inv.Status
		current, processCalls := generationAttemptIdentities(t, runDir)
		inv.AttemptsAdded = processCalls - before
		lastAdded = current[beforeRows:]
		before = processCalls
		beforeRows = len(current)
		if coverDir != "" {
			inv.CoverageDir = coverDir
			inv.CounterFiles = generationCounterFiles(t, coverDir)
			inv.ProfilePath = filepath.Join(coverDir, "profile.txt")
			generationCovdataTextfmt(t, coverDir, inv.ProfilePath)
			inv.WriterCount, inv.ConsumerCount = generationCountCallSites(t, spec.callSites, inv.ProfilePath)
		}
		record.Invocations = append(record.Invocations, inv)
		return inv
	}

	if spec.phase == "review" {
		cover := ""
		if covered {
			cover = filepath.Join(spec.cellRoot, "coverage", "sing")
			generationEnsureDir(t, cover)
		}
		inv := invocation(singArgs, cover)
		record.Status = status
		record.MeasuredIndex = 0
		record.Measured = generationMeasured(t, spec, inv, lastAdded)
		if covered {
			if spec.pinBaseline {
				if inv.WriterCount != 1 || inv.ConsumerCount != 1 || inv.AttemptsAdded != 1 {
					t.Fatalf("%s: review cell writer=%d consumer=%d attempts=%d, want the writer block, the extra consumer generation block, and one provider response each exactly once", spec.name, inv.WriterCount, inv.ConsumerCount, inv.AttemptsAdded)
				}
				if spec.transport == "mcp_stdio" && inv.CounterFiles < 2 {
					t.Fatalf("%s: mcp review cell counter files=%d, want the CLI process and the actual mcp-submit server subprocess", spec.name, inv.CounterFiles)
				}
				if spec.transport == "managed_fixture" && inv.CounterFiles < 1 {
					t.Fatalf("%s: fixture review cell has no per-process counter files", spec.name)
				}
			}
		}
		return record
	}

	// Deliberation: the sing prefix (including the Review dispatch) is
	// unmeasured; only cue traversals carry GOCOVERDIR. The ordinary control
	// walks the identical traversal sequence without coverage so the pair
	// comparison observes the same journey shape.
	invocation(singArgs, "")
	record.Status = status
	for step := 1; step <= 4; step++ {
		state := readState(t, runDir)
		if state.Run.Status == "terminal" {
			record.Note = "deliberation journey reached terminal before a single-response cue traversal"
			break
		}
		if state.PendingInteraction == nil {
			invocation([]string{"sing", "--run", runDir}, "")
			continue
		}
		reader, _, err := store.OpenReader(runDir)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := reader.ReadBlob(state.PendingInteraction.Brief)
		if err != nil {
			t.Fatal(err)
		}
		var brief map[string]any
		if err := json.Unmarshal(raw, &brief); err != nil {
			t.Fatalf("%s: interaction brief is unreadable: %s", spec.name, raw)
		}
		family, _ := brief["family"].(string)
		var response map[string]any
		switch family {
		case "framing_input":
			facts, _ := brief["facts"].(map[string]any)
			presented, ok := facts["presented_input_ref"].(map[string]any)
			if !ok {
				t.Fatalf("%s: framing input brief lacks presented_input_ref: %s", spec.name, raw)
			}
			response = map[string]any{"response_schema": "chorus-review.framing-input-response.v2", "action": "use_presented", "presented_input_ref": presented}
		case "framing_questions":
			response = recovery051QuestionAnswer(t, raw)
		default:
			record.Note = fmt.Sprintf("deliberation walk stopped at unhandled interaction family %q", family)
		}
		if response == nil {
			break
		}
		encoded, err := json.Marshal(response)
		if err != nil {
			t.Fatal(err)
		}
		answer := filepath.Join(spec.cellRoot, fmt.Sprintf("answer-%d.yaml", step))
		if err := os.WriteFile(answer, []byte(fmt.Sprintf("cue_schema: chorus-review.cue-response.v2\ninteraction_ref: %s\nresponse: %s\n", state.PendingInteraction.InteractionRef, encoded)), 0o600); err != nil {
			t.Fatal(err)
		}
		cover := ""
		if covered {
			cover = filepath.Join(spec.cellRoot, "coverage", fmt.Sprintf("cue-%d", step))
			generationEnsureDir(t, cover)
		}
		inv := invocation([]string{"cue", runDir, "--answer", answer}, cover)
		if inv.AttemptsAdded == 1 {
			record.MeasuredIndex = len(record.Invocations) - 1
			record.Measured = generationMeasured(t, spec, inv, lastAdded)
			if covered && spec.pinBaseline && (inv.WriterCount != 1 || inv.ConsumerCount != 1) {
				t.Fatalf("%s: single-response deliberation traversal writer=%d consumer=%d, want both blocks exactly once", spec.name, inv.WriterCount, inv.ConsumerCount)
			}
			if covered && spec.transport == "mcp_stdio" && spec.pinBaseline && inv.CounterFiles < 2 {
				t.Fatalf("%s: mcp deliberation traversal counter files=%d, want the cue process and the actual mcp-submit server subprocess", spec.name, inv.CounterFiles)
			}
			break
		}
	}
	if covered && record.MeasuredIndex < 0 && spec.pinBaseline {
		t.Fatalf("%s: no isolated single-response deliberation traversal was measured; invocations=%d", spec.name, len(record.Invocations))
	}
	return record
}

func generationMeasured(t *testing.T, spec generationCellSpec, inv generationInvocationRecord, added []map[string]any) *generationMeasuredRecord {
	t.Helper()
	if len(added) < inv.AttemptsAdded {
		t.Fatalf("%s: measured invocation identities missing", spec.name)
	}
	return &generationMeasuredRecord{
		WriterCount: inv.WriterCount, ConsumerCount: inv.ConsumerCount,
		AttemptsAdded: inv.AttemptsAdded, CounterFiles: inv.CounterFiles,
		WriterBlock:   spec.callSites["writer"],
		ConsumerBlock: spec.callSites["consumer"],
		Identities:    added,
	}
}

// generationAssertCellPair compares the covered measurement run with the
// ordinary uninstrumented control: identical invocation statuses, identical
// attempt counts, and only provider-authorship accepted generation facts.
func generationAssertCellPair(t *testing.T, receipt *generationSideReceipt, covered, control generationCellRecord) {
	t.Helper()
	wantConsumer := 0
	if receipt.Side == "baseline" {
		wantConsumer = 1
	}
	if m := covered.Measured; m == nil || m.WriterCount != 1 || m.ConsumerCount != wantConsumer || m.CounterFiles < 1 || covered.Transport == "mcp_stdio" && m.CounterFiles < 2 {
		t.Fatalf("%s/%s: missing positive writer/consumer-count evidence: %+v", receipt.Side, covered.Name, m)
	}
	if len(covered.Invocations) != len(control.Invocations) {
		t.Fatalf("%s: covered invocations=%d control invocations=%d", covered.Name, len(covered.Invocations), len(control.Invocations))
	}
	for index := range covered.Invocations {
		if covered.Invocations[index].Status != control.Invocations[index].Status {
			t.Fatalf("%s invocation %d: covered status=%q control status=%q", covered.Name, index, covered.Invocations[index].Status, control.Invocations[index].Status)
		}
		if covered.Invocations[index].AttemptsAdded != control.Invocations[index].AttemptsAdded {
			t.Fatalf("%s invocation %d: covered attempts=%d control attempts=%d", covered.Name, index, covered.Invocations[index].AttemptsAdded, control.Invocations[index].AttemptsAdded)
		}
	}
	if generationAcceptedIdentity(t, covered) != generationAcceptedIdentity(t, control) {
		t.Fatalf("%s: measurement build changed the body, schema or admission outcome", covered.Name)
	}
	if receipt.Assertions == nil {
		receipt.Assertions = map[string]any{}
	}
	receipt.Assertions[covered.Name] = map[string]any{
		"covered_equals_control":  true,
		"writer_once":             covered.Measured != nil && covered.Measured.WriterCount == 1,
		"expected_consumer_count": wantConsumer,
		"one_provider_response":   covered.Measured != nil && covered.Measured.AttemptsAdded == 1,
	}
}

// generationAcceptedIdentity joins the four artifacts of the single fresh
// call and returns only stable facts for comparison across isolated runs.
func generationAcceptedIdentity(t *testing.T, cell generationCellRecord) [5]string {
	t.Helper()
	if cell.Measured == nil || cell.Measured.AttemptsAdded != 1 {
		t.Fatalf("%s: missing a uniquely measured attempt", cell.Name)
	}
	rows := map[string]map[string]any{}
	for _, row := range cell.Measured.Identities {
		kind, _ := row["artifact"].(string)
		if rows[kind] != nil {
			t.Fatalf("%s: repeated artifact %s in measured attempt", cell.Name, kind)
		}
		rows[kind] = row
	}
	process, wire := rows["process"], rows["attempt_wire"]
	fact, observation := rows["admission_fact"], rows["observation"]
	wantStep := wire["step"]
	if wantStep == nil || (wantStep == "review") != (cell.Phase == "review") || process["step"] != wantStep || fact["step"] != wantStep || observation["step"] != wantStep {
		t.Fatalf("%s: attempt evidence did not belong to the expected consumer", cell.Name)
	}
	if fact["attempt_id"] != wire["attempt_ref"] || fact["authorship"] != "provider" || fact["generation_status"] != "accepted" || fact["canonical_status"] != "accepted" || fact["outcome"] != "accepted" {
		t.Fatalf("%s: accepted provider fact not bound to the measured attempt: %v", cell.Name, fact)
	}
	body, _ := process["submission_sha256"].(string)
	ref, _ := fact["designated_content_ref"].(*store.ContentRef)
	schema, _ := observation["generation_schema_sha256"].(string)
	if body == "" || schema == "" || ref == nil || body != ref.BlobRef || wire["provider_content_ref"] != body || process["record_state"] != "valid" || process["admission_result"] != inference.AdmissionAccepted || observation["availability"] != "provider_content" {
		t.Fatalf("%s: receipt, observation and designated body were not joined", cell.Name)
	}
	step, _ := wantStep.(string)
	semantic, _ := fact["semantic_status"].(string)
	canonical, _ := observation["canonical_schema_sha256"].(string)
	return [5]string{step, body, schema, canonical, semantic}
}

// generationAttemptIdentities reads the run store and returns one identity
// row per attempt artifact in log order, plus the number of actual model
// calls (inference process artifacts). Attempts only append, so a
// traversal's added rows are the trailing slice.
func generationAttemptIdentities(t *testing.T, runDir string) ([]map[string]any, int) {
	t.Helper()
	if runDir == "" {
		return nil, 0
	}
	state := readState(t, runDir)
	reader, _, err := store.OpenReader(runDir)
	if err != nil {
		t.Fatal(err)
	}
	var out []map[string]any
	processCalls := 0
	for _, step := range state.Steps {
		for _, ref := range step.Attempts {
			data, err := reader.ReadBlob(ref.Content)
			if err != nil {
				t.Fatal(err)
			}
			switch ref.ArtifactType {
			case run.InferenceProcessArtifactV2:
				processCalls++
				var process struct {
					Nonce    string `json:"attempt_nonce"`
					Evidence struct {
						Identity struct {
							Kind string `json:"kind"`
						} `json:"identity"`
						Submission struct {
							RecordState      string `json:"record_state"`
							AdmissionResult  string `json:"admission_result"`
							RecordSHA256     string `json:"record_sha256"`
							SubmissionSHA256 string `json:"submission_sha256"`
						} `json:"submission"`
						Outcome string `json:"outcome"`
					} `json:"evidence"`
				}
				if err := json.Unmarshal(data, &process); err != nil {
					t.Fatal(err)
				}
				out = append(out, map[string]any{
					"artifact": "process", "step": step.StepRef, "attempt_nonce": process.Nonce,
					"identity_kind":     process.Evidence.Identity.Kind,
					"record_state":      process.Evidence.Submission.RecordState,
					"admission_result":  process.Evidence.Submission.AdmissionResult,
					"record_sha256":     process.Evidence.Submission.RecordSHA256,
					"submission_sha256": process.Evidence.Submission.SubmissionSHA256,
					"outcome":           process.Evidence.Outcome,
				})
			case run.InferenceObservationArtifactV2:
				var observation struct {
					ExecutorKind           string `json:"executor_kind"`
					Availability           string `json:"availability"`
					OperationOutcome       string `json:"operation_outcome"`
					GenerationSchemaSHA256 string `json:"generation_schema_sha256"`
					SchemaSHA256           string `json:"schema_sha256"`
					ProjectionRef          string `json:"projection_ref"`
				}
				if err := json.Unmarshal(data, &observation); err != nil {
					t.Fatal(err)
				}
				out = append(out, map[string]any{
					"artifact": "observation", "step": step.StepRef,
					"executor_kind":            observation.ExecutorKind,
					"availability":             observation.Availability,
					"operation_outcome":        observation.OperationOutcome,
					"generation_schema_sha256": observation.GenerationSchemaSHA256,
					"canonical_schema_sha256":  observation.SchemaSHA256,
					"projection_ref":           observation.ProjectionRef,
				})
			case run.ReviewAttemptArtifactV3, "chorus-review.inference-attempt.v2":
				var wire struct {
					AttemptSchema      string            `json:"attempt_schema"`
					AttemptRef         string            `json:"attempt_ref"`
					AdmissionFactRef   *store.ContentRef `json:"admission_fact_ref"`
					ProviderContentRef *store.ContentRef `json:"provider_content_ref"`
				}
				if err := json.Unmarshal(data, &wire); err != nil {
					t.Fatal(err)
				}
				row := map[string]any{"artifact": "attempt_wire", "step": step.StepRef, "attempt_schema": wire.AttemptSchema, "attempt_ref": wire.AttemptRef}
				if wire.ProviderContentRef != nil {
					row["provider_content_ref"] = wire.ProviderContentRef.BlobRef
				}
				if wire.AdmissionFactRef != nil {
					row["admission_fact_ref"] = wire.AdmissionFactRef.BlobRef
					factBytes, err := reader.ReadBlob(*wire.AdmissionFactRef)
					if err != nil {
						t.Fatal(err)
					}
					var fact struct {
						AttemptID            string            `json:"attempt_id"`
						Authorship           string            `json:"authorship"`
						GenerationStatus     string            `json:"generation_status"`
						CanonicalStatus      string            `json:"canonical_status"`
						SemanticStatus       string            `json:"semantic_status"`
						Outcome              string            `json:"outcome"`
						DesignatedContentRef *store.ContentRef `json:"designated_content_ref"`
						RequestRef           store.ContentRef  `json:"request_ref"`
					}
					if err := json.Unmarshal(factBytes, &fact); err != nil {
						t.Fatal(err)
					}
					out = append(out, map[string]any{
						"artifact": "admission_fact", "step": step.StepRef,
						"attempt_id": fact.AttemptID, "authorship": fact.Authorship,
						"generation_status":      fact.GenerationStatus,
						"canonical_status":       fact.CanonicalStatus,
						"semantic_status":        fact.SemanticStatus,
						"outcome":                fact.Outcome,
						"designated_content_ref": fact.DesignatedContentRef,
						"request_ref":            fact.RequestRef.BlobRef,
					})
				}
				out = append(out, row)
			}
		}
	}
	return out, processCalls
}

func generationInstallCellConfig(t *testing.T, sourceRoot, cellRoot, targetCatalog string) {
	t.Helper()
	configHome := filepath.Join(cellRoot, "config-home")
	configRoot := filepath.Join(configHome, "chorus-review")
	generationEnsureDir(t, configRoot)
	seed := filepath.Join(sourceRoot, "packaging", "assets", "user-config-seed")
	if err := filepath.Walk(seed, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(seed, path)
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
	for _, dir := range []string{"home", "tmp", "storage"} {
		generationEnsureDir(t, filepath.Join(cellRoot, dir))
	}
	config := "configuration_version: 1\nprofiles_catalog: profiles.yaml\nfocuses_catalog: focuses.yaml\nprompts_catalog: prompts.yaml\ntarget_catalog: target-catalog.yaml\nstorage_root: " + filepath.ToSlash(filepath.Join(cellRoot, "storage")) + "\n"
	if err := os.WriteFile(filepath.Join(configRoot, "config.yaml"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(configRoot, "target-catalog.yaml"), []byte(targetCatalog), 0o600); err != nil {
		t.Fatal(err)
	}
}

func generationProductEnv(home, configHome, tmp, coverDir string) []string {
	env := []string{
		"HOME=" + home,
		"XDG_CONFIG_HOME=" + configHome,
		"TMPDIR=" + tmp,
		"PATH=" + os.Getenv("PATH"),
	}
	if coverDir != "" {
		env = append(env, "GOCOVERDIR="+coverDir)
	}
	return env
}

func generationRunProduct(t *testing.T, binary string, args, env []string, deadline time.Duration) (int, string, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), deadline)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		exit, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("execute %s %v: %v", binary, args, err)
		}
		code = exit.ExitCode()
	}
	return code, stdout.String(), stderr.String()
}

// generationBuildBinary builds one side's binary from its own source root.
// The shared compiler caches (GOCACHE/GOMODCACHE) are inherited, never
// redirected. coverage=true selects the compiler statement counters.
func generationBuildBinary(t *testing.T, sourceRoot, output, version, commit, pattern string, coverage bool) {
	t.Helper()
	args := []string{"build", "-buildvcs=false", "-trimpath"}
	if coverage {
		args = append(args, "-cover", "-covermode=count", "-coverpkg", generationCoverPkg)
	}
	args = append(args,
		"-ldflags", fmt.Sprintf("-X github.com/wikey/chorus-review/internal/buildinfo.version=%s -X github.com/wikey/chorus-review/internal/buildinfo.commit=%s", version, commit),
		"-o", output, pattern)
	generationRunGo(t, sourceRoot, args...)
}

// generationStageBundle stages a private product-shaped bundle with the
// existing chorus-review-bundle command, from the captured source root.
func generationStageBundle(t *testing.T, sourceRoot, binary, outputRoot, version, commit string) {
	t.Helper()
	stdout := generationCommandOutput(t, sourceRoot, nil, "go", "run", "./cmd/chorus-review-bundle",
		"-source-root", sourceRoot,
		"-layout", filepath.Join(sourceRoot, "config", "bundle-layout-v1.json"),
		"-binary", binary,
		"-output", outputRoot,
		"-version", version,
		"-commit", commit)
	t.Logf("staged bundle %s: %s", outputRoot, strings.TrimSpace(stdout))
}

func generationVerifyBundle(t *testing.T, bundleRoot string) {
	t.Helper()
	code, stdout, stderr := generationRunProduct(t, filepath.Join(bundleRoot, "bin", "chorus-review"), []string{"verify-bundle", "--bundle-root", bundleRoot}, nil, 60*time.Second)
	if code != 0 {
		t.Fatalf("verify-bundle %s: code=%d stdout=%s stderr=%s", bundleRoot, code, stdout, stderr)
	}
	t.Logf("verified staged bundle %s: %s", bundleRoot, strings.TrimSpace(stdout))
}

func generationCovdataTextfmt(t *testing.T, coverDir, profilePath string) {
	t.Helper()
	generationRunGo(t, coverDir, "tool", "covdata", "textfmt", "-i="+coverDir, "-o="+profilePath)
}

// generationCountCallSites sums the counter values of the coverage blocks
// containing the two named call-site spans. The shared Validate function
// body is never counted; only the distinct source blocks that call it.
func generationCountCallSites(t *testing.T, callSites map[string]map[string]any, profilePath string) (writer, consumer int) {
	t.Helper()
	writer = generationCountSpan(t, profilePath, generationWriterFile, callSites["writer"])
	consumer = generationCountSpan(t, profilePath, generationConsumerFile, callSites["consumer"])
	return writer, consumer
}

func generationCountSpan(t *testing.T, profilePath, file string, site map[string]any) int {
	t.Helper()
	present, _ := site["present"].(bool)
	if !present {
		return 0
	}
	line, _ := site["line"].(int)
	column, _ := site["column"].(int)
	data, err := os.ReadFile(profilePath)
	if err != nil {
		t.Fatal(err)
	}
	total, matched := 0, false
	for _, raw := range strings.Split(string(data), "\n") {
		if raw == "" || strings.HasPrefix(raw, "mode:") {
			continue
		}
		fields := strings.Fields(raw)
		if len(fields) != 3 {
			continue
		}
		location := strings.SplitN(fields[0], ":", 2)
		if len(location) != 2 {
			continue
		}
		if !strings.HasSuffix(location[0], "/"+file) && location[0] != file {
			continue
		}
		block, err := generationParseBlock(location[1])
		if err != nil {
			continue
		}
		if block.covers(line, column) {
			count, err := strconv.Atoi(fields[2])
			if err != nil {
				continue
			}
			matched = true
			total += count
		}
	}
	if !matched {
		t.Fatalf("coverage profile %s has no block covering the counted call-site span %s:%d", profilePath, file, line)
	}
	return total
}

type generationCovBlock struct {
	startLine, startCol, endLine, endCol int
}

func (b generationCovBlock) covers(line, column int) bool {
	if b.startLine > line || b.endLine < line {
		return false
	}
	if b.startLine == line && b.startCol > column {
		return false
	}
	if b.endLine == line && b.endCol < column {
		return false
	}
	return true
}

func generationParseBlock(text string) (generationCovBlock, error) {
	// text is "startLine.startCol,endLine.endCol"
	span := strings.Split(text, ",")
	if len(span) != 2 {
		return generationCovBlock{}, fmt.Errorf("bad block span %q", text)
	}
	parse := func(point string) (int, int, error) {
		parts := strings.Split(point, ".")
		if len(parts) != 2 {
			return 0, 0, fmt.Errorf("bad block point %q", point)
		}
		line, err := strconv.Atoi(parts[0])
		if err != nil {
			return 0, 0, err
		}
		col, err := strconv.Atoi(parts[1])
		if err != nil {
			return 0, 0, err
		}
		return line, col, nil
	}
	sl, sc, err := parse(span[0])
	if err != nil {
		return generationCovBlock{}, err
	}
	el, ec, err := parse(span[1])
	if err != nil {
		return generationCovBlock{}, err
	}
	return generationCovBlock{sl, sc, el, ec}, nil
}

// generationLocateCallSite finds the exact line and column of a call-site
// needle in the side's own source. required=true fails the side when the
// span is absent or ambiguous.
func generationLocateCallSite(t *testing.T, sourceRoot, file, needle string, required bool) (line, column int, found bool) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(sourceRoot, file))
	if err != nil {
		if required {
			t.Fatalf("counted call-site source %s is unreadable: %v", file, err)
		}
		return 0, 0, false
	}
	for index, text := range strings.Split(string(data), "\n") {
		if offset := strings.Index(text, needle); offset >= 0 {
			if found {
				if required {
					t.Fatalf("counted call-site needle appears more than once in %s", file)
				}
				return 0, 0, false
			}
			found = true
			line, column = index+1, offset+1
		}
	}
	if required && !found {
		t.Fatalf("counted call-site needle %q is absent from %s", needle, file)
	}
	return line, column, found
}

func generationCounterFiles(t *testing.T, coverDir string) int {
	t.Helper()
	entries, err := os.ReadDir(coverDir)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, entry := range entries {
		if entry.Type().IsRegular() && strings.HasPrefix(entry.Name(), "covcounters.") && !strings.HasSuffix(entry.Name(), ".txt") {
			count++
		}
	}
	return count
}

// generationAuthenticate records the source identity and, for the pinned
// baseline, requires the exact accepted commit and tree.
func generationAuthenticate(t *testing.T, receipt *generationSideReceipt, sourceRoot string, pin bool) bool {
	t.Helper()
	receipt.Commit = strings.TrimSpace(generationCommandOutput(t, sourceRoot, nil, "git", "rev-parse", "HEAD"))
	receipt.Tree = strings.TrimSpace(generationCommandOutput(t, sourceRoot, nil, "git", "rev-parse", "HEAD^{tree}"))
	clean := generationGitClean(t, sourceRoot)
	if pin {
		if receipt.Commit != generationBaselineCommit || receipt.Tree != generationBaselineTree {
			t.Fatalf("baseline source root %s is not the authenticated witness: commit=%s tree=%s", sourceRoot, receipt.Commit, receipt.Tree)
		}
	}
	if !clean {
		t.Fatalf("measured source root %s is not clean", sourceRoot)
	}
	return clean
}

func generationGitClean(t *testing.T, sourceRoot string) bool {
	t.Helper()
	output := generationCommandOutput(t, sourceRoot, nil, "git", "status", "--porcelain")
	return strings.TrimSpace(output) == ""
}

func generationHarnessIdentity(t *testing.T) map[string]string {
	t.Helper()
	harness := cliProductPath(t, ".")
	commit := strings.TrimSpace(generationCommandOutput(t, harness, nil, "git", "rev-parse", "HEAD"))
	status := generationCommandOutput(t, harness, nil, "git", "status", "--porcelain")
	return map[string]string{"root": harness, "commit": commit, "status": strings.TrimSpace(status)}
}

func generationRequireCleanAbs(t *testing.T, name, value string) string {
	t.Helper()
	if !filepath.IsAbs(value) || filepath.Clean(value) != value {
		t.Fatalf("%s=%q must be a clean absolute path", name, value)
	}
	return value
}

func generationRunGo(t *testing.T, dir string, args ...string) {
	t.Helper()
	generationCommandOutput(t, dir, []string{"GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local"}, "go", args...)
}

func generationCommandOutput(t *testing.T, dir string, envAdditions []string, name string, args ...string) string {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), envAdditions...)
	data, err := cmd.Output()
	if err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			t.Fatalf("%s %v (dir=%s): %v\n%s", name, args, dir, err, exit.Stderr)
		}
		t.Fatalf("%s %v (dir=%s): %v", name, args, dir, err)
	}
	return string(data)
}

func generationEnsureDir(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
}

func generationWriteJSON(t *testing.T, path string, value any) {
	t.Helper()
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(data, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
}

func generationWriteComparisonReceipt(t *testing.T, witnessRoot string, baseline, candidate *generationSideReceipt) {
	t.Helper()
	if len(baseline.Cells) != len(candidate.Cells) {
		t.Fatal("candidate omitted comparison cells")
	}
	if present, _ := candidate.CallSites["consumer"]["present"].(bool); present {
		t.Fatal("candidate retains the old generation-validation call site")
	}
	for i, a := range baseline.Control {
		b := candidate.Control[i]
		if a.Name != b.Name || a.Status != b.Status || generationAcceptedIdentity(t, a) != generationAcceptedIdentity(t, b) || len(a.Invocations) != len(b.Invocations) {
			t.Fatalf("%s: uninstrumented baseline/candidate accepted-result parity changed", a.Name)
		}
		for j, before := range a.Invocations {
			after := b.Invocations[j]
			if before.Status != after.Status || before.AttemptsAdded != after.AttemptsAdded || before.ExitCode != after.ExitCode {
				t.Fatalf("%s invocation %d: baseline/candidate outcome or attempt count changed", a.Name, j)
			}
		}
	}
	receipt := map[string]any{"mode": "compare", "baseline": baseline, "candidate": candidate, "accepted_result_parity": true}
	generationWriteJSON(t, filepath.Join(witnessRoot, "comparison-receipt.json"), receipt)
}
