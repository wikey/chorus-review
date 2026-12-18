package cli

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/archive"
	"github.com/wikey/chorus-review/internal/deliberate"
	reportpkg "github.com/wikey/chorus-review/internal/report"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
)

// The physical CLI carries explicit Problem input through managed Options
// calls into the chosen solution's Brief and factual report. Independent
// harness expectations cover this fixture's bounded input and alternatives.
func Test051NativeProblemOptionsJourney(t *testing.T) {
	// Per-profile model-call expectations derived from packaging/assets/
	// managed-fixture/profiles.yaml and the current v8 flow: review role counts
	// (aria 1, contrasto 6, ode 8). Framing calls are one Questions call
	// between equal-size ballot and Counsel rosters (1/3/5). Options members
	// are 1/2/3 with generated_only (aria) versus cross_scored evaluation
	// (contrasto and ode). No compiler call contributes to this journey.
	for _, tc := range []struct {
		profile              string
		reviewRoles, framing int
		members              int
		crossScored          bool
		variant              string
	}{
		{"aria-fixture", 1, 3, 1, false, ""},
		{"contrasto-fixture", 6, 7, 2, true, ""},
		{"ode-fixture", 8, 11, 3, true, ""},
		{"aria-fixture", 1, 3, 1, false, "empty-guidance"},
		{"contrasto-fixture", 6, 7, 2, true, "empty-guidance"},
		{"contrasto-fixture", 6, 7, 2, true, "mutation-first"},
		{"ode-fixture", 8, 11, 3, true, "identical-explorations"},
		{"aria-fixture", 1, 3, 1, false, "all-bound"},
		{"aria-fixture", 1, 3, 1, false, "no-build"},
		{"ode-fixture", 8, 11, 3, true, "no-build"},
		{"aria-fixture", 1, 3, 1, false, "stop"},
		{"ode-fixture", 8, 11, 3, true, "stop"},
		{"aria-fixture", 1, 3, 1, false, "uncaptured-retry-stop"},
		{"aria-fixture", 1, 3, 1, false, "candidate-refinement"},
		{"contrasto-fixture", 6, 7, 2, true, "base-selection"},
		{"contrasto-fixture", 6, 7, 2, true, "field-refinement"},
		{"contrasto-fixture", 6, 7, 2, true, "region-replacement"},
	} {
		name := tc.profile
		if tc.variant != "" {
			name += "-" + tc.variant
		}
		t.Run(name, func(t *testing.T) {
			binary := activateInstalledTestBundle(t)
			root := t.TempDir()
			bundle := writeManagedFixtureReviewBundle(t, root)
			// Captured before the deletion below: the journey must run on
			// captured inputs, not the live filesystem.
			seed := map[string][]byte{}
			for _, name := range []string{"spec.md", "plan.md", "constitution.md"} {
				data, err := os.ReadFile(filepath.Join(root, "input", name))
				if err != nil {
					t.Fatal(err)
				}
				seed[name] = data
			}
			configPath := installUserConfig(t, root, directCatalogYAML("/forbidden/external-client", []string{"generalist-primary"}))
			fixtureErrors := 0
			var observeZeroCallAnswer bool
			var observedZeroCall progressBaselineCapture
			command := func(argv ...string) map[string]any {
				t.Helper()
				if observeZeroCallAnswer && argv[0] == "cue" {
					if runtime.GOOS == "linux" {
						observedZeroCall = spawnProgressJourneyCLI(t, binary, argv...)
					} else {
						observedZeroCall, _ = captureBoundaryProgress(t.Context(), argv, true, nil)
					}
					return decodeResult(t, []byte(observedZeroCall.Stdout))
				}
				var out, errors bytes.Buffer
				cmd := exec.CommandContext(context.Background(), binary, argv...)
				cmd.Stdout = &out
				cmd.Stderr = &errors
				if err := cmd.Run(); err != nil {
					if tc.variant == "uncaptured-retry-stop" && strings.Contains(out.String()+errors.String(), "unsupported fixture simulation: Problem selected work shape") {
						fixtureErrors++
						t.Logf("expected real fixture rendering failure %d: %s %s", fixtureErrors, out.String(), errors.String())
						return nil
					}
					t.Fatalf("physical binary %s %v: %v stdout=%s stderr=%s", binary, argv, err, out.String(), errors.String())
				}
				var result map[string]any
				if err := json.Unmarshal(out.Bytes(), &result); err != nil {
					t.Fatal(err)
				}
				return result
			}
			initial := command("sing", "--profile", tc.profile, "--focus", "design-review-fixture", "--review-bundle", bundle, "--catalog", "fixture")
			path, _ := initial["run"].(string)
			if initial["status"] != "awaiting_input" || path == "" {
				t.Fatalf("initial=%v", initial)
			}
			answer := func(name string, response any) map[string]any {
				t.Helper()
				state := readState(t, path)
				if state.PendingInteraction == nil {
					t.Fatalf("%s missing interaction", name)
				}
				encoded, err := json.Marshal(response)
				if err != nil {
					t.Fatal(err)
				}
				file := filepath.Join(root, fmt.Sprintf("%s.yaml", name))
				if err = os.WriteFile(file, []byte(fmt.Sprintf("cue_schema: chorus-review.cue-response.v2\ninteraction_ref: %s\nresponse: %s\n", state.PendingInteraction.InteractionRef, encoded)), 0600); err != nil {
					t.Fatal(err)
				}
				return command("cue", path, "--answer", file)
			}
			// The satisfied Review completes factually and parks the journey at
			// its Framing input; no approval answer exists on the completion
			// basis.
			state := readState(t, path)
			if state.ReviewControl.CompletedReviewRef == nil || state.ReviewControl.ApprovedReviewRecordRef != nil {
				t.Fatalf("review lacks its factual completion: %+v", state.ReviewControl)
			}
			for _, input := range []string{filepath.Join(root, "input"), filepath.Dir(configPath), bundle} {
				if err := os.RemoveAll(input); err != nil {
					t.Fatal(err)
				}
			}
			var authored deliberate.ProblemV1
			var submitted deliberate.ProblemOptionsInputV1
			var questionAnswers []deliberate.SemanticTextAnswer
			var contributionRef, payloadRef store.ContentRef
			refusals := 0
			recoveryIDs, recoveryAssignments := []string{}, []store.ContentRef{}
			verify := func(state run.State) {
				t.Helper()
				if tc.variant == "uncaptured-retry-stop" {
					if fixtureErrors != 2 || len(recoveryIDs) != 2 || recoveryIDs[0] == recoveryIDs[1] || len(recoveryAssignments) != 2 || recoveryAssignments[0] == recoveryAssignments[1] {
						t.Fatalf("native051 uncaptured recovery identities/errors=%v/%v/%d", recoveryIDs, recoveryAssignments, fixtureErrors)
					}
					journey051AssertUncapturedRetry(t, path, state, recoveryAssignments, tc.reviewRoles+tc.framing)
					before, err := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
					if err != nil {
						t.Fatal(err)
					}
					command("sing", "--run", path)
					after, err := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
					if err != nil {
						t.Fatal(err)
					}
					if !bytes.Equal(before, after) {
						t.Fatal("native051 failed recovery Stop changed on reopen")
					}
					return
				}
				if state.PendingInteraction != nil || state.Terminal == nil {
					t.Fatalf("native051 terminal lacks closed report: %+v", state.Run)
				}
				if tc.variant == "all-bound" {
					assertNativeDirectChosenHandoff(t, state, path, authored, tc.reviewRoles+tc.framing)
					return
				}
				reader, _, err := store.OpenReader(path)
				if err != nil {
					t.Fatal(err)
				}
				output := func(stepRef, artifact string) store.ContentRef {
					t.Helper()
					for i := range state.Steps {
						if state.Steps[i].StepRef != stepRef {
							continue
						}
						for _, out := range state.Steps[i].Outputs {
							if out.ArtifactType == artifact {
								return out.Content
							}
						}
					}
					return store.ContentRef{}
				}
				questionnaireRef := output("framing_questions", "chorus-review.semantic-framing-questions.v1")
				presentationRef := output("framing_questions", "chorus-review.semantic-question-presentation.v1")
				packetRef := output("framing_questions", deliberate.SemanticAnswerPacketV1Schema)
				var packet deliberate.SemanticAnswerPacketV1
				if err = json.Unmarshal(journey051Blob(t, reader, packetRef), &packet); err != nil || packet.QuestionnaireRef != questionnaireRef || len(questionAnswers) == 0 || !reflect.DeepEqual(packet.Answers, questionAnswers) {
					t.Fatal("native051 semantic answers or questionnaire identity changed", err)
				}
				for _, step := range state.Steps {
					if step.StepRef == "framing_portfolio" && (step.Inputs[0] != (run.ArtifactRef{ArtifactType: "chorus-review.semantic-question-presentation.v1", Content: presentationRef}) || step.Inputs[1] != (run.ArtifactRef{ArtifactType: deliberate.SemanticAnswerPacketV1Schema, Content: packetRef})) {
						t.Fatal("native051 portfolio lost semantic input types")
					}
				}
				requests := 0
				for i := range state.Steps {
					for _, ref := range state.Steps[i].Inputs {
						if ref.ArtifactType == request.ExecutorRequestSchemaV8 {
							requests++
						}
					}
				}
				for _, retired := range []string{"grouping", "decision_frame", "framing_unit_factor"} {
					if hasNativeStep(state, retired) {
						t.Fatalf("retired stage %s survived the native journey", retired)
					}
				}
				if tc.variant == "stop" || tc.variant == "no-build" {
					want := tc.reviewRoles + tc.framing
					if requests != want || managedFixtureProcessCount(state) != want {
						t.Fatalf("native051 terminal branch called Options: requests/processes=%d/%d want %d", requests, managedFixtureProcessCount(state), want)
					}
					assertManagedFixtureAttempts(t, path)
					for _, step := range []string{"options_generate", "options_evaluate", "option_choice", "implementation_report"} {
						if hasNativeStep(state, step) {
							t.Fatalf("native051 terminal branch started %s", step)
						}
					}
					var terminal struct {
						Disposition string `json:"disposition"`
					}
					if err = json.Unmarshal(journey051Blob(t, reader, state.Terminal.Content), &terminal); err != nil {
						t.Fatal(err)
					}
					wantDisposition := "cancelled"
					frameRef := output("options_input", "chorus-review.options-frame.v2")
					if tc.variant == "no-build" {
						wantDisposition = "completed"
						var frame struct {
							Units []json.RawMessage `json:"units"`
						}
						if err = json.Unmarshal(journey051Blob(t, reader, frameRef), &frame); err != nil || len(frame.Units) != 0 {
							t.Fatalf("native051 no-build frame=%+v err=%v", frame, err)
						}
					} else if frameRef.BlobRef != "" {
						t.Fatal("native051 Stop created a selected frame")
					}
					if terminal.Disposition != wantDisposition {
						t.Fatalf("native051 terminal disposition=%s want %s", terminal.Disposition, wantDisposition)
					}
					before, err := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
					if err != nil {
						t.Fatal(err)
					}
					command("sing", "--run", path)
					after, err := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
					if err != nil {
						t.Fatal(err)
					}
					if !bytes.Equal(before, after) {
						t.Fatal("native051 terminal reopen published extra effects")
					}
					return
				}
				if tc.profile == "ode-fixture" && tc.variant == "" && refusals != 2 {
					t.Fatalf("native051 Choice A refusals=%d want 2", refusals)
				}
				want := tc.reviewRoles + tc.framing + tc.members
				wantEval := 0
				if tc.crossScored {
					want, wantEval = want+tc.members, tc.members
				}
				if requests != want || managedFixtureProcessCount(state) != want {
					t.Fatalf("native051 requests/processes=%d/%d, want %d", requests, managedFixtureProcessCount(state), want)
				}
				assertManagedFixtureAttempts(t, path)
				for _, name := range []string{"options_input", "options_generate", "option_choice", "implementation_report"} {
					if !hasNativeStep(state, name) {
						t.Fatalf("native051 step %s missing", name)
					}
				}
				if !tc.crossScored && hasNativeStep(state, "options_evaluate") {
					t.Fatal("native051 generated_only profile evaluated options")
				}
				// Every Options request carries the exact submitted input
				// beside the original seed bytes and native original records.
				generationMethods := map[store.ContentRef]string{}
				generationPairs := map[store.ContentRef]*deliberate.ProblemDirectionRef{}
				evaluationDistinct := map[store.ContentRef]map[string]string{}
				checkRequests := func(stepRef string, wantCount int) {
					t.Helper()
					idx := slices.IndexFunc(state.Steps, func(s run.StepState) bool { return s.StepRef == stepRef })
					if idx < 0 {
						if wantCount != 0 {
							t.Fatalf("native051 step %s missing", stepRef)
						}
						return
					}
					step := &state.Steps[idx]
					seen, tilts := 0, map[string]bool{}
					for _, artifact := range step.Inputs {
						if artifact.ArtifactType != request.ExecutorRequestSchemaV8 {
							continue
						}
						envelope, e := request.DecodeCapturedExecutorRequestV8(journey051Blob(t, reader, artifact.Content))
						if e != nil {
							t.Fatal(e)
						}
						matched := false
						for _, part := range envelope.RequestSuffixParts {
							if !strings.HasPrefix(part.PartRef, "options-task:") {
								continue
							}
							var task struct {
								UnitRef           string                           `json:"unit_ref"`
								Content           deliberate.ProblemOptionsInputV1 `json:"content"`
								MaximumCandidates int                              `json:"maximum_candidates"`
								AssignedTilt      *deliberate.ProblemDirectionRef  `json:"assigned_tilt"`
								Criteria          []string                         `json:"criteria"`
								Peers             []struct {
									CandidateRef string                      `json:"candidate_ref"`
									Content      deliberate.OptionSolutionV3 `json:"content"`
								} `json:"peer_candidates"`
							}
							if e = json.Unmarshal(part.Content, &task); e != nil {
								t.Fatalf("native051 %s task is not submitted input: %v %s", stepRef, e, part.Content)
							}
							matched = true
							if task.UnitRef != submitted.Problem.ProblemRef || !reflect.DeepEqual(task.Content, submitted) {
								t.Fatalf("native051 %s request differs from submitted input: %s", stepRef, part.Content)
							}
							if stepRef == "options_generate" {
								if task.MaximumCandidates != 2 || task.Criteria != nil {
									t.Fatalf("native051 generation posture changed: %+v", task)
								}
								generationMethods[artifact.Content] = "Repeat-run evidence comparison with fixed expectations"
								for _, guidance := range submitted.Guidance {
									if guidance.Use == "exploration" {
										generationMethods[artifact.Content] = journey051MethodForMeaning(t, guidance.Text)
										break
									}
								}
								generationPairs[artifact.Content] = task.AssignedTilt
								if tc.profile == "ode-fixture" {
									if task.AssignedTilt == nil || task.AssignedTilt.ProblemRef != task.UnitRef || tilts[task.AssignedTilt.GuidanceRef] || !slices.ContainsFunc(submitted.Guidance, func(g deliberate.ProblemGuidanceSelection) bool {
										return g.Use == "exploration" && g.GuidanceRef == task.AssignedTilt.GuidanceRef
									}) {
										t.Fatalf("native051 assigned pair is not a distinct exploration ref: %+v", task.AssignedTilt)
									}
									tilts[task.AssignedTilt.GuidanceRef] = true
									for _, guidance := range submitted.Guidance {
										if guidance.GuidanceRef == task.AssignedTilt.GuidanceRef {
											generationMethods[artifact.Content] = journey051MethodForMeaning(t, guidance.Text)
										}
									}
								} else if task.AssignedTilt != nil {
									t.Fatalf("native051 general generation carries an assigned pair: %+v", task.AssignedTilt)
								}
							} else {
								if task.AssignedTilt != nil || !slices.Equal(task.Criteria, request.OptionsEvaluationCriteriaV8()) || len(task.Peers) != 2*(tc.members-1) {
									t.Fatalf("native051 evaluation posture changed: %+v", task)
								}
								counts := map[string]int{}
								for _, peer := range task.Peers {
									journey051AssertHarness(t, peer.Content)
									counts[peer.Content.Title]++
								}
								expected := map[string]string{}
								for _, peer := range task.Peers {
									expected[peer.CandidateRef] = "yes"
									if counts[peer.Content.Title] > 1 {
										expected[peer.CandidateRef] = "no"
									}
								}
								evaluationDistinct[artifact.Content] = expected
							}
						}
						if !matched {
							t.Fatalf("native051 %s request lacks its options-task part", stepRef)
						}
						seeded, original := map[string]bool{}, false
						for _, source := range envelope.Sources {
							for name, data := range seed {
								seeded[name] = seeded[name] || bytes.Equal(source.Content, data)
							}
							if source.ArtifactRole == "chorus-review.single-framing-recommendation.v2" || source.ArtifactRole == "chorus-review.counsel-wave.v1" {
								original = true
							}
						}
						for name := range seed {
							if !seeded[name] {
								t.Fatalf("native051 %s request lacks exact captured seed bytes for %s", stepRef, name)
							}
						}
						if !original {
							t.Fatalf("native051 %s request lacks its native original record", stepRef)
						}
						seen++
					}
					if seen != wantCount {
						t.Fatalf("native051 %s requests=%d, want %d", stepRef, seen, wantCount)
					}
					if tc.profile == "ode-fixture" && stepRef == "options_generate" && len(tilts) != wantCount {
						t.Fatalf("native051 assigned exploration pairs=%d, want %d", len(tilts), wantCount)
					}
				}
				checkRequests("options_generate", tc.members)
				checkRequests("options_evaluate", wantEval)
				generated, evaluated := 0, 0
				for _, step := range state.Steps {
					for _, artifact := range step.Outputs {
						if artifact.ArtifactType != "chorus-review.options-generation-result.v2" && artifact.ArtifactType != "chorus-review.options-evaluation-result.v2" {
							continue
						}
						var result struct {
							RequestRef       store.ContentRef `json:"request_ref"`
							SelectedValueRef store.ContentRef `json:"selected_value_ref"`
						}
						if err = json.Unmarshal(journey051Blob(t, reader, artifact.Content), &result); err != nil {
							t.Fatal(err)
						}
						if artifact.ArtifactType == "chorus-review.options-generation-result.v2" {
							generated++
							var response struct {
								Candidates []struct {
									deliberate.OptionSolutionV3
									Emphasis map[string]*string `json:"emphasis"`
								} `json:"candidates"`
							}
							if err = json.Unmarshal(journey051Blob(t, reader, result.SelectedValueRef), &response); err != nil {
								t.Fatal(err)
							}
							if len(response.Candidates) != 2 || response.Candidates[0].Title != generationMethods[result.RequestRef] {
								t.Fatalf("native051 actual generated method did not follow its selected exploration: %+v", response)
							}
							if response.Candidates[0].Title == response.Candidates[1].Title {
								t.Fatal("native051 free method duplicates directed method")
							}
							for i, candidate := range response.Candidates {
								journey051AssertHarness(t, candidate.OptionSolutionV3)
								pair := generationPairs[result.RequestRef]
								if i == 0 && pair != nil {
									if candidate.Emphasis["problem_ref"] == nil || candidate.Emphasis["guidance_ref"] == nil || *candidate.Emphasis["problem_ref"] != pair.ProblemRef || *candidate.Emphasis["guidance_ref"] != pair.GuidanceRef {
										t.Fatalf("native051 directed emphasis differs: %v", candidate.Emphasis)
									}
								} else if candidate.Emphasis["problem_ref"] != nil || candidate.Emphasis["guidance_ref"] != nil {
									t.Fatal("native051 free/general candidate gained emphasis")
								}
							}
						} else {
							evaluated++
							var response struct {
								Evaluations []struct {
									CandidateRef    string            `json:"candidate_ref"`
									Classifications map[string]string `json:"classifications"`
								} `json:"evaluations"`
							}
							if err = json.Unmarshal(journey051Blob(t, reader, result.SelectedValueRef), &response); err != nil {
								t.Fatal(err)
							}
							expected := evaluationDistinct[result.RequestRef]
							if len(response.Evaluations) != len(expected) || len(expected) != 2*(tc.members-1) {
								t.Fatal("native051 evaluation lost peer grid")
							}
							for _, judgment := range response.Evaluations {
								for key, want := range map[string]string{"not_supported_by_selected_unit_content": "no", "addresses_selected_unit_concern_and_work": "yes", "plan_specific_implementation_path": "yes", "respects_operator_alignment": "yes", "verification_can_prove_closure": "yes", "residual_risk_is_post_resolution": "yes", "materially_distinct_from_peer_options": expected[judgment.CandidateRef]} {
									if judgment.Classifications[key] != want || want == "" {
										t.Fatalf("native051 %s %s=%q want %q", judgment.CandidateRef, key, judgment.Classifications[key], want)
									}
								}
							}
						}
					}
				}
				if generated != tc.members || evaluated != wantEval {
					t.Fatalf("native051 result grid=%d/%d want %d/%d", generated, evaluated, tc.members, wantEval)
				}
				// The published Options frame roots the whole submitted
				// input; the Brief carries it beside the choice.
				frameRef := output("options_input", "chorus-review.options-frame.v2")
				inputRef := output("options_input", "chorus-review.problem-options-input.v1")
				briefRef := output("option_choice", deliberate.ImplementationBriefV4)
				if frameRef.BlobRef == "" || inputRef.BlobRef == "" || briefRef.BlobRef == "" {
					t.Fatalf("native051 frame/input/brief publications missing: frame=%v input=%v brief=%v", frameRef, inputRef, briefRef)
				}
				var frame struct {
					Units []struct {
						UnitRef    string           `json:"unit_ref"`
						ContentRef store.ContentRef `json:"content_ref"`
					} `json:"units"`
				}
				if json.Unmarshal(journey051Blob(t, reader, frameRef), &frame) != nil || len(frame.Units) != 1 || frame.Units[0].UnitRef != submitted.Problem.ProblemRef || frame.Units[0].ContentRef != inputRef {
					t.Fatalf("native051 frame does not root the submitted input: %v", frameRef)
				}
				var brief deliberate.ImplementationBriefV4Wire
				if json.Unmarshal(journey051Blob(t, reader, briefRef), &brief) != nil || brief.Schema != deliberate.ImplementationBriefV4 || len(brief.Units) != 1 || brief.Units[0].UnitRef != submitted.Problem.ProblemRef || !reflect.DeepEqual(brief.Units[0].WorkFrame, submitted) {
					t.Fatal("native051 brief work_frame differs from submitted input")
				}
				journey051AssertHarness(t, brief.Units[0].Solution)
				// Terminal unresolved report with factual not-implemented rows.
				terminalRaw := journey051Blob(t, reader, state.Terminal.Content)
				var terminal struct {
					Disposition  string            `json:"disposition"`
					EvidenceRefs []run.ArtifactRef `json:"evidence_refs"`
				}
				if json.Unmarshal(terminalRaw, &terminal) != nil || terminal.Disposition != "unresolved" {
					t.Fatalf("native051 terminal misstates the report: %s", terminalRaw)
				}
				var reportRef store.ContentRef
				for _, ref := range terminal.EvidenceRefs {
					if ref.ArtifactType == deliberate.ImplementationReportV2 {
						reportRef = ref.Content
					}
				}
				if reportRef.BlobRef == "" {
					t.Fatalf("native051 terminal lacks the typed factual report: %s", terminalRaw)
				}
				reportRaw := journey051Blob(t, reader, reportRef)
				var report deliberate.ImplementationReportV2Wire
				if json.Unmarshal(reportRaw, &report) != nil || report.TerminalDisposition != "unresolved" || len(report.AcceptedRiskRefs) != 0 || report.ImplementationBriefRef != briefRef {
					t.Fatalf("native051 factual report misstates the selected brief: %s", reportRaw)
				}
				if len(report.Report.Obligations) != len(brief.Obligations) || len(report.Report.OriginalRisks) != len(brief.Risks) || len(report.Report.NewRisks) != 0 {
					t.Fatalf("native051 report rows differ from the brief: %+v", report.Report)
				}
				for i, row := range report.Report.Obligations {
					if row.ObligationRef != brief.Obligations[i].Ref || row.Kind != brief.Obligations[i].Kind || row.Evidence.EvidenceUnavailableReason == nil || row.Kind == "implementation" && row.Outcome != "not_implemented" || row.Kind != "implementation" && row.Performance != "not_performed" {
						t.Fatalf("native051 factual obligation %d differs from the brief: %+v", i, row)
					}
				}
				for i, row := range report.Report.OriginalRisks {
					if row.RiskRef != brief.Risks[i].Ref || row.Exposure != "remaining" || row.Evidence.EvidenceUnavailableReason == nil {
						t.Fatalf("native051 factual risk %d differs from the brief: %+v", i, row)
					}
				}
				// The live renderer and archive-backed renderer expose the same
				// selected input and original contribution/payload evidence.
				assertProvenance := func(text []byte) {
					t.Helper()
					for _, ref := range []store.ContentRef{inputRef, contributionRef, payloadRef, questionnaireRef, presentationRef, packetRef} {
						digest := strings.TrimPrefix(ref.BlobRef, "sha256:")
						if len(digest) != 64 || !bytes.Contains(text, []byte("blobs/sha256/"+digest[:2]+"/"+digest[2:])) {
							t.Fatalf("native051 report lacks evidence link for %s", ref.BlobRef)
						}
					}
					semantic := []string{submitted.Problem.ProblemRef, submitted.Exclusions[0].ExclusionRef, submitted.Exclusions[0].CounselRefs[0].ItemRef}
					for _, guidance := range submitted.Guidance {
						semantic = append(semantic, guidance.GuidanceRef)
						for _, origin := range guidance.CounselRefs {
							semantic = append(semantic, origin.ItemRef)
						}
					}
					for _, ref := range semantic {
						if !bytes.Contains(text, []byte(ref)) {
							t.Fatalf("native051 report lacks semantic provenance %s", ref)
						}
					}
				}
				assertProvenance(readReport(t, filepath.Join(path, "report.md")))
				archived := filepath.Join(root, "native051.chorus")
				command("archive", path, "--output", archived)
				image, err := archive.Open(archived)
				if err != nil || !reflect.DeepEqual(state, image.AdmittedRunState()) {
					t.Fatalf("native051 archive differs from logged live state: %v", err)
				}
				if observed := command("listen", "--format", "json", archived); observed["status"] != "terminal" {
					t.Fatalf("native051 archived listen=%v", observed)
				}
				archiveSnapshot := journey051ArchiveSnapshot(t, image)
				archivedReport, err := reportpkg.Render(archiveSnapshot)
				if err != nil {
					t.Fatal(err)
				}
				assertProvenance(archivedReport)
				if tc.profile == "contrasto-fixture" && tc.variant == "" {
					t.Run("portfolio_to_Options_cuts", func(t *testing.T) {
						journey051PortfolioCuts(t, path)
					})
				}
				// A genuine missing byte file in this test-owned live run is
				// attributed to its report consumer. The completed archive remains
				// independently readable and keeps the original payload bytes.
				payloadPath, err := reader.BlobPath(payloadRef)
				if err != nil {
					t.Fatal(err)
				}
				if err = os.Remove(payloadPath); err != nil {
					t.Fatal(err)
				}
				missingReport, err := renderReport(store.ReportInput{RunDir: path, Blobs: reader})
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Contains(missingReport, []byte(payloadRef.BlobRef)) || !bytes.Contains(missingReport, []byte("Section `\"9\"` has referenced evidence whose exact bytes are unavailable.")) || !bytes.Contains(missingReport, []byte("Section `\"6\"` has referenced evidence whose exact bytes are unavailable.")) {
					t.Fatal("native051 missing original payload lost Framing/implementation-section attribution")
				}
				archivedReport, err = reportpkg.Render(archiveSnapshot)
				if err != nil {
					t.Fatal(err)
				}
				assertProvenance(archivedReport)
				if _, err = image.ReadBlob(payloadRef); err != nil {
					t.Fatal(err)
				}
			}
			for i := 0; i < 36; i++ {
				state = readState(t, path)
				if state.PendingInteraction == nil && state.Run.Status != "terminal" {
					command("sing", "--run", path)
					state = readState(t, path)
				}
				if state.Run.Status == "terminal" {
					t.Logf("native051 terminal after %d traversals", i)
					verify(state)
					return
				}
				if state.PendingInteraction == nil {
					t.Logf("native051 traversal %d status=%s next=%v", i, state.Run.Status, state.NextStepRef)
					continue
				}
				reader, _, err := store.OpenReader(path)
				if err != nil {
					t.Fatal(err)
				}
				raw := journey051Blob(t, reader, state.PendingInteraction.Brief)
				var brief map[string]json.RawMessage
				if json.Unmarshal(raw, &brief) != nil {
					t.Fatalf("native051 brief is unreadable: %s", raw)
				}
				var family string
				if json.Unmarshal(brief["family"], &family) != nil {
					var label struct {
						Type string `json:"type"`
					}
					if json.Unmarshal(brief["label"], &label) != nil || label.Type != "assignment_recovery" {
						t.Fatalf("native051 brief lacks family: %s", raw)
					}
					family = label.Type
				}
				switch family {
				case "assignment_recovery":
					if tc.variant != "uncaptured-retry-stop" {
						t.Fatalf("unexpected native051 recovery: %s", raw)
					}
					var facts struct {
						Unresolved []struct {
							AssignmentRef store.ContentRef   `json:"assignment_ref"`
							Attempts      []store.ContentRef `json:"source_attempt_refs"`
							Actions       []string           `json:"available_actions"`
						} `json:"unresolved_assignment_facts"`
						Stop bool `json:"stop_available"`
					}
					if json.Unmarshal(brief["facts"], &facts) != nil || len(facts.Unresolved) != 1 || !facts.Stop {
						t.Fatalf("native051 uncaptured recovery facts=%s", raw)
					}
					failure := facts.Unresolved[0]
					if len(failure.Attempts) != 0 || !slices.Contains(failure.Actions, "retry_same_target") || slices.Contains(failure.Actions, "operator_supply_response") {
						t.Fatalf("native051 uncaptured failure advertised unsupported supply: %+v", failure)
					}
					recoveryIDs = append(recoveryIDs, state.PendingInteraction.InteractionRef)
					recoveryAssignments = append(recoveryAssignments, failure.AssignmentRef)
					if len(recoveryIDs) == 1 {
						answer(fmt.Sprintf("native051-retry-%02d", i), map[string]any{"response_schema": "chorus-review.assignment-recovery-response.v1", "action": "resolve_assignments", "assignment_actions": []any{map[string]any{"assignment_ref": failure.AssignmentRef, "action": "retry_same_target"}}})
					} else if len(recoveryIDs) == 2 {
						answer(fmt.Sprintf("native051-stop-%02d", i), map[string]any{"response_schema": "chorus-review.assignment-recovery-response.v1", "action": "stop"})
						verify(readState(t, path))
						return
					} else {
						t.Fatal("native051 unexpected third recovery")
					}

				case "framing_input", "framing_questions":
					var facts map[string]json.RawMessage
					if json.Unmarshal(brief["facts"], &facts) != nil {
						t.Fatalf("native051 %s brief lacks facts: %s", family, raw)
					}
					var body map[string]any
					if family == "framing_input" {
						body = map[string]any{"response_schema": "chorus-review.framing-input-response.v2", "action": "use_presented", "presented_input_ref": facts["presented_input_ref"]}
					} else {
						var presented []string
						if err = json.Unmarshal(facts["presented_question_refs"], &presented); err != nil || len(presented) == 0 {
							t.Fatal("native051 missing presented questions", err)
						}
						for _, ref := range presented {
							questionAnswers = append(questionAnswers, deliberate.SemanticTextAnswer{QuestionRef: ref, Text: "Require repeatability and a separately fixed correctness oracle for this correction."})
						}
						body = map[string]any{"response_schema": deliberate.FramingTextAnswersV1Schema, "action": "continue", "questionnaire_ref": facts["questionnaire_ref"], "answers": questionAnswers}
					}
					answer(fmt.Sprintf("native051-%02d", i), body)
				case "framing_portfolio":
					authored = journey051AuthoredProblem(journey051SelectedFindings(t, reader, state))
					portfolio := deliberate.ProblemPortfolioV1{Strategy: journey051Strategy, ProblemCountRationale: journey051CountBasis, Problems: []deliberate.ProblemV1{authored}}
					body := map[string]any{"response_schema": "chorus-review.problem-portfolio-response.v1", "facts_ref": brief["origin_root"], "action": "authorize_complete_portfolio", "portfolio": portfolio, "preparation": "manual"}
					if tc.variant == "field-refinement" || tc.variant == "region-replacement" {
						var view struct {
							Contributions []struct {
								ContributionRef store.ContentRef                     `json:"contribution_ref"`
								Candidate       deliberate.ProblemPortfolioCandidate `json:"candidate"`
							} `json:"contributions"`
						}
						if e := json.Unmarshal(raw, &view); e != nil || len(view.Contributions) == 0 || len(view.Contributions[0].Candidate.Problems) != 1 {
							t.Fatalf("native051 refinement needs original singleton candidate: %v %s", e, raw)
						}
						original := view.Contributions[0]
						delete(body, "portfolio")
						body["action"], body["base_ref"] = "authorize_base_refinement", original.ContributionRef
						body["portfolio_patch"] = map[string]string{"strategy": journey051Strategy, "problem_count_rationale": journey051CountBasis}
						if tc.variant == "field-refinement" {
							authored.ProblemRef = original.Candidate.Problems[0].ProblemRef
							interim := authored
							interim.Purpose = "The presented plan needs a deterministic evidence check."
							body["problem_patches"] = []deliberate.ProblemPatch{journey051CompletePatch(interim)}
						} else {
							body["replacements"] = []deliberate.ProblemRegionReplacement{{BaseProblemRefs: []string{original.Candidate.Problems[0].ProblemRef}, Problems: []deliberate.ProblemReplacement{{Problem: &authored}}}}
						}
					}
					answer(fmt.Sprintf("native051-%02d", i), body)
				case "options_input":
					if tc.variant == "all-bound" {
						wire, err := exec.CommandContext(t.Context(), binary, "listen", "--format", "human", path).CombinedOutput()
						if err != nil || !bytes.Contains(wire, []byte("Submitting a chosen answer settles that Problem")) || !bytes.Contains(wire, []byte("publishes the implementation brief")) {
							t.Fatalf("bundled operator display omitted a notice: %s %v", wire, err)
						}
						chosen := deliberate.ChosenProblemAnswerV2{Problem: authored, Solution: deliberate.OptionSolutionV3{Title: "Verify the selected plan correction", Approach: "Check the observed result against an independently fixed expectation.", ImplementationCommitments: []string{"Record the independently fixed result before running the fixture."}, VerificationExpectations: []string{"Compare the result with the fixed expectation."}, Tradeoffs: []string{}, ResidualRisks: []string{}, SourceRefs: []string{"selected-problem", "original-counsel-1"}}}
						observeZeroCallAnswer = true
						answer(fmt.Sprintf("native051-%02d", i), map[string]any{"response_schema": deliberate.ProblemOptionsInputResponseV2Schema, "framing_output_ref": brief["framing_output_ref"], "action": "authorize_selected_refinement", "base_ref": brief["presented_work_ref"], "inputs": []any{}, "chosen_answers": []deliberate.ChosenProblemAnswerV2{chosen}})
						observeZeroCallAnswer = false
						assertWaitingProgressWire(t, observedZeroCall, path, "cue")
						if observedZeroCall.Stderr != "Options input recorded · 1 Problem bound by your answer\nPlanning brief ready\nWaiting for your decision · Implementation Report\n" {
							t.Fatalf("all-bound path must show only its admitted handoff: %q", observedZeroCall.Stderr)
						}
						continue
					}
					if tc.variant == "stop" {
						answer(fmt.Sprintf("native051-%02d", i), map[string]any{"response_schema": "chorus-review.problem-options-input-response.v2", "framing_output_ref": brief["framing_output_ref"], "action": "stop"})
						continue
					}
					// Every profile reaches the authored portfolio here. Each
					// variant supplies explicit work operations and guidance.
					problem := authored
					if problem.ProblemRef == "" {
						problem = journey051AuthoredProblem(journey051SelectedFindings(t, reader, state))
					}
					if tc.variant == "region-replacement" {
						problem.ProblemRef = "replacement-fixture-problem"
					}
					if tc.variant == "uncaptured-retry-stop" {
						instructions := *problem.Instructions + " These same obligations remain binding."
						problem.Instructions = &instructions
					}
					portfolio := deliberate.ProblemPortfolioV1{Strategy: journey051Strategy, ProblemCountRationale: journey051CountBasis, Problems: []deliberate.ProblemV1{problem}}
					if tc.variant == "no-build" {
						problem.Disposition, problem.DispositionRationale, problem.Instructions = "defer", "The operator defers this test-owned harness implementation.", nil
						portfolio.Problems = []deliberate.ProblemV1{problem}
						portfolio.Strategy, portfolio.ProblemCountRationale = "Retain the evidence goal and defer its harness implementation.", "One deferred Problem retains the selected findings."
						observeZeroCallAnswer = true
						returned := answer(fmt.Sprintf("native051-%02d", i), map[string]any{"response_schema": "chorus-review.problem-options-input-response.v2", "framing_output_ref": brief["framing_output_ref"], "action": "authorize_complete_options_input", "portfolio": portfolio, "inputs": []any{}, "preparation": "manual"})
						observeZeroCallAnswer = false
						validateCLIJSON(t, "../../schemas/command-result-v2.schema.json", []byte(observedZeroCall.Stdout))
						if observedZeroCall.Exit != 0 || !strings.HasSuffix(observedZeroCall.Stdout, "}\n") || returned["pending_interaction"] != nil || returned["status"] != "terminal" || observedZeroCall.Stderr != "No build work selected · run complete\n" {
							t.Fatalf("no-build path must not depict an Options wave or Report wait: %+v", observedZeroCall)
						}
						continue
					}
					submitted = deliberate.ProblemOptionsInputV1{Problem: problem, Guidance: journey051Guidance(problem.ProblemRef), Exclusions: journey051Exclusions(problem.ProblemRef)}
					var presented struct {
						Contributions []struct {
							ContributionRef store.ContentRef `json:"contribution_ref"`
							PayloadRef      store.ContentRef `json:"payload_ref"`
							Candidate       struct {
								Problems []struct {
									ProblemRef string `json:"problem_ref"`
								} `json:"problems"`
							} `json:"candidate"`
						} `json:"contributions"`
					}
					if err = json.Unmarshal(raw, &presented); err != nil || len(presented.Contributions) == 0 || len(presented.Contributions[0].Candidate.Problems) == 0 {
						t.Fatalf("native051 lacks presented contribution: %v %s", err, raw)
					}
					original := presented.Contributions[0]
					if tc.variant == "candidate-refinement" {
						problem.ProblemRef = original.Candidate.Problems[0].ProblemRef
						portfolio.Problems[0] = problem
						submitted = deliberate.ProblemOptionsInputV1{Problem: problem, Guidance: journey051Guidance(problem.ProblemRef), Exclusions: journey051Exclusions(problem.ProblemRef)}
					}
					contributionRef, payloadRef = original.ContributionRef, original.PayloadRef
					pair := deliberate.CounselItemRef{ContributionRef: contributionRef, ItemRef: original.Candidate.Problems[0].ProblemRef}
					submitted.Guidance[1].CounselRefs = []deliberate.CounselItemRef{pair}
					submitted.Exclusions[0].CounselRefs = []deliberate.CounselItemRef{pair}
					switch tc.variant {
					case "empty-guidance":
						submitted.Guidance = []deliberate.ProblemGuidanceSelection{}
					case "mutation-first":
						submitted.Guidance = []deliberate.ProblemGuidanceSelection{submitted.Guidance[0], submitted.Guidance[3]}
					case "identical-explorations":
						for g := 2; g < len(submitted.Guidance); g++ {
							submitted.Guidance[g].Text = submitted.Guidance[1].Text
							submitted.Guidance[g].Qualifications = slices.Clone(submitted.Guidance[1].Qualifications)
						}
					}
					response := func(input deliberate.ProblemOptionsInputV1) map[string]any {
						body := map[string]any{"response_schema": "chorus-review.problem-options-input-response.v2", "framing_output_ref": brief["framing_output_ref"], "action": "authorize_complete_options_input", "portfolio": portfolio, "inputs": []deliberate.ProblemOptionsInputV1{input}, "preparation": "manual"}
						switch tc.variant {
						case "candidate-refinement":
							delete(body, "portfolio")
							body["action"], body["base_ref"] = "authorize_selected_refinement", original.ContributionRef
							body["portfolio_patch"] = map[string]string{"strategy": journey051Strategy, "problem_count_rationale": journey051CountBasis}
							body["problem_patches"] = []deliberate.ProblemPatch{journey051CompletePatch(problem)}
						case "base-selection", "field-refinement", "region-replacement":
							var baseRef store.ContentRef
							var base deliberate.ProblemPortfolioV1
							if e := json.Unmarshal(brief["presented_work_ref"], &baseRef); e != nil {
								t.Fatal(e)
							}
							if e := json.Unmarshal(journey051Blob(t, reader, baseRef), &base); e != nil {
								t.Fatal(e)
							}
							want := authored
							if tc.variant == "field-refinement" {
								want.Purpose = "The presented plan needs a deterministic evidence check."
							}
							if !reflect.DeepEqual(base, deliberate.ProblemPortfolioV1{Strategy: journey051Strategy, ProblemCountRationale: journey051CountBasis, Problems: []deliberate.ProblemV1{want}}) {
								t.Fatalf("native051 wrong admitted refinement base: %+v", base)
							}
							delete(body, "portfolio")
							body["action"], body["base_ref"] = "authorize_selected_refinement", baseRef
							if tc.variant == "field-refinement" {
								if want.Purpose == problem.Purpose {
									t.Fatal("native051 refinement must change purpose")
								}
								body["problem_patches"] = []deliberate.ProblemPatch{{ProblemRef: problem.ProblemRef, Purpose: &problem.Purpose}}
							} else if tc.variant == "region-replacement" {
								if authored.ProblemRef == problem.ProblemRef {
									t.Fatal("native051 region must change identity")
								}
								body["replacements"] = []deliberate.ProblemRegionReplacement{{BaseProblemRefs: []string{authored.ProblemRef}, Problems: []deliberate.ProblemReplacement{{Problem: &problem}}}}
							}
						}
						return body
					}
					if tc.profile == "ode-fixture" && tc.variant == "" {
						for _, explorationCount := range []int{2, 0} {
							scarce := submitted
							scarce.Guidance = slices.Clone(submitted.Guidance[:1+explorationCount])
							before, e := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
							if e != nil {
								t.Fatal(e)
							}
							beforeState := readState(t, path)
							wire, e := json.Marshal(response(scarce))
							if e != nil {
								t.Fatal(e)
							}
							file := filepath.Join(root, fmt.Sprintf("scarce-%d.yaml", explorationCount))
							if e = os.WriteFile(file, []byte(fmt.Sprintf("cue_schema: chorus-review.cue-response.v2\ninteraction_ref: %s\nresponse: %s\n", beforeState.PendingInteraction.InteractionRef, wire)), 0600); e != nil {
								t.Fatal(e)
							}
							result, e := exec.CommandContext(context.Background(), binary, "cue", path, "--answer", file).CombinedOutput()
							if e == nil || !bytes.Contains(result, []byte("assigned Options lacks enough distinct supplied exploration references")) {
								t.Fatalf("native051 scarcity was not refused at admission: err=%v output=%s", e, result)
							}
							after, e := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
							if e != nil {
								t.Fatal(e)
							}
							afterState := readState(t, path)
							if !bytes.Equal(before, after) || !reflect.DeepEqual(beforeState.PendingInteraction, afterState.PendingInteraction) || beforeState.Run.Revision != afterState.Run.Revision || managedFixtureProcessCount(beforeState) != managedFixtureProcessCount(afterState) {
								t.Fatal("native051 refused scarcity changed answer/log/dispatch boundary")
							}
							refusals++
						}
					}
					answer(fmt.Sprintf("native051-%02d", i), response(submitted))
				case "option_choice":
					var choice struct {
						OptionsFrameRef json.RawMessage `json:"options_frame_ref"`
						Units           []struct {
							UnitRef string `json:"unit_ref"`
							Offers  []struct {
								CandidateRef string `json:"candidate_ref"`
							} `json:"offers"`
						} `json:"units"`
					}
					if json.Unmarshal(raw, &choice) != nil || len(choice.Units) == 0 {
						t.Fatalf("native051 choice units %s", raw)
					}
					selections := []any{}
					for _, unit := range choice.Units {
						if len(unit.Offers) == 0 {
							t.Fatalf("native051 choice offers %s", raw)
						}
						selections = append(selections, map[string]any{"unit_ref": unit.UnitRef, "candidate_ref": unit.Offers[0].CandidateRef})
					}
					answer(fmt.Sprintf("native051-%02d", i), map[string]any{"response_schema": "chorus-review.option-choice-response.v3", "action": "select", "options_frame_ref": choice.OptionsFrameRef, "selections": selections})
				case "implementation_report":
					answer(fmt.Sprintf("native051-%02d", i), journey051UnresolvedReportAnswer(t, raw))
				default:
					// Unexpected recovery fails with the actual brief bytes.
					t.Fatalf("unexpected native051 interaction family=%q step=%v brief=%s", family, state.NextStepRef, raw)
				}
			}
			t.Fatal("native051 journey exceeded 36 traversal steps")
		})
	}
}

func assertNativeDirectChosenHandoff(t *testing.T, state run.State, path string, problem deliberate.ProblemV1, wantCalls int) {
	t.Helper()
	if managedFixtureProcessCount(state) != wantCalls || hasNativeStep(state, "options_generate") || hasNativeStep(state, "options_evaluate") || hasNativeStep(state, "option_choice") {
		t.Fatalf("all-bound fixture entered Options call work: %+v", state.AssignmentExecution)
	}
	reader, _, err := store.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	log, err := run.ReadReducedRunLogV2(reader, path)
	if err != nil || log.FirstUnreadable != nil || log.State.CapturedGraphIdentity != run.RunChosenAnswersGraphIdentityV1 {
		t.Fatalf("all-bound fixture lacked the admitted new graph: %v", err)
	}
	publisher, report := log.State.Steps["options_input"], log.State.Steps["implementation_report"]
	if publisher.Outcome != "brief_ready" || len(publisher.Outputs) != 4 || len(report.Inputs) != 2 || report.Inputs[0] != publisher.Outputs[3] || publisher.Outputs[3].ArtifactType != deliberate.ImplementationBriefV4 || report.Outcome != "completed" {
		t.Fatalf("bundled direct handoff has wrong outcomes, publisher, or attachment: %+v %+v", publisher, report)
	}
	var brief deliberate.ImplementationBriefV4Wire
	if err := json.Unmarshal(journey051Blob(t, reader, publisher.Outputs[3].Content), &brief); err != nil || len(brief.Units) != 1 || brief.ChoiceAnswerRef != nil || brief.Authority.Authorizes == "" || brief.Units[0].Origin.Kind != "chosen" || !reflect.DeepEqual(brief.Units[0].WorkFrame.Problem, problem) {
		t.Fatalf("bundled direct brief lost the chosen Problem or authority: %+v %v", brief, err)
	}
}

func journey051UnresolvedReportAnswer(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var report struct {
		ImplementationBriefRef json.RawMessage `json:"implementation_brief_ref"`
		Obligations            []struct {
			ObligationRef string `json:"obligation_ref"`
			Kind          string `json:"kind"`
		} `json:"obligations"`
		Risks []struct {
			RiskRef string `json:"risk_ref"`
		} `json:"risks"`
	}
	if json.Unmarshal(raw, &report) != nil {
		t.Fatalf("native051 implementation_report brief is unreadable: %s", raw)
	}
	gap := map[string]any{"evidence_unavailable_reason": "Offline fixture has no implementation evidence."}
	obligations := []any{}
	for _, ob := range report.Obligations {
		row := map[string]any{"obligation_ref": ob.ObligationRef, "kind": ob.Kind, "summary": "Work remains open in this fixture.", "evidence": gap}
		if ob.Kind == "implementation" {
			row["outcome"] = "not_implemented"
		} else {
			row["performance"] = "not_performed"
		}
		obligations = append(obligations, row)
	}
	risks := []any{}
	for _, risk := range report.Risks {
		risks = append(risks, map[string]any{"risk_ref": risk.RiskRef, "exposure": "remaining", "summary": "Risk remains open.", "evidence": gap})
	}
	return map[string]any{"response_schema": "chorus-review.implementation-report-response.v2", "action": "report", "implementation_brief_ref": report.ImplementationBriefRef, "terminal_disposition": "unresolved", "rationale": "Selected work has not been implemented or verified.", "accepted_risk_refs": []any{}, "report": map[string]any{"summary": "Selected work remains open.", "preparation": "manual", "obligations": obligations, "original_risks": risks, "new_risks": []any{}}}
}

const (
	journey051Strategy   = "Close the fixture's plan verification gap as one coherent build Problem while retaining the deterministic evidence goal."
	journey051CountBasis = "The selected findings describe one bounded correction and its verification, so a single build Problem covers them exactly once."
)

// journey051AuthoredProblem fixes the authored Problem's exact meaning here,
// not derived from code under test: it targets the fixture plan's verification
// gap while retaining the deterministic-evidence goal, with explicit binding
// instructions.
func journey051CompletePatch(problem deliberate.ProblemV1) deliberate.ProblemPatch {
	return deliberate.ProblemPatch{ProblemRef: problem.ProblemRef, Purpose: &problem.Purpose, Outcome: &problem.Outcome, Boundaries: &problem.Boundaries, Instructions: problem.Instructions, Disposition: &problem.Disposition, DispositionRationale: &problem.DispositionRationale}
}

func journey051AuthoredProblem(findings []string) deliberate.ProblemV1 {
	instructions := "Implement the verification harness for the captured fixture review's deterministic evidence: fix the expected concern, plan quote and source association before any run, compare the actual result against them, and never claim closure from a repeat run alone."
	return deliberate.ProblemV1{
		ProblemRef:           "fixture-plan-verification-gap",
		Purpose:              "The presented fixture plan commits to a bounded correction and records no check that verifies the deterministic review evidence requested by the presented spec, so that evidence must be proven before closure.",
		Outcome:              "The bounded fixture correction is closed by a verification harness that fixes the expected concern, plan quote and source association independently before execution, compares the actual captured fixture review against those fixed expectations, changes only isolated copies, and reports honest closure with residual risk.",
		Boundaries:           "Work stays inside the bounded fixture correction described by the presented plan; the spec's deterministic-evidence requirement and the constitution's deterministic-evidence principle remain binding, and the presented fixture sources are never rewritten by this work.",
		Instructions:         &instructions,
		FindingRefs:          findings,
		Disposition:          "build",
		DispositionRationale: "The plan verification gap is the only selected work, and a finite harness can close it within this fixture.",
	}
}

// journey051Guidance supplies one explicit restriction plus three distinct
// exploration references (enough for ode-fixture's three assigned members)
// that allow the fixture's seed verification methods. The answer binds its
// provenance to an actual presented contribution and item.
func journey051Guidance(problemRef string) []deliberate.ProblemGuidanceSelection {
	return []deliberate.ProblemGuidanceSelection{
		{GuidanceRef: "g-restriction-deterministic-evidence", ProblemRef: problemRef, Text: "Solutions must retain the fixture's deterministic evidence goal and must not claim verification without evidence fixed in advance.", Qualifications: []string{"Expected evidence must be fixed before any repeat review run, never adjusted afterwards."}, Use: "restriction"},
		{GuidanceRef: "g-explore-repeated-identical-review", ProblemRef: problemRef, Text: "Explore repeated identical review of the fixture configuration as a determinism check.", Qualifications: []string{"The repeat run is compared against evidence fixed independently of the run itself."}, Use: "exploration"},
		{GuidanceRef: "g-explore-independently-fixed-expected-evidence", ProblemRef: problemRef, Text: "Explore independently fixing the expected evidence for the fixture correction and checking the implementation against it.", Qualifications: []string{"Expected evidence is fixed before comparison and is not derived from the implementation under test."}, Use: "exploration"},
		{GuidanceRef: "g-explore-isolated-changed-copy-check", ProblemRef: problemRef, Text: "Explore an isolated changed-copy check of the fixture sources to confirm the correction behaves deterministically.", Qualifications: []string{"The changed copy stays isolated from the presented original fixture sources."}, Use: "exploration"},
	}
}

// journey051Exclusions records the scoped exclusion: source rewriting within
// the selected work is excluded while the original fixture requirements
// remain binding; the fixture's verification methods stay allowed.
func journey051Exclusions(problemRef string) []deliberate.ProblemExclusion {
	return []deliberate.ProblemExclusion{{
		ExclusionRef:    "x-exclude-source-rewriting",
		ProblemRef:      problemRef,
		ExcludedMeaning: "Rewriting or restyling the presented fixture sources within this selected work is excluded; their original requirements remain binding.",
	}}
}

// journey051SelectedFindings derives the selected finding refs from the
// published framing-input.v2 artifact, not guessed strings.
func journey051SelectedFindings(t *testing.T, reader *store.Store, state run.State) []string {
	t.Helper()
	for i := range state.Steps {
		if state.Steps[i].StepRef != "framing_input" {
			continue
		}
		for _, out := range state.Steps[i].Outputs {
			if out.ArtifactType != "chorus-review.framing-input.v2" {
				continue
			}
			var input struct {
				Findings []struct {
					Finding struct {
						StableFindingRef string `json:"stable_finding_ref"`
					} `json:"finding"`
				} `json:"findings"`
			}
			if err := json.Unmarshal(journey051Blob(t, reader, out.Content), &input); err != nil || len(input.Findings) == 0 {
				t.Fatalf("published framing-input.v2 lacks selected findings: %v", err)
			}
			refs := make([]string, 0, len(input.Findings))
			for _, finding := range input.Findings {
				refs = append(refs, finding.Finding.StableFindingRef)
			}
			return refs
		}
	}
	t.Fatal("framing_input published no framing-input.v2 artifact")
	return nil
}

// journey051Blob reads one admitted blob, reporting read faults honestly.
func journey051Blob(t *testing.T, reader *store.Store, ref store.ContentRef) []byte {
	t.Helper()
	data, err := reader.ReadBlob(ref)
	if err != nil {
		t.Fatalf("native051 admitted blob %s is unreadable: %v", ref.BlobRef, err)
	}
	return data
}

func journey051AssertUncapturedRetry(t *testing.T, path string, state run.State, assignments []store.ContentRef, priorProcesses int) {
	t.Helper()
	if state.Run.Status != "failed" || state.PendingInteraction != nil || managedFixtureProcessCount(state) != priorProcesses {
		t.Fatalf("native051 recovery Stop state=%+v processes=%d", state.Run, managedFixtureProcessCount(state))
	}
	for _, step := range []string{"options_evaluate", "option_choice", "implementation_report"} {
		if hasNativeStep(state, step) {
			t.Fatalf("native051 uncaptured failure started %s", step)
		}
	}
	reader, _, err := store.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	requests := []request.ExecutorRequestV8{}
	for _, step := range state.Steps {
		if step.StepRef != "options_generate" {
			continue
		}
		if len(step.Attempts) != 0 {
			t.Fatalf("native051 renderer error fabricated response/process captures: %+v", step.Attempts)
		}
		for _, input := range step.Inputs {
			if input.ArtifactType != request.ExecutorRequestSchemaV8 {
				continue
			}
			envelope, err := request.DecodeCapturedExecutorRequestV8(journey051Blob(t, reader, input.Content))
			if err != nil {
				t.Fatal(err)
			}
			requests = append(requests, envelope)
		}
	}
	if len(requests) != 2 {
		t.Fatalf("native051 uncaptured retry requests=%d", len(requests))
	}
	original, successor := requests[0], requests[1]
	if original.AssignmentRef != assignments[0] || successor.AssignmentRef != assignments[1] || successor.FreshInvocation == nil || successor.FreshInvocation.CacheRead || successor.FreshInvocation.FreshnessRef == "" {
		t.Fatal("native051 retry lost fresh successor identity")
	}
	if !reflect.DeepEqual(original.Sources, successor.Sources) || !reflect.DeepEqual(original.SourceAliases, successor.SourceAliases) || !reflect.DeepEqual(original.ReusablePrefixParts, successor.ReusablePrefixParts) || !reflect.DeepEqual(original.ResponseContract, successor.ResponseContract) || !reflect.DeepEqual(original.FixtureExecutionBinding, successor.FixtureExecutionBinding) || original.ResolvedTargetRef != successor.ResolvedTargetRef {
		t.Fatal("native051 retry remade captured source/assets/contract/target")
	}
	if len(original.RequestSuffixParts) != len(successor.RequestSuffixParts) {
		t.Fatal("native051 retry remade task suffix")
	}
	for i, part := range original.RequestSuffixParts {
		other := successor.RequestSuffixParts[i]
		if part.Kind != other.Kind || part.SemanticIdentity != other.SemanticIdentity || !bytes.Equal(part.Content, other.Content) {
			t.Fatal("native051 retry changed captured task meaning/bytes")
		}
		if !strings.HasPrefix(part.PartRef, "options-task:") && part.PartRef != other.PartRef {
			t.Fatal("native051 retry changed unrelated source navigation")
		}
	}
	rows := map[store.ContentRef]run.AssignmentState{}
	for _, row := range state.AssignmentExecution.Assignments {
		rows[row.AssignmentArtifactRef] = row
	}
	prior, next := rows[assignments[0]], rows[assignments[1]]
	if prior.Status != "superseded" || prior.SupersededBy == nil || *prior.SupersededBy != next.AssignmentRef || next.Status != "stopped" {
		t.Fatalf("native051 retry/Stop assignment chain=%+v / %+v", prior, next)
	}
	log, err := os.ReadFile(filepath.Join(path, store.RunLogV2Name))
	if err != nil {
		t.Fatal(err)
	}
	decoder := json.NewDecoder(bytes.NewReader(log))
	starts := map[store.ContentRef]int{}
	for {
		var entry store.RunLogEntryV2
		if err = decoder.Decode(&entry); err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if entry.Kind == "attempt_started" && entry.StepRef != nil && *entry.StepRef == "options_generate" {
			if len(entry.Refs) != 3 {
				t.Fatal("native051 started operation lacks its assignment")
			}
			starts[entry.Refs[1]]++
		}
	}
	if len(starts) != 2 || starts[assignments[0]] != 1 || starts[assignments[1]] != 1 {
		t.Fatalf("native051 retry redispatched a started operation: %v", starts)
	}
}

func journey051MethodForMeaning(t *testing.T, text string) string {
	t.Helper()
	switch text {
	case "Explore repeated identical review of the fixture configuration as a determinism check.":
		return "Repeat-run evidence comparison with fixed expectations"
	case "Explore independently fixing the expected evidence for the fixture correction and checking the implementation against it.":
		return "Independently fixed evidence oracle"
	case "Explore an isolated changed-copy check of the fixture sources to confirm the correction behaves deterministically.":
		return "Isolated changed-copy evidence check"
	default:
		t.Fatalf("native051 test has no method expectation for %q", text)
		return ""
	}
}

// The expectation is fixed in the test rather than obtained from the fixture
// responder. Each observed solution commits to a concrete harness and check.
func journey051AssertHarness(t *testing.T, solution deliberate.OptionSolutionV3) {
	t.Helper()
	expected := map[string]struct{ commitment, check string }{
		"Repeat-run evidence comparison with fixed expectations": {
			"Implement a harness that freezes the expected concern, plan quote and source association before the first run, keeps the original fixture sources unchanged, and records both observed results for comparison.",
			"Both observed reviews over identical captured input match the independently fixed expected concern, plan quote and source association.",
		},
		"Independently fixed evidence oracle": {
			"Implement a harness that freezes the expected evidence before the single run, keeps that expectation fixed, and leaves the original fixture sources unchanged.",
			"The observed finding concern, plan quote and source association match the separately fixed expected evidence.",
		},
		"Isolated changed-copy evidence check": {
			"Implement a harness that verifies the original against the fixed expectation first, then mutates only an isolated copy while the presented originals stay unchanged.",
			"The unchanged input matches the fixed expected finding and plan quote, and the isolated changed copy does not reuse the original evidence as unchanged.",
		},
	}
	want, found := expected[solution.Title]
	if !found || !slices.Equal(solution.ImplementationCommitments, []string{want.commitment}) || !slices.Equal(solution.VerificationExpectations, []string{want.check}) || !slices.Equal(solution.SourceRefs, []string{"selected-problem"}) {
		t.Fatalf("native051 actual solution does not meet the fixed harness obligations: %+v", solution)
	}
}

// Assemble the renderer's view from the verified archive's admitted records
// and its actual log member. Blob reads stay on the archive, not the live run.
func journey051ArchiveSnapshot(t *testing.T, image *archive.File) reportpkg.Snapshot {
	t.Helper()
	file, err := os.Open(image.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	var logBytes []byte
	stream := tar.NewReader(file)
	for {
		header, err := stream.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if header.Name == image.Manifest().LogMember {
			logBytes, err = io.ReadAll(stream)
			if err != nil {
				t.Fatal(err)
			}
			break
		}
	}
	if len(logBytes) == 0 {
		t.Fatal("native051 archive lacks its actual log member")
	}
	admitted := image.AdmittedRunLog()
	entries := []store.LogEntry{}
	decoder := json.NewDecoder(bytes.NewReader(logBytes))
	for {
		var entry store.RunLogEntryV2
		if err := decoder.Decode(&entry); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		entries = append(entries, store.LogEntry{Sequence: entry.Sequence, Kind: entry.Kind, Refs: entry.Refs})
	}
	outcomes := map[string]string{}
	for name, step := range admitted.Steps {
		if step.Outcome != "" {
			outcomes[name] = step.Outcome
		}
	}
	return reportpkg.Snapshot{RunDir: image.Path(), State: image.AdmittedRunState(), LogBytes: logBytes, Log: entries, LogIsV2: true, Identity: image.AdmittedRunIdentity(), StepOutcomes: outcomes, Blobs: image}
}
