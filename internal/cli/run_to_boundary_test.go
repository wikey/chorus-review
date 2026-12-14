package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	yaml "go.yaml.in/yaml/v3"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
)

// Public J01–J13 journey witnesses for the #053 one-invocation boundary
// semantics (T003). A single normal invocation advances each healthy original
// producer stage through dispatch, settlement and once-only publication to the
// next operator boundary, and re-entry at an already-captured boundary neither
// replays a producer nor reopens settled work. Fixture answers are declared
// test inputs, never authority to answer live interactions, and the verified
// fixture targets do not qualify live providers. Rows are the quickstart
// native command and profile journey matrix.
func TestAttachedRunToBoundaryJourneys(t *testing.T) {
	for _, profile := range []string{"aria-fixture", "contrasto-fixture", "ode-fixture"} {
		t.Run(strings.TrimSuffix(profile, "-fixture"), func(t *testing.T) {
			counts := boundaryFixtureCounts[profile]
			j := startBoundaryJourney(t, profile, "design-review-fixture", nil)
			// J01–J03: the fresh public sing completes the Review factually and
			// parks the run at the Framing input boundary before any Framing call.
			state := j.boundary("framing", "framing_input", "framing_input")
			if state.ReviewControl.CompletedReviewRef == nil || state.ReviewControl.ApprovedReviewRecordRef != nil {
				t.Fatal("fresh journey lacks its factual Review completion")
			}
			if requests, _ := journeyStepRequests(state, "review"); requests != counts.Review {
				t.Fatalf("review chorus requests=%d want %d", requests, counts.Review)
			}
			if _, ok := journeyStepOutput(state, "review_completion", "chorus-review.review-completion.v1"); !ok {
				t.Fatal("fresh journey did not publish its Review completion")
			}
			journeyRefuseSteps(t, state, "framing_ballots", "framing_questions", "framing_counsel", "framing_portfolio")
			// J04: re-entry at the pending Framing input boundary keeps the
			// same captured interaction and replays no producer.
			j.reentry("framing", "framing_input", "framing_input")
		})
	}

	t.Run("questions_nonempty", func(t *testing.T) {
		j := startBoundaryJourney(t, "aria-fixture", "design-review-fixture", nil)
		j.approveReview()
		j.answerDefault("framing-input")
		// J05: the use_presented cue settles the ballot wave and publishes
		// the actual questions, parking the run at the Questions boundary in
		// the same invocation.
		state := j.boundary("framing", "framing_questions", "framing_questions")
		facts := j.pendingFacts(state)
		presented, _ := facts["presented_question_refs"].([]any)
		if len(presented) != 1 || presented[0] != "fixture-verification-scope" {
			t.Fatalf("presented questions %v", presented)
		}
		reader, _, err := store.OpenReader(j.path)
		if err != nil {
			t.Fatal(err)
		}
		questionnaire, err := reader.ReadBlob(journeyContentRef(t, facts["questionnaire_ref"]))
		if err != nil {
			t.Fatal(err)
		}
		var admitted deliberate.SemanticQuestionsV1
		if json.Unmarshal(questionnaire, &admitted) != nil || len(admitted.Questions) != 1 || admitted.Questions[0].QuestionRef != "fixture-verification-scope" {
			t.Fatalf("published questionnaire is not the fixture's actual question: %s", questionnaire)
		}
		if requests, _ := journeyStepRequests(state, "framing_ballots"); requests != 1 {
			t.Fatalf("ballot wave requests=%d", requests)
		}
		if hasNativeStep(state, "framing_counsel") {
			t.Fatal("questions boundary already dispatched Counsel")
		}
		if _, ok := journeyStepOutput(state, "framing_questions", "chorus-review.semantic-framing-questions.v1"); !ok {
			t.Fatal("questions boundary lacks its published questionnaire")
		}
		// J11: re-entry keeps the captured Questions interaction.
		j.reentry("framing", "framing_questions", "framing_questions")
	})

	t.Run("questions_disabled", func(t *testing.T) {
		// J05 disabled variant: an explicit fixture configuration with the
		// question policy at zero leaves no Questions step at all, and the
		// same invocation settles original Counsel and reaches the
		// portfolio boundary.
		j := startBoundaryJourney(t, "aria", "design-review", func(catalog map[string]any) {
			for _, raw := range catalog["profiles"].([]any) {
				profile, ok := raw.(map[string]any)
				if !ok || profile["profile_id"] != "aria" {
					continue
				}
				profile["question_policy"] = map[string]any{"max_immediate_questions": 0}
				prompts, ok := profile["prompt_refs"].(map[string]any)
				if !ok {
					t.Fatal("edited profile lacks prompt refs")
				}
				for _, kind := range []string{"framing_question_generation", "framing_questions_display"} {
					delete(prompts, kind)
				}
			}
		})
		j.approveReview()
		j.answerDefault("framing-input")
		state := j.boundary("framing", "framing_portfolio", "framing_portfolio")
		if hasNativeStep(state, "framing_questions") {
			t.Fatal("disabled Questions still recorded a step")
		}
		if requests, ok := journeyStepRequests(state, "framing_counsel"); !ok || requests != 1 {
			t.Fatalf("disabled-Questions counsel requests=%d ok=%v", requests, ok)
		}
		if _, ok := journeyStepOutput(state, "framing_counsel", "chorus-review.counsel-wave.v1"); !ok {
			t.Fatal("disabled-Questions same invocation did not publish Counsel")
		}
		if count := journeySettlements(j, "framing_counsel"); count != 1 {
			t.Fatalf("disabled-Questions counsel settlements=%d", count)
		}
		j.reentry("framing", "framing_portfolio", "framing_portfolio")
	})

	t.Run("questions_empty", func(t *testing.T) {
		// J05 valid-empty variant: an explicit fixture configuration whose
		// profile identity selects the valid-empty responder variant. The
		// healthy original generator result presents no questions, the
		// Questions step completes without an operator interaction, and the
		// same invocation settles Counsel.
		j := startBoundaryJourney(t, "aria-questions-empty", "design-review", func(catalog map[string]any) {
			for _, raw := range catalog["profiles"].([]any) {
				profile, ok := raw.(map[string]any)
				if !ok || profile["profile_id"] != "aria" {
					continue
				}
				profile["profile_id"] = "aria-questions-empty"
			}
		})
		j.approveReview()
		j.answerDefault("framing-input")
		state := j.boundary("framing", "framing_portfolio", "framing_portfolio")
		questions, ok := journeyStep(state, "framing_questions")
		if !ok {
			t.Fatal("valid-empty result lost its Questions step")
		}
		if questions.Status != "completed" {
			t.Fatalf("valid-empty Questions step status=%s", questions.Status)
		}
		if requests, _ := journeyStepRequests(state, "framing_questions"); requests != 1 {
			t.Fatalf("valid-empty generator requests=%d", requests)
		}
		if _, ok := journeyStepOutput(state, "framing_questions", "chorus-review.semantic-framing-questions.v1"); !ok {
			t.Fatal("valid-empty Questions step lacked its published questionnaire")
		}
		reader, _, err := store.OpenReader(j.path)
		if err != nil {
			t.Fatal(err)
		}
		logged, err := run.ReadReducedRunLogV2(reader, j.path)
		if err != nil {
			t.Fatal(err)
		}
		for _, interaction := range logged.State.Interactions {
			if interaction.Presentation == "framing_questions" {
				t.Fatal("valid-empty result still presented a Questions interaction")
			}
		}
		// The pending portfolio brief re-derives Counsel from raw ballots.
		if requests, ok := journeyStepRequests(state, "framing_counsel"); !ok || requests != 1 {
			t.Fatalf("valid-empty counsel requests=%d ok=%v", requests, ok)
		}
		if count := journeySettlements(j, "framing_counsel"); count != 1 {
			t.Fatalf("valid-empty counsel settlements=%d", count)
		}
		j.reentry("framing", "framing_portfolio", "framing_portfolio")
	})

	t.Run("framing_answers", func(t *testing.T) {
		j := startBoundaryJourney(t, "aria-fixture", "design-review-fixture", nil)
		j.approveReview()
		j.answerDefault("framing-input")
		j.boundary("framing", "framing_questions", "framing_questions")
		j.answerDefault("framing-answers")
		// J06: the answered cue publishes the literal answers, settles the
		// original Counsel wave once, and reaches the portfolio boundary in
		// the same invocation.
		state := j.boundary("framing", "framing_portfolio", "framing_portfolio")
		packetRef, ok := journeyStepOutput(state, "framing_questions", deliberate.SemanticAnswerPacketV1Schema)
		if !ok {
			t.Fatal("answered cue did not publish its answer packet")
		}
		reader, _, err := store.OpenReader(j.path)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := reader.ReadBlob(packetRef.Content)
		if err != nil {
			t.Fatal(err)
		}
		var packet deliberate.SemanticAnswerPacketV1
		if json.Unmarshal(raw, &packet) != nil || len(packet.Answers) != 1 || packet.Answers[0].QuestionRef != "fixture-verification-scope" || packet.Answers[0].Text != "Require repeatability and a separately fixed correctness oracle for this correction." {
			t.Fatalf("published answers are not the literal submitted text: %s", raw)
		}
		if requests, ok := journeyStepRequests(state, "framing_counsel"); !ok || requests != 1 {
			t.Fatalf("answered counsel requests=%d ok=%v", requests, ok)
		}
		if count := journeySettlements(j, "framing_counsel"); count != 1 {
			t.Fatalf("answered counsel settlements=%d", count)
		}
		if _, ok := journeyStepOutput(state, "framing_counsel", "chorus-review.counsel-wave.v1"); !ok {
			t.Fatal("answered cue did not publish Counsel")
		}
		j.reentry("framing", "framing_portfolio", "framing_portfolio")
	})

	t.Run("framing_to_options_input", func(t *testing.T) {
		j := startBoundaryJourney(t, "aria-fixture", "design-review-fixture", nil)
		j.approveReview()
		j.answerDefault("framing-input")
		j.answerDefault("framing-answers")
		j.answerDefault("portfolio")
		// J07: the authorized portfolio cue publishes the Framing output and
		// parks the run at the Options input boundary with zero Options
		// calls.
		state := j.boundary("options", "options_input", "options_input")
		if _, ok := journeyStepOutput(state, "framing_portfolio", "chorus-review.framing-output.v2"); !ok {
			t.Fatal("portfolio cue did not publish its Framing output")
		}
		journeyRefuseSteps(t, state, "options_generate", "options_evaluate", "option_choice", "implementation_report")
		if requests, _ := journeyStepRequests(state, "options_input"); requests != 0 {
			t.Fatalf("options input boundary already ran %d producer calls", requests)
		}
		j.reentry("options", "options_input", "options_input")
	})

	t.Run("aria/generated_only", func(t *testing.T) {
		j := startBoundaryJourney(t, "aria-fixture", "design-review-fixture", nil)
		j.approveReview()
		j.answerDefault("framing-input")
		j.answerDefault("framing-answers")
		j.answerDefault("portfolio")
		j.answerDefault("options-input")
		// J08: the authorized selected input accepts generation in the same
		// invocation and parks the run at the Option choice boundary. Aria
		// is generated-only, so evaluation never runs.
		state := j.boundary("options", "option_choice", "option_choice")
		generation, ok := journeyStep(state, "options_generate")
		if !ok || generation.Status != "completed" {
			t.Fatalf("generated-only generation step %+v", generation)
		}
		if requests, _ := journeyStepRequests(state, "options_generate"); requests != 1 {
			t.Fatalf("generated-only requests=%d", requests)
		}
		journeyRefuseSteps(t, state, "options_evaluate", "implementation_report")
		j.reentry("options", "option_choice", "option_choice")
	})

	t.Run("contrasto/cross_scored", func(t *testing.T) {
		boundaryCrossScoredJourney(t, "contrasto-fixture")
	})

	t.Run("ode/cross_scored", func(t *testing.T) {
		boundaryCrossScoredJourney(t, "ode-fixture")
	})

	t.Run("accepted_choice", func(t *testing.T) {
		j := startBoundaryJourney(t, "aria-fixture", "design-review-fixture", nil)
		j.approveReview()
		j.answerDefault("framing-input")
		j.answerDefault("framing-answers")
		j.answerDefault("portfolio")
		j.answerDefault("options-input")
		j.boundary("options", "option_choice", "option_choice")
		j.answerDefault("option-choice")
		// J10: the accepted choice publishes the selected implementation
		// brief and parks the run at the implementation report boundary,
		// with no implementation facts supplied.
		state := j.boundary("implementation", "implementation_report", "implementation_report")
		if _, ok := journeyStepOutput(state, "option_choice", "chorus-review.implementation-brief.v4"); !ok {
			t.Fatal("accepted choice did not publish its implementation brief")
		}
		report, ok := journeyStep(state, "implementation_report")
		if !ok {
			t.Fatal("accepted choice did not open the implementation report step")
		}
		if requests, _ := journeyStepRequests(state, "implementation_report"); requests != 0 || report.Status != "awaiting_input" {
			t.Fatalf("implementation report boundary supplied implementation facts: status=%s requests=%d", report.Status, requests)
		}
		j.reentry("implementation", "implementation_report", "implementation_report")
	})

	// SC001 paired measurement (quickstart section 6). Each candidate segment
	// is compared against the pinned baseline 662cb380 driver
	// (sc001_baseline_segment_test.go): the same fixture bundle, the same
	// contrasto-fixture profile and design-review-fixture focus, the same
	// version-native answers, and the same target boundary, reached with
	// fewer state-changing invocations. Every state-changing command is
	// recorded (SC001 CAND command) and each observation point logs the
	// status, pending family, per-step v8 request counts, fixture process
	// count, and content-addressed step outputs (SC001 CANDIDATE state).
	t.Run("SC001_Framing", func(t *testing.T) {
		j := sc001CandidateJourney(t)
		// Preparation (recorded, excluded from the segment count): the
		// approval cue and the framing-input cue park the run at the
		// Questions boundary, matching the baseline cell's preparation.
		j.approveReview()
		j.answerDefault("framing-input")
		state := j.boundary("framing", "framing_questions", "framing_questions")
		sc001CandidateObserve(t, j, "segment-start-framing", state)
		// Declared candidate segment action: the ANSWERS cue alone settles
		// Counsel and parks the run at the portfolio boundary in one
		// invocation. The pinned baseline needed three state-changing
		// invocations (cue ANSWERS, sing --run, sing --run) for the same
		// boundary: the cue returned before Counsel started, the first run
		// dispatched and settled the counsel wave, and the second run
		// captured the portfolio interaction.
		j.answerDefault("framing-answers")
		state = j.boundary("framing", "framing_portfolio", "framing_portfolio")
		sc001CandidateObserve(t, j, "after-cue-answers", state)
		// Unchanged producer and model-call counts versus the baseline
		// segment: review 6, ballots 3, questions 1, counsel 3, total 13,
		// 13 fixture processes.
		sc001RequireCounts(t, state, map[string]int{"review": 6, "review_completion": 0, "framing_ballots": 3, "framing_questions": 1, "framing_counsel": 3, "framing_input": 0, "framing_portfolio": 0}, 13, 13)
		if _, ok := journeyStepOutput(state, "framing_counsel", "chorus-review.counsel-wave.v1"); !ok {
			t.Fatal("candidate segment lost its published counsel wave")
		}
		if _, ok := journeyStepOutput(state, "framing_questions", "chorus-review.semantic-framing-questions.v1"); !ok {
			t.Fatal("candidate segment lost its published questionnaire")
		}
	})

	t.Run("SC001_Options", func(t *testing.T) {
		j := sc001CandidateJourney(t)
		// Preparation (recorded, excluded from the segment count): walk to
		// the options_input boundary, matching the baseline cell's
		// preparation.
		j.approveReview()
		j.answerDefault("framing-input")
		j.answerDefault("framing-answers")
		j.answerDefault("portfolio")
		state := j.boundary("options", "options_input", "options_input")
		sc001CandidateObserve(t, j, "segment-start-options", state)
		// Declared candidate segment action: the OPTIONS_INPUT cue alone
		// settles generation and evaluation and parks the run at the option
		// choice boundary in one invocation. The pinned baseline needed
		// four state-changing invocations (cue OPTIONS_INPUT, sing --run x3)
		// for the same boundary: the cue returned before generation
		// started, the first run dispatched and settled generation, the
		// second run dispatched and settled evaluation, and the third run
		// captured the choice interaction.
		j.answerDefault("options-input")
		state = j.boundary("options", "option_choice", "option_choice")
		sc001CandidateObserve(t, j, "after-cue-options-input", state)
		// Unchanged producer and model-call counts versus the baseline
		// segment: review 6, ballots 3, questions 1, counsel 3, generation
		// 2, evaluation 2, total 17, 17 fixture processes.
		sc001RequireCounts(t, state, map[string]int{"review": 6, "review_completion": 0, "framing_ballots": 3, "framing_questions": 1, "framing_counsel": 3, "options_generate": 2, "options_evaluate": 2, "framing_input": 0, "framing_portfolio": 0, "options_input": 0, "option_choice": 0}, 17, 17)
		if _, ok := journeyStepOutput(state, "options_generate", "chorus-review.options-generation-wave.v2"); !ok {
			t.Fatal("candidate segment lost its published generation wave")
		}
		if _, ok := journeyStepOutput(state, "options_evaluate", "chorus-review.options-evaluation-wave.v2"); !ok {
			t.Fatal("candidate segment lost its published evaluation wave")
		}
	})
}

// sc001CandidateJourney starts the SC001 candidate measurement journey on the
// matched contrasto-fixture profile and wraps the journey command channel so
// every state-changing invocation is recorded with its argv and result.
func sc001CandidateJourney(t *testing.T) *boundaryJourney {
	t.Helper()
	j := startBoundaryJourney(t, "contrasto-fixture", "design-review-fixture", nil)
	inner := j.command
	j.command = func(argv ...string) map[string]any {
		t.Helper()
		result := inner(argv...)
		encoded, err := json.Marshal(result)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("SC001 CAND command argv=%s exit=0 result=%s", argv, encoded)
		return result
	}
	return j
}

// sc001CandidateObserve records the run shape at a measurement point in the
// same form as the baseline driver's observe: status, pending family, per-step
// v8 request counts, fixture process count, and content-addressed step
// outputs, so the paired cells can be compared field by field.
func sc001CandidateObserve(t *testing.T, j *boundaryJourney, label string, state run.State) {
	t.Helper()
	pending := ""
	if state.PendingInteraction != nil {
		pending = *state.NextStepRef
	}
	requests := map[string]int{}
	outputs := map[string][]string{}
	total := 0
	for _, step := range state.Steps {
		count := 0
		for _, ref := range step.Inputs {
			if ref.ArtifactType == request.ExecutorRequestSchemaV8 {
				count++
			}
		}
		requests[step.StepRef] = count
		total += count
		for _, ref := range step.Outputs {
			outputs[step.StepRef+"/"+ref.ArtifactType] = append(outputs[step.StepRef+"/"+ref.ArtifactType], ref.Content.BlobRef)
		}
	}
	rawRequests, _ := json.Marshal(requests)
	rawOutputs, _ := json.Marshal(outputs)
	t.Logf("SC001 CANDIDATE state %s status=%s pending=%q steprequests=%s totalv8=%d fixtureprocesses=%d outputs=%s", label, state.Run.Status, pending, rawRequests, total, managedFixtureProcessCount(state), rawOutputs)
}

// sc001RequireCounts asserts the candidate segment kept the baseline's
// producer and model-call shape: per-step v8 request counts, the total v8
// request count, and the fixture process count.
func sc001RequireCounts(t *testing.T, state run.State, want map[string]int, wantTotal, wantProcesses int) {
	t.Helper()
	requests := map[string]int{}
	total := 0
	for _, step := range state.Steps {
		count := 0
		for _, ref := range step.Inputs {
			if ref.ArtifactType == request.ExecutorRequestSchemaV8 {
				count++
			}
		}
		requests[step.StepRef] = count
		total += count
	}
	if !reflect.DeepEqual(requests, want) {
		t.Fatalf("SC001 candidate step requests %v want %v", requests, want)
	}
	if total != wantTotal {
		t.Fatalf("SC001 candidate total v8 requests=%d want %d", total, wantTotal)
	}
	if processes := managedFixtureProcessCount(state); processes != wantProcesses {
		t.Fatalf("SC001 candidate fixture processes=%d want %d", processes, wantProcesses)
	}
}

func boundaryCrossScoredJourney(t *testing.T, profile string) {
	t.Helper()
	counts := boundaryFixtureCounts[profile]
	j := startBoundaryJourney(t, profile, "design-review-fixture", nil)
	j.approveReview()
	j.answerDefault("framing-input")
	j.answerDefault("framing-answers")
	j.answerDefault("portfolio")
	j.answerDefault("options-input")
	// J09: generation is quiescent before evaluation starts, evaluation is
	// accepted in the same invocation, and the run parks at the Option
	// choice boundary.
	state := j.boundary("options", "option_choice", "option_choice")
	generation, ok := journeyStep(state, "options_generate")
	if !ok || generation.Status != "completed" {
		t.Fatalf("cross-scored generation step %+v", generation)
	}
	evaluation, ok := journeyStep(state, "options_evaluate")
	if !ok || evaluation.Status != "completed" {
		t.Fatalf("cross-scored evaluation step %+v", evaluation)
	}
	if requests, _ := journeyStepRequests(state, "options_generate"); requests != counts.Generation {
		t.Fatalf("cross-scored generation requests=%d want %d", requests, counts.Generation)
	}
	if requests, _ := journeyStepRequests(state, "options_evaluate"); requests != counts.Evaluation {
		t.Fatalf("cross-scored evaluation requests=%d want %d", requests, counts.Evaluation)
	}
	if _, ok := journeyStepOutput(state, "options_input", "chorus-review.options-frame.v2"); !ok {
		t.Fatal("cross-scored journey lost its options frame")
	}
	journeyGenerationQuiescentBeforeEvaluation(t, j)
	j.reentry("options", "option_choice", "option_choice")
}

type boundaryFixtureCountsRow struct {
	Review, Ballots, Counsel, Generation, Evaluation int
}

var boundaryFixtureCounts = map[string]boundaryFixtureCountsRow{
	"aria-fixture":      {Review: 1, Ballots: 1, Counsel: 1, Generation: 1, Evaluation: 0},
	"contrasto-fixture": {Review: 6, Ballots: 3, Counsel: 3, Generation: 2, Evaluation: 2},
	"ode-fixture":       {Review: 8, Ballots: 5, Counsel: 5, Generation: 3, Evaluation: 3},
}

type boundaryJourney struct {
	t       *testing.T
	binary  string
	root    string
	bundle  string
	path    string
	command func(argv ...string) map[string]any
}

// startBoundaryJourney reuses the TestCompositionNativeManagedJourneys setup:
// the physical installed test bundle, the managed fixture Review bundle, and
// a user configuration whose only targets are the verified fixture client.
func startBoundaryJourney(t *testing.T, profile, focus string, editProfiles func(map[string]any)) *boundaryJourney {
	t.Helper()
	binary := activateInstalledTestBundle(t)
	root := t.TempDir()
	bundle := writeManagedFixtureReviewBundle(t, root)
	configPath := installUserConfig(t, root, directCatalogYAML("/forbidden/external-client", []string{"generalist-primary"}))
	if editProfiles != nil {
		profilesPath := filepath.Join(filepath.Dir(configPath), "profiles.yaml")
		source, err := os.ReadFile(profilesPath)
		if err != nil {
			t.Fatal(err)
		}
		var catalog map[string]any
		if err = yaml.Unmarshal(source, &catalog); err != nil {
			t.Fatal(err)
		}
		editProfiles(catalog)
		edited, err := yaml.Marshal(catalog)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(profilesPath, edited, 0600); err != nil {
			t.Fatal(err)
		}
	}
	j := &boundaryJourney{t: t, binary: binary, root: root, bundle: bundle}
	j.command = func(argv ...string) map[string]any {
		t.Helper()
		var out, errors bytes.Buffer
		cmd := exec.CommandContext(context.Background(), binary, argv...)
		cmd.Stdout = &out
		cmd.Stderr = &errors
		if err := cmd.Run(); err != nil {
			t.Fatalf("physical binary %s %v: %v stdout=%s stderr=%s", binary, argv, err, out.String(), errors.String())
		}
		var result map[string]any
		if err := json.Unmarshal(out.Bytes(), &result); err != nil {
			t.Fatalf("invalid command result %s: %v", out.String(), err)
		}
		return result
	}
	initial := j.command("sing", "--profile", profile, "--focus", focus, "--review-bundle", bundle, "--catalog", "fixture")
	path, ok := initial["run"].(string)
	if !ok || initial["status"] != "awaiting_input" || path == "" {
		t.Fatalf("initial boundary journey ingress %v", initial)
	}
	j.path = path
	return j
}

// boundary asserts the run is parked at the declared operator boundary: the
// public command result, the pending brief family, and the owning step agree.
func (j *boundaryJourney) boundary(wantStage, wantStep, wantFamily string) run.State {
	t := j.t
	t.Helper()
	state := readState(t, j.path)
	if state.Run.Status != "awaiting_input" || state.PendingInteraction == nil {
		t.Fatalf("boundary %s: run status=%s pending=%v", wantStep, state.Run.Status, state.PendingInteraction)
	}
	if state.NextStepRef == nil || *state.NextStepRef != wantStep {
		t.Fatalf("boundary %s: next step %v", wantStep, state.NextStepRef)
	}
	owner, ok := journeyStep(state, wantStep)
	if !ok || owner.StageRef != wantStage {
		t.Fatalf("boundary %s lacks its owning %s step: %+v", wantStep, wantStage, owner)
	}
	reader, _, err := store.OpenReader(j.path)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := reader.ReadBlob(state.PendingInteraction.Brief)
	if err != nil {
		t.Fatal(err)
	}
	var brief struct {
		Family string `json:"family"`
		Label  struct {
			Type string `json:"type"`
		} `json:"label"`
	}
	if err = json.Unmarshal(raw, &brief); err != nil {
		t.Fatal(err)
	}
	family := brief.Family
	if family == "" {
		family = brief.Label.Type
	}
	if family != wantFamily {
		t.Fatalf("boundary %s presented family %q, want %q", wantStep, family, wantFamily)
	}
	return state
}

// reentry repeats sing --run over an already-captured boundary (J04/J11): the
// same interaction and brief are kept, and no producer, publication, report
// byte, or log progress is added.
func (j *boundaryJourney) reentry(wantStage, wantStep, wantFamily string) run.State {
	t := j.t
	t.Helper()
	before := j.boundary(wantStage, wantStep, wantFamily)
	readerBefore, _, err := store.OpenReader(j.path)
	if err != nil {
		t.Fatal(err)
	}
	logBefore, err := run.ReadReducedRunLogV2(readerBefore, j.path)
	if err != nil {
		t.Fatal(err)
	}
	reportBefore := readReport(t, filepath.Join(j.path, "report.md"))
	interaction := before.PendingInteraction.InteractionRef
	brief := before.PendingInteraction.Brief
	processes := managedFixtureProcessCount(before)
	outputs := journeyOutputSnapshot(before)
	result := j.command("sing", "--run", j.path)
	if result["status"] != "awaiting_input" {
		t.Fatalf("re-entry at %s produced %v", wantStep, result)
	}
	after := j.boundary(wantStage, wantStep, wantFamily)
	if after.PendingInteraction.InteractionRef != interaction || after.PendingInteraction.Brief != brief {
		t.Fatalf("re-entry at %s reopened or replaced the captured interaction %q", wantStep, interaction)
	}
	if managedFixtureProcessCount(after) != processes {
		t.Fatalf("re-entry at %s replayed a producer: processes %d -> %d", wantStep, processes, managedFixtureProcessCount(after))
	}
	if !reflect.DeepEqual(journeyOutputSnapshot(after), outputs) {
		t.Fatalf("re-entry at %s changed published stage outputs", wantStep)
	}
	readerAfter, _, err := store.OpenReader(j.path)
	if err != nil {
		t.Fatal(err)
	}
	logAfter, err := run.ReadReducedRunLogV2(readerAfter, j.path)
	if err != nil {
		t.Fatal(err)
	}
	if logAfter.State.LastSequence != logBefore.State.LastSequence {
		t.Fatalf("re-entry at %s recorded log progress: %d -> %d", wantStep, logBefore.State.LastSequence, logAfter.State.LastSequence)
	}
	if !reflect.DeepEqual(logAfter.State.Steps, logBefore.State.Steps) {
		t.Fatalf("re-entry at %s changed reduced log steps", wantStep)
	}
	if !bytes.Equal(readReport(t, filepath.Join(j.path, "report.md")), reportBefore) {
		t.Fatalf("re-entry at %s changed the published report", wantStep)
	}
	return after
}

// approveReview answered the approval-era review-control cue. Under the
// completion basis the satisfied Review publishes factually during sing and
// the journey parks at the framing input, so this asserts that basis
// instead of answering anything: the completion record is bound, no
// historical approval was created, and the pending boundary is the
// framing-input presentation.
func (j *boundaryJourney) approveReview() {
	t := j.t
	t.Helper()
	state := readState(t, j.path)
	if state.PendingInteraction == nil || state.ReviewControl.CompletedReviewRef == nil || state.ReviewControl.ApprovedReviewRecordRef != nil {
		t.Fatalf("journey lacks its factual Review completion: %+v", state.ReviewControl)
	}
	j.boundary("framing", "framing_input", "framing_input")
}

// answerDefault submits the standard healthy fixture response for the current
// pending boundary. The bodies mirror TestCompositionNativeManagedJourneys:
// literal answers, authored problems, the complete selected input, and the
// first offered candidate.
func (j *boundaryJourney) answerDefault(name string) {
	t := j.t
	t.Helper()
	state := readState(t, j.path)
	if state.PendingInteraction == nil {
		t.Fatalf("%s lacks its pending interaction", name)
	}
	reader, _, err := store.OpenReader(j.path)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := reader.ReadBlob(state.PendingInteraction.Brief)
	if err != nil {
		t.Fatal(err)
	}
	var brief map[string]any
	if err = json.Unmarshal(raw, &brief); err != nil {
		t.Fatal(err)
	}
	field := func(parts ...string) any {
		var value any = brief
		for _, key := range parts {
			mapping, ok := value.(map[string]any)
			if !ok {
				t.Fatalf("%v %v absent: %s", state.NextStepRef, parts, raw)
			}
			value = mapping[key]
		}
		if value == nil {
			t.Fatalf("%v %v absent: %s", state.NextStepRef, parts, raw)
		}
		return value
	}
	family, _ := brief["family"].(string)
	var body map[string]any
	switch family {
	case "framing_input":
		body = map[string]any{"response_schema": "chorus-review.framing-input-response.v2", "action": "use_presented", "presented_input_ref": field("facts", "presented_input_ref")}
	case "framing_questions":
		body = recovery051QuestionAnswer(t, raw)
	case "framing_portfolio":
		problem := journey051AuthoredProblem(journey051SelectedFindings(t, reader, state))
		portfolio := deliberate.ProblemPortfolioV1{Strategy: journey051Strategy, ProblemCountRationale: journey051CountBasis, Problems: []deliberate.ProblemV1{problem}}
		body = map[string]any{"response_schema": "chorus-review.problem-portfolio-response.v1", "action": "authorize_complete_portfolio", "facts_ref": field("origin_root"), "portfolio": portfolio, "preparation": "manual"}
	case "options_input":
		problem := journey051AuthoredProblem(journey051SelectedFindings(t, reader, state))
		portfolio := deliberate.ProblemPortfolioV1{Strategy: journey051Strategy, ProblemCountRationale: journey051CountBasis, Problems: []deliberate.ProblemV1{problem}}
		submitted := deliberate.ProblemOptionsInputV1{Problem: problem, Guidance: journey051Guidance(problem.ProblemRef), Exclusions: journey051Exclusions(problem.ProblemRef)}
		body = map[string]any{"response_schema": "chorus-review.problem-options-input-response.v2", "action": "authorize_complete_options_input", "framing_output_ref": field("framing_output_ref"), "portfolio": portfolio, "inputs": []deliberate.ProblemOptionsInputV1{submitted}, "preparation": "manual"}
	case "option_choice":
		units, ok := field("units").([]any)
		if !ok || len(units) == 0 {
			t.Fatalf("choice units %s", raw)
		}
		selections := []any{}
		for _, entry := range units {
			unit := entry.(map[string]any)
			offers := unit["offers"].([]any)
			if len(offers) == 0 {
				t.Fatalf("choice offers %s", raw)
			}
			selections = append(selections, map[string]any{"unit_ref": unit["unit_ref"], "candidate_ref": offers[0].(map[string]any)["candidate_ref"]})
		}
		body = map[string]any{"response_schema": "chorus-review.option-choice-response.v3", "action": "select", "options_frame_ref": field("options_frame_ref"), "selections": selections}
	default:
		t.Fatalf("journey encountered unsupported interaction %s (%v): %s", family, state.NextStepRef, raw)
	}
	j.answer(name, body)
}

func (j *boundaryJourney) answer(name string, body map[string]any) {
	t := j.t
	t.Helper()
	state := readState(t, j.path)
	if state.PendingInteraction == nil {
		t.Fatalf("%s lacks its pending interaction", name)
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(j.root, name+".yaml")
	if err = os.WriteFile(file, []byte(fmt.Sprintf("cue_schema: chorus-review.cue-response.v2\ninteraction_ref: %s\nresponse: %s\n", state.PendingInteraction.InteractionRef, encoded)), 0600); err != nil {
		t.Fatal(err)
	}
	j.command("cue", j.path, "--answer", file)
}

func (j *boundaryJourney) pendingFacts(state run.State) map[string]any {
	t := j.t
	t.Helper()
	reader, _, err := store.OpenReader(j.path)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := reader.ReadBlob(state.PendingInteraction.Brief)
	if err != nil {
		t.Fatal(err)
	}
	var brief struct {
		Facts map[string]any `json:"facts"`
	}
	if err = json.Unmarshal(raw, &brief); err != nil || brief.Facts == nil {
		t.Fatalf("pending brief lacks facts: %s (%v)", raw, err)
	}
	return brief.Facts
}

func journeyStep(state run.State, stepRef string) (*run.StepState, bool) {
	for i := range state.Steps {
		if state.Steps[i].StepRef == stepRef {
			return &state.Steps[i], true
		}
	}
	return nil, false
}

func journeyStepRequests(state run.State, stepRef string) (int, bool) {
	step, ok := journeyStep(state, stepRef)
	if !ok {
		return 0, false
	}
	requests := 0
	for _, ref := range step.Inputs {
		if ref.ArtifactType == request.ExecutorRequestSchemaV8 {
			requests++
		}
	}
	return requests, true
}

func journeyStepOutput(state run.State, stepRef, artifactType string) (run.ArtifactRef, bool) {
	step, ok := journeyStep(state, stepRef)
	if !ok {
		return run.ArtifactRef{}, false
	}
	for _, output := range step.Outputs {
		if output.ArtifactType == artifactType {
			return output, true
		}
	}
	return run.ArtifactRef{}, false
}

func journeyRefuseSteps(t *testing.T, state run.State, forbidden ...string) {
	t.Helper()
	for _, stepRef := range forbidden {
		if hasNativeStep(state, stepRef) {
			t.Fatalf("journey invented step %s before its boundary", stepRef)
		}
	}
}

func journeyOutputSnapshot(state run.State) []string {
	snapshot := []string{}
	for _, step := range state.Steps {
		for _, output := range step.Outputs {
			snapshot = append(snapshot, step.StepRef+"/"+output.ArtifactType+"/"+output.Content.BlobRef)
		}
	}
	return snapshot
}

func journeyContentRef(t *testing.T, value any) store.ContentRef {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var ref store.ContentRef
	if err = json.Unmarshal(raw, &ref); err != nil || ref.BlobRef == "" {
		t.Fatalf("value %v is not a content ref (%v)", value, err)
	}
	return ref
}

func journeyLogEntries(t *testing.T, path string) []store.RunLogEntryV2 {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
	if err != nil {
		t.Fatal(err)
	}
	entries := []store.RunLogEntryV2{}
	for _, line := range strings.Split(string(data), "\n") {
		if line == "" {
			continue
		}
		var entry store.RunLogEntryV2
		if err = json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("unreadable run log entry %s: %v", line, err)
		}
		entries = append(entries, entry)
	}
	return entries
}

// journeySettlements counts the wave settlements recorded for one step: a
// healthy original wave settles exactly once.
func journeySettlements(j *boundaryJourney, stepRef string) int {
	settled := 0
	for _, entry := range journeyLogEntries(j.t, j.path) {
		if entry.Kind == "wave_settled" && entry.StepRef != nil && *entry.StepRef == stepRef {
			settled++
		}
	}
	return settled
}

// journeyGenerationQuiescentBeforeEvaluation asserts the one-invocation
// cross-scored ordering: every recorded generation entry precedes the first
// recorded evaluation entry, so generation is quiescent before evaluation.
func journeyGenerationQuiescentBeforeEvaluation(t *testing.T, j *boundaryJourney) {
	t.Helper()
	lastGeneration, firstEvaluation := -1, -1
	for _, entry := range journeyLogEntries(t, j.path) {
		if entry.StepRef == nil {
			continue
		}
		switch *entry.StepRef {
		case "options_generate":
			if entry.Sequence > lastGeneration {
				lastGeneration = entry.Sequence
			}
		case "options_evaluate":
			if firstEvaluation == -1 || entry.Sequence < firstEvaluation {
				firstEvaluation = entry.Sequence
			}
		}
	}
	if lastGeneration == -1 || firstEvaluation == -1 || lastGeneration > firstEvaluation {
		t.Fatalf("generation was not quiescent before evaluation: last generation entry %d, first evaluation entry %d", lastGeneration, firstEvaluation)
	}
}

// TestReviewCompletionPublicResolutionJourneys is the T015 US1 witness. Every
// fresh-run resolution path the completion identity can publicly reach — clean,
// retried through the shared recovery family, and operator-supplied — returns
// the completed Review result through the review_completion publication with
// zero approve_review interactions, and the Review-only run ends at its
// ordinary completed-stage terminal with later stages observably unstarted.
// The explicit-omission participation in completion stays reachable only
// through the retained decision surface, which a fresh completion-identity
// run cannot present (satisfied settles publish; failed roles route to the
// shared recovery family); that surface's fresh reachability is the accepted
// S3 boundary recorded with the slice, and omission-participating completion
// is witnessed at the graph predicate and report projection level.
func TestReviewCompletionPublicResolutionJourneys(t *testing.T) {
	helper := filepath.Join(t.TempDir(), "fixture")
	build := exec.Command("go", "build", "-o", helper, "../inference/testdata/fakeclient")
	build.Dir = "."
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build fixture client: %v\n%s", err, output)
	}
	startCompletionCase := func(t *testing.T) (root, bundle string) {
		t.Helper()
		activateInstalledTestBundle(t)
		root = t.TempDir()
		input := filepath.Join(root, "input")
		if err := os.MkdirAll(input, 0700); err != nil {
			t.Fatal(err)
		}
		for name, body := range map[string]string{
			"spec.md":         "# Fixture feature\n\n## User Scenarios & Testing\n\n### User Story 1 - Review fixture configuration (Priority: P1)\n\nAs a contributor I want deterministic review evidence so that I can verify the fixture.\n",
			"plan.md":         "# Fixture plan\n\nImplement the bounded fixture correction.\n",
			"constitution.md": "# Fixture Constitution\n\n## Core Principles\n\n### I. Deterministic Evidence\n\nFixture evidence remains deterministic.\n",
		} {
			if err := os.WriteFile(filepath.Join(input, name), []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
		}
		bundle = filepath.Join(root, "review-bundle.yaml")
		if err := os.WriteFile(bundle, []byte("review_bundle_version: 1\nsource_base_dir: "+filepath.ToSlash(input)+"\nsources:\n  - {source_ref: spec, artifact_role: spec, file: spec.md}\n  - {source_ref: plan, artifact_role: plan, file: plan.md}\n  - {source_ref: constitution, artifact_role: constitution, file: constitution.md}\n"), 0600); err != nil {
			t.Fatal(err)
		}
		config := filepath.Dir(installUserConfig(t, root, directCatalogYAML(helper, []string{"generalist-primary"})))
		profile := "catalog_version: 4\nprofiles:\n  - profile_id: custom\n    plan_support: {goal_contract: optional, project_guidance: optional}\n    review_chorus:\n      roles:\n        - {role_id: generalist, instruction: Downstream lens., review_instruction: Effective Review lens., ordered_inference_targets: [generalist-primary]}\n      required_roles: [generalist]\n      min_successful_roles: 1\n      automatic_fallback_tolerance: 0\n      max_parallel_calls: 0\n    prompt_refs:\n      persona: {prompt_id: persona-edited}\n      review: {prompt_id: review-edited}\n      review_control_display: {prompt_id: control-edited}\n"
		for name, data := range map[string]string{
			"profiles.yaml":             profile,
			"focuses.yaml":              "catalog_version: 2\nfocuses:\n  - focus_id: custom\n    version: 1\n    review_prompt_ref: {prompt_id: focus-edited}\n    required_artifact_roles: [plan]\n    optional_artifact_roles: []\n",
			"prompts.yaml":              "prompt_catalog_version: 2\nprompts:\n  - {prompt_id: persona-edited, file: prompts/persona-edited.md}\n  - {prompt_id: review-edited, file: prompts/review-edited.md}\n  - {prompt_id: control-edited, file: prompts/control-edited.md}\n  - {prompt_id: focus-edited, file: prompts/focus-edited.md}\n",
			"prompts/persona-edited.md": "Selected persona.\n",
			"prompts/review-edited.md":  "EDITED_REVIEW_PROMPT.\n",
			"prompts/control-edited.md": "EDITED_REVIEW_CONTROL_DISPLAY.\n",
			"prompts/focus-edited.md":   "Selected focus.\n",
		} {
			if err := os.WriteFile(filepath.Join(config, name), []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
		}
		return root, bundle
	}
	sing := func(t *testing.T, bundle string) (string, run.State) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		code := Run(context.Background(), []string{"sing", "--profile", "custom", "--focus", "custom", "--review-bundle", bundle}, &stdout, &stderr)
		if code != 0 {
			t.Fatalf("sing code=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
		}
		var result struct {
			Run string `json:"run"`
		}
		if err := json.Unmarshal(stdout.Bytes(), &result); err != nil || result.Run == "" {
			t.Fatalf("sing result=%s err=%v", stdout.String(), err)
		}
		return result.Run, readState(t, result.Run)
	}
	// recoveryFacts reads the pending shared recovery interaction's exact
	// captured assignment identity for the failed Review call.
	recoveryFacts := func(t *testing.T, path string, state run.State) (store.ContentRef, string) {
		t.Helper()
		if state.Run.Status != "awaiting_input" || state.PendingInteraction == nil {
			t.Fatalf("failed Review member lost its shared recovery boundary: %+v", state.Run)
		}
		reader, _, err := store.OpenReader(path)
		if err != nil {
			t.Fatal(err)
		}
		admitted, err := run.ReadReducedRunLogV2(reader, path)
		if err != nil {
			t.Fatal(err)
		}
		interaction := admitted.State.Interactions[state.PendingInteraction.InteractionRef]
		recovery := interaction.Recovery
		if recovery == nil || len(recovery.Failures) != 1 || recovery.Failures[0].Role != "generalist" {
			t.Fatalf("failed Review member lacks its captured recovery facts: %+v", recovery)
		}
		return recovery.Failures[0].Assignment, reviewFixtureRecoverySchema(t, interaction)
	}
	cue := func(t *testing.T, path string, body map[string]any) run.State {
		t.Helper()
		state := readState(t, path)
		if state.PendingInteraction == nil {
			t.Fatalf("cue lacks its pending interaction")
		}
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(filepath.Dir(path), "answer.yaml")
		answer := fmt.Sprintf("cue_schema: chorus-review.cue-response.v2\ninteraction_ref: %s\nresponse: %s\n", state.PendingInteraction.InteractionRef, encoded)
		if err := os.WriteFile(file, []byte(answer), 0600); err != nil {
			t.Fatal(err)
		}
		var stdout, stderr bytes.Buffer
		if code := Run(context.Background(), []string{"cue", path, "--answer", file}, &stdout, &stderr); code != 0 {
			t.Fatalf("cue code=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
		}
		return readState(t, path)
	}
	// requireCompletionTerminal asserts the ordinary completion contract every
	// resolution path must reach: terminal with the completion record as the
	// terminal's sole evidence, the completion step closed completed with the
	// same record, no approval record, no pending interaction, no started
	// stage beyond Review, and zero approve_review turns anywhere in the log.
	requireCompletionTerminal := func(t *testing.T, path string, branch func(candidate map[string]any) error) {
		t.Helper()
		state := readState(t, path)
		if state.Run.Status != "terminal" || state.Terminal == nil || state.PendingInteraction != nil || state.NextStepRef != nil {
			t.Fatalf("completion journey did not reach its ordinary terminal: %+v", state.Run)
		}
		if state.ReviewControl.CompletedReviewRef == nil || state.ReviewControl.ApprovedReviewRecordRef != nil {
			t.Fatalf("completion journey bound the wrong Review authority: %+v", state.ReviewControl)
		}
		for stepRef, step := range state.Steps {
			if step.StageRef != "review" {
				t.Fatalf("Review-only completion started a later stage: %d stage=%s", stepRef, step.StageRef)
			}
		}
		reader, _, err := store.OpenReader(path)
		if err != nil {
			t.Fatal(err)
		}
		record, err := run.ReadReducedRunLogV2(reader, path)
		if err != nil || record.FirstUnreadable != nil {
			t.Fatal(err)
		}
		for _, entry := range record.Entries {
			if bytes.Contains([]byte(fmt.Sprint(entry.Facts)), []byte("approve_review")) {
				t.Fatalf("completion journey recorded an approval turn: kind=%s facts=%v", entry.Kind, entry.Facts)
			}
		}
		completion := record.State.Steps["review_completion"]
		if completion.Status != "closed" || completion.Outcome != "completed" || completion.Result == nil || *completion.Result != *state.ReviewControl.CompletedReviewRef {
			t.Fatalf("completion journey lacks its closed publication step: %+v", completion)
		}
		terminalBytes, err := reader.ReadBlob(state.Terminal.Content)
		if err != nil {
			t.Fatal(err)
		}
		var terminal struct {
			Disposition  string `json:"disposition"`
			EvidenceRefs []struct {
				ArtifactType string           `json:"artifact_type"`
				Content      store.ContentRef `json:"content"`
			} `json:"evidence_refs"`
		}
		if err = json.Unmarshal(terminalBytes, &terminal); err != nil || terminal.Disposition != "completed" || len(terminal.EvidenceRefs) != 1 || terminal.EvidenceRefs[0].ArtifactType != "chorus-review.review-completion.v1" || terminal.EvidenceRefs[0].Content != *state.ReviewControl.CompletedReviewRef {
			t.Fatalf("Review-only terminal lost its completion evidence: %s (%v)", terminalBytes, err)
		}
		var candidate map[string]any
		for _, output := range record.State.Steps["review"].Outputs {
			if output.ArtifactType == run.ReviewCandidateArtifactV1 {
				raw, err := reader.ReadBlob(output.Content)
				if err != nil {
					t.Fatal(err)
				}
				if json.Unmarshal(raw, &candidate) != nil {
					t.Fatalf("invalid admitted candidate bytes: %s", raw)
				}
			}
		}
		if candidate == nil {
			t.Fatal("completion journey lost its admitted candidate")
		}
		if err := branch(candidate); err != nil {
			t.Fatalf("completion journey candidate differs: %v", err)
		}
	}
	branchSource := func(candidate map[string]any, role string) string {
		for _, raw := range candidate["role_branches"].([]any) {
			branch := raw.(map[string]any)
			if branch["role_id"] == role {
				source, _ := branch["source"].(string)
				return source
			}
		}
		return ""
	}

	t.Run("clean", func(t *testing.T) {
		_, bundle := startCompletionCase(t)
		path, state := sing(t, bundle)
		if state.Run.Status != "terminal" {
			t.Fatalf("clean Review did not complete: %+v", state.Run)
		}
		requireCompletionTerminal(t, path, func(candidate map[string]any) error {
			if source := branchSource(candidate, "generalist"); source != "provider_attempt" {
				return fmt.Errorf("clean generalist source=%s", source)
			}
			return nil
		})
	})

	t.Run("retried", func(t *testing.T) {
		_, bundle := startCompletionCase(t)
		t.Setenv("CHORUS_FIXTURE_MALFORM_TASK", "review")
		path, state := sing(t, bundle)
		assignment, schema := recoveryFacts(t, path, state)
		t.Setenv("CHORUS_FIXTURE_MALFORM_TASK", "")
		state = cue(t, path, map[string]any{"response_schema": schema, "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": assignment, "action": "retry_same_target"}}})
		if state.Run.Status != "terminal" {
			t.Fatalf("retried Review did not complete: %+v", state.Run)
		}
		requireCompletionTerminal(t, path, func(candidate map[string]any) error {
			if source := branchSource(candidate, "generalist"); source != "provider_attempt" {
				return fmt.Errorf("retried generalist source=%s", source)
			}
			return nil
		})
		reader, _, err := store.OpenReader(path)
		if err != nil {
			t.Fatal(err)
		}
		record, err := run.ReadReducedRunLogV2(reader, path)
		if err != nil {
			t.Fatal(err)
		}
		started := 0
		for _, entry := range record.Entries {
			if entry.Kind == "attempt_started" && strings.HasPrefix(fmt.Sprint(entry.Facts["attempt_id"]), "attempt-generalist-") {
				started++
			}
		}
		if started < 2 {
			t.Fatalf("retried Review lost its actual first failed call: started=%d", started)
		}
	})

	t.Run("supplied", func(t *testing.T) {
		_, bundle := startCompletionCase(t)
		t.Setenv("CHORUS_FIXTURE_MALFORM_TASK", "review")
		path, state := sing(t, bundle)
		assignment, schema := recoveryFacts(t, path, state)
		t.Setenv("CHORUS_FIXTURE_MALFORM_TASK", "")
		supplied := []byte(`{"findings":[{"finding_type":"defect","severity":"medium","title":"Supplied","concern":"Supplied concern.","rationale":"Supplied rationale.","evidence":[{"source_ref":"plan","quote":"plan"}],"suggested_action":"Supplied action."}]}`)
		responsePath := filepath.Join(filepath.Dir(path), "supplied.json")
		if err := os.WriteFile(responsePath, supplied, 0600); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(supplied)
		state = cue(t, path, map[string]any{"response_schema": schema, "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": assignment, "action": "operator_supply_response", "response_path": responsePath, "response_sha256": hex.EncodeToString(sum[:]), "preparation": "manual"}}})
		if state.Run.Status != "terminal" {
			t.Fatalf("supplied Review did not complete: %+v", state.Run)
		}
		requireCompletionTerminal(t, path, func(candidate map[string]any) error {
			if source := branchSource(candidate, "generalist"); source != "operator_response" {
				return fmt.Errorf("supplied generalist source=%s", source)
			}
			return nil
		})
	})
}
