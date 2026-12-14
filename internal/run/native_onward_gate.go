package run

import (
	"errors"
	"maps"
	"slices"

	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/store"
)

type nativeOnwardGateKey struct{}

// An onward gate is tied to one accepted ordinary-wave interaction. Exclusions
// can only describe this writer's admitted and still supervised starts.
type nativeOnwardGate struct {
	interaction string
	step        string
	wave, plan  store.ContentRef
	supervised  map[string]int
}

func newNativeOnwardGate(log ReducedRunLog, step string, wave, plan store.ContentRef) *nativeOnwardGate {
	var latest ReducedLogInteraction
	var id string
	for key, item := range log.Interactions {
		if item.Requested == nil || item.Requested.Step != step || (latest.Requested != nil && latest.Requested.Sequence >= item.Requested.Sequence) {
			continue
		}
		latest, id = item, key
	}
	if latest.Requested == nil || latest.Onward == nil || latest.Open || latest.Answer == nil || latest.AnsweredSequence <= latest.Requested.Sequence || len(latest.Actions) != 1 || latest.Actions[0] != "proceed" || latest.Onward.Scope.Wave != wave || latest.Onward.Scope.Plan != plan {
		return nil
	}
	return &nativeOnwardGate{interaction: id, step: step, wave: wave, plan: plan, supervised: map[string]int{}}
}

func (g *nativeOnwardGate) checkRisk(log ReducedRunLog) (*nativeOnwardScope, error) {
	if log.PendingInteraction != nil || log.PendingAttemptArtifact != "" || log.Status != "running" {
		return nil, errors.New("onward choice is not at an open dispatch boundary")
	}
	checking := newNativeOnwardGate(log, g.step, g.wave, g.plan)
	if checking == nil || checking.interaction != g.interaction {
		return nil, errors.New("onward choice no longer owns its exact wave and plan")
	}
	scope := &log.Interactions[g.interaction].Onward.Scope
	owner := log.Steps[scope.Step]
	if owner.Stage != scope.Stage || owner.Status != "open" || !owner.Started || !slices.Contains(owner.Inputs, ArtifactRef{ParallelCallPlanArtifactV1, scope.Plan}) || !slices.ContainsFunc(log.AssignmentExecution.Waves, func(row AssignmentWaveState) bool {
		return row.ArtifactRef == g.wave && row.Status == "authorized"
	}) {
		return nil, errors.New("onward choice lost its open owner or wave")
	}
	if len(g.supervised) > 0 {
		log.Attempts = maps.Clone(log.Attempts)
		for id, seq := range g.supervised {
			a := log.Attempts[id]
			if a.Status != "running" || a.start == nil || a.native == nil || a.start.Sequence != seq || a.Step != g.step || a.Wave != g.wave || a.Request == nil {
				continue
			}
			if slices.ContainsFunc(scope.Members, func(m nativeOnwardMember) bool {
				return m.Assignment == a.Assignment && m.Request == *a.Request && m.Target == a.Target && m.Assessment == a.native.assessment
			}) {
				delete(log.Attempts, id)
			}
		}
	}
	risks, digest, err := nativeRetryRiskSnapshot(log)
	if err != nil || len(risks) == 0 || digest != scope.RiskDigest {
		return nil, errors.Join(errors.New("onward choice no longer covers current native risk"), err)
	}
	return scope, nil
}

func (g *nativeOnwardGate) checkEntry(log ReducedRunLog, entry preparedNativeAttemptStart, assessment inference.LaunchAssessment) error {
	scope, err := g.checkRisk(log)
	if err != nil {
		return err
	}
	if entry.retry != nil || entry.stage != scope.Stage || entry.step != scope.Step || entry.wave != scope.Wave {
		return errors.New("onward choice cannot enter a different operation or a retry")
	}
	if nativeEntryOwnerLabel(entry.catalog, assessment) == "" {
		return errors.New("onward entry differs from its offered owner mode")
	}
	member := nativeOnwardMember{entry.assignment, entry.request, entry.target, assessment}
	if !slices.Contains(scope.Members, member) {
		return errors.New("onward entry differs from its offered request, target or recipe")
	}
	if log.AssignmentWaves[entry.assignment] != scope.Wave || !slices.ContainsFunc(log.Calls, func(c ReducedLogCall) bool {
		return c.Step == scope.Step && c.Target == entry.target && c.Request == entry.request && c.Assignment == entry.assignment && c.Wave == scope.Wave
	}) {
		return errors.New("onward entry lacks exact synchronized call coordinates")
	}
	return validateUnenteredOnwardMember(log, *scope, member)
}
