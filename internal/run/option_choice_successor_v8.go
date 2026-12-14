package run

import (
	"errors"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/store"
)

var errUnsupportedLegacyBrief = errors.New("implementation brief v3 is historical evidence and cannot be published or consumed; current handoffs require implementation brief v4")

// selectedImplementationBriefRefV8 follows the recorded publisher's close and
// typed output. Starting or repairing the report does not re-admit those bytes.
func selectedImplementationBriefRefV8(log ReducedRunLog) (ArtifactRef, error) {
	closed := log.Steps["option_choice"]
	direct := log.Steps["options_input"]
	if direct.Stage == "options" && direct.Status == "closed" && direct.Outcome == "brief_ready" {
		if log.CapturedGraphIdentity != RunChosenAnswersGraphIdentityV1 || closed.Started {
			return ArtifactRef{}, errors.New("report lacks an unambiguous direct brief publisher")
		}
		closed = direct
	} else if closed.Stage != "options" || closed.Status != "closed" || closed.Outcome != "completed" {
		return ArtifactRef{}, errors.New("report lacks a completed brief publisher")
	}
	var ref ArtifactRef
	for _, output := range closed.Outputs {
		switch output.ArtifactType {
		case deliberate.ImplementationBriefV3:
			return ArtifactRef{}, errUnsupportedLegacyBrief
		case deliberate.ImplementationBriefV4:
			if ref.Content.BlobRef != "" {
				return ArtifactRef{}, errors.New("report has ambiguous published brief references")
			}
			ref = output
		}
	}
	if ref.Content.BlobRef == "" {
		return ArtifactRef{}, errors.New("report lacks the published implementation brief")
	}
	return ref, nil
}

type implementationBriefReportFactsV8 struct {
	Schema      string                         `json:"implementation_brief_schema"`
	Obligations []deliberate.BriefObligationV3 `json:"obligations"`
	Risks       []deliberate.BriefRiskV3       `json:"risks"`
}

func readImplementationBriefReportFactsV8(reader *store.Store, ref store.ContentRef) (implementationBriefReportFactsV8, error) {
	facts, err := readJSON[implementationBriefReportFactsV8](reader, ref)
	if err != nil {
		return facts, err
	}
	if facts.Schema == deliberate.ImplementationBriefV3 {
		return facts, errUnsupportedLegacyBrief
	}
	if facts.Schema != deliberate.ImplementationBriefV4 {
		return facts, errors.New("report lacks a supported implementation brief")
	}
	return facts, nil
}

func missingImplementationReportInputV8(log ReducedRunLog, stepRef string, step ReducedLogStep) (ArtifactRef, error) {
	if stepRef != "implementation_report" || step.Stage != "implementation" || step.ExpectedInputs != 1 || len(step.Inputs) != 0 || len(step.Attempts) != 0 || len(step.Outputs) != 0 {
		return ArtifactRef{}, nil
	}
	return selectedImplementationBriefRefV8(log)
}
