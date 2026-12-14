package run

import (
	"encoding/json"
	"errors"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/store"
)

type implementationReportRecordedBindingV8 struct{}

func implementationReportOperationDescription() OperationDescription {
	return OperationDescription{ID: "implementation-report", StageRef: "implementation", StepRef: "implementation_report", Kind: StepKindOperator, Operator: implementationReportRecordedBindingV8{}}
}

func readAdmittedImplementationReportV8(reader *store.Store, position operatorPosition) (implementationReportAcceptedAnswerV8, deliberate.ImplementationReportResponseV2Wire, error) {
	value, err := readJSON[implementationReportAcceptedAnswerV8](reader, *position.Interaction.Answer)
	var response deliberate.ImplementationReportResponseV2Wire
	if err != nil {
		return value, response, err
	}
	if err = json.Unmarshal(value.Response, &response); err != nil {
		return value, response, err
	}
	if len(position.Interaction.Actions) != 1 || position.Interaction.Actions[0] != response.Action {
		return value, response, errors.New("implementation report differs from its recorded admitted action")
	}
	if response.Action == "report" && value.AdmittedReport == nil {
		return value, response, errors.New("accepted report answer lacks its admitted report value")
	}
	return value, response, nil
}

func (implementationReportRecordedBindingV8) locateOperator(reader *store.Store, state State, log ReducedRunLog) (operatorPosition, error) {
	position, err := recordedOperatorPosition(log, "implementation", "implementation_report")
	if err != nil || position.Interaction.Answer == nil {
		return position, err
	}
	_, response, err := readAdmittedImplementationReportV8(reader, position)
	if err != nil {
		return position, err
	}
	position.PublishTogether = true
	position.OutputTypes = []string{deliberate.ImplementationReportV2, implementationReportOutcomeV2}
	position.ResultType, position.FinishOutcome = implementationReportOutcomeV2, "completed"
	if response.Action == "stop" {
		position.OutputTypes = []string{implementationReportOutcomeV2}
		position.FinishOutcome = "stopped"
	}
	return position, nil
}

func (implementationReportRecordedBindingV8) prepareOperatorOutputs(reader *store.Store, state State, log ReducedRunLog, position operatorPosition, slots []operatorOutputSlot) ([]ArtifactRef, []wavePreparedBlob, error) {
	return completeAcceptedImplementationReportV8(reader, state, log, position, slots)
}
