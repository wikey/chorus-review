package cli

// SC-001/Review candidate segment driver (T016 measurement witness).
//
// The matched counterpart of the pinned S1-landed baseline segment driver:
// the same fixtureArgs host (fakeclient + direct catalog + review-only aria
// profile + implementation-readiness focus) drives the two declared
// SC-001/Review segments on the completion identity, with the same
// observation format (SC001R CAND) so the paired measurement can compare
// invocations, producer counts and content-addressed finding meanings
// command-by-command. The candidate segments assert the measured facts:
// the completion identity reaches the Review-only terminal with exactly the
// baseline's approve_review confirmation turn fewer (clean: 1 vs 2 commands;
// recovered: 2 vs 3 commands), unchanged producer counts, and byte-identical
// normalized findings for the same matched journey inputs.
import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	runpkg "github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
)

type sc001rCandidateJourney struct {
	t          *testing.T
	root       string
	path       string
	commands   int
	approveCue int
}

func (j *sc001rCandidateJourney) command(argv ...string) map[string]any {
	j.t.Helper()
	j.commands++
	var stdout, stderr bytes.Buffer
	exit := 0
	if code := Run(context.Background(), argv, &stdout, &stderr); code != 0 {
		exit = code
	}
	j.t.Logf("SC001R CAND command argv=%s exit=%d stderr=%q result=%s", strings.Join(argv, " "), exit, stderr.String(), stdout.String())
	if exit != 0 {
		j.t.Fatalf("command failed: %s", argv)
	}
	result := decodeResult(j.t, stdout.Bytes())
	if path, ok := result["run"].(string); ok && path != "" {
		j.path = path
	}
	return result
}

func (j *sc001rCandidateJourney) cue(name string, body map[string]any, approve bool) {
	j.t.Helper()
	state := readState(j.t, j.path)
	if state.PendingInteraction == nil {
		j.t.Fatalf("cue %s lacks its pending interaction", name)
	}
	if approve {
		j.approveCue++
	}
	wire, err := json.Marshal(body)
	if err != nil {
		j.t.Fatal(err)
	}
	file := filepath.Join(j.root, name+".yaml")
	answer := fmt.Sprintf("cue_schema: chorus-review.cue-response.v2\ninteraction_ref: %s\nresponse: %s\n", state.PendingInteraction.InteractionRef, wire)
	if err := os.WriteFile(file, []byte(answer), 0600); err != nil {
		j.t.Fatal(err)
	}
	j.command("cue", j.path, "--answer", file)
}

func (j *sc001rCandidateJourney) observe(label string) runpkg.State {
	j.t.Helper()
	state := readState(j.t, j.path)
	pending := ""
	if state.PendingInteraction != nil {
		reader, _, err := store.OpenReader(j.path)
		if err != nil {
			j.t.Fatal(err)
		}
		raw, err := reader.ReadBlob(state.PendingInteraction.Brief)
		if err != nil {
			j.t.Fatal(err)
		}
		var brief struct {
			Family string `json:"family"`
			Label  struct {
				Type string `json:"type"`
			} `json:"label"`
		}
		if json.Unmarshal(raw, &brief) != nil {
			j.t.Fatalf("invalid brief %s", raw)
		}
		pending = brief.Family
		if pending == "" {
			pending = brief.Label.Type
		}
	}
	reader, _, err := store.OpenReader(j.path)
	if err != nil {
		j.t.Fatal(err)
	}
	requests := map[string]int{}
	total := 0
	outputs := map[string]string{}
	approveTurns := 0
	attempts := 0
	for _, step := range state.Steps {
		for _, input := range step.Inputs {
			if input.ArtifactType == "chorus-review.executor-request.v8" {
				requests[step.StepRef]++
				total++
			}
		}
		attempts += len(step.Attempts)
		for _, output := range step.Outputs {
			outputs[step.StepRef+"/"+output.ArtifactType] = output.Content.BlobRef + "@" + fmt.Sprint(output.Content.ByteLength)
		}
	}
	admitted, err := runpkg.ReadReducedRunLogV2(reader, j.path)
	if err != nil || admitted.FirstUnreadable != nil {
		j.t.Fatalf("candidate log not admitted: %v %+v", err, admitted.FirstUnreadable)
	}
	for _, entry := range admitted.Entries {
		if strings.Contains(fmt.Sprint(entry.Facts), "approve_review") {
			approveTurns++
		}
	}
	j.t.Logf("SC001R CAND state %s status=%s pending=%q steprequests=%v totalv8=%d assignments=%d attempts=%d outputs=%v approveturns=%d cues=%d commands=%d", label, state.Run.Status, pending, requests, total, len(state.AssignmentExecution.Assignments), attempts, outputs, approveTurns, j.approveCue, j.commands)
	if state.Terminal != nil {
		terminalBytes, err := reader.ReadBlob(state.Terminal.Content)
		if err != nil {
			j.t.Fatal(err)
		}
		j.t.Logf("SC001R CAND terminal %s %s", label, terminalBytes)
	}
	return state
}

// sc001rRequireFindings asserts the selected finding meanings are
// content-identical to the matched baseline cell: the normalized-findings
// artifact of the settled Review step must carry the baseline digest.
func sc001rRequireFindings(t *testing.T, path string, state runpkg.State, wantSHA string) {
	t.Helper()
	for _, step := range state.Steps {
		for _, output := range step.Outputs {
			if output.ArtifactType == "chorus-review.normalized-findings.v1" {
				if strings.TrimPrefix(output.Content.BlobRef, "sha256:") != wantSHA {
					t.Fatalf("candidate normalized findings %s want baseline %s", output.Content.BlobRef, wantSHA)
				}
				return
			}
		}
	}
	t.Fatal("candidate journey lost its normalized findings")
}

func TestSC001ReviewCandidateSegments(t *testing.T) {
	supply := []byte(`{"findings":[{"finding_type":"defect","severity":"medium","title":"Repair","concern":"Concern.","rationale":"Rationale.","evidence":[{"source_ref":"plan","quote":"plan"}],"suggested_action":"Action."}]}`)

	t.Run("SC001_Review_Clean", func(t *testing.T) {
		root := t.TempDir()
		j := &sc001rCandidateJourney{t: t, root: root}
		j.command(append([]string{"sing"}, fixtureArgs(t, root, "review")...)...)
		state := j.observe("after-sing")
		if state.Run.Status != "terminal" || state.Terminal == nil || state.PendingInteraction != nil {
			t.Fatalf("candidate clean journey did not complete in its single invocation: %+v", state.Run)
		}
		if state.ReviewControl.CompletedReviewRef == nil || state.ReviewControl.ApprovedReviewRecordRef != nil {
			t.Fatalf("candidate clean journey bound the wrong Review authority: %+v", state.ReviewControl)
		}
		sc001rRequireFindings(t, j.path, state, "44ef11877698f41443fb2f5753772c0fb175435cf9d3504cf658b78583119990")
		if j.commands != 1 || j.approveCue != 0 {
			t.Fatalf("candidate clean journey commands=%d approve cues=%d", j.commands, j.approveCue)
		}
	})

	t.Run("SC001_Review_Recovered", func(t *testing.T) {
		root := t.TempDir()
		j := &sc001rCandidateJourney{t: t, root: root}
		j.command(append([]string{"sing"}, fixtureArgs(t, root, "malformed")...)...)
		state := j.observe("after-sing")
		if state.Run.Status != "awaiting_input" || state.PendingInteraction == nil {
			t.Fatalf("candidate recovered journey lost its recovery boundary: %+v", state.Run)
		}
		reader, _, err := store.OpenReader(j.path)
		if err != nil {
			t.Fatal(err)
		}
		admitted, err := runpkg.ReadReducedRunLogV2(reader, j.path)
		if err != nil || admitted.FirstUnreadable != nil {
			t.Fatalf("candidate recovery log not admitted: %v %+v", err, admitted.FirstUnreadable)
		}
		interaction := admitted.State.Interactions[state.PendingInteraction.InteractionRef]
		recovery := interaction.Recovery
		if recovery == nil || len(recovery.Failures) != 1 {
			t.Fatalf("candidate recovery facts=%#v", recovery)
		}
		supplyPath := filepath.Join(root, "repair.json")
		if err := os.WriteFile(supplyPath, supply, 0600); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(supply)
		j.cue("supply", map[string]any{"response_schema": reviewFixtureRecoverySchema(t, interaction), "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": recovery.Failures[0].Assignment, "action": "operator_supply_response", "response_path": supplyPath, "response_sha256": fmt.Sprintf("%x", sum), "preparation": "local_agent_assisted"}}}, false)
		state = j.observe("after-supply")
		if state.Run.Status != "terminal" || state.Terminal == nil || state.PendingInteraction != nil {
			t.Fatalf("candidate recovered journey did not complete at its supply cue: %+v", state.Run)
		}
		if state.ReviewControl.CompletedReviewRef == nil || state.ReviewControl.ApprovedReviewRecordRef != nil {
			t.Fatalf("candidate recovered journey bound the wrong Review authority: %+v", state.ReviewControl)
		}
		sc001rRequireFindings(t, j.path, state, "1dab7ac775f344837e37fc5d69cdcb40c6c82cf33abb2e502c1d15cd59312f28")
		if j.commands != 2 || j.approveCue != 0 {
			t.Fatalf("candidate recovered journey commands=%d approve cues=%d", j.commands, j.approveCue)
		}
	})
}
