package run

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"

	"github.com/wikey/chorus-review/internal/responsecontract"
	"github.com/wikey/chorus-review/internal/store"
)

// This is the existing Cue command's private branch for the separate onward
// choice. Neither brief bytes nor an answer are an execution capability alone.
func (s Service) applyNativeOnwardCue(ctx context.Context, w *store.RunWriter, r *store.Store, dir string, warnings []store.Warning, header cueHeader, original []byte) (SingResult, error) {
	var zero SingResult
	if len(original) > maxOperatorResponseBytes {
		return zero, errors.New("onward answer exceeds accepted input limit")
	}
	p, err := runLogProducerFor(w, r, dir)
	if err != nil {
		return zero, err
	}
	log := p.state
	id := header.InteractionRef
	pending := log.Interactions[id]
	request := pending.Requested
	if log.Configuration.Resolution.ArtifactType != ConfigurationResolutionArtifactV8 || log.PendingInteraction == nil || log.PendingInteraction.InteractionRef != id || log.Status != "awaiting_input" || !pending.Open || pending.Answer != nil || pending.Onward == nil || pending.Presented == nil || *pending.Presented != log.PendingInteraction.Brief || pending.Revision != int64(log.RunRevision) || request == nil {
		return zero, errors.New("onward cue has no current exact requested owner")
	}
	if err := continuationBundleValidator(r, stateFromReducedRunLogV2(log)); err != nil {
		return zero, err
	}
	brief, err := readJSON[genericBrief](r, *pending.Presented)
	if err != nil {
		return zero, err
	}
	if brief.InteractionSchema != InteractionBriefArtifactV2 || brief.Target.InteractionRef != id || brief.Label.Type != nativeOnwardPresentation || brief.StageRef != request.Stage {
		return zero, errors.New("onward brief differs from its actual pending disclosure")
	}
	shape, err := readOperatorResponseSchema(r, brief.ResponseSchema)
	if err != nil {
		return zero, err
	}
	var object map[string]any
	if err := header.Response.Decode(&object); err != nil || object == nil {
		return zero, errors.New("invalid onward response mapping")
	}
	wire, err := json.Marshal(object)
	if err != nil {
		return zero, err
	}
	if _, err := responsecontract.Validate(shape, wire); err != nil {
		return zero, err
	}
	var answer nativeOnwardResponse
	if err := json.Unmarshal(wire, &answer); err != nil {
		return zero, err
	}
	scope := &pending.Onward.Scope
	digest, err := prepareWaveJSON(scope)
	if err != nil {
		return zero, err
	}
	factsWire, err := json.Marshal(brief.Facts)
	if err != nil {
		return zero, err
	}
	factsShape, err := readOperatorResponseSchema(r, brief.FactsSchema)
	if err != nil {
		return zero, err
	}
	if _, err := responsecontract.Validate(factsShape, factsWire); err != nil {
		return zero, err
	}
	var captured nativeOnwardFacts
	factsType, _ := nativeOnwardFactsContract(*scope)
	expected := nativeOnwardFacts{factsType, id, pending.Revision, digest.Ref.BlobRef, *scope, pending.Onward.Risks, true, true}
	if json.Unmarshal(factsWire, &captured) != nil || !reflect.DeepEqual(captured, expected) {
		return zero, errors.New("onward brief differs from admitted scope and risks")
	}
	current := scope
	if answer.Action == "proceed" {
		if err := p.requireNativeNonLaunchBoundary(r); err != nil {
			return zero, err
		}
		open := cloneReducedLog(log)
		owner := open.Steps[request.Step]
		owner.Status = pending.StepPriorStatus
		open.Steps[request.Step] = owner
		open.PendingInteraction, open.Status = nil, "running"
		resolution, err := readJSON[ConfigurationResolutionV8](r, log.Configuration.Resolution.Content)
		if err != nil {
			return zero, err
		}
		graph, err := s.newStageGraph(resolution, log.CapturedGraphIdentity)
		if err != nil {
			return zero, err
		}
		run := waveRun{ctx: ctx, service: s, writer: w, reader: r, runDir: dir, graph: &graph}
		chosen, err := locateGraphOperation(run, open)
		if err != nil {
			return zero, err
		}
		desc := chosen.Operation
		if chosen.Outcome != 0 || desc.Kind != StepKindWave || desc.StepRef != scope.Step || desc.StageRef != scope.Stage || graphNeedsStart(open, desc) {
			return zero, errors.New("recorded graph no longer selects the offered onward owner")
		}
		position, observed, err := locateStagePosition(run, desc, open)
		if err != nil || observed != 0 || position.Wave == nil {
			return zero, errors.Join(errors.New("onward answer has no current wave position"), err)
		}
		action, err := selectWaveAction(desc, *position.Wave, nil)
		if err != nil {
			return zero, err
		}
		current, err = nativeOnwardScopeForDispatch(run, open, desc, *position.Wave, action)
		if err != nil {
			return zero, err
		}
	}
	if err := validateNativeOnwardResponse(answer, pending.Revision, scope, current); err != nil {
		return zero, err
	}
	if err := w.SyncReopenedAuthority(); err != nil {
		return zero, err
	}
	ref, err := r.PutBlob(original)
	if err != nil {
		return zero, err
	}
	if err := appendAdmittedRunLogV2(w, r, dir, s.now()(), "interaction_answered", &request.Stage, &request.Step, []store.ContentRef{ref}, map[string]any{
		"interaction_id": id, "revision": pending.Revision, "actions": []string{answer.Action}, "answer_input_index": len(log.Steps[request.Step].Inputs), "onward_scope_digest": answer.ScopeDigest,
	}); err != nil {
		return zero, err
	}
	result, err := resultForState("cue", r, dir, stateFromReducedRunLogV2(p.state), warnings, false, p.state)
	result.continueAfterCue = err == nil && p.state.Status == "running"
	return result, err
}
