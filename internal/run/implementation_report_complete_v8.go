package run

import (
	"errors"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/store"
)

// completeAcceptedImplementationReportV8 prepares only missing domain outputs from the admitted value.
// The shared Operator owns publication and closure. Existing selected refs win.
func completeAcceptedImplementationReportV8(reader *store.Store, state State, log ReducedRunLog, position operatorPosition, slots []operatorOutputSlot) ([]ArtifactRef, []wavePreparedBlob, error) {
	value, response, err := readAdmittedImplementationReportV8(reader, position)
	if err != nil {
		return nil, nil, err
	}
	report, _ := publishedOperatorOutput(position, operatorOutputSlot{ArtifactType: deliberate.ImplementationReportV2})
	blobs := []wavePreparedBlob{}
	outputs := make([]ArtifactRef, 0, len(slots))
	for _, slot := range slots {
		if slot.Occurrence != 0 {
			return nil, nil, errors.New("implementation report lacks a repeated output slot")
		}
		var output any
		switch slot.ArtifactType {
		case deliberate.ImplementationReportV2:
			if response.Action != "report" || value.AdmittedReport == nil {
				return nil, nil, errors.New("report output lacks its admitted report value")
			}
			output = deliberate.ImplementationReportV2Wire{Schema: deliberate.ImplementationReportV2, ReportRef: "implementation-report-000001", RunID: state.Run.RunID, InteractionRef: value.InteractionRef, ImplementationBriefRef: value.ImplementationBriefRef, PresentationRef: value.PresentationRef, AnswerRef: *position.Interaction.Answer, TerminalDisposition: response.TerminalDisposition, AcceptedRiskRefs: response.AcceptedRiskRefs, Report: *value.AdmittedReport}
		case implementationReportOutcomeV2:
			outcome := interactionOutcomeV2{Schema: implementationReportOutcomeV2, InteractionRef: value.InteractionRef, AnswerRef: *position.Interaction.Answer, Action: response.Action, ResultRefs: []ArtifactRef{}, Result: "reported"}
			if response.Action == "stop" {
				outcome.Result = "stopped"
			} else {
				if report.BlobRef == "" {
					return nil, nil, errors.New("report outcome lacks its published report")
				}
				outcome.ResultRefs = append(outcome.ResultRefs, ArtifactRef{deliberate.ImplementationReportV2, report})
			}
			output = outcome
		default:
			return nil, nil, errors.New("implementation report lacks its requested domain output")
		}
		blob, err := prepareWaveJSON(output)
		if err != nil {
			return nil, nil, err
		}
		blobs = append(blobs, blob)
		outputs = append(outputs, ArtifactRef{slot.ArtifactType, blob.Ref})
		if slot.ArtifactType == deliberate.ImplementationReportV2 {
			report = blob.Ref
		}
	}
	return outputs, blobs, nil
}
