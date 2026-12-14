package run

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

// The selected answer already exists. Continuing consumes its presentation and
// packet roots rather than requesting more Questions or inventing selected work.
func TestCompositionCounselFollowsActualF1Handoff(t *testing.T) {
	noop := func(*testing.T, string, string, string, State, semanticQuestionBriefV1) {}
	after := func(t *testing.T, root, installed, path string, prior State, _ semanticQuestionBriefV1) {
		if stepByRef(&prior, "framing_counsel") == nil {
			t.Fatal("Questions did not root Counsel input")
		}
		admitted, e := ReadReducedRunLogV2(mustReader(t, path), path)
		if e != nil || admitted.FirstUnreadable != nil {
			t.Fatal(e)
		}
		resolutionWire, e := mustReader(t, path).ReadBlob(prior.Configuration.Resolution.Content)
		if e != nil {
			t.Fatal(e)
		}
		resolution, e := DecodeConfigurationResolutionV8(resolutionWire)
		if e != nil {
			t.Fatal(e)
		}
		task, e := readCounselTaskInputV8(mustReader(t, path), prior, resolution, counselWaveRoles051(t, mustReader(t, path), prior)[0])
		if e != nil || len(task.Findings) == 0 || task.QuestionContext == nil || len(task.QuestionContext.Questions) == 0 || len(task.QuestionContext.Answers) != len(task.QuestionContext.Questions) {
			t.Fatalf("Counsel task lacks actual answered Questions: %+v %v", task, e)
		}
		// The one-invocation seed settles Counsel and publishes the portfolio
		// inside the answers cue itself.
		var out []byte
		next := readRunState(t, path)
		counsel := stepByRef(&next, "framing_counsel")
		if counsel == nil || len(counsel.Attempts) < 12 || len(counsel.Inputs) < 13 {
			t.Fatalf("actual Questions handoff did not launch three captured independent Counsel members: %+v", counsel)
		}
		admittedCount := 0
		for _, ref := range counsel.Attempts {
			if ref.ArtifactType != "chorus-review.stage-parse-fact.v1" {
				continue
			}
			raw, e := mustReader(t, path).ReadBlob(ref.Content)
			if e != nil {
				t.Fatal(e)
			}
			if string(raw) != "{\"outcome\":\"accepted\",\"parsed\":true}" {
				t.Fatalf("counsel call was not admitted: %s", raw)
			}
			admittedCount++
		}
		if admittedCount != 3 {
			t.Fatalf("expected three independently admitted counsel results, got %d", admittedCount)
		}
		prepared, _, e := restorePreparedV8(mustReader(t, path), next, *reviewStep(&next))
		if e != nil {
			t.Fatal(e)
		}
		roles, e := readBallotRoleAuthoritiesV8(mustReader(t, path), next, prepared, resolution)
		if e != nil {
			t.Fatal(e)
		}
		wantedPrompts := map[string][]byte{}
		var portfolioDisplay store.ContentRef
		for _, prompt := range resolution.PromptBindings {
			if prompt.PromptKind == catalog.PromptKindRemediationPortfolioDisplay {
				portfolioDisplay = prompt.Content
			}
			if prompt.PromptKind == catalog.PromptKindPersona || prompt.PromptKind == catalog.PromptKindFocus || prompt.PromptKind == catalog.PromptKindFramingCounsel {
				wire, err := mustReader(t, path).ReadBlob(prompt.Content)
				if err != nil {
					t.Fatal(err)
				}
				wantedPrompts[string(prompt.PromptKind)] = wire
			}
		}
		if len(wantedPrompts) != 3 || portfolioDisplay.BlobRef == "" {
			t.Fatal("custom counsel prompt/display bindings missing")
		}
		seenRequests := map[string]bool{}
		for _, input := range counsel.Inputs {
			if input.ArtifactType != request.ExecutorRequestSchemaV8 {
				continue
			}
			wire, err := mustReader(t, path).ReadBlob(input.Content)
			if err != nil {
				t.Fatal(err)
			}
			call, err := request.DecodeExecutorRequestV8(wire)
			if err != nil || call.ResponseContract.ModelCallBinding == nil || call.ResponseContract.ModelCallBinding.ContextRef != catalog.ContextProblemCounsel {
				continue
			}
			matched := false
			for _, role := range roles {
				if role.Role.RoleID != call.RoleID {
					continue
				}
				matched = true
				downstream, err := mustReader(t, path).ReadBlob(role.Resolved.RoleInstructionRef)
				if err != nil || !bytes.Contains(call.RenderedRequest, downstream) {
					t.Fatalf("real counselor omitted selected downstream role bytes: %s", call.RoleID)
				}
				if call.CounselRoleInstructionRef == nil || *call.CounselRoleInstructionRef != role.Resolved.RoleInstructionRef {
					t.Fatalf("real counselor selected Review-only rather than downstream role identity: %s", call.RoleID)
				}
			}
			if !matched || seenRequests[call.RoleID] {
				t.Fatalf("counsel request has unexpected or duplicate role: %s", call.RoleID)
			}
			for kind, prompt := range wantedPrompts {
				if !bytes.Contains(call.RenderedRequest, prompt) {
					t.Fatalf("real counselor %s omitted captured %s bytes", call.RoleID, kind)
				}
			}
			display, err := mustReader(t, path).ReadBlob(portfolioDisplay)
			if err != nil || bytes.Contains(call.RenderedRequest, display) {
				t.Fatal("portfolio display leaked into model request")
			}
			seenRequests[call.RoleID] = true
		}
		if len(seenRequests) != 3 {
			t.Fatalf("three role-specific counsel requests were not rooted: %+v", seenRequests)
		}
		// The published Counsel wave publication carries the admitted
		// role-specific selected results for the settled wave.
		publication, published := publishedStepOutput(stepByRef(&next, "framing_counsel"), "chorus-review.counsel-wave.v1")
		if !published {
			t.Fatal("admitted counsel lacked its settled wave publication")
		}
		wave, e := readJSON[counselWaveResultV8](mustReader(t, path), publication)
		if e != nil || len(wave.Roles) != 3 {
			t.Fatalf("admitted counsel lacked direct independent selected results: %+v %v", wave, e)
		}
		results := 0
		for _, output := range stepByRef(&next, "framing_counsel").Outputs {
			if output.ArtifactType == catalog.ProblemCounselArtifactType {
				results++
			}
		}
		if results != 3 {
			t.Fatalf("admitted counsel lacked three selected problem results: %d", results)
		}
		selected := readRunState(t, path)
		if stepByRef(&selected, "framing_portfolio") == nil {
			t.Fatal("selected counsel values lack direct portfolio successor")
		}
		if selected.PendingInteraction == nil {
			t.Fatal("directly rooted portfolio did not present F2a")
		}
		brief, e := readJSON[problemPortfolioBriefWireV1](mustReader(t, path), selected.PendingInteraction.Brief)
		if e != nil || len(brief.Contributions) != 3 || brief.DisplayPrompt != portfolioDisplay {
			t.Fatalf("portfolio brief lacks three admitted contributions: %+v %v", brief, e)
		}
		first, e := readJSON[deliberate.ProblemCounselV2](mustReader(t, path), brief.Contributions[0].PayloadRef)
		if e != nil {
			t.Fatal(e)
		}
		problems := []deliberate.ProblemV1{}
		for _, item := range first.Items {
			problems = append(problems, deliberate.ProblemV1{ProblemRef: item.ItemRef, Purpose: "The operator authors the purpose for the assessed work covering " + strings.Join(item.FindingRefs, ", ") + ".", Outcome: "The operator defines the completed outcome for this selected work.", Boundaries: "The operator bounds this Problem to its covered findings.", FindingRefs: append([]string{}, item.FindingRefs...), Disposition: "defer", DispositionRationale: "The operator defers this controlled Problem while preserving its finding coverage."})
		}
		complete := deliberate.ProblemPortfolioV1{Strategy: "Retain the selected findings for an explicit operator deferral.", ProblemCountRationale: "One controlled Problem per selected finding keeps each deferral observable.", Problems: problems}
		beforeInvalid := managedBytes(t, path)
		for _, bad := range []struct {
			name     string
			response map[string]any
		}{{"missing-complete", map[string]any{"response_schema": deliberate.ProblemPortfolioResponseV1Schema, "facts_ref": brief.OriginRoot, "action": "authorize_complete_portfolio"}}, {"unadvertised", map[string]any{"response_schema": deliberate.ProblemPortfolioResponseV1Schema, "facts_ref": brief.OriginRoot, "action": "use_base"}}, {"checkpoint-shaped", map[string]any{"response_schema": deliberate.ProblemPortfolioResponseV1Schema, "facts_ref": brief.OriginRoot, "action": "stop", "checkpoint_ref": brief.OriginRoot}}, {"foreign-base", map[string]any{"response_schema": deliberate.ProblemPortfolioResponseV1Schema, "facts_ref": brief.OriginRoot, "action": "authorize_base_refinement", "base_ref": brief.OriginRoot}}, {"empty-work", map[string]any{"response_schema": deliberate.ProblemPortfolioResponseV1Schema, "facts_ref": brief.OriginRoot, "action": "authorize_complete_portfolio", "portfolio": map[string]any{"strategy": "No work", "problem_count_rationale": "No Problems", "problems": []any{}}}}} {
			invalid := writeStructuredCue(t, root, "invalid-portfolio-"+bad.name+".yaml", selected.PendingInteraction.InteractionRef, bad.response)
			if _, err := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", invalid); err == nil {
				t.Fatalf("invalid F2a %s was admitted", bad.name)
			}
			if !equalBytes(beforeInvalid, managedBytes(t, path)) || readRunState(t, path).PendingInteraction.InteractionRef != selected.PendingInteraction.InteractionRef {
				t.Fatalf("invalid F2a %s mutated managed bytes or replaced interaction", bad.name)
			}
		}
		stale := writeStructuredCue(t, root, "stale-portfolio.yaml", "interaction-000000", map[string]any{"response_schema": deliberate.ProblemPortfolioResponseV1Schema, "facts_ref": brief.OriginRoot, "action": "stop"})
		if out, e := parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", stale); e == nil || !equalBytes(beforeInvalid, managedBytes(t, path)) {
			t.Fatalf("stale portfolio Cue changed managed bytes: %s %v", out, e)
		}
		if os.Getenv("CHORUS_TEST_FAMILY_CUE_MATRIX") == "framing_portfolio" {
			assertCurrentV8CueMatrix(t, installed, path, root, "framing_portfolio", map[string]any{"response_schema": deliberate.ProblemPortfolioResponseV1Schema, "facts_ref": brief.OriginRoot, "action": "authorize_complete_portfolio", "portfolio": complete})
		}
		cue := writeStructuredCue(t, root, "complete-no-build-portfolio.yaml", selected.PendingInteraction.InteractionRef, map[string]any{"response_schema": deliberate.ProblemPortfolioResponseV1Schema, "facts_ref": brief.OriginRoot, "action": "authorize_complete_portfolio", "portfolio": complete, "preparation": "manual"})
		out, e = parallelFixtureCLI(context.Background(), installed, "cue", path, "--answer", cue)
		if e != nil {
			t.Fatalf("complete F2a no-build selection rejected: %s %v", out, e)
		}
		terminal := readRunState(t, path)
		if terminal.Run.Status != "terminal" || stepByRef(&terminal, "framing_unit_factor") != nil {
			t.Fatal("early no-build failed to terminate before compilers")
		}

	}
	exerciseCompositionLegacyCutoverWithAction(t, 4, false, false, "", noop, after)
}
