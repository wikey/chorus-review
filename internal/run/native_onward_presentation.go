package run

import (
	"errors"
	"fmt"
	"slices"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/store"
	productschema "github.com/wikey/chorus-review/schemas"
)

const (
	nativeOnwardFactsSchema        = "chorus-review.onward-overlap-facts.v1"
	nativeOnwardCatalogFactsSchema = "chorus-review.onward-overlap-facts.v2"
)

func nativeOnwardFactsContract(scope nativeOnwardScope) (string, string) {
	if len(scope.Members) != 0 && scope.Members[0].Assessment == inference.NativeCatalogLaunchAssessment() {
		return nativeOnwardCatalogFactsSchema, "onward-overlap-facts-v2.schema.json"
	}
	return nativeOnwardFactsSchema, "onward-overlap-facts-v1.schema.json"
}

type nativeOnwardFacts struct {
	FactsSchema  string            `json:"facts_schema"`
	Interaction  string            `json:"interaction_ref"`
	Revision     int64             `json:"revision"`
	ScopeDigest  string            `json:"scope_digest"`
	Scope        nativeOnwardScope `json:"scope"`
	NativeRisks  []nativeRetryRisk `json:"native_risks"`
	MayOverlap   bool              `json:"may_overlap_earlier_local_or_provider_work"`
	MayIncurCost bool              `json:"may_incur_additional_provider_cost"`
}

func nativeOnwardScopeForDispatch(run waveRun, log ReducedRunLog, desc OperationDescription, position wavePosition, action waveAction) (*nativeOnwardScope, error) {
	if !run.service.hasNativeOwner() || position.Plan == nil || position.Plan.Mode != "profile_policy" {
		return nil, nil
	}
	binding, ok := desc.Wave.(waveCallBinding)
	if !ok {
		return nil, errors.New("onward wave lacks its captured call hydration")
	}
	state := stateFromReducedRunLogV2(log)
	members := make(map[store.ContentRef]nativeOnwardMember, len(action.Members))
	for _, member := range position.Members {
		if !slices.Contains(action.Members, member.Row.AssignmentArtifactRef) {
			continue
		}
		current, leaf, err := currentWaveMember(position, member)
		if err != nil || current.WaveRef != position.WaveRef || leaf.Row.AssignmentArtifactRef != member.Row.AssignmentArtifactRef {
			return nil, errors.Join(errors.New("onward dispatch cannot change its exact member"), err)
		}
		work, err := binding.hydrateWaveMember(run.reader, state, current, leaf)
		if err != nil {
			return nil, err
		}
		if err := validateCapturedWaveMember(run.reader, log, desc, current, leaf, &work); err != nil {
			return nil, err
		}
		if work.call.Target.WiringKind == inference.WiringInProcessFixture {
			return nil, nil
		}
		catalogOwner, recipe := run.service.selectNativeDispatch(work.call.Target, work.call.BundleBinding)
		required := inference.NativeCatalogLaunchAssessment()
		if !catalogOwner {
			if recipe == nil || recipe.ID == "" {
				return nil, nil
			}
			// A scoped fixture names its required assessment, not a
			// second observation of the actual launch.
			required = inference.LaunchAssessment{RecipeID: recipe.ID, Support: inference.LaunchSupportScoped}
		}
		members[work.call.AssignmentRef] = nativeOnwardMember{work.call.AssignmentRef, work.requestRef, work.call.Target.TargetRef, required}
	}
	return deriveNativeOnwardScope(log, desc, position, action, members)
}

func awaitNativeOnwardOverlap(run waveRun, p *runLogProducer, desc OperationDescription, scope *nativeOnwardScope) error {
	if scope == nil {
		return errors.New("onward overlap has no exact eligible dispatch")
	}
	risks, err := validateRecordedNativeOnwardScope(p.state, *scope)
	if err != nil {
		return err
	}
	if err := p.requireNativeNonLaunchBoundary(run.reader); err != nil {
		return err
	}
	state := stateFromReducedRunLogV2(p.state)
	step := stepByRef(&state, desc.StepRef)
	if step == nil || step.StageRef != desc.StageRef || scope.Step != desc.StepRef || scope.Stage != desc.StageRef {
		return errors.New("onward overlap has no current owning step")
	}
	blob, err := prepareWaveJSON(scope)
	if err != nil {
		return err
	}
	for _, previous := range p.state.Interactions {
		if previous.Onward == nil || previous.Onward.Scope.Wave != scope.Wave || previous.RejectionReason != "" {
			continue
		}
		old, err := prepareWaveJSON(&previous.Onward.Scope)
		if err != nil {
			return err
		}
		if old.Ref == blob.Ref {
			return errors.New("onward overlap already has a current recorded disclosure")
		}
	}
	display, err := capturedPromptContentRef(run.reader, state, catalog.PromptKindReviewControlDisplay)
	if err != nil {
		return err
	}
	factsType, factsFile := nativeOnwardFactsContract(*scope)
	var factsSchema, responseSchema store.ContentRef
	for _, item := range []struct {
		name string
		out  *store.ContentRef
	}{{factsFile, &factsSchema}, {"onward-overlap-response-v1.schema.json", &responseSchema}} {
		wire, err := productschema.Read(item.name)
		if err != nil {
			return err
		}
		*item.out, err = run.reader.PutBlob(wire)
		if err != nil {
			return err
		}
	}
	id := fmt.Sprintf("interaction-%06d", p.state.NextInteractionNumber)
	revision := int64(p.state.RunRevision) + 1
	facts := nativeOnwardFacts{factsType, id, revision, blob.Ref.BlobRef, *scope, risks, true, true}
	evidence := []ArtifactRef{{AssignmentWaveArtifactV1, scope.Wave}, {ParallelCallPlanArtifactV1, scope.Plan}}
	for _, risk := range risks {
		attempt := p.state.Attempts[risk.Attempt]
		if validContentRef(attempt.nativeProcess) {
			item := ArtifactRef{InferenceProcessArtifactV2, attempt.nativeProcess}
			if !slices.Contains(evidence, item) {
				evidence = append(evidence, item)
			}
		}
	}
	choices := []interactionChoice{
		{ChoiceRef: "proceed", Label: "Proceed with this wave despite possible overlap and additional provider cost", ResponseValue: nativeOnwardResponse{nativeOnwardResponseSchema, "proceed", revision, blob.Ref.BlobRef}, EvidenceRefs: evidence},
		{ChoiceRef: "stop", Label: "Stop and preserve evidence", ResponseValue: nativeOnwardResponse{nativeOnwardResponseSchema, "stop", revision, blob.Ref.BlobRef}, EvidenceRefs: []ArtifactRef{}},
	}
	ref, _, err := publishGenericBrief(run.reader, &state, step, nativeOnwardPresentation, facts, choices, factsSchema, responseSchema, display, evidence)
	if err != nil {
		return err
	}
	return appendAdmittedRunLogV2(run.writer, run.reader, run.runDir, run.service.now()(), "interaction_requested", &scope.Stage, &scope.Step, []store.ContentRef{ref, scope.Wave, scope.Plan}, map[string]any{
		"interaction_id": id, "revision": revision, "presentation": nativeOnwardPresentation, "brief_output_index": len(step.Outputs) - 1, "onward_scope": scope,
	})
}
